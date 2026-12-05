package agyrpc

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
)

const (
	defaultAgyNudge = "Finish by calling the `finish` tool with {\"tool\": ..., \"args\": {...}}."
	deniedNudge     = "That command was not run: this session does not allow it, so it ended your turn with no output. " +
		"Read the code with your file tools instead (and run only the commands your instructions name), " +
		"then finish by calling the `finish` tool with {\"tool\": ..., \"args\": {...}}."
	maxDenied            = 3
	fallbackTokensPerUSD = 500_000
	// maxModelErrors is how many model requests in a row agy may see fail before the session stops waiting for it.
	// agy retries a refused request (quota, overload, a model the key cannot use) for minutes and prints nothing
	// but one error_message step per attempt, so without this a session sits until its whole timeout.
	maxModelErrors = 5
)

type agySession struct {
	spec          omprpc.Spec
	wp            *omprpc.WorkerProcess
	model         string
	nudge         string
	nudged        bool
	denied        int
	stepTurns     int
	turns         int
	rejections    int
	lastRejection string
	calls         []omprpc.Call
	tools         []string
	toolCalls     []omprpc.ToolCall
	toolIndex     map[int]int
	stepUsage     omprpc.ModelUsage
	resultUsage   omprpc.ModelUsage
	sawUsage      bool
	label         string
	logPath       string
	modelErrors   int
	startup       <-chan time.Time
}

func flagFromArgv(argv []string, name string) string {
	for i := range argv {
		if argv[i] == name && i+1 < len(argv) && argv[i+1] != "" {
			return argv[i+1]
		}
		if v, ok := strings.CutPrefix(argv[i], name+"="); ok && v != "" {
			return v
		}
	}
	return ""
}

func modelFromArgv(argv []string) string {
	if m := flagFromArgv(argv, "--model"); m != "" {
		return m
	}
	return "unknown"
}

const AttachedImagesDirEnv = "T12_ATTACHED_IMAGES_DIR"

func imageExt(mimeType, name string) string {
	switch strings.ToLower(strings.TrimSpace(mimeType)) {
	case "image/png":
		return ".png"
	case "image/jpeg", "image/jpg":
		return ".jpg"
	case "image/webp":
		return ".webp"
	case "image/gif":
		return ".gif"
	}
	if ext := strings.ToLower(filepath.Ext(name)); ext == ".png" || ext == ".jpg" || ext == ".jpeg" || ext == ".webp" || ext == ".gif" {
		return ext
	}
	return ".img"
}

func safeImageFilename(index int, img omprpc.Image) string {
	ext := imageExt(img.MIMEType, img.Name)
	base := strings.TrimSuffix(filepath.Base(strings.TrimSpace(img.Name)), filepath.Ext(strings.TrimSpace(img.Name)))
	var b strings.Builder
	for _, r := range base {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else if b.Len() > 0 {
			b.WriteByte('-')
		}
		if b.Len() >= 40 {
			break
		}
	}
	clean := strings.Trim(b.String(), "-_")
	if clean == "" {
		clean = "image"
	}
	return fmt.Sprintf("%02d-%s%s", index+1, clean, ext)
}

func stageImages(images []omprpc.Image) (dir string, note string, cleanup func(), err error) {
	for _, img := range images {
		if len(img.Data) == 0 || strings.TrimSpace(img.MIMEType) == "" {
			return "", "", func() {}, fmt.Errorf("invalid image attachment: missing data or MIME type")
		}
	}
	dir, err = os.MkdirTemp("", "t12-agy-images-")
	if err != nil {
		return "", "", func() {}, fmt.Errorf("stage images for agy: %w", err)
	}
	cleanup = func() { _ = os.RemoveAll(dir) }
	var b strings.Builder
	b.WriteString("\n\n[Attached images are saved as read-only local files for you to inspect with `read_file`:\n")
	for i, img := range images {
		fname := safeImageFilename(i, img)
		path := filepath.Join(dir, fname)
		if err := os.WriteFile(path, img.Data, 0o400); err != nil {
			cleanup()
			return "", "", func() {}, fmt.Errorf("stage image %q for agy: %w", img.Name, err)
		}
		label := strings.TrimSpace(img.Name)
		if label == "" {
			label = fname
		}
		fmt.Fprintf(&b, "- %s (%s, %s)\n", path, label, strings.TrimSpace(img.MIMEType))
	}
	b.WriteString("Call `read_file` on each attached image file before answering.]")
	return dir, b.String(), cleanup, nil
}

func withEnvVar(base []string, key, val string) []string {
	src := base
	if len(src) == 0 {
		src = os.Environ()
	}
	prefix := key + "="
	out := make([]string, 0, len(src)+1)
	for _, kv := range src {
		if !strings.HasPrefix(kv, prefix) {
			out = append(out, kv)
		}
	}
	return append(out, prefix+val)
}

func stripFlag(argv []string, name string) ([]string, bool) {
	out := make([]string, 0, len(argv))
	removed := false
	for i := 0; i < len(argv); i++ {
		if argv[i] == name {
			removed = true
			if i+1 < len(argv) {
				i++
			}
			continue
		}
		if strings.HasPrefix(argv[i], name+"=") {
			removed = true
			continue
		}
		out = append(out, argv[i])
	}
	return out, removed
}

func unsupportedEffortError(detail string) bool {
	return strings.Contains(strings.ToLower(detail), "--effort is not supported")
}

func runWorkerOnce(spec omprpc.Spec) omprpc.Outcome {
	wp, err := omprpc.StartWorkerProcess(spec, "agy")
	if err != nil {
		return omprpc.Outcome{Status: omprpc.StatusError, Detail: err.Error(), Calls: []omprpc.Call{}, ToolCalls: []omprpc.ToolCall{}}
	}
	defer wp.Close()
	wp.Note("Starting %s...", wp.Label)

	s := &agySession{
		spec: spec, wp: wp, model: modelFromArgv(spec.Argv), nudge: spec.Nudge, calls: []omprpc.Call{},
		toolCalls: []omprpc.ToolCall{}, toolIndex: map[int]int{},
		label: wp.Label, logPath: flagFromArgv(spec.Argv, "--log-file"), startup: wp.Startup,
	}
	return s.run()
}

func RunWorker(spec omprpc.Spec) omprpc.Outcome {
	if len(spec.Images) > 0 {
		imgDir, note, cleanupImages, err := stageImages(spec.Images)
		if err != nil {
			return omprpc.Outcome{
				Status:    omprpc.StatusError,
				Detail:    err.Error(),
				Calls:     []omprpc.Call{},
				ToolCalls: []omprpc.ToolCall{},
			}
		}
		defer cleanupImages()
		spec.Argv = append(slices.Clone(spec.Argv), "--add-dir", imgDir)
		spec.Env = withEnvVar(spec.Env, AttachedImagesDirEnv, imgDir)
		spec.Prompt += note
	}
	if spec.Nudge == "" {
		spec.Nudge = defaultAgyNudge
	}
	out := runWorkerOnce(spec)
	if out.Status == omprpc.StatusError && len(out.ToolCalls) == 0 && len(out.Calls) == 0 && unsupportedEffortError(out.Detail) {
		if retryArgv, ok := stripFlag(spec.Argv, "--effort"); ok {
			if spec.Progress != nil {
				spec.Progress(fmt.Sprintf("agy rejected --effort for %s; retrying without --effort", modelFromArgv(spec.Argv)))
			}
			retry := spec
			retry.Argv = retryArgv
			out = runWorkerOnce(retry)
			for _, wait := range []time.Duration{3 * time.Second, 6 * time.Second} {
				if out.Status != omprpc.StatusError || len(out.ToolCalls) != 0 || len(out.Calls) != 0 || !unsupportedEffortError(out.Detail) {
					break
				}
				if spec.Progress != nil {
					spec.Progress(fmt.Sprintf("agy startup config failed for %s; retrying after %s", modelFromArgv(spec.Argv), wait))
				}
				if spec.Clock == nil {
					time.Sleep(wait)
				}
				out = runWorkerOnce(retry)
			}
			return out
		}
	}
	return out
}

func asInt(v any) int {
	n, _ := asIntOK(v)
	return n
}

func asIntOK(v any) (int, bool) {
	switch n := v.(type) {
	case json.Number:
		i, err := n.Int64()
		return int(i), err == nil
	case float64:
		return int(n), true
	case int:
		return n, true
	case int64:
		return int(n), true
	case string:
		i, err := strconv.Atoi(n)
		return i, err == nil
	default:
		return 0, false
	}
}

func asFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	case float64:
		return n, true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case string:
		f, err := strconv.ParseFloat(n, 64)
		return f, err == nil
	default:
		return 0, false
	}
}

func (s *agySession) sendUser(message string) {
	s.wp.Send(map[string]any{"event": "user", "message": map[string]any{"content": message}})
}

func (s *agySession) usageSlice() []omprpc.ModelUsage {
	if !s.sawUsage {
		return nil
	}
	u := omprpc.ModelUsage{
		Model:     s.model,
		Input:     max(s.stepUsage.Input, s.resultUsage.Input),
		Output:    max(s.stepUsage.Output, s.resultUsage.Output),
		CacheRead: max(s.stepUsage.CacheRead, s.resultUsage.CacheRead),
		Reasoning: max(s.stepUsage.Reasoning, s.resultUsage.Reasoning),
	}
	return []omprpc.ModelUsage{u}
}

func (s *agySession) outcome(status, detail string) omprpc.Outcome {
	turns := max(s.turns, s.stepTurns)
	return omprpc.Outcome{
		Status: status, Detail: detail, Turns: turns,
		Calls: s.calls, Tools: s.tools, Usage: s.usageSlice(), ToolCalls: s.toolCalls,
	}
}

func (s *agySession) recordToolStep(su map[string]any) {
	toolInfo, _ := su["tool_info"].(map[string]any)
	name, _ := su["tool_name"].(string)
	if name == "" && toolInfo != nil {
		name, _ = toolInfo["name"].(string)
	}
	if name == "" {
		return
	}
	state, _ := su["state"].(string)
	stepIdx, hasIdx := asIntOK(su["step_index"])
	if state == "ACTIVE" {
		if hasIdx {
			if _, exists := s.toolIndex[stepIdx]; exists {
				return
			}
		}
		idx := len(s.toolCalls)
		s.toolCalls = append(s.toolCalls, omprpc.ToolCall{Name: name, Started: s.wp.Clock.Now()})
		s.wp.Note("agy: running %s", name)
		if hasIdx {
			s.toolIndex[stepIdx] = idx
		}
		return
	}
	if state == "" || state == "PENDING" {
		return
	}
	idx := -1
	if hasIdx {
		if existing, ok := s.toolIndex[stepIdx]; ok {
			idx = existing
		}
	}
	if idx < 0 {
		idx = len(s.toolCalls)
		s.toolCalls = append(s.toolCalls, omprpc.ToolCall{Name: name, Started: s.wp.Clock.Now()})
	}
	if durSec, ok := asFloat(su["duration_seconds"]); ok && durSec >= 0 {
		s.toolCalls[idx].Duration = time.Duration(durSec * float64(time.Second))
	} else if !s.toolCalls[idx].Started.IsZero() {
		s.toolCalls[idx].Duration = max(0, s.wp.Clock.Now().Sub(s.toolCalls[idx].Started))
	}
	s.toolCalls[idx].Failed = state == "ERROR" || state == "FAILED" || state == "CANCELLED" || (toolInfo != nil && toolInfo["error"] != nil)
	if hasIdx {
		delete(s.toolIndex, stepIdx)
	}
}

func (s *agySession) addStepUsage(u map[string]any) {
	if len(u) == 0 {
		return
	}
	in, out, think, cache := asInt(u["input_tokens"]), asInt(u["output_tokens"]), asInt(u["thinking_tokens"]), asInt(u["cache_read_tokens"])
	if in == 0 && out == 0 && think == 0 && cache == 0 {
		return
	}
	s.sawUsage = true
	s.stepUsage.Input += in
	s.stepUsage.Output += out
	s.stepUsage.Reasoning += think
	s.stepUsage.CacheRead += cache
}

func (s *agySession) setResultUsage(u map[string]any) {
	if len(u) == 0 {
		return
	}
	in, out, think, cache := asInt(u["input_tokens"]), asInt(u["output_tokens"]), asInt(u["thinking_tokens"]), asInt(u["cache_read_tokens"])
	if in == 0 && out == 0 && think == 0 && cache == 0 {
		return
	}
	s.sawUsage = true
	s.resultUsage = omprpc.ModelUsage{
		Input: in, Output: out, Reasoning: think, CacheRead: cache,
	}
}

func (s *agySession) totalTokens() int {
	var total int
	for _, u := range s.usageSlice() {
		total += u.Input + u.Output + u.CacheRead + u.CacheWrite
	}
	return total
}

func (s *agySession) costTokens() int {
	var total int
	for _, u := range s.usageSlice() {
		total += u.Input + u.Output + u.CacheWrite + u.CacheRead/4
	}
	return total
}

func (s *agySession) estimatedCostUSD() (float64, bool) {
	var sum float64
	for _, u := range s.usageSlice() {
		sum += omprpc.EstimateCostUSD(u)
	}
	return sum, sum > 0
}

func (s *agySession) tokenCapHit() (string, bool) {
	total := s.totalTokens()
	if s.spec.MaxTokens > 0 {
		if total > s.spec.MaxTokens {
			return fmt.Sprintf("used %d tokens, over the cap of %d", total, s.spec.MaxTokens), true
		}
		return "", false
	}
	if s.spec.MaxCost != nil {
		budget := *s.spec.MaxCost
		if est, ok := s.estimatedCostUSD(); ok {
			if est > budget {
				return fmt.Sprintf("estimated $%.4f (%d tokens), over the $%s budget",
					est, total, strconv.FormatFloat(budget, 'f', -1, 64)), true
			}
			return "", false
		}
		limit := max(1, int(budget*fallbackTokensPerUSD))
		if budget <= 0 {
			limit = 0
		}
		if spent := s.costTokens(); spent > limit {
			return fmt.Sprintf("used %d tokens (%d counting cache reads at a quarter), over the derived token cap of %d ($%s budget)",
				total, spent, limit, strconv.FormatFloat(budget, 'f', -1, 64)), true
		}
	}
	return "", false
}

func (s *agySession) modelRequestFailed() (omprpc.Outcome, bool) {
	s.modelErrors++
	logged := LastModelError(s.logPath)
	note := fmt.Sprintf("agy: a model request failed (%d in a row), agy retries it", s.modelErrors)
	if logged != "" {
		note += ": " + logged
	}
	s.wp.Note("%s", note)
	if s.modelErrors < maxModelErrors {
		return omprpc.Outcome{}, false
	}
	s.wp.StopAndWait(omprpc.KillGrace)
	detail := fmt.Sprintf("%s could not get an answer from the model: %d requests in a row failed", s.label, s.modelErrors)
	if logged != "" {
		detail += " (" + logged + ")"
	}
	detail += fmt.Sprintf("; check that the credential behind %s has quota and may use the model %s", s.label, s.model)
	if omprpc.RateLimited.MatchString(logged) {
		return s.outcome(omprpc.StatusRateLimited, detail), true
	}
	return s.outcome(omprpc.StatusError, detail), true
}

func firstLine(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	if len(line) > 200 {
		line = line[:200] + "..."
	}
	return line
}

// deniedAction reports a refused shell command, which ends agy's turn with no output. agy names it "command", or
// "unsandboxed" when the command asked to leave agy's terminal sandbox (as caged commands do).
func deniedAction(result map[string]any) bool {
	denied, _ := result["denied_actions"].([]any)
	for _, d := range denied {
		if a, _ := d.(map[string]any); a["action"] == "command" || a["action"] == "unsandboxed" {
			return true
		}
	}
	return false
}

func extractToolCall(result map[string]any) (string, map[string]any, bool) {
	if so, ok := result["structured_output"].(map[string]any); ok {
		if tool, args, ok := splitCallObj(so); ok {
			return tool, args, true
		}
	}
	if resp, ok := result["response"].(string); ok && strings.TrimSpace(resp) != "" {
		if v, ok := omprpc.DecodeJSON(strings.TrimSpace(resp)); ok {
			if m, ok := v.(map[string]any); ok {
				if tool, args, ok := splitCallObj(m); ok {
					return tool, args, true
				}
			}
		}
	}
	return "", nil, false
}

func splitCallObj(m map[string]any) (string, map[string]any, bool) {
	tool, ok := m["tool"].(string)
	if !ok || strings.TrimSpace(tool) == "" {
		return "", nil, false
	}
	args, ok := m["args"].(map[string]any)
	if !ok {
		args = map[string]any{}
	}
	return tool, args, true
}

func (s *agySession) run() omprpc.Outcome {
	s.sendUser(s.spec.Prompt)
	for {
		var line string
		select {
		case l, ok := <-s.wp.Lines:
			if !ok {
				code := s.wp.WaitExit(omprpc.KillGrace)
				tail := s.wp.WaitStderr(omprpc.KillGrace)
				if omprpc.RateLimited.MatchString(tail) {
					return s.outcome(omprpc.StatusRateLimited, tail)
				}
				if s.lastRejection != "" {
					return s.outcome(omprpc.StatusRejected, s.lastRejection)
				}
				if tail != "" {
					return s.outcome(omprpc.StatusError, fmt.Sprintf("agy exited %d: %s", code, tail))
				}
				return s.outcome(omprpc.StatusError, fmt.Sprintf("agy exited %d before finishing", code))
			}
			line = l
			s.startup = nil
		case <-s.startup:
			return s.outcome(omprpc.StatusError, s.wp.StopSilent())
		case <-s.wp.Timeout:
			_, tail := s.wp.StopAndWait(omprpc.KillGrace)
			if omprpc.RateLimited.MatchString(tail) {
				return s.outcome(omprpc.StatusRateLimited, tail)
			}
			detail := fmt.Sprintf("worker session exceeded %s", s.spec.Timeout)
			if logged := LastModelError(s.logPath); logged != "" {
				detail += ": " + s.label + " was still retrying a failed model request (" + logged + ")"
				if omprpc.RateLimited.MatchString(logged) {
					return s.outcome(omprpc.StatusRateLimited, detail)
				}
			}
			return s.outcome(omprpc.StatusTimeout, detail)
		}

		v, ok := s.wp.RecordOut(line)
		if !ok {
			continue
		}
		f, ok := v.(map[string]any)
		if !ok {
			continue
		}

		switch f["event"] {
		case "init":
			if initObj, ok := f["init"].(map[string]any); ok {
				if m, ok := initObj["model"].(string); ok && m != "" {
					s.model = m
				}
				s.wp.Note("%s is ready (model %s)", s.label, s.model)
				if rawTools, ok := initObj["tools"].([]any); ok {
					s.tools = make([]string, 0, len(rawTools))
					for _, item := range rawTools {
						if name, ok := item.(string); ok {
							s.tools = append(s.tools, name)
						}
					}
				}
			}

		case "step_update":
			su, _ := f["step_update"].(map[string]any)
			switch su["step_type"] {
			case "error_message":
				if out, stop := s.modelRequestFailed(); stop {
					return out
				}
				continue
			case "user_input":
			default:
				s.modelErrors = 0
			}
			switch su["step_type"] {
			case "tool":
				s.recordToolStep(su)
			case "agent_response":
				if su["state"] == "DONE" {
					s.stepTurns++
					s.wp.Note("agy: the model answered (turn %d)", s.stepTurns)
					if u, ok := su["usage"].(map[string]any); ok {
						s.addStepUsage(u)
						if detail, capped := s.tokenCapHit(); capped {
							s.wp.StopAndWait(omprpc.KillGrace)
							return s.outcome(omprpc.StatusCostCap, detail)
						}
					}
					if s.spec.MaxTurns > 0 && s.stepTurns > s.spec.MaxTurns {
						s.wp.StopAndWait(omprpc.KillGrace)
						return s.outcome(omprpc.StatusTurnCap, fmt.Sprintf("reached %d turns", s.stepTurns))
					}
				}
			}

		case "result":
			res, _ := f["result"].(map[string]any)
			if n := asInt(res["num_turns"]); n > s.turns {
				s.turns = n
			} else if s.turns == 0 {
				s.turns = max(1, s.stepTurns)
			}
			if u, ok := res["usage"].(map[string]any); ok {
				s.setResultUsage(u)
				if detail, capped := s.tokenCapHit(); capped {
					s.wp.StopAndWait(omprpc.KillGrace)
					return s.outcome(omprpc.StatusCostCap, detail)
				}
			}

			status, _ := res["status"].(string)
			errMsg, _ := res["error"].(string)
			if status == "ERROR" {
				s.wp.Note("agy: stopped with an error: %s", firstLine(errMsg))
				_, tail := s.wp.StopAndWait(omprpc.KillGrace)
				combined := strings.TrimSpace(errMsg)
				if combined == "" {
					combined = tail
				}
				if omprpc.RateLimited.MatchString(combined) {
					return s.outcome(omprpc.StatusRateLimited, combined)
				}
				return s.outcome(omprpc.StatusError, combined)
			}

			tool, args, hasCall := extractToolCall(res)
			if !hasCall {
				if deniedAction(res) && s.denied < maxDenied {
					s.denied++
					s.sendUser(deniedNudge)
					continue
				}
				if !s.nudged {
					s.nudged = true
					s.sendUser(s.nudge)
					continue
				}
				s.wp.StopAndWait(omprpc.KillGrace)
				if s.denied > 0 {
					return s.outcome(omprpc.StatusNoCall, fmt.Sprintf("worker finished without a valid {tool, args} output after agy refused %d of its shell commands", s.denied))
				}
				return s.outcome(omprpc.StatusNoCall, "worker finished without a valid {tool, args} output")
			}

			accepted, msg, final := s.spec.OnCall(tool, args)
			s.calls = append(s.calls, omprpc.Call{Tool: tool, Args: args, OK: accepted, Message: msg})
			if accepted {
				s.wp.Note("agy: finished, answer accepted")
				s.wp.StopAndWait(omprpc.KillGrace)
				return s.outcome(omprpc.StatusAccepted, msg)
			}

			s.wp.Note("agy: answer refused: %s", firstLine(msg))
			s.lastRejection = msg
			s.rejections++
			if final || s.rejections > s.spec.MaxRejections {
				s.wp.StopAndWait(omprpc.KillGrace)
				return s.outcome(omprpc.StatusRejected, msg)
			}
			if s.spec.MaxTurns > 0 && max(s.turns, s.stepTurns) > s.spec.MaxTurns {
				s.wp.StopAndWait(omprpc.KillGrace)
				return s.outcome(omprpc.StatusTurnCap, msg)
			}
			s.sendUser("Your tool call was rejected by the factory:\n" + msg + "\nFix only that problem and finish again with a valid `finish` call.")
		}
	}
}
