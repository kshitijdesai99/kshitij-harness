package openrouter

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"kh/internal/config"
	"kh/internal/provider"
	"kh/internal/tools"
)

type toolCall struct {
	ID       string       `json:"id"`
	Type     string       `json:"type"`
	Function toolFunction `json:"function"`
}

type toolFunction struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type chatMessage struct {
	Role       string     `json:"role"`
	Content    string     `json:"content,omitempty"`
	ToolCalls  []toolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
	Memory     bool       `json:"kh_memory,omitempty"`
	Context    bool       `json:"kh_context,omitempty"`
}

type savedState struct {
	Session        string        `json:"session"`
	Model          string        `json:"model,omitempty"`
	Messages       []chatMessage `json:"messages"`
	PendingContext string        `json:"pending_context,omitempty"`
}

// Client implements provider.Provider for OpenRouter's Chat Completions API.
type Client struct {
	out                 provider.Output
	observe             func(provider.Event) error
	observeErr          error
	attemptID           string
	pcfg                config.ProviderConfig
	model               string
	effort              string
	rules               string
	memory              string
	context             string
	runtimeContext      string
	attempts, completed int
	lastStepResponse    string
	tools               []map[string]any
	messages            []chatMessage
	session             string
	stats               provider.Stats
	start               time.Time
	windowCatalog       *windowCatalog
	idleTimeout         time.Duration
}

// New constructs an OpenRouter provider client.
func New(c config.Config, pcfg config.ProviderConfig, ts []tools.Tool, out provider.Output) *Client {
	if out == nil {
		out = discardOutput{}
	}
	model := strings.TrimSpace(c.Model)
	if model == "" {
		model = strings.TrimSpace(pcfg.DefaultModel)
	}
	idle := time.Duration(c.ModelIdleTimeoutSec) * time.Second
	if idle <= 0 {
		idle = 120 * time.Second
	}
	client := &Client{
		out:         out,
		pcfg:        pcfg,
		model:       model,
		effort:      c.Effort,
		rules:       c.System,
		session:     eventID(),
		idleTimeout: idle,
	}
	for _, t := range ts {
		schema := t.InputSchema
		if schema == nil {
			schema = map[string]any{"type": "object", "properties": t.Params, "required": t.Required}
		}
		client.tools = append(client.tools, map[string]any{
			"type": "function",
			"function": map[string]any{
				"name":        t.Name,
				"description": t.Description,
				"parameters":  schema,
			},
		})
	}
	return client
}

func (c *Client) SetEventObserver(observe func(provider.Event) error) { c.observe = observe }
func (c *Client) SetMemory(text string)                               { c.memory = text }

// SeenMemoryText returns host-injected memory message bodies directly from
// active conversation history without serializing the full state.
func (c *Client) SeenMemoryText() []string {
	var texts []string
	for _, m := range c.messages {
		if m.Memory && m.Role == "user" && strings.HasPrefix(m.Content, provider.MemoryHeader+"\n") {
			texts = append(texts, m.Content)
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

func (c *Client) Use(model, effort string) (string, string) {
	if model != "" {
		c.model = model
	}
	if effort != "" {
		c.effort = effort
	}
	return c.model, c.effort
}

func (c *Client) Stats() provider.Stats {
	s := c.stats
	s.Attempts, s.Completed = c.attempts, c.completed
	c.stats = provider.Stats{}
	c.attempts, c.completed = 0, 0
	if s.UsageReports > 0 {
		if w, ok := cachedModelWindow(c.pcfg, c.model); ok {
			s.Window = w
		} else {
			if c.windowCatalog == nil {
				c.windowCatalog = startWindowCatalog(c.pcfg)
			}
			s.Window = c.windowCatalog.readyWindow(c.model)
		}
	}
	return s
}

func (c *Client) LastResponse() string {
	for i := len(c.messages) - 1; i >= 0; i-- {
		if c.messages[i].Role == "assistant" {
			return c.messages[i].Content
		}
	}
	return ""
}

func (c *Client) LastStepResponse() string { return c.lastStepResponse }

func (c *Client) Save() ([]byte, error) {
	return json.Marshal(savedState{
		Session:        c.session,
		Model:          c.model,
		Messages:       c.messages,
		PendingContext: c.context,
	})
}

func (c *Client) Load(b []byte) error {
	var s savedState
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	c.session = s.Session
	if c.session == "" {
		c.session = eventID()
	}
	if model := strings.TrimSpace(s.Model); model != "" {
		c.model = model
	}
	c.messages = s.Messages
	c.context = s.PendingContext
	c.runtimeContext = ""
	return nil
}

func (c *Client) Replay(out provider.Output) {
	if out == nil {
		return
	}
	for _, m := range c.messages {
		if m.Context {
			continue
		}
		if m.Memory {
			out.Action(fmt.Sprintf("[memory: %d notes]", strings.Count(m.Content, "\n[memory ")))
			continue
		}
		switch m.Role {
		case "user":
			out.Query(m.Content)
		case "assistant":
			if m.Content != "" {
				provider.Reply(out, m.Content+"\n", "")
				provider.FlushReply(out)
			}
			for _, tc := range m.ToolCalls {
				for _, action := range tools.DescribeCall(tc.Function.Name, json.RawMessage(tc.Function.Arguments)) {
					out.Action(action)
				}
			}
		}
	}
}

func (c *Client) Step(ctx context.Context, user string, results []provider.Result) (calls []provider.Call, err error) {
	c.lastStepResponse = ""
	c.observeErr = nil
	if c.observe != nil {
		defer func() {
			err = errors.Join(err, c.observeErr)
			if err != nil {
				calls = nil
			}
		}()
	}
	if results == nil {
		c.start = time.Now()
	}

	for _, r := range results {
		c.messages = append(c.messages, chatMessage{
			Role:       "tool",
			ToolCallID: r.ID,
			Content:    r.Output,
		})
	}
	if c.context != "" {
		c.messages = append(c.messages, chatMessage{
			Role:    "system",
			Content: c.context,
			Context: true,
		})
		c.context = ""
	}
	if user != "" {
		if c.memory != "" {
			c.messages = append(c.messages, chatMessage{
				Role:    "user",
				Content: c.memory,
				Memory:  true,
			})
			c.memory = ""
		}
		c.messages = append(c.messages, chatMessage{
			Role:    "user",
			Content: user,
		})
	}

	n := len(c.messages)
	defer func() {
		if err != nil {
			c.messages = c.messages[:n]
		} else if ctx.Err() == nil && c.observeErr == nil && len(calls) == 0 && len(c.messages) > n {
			c.lastStepResponse = c.messages[len(c.messages)-1].Content
		}
	}()

	apiKey, _, err := ResolveAPIKey(c.pcfg)
	if err != nil {
		return nil, err
	}
	if err := c.startAttempt(); err != nil {
		return nil, err
	}
	defer func() {
		err = c.endAttempt(err)
	}()

	payload := map[string]any{
		"model":          c.model,
		"messages":       c.wireMessages(),
		"stream":         true,
		"stream_options": map[string]any{"include_usage": true},
	}
	if len(c.tools) > 0 {
		payload["tools"] = c.tools
		payload["tool_choice"] = "auto"
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}

	endpoint := resolveBaseURL(c.pcfg) + "/chat/completions"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("openrouter: build request: %s", redactKey(err.Error(), apiKey))
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	setHeaders(req, apiKey)

	c.attempts++
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("openrouter: request failed: %s", redactKey(err.Error(), apiKey))
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		rawErr, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		msg := strings.TrimSpace(redactKey(string(rawErr), apiKey))
		if msg != "" {
			return nil, fmt.Errorf("openrouter: HTTP %d: %s", resp.StatusCode, msg)
		}
		return nil, fmt.Errorf("openrouter: HTTP %d", resp.StatusCode)
	}

	calls, err = c.readStream(resp.Body, apiKey)
	if err != nil {
		return nil, err
	}
	c.completed++
	return calls, nil
}

func (c *Client) wireMessages() []map[string]any {
	out := make([]map[string]any, 0, len(c.messages)+2)
	if c.rules != "" {
		out = append(out, map[string]any{
			"role":    "system",
			"content": c.rules,
		})
	}
	for _, m := range c.messages {
		item := map[string]any{
			"role": m.Role,
		}
		if m.Content != "" || len(m.ToolCalls) == 0 {
			item["content"] = m.Content
		}
		if len(m.ToolCalls) > 0 {
			item["tool_calls"] = m.ToolCalls
		}
		if m.ToolCallID != "" {
			item["tool_call_id"] = m.ToolCallID
		}
		out = append(out, item)
	}
	if c.runtimeContext != "" {
		out = append(out, map[string]any{
			"role":    "system",
			"content": c.runtimeContext,
		})
	}
	return out
}

func eventID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

func (c *Client) event(ev provider.Event) error {
	if c.observe == nil {
		return nil
	}
	if c.observeErr != nil {
		return c.observeErr
	}
	ev.AttemptID = c.attemptID
	if err := c.observe(ev); err != nil {
		c.observeErr = fmt.Errorf("record conversation: %w", err)
	}
	return c.observeErr
}

func (c *Client) startAttempt() error {
	c.attemptID = eventID()
	return c.event(provider.Event{Type: "attempt_start"})
}

func (c *Client) endAttempt(err error) error {
	status := "completed"
	if err != nil {
		status = "failed"
	}
	if errors.Is(err, context.Canceled) {
		status = "interrupted"
	}
	return errors.Join(err, c.event(provider.Event{Type: "attempt_end", Status: status}))
}

type discardOutput struct{}

func (discardOutput) Reply(string)  {}
func (discardOutput) Query(string)  {}
func (discardOutput) Action(string) {}
func (discardOutput) Notice(string) {}
