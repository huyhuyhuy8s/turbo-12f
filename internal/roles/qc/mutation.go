package qc

import (
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/globs"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/runner"
)

const StepMutation = "mutation"

const DefaultMutationTimeout = 3 * time.Minute

var mutableExt = []string{".ts", ".js", ".mts", ".mjs"}

func MutateRanges(added []AddedLine, sourceGlobs, testGlobs []string) []string {
	var out []string
	file, first, last := "", 0, 0
	flush := func() {
		if file != "" {
			out = append(out, fmt.Sprintf("%s:%d-%d", file, first, last))
		}
	}
	for _, l := range added {
		if !slices.Contains(mutableExt, path.Ext(l.Path)) || (len(sourceGlobs) > 0 && !globs.Match(l.Path, sourceGlobs)) || globs.Match(l.Path, testGlobs) {
			continue
		}
		if l.Path == file && l.Line == last+1 {
			last = l.Line
			continue
		}
		flush()
		file, first, last = l.Path, l.Line, l.Line
	}
	flush()
	return out
}

type mutationReport struct {
	Files map[string]struct {
		Mutants []struct {
			ID          string   `json:"id"`
			Status      string   `json:"status"`
			KilledBy    []string `json:"killedBy"`
			CoveredBy   []string `json:"coveredBy"`
			MutatorName string   `json:"mutatorName"`
			Replacement string   `json:"replacement"`
			Location    struct {
				Start struct {
					Line int `json:"line"`
				} `json:"start"`
			} `json:"location"`
		} `json:"mutants"`
	} `json:"files"`
	TestFiles map[string]struct {
		Tests []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"tests"`
	} `json:"testFiles"`
}

func (r *run) mutation(added []AddedLine) error {
	in := r.in
	if len(in.Commands.Mutate) == 0 {
		r.skip(StepMutation, "no mutate command configured")
		return nil
	}
	ranges := MutateRanges(added, in.SourceGlobs, in.TestGlobs)
	if len(ranges) == 0 {
		r.skip(StepMutation, "no changed source line the mutation tool can mutate")
		return nil
	}
	changedTests, err := r.changedTestFiles()
	if err != nil {
		return err
	}
	var argv []string
	for _, a := range in.Commands.Mutate {
		if a == project.MutatePlaceholder {
			a = strings.Join(ranges, ",")
		}
		argv = append(argv, a)
	}
	if project.IsNoopCommand(argv) {
		return r.recordNoop(StepMutation, argv)
	}
	reportPath := filepath.Join(in.Worktree, filepath.FromSlash(project.MutationReport))
	_ = os.Remove(reportPath)
	exec := in.Exec
	if exec == nil {
		exec = runner.Run
	}
	limit := in.MutationTimeout
	if limit == 0 {
		limit = DefaultMutationTimeout
	}
	obs, err := exec(runner.Spec{Argv: argv, Dir: in.Worktree, Env: r.env, Sandbox: r.sandbox, Timeout: limit})
	if err != nil {
		r.add(StepResult{Name: StepMutation, Status: StatusBlocked, Coverage: record.CoverageRan, Command: argv, Detail: err.Error()},
			record.Finding{ID: stableID("qc-mutation", "launch"), Severity: record.Blocking, Rule: "qc-mutation", Message: "the mutate command could not be launched: " + err.Error()})
		return nil
	}
	data, readErr := os.ReadFile(reportPath)
	_ = os.RemoveAll(filepath.Join(in.Worktree, "reports"))
	text := renderRun(StepMutation, argv, r.tree, obs, "ranges: "+strings.Join(ranges, " "))
	ref, err := r.evidence(StepMutation, text)
	if err != nil {
		return err
	}
	res := StepResult{Name: StepMutation, Coverage: record.CoverageRan, Command: argv, ExitCode: obs.ExitCode, DurationS: obs.DurationS, Sandbox: obs.Sandbox, Evidence: ref}
	var rep mutationReport
	if obs.TimedOut {
		res.Status = StatusSkipped
		res.Detail = "mutation run timed out; skipped"
		r.add(res, record.Finding{ID: stableID("qc-mutation", "timeout"), Severity: record.ShouldFix, Rule: "qc-mutation",
			Message: fmt.Sprintf("the mutation run timed out after %.0fs and was skipped: %s", obs.DurationS, tail(obs.Stdout+obs.Stderr, 10, 800))})
		return nil
	}
	if obs.ExitCode != 0 || readErr != nil || json.Unmarshal(data, &rep) != nil {
		res.Status = StatusFailed
		r.add(res, record.Finding{ID: stableID("qc-mutation", "run"), Severity: record.Blocking, Rule: "qc-mutation",
			Message: fmt.Sprintf("the mutation run did not finish with a report (exit %d, timed out %t): %s", obs.ExitCode, obs.TimedOut, tail(obs.Stdout+obs.Stderr, 15, 1500))})
		return nil
	}
	findings, summary := judgeMutation(rep, changedTests)
	res.Detail = summary
	res.Status = StatusPassed
	for _, f := range findings {
		if f.Severity == record.Blocking {
			res.Status = StatusFailed
		}
	}
	r.add(res, findings...)
	return nil
}

func judgeMutation(rep mutationReport, changedTests []string) ([]record.Finding, string) {
	killers, coverers := map[string]bool{}, map[string]bool{}
	killed, survived := 0, 0
	var survivors []string
	files := make([]string, 0, len(rep.Files))
	for f := range rep.Files {
		files = append(files, f)
	}
	slices.Sort(files)
	for _, f := range files {
		for _, m := range rep.Files[f].Mutants {
			switch m.Status {
			case "Killed":
				killed++
				for _, id := range m.KilledBy {
					killers[id] = true
				}
			case "Survived", "NoCoverage":
				survived++
				survivors = append(survivors, fmt.Sprintf("%s:%d %s -> %s (%s)", f, m.Location.Start.Line, m.MutatorName, oneLine(m.Replacement), m.Status))
			}
			for _, id := range m.CoveredBy {
				coverers[id] = true
			}
		}
	}
	var findings []record.Finding
	for _, file := range changedTests {
		kills, covers := false, false
		for _, t := range rep.TestFiles[file].Tests {
			kills = kills || killers[t.ID]
			covers = covers || coverers[t.ID]
		}
		switch {
		case kills:
		case !covers && len(coverers) > 0:
			findings = append(findings, record.Finding{ID: stableID("qc-mutation-unreached", file), Severity: record.ShouldFix, Rule: "qc-mutation", Path: file,
				Message: fmt.Sprintf("no test in %s reaches a mutant of the changed lines, so none can kill one; if the change has logic, test it where the mutation tool reaches it.", file)})
		default:
			findings = append(findings, record.Finding{ID: stableID("qc-mutation-kill", file), Severity: record.Blocking, Rule: "qc-mutation", Path: file,
				Message: fmt.Sprintf("no test in %s kills a mutant of the changed lines: they would still pass with the change broken. Assert on what the change does.", file)})
		}
	}
	if survived > 0 {
		shown := survivors
		if len(shown) > 8 {
			shown = append(shown[:8], fmt.Sprintf("and %d more", len(survivors)-8))
		}
		findings = append(findings, record.Finding{ID: stableID("qc-mutation-survived", strings.Join(survivors, "\n")), Severity: record.ShouldFix, Rule: "qc-mutation",
			Message: fmt.Sprintf("%d mutants of the changed lines survive the tests:\n- %s", survived, strings.Join(shown, "\n- "))})
	}
	return findings, fmt.Sprintf("%d mutants killed, %d survived; %d changed test files checked", killed, survived, len(changedTests))
}

func oneLine(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > 60 {
		s = s[:57] + "..."
	}
	return s
}

func (r *run) changedTestFiles() ([]string, error) {
	statuses, err := nameStatuses(r.in.Worktree, r.in.Base, r.commit)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, s := range statuses {
		if (s.status == "A" || s.status == "M" || s.status == "T") && globs.Match(s.path, r.in.TestGlobs) && slices.Contains(mutableExt, path.Ext(s.path)) {
			out = append(out, s.path)
		}
	}
	return out, nil
}
