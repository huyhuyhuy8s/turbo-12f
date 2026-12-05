package rollup_test

import (
	"slices"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/mergepolicy"
	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/rollup"
)

func TestFlowGraphPreStagesFollowConversationAndBootstrap(t *testing.T) {
	t.Parallel()
	h := openHome(t)
	if _, err := h.Create("r-1", map[string]any{"title": "Bakery blog"}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Append("r-1", record.Event{Role: "context-creator", Type: record.EvInput, Detail: map[string]any{"text": "A blog"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Append("r-1", record.Event{Role: "context-creator", Type: record.EvQuestion, Detail: map[string]any{"question": "Name?"}}); err != nil {
		t.Fatal(err)
	}
	g, err := rollup.GraphOf(h, "r-1", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Pre) != 3 || g.Pre[0].Status != rollup.NodeParked || g.Pre[1].Status != rollup.NodeParked || g.Pre[2].Status != rollup.NodePending {
		t.Fatalf("open question pre stages: %+v", g.Pre)
	}
	if _, err := h.Append("r-1", record.Event{Role: "context-creator", Type: record.EvInput, Detail: map[string]any{"text": "Sweet Loaf"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Append("r-1", record.Event{Role: "context-creator", Type: record.EvSpecWritten}); err != nil {
		t.Fatal(err)
	}
	g, err = rollup.GraphOf(h, "r-1", false)
	if err != nil {
		t.Fatal(err)
	}
	if g.Pre[0].Status != rollup.NodeParked || g.Pre[0].Detail != "Ready to confirm" || g.Pre[1].Status != rollup.NodeDone {
		t.Fatalf("spec written pre stages: %+v", g.Pre)
	}
	for _, r := range []record.RoleReport{
		{Role: "context-creator", Request: "r-1", Step: "turn-2", Verdict: record.Pass, Did: []string{"Drafted."}, Next: "Confirm",
			Cost: record.Cost{Model: "gemini-4", Tokens: 1200, USD: 0.04, Seconds: 5}},
		{Role: "devops", Request: "r-1", Step: "bootstrap", Verdict: record.Pass, Did: []string{"Bootstrapped."}, Next: "Gate",
			Cost: record.Cost{Seconds: 2}},
		{Role: "devops", Request: "r-1", Step: "project-gate", Verdict: record.Pass, Did: []string{"Checked."}, Next: "Confirm",
			Cost: record.Cost{Seconds: 3}},
	} {
		if _, err := h.WriteReport(r); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := h.Append("r-1", record.Event{Role: "context-creator", Type: record.EvConfirmed}); err != nil {
		t.Fatal(err)
	}
	g, err = rollup.GraphOf(h, "r-1", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Pre) != 4 || g.Pre[0].Status != rollup.NodeDone || g.Pre[1].Tokens != 1200 || g.Pre[1].Model != "gemini-4" ||
		g.Pre[2].ID != "bootstrap" || g.Pre[2].Status != rollup.NodeDone || g.Pre[2].Seconds != 5 || g.Pre[3].ID != "strategist" || g.Pre[3].Detail != "Ready to plan lanes" {
		t.Fatalf("confirmed with bootstrap pre stages: %+v", g.Pre)
	}
}

func TestFlowGraphLanesCaptureDepsSplitsReworkParkingAndDetailMode(t *testing.T) {
	t.Parallel()
	h := openHome(t)
	if _, err := h.Create("r-1", map[string]any{"title": "Bakery blog"}); err != nil {
		t.Fatal(err)
	}
	for _, e := range []record.Event{
		{Type: record.EvInput, Detail: map[string]any{"text": "A blog"}},
		{Type: record.EvConfirmed},
		{Lane: "t1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"id": "t1", "type": "feature", "title": "Pages"}},
		{Lane: "t2", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"id": "t2", "type": "feature", "title": "Auth"}},
		{Lane: "t3", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"id": "t3", "type": "bug", "title": "Search", "depends_on": []string{"t1"}}},
		{Lane: "t1", Type: record.EvStepStarted, Step: orchestrator.Analyze},
		{Lane: "t1", Type: record.EvStepDone, Step: orchestrator.Analyze, Detail: map[string]any{"by": "agent-only"}},
		{Lane: "t1", Type: record.EvStepDone, Step: orchestrator.Analyze, Detail: map[string]any{"by": "orchestrator"}},
		{Lane: "t1", Type: orchestrator.EvLaneSplit, Detail: map[string]any{"into": []string{"t1-1"}}},
		{Lane: "t1-1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"id": "t1-1", "type": "feature", "title": "Home", "parent": "t1", "depends_on": []string{}}},
		{Lane: "t1-1", Type: record.EvStepStarted, Step: orchestrator.Analyze},
		{Lane: "t1-1", Type: record.EvStepDone, Step: orchestrator.Analyze, Detail: map[string]any{"by": "orchestrator"}},
		{Lane: "t1-1", Type: record.EvStepStarted, Step: orchestrator.Engineer},
		{Lane: "t1-1", Type: record.EvStepDone, Step: orchestrator.Engineer, Detail: map[string]any{"by": "orchestrator"}},
		{Lane: "t1-1", Type: record.EvStepStarted, Step: orchestrator.QC},
		{Lane: "t1-1", Type: orchestrator.EvSendBack, Step: orchestrator.Engineer, Detail: map[string]any{"from": orchestrator.QC, "to": orchestrator.Engineer, "kind": "fix-attempt"}},
		{Lane: "t1-1", Type: record.EvStepStarted, Step: orchestrator.Engineer},
		{Lane: "t1-1", Type: record.EvStepDone, Step: orchestrator.Engineer, Detail: map[string]any{"by": "orchestrator"}},
		{Lane: "t1-1", Type: record.EvStepStarted, Step: orchestrator.QC},
		{Lane: "t1-1", Type: record.EvStepDone, Step: orchestrator.QC, Detail: map[string]any{"by": "orchestrator"}},
		{Lane: "t1-1", Type: record.EvStepStarted, Step: orchestrator.CodeReview},
		{Lane: "t1-1", Type: orchestrator.EvSendBack, Step: orchestrator.Analyze, Detail: map[string]any{"from": orchestrator.CodeReview, "to": orchestrator.Analyze, "kind": "retry-token"}},
		{Lane: "t1-1", Type: record.EvStepStarted, Step: orchestrator.Analyze},
		{Lane: "t1-1", Type: record.EvStepDone, Step: orchestrator.Analyze, Detail: map[string]any{"by": "orchestrator"}},
		{Lane: "t1-1", Type: record.EvStepStarted, Step: orchestrator.Engineer},
		{Lane: "t1-1", Type: record.EvStepDone, Step: orchestrator.Engineer, Detail: map[string]any{"by": "orchestrator"}},
		{Lane: "t1-1", Type: record.EvStepDone, Step: orchestrator.Merge, Detail: map[string]any{"by": "orchestrator"}},
		{Lane: "t2", Type: record.EvStepStarted, Step: orchestrator.Policy},
		{Lane: "t2", Type: orchestrator.EvParked, Step: orchestrator.Policy, Detail: map[string]any{"waiting_for": "Auth approval"}},
		{Lane: "t2", Type: mergepolicy.EvApproval, Detail: map[string]any{"rule": "auth", "by": "op"}},
		{Lane: "t2", Type: record.EvStepStarted, Step: orchestrator.Merge},
		{Lane: "t3", Type: record.EvStepStarted, Step: orchestrator.Engineer},
		{Lane: "t3", Type: record.EvProblem, Step: orchestrator.Engineer, Detail: map[string]any{"reason": "needs manual fix"}},
	} {
		if _, err := h.Append("r-1", e); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now()
	for _, r := range []record.RoleReport{
		{Role: "qc", Request: "r-1", Lane: "t1-1", Step: "static", Verdict: record.Fail, Did: []string{"Ran static checks."},
			Done: []string{"build"}, NotDone: []string{"lint"}, Next: "Engineer",
			Findings: []record.Finding{{ID: "f1", Severity: record.Blocking, Message: "lint error"}},
			Cost:     record.Cost{Model: "script", Tokens: 100, USD: 0.01, Seconds: 10}, Started: now, Ended: now.Add(10 * time.Second)},
		{Role: "sre", Request: "r-1", Lane: "t1-1", Step: "watch", Verdict: record.Pass, Did: []string{"Probed staging."},
			Done: []string{"health"}, NotDone: []string{}, Next: "Release",
			Cost: record.Cost{Tokens: 50, USD: 0.02, Seconds: 20}, Started: now, Ended: now.Add(20 * time.Second)},
	} {
		if _, err := h.WriteReport(r); err != nil {
			t.Fatal(err)
		}
	}

	gSimple, err := rollup.GraphOf(h, "r-1", false)
	if err != nil {
		t.Fatal(err)
	}
	if !gSimple.Active || gSimple.LastSeq == 0 || len(gSimple.Lanes) != 4 {
		t.Fatalf("unexpected graph summary: active=%v lastSeq=%d lanes=%d", gSimple.Active, gSimple.LastSeq, len(gSimple.Lanes))
	}
	byID := map[string]rollup.FlowLane{}
	for _, l := range gSimple.Lanes {
		byID[l.ID] = l
	}
	if byID["t1"].State != "Split" || len(byID["t1"].SplitInto) != 1 || len(byID["t1"].Steps) != 1 {
		t.Fatalf("split parent lane: %+v", byID["t1"])
	}
	t11 := byID["t1-1"]
	if t11.Parent != "t1" || len(t11.Rework) != 2 || t11.Cost.Tokens != 150 {
		t.Fatalf("child lane rework/cost: %+v", t11)
	}
	var qcStep, sreStep rollup.StepNode
	for _, s := range t11.Steps {
		if s.ID == orchestrator.QC {
			qcStep = s
		}
		if s.ID == orchestrator.SRE {
			sreStep = s
		}
	}
	if qcStep.Status != rollup.NodePending || qcStep.FindingCount != 1 || qcStep.Did != "" || len(qcStep.Findings) != 0 {
		t.Fatalf("simple mode qc step: %+v", qcStep)
	}
	if sreStep.Tokens != 50 || sreStep.Did != "" {
		t.Fatalf("sre step normalization: %+v", sreStep)
	}

	var t2Policy, t2Merge rollup.StepNode
	for _, s := range byID["t2"].Steps {
		if s.ID == orchestrator.Policy {
			t2Policy = s
		}
		if s.ID == orchestrator.Merge {
			t2Merge = s
		}
	}
	if t2Policy.Status != rollup.NodeDone || t2Merge.Status != rollup.NodeRunning {
		t.Fatalf("t2 approval/running: policy=%+v merge=%+v", t2Policy, t2Merge)
	}
	if byID["t3"].DependsOn[0] != "t1" || byID["t3"].Steps[1].Status != rollup.NodeStopped || byID["t3"].Reason != "needs manual fix" {
		t.Fatalf("t3 deps/stopped: %+v", byID["t3"])
	}

	gDetailed, err := rollup.GraphOf(h, "r-1", true)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range gDetailed.Lanes[3].Steps {
		if s.ID == orchestrator.QC {
			qcStep = s
		}
	}
	if qcStep.Did != "Ran static checks." || len(qcStep.Findings) != 1 || qcStep.Findings[0].ID != "f1" {
		t.Fatalf("detailed mode qc step: %+v", qcStep)
	}
}

func TestFlowGraphRejectsFakeStepDoneAndTracksPostStages(t *testing.T) {
	t.Parallel()
	h := openHome(t)
	if _, err := h.Create("r-1", map[string]any{"title": "Bakery blog"}); err != nil {
		t.Fatal(err)
	}
	for _, e := range []record.Event{
		{Type: record.EvInput, Detail: map[string]any{"text": "A blog"}},
		{Type: record.EvConfirmed},
		{Lane: "t1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"id": "t1", "title": "Home"}},
		{Lane: "t1", Type: record.EvStepStarted, Step: orchestrator.Engineer},
		{Lane: "t1", Type: record.EvStepDone, Step: orchestrator.Engineer, Detail: map[string]any{"by": "other"}},
		{Lane: orchestrator.ReleaseLane, Type: record.EvStepStarted, Step: orchestrator.Release},
	} {
		if _, err := h.Append("r-1", e); err != nil {
			t.Fatal(err)
		}
	}
	g, err := rollup.GraphOf(h, "r-1", false)
	if err != nil {
		t.Fatal(err)
	}
	if g.Lanes[0].Steps[1].Status != rollup.NodeRunning {
		t.Fatalf("non-orchestrator step-done altered status: %+v", g.Lanes[0].Steps[1])
	}
	if !g.Active || g.Post[0].Status != rollup.NodeRunning || g.Post[1].Status != rollup.NodePending || g.Post[2].Status != rollup.NodePending {
		t.Fatalf("running release post stages: active=%v post=%+v", g.Active, g.Post)
	}
	for _, e := range []record.Event{
		{Lane: "t1", Type: record.EvStepDone, Step: orchestrator.Engineer, Detail: map[string]any{"by": "orchestrator"}},
		{Lane: orchestrator.ReleaseLane, Type: record.EvStepDone, Step: orchestrator.Release, Detail: map[string]any{"by": "orchestrator"}},
		{Type: record.EvUATResult, Detail: map[string]any{"step": float64(1), "result": "fail"}},
		{Type: record.EvUATResult, Detail: map[string]any{"step": float64(1), "result": "pass"}},
		{Type: record.EvDelivered},
	} {
		if _, err := h.Append("r-1", e); err != nil {
			t.Fatal(err)
		}
	}
	g, err = rollup.GraphOf(h, "r-1", false)
	if err != nil {
		t.Fatal(err)
	}
	if g.Active || g.Post[0].Status != rollup.NodeDone || g.Post[1].Status != rollup.NodeDone || g.Post[2].Status != rollup.NodeDone {
		t.Fatalf("delivered post stages: active=%v post=%+v", g.Active, g.Post)
	}
}

func TestFlowGraphLaneSplitCompletesRunningAnalyzeStep(t *testing.T) {
	t.Parallel()
	h := openHome(t)
	if _, err := h.Create("r-1", map[string]any{"title": "SproutDo"}); err != nil {
		t.Fatal(err)
	}
	for _, e := range []record.Event{
		{Type: record.EvInput, Detail: map[string]any{"text": "Todo app"}},
		{Type: record.EvConfirmed},
		{Lane: "t1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"id": "t1", "type": "feature", "title": "Core"}},
		{Lane: "t1", Type: record.EvStepStarted, Step: orchestrator.Analyze},
		{Lane: "t1", Type: orchestrator.EvLaneSplit, Detail: map[string]any{"into": []string{"t1-1"}}},
		{Lane: "t1-1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"id": "t1-1", "type": "feature", "title": "Layout", "parent": "t1"}},
	} {
		if _, err := h.Append("r-1", e); err != nil {
			t.Fatal(err)
		}
	}
	g, err := rollup.GraphOf(h, "r-1", false)
	if err != nil {
		t.Fatal(err)
	}
	if g.Active {
		t.Fatalf("expected inactive graph after split with no child started, got active=true")
	}
	if len(g.Lanes) != 2 || g.Lanes[0].Steps[0].Status != rollup.NodeDone || g.Lanes[0].Steps[0].Ended == 0 {
		t.Fatalf("split parent analyze step did not complete: %+v", g.Lanes[0].Steps)
	}
}

func TestFlowGraphKeepsContextParkedDuringOpenQuestionsAndSkipsReleaseStepInFixLane(t *testing.T) {
	t.Parallel()
	h := openHome(t)
	if _, err := h.Create("r-1", map[string]any{"title": "Fix lane"}); err != nil {
		t.Fatal(err)
	}
	for _, e := range []record.Event{
		{Type: record.EvInput, Detail: map[string]any{"text": "A blog"}},
		{Type: record.EvQuestion, Detail: map[string]any{"question": "Name?"}},
		{Type: record.EvSpecWritten, Detail: map[string]any{"gate_open": true}},
	} {
		if _, err := h.Append("r-1", e); err != nil {
			t.Fatal(err)
		}
	}
	g, err := rollup.GraphOf(h, "r-1", false)
	if err != nil {
		t.Fatal(err)
	}
	if g.Pre[1].Status != rollup.NodeParked || g.Pre[1].Detail != "Asked questions" {
		t.Fatalf("open question + gate_open spec must keep Context parked, got %+v", g.Pre[1])
	}
	rollup.ApplyLiveJob(&g, true, "ask")
	if g.Pre[1].Status != rollup.NodeRunning || g.Pre[1].Detail != "Working on reply" || !g.Active {
		t.Fatalf("expected ApplyLiveJob(ask) to mark Context running on turn 2+, got %+v", g.Pre[1])
	}

	for _, e := range []record.Event{
		{Type: record.EvConfirmed},
		{Lane: "t1-rf1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"id": "t1-rf1", "type": "feature", "title": "Fix release"}},
		{Lane: "t1-rf1", Type: orchestrator.EvSendBack, Step: orchestrator.Analyze, Detail: map[string]any{"from": "release", "to": orchestrator.Analyze, "kind": "retry-token"}},
		{Lane: "t1-rf1", Type: record.EvStepStarted, Step: orchestrator.Merge},
		{Lane: "t1-rf1", Type: record.EvStepDone, Step: orchestrator.Merge, Detail: map[string]any{"by": "orchestrator"}},
		{Lane: "t1-rf1", Type: record.EvLaneDone},
	} {
		if _, err := h.Append("r-1", e); err != nil {
			t.Fatal(err)
		}
	}
	g2, err := rollup.GraphOf(h, "r-1", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(g2.Lanes) != 1 || len(g2.Lanes[0].Steps) != len(orchestrator.Team.Steps) || !g2.Lanes[0].Merged {
		t.Fatalf("expected exact 11 lane steps without phantom release step and merged=true, got %+v", g2.Lanes[0])
	}
	for _, st := range g2.Lanes[0].Steps {
		if st.ID == orchestrator.Release || st.Status == rollup.NodeSentBack {
			t.Fatalf("unexpected release/sent-back step in finished fix lane: %+v", st)
		}
	}
}

func TestFlowGraphApprovalResumesEngineerParkedLaneToPendingAndPolicyToDone(t *testing.T) {
	t.Parallel()
	h := openHome(t)
	if _, err := h.Create("r-1", map[string]any{"title": "Waiver"}); err != nil {
		t.Fatal(err)
	}
	for _, e := range []record.Event{
		{Type: record.EvConfirmed},
		{Lane: "t1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"id": "t1", "type": "feature", "title": "Editor"}},
		{Lane: "t1", Type: orchestrator.EvParked, Step: orchestrator.Engineer, Detail: map[string]any{"waiting_for": "waiver OK"}},
		{Lane: "t1", Type: mergepolicy.EvApproval, Detail: map[string]any{"rule": mergepolicy.DiffCapWaiver, "by": "alice"}},
		{Lane: "t2", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"id": "t2", "type": "feature", "title": "Auth"}},
		{Lane: "t2", Type: orchestrator.EvParked, Step: orchestrator.Policy, Detail: map[string]any{"waiting_for": "auth OK"}},
		{Lane: "t2", Type: mergepolicy.EvApproval, Detail: map[string]any{"rule": mergepolicy.Auth, "by": "alice"}},
	} {
		if _, err := h.Append("r-1", e); err != nil {
			t.Fatal(err)
		}
	}
	g, err := rollup.GraphOf(h, "r-1", false)
	if err != nil {
		t.Fatal(err)
	}
	stepStatus := func(laneID, stepID string) (string, rollup.NodeStatus) {
		for _, l := range g.Lanes {
			if l.ID != laneID {
				continue
			}
			for _, st := range l.Steps {
				if st.ID == stepID {
					return l.State, st.Status
				}
			}
		}
		t.Fatalf("missing %s/%s in %+v", laneID, stepID, g.Lanes)
		return "", ""
	}
	if state, st := stepStatus("t1", orchestrator.Engineer); state != rollup.StateBuilding || st != rollup.NodePending {
		t.Fatalf("engineer-parked approval = (%s, %s), want (%s, %s)", state, st, rollup.StateBuilding, rollup.NodePending)
	}
	if state, st := stepStatus("t2", orchestrator.Policy); state != rollup.StateChecking || st != rollup.NodeDone {
		t.Fatalf("policy-parked approval = (%s, %s), want (%s, %s)", state, st, rollup.StateChecking, rollup.NodeDone)
	}
}

func TestFlowGraphProjectGateRunningAfterBootstrapAndApplyLiveActions(t *testing.T) {
	t.Parallel()
	h := openHome(t)
	if _, err := h.Create("r-1", map[string]any{"title": "Bakery blog"}); err != nil {
		t.Fatal(err)
	}
	for _, e := range []record.Event{
		{Type: record.EvInput, Detail: map[string]any{"text": "A blog", "turn": float64(1)}},
		{Type: record.EvSpecWritten, Detail: map[string]any{"turn": float64(1), "gate_open": false}},
	} {
		if _, err := h.Append("r-1", e); err != nil {
			t.Fatal(err)
		}
	}

	gDraft, err := rollup.GraphOf(h, "r-1", false)
	if err != nil {
		t.Fatal(err)
	}
	if gDraft.Pre[0].Detail != "Ready to confirm" || gDraft.Pre[1].Status != rollup.NodeDone {
		t.Fatalf("ready draft pre stages = %+v", gDraft.Pre)
	}
	rollup.ApplyLiveJob(&gDraft, true, "ask")
	if gDraft.Pre[0].Status != rollup.NodeDone || gDraft.Pre[0].Detail != "Reply sent" || gDraft.Pre[1].Status != rollup.NodeRunning {
		t.Fatalf("ApplyLiveJob(ask) after draft = %+v", gDraft.Pre)
	}

	gConfirm, err := rollup.GraphOf(h, "r-1", false)
	if err != nil {
		t.Fatal(err)
	}
	rollup.ApplyLiveAction(&gConfirm, "confirm")
	if !gConfirm.Active || len(gConfirm.Pre) != 4 || gConfirm.Pre[0].Status != rollup.NodeDone || gConfirm.Pre[1].Status != rollup.NodeDone ||
		gConfirm.Pre[2].ID != "bootstrap" || gConfirm.Pre[2].Status != rollup.NodeRunning || gConfirm.Pre[3].Detail != "Waiting for setup" {
		t.Fatalf("ApplyLiveAction(confirm) pre stages = %+v", gConfirm.Pre)
	}

	if _, err := h.Append("r-1", record.Event{Role: "devops", Step: "bootstrap", Type: record.EvStepStarted}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.WriteReport(record.RoleReport{Role: "devops", Request: "r-1", Step: "bootstrap", Verdict: record.Pass, Did: []string{"Bootstrapped."}, Next: "Run checks"}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Append("r-1", record.Event{Role: "devops", Step: "bootstrap", Type: record.EvStepDone}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Append("r-1", record.Event{Role: "devops", Step: "project-gate", Type: record.EvStepStarted}); err != nil {
		t.Fatal(err)
	}
	gGateRunning, err := rollup.GraphOf(h, "r-1", false)
	if err != nil {
		t.Fatal(err)
	}
	if gGateRunning.Pre[2].ID != "bootstrap" || gGateRunning.Pre[2].Status != rollup.NodeRunning || gGateRunning.Pre[2].Detail != "Running project checks" || !gGateRunning.Active {
		t.Fatalf("Setup turned green while project-gate was running: %+v active=%v", gGateRunning.Pre[2], gGateRunning.Active)
	}

	if _, err := h.WriteReport(record.RoleReport{Role: "context-creator", Request: "r-1", Step: "spec-gate-1", Verdict: record.Fail, Did: []string{"Checked draft."}, Next: "Clarify plan"}); err != nil {
		t.Fatal(err)
	}
	gSpecFail, err := rollup.GraphOf(h, "r-1", false)
	if err != nil {
		t.Fatal(err)
	}
	if gSpecFail.Pre[0].Status != rollup.NodeParked || gSpecFail.Pre[0].Detail != "Waiting for your reply" ||
		gSpecFail.Pre[1].Status != rollup.NodeParked || gSpecFail.Pre[1].Detail != "Plan needs clarification" {
		t.Fatalf("failed spec-gate report did not park Request/Context: %+v", gSpecFail.Pre)
	}
}

func TestFlowGraphShowsAnAgentRunningFromItsStepStartedEventAndFollowsItToTheEnd(t *testing.T) {
	t.Parallel()
	h := openHome(t)
	if _, err := h.Create("r-1", map[string]any{"title": "Bakery blog"}); err != nil {
		t.Fatal(err)
	}
	for _, e := range []record.Event{
		{Type: record.EvInput, Detail: map[string]any{"text": "A blog"}},
		{Type: record.EvConfirmed},
		{Type: orchestrator.EvFlowChosen, Detail: map[string]any{"flow": orchestrator.Team.Name}},
		{Lane: "t1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"id": "t1", "title": "Home"}},
		{Lane: "t1", Type: record.EvStepStarted, Step: orchestrator.Analyze},
		{Lane: "t1", Type: record.EvStepDone, Step: orchestrator.Analyze, Detail: map[string]any{"by": "orchestrator"}},
		{Lane: "t1", Type: record.EvStepStarted, Step: orchestrator.Engineer},
	} {
		if _, err := h.Append("r-1", e); err != nil {
			t.Fatal(err)
		}
	}

	g, err := rollup.GraphOf(h, "r-1", false)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(g.Steps, orchestrator.Team.Steps) {
		t.Fatalf("graph steps = %v, want the team flow's %v", g.Steps, orchestrator.Team.Steps)
	}
	steps := g.Lanes[0].Steps
	if len(steps) != len(orchestrator.Team.Steps) {
		t.Fatalf("lane steps = %+v, want one per flow step", steps)
	}
	if steps[0].Status != rollup.NodeDone || steps[1].Status != rollup.NodeRunning || steps[1].Started == 0 || steps[2].Status != rollup.NodePending {
		t.Fatalf("the Developer started and has returned nothing yet, so the build step runs from its start event: %+v", steps)
	}
	if !g.Active {
		t.Fatalf("a running agent makes the graph active, so the page keeps polling")
	}
	if reports, err := h.Reports("r-1"); err != nil || len(reports) != 0 {
		t.Fatalf("no role report exists yet: %v %v", reports, err)
	}

	for _, e := range []record.Event{
		{Lane: "t1", Type: record.EvStepDone, Step: orchestrator.Engineer, Detail: map[string]any{"by": "orchestrator"}},
		{Lane: "t1", Type: record.EvStepStarted, Step: orchestrator.QA},
	} {
		if _, err := h.Append("r-1", e); err != nil {
			t.Fatal(err)
		}
	}
	g, err = rollup.GraphOf(h, "r-1", false)
	if err != nil {
		t.Fatal(err)
	}
	steps = g.Lanes[0].Steps
	if steps[1].Status != rollup.NodeDone || steps[2].Status != rollup.NodeRunning || !g.Active {
		t.Fatalf("the build step ends and the checks start: %+v", steps)
	}
}

func TestFlowGraphStepsDefaultToTeam(t *testing.T) {
	t.Parallel()
	h := openHome(t)
	if _, err := h.Create("r-1", map[string]any{"title": "Old request"}); err != nil {
		t.Fatal(err)
	}
	for _, e := range []record.Event{
		{Type: record.EvConfirmed},
		{Lane: "t1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"id": "t1", "title": "Home"}},
	} {
		if _, err := h.Append("r-1", e); err != nil {
			t.Fatal(err)
		}
	}
	g, err := rollup.GraphOf(h, "r-1", false)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(g.Steps, orchestrator.Team.Steps) || len(g.Steps) != len(orchestrator.Team.Steps) {
		t.Fatalf("a request without flow-chosen should use Team, got steps %v", g.Steps)
	}
}
