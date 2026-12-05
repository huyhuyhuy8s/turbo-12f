package project

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

const (
	ConfigPath       = ".t12/config.json"
	LegacyConfigPath = ".t12/product.json"
	PreferencesPath  = ".t12/preferences.json"
	SchemaVersion    = 1

	DefaultHarness        = "agy"
	DefaultModel          = "gemini-4-neon"
	DefaultThinking       = "medium"
	DefaultRetryTokens    = 2
	DefaultFixAttempts    = 3
	DefaultDiffCapLines   = 800
	MaxDiffCapLines       = 10000
	DefaultWaitHours      = 24
	MaxWaitHours          = 720
	DiffCapEnv            = "T12_DIFF_CAP_LINES"
	DefaultUnitTimeoutS   = 60
	MaxUnitTimeoutS       = 600
	UnitTimeoutEnv        = "T12_UNIT_LIMIT_S"
	DefaultStagingBranch  = "staging"
	FallbackStagingBranch = "t12-staging"
	DefaultMainBranch     = "main"
)

var (
	ProjectTypes          = []string{"web-blog", "web-app", "web-3d", "freeform"}
	DeliveryTargets       = []string{"cloudflare-workers"}
	Harnesses             = []string{"agy", "omp", "claude"}
	ThinkingLevels        = []string{"off", "minimal", "low", "medium", "high", "xhigh", "max"}
	HarnessThinkingLevels = map[string][]string{
		"agy":    {"low", "medium", "high", "xhigh"},
		"omp":    {"off", "minimal", "low", "medium", "high", "xhigh", "max"},
		"claude": {"low", "medium", "high", "xhigh", "max"},
	}
	MergeModes = []string{"rules", "auto"}
	MergeRules = []string{"data-loss", "auth", "licence", "delivery"}
)

type Branches struct {
	Staging string `json:"staging"`
	Main    string `json:"main"`
}

type Delivery struct {
	Target string `json:"target"`
}

type Commands struct {
	Install      []string `json:"install"`
	Build        []string `json:"build"`
	Lint         []string `json:"lint"`
	Typecheck    []string `json:"typecheck"`
	Unit         []string `json:"unit"`
	UnitFiles    []string `json:"unit_files"`
	Mutate       []string `json:"mutate,omitempty"`
	E2E          []string `json:"e2e,omitempty"`
	Serve        []string `json:"serve,omitempty"`
	DeployDryRun []string `json:"deploy_dry_run"`
}

type Globs struct {
	Test   []string `json:"test"`
	Source []string `json:"source"`
}

type Project struct {
	Schema     int      `json:"schema"`
	Name       string   `json:"name"`
	Type       string   `json:"type"`
	Stack      string   `json:"stack"`
	Repository string   `json:"repository,omitempty"`
	CageImage  string   `json:"cage_image,omitempty"`
	ServeURL   string   `json:"serve_url,omitempty"`
	Branches   Branches `json:"branches"`
	Delivery   Delivery `json:"delivery"`
	Commands   Commands `json:"commands"`
	Globs      Globs    `json:"globs"`
	Deslop     struct {
		ExcludePaths []string `json:"exclude_paths,omitempty"`
	} `json:"deslop"`
}

type RoleModel struct {
	Harness  string `json:"harness"`
	Model    string `json:"model"`
	Thinking string `json:"thinking,omitempty"`
}

type Roles struct {
	Default  RoleModel `json:"default"`
	Review   RoleModel `json:"review,omitzero"`
	Judge    RoleModel `json:"judge,omitzero"`
	Explorer RoleModel `json:"explorer,omitzero"`
	Observer RoleModel `json:"observer,omitzero"`
}

var RoleOverrideGroups = []string{"review", "judge", "explorer", "observer"}

func (r *Roles) overridePtr(group string) *RoleModel {
	switch group {
	case "review":
		return &r.Review
	case "judge":
		return &r.Judge
	case "explorer":
		return &r.Explorer
	case "observer":
		return &r.Observer
	default:
		return nil
	}
}

func (r Roles) Override(group string) RoleModel {
	if p := r.overridePtr(group); p != nil {
		return *p
	}
	return RoleModel{}
}

func (r Roles) For(role string) RoleModel {
	switch role {
	case "code-review", "deslop", "red-team", "review":
		return mergeRoleModel(r.Default, r.Review)
	case "spec-gate", "spec-judge", "judge":
		return mergeRoleModel(r.Default, r.Judge)
	case "qc-explorer", "explorer":
		return mergeRoleModel(r.Default, r.Explorer)
	case "observer":
		return mergeRoleModel(r.Default, r.Observer)
	default:
		return r.Default
	}
}

func mergeRoleModel(base, override RoleModel) RoleModel {
	if override == (RoleModel{}) {
		return base
	}
	base = NormalizeRoleModel(base)
	harness := cmp.Or(override.Harness, base.Harness)
	if override.Harness != "" && override.Harness != base.Harness {
		return NormalizeRoleModel(RoleModel{Harness: override.Harness, Model: override.Model, Thinking: override.Thinking})
	}
	model := cmp.Or(override.Model, base.Model)
	thinking := override.Thinking
	if thinking == "" && override.Model == "" {
		thinking = base.Thinking
	}
	return NormalizeRoleModel(RoleModel{Harness: harness, Model: model, Thinking: thinking})
}

type Budgets struct {
	RetryTokensPerTask int `json:"retry_tokens_per_task"`
	FixAttemptsPerLane int `json:"fix_attempts_per_lane"`
	DiffCapLines       int `json:"diff_cap_lines"`
	WaitHours          int `json:"wait_hours"`
}

func (b Budgets) WaitLimit() time.Duration {
	switch {
	case b.WaitHours < 0:
		return 0
	case b.WaitHours == 0:
		return DefaultWaitHours * time.Hour
	}
	return time.Duration(b.WaitHours) * time.Hour
}

type Capacity struct {
	AgentSlots   int    `json:"agent_slots"`
	CheckSlots   int    `json:"check_slots"`
	Overlap      string `json:"overlap"`
	QuietWindowS int    `json:"quiet_window_s"`
}

var OverlapPolicies = []string{"parallel", "wait"}

const DefaultQuietWindowS = 120

type MergePolicy struct {
	Mode      string   `json:"mode"`
	Rules     []string `json:"rules"`
	Approvers []string `json:"approvers,omitempty"`
}

type ContextPrefs struct {
	MaxIssueInputs int `json:"max_issue_inputs,omitempty"`
}

type Preferences struct {
	Schema      int           `json:"schema"`
	Flow        string        `json:"flow,omitempty"`
	Roles       Roles         `json:"roles"`
	Budgets     Budgets       `json:"budgets"`
	Capacity    Capacity      `json:"capacity"`
	MergePolicy MergePolicy   `json:"merge_policy"`
	Autonomy    AutonomyPrefs `json:"autonomy"`
	Strategist  struct {
		Rules []string `json:"rules,omitempty"`
	} `json:"strategist"`
	Tools struct {
		Docs string `json:"docs,omitempty"`
	} `json:"tools,omitzero"`
	QC struct {
		Explorer     bool `json:"explorer,omitempty"`
		UnitTimeoutS int  `json:"unit_timeout_s,omitempty"`
	} `json:"qc,omitzero"`
	Decisions struct {
		Assignees []string `json:"assignees,omitempty"`
	} `json:"decisions,omitzero"`
	Context ContextPrefs `json:"context,omitzero"`
}

var FlowNames = []string{"team"}

var DocsTools = []string{"context7", "off"}

func (p Preferences) DocsOn() bool { return p.Tools.Docs != "off" }

func (p Preferences) UnitTimeout() time.Duration {
	if p.QC.UnitTimeoutS <= 0 {
		return 0
	}
	return time.Duration(p.QC.UnitTimeoutS) * time.Second
}

func (p Preferences) MaxIssueInputs() int { return p.Context.MaxIssueInputs }

const DefaultAgentSlots = 4

var agyEffortSuffixes = []string{"xhigh", "high", "medium", "low"}

func SplitAgyModel(model string) (base, effort string) {
	if !strings.HasPrefix(model, "gemini-") {
		return model, ""
	}
	for _, lvl := range agyEffortSuffixes {
		if b, ok := strings.CutSuffix(model, "-"+lvl); ok {
			return b, lvl
		}
	}
	return model, ""
}

func SplitAgyRoleModel(rm RoleModel) RoleModel {
	rm.Model = strings.TrimSpace(rm.Model)
	rm.Thinking = strings.TrimSpace(rm.Thinking)
	if rm.Harness == DefaultHarness {
		if base, effort := SplitAgyModel(rm.Model); effort != "" {
			rm.Model = base
			if rm.Thinking == "" {
				rm.Thinking = effort
			}
		}
	}
	return rm
}

func NormalizeRoleModel(rm RoleModel) RoleModel {
	if rm.Harness == "" {
		rm.Harness = DefaultHarness
	}
	rm = SplitAgyRoleModel(rm)
	if rm.Harness == DefaultHarness {
		if rm.Model == "" {
			rm.Model = DefaultModel
		}
		if rm.Thinking == "" {
			rm.Thinking = DefaultThinking
		}
	}
	return rm
}

func ThinkingLevelsFor(harness string) []string {
	if levels, ok := HarnessThinkingLevels[harness]; ok {
		return levels
	}
	return ThinkingLevels
}

func ValidThinkingFor(harness, thinking string) bool {
	return slices.Contains(ThinkingLevelsFor(harness), thinking)
}

func HostRoleModel() RoleModel {
	h := strings.TrimSpace(os.Getenv("T12_HARNESS"))
	if h == "" {
		h = DefaultHarness
	} else if !slices.Contains(Harnesses, h) {
		return RoleModel{Harness: DefaultHarness, Model: DefaultModel, Thinking: DefaultThinking}
	}
	m := strings.TrimSpace(os.Getenv("T12_MODEL"))
	th := strings.TrimSpace(os.Getenv("T12_THINKING"))
	if th != "" && !ValidThinkingFor(h, th) {
		th = ""
	}
	return NormalizeRoleModel(RoleModel{Harness: h, Model: m, Thinking: th})
}

func ParseHostDiffCapLines() (int, error) {
	raw := strings.TrimSpace(os.Getenv(DiffCapEnv))
	if raw == "" {
		return DefaultDiffCapLines, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 || n > MaxDiffCapLines {
		return DefaultDiffCapLines, fmt.Errorf("%s: must be a whole number between 0 and %d, got %q", DiffCapEnv, MaxDiffCapLines, raw)
	}
	return n, nil
}

func HostDiffCapLines() int {
	n, err := ParseHostDiffCapLines()
	if err != nil {
		return DefaultDiffCapLines
	}
	return n
}

func ParseHostUnitTimeoutS() (int, error) {
	raw := strings.TrimSpace(os.Getenv(UnitTimeoutEnv))
	if raw == "" {
		return DefaultUnitTimeoutS, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 || n > MaxUnitTimeoutS {
		return DefaultUnitTimeoutS, fmt.Errorf("%s: must be a whole number between 0 and %d, got %q", UnitTimeoutEnv, MaxUnitTimeoutS, raw)
	}
	return n, nil
}

func HostUnitTimeoutS() int {
	n, err := ParseHostUnitTimeoutS()
	if err != nil {
		return DefaultUnitTimeoutS
	}
	return n
}

func DefaultPreferences() Preferences {
	p := Preferences{
		Schema:      SchemaVersion,
		Roles:       Roles{Default: HostRoleModel()},
		Budgets:     Budgets{RetryTokensPerTask: DefaultRetryTokens, FixAttemptsPerLane: DefaultFixAttempts, DiffCapLines: HostDiffCapLines()},
		Capacity:    Capacity{AgentSlots: DefaultAgentSlots, Overlap: OverlapPolicies[0], QuietWindowS: DefaultQuietWindowS},
		MergePolicy: MergePolicy{Mode: MergeModes[0], Rules: append([]string{}, MergeRules...)},
		Autonomy:    AutonomyPrefs{Level: AutonomyDefault, AutoResolveTechnical: AutoResolveInherit},
	}
	p.QC.UnitTimeoutS = HostUnitTimeoutS()
	return p
}

func defaultProject() Project {
	return Project{
		Schema:   SchemaVersion,
		Branches: Branches{Staging: DefaultStagingBranch, Main: DefaultMainBranch},
		Delivery: Delivery{Target: DeliveryTargets[0]},
	}
}

func (p Preferences) Hash() string {
	data, _ := store.Canonical(p)
	return store.SHA256(data)
}

func (c Commands) UnitFilesArgv(files []string) []string {
	var argv []string
	for _, a := range c.UnitFiles {
		if a == FilesPlaceholder {
			argv = append(argv, files...)
		} else {
			argv = append(argv, a)
		}
	}
	return argv
}

type Named struct {
	Name string
	Argv []string
}

func (c Commands) GateCommands() []Named {
	return []Named{{"build", c.Build}, {"lint", c.Lint}, {"typecheck", c.Typecheck}, {"unit", c.Unit}}
}

type Config struct {
	Project        Project
	Preferences    Preferences
	ProjectKeys    map[string]bool
	PreferenceKeys map[string]bool
	HasPreferences bool
}

func Parse(projectJSON, prefsJSON []byte) (Config, []string) {
	cfg := Config{Project: defaultProject(), Preferences: DefaultPreferences(), HasPreferences: prefsJSON != nil}
	var problems []string
	if rawP, err := decodeObject(projectJSON); err != nil {
		problems = append(problems, ConfigPath+": "+err.Error())
	} else {
		var found []string
		found, cfg.ProjectKeys = validate(rawP, projectSettings)
		problems = append(problems, prefixed(ConfigPath, found)...)
		if len(found) == 0 {
			if err := json.Unmarshal(projectJSON, &cfg.Project); err != nil {
				problems = append(problems, ConfigPath+": "+err.Error())
			}
		}
	}
	if prefsJSON != nil {
		if rawQ, err := decodeObject(prefsJSON); err != nil {
			problems = append(problems, PreferencesPath+": "+err.Error())
		} else {
			var found []string
			// The classic flow was removed; preferences that still name it run the team flow instead of failing every run.
			legacyFlow := rawQ["flow"] == "classic"
			if legacyFlow {
				delete(rawQ, "flow")
			}
			found, cfg.PreferenceKeys = validate(rawQ, preferenceSettings)
			problems = append(problems, prefixed(PreferencesPath, found)...)
			if len(found) == 0 {
				hostHarness := cfg.Preferences.Roles.Default.Harness
				if err := json.Unmarshal(prefsJSON, &cfg.Preferences); err != nil {
					problems = append(problems, PreferencesPath+": "+err.Error())
				} else {
					if legacyFlow {
						cfg.Preferences.Flow = ""
					}
					role := cfg.Preferences.Roles.Default
					hasHarness := cfg.PreferenceKeys["roles.default.harness"]
					hasModel := cfg.PreferenceKeys["roles.default.model"]
					hasThinking := cfg.PreferenceKeys["roles.default.thinking"]
					if !hasThinking && (hasHarness || hasModel) {
						role.Thinking = ""
					}
					if !hasModel && role.Harness == DefaultHarness && role.Harness != hostHarness {
						role.Model = ""
					}
					_, legacyEffort := SplitAgyModel(strings.TrimSpace(role.Model))
					role = NormalizeRoleModel(role)
					if !hasThinking && role.Harness == DefaultHarness && legacyEffort != "" {
						cfg.PreferenceKeys["roles.default.thinking"] = true
					}
					cfg.Preferences.Roles.Default = role
					if role.Thinking != "" && !ValidThinkingFor(role.Harness, role.Thinking) {
						problems = append(problems, fmt.Sprintf("%s: roles.default.thinking: %s supports %s",
							PreferencesPath, role.Harness, strings.Join(ThinkingLevelsFor(role.Harness), ", ")))
					}
					for _, g := range RoleOverrideGroups {
						ovPtr := cfg.Preferences.Roles.overridePtr(g)
						hasH := cfg.PreferenceKeys["roles."+g+".harness"]
						hasM := cfg.PreferenceKeys["roles."+g+".model"]
						hasT := cfg.PreferenceKeys["roles."+g+".thinking"]
						if !hasH && !hasM && !hasT {
							*ovPtr = RoleModel{}
							continue
						}
						ov := *ovPtr
						ov.Harness = strings.TrimSpace(ov.Harness)
						ov.Model = strings.TrimSpace(ov.Model)
						ov.Thinking = strings.TrimSpace(ov.Thinking)
						effHarness := cmp.Or(ov.Harness, role.Harness)
						if effHarness == DefaultHarness {
							if base, effort := SplitAgyModel(ov.Model); effort != "" {
								ov.Model = base
								if ov.Thinking == "" {
									ov.Thinking = effort
									cfg.PreferenceKeys["roles."+g+".thinking"] = true
								}
							}
						}
						if ov.Thinking != "" && !ValidThinkingFor(effHarness, ov.Thinking) {
							problems = append(problems, fmt.Sprintf("%s: roles.%s.thinking: %s supports %s",
								PreferencesPath, g, effHarness, strings.Join(ThinkingLevelsFor(effHarness), ", ")))
						}
						*ovPtr = ov
					}
				}
			}
		}
	}
	if len(problems) == 0 {
		problems = append(problems, crossChecks(cfg.Project)...)
	}
	return cfg, problems
}

func crossChecks(p Project) []string {
	var problems []string
	if p.Branches.Staging == p.Branches.Main {
		problems = append(problems, ConfigPath+": branches.staging and branches.main must differ")
	}
	for _, b := range []string{p.Branches.Staging, p.Branches.Main} {
		if strings.ContainsAny(b, " \t~^:?*[\\") || strings.HasPrefix(b, "-") {
			problems = append(problems, fmt.Sprintf("%s: %q is not a usable branch name", ConfigPath, b))
		}
	}
	return problems
}

func prefixed(file string, problems []string) []string {
	out := make([]string, len(problems))
	for i, p := range problems {
		out[i] = file + ": " + p
	}
	return out
}

const maxConfigFileBytes = 1 << 20

func readOptional(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("%s: refusing to read symlink", path)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s: not a regular file", path)
	}
	if info.Size() > maxConfigFileBytes {
		return nil, fmt.Errorf("%s: file too large (%d bytes)", path, info.Size())
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	return data, err
}

func checkConfigDir(repoDir string) error {
	dir := filepath.Join(repoDir, ".t12")
	info, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%s: refusing symlink", dir)
	}
	if !info.IsDir() {
		return fmt.Errorf("%s: not a directory", dir)
	}
	return nil
}

func ConfigAt(repoDir, rev string) ([]byte, error) {
	data, err := gitio.Exec.FileAt(repoDir, rev, ConfigPath)
	if err != nil || data != nil {
		return data, err
	}
	return gitio.Exec.FileAt(repoDir, rev, LegacyConfigPath)
}

func ConfigPathIn(dir string) string {
	path := filepath.Join(dir, ConfigPath)
	if _, err := os.Lstat(path); err == nil {
		return path
	}
	legacy := filepath.Join(dir, LegacyConfigPath)
	if _, err := os.Lstat(legacy); err == nil {
		return legacy
	}
	return path
}

func ReadConfigFile(dir string) ([]byte, error) {
	return readOptional(ConfigPathIn(dir))
}

var stagingCandidates = []string{DefaultStagingBranch, FallbackStagingBranch}

func readWorktree(repoDir string) (Config, []string, bool, error) {
	if err := checkConfigDir(repoDir); err != nil {
		return Config{}, nil, false, err
	}
	projectData, err := ReadConfigFile(repoDir)
	if err != nil {
		return Config{}, nil, false, err
	}
	prefsData, err := readOptional(filepath.Join(repoDir, PreferencesPath))
	if err != nil {
		return Config{}, nil, false, err
	}
	if projectData == nil {
		return Config{}, nil, false, nil
	}
	cfg, problems := Parse(projectData, prefsData)
	return cfg, problems, true, nil
}

func readAtRef(repoDir, branch string) (Config, []string, bool, error) {
	pj, err := ConfigAt(repoDir, "refs/heads/"+branch)
	if err != nil {
		return Config{}, nil, false, err
	}
	if pj == nil {
		return Config{}, nil, false, nil
	}
	prefs, err := gitio.Exec.FileAt(repoDir, "refs/heads/"+branch, PreferencesPath)
	if err != nil {
		return Config{}, nil, false, err
	}
	cfg, problems := Parse(pj, prefs)
	cfg.Project.Branches.Staging = cmp.Or(cfg.Project.Branches.Staging, branch)
	return cfg, problems, true, nil
}

func readStaging(repoDir string) (Config, string, []string, bool, error) {
	for _, candidate := range stagingCandidates {
		cfg, problems, found, err := readAtRef(repoDir, candidate)
		if err != nil || found {
			return cfg, candidate, problems, found, err
		}
	}
	if cfg, probs, found, err := readWorktree(repoDir); err == nil && found && len(probs) == 0 {
		b := cfg.Project.Branches.Staging
		if b != "" && !slices.Contains(stagingCandidates, b) {
			scfg, sprobs, sfound, rerr := readAtRef(repoDir, b)
			if rerr != nil || sfound {
				return scfg, b, sprobs, sfound, rerr
			}
		}
	}
	return Config{}, "", nil, false, nil
}

func readForCheck(repoDir string) (Config, []string, error) {
	cfg, problems, found, err := readWorktree(repoDir)
	if err != nil {
		return Config{}, nil, err
	}
	if found {
		return cfg, problems, nil
	}
	cfg, _, problems, found, err = readStaging(repoDir)
	if err != nil {
		return Config{}, nil, err
	}
	if found {
		return cfg, problems, nil
	}
	return Config{}, []string{ConfigPath + ": missing; run the DevOps bootstrap"}, nil
}

func configCheckError(problems []string) error {
	return fmt.Errorf("config check failed:\n  %s", strings.Join(problems, "\n  "))
}

func StagingConfig(repoDir string) (Config, error) {
	cfg, _, problems, found, err := readStaging(repoDir)
	if err != nil {
		return Config{}, err
	}
	if !found {
		return Config{}, os.ErrNotExist
	}
	if len(problems) > 0 {
		return Config{}, configCheckError(problems)
	}
	return cfg, nil
}

func StagingBranchOf(repoDir string) string {
	if cfg, branch, problems, found, err := readStaging(repoDir); err == nil && found {
		if len(problems) == 0 {
			return cmp.Or(cfg.Project.Branches.Staging, branch)
		}
		return branch
	}
	if cfg, probs, found, err := readWorktree(repoDir); err == nil && found && len(probs) == 0 && cfg.Project.Branches.Staging != "" {
		return cfg.Project.Branches.Staging
	}
	return DefaultStagingBranch
}

func Load(repoDir string) (Project, Preferences, error) {
	cfg, problems, found, err := readWorktree(repoDir)
	if err != nil {
		return Project{}, Preferences{}, err
	}
	if !found {
		return Project{}, Preferences{}, configCheckError([]string{ConfigPath + ": missing; run the DevOps bootstrap"})
	}
	if len(problems) > 0 {
		return Project{}, Preferences{}, configCheckError(problems)
	}
	return cfg.Project, cfg.Preferences, nil
}

func LoadRepo(repoDir string) (Project, Preferences, error) {
	cfg, _, problems, found, err := readStaging(repoDir)
	if err != nil {
		return Project{}, Preferences{}, err
	}
	if !found {
		return Load(repoDir)
	}
	if len(problems) > 0 {
		return Project{}, Preferences{}, configCheckError(problems)
	}
	return cfg.Project, cfg.Preferences, nil
}

func NameAt(repoDir string) (string, error) {
	if err := checkConfigDir(repoDir); err != nil {
		return "", err
	}
	var p struct {
		Name string `json:"name"`
	}
	data, err := ReadConfigFile(repoDir)
	if err != nil {
		return "", err
	}
	if data != nil {
		if uerr := json.Unmarshal(data, &p); uerr != nil {
			return "", uerr
		}
		return p.Name, nil
	}
	for _, branch := range stagingCandidates {
		pj, ferr := ConfigAt(repoDir, "refs/heads/"+branch)
		if ferr != nil || len(pj) == 0 {
			continue
		}
		if uerr := json.Unmarshal(pj, &p); uerr == nil && p.Name != "" {
			return p.Name, nil
		}
	}
	return "", os.ErrNotExist
}

func Check(repoDir string) []string {
	_, problems, err := readForCheck(repoDir)
	if err != nil {
		return []string{err.Error()}
	}
	return problems
}

func Explain(repoDir string) (string, error) {
	cfg, problems, err := readForCheck(repoDir)
	if err != nil {
		return "", err
	}
	if len(problems) > 0 {
		return "", configCheckError(problems)
	}
	return cfg.Explain()
}

func (c Config) Explain() (string, error) {
	var out bytes.Buffer
	section := func(file string, value any, settings []setting, present map[string]bool, fileExists bool) error {
		data, err := json.Marshal(value)
		if err != nil {
			return err
		}
		var tree map[string]any
		if err := json.Unmarshal(data, &tree); err != nil {
			return err
		}
		fmt.Fprintf(&out, "%s\n", file)
		for _, s := range settings {
			v, _ := lookup(tree, s.key)
			shown, _ := json.Marshal(v)
			from := "default"
			if present[s.key] {
				from = file
			} else if !fileExists {
				from = "default (no " + file + ")"
			}
			fmt.Fprintf(&out, "  %s = %s\n    from %s: %s\n", s.key, shown, from, s.describe())
		}
		return nil
	}
	if err := section(ConfigPath, c.Project, projectSettings, c.ProjectKeys, true); err != nil {
		return "", err
	}
	out.WriteString("\n")
	if err := section(PreferencesPath, c.Preferences, preferenceSettings, c.PreferenceKeys, c.HasPreferences); err != nil {
		return "", err
	}
	return out.String(), nil
}

func Marshal(v any) ([]byte, error) {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

func Write(repoDir string, p Project, prefs Preferences) error {
	if err := checkConfigDir(repoDir); err != nil {
		return err
	}
	projectData, err := Marshal(p)
	if err != nil {
		return err
	}
	prefsData, err := Marshal(prefs)
	if err != nil {
		return err
	}
	if _, problems := Parse(projectData, prefsData); len(problems) > 0 {
		return fmt.Errorf("refusing to write an invalid config:\n  %s", strings.Join(problems, "\n  "))
	}
	if err := store.AtomicWrite(filepath.Join(repoDir, ConfigPath), projectData, 0o644); err != nil {
		return err
	}
	return store.AtomicWrite(filepath.Join(repoDir, PreferencesPath), prefsData, 0o644)
}
