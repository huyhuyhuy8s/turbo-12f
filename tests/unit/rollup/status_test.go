package rollup_test

import (
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/rollup"
)

func TestThePlainStatusLeadsWithTheMostUrgentPart(t *testing.T) {
	t.Parallel()
	h := bakeryRequest(t)
	now, err := rollup.Now(h, "r-1")
	if err != nil {
		t.Fatal(err)
	}
	if now != "Comments is stuck and needs you." {
		t.Fatalf("now = %q", now)
	}
	plain, err := rollup.Status(h, "r-1", false)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Now: Comments is stuck and needs you.", "- Writer sign-in: ", "- Tags: ", "Extra tries used: 1."} {
		if !strings.Contains(plain, want) {
			t.Errorf("plain status lacks %q:\n%s", want, plain)
		}
	}
	if strings.Contains(plain, "retry") || strings.Contains(plain, "t1-1") {
		t.Errorf("plain status uses the factory's words:\n%s", plain)
	}
}

func TestWatchLinesAreThePlainNewsAfterWhatWasRead(t *testing.T) {
	t.Parallel()
	h := bakeryRequest(t)
	_, last, err := rollup.Lines(h, "r-1", 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range []record.Event{
		{Lane: "t2", Type: record.EvEvidence, Detail: map[string]any{"name": "x"}},
		{Lane: "t2", Type: record.EvStepDone, Step: orchestrator.Merge, Detail: map[string]any{"by": "orchestrator"}},
		{Lane: "t4", Type: record.EvStepStarted, Step: orchestrator.Engineer},
	} {
		if _, err := h.Append("r-1", e); err != nil {
			t.Fatal(err)
		}
	}
	lines, seq, err := rollup.Lines(h, "r-1", last)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"Writer sign-in: ready to try on the test site.", "Tags: building it."}
	if strings.Join(lines, "\n") != strings.Join(want, "\n") || seq != last+3 {
		t.Fatalf("lines = %q, seq %d after %d", lines, seq, last)
	}
}

func TestTheDetailedGridShowsOnlyTheCurrentRound(t *testing.T) {
	t.Parallel()
	h := bakeryRequest(t)
	for _, e := range []record.Event{
		{Lane: "t4", Type: record.EvStepStarted, Step: orchestrator.Analyze},
		{Lane: "t4", Type: record.EvStepDone, Step: orchestrator.Analyze, Detail: map[string]any{"by": "orchestrator"}},
		{Lane: "t4", Type: record.EvStepDone, Step: orchestrator.Engineer, Detail: map[string]any{"by": "orchestrator"}},
		{Lane: "t4", Type: orchestrator.EvSendBack, Step: orchestrator.Analyze, Detail: map[string]any{"from": orchestrator.CodeReview, "kind": "retry-token"}},
		{Lane: "t4", Type: record.EvStepStarted, Step: orchestrator.Analyze},
	} {
		if _, err := h.Append("r-1", e); err != nil {
			t.Fatal(err)
		}
	}
	detailed, err := rollup.Status(h, "r-1", true)
	if err != nil {
		t.Fatal(err)
	}
	var row string
	for l := range strings.SplitSeq(detailed, "\n") {
		if strings.HasPrefix(l, "| t4 |") {
			row = l
		}
	}
	cells := strings.Split(row, "|")
	col := func(step string) string {
		for i, s := range orchestrator.Team.Steps {
			if s == step {
				return strings.TrimSpace(cells[i+2])
			}
		}
		t.Fatalf("no step %s", step)
		return ""
	}
	if col(orchestrator.Analyze) != ".." || col(orchestrator.Engineer) != "" || col(orchestrator.CodeReview) != "x" {
		t.Fatalf("t4 row %q: want analyze running, engineer cleared, code-review sent back", row)
	}
	if strings.Contains(detailed, "drafts show on the home page") || !strings.Contains(detailed, "Open blocking findings\n\nNone.") {
		t.Errorf("a finding that a later review passed is shown as open:\n%s", detailed)
	}
}
