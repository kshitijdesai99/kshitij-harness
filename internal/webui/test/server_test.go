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
