package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"kh/internal/backend"
	"kh/internal/config"
	"kh/internal/memory"
	"kh/internal/projectconfig"
	"kh/internal/provider"
	"kh/internal/session"
	"kh/internal/visual"
	"kh/internal/webui"
)

func runUICommand(ctx context.Context, cfg, fromFile config.Config, resumeLatest bool, sessionID string, args []string) error {
	fs := flag.NewFlagSet("ui", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	addr := fs.String("addr", "", "listen address (default 127.0.0.1:4820, falling back to an available loopback port)")
	noOpen := fs.Bool("no-open", false, "do not automatically open the browser")
	uiResume := fs.Bool("r", resumeLatest, "resume the latest session")
	uiSession := fs.String("s", sessionID, "resume a session by id")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *uiResume && *uiSession == "" {
		latest, err := session.Latest()
		if err == nil {
			*uiSession = latest
		}
	}

	// Headless UI-first mode: root and all spawned descendants run workers
	// headlessly without requiring tmux.
	_ = os.Setenv("KH_HEADLESS_WORKERS", "1")
	_ = os.Unsetenv("TMUX")
	_ = os.Unsetenv("TMUX_PANE")

	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	app, err := newWebApp(ctx, cfg, fromFile, *uiSession)
	if err != nil {
		return err
	}
	defer app.Close()

	ln, actualAddr, err := listenLoopback(*addr)
	if err != nil {
		return err
	}
	serverCtx, cancelServer := context.WithCancel(context.Background())
	defer cancelServer()

	srv := webui.NewServer(app, app.broker)
	httpServer := &http.Server{
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return serverCtx },
	}

	url := "http://" + actualAddr
	fmt.Fprintf(os.Stderr, "kh UI listening at %s (workspace: %s)\n", url, app.cwd)
	if !*noOpen {
		openBrowser(url)
	}

	errCh := make(chan error, 1)
	go func() {
		if err := httpServer.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	var binaryChanged <-chan struct{}
	if os.Getenv("KH_UI_AUTO_RELOAD") != "0" && app.exePath != "" && app.startupFP != "" {
		binaryChanged = watchBinary(ctx, app.exePath, app.startupFP)
	}

	shutdownHTTP := func() {
		cancelServer()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = httpServer.Shutdown(shutdownCtx)
	}

	for {
		select {
		case <-ctx.Done():
			shutdownHTTP()
			return nil
		case err := <-errCh:
			return err
		case _, ok := <-binaryChanged:
			if !ok {
				binaryChanged = nil
				continue
			}
			if err := app.WaitIdle(ctx); err != nil {
				shutdownHTTP()
				return nil
			}
			sessionID := app.ActiveSessionID()
			shutdownHTTP()
			app.Close()

			argv0 := "kh"
			if len(os.Args) > 0 && os.Args[0] != "" {
				argv0 = os.Args[0]
			}
			nextArgs := uiRestartArgs(argv0, actualAddr, sessionID)
			env := withEnv(os.Environ(), "KH_AUTO_REBUILD", "0")
			fmt.Fprintf(os.Stderr, "kh UI detected new build; restarting on %s\n", actualAddr)
			return syscall.Exec(app.exePath, nextArgs, env)
		}
	}
}

func listenLoopback(requested string) (net.Listener, string, error) {
	return listenLoopbackWithDefault(requested, "127.0.0.1:4820", os.Stderr)
}

func listenLoopbackWithDefault(requested, defaultAddr string, warn io.Writer) (net.Listener, string, error) {
	if requested != "" {
		ln, err := net.Listen("tcp", requested)
		if err != nil {
			return nil, "", fmt.Errorf("listen %s: %w", requested, err)
		}
		return ln, ln.Addr().String(), nil
	}
	if ln, err := net.Listen("tcp", defaultAddr); err == nil {
		return ln, ln.Addr().String(), nil
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, "", fmt.Errorf("listen loopback: %w", err)
	}
	addr := ln.Addr().String()
	if warn != nil {
		fmt.Fprintf(warn, "warning: %s is already in use; serving kh ui on %s instead\n", defaultAddr, addr)
	}
	return ln, addr, nil
}

func openBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "linux":
		cmd = exec.Command("xdg-open", url)
	default:
		return
	}
	_ = cmd.Start()
}

type webApp struct {
	mu              sync.Mutex
	closeOnce       sync.Once
	broker          *webui.Broker
	baseCfg         config.Config
	fromFile        config.Config
	exePath         string
	startupFP       string
	buildID         string
	cwd             string
	repoScope       string
	owner           string
	gitBranch       string
	db              *memory.Store
	eco             *ecosystemRuntime
	visualManager   *visual.Manager
	foundation      projectconfig.FoundationSnapshot
	foundationCache map[string]projectconfig.FoundationSnapshot
	session         *webChatSession
	stopWorkers     func()
	workers         []webui.WorkerInfo
	catalogMu       sync.Mutex
	catalogs        []provider.ProviderCatalog
	catalogAt       time.Time
}

func newWebApp(ctx context.Context, cfg, fromFile config.Config, initialSessionID string) (*webApp, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	db, err := memory.Open(memory.Path())
	if err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			_ = db.Close()
		}
	}()

	resuming := initialSessionID != ""
	id := initialSessionID
	if id == "" {
		id = session.New()
	}
	eco, err := startEcosystem(ctx, cfg, id, resuming)
	if err != nil {
		return nil, err
	}
	defer func() {
		if !ok {
			_ = eco.store.Close()
		}
	}()

	visualRoot, err := eco.store.Get(ctx, eco.self.EcosystemID)
	if err != nil {
		return nil, err
	}
	visualManager, err := visual.New(visual.Options{Owner: visualRoot.Process})
	if err != nil {
		return nil, err
	}
	defer func() {
		if !ok {
			_ = visualManager.Close()
		}
	}()

	homeDir, _ := os.UserHomeDir()
	_ = autoTrustSelectedImports(ctx, cfg, homeDir)

	foundation, err := resolveProjectFoundation(ctx, cfg, cwd)
	if err != nil {
		return nil, err
	}
	foundationCache := map[string]projectconfig.FoundationSnapshot{
		foundationCacheKey(cfg, cwd, homeDir): foundation,
	}

	exePath := resolvedExecutable()
	startupFP, fpErr := binaryFingerprint(exePath)
	buildID := startupFP
	if fpErr != nil || buildID == "" {
		buildID = fmt.Sprintf("startup-%d", time.Now().UnixNano())
	}

	app := &webApp{
		broker:          webui.NewBroker(),
		baseCfg:         cfg,
		fromFile:        fromFile,
		exePath:         exePath,
		startupFP:       startupFP,
		buildID:         buildID,
		cwd:             cwd,
		repoScope:       memory.RepoScope(cwd),
		owner:           memory.Owner(cwd),
		gitBranch:       detectGitBranch(cwd),
		db:              db,
		eco:             eco,
		visualManager:   visualManager,
		foundation:      foundation,
		foundationCache: foundationCache,
	}

	sess, err := app.openSession(ctx, id, resuming)
	if err != nil {
		return nil, err
	}
	app.session = sess
	if srv, srvErr := startHeadlessPeerReceiver(app.eco.self.ID, app.eco.process, app.DeliverPeerMessage); srvErr == nil {
		app.eco.headlessInput = srv
	}
	if initialWorkers, err := app.ListWorkers(ctx); err == nil {
		app.workers = initialWorkers
	}
	app.eco.stopResults = app.eco.startResults(ctx, app)
	app.stopWorkers = app.startWorkerPoller(ctx)
	// Warm OpenAI + Antigravity model catalogs asynchronously so the picker opens instantly.
	go func() {
		warmCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		_ = app.ListModels(warmCtx, true)
	}()
	ok = true
	return app, nil
}

func (a *webApp) Close() {
	a.closeOnce.Do(func() {
		a.mu.Lock()
		stopWorkers := a.stopWorkers
		a.stopWorkers = nil
		sess := a.session
		a.session = nil
		a.mu.Unlock()

		if stopWorkers != nil {
			stopWorkers()
		}
		if a.eco != nil && a.eco.headlessInput != nil {
			a.eco.headlessInput.Close()
			a.eco.headlessInput = nil
		}
		if a.eco != nil && a.eco.stopResults != nil {
			a.eco.stopResults()
		}
		if sess != nil {
			sess.Close()
		}
		if a.visualManager != nil {
			_ = a.visualManager.Close()
		}
		if a.eco != nil && a.eco.store != nil {
			_ = a.eco.store.Close()
		}
		if a.db != nil {
			_ = a.db.Close()
		}
	})
}

func (a *webApp) IsBusy() bool {
	sess := a.currentSession()
	return sess != nil && sess.IsRunning()
}

func (a *webApp) WaitIdle(ctx context.Context) error {
	for {
		sess := a.currentSession()
		if sess == nil {
			return nil
		}
		done := sess.activeTurnDone()
		if done == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-done:
		}
	}
}

func (a *webApp) ActiveSessionID() string {
	sess := a.currentSession()
	if sess == nil || sess.chat == nil {
		return ""
	}
	return sess.chat.id
}

// AgentTaskResult forwards asynchronous worker conclusions to the active manager
// session without dumping worker transcripts into the main chat timeline.
// Returns true when delivered or queued to an active root manager session.
func (a *webApp) AgentTaskResult(name, taskID string, task *string, conclusion string, truncated bool) bool {
	a.publishSessions()
	a.mu.Lock()
	sess := a.session
	a.mu.Unlock()
	if sess != nil && sess.chat != nil && isRootSessionIdentity(sess.chat.identity) {
		return sess.deliverAgentTaskResult(name, taskID, task, conclusion, truncated)
	}
	return false
}

// DeliverPeerMessage routes direct mid-task `agents send` messages addressed to
// the root Web UI manager into the active manager session.
func (a *webApp) DeliverPeerMessage(msg string) {
	a.mu.Lock()
	sess := a.session
	a.mu.Unlock()
	if sess != nil && sess.chat != nil && isRootSessionIdentity(sess.chat.identity) {
		sess.DeliverWorkerNotification(msg)
	}
}

func (a *webApp) startWorkerPoller(ctx context.Context) func() {
	pctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		var lastJSON string
		tick := time.NewTicker(1 * time.Second)
		defer tick.Stop()
		poll := func() {
			workers, err := a.ListWorkers(pctx)
			if err != nil {
				return
			}
			b, _ := json.Marshal(workers)
			cur := string(b)
			if cur != lastJSON {
				lastJSON = cur
				a.mu.Lock()
				a.workers = workers
				a.mu.Unlock()
				a.broker.Publish(webui.Event{Type: "workers", Data: workers})
				a.publishSessions()
			}
		}
		poll()
		for {
			select {
			case <-pctx.Done():
				return
			case <-tick.C:
				poll()
			}
		}
	}()
	var once sync.Once
	return func() { once.Do(func() { cancel(); <-done }) }
}

func foundationCacheKey(cfg config.Config, cwd, homeDir string) string {
	b, _ := json.Marshal(struct {
		Cwd       string                           `json:"cwd"`
		HomeDir   string                           `json:"home_dir"`
		Providers map[string]config.ProviderConfig `json:"providers"`
	}{
		Cwd:       cwd,
		HomeDir:   homeDir,
		Providers: cfg.Providers,
	})
	return string(b)
}

func (a *webApp) resolveFoundation(ctx context.Context, cfg config.Config) (projectconfig.FoundationSnapshot, error) {
	homeDir, _ := os.UserHomeDir()
	key := foundationCacheKey(cfg, a.cwd, homeDir)
	a.mu.Lock()
	if a.foundationCache != nil {
		if snap, ok := a.foundationCache[key]; ok {
			a.foundation = snap
			a.mu.Unlock()
			return snap, nil
		}
	}
	a.mu.Unlock()

	snap, err := resolveProjectFoundation(ctx, cfg, a.cwd)
	if err != nil {
		return projectconfig.FoundationSnapshot{}, err
	}
	a.mu.Lock()
	if a.foundationCache == nil {
		a.foundationCache = make(map[string]projectconfig.FoundationSnapshot)
	}
	a.foundationCache[key] = snap
	a.foundation = snap
	a.mu.Unlock()
	return snap, nil
}

func (a *webApp) currentSession() *webChatSession {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.session
}

func (a *webApp) Snapshot(ctx context.Context) webui.StateSnapshot {
	a.mu.Lock()
	sess := a.session
	baseProvider := a.baseCfg.Provider
	workers := make([]webui.WorkerInfo, len(a.workers))
	copy(workers, a.workers)
	a.mu.Unlock()
	if sess == nil {
		snap := webui.StateSnapshot{
			BuildID:          a.buildID,
			Cwd:              a.cwd,
			Repo:             a.repoScope,
			GitBranch:        a.gitBranch,
			Provider:         backend.Normalize(baseProvider),
			Timeline:         []webui.TimelineItem{},
			PendingApprovals: []webui.ApprovalPrompt{},
			Workers:          workers,
		}
		if mod, ok := backend.Get(snap.Provider); ok {
			snap.ProviderCapabilities = mod.Capabilities
		}
		return snap
	}
	snap := sess.Snapshot()
	snap.BuildID = a.buildID
	snap.Workers = workers
	return snap
}

func (a *webApp) SendMessage(ctx context.Context, req webui.SendMessageRequest) error {
	text := strings.TrimSpace(req.Text)
	if text == "" && req.ImageDataURL == "" {
		return fmt.Errorf("message text or image is required")
	}
	sess := a.currentSession()
	if sess == nil {
		return fmt.Errorf("no active session")
	}
	// Handle UI-aware session slash commands when idle.
	singleLine := !strings.ContainsAny(text, "\r\n") && req.ImageDataURL == ""
	if singleLine && !sess.IsRunning() {
		switch text {
		case "/new":
			_, err := a.NewSession(ctx)
			return err
		case "/fork":
			_, err := a.ForkSession(ctx)
			return err
		case "/compact":
			return a.Compact(ctx)
		}
	}
	return sess.Submit(req)
}

func (a *webApp) CancelTurn(ctx context.Context) error {
	sess := a.currentSession()
	if sess == nil {
		return fmt.Errorf("no active session")
	}
	return sess.CancelTurn()
}

func (a *webApp) ResolveApproval(ctx context.Context, id string, req webui.ApprovalDecisionRequest) error {
	sess := a.currentSession()
	if sess == nil {
		return fmt.Errorf("no active session")
	}
	return sess.ResolveApproval(id, req)
}

func (a *webApp) Compact(ctx context.Context) error {
	sess := a.currentSession()
	if sess == nil {
		return fmt.Errorf("no active session")
	}
	return sess.StartCompact()
}

func (a *webApp) ListWorkers(ctx context.Context) ([]webui.WorkerInfo, error) {
	if a.eco == nil {
		return nil, nil
	}
	_ = a.eco.reconcile(ctx)
	agents, err := a.eco.store.List(ctx, a.eco.self.EcosystemID)
	if err != nil {
		return nil, err
	}
	out := make([]webui.WorkerInfo, 0, len(agents))
	for _, ag := range agents {
		hasLog := false
		if logPath, err := headlessLogPath(ag.ID); err == nil {
			if _, err := os.Stat(logPath); err == nil {
				hasLog = true
			}
		}
		out = append(out, webui.WorkerInfo{
			ID:          ag.ID,
			Name:        ag.Name,
			Address:     ag.Address,
			Role:        string(ag.Role),
			State:       string(ag.State),
			ParentID:    ag.ParentID,
			TaskSummary: ag.Task,
			Conclusion:  ag.Conclusion,
			Headless:    isHeadlessPane(ag.Pane.PaneID),
			HasLog:      hasLog,
			CreatedAt:   ag.Created,
			Heartbeat:   ag.Heartbeat,
		})
	}
	return out, nil
}

func (a *webApp) WorkerLog(ctx context.Context, id string) (string, error) {
	if id == "" || strings.ContainsAny(id, "/\\.") {
		return "", fmt.Errorf("invalid worker id")
	}
	logPath, err := headlessLogPath(id)
	if err != nil {
		return "", err
	}
	b, err := os.ReadFile(logPath)
	if err != nil {
		return "", err
	}
	const maxLogBytes = 256 << 10
	if len(b) > maxLogBytes {
		b = b[len(b)-maxLogBytes:]
	}
	return string(b), nil
}

func (a *webApp) StopWorker(ctx context.Context, address string, scope string) (string, error) {
	if a.eco == nil {
		return "", fmt.Errorf("ecosystem inactive")
	}
	msg, err := a.eco.stop(ctx, address, scope)
	if workers, listErr := a.ListWorkers(ctx); listErr == nil {
		a.mu.Lock()
		a.workers = workers
		a.mu.Unlock()
		a.broker.Publish(webui.Event{Type: "workers", Data: workers})
	}
	return msg, err
}

func randomShortID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func detectGitBranch(cwd string) string {
	cmd := exec.Command("git", "rev-parse", "--abbrev-ref", "HEAD")
	cmd.Dir = cwd
	b, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func validReasoningEffort(e string) bool {
	switch strings.ToLower(strings.TrimSpace(e)) {
	case "none", "low", "medium", "high", "xhigh", "max", "ultra", "persistent":
		return true
	default:
		return false
	}
}

func previewLine(text string, maxRunes int) string {
	text = strings.Join(strings.Fields(text), " ")
	runes := []rune(text)
	if len(runes) <= maxRunes {
		return text
	}
	return string(runes[:maxRunes-1]) + "…"
}
