package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"kh/internal/config"
	"kh/internal/ecosystem"
	"kh/internal/pluginhooks"
	"kh/internal/projectconfig"
	"kh/internal/provider"
	"kh/internal/session"
	"kh/internal/webui"
)

type fakeChatProvider struct {
	steps      int
	contexts   []string
	reply      string
	stats      provider.Stats
	modelName  string
	effortName string
}

func (f *fakeChatProvider) Step(ctx context.Context, user string, results []provider.Result) ([]provider.Call, error) {
	f.steps++
	return nil, nil
}

func (f *fakeChatProvider) Save() ([]byte, error) { return []byte(`{}`), nil }
func (f *fakeChatProvider) Load([]byte) error     { return nil }
func (f *fakeChatProvider) Replay(provider.Output) {
}
func (f *fakeChatProvider) Stats() provider.Stats { return f.stats }
func (f *fakeChatProvider) Use(model, effort string) (string, string) {
	if f.modelName == "" {
		f.modelName = "gpt-5"
	}
	if f.effortName == "" {
		f.effortName = "medium"
	}
	return f.modelName, f.effortName
}
func (f *fakeChatProvider) LastResponse() string     { return f.reply }
func (f *fakeChatProvider) LastStepResponse() string { return f.reply }
func (f *fakeChatProvider) SetContext(ctx string)    { f.contexts = append(f.contexts, ctx) }

type fakeChatInput struct {
	lines chan string
}

func (i fakeChatInput) LinesChan() <-chan string { return i.lines }
func (i fakeChatInput) Held() []string           { return nil }
func (i fakeChatInput) Stdout() io.Writer        { return io.Discard }
func (i fakeChatInput) Stderr() io.Writer        { return io.Discard }

type fakeChatUI struct{}

func (fakeChatUI) Reply(string)                                                {}
func (fakeChatUI) Query(string)                                                {}
func (fakeChatUI) Action(string)                                               {}
func (fakeChatUI) Notice(string)                                               {}
func (fakeChatUI) Warning(string)                                              {}
func (fakeChatUI) Statistics(string)                                           {}
func (fakeChatUI) AgentTaskResult(string, string, *string, string, bool)       {}
func (fakeChatUI) StartActivity(string)                                        {}
func (fakeChatUI) SetActivity(string)                                          {}
func (fakeChatUI) StopActivity()                                               {}

func TestChatTurnRunsStopHookOnPeerOriginWithoutContinuation(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	marker := filepath.Join(dir, "stop-payload.jsonl")
	stopScript := `cat >> "` + marker + `"; printf '\n' >> "` + marker + `"; printf '{"hookSpecificOutput":{"additionalContext":"CONTINUE_FROM_STOP"}}'`

	p := &fakeChatProvider{reply: "acknowledged peer update"}
	in := fakeChatInput{lines: make(chan string)}
	close(in.lines)

	c := &chat{
		model:   p,
		backend: "openai",
		id:      "peer-stop-test",
		project: &projectconfig.Config{},
		input:   in,
		ui:      fakeChatUI{},
		hooks: &pluginLifecycle{
			input: pluginhooks.Input{Cwd: dir, SessionID: "peer-stop-test"},
			trusted: []projectconfig.Hook{
				{
					Plugin:     "session-workspace",
					PluginRoot: dir,
					Event:      pluginhooks.Stop,
					Command:    "/bin/sh",
					Args:       []string{"-c", stopScript},
				},
			},
		},
	}

	if err := c.turn(context.Background(), "[from kh:worker] task completed"); err != nil {
		t.Fatalf("turn failed: %v", err)
	}
	if p.steps != 1 {
		t.Fatalf("Step called %d times, want 1 (peer turn must not trigger Stop continuation)", p.steps)
	}
	for _, ctxText := range p.contexts {
		if strings.Contains(ctxText, "CONTINUE_FROM_STOP") {
			t.Fatalf("peer turn unexpectedly staged Stop continuation context: %q", ctxText)
		}
	}
	data, err := os.ReadFile(marker)
	if err != nil {
		t.Fatalf("expected Stop hook to run on peer turn, read marker: %v", err)
	}
	if !strings.Contains(string(data), `"hook_event_name":"Stop"`) {
		t.Fatalf("unexpected Stop hook payload: %s", data)
	}
	if !strings.Contains(string(data), `"stop_hook_active":true`) {
		t.Fatalf("expected stop_hook_active=true on peer turn Stop hook: %s", data)
	}
}

func TestChatTurnArchivesTurnStatsWithoutOnTurnStats(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	id := "turn-stats-archive-test"
	archive, err := session.OpenArchive(id)
	if err != nil {
		t.Fatalf("OpenArchive: %v", err)
	}

	p := &fakeChatProvider{
		reply:      "done",
		modelName:  "gpt-5-mini",
		effortName: "high",
		stats: provider.Stats{
			Attempts:     2,
			Completed:    1,
			UsageReports: 1,
			In:           120,
			Cached:       20,
			Out:          45,
			Think:        10,
			Context:      150,
			Window:       1000,
			TTFT:         50 * time.Millisecond,
		},
	}
	in := fakeChatInput{lines: make(chan string)}
	close(in.lines)

	c := &chat{
		archive:     archive,
		model:       p,
		backend:     "openai",
		id:          id,
		project:     &projectconfig.Config{},
		input:       in,
		ui:          fakeChatUI{},
		onTurnStats: nil,
	}

	if err := c.turn(context.Background(), "hello"); err != nil {
		_ = archive.Close()
		t.Fatalf("turn failed: %v", err)
	}
	if err := archive.Close(); err != nil {
		t.Fatalf("archive.Close: %v", err)
	}

	raw, err := os.ReadFile(filepath.Join(session.Folder(), id+".jsonl"))
	if err != nil {
		t.Fatalf("read archive: %v", err)
	}
	var found *session.TurnStatsRecord
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		if line == "" {
			continue
		}
		var rec session.ArchiveRecord
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatalf("unmarshal archive line: %v", err)
		}
		if rec.Type == "turn_stats" && rec.TurnStats != nil {
			found = rec.TurnStats
		}
	}
	if found == nil {
		t.Fatalf("expected turn_stats record in archive when onTurnStats is nil; raw=%s", raw)
	}
	if found.Provider != "openai" || found.Model != "gpt-5-mini" || found.Effort != "high" {
		t.Fatalf("unexpected model/provider fields: %+v", found)
	}
	if found.InTokens != 120 || found.CachedTokens != 20 || found.OutTokens != 45 || found.ThinkTokens != 10 || found.Attempts != 2 || found.Completed != 1 || found.Timestamp.IsZero() {
		t.Fatalf("unexpected turn_stats metrics: %+v", found)
	}
}

func TestEcosystemConclusionStoppedByRequest(t *testing.T) {
	ctx := context.Background()
	store, err := ecosystem.Open(filepath.Join(t.TempDir(), "eco.db"))
	if err != nil {
		t.Fatalf("ecosystem.Open: %v", err)
	}
	defer store.Close()

	proc, err := ecosystem.CurrentProcess()
	if err != nil {
		t.Fatalf("CurrentProcess: %v", err)
	}
	root, err := store.CreateRoot(ctx, ecosystem.RootOptions{Name: "main", MaxAgents: 4, Process: proc})
	if err != nil {
		t.Fatalf("CreateRoot: %v", err)
	}

	resStop, err := store.Reserve(ctx, root.ID, "worker-stop", "stop task")
	if err != nil {
		t.Fatalf("Reserve worker-stop: %v", err)
	}
	if err := store.BeginLaunch(ctx, resStop.Agent.ID, resStop.Token, proc); err != nil {
		t.Fatalf("BeginLaunch worker-stop: %v", err)
	}
	childStop, err := store.Claim(ctx, resStop.Agent.ID, resStop.Token, proc, ecosystem.PaneInfo{})
	if err != nil {
		t.Fatalf("Claim worker-stop: %v", err)
	}
	if _, err := store.Stop(ctx, root.ID, childStop.ID, false); err != nil {
		t.Fatalf("Stop worker-stop: %v", err)
	}

	ecoStop := &ecosystemRuntime{store: store, self: childStop, process: proc}
	ecoStop.conclusion("pub-stop", &fakeChatProvider{}, context.Canceled)
	gotStop, err := store.Get(ctx, childStop.ID)
	if err != nil {
		t.Fatalf("Get worker-stop: %v", err)
	}
	if gotStop.Conclusion != "Stopped by request" {
		t.Fatalf("stopped conclusion = %q, want %q", gotStop.Conclusion, "Stopped by request")
	}

	resCancel, err := store.Reserve(ctx, root.ID, "worker-cancel", "cancel task")
	if err != nil {
		t.Fatalf("Reserve worker-cancel: %v", err)
	}
	if err := store.BeginLaunch(ctx, resCancel.Agent.ID, resCancel.Token, proc); err != nil {
		t.Fatalf("BeginLaunch worker-cancel: %v", err)
	}
	childCancel, err := store.Claim(ctx, resCancel.Agent.ID, resCancel.Token, proc, ecosystem.PaneInfo{})
	if err != nil {
		t.Fatalf("Claim worker-cancel: %v", err)
	}
	ecoCancel := &ecosystemRuntime{store: store, self: childCancel, process: proc}
	ecoCancel.conclusion("pub-cancel", &fakeChatProvider{}, context.Canceled)
	gotCancel, err := store.Get(ctx, childCancel.ID)
	if err != nil {
		t.Fatalf("Get worker-cancel: %v", err)
	}
	if gotCancel.Conclusion != "Failed: context canceled" {
		t.Fatalf("non-stopped canceled conclusion = %q, want %q", gotCancel.Conclusion, "Failed: context canceled")
	}
}

func TestIsRootSessionIdentity(t *testing.T) {
	if !isRootSessionIdentity(nil) {
		t.Fatal("nil identity should be treated as root")
	}
	if !isRootSessionIdentity(&session.Identity{Role: "main", Name: "main"}) {
		t.Fatal("main identity should be treated as root")
	}
	if isRootSessionIdentity(&session.Identity{Role: "subagent", Name: "worker-1"}) {
		t.Fatal("subagent identity must not be treated as root")
	}
	if isRootSessionIdentity(&session.Identity{Role: "", Parent: "kh:main"}) {
		t.Fatal("identity with non-empty Parent must not be treated as root")
	}

	home := t.TempDir()
	t.Setenv("HOME", home)
	repo := t.TempDir()
	hookPath := filepath.Join(repo, ".agents", "plugins", "demo")
	if err := os.MkdirAll(filepath.Join(hookPath, ".claude-plugin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(hookPath, "hooks"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hookPath, ".claude-plugin", "plugin.json"), []byte(`{"name":"demo"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hookPath, "hooks", "hooks.json"), []byte(`{"hooks":{"SessionStart":[{"hooks":[{"type":"command","command":"true"}]}]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, ".agents", "settings.json"), []byte(`{"enabledPlugins":{"demo":true}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	project, err := projectconfig.LoadWithOptions(repo, projectconfig.LoadOptions{HomeDir: home, SkipHomeAncestors: true})
	if err != nil {
		t.Fatal(err)
	}
	trustPath, err := projectconfig.HookTrustPath()
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range project.Hooks {
		if err := projectconfig.SetHookTrust(trustPath, h.TrustID, true); err != nil {
			t.Fatal(err)
		}
	}

	subagent := &session.Identity{Role: "subagent", Name: "worker", Parent: "kh:main"}
	lifecycle, err := newPluginLifecycle(config.Defaults, project, repo, "child-sess", isRootSessionIdentity(subagent), nil)
	if err != nil {
		t.Fatalf("newPluginLifecycle for subagent returned error: %v", err)
	}
	if lifecycle != nil {
		t.Fatal("expected nil pluginLifecycle (no SessionStart hooks) for subagent identity")
	}
}

func TestFrontendBuildNeeded(t *testing.T) {
	// No web/package.json -> no frontend build needed.
	noWeb := t.TempDir()
	need, err := frontendBuildNeeded(noWeb)
	if err != nil || need {
		t.Fatalf("noWeb: need=%v err=%v, want false, nil", need, err)
	}

	// web/package.json exists but internal/webui/dist/index.html is missing -> build needed.
	repo := t.TempDir()
	pkg := filepath.Join(repo, "web", "package.json")
	srcFile := filepath.Join(repo, "web", "src", "App.tsx")
	distIndex := filepath.Join(repo, "internal", "webui", "dist", "index.html")
	for _, p := range []string{pkg, srcFile} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	need, err = frontendBuildNeeded(repo)
	if err != nil || !need {
		t.Fatalf("missing dist: need=%v err=%v, want true, nil", need, err)
	}

	// dist/index.html newer than web/package.json and web/src/* -> no build needed.
	if err := os.MkdirAll(filepath.Dir(distIndex), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(distIndex, []byte("<html></html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	older := time.Now().Add(-2 * time.Minute)
	newer := time.Now().Add(-1 * time.Minute)
	future := time.Now()
	if err := os.Chtimes(pkg, older, older); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(srcFile, older, older); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(distIndex, newer, newer); err != nil {
		t.Fatal(err)
	}
	need, err = frontendBuildNeeded(repo)
	if err != nil || need {
		t.Fatalf("fresh dist: need=%v err=%v, want false, nil", need, err)
	}

	// Newer web/src file -> build needed.
	if err := os.Chtimes(srcFile, future, future); err != nil {
		t.Fatal(err)
	}
	need, err = frontendBuildNeeded(repo)
	if err != nil || !need {
		t.Fatalf("stale src: need=%v err=%v, want true, nil", need, err)
	}

	// Reset srcFile older, make package.json newer -> build needed.
	if err := os.Chtimes(srcFile, older, older); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(pkg, future, future); err != nil {
		t.Fatal(err)
	}
	need, err = frontendBuildNeeded(repo)
	if err != nil || !need {
		t.Fatalf("stale package.json: need=%v err=%v, want true, nil", need, err)
	}
}

func TestListenLoopbackFallbackWarning(t *testing.T) {
	occupied, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen occupied port: %v", err)
	}
	defer occupied.Close()
	occupiedAddr := occupied.Addr().String()

	var warn bytes.Buffer
	ln, gotAddr, err := listenLoopbackWithDefault("", occupiedAddr, &warn)
	if err != nil {
		t.Fatalf("listenLoopbackWithDefault: %v", err)
	}
	defer ln.Close()

	if gotAddr == occupiedAddr {
		t.Fatalf("expected fallback address distinct from occupied %s", occupiedAddr)
	}
	want := "warning: " + occupiedAddr + " is already in use; serving kh ui on " + gotAddr + " instead"
	if !strings.Contains(warn.String(), want) {
		t.Fatalf("warning = %q, want substring %q", warn.String(), want)
	}
}

type blockingChatProvider struct {
	mu          sync.Mutex
	users       []string
	stepEntered chan struct{}
	releaseStep chan struct{}
	stepOnce    sync.Once
}

func (b *blockingChatProvider) Step(ctx context.Context, user string, results []provider.Result) ([]provider.Call, error) {
	b.mu.Lock()
	b.users = append(b.users, user)
	idx := len(b.users)
	b.mu.Unlock()
	if idx == 1 {
		b.stepOnce.Do(func() {
			if b.stepEntered != nil {
				close(b.stepEntered)
			}
		})
		if b.releaseStep != nil {
			select {
			case <-b.releaseStep:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
	}
	return nil, nil
}

func (b *blockingChatProvider) Save() ([]byte, error) { return []byte(`{}`), nil }
func (b *blockingChatProvider) Load([]byte) error     { return nil }
func (b *blockingChatProvider) Replay(provider.Output) {
}
func (b *blockingChatProvider) Stats() provider.Stats            { return provider.Stats{} }
func (b *blockingChatProvider) Use(string, string) (string, string) { return "gpt-5", "medium" }
func (b *blockingChatProvider) LastResponse() string             { return "ok" }
func (b *blockingChatProvider) LastStepResponse() string         { return "ok" }
func (b *blockingChatProvider) SetContext(string)                {}

func TestDeliverWorkerNotificationQueuedWhileRunning(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	broker := webui.NewBroker()
	ws := newWebChatSession(broker)
	defer ws.Close()

	p := &blockingChatProvider{
		stepEntered: make(chan struct{}),
		releaseStep: make(chan struct{}),
	}
	ws.chat = &chat{
		model:   p,
		backend: "openai",
		id:      "root-sess-1",
		project: &projectconfig.Config{},
		input:   ws,
		ui:      ws,
	}

	if err := ws.Submit(webui.SendMessageRequest{Text: "initial user prompt"}); err != nil {
		t.Fatalf("Submit: %v", err)
	}
	select {
	case <-p.stepEntered:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for initial turn Step")
	}

	note1 := "[from kh:w1] Worker finished task t1"
	note2 := "[from kh:w2] Worker finished task t2"
	if ok := ws.DeliverWorkerNotification(note1); !ok {
		t.Fatal("expected DeliverWorkerNotification to return true while running")
	}
	if ok := ws.DeliverWorkerNotification(note2); !ok {
		t.Fatal("expected second DeliverWorkerNotification to return true while running")
	}

	// Release the initial Step after it has already executed; Runner.Run will not
	// poll s.lines again before returning, so only pendingNotes drain can wake these.
	close(p.releaseStep)

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		p.mu.Lock()
		n := len(p.users)
		p.mu.Unlock()
		if n >= 3 && !ws.IsRunning() {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}

	p.mu.Lock()
	got := append([]string(nil), p.users...)
	p.mu.Unlock()

	if len(got) != 3 {
		t.Fatalf("Step calls = %d (%v), want 3 (initial + 2 queued worker notes)", len(got), got)
	}
	if got[0] != "initial user prompt" || got[1] != note1 || got[2] != note2 {
		t.Fatalf("Step prompts = %v, want [%q, %q, %q]", got, "initial user prompt", note1, note2)
	}
	if ws.IsRunning() {
		t.Fatal("expected session to become idle after draining pendingNotes")
	}
}

func TestAgentTaskResultReturnsFalseForSubagentAndPreservesResultSeq(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	store, err := ecosystem.Open(filepath.Join(t.TempDir(), "eco.db"))
	if err != nil {
		t.Fatalf("ecosystem.Open: %v", err)
	}
	defer store.Close()

	proc, err := ecosystem.CurrentProcess()
	if err != nil {
		t.Fatalf("CurrentProcess: %v", err)
	}
	root, err := store.CreateRoot(ctx, ecosystem.RootOptions{Name: "main", MaxAgents: 4, Process: proc})
	if err != nil {
		t.Fatalf("CreateRoot: %v", err)
	}
	res, err := store.Reserve(ctx, root.ID, "worker-1", "do work")
	if err != nil {
		t.Fatalf("Reserve: %v", err)
	}
	if err := store.BeginLaunch(ctx, res.Agent.ID, res.Token, proc); err != nil {
		t.Fatalf("BeginLaunch: %v", err)
	}
	child, err := store.Claim(ctx, res.Agent.ID, res.Token, proc, ecosystem.PaneInfo{})
	if err != nil {
		t.Fatalf("Claim: %v", err)
	}
	lease, err := store.BeginInitialTask(ctx, child.ID, proc, "do work")
	if err != nil {
		t.Fatalf("BeginInitialTask: %v", err)
	}
	if err := store.FinishTask(ctx, child.ID, proc, lease, "worker finished cleanly", ecosystem.TaskTimings{}); err != nil {
		t.Fatalf("FinishTask: %v", err)
	}

	broker := webui.NewBroker()
	subSess := newWebChatSession(broker)
	defer subSess.Close()
	subSess.chat = &chat{
		model:    &fakeChatProvider{},
		backend:  "openai",
		id:       "sub-sess-1",
		identity: &session.Identity{Role: "subagent", Name: "worker-1", Parent: "kh:" + root.ID},
		project:  &projectconfig.Config{},
		input:    subSess,
		ui:       subSess,
	}

	app := &webApp{
		broker:  broker,
		session: subSess,
	}

	taskStr := "do work"
	if delivered := app.AgentTaskResult("worker-1", lease.ID, &taskStr, "worker finished cleanly", false); delivered {
		t.Fatal("expected AgentTaskResult to return false when viewing a subagent session")
	}

	eco := &ecosystemRuntime{store: store, self: root, process: proc}
	stopResults := eco.startResults(ctx, app)
	defer stopResults()

	// Wait through multiple poller ticks while viewing the subagent session.
	time.Sleep(450 * time.Millisecond)
	if eco.resultSeq != 0 {
		t.Fatalf("resultSeq = %d while viewing subagent, want 0", eco.resultSeq)
	}

	// Switch back to the root manager session and confirm delivery advances resultSeq.
	rootProvider := &blockingChatProvider{}
	rootSess := newWebChatSession(broker)
	defer rootSess.Close()
	rootSess.chat = &chat{
		model:    rootProvider,
		backend:  "openai",
		id:       "root-sess-1",
		identity: &session.Identity{Role: "main", Name: "main"},
		project:  &projectconfig.Config{},
		input:    rootSess,
		ui:       rootSess,
	}
	app.mu.Lock()
	app.session = rootSess
	app.mu.Unlock()

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		rootProvider.mu.Lock()
		n := len(rootProvider.users)
		rootProvider.mu.Unlock()
		if n >= 1 && !rootSess.IsRunning() {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}

	rootProvider.mu.Lock()
	users := append([]string(nil), rootProvider.users...)
	rootProvider.mu.Unlock()
	if len(users) != 1 || !strings.Contains(users[0], "worker finished cleanly") {
		t.Fatalf("expected root session to receive deferred worker conclusion, got %v", users)
	}

	// Stop results poller before reading eco.resultSeq so there is no data race.
	stopResults()
	if eco.resultSeq == 0 {
		t.Fatal("expected eco.resultSeq to advance after root session received result")
	}
}
