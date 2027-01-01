package test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"kh/internal/backend"
	"kh/internal/config"
	"kh/internal/provider"
	"kh/internal/webui"
)

type fakeBackend struct {
	mu          sync.Mutex
	snap        webui.StateSnapshot
	lastMsg     webui.SendMessageRequest
	cancelled   bool
	approvalID  string
	approvalReq webui.ApprovalDecisionRequest
	compacted   bool
	workers     []webui.WorkerInfo
	catalogs    []provider.ProviderCatalog
	cfg         config.Config
	notes       []webui.MemoryNoteView
	workerLog   string
	stoppedAddr string
	deletedID   string
	files       map[string]string
	providers   []webui.ProviderModuleView
	savedKeys   map[string]string
}

func (f *fakeBackend) GetConfig(context.Context) (webui.ConfigPayload, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return webui.ConfigPayload{Config: f.cfg, Defaults: config.Defaults, Path: "/tmp/config.json"}, nil
}

func (f *fakeBackend) SaveConfig(_ context.Context, cfg config.Config) (webui.ConfigPayload, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cfg = cfg
	return webui.ConfigPayload{Config: f.cfg, Defaults: config.Defaults, Path: "/tmp/config.json"}, nil
}

func (f *fakeBackend) GetDiagnostics(context.Context) webui.DiagnosticsPayload {
	f.mu.Lock()
	defer f.mu.Unlock()
	return webui.DiagnosticsPayload{
		SessionID:          f.snap.SessionID,
		Provider:           f.snap.Provider,
		Model:              f.snap.Model,
		BootstrapAwareness: "(context) 4 tools",
	}
}

func (f *fakeBackend) GetMemory(context.Context, string, string, string) (webui.MemoryOverviewPayload, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return webui.MemoryOverviewPayload{RepoScope: "repo", Notes: f.notes, RepoCount: len(f.notes)}, nil
}

func (f *fakeBackend) AddMemory(_ context.Context, req webui.AddMemoryRequest) (webui.MemoryNoteView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := webui.MemoryNoteView{ID: int64(len(f.notes) + 1), Repo: req.Scope, Kind: req.Kind, Key: req.Key, Text: req.Text, Importance: req.Importance}
	f.notes = append(f.notes, n)
	return n, nil
}

func (f *fakeBackend) ForgetMemory(context.Context, webui.ForgetMemoryRequest) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.notes = nil
	return nil
}

func (f *fakeBackend) SetMemoryImportance(_ context.Context, id int64, importance string) (webui.MemoryNoteView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.notes {
		if f.notes[i].ID == id {
			f.notes[i].Importance = importance
			return f.notes[i], nil
		}
	}
	return webui.MemoryNoteView{ID: id, Importance: importance}, nil
}

func (f *fakeBackend) ListModels(context.Context, bool) []provider.ProviderCatalog {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.catalogs
}

func (f *fakeBackend) Snapshot(context.Context) webui.StateSnapshot {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.snap
}

func (f *fakeBackend) SendMessage(_ context.Context, req webui.SendMessageRequest) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastMsg = req
	return nil
}

func (f *fakeBackend) CancelTurn(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cancelled = true
	return nil
}

func (f *fakeBackend) ResolveApproval(_ context.Context, id string, req webui.ApprovalDecisionRequest) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.approvalID = id
	f.approvalReq = req
	return nil
}

func (f *fakeBackend) UpdateSettings(_ context.Context, req webui.SettingsUpdateRequest) (webui.StateSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if req.Provider != nil {
		f.snap.Provider = *req.Provider
	}
	if req.Model != nil {
		f.snap.Model = *req.Model
	}
	if req.Effort != nil {
		f.snap.Effort = *req.Effort
	}
	if req.Auto != nil {
		f.snap.Auto = *req.Auto
	}
	return f.snap, nil
}

func (f *fakeBackend) Compact(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.compacted = true
	return nil
}

func (f *fakeBackend) ListSessions(context.Context) ([]webui.SessionSummary, error) {
	return []webui.SessionSummary{{ID: f.snap.SessionID, Active: true, Preview: "hello"}}, nil
}

func (f *fakeBackend) NewSession(context.Context) (webui.StateSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.snap.SessionID = "new-session"
	return f.snap, nil
}

func (f *fakeBackend) ResumeSession(_ context.Context, id string) (webui.StateSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.snap.SessionID = id
	return f.snap, nil
}

func (f *fakeBackend) ForkSession(context.Context) (webui.StateSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.snap.SessionID = "forked-session"
	return f.snap, nil
}

func (f *fakeBackend) DeleteSession(_ context.Context, id string) (webui.StateSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deletedID = id
	return f.snap, nil
}

func (f *fakeBackend) ListWorkers(context.Context) ([]webui.WorkerInfo, error) {
	return f.workers, nil
}

func (f *fakeBackend) WorkerLog(context.Context, string) (string, error) {
	return f.workerLog, nil
}

func (f *fakeBackend) StopWorker(_ context.Context, address string, _ string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stoppedAddr = address
	return "stopped " + address, nil
}

func (f *fakeBackend) ResolveLocalFile(_ context.Context, requestedPath string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if resolved, ok := f.files[requestedPath]; ok {
		return resolved, nil
	}
	return "", http.ErrMissingFile
}

func (f *fakeBackend) ListProviders(context.Context) ([]webui.ProviderModuleView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]webui.ProviderModuleView, len(f.providers))
	copy(out, f.providers)
	return out, nil
}

func (f *fakeBackend) SaveProviderKey(_ context.Context, id, key string) (webui.ProviderModuleView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.savedKeys == nil {
		f.savedKeys = make(map[string]string)
	}
	f.savedKeys[id] = key
	for i := range f.providers {
		if f.providers[i].ID == id {
			f.providers[i].AuthStatus = backend.AuthStatus{
				Configured: true,
				Source:     "/tmp/openrouter.key",
				Detail:     "API key configured",
			}
			return f.providers[i], nil
		}
	}
	return webui.ProviderModuleView{
		ID:       id,
		AuthKind: backend.AuthAPIKey,
		AuthStatus: backend.AuthStatus{
			Configured: true,
			Source:     "/tmp/openrouter.key",
			Detail:     "API key configured",
		},
	}, nil
}

func TestServerAPIsAndOriginGuard(t *testing.T) {
	broker := webui.NewBroker()
	fb := &fakeBackend{
		snap: webui.StateSnapshot{
			SessionID: "sess-1",
			Model:     "gpt-6-luna",
			Effort:    "medium",
			Auto:      true,
		},
		workers: []webui.WorkerInfo{{ID: "w1", Name: "helper", Address: "kh:helper", State: "running", Headless: true, HasLog: true}},
		catalogs: []provider.ProviderCatalog{
			{ID: "codex", DisplayName: "OpenAI", Available: true, Models: []provider.ModelInfo{{ID: "gpt-6.2-sol", DisplayName: "GPT-6.2-Sol", Provider: "codex", ContextWindow: 500000}}},
			{ID: "antigravity", DisplayName: "Antigravity", Available: true, Models: []provider.ModelInfo{{ID: "gemini-4-neon-high", DisplayName: "Gemini Neon (High)", Provider: "antigravity"}}},
		},
		workerLog: "worker output line",
	}
	srv := webui.NewServer(fb, broker)
	h := srv.Handler()

	// Embedded SPA index serves cleanly.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "id=\"root\"") {
		t.Fatalf("expected embedded index.html, got %d: %s", rec.Code, rec.Body.String())
	}

	// Cross-origin POST is rejected.
	req := httptest.NewRequest(http.MethodPost, "/api/message", strings.NewReader(`{"text":"hi"}`))
	req.Header.Set("Origin", "https://evil.example")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-origin POST, got %d", rec.Code)
	}

	// Loopback POST succeeds.
	req = httptest.NewRequest(http.MethodPost, "/api/message", strings.NewReader(`{"text":"hello"}`))
	req.Header.Set("Origin", "http://127.0.0.1:4820")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("expected 202 for loopback POST, got %d: %s", rec.Code, rec.Body.String())
	}
	if fb.lastMsg.Text != "hello" {
		t.Fatalf("expected text hello, got %q", fb.lastMsg.Text)
	}

	// Models catalog returns both OpenAI and Antigravity.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/models", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "gpt-6.2-sol") || !strings.Contains(rec.Body.String(), "gemini-4-neon-high") {
		t.Fatalf("models catalog failed: %d %s", rec.Code, rec.Body.String())
	}

	// Settings update (including provider switch).
	req = httptest.NewRequest(http.MethodPost, "/api/settings", strings.NewReader(`{"provider":"antigravity","model":"gemini-4-neon-high","effort":"xhigh","auto":false}`))
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("settings update failed: %d %s", rec.Code, rec.Body.String())
	}
	if fb.snap.Provider != "antigravity" || fb.snap.Model != "gemini-4-neon-high" || fb.snap.Effort != "xhigh" || fb.snap.Auto {
		t.Fatalf("unexpected settings state: %+v", fb.snap)
	}

	// Approval resolution.
	req = httptest.NewRequest(http.MethodPost, "/api/approval/apr-1", strings.NewReader(`{"approved":true,"note":"go ahead"}`))
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || fb.approvalID != "apr-1" || !fb.approvalReq.Approved || fb.approvalReq.Note != "go ahead" {
		t.Fatalf("approval failed: code=%d id=%q req=%+v", rec.Code, fb.approvalID, fb.approvalReq)
	}

	// Worker log and stop endpoints.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/workers/w1/log", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "worker output line") {
		t.Fatalf("worker log failed: %d %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodPost, "/api/workers/w1/stop", strings.NewReader(`{"address":"kh:helper","scope":"subtree"}`))
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || fb.stoppedAddr != "kh:helper" {
		t.Fatalf("worker stop failed: %d addr=%q", rec.Code, fb.stoppedAddr)
	}

	// Session delete endpoint.
	req = httptest.NewRequest(http.MethodDelete, "/api/sessions/sess-old", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || fb.deletedID != "sess-old" {
		t.Fatalf("session delete failed: %d deleted=%q", rec.Code, fb.deletedID)
	}

	// Config GET and PUT.
	req = httptest.NewRequest(http.MethodPut, "/api/config", strings.NewReader(`{"provider":"codex","model":"gpt-6.2-sol","timeout_sec":90,"output_cap":10000,"agents":{"max_live":25,"idle_timeout_sec":30}}`))
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || fb.cfg.Agents.MaxLive != 25 || fb.cfg.TimeoutSec != 90 {
		t.Fatalf("config save failed: %d cfg=%+v", rec.Code, fb.cfg)
	}

	// Diagnostics endpoint.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/diagnostics", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "(context) 4 tools") {
		t.Fatalf("diagnostics failed: %d %s", rec.Code, rec.Body.String())
	}

	// Memory add, list, importance, forget.
	req = httptest.NewRequest(http.MethodPost, "/api/memory", strings.NewReader(`{"scope":"repo","kind":"instruction","key":"style","text":"Always run gofmt","importance":"critical"}`))
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated || len(fb.notes) != 1 {
		t.Fatalf("memory add failed: %d %s", rec.Code, rec.Body.String())
	}
	req = httptest.NewRequest(http.MethodPost, "/api/memory/importance", strings.NewReader(`{"id":1,"importance":"normal"}`))
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || fb.notes[0].Importance != "normal" {
		t.Fatalf("memory importance failed: %d %s", rec.Code, rec.Body.String())
	}
	req = httptest.NewRequest(http.MethodPost, "/api/memory/forget", strings.NewReader(`{"repo":"repo","key":"style"}`))
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || len(fb.notes) != 0 {
		t.Fatalf("memory forget failed: %d", rec.Code)
	}
}

func TestSSEStreamsInitialStateAndLiveDeltas(t *testing.T) {
	broker := webui.NewBroker()
	fb := &fakeBackend{
		snap: webui.StateSnapshot{SessionID: "sess-sse", Model: "gpt-6-luna"},
	}
	srv := webui.NewServer(fb, broker)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	pr, pw := httptest.NewRecorder(), (*bytes.Buffer)(nil)
	_ = pr
	_ = pw

	ts := httptest.NewUnstartedServer(srv.Handler())
	// Use a pipe-based handler test without opening TCP sockets so it works in any sandbox.
	_ = ts

	req := httptest.NewRequest(http.MethodGet, "/api/events", nil).WithContext(ctx)
	w := newStreamRecorder()
	done := make(chan struct{})
	go func() {
		defer close(done)
		srv.Handler().ServeHTTP(w, req)
	}()

	line1 := w.readLine(t)
	if !strings.HasPrefix(line1, "data: ") {
		t.Fatalf("expected SSE data line, got %q", line1)
	}
	var initEv webui.Event
	if err := json.Unmarshal([]byte(strings.TrimPrefix(line1, "data: ")), &initEv); err != nil {
		t.Fatalf("decode init event: %v", err)
	}
	if initEv.Type != "state" {
		t.Fatalf("expected initial state event, got %q", initEv.Type)
	}

	broker.Publish(webui.Event{Type: "assistant_delta", Data: map[string]string{"id": "a-1", "delta": "hi"}})
	line2 := w.readLine(t)
	if !strings.Contains(line2, `"assistant_delta"`) || !strings.Contains(line2, `"hi"`) {
		t.Fatalf("expected live delta event, got %q", line2)
	}

	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("SSE handler did not exit on context cancel")
	}
}

type streamRecorder struct {
	header http.Header
	mu     sync.Mutex
	buf    bytes.Buffer
	ch     chan string
}

func newStreamRecorder() *streamRecorder {
	return &streamRecorder{header: make(http.Header), ch: make(chan string, 16)}
}

func (s *streamRecorder) Header() http.Header { return s.header }
func (s *streamRecorder) WriteHeader(int)     {}
func (s *streamRecorder) Flush()              {}
func (s *streamRecorder) Write(p []byte) (int, error) {
	s.mu.Lock()
	s.buf.Write(p)
	sc := bufio.NewScanner(&s.buf)
	var remaining bytes.Buffer
	raw := s.buf.Bytes()
	for {
		idx := bytes.IndexByte(raw, '\n')
		if idx < 0 {
			remaining.Write(raw)
			break
		}
		line := strings.TrimSpace(string(raw[:idx]))
		raw = raw[idx+1:]
		if line != "" {
			select {
			case s.ch <- line:
			default:
			}
		}
	}
	_ = sc
	s.buf = remaining
	s.mu.Unlock()
	return len(p), nil
}

func (s *streamRecorder) readLine(t *testing.T) string {
	t.Helper()
	select {
	case line := <-s.ch:
		return line
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for SSE line")
		return ""
	}
}

func TestHandleFileServesTextInline(t *testing.T) {
	dir := t.TempDir()
	samples := map[string]string{
		"main.go":   "package main\n\nfunc main() {}\n",
		"go.mod":    "module example.com/demo\n\ngo 1.24\n",
		"README.md": "# Demo\n",
		"Makefile":  "all:\n\techo ok\n",
	}
	files := make(map[string]string, len(samples)+1)
	for name, body := range samples {
		full := filepath.Join(dir, name)
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
		files[name] = full
	}
	htmlPath := filepath.Join(dir, "index.html")
	if err := os.WriteFile(htmlPath, []byte("<!doctype html><h1>hi</h1>"), 0o644); err != nil {
		t.Fatalf("write index.html: %v", err)
	}
	files["index.html"] = htmlPath

	srv := webui.NewServer(&fakeBackend{files: files}, webui.NewBroker())
	h := srv.Handler()

	for name, wantBody := range samples {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/file?path="+url.QueryEscape(name), nil)
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: expected 200, got %d (%s)", name, rec.Code, rec.Body.String())
		}
		if ct := rec.Header().Get("Content-Type"); ct != "text/plain; charset=utf-8" {
			t.Fatalf("%s: expected Content-Type text/plain; charset=utf-8, got %q", name, ct)
		}
		if rec.Body.String() != wantBody {
			t.Fatalf("%s: body mismatch: got %q, want %q", name, rec.Body.String(), wantBody)
		}
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/file?path=index.html", nil)
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("index.html: expected 200, got %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Fatalf("index.html: expected text/html Content-Type, got %q", ct)
	}
}

func TestGetProvidersReturnsModulesAndRedactsSecrets(t *testing.T) {
	const rawSecret = "sk-or-super-secret-value"
	fb := &fakeBackend{
		providers: []webui.ProviderModuleView{
			{
				ID:          "openai",
				DisplayName: "OpenAI",
				Accent:      "#10a37f",
				AuthKind:    backend.AuthOAuth,
				AuthStatus:  backend.AuthStatus{Configured: true, Source: "/tmp/codex.json", Detail: "OAuth credentials configured"},
				Capabilities: backend.Capabilities{
					Models:       true,
					Effort:       true,
					ImportFacets: []backend.Facet{backend.FacetSkills, backend.FacetHooks, backend.FacetRules, backend.FacetMCP},
				},
			},
			{
				ID:          "agy",
				DisplayName: "Antigravity",
				Accent:      "#4285f4",
				AuthKind:    backend.AuthCLI,
				AuthStatus:  backend.AuthStatus{Configured: true, Source: "/usr/local/bin/agy", Detail: "Antigravity CLI available"},
				Capabilities: backend.Capabilities{
					Models:       true,
					Effort:       true,
					ImportFacets: []backend.Facet{backend.FacetSkills, backend.FacetPlugins, backend.FacetHooks, backend.FacetRules, backend.FacetMCP},
				},
			},
			{
				ID:          "openrouter",
				DisplayName: "OpenRouter",
				Accent:      "#6366f1",
				AuthKind:    backend.AuthAPIKey,
				EnvVar:      "OPENROUTER_API_KEY",
				AuthStatus:  backend.AuthStatus{Configured: true, Source: "env:OPENROUTER_API_KEY", Detail: "API key configured"},
				Capabilities: backend.Capabilities{
					Models: true,
				},
			},
			{
				ID:          "local",
				DisplayName: "Local",
				Accent:      "#6b7280",
				AuthKind:    backend.AuthNone,
				AuthStatus:  backend.AuthStatus{Configured: true, Detail: "Local filesystem assets"},
				Capabilities: backend.Capabilities{
					Models:       false,
					ImportFacets: []backend.Facet{backend.FacetSkills, backend.FacetRules, backend.FacetMCP},
				},
			},
		},
		savedKeys: map[string]string{"openrouter": rawSecret},
	}

	srv := webui.NewServer(fb, webui.NewBroker())
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/providers", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/providers: expected 200, got %d (%s)", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if strings.Contains(body, rawSecret) {
		t.Fatalf("GET /api/providers leaked raw secret in response body")
	}

	var resp struct {
		Providers []webui.ProviderModuleView `json:"providers"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode GET /api/providers: %v", err)
	}
	gotIDs := make(map[string]webui.ProviderModuleView, len(resp.Providers))
	for _, p := range resp.Providers {
		gotIDs[p.ID] = p
	}
	for _, want := range []string{"openai", "agy", "openrouter", "local"} {
		mod, ok := gotIDs[want]
		if !ok {
			t.Fatalf("missing provider %q in response: %+v", want, resp.Providers)
		}
		imp := mod.Config.Imports
		if len(imp.Skills) != 0 || len(imp.Plugins) != 0 || len(imp.Hooks) != 0 || len(imp.Rules) != 0 || len(imp.MCP) != 0 {
			t.Fatalf("provider %q expected empty default imports, got %+v", want, imp)
		}
	}
}

func TestPostProviderKeySavesKey(t *testing.T) {
	fb := &fakeBackend{
		providers: []webui.ProviderModuleView{
			{
				ID:          "openrouter",
				DisplayName: "OpenRouter",
				AuthKind:    backend.AuthAPIKey,
				EnvVar:      "OPENROUTER_API_KEY",
				AuthStatus:  backend.AuthStatus{Configured: false},
			},
		},
	}

	srv := webui.NewServer(fb, webui.NewBroker())
	req := httptest.NewRequest(http.MethodPost, "/api/providers/openrouter/key", strings.NewReader(`{"api_key":"sk-or-test"}`))
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/providers/openrouter/key: expected 200, got %d (%s)", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if strings.Contains(body, "sk-or-test") {
		t.Fatalf("POST /api/providers/openrouter/key response leaked raw key: %s", body)
	}
	var view webui.ProviderModuleView
	if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if !view.AuthStatus.Configured {
		t.Fatalf("expected auth_status.configured == true, got %+v", view.AuthStatus)
	}
	if fb.savedKeys["openrouter"] != "sk-or-test" {
		t.Fatalf("expected backend to receive saved key, got %q", fb.savedKeys["openrouter"])
	}
}
