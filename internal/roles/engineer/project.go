package engineer

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/runner"
	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
)

type depMount struct {
	rel      string
	resolved string
}

type project struct {
	in        Input
	checkouts string
	env       map[string]string
	adapter   string
	image     string
	taskID    string
	backend   string
	deps      []depMount
}

func newProject(in Input) (*project, error) {
	adapter := "none"
	image := ""
	if in.Sandbox != "none" {
		requested := in.Sandbox
		if requested == "auto" {
			requested = ""
		}
		var err error
		adapter, image, err = sandbox.ResolveAdapter(sandbox.OSHost, requested, in.Image)
		if err != nil {
			return nil, fmt.Errorf("engineer: %w", err)
		}
		if adapter == "none" {
			return nil, fmt.Errorf("engineer: this host has neither Landlock nor Docker, so project commands cannot be caged; refusing to run")
		}
	}
	deps := make([]depMount, 0, len(in.Deps))
	for _, dep := range in.Deps {
		resolved, err := filepath.EvalSymlinks(filepath.Join(in.Worktree, dep))
		if err != nil {
			return nil, fmt.Errorf("engineer: dependency %s is missing in the worktree", dep)
		}
		deps = append(deps, depMount{rel: dep, resolved: resolved})
	}
	checkouts, err := sandbox.MountScratch(in.Home.Dir, "engineer-"+in.Request+"-"+in.Lane+"-")
	if err != nil {
		return nil, err
	}
	p := &project{in: in, checkouts: checkouts, taskID: in.Request + "-" + in.Lane + "-engineer", adapter: adapter, image: image, deps: deps}
	ok := false
	defer func() {
		if !ok {
			p.close()
		}
	}()
	env, err := sandbox.VerificationEnv(in.Home.Dir, p.taskID)
	if err != nil {
		return nil, err
	}
	p.env = env
	if p.adapter == "docker" {
		if err := p.probeMount(); err != nil {
			return nil, err
		}
	}
	ok = true
	return p, nil
}

func (p *project) readOnlyPaths() []string {
	paths := make([]string, len(p.deps))
	for i, d := range p.deps {
		paths[i] = d.resolved
	}
	return paths
}

func (p *project) probeMount() error {
	timeout := sandbox.MountProbeTimeout
	if p.in.CommandTimeout > 0 && p.in.CommandTimeout < timeout {
		timeout = p.in.CommandTimeout
	}
	err := sandbox.CheckDockerMounts(p.checkouts, p.in.Home.Dir, p.readOnlyPaths(), func(argv []string) (sandbox.MountProbeResult, error) {
		obs, err := p.runSpec(p.checkouts, timeout, argv, false)
		return sandbox.MountProbeResult{ExitCode: obs.ExitCode, TimedOut: obs.TimedOut, Stderr: obs.Stderr}, err
	})
	if err != nil {
		return fmt.Errorf("engineer: %w (worktree %s)", err, p.in.Worktree)
	}
	return nil
}

func (p *project) close() {
	_ = os.RemoveAll(p.checkouts)
	_ = sandbox.RemoveTempDir(p.in.Home.Dir, p.taskID)
}

type checkout struct {
	dir    string
	remove func()
}

func (p *project) checkout(commit, name string) (checkout, error) {
	dir := filepath.Join(p.checkouts, name)
	remove, err := gitio.Exec.DetachedCheckout(p.in.Worktree, dir, commit)
	if err != nil {
		return checkout{}, err
	}
	for _, dep := range p.deps {
		target := filepath.Join(dir, dep.rel)
		if _, err := os.Lstat(target); err == nil {
			remove()
			return checkout{}, fmt.Errorf("dependency %s is tracked in the commit; dependencies must be untracked paths", dep.rel)
		}
		if err := linkDep(dep.resolved, target); err != nil {
			remove()
			return checkout{}, err
		}
	}
	return checkout{dir: dir, remove: remove}, nil
}

// node_modules is a folder of links, one per package, so a tool that keeps its cache inside it (vite, vitest) would write into the shared install.
func linkDep(resolved, target string) error {
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	if filepath.Base(target) != "node_modules" {
		return os.Symlink(resolved, target)
	}
	return sandbox.LinkNodeModules(resolved, target)
}

func installRoots(argv0 string) []string {
	var roots []string
	for _, name := range []string{argv0, "node"} {
		path, err := exec.LookPath(name)
		if err != nil {
			continue
		}
		if real, err := filepath.EvalSymlinks(path); err == nil {
			path = real
		}
		bin := filepath.Dir(path)
		roots = append(roots, bin, filepath.Dir(bin))
	}
	return roots
}

func (p *project) runSpec(dir string, timeout time.Duration, argv []string, recordBackend bool) (runner.Observation, error) {
	spec := runner.Spec{Argv: argv, Dir: dir, Timeout: timeout, Env: p.env}
	if p.adapter != "none" {
		readOnly := p.readOnlyPaths()
		if p.adapter == "landlock" {
			for _, root := range installRoots(argv[0]) {
				if root != "/" && root != "/usr" && !slices.Contains(readOnly, root) {
					readOnly = append(readOnly, root)
				}
			}
		}
		spec.Sandbox = &runner.Sandbox{Worktree: dir, VerifyHome: p.env["HOME"], TempDir: p.env["TMPDIR"],
			Adapter: p.adapter, Image: p.image, ReadOnly: readOnly}
	}
	execute := p.in.Exec
	if execute == nil {
		execute = runner.Run
	}
	obs, err := execute(spec)
	if err != nil {
		return obs, fmt.Errorf("engineer: %w", err)
	}
	if recordBackend && p.backend == "" && obs.Sandbox != "" {
		p.backend = obs.Sandbox
	}
	return obs, nil
}

func (p *project) exec(dir string, argv []string) (runner.Observation, error) {
	return p.runSpec(dir, p.in.CommandTimeout, argv, true)
}

func (p *project) execWithEnv(dir string, argv []string, extra map[string]string) (runner.Observation, error) {
	orig := p.env
	if len(extra) > 0 {
		merged := make(map[string]string, len(orig)+len(extra))
		for k, v := range orig {
			merged[k] = v
		}
		for k, v := range extra {
			merged[k] = v
		}
		p.env = merged
		defer func() { p.env = orig }()
	}
	return p.runSpec(dir, p.in.CommandTimeout, argv, true)
}

func ExpandFiles(argv, files []string) []string {
	var out []string
	for _, a := range argv {
		switch {
		case a == "{files}":
			out = append(out, files...)
		case strings.Contains(a, "{files}"):
			out = append(out, strings.ReplaceAll(a, "{files}", strings.Join(files, " ")))
		default:
			out = append(out, a)
		}
	}
	return out
}

func ObservationText(obs runner.Observation) string {
	var b strings.Builder
	fmt.Fprintf(&b, "$ %s\nexit %d", strings.Join(obs.Argv, " "), obs.ExitCode)
	if obs.TimedOut {
		b.WriteString(" (timed out)")
	}
	fmt.Fprintf(&b, " in %.1fs, sandbox %s\n", obs.DurationS, obs.Sandbox)
	if obs.Stdout != "" {
		b.WriteString("--- stdout ---\n" + obs.Stdout)
		if !strings.HasSuffix(obs.Stdout, "\n") {
			b.WriteString("\n")
		}
	}
	if obs.Stderr != "" {
		b.WriteString("--- stderr ---\n" + obs.Stderr)
		if !strings.HasSuffix(obs.Stderr, "\n") {
			b.WriteString("\n")
		}
	}
	return b.String()
}

func failed(obs runner.Observation) bool { return obs.TimedOut || obs.ExitCode != 0 }
