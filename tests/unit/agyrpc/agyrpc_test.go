package agyrpc_test

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/agyrpc"
	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/tests/support/fakeomp"
)

type fakeProc struct {
	stdinR  *io.PipeReader
	stdinW  *io.PipeWriter
	stdoutR *io.PipeReader
	stdoutW *io.PipeWriter
	stderrR *io.PipeReader
	stderrW *io.PipeWriter

	mu       sync.Mutex
	killed   bool
	killedCh chan struct{}
	received []map[string]any
	done     chan int
}

func (p *fakeProc) Stdin() io.WriteCloser { return p.stdinW }
func (p *fakeProc) Stdout() io.Reader     { return p.stdoutR }
func (p *fakeProc) Stderr() io.Reader     { return p.stderrR }
func (p *fakeProc) Wait() int             { return <-p.done }
func (p *fakeProc) Kill() {
	p.mu.Lock()
	already := p.killed
	p.killed = true
	p.mu.Unlock()
	if !already {
		close(p.killedCh)
		_ = p.stdinR.Close()
		_ = p.stdoutW.Close()
		_ = p.stderrW.Close()
	}
}

type fakeStarter struct {
	script func(t *testing.T, p *fakeProc, lines <-chan map[string]any)
	t      *testing.T
	proc   *fakeProc
	argv   []string
}

func (s *fakeStarter) Start(argv []string, _ string, _ []string) (omprpc.Proc, error) {
	s.argv = append([]string(nil), argv...)
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	errR, errW := io.Pipe()
	p := &fakeProc{
		stdinR: inR, stdinW: inW,
		stdoutR: outR, stdoutW: outW,
		stderrR: errR, stderrW: errW,
		killedCh: make(chan struct{}),
		done:     make(chan int, 1),
	}
	s.proc = p
	inLines := make(chan map[string]any, 16)
	go func() {
		defer close(inLines)
		sc := bufio.NewScanner(inR)
		for sc.Scan() {
			var m map[string]any
			if json.Unmarshal(sc.Bytes(), &m) == nil {
				p.mu.Lock()
				p.received = append(p.received, m)
				p.mu.Unlock()
				inLines <- m
			}
		}
	}()
	go func() {
		s.script(s.t, p, inLines)
		_ = outW.Close()
		_ = errW.Close()
		p.done <- 0
	}()
	return p, nil
}

func emit(p *fakeProc, v map[string]any) {
	b, _ := json.Marshal(v)
	_, _ = p.stdoutW.Write(append(b, '\n'))
}

func TestArgv(t *testing.T) {
	t.Parallel()
	got := agyrpc.Argv([]string{"agy"}, agyrpc.Options{
		Model: "gemini-4-carbon-medium", Thinking: "high", SchemaPath: "/tmp/schema.json",
	})
	want := []string{
		"agy", "--input-format", "stream-json", "--output-format", "stream-json",
		"--json-schema", "/tmp/schema.json", "--mode", "accept-edits",
		"--settings", `{"permissions":{"allow":[],"ask":[],"deny":[]},"toolPermission":"request-review"}`,
		"--disable-slash-commands", "-p=",
		"--model", "gemini-4-carbon-medium", "--effort", "high",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Argv = %q, want %q", got, want)
	}
	if agyrpc.Effort("off") != "low" || agyrpc.Effort("minimal") != "low" || agyrpc.Effort("auto") != "" {
		t.Fatalf("unexpected Effort mapping")
	}
}

func TestSettingsAllowOnlyTheCageProgram(t *testing.T) {
	t.Parallel()
	var s struct {
		ToolPermission string `json:"toolPermission"`
		Permissions    struct{ Allow, Deny, Ask []string }
	}
	if err := json.Unmarshal([]byte(agyrpc.Settings([]string{"/usr/local/bin/docker", "exec"}, []string{"/wt/.git"})), &s); err != nil {
		t.Fatal(err)
	}
	if s.ToolPermission != "request-review" || len(s.Permissions.Allow) != 1 || len(s.Permissions.Ask) != 0 ||
		!reflect.DeepEqual(s.Permissions.Deny, []string{"write_file(/wt/.git)"}) {
		t.Fatalf("settings: %+v", s)
	}
	rule := s.Permissions.Allow[0]
	pattern, ok := strings.CutPrefix(rule, "command(regex:")
	if !ok {
		t.Fatalf("rule %s is not a command rule; agy never matches an unsandboxed rule", rule)
	}
	re := regexp.MustCompile(strings.TrimSuffix(pattern, ")"))
	heredoc := "'/usr/local/bin/docker' 'exec' 'x' 'sh' '-c' 'cat <<EOF > a.ts\nexport const a = 1\nEOF'"
	if !re.MatchString(`'/usr/local/bin/docker' 'exec' '-w' '/wt' 'x' 'sh' '-c' 'ls'`) || !re.MatchString(heredoc) || re.MatchString("ls") || re.MatchString("/usr/local/bin/docker exec x") {
		t.Fatalf("rule %s matches the wrong command lines", rule)
	}
}

func TestADocsSessionHasOnlyTheForwarderAsItsMCPServer(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	if _, err := agyrpc.PrepareSession(agyrpc.HomeSpec{ScratchHome: home, WorkerPrompt: "w", BunBin: "/bun", GuardHookPath: "/hook.ts", DocsSocket: "/tmp/t12d-x/c7.sock"}, nil, nil); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(home, ".gemini", "config", "mcp_config.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		McpServers map[string]struct {
			ServerURL      string                     `json:"serverUrl"`
			TimeoutSeconds int                        `json:"timeoutSeconds"`
			Tools          map[string]map[string]bool `json:"tools"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	c7, ok := cfg.McpServers["context7"]
	if len(cfg.McpServers) != 1 || !ok || c7.ServerURL != "unix:///tmp/t12d-x/c7.sock" || c7.TimeoutSeconds <= 0 ||
		!c7.Tools["resolve-library-id"]["eager"] || !c7.Tools["query-docs"]["eager"] || len(c7.Tools) != 2 {
		t.Fatalf("mcp_config.json: %s", raw)
	}
	env := map[string]string{}
	settings, err := agyrpc.WithDocs("/tmp/t12d-x/c7.sock", agyrpc.Settings([]string{"/usr/bin/docker"}, nil), env)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(settings, `"mcp(context7/*)"`) || !strings.Contains(settings, "command(regex:") || env[agyrpc.DocsEnv] != "context7" {
		t.Fatalf("settings %s env %v", settings, env)
	}
	plain := t.TempDir()
	if _, err := agyrpc.PrepareSession(agyrpc.HomeSpec{ScratchHome: plain, WorkerPrompt: "w", BunBin: "/bun", GuardHookPath: "/hook.ts"}, nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(plain, ".gemini", "config", "mcp_config.json")); !os.IsNotExist(err) {
		t.Fatalf("a session without docs has an MCP config: %v", err)
	}
	before := agyrpc.Settings(nil, nil)
	if after, _ := agyrpc.WithDocs("", before, env); after != before {
		t.Fatal("no socket changed the settings")
	}
}

func TestCageSessionDeniesTheRecordsButNotAWorktreeInsideTheStateHome(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	wt := filepath.Join(home, "worktrees", "r-1@t1")
	if out, err := exec.Command("git", "init", "-q", wt).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	env, settings, err := agyrpc.CageSession([]string{"/usr/bin/docker", "exec", "-w", "{cwd}", "c", "sh", "-c"}, wt, home)
	if err != nil {
		t.Fatal(err)
	}
	var s struct{ Permissions struct{ Deny []string } }
	if err := json.Unmarshal([]byte(settings), &s); err != nil {
		t.Fatal(err)
	}
	for _, d := range s.Permissions.Deny {
		if d == "write_file("+home+")" || d == "write_file("+wt+")" {
			t.Fatalf("deny %s covers the worktree: %v", d, s.Permissions.Deny)
		}
	}
	if !slices.Contains(s.Permissions.Deny, "write_file("+filepath.Join(home, "requests")+")") || !strings.Contains(env["T12_CAGE_EXEC"], "{cwd}") {
		t.Fatalf("deny %v, env %v", s.Permissions.Deny, env)
	}
}

func TestAcceptedFirstTurn(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	transcript := filepath.Join(dir, "transcript.jsonl")
	st := &fakeStarter{t: t, script: func(t *testing.T, p *fakeProc, in <-chan map[string]any) {
		emit(p, map[string]any{
			"event": "init",
			"init":  map[string]any{"model": "gemini-4-carbon-medium", "tools": []any{"view_file", "finish"}},
		})
		msg := <-in
		if msg["event"] != "user" {
			t.Errorf("expected user event, got %v", msg)
		}
		emit(p, map[string]any{
			"event": "step_update",
			"step_update": map[string]any{
				"step_type": "agent_response", "state": "DONE",
				"usage": map[string]any{"input_tokens": 1000, "output_tokens": 50, "thinking_tokens": 20, "cache_read_tokens": 400},
			},
		})
		emit(p, map[string]any{
			"event": "result",
			"result": map[string]any{
				"status": "SUCCESS", "num_turns": 1,
				"structured_output": map[string]any{
					"tool": "engineer_done",
					"args": map[string]any{"summary": "implemented feature", "tests": []any{"TestFoo"}},
				},
				"usage": map[string]any{"input_tokens": 1000, "output_tokens": 50, "thinking_tokens": 20, "cache_read_tokens": 400},
			},
		})
	}}

	out := agyrpc.RunWorker(omprpc.Spec{
		Argv: agyrpc.Argv([]string{"agy"}, agyrpc.Options{Model: "gemini-4-carbon-medium", SchemaPath: "/s.json"}),
		Dir:  dir, Prompt: "Build Foo", MaxTurns: 10, Timeout: 5 * time.Second,
		Transcript: transcript, MaxRejections: 3, Starter: st, Clock: fakeomp.NewClock(),
		OnCall: func(name string, args map[string]any) (bool, string, bool) {
			if name != "engineer_done" || args["summary"] != "implemented feature" {
				return false, "bad call", false
			}
			return true, "ok", true
		},
	})

	if out.Status != omprpc.StatusAccepted || out.Turns != 1 {
		t.Fatalf("outcome = %+v, want accepted in 1 turn", out)
	}
	wantUsage := []omprpc.ModelUsage{{
		Model: "gemini-4-carbon-medium", Input: 1000, Output: 50, Reasoning: 20, CacheRead: 400,
	}}
	if !reflect.DeepEqual(out.Usage, wantUsage) {
		t.Fatalf("usage = %+v, want %+v", out.Usage, wantUsage)
	}
	raw, err := os.ReadFile(transcript)
	if err != nil || !strings.Contains(string(raw), `"dir":"in"`) || !strings.Contains(string(raw), `"dir":"out"`) {
		t.Fatalf("transcript missing in/out lines:\n%s", string(raw))
	}
}

func TestRejectedThenAcceptedSameSessionWithoutDoubleCountingCumulativeUsage(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	st := &fakeStarter{t: t, script: func(t *testing.T, p *fakeProc, in <-chan map[string]any) {
		emit(p, map[string]any{"event": "init", "init": map[string]any{"model": "gemini-4-carbon-medium"}})
		<-in
		emit(p, map[string]any{
			"event": "step_update",
			"step_update": map[string]any{
				"step_type": "agent_response", "state": "DONE",
				"usage": map[string]any{"input_tokens": 1000, "output_tokens": 10, "thinking_tokens": 5, "cache_read_tokens": 0},
			},
		})
		emit(p, map[string]any{
			"event": "result",
			"result": map[string]any{
				"status": "SUCCESS", "num_turns": 1,
				"structured_output": map[string]any{"tool": "engineer_done", "args": map[string]any{"question": "wrong-args"}},
				"usage":             map[string]any{"input_tokens": 1000, "output_tokens": 10, "thinking_tokens": 5, "cache_read_tokens": 0},
			},
		})
		retry := <-in
		msg, _ := retry["message"].(map[string]any)
		content, _ := msg["content"].(string)
		if !strings.Contains(content, "engineer_done: missing required field: summary") {
			t.Errorf("retry prompt missing rejection reason: %q", content)
		}
		emit(p, map[string]any{
			"event": "step_update",
			"step_update": map[string]any{
				"step_type": "agent_response", "state": "DONE",
				"usage": map[string]any{"input_tokens": 200, "output_tokens": 15, "thinking_tokens": 8, "cache_read_tokens": 900},
			},
		})
		// Real agy emits cumulative totals in result.usage (1000+200=1200, 10+15=25, 5+8=13, 0+900=900).
		emit(p, map[string]any{
			"event": "result",
			"result": map[string]any{
				"status": "SUCCESS", "num_turns": 2,
				"structured_output": map[string]any{"tool": "engineer_done", "args": map[string]any{"summary": "fixed", "tests": []any{}}},
				"usage":             map[string]any{"input_tokens": 1200, "output_tokens": 25, "thinking_tokens": 13, "cache_read_tokens": 900},
			},
		})
	}}

	calls := 0
	out := agyrpc.RunWorker(omprpc.Spec{
		Argv: []string{"agy"}, Dir: dir, Prompt: "Do it", MaxTurns: 10, Timeout: 5 * time.Second,
		Transcript: filepath.Join(dir, "t.jsonl"), MaxRejections: 3, Starter: st, Clock: fakeomp.NewClock(),
		OnCall: func(name string, args map[string]any) (bool, string, bool) {
			calls++
			if calls == 1 {
				return false, "engineer_done: missing required field: summary", false
			}
			return true, "ok", true
		},
	})
	if out.Status != omprpc.StatusAccepted || out.Turns != 2 || len(out.Calls) != 2 {
		t.Fatalf("outcome = %+v, want accepted in 2 turns with 2 calls", out)
	}
	want := []omprpc.ModelUsage{{
		Model: "gemini-4-carbon-medium", Input: 1200, Output: 25, Reasoning: 13, CacheRead: 900,
	}}
	if !reflect.DeepEqual(out.Usage, want) {
		t.Fatalf("usage = %+v, want %+v (no double-counting)", out.Usage, want)
	}
}

func TestMaxRejectionsAndFinalRejection(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	st := &fakeStarter{t: t, script: func(t *testing.T, p *fakeProc, in <-chan map[string]any) {
		for range 3 {
			if _, ok := <-in; !ok {
				return
			}
			emit(p, map[string]any{
				"event": "result",
				"result": map[string]any{
					"status":            "SUCCESS",
					"structured_output": map[string]any{"tool": "green_ready", "args": map[string]any{"summary": "x"}},
				},
			})
		}
	}}
	out := agyrpc.RunWorker(omprpc.Spec{
		Argv: []string{"agy"}, Dir: dir, Prompt: "Go", MaxTurns: 10, Timeout: 5 * time.Second,
		Transcript: filepath.Join(dir, "t1.jsonl"), MaxRejections: 2, Starter: st, Clock: fakeomp.NewClock(),
		OnCall: func(string, map[string]any) (bool, string, bool) { return false, "tests failed", false },
	})
	if out.Status != omprpc.StatusRejected || len(out.Calls) != 3 {
		t.Fatalf("outcome = %+v, want StatusRejected after 3 calls", out)
	}

	stZero := &fakeStarter{t: t, script: func(t *testing.T, p *fakeProc, in <-chan map[string]any) {
		<-in
		emit(p, map[string]any{
			"event": "result",
			"result": map[string]any{
				"status":            "SUCCESS",
				"structured_output": map[string]any{"tool": "green_ready", "args": map[string]any{"summary": "x"}},
			},
		})
	}}
	outZero := agyrpc.RunWorker(omprpc.Spec{
		Argv: []string{"agy"}, Dir: dir, Prompt: "Go", MaxTurns: 10, Timeout: 5 * time.Second,
		Transcript: filepath.Join(dir, "tzero.jsonl"), MaxRejections: 0, Starter: stZero, Clock: fakeomp.NewClock(),
		OnCall: func(string, map[string]any) (bool, string, bool) { return false, "tests failed", false },
	})
	if outZero.Status != omprpc.StatusRejected || len(outZero.Calls) != 1 {
		t.Fatalf("zero max rejections outcome = %+v, want StatusRejected after 1 call", outZero)
	}

	stFinal := &fakeStarter{t: t, script: func(t *testing.T, p *fakeProc, in <-chan map[string]any) {
		<-in
		emit(p, map[string]any{
			"event": "result",
			"result": map[string]any{
				"status":            "SUCCESS",
				"structured_output": map[string]any{"tool": "green_ready", "args": map[string]any{"summary": "x"}},
			},
		})
	}}
	outFinal := agyrpc.RunWorker(omprpc.Spec{
		Argv: []string{"agy"}, Dir: dir, Prompt: "Go", MaxTurns: 10, Timeout: 5 * time.Second,
		Transcript: filepath.Join(dir, "t2.jsonl"), MaxRejections: 3, Starter: stFinal, Clock: fakeomp.NewClock(),
		OnCall: func(string, map[string]any) (bool, string, bool) { return false, "was superseded", true },
	})
	if outFinal.Status != omprpc.StatusRejected || len(outFinal.Calls) != 1 {
		t.Fatalf("final rejection outcome = %+v, want 1 call StatusRejected", outFinal)
	}
}

func TestEmptyOutputNudgesOnceThenNoCall(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	st := &fakeStarter{t: t, script: func(t *testing.T, p *fakeProc, in <-chan map[string]any) {
		<-in
		emit(p, map[string]any{"event": "result", "result": map[string]any{"status": "SUCCESS", "response": "plain text"}})
		nudge, ok := <-in
		if !ok {
			t.Errorf("expected nudge on stdin")
			return
		}
		msg, _ := nudge["message"].(map[string]any)
		if !strings.Contains(msg["content"].(string), "finish") && !strings.Contains(msg["content"].(string), "Finish") {
			t.Errorf("unexpected nudge: %v", nudge)
		}
		emit(p, map[string]any{"event": "result", "result": map[string]any{"status": "SUCCESS", "response": ""}})
	}}
	out := agyrpc.RunWorker(omprpc.Spec{
		Argv: []string{"agy"}, Dir: dir, Prompt: "Go", MaxTurns: 10, Timeout: 5 * time.Second,
		Transcript: filepath.Join(dir, "t.jsonl"), MaxRejections: 3, Starter: st, Clock: fakeomp.NewClock(),
		OnCall: func(string, map[string]any) (bool, string, bool) { return true, "ok", true },
	})
	if out.Status != omprpc.StatusNoCall {
		t.Fatalf("outcome = %+v, want StatusNoCall", out)
	}
}

// agy ends a turn with an empty answer when it denies a command (run7: Flash and Hydrogen Analyzers); the
// model is told why and may still finish, and a model that keeps asking for commands still ends.
func TestADeniedCommandIsExplainedAndTheSessionCanStillFinish(t *testing.T) {
	t.Parallel()
	deniedTurn := map[string]any{"event": "result", "result": map[string]any{
		"status": "SUCCESS", "response": "", "denied_actions": []any{map[string]any{"action": "command", "display_name": "Bash"}}}}
	run := func(t *testing.T, deniedTurns int, finish bool) (omprpc.Outcome, []string) {
		dir := t.TempDir()
		var told []string
		st := &fakeStarter{t: t, script: func(t *testing.T, p *fakeProc, in <-chan map[string]any) {
			<-in
			for range deniedTurns {
				emit(p, deniedTurn)
				msg, ok := <-in
				if !ok {
					return
				}
				m, _ := msg["message"].(map[string]any)
				content, _ := m["content"].(string)
				told = append(told, content)
			}
			if finish {
				emit(p, map[string]any{"event": "result", "result": map[string]any{"status": "SUCCESS",
					"structured_output": map[string]any{"tool": "plan", "args": map[string]any{"approach": "x"}}}})
			}
		}}
		out := agyrpc.RunWorker(omprpc.Spec{
			Argv: []string{"agy"}, Dir: dir, Prompt: "Go", MaxTurns: 20, Timeout: 5 * time.Second,
			Transcript: filepath.Join(dir, "t.jsonl"), MaxRejections: 3, Starter: st, Clock: fakeomp.NewClock(),
			OnCall: func(string, map[string]any) (bool, string, bool) { return true, "ok", true },
		})
		return out, told
	}

	out, told := run(t, 2, true)
	if out.Status != omprpc.StatusAccepted {
		t.Fatalf("two denied turns then a plan: outcome = %+v, want accepted", out)
	}
	if len(told) != 2 || !strings.Contains(told[0], "not run") || !strings.Contains(told[0], "file tools") {
		t.Fatalf("the model was not told why its command produced nothing: %q", told)
	}

	out, told = run(t, 5, false)
	if out.Status != omprpc.StatusNoCall {
		t.Fatalf("a model that only asks for commands: outcome = %+v, want StatusNoCall", out)
	}
	if len(told) != 4 {
		t.Fatalf("messages sent = %d, want 3 explanations and 1 reminder: %q", len(told), told)
	}
}

// agy 1.5 names a refused caged command "unsandboxed" (production Analyzer, Gemini Enterprise sign-in): it is
// explained like a refused command, so the model may still finish instead of the session ending with no plan.
func TestADeniedUnsandboxedCommandIsExplainedAndTheSessionCanStillFinish(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	var told []string
	st := &fakeStarter{t: t, script: func(t *testing.T, p *fakeProc, in <-chan map[string]any) {
		<-in
		for range 2 {
			emit(p, map[string]any{"event": "result", "result": map[string]any{
				"status": "SUCCESS", "response": "", "denied_actions": []any{map[string]any{"action": "unsandboxed", "display_name": "Bash"}}}})
			msg, ok := <-in
			if !ok {
				return
			}
			m, _ := msg["message"].(map[string]any)
			content, _ := m["content"].(string)
			told = append(told, content)
		}
		emit(p, map[string]any{"event": "result", "result": map[string]any{"status": "SUCCESS",
			"structured_output": map[string]any{"tool": "plan", "args": map[string]any{"approach": "x"}}}})
	}}
	out := agyrpc.RunWorker(omprpc.Spec{
		Argv: []string{"agy"}, Dir: dir, Prompt: "Go", MaxTurns: 20, Timeout: 5 * time.Second,
		Transcript: filepath.Join(dir, "t.jsonl"), MaxRejections: 3, Starter: st, Clock: fakeomp.NewClock(),
		OnCall: func(string, map[string]any) (bool, string, bool) { return true, "ok", true },
	})
	if out.Status != omprpc.StatusAccepted {
		t.Fatalf("outcome = %+v, want StatusAccepted", out)
	}
	if len(told) != 2 || !strings.Contains(told[0], "That command was not run") {
		t.Fatalf("told = %q, want the refused-command explanation twice", told)
	}
}

func TestTurnCapTimeoutAndRateLimit(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()

	stCap := &fakeStarter{t: t, script: func(t *testing.T, p *fakeProc, in <-chan map[string]any) {
		<-in
		for range 4 {
			emit(p, map[string]any{
				"event":       "step_update",
				"step_update": map[string]any{"step_type": "agent_response", "state": "DONE"},
			})
		}
		<-p.killedCh
	}}
	outCap := agyrpc.RunWorker(omprpc.Spec{
		Argv: []string{"agy"}, Dir: dir, Prompt: "Go", MaxTurns: 3, Timeout: 5 * time.Second,
		Transcript: filepath.Join(dir, "cap.jsonl"), MaxRejections: 3, Starter: stCap, Clock: fakeomp.NewClock(),
		OnCall: func(string, map[string]any) (bool, string, bool) { return true, "ok", true },
	})
	if outCap.Status != omprpc.StatusTurnCap {
		t.Fatalf("turn cap outcome = %+v, want StatusTurnCap", outCap)
	}

	stExact := &fakeStarter{t: t, script: func(t *testing.T, p *fakeProc, in <-chan map[string]any) {
		<-in
		for range 3 {
			emit(p, map[string]any{
				"event":       "step_update",
				"step_update": map[string]any{"step_type": "agent_response", "state": "DONE"},
			})
		}
		emit(p, map[string]any{
			"event": "result",
			"result": map[string]any{
				"status":            "SUCCESS",
				"structured_output": map[string]any{"tool": "green_ready", "args": map[string]any{"summary": "done"}},
			},
		})
	}}
	outExact := agyrpc.RunWorker(omprpc.Spec{
		Argv: []string{"agy"}, Dir: dir, Prompt: "Go", MaxTurns: 3, Timeout: 5 * time.Second,
		Transcript: filepath.Join(dir, "exact.jsonl"), MaxRejections: 3, Starter: stExact, Clock: fakeomp.NewClock(),
		OnCall: func(string, map[string]any) (bool, string, bool) { return true, "ok", true },
	})
	if outExact.Status != omprpc.StatusAccepted {
		t.Fatalf("exact turn cap outcome = %+v, want StatusAccepted", outExact)
	}

	stRate := &fakeStarter{t: t, script: func(t *testing.T, p *fakeProc, in <-chan map[string]any) {
		<-in
		emit(p, map[string]any{
			"event":  "result",
			"result": map[string]any{"status": "ERROR", "error": "HTTP 429 RESOURCE_EXHAUSTED: quota exceeded"},
		})
	}}
	outRate := agyrpc.RunWorker(omprpc.Spec{
		Argv: []string{"agy"}, Dir: dir, Prompt: "Go", MaxTurns: 10, Timeout: 5 * time.Second,
		Transcript: filepath.Join(dir, "rate.jsonl"), MaxRejections: 3, Starter: stRate, Clock: fakeomp.NewClock(),
		OnCall: func(string, map[string]any) (bool, string, bool) { return true, "ok", true },
	})
	if outRate.Status != omprpc.StatusRateLimited {
		t.Fatalf("rate limit outcome = %+v, want StatusRateLimited", outRate)
	}

	clock := fakeomp.NewClock()
	stTimeout := &fakeStarter{t: t, script: func(t *testing.T, p *fakeProc, in <-chan map[string]any) {
		<-in
		clock.Advance(10 * time.Second)
		<-p.killedCh
	}}
	outTimeout := agyrpc.RunWorker(omprpc.Spec{
		Argv: []string{"agy"}, Dir: dir, Prompt: "Go", MaxTurns: 10, Timeout: 5 * time.Second,
		Transcript: filepath.Join(dir, "timeout.jsonl"), MaxRejections: 3, Starter: stTimeout, Clock: clock,
		OnCall: func(string, map[string]any) (bool, string, bool) { return true, "ok", true },
	})
	if outTimeout.Status != omprpc.StatusTimeout {
		t.Fatalf("timeout outcome = %+v, want StatusTimeout", outTimeout)
	}

	clockRate := fakeomp.NewClock()
	stTimeoutRate := &fakeStarter{t: t, script: func(t *testing.T, p *fakeProc, in <-chan map[string]any) {
		<-in
		_, _ = p.stderrW.Write([]byte("HTTP 429 RESOURCE_EXHAUSTED retrying\n"))
		clockRate.Advance(10 * time.Second)
		<-p.killedCh
	}}
	outTimeoutRate := agyrpc.RunWorker(omprpc.Spec{
		Argv: []string{"agy"}, Dir: dir, Prompt: "Go", MaxTurns: 10, Timeout: 5 * time.Second,
		Transcript: filepath.Join(dir, "timeoutrate.jsonl"), MaxRejections: 3, Starter: stTimeoutRate, Clock: clockRate,
		OnCall: func(string, map[string]any) (bool, string, bool) { return true, "ok", true },
	})
	if outTimeoutRate.Status != omprpc.StatusRateLimited {
		t.Fatalf("timeout rate limit outcome = %+v, want StatusRateLimited", outTimeoutRate)
	}
}

type hungStderrStarter struct {
	inner      *fakeStarter
	hungReader *io.PipeReader
}

type hungStderrProc struct {
	omprpc.Proc
	hungReader *io.PipeReader
}

func (p *hungStderrProc) Stderr() io.Reader { return p.hungReader }

func (s *hungStderrStarter) Start(argv []string, dir string, env []string) (omprpc.Proc, error) {
	p, err := s.inner.Start(argv, dir, env)
	if err != nil {
		return nil, err
	}
	return &hungStderrProc{Proc: p, hungReader: s.hungReader}, nil
}

func TestExitedChildWithHungStderrDoesNotHang(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	pr, pw := io.Pipe()
	defer func() { _ = pw.Close(); _ = pr.Close() }()

	st := &hungStderrStarter{
		hungReader: pr,
		inner: &fakeStarter{t: t, script: func(t *testing.T, p *fakeProc, in <-chan map[string]any) {
			<-in
		}},
	}
	done := make(chan omprpc.Outcome, 1)
	go func() {
		done <- agyrpc.RunWorker(omprpc.Spec{
			Argv: []string{"agy"}, Dir: dir, Prompt: "Go", MaxTurns: 5, Timeout: 30 * time.Second,
			Transcript: filepath.Join(dir, "hung.jsonl"), MaxRejections: 1, Starter: st,
			OnCall: func(string, map[string]any) (bool, string, bool) { return true, "ok", true },
		})
	}()
	select {
	case out := <-done:
		if out.Status != omprpc.StatusError {
			t.Fatalf("outcome = %+v, want StatusError", out)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("RunWorker blocked waiting on hung stderr pipe")
	}
}

func TestTokenCapEnforcementAndMaxCostFallback(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()

	stStep := &fakeStarter{t: t, script: func(t *testing.T, p *fakeProc, in <-chan map[string]any) {
		<-in
		for range 2 {
			emit(p, map[string]any{
				"event": "step_update",
				"step_update": map[string]any{
					"step_type": "agent_response", "state": "DONE",
					"usage": map[string]any{"input_tokens": 600, "output_tokens": 100},
				},
			})
		}
		<-p.killedCh
	}}
	outStep := agyrpc.RunWorker(omprpc.Spec{
		Argv: []string{"agy"}, Dir: dir, Prompt: "Go", MaxTurns: 10, MaxTokens: 1000, Timeout: 5 * time.Second,
		Transcript: filepath.Join(dir, "step-cap.jsonl"), MaxRejections: 3, Starter: stStep, Clock: fakeomp.NewClock(),
		OnCall: func(string, map[string]any) (bool, string, bool) { return true, "ok", true },
	})
	if outStep.Status != omprpc.StatusCostCap {
		t.Fatalf("step token cap outcome = %+v, want StatusCostCap", outStep)
	}

	cost := 0.01
	stDerived := &fakeStarter{t: t, script: func(t *testing.T, p *fakeProc, in <-chan map[string]any) {
		<-in
		emit(p, map[string]any{
			"event": "result",
			"result": map[string]any{
				"status":            "SUCCESS",
				"structured_output": map[string]any{"tool": "done", "args": map[string]any{}},
				"usage":             map[string]any{"input_tokens": 4500, "output_tokens": 600},
			},
		})
	}}
	outDerived := agyrpc.RunWorker(omprpc.Spec{
		Argv: []string{"agy"}, Dir: dir, Prompt: "Go", MaxTurns: 10, MaxCost: &cost, Timeout: 5 * time.Second,
		Transcript: filepath.Join(dir, "derived-cap.jsonl"), MaxRejections: 3, Starter: stDerived, Clock: fakeomp.NewClock(),
		OnCall: func(string, map[string]any) (bool, string, bool) { return true, "ok", true },
	})
	if outDerived.Status != omprpc.StatusCostCap {
		t.Fatalf("derived MaxCost token cap outcome = %+v, want StatusCostCap", outDerived)
	}

	stCached := &fakeStarter{t: t, script: func(t *testing.T, p *fakeProc, in <-chan map[string]any) {
		<-in
		emit(p, map[string]any{
			"event": "result",
			"result": map[string]any{
				"status":            "SUCCESS",
				"structured_output": map[string]any{"tool": "done", "args": map[string]any{}},
				"usage":             map[string]any{"input_tokens": 3000, "output_tokens": 0, "cache_read_tokens": 6000},
			},
		})
	}}
	outCached := agyrpc.RunWorker(omprpc.Spec{
		Argv: []string{"agy"}, Dir: dir, Prompt: "Go", MaxTurns: 10, MaxCost: &cost, Timeout: 5 * time.Second,
		Transcript: filepath.Join(dir, "cached-cap.jsonl"), MaxRejections: 3, Starter: stCached, Clock: fakeomp.NewClock(),
		OnCall: func(string, map[string]any) (bool, string, bool) { return true, "ok", true },
	})
	if outCached.Status != omprpc.StatusAccepted {
		t.Fatalf("9000 tokens of which 6000 cached on a 5000-token budget = %+v, want StatusAccepted", outCached)
	}

	stOverride := &fakeStarter{t: t, script: func(t *testing.T, p *fakeProc, in <-chan map[string]any) {
		<-in
		emit(p, map[string]any{
			"event": "result",
			"result": map[string]any{
				"status":            "SUCCESS",
				"structured_output": map[string]any{"tool": "done", "args": map[string]any{}},
				"usage":             map[string]any{"input_tokens": 7000, "output_tokens": 1000},
			},
		})
	}}
	outOverride := agyrpc.RunWorker(omprpc.Spec{
		Argv: []string{"agy"}, Dir: dir, Prompt: "Go", MaxTurns: 10, MaxCost: &cost, MaxTokens: 20000, Timeout: 5 * time.Second,
		Transcript: filepath.Join(dir, "override-cap.jsonl"), MaxRejections: 3, Starter: stOverride, Clock: fakeomp.NewClock(),
		OnCall: func(string, map[string]any) (bool, string, bool) { return true, "ok", true },
	})
	if outOverride.Status != omprpc.StatusAccepted {
		t.Fatalf("explicit MaxTokens override outcome = %+v, want StatusAccepted", outOverride)
	}
}

type stepClock struct {
	*fakeomp.Clock
	step time.Duration
}

func (c *stepClock) Now() time.Time {
	t := c.Clock.Now()
	c.Clock.Advance(c.step)
	return t
}

func TestToolCallsTrackActiveDoneErrorAndDuration(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	base := fakeomp.NewClock()
	start := base.Now()
	clock := &stepClock{Clock: base, step: 100 * time.Millisecond}
	st := &fakeStarter{t: t, script: func(t *testing.T, p *fakeProc, in <-chan map[string]any) {
		emit(p, map[string]any{"event": "init", "init": map[string]any{"model": "gemini-4-neon"}})
		<-in
		emit(p, map[string]any{
			"event": "step_update",
			"step_update": map[string]any{
				"step_type": "tool", "state": "ACTIVE", "step_index": 2, "tool_name": "read_file",
				"tool_info": map[string]any{"name": "read_file", "parameters": map[string]any{"Path": "a.ts"}},
			},
		})
		emit(p, map[string]any{
			"event": "step_update",
			"step_update": map[string]any{
				"step_type": "tool", "state": "ACTIVE", "step_index": 3, "tool_name": "run_command",
				"tool_info": map[string]any{"name": "run_command"},
			},
		})
		emit(p, map[string]any{
			"event": "step_update",
			"step_update": map[string]any{
				"step_type": "tool", "state": "DONE", "step_index": 2, "duration_seconds": 1.5, "tool_name": "read_file",
				"tool_info": map[string]any{"name": "read_file", "output": "ok"},
			},
		})
		emit(p, map[string]any{
			"event": "step_update",
			"step_update": map[string]any{
				"step_type": "tool", "state": "ERROR", "step_index": 3, "tool_name": "run_command",
				"tool_info": map[string]any{"name": "run_command", "error": map[string]any{"message": "denied", "type": "TOOL_ERROR"}},
			},
		})
		emit(p, map[string]any{
			"event": "step_update",
			"step_update": map[string]any{
				"step_type": "tool", "state": "DONE", "step_index": 4, "duration_seconds": 0.25, "tool_name": "write_file",
				"tool_info": map[string]any{"name": "write_file"},
			},
		})
		emit(p, map[string]any{
			"event": "result",
			"result": map[string]any{
				"status": "SUCCESS", "num_turns": 1,
				"structured_output": map[string]any{"tool": "done", "args": map[string]any{"ok": true}},
				"usage":             map[string]any{"input_tokens": 10, "output_tokens": 5},
			},
		})
	}}

	out := agyrpc.RunWorker(omprpc.Spec{
		Argv: []string{"agy"}, Dir: dir, Prompt: "Check", MaxTurns: 10, Timeout: 5 * time.Second,
		Transcript: filepath.Join(dir, "tools.jsonl"), MaxRejections: 3, Starter: st, Clock: clock,
		OnCall: func(string, map[string]any) (bool, string, bool) { return true, "ok", true },
	})
	if out.Status != omprpc.StatusAccepted {
		t.Fatalf("outcome = %+v, want StatusAccepted", out)
	}
	wantCalls := []omprpc.ToolCall{
		{Name: "read_file", Failed: false, Started: start, Duration: 1500 * time.Millisecond},
		{Name: "run_command", Failed: true, Started: start.Add(100 * time.Millisecond), Duration: 100 * time.Millisecond},
		{Name: "write_file", Failed: false, Started: start.Add(300 * time.Millisecond), Duration: 250 * time.Millisecond},
	}
	if !reflect.DeepEqual(out.ToolCalls, wantCalls) {
		t.Fatalf("ToolCalls = %+v, want %+v", out.ToolCalls, wantCalls)
	}
	sess := omprpc.SessionOf("s1", "agy", "gemini-4-neon", start, start.Add(time.Second), out)
	if len(sess.Usage) != 1 || sess.Usage[0].CostUSD != nil {
		t.Fatalf("agy session CostUSD should stay nil: %+v", sess.Usage)
	}
	wantTools := []record.SessionTool{
		{Name: "read_file", Failed: false, At: record.Unix(start), MS: 1500},
		{Name: "run_command", Failed: true, At: record.Unix(start.Add(100 * time.Millisecond)), MS: 100},
		{Name: "write_file", Failed: false, At: record.Unix(start.Add(300 * time.Millisecond)), MS: 250},
	}
	if !reflect.DeepEqual(sess.Tools, wantTools) {
		t.Fatalf("Session.Tools = %+v, want %+v", sess.Tools, wantTools)
	}
}

func TestToolStepsWithoutAClockUseTheWallClock(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	st := &fakeStarter{t: t, script: func(t *testing.T, p *fakeProc, in <-chan map[string]any) {
		emit(p, map[string]any{"event": "init", "init": map[string]any{"model": "gemini-4-neon"}})
		<-in
		emit(p, map[string]any{"event": "step_update", "step_update": map[string]any{
			"step_type": "tool", "state": "ACTIVE", "step_index": 1, "tool_name": "read_file",
		}})
		emit(p, map[string]any{"event": "step_update", "step_update": map[string]any{
			"step_type": "tool", "state": "DONE", "step_index": 1, "tool_name": "read_file",
		}})
		emit(p, map[string]any{"event": "result", "result": map[string]any{
			"status": "SUCCESS", "num_turns": 1,
			"structured_output": map[string]any{"tool": "done", "args": map[string]any{"ok": true}},
		}})
	}}
	before := time.Now()
	out := agyrpc.RunWorker(omprpc.Spec{
		Argv: []string{"agy"}, Dir: dir, Prompt: "Check", MaxTurns: 10, Timeout: 5 * time.Second,
		Transcript: filepath.Join(dir, "noclock.jsonl"), MaxRejections: 3, Starter: st,
		OnCall: func(string, map[string]any) (bool, string, bool) { return true, "ok", true },
	})
	if out.Status != omprpc.StatusAccepted {
		t.Fatalf("outcome = %+v, want StatusAccepted", out)
	}
	if len(out.ToolCalls) != 1 || out.ToolCalls[0].Name != "read_file" || out.ToolCalls[0].Started.Before(before) {
		t.Fatalf("ToolCalls = %+v, want one read_file started on the wall clock", out.ToolCalls)
	}
}

func TestSessionWithNoToolCallsReturnsEmptySliceNotNil(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	st := &fakeStarter{t: t, script: func(t *testing.T, p *fakeProc, in <-chan map[string]any) {
		<-in
		emit(p, map[string]any{
			"event": "result",
			"result": map[string]any{
				"status":            "SUCCESS",
				"structured_output": map[string]any{"tool": "done", "args": map[string]any{}},
			},
		})
	}}
	out := agyrpc.RunWorker(omprpc.Spec{
		Argv: []string{"agy"}, Dir: dir, Prompt: "Go", MaxTurns: 5, Timeout: 5 * time.Second,
		Transcript: filepath.Join(dir, "empty.jsonl"), MaxRejections: 2, Starter: st, Clock: fakeomp.NewClock(),
		OnCall: func(string, map[string]any) (bool, string, bool) { return true, "ok", true },
	})
	if out.ToolCalls == nil || len(out.ToolCalls) != 0 {
		t.Fatalf("ToolCalls = %#v, want empty non-nil slice", out.ToolCalls)
	}
}

func TestModelAwareCostCapForGemini4Hydrogen(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	budget := 0.25

	// Matches the production t5 code-review profile (~90k input, ~7.5k output, ~112k cache read):
	// total 209,775 tokens, weighted 125,598 (> 125,000 flat cap), but real cost ~$0.20 <= $0.25.
	stUnder := &fakeStarter{t: t, script: func(t *testing.T, p *fakeProc, in <-chan map[string]any) {
		emit(p, map[string]any{"event": "init", "init": map[string]any{"model": "gemini-4-hydrogen"}})
		<-in
		emit(p, map[string]any{
			"event": "result",
			"result": map[string]any{
				"status":            "SUCCESS",
				"structured_output": map[string]any{"tool": "done", "args": map[string]any{}},
				"usage": map[string]any{
					"input_tokens":      90000,
					"output_tokens":     7539,
					"cache_read_tokens": 112236,
				},
			},
		})
	}}
	outUnder := agyrpc.RunWorker(omprpc.Spec{
		Argv: []string{"agy", "--model", "gemini-4-hydrogen"}, Dir: dir, Prompt: "Review", MaxTurns: 10, MaxCost: &budget,
		Timeout: 5 * time.Second, Transcript: filepath.Join(dir, "hydrogen-under.jsonl"), MaxRejections: 3,
		Starter: stUnder, Clock: fakeomp.NewClock(),
		OnCall: func(string, map[string]any) (bool, string, bool) { return true, "ok", true },
	})
	if outUnder.Status != omprpc.StatusAccepted {
		t.Fatalf("hydrogen under real USD budget = %+v, want StatusAccepted", outUnder)
	}

	// Over real $0.25 budget (180k input * $1.50/1M = $0.27 > $0.25).
	stOver := &fakeStarter{t: t, script: func(t *testing.T, p *fakeProc, in <-chan map[string]any) {
		emit(p, map[string]any{"event": "init", "init": map[string]any{"model": "gemini-4-hydrogen"}})
		<-in
		emit(p, map[string]any{
			"event": "result",
			"result": map[string]any{
				"status":            "SUCCESS",
				"structured_output": map[string]any{"tool": "done", "args": map[string]any{}},
				"usage":             map[string]any{"input_tokens": 180000, "output_tokens": 1000},
			},
		})
	}}
	outOver := agyrpc.RunWorker(omprpc.Spec{
		Argv: []string{"agy", "--model", "gemini-4-hydrogen"}, Dir: dir, Prompt: "Review", MaxTurns: 10, MaxCost: &budget,
		Timeout: 5 * time.Second, Transcript: filepath.Join(dir, "hydrogen-over.jsonl"), MaxRejections: 3,
		Starter: stOver, Clock: fakeomp.NewClock(),
		OnCall: func(string, map[string]any) (bool, string, bool) { return true, "ok", true },
	})
	if outOver.Status != omprpc.StatusCostCap || !strings.Contains(outOver.Detail, "estimated $") {
		t.Fatalf("hydrogen over real USD budget = %+v, want StatusCostCap with estimated USD detail", outOver)
	}
}

type sequenceStarter struct {
	t       *testing.T
	scripts []func(t *testing.T, p *fakeProc, lines <-chan map[string]any)
	argvs   [][]string
}

func (s *sequenceStarter) Start(argv []string, dir string, env []string) (omprpc.Proc, error) {
	idx := len(s.argvs)
	s.argvs = append(s.argvs, slices.Clone(argv))
	fs := &fakeStarter{t: s.t, script: s.scripts[idx]}
	return fs.Start(argv, dir, env)
}

func TestRetriesWithoutEffortWhenModelRejectsEffort(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()

	st := &sequenceStarter{
		t: t,
		scripts: []func(t *testing.T, p *fakeProc, lines <-chan map[string]any){
			func(t *testing.T, p *fakeProc, in <-chan map[string]any) {
				<-in
				emit(p, map[string]any{
					"event": "result",
					"result": map[string]any{
						"status": "ERROR",
						"error":  `invalid model selection (--model "gemini-4-hydrogen" --effort "medium"): --effort is not supported for model "gemini-4-hydrogen"`,
					},
				})
			},
			func(t *testing.T, p *fakeProc, in <-chan map[string]any) {
				emit(p, map[string]any{"event": "init", "init": map[string]any{"model": "gemini-4-hydrogen"}})
				<-in
				emit(p, map[string]any{
					"event": "result",
					"result": map[string]any{
						"status":            "SUCCESS",
						"structured_output": map[string]any{"tool": "done", "args": map[string]any{"ok": true}},
					},
				})
			},
		},
	}

	var notes []string
	out := agyrpc.RunWorker(omprpc.Spec{
		Argv:       []string{"agy", "--model", "gemini-4-hydrogen", "--effort", "medium", "-p="},
		Dir:        dir,
		Prompt:     "Plan",
		MaxTurns:   5,
		Timeout:    5 * time.Second,
		Transcript: filepath.Join(dir, "retry-effort.jsonl"),
		Starter:    st,
		Clock:      fakeomp.NewClock(),
		Progress:   func(line string) { notes = append(notes, line) },
		OnCall:     func(string, map[string]any) (bool, string, bool) { return true, "ok", true },
	})
	if out.Status != omprpc.StatusAccepted {
		t.Fatalf("outcome = %+v, want StatusAccepted after retrying without --effort", out)
	}
	if len(st.argvs) != 2 {
		t.Fatalf("Start called %d times, want 2: %v", len(st.argvs), st.argvs)
	}
	if slices.Contains(st.argvs[1], "--effort") || slices.Contains(st.argvs[1], "medium") {
		t.Fatalf("retry argv still contains --effort: %v", st.argvs[1])
	}
	if !slices.Contains(st.argvs[1], "gemini-4-hydrogen") || !slices.Contains(st.argvs[1], "-p=") {
		t.Fatalf("retry argv lost unrelated flags: %v", st.argvs[1])
	}
	if !slices.ContainsFunc(notes, func(s string) bool { return strings.Contains(s, "retrying without --effort") }) {
		t.Fatalf("progress notes = %v, want retry note", notes)
	}
}

func TestRunWorkerRetriesTransientUnsupportedEffortStartupErrors(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()

	failEffort := func(t *testing.T, p *fakeProc, in <-chan map[string]any) {
		<-in
		emit(p, map[string]any{
			"event": "result",
			"result": map[string]any{
				"status": "ERROR",
				"error":  `invalid model selection (--model "gemini-4-hydrogen" --effort "medium"): --effort is not supported for model "gemini-4-hydrogen"`,
			},
		})
	}
	st := &sequenceStarter{
		t: t,
		scripts: []func(t *testing.T, p *fakeProc, lines <-chan map[string]any){
			failEffort,
			failEffort,
			func(t *testing.T, p *fakeProc, in <-chan map[string]any) {
				emit(p, map[string]any{"event": "init", "init": map[string]any{"model": "gemini-4-hydrogen"}})
				<-in
				emit(p, map[string]any{
					"event": "result",
					"result": map[string]any{
						"status":            "SUCCESS",
						"structured_output": map[string]any{"tool": "done", "args": map[string]any{"ok": true}},
					},
				})
			},
		},
	}

	out := agyrpc.RunWorker(omprpc.Spec{
		Argv:       []string{"agy", "--model", "gemini-4-hydrogen", "--effort", "medium", "-p="},
		Dir:        dir,
		Prompt:     "Plan",
		MaxTurns:   5,
		Timeout:    5 * time.Second,
		Transcript: filepath.Join(dir, "retry-transient-effort.jsonl"),
		Starter:    st,
		Clock:      fakeomp.NewClock(),
		OnCall:     func(string, map[string]any) (bool, string, bool) { return true, "ok", true },
	})
	if out.Status != omprpc.StatusAccepted {
		t.Fatalf("outcome = %+v, want StatusAccepted after transient startup retry", out)
	}
	if len(st.argvs) != 3 {
		t.Fatalf("Start called %d times, want 3: %v", len(st.argvs), st.argvs)
	}
}
