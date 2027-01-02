package test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"kh/internal/backend"
	"kh/internal/config"
	"kh/internal/provider"
	"kh/internal/provider/openrouter"
	"kh/internal/tools"
)

type captureOutput struct {
	mu      sync.Mutex
	replies strings.Builder
	queries []string
	actions []string
	notices []string
}

func (o *captureOutput) Reply(s string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.replies.WriteString(s)
}

func (o *captureOutput) Query(s string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.queries = append(o.queries, s)
}

func (o *captureOutput) Action(s string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.actions = append(o.actions, s)
}

func (o *captureOutput) Notice(s string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.notices = append(o.notices, s)
}

func (o *captureOutput) replyText() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.replies.String()
}

// Compile-time interface assertions.
var (
	_ provider.Provider             = (*openrouter.Client)(nil)
	_ provider.EventObserver        = (*openrouter.Client)(nil)
	_ provider.ContextSetter        = (*openrouter.Client)(nil)
	_ provider.MemorySetter         = (*openrouter.Client)(nil)
	_ provider.RuntimeContextSetter = (*openrouter.Client)(nil)
	_ provider.LastResponder        = (*openrouter.Client)(nil)
	_ provider.LastStepResponder    = (*openrouter.Client)(nil)
)

func TestOpenRouterDoesNotImplementOnDemandWebSearch(t *testing.T) {
	var c any = openrouter.New(config.Defaults, config.ProviderConfig{}, nil, nil)
	if _, ok := c.(provider.OnDemandWebSearch); ok {
		t.Fatal("openrouter.Client must not implement provider.OnDemandWebSearch")
	}
}

func TestOpenRouterStreamTextAndToolCall(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("OPENROUTER_API_KEY", "sk-or-test-stream-key")

	var gotAuth, gotReferer, gotTitle string
	var gotBody map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			http.NotFound(w, r)
			return
		}
		gotAuth = r.Header.Get("Authorization")
		gotReferer = r.Header.Get("HTTP-Referer")
		gotTitle = r.Header.Get("X-Title")
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)
		chunks := []string{
			`{"id":"gen-1","choices":[{"index":0,"delta":{"role":"assistant","content":"Checking "}}]}`,
			`{"id":"gen-1","choices":[{"index":0,"delta":{"content":"files."}}]}`,
			`{"id":"gen-1","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"bash","arguments":"{\"cmd\":"}}]}}]}`,
			`{"id":"gen-1","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\"ls\"}"}}]}}]}`,
			`{"id":"gen-1","choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":42,"completion_tokens":18,"total_tokens":60}}`,
		}
		for _, c := range chunks {
			fmt.Fprintf(w, "data: %s\n\n", c)
			if flusher != nil {
				flusher.Flush()
			}
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
		if flusher != nil {
			flusher.Flush()
		}
	}))
	defer srv.Close()

	cfg := config.Defaults
	cfg.Model = "openai/gpt-4o-mini"
	pcfg := config.ProviderConfig{BaseURL: srv.URL}
	out := &captureOutput{}
	ts := []tools.Tool{{
		Name:        "bash",
		Description: "Run shell command",
		Params:      map[string]any{"cmd": map[string]any{"type": "string"}},
		Required:    []string{"cmd"},
	}}

	client := openrouter.New(cfg, pcfg, ts, out)
	calls, err := client.Step(context.Background(), "list files", nil)
	if err != nil {
		t.Fatalf("Step returned error: %v", err)
	}

	if gotAuth != "Bearer sk-or-test-stream-key" {
		t.Fatalf("Authorization = %q, want %q", gotAuth, "Bearer sk-or-test-stream-key")
	}
	if gotReferer != "https://github.com/kshitijdesai/kshitij-harness" {
		t.Fatalf("HTTP-Referer = %q, want %q", gotReferer, "https://github.com/kshitijdesai/kshitij-harness")
	}
	if gotTitle != "kh" {
		t.Fatalf("X-Title = %q, want %q", gotTitle, "kh")
	}

	if len(calls) != 1 {
		t.Fatalf("len(calls) = %d, want 1", len(calls))
	}
	if calls[0].ID != "call_1" || calls[0].Name != "bash" || string(calls[0].Input) != `{"cmd":"ls"}` {
		t.Fatalf("unexpected call: %+v (input=%s)", calls[0], string(calls[0].Input))
	}
	if !strings.Contains(out.replyText(), "Checking files.") {
		t.Fatalf("streamed reply = %q, want substring %q", out.replyText(), "Checking files.")
	}
	if got := client.LastResponse(); got != "Checking files." {
		t.Fatalf("LastResponse() = %q, want %q", got, "Checking files.")
	}

	stats := client.Stats()
	if stats.Attempts != 1 || stats.Completed != 1 {
		t.Fatalf("stats attempts/completed = %d/%d, want 1/1", stats.Attempts, stats.Completed)
	}
	if stats.UsageReports != 1 || stats.In != 42 || stats.Out != 18 || stats.Context != 60 {
		t.Fatalf("unexpected usage stats: %+v", stats)
	}
}

func TestOpenRouterSaveAndLoadRoundTrip(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("OPENROUTER_API_KEY", "sk-or-test-save-key")

	var mu sync.Mutex
	var requests []map[string]any
	turn := 0

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		mu.Lock()
		requests = append(requests, body)
		turn++
		reply := fmt.Sprintf("reply-%d", turn)
		mu.Unlock()

		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: {\"id\":\"gen-%d\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":%q},\"finish_reason\":\"stop\"}]}\n\n", turn, reply)
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	cfg := config.Defaults
	cfg.Model = "openai/gpt-4o-mini"
	pcfg := config.ProviderConfig{BaseURL: srv.URL}

	c1 := openrouter.New(cfg, pcfg, nil, &captureOutput{})
	if _, err := c1.Step(context.Background(), "first question", nil); err != nil {
		t.Fatalf("first Step failed: %v", err)
	}
	if got := c1.LastStepResponse(); got != "reply-1" {
		t.Fatalf("LastStepResponse() = %q, want %q", got, "reply-1")
	}

	saved, err := c1.Save()
	if err != nil {
		t.Fatalf("Save failed: %v", err)
	}

	c2 := openrouter.New(cfg, pcfg, nil, &captureOutput{})
	if err := c2.Load(saved); err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if _, err := c2.Step(context.Background(), "second question", nil); err != nil {
		t.Fatalf("second Step failed: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(requests) != 2 {
		t.Fatalf("len(requests) = %d, want 2", len(requests))
	}
	rawMsgs, err := json.Marshal(requests[1]["messages"])
	if err != nil {
		t.Fatalf("marshal messages: %v", err)
	}
	msgStr := string(rawMsgs)
	for _, want := range []string{"first question", "reply-1", "second question"} {
		if !strings.Contains(msgStr, want) {
			t.Fatalf("second request messages missing %q: %s", want, msgStr)
		}
	}
}

func TestOpenRouterListModels(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("OPENROUTER_API_KEY", "")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/models" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"data":[{"id":"openai/gpt-4o-mini","name":"GPT-4o Mini","context_length":128000}]}`)
	}))
	defer srv.Close()

	models, err := openrouter.ListModels(context.Background(), config.ProviderConfig{BaseURL: srv.URL})
	if err != nil {
		t.Fatalf("ListModels returned error: %v", err)
	}
	if len(models) != 1 {
		t.Fatalf("len(models) = %d, want 1", len(models))
	}
	want := provider.ModelInfo{
		ID:            "openai/gpt-4o-mini",
		DisplayName:   "GPT-4o Mini",
		Provider:      "openrouter",
		ContextWindow: 128000,
	}
	if models[0].ID != want.ID || models[0].DisplayName != want.DisplayName || models[0].Provider != want.Provider || models[0].ContextWindow != want.ContextWindow {
		t.Fatalf("models[0] = %+v, want %+v", models[0], want)
	}
}

func TestOpenRouterKeyRedactionAndPermissions(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("OPENROUTER_API_KEY", "")

	const secretKey = "sk-or-v1-super-secret-do-not-leak-9876543210"
	if err := openrouter.SaveAPIKey("  " + secretKey + "\n"); err != nil {
		t.Fatalf("SaveAPIKey failed: %v", err)
	}

	info, err := os.Stat(openrouter.KeyPath())
	if err != nil {
		t.Fatalf("Stat(%q) failed: %v", openrouter.KeyPath(), err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("key file mode = %04o, want 0600", perm)
	}

	configured, source := openrouter.AuthStatus(config.ProviderConfig{})
	if !configured {
		t.Fatal("AuthStatus configured = false, want true")
	}
	if strings.Contains(source, secretKey) {
		t.Fatalf("AuthStatus source leaked raw API key: %q", source)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		// Deliberately echo the secret in the error response to verify redaction.
		fmt.Fprintf(w, `{"error":{"message":"invalid api key %s"}}`, secretKey)
	}))
	defer srv.Close()

	cfg := config.Defaults
	cfg.Model = "openai/gpt-4o-mini"
	client := openrouter.New(cfg, config.ProviderConfig{BaseURL: srv.URL}, nil, &captureOutput{})
	_, err = client.Step(context.Background(), "hello", nil)
	if err == nil {
		t.Fatal("expected error on HTTP 401, got nil")
	}
	if !strings.Contains(err.Error(), "401") {
		t.Fatalf("expected HTTP 401 error, got: %q", err.Error())
	}
	if strings.Contains(err.Error(), secretKey) {
		t.Fatalf("error message leaked raw API key: %q", err.Error())
	}
}

func TestOpenRouterRegisteredInBackend(t *testing.T) {
	mod, ok := backend.Get("openrouter")
	if !ok {
		t.Fatal("backend.Get(\"openrouter\") returned ok=false")
	}
	if mod.ID != "openrouter" || mod.DisplayName != "OpenRouter" || mod.AuthKind != backend.AuthAPIKey || mod.EnvVar != "OPENROUTER_API_KEY" {
		t.Fatalf("unexpected module metadata: %+v", mod)
	}
	if !mod.Capabilities.Models {
		t.Fatalf("expected Capabilities.Models=true, got %+v", mod.Capabilities)
	}
	if mod.NewClient == nil || mod.ListModels == nil || mod.Login == nil || mod.AuthStatus == nil {
		t.Fatalf("expected non-nil module callbacks: %+v", mod)
	}
}

func TestOpenRouterStreamIncompleteEOFReturnsError(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("OPENROUTER_API_KEY", "sk-or-test-eof-key")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"id\":\"gen-eof\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"partial\"}}]}\n\n")
		// Clean EOF without finish_reason or [DONE].
	}))
	defer srv.Close()

	cfg := config.Defaults
	cfg.Model = "openai/gpt-4o-mini"
	client := openrouter.New(cfg, config.ProviderConfig{BaseURL: srv.URL}, nil, &captureOutput{})
	_, err := client.Step(context.Background(), "hello", nil)
	if err == nil || !strings.Contains(err.Error(), "incomplete stream") {
		t.Fatalf("expected incomplete stream error, got: %v", err)
	}
}

func TestOpenRouterStreamToolCallArgumentsValidation(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("OPENROUTER_API_KEY", "sk-or-test-args-key")

	t.Run("malformed JSON returns error", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "data: {\"id\":\"gen-bad\",\"choices\":[{\"index\":0,\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"call_bad\",\"type\":\"function\",\"function\":{\"name\":\"bash\",\"arguments\":\"{\\\"cmd\\\": \"}}]},\"finish_reason\":\"tool_calls\"}]}\n\n")
			fmt.Fprint(w, "data: [DONE]\n\n")
		}))
		defer srv.Close()

		cfg := config.Defaults
		cfg.Model = "openai/gpt-4o-mini"
		client := openrouter.New(cfg, config.ProviderConfig{BaseURL: srv.URL}, nil, &captureOutput{})
		_, err := client.Step(context.Background(), "run", nil)
		if err == nil || !strings.Contains(err.Error(), "malformed tool call arguments") {
			t.Fatalf("expected malformed tool call arguments error, got: %v", err)
		}
	})

	t.Run("empty arguments default to empty object", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "data: {\"id\":\"gen-empty\",\"choices\":[{\"index\":0,\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"call_empty\",\"type\":\"function\",\"function\":{\"name\":\"ping\",\"arguments\":\"\"}}]},\"finish_reason\":\"tool_calls\"}]}\n\n")
			fmt.Fprint(w, "data: [DONE]\n\n")
		}))
		defer srv.Close()

		cfg := config.Defaults
		cfg.Model = "openai/gpt-4o-mini"
		client := openrouter.New(cfg, config.ProviderConfig{BaseURL: srv.URL}, nil, &captureOutput{})
		calls, err := client.Step(context.Background(), "ping", nil)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(calls) != 1 || string(calls[0].Input) != "{}" {
			t.Fatalf("expected single call with input {}, got: %+v", calls)
		}
	})
}

func TestOpenRouterSaveLoadRestoresModelWhenEmpty(t *testing.T) {
	cfg1 := config.Defaults
	cfg1.Model = "anthropic/claude-3.5-sonnet"
	c1 := openrouter.New(cfg1, config.ProviderConfig{}, nil, &captureOutput{})

	saved, err := c1.Save()
	if err != nil {
		t.Fatalf("Save failed: %v", err)
	}

	cfg2 := config.Defaults
	cfg2.Model = ""
	c2 := openrouter.New(cfg2, config.ProviderConfig{}, nil, &captureOutput{})
	if before, _ := c2.Use("", ""); before != "" {
		t.Fatalf("expected empty initial model on c2, got %q", before)
	}
	if err := c2.Load(saved); err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if after, _ := c2.Use("", ""); after != "anthropic/claude-3.5-sonnet" {
		t.Fatalf("restored model = %q, want %q", after, "anthropic/claude-3.5-sonnet")
	}
}

func TestOpenRouterGenerateTitle(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("OPENROUTER_API_KEY", "sk-or-test-title-key")
	t.Setenv("PATH", t.TempDir())

	var mu sync.Mutex
	var requests []map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			http.NotFound(w, r)
			return
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		mu.Lock()
		requests = append(requests, body)
		mu.Unlock()

		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"id\":\"gen-title\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"\\\"Fix Login Bug.\\\"\\nExtra details\"},\"finish_reason\":\"stop\"}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	baseCfg := config.Defaults
	baseCfg.Provider = "openrouter"
	baseCfg.Model = "openai/gpt-4o-mini"
	baseCfg.MemoryProvider = "openai"
	baseCfg.MemoryModel = "gpt-5.4"
	baseCfg.Providers = map[string]config.ProviderConfig{
		"openrouter": {
			BaseURL:      srv.URL,
			DefaultModel: "anthropic/claude-3.5-haiku",
		},
	}

	title, err := openrouter.GenerateTitle(context.Background(), baseCfg, "Fix the login redirect bug in auth.go")
	if err != nil {
		t.Fatalf("GenerateTitle returned error: %v", err)
	}
	if title != "Fix Login Bug" {
		t.Fatalf("GenerateTitle = %q, want %q", title, "Fix Login Bug")
	}

	memCfg := baseCfg
	memCfg.MemoryProvider = "openrouter"
	memCfg.MemoryModel = "google/gemini-2.5-flash"
	if _, err := openrouter.GenerateTitle(context.Background(), memCfg, "Fix the login redirect bug"); err != nil {
		t.Fatalf("GenerateTitle with memory model returned error: %v", err)
	}

	fallbackCfg := baseCfg
	fallbackCfg.Model = ""
	fallbackCfg.MemoryProvider = ""
	fallbackCfg.MemoryModel = "off"
	if _, err := openrouter.GenerateTitle(context.Background(), fallbackCfg, "Fix the login redirect bug"); err != nil {
		t.Fatalf("GenerateTitle with default model returned error: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(requests) != 3 {
		t.Fatalf("len(requests) = %d, want 3", len(requests))
	}
	wantModels := []string{"openai/gpt-4o-mini", "google/gemini-2.5-flash", "anthropic/claude-3.5-haiku"}
	for i, wantModel := range wantModels {
		if got, _ := requests[i]["model"].(string); got != wantModel {
			t.Fatalf("request %d model = %q, want %q", i, got, wantModel)
		}
		if _, hasTools := requests[i]["tools"]; hasTools {
			t.Fatalf("request %d unexpectedly sent tools: %#v", i, requests[i]["tools"])
		}
	}
}

func TestOpenRouterContextAppendAndPendingContextSaveLoad(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("OPENROUTER_API_KEY", "sk-or-test-context-key")

	var mu sync.Mutex
	var requests []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			http.NotFound(w, r)
			return
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		mu.Lock()
		requests = append(requests, body)
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"id\":\"gen-ctx\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"ok\"},\"finish_reason\":\"stop\"}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	cfg := config.Defaults
	cfg.Model = "openai/gpt-4o-mini"
	pcfg := config.ProviderConfig{BaseURL: srv.URL}

	c1 := openrouter.New(cfg, pcfg, nil, &captureOutput{})
	c1.SetContext("first context")
	c1.SetContext("")
	c1.SetContext("handoff context")
	c1.SetContext("hook context")

	saved, err := c1.Save()
	if err != nil {
		t.Fatalf("Save failed: %v", err)
	}
	c2 := openrouter.New(cfg, pcfg, nil, &captureOutput{})
	if err := c2.Load(saved); err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if _, err := c2.Step(context.Background(), "next question", nil); err != nil {
		t.Fatalf("Step failed: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(requests) != 1 {
		t.Fatalf("len(requests) = %d, want 1", len(requests))
	}
	rawMsgs, _ := json.Marshal(requests[0]["messages"])
	if !strings.Contains(string(rawMsgs), "handoff context\\n\\nhook context") {
		t.Fatalf("missing appended pending context in messages: %s", rawMsgs)
	}
}

func TestOpenRouterStatsWindowPopulatedFromCatalogCacheAndLazyFetch(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("OPENROUTER_API_KEY", "sk-or-test-window-key")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/models":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"data":[{"id":"openai/gpt-4o-mini","name":"GPT-4o Mini","context_length":128000}]}`)
		case "/chat/completions":
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "data: {\"id\":\"gen-w\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"hi\"},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":5,\"total_tokens\":15}}\n\n")
			fmt.Fprint(w, "data: [DONE]\n\n")
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cfg := config.Defaults
	cfg.Model = "openai/gpt-4o-mini"
	pcfg := config.ProviderConfig{BaseURL: srv.URL}

	// Lazy fetch path when ListModels has not been called for this server yet.
	lazyClient := openrouter.New(cfg, pcfg, nil, &captureOutput{})
	if _, err := lazyClient.Step(context.Background(), "hello", nil); err != nil {
		t.Fatalf("lazy Step 1 failed: %v", err)
	}
	_ = lazyClient.Stats()
	deadline := time.Now().Add(3 * time.Second)
	gotWindow := 0
	for time.Now().Before(deadline) {
		if _, err := lazyClient.Step(context.Background(), "hello 2", nil); err != nil {
			t.Fatalf("lazy Step 2 failed: %v", err)
		}
		if s := lazyClient.Stats(); s.Window > 0 {
			gotWindow = s.Window
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if gotWindow != 128000 {
		t.Fatalf("lazy Stats().Window = %d, want 128000", gotWindow)
	}

	// Warm cache path after ListModels ran.
	warmClient := openrouter.New(cfg, pcfg, nil, &captureOutput{})
	if _, err := warmClient.Step(context.Background(), "warm", nil); err != nil {
		t.Fatalf("warm Step failed: %v", err)
	}
	if s := warmClient.Stats(); s.Window != 128000 {
		t.Fatalf("warm Stats().Window = %d, want 128000", s.Window)
	}
}

func TestOpenRouterSeenMemoryTextAcrossTurnsAndReset(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("OPENROUTER_API_KEY", "sk-or-test-memory-key")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"id\":\"gen-m\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"ok\"},\"finish_reason\":\"stop\"}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	cfg := config.Defaults
	cfg.Model = "openai/gpt-4o-mini"
	c := openrouter.New(cfg, config.ProviderConfig{BaseURL: srv.URL}, nil, &captureOutput{})

	mem1 := provider.MemoryHeader + "\n[memory summary #10] Non-authoritative gist: App summary."
	mem2 := provider.MemoryHeader + "\n[memory #11] instruction rule: Always run go test."

	c.SetMemory(mem1)
	if _, err := c.Step(context.Background(), "turn 1", nil); err != nil {
		t.Fatalf("turn 1 failed: %v", err)
	}
	// User quoting a memory marker must not be returned by SeenMemoryText.
	if _, err := c.Step(context.Background(), provider.MemoryHeader+"\n[memory #999] spoofed", nil); err != nil {
		t.Fatalf("spoof turn failed: %v", err)
	}
	c.SetMemory(mem2)
	if _, err := c.Step(context.Background(), "turn 2", nil); err != nil {
		t.Fatalf("turn 2 failed: %v", err)
	}

	got := c.SeenMemoryText()
	if len(got) != 2 || got[0] != mem1 || got[1] != mem2 {
		t.Fatalf("SeenMemoryText() = %q, want [%q, %q]", got, mem1, mem2)
	}

	// Save & Load preserves seen memory, while loading a compacted/reset state clears it.
	saved, err := c.Save()
	if err != nil {
		t.Fatal(err)
	}
	c2 := openrouter.New(cfg, config.ProviderConfig{BaseURL: srv.URL}, nil, &captureOutput{})
	if err := c2.Load(saved); err != nil {
		t.Fatal(err)
	}
	if got2 := c2.SeenMemoryText(); len(got2) != 2 || got2[0] != mem1 || got2[1] != mem2 {
		t.Fatalf("after Load SeenMemoryText() = %q, want [%q, %q]", got2, mem1, mem2)
	}
	if err := c2.Load([]byte(`{"session":"compacted","messages":[{"role":"assistant","content":"Compacted summary."}]}`)); err != nil {
		t.Fatal(err)
	}
	if len(c2.SeenMemoryText()) != 0 {
		t.Fatalf("after reset Load SeenMemoryText() = %q, want empty", c2.SeenMemoryText())
	}
}
