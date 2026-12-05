package project_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/project"
)

const validProject = `{
  "name": "bakery",
  "type": "web-blog",
  "stack": "Hono on Workers",
  "commands": {
    "install": ["npm", "ci"],
    "build": ["npm", "run", "build"],
    "lint": ["npm", "run", "lint"],
    "typecheck": ["npm", "run", "typecheck"],
    "unit": ["npm", "test"],
    "unit_files": ["npx", "vitest", "run", "{files}"],
    "deploy_dry_run": ["npm", "run", "deploy:dry-run"]
  },
  "globs": {"test": ["test/**/*.test.ts"], "source": ["src/**"]}
}`

func parse(t *testing.T, projectJSON string, prefs *string) (project.Config, []string) {
	t.Helper()
	var p []byte
	if prefs != nil {
		p = []byte(*prefs)
	}
	return project.Parse([]byte(projectJSON), p)
}

func mustParse(t *testing.T, projectJSON string, prefs *string) project.Config {
	t.Helper()
	cfg, problems := parse(t, projectJSON, prefs)
	if len(problems) > 0 {
		t.Fatalf("unexpected problems: %v", problems)
	}
	return cfg
}

//go:fix inline
func str(s string) *string { return new(s) }

func mustProblem(t *testing.T, projectJSON string, prefs *string, want string) {
	t.Helper()
	_, problems := parse(t, projectJSON, prefs)
	for _, p := range problems {
		if strings.Contains(p, want) {
			return
		}
	}
	t.Fatalf("no problem containing %q in %v", want, problems)
}

func replace(t *testing.T, s, old, new string) string {
	t.Helper()
	if !strings.Contains(s, old) {
		t.Fatalf("%q not in fixture", old)
	}
	return strings.Replace(s, old, new, 1)
}

func TestProjectDefaults(t *testing.T) {
	cfg := mustParse(t, validProject, nil)
	if cfg.Project.Branches.Staging != "staging" || cfg.Project.Branches.Main != "main" {
		t.Fatalf("branches: %+v", cfg.Project.Branches)
	}
	if cfg.Project.Delivery.Target != "cloudflare-workers" || cfg.Project.Schema != 1 {
		t.Fatalf("defaults not applied: %+v", cfg.Project)
	}
	prefs := cfg.Preferences
	if prefs.Roles.Default.Harness != "agy" || prefs.Roles.Default.Model != "gemini-4-neon" {
		t.Fatalf("role defaults: %+v", prefs.Roles)
	}
	if prefs.Budgets.RetryTokensPerTask != 2 || prefs.Budgets.FixAttemptsPerLane != 3 || prefs.Budgets.DiffCapLines != project.DefaultDiffCapLines {
		t.Fatalf("budget defaults: %+v", prefs.Budgets)
	}
	if prefs.QC.UnitTimeoutS != project.DefaultUnitTimeoutS || prefs.UnitTimeout() != 60*time.Second {
		t.Fatalf("qc timeout default: %+v", prefs.QC)
	}
	if prefs.MergePolicy.Mode != "rules" || len(prefs.MergePolicy.Rules) != 4 {
		t.Fatalf("merge policy default: %+v", prefs.MergePolicy)
	}
	if cfg.HasPreferences {
		t.Fatal("no preferences file was given")
	}
}

func TestPreferencesOverrideOnlyWhatTheyName(t *testing.T) {
	cfg := mustParse(t, validProject, new(`{"budgets": {"fix_attempts_per_lane": 5}, "roles": {"default": {"harness": "omp"}}}`))
	p := cfg.Preferences
	if p.Budgets.FixAttemptsPerLane != 5 || p.Roles.Default.Harness != "omp" {
		t.Fatalf("overrides lost: %+v", p)
	}
	if p.Budgets.RetryTokensPerTask != 2 || p.Roles.Default.Model != "gemini-4-neon" {
		t.Fatalf("unnamed keys must keep their defaults: %+v", p)
	}
	if !cfg.PreferenceKeys["budgets.fix_attempts_per_lane"] || cfg.PreferenceKeys["budgets.retry_tokens_per_task"] {
		t.Fatalf("keys the file set: %v", cfg.PreferenceKeys)
	}
}

func TestProjectRejects(t *testing.T) {
	cases := []struct{ name, json, want string }{
		{"not json", `{"name":`, "not valid JSON"},
		{"not an object", `[]`, "must be a JSON object"},
		{"missing name", replace(t, validProject, `"name": "bakery",`, ""), "name: required and missing"},
		{"missing command", replace(t, validProject, `"build": ["npm", "run", "build"],`, ""), "commands.build: required and missing"},
		{"unknown type", replace(t, validProject, `"web-blog"`, `"mobile-app"`), "type: must be one of web-blog"},
		{"unknown key", replace(t, validProject, `"stack"`, `"flavour": 1, "stack"`), "flavour: unknown setting"},
		{"unknown nested key", replace(t, validProject, `"globs": {`, `"globs": {"docs": ["x"],`), "globs.docs: unknown setting"},
		{"shell line", replace(t, validProject, `["npm", "test"]`, `["npm test && echo done"]`), "is a shell line"},
		{"empty argv", replace(t, validProject, `["npm", "test"]`, `[]`), "commands.unit: must be a non-empty argv"},
		{"argv of numbers", replace(t, validProject, `["npm", "test"]`, `["npm", 1]`), "commands.unit: must be a non-empty argv"},
		{"unit_files without placeholder", replace(t, validProject, `, "{files}"`, ``), "commands.unit_files: must contain {files}"},
		{"placeholder elsewhere", replace(t, validProject, `["npm", "test"]`, `["npm", "{files}"]`), "only for commands.unit_files"},
		{"bypass flag", replace(t, validProject, `["npm", "test"]`, `["npm", "test", "--no-sandbox"]`), "forbidden"},
		{"no test globs", replace(t, validProject, `"test": ["test/**/*.test.ts"]`, `"test": []`), "globs.test"},
		{"bad glob", replace(t, validProject, `"src/**"`, `"src/[z-a]"`), "globs.source"},
		{"same branches", replace(t, validProject, `"stack"`, `"branches": {"staging": "main", "main": "main"}, "stack"`), "must differ"},
		{"bad branch", replace(t, validProject, `"stack"`, `"branches": {"staging": "my branch"}, "stack"`), "not a usable branch name"},
		{"wrong schema", replace(t, validProject, `"stack"`, `"schema": 2, "stack"`), "schema: must be between 1 and 1"},
		{"object where leaf", replace(t, validProject, `"stack": "Hono on Workers"`, `"stack": {"a": 1}`), "stack: must be a non-empty string"},
		{"leaf where object", replace(t, validProject, `"globs": {"test": ["test/**/*.test.ts"], "source": ["src/**"]}`, `"globs": 3`), "globs: must be an object"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) { mustProblem(t, c.json, nil, c.want) })
	}
}

func TestPreferencesRejects(t *testing.T) {
	cases := []struct{ name, json, want string }{
		{"tokens above range", `{"budgets": {"retry_tokens_per_task": 6}}`, "budgets.retry_tokens_per_task: must be between 0 and 5, got 6"},
		{"tokens below range", `{"budgets": {"retry_tokens_per_task": -1}}`, "budgets.retry_tokens_per_task: must be between 0 and 5"},
		{"fix attempts zero", `{"budgets": {"fix_attempts_per_lane": 0}}`, "budgets.fix_attempts_per_lane: must be between 1 and 5, got 0"},
		{"fraction", `{"budgets": {"fix_attempts_per_lane": 2.5}}`, "budgets.fix_attempts_per_lane: must be a whole number"},
		{"string for number", `{"budgets": {"diff_cap_lines": "400"}}`, "budgets.diff_cap_lines: must be a whole number"},
		{"diff cap negative", `{"budgets": {"diff_cap_lines": -1}}`, "budgets.diff_cap_lines: must be between 0 and 10000"},
		{"diff cap above max", `{"budgets": {"diff_cap_lines": 10001}}`, "budgets.diff_cap_lines: must be between 0 and 10000"},
		{"unit timeout string", `{"qc": {"unit_timeout_s": "60"}}`, "qc.unit_timeout_s: must be a whole number"},
		{"unit timeout negative", `{"qc": {"unit_timeout_s": -1}}`, "qc.unit_timeout_s: must be between 0 and 600"},
		{"unit timeout above max", `{"qc": {"unit_timeout_s": 601}}`, "qc.unit_timeout_s: must be between 0 and 600"},
		{"unknown harness", `{"roles": {"default": {"harness": "gpt"}}}`, "roles.default.harness: must be one of agy, omp"},
		{"empty model", `{"roles": {"default": {"model": ""}}}`, "roles.default.model: must be a non-empty string"},
		{"merge mode", `{"merge_policy": {"mode": "yolo"}}`, "merge_policy.mode: must be one of rules, auto"},
		{"merge rules not strings", `{"merge_policy": {"rules": [1]}}`, "merge_policy.rules: must be a list"},
		{"unknown key", `{"budgets": {"infra_retries": 2}}`, "budgets.infra_retries: unknown setting"},
		{"invalid json", `{`, "not valid JSON"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) { mustProblem(t, validProject, new(c.json), project.PreferencesPath+": "+c.want) })
	}
}

func TestPreferencesNamingTheRemovedClassicFlowRunTheTeamFlow(t *testing.T) {
	cfg, problems := parse(t, validProject, new(`{"flow": "classic"}`))
	if len(problems) != 0 || cfg.Preferences.Flow != "" {
		t.Fatalf("flow %q, problems %v", cfg.Preferences.Flow, problems)
	}
	mustProblem(t, validProject, new(`{"flow": "solo"}`), project.PreferencesPath+": flow: must be one of team")
}

func TestEveryProblemIsReported(t *testing.T) {
	bad := replace(t, replace(t, validProject, `"name": "bakery",`, ""), `["npm", "test"]`, `["npm test"]`)
	_, problems := parse(t, bad, new(`{"budgets": {"retry_tokens_per_task": 9}}`))
	if len(problems) != 3 {
		t.Fatalf("want 3 problems, got %v", problems)
	}
}

func TestLoadCheckAndExplainOnDisk(t *testing.T) {
	dir := t.TempDir()
	if problems := project.Check(dir); len(problems) != 1 || !strings.Contains(problems[0], "missing") {
		t.Fatalf("empty repo: %v", problems)
	}
	if _, _, err := project.Load(dir); err == nil {
		t.Fatal("Load must fail without a project file")
	}
	write := func(path, text string) {
		t.Helper()
		full := filepath.Join(dir, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(project.ConfigPath, validProject)
	if problems := project.Check(dir); len(problems) != 0 {
		t.Fatalf("project alone must pass: %v", problems)
	}
	write(project.PreferencesPath, `{"budgets": {"retry_tokens_per_task": 4}}`)
	prod, prefs, err := project.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if prod.Name != "bakery" || prefs.Budgets.RetryTokensPerTask != 4 || prefs.Budgets.FixAttemptsPerLane != 3 {
		t.Fatalf("loaded %+v %+v", prod, prefs)
	}

	text, err := project.Explain(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"name = \"bakery\"\n    from .t12/config.json:",
		"branches.staging = \"staging\"\n    from default:",
		"budgets.retry_tokens_per_task = 4\n    from .t12/preferences.json:",
		"budgets.fix_attempts_per_lane = 3\n    from default:",
		"roles.default.model = \"gemini-4-neon\"\n    from default:",
		"roles.default.thinking = \"medium\"\n    from default:",
		"safety group",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("explain lacks %q in:\n%s", want, text)
		}
	}

	write(project.PreferencesPath, `{"budgets": {"retry_tokens_per_task": 40}}`)
	if _, _, err := project.Load(dir); err == nil || !strings.Contains(err.Error(), "retry_tokens_per_task") {
		t.Fatalf("Load must name the bad key: %v", err)
	}
	if _, err := project.Explain(dir); err == nil {
		t.Fatal("Explain must refuse an invalid config")
	}
}

func TestExplainSaysWhenNoPreferencesFileExists(t *testing.T) {
	cfg := mustParse(t, validProject, nil)
	text, err := cfg.Explain()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "from default (no .t12/preferences.json)") {
		t.Fatalf("explain:\n%s", text)
	}
}

func TestWriteRoundTripsAndRefusesInvalid(t *testing.T) {
	dir := t.TempDir()
	cfg := mustParse(t, validProject, nil)
	if err := project.Write(dir, cfg.Project, project.DefaultPreferences()); err != nil {
		t.Fatal(err)
	}
	if problems := project.Check(dir); len(problems) != 0 {
		t.Fatal(problems)
	}
	bad := cfg.Project
	bad.Commands.Unit = nil
	if err := project.Write(t.TempDir(), bad, project.DefaultPreferences()); err == nil {
		t.Fatal("an invalid project must not be written")
	}
}

func TestPreferencesHash(t *testing.T) {
	a, b := project.DefaultPreferences(), project.DefaultPreferences()
	if a.Hash() != b.Hash() || len(a.Hash()) != 64 {
		t.Fatalf("hash must be stable: %s %s", a.Hash(), b.Hash())
	}
	b.Budgets.FixAttemptsPerLane = 4
	if a.Hash() == b.Hash() {
		t.Fatal("a changed preference must change the hash")
	}
}

func TestUnitFilesArgvExpandsPlaceholder(t *testing.T) {
	cfg := mustParse(t, validProject, nil)
	got := strings.Join(cfg.Project.Commands.UnitFilesArgv([]string{"test/a.test.ts", "test/b.test.ts"}), " ")
	if got != "npx vitest run test/a.test.ts test/b.test.ts" {
		t.Fatalf("argv: %s", got)
	}
}

func TestProjectNameMustBeASlug(t *testing.T) {
	mustProblem(t, replace(t, validProject, `"bakery"`, `"Bad Name"`), nil, "name: must be lowercase letters")
	mustParse(t, replace(t, validProject, `"bakery"`, `"sunrise-bakery-2"`), nil)
}

func TestClaudeIsAHarnessChoice(t *testing.T) {
	p := mustParse(t, validProject, str(`{"roles": {"default": {"harness": "claude", "model": "claude-sonnet-5-5"}}}`)).Preferences
	if p.Roles.Default.Harness != "claude" || p.Roles.Default.Model != "claude-sonnet-5-5" {
		t.Fatalf("role default %+v, want claude", p.Roles.Default)
	}
	t.Setenv("T12_HARNESS", "claude")
	t.Setenv("T12_MODEL", "")
	if got := project.HostRoleModel(); got != (project.RoleModel{Harness: "claude"}) {
		t.Errorf("host role model %+v, want claude with no model", got)
	}
	t.Setenv("T12_MODEL", "claude-opus-5-5")
	if got := project.HostRoleModel(); got != (project.RoleModel{Harness: "claude", Model: "claude-opus-5-5"}) {
		t.Errorf("host role model %+v, want claude-opus-5-5", got)
	}
}

func TestDiffCapDefaultsZeroDisableAndHostEnv(t *testing.T) {
	if project.DefaultDiffCapLines != 800 {
		t.Fatalf("DefaultDiffCapLines = %d, want 800", project.DefaultDiffCapLines)
	}
	zero := mustParse(t, validProject, new(`{"budgets": {"diff_cap_lines": 0}}`))
	if zero.Preferences.Budgets.DiffCapLines != 0 {
		t.Fatalf("diff_cap_lines 0 = %d, want 0", zero.Preferences.Budgets.DiffCapLines)
	}
	for _, tc := range []struct {
		raw  string
		want int
	}{
		{"", 800},
		{"0", 0},
		{"1200", 1200},
		{"10000", 10000},
	} {
		t.Setenv(project.DiffCapEnv, tc.raw)
		got, err := project.ParseHostDiffCapLines()
		if err != nil || got != tc.want {
			t.Fatalf("raw=%q: got (%d, %v), want (%d, nil)", tc.raw, got, err, tc.want)
		}
		if def := project.DefaultPreferences().Budgets.DiffCapLines; def != tc.want {
			t.Fatalf("raw=%q: DefaultPreferences DiffCapLines = %d, want %d", tc.raw, def, tc.want)
		}
	}
	for _, bad := range []string{"-1", "abc", "10001"} {
		t.Setenv(project.DiffCapEnv, bad)
		if _, err := project.ParseHostDiffCapLines(); err == nil {
			t.Fatalf("raw=%q: expected error, got nil", bad)
		}
		if def := project.DefaultPreferences().Budgets.DiffCapLines; def != 800 {
			t.Fatalf("raw=%q: fallback DiffCapLines = %d, want 800", bad, def)
		}
	}
	t.Setenv(project.DiffCapEnv, "1500")
	kept := mustParse(t, validProject, new(`{"budgets": {"diff_cap_lines": 400}}`))
	if kept.Preferences.Budgets.DiffCapLines != 400 {
		t.Fatalf("committed file must win over host env: got %d, want 400", kept.Preferences.Budgets.DiffCapLines)
	}
}

func TestLegacyCombinedAgyModelNormalizesIntoModelAndThinking(t *testing.T) {
	cfg := mustParse(t, validProject, str(`{"roles": {"default": {"harness": "agy", "model": "gemini-4-neon-high"}}}`))
	if cfg.Preferences.Roles.Default.Model != "gemini-4-neon" {
		t.Fatalf("model = %q, want gemini-4-neon", cfg.Preferences.Roles.Default.Model)
	}
	text, err := cfg.Explain()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "roles.default.thinking = \"high\"\n    from .t12/preferences.json:") {
		t.Fatalf("explain missing normalized thinking attributed to preferences.json:\n%s", text)
	}
	mustProblem(t, validProject, str(`{"roles": {"default": {"harness": "agy", "model": "gemini-4-neon", "thinking": "turbo"}}}`),
		"roles.default.thinking: must be one of")
	mustProblem(t, validProject, str(`{"roles": {"default": {"harness": "agy", "model": "gemini-4-neon", "thinking": "max"}}}`),
		"roles.default.thinking: agy supports")
	mustProblem(t, validProject, str(`{"roles": {"default": {"harness": "agy", "model": "gemini-4-neon", "thinking": "off"}}}`),
		"roles.default.thinking: agy supports")
	mustProblem(t, validProject, str(`{"roles": {"default": {"harness": "claude", "model": "claude-sonnet-5-5", "thinking": "minimal"}}}`),
		"roles.default.thinking: claude supports")
	offOmp := mustParse(t, validProject, str(`{"roles": {"default": {"harness": "omp", "model": "anthropic/claude-sonnet-5-5", "thinking": "off"}}}`))
	if offOmp.Preferences.Roles.Default.Thinking != "off" {
		t.Fatalf("omp should accept off thinking: %+v", offOmp.Preferences.Roles.Default)
	}

	explicit := mustParse(t, validProject, str(`{"roles": {"default": {"harness": "agy", "model": "gemini-4-neon-high", "thinking": "xhigh"}}}`))
	if explicit.Preferences.Roles.Default.Model != "gemini-4-neon" || explicit.Preferences.Roles.Default.Thinking != "xhigh" {
		t.Fatalf("explicit thinking should win over suffix: %+v", explicit.Preferences.Roles.Default)
	}

	for _, tc := range []struct{ in, base, effort string }{
		{"gemini-4-neon-medium", "gemini-4-neon", "medium"},
		{"gemini-4-neon-high", "gemini-4-neon", "high"},
		{"gemini-4-neon-xhigh", "gemini-4-neon", "xhigh"},
		{"gemini-4-hydrogen-low", "gemini-4-hydrogen", "low"},
		{"gemini-4-neon", "gemini-4-neon", ""},
		{"anthropic/claude-sonnet-5-5", "anthropic/claude-sonnet-5-5", ""},
		{"gpt-oss-120b-medium", "gpt-oss-120b-medium", ""},
	} {
		base, effort := project.SplitAgyModel(tc.in)
		if base != tc.base || effort != tc.effort {
			t.Errorf("SplitAgyModel(%q) = (%q, %q), want (%q, %q)", tc.in, base, effort, tc.base, tc.effort)
		}
	}

	ompCfg := mustParse(t, validProject, str(`{"roles": {"default": {"harness": "omp", "model": "anthropic/claude-sonnet-5-5"}}}`))
	if ompCfg.Preferences.Roles.Default.Thinking != "" {
		t.Fatalf("omp prefs without thinking leaked host thinking: %+v", ompCfg.Preferences.Roles.Default)
	}

	t.Setenv("T12_HARNESS", "omp")
	t.Setenv("T12_MODEL", "anthropic/claude-sonnet-5-5")
	t.Setenv("T12_THINKING", "xhigh")
	sameOmp := mustParse(t, validProject, str(`{"roles": {"default": {"harness": "omp", "model": "anthropic/claude-sonnet-5-5"}}}`))
	if sameOmp.Preferences.Roles.Default.Thinking != "" {
		t.Fatalf("existing omp project without thinking leaked same-harness host thinking: %+v", sameOmp.Preferences.Roles.Default)
	}

	t.Setenv("T12_HARNESS", "agy")
	t.Setenv("T12_MODEL", "gemini-4-neon")
	t.Setenv("T12_THINKING", "xhigh")
	sameAgy := mustParse(t, validProject, str(`{"roles": {"default": {"harness": "agy", "model": "gemini-4-neon"}}}`))
	if sameAgy.Preferences.Roles.Default.Thinking != "medium" {
		t.Fatalf("existing agy project without thinking leaked host thinking: %+v", sameAgy.Preferences.Roles.Default)
	}

	t.Setenv("T12_HARNESS", "omp")
	t.Setenv("T12_MODEL", "anthropic/claude-sonnet-5-5")
	t.Setenv("T12_THINKING", "")
	agyOverride := mustParse(t, validProject, str(`{"roles": {"default": {"harness": "agy"}}}`))
	if agyOverride.Preferences.Roles.Default != (project.RoleModel{Harness: "agy", Model: "gemini-4-neon", Thinking: "medium"}) {
		t.Fatalf("harness override leaked host omp model/thinking: %+v", agyOverride.Preferences.Roles.Default)
	}

	t.Setenv("T12_HARNESS", "")
	t.Setenv("T12_MODEL", "gemini-4-hydrogen")
	t.Setenv("T12_THINKING", "high")
	if got := project.HostRoleModel(); got != (project.RoleModel{Harness: "agy", Model: "gemini-4-hydrogen", Thinking: "high"}) {
		t.Errorf("HostRoleModel() with unset harness = %+v", got)
	}
	t.Setenv("T12_THINKING", "max")
	if got := project.HostRoleModel(); got != (project.RoleModel{Harness: "agy", Model: "gemini-4-hydrogen", Thinking: "medium"}) {
		t.Errorf("HostRoleModel() with unsupported agy max thinking = %+v", got)
	}

	t.Setenv("T12_HARNESS", "agy")
	t.Setenv("T12_MODEL", "gemini-4-hydrogen")
	t.Setenv("T12_THINKING", "high")
	if got := project.HostRoleModel(); got != (project.RoleModel{Harness: "agy", Model: "gemini-4-hydrogen", Thinking: "high"}) {
		t.Errorf("HostRoleModel() = %+v", got)
	}
	t.Setenv("T12_MODEL", "gemini-4-neon-xhigh")
	t.Setenv("T12_THINKING", "")
	if got := project.HostRoleModel(); got != (project.RoleModel{Harness: "agy", Model: "gemini-4-neon", Thinking: "xhigh"}) {
		t.Errorf("HostRoleModel() legacy = %+v", got)
	}
}

func TestProjectThinkingFieldsAndSetPreference(t *testing.T) {
	checkEnum := func(cfg project.Config, want []string) {
		t.Helper()
		fields, err := cfg.Fields()
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range fields {
			if f.Key == "roles.default.thinking" {
				if !slices.Equal(f.Enum, want) {
					t.Fatalf("thinking enum = %v, want %v", f.Enum, want)
				}
				return
			}
		}
		t.Fatal("roles.default.thinking missing from Fields()")
	}

	checkEnum(mustParse(t, validProject, str(`{"roles":{"default":{"harness":"agy"}}}`)), []string{"low", "medium", "high", "xhigh"})
	checkEnum(mustParse(t, validProject, str(`{"roles":{"default":{"harness":"omp"}}}`)), []string{"default", "off", "minimal", "low", "medium", "high", "xhigh", "max"})
	checkEnum(mustParse(t, validProject, str(`{"roles":{"default":{"harness":"claude"}}}`)), []string{"default", "low", "medium", "high", "xhigh", "max"})

	ompWithThinking := []byte(`{"schema":1,"roles":{"default":{"harness":"omp","model":"anthropic/claude-sonnet-5-5","thinking":"high"}}}`)
	cleared, _, err := project.SetPreference([]byte(validProject), ompWithThinking, "roles.default.thinking", "default")
	if err != nil {
		t.Fatalf("clear thinking with default: %v", err)
	}
	cfg := mustParse(t, validProject, str(string(cleared)))
	if cfg.Preferences.Roles.Default.Thinking != "" {
		t.Fatalf("clearing thinking left %+v", cfg.Preferences.Roles.Default)
	}

	clearedEmpty, _, err := project.SetPreference([]byte(validProject), ompWithThinking, "roles.default.thinking", "")
	if err != nil {
		t.Fatalf("clear thinking with empty string: %v", err)
	}
	cfgEmpty := mustParse(t, validProject, str(string(clearedEmpty)))
	if cfgEmpty.Preferences.Roles.Default.Thinking != "" {
		t.Fatalf("clearing thinking with empty left %+v", cfgEmpty.Preferences.Roles.Default)
	}

	agyPrefs := []byte(`{"schema":1,"roles":{"default":{"harness":"agy","model":"gemini-4-neon","thinking":"medium"}}}`)
	if _, _, err := project.SetPreference([]byte(validProject), agyPrefs, "roles.default.model", "gemini-4-neon-high"); err == nil || !strings.Contains(err.Error(), "roles.default.thinking") {
		t.Fatalf("combined model slug should be rejected: %v", err)
	}
	if _, _, err := project.SetPreference([]byte(validProject), agyPrefs, "roles.default.thinking", "max"); err == nil || !strings.Contains(err.Error(), "agy supports") {
		t.Fatalf("max thinking on agy should be rejected: %v", err)
	}
}

func TestContextMaxIssueInputsPreference(t *testing.T) {
	p := mustParse(t, validProject, str(`{"context": {"max_issue_inputs": 8}}`)).Preferences
	if got := p.MaxIssueInputs(); got != 8 {
		t.Fatalf("MaxIssueInputs() = %d, want 8", got)
	}
	mustProblem(t, validProject, str(`{"context": {"max_issue_inputs": 0}}`), "context.max_issue_inputs: must be between 1 and 20")
	mustProblem(t, validProject, str(`{"context": {"max_issue_inputs": 25}}`), "context.max_issue_inputs: must be between 1 and 20")
}

func TestWaitHoursIsTheLimitOfAWaitOnAPerson(t *testing.T) {
	cases := []struct {
		name  string
		prefs *string
		want  time.Duration
	}{
		{"no preferences file", nil, 24 * time.Hour},
		{"unset", str(`{}`), 24 * time.Hour},
		{"zero is the default", str(`{"budgets": {"wait_hours": 0}}`), 24 * time.Hour},
		{"override", str(`{"budgets": {"wait_hours": 6}}`), 6 * time.Hour},
		{"negative never pauses", str(`{"budgets": {"wait_hours": -1}}`), 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := mustParse(t, validProject, c.prefs).Preferences.Budgets.WaitLimit(); got != c.want {
				t.Fatalf("WaitLimit() = %v, want %v", got, c.want)
			}
		})
	}
	mustProblem(t, validProject, str(`{"budgets": {"wait_hours": -2}}`), "budgets.wait_hours: must be between -1 and 720")
	mustProblem(t, validProject, str(`{"budgets": {"wait_hours": 721}}`), "budgets.wait_hours: must be between -1 and 720")
}

func TestPerRoleOverridesInheritanceValidationAndClearing(t *testing.T) {
	t.Setenv("T12_HARNESS", "")
	t.Setenv("T12_MODEL", "")
	t.Setenv("T12_THINKING", "")

	plain := mustParse(t, validProject, str(`{"roles": {"default": {"harness": "agy", "model": "gemini-4-neon", "thinking": "medium"}}}`)).Preferences
	if got := plain.Roles.For("code-review"); got != plain.Roles.Default {
		t.Fatalf("without overrides Roles.For(code-review) = %+v, want default %+v", got, plain.Roles.Default)
	}

	sameHarness := mustParse(t, validProject, str(`{"roles": {"default": {"harness": "agy", "model": "gemini-4-neon", "thinking": "medium"}, "review": {"thinking": "xhigh"}}}`)).Preferences
	if got := sameHarness.Roles.For("code-review"); got != (project.RoleModel{Harness: "agy", Model: "gemini-4-neon", Thinking: "xhigh"}) {
		t.Fatalf("same-harness partial override = %+v", got)
	}
	if got := sameHarness.Roles.For("deslop"); got != (project.RoleModel{Harness: "agy", Model: "gemini-4-neon", Thinking: "xhigh"}) {
		t.Fatalf("deslop should map to review override: %+v", got)
	}
	if got := sameHarness.Roles.For("engineer"); got != sameHarness.Roles.Default {
		t.Fatalf("engineer should stay on default: %+v", got)
	}

	cross := mustParse(t, validProject, str(`{
		"roles": {
			"default": {"harness": "agy", "model": "gemini-4-neon", "thinking": "medium"},
			"review": {"harness": "omp", "model": "anthropic/claude-sonnet-5-5"},
			"judge": {"harness": "claude", "model": "claude-opus-5-5", "thinking": "high"},
			"explorer": {"model": "gemini-4-hydrogen", "thinking": "high"},
			"observer": {"harness": "omp", "model": "openai/gpt-5"}
		}
	}`)).Preferences
	if got := cross.Roles.For("red-team"); got != (project.RoleModel{Harness: "omp", Model: "anthropic/claude-sonnet-5-5", Thinking: ""}) {
		t.Fatalf("cross-harness review leaked default model/thinking: %+v", got)
	}
	if got := cross.Roles.For("spec-gate"); got != (project.RoleModel{Harness: "claude", Model: "claude-opus-5-5", Thinking: "high"}) {
		t.Fatalf("judge override = %+v", got)
	}
	if got := cross.Roles.For("qc-explorer"); got != (project.RoleModel{Harness: "agy", Model: "gemini-4-hydrogen", Thinking: "high"}) {
		t.Fatalf("explorer override = %+v", got)
	}
	if got := cross.Roles.For("observer"); got != (project.RoleModel{Harness: "omp", Model: "openai/gpt-5", Thinking: ""}) {
		t.Fatalf("observer override = %+v", got)
	}

	mustProblem(t, validProject, str(`{"roles": {"default": {"harness": "agy", "model": "gemini-4-neon"}, "review": {"thinking": "max"}}}`),
		"roles.review.thinking: agy supports")
	mustProblem(t, validProject, str(`{"roles": {"default": {"harness": "agy", "model": "gemini-4-neon"}, "judge": {"harness": "claude", "thinking": "minimal"}}}`),
		"roles.judge.thinking: claude supports")

	cfgCross := mustParse(t, validProject, str(`{"roles": {"default": {"harness": "agy"}, "review": {"harness": "omp"}}}`))
	fields, err := cfgCross.Fields()
	if err != nil {
		t.Fatal(err)
	}
	var defEnum, revEnum []string
	for _, f := range fields {
		switch f.Key {
		case "roles.default.thinking":
			defEnum = f.Enum
		case "roles.review.thinking":
			revEnum = f.Enum
		}
	}
	if !slices.Equal(defEnum, []string{"low", "medium", "high", "xhigh"}) {
		t.Fatalf("roles.default.thinking enum = %v", defEnum)
	}
	if !slices.Equal(revEnum, []string{"default", "off", "minimal", "low", "medium", "high", "xhigh", "max"}) {
		t.Fatalf("roles.review.thinking enum = %v", revEnum)
	}

	updated, safety, err := project.SetPreference([]byte(validProject), nil, "roles.review.harness", "omp")
	if err != nil || safety {
		t.Fatalf("set roles.review.harness: %v safety=%v", err, safety)
	}
	updated, _, err = project.SetPreference([]byte(validProject), updated, "roles.review.model", "anthropic/claude-sonnet-5-5")
	if err != nil {
		t.Fatalf("set roles.review.model on omp: %v", err)
	}
	if _, _, err := project.SetPreference([]byte(validProject), updated, "roles.judge.model", "gemini-4-neon-high"); err == nil || !strings.Contains(err.Error(), "roles.judge.thinking") {
		t.Fatalf("combined model slug on agy override should be rejected: %v", err)
	}
	cleared, _, err := project.SetPreference([]byte(validProject), updated, "roles.review.harness", "default")
	if err != nil {
		t.Fatalf("clear roles.review.harness: %v", err)
	}
	cleared, _, err = project.SetPreference([]byte(validProject), cleared, "roles.review.model", "")
	if err != nil {
		t.Fatalf("clear roles.review.model: %v", err)
	}
	if strings.Contains(string(cleared), `"review"`) {
		t.Fatalf("expected empty review override pruned from JSON:\n%s", cleared)
	}
}
