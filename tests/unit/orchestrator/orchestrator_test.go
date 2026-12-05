package orchestrator_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/mergequeue"
	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/internal/roles/strategist"
)

func gitRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, args := range [][]string{
		{"init", "-q", "-b", "main"},
		{"-c", "user.email=t@t", "-c", "user.name=t", "commit", "-q", "--allow-empty", "-m", "base"},
		{"branch", "staging"},
	} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	return dir
}

type script struct {
	mu       sync.Mutex
	calls    []string
	resumes  map[string][]string
	fail     map[string][]record.Verdict
	split    map[string][]strategist.Task
	distinct bool
}

func (s *script) steps() map[string]orchestrator.StepFunc {
	m := map[string]orchestrator.StepFunc{}
	if s.resumes == nil {
		s.resumes = map[string][]string{}
	}
	for _, name := range append(slices.Clone(orchestrator.Team.Steps), orchestrator.Release) {
		m[name] = func(c orchestrator.Ctx) (orchestrator.Outcome, error) {
			s.mu.Lock()
			defer s.mu.Unlock()
			s.calls = append(s.calls, c.Lane+"/"+name)
			s.resumes[name] = append(s.resumes[name], c.Resume)
			if name == orchestrator.Analyze && len(s.split[c.Lane]) > 0 {
				return orchestrator.Outcome{Verdict: record.Pass, Split: s.split[c.Lane]}, nil
			}
			key := c.Lane + "/" + name
			if q := s.fail[key]; len(q) > 0 {
				s.fail[key] = q[1:]
				id := name + "-x"
				if s.distinct {
					id += "-" + strconv.Itoa(len(s.calls))
				}
				return orchestrator.Outcome{Verdict: q[0], Findings: []record.Finding{{ID: id, Severity: record.Blocking, Message: name + " broke"}}}, nil
			}
			return orchestrator.Outcome{Verdict: record.Pass}, nil
		}
	}
	return m
}

func setup(t *testing.T, tasks ...strategist.Task) (orchestrator.Config, record.Home) {
	t.Helper()
	home := recordtest.New(t)
	if _, err := home.Create("r-1", map[string]any{"title": "bakery"}); err != nil {
		t.Fatal(err)
	}
	if len(tasks) == 0 {
		tasks = []strategist.Task{{ID: "t1", Type: "feature", Title: "feature: posts", Criteria: []string{"R1"}}}
	}
	rules, err := strategist.BaseRules()
	if err != nil {
		t.Fatal(err)
	}
	return orchestrator.Config{Home: home, Request: "r-1", Repo: gitRepo(t), Staging: "staging", FixAttempts: 3, Tokens: 2, Tasks: tasks, Rules: rules}, home
}

func count(calls []string, call string) int {
	n := 0
	for _, c := range calls {
		if c == call {
			n++
		}
	}
	return n
}

func TestAQCFailureSendsTheFindingBackToTheEngineerAsAFixAttempt(t *testing.T) {
	cfg, home := setup(t)
	s := &script{fail: map[string][]record.Verdict{"t1/qc": {record.Fail}}}
	if err := orchestrator.Run(cfg, s.steps()); err != nil {
		t.Fatal(err)
	}
	if count(s.calls, "t1/engineer") != 2 || count(s.calls, "t1/analyze") != 1 {
		t.Fatalf("calls %v: want the Engineer twice and the Analyzer once", s.calls)
	}
	if s.resumes[orchestrator.Engineer][1] == "" {
		t.Fatal("second engineer pass got no findings to fix")
	}
	if p := home.Verify("r-1"); len(p) > 0 {
		t.Fatal(p)
	}
}

func TestTheTeamFlowRunsItsStepsAndSendsQAFindingsToTheDeveloper(t *testing.T) {
	cfg, home := setup(t)
	if _, err := orchestrator.ChooseFlow(home, "r-1", orchestrator.Team.Name); err != nil {
		t.Fatal(err)
	}
	s := &script{fail: map[string][]record.Verdict{"t1/qa": {record.Fail}}}
	if err := orchestrator.Run(cfg, s.steps()); err != nil {
		t.Fatal(err)
	}
	want := []string{"t1/analyze", "t1/engineer", "t1/qa", "t1/engineer", "t1/qa", "t1/merge-policy", "t1/merge", "t1/deploy-dry-run", "release/release"}
	if !slices.Equal(s.calls, want) {
		t.Fatalf("calls %v, want %v", s.calls, want)
	}
	if !strings.Contains(s.resumes[orchestrator.Engineer][1], "qa broke") {
		t.Fatalf("the Developer was not told what QA found: %q", s.resumes[orchestrator.Engineer])
	}
	if f, err := orchestrator.ChooseFlow(home, "r-1", "team"); err != nil || f.Name != orchestrator.Team.Name {
		t.Fatalf("a request keeps the flow it chose: %v (%v)", f.Name, err)
	}
}

func TestAFlowAlwaysUsesTeamEvenAfterPreflightStepStarted(t *testing.T) {
	_, home := setup(t)
	if f, err := orchestrator.ChooseFlow(home, "r-1", ""); err != nil || f.Name != orchestrator.Team.Name {
		t.Fatalf("a new conversation chose %q (%v), want the team", f.Name, err)
	}
	_, withPreflight := setup(t)
	if err := withPreflight.StepStarted("r-1", "preflight", "install-deps"); err != nil {
		t.Fatal(err)
	}
	if f, err := orchestrator.ChooseFlow(withPreflight, "r-1", ""); err != nil || f.Name != orchestrator.Team.Name {
		t.Fatalf("a conversation after preflight chose %q (%v), want team", f.Name, err)
	}
}

func TestAnEngineerSessionOutOfTurnsResumesTheEngineerToContinueItsWork(t *testing.T) {
	cfg, home := setup(t)
	s := &script{}
	steps := s.steps()
	build, capped := steps[orchestrator.Engineer], false
	steps[orchestrator.Engineer] = func(c orchestrator.Ctx) (orchestrator.Outcome, error) {
		out, err := build(c)
		if !capped {
			capped = true
			return orchestrator.Outcome{Verdict: record.Fail, Findings: []record.Finding{{ID: "engineer:session:turn-cap", Severity: record.Blocking,
				Rule: "turn-cap", Message: "the session ran out of turns; its work is still in the worktree"}}}, err
		}
		return out, err
	}
	if err := orchestrator.Run(cfg, steps); err != nil {
		t.Fatal(err)
	}
	if count(s.calls, "t1/engineer") != 2 || count(s.calls, "t1/analyze") != 1 || count(s.calls, "t1/merge") != 1 {
		t.Fatalf("calls %v: want the Engineer resumed once, no new plan, and the lane merged", s.calls)
	}
	if r := s.resumes[orchestrator.Engineer]; !strings.Contains(r[1], "still in the worktree") {
		t.Fatalf("the resumed Engineer was not told about its work: %q", r)
	}
	events, _ := home.Events("r-1")
	if !slices.ContainsFunc(events, func(e record.Event) bool {
		return e.Type == orchestrator.EvSendBack && e.Detail["to"] == orchestrator.Engineer && e.Detail["kind"] == "fix-attempt"
	}) {
		t.Fatal("no fix-attempt send-back to the Engineer was recorded")
	}
}

func TestABlockingReviewFindingRestartsTheLaneAtTheAnalyzerWithTheFinding(t *testing.T) {
	cfg, _ := setup(t)
	s := &script{fail: map[string][]record.Verdict{"t1/code-review": {record.Fail}}}
	if err := orchestrator.Run(cfg, s.steps()); err != nil {
		t.Fatal(err)
	}
	if count(s.calls, "t1/analyze") != 2 || count(s.calls, "t1/code-review") != 2 {
		t.Fatalf("calls %v: want the lane rerun from the Analyzer and reviewed again", s.calls)
	}
	if r := s.resumes[orchestrator.Analyze]; r[0] != "" || !strings.Contains(r[1], "code-review broke") {
		t.Fatalf("the Analyzer's second pass must get the finding: %q", r)
	}
}

func TestTheRequestBlocksWithAProblemWhenRetryTokensRunOut(t *testing.T) {
	cfg, home := setup(t)
	s := &script{fail: map[string][]record.Verdict{"t1/code-review": {record.Fail, record.Fail, record.Fail}}}
	err := orchestrator.Run(cfg, s.steps())
	if !errors.Is(err, orchestrator.ErrBlocked) {
		t.Fatalf("want blocked, got %v", err)
	}
	if got := count(s.calls, "t1/code-review"); got != 3 {
		t.Fatalf("code review ran %d times, want 3 (two tokens spent)", got)
	}
	st, _ := home.Status("r-1")
	if st.State != "blocked" {
		t.Fatalf("status %q, want blocked", st.State)
	}
}

func TestTasksRunInOrderEachInItsOwnLaneAndTheReleaseRunsOnceAtTheEnd(t *testing.T) {
	cfg, home := setup(t,
		strategist.Task{ID: "t1", Type: "feature", Criteria: []string{"R1"}},
		strategist.Task{ID: "t2", Type: "bug", Criteria: []string{"R2"}, DependsOn: []string{"t1"}})
	s := &script{}
	if err := orchestrator.Run(cfg, s.steps()); err != nil {
		t.Fatal(err)
	}
	merge1, analyze2 := slices.Index(s.calls, "t1/merge"), slices.Index(s.calls, "t2/analyze")
	if merge1 < 0 || analyze2 < merge1 || s.calls[len(s.calls)-1] != "release/release" || count(s.calls, "release/release") != 1 {
		t.Fatalf("calls %v: want t1 merged before t2 starts and one release at the end", s.calls)
	}
	events, _ := home.Events("r-1")
	worktrees := map[string]bool{}
	for _, e := range events {
		if e.Type == orchestrator.EvLaneOpen {
			worktrees[e.Detail["worktree"].(string)] = true
		}
	}
	if len(worktrees) != 2 {
		t.Fatalf("want a worktree per lane, got %v", worktrees)
	}
}

func TestAFinishedReleaseRunsAgainOnlyWhenStagingsTreeHasNoStoredChecks(t *testing.T) {
	cfg, _ := setup(t)
	if err := orchestrator.Run(cfg, (&script{}).steps()); err != nil {
		t.Fatal(err)
	}
	stale := false
	cfg.ReleaseStale = func() (bool, error) { return stale, nil }
	again := &script{}
	if err := orchestrator.Run(cfg, again.steps()); err != nil || slices.Contains(again.calls, "release/release") {
		t.Fatalf("calls %v, %v: a release with stored checks must not run again", again.calls, err)
	}
	stale = true
	again = &script{}
	if err := orchestrator.Run(cfg, again.steps()); err != nil || count(again.calls, "release/release") != 1 || slices.Contains(again.calls, "t1/merge") {
		t.Fatalf("calls %v, %v: want only the release step again", again.calls, err)
	}
}

func TestASplitReplacesTheTaskWithItsPartsRunNextAndARestartSkipsWhatFinished(t *testing.T) {
	cfg, _ := setup(t,
		strategist.Task{ID: "t1", Type: "feature", Criteria: []string{"R1", "R2"}},
		strategist.Task{ID: "t2", Type: "bug", Criteria: []string{"R3"}})
	parts, err := strategist.Split(cfg.Tasks[0], []strategist.SplitPart{
		{ID: "one", Title: "one", Criteria: []string{"R1"}},
		{ID: "two", Title: "two", Criteria: []string{"R2"}, DependsOn: []string{"one"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	first := &script{split: map[string][]strategist.Task{"t1": parts}, fail: map[string][]record.Verdict{"t1-2/merge": {record.Blocked}}}
	if err := orchestrator.Run(cfg, first.steps()); !errors.Is(err, orchestrator.ErrBlocked) {
		t.Fatalf("want blocked at t1-2 merge, got %v", err)
	}
	if count(first.calls, "t1/engineer") != 0 || slices.Index(first.calls, "t1-1/merge") > slices.Index(first.calls, "t1-2/analyze") {
		t.Fatalf("calls %v: the split task must not build, and part 1 merges before part 2 starts", first.calls)
	}
	second := &script{}
	if err := orchestrator.Run(cfg, second.steps()); err != nil {
		t.Fatal(err)
	}
	if second.calls[0] != "t1-2/merge" || slices.Contains(second.calls, "t1-1/analyze") || count(append(first.calls, second.calls...), "t2/merge") != 1 {
		t.Fatalf("restart calls %v after %v: want t1-2 from its merge, and t2 merged once across both runs", second.calls, first.calls)
	}
}

func TestAParkedLaneWaitsForItsOKWhileTheOthersMergeAndTheReleaseWaits(t *testing.T) {
	cfg, home := setup(t,
		strategist.Task{ID: "a", Type: "feature", Criteria: []string{"R1"}},
		strategist.Task{ID: "b", Type: "feature", Criteria: []string{"R2"}})
	first := &script{}
	steps := first.steps()
	steps[orchestrator.Policy] = func(c orchestrator.Ctx) (orchestrator.Outcome, error) {
		if c.Lane == "a" {
			return orchestrator.Outcome{Parked: true, Findings: []record.Finding{{ID: "policy-auth", Severity: record.Blocking, Message: "auth needs an OK"}}}, nil
		}
		return orchestrator.Outcome{Verdict: record.Pass}, nil
	}
	err := orchestrator.Run(cfg, steps)
	if !errors.Is(err, orchestrator.ErrWaiting) || !slices.Contains(first.calls, "b/merge") || slices.Contains(first.calls, "a/merge") ||
		slices.Contains(first.calls, "release/release") {
		t.Fatalf("err %v, calls %v: b merges, a waits, no release", err, first.calls)
	}
	second := &script{}
	if err := orchestrator.Run(cfg, second.steps()); err != nil {
		t.Fatal(err)
	}
	if second.calls[0] != "a/merge-policy" || slices.Contains(second.calls, "a/code-review") || second.calls[len(second.calls)-1] != "release/release" {
		t.Fatalf("calls %v: a resumes at its merge policy, then the release", second.calls)
	}
	events, _ := home.Events("r-1")
	if !slices.ContainsFunc(events, func(e record.Event) bool { return e.Type == orchestrator.EvParked && e.Lane == "a" }) {
		t.Fatal("no lane-parked event for a")
	}
}

func TestARestartResumesAfterTheLastFinishedStep(t *testing.T) {
	cfg, _ := setup(t)
	first := &script{fail: map[string][]record.Verdict{"t1/merge": {record.Blocked}}}
	if err := orchestrator.Run(cfg, first.steps()); !errors.Is(err, orchestrator.ErrBlocked) {
		t.Fatalf("want blocked at merge, got %v", err)
	}
	second := &script{}
	if err := orchestrator.Run(cfg, second.steps()); err != nil {
		t.Fatal(err)
	}
	if second.calls[0] != "t1/merge" {
		t.Fatalf("restart began at %s, want merge: %v", second.calls[0], second.calls)
	}
}

func TestARestartOnAMachineWithoutTheLaneWorktreeChecksTheLaneOutAgain(t *testing.T) {
	cfg, _ := setup(t)
	first := &script{fail: map[string][]record.Verdict{"t1/engineer": {record.Blocked}}}
	if err := orchestrator.Run(cfg, first.steps()); !errors.Is(err, orchestrator.ErrBlocked) {
		t.Fatalf("want blocked at engineer, got %v", err)
	}
	wt := filepath.Join(cfg.Home.Dir, "worktrees", "r-1@t1")
	if err := os.RemoveAll(wt); err != nil {
		t.Fatal(err)
	}
	second := &script{}
	if err := orchestrator.Run(cfg, second.steps()); err != nil {
		t.Fatal(err)
	}
	if second.calls[0] != "t1/engineer" {
		t.Fatalf("restart began at %s, want engineer: %v", second.calls[0], second.calls)
	}
}

func TestAPersonsAnswerReopensAPausedLaneAndItsDependents(t *testing.T) {
	cfg, home := setup(t,
		strategist.Task{ID: "t1", Type: "feature", Criteria: []string{"R1"}},
		strategist.Task{ID: "t2", Type: "feature", Criteria: []string{"R2"}, DependsOn: []string{"t1"}})
	cfg.FixAttempts = 1
	first := &script{distinct: true, fail: map[string][]record.Verdict{"t1/qc": {record.Fail, record.Fail}}}
	if err := orchestrator.Run(cfg, first.steps()); !errors.Is(err, orchestrator.ErrBlocked) {
		t.Fatalf("want every task paused, got %v", err)
	}
	paused, err := orchestrator.Paused(home, "r-1")
	if err != nil || len(paused) != 2 || !strings.Contains(paused["t2"], "depends on t1") {
		t.Fatalf("paused before the answer: %v %v", paused, err)
	}
	if err := orchestrator.Answer(home, "r-1", "The sandbox is fixed; run the checks again.", ""); err != nil {
		t.Fatal(err)
	}
	if paused, err := orchestrator.Paused(home, "r-1"); err != nil || len(paused) != 0 {
		t.Fatalf("paused after the answer: %v %v", paused, err)
	}
	second := &script{distinct: true, fail: map[string][]record.Verdict{"t1/qc": {record.Fail}}}
	if err := orchestrator.Run(cfg, second.steps()); err != nil {
		t.Fatalf("after the answer the lanes must finish (one fresh fix attempt), got %v", err)
	}
	if !slices.Contains(second.calls, "t1/merge") || !slices.Contains(second.calls, "t2/merge") {
		t.Fatalf("calls %v: t1 and then t2 must merge", second.calls)
	}
}

func lastAnswer(t *testing.T, home record.Home) map[string]any {
	t.Helper()
	events, err := home.Events("r-1")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range slices.Backward(events) {
		if e.Type == record.EvAnswer {
			return e.Detail
		}
	}
	t.Fatal("no answer event")
	return nil
}

func TestAnAnswerToTheEngineersQuestionReachesTheNextEngineerPass(t *testing.T) {
	cfg, home := setup(t)
	first := &script{fail: map[string][]record.Verdict{"t1/engineer": {record.Blocked}}}
	if err := orchestrator.Run(cfg, first.steps()); !errors.Is(err, orchestrator.ErrBlocked) {
		t.Fatalf("want blocked at engineer, got %v", err)
	}
	if err := orchestrator.Answer(home, "r-1", "run axe-core outside the unit tests", ""); err != nil {
		t.Fatal(err)
	}
	if by, ok := lastAnswer(t, home)["by"]; ok {
		t.Errorf("a person's answer records by %v", by)
	}
	second := &script{}
	if err := orchestrator.Run(cfg, second.steps()); err != nil {
		t.Fatal(err)
	}
	if second.calls[0] != "t1/engineer" || !strings.Contains(second.resumes[orchestrator.Engineer][0], "run axe-core outside the unit tests") {
		t.Fatalf("engineer pass after the answer: calls %v, resume %q", second.calls, second.resumes)
	}
}

func TestAnAnswerToAFindingReachesTheLaneThatWasSentBack(t *testing.T) {
	cfg, home := setup(t)
	s := &script{fail: map[string][]record.Verdict{"t1/qc": {record.Fail}}}
	steps := s.steps()
	pass := steps[orchestrator.Engineer]
	engineerRuns := 0
	steps[orchestrator.Engineer] = func(c orchestrator.Ctx) (orchestrator.Outcome, error) {
		if engineerRuns++; engineerRuns == 2 {
			return orchestrator.Outcome{}, errors.New("the run was stopped")
		}
		return pass(c)
	}
	if err := orchestrator.Run(cfg, steps); err == nil {
		t.Fatal("want the stopped run's error")
	}
	if err := orchestrator.Answer(home, "r-1", "that test belongs to the starter template; it is gone from staging", "observer"); err != nil {
		t.Fatal(err)
	}
	if by := lastAnswer(t, home)["by"]; by != "observer" {
		t.Errorf("the Observer's answer records by %v", by)
	}
	second := &script{}
	if err := orchestrator.Run(cfg, second.steps()); err != nil {
		t.Fatal(err)
	}
	if second.calls[0] != "t1/engineer" || !strings.Contains(second.resumes[orchestrator.Engineer][0], "it is gone from staging") {
		t.Fatalf("engineer pass after the answer: calls %v, resume %q", second.calls, second.resumes)
	}
}

func TestALaneThatMergedALaterStagingIsMeasuredFromIt(t *testing.T) {
	cfg, _ := setup(t)
	first := &script{fail: map[string][]record.Verdict{"t1/engineer": {record.Blocked}}}
	if err := orchestrator.Run(cfg, first.steps()); !errors.Is(err, orchestrator.ErrBlocked) {
		t.Fatalf("want blocked at engineer, got %v", err)
	}
	git := func(dir string, args ...string) string {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.email=t@t", "-c", "user.name=t"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	opened := git(cfg.Repo, "rev-parse", "staging")
	git(cfg.Repo, "commit", "-q", "--allow-empty", "-m", "an unrelated merge")
	git(cfg.Repo, "branch", "-f", "staging", "HEAD")
	baseOf := func() string {
		var got string
		steps := (&script{}).steps()
		engineer := steps[orchestrator.Engineer]
		steps[orchestrator.Engineer] = func(c orchestrator.Ctx) (orchestrator.Outcome, error) {
			got = c.Base
			return engineer(c)
		}
		if err := orchestrator.Run(cfg, steps); err != nil && !errors.Is(err, orchestrator.ErrBlocked) {
			t.Fatal(err)
		}
		return got
	}
	if got := baseOf(); got != opened {
		t.Fatalf("staging moved without a merge: lane base %s, want the recorded %s", got, opened)
	}

	cfg2, _ := setup(t)
	if err := orchestrator.Run(cfg2, (&script{fail: map[string][]record.Verdict{"t1/engineer": {record.Blocked}}}).steps()); !errors.Is(err, orchestrator.ErrBlocked) {
		t.Fatalf("want blocked at engineer, got %v", err)
	}
	wt := filepath.Join(cfg2.Home.Dir, "worktrees", "r-1@t1")
	git(cfg2.Repo, "commit", "-q", "--allow-empty", "-m", "the answer")
	git(cfg2.Repo, "branch", "-f", "staging", "HEAD")
	answer := git(cfg2.Repo, "rev-parse", "staging")
	git(wt, "merge", "-q", "--no-edit", "staging")
	cfg = cfg2
	if got := baseOf(); got != answer {
		t.Fatalf("lane merged staging: base %s, want the staging commit it merged %s", got, answer)
	}
}

func TestALaneThatRebasesOnAMergeConflictIsMeasuredFromNewStaging(t *testing.T) {
	t.Parallel()
	cfg, _ := setup(t)
	git := func(dir string, args ...string) string {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.email=t@t", "-c", "user.name=t"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	opened := git(cfg.Repo, "rev-parse", "staging")
	var newStaging string
	var qcBases []string
	steps := (&script{}).steps()
	engineer, qc, merge := steps[orchestrator.Engineer], steps[orchestrator.QC], steps[orchestrator.Merge]
	steps[orchestrator.Engineer] = func(c orchestrator.Ctx) (orchestrator.Outcome, error) {
		if c.Resume == "" {
			git(c.Worktree, "commit", "-q", "--allow-empty", "-m", "lane work")
		} else {
			git(c.Worktree, "rebase", "-q", cfg.Staging)
		}
		return engineer(c)
	}
	steps[orchestrator.QC] = func(c orchestrator.Ctx) (orchestrator.Outcome, error) {
		qcBases = append(qcBases, c.Base)
		return qc(c)
	}
	steps[orchestrator.Merge] = func(c orchestrator.Ctx) (orchestrator.Outcome, error) {
		if newStaging == "" {
			git(cfg.Repo, "commit", "-q", "--allow-empty", "-m", "other lane landed")
			git(cfg.Repo, "branch", "-f", "staging", "HEAD")
			newStaging = git(cfg.Repo, "rev-parse", "staging")
			return orchestrator.Outcome{Verdict: record.Fail, Conflict: true,
				Findings: []record.Finding{{ID: "conflict", Severity: record.Blocking, Message: "conflict"}}}, nil
		}
		return merge(c)
	}
	if err := orchestrator.Run(cfg, steps); err != nil {
		t.Fatal(err)
	}
	if len(qcBases) != 2 || qcBases[0] != opened || qcBases[1] != newStaging {
		t.Fatalf("qc bases = %v, want [%s, %s]", qcBases, opened, newStaging)
	}
}

func sendBacks(t *testing.T, home record.Home) []record.Event {
	t.Helper()
	events, err := home.Events("r-1")
	if err != nil {
		t.Fatal(err)
	}
	var out []record.Event
	for _, e := range events {
		if e.Type == orchestrator.EvSendBack {
			out = append(out, e)
		}
	}
	return out
}

func TestTheSameFindingTwiceCostsNoSecondTokenAndAsksForADifferentApproach(t *testing.T) {
	cfg, home := setup(t)
	s := &script{fail: map[string][]record.Verdict{"t1/code-review": {record.Fail, record.Fail}}}
	if err := orchestrator.Run(cfg, s.steps()); err != nil {
		t.Fatal(err)
	}
	backs := sendBacks(t, home)
	if len(backs) != 2 || backs[0].Detail["free"] != false || backs[1].Detail["free"] != true || backs[0].Detail["hash"] != backs[1].Detail["hash"] {
		t.Fatalf("send-backs %+v", backs)
	}
	if r := s.resumes[orchestrator.Analyze]; len(r) != 3 || !strings.Contains(r[2], "Plan a different approach") {
		t.Fatalf("the third Analyzer pass must be told to change approach: %q", r)
	}
}

func TestTokensArePooledAndOnlyTheTaskThatEmptiesThePoolPauses(t *testing.T) {
	cfg, home := setup(t,
		strategist.Task{ID: "t1", Type: "feature", Criteria: []string{"R1"}},
		strategist.Task{ID: "t2", Type: "bug", Criteria: []string{"B1"}, DependsOn: []string{"t1"}},
		strategist.Task{ID: "t3", Type: "bug", Criteria: []string{"B2"}, DependsOn: []string{"t2"}})
	cfg.Tokens = 1
	s := &script{distinct: true, fail: map[string][]record.Verdict{
		"t1/code-review": {record.Fail, record.Fail, record.Fail},
		"t2/code-review": {record.Fail},
	}}
	if err := orchestrator.Run(cfg, s.steps()); err != nil {
		t.Fatalf("the request must release the task that finished: %v", err)
	}
	if count(s.calls, "t1/merge") != 1 || slices.Contains(s.calls, "t2/merge") || slices.Contains(s.calls, "t3/analyze") || !slices.Contains(s.calls, "release/release") {
		t.Fatalf("calls %v: t1 spends the pool's 3 tokens and merges; t2 pauses; t3 waits on t2; the release opens", s.calls)
	}
	paused, err := orchestrator.Paused(home, "r-1")
	if err != nil || len(paused) != 2 || !strings.Contains(paused["t2"], "retry tokens are used up") || !strings.Contains(paused["t3"], "depends on t2") {
		t.Fatalf("paused %v %v", paused, err)
	}
}

func TestASizeCapSplitCostsNoRetryToken(t *testing.T) {
	cfg, home := setup(t)
	cfg.Tokens = 0
	s := &script{}
	steps := s.steps()
	engineer, failed := steps[orchestrator.Engineer], false
	steps[orchestrator.Engineer] = func(c orchestrator.Ctx) (orchestrator.Outcome, error) {
		if !failed {
			failed = true
			return orchestrator.Outcome{Verdict: record.Fail, Findings: []record.Finding{{ID: "cap", Severity: record.Blocking, Rule: "diff-cap",
				Message: "the diff is 417 changed lines, over the cap of 400"}}}, nil
		}
		return engineer(c)
	}
	if err := orchestrator.Run(cfg, steps); err != nil {
		t.Fatalf("a split must not need a token: %v", err)
	}
	backs := sendBacks(t, home)
	if len(backs) != 1 || backs[0].Detail["to"] != orchestrator.Analyze || backs[0].Detail["free"] != true || backs[0].Detail["size_cap"] != true {
		t.Fatalf("send-backs %+v", backs)
	}
	if strings.Contains(s.resumes[orchestrator.Analyze][1], "came back") {
		t.Fatal("a split is not a repeat")
	}
}

func TestTheStrategistAgentRoutesAFindingNoRuleCoversAndARepeat(t *testing.T) {
	cfg, home := setup(t)
	var routed []orchestrator.StrategistCall
	cfg.Rules.Rules = slices.DeleteFunc(slices.Clone(cfg.Rules.Rules), func(r strategist.Rule) bool { return r.FoundBy == "red-team" })
	cfg.Strategist = func(call orchestrator.StrategistCall) (orchestrator.StrategistChoice, error) {
		routed = append(routed, call)
		if call.Repeat {
			return orchestrator.StrategistChoice{Route: strategist.ToAnalyzer, Guidance: "Keep drafts out of the query, not the template.", Reason: "the fix moved the bug"}, nil
		}
		return orchestrator.StrategistChoice{Route: strategist.ToEngineer, Guidance: "Escape the comment body before it is stored.", Reason: "a missed case on a sound plan"}, nil
	}
	s := &script{fail: map[string][]record.Verdict{"t1/red-team": {record.Fail}, "t1/code-review": {record.Fail, record.Fail}}}
	if err := orchestrator.Run(cfg, s.steps()); err != nil {
		t.Fatal(err)
	}
	if len(routed) != 2 || routed[0].Step != orchestrator.RedTeam || routed[0].Repeat || routed[1].Step != orchestrator.CodeReview || !routed[1].Repeat {
		t.Fatalf("the agent was asked %+v: want the unmatched red-team finding, then the review finding that came back", routed)
	}
	backs := sendBacks(t, home)
	if len(backs) != 3 || backs[0].Detail["kind"] != "fix-attempt" || backs[0].Detail["strategist"] != "a missed case on a sound plan" ||
		!strings.Contains(backs[0].Detail["resume"].(string), "Escape the comment body") {
		t.Fatalf("send-backs %+v", backs)
	}
	if !strings.Contains(backs[2].Detail["resume"].(string), "Keep drafts out of the query") {
		t.Fatalf("the repeat's guidance is not passed on: %v", backs[2].Detail["resume"])
	}
}

func TestALaneWhoseWorktreeWasAddedButNeverLoggedOpensAgain(t *testing.T) {
	t.Parallel()
	cfg, home := setup(t)
	wt := filepath.Join(home.Dir, "worktrees", "r-1@t1")
	if err := os.MkdirAll(filepath.Dir(wt), 0o700); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", cfg.Repo, "worktree", "add", "-q", "-b", "t12/r-1/t1", wt, "staging").CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	s := &script{}
	if err := orchestrator.Run(cfg, s.steps()); err != nil {
		t.Fatalf("a half-opened lane must open again: %v", err)
	}
	if count(s.calls, "t1/merge") != 1 {
		t.Fatalf("calls %v", s.calls)
	}
}

func TestIndependentSplitPartsRunInParallelAndADependentSplitPartWaits(t *testing.T) {
	t.Parallel()
	cfg, _ := setup(t,
		strategist.Task{ID: "t1", Type: "feature", Criteria: []string{"R1", "R2", "R3"}},
		strategist.Task{ID: "t2", Type: "feature", Criteria: []string{"R4"}, DependsOn: []string{"t1"}})
	parts, err := strategist.Split(cfg.Tasks[0], []strategist.SplitPart{
		{ID: "base", Title: "base", Criteria: []string{"R1"}},
		{ID: "left", Title: "left", Criteria: []string{"R2"}, DependsOn: []string{"base"}},
		{ID: "right", Title: "right", Criteria: []string{"R3"}, DependsOn: []string{"base"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	s := &script{split: map[string][]strategist.Task{"t1": parts}}
	steps := s.steps()
	both := barrier(t, 2)
	analyze := steps[orchestrator.Analyze]
	steps[orchestrator.Analyze] = func(c orchestrator.Ctx) (orchestrator.Outcome, error) {
		if c.Lane == "t1-2" || c.Lane == "t1-3" {
			both()
		}
		return analyze(c)
	}
	if err := orchestrator.Run(cfg, steps); err != nil {
		t.Fatal(err)
	}
	m1 := slices.Index(s.calls, "t1-1/merge")
	a2 := slices.Index(s.calls, "t1-2/analyze")
	a3 := slices.Index(s.calls, "t1-3/analyze")
	m2 := slices.Index(s.calls, "t1-2/merge")
	m3 := slices.Index(s.calls, "t1-3/merge")
	t2a := slices.Index(s.calls, "t2/analyze")
	if m1 < 0 || a2 <= m1 || a3 <= m1 || t2a <= m2 || t2a <= m3 || s.calls[len(s.calls)-1] != "release/release" {
		t.Fatalf("calls %v: t1-2 and t1-3 start after t1-1 merges, and t2 starts after both merge", s.calls)
	}
}

func TestParallelMergeConflictSyncsWorktreeSoEngineerResolvesWithoutGit(t *testing.T) {
	t.Parallel()
	cfg, home := setup(t,
		strategist.Task{ID: "a", Type: "feature", Criteria: []string{"R1"}},
		strategist.Task{ID: "b", Type: "feature", Criteria: []string{"R2"}})
	git := func(dir string, args ...string) string {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.email=t@t", "-c", "user.name=t"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	if err := os.WriteFile(filepath.Join(cfg.Repo, "app.txt"), []byte("header\ninitial\nfooter\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(cfg.Repo, "add", "app.txt")
	git(cfg.Repo, "commit", "-q", "-m", "seed app")
	git(cfg.Repo, "branch", "-f", "staging", "HEAD")

	s := &script{}
	steps := s.steps()
	both := barrier(t, 2)
	var mu sync.Mutex
	var bResume, bBaseAfterSync string
	var sawMarkers bool
	var mergedCommitA string

	engineer, merge := steps[orchestrator.Engineer], steps[orchestrator.Merge]
	steps[orchestrator.Analyze] = func(c orchestrator.Ctx) (orchestrator.Outcome, error) {
		both()
		return s.steps()[orchestrator.Analyze](c)
	}
	steps[orchestrator.Engineer] = func(c orchestrator.Ctx) (orchestrator.Outcome, error) {
		out, err := engineer(c)
		if err != nil {
			return out, err
		}
		switch c.Lane {
		case "a":
			if err := os.WriteFile(filepath.Join(c.Worktree, "app.txt"), []byte("header\nfrom-a\nfooter\n"), 0o644); err != nil {
				return out, err
			}
		case "b":
			mu.Lock()
			if c.Resume != "" {
				bResume = c.Resume
				bBaseAfterSync = c.Base
			}
			mu.Unlock()
			raw, _ := os.ReadFile(filepath.Join(c.Worktree, "app.txt"))
			if c.Resume == "" {
				if err := os.WriteFile(filepath.Join(c.Worktree, "app.txt"), []byte("header\nfrom-b\nfooter\n"), 0o644); err != nil {
					return out, err
				}
			} else {
				if strings.Contains(string(raw), "<<<<<<<") && strings.Contains(string(raw), ">>>>>>>") {
					mu.Lock()
					sawMarkers = true
					mu.Unlock()
				}
				if err := os.WriteFile(filepath.Join(c.Worktree, "app.txt"), []byte("header\nfrom-a\nfrom-b\nfooter\n"), 0o644); err != nil {
					return out, err
				}
			}
		}
		tree := gitio.Tree{Dir: c.Worktree}
		cand, cerr := tree.CommitAll("work " + c.Lane)
		if cerr != nil {
			return out, cerr
		}
		if merr := tree.MoveBranchTo(cand); merr != nil {
			return out, merr
		}
		return out, nil
	}
	aMerged := make(chan struct{})
	steps[orchestrator.Merge] = func(c orchestrator.Ctx) (orchestrator.Outcome, error) {
		if c.Lane == "b" {
			<-aMerged
		}
		if _, err := merge(c); err != nil {
			return orchestrator.Outcome{}, err
		}
		r, err := mergequeue.Merge(mergequeue.Input{
			Home: home, Request: c.Request, Lane: c.Lane, Repo: cfg.Repo, Branch: c.Branch, Staging: cfg.Staging, Base: c.Base,
			Recheck: func(string, string) (mergequeue.Outcome, error) {
				return mergequeue.Outcome{Pass: true, Summary: "ok"}, nil
			},
		})
		if err != nil {
			return orchestrator.Outcome{}, err
		}
		switch r.Status {
		case mergequeue.Merged, mergequeue.AlreadyMerged:
			if c.Lane == "a" {
				mu.Lock()
				mergedCommitA = r.Commit
				mu.Unlock()
				close(aMerged)
			}
			return orchestrator.Outcome{Verdict: record.Pass}, nil
		case mergequeue.Conflict:
			return orchestrator.Outcome{Verdict: record.Fail, Conflict: true,
				Findings: []record.Finding{{ID: "merge-conflict", Severity: record.Blocking, Message: "conflict in app.txt"}}}, nil
		default:
			return orchestrator.Outcome{Verdict: record.Fail, Findings: r.Outcome.Findings}, nil
		}
	}
	if err := orchestrator.Run(cfg, steps); err != nil {
		t.Fatal(err)
	}
	if !sawMarkers {
		t.Fatal("expected lane b Engineer to see conflict markers on disk after SyncOntoStaging")
	}
	if !strings.Contains(bResume, "without running git commands") || strings.Contains(bResume, "Rebase onto") {
		t.Fatalf("unexpected conflict resume prompt: %q", bResume)
	}
	if bBaseAfterSync == "" || bBaseAfterSync != mergedCommitA {
		t.Fatalf("lane b Base after sync = %q, want staging commit %q", bBaseAfterSync, mergedCommitA)
	}
	finalApp := git(cfg.Repo, "show", "staging:app.txt")
	if !strings.Contains(finalApp, "from-a") || !strings.Contains(finalApp, "from-b") {
		t.Fatalf("staging:app.txt lost work after resolution:\n%s", finalApp)
	}
}

func TestMergeRecheckFailureSyncsWorktreeOntoNewStaging(t *testing.T) {
	t.Parallel()
	cfg, _ := setup(t, strategist.Task{ID: "t1", Type: "feature", Criteria: []string{"R1"}})
	git := func(dir string, args ...string) string {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.email=t@t", "-c", "user.name=t"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	s := &script{}
	steps := s.steps()
	var stagingTip, resumePrompt, baseOnRetry string
	var sawSibling bool
	retried := false

	engineer, merge := steps[orchestrator.Engineer], steps[orchestrator.Merge]
	steps[orchestrator.Engineer] = func(c orchestrator.Ctx) (orchestrator.Outcome, error) {
		out, err := engineer(c)
		if err != nil {
			return out, err
		}
		if c.Resume != "" {
			resumePrompt = c.Resume
			baseOnRetry = c.Base
			if _, statErr := os.Stat(filepath.Join(c.Worktree, "sibling.txt")); statErr == nil {
				sawSibling = true
			}
		}
		if err := os.WriteFile(filepath.Join(c.Worktree, "lane.txt"), []byte("lane work "+c.Resume), 0o644); err != nil {
			return out, err
		}
		tree := gitio.Tree{Dir: c.Worktree}
		cand, cerr := tree.CommitAll("lane work")
		if cerr != nil {
			return out, cerr
		}
		if merr := tree.MoveBranchTo(cand); merr != nil {
			return out, merr
		}
		return out, nil
	}
	steps[orchestrator.Merge] = func(c orchestrator.Ctx) (orchestrator.Outcome, error) {
		if _, err := merge(c); err != nil {
			return orchestrator.Outcome{}, err
		}
		if !retried {
			retried = true
			if err := os.WriteFile(filepath.Join(cfg.Repo, "sibling.txt"), []byte("sibling content"), 0o644); err != nil {
				return orchestrator.Outcome{}, err
			}
			git(cfg.Repo, "add", "sibling.txt")
			git(cfg.Repo, "commit", "-q", "-m", "sibling merged")
			git(cfg.Repo, "branch", "-f", "staging", "HEAD")
			stagingTip = git(cfg.Repo, "rev-parse", "staging")
			return orchestrator.Outcome{Verdict: record.Fail,
				Findings: []record.Finding{{ID: "recheck-failed", Severity: record.Blocking, Message: "combined tree build failed"}}}, nil
		}
		return orchestrator.Outcome{Verdict: record.Pass}, nil
	}
	if err := orchestrator.Run(cfg, steps); err != nil {
		t.Fatal(err)
	}
	if !sawSibling {
		t.Fatal("expected synced worktree to contain sibling.txt from updated staging")
	}
	if !strings.Contains(resumePrompt, "Merge recheck failed") || !strings.Contains(resumePrompt, "without running git commands") {
		t.Fatalf("unexpected recheck resume prompt: %q", resumePrompt)
	}
	if baseOnRetry != stagingTip {
		t.Fatalf("baseOnRetry=%q, want %q", baseOnRetry, stagingTip)
	}
}

func TestCrashRecoveryAroundSyncOntoStagingPreservesLaneWork(t *testing.T) {
	t.Parallel()
	cfg, home := setup(t, strategist.Task{ID: "t1", Type: "feature", Criteria: []string{"R1"}})
	git := func(dir string, args ...string) string {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.email=t@t", "-c", "user.name=t"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	if err := os.WriteFile(filepath.Join(cfg.Repo, "app.txt"), []byte("line1\nbase\nline3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(cfg.Repo, "add", "app.txt")
	git(cfg.Repo, "commit", "-q", "-m", "seed app")
	git(cfg.Repo, "branch", "-f", "staging", "HEAD")

	if err := orchestrator.QueueTasks(home, cfg.Request, cfg.Tasks); err != nil {
		t.Fatal(err)
	}
	if err := orchestrator.QueueTasks(home, cfg.Request, []strategist.Task{{ID: "ignored", Type: "feature"}}); err != nil {
		t.Fatal(err)
	}
	queued, err := orchestrator.Tasks(home, cfg.Request)
	if err != nil || len(queued) != 1 || queued[0].ID != "t1" {
		t.Fatalf("QueueTasks must be idempotent: queued=%+v err=%v", queued, err)
	}

	s1 := &script{}
	steps1 := s1.steps()
	firstEngineer := true
	steps1[orchestrator.Engineer] = func(c orchestrator.Ctx) (orchestrator.Outcome, error) {
		if len(c.Tasks) != 1 || c.Tasks[0].ID != "t1" {
			t.Fatalf("expected Ctx.Tasks populated, got %+v", c.Tasks)
		}
		if firstEngineer {
			firstEngineer = false
			if err := os.WriteFile(filepath.Join(c.Worktree, "app.txt"), []byte("line1\nlane-work\nline3\n"), 0o644); err != nil {
				return orchestrator.Outcome{}, err
			}
			tree := gitio.Tree{Dir: c.Worktree}
			cand, cerr := tree.CommitAll("lane work")
			if cerr != nil {
				return orchestrator.Outcome{}, cerr
			}
			if merr := tree.MoveBranchTo(cand); merr != nil {
				return orchestrator.Outcome{}, merr
			}
			return orchestrator.Outcome{Verdict: record.Pass}, nil
		}
		return orchestrator.Outcome{}, errors.New("simulated crash after SyncOntoStaging")
	}
	steps1[orchestrator.Merge] = func(c orchestrator.Ctx) (orchestrator.Outcome, error) {
		if err := os.WriteFile(filepath.Join(cfg.Repo, "app.txt"), []byte("line1\nstaging-v1\nline3\n"), 0o644); err != nil {
			return orchestrator.Outcome{}, err
		}
		git(cfg.Repo, "add", "app.txt")
		git(cfg.Repo, "commit", "-q", "-m", "staging conflict")
		git(cfg.Repo, "branch", "-f", "staging", "HEAD")
		return orchestrator.Outcome{Verdict: record.Fail, Conflict: true,
			Findings: []record.Finding{{ID: "merge-conflict", Severity: record.Blocking, Message: "conflict in app.txt"}}}, nil
	}
	err = orchestrator.Run(cfg, steps1)
	if err == nil || !errors.Is(err, orchestrator.ErrBlocked) {
		t.Fatalf("expected blocked error from simulated crash, got %v", err)
	}

	if err := os.WriteFile(filepath.Join(cfg.Repo, "later.txt"), []byte("later staging move\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(cfg.Repo, "add", "later.txt")
	git(cfg.Repo, "commit", "-q", "-m", "staging v2")
	git(cfg.Repo, "branch", "-f", "staging", "HEAD")

	s2 := &script{}
	steps2 := s2.steps()
	var resumedWithMarkers bool
	var resolvedBase string
	steps2[orchestrator.Engineer] = func(c orchestrator.Ctx) (orchestrator.Outcome, error) {
		raw, rerr := os.ReadFile(filepath.Join(c.Worktree, "app.txt"))
		if rerr == nil && strings.Contains(string(raw), "<<<<<<<") && strings.Contains(string(raw), "lane-work") {
			resumedWithMarkers = true
		}
		resolvedBase = c.Base
		if err := os.WriteFile(filepath.Join(c.Worktree, "app.txt"), []byte("line1\nstaging-v1\nlane-work\nline3\n"), 0o644); err != nil {
			return orchestrator.Outcome{}, err
		}
		tree := gitio.Tree{Dir: c.Worktree}
		cand, cerr := tree.CommitAll("resolved")
		if cerr != nil {
			return orchestrator.Outcome{}, cerr
		}
		if merr := tree.MoveBranchTo(cand); merr != nil {
			return orchestrator.Outcome{}, merr
		}
		return orchestrator.Outcome{Verdict: record.Pass}, nil
	}
	if err := orchestrator.Run(cfg, steps2); err != nil {
		t.Fatalf("resume failed: %v", err)
	}
	if !resumedWithMarkers {
		t.Fatal("resume wiped uncommitted conflict markers from worktree")
	}
	if resolvedBase == "" {
		t.Fatal("expected resolvedBase set via AdvanceBase on resume")
	}
}

func TestMaxSprintRunsOnlyUpToCheckpointAndSkipsRelease(t *testing.T) {
	cfg, home := setup(t,
		strategist.Task{ID: "t1", Type: "feature", Title: "feature: base", Criteria: []string{"R1"}, Sprint: 1},
		strategist.Task{ID: "t2", Type: "feature", Title: "feature: dashboard", Criteria: []string{"R2"}, DependsOn: []string{"t1"}, Sprint: 2},
	)
	if err := orchestrator.QueueTasks(home, cfg.Request, cfg.Tasks); err != nil {
		t.Fatal(err)
	}
	queued, err := orchestrator.Tasks(home, cfg.Request)
	if err != nil {
		t.Fatal(err)
	}
	if len(queued) != 2 || queued[0].Sprint != 1 || queued[1].Sprint != 2 {
		t.Fatalf("taskDetail/taskFrom failed to round-trip sprint: %+v", queued)
	}

	s1 := &script{}
	cfg.MaxSprint = 1
	if err := orchestrator.Run(cfg, s1.steps()); err != nil {
		t.Fatalf("sprint 1 run: %v", err)
	}
	if count(s1.calls, "t1/merge") != 1 || count(s1.calls, "t2/analyze") != 0 || count(s1.calls, "release/release") != 0 {
		t.Fatalf("sprint 1 calls = %v; want t1 finished, t2 deferred, release skipped", s1.calls)
	}

	s2 := &script{}
	cfg.MaxSprint = 2
	if err := orchestrator.Run(cfg, s2.steps()); err != nil {
		t.Fatalf("sprint 2 run: %v", err)
	}
	if count(s2.calls, "t1/analyze") != 0 || count(s2.calls, "t2/merge") != 1 || count(s2.calls, "release/release") != 1 {
		t.Fatalf("sprint 2 calls = %v; want t2 finished and release executed", s2.calls)
	}
}
