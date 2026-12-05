package qc_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/qc"
	"github.com/huyle-gradion/turbo-12f/internal/runner"
)

const req = "r-test"

type fixture struct {
	dir, base string
	home      record.Home
	marks     string
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	dir, base := newRepo(t, map[string]string{
		"src/app.ts":             "export const a = 1\n",
		"tests/app/app.test.ts":  "it('works', () => {})\n",
		"tests/app/more.test.ts": "it('more', () => {})\n",
	})
	return fixture{dir: dir, base: base, home: newHome(t, req), marks: t.TempDir()}
}

func (f fixture) input(t *testing.T) qc.Input {
	t.Helper()
	sh := func(name, script string) []string {
		return []string{"sh", "-c", "echo " + name + " >> " + filepath.Join(f.marks, name) + "; " + script}
	}
	return qc.Input{
		Home: f.home, Request: req, Lane: "lane-1", Worktree: f.dir, Base: f.base, Adapter: "none",
		Commands: qc.Commands{Build: sh("build", "echo built"), Typecheck: sh("typecheck", "true"), Lint: sh("lint", "true"),
			Unit: sh("unit", "echo unit ok")},
		TestGlobs: []string{"tests/**/*.test.ts"}, SourceGlobs: []string{"src/**"},
		Lock: runner.TimedLock{Path: filepath.Join(t.TempDir(), "timed.lock")},
	}
}

func (f fixture) runs(name string) int {
	data, err := os.ReadFile(filepath.Join(f.marks, name))
	if err != nil {
		return 0
	}
	return strings.Count(string(data), "\n")
}

func step(t *testing.T, r qc.Result, name string) qc.StepResult {
	t.Helper()
	for _, s := range r.Steps {
		if s.Name == name {
			return s
		}
	}
	t.Fatalf("no step %s in %+v", name, r.Steps)
	return qc.StepResult{}
}

func TestACleanCandidatePassesEveryStepInOrderAndWritesTheReport(t *testing.T) {
	f := newFixture(t)
	write(t, f.dir, "src/app.ts", "export const a = 2\n")
	write(t, f.dir, "tests/app/new.test.ts", "it('new', () => {})\n")
	commit(t, f.dir, "feature")
	res, err := qc.Run(f.input(t))
	if err != nil {
		t.Fatal(err)
	}
	if !res.Passed() || len(res.Findings) != 0 {
		t.Fatalf("verdict %s, findings %+v", res.Verdict, res.Findings)
	}
	var order []string
	for _, s := range res.Steps {
		order = append(order, s.Name)
		if s.Name == qc.StepMutation || s.Name == qc.StepE2E {
			if s.Status != qc.StatusSkipped {
				t.Errorf("with no mutate command the mutation step is skipped: %+v", s)
			}
			continue
		}
		if s.Status != qc.StatusPassed || s.Evidence.Path == "" {
			t.Errorf("step %+v", s)
		}
	}
	if strings.Join(order, ",") != "build,typecheck,lint,comment-ban,test-guard,scenario-text,unit,e2e,mutation" {
		t.Fatalf("order = %v", order)
	}
	reports, err := f.home.Reports(req)
	if err != nil || len(reports) != 1 {
		t.Fatalf("reports = %d, %v", len(reports), err)
	}
	rep := reports[0]
	if rep.Role != "qc" || rep.Verdict != record.Pass || rep.Stub || len(rep.Evidence) != 7 || len(rep.NotDone) == 0 || rep.Lane != "lane-1" {
		t.Fatalf("report %+v", rep)
	}
	if problems := f.home.Verify(req); len(problems) != 0 {
		t.Fatalf("record does not verify: %v", problems)
	}
}

func TestMutateRangesAreTheChangedSourceLinesInRuns(t *testing.T) {
	t.Parallel()
	added := []qc.AddedLine{
		{Path: "src/a.ts", Line: 3}, {Path: "src/a.ts", Line: 4}, {Path: "src/a.ts", Line: 9},
		{Path: "src/b.tsx", Line: 1}, {Path: "tests/a.test.ts", Line: 1}, {Path: "src/style.css", Line: 2}, {Path: "README.md", Line: 1},
	}
	got := qc.MutateRanges(added, []string{"src/**"}, []string{"tests/**/*.test.ts"})
	if strings.Join(got, ",") != "src/a.ts:3-4,src/a.ts:9-9" {
		t.Fatalf("ranges %v", got)
	}
}

func mutateReport(report string) []string {
	return []string{"sh", "-c", "mkdir -p reports/mutation && printf '%s' '" + report + "' > reports/mutation/mutation.json # {mutate}", "{mutate}"}
}

func TestANewTestFileMustKillAMutantAndSurvivorsAreShouldFix(t *testing.T) {
	report := `{"files":{"src/app.ts":{"mutants":[` +
		`{"id":"0","status":"Killed","killedBy":["1"],"mutatorName":"NumericLiteral","replacement":"0","location":{"start":{"line":1}}},` +
		`{"id":"1","status":"Survived","killedBy":[],"mutatorName":"StringLiteral","replacement":"\"\"","location":{"start":{"line":2}}}]}},` +
		`"testFiles":{"tests/app/kills.test.ts":{"tests":[{"id":"1","name":"kills"}]},"tests/app/idle.test.ts":{"tests":[{"id":"2","name":"idle"}]}}}`
	f := newFixture(t)
	write(t, f.dir, "src/app.ts", "export const a = 2\nexport const b = 'x'\n")
	write(t, f.dir, "tests/app/kills.test.ts", "it('kills', () => {})\n")
	write(t, f.dir, "tests/app/idle.test.ts", "it('idle', () => {})\n")
	commit(t, f.dir, "feature")
	in := f.input(t)
	in.Commands.Mutate = mutateReport(report)
	res, err := qc.Run(in)
	if err != nil {
		t.Fatal(err)
	}
	s := step(t, res, qc.StepMutation)
	var blocking, shouldFix []string
	for _, f := range res.Findings {
		switch f.Severity {
		case record.Blocking:
			blocking = append(blocking, f.Path)
		case record.ShouldFix:
			shouldFix = append(shouldFix, f.Message)
		}
	}
	if res.Passed() || s.Status != qc.StatusFailed || strings.Join(blocking, ",") != "tests/app/idle.test.ts" ||
		len(shouldFix) != 1 || !strings.Contains(shouldFix[0], "src/app.ts:2 StringLiteral") {
		t.Fatalf("verdict %s, step %+v, blocking %v, should-fix %v", res.Verdict, s, blocking, shouldFix)
	}
	if !strings.Contains(strings.Join(s.Command, " "), "src/app.ts:1-2") {
		t.Fatalf("the command must carry the changed ranges: %v", s.Command)
	}
	if _, err := os.Stat(filepath.Join(f.dir, "reports")); !os.IsNotExist(err) {
		t.Fatalf("the report folder is left in the worktree: %v", err)
	}
}

func TestAMutationTimeoutSkipsInsteadOfBlocking(t *testing.T) {
	f := newFixture(t)
	write(t, f.dir, "src/app.ts", "export const a = 2\n")
	write(t, f.dir, "tests/app/kills.test.ts", "it('kills', () => {})\n")
	commit(t, f.dir, "feature")
	in := f.input(t)
	in.Commands.Mutate = []string{"sh", "-c", "sleep 2 # {mutate}", "{mutate}"}
	in.MutationTimeout = 50 * time.Millisecond
	res, err := qc.Run(in)
	if err != nil {
		t.Fatal(err)
	}
	s := step(t, res, qc.StepMutation)
	if !res.Passed() || s.Status != qc.StatusSkipped {
		t.Fatalf("verdict %s, step %+v, findings %+v", res.Verdict, s, res.Findings)
	}
	if len(res.Findings) != 1 || res.Findings[0].Severity != record.ShouldFix || res.Findings[0].Rule != "qc-mutation" {
		t.Fatalf("findings = %+v", res.Findings)
	}
}

func TestANewTestFileThatReachesNoMutantIsShouldFixButOneThatReachesAndKillsNoneBlocks(t *testing.T) {
	report := func(coveredBy string) string {
		return `{"files":{"src/app.ts":{"mutants":[` +
			`{"id":"0","status":"Killed","killedBy":["1"],"coveredBy":["1"],"mutatorName":"NumericLiteral","replacement":"0","location":{"start":{"line":1}}},` +
			`{"id":"1","status":"Survived","killedBy":[],"coveredBy":` + coveredBy + `,"mutatorName":"StringLiteral","replacement":"\"\"","location":{"start":{"line":2}}}]}},` +
			`"testFiles":{"tests/app/kills.test.ts":{"tests":[{"id":"1","name":"kills"}]},"tests/app/markup.test.ts":{"tests":[{"id":"2","name":"renders"}]}}}`
	}
	for _, c := range []struct {
		name, coveredBy string
		passes          bool
	}{
		{"reaches no mutant", `[]`, true},
		{"reaches a mutant and kills none", `["2"]`, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t)
			write(t, f.dir, "src/app.ts", "export const a = 2\nexport const b = 'x'\n")
			write(t, f.dir, "tests/app/kills.test.ts", "it('kills', () => {})\n")
			write(t, f.dir, "tests/app/markup.test.ts", "it('renders', () => {})\n")
			commit(t, f.dir, "feature")
			in := f.input(t)
			in.Commands.Mutate = mutateReport(report(c.coveredBy))
			res, err := qc.Run(in)
			if err != nil {
				t.Fatal(err)
			}
			var markup []record.Finding
			for _, f := range res.Findings {
				if f.Path == "tests/app/markup.test.ts" {
					markup = append(markup, f)
				}
			}
			if len(markup) != 1 || res.Passed() != c.passes || (markup[0].Severity == record.Blocking) == c.passes {
				t.Fatalf("passed %t (want %t), findings on the markup test %+v", res.Passed(), c.passes, markup)
			}
		})
	}
}

func TestTheSameTreeAndCommandsReuseThePassingResults(t *testing.T) {
	f := newFixture(t)
	write(t, f.dir, "src/app.ts", "export const a = 2\n")
	commit(t, f.dir, "feature")
	first, err := qc.Run(f.input(t))
	if err != nil || !first.Passed() {
		t.Fatalf("first run: %v %+v", err, first)
	}
	second, err := qc.Run(f.input(t))
	if err != nil || !second.Passed() {
		t.Fatalf("second run: %v %+v", err, second)
	}
	for _, name := range []string{"build", "typecheck", "lint", "unit"} {
		if f.runs(name) != 1 {
			t.Errorf("%s ran %d times, want once", name, f.runs(name))
		}
		if !step(t, second, name).Cached {
			t.Errorf("%s was not reported as reused", name)
		}
		if step(t, first, name).Cached {
			t.Errorf("%s of the first run was reported as reused", name)
		}
	}
	data, err := f.home.ReadBlob(req, step(t, second, "build").Evidence)
	if err != nil || !strings.Contains(string(data), "cached: yes") || !strings.Contains(string(data), "built") {
		t.Fatalf("reused evidence %q, %v", data, err)
	}
	if first.Tree != second.Tree {
		t.Fatal("same commit, different tree")
	}
	if problems := f.home.Verify(req); len(problems) != 0 {
		t.Fatalf("a rerun on the same tree broke the record: %v", problems)
	}
}

func TestAChangedTreeOrCommandRunsAgain(t *testing.T) {
	f := newFixture(t)
	write(t, f.dir, "src/app.ts", "export const a = 2\n")
	commit(t, f.dir, "one")
	in := f.input(t)
	if _, err := qc.Run(in); err != nil {
		t.Fatal(err)
	}
	lint := append([]string(nil), in.Commands.Lint...)
	lint[2] += " true"
	in.Commands.Lint = lint
	if _, err := qc.Run(in); err != nil {
		t.Fatal(err)
	}
	if f.runs("build") != 1 || f.runs("lint") != 2 {
		t.Errorf("build ran %d, lint ran %d; want 1 and 2", f.runs("build"), f.runs("lint"))
	}
	write(t, f.dir, "src/app.ts", "export const a = 3\n")
	commit(t, f.dir, "two")
	if _, err := qc.Run(f.input(t)); err != nil {
		t.Fatal(err)
	}
	if f.runs("build") != 2 {
		t.Errorf("build ran %d times after the tree changed, want 2", f.runs("build"))
	}
}

func TestAFailingResultIsNotCached(t *testing.T) {
	f := newFixture(t)
	write(t, f.dir, "src/app.ts", "export const a = 2\n")
	commit(t, f.dir, "feature")
	in := f.input(t)
	in.Commands.Lint = []string{"sh", "-c", "echo lint >> " + filepath.Join(f.marks, "lint") + "; echo bad style; exit 3"}
	for range 2 {
		res, err := qc.Run(in)
		if err != nil {
			t.Fatal(err)
		}
		if res.Verdict != record.Fail {
			t.Fatalf("verdict %s", res.Verdict)
		}
	}
	if f.runs("lint") != 2 {
		t.Fatalf("lint ran %d times, want 2", f.runs("lint"))
	}
}

func TestAFailingBuildIsABlockingFindingWithAStableID(t *testing.T) {
	f := newFixture(t)
	write(t, f.dir, "src/app.ts", "export const a = 2\n")
	commit(t, f.dir, "feature")
	in := f.input(t)
	in.Commands.Build = []string{"sh", "-c", "echo 'src/app.ts(1,1): error TS2322' >&2; exit 2"}
	var ids []string
	for range 2 {
		res, err := qc.Run(in)
		if err != nil {
			t.Fatal(err)
		}
		blocking := res.Blocking()
		if res.Verdict != record.Fail || len(blocking) != 1 {
			t.Fatalf("verdict %s, blocking %+v", res.Verdict, blocking)
		}
		f0 := blocking[0]
		if !strings.HasPrefix(f0.ID, "qc-build-") || !strings.Contains(f0.Message, "exit 2") || !strings.Contains(f0.Message, "TS2322") {
			t.Fatalf("finding %+v", f0)
		}
		if step(t, res, "build").Status != qc.StatusFailed || step(t, res, "unit").Status != qc.StatusPassed {
			t.Fatalf("steps %+v", res.Steps)
		}
		ids = append(ids, f0.ID)
	}
	if ids[0] != ids[1] {
		t.Fatalf("the same failure got ids %v", ids)
	}
	reports, _ := f.home.Reports(req)
	if len(reports) != 2 || reports[1].Verdict != record.Fail || len(reports[1].Findings) != 1 {
		t.Fatalf("reports %+v", reports)
	}
}

func TestAnAddedCommentBlocksButOldCommentsAndNonSourceDoNot(t *testing.T) {
	dir, base := newRepo(t, map[string]string{"src/old.ts": "// old comment\nexport const o = 1\n", "docs/readme.md": "x\n"})
	f := fixture{dir: dir, base: base, home: newHome(t, req), marks: t.TempDir()}
	write(t, dir, "src/old.ts", "// old comment\nexport const o = 2\n")
	write(t, dir, "src/new.ts", "export const n = 1 // why\nexport const u = 'https://x.dev'\n")
	write(t, dir, "docs/readme.md", "<!-- fine -->\n")
	commit(t, dir, "feature")
	res, err := qc.Run(f.input(t))
	if err != nil {
		t.Fatal(err)
	}
	blocking := res.Blocking()
	if len(blocking) != 1 || blocking[0].Rule != "comment-ban" || blocking[0].Path != "src/new.ts" || blocking[0].Line != 1 {
		t.Fatalf("blocking %+v", blocking)
	}
	if !strings.HasPrefix(blocking[0].ID, "qc-comment-") {
		t.Fatalf("id %s", blocking[0].ID)
	}
}

func TestABlockCommentOverSeveralAddedLinesReportsItsFirstLineEveryRun(t *testing.T) {
	t.Parallel()
	dir, base := newRepo(t, map[string]string{"src/old.ts": "export const o = 1\n"})
	f := fixture{dir: dir, base: base, home: newHome(t, req), marks: t.TempDir()}
	write(t, dir, "src/block.ts", "/*\n * one\n * two\n * three\n * four\n * five\n */\nexport const b = 1\n")
	commit(t, dir, "feature")
	for i := range 20 {
		res, err := qc.Run(f.input(t))
		if err != nil {
			t.Fatal(err)
		}
		blocking := res.Blocking()
		if len(blocking) != 1 || blocking[0].Rule != "comment-ban" || blocking[0].Line != 1 {
			t.Fatalf("run %d: blocking %+v, want one comment-ban at line 1", i, blocking)
		}
	}
}

func TestADeletedTestFileBlocksThroughTheGuardStep(t *testing.T) {
	f := newFixture(t)
	git(t, f.dir, "rm", "-q", "tests/app/more.test.ts")
	commit(t, f.dir, "drop test")
	res, err := qc.Run(f.input(t))
	if err != nil {
		t.Fatal(err)
	}
	if res.Verdict != record.Fail || step(t, res, "test-guard").Status != qc.StatusFailed {
		t.Fatalf("verdict %s, steps %+v", res.Verdict, res.Steps)
	}
	if got := res.Blocking(); len(got) != 1 || !strings.HasPrefix(got[0].ID, "qc-test-deleted-") {
		t.Fatalf("blocking %+v", got)
	}
}

func TestAUnitRunOverItsLimitFails(t *testing.T) {
	f := newFixture(t)
	write(t, f.dir, "src/app.ts", "export const a = 2\n")
	commit(t, f.dir, "feature")
	in := f.input(t)
	in.UnitLimit = 300 * time.Millisecond
	in.Commands.Unit = []string{"sh", "-c", "sleep 5"}
	res, err := qc.Run(in)
	if err != nil {
		t.Fatal(err)
	}
	u := step(t, res, "unit")
	if u.Status != qc.StatusFailed || res.Verdict != record.Fail {
		t.Fatalf("unit %+v, verdict %s", u, res.Verdict)
	}
	if got := res.Blocking(); len(got) != 1 || !strings.Contains(got[0].Message, "timed out") {
		t.Fatalf("blocking %+v", got)
	}
}

func TestConfigurableAndDisabledUnitLimitsAllowLongerSuites(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	write(t, f.dir, "src/app.ts", "export const a = 2\n")
	commit(t, f.dir, "feature")

	in := f.input(t)
	in.UnitLimit = 60 * time.Second
	in.Exec = func(sp runner.Spec) (runner.Observation, error) {
		dur := 0.2
		if sp.TimeInCage {
			dur = 15.0
		}
		return runner.Observation{ExitCode: 0, DurationS: dur, Sandbox: "fake"}, nil
	}
	res, err := qc.Run(in)
	if err != nil || !res.Passed() {
		t.Fatalf("custom limit failed: err=%v res=%+v", err, res)
	}
	reports, _ := f.home.Reports(req)
	if !strings.Contains(strings.Join(reports[0].Did, "\n"), "limit 1m0s, project preference") {
		t.Fatalf("report did missing preference note: %v", reports[0].Did)
	}

	write(t, f.dir, "src/app.ts", "export const a = 3\n")
	commit(t, f.dir, "feature-2")
	in2 := f.input(t)
	in2.DisableUnitLimit = true
	in2.Exec = func(sp runner.Spec) (runner.Observation, error) {
		if sp.TimeInCage {
			t.Fatalf("expected TimeInCage=false when unit limit is disabled")
		}
		return runner.Observation{ExitCode: 0, DurationS: 25.0, Sandbox: "fake"}, nil
	}
	res2, err := qc.Run(in2)
	if err != nil || !res2.Passed() {
		t.Fatalf("disabled limit failed: err=%v res=%+v", err, res2)
	}
	reports2, _ := f.home.Reports(req)
	if !strings.Contains(strings.Join(reports2[len(reports2)-1].Did, "\n"), "no unit time limit") {
		t.Fatalf("report did missing no-limit note: %v", reports2[len(reports2)-1].Did)
	}
}

func TestAMissingCommandIsSkippedAndReportedAsNotDone(t *testing.T) {
	f := newFixture(t)
	write(t, f.dir, "src/app.ts", "export const a = 2\n")
	commit(t, f.dir, "feature")
	in := f.input(t)
	in.Commands.Typecheck = nil
	res, err := qc.Run(in)
	if err != nil || !res.Passed() {
		t.Fatalf("%v %+v", err, res)
	}
	if step(t, res, "typecheck").Status != qc.StatusSkipped {
		t.Fatalf("typecheck %+v", step(t, res, "typecheck"))
	}
	reports, _ := f.home.Reports(req)
	if !strings.Contains(strings.Join(reports[0].NotDone, "\n"), "typecheck skipped") {
		t.Fatalf("not done %v", reports[0].NotDone)
	}
}

func TestACommandThatCannotBeLaunchedBlocksTheRun(t *testing.T) {
	f := newFixture(t)
	write(t, f.dir, "src/app.ts", "export const a = 2\n")
	commit(t, f.dir, "feature")
	in := f.input(t)
	in.Commands.Build = []string{"/nonexistent/tool-for-qc-test"}
	res, err := qc.Run(in)
	if err != nil {
		t.Fatal(err)
	}
	if res.Verdict != record.Blocked || step(t, res, "build").Status != qc.StatusBlocked {
		t.Fatalf("verdict %s, build %+v", res.Verdict, step(t, res, "build"))
	}
}

func TestACommandThatEditsATrackedFileFailsTheStepAndIsNotCached(t *testing.T) {
	f := newFixture(t)
	write(t, f.dir, "src/app.ts", "export const a = 2\n")
	commit(t, f.dir, "feature")
	in := f.input(t)
	in.Commands.Lint = []string{"sh", "-c", "echo fixed > src/app.ts"}
	res, err := qc.Run(in)
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, fd := range res.Blocking() {
		found = found || strings.HasPrefix(fd.ID, "qc-tree-modified-")
	}
	if !found || step(t, res, "lint").Status != qc.StatusFailed {
		t.Fatalf("findings %+v", res.Findings)
	}
}

func TestQCRefusesAWorktreeThatIsNotExactlyTheCandidate(t *testing.T) {
	f := newFixture(t)
	write(t, f.dir, "src/app.ts", "export const a = 2\n")
	commit(t, f.dir, "feature")
	write(t, f.dir, "src/app.ts", "export const a = 3\n")
	if _, err := qc.Run(f.input(t)); err == nil || !strings.Contains(err.Error(), "uncommitted") {
		t.Fatalf("dirty worktree: err = %v", err)
	}
	git(t, f.dir, "checkout", "-q", "--", ".")
	in := f.input(t)
	in.Commit = f.base
	if _, err := qc.Run(in); err == nil || !strings.Contains(err.Error(), "not the candidate") {
		t.Fatalf("wrong commit: err = %v", err)
	}
}

func TestCommandsRunInTheLandlockCageWhenTheKernelHasIt(t *testing.T) {
	f := newFixture(t)
	write(t, f.dir, "src/app.ts", "export const a = 2\n")
	commit(t, f.dir, "feature")
	in := f.input(t)
	in.Adapter = ""
	outside := filepath.Join(t.TempDir(), "escaped")
	in.Commands = qc.Commands{Build: []string{"sh", "-c", "echo ok > built.txt"}, Lint: []string{"sh", "-c", "echo x > " + outside}}
	res, err := qc.Run(in)
	if err != nil {
		t.Fatal(err)
	}
	b := step(t, res, "build")
	if b.Sandbox != "landlock" {
		t.Skipf("no Landlock on this kernel (sandbox %q)", b.Sandbox)
	}
	if b.Status != qc.StatusPassed {
		t.Fatalf("build in the cage: %+v", b)
	}
	if _, err := os.Stat(outside); err == nil {
		t.Fatal("a command wrote outside the worktree")
	}
	if step(t, res, "lint").Status != qc.StatusFailed {
		t.Fatalf("a write outside the cage should fail the lint step: %+v", step(t, res, "lint"))
	}
}

func TestANewTestFileThatCoversNoMutantNeedsNoKill(t *testing.T) {
	t.Parallel()
	report := `{"files":{"src/app.ts":{"mutants":[` +
		`{"id":"0","status":"Killed","killedBy":["1"],"coveredBy":["1","3"],"mutatorName":"NumericLiteral","replacement":"0","location":{"start":{"line":1}}}]}},` +
		`"testFiles":{"tests/app/kills.test.ts":{"tests":[{"id":"1","name":"kills"}]},"tests/app/sql.test.ts":{"tests":[{"id":"2","name":"sql"}]},` +
		`"tests/app/idle.test.ts":{"tests":[{"id":"3","name":"idle"}]}}}`
	f := newFixture(t)
	write(t, f.dir, "src/app.ts", "export const a = 2\n")
	write(t, f.dir, "tests/app/kills.test.ts", "it('kills', () => {})\n")
	write(t, f.dir, "tests/app/sql.test.ts", "it('sql', () => {})\n")
	write(t, f.dir, "tests/app/idle.test.ts", "it('idle', () => {})\n")
	commit(t, f.dir, "feature")
	in := f.input(t)
	in.Commands.Mutate = mutateReport(report)
	res, err := qc.Run(in)
	if err != nil {
		t.Fatal(err)
	}
	var blocking []string
	for _, fi := range res.Blocking() {
		blocking = append(blocking, fi.Path)
	}
	if strings.Join(blocking, ",") != "tests/app/idle.test.ts" {
		t.Fatalf("blocking %v: only the test that covers a mutant and kills none is refused", blocking)
	}
}

func TestTheCommentBanAllowsTheDirectivesTheEngineerAllowsAndReadsOnlyItsFileTypes(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	write(t, f.dir, "src/ok.ts", "// eslint-disable-next-line no-console\nexport const a = 2\n")
	write(t, f.dir, "src/page.vue", "<!-- note -->\n<template></template>\n")
	write(t, f.dir, "src/bad.ts", "export const b = 1 // why\n")
	commit(t, f.dir, "feature")
	res, err := qc.Run(f.input(t))
	if err != nil {
		t.Fatal(err)
	}
	blocking := res.Blocking()
	if len(blocking) != 1 || blocking[0].Rule != "comment-ban" || blocking[0].Path != "src/bad.ts" {
		t.Fatalf("blocking %+v", blocking)
	}
}

func TestAModifiedTestFileIsCheckedByMutation(t *testing.T) {
	t.Parallel()
	report := `{"files":{"src/app.ts":{"mutants":[` +
		`{"id":"0","status":"Killed","killedBy":["1"],"coveredBy":["1","2"],"mutatorName":"NumericLiteral","replacement":"0","location":{"start":{"line":1}}}]}},` +
		`"testFiles":{"tests/app/kills.test.ts":{"tests":[{"id":"1","name":"kills"}]},"tests/app/app.test.ts":{"tests":[{"id":"2","name":"works"}]}}}`
	f := newFixture(t)
	write(t, f.dir, "src/app.ts", "export const a = 2\n")
	write(t, f.dir, "tests/app/kills.test.ts", "it('kills', () => {})\n")
	write(t, f.dir, "tests/app/app.test.ts", "it('works', () => {})\nit('weak addition', () => {})\n")
	commit(t, f.dir, "modify existing test")
	in := f.input(t)
	in.Commands.Mutate = mutateReport(report)
	res, err := qc.Run(in)
	if err != nil {
		t.Fatal(err)
	}
	var blocking []string
	for _, fi := range res.Blocking() {
		blocking = append(blocking, fi.Path)
	}
	if strings.Join(blocking, ",") != "tests/app/app.test.ts" {
		t.Fatalf("blocking = %v, want tests/app/app.test.ts", blocking)
	}
	if detail := step(t, res, qc.StepMutation).Detail; !strings.Contains(detail, "2 changed test files checked") {
		t.Fatalf("mutation detail = %q, want changed test files count", detail)
	}
}
