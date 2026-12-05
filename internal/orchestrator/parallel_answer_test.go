package orchestrator

import (
	"os/exec"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/internal/roles/strategist"
)

func testGitRepo(t *testing.T) string {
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

func TestLanesPollResumesPausedLaneWhileSiblingRuns(t *testing.T) {
	prev := laneAnswerPoll
	laneAnswerPoll = 10 * time.Millisecond
	t.Cleanup(func() { laneAnswerPoll = prev })

	home := recordtest.New(t)
	if _, err := home.Create("r-poll", map[string]any{"title": "parallel answer"}); err != nil {
		t.Fatal(err)
	}
	rules, err := strategist.BaseRules()
	if err != nil {
		t.Fatal(err)
	}
	tasks := []strategist.Task{
		{ID: "t1", Type: "feature", Title: "paused lane", Criteria: []string{"R1"}},
		{ID: "t2", Type: "feature", Title: "running lane", Criteria: []string{"R2"}},
	}

	t1Paused := make(chan struct{})
	t1ResumedDone := make(chan struct{})
	t2Started := make(chan struct{})
	releaseT2 := make(chan struct{})
	var t1Calls atomic.Int32

	steps := map[string]StepFunc{}
	for _, name := range append(slices.Clone(Team.Steps), Release) {
		stepName := name
		steps[stepName] = func(c Ctx) (Outcome, error) {
			if stepName == Engineer && c.Lane == "t1" {
				if t1Calls.Add(1) == 1 {
					close(t1Paused)
					return Outcome{Question: "Need input?"}, nil
				}
			}
			if stepName == Merge && c.Lane == "t1" {
				close(t1ResumedDone)
			}
			if stepName == Engineer && c.Lane == "t2" {
				close(t2Started)
				<-releaseT2
			}
			return Outcome{Verdict: record.Pass}, nil
		}
	}

	done := make(chan error, 1)
	go func() {
		done <- Run(Config{
			Home: home, Request: "r-poll", Repo: testGitRepo(t), Staging: "staging",
			FixAttempts: 1, Tokens: 2, Tasks: tasks, Rules: rules,
		}, steps)
	}()

	<-t1Paused
	<-t2Started

	if err := AnswerLane(home, "r-poll", "t1", "Use option A", "ada@example.com"); err != nil {
		t.Fatalf("AnswerLane: %v", err)
	}

	select {
	case <-t1ResumedDone:
	case <-time.After(5 * time.Second):
		close(releaseT2)
		t.Fatal("t1 did not resume and finish while t2 was still running")
	}

	close(releaseT2)
	if err := <-done; err != nil {
		t.Fatalf("Run: %v", err)
	}
}

func TestRunPicksUpLaneAnsweredDuringRelease(t *testing.T) {
	prev := laneAnswerPoll
	laneAnswerPoll = 10 * time.Millisecond
	t.Cleanup(func() { laneAnswerPoll = prev })

	home := recordtest.New(t)
	if _, err := home.Create("r-rel", map[string]any{"title": "answer during release"}); err != nil {
		t.Fatal(err)
	}
	rules, err := strategist.BaseRules()
	if err != nil {
		t.Fatal(err)
	}
	tasks := []strategist.Task{
		{ID: "t1", Type: "feature", Title: "paused lane", Criteria: []string{"R1"}},
		{ID: "t2", Type: "feature", Title: "fast lane", Criteria: []string{"R2"}},
	}

	var t1Calls, releaseCalls atomic.Int32
	steps := map[string]StepFunc{}
	for _, name := range append(slices.Clone(Team.Steps), Release) {
		stepName := name
		steps[stepName] = func(c Ctx) (Outcome, error) {
			if stepName == Engineer && c.Lane == "t1" {
				if t1Calls.Add(1) == 1 {
					return Outcome{Question: "Need input?"}, nil
				}
			}
			if stepName == Release && releaseCalls.Add(1) == 1 {
				if err := AnswerLane(home, "r-rel", "t1", "Go ahead", "ada@example.com"); err != nil {
					return Outcome{}, err
				}
			}
			return Outcome{Verdict: record.Pass}, nil
		}
	}

	if err := Run(Config{
		Home: home, Request: "r-rel", Repo: testGitRepo(t), Staging: "staging",
		FixAttempts: 1, Tokens: 2, Tasks: tasks, Rules: rules,
	}, steps); err != nil {
		t.Fatalf("Run: %v", err)
	}

	if got := t1Calls.Load(); got != 2 {
		t.Fatalf("t1 engineer calls = %d, want 2 (resumed after Release)", got)
	}
}

func TestRunResumesAnsweredLaneWhenSiblingIsParked(t *testing.T) {
	prev := laneAnswerPoll
	laneAnswerPoll = 10 * time.Millisecond
	t.Cleanup(func() { laneAnswerPoll = prev })

	home := recordtest.New(t)
	if _, err := home.Create("r-park", map[string]any{"title": "answer with parked sibling"}); err != nil {
		t.Fatal(err)
	}
	rules, err := strategist.BaseRules()
	if err != nil {
		t.Fatal(err)
	}
	tasks := []strategist.Task{
		{ID: "t1", Type: "feature", Title: "paused lane", Criteria: []string{"R1"}},
		{ID: "t2", Type: "feature", Title: "parked lane", Criteria: []string{"R2"}},
	}

	var t1Calls atomic.Int32
	steps := map[string]StepFunc{}
	for _, name := range append(slices.Clone(Team.Steps), Release) {
		stepName := name
		steps[stepName] = func(c Ctx) (Outcome, error) {
			if stepName == Engineer && c.Lane == "t1" {
				if t1Calls.Add(1) == 1 {
					return Outcome{Question: "Need input?"}, nil
				}
			}
			if stepName == Policy && c.Lane == "t2" {
				if err := AnswerLane(home, "r-park", "t1", "Go ahead", "ada@example.com"); err != nil {
					return Outcome{}, err
				}
				return Outcome{Verdict: record.Blocked, Parked: true}, nil
			}
			return Outcome{Verdict: record.Pass}, nil
		}
	}

	err = Run(Config{
		Home: home, Request: "r-park", Repo: testGitRepo(t), Staging: "staging",
		FixAttempts: 1, Tokens: 2, Tasks: tasks, Rules: rules,
	}, steps)
	if err == nil {
		t.Fatal("expected ErrWaiting for parked t2")
	}
	if got := t1Calls.Load(); got != 2 {
		t.Fatalf("t1 engineer calls = %d, want 2 (resumed despite parked t2)", got)
	}
}
