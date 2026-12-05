package project

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/globs"
	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

var (
	nameRe     = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
	repoPartRe = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)
)

type kind int

const (
	kString kind = iota
	kSlug
	kRepo
	kInt
	kEnum
	kArgv
	kStrings
	kGlobs
	kBool
)

const FilesPlaceholder = "{files}"

const (
	MutatePlaceholder = "{mutate}"
	MutationReport    = "reports/mutation/mutation.json"
	E2EReport         = "reports/e2e/results.json"
)

type setting struct {
	key      string
	kind     kind
	required bool
	min, max int
	enum     []string
	safety   bool
	help     string
}

func (s setting) describe() string {
	if s.safety {
		return s.help + " (safety group: a change needs approval)"
	}
	return s.help
}

var projectSettings = []setting{
	{key: "schema", kind: kInt, min: SchemaVersion, max: SchemaVersion, help: "version of this file's layout"},
	{key: "name", kind: kSlug, required: true, help: "the project's name"},
	{key: "type", kind: kEnum, required: true, enum: ProjectTypes, help: "the project type; it picks the default catalogue"},
	{key: "stack", kind: kString, required: true, help: "the technology the project is built on"},
	{key: "repository", kind: kRepo, help: "the GitHub repository slug (owner/repo) for this project"},
	{key: "cage_image", kind: kString, help: "the docker image the project's commands and its dependency install run in when Docker is the cage (macOS); unset is the factory's own image"},
	{key: "branches.staging", kind: kString, help: "the branch every change merges into first (the test site)"},
	{key: "branches.main", kind: kString, help: "the branch a person releases to (the live site)"},
	{key: "delivery.target", kind: kEnum, enum: DeliveryTargets, help: "where the project is deployed"},
	{key: "commands.install", kind: kArgv, required: true, help: "installs dependencies, the only step with network: on the host, or in cage_image when Docker is the cage"},
	{key: "commands.build", kind: kArgv, required: true, help: "builds the project"},
	{key: "commands.lint", kind: kArgv, required: true, help: "static lint"},
	{key: "commands.typecheck", kind: kArgv, required: true, help: "type check"},
	{key: "commands.unit", kind: kArgv, required: true, help: "runs every unit test"},
	{key: "commands.unit_files", kind: kArgv, required: true, help: "runs only the named unit-test files; " + FilesPlaceholder + " stands for them"},
	{key: "commands.mutate", kind: kArgv, help: "mutation testing of the changed lines (QC static); " + MutatePlaceholder + " stands for them, and it writes " + MutationReport},
	{key: "commands.e2e", kind: kArgv, help: "runs the Given/When/Then scenarios in a browser against the running project (QC E2E) and writes " + E2EReport},
	{key: "commands.serve", kind: kArgv, help: "starts the project on a fresh local database in the cage (Red team's origin check); it listens on serve_url"},
	{key: "serve_url", kind: kString, help: "the address commands.serve listens on inside the cage, with a /healthz that answers once it is up"},
	{key: "commands.deploy_dry_run", kind: kArgv, required: true, help: "builds the deployable and stops before uploading it"},
	{key: "globs.test", kind: kGlobs, required: true, help: "paths that are test files"},
	{key: "globs.source", kind: kGlobs, required: true, help: "paths that are project source"},
	{key: "deslop.exclude_paths", kind: kGlobs, safety: true, help: "generated files Deslop never reads and the builder diff cap skips; it hides code from those checks"},
}

func roleOverrideSettings(group, desc string) []setting {
	return []setting{
		{key: "roles." + group + ".harness", kind: kEnum, enum: Harnesses, help: "the agent harness " + desc + " uses (unset inherits roles.default)"},
		{key: "roles." + group + ".model", kind: kString, help: "the model " + desc + " uses (unset inherits roles.default on the same harness)"},
		{key: "roles." + group + ".thinking", kind: kEnum, enum: ThinkingLevels, help: "the reasoning effort " + desc + " uses"},
	}
}

var preferenceSettings = append([]setting{
	{key: "schema", kind: kInt, min: SchemaVersion, max: SchemaVersion, help: "version of this file's layout"},
	{key: "flow", kind: kEnum, enum: FlowNames, help: "the steps each part runs. team (the default): a small team: the Tech Lead plans, the Developer builds, QA runs the tests, the screens and one review, DevOps merges and runs the dry run"},
	{key: "roles.default.harness", kind: kEnum, enum: Harnesses, help: "the agent harness every role uses"},
	{key: "roles.default.model", kind: kString, help: "the model every role uses"},
	{key: "roles.default.thinking", kind: kEnum, enum: ThinkingLevels, help: "the reasoning effort every role uses"},
}, append(roleOverrideSettings("review", "Code review, Deslop and Red team"),
	append(roleOverrideSettings("judge", "Spec judge"),
		append(roleOverrideSettings("explorer", "QC Explorer"),
			append(roleOverrideSettings("observer", "Observer"),
				[]setting{
					{key: "budgets.retry_tokens_per_task", kind: kInt, min: 0, max: 5, safety: true, help: "extra tries a request may spend after a blocking finding"},
					{key: "budgets.fix_attempts_per_lane", kind: kInt, min: 1, max: 5, safety: true, help: "mechanical fix attempts the Engineer gets in one lane"},
					{key: "budgets.diff_cap_lines", kind: kInt, min: 0, max: MaxDiffCapLines, help: "most added production source lines one candidate may carry (tests, E2E files, lockfiles, deletions, renames and binary assets do not count; 0 disables the cap)"},
					{key: "budgets.wait_hours", kind: kInt, min: -1, max: MaxWaitHours, help: "hours a conversation may wait on a person (an unanswered question, a part that needs an OK, a sign-off) before it is paused and stops costing resources until someone acts (0 is 24 hours, -1 never pauses)"},
					{key: "capacity.agent_slots", kind: kInt, min: 1, max: 16, help: "agent sessions that run at once across the request's lanes"},
					{key: "capacity.check_slots", kind: kInt, min: 0, max: 64, help: "checks (QC, merges, dry-runs) that run at once; 0 is half the CPU cores"},
					{key: "capacity.overlap", kind: kEnum, enum: OverlapPolicies, help: "parallel: lanes that plan the same files meet at the merge; wait: the later lane waits for the earlier merge"},
					{key: "capacity.quiet_window_s", kind: kInt, min: 0, max: 3600, help: "seconds the merge queue stays empty before the staging tip is deployed"},
					{key: "merge_policy.mode", kind: kEnum, enum: MergeModes, safety: true, help: "rules: a rule match waits for a person; auto: matches are recorded, never block"},
					{key: "merge_policy.rules", kind: kStrings, safety: true, help: "the merge_policy rules that run"},
					{key: "merge_policy.approvers", kind: kStrings, safety: true, help: "people who may approve a merge_policy match (data-loss is the acceptor's)"},
					{key: "autonomy.level", kind: kEnum, enum: AutonomyLevels, safety: true, help: "how much the factory does without you. review: every part waits for your OK and never auto-resolves questions. default: the budgets and merge policy as set. auto: more tries and a failed step runs again. turbo: auto with the most tries, and a merge policy match never waits. The cage, the release sign-off and the repeat cap hold at every level"},
					{key: "autonomy.auto_resolve_technical", kind: kEnum, enum: AutoResolveModes, help: "whether the factory resolves non-trivial technical questions on its own while running. inherit (default): follow the team setting. on: auto-resolve technical questions without pausing (unrecoverable errors still pause). off: pause and ask a person"},
					{key: "strategist.rules", kind: kStrings, safety: true, help: "the project's routing rules, STEP/SEVERITY=ROUTE; they win over the base table, and only an Operator adds one"},
					{key: "tools.docs", kind: kEnum, enum: DocsTools, help: "context7: the Engineer, Analyzer and Code review may look up library docs through the factory's forwarder; off: no lookups"},
					{key: "qc.explorer", kind: kBool, enum: []string{"false", "true"}, help: "true: an agent explores the running app like a user once per release, and a finding it proves on a fresh app blocks the release; false (the default): no explorer"},
					{key: "qc.unit_timeout_s", kind: kInt, min: 0, max: MaxUnitTimeoutS, help: "seconds the QC unit test step may run before failing as slow (0 disables the slow-test cap and uses the 10-minute step timeout)"},
					{key: "decisions.assignees", kind: kStrings, help: "GitHub usernames assigned to need-decision issues when an agent asks a human question"},
					{key: "context.max_issue_inputs", kind: kInt, min: 1, max: 20, help: "maximum number of GitHub issues attached to a request (1-20; default 5)"},
				}...,
			)...,
		)...,
	)...,
)...)

var FixedRules = []string{
	"Every pass rule is a script, and the Orchestrator never calls a model.",
	"The event hash chain, role reports, and decision records for choices with alternatives.",
	"Every agent command runs in the cage.",
	"A person merges staging to main; mirrors are read-only.",
	"The must-haves only the person can give block the start.",
	"New tests fail on base and kill a mutant.",
	"The agent never edits its own rules.",
	"The root-cause repeat cap: the second repeat takes a different route, the third is a Problem.",
	"Context creator trust status is derived.",
	"No code comments outside the directive allowlist.",
	"The project repo cannot add MCP servers.",
	"No step of the conversation's flow can be switched off.",
}

type Field struct {
	Key, File, Kind, Help string
	Enum                  []string
	Min, Max              int
	Safety, Required      bool
	Value                 string
	Set                   bool
}

var kindNames = map[kind]string{kString: "text", kSlug: "slug", kRepo: "text", kInt: "number", kEnum: "choice", kArgv: "command", kStrings: "list", kGlobs: "paths", kBool: "choice"}

func (c Config) Fields() ([]Field, error) {
	var out []Field
	add := func(file string, value any, settings []setting, present map[string]bool) error {
		data, err := json.Marshal(value)
		if err != nil {
			return err
		}
		var tree map[string]any
		if err := json.Unmarshal(data, &tree); err != nil {
			return err
		}
		for _, s := range settings {
			v, _ := lookup(tree, s.key)
			shown := []byte{}
			if v != nil {
				if shown, err = json.Marshal(v); err != nil {
					return err
				}
			}
			enum := s.enum
			if rest, ok := strings.CutPrefix(s.key, "roles."); ok {
				if g, isThinking := strings.CutSuffix(rest, ".thinking"); isThinking {
					harness := c.Preferences.Roles.For(g).Harness
					if g == "default" {
						harness = c.Preferences.Roles.Default.Harness
					}
					levels := ThinkingLevelsFor(harness)
					if g == "default" && harness == DefaultHarness {
						enum = slices.Clone(levels)
					} else {
						enum = append([]string{"default"}, levels...)
					}
				}
			}
			out = append(out, Field{Key: s.key, File: file, Kind: kindNames[s.kind], Help: s.help, Enum: enum, Min: s.min, Max: s.max,
				Safety: s.safety, Required: s.required, Value: string(shown), Set: present[s.key]})
		}
		return nil
	}
	if err := add(PreferencesPath, c.Preferences, preferenceSettings, c.PreferenceKeys); err != nil {
		return nil, err
	}
	if err := add(ConfigPath, c.Project, projectSettings, c.ProjectKeys); err != nil {
		return nil, err
	}
	return out, nil
}

func lookup(m map[string]any, key string) (any, bool) {
	var cur any = m
	for part := range strings.SplitSeq(key, ".") {
		obj, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		if cur, ok = obj[part]; !ok {
			return nil, false
		}
	}
	return cur, true
}

func validate(raw map[string]any, settings []setting) (problems []string, present map[string]bool) {
	present = map[string]bool{}
	known := map[string]setting{}
	prefixes := map[string]bool{}
	for _, s := range settings {
		known[s.key] = s
		parts := strings.Split(s.key, ".")
		for i := 1; i < len(parts); i++ {
			prefixes[strings.Join(parts[:i], ".")] = true
		}
	}
	var walk func(obj map[string]any, path string)
	walk = func(obj map[string]any, path string) {
		names := make([]string, 0, len(obj))
		for k := range obj {
			names = append(names, k)
		}
		slices.Sort(names)
		for _, k := range names {
			key := k
			if path != "" {
				key = path + "." + k
			}
			switch s, isSetting := known[key]; {
			case isSetting:
				present[key] = true
				problems = append(problems, check(s, obj[k])...)
			case prefixes[key]:
				child, ok := obj[k].(map[string]any)
				if !ok {
					problems = append(problems, fmt.Sprintf("%s: must be an object", key))
					continue
				}
				walk(child, key)
			default:
				problems = append(problems, fmt.Sprintf("%s: unknown setting", key))
			}
		}
	}
	walk(raw, "")
	for _, s := range settings {
		if s.required && !present[s.key] {
			problems = append(problems, fmt.Sprintf("%s: required and missing", s.key))
		}
	}
	return problems, present
}

func check(s setting, v any) []string {
	bad := func(format string, args ...any) []string {
		return []string{s.key + ": " + fmt.Sprintf(format, args...)}
	}
	switch s.kind {
	case kString:
		str, ok := v.(string)
		if !ok || strings.TrimSpace(str) == "" {
			return bad("must be a non-empty string")
		}
	case kSlug:
		str, ok := v.(string)
		if !ok || !nameRe.MatchString(str) {
			return bad("must be lowercase letters, digits and hyphens, starting with a letter or digit")
		}
	case kRepo:
		str, ok := v.(string)
		parts := strings.Split(strings.TrimSpace(str), "/")
		if !ok || len(parts) != 2 || str != strings.TrimSpace(str) || !validRepoPart(parts[0]) || !validRepoPart(parts[1]) {
			return bad("must be a GitHub repository slug like owner/repo")
		}
	case kBool:
		if _, ok := v.(bool); !ok {
			return bad("must be true or false")
		}
	case kEnum:
		str, ok := v.(string)
		if !ok || !slices.Contains(s.enum, str) {
			return bad("must be one of %s", strings.Join(s.enum, ", "))
		}
	case kInt:
		n, ok := v.(json.Number)
		if !ok {
			return bad("must be a whole number")
		}
		i, err := n.Int64()
		if err != nil {
			return bad("must be a whole number")
		}
		if i < int64(s.min) || i > int64(s.max) {
			return bad("must be between %d and %d, got %d", s.min, s.max, i)
		}
	case kArgv:
		return checkArgv(s, v)
	case kStrings, kGlobs:
		list, ok := stringList(v)
		if !ok || (len(list) == 0 && s.kind == kGlobs) {
			return bad("must be a list of non-empty strings")
		}
		if s.kind == kGlobs {
			for _, g := range list {
				if _, err := globs.Regex(g); err != nil {
					return bad("glob %q does not compile: %v", g, err)
				}
			}
		}
	}
	return nil
}

func checkArgv(s setting, v any) []string {
	argv, ok := stringList(v)
	if !ok || len(argv) == 0 {
		return []string{s.key + ": must be a non-empty argv list of strings, not a shell line"}
	}
	if strings.ContainsAny(argv[0], " \t|;&<>$`") {
		return []string{fmt.Sprintf("%s: %q is a shell line; give an argv list", s.key, argv[0])}
	}
	if err := sandbox.CheckCommand(argv); err != nil {
		return []string{s.key + ": " + err.Error()}
	}
	count := strings.Count(strings.Join(argv, "\x00")+"\x00", "\x00"+FilesPlaceholder+"\x00")
	mutate := strings.Count(strings.Join(argv, "\x00")+"\x00", "\x00"+MutatePlaceholder+"\x00")
	switch {
	case s.key == "commands.unit_files" && count != 1:
		return []string{fmt.Sprintf("%s: must contain %s as one element exactly once", s.key, FilesPlaceholder)}
	case s.key != "commands.unit_files" && count != 0:
		return []string{fmt.Sprintf("%s: %s is only for commands.unit_files", s.key, FilesPlaceholder)}
	case s.key == "commands.mutate" && mutate != 1:
		return []string{fmt.Sprintf("%s: must contain %s as one element exactly once", s.key, MutatePlaceholder)}
	case s.key != "commands.mutate" && mutate != 0:
		return []string{fmt.Sprintf("%s: %s is only for commands.mutate", s.key, MutatePlaceholder)}
	}
	return nil
}

func ValidSlug(s string) bool {
	return nameRe.MatchString(s)
}

func validRepoPart(s string) bool {
	return repoPartRe.MatchString(s) && !strings.HasPrefix(s, "-") && s != "." && s != ".."
}

func stringList(v any) ([]string, bool) {
	items, ok := v.([]any)
	if !ok {
		return nil, false
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		s, ok := item.(string)
		if !ok || s == "" {
			return nil, false
		}
		out = append(out, s)
	}
	return out, true
}

func decodeObject(data []byte) (map[string]any, error) {
	var v any
	if err := store.Decode(data, &v); err != nil {
		return nil, fmt.Errorf("not valid JSON: %v", err)
	}
	obj, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("must be a JSON object")
	}
	return obj, nil
}
