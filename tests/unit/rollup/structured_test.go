package rollup_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/rollup"
)

func TestTheProgressGridSpendAndOpenFindingsMatchWhatTheMarkdownStatusSays(t *testing.T) {
	t.Parallel()
	h := bakeryRequest(t)
	p, err := rollup.ProgressOf(h, "r-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Steps) != len(orchestrator.Team.Steps) || len(p.Lanes) != 4 {
		t.Fatalf("steps %v, lanes %+v", p.Steps, p.Lanes)
	}
	for _, l := range p.Lanes {
		if len(l.Cells) != len(p.Steps) {
			t.Errorf("lane %s has %d cells for %d steps", l.Lane, len(l.Cells), len(p.Steps))
		}
	}
	byLane := map[string]rollup.Lane{}
	for _, l := range p.Lanes {
		byLane[l.Lane] = l
	}
	cells := byLane["t1-1"].Cells
	if cells[slices.Index(p.Steps, orchestrator.CodeReview)] != rollup.CellSentBack || cells[slices.Index(p.Steps, orchestrator.Merge)] != rollup.CellDone ||
		cells[slices.Index(p.Steps, orchestrator.Engineer)] != rollup.CellRunning {
		t.Errorf("t1-1 cells: %v", cells)
	}
	runs := byLane["t1-1"].Runs
	eng := runs[slices.Index(p.Steps, orchestrator.Engineer)]
	if len(runs) != len(p.Steps) || eng.Attempts != 2 || eng.SentBack != 1 || !slices.Equal(eng.SentBackBy, []string{orchestrator.CodeReview}) || runs[slices.Index(p.Steps, orchestrator.QC)].SentBack != 0 {
		t.Errorf("t1-1 engineer ran twice and was sent back once by code-review: %+v", runs)
	}
	if p.Spend.Tokens != 150000 || p.Spend.Seconds != 620 || p.ExtraTries != 1 {
		t.Errorf("spend %+v, extra tries %d", p.Spend, p.ExtraTries)
	}
	if len(p.OpenFindings) != 0 {
		t.Errorf("the failing review was replaced by a pass: %+v", p.OpenFindings)
	}
	if len(p.Roles) != 2 || p.Roles[0].Role != "code-review" || p.Roles[0].Runs != 2 || p.Roles[0].Tokens != 150000 {
		t.Errorf("roles %+v", p.Roles)
	}
	if len(p.Recent) != 12 {
		t.Errorf("recent has %d rows", len(p.Recent))
	}
	status, _ := rollup.Status(h, "r-1", true)
	if !strings.Contains(status, "Retry tokens used: 1") {
		t.Errorf("the markdown status disagrees:\n%s", status)
	}
}

func TestAFailingReviewIsAnOpenFindingUntilAPassReplacesIt(t *testing.T) {
	t.Parallel()
	h := bakeryRequest(t)
	if _, err := h.WriteReport(record.RoleReport{Role: "red-team", Request: "r-1", Lane: "t1-1", Step: "red-team", Verdict: record.Fail, Did: []string{"Scanned."}, Next: "Engineer", Started: time.Now(), Ended: time.Now(),
		Findings: []record.Finding{{ID: "x", Severity: record.Blocking, Message: "a secret is in the log\nline two"}, {ID: "y", Severity: record.Note, Message: "fine"}}}); err != nil {
		t.Fatal(err)
	}
	p, _ := rollup.ProgressOf(h, "r-1")
	if len(p.OpenFindings) != 1 || p.OpenFindings[0] != (rollup.OpenFinding{Lane: "t1-1", LaneTitle: "Home page and post page", Role: "red-team", Step: "red-team", Severity: "blocking", Message: "a secret is in the log"}) {
		t.Errorf("open findings: %+v", p.OpenFindings)
	}
	status, _ := rollup.Status(h, "r-1", true)
	if !strings.Contains(status, "- t1-1 red-team: a secret is in the log") {
		t.Errorf("the markdown status lists other findings:\n%s", status)
	}
}

func TestEventRowsSkipEvidenceCarryPlainSentencesAndPage(t *testing.T) {
	t.Parallel()
	h := bakeryRequest(t)
	if _, err := h.Append("r-1", record.Event{Lane: "t2", Type: record.EvEvidence, Detail: map[string]any{"name": "x"}}); err != nil {
		t.Fatal(err)
	}
	rows, last, err := rollup.EventRows(h, "r-1", "", 0, 0)
	if err != nil || len(rows) == 0 || last != rows[len(rows)-1].Seq {
		t.Fatalf("%v %d %v", rows, last, err)
	}
	for _, r := range rows {
		if r.Type == record.EvEvidence {
			t.Errorf("evidence listed: %+v", r)
		}
	}
	i := slices.IndexFunc(rows, func(r rollup.EventRow) bool { return r.Type == orchestrator.EvSendBack })
	if i < 0 || rows[i].Text != "Home page and post page: we found a problem and are fixing it." || rows[i].Detail != "kind=retry-token from=code-review hash=a" || rows[i].LaneTitle != "Home page and post page" {
		t.Errorf("send-back row: %+v", rows[i])
	}
	page, next, _ := rollup.EventRows(h, "r-1", "t3", 0, 1)
	if len(page) != 1 || page[0].Lane != "t3" || next != page[0].Seq {
		t.Errorf("lane page: %+v %d", page, next)
	}
	none, same, _ := rollup.EventRows(h, "r-1", "", last, 10)
	if none == nil || len(none) != 0 || same != last {
		t.Errorf("after the last: %v %d", none, same)
	}
	lines, _, _ := rollup.Lines(h, "r-1", 0)
	var sentences []string
	for _, r := range rows {
		if r.Text != "" {
			sentences = append(sentences, r.Text)
		}
	}
	if !slices.Equal(lines, sentences) {
		t.Errorf("watch lines and event sentences drifted:\n%q\n%q", lines, sentences)
	}
}

func TestLaneSummariesAndTheStructuredReportHoldTheMarkdownFacts(t *testing.T) {
	t.Parallel()
	h := bakeryRequest(t)
	lanes, err := rollup.LaneSummaries(h, "r-1", "t1-1")
	if err != nil || len(lanes) != 1 {
		t.Fatalf("%v %v", lanes, err)
	}
	l := lanes[0]
	if l.Title != "Home page and post page" || len(l.Steps) != 2 || l.Steps[1].Role != "code-review" || l.Steps[1].Verdict != "pass" || l.Steps[1].Did != "Read the fix." ||
		len(l.SentBack) != 1 || l.SentBack[0] != (rollup.SentBack{From: "code-review", Kind: "retry-token", Count: 1}) || l.Cost.Tokens != 150000 || l.Steps[0].Done == nil {
		t.Errorf("lane digest: %+v", l)
	}
	if _, err := rollup.LaneSummary(h, "r-1", "t1-1"); err != nil {
		t.Fatal(err)
	}
	plain, err := rollup.ReportOf(h, "r-1", false)
	if err != nil {
		t.Fatal(err)
	}
	if plain.Detail != nil || len(plain.Asked) != 1 || plain.Asked[0] != "I want a blog for my bakery" || len(plain.Tasks) != 4 || plain.Ready != 1 ||
		len(plain.Chosen) != 1 || plain.Chosen[0].Choice != "The 10 newest" || len(plain.NotDone) != 3 || plain.Cost.ExtraTries != 1 || plain.Cost.Tokens != 150000 || plain.CatchRate == nil {
		t.Errorf("plain report: %+v", plain)
	}
	if i := slices.IndexFunc(plain.NotDone, func(r rollup.NotDoneRow) bool { return r.Title == "Comments" }); i < 0 || !strings.Contains(plain.NotDone[i].Why, "stuck and needs you") {
		t.Errorf("not done: %+v", plain.NotDone)
	}
	if i := slices.IndexFunc(plain.Checks, func(c rollup.CheckRow) bool { return c.Role == "qc" }); i < 0 || plain.Checks[i].Verdict != "pass" || plain.Checks[i].Result != "it passed" {
		t.Errorf("checks: %+v", plain.Checks)
	}
	detailed, _ := rollup.ReportOf(h, "r-1", true)
	if detailed.Detail == nil || len(detailed.Detail.Lanes) != 4 || len(detailed.Detail.RoleResults) != 2 || len(detailed.Detail.CostPerRole) != 2 || detailed.Detail.NeedsOK == nil || detailed.Detail.NotDoneByRole == nil {
		t.Errorf("detailed report: %+v", detailed.Detail)
	}
}

func TestTraceKeepsTheNewestEventsOfTheShownLanes(t *testing.T) {
	t.Parallel()
	h := bakeryRequest(t)
	lanes, events, err := rollup.TraceOf(h, "r-1", "t3", 0)
	if err != nil || len(lanes) != 1 || lanes[0].Lane != "t3" {
		t.Fatalf("%v %v", lanes, err)
	}
	for _, e := range events {
		if e.Lane != "" && e.Lane != "t3" {
			t.Errorf("another lane's event: %+v", e)
		}
	}
	_, capped, _ := rollup.TraceOf(h, "r-1", "", 3)
	_, all, _ := rollup.TraceOf(h, "r-1", "", 0)
	if len(capped) != 3 || capped[2].Seq != all[len(all)-1].Seq {
		t.Errorf("capped %+v of %d", capped, len(all))
	}
}

func TestQualityDetailCountsRoleVerdictsSeveritiesAndRework(t *testing.T) {
	t.Parallel()
	h := bakeryRequest(t)
	q, err := rollup.QualityDetailOf(h, "r-1")
	if err != nil {
		t.Fatal(err)
	}
	if q.CatchRate == nil || *q.CatchRate != 1 || q.Found != 1 || q.Escaped == nil || len(q.Escaped) != 0 || q.FindingsBySeverity.Blocking != 1 ||
		q.ExtraTries != (rollup.TryCounts{Used: 1}) || len(q.ReworkByStep) != 1 || q.ReworkByStep[0] != (rollup.SentBack{From: "code-review", Kind: "retry-token", Count: 1}) {
		t.Errorf("quality: %+v", q)
	}
	i := slices.IndexFunc(q.Roles, func(r rollup.RoleVerdicts) bool { return r.Role == "code-review" })
	if i < 0 || q.Roles[i] != (rollup.RoleVerdicts{Role: "code-review", Runs: 2, Passed: 1, Failed: 1, Findings: 1}) {
		t.Errorf("roles: %+v", q.Roles)
	}
}

func TestScoreDataFillsEveryDayOfTheWindow(t *testing.T) {
	t.Parallel()
	h := bakeryRequest(t)
	now := time.Now()
	sc, err := rollup.ScoreDataOf(h, 5*24*time.Hour, now)
	if err != nil {
		t.Fatal(err)
	}
	if sc.Requests != 1 || sc.Merged != 1 || sc.Tokens != 150000 || sc.Seconds != 620 || sc.To-sc.From != 5*24*3600 {
		t.Errorf("score: %+v", sc)
	}
	if len(sc.ByDay) < 5 || len(sc.ByDay) > 6 {
		t.Fatalf("byDay has %d days", len(sc.ByDay))
	}
	reqs, tokens := 0, 0
	for i, d := range sc.ByDay {
		reqs += d.Requests
		tokens += d.Tokens
		if i > 0 && d.Date <= sc.ByDay[i-1].Date {
			t.Errorf("days out of order: %v", sc.ByDay)
		}
	}
	if reqs != 1 || tokens != 150000 || sc.ByDay[len(sc.ByDay)-1].Date != now.UTC().Format("2006-01-02") {
		t.Errorf("byDay: %+v", sc.ByDay)
	}
	if sc.Roles == nil || sc.Escalated == nil || sc.Outcomes == nil || sc.Proposals == nil || len(sc.Escalated) != 1 {
		t.Errorf("lists: %+v", sc)
	}
}
