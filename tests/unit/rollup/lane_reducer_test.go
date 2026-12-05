package rollup_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/mergepolicy"
	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/rollup"
)

func seedEngineerWaiverApproval(t *testing.T) (record.Home, []record.Event) {
	t.Helper()
	h := openHome(t)
	if _, err := h.Create("r-1", map[string]any{"title": "Bakery"}); err != nil {
		t.Fatal(err)
	}
	for _, e := range []record.Event{
		{Type: record.EvConfirmed},
		{Lane: "t1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"id": "t1", "type": "feature", "title": "Editor"}},
		{Lane: "t1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"id": "t1", "type": "feature", "title": "Duplicate ignored"}},
		{Lane: "t1", Type: record.EvStepStarted, Step: orchestrator.Analyze},
		{Lane: "t1", Type: record.EvStepDone, Step: orchestrator.Analyze, Detail: map[string]any{"by": "orchestrator"}},
		{Lane: "t1", Type: record.EvStepStarted, Step: orchestrator.Engineer},
		{Lane: "t1", Type: orchestrator.EvParked, Step: orchestrator.Engineer, Detail: map[string]any{"waiting_for": "diff-cap waiver"}},
		{Lane: "t1", Type: mergepolicy.EvApproval, Detail: map[string]any{"rule": mergepolicy.DiffCapWaiver, "by": "lan@example.com"}},
	} {
		if _, err := h.Append("r-1", e); err != nil {
			t.Fatal(err)
		}
	}
	events, err := h.Events("r-1")
	if err != nil {
		t.Fatal(err)
	}
	return h, events
}

func appendPolicyApprovalAndSendBack(t *testing.T, h record.Home) []record.Event {
	t.Helper()
	for _, e := range []record.Event{
		{Lane: "t2", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"id": "t2"}},
		{Lane: "t2", Type: orchestrator.EvParked, Detail: map[string]any{"waiting_for": "auth OK"}},
		{Lane: "t2", Type: mergepolicy.EvApproval, Detail: map[string]any{"rule": mergepolicy.Auth, "by": "lan@example.com"}},
		{Lane: "t3", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"id": "t3", "title": "Search"}},
		{Lane: "t3", Type: record.EvStepStarted, Step: orchestrator.Engineer},
		{Lane: "t3", Type: record.EvStepDone, Step: orchestrator.Engineer, Detail: map[string]any{"by": "orchestrator"}},
		{Lane: "t3", Type: record.EvStepStarted, Step: orchestrator.QC},
		{Lane: "t3", Type: orchestrator.EvSendBack, Detail: map[string]any{"from": orchestrator.QC, "to": orchestrator.Engineer, "kind": "fix-attempt"}},
	} {
		if _, err := h.Append("r-1", e); err != nil {
			t.Fatal(err)
		}
	}
	events, err := h.Events("r-1")
	if err != nil {
		t.Fatal(err)
	}
	return events
}

func laneStepIdx(step string) int {
	return slices.Index(orchestrator.Team.Steps, step)
}

func TestEngineerAndPolicyParkApprovalAndSendBackAgreeAcrossAllRollupViews(t *testing.T) {
	t.Parallel()
	h, events := seedEngineerWaiverApproval(t)
	engIdx := laneStepIdx("engineer")
	polIdx := laneStepIdx("merge-policy")
	qcIdx := laneStepIdx("qc")

	tasks := rollup.TasksFromEvents(events)
	sum := rollup.SummarizeEvents("r-1", events)
	now := rollup.NowFromEvents(events)
	prog, err := rollup.ProgressOf(h, "r-1")
	if err != nil {
		t.Fatal(err)
	}
	statusDetailed, err := rollup.Status(h, "r-1", true)
	if err != nil {
		t.Fatal(err)
	}
	statusPlain, err := rollup.Status(h, "r-1", false)
	if err != nil {
		t.Fatal(err)
	}
	graph, err := rollup.GraphOf(h, "r-1", false)
	if err != nil {
		t.Fatal(err)
	}

	if len(tasks) != 1 || tasks[0].Title != "Editor" || tasks[0].State != rollup.StateBuilding || tasks[0].Reason != "" {
		t.Fatalf("TasksFromEvents after engineer waiver approval: %+v", tasks)
	}
	if !slices.Equal(sum.Tasks, tasks) || sum.Now != "We are building Editor." || now != sum.Now {
		t.Fatalf("SummarizeEvents/NowFromEvents mismatch: sum=%+v now=%q", sum, now)
	}
	if len(prog.Lanes) != 1 || prog.Lanes[0].State != rollup.StateBuilding || prog.Lanes[0].Cells[engIdx] != rollup.CellNone {
		t.Fatalf("ProgressOf after engineer waiver approval: %+v", prog.Lanes)
	}
	if !strings.Contains(statusPlain, "Now: We are building Editor.") || !strings.Contains(statusPlain, "- Editor: being built.") {
		t.Fatalf("plain Status after engineer waiver approval:\n%s", statusPlain)
	}
	if col := gridCol(t, statusDetailed, "t1", "engineer"); col != "" {
		t.Fatalf("detailed Status engineer cell = %q, want empty", col)
	}
	if col := gridCol(t, statusDetailed, "t1", "analyze"); col != "ok" {
		t.Fatalf("detailed Status analyze cell = %q, want ok", col)
	}
	if len(graph.Lanes) != 1 || graph.Lanes[0].State != rollup.StateBuilding || graph.Lanes[0].Steps[engIdx].Status != rollup.NodePending {
		t.Fatalf("FlowGraph after engineer waiver approval: %+v", graph.Lanes)
	}

	events = appendPolicyApprovalAndSendBack(t, h)
	tasks = rollup.TasksFromEvents(events)
	sum = rollup.SummarizeEvents("r-1", events)
	prog, err = rollup.ProgressOf(h, "r-1")
	if err != nil {
		t.Fatal(err)
	}
	statusDetailed, err = rollup.Status(h, "r-1", true)
	if err != nil {
		t.Fatal(err)
	}
	graph, err = rollup.GraphOf(h, "r-1", false)
	if err != nil {
		t.Fatal(err)
	}

	if len(tasks) != 3 || tasks[1].Title != "Part 2 of the request" || tasks[1].State != rollup.StateChecking || tasks[2].State != rollup.StateFixing {
		t.Fatalf("tasks after policy approval and send-back: %+v", tasks)
	}
	if !slices.Equal(sum.Tasks, tasks) {
		t.Fatalf("SummarizeEvents tasks mismatch: %+v vs %+v", sum.Tasks, tasks)
	}
	if prog.Lanes[1].Cells[polIdx] != rollup.CellDone || gridCol(t, statusDetailed, "t2", "merge-policy") != "ok" || graph.Lanes[1].Steps[polIdx].Status != rollup.NodeDone {
		t.Fatalf("policy approval cells disagree: prog=%+v graph=%+v", prog.Lanes[1].Cells, graph.Lanes[1].Steps[polIdx])
	}
	if prog.Lanes[2].Cells[engIdx] != rollup.CellNone || prog.Lanes[2].Cells[qcIdx] != rollup.CellSentBack ||
		gridCol(t, statusDetailed, "t3", "engineer") != "" || gridCol(t, statusDetailed, "t3", "qc") != "x" ||
		graph.Lanes[2].Steps[engIdx].Status != rollup.NodePending || graph.Lanes[2].Steps[qcIdx].Status != rollup.NodeSentBack ||
		len(graph.Lanes[2].Rework) != 1 || graph.Lanes[2].Rework[0] != (rollup.ReworkEdge{From: "qc", To: "engineer", Kind: "fix-attempt", Count: 1}) {
		t.Fatalf("send-back views disagree: prog=%+v graph=%+v", prog.Lanes[2], graph.Lanes[2])
	}
}

func gridCol(t *testing.T, detailedStatus, lane, step string) string {
	t.Helper()
	var row string
	for line := range strings.SplitSeq(detailedStatus, "\n") {
		if strings.HasPrefix(line, "| "+lane+" |") {
			row = line
			break
		}
	}
	if row == "" {
		t.Fatalf("missing lane %s row in:\n%s", lane, detailedStatus)
	}
	cells := strings.Split(row, "|")
	idx := laneStepIdx(step)
	if idx < 0 {
		t.Fatalf("unknown step %s", step)
	}
	return strings.TrimSpace(cells[idx+2])
}

func TestSendBackWithoutToResetsCompletedStepsFromEngineerOnward(t *testing.T) {
	t.Parallel()
	h := openHome(t)
	if _, err := h.Create("r-1", map[string]any{"title": "Bakery"}); err != nil {
		t.Fatal(err)
	}
	for _, e := range []record.Event{
		{Type: record.EvConfirmed},
		{Lane: "t1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"id": "t1", "type": "feature", "title": "Editor"}},
		{Lane: "t1", Type: record.EvStepStarted, Step: orchestrator.Analyze},
		{Lane: "t1", Type: record.EvStepDone, Step: orchestrator.Analyze, Detail: map[string]any{"by": "orchestrator"}},
		{Lane: "t1", Type: record.EvStepStarted, Step: orchestrator.Engineer},
		{Lane: "t1", Type: record.EvStepDone, Step: orchestrator.Engineer, Detail: map[string]any{"by": "orchestrator"}},
		{Lane: "t1", Type: record.EvStepStarted, Step: orchestrator.QC},
		{Lane: "t1", Type: record.EvStepDone, Step: orchestrator.QC, Detail: map[string]any{"by": "orchestrator"}},
		{Lane: "t1", Type: record.EvStepStarted, Step: orchestrator.CodeReview},
		{Lane: "t1", Type: orchestrator.EvSendBack, Detail: map[string]any{"from": orchestrator.CodeReview, "kind": "retry-token"}},
	} {
		if _, err := h.Append("r-1", e); err != nil {
			t.Fatal(err)
		}
	}

	prog, err := rollup.ProgressOf(h, "r-1")
	if err != nil {
		t.Fatal(err)
	}
	graph, err := rollup.GraphOf(h, "r-1", false)
	if err != nil {
		t.Fatal(err)
	}
	statusDetailed, err := rollup.Status(h, "r-1", true)
	if err != nil {
		t.Fatal(err)
	}

	anIdx := laneStepIdx(orchestrator.Analyze)
	engIdx := laneStepIdx(orchestrator.Engineer)
	qcIdx := laneStepIdx(orchestrator.QC)
	crIdx := laneStepIdx(orchestrator.CodeReview)

	if prog.Lanes[0].Cells[anIdx] != rollup.CellDone ||
		prog.Lanes[0].Cells[engIdx] != rollup.CellNone ||
		prog.Lanes[0].Cells[qcIdx] != rollup.CellNone ||
		prog.Lanes[0].Cells[crIdx] != rollup.CellSentBack {
		t.Fatalf("ProgressOf cells after send-back without to: %+v", prog.Lanes[0].Cells)
	}
	if graph.Lanes[0].Steps[anIdx].Status != rollup.NodeDone ||
		graph.Lanes[0].Steps[engIdx].Status != rollup.NodePending ||
		graph.Lanes[0].Steps[qcIdx].Status != rollup.NodePending ||
		graph.Lanes[0].Steps[crIdx].Status != rollup.NodeSentBack {
		t.Fatalf("GraphOf steps after send-back without to: %+v", graph.Lanes[0].Steps)
	}
	if gridCol(t, statusDetailed, "t1", orchestrator.Analyze) != "ok" ||
		gridCol(t, statusDetailed, "t1", orchestrator.Engineer) != "" ||
		gridCol(t, statusDetailed, "t1", orchestrator.QC) != "" ||
		gridCol(t, statusDetailed, "t1", orchestrator.CodeReview) != "x" {
		t.Fatalf("Status grid after send-back without to:\n%s", statusDetailed)
	}
}
