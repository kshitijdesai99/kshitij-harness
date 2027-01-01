// Package codex implements Codex protocol, credentials, and session state.
package codex

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"kh/internal/config"
	"kh/internal/provider"
	"kh/internal/tools"
)

// OpenAI protocol values, not config.
const (
	codexURL   = "https://chatgpt.com/backend-api/codex/responses"
	originator = "kh" // OpenAI asks third-party harnesses to name themselves
	userAgent  = "kh/0.1"
	retryEvery = time.Second // after a recoverable connection failure
	retryFor   = time.Minute // recovery budget; Ctrl-C stops sooner
)

type Client struct {
	out                 provider.Output
	observe             func(provider.Event) error
	observeErr          error
	attemptID           string
	model               string
	effort              string
	rules               string // always today's config, so rule changes reach old sessions
	memory              string // memory message for the next user message; saved with it, so it is sent once
	context             string // non-user reference context for the next Step, including empty-user continuations
	runtimeContext      string // live host metadata, neither saved nor replayed
	attempts, completed int    // transport attempts; not rolled back on retries
	lastStepResponse    string // completed terminal text only, never restored from history
	image               string // data URL attached to the next user message; retained if the request fails
	tools               []map[string]any
	webAvailable        bool
	webActive           *atomic.Bool     // shared pointer keeps Compact's private copy lock-free
	toolChoice          string           // empty means auto; compaction uses none to prohibit new tools
	input               []map[string]any // full history; the server stores nothing (store: false)
	session             string
	stats               provider.Stats
	start               time.Time      // when the current turn's user message was sent
	windowCatalog       *windowCatalog // optional, fetched only when usage is displayed
	idleTimeout         time.Duration  // bounds silent headers/streams, not total reasoning time
}

func New(c config.Config, ts []tools.Tool, out provider.Output) *Client {
	if out == nil {
		out = discardOutput{}
	}
	id := make([]byte, 16)
	rand.Read(id)
	idle := time.Duration(c.ModelIdleTimeoutSec) * time.Second
	if idle <= 0 {
		idle = 120 * time.Second
	}
	x := &Client{out: out, model: c.Model, effort: c.Effort, rules: c.System, session: hex.EncodeToString(id), idleTimeout: idle, webAvailable: c.WebSearch, webActive: new(atomic.Bool)}
	x.webActive.Store(c.WebSearch)
	for _, t := range ts {
		schema := t.InputSchema
		if schema == nil {
			schema = map[string]any{"type": "object", "properties": t.Params, "required": t.Required}
		}
		x.tools = append(x.tools, map[string]any{
			"type": "function", "name": t.Name, "description": t.Description, "strict": false,
			"parameters": schema,
		})
	}
	if c.WebSearch {
		x.rules += "\n\nWeb\n- For anything on the web, use the built-in web search: it can search, open pages and find text on them."
		for _, tool := range ts {
			if tool.Name == "bash" {
				x.rules += " Use curl only for APIs or raw data that search can't reach."
				break
			}
		}
	}
	return x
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
		c.start = time.Now() // a new turn, not a step inside one
	}
	// Outputs must directly follow their calls; a steering message goes after.
	for _, r := range results {
		var output any = r.Output
		if !r.IsError && len(r.Images) > 0 {
			parts := []map[string]any{{"type": "input_text", "text": r.Output}}
			for _, image := range r.Images {
				parts = append(parts, map[string]any{"type": "input_image", "image_url": image})
			}
			output = parts
		}
		item := map[string]any{"type": "function_call_output", "call_id": r.ID, "output": output}
		if !r.IsError && !r.PreserveOutput && len(r.Images) == 0 && len(r.Output) > olderOutputBytes {
			item[compactOutputKey] = true
		}
		c.input = append(c.input, item)
	}
	if c.context != "" {
		c.input = append(c.input, map[string]any{"type": "message", "role": "developer",
			"content": []map[string]any{{"type": "input_text", "text": c.context}}})
		c.context = ""
	}
	if user != "" {
		// Memory goes just before the message it was retrieved for, so it
		// cannot look like a newer request, and stays in history: the caller
		// skips notes already there, and the provider caches them.
		if c.memory != "" {
			c.input = append(c.input, map[string]any{"type": "message", "role": "user", memoryOriginKey: true,
				"content": []map[string]any{{"type": "input_text", "text": c.memory}}})
			c.memory = ""
		}
		content := []map[string]any{{"type": "input_text", "text": user}}
		if c.image != "" {
			content = append(content, map[string]any{"type": "input_image", "image_url": c.image})
		}
		c.input = append(c.input, map[string]any{
			"type": "message", "role": "user", "content": content,
		})
	}
	// On failure, drop this reply's partial items: a function_call with no
	// output would make every later request in the session fail.
	n := len(c.input)
	defer func() {
		if err != nil {
			c.input = c.input[:n]
		} else {
			if user != "" {
				c.image = ""
			}
			if ctx.Err() == nil && c.observeErr == nil && len(calls) == 0 {
				c.lastStepResponse = terminalResponse(c.input[n:])
			}
		}
	}()

	if !c.webAvailable && c.toolChoice != "none" && c.hasWebHistory() {
		return nil, fmt.Errorf("web search is disabled but saved history contains hosted searches; use /compact to clear that history before continuing")
	}
	requestTools := c.requestTools()
	choice := c.toolChoice
	if choice == "" {
		choice = "auto"
	}
	body, _ := json.Marshal(map[string]any{
		"model":               c.model,
		"instructions":        c.instructions(),
		"input":               c.wireInput(),
		"tools":               requestTools,
		"tool_choice":         choice,
		"parallel_tool_calls": true,
		"reasoning":           map[string]string{"effort": c.effort},
		"store":               false,
		"stream":              true,
		// Lets us replay reasoning next turn without the server storing it.
		"include":          []string{"reasoning.encrypted_content"},
		"prompt_cache_key": c.cacheKey(requestTools),
	})
	access, account, err := Token(ctx)
	if err != nil {
		return nil, err
	}
	return c.requestWithRetry(ctx, body, access, account, n)
}

// DeferWebSearch is called during application setup, before the first request.
// Existing hosted-search history still requires its declaration on continuation.
func (c *Client) DeferWebSearch() { c.webActive.Store(false) }

// EnableWebSearch is safe for concurrent, repeated activation tool calls.
func (c *Client) EnableWebSearch() error {
	if !c.webAvailable {
		return fmt.Errorf("web search is disabled in configuration")
	}
	c.webActive.Store(true)
	return nil
}

func (c *Client) hasWebHistory() bool {
	for _, item := range c.input {
		if item["type"] == "web_search_call" {
			return true
		}
	}
	return false
}

func (c *Client) requestTools() []map[string]any {
	// Compact constructs its own minimal schema and prohibits tool execution.
	if c.toolChoice == "none" || (!c.webActive.Load() && !c.hasWebHistory()) {
		return c.tools
	}
	return append(append([]map[string]any(nil), c.tools...), map[string]any{"type": "web_search"})
}

// AttachImage stages a data URL for the next user message. The current session
// saves the image with that message so resuming preserves its context.
func (c *Client) AttachImage(dataURL string) { c.image = dataURL }

// SetMemory stages a memory message for the next user message.
func (c *Client) SetMemory(text string) { c.memory = text }

// SetContext stages reference context without inventing a user message.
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

func (c *Client) instructions() string { return c.rules }

// cacheKey is a hash of everything before the history. Same prompt and tools
// = same key, so every session in a repo shares one warm cache.
func (c *Client) cacheKey(requestTools []map[string]any) string {
	b, _ := json.Marshal([]any{c.model, c.instructions(), requestTools})
	h := sha256.Sum256(b)
	return "kh_" + hex.EncodeToString(h[:12])
}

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
		if c.windowCatalog == nil {
			c.windowCatalog = startWindowCatalog()
		}
		s.Window = c.windowCatalog.readyWindow(c.model)
	}
	return s
}

func setHeaders(req *http.Request, access, account string) {
	req.Header.Set("Authorization", "Bearer "+access)
	req.Header.Set("ChatGPT-Account-ID", account) // without it the backend 401s or lists no models
	req.Header.Set("originator", originator)
	req.Header.Set("User-Agent", userAgent)
}

// memoryOriginKey is private saved-state metadata, never a Responses API field.
// Only SetMemory insertion can confer this origin; message text cannot do so.
const memoryOriginKey = "kh_memory"

func hostMemory(item map[string]any) bool {
	_, ok := hostMemoryText(item)
	return ok
}

func hostMemoryText(item map[string]any) (string, bool) {
	if item[memoryOriginKey] != true || item["type"] != "message" || item["role"] != "user" {
		return "", false
	}
	// Fast path for in-memory items created by Step() without JSON round-trip.
	if parts, ok := item["content"].([]map[string]any); ok {
		if len(parts) != 1 || parts[0]["type"] != "input_text" {
			return "", false
		}
		text, _ := parts[0]["text"].(string)
		return text, strings.HasPrefix(text, provider.MemoryHeader+"\n")
	}
	if parts, ok := item["content"].([]any); ok {
		if len(parts) != 1 {
			return "", false
		}
		p, ok := parts[0].(map[string]any)
		if !ok || p["type"] != "input_text" {
			return "", false
		}
		text, _ := p["text"].(string)
		return text, strings.HasPrefix(text, provider.MemoryHeader+"\n")
	}
	var parts []struct{ Type, Text string }
	b, err := json.Marshal(item["content"])
	if err != nil || json.Unmarshal(b, &parts) != nil || len(parts) != 1 {
		return "", false
	}
	return parts[0].Text, parts[0].Type == "input_text" && strings.HasPrefix(parts[0].Text, provider.MemoryHeader+"\n")
}

// SeenMemoryText returns host-injected memory message bodies directly from
// in-memory history without serializing the full conversation.
func (c *Client) SeenMemoryText() []string {
	var texts []string
	for _, item := range c.input {
		if text, ok := hostMemoryText(item); ok {
			texts = append(texts, text)
		}
	}
	return texts
}

const (
	compactOutputKey     = "kh_compact_output" // ordinary successful text, not errors, images or exact references
	olderOutputBytes     = 1024
	compactInputMinBytes = 64 * 1024 // avoid busting prompt cache on small histories
)

func approxValueBytes(v any) int {
	switch x := v.(type) {
	case string:
		return len(x)
	case []map[string]any:
		total := 0
		for _, item := range x {
			total += approxValueBytes(item)
		}
		return total
	case []any:
		total := 0
		for _, item := range x {
			total += approxValueBytes(item)
		}
		return total
	case map[string]any:
		total := 0
		for k, val := range x {
			total += len(k) + approxValueBytes(val)
		}
		return total
	default:
		return 0
	}
}

// Project leaner history without mutating the checkpoint or archive. Keep
// complete recent context for follow-ups, preserve ordering and call IDs, and
// never infer that legacy results (which lack a trust marker) are safe to clip.
func (c *Client) wireInput() []map[string]any {
	input := append([]map[string]any(nil), c.input...)
	shouldClip := c.toolChoice == "none" || approxValueBytes(c.input) > compactInputMinBytes
	messages := 0
	for i := len(input) - 1; i >= 0; i-- {
		item := input[i]
		if item["type"] == "message" && item["role"] == "user" && item[memoryOriginKey] != true {
			messages++
		}
		_, memory := item[memoryOriginKey]
		_, result := item[compactOutputKey]
		if !memory && !result {
			continue
		}
		input[i] = maps.Clone(item)
		delete(input[i], memoryOriginKey)
		delete(input[i], compactOutputKey)
		if shouldClip && item[compactOutputKey] == true && messages >= 2 {
			if text, ok := item["output"].(string); ok && item["type"] == "function_call_output" {
				input[i]["output"] = provider.ClipToolOutput(text, olderOutputBytes)
			}
		}
	}
	if c.runtimeContext != "" {
		input = append(input, map[string]any{"type": "message", "role": "developer",
			"content": []map[string]any{{"type": "input_text", "text": c.runtimeContext}}})
	}
	return input
}

// Older saved sessions may carry a retired "map" field; it is ignored on load.
type codexState struct {
	Session        string           `json:"session"`
	Input          []map[string]any `json:"input"`
	PendingContext string           `json:"pending_context,omitempty"`
}

func (c *Client) Save() ([]byte, error) {
	return json.Marshal(codexState{Session: c.session, Input: c.input, PendingContext: c.context})
}

// Load restores the session history; rules come from today's config (one
// cache miss after you change them).
func (c *Client) Load(b []byte) error {
	var s codexState
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	// Legacy untagged histories remain untrusted, so recall may safely re-inject
	// bounded memories. Invalid metadata must not grant trust to other items.
	for _, item := range s.Input {
		if !hostMemory(item) {
			delete(item, memoryOriginKey)
		}
	}
	c.session, c.input, c.context, c.runtimeContext = s.Session, s.Input, s.PendingContext, ""
	return nil
}

func (c *Client) Replay(out provider.Output) {
	if out == nil {
		return
	}
	for _, it := range c.input {
		// Round-trip through JSON: loaded items are generic maps, so this
		// is the shortest way to read their fields.
		var m struct {
			Type, Role, Name, Arguments, Phase string
			Content                            []struct{ Type, Text string }
			Action                             map[string]any
			Output                             json.RawMessage
		}
		b, _ := json.Marshal(it)
		json.Unmarshal(b, &m)
		switch m.Type {
		case "message":
			// Reference context is neither a typed query nor an assistant reply.
			if m.Role == "developer" {
				continue
			}
			for _, part := range m.Content {
				if part.Type == "input_image" {
					out.Action("[image attached]")
				} else if hostMemory(it) {
					out.Action(fmt.Sprintf("[memory: %d notes]", strings.Count(part.Text, "\n[memory ")))
				} else if m.Role == "user" {
					out.Query(part.Text)
				} else {
					provider.Reply(out, part.Text+"\n", m.Phase)
				}
			}
			provider.FlushReply(out)
		case "function_call_output":
			var parts []struct{ Type string }
			if json.Unmarshal(m.Output, &parts) == nil {
				for _, part := range parts {
					if part.Type == "input_image" {
						out.Action("[image loaded]")
					}
				}
			}
		case "function_call":
			for _, action := range tools.DescribeCall(m.Name, json.RawMessage(m.Arguments)) {
				out.Action(action)
			}
		case "web_search_call":
			if s := webAction(m.Action); s != "" {
				out.Action(s)
			}
		}
	}
}

// LastResponse reads the most recent assistant message, preserving its text
// part boundaries. Presentation callbacks intentionally do not define messages.
func (c *Client) LastResponse() string {
	for i := len(c.input) - 1; i >= 0; i-- {
		var message struct {
			Type, Role string
			Content    []struct{ Type, Text string }
		}
		b, _ := json.Marshal(c.input[i])
		if json.Unmarshal(b, &message) != nil || message.Type != "message" || message.Role != "assistant" {
			continue
		}
		var parts []string
		for _, part := range message.Content {
			if part.Type == "output_text" || part.Type == "text" {
				parts = append(parts, part.Text)
			}
		}
		return strings.Join(parts, "\n")
	}
	return ""
}

// LastStepResponse cannot fall back to an older message when a provider accepts
// an empty terminal completion (including a Stop continuation).
func (c *Client) LastStepResponse() string { return c.lastStepResponse }

func terminalResponse(input []map[string]any) string {
	for i := len(input) - 1; i >= 0; i-- {
		var message struct {
			Type, Role, Phase string
			Content           []struct{ Type, Text string }
		}
		b, _ := json.Marshal(input[i])
		if json.Unmarshal(b, &message) != nil || message.Type != "message" || message.Role != "assistant" || message.Phase == "commentary" {
			continue
		}
		var parts []string
		for _, part := range message.Content {
			if part.Type == "output_text" || part.Type == "text" {
				parts = append(parts, part.Text)
			}
		}
		return strings.Join(parts, "\n")
	}
	return ""
}

// Nil output is useful for session inspection and non-interactive consumers.
type discardOutput struct{}

func (discardOutput) Reply(string)  {}
func (discardOutput) Query(string)  {}
func (discardOutput) Action(string) {}
func (discardOutput) Notice(string) {}

// webAction describes one web search step: a search, opening a page, or
// finding text on a page. "" if there is nothing useful to show.
func webAction(a map[string]any) string {
	str := func(k string) string { s, _ := a[k].(string); return s }
	switch {
	case str("type") == "search" && str("query") != "":
		return "search: " + str("query")
	case str("type") == "open_page" && str("url") != "":
		return "open: " + str("url")
	case str("type") == "find" && str("pattern") != "":
		return "find: " + str("pattern") + " in " + str("url")
	}
	return ""
}
