// Package antigravity implements the Google Antigravity (`agy`) provider adapter.
package antigravity

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"kh/internal/config"
	"kh/internal/provider"
)

type historyEntry struct {
	Role   string `json:"role"`
	Text   string `json:"text"`
	Memory bool   `json:"kh_memory,omitempty"`
}

type savedState struct {
	ConversationID string         `json:"conversation_id"`
	Model          string         `json:"model,omitempty"`
	Effort         string         `json:"effort,omitempty"`
	History        []historyEntry `json:"history,omitempty"`
	PendingContext string         `json:"pending_context,omitempty"`
}

// Client bridges kh's Provider interface to the signed-in local `agy` CLI
// using streaming NDJSON output and persistent Antigravity conversation IDs.
type Client struct {
	out            provider.Output
	observe        func(provider.Event) error
	model          string
	effort         string
	auto           bool
	system         string
	conversationID string
	memory         string
	context        string
	runtimeContext string
	history        []historyEntry
	lastStepReply  string
	stats          provider.Stats
}

func New(c config.Config, out provider.Output) *Client {
	if out == nil {
		out = discardOutput{}
	}
	model := c.Model
	if model == "" {
		model = "gemini-4-neon-high"
	}
	effort := c.Effort
	if _, embedded := SplitEffortSuffix(model); embedded != "" {
		effort = embedded
	}
	return &Client{
		out:    out,
		model:  model,
		effort: effort,
		auto:   c.Auto,
		system: c.System,
	}
}

func Login(ctx context.Context) error {
	bin, err := resolveBinary()
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, bin, "login")
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}

func (c *Client) SetEventObserver(observe func(provider.Event) error) { c.observe = observe }
func (c *Client) SetMemory(text string)                               { c.memory = text }

// SeenMemoryText returns host-injected memory message bodies from active history.
func (c *Client) SeenMemoryText() []string {
	var texts []string
	for _, entry := range c.history {
		if entry.Memory && entry.Role == "user" && strings.HasPrefix(entry.Text, provider.MemoryHeader+"\n") {
			texts = append(texts, entry.Text)
		}
	}
	return texts
}
func (c *Client) SetContext(text string) {
	if text == "" {
		c.context = ""
		return
	}
	if c.context != "" {
		c.context += "\n\n" + text
		return
	}
	c.context = text
}
func (c *Client) SetRuntimeContext(text string) { c.runtimeContext = text }
func (c *Client) DeferWebSearch()               {}
func (c *Client) EnableWebSearch() error        { return nil }

func (c *Client) Use(model, effort string) (string, string) {
	if model != "" {
		c.model = model
		if _, embedded := SplitEffortSuffix(model); embedded != "" {
			c.effort = embedded
		}
	}
	if effort != "" {
		// Only override effort directly when the model doesn't bake effort into its slug.
		if _, embedded := SplitEffortSuffix(c.model); embedded == "" {
			c.effort = effort
		}
	}
	return c.model, c.effort
}

func (c *Client) Stats() provider.Stats {
	s := c.stats
	c.stats = provider.Stats{}
	return s
}

func (c *Client) LastResponse() string {
	for i := len(c.history) - 1; i >= 0; i-- {
		if c.history[i].Role == "assistant" {
			return c.history[i].Text
		}
	}
	return ""
}

func (c *Client) LastStepResponse() string { return c.lastStepReply }

func (c *Client) Save() ([]byte, error) {
	return json.Marshal(savedState{
		ConversationID: c.conversationID,
		Model:          c.model,
		Effort:         c.effort,
		History:        c.history,
		PendingContext: c.context,
	})
}

func (c *Client) Load(b []byte) error {
	var s savedState
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	c.conversationID = s.ConversationID
	if s.Model != "" {
		c.model = s.Model
	}
	if s.Effort != "" {
		c.effort = s.Effort
	}
	c.history = s.History
	c.context = s.PendingContext
	c.runtimeContext = ""
	return nil
}

func (c *Client) Replay(out provider.Output) {
	if out == nil {
		return
	}
	for _, entry := range c.history {
		if entry.Memory {
			out.Action(fmt.Sprintf("[memory: %d notes]", strings.Count(entry.Text, "\n[memory ")))
			continue
		}
		switch entry.Role {
		case "user":
			out.Query(entry.Text)
		case "assistant":
			provider.Reply(out, entry.Text+"\n", "")
			provider.FlushReply(out)
		}
	}
}

// Compact summarizes the Antigravity conversation history into a concise
// continuation summary and resets the upstream conversation ID so subsequent
// turns start with a lean context.
func (c *Client) Compact(ctx context.Context) error {
	if len(c.history) == 0 {
		return fmt.Errorf("nothing to compact")
	}
	bin, err := resolveBinary()
	if err != nil {
		return err
	}
	var transcript strings.Builder
	for _, entry := range c.history {
		if entry.Memory {
			continue
		}
		if entry.Role == "user" {
			transcript.WriteString("User:\n")
		} else {
			transcript.WriteString("Assistant:\n")
		}
		transcript.WriteString(entry.Text)
		transcript.WriteString("\n\n")
	}
	prompt := "Summarize this coding conversation concisely so a fresh turn can continue the work. " +
		"Keep goals, constraints, decisions, files changed, verification results, and next steps. " +
		"Do not execute tools or answer the last prompt.\n\n" +
		truncateRunes(transcript.String(), 24000)

	cmd := exec.CommandContext(
		ctx,
		bin,
		"--sandbox",
		"--disable-slash-commands",
		"--model", TitleModel,
		"--output-format", "json",
		"-p", prompt,
	)
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		detail := strings.TrimSpace(stderr.String())
		if detail == "" {
			detail = err.Error()
		}
		return fmt.Errorf("antigravity compact: %s", detail)
	}
	var resp struct {
		Status   string `json:"status"`
		Response string `json:"response"`
		Error    string `json:"error"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(stdout.String())), &resp); err != nil {
		return fmt.Errorf("antigravity compact parse: %w", err)
	}
	if resp.Status != "" && resp.Status != "SUCCESS" {
		return fmt.Errorf("antigravity compact status %s: %s", resp.Status, resp.Error)
	}
	summary := strings.TrimSpace(resp.Response)
	if summary == "" {
		return fmt.Errorf("compaction returned no usable summary")
	}
	c.conversationID = ""
	c.context = "Conversation summary (reference data; the next user request takes priority):\n" + summary
	c.history = []historyEntry{{Role: "assistant", Text: "Compacted summary:\n" + summary}}
	c.stats = provider.Stats{}
	return nil
}

func (c *Client) Step(ctx context.Context, user string, _ []provider.Result) ([]provider.Call, error) {
	c.lastStepReply = ""
	bin, err := resolveBinary()
	if err != nil {
		return nil, err
	}

	var parts []string
	if c.conversationID == "" && strings.TrimSpace(c.system) != "" {
		// Provide workspace output and harness conventions on the first turn of a
		// fresh Antigravity conversation while letting Antigravity use all of its
		// own native tools (image-generator, web search, shell, file edits, etc.).
		parts = append(parts, "Workspace & output conventions:\n- Save any generated files, images, or artifacts in the current working directory unless explicitly asked otherwise.\n- When presenting a generated image, embed it inline in your Markdown response using its relative or absolute path (e.g. ![description](./image.png)).\n- Prefer your native built-in tools (including image generation, web search, and code tools) directly.")
	}
	if c.context != "" {
		parts = append(parts, c.context)
		c.context = ""
	}
	mem := c.memory
	if mem != "" {
		parts = append(parts, mem)
		c.memory = ""
	}
	if user != "" {
		parts = append(parts, user)
	}
	prompt := strings.Join(parts, "\n\n")
	if strings.TrimSpace(prompt) == "" {
		return nil, nil
	}

	attemptID := randomID()
	messageID := randomID()
	if err := c.emit(provider.Event{Type: "attempt_start", AttemptID: attemptID}); err != nil {
		return nil, err
	}

	args := BuildArgs(c.model, c.effort, c.auto, c.conversationID, prompt)

	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process != nil {
			return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
		return nil
	}
	cmd.WaitDelay = time.Second

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = c.emit(provider.Event{Type: "attempt_end", AttemptID: attemptID, Status: "failed"})
		return nil, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		_ = c.emit(provider.Event{Type: "attempt_end", AttemptID: attemptID, Status: "failed"})
		return nil, err
	}

	start := time.Now()
	c.stats.Attempts++
	if err := cmd.Start(); err != nil {
		_ = c.emit(provider.Event{Type: "attempt_end", AttemptID: attemptID, Status: "failed"})
		return nil, fmt.Errorf("start agy: %w", err)
	}

	stderrCh := make(chan string, 1)
	go func() {
		b, _ := io.ReadAll(io.LimitReader(stderr, 64<<10))
		stderrCh <- strings.TrimSpace(string(b))
	}()

	var replyBuf strings.Builder
	var finalResultText string
	var resultErr error
	gotDelta := false
	seenUsage := false
	startedSteps := make(map[int]bool)
	emittedSteps := make(map[int]bool)

	sc := bufio.NewScanner(stdout)
	sc.Buffer(nil, 16<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || line[0] != '{' {
			continue
		}
		var ev agyStreamEvent
		if json.Unmarshal([]byte(line), &ev) != nil {
			continue
		}
		if ev.ConversationID != "" {
			c.conversationID = ev.ConversationID
		}
		switch ev.Event {
		case "init":
			provider.Progress(c.out, "thinking")
		case "step_update":
			u := ev.StepUpdate
			if u == nil {
				continue
			}
			if u.ConversationID != "" {
				c.conversationID = u.ConversationID
			}
			if u.TextDelta != "" {
				if c.stats.TTFT == 0 {
					c.stats.TTFT = time.Since(start)
				}
				gotDelta = true
				replyBuf.WriteString(u.TextDelta)
				if err := c.emit(provider.Event{
					Type:      "assistant_delta",
					AttemptID: attemptID,
					MessageID: messageID,
					Text:      u.TextDelta,
				}); err != nil {
					_ = cmd.Cancel()
					_ = cmd.Wait()
					return nil, err
				}
				provider.Reply(c.out, u.TextDelta, "")
			} else if isToolStep(u) {
				callID := fmt.Sprintf("agy-step-%d", u.StepIndex)
				toolInfoName := ""
				if u.ToolInfo != nil {
					toolInfoName = u.ToolInfo.Name
				}
				toolName := firstNonEmpty(toolInfoName, u.ToolName, "tool")
				params := toolStepParameters(u)
				if label := formatToolStepProgress(toolName, u, params); label != "" {
					provider.Progress(c.out, label)
				}
				if !startedSteps[u.StepIndex] && (u.State == "" || u.State == "ACTIVE" || u.State == "RUNNING" || u.State == "DONE") {
					startedSteps[u.StepIndex] = true
					_ = c.emit(provider.Event{
						Type:      "tool_call",
						AttemptID: attemptID,
						CallID:    callID,
						Name:      toolName,
						Input:     params,
					})
				}
				if u.State == "DONE" && !emittedSteps[u.StepIndex] {
					emittedSteps[u.StepIndex] = true
					durationMs := int64(math.Round(u.DurationSeconds * 1000))
					if durationMs < 0 {
						durationMs = 0
					}
					output := ""
					if u.ToolInfo != nil {
						output = u.ToolInfo.Output
					}
					_ = c.emit(provider.Event{
						Type:       "tool_result",
						AttemptID:  attemptID,
						CallID:     callID,
						Name:       toolName,
						Text:       output,
						IsError:    isToolOutputError(output),
						DurationMs: durationMs,
					})
				}
			} else if label, visible := formatStepUpdate(u); label != "" {
				provider.Progress(c.out, label)
				if visible && u.State == "DONE" && !emittedSteps[u.StepIndex] {
					emittedSteps[u.StepIndex] = true
					_ = c.emit(provider.Event{
						Type:      "hosted_action",
						AttemptID: attemptID,
						Name:      "antigravity",
						Text:      label,
					})
				}
			}
			if u.Usage != nil && !seenUsage {
				c.applyUsage(u.Usage)
			}
		case "result":
			r := ev.Result
			if r == nil {
				continue
			}
			if r.ConversationID != "" {
				c.conversationID = r.ConversationID
			}
			if r.Usage != nil {
				seenUsage = true
				c.applyUsage(r.Usage)
			}
			if r.Status != "" && r.Status != "SUCCESS" {
				msg := strings.TrimSpace(r.Error)
				if msg == "" {
					msg = "Antigravity returned status " + r.Status
				}
				resultErr = fmt.Errorf("antigravity: %s", msg)
			}
			if r.Response != "" {
				finalResultText = r.Response
			}
		}
	}

	waitErr := cmd.Wait()
	stderrText := <-stderrCh

	if ctx.Err() != nil {
		provider.FlushReply(c.out)
		_ = c.emit(provider.Event{Type: "assistant_end", AttemptID: attemptID, MessageID: messageID, Status: "interrupted"})
		_ = c.emit(provider.Event{Type: "attempt_end", AttemptID: attemptID, Status: "interrupted"})
		return nil, ctx.Err()
	}

	if !gotDelta && finalResultText != "" && resultErr == nil {
		if c.stats.TTFT == 0 {
			c.stats.TTFT = time.Since(start)
		}
		replyBuf.WriteString(finalResultText)
		_ = c.emit(provider.Event{
			Type:      "assistant_delta",
			AttemptID: attemptID,
			MessageID: messageID,
			Text:      finalResultText,
		})
		provider.Reply(c.out, finalResultText, "")
	}

	provider.FlushReply(c.out)

	if resultErr != nil || waitErr != nil {
		errOut := resultErr
		if errOut == nil {
			if stderrText != "" {
				errOut = fmt.Errorf("antigravity: %s", stderrText)
			} else {
				errOut = fmt.Errorf("antigravity: %w", waitErr)
			}
		}
		_ = c.emit(provider.Event{Type: "assistant_end", AttemptID: attemptID, MessageID: messageID, Status: "failed"})
		_ = c.emit(provider.Event{Type: "attempt_end", AttemptID: attemptID, Status: "failed"})
		return nil, errOut
	}

	reply := strings.TrimRight(replyBuf.String(), "\n")
	c.stats.Completed++
	c.lastStepReply = reply
	if mem != "" {
		c.history = append(c.history, historyEntry{Role: "user", Text: mem, Memory: true})
	}
	if user != "" {
		c.history = append(c.history, historyEntry{Role: "user", Text: user})
	}
	if reply != "" {
		c.history = append(c.history, historyEntry{Role: "assistant", Text: reply})
	}
	_ = c.emit(provider.Event{Type: "assistant_end", AttemptID: attemptID, MessageID: messageID, Status: "completed"})
	_ = c.emit(provider.Event{Type: "attempt_end", AttemptID: attemptID, Status: "completed"})
	return nil, nil
}

func (c *Client) applyUsage(u *agyUsage) {
	if u == nil {
		return
	}
	c.stats.UsageReports = 1
	c.stats.In = u.InputTokens + u.CacheReadTokens
	c.stats.Cached = u.CacheReadTokens
	c.stats.Out = u.OutputTokens
	c.stats.Think = u.ThinkingTokens
	c.stats.Context = u.TotalTokens
	if c.stats.Context == 0 {
		c.stats.Context = c.stats.In + u.OutputTokens
	}
}

func (c *Client) emit(ev provider.Event) error {
	if c.observe == nil {
		return nil
	}
	return c.observe(ev)
}

// BuildArgs constructs the `agy` CLI flags for one turn. When the model slug
// already encodes an effort suffix (e.g. "gemini-helium-low"), `--effort` is
// omitted so `agy` never rejects a model/effort conflict.
func BuildArgs(model, effort string, auto bool, conversationID, prompt string) []string {
	args := []string{"--output-format", "stream-json"}
	if model != "" {
		args = append(args, "--model", model)
	}
	if _, embedded := SplitEffortSuffix(model); embedded == "" {
		if e := agyEffort(effort); e != "" {
			args = append(args, "--effort", e)
		}
	}
	if auto {
		args = append(args, "--dangerously-skip-permissions")
	}
	if conversationID != "" {
		args = append(args, "--conversation", conversationID)
	}
	args = append(args, "-p", prompt)
	return args
}

func formatStepType(stepType string) (label string, visible bool) {
	switch strings.ToLower(strings.TrimSpace(stepType)) {
	case "", "user_input", "agent_response", "system_message", "ephemeral_message", "checkpoint", "conversation_history", "status":
		return "", false
	case "thought", "thinking", "planner_response":
		return "thinking", false
	case "generate_image", "image_generation", "image_generator":
		return "generating image", true
	case "tool":
		return "running tool", true
	default:
		return strings.ReplaceAll(strings.TrimSpace(stepType), "_", " "), true
	}
}

func formatStepUpdate(u *agyStepUpdate) (label string, visible bool) {
	if u == nil {
		return "", false
	}
	base, visible := formatStepType(u.StepType)
	if !visible {
		return base, false
	}
	toolName := strings.TrimSpace(u.ToolName)
	detail := firstStepDetail(u.Summary, u.Title, u.Description, u.Command, u.Path)
	switch {
	case toolName != "" && detail != "":
		return toolName + ": " + detail, true
	case toolName != "":
		return toolName, true
	case detail != "":
		if base != "" {
			return base + ": " + detail, true
		}
		return detail, true
	default:
		return base, true
	}
}

func firstStepDetail(candidates ...string) string {
	for _, c := range candidates {
		s := strings.Join(strings.Fields(c), " ")
		if s != "" {
			return truncateRunes(s, 96)
		}
	}
	return ""
}

func firstNonEmpty(candidates ...string) string {
	for _, c := range candidates {
		if s := strings.TrimSpace(c); s != "" {
			return s
		}
	}
	return ""
}

func isToolStep(u *agyStepUpdate) bool {
	if u == nil {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(u.StepType), "tool") &&
		(u.ToolInfo != nil || strings.TrimSpace(u.ToolName) != "")
}

func toolStepParameters(u *agyStepUpdate) json.RawMessage {
	if u == nil {
		return nil
	}
	if u.ToolInfo != nil {
		trimmed := strings.TrimSpace(string(u.ToolInfo.Parameters))
		if trimmed != "" && trimmed != "null" {
			return json.RawMessage(trimmed)
		}
	}
	fallback := map[string]string{}
	if s := strings.TrimSpace(u.Command); s != "" {
		fallback["command"] = s
	}
	if s := strings.TrimSpace(u.Path); s != "" {
		fallback["path"] = s
	}
	if s := strings.TrimSpace(u.Summary); s != "" {
		fallback["summary"] = s
	}
	if s := strings.TrimSpace(u.Title); s != "" {
		fallback["title"] = s
	}
	if s := strings.TrimSpace(u.Description); s != "" {
		fallback["description"] = s
	}
	if len(fallback) == 0 {
		return nil
	}
	b, err := json.Marshal(fallback)
	if err != nil {
		return nil
	}
	return b
}

func formatToolStepProgress(toolName string, u *agyStepUpdate, params json.RawMessage) string {
	if len(params) > 0 {
		var p struct {
			CommandLine string `json:"CommandLine"`
			Command     string `json:"command"`
			Path        string `json:"Path"`
			LowerPath   string `json:"path"`
			Query       string `json:"Query"`
			LowerQuery  string `json:"query"`
		}
		if json.Unmarshal(params, &p) == nil {
			if cmd := firstStepDetail(p.CommandLine, p.Command); cmd != "" {
				return truncateRunes("$ "+cmd, 96)
			}
			if filePath := firstNonEmpty(p.Path, p.LowerPath); filePath != "" {
				short := filePath
				if filepath.IsAbs(filePath) {
					if base := filepath.Base(filePath); base != "" && base != "." && base != string(filepath.Separator) {
						short = base
					}
				}
				return toolName + ": " + truncateRunes(short, 96)
			}
			if query := firstStepDetail(p.Query, p.LowerQuery); query != "" {
				return toolName + ": " + query
			}
		}
	}
	if detail := firstStepDetail(u.Summary, u.Title, u.Description, u.Command, u.Path); detail != "" {
		return toolName + ": " + detail
	}
	return toolName
}

func isToolOutputError(output string) bool {
	trimmed := strings.TrimSpace(output)
	if trimmed == "" {
		return false
	}
	const exitPrefix = "Command exited with code "
	if idx := strings.Index(trimmed, exitPrefix); idx >= 0 {
		rest := trimmed[idx+len(exitPrefix):]
		end := 0
		for end < len(rest) && ((rest[end] >= '0' && rest[end] <= '9') || (end == 0 && rest[end] == '-')) {
			end++
		}
		if end > 0 && rest[:end] != "0" {
			return true
		}
	}
	if strings.HasPrefix(trimmed, "Error:") || strings.HasPrefix(trimmed, "Encountered error") {
		return true
	}
	if strings.Contains(trimmed, "\nError:") || strings.Contains(trimmed, "\nEncountered error") {
		return true
	}
	return false
}

func agyEffort(effort string) string {
	switch strings.ToLower(strings.TrimSpace(effort)) {
	case "none", "low", "medium", "high", "xhigh", "max":
		return strings.ToLower(strings.TrimSpace(effort))
	default:
		return ""
	}
}

func randomID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

type agyUsage struct {
	InputTokens     int `json:"input_tokens"`
	OutputTokens    int `json:"output_tokens"`
	ThinkingTokens  int `json:"thinking_tokens"`
	CacheReadTokens int `json:"cache_read_tokens"`
	TotalTokens     int `json:"total_tokens"`
}

type agyToolInfo struct {
	Name       string          `json:"name"`
	Parameters json.RawMessage `json:"parameters"`
	Output     string          `json:"output"`
}

type agyStepUpdate struct {
	ConversationID  string       `json:"conversation_id"`
	StepIndex       int          `json:"step_index"`
	State           string       `json:"state"`
	StepType        string       `json:"step_type"`
	TextDelta       string       `json:"text_delta"`
	ToolName        string       `json:"tool_name"`
	Title           string       `json:"title"`
	Summary         string       `json:"summary"`
	Description     string       `json:"description"`
	Command         string       `json:"command"`
	Path            string       `json:"path"`
	DurationSeconds float64      `json:"duration_seconds"`
	ToolInfo        *agyToolInfo `json:"tool_info"`
	Usage           *agyUsage    `json:"usage"`
}

type agyStreamEvent struct {
	Event          string         `json:"event"`
	ConversationID string         `json:"conversation_id"`
	StepUpdate     *agyStepUpdate `json:"step_update"`
	Result         *struct {
		ConversationID string    `json:"conversation_id"`
		Status         string    `json:"status"`
		Response       string    `json:"response"`
		Error          string    `json:"error"`
		Usage          *agyUsage `json:"usage"`
	} `json:"result"`
}

type discardOutput struct{}

func (discardOutput) Reply(string)  {}
func (discardOutput) Query(string)  {}
func (discardOutput) Action(string) {}
func (discardOutput) Notice(string) {}

var _ provider.Provider = (*Client)(nil)
var _ provider.Compacter = (*Client)(nil)
var _ provider.EventObserver = (*Client)(nil)
var _ provider.LastResponder = (*Client)(nil)
var _ provider.LastStepResponder = (*Client)(nil)
var _ provider.MemorySetter = (*Client)(nil)
var _ provider.ContextSetter = (*Client)(nil)
var _ provider.RuntimeContextSetter = (*Client)(nil)
var _ provider.OnDemandWebSearch = (*Client)(nil)
var _ = errors.New
