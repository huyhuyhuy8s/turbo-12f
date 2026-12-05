package engineer

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/e2e"
	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/globs"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

const (
	CheckNewTest           = "new-test"
	CheckFailsOnBase       = "fails-on-base"
	CheckPassesOnCandidate = "passes-on-candidate"
	CheckComments          = "no-comments"
	CheckDiffCap           = "diff-cap"
	CheckBuild             = "build"
	CheckProtected         = "protected-path"
	CheckTurnCap           = "turn-cap"
)

const outputTail = 1800

type Failure struct {
	Check   string
	Subject string
	Message string
	Output  string
}

func tail(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	return "..." + s[len(s)-n:]
}

func failureText(failures []Failure) string {
	var b strings.Builder
	for _, f := range failures {
		fmt.Fprintf(&b, "- [%s] %s\n", f.Check, f.Message)
		if f.Output != "" {
			b.WriteString("  ```\n  " + strings.ReplaceAll(f.Output, "\n", "\n  ") + "\n  ```\n")
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

func findingsOf(failures []Failure) []record.Finding {
	out := make([]record.Finding, 0, len(failures))
	for _, f := range failures {
		id := "engineer:" + f.Check
		if f.Subject != "" {
			id += ":" + f.Subject
		}
		msg := f.Message
		if f.Output != "" {
			msg += "\n" + f.Output
		}
		out = append(out, record.Finding{ID: id, Severity: record.Blocking, Rule: f.Check, Path: pathOf(f.Subject), Message: msg})
	}
	return out
}

func pathOf(subject string) string {
	if strings.ContainsAny(subject, " ") {
		return ""
	}
	return subject
}

func (r *run) commit(attempt int, summary string) (string, error) {
	head, err := r.tree.Head()
	if err != nil {
		return "", err
	}
	clean, err := r.tree.IsClean()
	if err != nil {
		return "", err
	}
	if clean {
		return head, nil
	}
	line, _, _ := strings.Cut(strings.TrimSpace(summary), "\n")
	if len(line) > 72 {
		line = line[:72]
	}
	msg := fmt.Sprintf("engineer(%s): %s\n\nRequest %s, attempt %d.", r.in.Lane, line, r.in.Request, attempt+1)
	commit, err := r.tree.CommitAll(msg)
	if err != nil {
		return "", err
	}
	if err := r.tree.MoveBranchTo(commit); err != nil {
		return "", err
	}
	r.note("Committed the candidate %.12s", commit)
	return commit, nil
}

func isLockfile(path string) bool {
	switch filepath.Base(path) {
	case "package-lock.json", "pnpm-lock.yaml", "yarn.lock", "bun.lock", "bun.lockb", "npm-shrinkwrap.json",
		"go.sum", "Cargo.lock", "poetry.lock", "uv.lock", "pdm.lock", "Pipfile.lock":
		return true
	}
	return false
}

func NewTestFiles(added, testGlobs []string) []string {
	var out []string
	for _, p := range added {
		if globs.Match(p, testGlobs) {
			out = append(out, p)
		}
	}
	slices.Sort(out)
	return out
}

func (r *run) diffFiles(filter, candidate string) ([]string, error) {
	out, err := gitio.Run(r.in.Worktree, "diff", "--name-only", "--diff-filter="+filter, "--no-renames", "-z", r.base, candidate)
	if err != nil {
		return nil, err
	}
	var files []string
	for p := range strings.SplitSeq(out, "\x00") {
		if p != "" {
			files = append(files, p)
		}
	}
	return files, nil
}

func (r *run) addedFiles(candidate string) ([]string, error) {
	return r.diffFiles("A", candidate)
}

func (r *run) changedFiles(candidate string) ([]string, error) {
	return r.diffFiles("AM", candidate)
}

func (r *run) verify(candidate string, attempt int) ([]Failure, error) {
	in := r.in
	if in.Staging != "" {
		r.base = gitio.AdvanceBase(in.Worktree, candidate, in.Staging, r.base)
	}
	var failures []Failure
	label := fmt.Sprintf("a%d", attempt+1)
	added, err := r.addedFiles(candidate)
	if err != nil {
		return nil, err
	}
	changed, err := r.changedFiles(candidate)
	if err != nil {
		return nil, err
	}
	candidateTests := NewTestFiles(changed, in.TestGlobs)
	if len(candidateTests) == 0 {
		failures = append(failures, Failure{Check: CheckNewTest, Message: fmt.Sprintf(
			"the candidate adds or updates no test file matching %s; add tests covering the new behavior", strings.Join(in.TestGlobs, ", "))})
	}
	cand, err := r.prod.checkout(candidate, "candidate-"+label)
	if err != nil {
		return nil, err
	}
	defer cand.remove()

	obs, err := r.prod.exec(cand.dir, in.Commands.Build)
	if err != nil {
		return nil, err
	}
	if err := r.evidence(label+"-build.txt", []byte(ObservationText(obs))); err != nil {
		return nil, err
	}
	if failed(obs) {
		failures = append(failures, Failure{Check: CheckBuild, Message: "the build fails: `" + argvText(in.Commands.Build) + "`", Output: tail(obs.Stdout+obs.Stderr, outputTail)})
	}

	if len(candidateTests) > 0 {
		argv := ExpandFiles(in.Commands.UnitFiles, candidateTests)
		obs, err := r.prod.exec(cand.dir, argv)
		if err != nil {
			return nil, err
		}
		if err := r.evidence(label+"-candidate-tests.txt", []byte(ObservationText(obs))); err != nil {
			return nil, err
		}
		if failed(obs) {
			failures = append(failures, Failure{Check: CheckPassesOnCandidate, Message: "the new tests fail on the candidate: `" + strings.Join(argv, " ") + "`",
				Output: tail(obs.Stdout+obs.Stderr, outputTail)})
		}
		if !r.in.GuardsOnly {
			baseFailures, err := r.failsOnBase(candidate, label, candidateTests)
			if err != nil {
				return nil, err
			}
			failures = append(failures, baseFailures...)
		}
	}
	comments, err := r.commentFailures(candidate)
	if err != nil {
		return nil, err
	}
	failures = append(failures, comments...)
	size, err := r.sizeFailures(candidate)
	if err != nil {
		return nil, err
	}
	failures = append(failures, size...)
	protected, err := r.protectedFailures(candidate)
	if err != nil {
		return nil, err
	}
	failures = append(failures, protected...)
	if len(failures) == 0 {
		if features := NewFeatureFiles(added); len(features) > 0 && len(in.Commands.E2E) > 0 {
			baseFailures, err := r.scenariosFailOnBase(candidate, label, features)
			if err != nil {
				return nil, err
			}
			failures = append(failures, baseFailures...)
		}
	}
	return failures, nil
}

func (r *run) failsOnBase(candidate, label string, newTests []string) ([]Failure, error) {
	base, err := r.prod.checkout(r.base, "base-"+label)
	if err != nil {
		return nil, err
	}
	defer base.remove()
	var failures []Failure
	for _, file := range newTests {
		content, err := gitio.Exec.FileAt(r.in.Worktree, candidate, file)
		if err != nil || content == nil {
			return nil, fmt.Errorf("engineer: read %s at the candidate: %v", file, err)
		}
		target := filepath.Join(base.dir, file)
		orig, readErr := os.ReadFile(target)
		existed := readErr == nil
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(target, content, 0o644); err != nil {
			return nil, err
		}
		argv := ExpandFiles(r.in.Commands.UnitFiles, []string{file})
		obs, err := r.prod.exec(base.dir, argv)
		if existed {
			if werr := os.WriteFile(target, orig, 0o644); werr != nil {
				return nil, werr
			}
		} else {
			_ = os.Remove(target)
		}
		if err != nil {
			return nil, err
		}
		if err := r.evidence(label+"-base-"+safeName(file)+".txt", []byte(ObservationText(obs))); err != nil {
			return nil, err
		}
		switch {
		case obs.TimedOut:
			failures = append(failures, Failure{Check: CheckFailsOnBase, Subject: file, Message: file + ": the run on the base commit timed out, so it is not shown to fail there"})
		case obs.ExitCode == 0:
			failures = append(failures, Failure{Check: CheckFailsOnBase, Subject: file, Message: file +
				" passes on the base commit without your change, so it proves nothing: make each test assert the new behaviour so it fails on the old code",
				Output: tail(obs.Stdout+obs.Stderr, 600)})
		}
	}
	return failures, nil
}

func safeName(path string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '-' {
			return r
		}
		return '_'
	}, path)
}

func (r *run) commentFailures(candidate string) ([]Failure, error) {
	added, err := r.tree.AddedLines(r.base, candidate)
	if err != nil {
		return nil, err
	}
	paths := make([]string, 0, len(added))
	for p := range added {
		paths = append(paths, p)
	}
	slices.Sort(paths)
	scope := append(slices.Clone(r.in.SourceGlobs), r.in.TestGlobs...)
	var failures []Failure
	for _, p := range paths {
		if LangOf(p) == LangNone || !globs.Match(p, scope) {
			continue
		}
		src, err := gitio.Exec.FileAt(r.in.Worktree, candidate, p)
		if err != nil || src == nil {
			continue
		}
		hits := AddedComments(p, string(src), added[p], nil)
		if len(hits) == 0 {
			continue
		}
		var lines []string
		for _, h := range hits {
			lines = append(lines, fmt.Sprintf("%s:%d: %s", h.Path, h.Line, h.Text))
		}
		failures = append(failures, Failure{Check: CheckComments, Subject: p, Message: fmt.Sprintf("%s adds %d code comment(s); no added line may be a comment (machine directives excepted). Delete them and let names carry the meaning:\n%s",
			p, len(hits), strings.Join(lines, "\n"))})
	}
	return failures, nil
}

func (r *run) isCountedSource(p string) bool {
	if isLockfile(p) || e2e.IsPath(p) || globs.Match(p, r.in.TestGlobs) || globs.Match(p, r.in.ExcludePaths) {
		return false
	}
	if len(r.in.SourceGlobs) > 0 {
		return globs.Match(p, r.in.SourceGlobs)
	}
	return true
}

func (r *run) sizeFailures(candidate string) ([]Failure, error) {
	lines, err := r.tree.AddedLineCount(r.base, candidate, r.isCountedSource)
	if err != nil {
		return nil, err
	}
	r.res.DiffLines = lines
	if r.in.DiffCapLines == 0 || lines <= r.in.DiffCapLines {
		return nil, nil
	}
	return []Failure{{Check: CheckDiffCap, Message: fmt.Sprintf(
		"the diff is %d added source lines, over the cap of %d: the Analyzer has to split the task (raise or disable budgets.diff_cap_lines in Preferences or via `t12 config set`)", lines, r.in.DiffCapLines)}}, nil
}

func (r *run) protectedFailures(candidate string) ([]Failure, error) {
	paths, err := r.tree.ChangedPaths(r.base, candidate)
	if err != nil {
		return nil, err
	}
	var hit []string
	for _, p := range paths {
		if globs.Match(p, r.in.ProtectedPaths) {
			hit = append(hit, p)
		}
	}
	if len(hit) > 0 {
		return []Failure{{Check: CheckProtected, Subject: hit[0], Message: "the candidate changes protected paths, which are read-only: " + strings.Join(hit, ", ") + ". Revert them."}}, nil
	}
	if len(paths) == 0 {
		return nil, nil
	}
	listing, err := gitio.Run(r.in.Worktree, append([]string{"ls-tree", candidate, "--"}, paths...)...)
	if err != nil {
		return nil, err
	}
	for line := range strings.SplitSeq(listing, "\n") {
		meta, p, ok := strings.Cut(line, "\t")
		fields := strings.Fields(meta)
		if !ok || len(fields) != 3 || fields[0] != "120000" {
			continue
		}
		target, err := gitio.Run(r.in.Worktree, "cat-file", "blob", fields[2])
		if err != nil {
			return nil, err
		}
		joined := path.Clean(path.Join(path.Dir(p), target))
		if path.IsAbs(target) || joined == ".." || strings.HasPrefix(joined, "../") {
			return []Failure{{Check: CheckProtected, Subject: p, Message: fmt.Sprintf("the candidate commits %s as a symlink to %s, outside the worktree. Commit a file or a link inside the worktree instead.", p, target)}}, nil
		}
	}
	return nil, nil
}
