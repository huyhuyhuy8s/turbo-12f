package engineer

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"text/template"
	"time"

	factory "github.com/huyle-gradion/turbo-12f/assets"
	"github.com/huyle-gradion/turbo-12f/internal/credhome"
	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/profile"
	t12project "github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/runner"
	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
	"github.com/huyle-gradion/turbo-12f/internal/skillmap"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

const (
	Role = "engineer"
	Step = "engineer"

	DefaultHarness        = t12project.DefaultHarness
	DefaultModel          = t12project.DefaultModel
	DefaultFixAttempts    = 3
	DefaultMaxTurns       = 60
	DefaultSessionTimeout = 20 * time.Minute
	DefaultCommandTimeout = 10 * time.Minute
	CheckAllowance        = 15 * time.Minute

	PromptFile = "prompts/engineer-v2.md"
)

var DefaultProtectedPaths = []string{".github/workflows/**", ".t12/**", agentsGlob}

const agentsGlob = ".agents/**"

type Commands struct {
	Build, Lint, Typecheck, Unit, UnitFiles, E2E []string
}

type Input struct {
	Home    record.Home
	Request string
	Lane    string

	Worktree   string
	BaseCommit string
	Brief      string

	Harness      string
	Model        string
	FixAttempts  int
	DiffCapLines int
	Docs         bool

	Commands     Commands
	TestGlobs    []string
	SourceGlobs  []string
	ExcludePaths []string

	Resume string

	RequirementIDs []string
	ScenarioIDs    []string
	Keeps          []string
	GuardsOnly     bool
	ProtectedPaths []string
	ReadOnly       []string
	Staging        string
	Deps           []string
	Sandbox        string
	Image          string
	Cage           *sandbox.Lane
	Screens        []string
	RiskTags       []string
	PlannedFiles   []string
	Integrations   bool

	Thinking       string
	MaxTurns       int
	SessionTimeout time.Duration
	CommandTimeout time.Duration
	MaxCostUSD     *float64

	AgyCmd     []string
	OmpCmd     []string
	OmpProfile string
	Environ    []string
	RealHome   string

	Session func(omprpc.Spec) omprpc.Outcome
	Gate    func(candidate string) ([]record.Finding, error)
	Exec    func(runner.Spec) (runner.Observation, error)
}

type Result struct {
	Verdict             record.Verdict
	Candidate           string
	Summary             string
	Tests               []string
	Requirements        []string
	Scenarios           []string
	Findings            []record.Finding
	Sessions            int
	FixAttemptsUsed     int
	DiffLines           int
	ExecutionFailure    bool
	SessionStatus       string
	RateLimited         bool
	Question            string
	QuestionOptions     []string
	QuestionRecommended string
	QuestionTechnical   string
	QuestionCategory    string
	DiffCap             bool
	TurnCap             bool
	Backend             string
	Cost                record.Cost
	Report              record.RoleReport
	ReportRef           record.Ref
}

var laneRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)

func (in *Input) normalize() error {
	if in.Home.Dir == "" || in.Request == "" || in.Lane == "" {
		return errors.New("engineer: Home, Request and Lane are required")
	}
	if !laneRe.MatchString(in.Lane) || !laneRe.MatchString(in.Request) {
		return fmt.Errorf("engineer: bad request or lane id %q/%q", in.Request, in.Lane)
	}
	if !filepath.IsAbs(in.Worktree) {
		return fmt.Errorf("engineer: Worktree must be an absolute path, got %q", in.Worktree)
	}
	if strings.TrimSpace(in.Brief) == "" || in.BaseCommit == "" {
		return errors.New("engineer: Brief and BaseCommit are required")
	}
	if len(in.Commands.Build) == 0 || len(in.Commands.UnitFiles) == 0 {
		return errors.New("engineer: Commands.Build and Commands.UnitFiles are required")
	}
	if !slices.ContainsFunc(in.Commands.UnitFiles, func(s string) bool { return strings.Contains(s, "{files}") }) {
		return errors.New("engineer: Commands.UnitFiles must contain {files}")
	}
	if len(in.TestGlobs) == 0 {
		return errors.New("engineer: TestGlobs are required: they say which files are tests")
	}
	switch in.Harness {
	case "":
		in.Harness = DefaultHarness
	case "agy", "omp", "claude":
	default:
		return fmt.Errorf("engineer: unknown harness %q (agy, omp or claude)", in.Harness)
	}
	rm := t12project.NormalizeRoleModel(t12project.RoleModel{Harness: in.Harness, Model: in.Model, Thinking: in.Thinking})
	in.Model, in.Thinking = rm.Model, rm.Thinking
	switch {
	case in.FixAttempts == 0:
		in.FixAttempts = DefaultFixAttempts
	case in.FixAttempts < 0:
		in.FixAttempts = 0
	}
	if in.DiffCapLines < 0 {
		return errors.New("engineer: DiffCapLines cannot be negative")
	}
	if in.MaxTurns <= 0 {
		in.MaxTurns = DefaultMaxTurns
	}
	if in.SessionTimeout <= 0 {
		in.SessionTimeout = DefaultSessionTimeout
	}
	if in.CommandTimeout <= 0 {
		in.CommandTimeout = DefaultCommandTimeout
	}
	if in.ProtectedPaths == nil {
		in.ProtectedPaths = DefaultProtectedPaths
	}
	// agy loads `.agents/` (hooks, MCP servers) and runs it on the host, so no lane may write it,
	// whatever the project protects.
	if !slices.Contains(in.ProtectedPaths, agentsGlob) {
		in.ProtectedPaths = append(slices.Clone(in.ProtectedPaths), agentsGlob)
	}
	if len(in.AgyCmd) == 0 {
		in.AgyCmd = []string{"agy"}
	}
	if len(in.OmpCmd) == 0 {
		in.OmpCmd = []string{"omp"}
	}
	if in.Environ == nil {
		in.Environ = os.Environ()
	}
	if in.RealHome == "" {
		in.RealHome = credhome.Dir()
	}
	if in.Deps == nil {
		if _, err := os.Lstat(filepath.Join(in.Worktree, "node_modules")); err == nil {
			in.Deps = []string{"node_modules"}
		}
	}
	for _, dep := range in.Deps {
		if !profile.IsRelative(dep) {
			return fmt.Errorf("engineer: dependency %q must be a path inside the worktree", dep)
		}
	}
	switch in.Sandbox {
	case "", "auto", "landlock", "docker", "none":
	default:
		return fmt.Errorf("engineer: unknown sandbox %q", in.Sandbox)
	}
	return nil
}

type run struct {
	in          Input
	tree        gitio.Tree
	base        string
	scratch     string
	context     []record.ContextItem
	docs        []string
	prod        *project
	started     time.Time
	promptTmpl  *template.Template
	promptSHA   string
	skillText   string
	skillItems  []record.ContextItem
	res         Result
	refs        []record.Ref
	did         []string
	rounds       int
	gateErr      error
	trimOffered  bool
	baseE2ECache map[string][]Failure
}

func Run(in Input) (Result, error) {
	if err := in.normalize(); err != nil {
		return Result{}, err
	}
	scratch, err := os.MkdirTemp("", "t12-engineer-")
	if err != nil {
		return Result{}, err
	}
	defer os.RemoveAll(scratch)
	r := &run{in: in, tree: gitio.Tree{Dir: in.Worktree}, scratch: scratch, started: time.Now()}
	if err := r.prepare(); err != nil {
		return Result{}, err
	}
	defer r.prod.close()
	if err := r.loop(); err != nil {
		return Result{}, err
	}
	if err := r.finish(); err != nil {
		return Result{}, err
	}
	return r.res, nil
}

func (r *run) prepare() error {
	in := r.in
	if !gitio.Exec.IsRepo(in.Worktree) {
		return fmt.Errorf("engineer: %s is not a git worktree", in.Worktree)
	}
	base, err := gitio.Exec.RevParse(in.Worktree, in.BaseCommit+"^{commit}")
	if err != nil {
		return fmt.Errorf("engineer: base commit %s: %w", in.BaseCommit, err)
	}
	r.base = base
	if _, err := gitio.Run(in.Worktree, "merge-base", "--is-ancestor", base, "HEAD"); err != nil {
		return fmt.Errorf("engineer: the worktree's HEAD is not on base %.12s", base)
	}
	if in.Resume == "" {
		head, err := r.tree.Head()
		if err != nil {
			return err
		}
		if head != base {
			return fmt.Errorf("engineer: the worktree is at %.12s, not at base %.12s, and no Resume finding explains the work on it", head, base)
		}
	}
	prod, err := newProject(in)
	if err != nil {
		return err
	}
	r.prod = prod
	rawPrompt, err := factory.Files.ReadFile(PromptFile)
	if err != nil {
		return fmt.Errorf("engineer: %w", err)
	}
	promptTmpl, err := template.New("engineer").Funcs(template.FuncMap{"join": strings.Join}).Parse(string(rawPrompt))
	if err != nil {
		return fmt.Errorf("engineer prompt %s: %w", PromptFile, err)
	}
	skillText, skillItems, err := skillmap.ForContext(Role, contextTags(in))
	if err != nil {
		return fmt.Errorf("engineer: %w", err)
	}
	r.promptTmpl, r.promptSHA = promptTmpl, store.SHA256(rawPrompt)
	r.skillText, r.skillItems = skillText, skillItems
	return nil
}

func (r *run) loop() error {
	in := r.in
	defer func() { r.res.FixAttemptsUsed = max(r.rounds-1, 0) }()
	failuresText, previous := "", ""
	for n := 0; ; n++ {
		sess, err := r.runSession(n, failuresText, previous)
		if err != nil {
			return err
		}
		if r.gateErr != nil {
			return r.gateErr
		}
		if sess.escalation != "" {
			r.res.Verdict, r.res.Question = record.Blocked, sess.escalation
			r.res.QuestionOptions, r.res.QuestionRecommended, r.res.QuestionTechnical, r.res.QuestionCategory = sess.options, sess.recommended, sess.technical, sess.category
			return nil
		}
		if sess.checked {
			r.res.Summary, r.res.Tests = sess.final.Summary, sess.final.Tests
			r.res.Requirements, r.res.Scenarios = sess.final.Requirements, sess.final.Scenarios
			r.res.Candidate, previous = sess.candidate, sess.final.Summary
			if len(sess.failures) == 0 {
				r.res.Verdict, r.res.Findings = record.Pass, nil
				return nil
			}
			r.res.Findings, r.res.Verdict = findingsOf(sess.failures), record.Fail
			r.res.DiffCap = slices.ContainsFunc(sess.failures, func(f Failure) bool { return f.Check == CheckDiffCap })
			if r.res.DiffCap || r.rounds > in.FixAttempts {
				return nil
			}
			failuresText = failureText(sess.failures)
			continue
		}
		if r.res.Candidate != "" {
			if err := r.tree.MoveBranchTo(r.base); err != nil {
				return err
			}
			r.res.Candidate = ""
		}
		r.res.SessionStatus = sess.outcome.Status
		if sess.outcome.Status == omprpc.StatusTurnCap {
			r.res.Verdict, r.res.TurnCap = record.Fail, true
			r.res.Findings = []record.Finding{{ID: "engineer:session:" + sess.outcome.Status, Severity: record.Blocking, Rule: CheckTurnCap,
				Message: fmt.Sprintf("the session ran out of turns before it finished (%s). Its work is still in the worktree, uncommitted: read `git status` and `git diff` first and continue from it instead of starting over", sess.outcome.Detail)}}
			return nil
		}
		r.res.Verdict, r.res.ExecutionFailure = record.Blocked, true
		r.res.RateLimited = sess.outcome.Status == omprpc.StatusRateLimited
		r.res.Findings = []record.Finding{{ID: "engineer:session:" + sess.outcome.Status, Severity: record.Blocking, Rule: "execution-failure",
			Message: fmt.Sprintf("the session ended %q: %s", sess.outcome.Status, sess.outcome.Detail)}}
		return nil
	}
}

func (r *run) check(summary string) (string, []Failure, error) {
	attempt := r.rounds
	r.rounds++
	candidate, err := r.commit(attempt, summary)
	if err != nil {
		return "", nil, err
	}
	r.res.Candidate = candidate
	failures, err := r.verify(candidate, attempt)
	if err != nil || len(failures) > 0 || r.in.Gate == nil {
		return candidate, failures, err
	}
	findings, err := r.in.Gate(candidate)
	if err != nil {
		return candidate, nil, err
	}
	for _, f := range findings {
		if f.Severity != record.Blocking {
			continue
		}
		failures = append(failures, Failure{Check: cmp.Or(f.Rule, "check"), Subject: f.Path, Message: f.Message})
	}
	r.note("Checked candidate %.12s inside the session: %d failure(s)", candidate, len(failures))
	return candidate, failures, nil
}

func (r *run) note(format string, args ...any) { r.did = append(r.did, fmt.Sprintf(format, args...)) }
