package engineer

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/e2e"
	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	profile "github.com/huyle-gradion/turbo-12f/internal/project"
)

func (r *run) scenariosFailOnBase(candidate, label string, features []string) ([]Failure, error) {
	var targets []string
	for _, path := range features {
		if !slices.Contains(r.in.Keeps, e2e.ScenarioID(path)) {
			targets = append(targets, path)
		}
	}
	if len(targets) == 0 {
		return nil, nil
	}
	cacheKey := ""
	if treeHash, err := gitio.Run(r.in.Worktree, "rev-parse", candidate+":e2e"); err == nil {
		cacheKey = r.base + ":" + strings.TrimSpace(treeHash) + ":" + strings.Join(targets, ",")
		if cached, ok := r.baseE2ECache[cacheKey]; ok {
			return slices.Clone(cached), nil
		}
	}
	base, err := r.prod.checkout(r.base, "base-e2e-"+label)
	if err != nil {
		return nil, err
	}
	defer base.remove()
	_ = os.RemoveAll(filepath.Join(base.dir, "e2e", "features"))
	listing, err := gitio.Run(r.in.Worktree, "ls-tree", "-r", "-z", "--name-only", candidate, "--", "e2e")
	if err != nil {
		return nil, err
	}
	for rel := range strings.SplitSeq(strings.TrimRight(listing, "\x00"), "\x00") {
		if rel == "" {
			continue
		}
		if strings.HasPrefix(rel, "e2e/features/") && strings.HasSuffix(rel, ".feature") && !slices.Contains(targets, rel) {
			continue
		}
		content, err := gitio.Exec.FileAt(r.in.Worktree, candidate, rel)
		if err != nil {
			return nil, fmt.Errorf("engineer: read %s at the candidate: %w", rel, err)
		}
		target := filepath.Join(base.dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(target, content, 0o644); err != nil {
			return nil, err
		}
	}
	obs, err := r.prod.execWithEnv(base.dir, r.in.Commands.E2E, map[string]string{"T12_E2E_ACTION_TIMEOUT_MS": "5000"})
	if err != nil {
		return nil, err
	}
	if err := r.evidence(label+"-base-e2e.txt", []byte(ObservationText(obs))); err != nil {
		return nil, err
	}
	data, err := os.ReadFile(filepath.Join(base.dir, filepath.FromSlash(profile.E2EReport)))
	if err != nil {
		return nil, nil
	}
	results, err := e2e.ParseReport(data)
	if err != nil {
		return nil, nil
	}
	var failures []Failure
	for _, path := range targets {
		id := e2e.ScenarioID(path)
		for _, res := range results {
			if res.OK && res.IsScenario(id) {
				failures = append(failures, Failure{Check: CheckFailsOnBase, Subject: path, Message: fmt.Sprintf(
					"scenario %s (%s) passes on the base commit without your change, so its step bindings prove nothing: make each Then step check what the change adds",
					id, path)})
			}
		}
	}
	if cacheKey != "" {
		if r.baseE2ECache == nil {
			r.baseE2ECache = map[string][]Failure{}
		}
		r.baseE2ECache[cacheKey] = slices.Clone(failures)
	}
	return failures, nil
}

func NewFeatureFiles(added []string) []string {
	var out []string
	for _, p := range added {
		if e2e.ScenarioID(p) != "" {
			out = append(out, p)
		}
	}
	return out
}
