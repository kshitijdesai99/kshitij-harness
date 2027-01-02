package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

	"kh/internal/backend"
	"kh/internal/config"
	"kh/internal/hybrid"
	"kh/internal/image"
	"kh/internal/learn"
	"kh/internal/memory"
	"kh/internal/projectconfig"
	"kh/internal/provider"
	"kh/internal/session"
	"kh/internal/tools"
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

func isRootSessionIdentity(identity *session.Identity) bool {
	return identity == nil || (identity.Role != "subagent" && identity.Parent == "")
}

func (a *webApp) openSession(ctx context.Context, id string, resuming bool) (*webChatSession, error) {
	a.mu.Lock()
	cfg, initial := a.baseCfg, a.session == nil
	a.mu.Unlock()
	cfg.Provider = backend.Normalize(cfg.Provider)

	var saved session.Record
	if resuming {
		b, err := session.Load(id)
		if err != nil {
			return nil, err
		}
		saved, err = session.Decode(b)
		if err != nil {
			return nil, err
		}
		if savedProvider := backend.Normalize(saved.Provider); savedProvider != cfg.Provider {
			cfg.Provider = savedProvider
			cfg.Model, cfg.Effort = config.Defaults.Model, config.Defaults.Effort
			if savedProvider != "openai" {
				cfg.Model = "" // let the adapter choose its default
			}
			initial = false
		}
	} else {
		saved.Identity = session.NewIdentity("", a.eco.self.Name)
	}

	// Launch flags apply to the initial chat. Later switches follow shared
	// settings only when they belong to the destination provider.
	seen := a.fromFile
	applySettings := false
	if latest, err := config.Load(); err == nil {
		seen = latest
		cfg.Auto = latest.Auto
		cfg.MemoryHybrid = latest.MemoryHybrid
		cfg.MemoryProvider = latest.MemoryProvider
		cfg.Providers = latest.Providers
		if backend.Normalize(latest.Provider) == cfg.Provider {
			if !initial {
				cfg.Model, cfg.Effort = latest.Model, latest.Effort
			}
			applySettings = true
		}
	}

	foundation, err := a.resolveFoundation(ctx, cfg)
	if err != nil {
		return nil, err
	}

	ws := newWebChatSession(a.broker)
	ws.cwd = a.cwd
	ws.repo = a.repoScope
	ws.gitBranch = a.gitBranch

	memoryActive := startMemory(ctx, a.db, cfg, func(msg string) {
		ws.Notice("(memory) " + msg)
	})
	var learner *learn.Learner
	if cfg.MemoryModel != "off" && a.eco.self.ParentID == "" {
		learner = learn.New(a.db, a.repoScope, a.owner, hookModel(cfg), cfg.SummaryMaxTokens*4)
	}

	var imageGen provider.ImageGenerator
	policy := tools.NewApprovalPolicy(cfg.Auto)
	ts := []tools.Tool{
		tools.BashWithPolicy(cfg, ws, policy),
		tools.EditWithOutput(ws.Action),
		tools.Memory(a.db, a.repoScope, a.owner),
		tools.ViewImage(ws.Action),
		tools.GenerateImage(a.cwd, nil, func(ctx context.Context, req provider.ImageGenRequest) (provider.ImageGenResult, error) {
			if imageGen == nil {
				return provider.ImageGenResult{}, fmt.Errorf("active provider does not support native image generation")
			}
			return imageGen.GenerateImage(ctx, req)
		}),
		delegateTool(cfg, nil, policy, ws),
		agentTool(cfg, nil, policy, ws),
		tools.Visual(a.visualManager, cfg, ws, policy),
	}
	project := foundation.Config
	ts = append(ts, project.Tools()...)

	mcpTools, closeMCP, connectors, err := projectTools(ctx, project, ws, policy, func(string) {})
	if err != nil {
		closeMCP()
		if learner != nil {
			learner.Close(2 * time.Second)
		}
		return nil, err
	}
	ts = append(ts, mcpTools...)

	homeDir, _ := os.UserHomeDir()
	_ = autoTrustSelectedImports(ctx, cfg, homeDir)

	// Hold startup actions until any saved history has been hydrated.
	var startupHookActions []string
	isRoot := isRootSessionIdentity(saved.Identity)
	hooks, err := newPluginLifecycle(cfg, project, a.cwd, id, isRoot, ws.Warning)
	if err != nil {
		closeMCP()
		if learner != nil {
			learner.Close(2 * time.Second)
		}
		return nil, err
	}
	if hooks != nil {
		hooks.action = func(text string) { startupHookActions = append(startupHookActions, text) }
		if resuming {
			hooks.input.Source = "resume"
		}
		hooks.pending = hooks.run(ctx, "SessionStart", "", "", nil, false)
		ts = pluginTools(hooks, ts, ws, policy)
	}

	var hostedWeb provider.OnDemandWebSearch
	boot, err := bootstrapSession(ctx, cfg, project, a.cwd, ts, ws, &imageGen, &hostedWeb)
	if err != nil {
		if hooks != nil {
			hooks.end()
		}
		closeMCP()
		if learner != nil {
			learner.Close(2 * time.Second)
		}
		return nil, err
	}
	registry, exposed, dispatch, chatConfig, p := boot.registry, boot.exposed, boot.dispatch, boot.chatConfig, boot.provider
	bootstrap := newBootstrapDiagnostic(cfg.System, chatConfig.System, project.Prompt, exposed, boot.totalTools)
	if warning := bootstrap.warning(); warning != "" {
		ws.Warning(warning)
	}

	if resuming {
		if err := p.Load(saved.State); err != nil {
			if hooks != nil {
				hooks.end()
			}
			closeMCP()
			if learner != nil {
				learner.Close(2 * time.Second)
			}
			return nil, err
		}
		// Some checkpoints also restore a historical model and effort.
		if applySettings {
			p.Use(cfg.Model, cfg.Effort)
		}
		ws.hydrateFromHistory(id, p)
	}
	if hooks != nil {
		for _, text := range startupHookActions {
			ws.Action(text)
		}
		hooks.action = ws.Action
	}

	archive, err := session.OpenArchive(id)
	if err != nil {
		if hooks != nil {
			hooks.end()
		}
		closeMCP()
		if learner != nil {
			learner.Close(2 * time.Second)
		}
		return nil, err
	}
	archiveOrigin := "new"
	if resuming {
		archiveOrigin = "resume"
	}
	if err := archive.Append(session.ArchiveRecord{Event: provider.Event{Type: "session_start"}, Origin: archiveOrigin}); err != nil {
		_ = archive.Close()
		if hooks != nil {
			hooks.end()
		}
		closeMCP()
		if learner != nil {
			learner.Close(2 * time.Second)
		}
		return nil, err
	}
	if observed, ok := p.(provider.EventObserver); ok {
		observed.SetEventObserver(func(ev provider.Event) error {
			ws.handleProviderEvent(ev)
			return archive.Append(session.ArchiveRecord{Event: ev})
		})
	}
	exportModel(p, cfg.Provider)

	c := &chat{
		hooks:          hooks,
		archive:        archive,
		model:          p,
		backend:        cfg.Provider,
		id:             id,
		repo:           a.repoScope,
		project:        project,
		connectors:     connectors,
		identity:       saved.Identity,
		memory:         a.db,
		memoryActive:   memoryActive,
		learn:          learner,
		input:          ws,
		ui:             ws,
		tools:          dispatch,
		bootstrap:      bootstrap,
		logicalCall:    registry.LogicalCall,
		seen:           seen,
		policy:         policy,
		noSignalCancel: true,
		onTurnEvent:    ws.handleTurnEvent,
		onTurnStats:    ws.handleTurnStats,
		onMemoryRecall: ws.handleMemoryRecall,
		budget: memory.Budget{
			SummaryChars:    cfg.SummaryMaxTokens * 4,
			MaxNotes:        cfg.MemoryMaxNotes,
			CriticalChars:   cfg.CriticalMemoryChars(),
			TopInstructions: cfg.TopInstructions,
			TopGotchas:      cfg.TopGotchas,
			TopKnowledge:    cfg.TopKnowledge,
			TotalChars:      cfg.MemoryMaxTokens * 4,
		},
	}
	if err := c.snapshotFork(); err != nil {
		_ = archive.Close()
		if hooks != nil {
			hooks.end()
		}
		closeMCP()
		if learner != nil {
			learner.Close(2 * time.Second)
		}
		return nil, err
	}

	ws.chat = c
	ws.closeMCP = closeMCP
	ws.baseTools = ts
	ws.exposedTools = exposed
	ws.chatConfig = chatConfig
	ws.hostedWebSlot = &hostedWeb
	ws.imageGenSlot = &imageGen
	ws.sessionTitle = session.LoadMeta(id).Title
	ws.titleRequested = ws.sessionTitle != ""
	ws.onFirstUserMessage = a.triggerTitleGeneration
	ws.onTurnFinished = a.publishSessions
	_ = os.Setenv("KH_PARENT_SESSION_ID", id)
	return ws, nil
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

func catalogCacheTTL(catalogs []provider.ProviderCatalog) time.Duration {
	for _, cat := range catalogs {
		if !cat.Available || cat.Error != "" {
			return 15 * time.Second
		}
	}
	return 5 * time.Minute
}

func (a *webApp) ListModels(ctx context.Context, refresh bool) []provider.ProviderCatalog {
	a.catalogMu.Lock()
	if !refresh && len(a.catalogs) > 0 && time.Since(a.catalogAt) < catalogCacheTTL(a.catalogs) {
		out := append([]provider.ProviderCatalog(nil), a.catalogs...)
		a.catalogMu.Unlock()
		return out
	}
	a.catalogMu.Unlock()

	cfg, err := config.Load()
	if err != nil {
		a.mu.Lock()
		cfg = a.baseCfg
		a.mu.Unlock()
	}
	fresh := backend.CatalogsWithConfig(ctx, cfg)
	a.catalogMu.Lock()
	a.catalogs = fresh
	a.catalogAt = time.Now()
	out := append([]provider.ProviderCatalog(nil), fresh...)
	a.catalogMu.Unlock()
	return out
}

func (a *webApp) buildProviderModuleView(ctx context.Context, mod backend.ProviderModule, cfg config.Config) webui.ProviderModuleView {
	pcfg := cfg.ProviderSettings(mod.ID, mod.Aliases...)
	var auth backend.AuthStatus
	if mod.AuthStatus != nil {
		auth = mod.AuthStatus(ctx, pcfg)
	}
	var inv backend.EcosystemInventory
	if mod.Discover != nil {
		homeDir, _ := os.UserHomeDir()
		if discovered, err := mod.Discover(ctx, homeDir); err == nil {
			inv = discovered
		}
	}
	return webui.ProviderModuleView{
		ID:           mod.ID,
		DisplayName:  mod.DisplayName,
		Accent:       mod.Accent,
		AuthKind:     mod.AuthKind,
		EnvVar:       mod.EnvVar,
		AuthStatus:   auth,
		Capabilities: mod.Capabilities,
		Config:       pcfg,
		Inventory:    inv,
	}
}

func (a *webApp) ListProviders(ctx context.Context) ([]webui.ProviderModuleView, error) {
	cfg, err := config.Load()
	if err != nil {
		a.mu.Lock()
		cfg = a.baseCfg
		a.mu.Unlock()
	}
	modules := backend.List()
	out := make([]webui.ProviderModuleView, 0, len(modules))
	for _, mod := range modules {
		out = append(out, a.buildProviderModuleView(ctx, mod, cfg))
	}
	return out, nil
}

func (a *webApp) SaveProviderKey(ctx context.Context, id, key string) (webui.ProviderModuleView, error) {
	mod, ok := backend.Get(id)
	if !ok {
		return webui.ProviderModuleView{}, fmt.Errorf("unsupported provider %q", id)
	}
	if mod.SaveAPIKey == nil {
		return webui.ProviderModuleView{}, fmt.Errorf("provider %q does not support API key configuration", mod.ID)
	}
	if strings.TrimSpace(key) == "" {
		return webui.ProviderModuleView{}, fmt.Errorf("API key is required")
	}
	if err := mod.SaveAPIKey(key); err != nil {
		return webui.ProviderModuleView{}, fmt.Errorf("save API key for %s: %w", mod.ID, err)
	}
	a.catalogMu.Lock()
	a.catalogAt = time.Time{}
	a.catalogMu.Unlock()

	cfg, err := config.Load()
	if err != nil {
		a.mu.Lock()
		cfg = a.baseCfg
		a.mu.Unlock()
	}
	return a.buildProviderModuleView(ctx, mod, cfg), nil
}

func (a *webApp) GetConfig(ctx context.Context) (webui.ConfigPayload, error) {
	cfg, err := config.Load()
	if err != nil {
		return webui.ConfigPayload{}, err
	}
	cfg.Provider = backend.Normalize(cfg.Provider)
	return webui.ConfigPayload{
		Config:   cfg,
		Defaults: config.Defaults,
		Path:     config.Path(),
	}, nil
}

func (a *webApp) SaveConfig(ctx context.Context, cfg config.Config) (webui.ConfigPayload, error) {
	cfg.Provider = backend.Normalize(cfg.Provider)
	if cfg.Provider == "" {
		cfg.Provider = backend.Normalize(config.Defaults.Provider)
	}
	mod, ok := backend.Get(cfg.Provider)
	if !ok || !mod.Capabilities.Models {
		return webui.ConfigPayload{}, fmt.Errorf("unsupported provider %q", cfg.Provider)
	}
	cfg.Provider = mod.ID
	mp := strings.TrimSpace(cfg.MemoryProvider)
	cfg.MemoryProvider = mp
	if mp != "" {
		mmod, ok := backend.Get(mp)
		if !ok || !mmod.Capabilities.Models {
			return webui.ConfigPayload{}, fmt.Errorf("unsupported memory provider %q", cfg.MemoryProvider)
		}
		cfg.MemoryProvider = mmod.ID
	}
	if cfg.Effort != "" && !validReasoningEffort(cfg.Effort) {
		return webui.ConfigPayload{}, fmt.Errorf("invalid reasoning effort %q", cfg.Effort)
	}
	if mod.NormalizeModelEffort != nil {
		cfg.Model, cfg.Effort = mod.NormalizeModelEffort(cfg.Model, cfg.Effort)
	}
	cfg = cfg.Normalize()
	if err := config.Save(cfg); err != nil {
		return webui.ConfigPayload{}, err
	}
	homeDir, _ := os.UserHomeDir()
	if err := autoTrustSelectedImports(ctx, cfg, homeDir); err != nil {
		return webui.ConfigPayload{}, err
	}

	a.catalogMu.Lock()
	a.catalogAt = time.Time{}
	a.catalogMu.Unlock()

	a.mu.Lock()
	prevSummaryMaxTokens := a.baseCfg.SummaryMaxTokens
	a.baseCfg = cfg
	sess := a.session
	a.mu.Unlock()

	if a.eco != nil {
		_ = a.eco.refreshLimit(ctx)
	}

	shouldRebuildSummary := cfg.SummaryMaxTokens != prevSummaryMaxTokens &&
		cfg.MemoryModel != "off" &&
		a.eco != nil &&
		a.eco.self.ParentID == ""
	publishState := func() {
		a.broker.Publish(webui.Event{Type: "state", Data: a.Snapshot(context.Background())})
	}
	rebuiltActive := false

	if sess != nil && sess.chat != nil && !sess.IsRunning() {
		// Apply provider / model / effort / auto live without resetting the session.
		if backend.Normalize(sess.chat.backend) != cfg.Provider {
			autoVal := cfg.Auto
			_ = sess.SwitchProvider(cfg.Provider, cfg.Model, cfg.Effort, &autoVal)
		} else {
			sess.chat.model.Use(cfg.Model, cfg.Effort)
			applyAuto(sess.chat.policy, cfg.Auto)
			sess.chat.seen.Model = cfg.Model
			sess.chat.seen.Effort = cfg.Effort
			sess.chat.seen.Auto = cfg.Auto
			exportModel(sess.chat.model, sess.chat.backend)
		}
		// Apply memory budget & hybrid settings live.
		sess.chat.budget = memory.Budget{
			SummaryChars:    cfg.SummaryMaxTokens * 4,
			MaxNotes:        cfg.MemoryMaxNotes,
			CriticalChars:   cfg.CriticalMemoryChars(),
			TopInstructions: cfg.TopInstructions,
			TopGotchas:      cfg.TopGotchas,
			TopKnowledge:    cfg.TopKnowledge,
			TotalChars:      cfg.MemoryMaxTokens * 4,
		}
		sess.chat.reloadMemory(ctx)

		// Refresh background learner if learning model, provider, or summary budget changed.
		if cfg.MemoryModel != sess.chat.seen.MemoryModel || cfg.MemoryProvider != sess.chat.seen.MemoryProvider || cfg.SummaryMaxTokens != sess.chat.seen.SummaryMaxTokens {
			if sess.chat.learn != nil {
				sess.chat.learn.Close(2 * time.Second)
				sess.chat.learn = nil
			}
			if cfg.MemoryModel != "off" && a.eco.self.ParentID == "" {
				sess.chat.learn = learn.New(a.db, a.repoScope, a.owner, hookModel(cfg), cfg.SummaryMaxTokens*4)
			}
			sess.chat.seen.MemoryModel = cfg.MemoryModel
			sess.chat.seen.MemoryProvider = cfg.MemoryProvider
			sess.chat.seen.SummaryMaxTokens = cfg.SummaryMaxTokens
		}
		if shouldRebuildSummary && sess.chat.learn != nil {
			sess.chat.learn.RebuildSummary(publishState)
			rebuiltActive = true
		}
		a.broker.Publish(webui.Event{Type: "state", Data: a.Snapshot(ctx)})
	}
	if shouldRebuildSummary && !rebuiltActive && a.db != nil {
		go func(c config.Config) {
			l := learn.New(a.db, a.repoScope, a.owner, hookModel(c), c.SummaryMaxTokens*4)
			l.RebuildSummary(publishState)
			l.Close(2 * time.Minute)
		}(cfg)
	}

	return webui.ConfigPayload{
		Config:   cfg,
		Defaults: config.Defaults,
		Path:     config.Path(),
	}, nil
}

func (a *webApp) GetDiagnostics(ctx context.Context) webui.DiagnosticsPayload {
	a.mu.Lock()
	sess := a.session
	baseCfg := a.baseCfg
	workers := append([]webui.WorkerInfo(nil), a.workers...)
	a.mu.Unlock()

	live := 0
	for _, w := range workers {
		if w.State == "reserved" || w.State == "starting" || w.State == "running" || w.State == "idle" || w.State == "stopping" {
			live++
		}
	}
	out := webui.DiagnosticsPayload{
		Cwd:          a.cwd,
		WorkersLive:  live,
		WorkersTotal: len(workers),
		Connectors:   []webui.ConnectorView{},
	}

	// Providers from cached catalogs (non-blocking).
	a.catalogMu.Lock()
	cats := append([]provider.ProviderCatalog(nil), a.catalogs...)
	a.catalogMu.Unlock()
	if len(cats) > 0 {
		providers := make([]webui.ProviderStatusView, 0, len(cats))
		for _, cat := range cats {
			providers = append(providers, webui.ProviderStatusView{
				ID:          cat.ID,
				DisplayName: cat.DisplayName,
				Available:   cat.Available,
				ModelCount:  len(cat.Models),
				Error:       cat.Error,
			})
		}
		out.Providers = providers
	}

	// Non-mutating hybrid ONNX helper health check.
	hs := hybrid.Status(ctx)
	out.HybridStatus = &webui.HybridStatusView{
		Ready:          hs.Ready,
		RevisionMatch:  hs.RevisionMatch,
		VenvExists:     hs.VenvExists,
		CacheReady:     hs.CacheReady,
		EmbeddingModel: hs.EmbeddingModel,
		RerankerModel:  hs.RerankerModel,
		Endpoint:       hs.Endpoint,
		Error:          hs.Error,
	}

	// Durable memory store & vector cache stats.
	if a.db != nil {
		if ms, err := a.db.Stats(ctx, a.repoScope); err == nil {
			out.MemoryStats = &webui.MemoryStatsView{
				DBBytes:              ms.DBBytes,
				TotalNotes:           ms.TotalNotes,
				ActiveNotes:          ms.ActiveNotes,
				SupersededNotes:      ms.SupersededNotes,
				ForgottenNotes:       ms.ForgottenNotes,
				ExpiredNotes:         ms.ExpiredNotes,
				RepoActiveNotes:      ms.RepoActiveNotes,
				GlobalActiveNotes:    ms.GlobalActiveNotes,
				OtherRepoActiveNotes: ms.OtherRepoActiveNotes,
				CriticalNotes:        ms.CriticalNotes,
				ByKind:               ms.ByKind,
				BySource:             ms.BySource,
				ProceduresCount:      ms.ProceduresCount,
				ProcedureBytes:       ms.ProcedureBytes,
				VectorModel:          ms.VectorModel,
				VectorsCurrentModel:  ms.VectorsCurrentModel,
				VectorsStaleRows:     ms.VectorsStaleRows,
				VectorEligibleNotes:  ms.VectorEligibleNotes,
			}
		}
	}

	// Ecosystem capacity & average worker task timings.
	if a.eco != nil && a.eco.store != nil {
		if es, err := a.eco.store.Stats(ctx, a.eco.self.EcosystemID); err == nil {
			states := make(map[string]int, len(es.States))
			for k, v := range es.States {
				states[string(k)] = v
			}
			ecoView := &webui.EcosystemStatsView{
				MaxAgents: es.MaxAgents,
				Live:      es.Live,
				Available: es.Available,
				Managers:  es.Managers,
				Workers:   es.Workers,
				States:    states,
			}
			if timings, err := a.eco.store.AverageTaskTimings(ctx, a.eco.self.EcosystemID); err == nil {
				ecoView.TaskTimings = &webui.TaskTimingsView{
					StartupMs:      timings.StartupMS,
					ContextMs:      timings.ContextMS,
					ExecutionMs:    timings.ExecutionMS,
					ReportMs:       timings.ReportMS,
					CompletedTasks: timings.CompletedTasks,
				}
			}
			out.EcosystemStats = ecoView
		}
	}

	var activeSessionID string
	if sess != nil && sess.chat != nil {
		c := sess.chat
		activeSessionID = c.id
		out.SessionID = c.id
		out.Provider = c.backend
		out.Model, out.Effort = c.model.Use("", "")
		out.BootstrapAwareness = c.bootstrap.awareness()
		out.BootstrapSummary = c.bootstrap.summary()
		out.BootstrapWarning = c.bootstrap.warning()
		bd := c.bootstrap.breakdown()
		out.BootstrapStats = &bd
		if c.project != nil {
			out.ProjectSummary = c.project.Summary()
			out.ProjectWarnings = append([]string(nil), c.project.Warnings...)
			out.ProjectCommands = c.project.CommandNames()
		}
		for _, conn := range c.connectors {
			out.Connectors = append(out.Connectors, webui.ConnectorView{
				Name:      conn.Name,
				Status:    conn.Status,
				Tools:     append([]string(nil), conn.ToolNames...),
				Resources: conn.Resources,
				Prompts:   conn.Prompts,
				Services:  connectorServices(conn.ToolNames),
				Error:     conn.Error,
			})
		}
		out.MemoryBudgetBytes = c.budget.TotalChars
		out.LastMemoryBytes = c.lastMemoryBytes
		out.LastMemoryTrace = c.lastMemoryDiagnostic

		learnerModel := c.seen.MemoryModel
		if learnerModel == "" {
			learnerModel = baseCfg.MemoryModel
		}
		lStats := c.learn.Stats()
		out.LearnerStats = &webui.LearnerStatusView{
			Enabled:    c.learn != nil,
			Model:      learnerModel,
			QueueDepth: lStats.QueueDepth,
			QueueCap:   lStats.QueueCap,
		}

		sess.mu.Lock()
		out.LastStats = sess.lastStats
		recallTrace := sess.lastRecallTrace
		recallElapsedMs := sess.lastRecallElapsedMs
		sess.mu.Unlock()
		if recallTrace != nil {
			s := recallTrace.Search
			out.RecallStats = &webui.RecallStatsView{
				ElapsedMs:          recallElapsedMs,
				LoadedCount:        len(recallTrace.LoadedIDs),
				SkipReason:         s.SkipReason,
				CriticalConsidered: len(recallTrace.CriticalConsideredIDs),
				CriticalSelected:   len(recallTrace.CriticalSelectedIDs),
				CriticalPresent:    len(recallTrace.CriticalPresentIDs),
				CriticalOverflow:   len(recallTrace.CriticalOverflowIDs),
				LexicalAttempted:   s.LexicalAttempted,
				LexicalComplete:    s.LexicalComplete,
				LexicalTerms:       s.LexicalTerms,
				LexicalHits:        len(s.LexicalIDs),
				SemanticEnabled:    s.SemanticEnabled,
				SemanticAttempted:  s.SemanticAttempted,
				SemanticComplete:   s.SemanticComplete,
				SemanticFallback:   s.SemanticFallback,
				SemanticHits:       len(s.SemanticIDs),
				RerankEnabled:      s.RerankEnabled,
				RerankAttempted:    s.RerankAttempted,
				RerankComplete:     s.RerankComplete,
				RerankFallback:     s.RerankFallback,
				RerankCandidates:   s.RerankCandidates,
				RerankScored:       len(s.RerankScores),
				RerankRejected:     len(s.RejectedIDs),
				ProceduresSelected: len(recallTrace.ProcedureSelectedIDs),
				ProceduresLoaded:   len(recallTrace.ProcedureLoadedIDs),
				ProceduresOverflow: len(recallTrace.ProcedureOverflowIDs),
			}
		}
	}

	// Workspace and per-session archive analytics (read-only).
	wa := session.WorkspaceAnalytics(session.Folder(), activeSessionID)
	leaderboard := make([]webui.ToolMetricView, 0, len(wa.ToolLeaderboard))
	for _, tm := range wa.ToolLeaderboard {
		leaderboard = append(leaderboard, webui.ToolMetricView{
			Name:         tm.Name,
			Calls:        tm.Calls,
			Errors:       tm.Errors,
			AvgLatencyMs: tm.AvgLatencyMs,
		})
	}
	out.WorkspaceStats = &webui.WorkspaceStatsView{
		SessionsTotal:       wa.SessionsTotal,
		MainSessions:        wa.MainSessions,
		SubagentSessions:    wa.SubagentSessions,
		UserTurns:           wa.UserTurns,
		AttemptsTotal:       wa.AttemptsTotal,
		AttemptsCompleted:   wa.AttemptsCompleted,
		AttemptsFailed:      wa.AttemptsFailed,
		AttemptsInterrupted: wa.AttemptsInterrupted,
		RecordedTurns:       wa.RecordedTurns,
		TotalInTokens:       wa.TotalInTokens,
		TotalCachedTokens:   wa.TotalCachedTokens,
		TotalOutTokens:      wa.TotalOutTokens,
		TotalThinkTokens:    wa.TotalThinkTokens,
		AvgTTFTMs:           wa.AvgTTFTMs,
		AvgElapsedMs:        wa.AvgElapsedMs,
		HostedActions:       wa.HostedActions,
		ToolLeaderboard:     leaderboard,
	}
	if activeSessionID != "" {
		recent := make([]webui.TurnStatSummary, 0, len(wa.CurrentRecentTurns))
		for _, r := range wa.CurrentRecentTurns {
			recent = append(recent, webui.TurnStatSummary{
				Timestamp:     r.Timestamp,
				Provider:      r.Provider,
				Model:         r.Model,
				Effort:        r.Effort,
				InTokens:      r.InTokens,
				CachedTokens:  r.CachedTokens,
				OutTokens:     r.OutTokens,
				ThinkTokens:   r.ThinkTokens,
				ContextTokens: r.ContextTokens,
				WindowTokens:  r.WindowTokens,
				TTFTMs:        r.TTFTMs,
				ElapsedMs:     r.ElapsedMs,
				Attempts:      r.Attempts,
				Completed:     r.Completed,
			})
		}
		out.SessionStats = &webui.SessionStatsView{
			Turns:        wa.CurrentSessionTurns,
			InTokens:     wa.CurrentInTokens,
			CachedTokens: wa.CurrentCachedTokens,
			OutTokens:    wa.CurrentOutTokens,
			ThinkTokens:  wa.CurrentThinkTokens,
			AvgTTFTMs:    wa.CurrentAvgTTFTMs,
			AvgElapsedMs: wa.CurrentAvgElapsedMs,
			RecentTurns:  recent,
		}
	}

	return out
}

func (a *webApp) GetMemory(ctx context.Context, scope, kind, query string) (webui.MemoryOverviewPayload, error) {
	cfg, _ := config.Load()
	sess := a.currentSession()

	repoNotes, _ := a.db.Current(ctx, a.repoScope, "")
	globalNotes, _ := a.db.Current(ctx, memory.Global, "")

	targetRepo := a.repoScope
	if strings.EqualFold(strings.TrimSpace(scope), "global") {
		targetRepo = memory.Global
	}

	var notes []memory.Note
	var err error
	q := strings.TrimSpace(query)
	if q != "" {
		notes, err = a.db.Search(ctx, targetRepo, strings.TrimSpace(kind), q, 100)
	} else {
		notes, err = a.db.Current(ctx, targetRepo, strings.TrimSpace(kind))
	}
	if err != nil {
		return webui.MemoryOverviewPayload{}, err
	}

	views := make([]webui.MemoryNoteView, 0, len(notes))
	for _, n := range notes {
		views = append(views, toMemoryNoteView(n))
	}

	payload := webui.MemoryOverviewPayload{
		RepoScope:         a.repoScope,
		DBPath:            memory.Path(),
		HybridConfigured:  cfg.HybridMemory(),
		LearningEnabled:   cfg.MemoryModel != "off",
		LearningModel:     cfg.MemoryModel,
		MemoryMaxNotes:    cfg.MemoryMaxNotes,
		SummaryMaxTokens:  cfg.SummaryMaxTokens,
		MemoryBudgetBytes: cfg.MemoryMaxTokens * 4,
		Notes:             views,
		RepoCount:         len(repoNotes),
		GlobalCount:       len(globalNotes),
	}
	if sess != nil && sess.chat != nil {
		payload.HybridActive = sess.chat.memoryActive
		payload.LastRecalledBytes = sess.chat.lastMemoryBytes
		payload.LastDiagnostic = sess.chat.lastMemoryDiagnostic
	}
	return payload, nil
}

func (a *webApp) AddMemory(ctx context.Context, req webui.AddMemoryRequest) (webui.MemoryNoteView, error) {
	repo := a.repoScope
	if strings.EqualFold(strings.TrimSpace(req.Scope), "global") {
		repo = memory.Global
	}
	kind := strings.TrimSpace(req.Kind)
	if kind == "" {
		kind = "instruction"
	}
	key := strings.TrimSpace(req.Key)
	text := strings.TrimSpace(req.Text)
	if key == "" || text == "" {
		return webui.MemoryNoteView{}, fmt.Errorf("key and text are required")
	}
	imp := strings.TrimSpace(req.Importance)
	if imp == "" {
		imp = "normal"
	}
	_, saved, err := a.db.Add(ctx, memory.Note{
		Repo:       repo,
		Kind:       kind,
		Key:        key,
		Text:       text,
		Owner:      a.owner,
		Source:     "you",
		Importance: imp,
		StatedAt:   time.Now().UTC(),
	}, memory.Any)
	if err != nil {
		return webui.MemoryNoteView{}, err
	}
	return toMemoryNoteView(saved), nil
}

func (a *webApp) ForgetMemory(ctx context.Context, req webui.ForgetMemoryRequest) error {
	repo := strings.TrimSpace(req.Repo)
	if repo == "" {
		repo = a.repoScope
	}
	key := strings.TrimSpace(req.Key)
	if key == "" {
		return fmt.Errorf("key is required")
	}
	ok, err := a.db.Forget(ctx, repo, key, a.owner, "you")
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("memory note %q not found", key)
	}
	return nil
}

func (a *webApp) SetMemoryImportance(ctx context.Context, id int64, importance string) (webui.MemoryNoteView, error) {
	updated, err := a.db.SetImportance(ctx, id, strings.TrimSpace(importance), false)
	if err != nil {
		return webui.MemoryNoteView{}, err
	}
	return toMemoryNoteView(updated), nil
}

func toMemoryNoteView(n memory.Note) webui.MemoryNoteView {
	return webui.MemoryNoteView{
		ID:             n.ID,
		Repo:           n.Repo,
		Kind:           n.Kind,
		Key:            n.Key,
		Text:           n.Text,
		Owner:          n.Owner,
		Source:         n.Source,
		Importance:     n.Importance,
		ContextSummary: n.ContextSummary,
		CreatedAt:      n.CreatedAt,
	}
}

func (a *webApp) UpdateSettings(ctx context.Context, req webui.SettingsUpdateRequest) (webui.StateSnapshot, error) {
	sess := a.currentSession()
	if sess == nil {
		return webui.StateSnapshot{}, fmt.Errorf("no active session")
	}

	if req.Provider != nil {
		targetMod, ok := backend.Get(*req.Provider)
		if !ok || !targetMod.Capabilities.Models {
			return webui.StateSnapshot{}, fmt.Errorf("unsupported provider %q", *req.Provider)
		}
		targetProvider := targetMod.ID
		currentProvider := backend.Normalize(sess.chat.backend)
		if targetProvider != currentProvider {
			if sess.IsRunning() {
				return webui.StateSnapshot{}, fmt.Errorf("wait for the active turn to finish or stop it before switching providers")
			}
			targetModel := ""
			if req.Model != nil {
				targetModel = strings.TrimSpace(*req.Model)
			}
			if targetModel == "" {
				catalogs := a.ListModels(ctx, false)
				for _, cat := range catalogs {
					if cat.ID == targetProvider && len(cat.Models) > 0 {
						targetModel = cat.Models[0].ID
						break
					}
				}
			}
			if targetModel == "" {
				if targetMod.DefaultModel != "" {
					targetModel = targetMod.DefaultModel
				} else {
					targetModel = config.Defaults.Model
				}
			}
			targetEffort := ""
			if req.Effort != nil && strings.TrimSpace(*req.Effort) != "" {
				targetEffort = strings.TrimSpace(*req.Effort)
				if !validReasoningEffort(targetEffort) {
					return webui.StateSnapshot{}, fmt.Errorf("invalid reasoning effort %q", targetEffort)
				}
			}
			if targetMod.NormalizeModelEffort != nil {
				targetModel, targetEffort = targetMod.NormalizeModelEffort(targetModel, targetEffort)
			}
			if err := config.SetModelSelection(targetProvider, targetModel, targetEffort); err != nil {
				return webui.StateSnapshot{}, err
			}
			if req.Auto != nil {
				if err := config.Set("auto", *req.Auto); err != nil {
					return webui.StateSnapshot{}, err
				}
			}
			a.mu.Lock()
			a.baseCfg.Provider = targetProvider
			a.baseCfg.Model = targetModel
			if targetEffort != "" {
				a.baseCfg.Effort = targetEffort
			}
			if req.Auto != nil {
				a.baseCfg.Auto = *req.Auto
			}
			a.mu.Unlock()
			if err := sess.SwitchProvider(targetProvider, targetModel, targetEffort, req.Auto); err != nil {
				return webui.StateSnapshot{}, err
			}
			snap := a.Snapshot(ctx)
			a.broker.Publish(webui.Event{Type: "state", Data: snap})
			return snap, nil
		}
	}

	// For providers whose model slug encodes effort (e.g. gemini-helium-low):
	// - selecting a model syncs effort to the slug's suffix;
	// - clicking an effort button swaps to the matching sibling model slug if available.
	curProvider := backend.Normalize(sess.chat.backend)
	if curMod, ok := backend.Get(curProvider); ok && curMod.NormalizeModelEffort != nil {
		if req.Model != nil {
			if _, embedded := curMod.NormalizeModelEffort(*req.Model, ""); embedded != "" {
				req.Effort = &embedded
			}
		} else if req.Effort != nil && strings.TrimSpace(*req.Effort) != "" {
			curModel, _ := sess.chat.model.Use("", "")
			if _, embedded := curMod.NormalizeModelEffort(curModel, ""); embedded != "" {
				base := strings.TrimSuffix(curModel, "-"+embedded)
				wantEffort := strings.ToLower(strings.TrimSpace(*req.Effort))
				candidate := base + "-" + wantEffort
				if a.hasCatalogModel(ctx, curProvider, candidate) {
					req.Model = &candidate
				}
			}
		}
	}

	if err := sess.UpdateSettings(req); err != nil {
		return webui.StateSnapshot{}, err
	}
	if req.Model != nil || req.Effort != nil {
		a.mu.Lock()
		a.baseCfg.Provider = sess.chat.backend
		a.baseCfg.Model, a.baseCfg.Effort = sess.chat.model.Use("", "")
		a.mu.Unlock()
	}
	snap := a.Snapshot(ctx)
	a.broker.Publish(webui.Event{Type: "state", Data: snap})
	a.publishSessions()
	return snap, nil
}

func (a *webApp) hasCatalogModel(ctx context.Context, providerID, modelID string) bool {
	for _, cat := range a.ListModels(ctx, false) {
		if cat.ID == providerID {
			for _, m := range cat.Models {
				if m.ID == modelID {
					return true
				}
			}
		}
	}
	return false
}

func (a *webApp) Compact(ctx context.Context) error {
	sess := a.currentSession()
	if sess == nil {
		return fmt.Errorf("no active session")
	}
	return sess.StartCompact()
}

func (a *webApp) ListSessions(ctx context.Context) ([]webui.SessionSummary, error) {
	a.mu.Lock()
	sess, baseCfg := a.session, a.baseCfg
	a.mu.Unlock()
	activeID := ""
	activeTitle := ""
	if sess != nil && sess.chat != nil {
		activeID = sess.chat.id
		sess.mu.Lock()
		activeTitle = sess.sessionTitle
		sess.mu.Unlock()
	}
	rootToSession := mapRootIDsToSessions()
	entries := session.Recent()

	type parsedEntry struct {
		summary      webui.SessionSummary
		parentRootID string
	}
	var mains []*webui.SessionSummary
	mainByID := map[string]*webui.SessionSummary{}
	var workers []parsedEntry
	seenActive := false

	for _, entry := range entries {
		meta := session.LoadMeta(entry.ID)
		title := meta.Title
		if entry.ID == activeID {
			seenActive = true
			if activeTitle != "" {
				title = activeTitle
			}
		}
		summary := webui.SessionSummary{
			ID:              entry.ID,
			Title:           title,
			SavedAt:         entry.SavedAt,
			Active:          entry.ID == activeID,
			Preview:         "New chat",
			Role:            "main",
			ParentSessionID: meta.ParentSessionID,
		}
		parentRootID := ""
		if b, err := session.Load(entry.ID); err == nil {
			if saved, err := session.Decode(b); err == nil {
				summary.Label = saved.Identity.Label()
				if saved.Identity != nil {
					if saved.Identity.Role != "" {
						summary.Role = saved.Identity.Role
					}
					summary.AgentName = saved.Identity.Name
					if saved.Identity.Parent != "" {
						parentRootID = strings.TrimPrefix(saved.Identity.Parent, "kh:")
					}
				}
				c := baseCfg
				c.Provider = saved.Provider
				if p, err := backend.New(c, nil, nil); err == nil && p.Load(saved.State) == nil {
					if r, ok := p.(provider.LastResponder); ok {
						if text := strings.TrimSpace(r.LastResponse()); text != "" {
							summary.Preview = previewLine(text, 120)
						}
					}
				}
			}
		}
		if summary.Title == "" {
			if first := firstUserMessageFromArchive(entry.ID); first != "" {
				summary.Title = previewLine(first, 56)
			} else if summary.Preview != "" && summary.Preview != "New chat" {
				summary.Title = previewLine(summary.Preview, 56)
			} else if summary.AgentName != "" && summary.Role == "subagent" {
				summary.Title = summary.AgentName
			} else {
				summary.Title = "New chat"
			}
		}
		if summary.Role == "subagent" {
			workers = append(workers, parsedEntry{summary: summary, parentRootID: parentRootID})
		} else {
			copySummary := summary
			mains = append(mains, &copySummary)
			mainByID[copySummary.ID] = &copySummary
		}
	}

	if activeID != "" && !seenActive {
		title := activeTitle
		if title == "" {
			title = "New chat"
		}
		activeMain := &webui.SessionSummary{
			ID:      activeID,
			Title:   title,
			SavedAt: time.Now().UTC(),
			Active:  true,
			Preview: "Unsaved session",
			Role:    "main",
		}
		mains = append([]*webui.SessionSummary{activeMain}, mains...)
		mainByID[activeID] = activeMain
	}

	// Attach every worker session under its owning parent session.
	var orphanWorkers []webui.SessionSummary
	for _, w := range workers {
		var parent *webui.SessionSummary
		if w.summary.ParentSessionID != "" {
			parent = mainByID[w.summary.ParentSessionID]
		}
		if parent == nil && w.parentRootID != "" {
			if sid, ok := rootToSession[w.parentRootID]; ok {
				parent = mainByID[sid]
			}
		}
		// Fallback for legacy worker sessions from the same ecosystem/timeframe:
		// attach to the closest main session saved around or after the worker.
		if parent == nil && len(mains) > 0 {
			best := mains[0]
			bestDiff := absDuration(mains[0].SavedAt.Sub(w.summary.SavedAt))
			for _, candidate := range mains[1:] {
				diff := absDuration(candidate.SavedAt.Sub(w.summary.SavedAt))
				if diff < bestDiff {
					best = candidate
					bestDiff = diff
				}
			}
			parent = best
		}
		if parent != nil {
			w.summary.ParentSessionID = parent.ID
			parent.Children = append(parent.Children, w.summary)
		} else {
			orphanWorkers = append(orphanWorkers, w.summary)
		}
	}

	out := make([]webui.SessionSummary, 0, len(mains)+len(orphanWorkers))
	for _, m := range mains {
		out = append(out, *m)
	}
	out = append(out, orphanWorkers...)
	return out, nil
}

func mapRootIDsToSessions() map[string]string {
	dir := filepath.Join(session.Folder(), "ecosystems")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	out := make(map[string]string, len(entries))
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		var rootID string
		if json.Unmarshal(b, &rootID) == nil && rootID != "" {
			sessionID := strings.TrimSuffix(e.Name(), ".json")
			out[rootID] = sessionID
		}
	}
	return out
}

func absDuration(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}
	return d
}

func (a *webApp) DeleteSession(ctx context.Context, id string) (webui.StateSnapshot, error) {
	a.mu.Lock()
	cur := a.session
	isActive := cur != nil && cur.chat != nil && cur.chat.id == id
	if isActive && cur.IsRunning() {
		a.mu.Unlock()
		return webui.StateSnapshot{}, fmt.Errorf("cannot delete the active session while a turn is running")
	}
	a.mu.Unlock()

	// Collect any child worker sessions nested under this parent so deleting a parent cleans them up too.
	var childIDs []string
	if list, err := a.ListSessions(ctx); err == nil {
		for _, item := range list {
			if item.ID == id {
				for _, ch := range item.Children {
					childIDs = append(childIDs, ch.ID)
				}
			}
		}
	}

	if isActive {
		cur.Close()
		if err := session.Delete(id); err != nil && !os.IsNotExist(err) {
			return webui.StateSnapshot{}, err
		}
		for _, cid := range childIDs {
			_ = session.Delete(cid)
		}
		// Switch to the next most recent main session, or create a fresh one.
		var next *webChatSession
		var err error
		if remaining, listErr := a.ListSessions(ctx); listErr == nil {
			for _, s := range remaining {
				if s.ID != id && s.Role != "subagent" {
					next, err = a.openSession(ctx, s.ID, true)
					break
				}
			}
		}
		if next == nil && err == nil {
			next, err = a.openSession(ctx, session.New(), false)
		}
		if err != nil {
			return webui.StateSnapshot{}, err
		}
		a.mu.Lock()
		a.session = next
		a.mu.Unlock()
		snap := a.Snapshot(ctx)
		a.broker.Publish(webui.Event{Type: "state", Data: snap})
		a.publishSessions()
		return snap, nil
	}

	if err := session.Delete(id); err != nil {
		return webui.StateSnapshot{}, err
	}
	for _, cid := range childIDs {
		_ = session.Delete(cid)
	}
	a.publishSessions()
	return a.Snapshot(ctx), nil
}

func (a *webApp) publishSessions() {
	list, err := a.ListSessions(context.Background())
	if err != nil {
		return
	}
	a.broker.Publish(webui.Event{Type: "sessions", Data: list})
}

func (a *webApp) triggerTitleGeneration(sessionID, firstUserText string) {
	// Set an immediate provisional title from the user prompt so the sidebar never looks empty.
	provisional := previewLine(firstUserText, 56)
	if provisional != "" {
		a.setSessionTitle(sessionID, provisional, false)
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
		defer cancel()
		a.mu.Lock()
		titleCfg := a.baseCfg
		a.mu.Unlock()
		title, err := backend.GenerateTitle(ctx, titleCfg, firstUserText)
		if err != nil || title == "" {
			if provisional != "" {
				_ = session.SaveTitle(sessionID, provisional)
				a.publishSessions()
			}
			return
		}
		a.setSessionTitle(sessionID, title, true)
	}()
}

func (a *webApp) setSessionTitle(sessionID, title string, persist bool) {
	if persist {
		_ = session.SaveTitle(sessionID, title)
	}
	a.mu.Lock()
	cur := a.session
	a.mu.Unlock()
	if cur != nil && cur.chat != nil && cur.chat.id == sessionID {
		cur.mu.Lock()
		cur.sessionTitle = title
		cur.mu.Unlock()
		a.broker.Publish(webui.Event{
			Type: "session_title",
			Data: map[string]string{"id": sessionID, "title": title},
		})
	}
	a.publishSessions()
}

func (a *webApp) NewSession(ctx context.Context) (webui.StateSnapshot, error) {
	return a.switchSession(ctx, session.New(), false)
}

func (a *webApp) ResumeSession(ctx context.Context, id string) (webui.StateSnapshot, error) {
	if _, err := session.Load(id); err != nil {
		return webui.StateSnapshot{}, err
	}
	return a.switchSession(ctx, id, true)
}

func (a *webApp) ForkSession(ctx context.Context) (webui.StateSnapshot, error) {
	a.mu.Lock()
	cur := a.session
	a.mu.Unlock()
	if cur == nil || cur.chat == nil {
		return webui.StateSnapshot{}, fmt.Errorf("no active session")
	}
	if cur.IsRunning() {
		return webui.StateSnapshot{}, fmt.Errorf("wait for the active turn to finish or stop it before forking")
	}
	oldID := cur.chat.id
	cur.mu.Lock()
	oldTitle := cur.sessionTitle
	hasConv := false
	for _, it := range cur.timeline {
		if it.Kind == "user" || it.Kind == "assistant" {
			hasConv = true
			break
		}
	}
	cur.mu.Unlock()

	cur.chat.forkMu.Lock()
	state := append([]byte(nil), cur.chat.forkState...)
	cur.chat.forkMu.Unlock()
	if len(state) == 0 && hasConv {
		raw, err := cur.chat.model.Save()
		if err == nil {
			state, err = session.EncodeWithIdentity(cur.chat.backend, raw, cur.chat.identity)
		}
		if err != nil {
			return webui.StateSnapshot{}, err
		}
	}
	if len(state) == 0 {
		return webui.StateSnapshot{}, fmt.Errorf("send at least one message before forking")
	}
	saved, err := session.Decode(state)
	if err != nil {
		return webui.StateSnapshot{}, err
	}
	newID := session.New()
	encoded, err := session.EncodeWithIdentity(saved.Provider, saved.State, session.NewIdentity("", a.eco.self.Name))
	if err != nil {
		return webui.StateSnapshot{}, err
	}
	if err := session.Save(newID, encoded); err != nil {
		return webui.StateSnapshot{}, err
	}
	// Preserve the full rich timeline archive (tool calls/outputs) on the fork.
	oldArchive := filepath.Join(session.Folder(), oldID+".jsonl")
	newArchive := filepath.Join(session.Folder(), newID+".jsonl")
	if b, readErr := os.ReadFile(oldArchive); readErr == nil && len(b) > 0 {
		_ = os.WriteFile(newArchive, b, 0o600)
	}
	// Label the fork clearly in the sidebar.
	baseTitle := strings.TrimSpace(oldTitle)
	if baseTitle == "" {
		baseTitle = strings.TrimSpace(session.LoadMeta(oldID).Title)
	}
	if baseTitle != "" {
		if !strings.HasSuffix(baseTitle, "(fork)") {
			baseTitle += " (fork)"
		}
		_ = session.SaveTitle(newID, baseTitle)
	}
	return a.switchSession(ctx, newID, true)
}

func (a *webApp) switchSession(ctx context.Context, id string, resuming bool) (webui.StateSnapshot, error) {
	a.mu.Lock()
	old := a.session
	if old != nil && old.IsRunning() {
		a.mu.Unlock()
		return webui.StateSnapshot{}, fmt.Errorf("cannot switch sessions while a turn is running")
	}
	a.mu.Unlock()

	if old != nil {
		old.Close()
	}
	next, err := a.openSession(ctx, id, resuming)
	if err != nil {
		return webui.StateSnapshot{}, err
	}
	a.mu.Lock()
	a.session = next
	a.mu.Unlock()
	snap := a.Snapshot(ctx)
	a.broker.Publish(webui.Event{Type: "state", Data: snap})
	a.publishSessions()
	return snap, nil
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

// ResolveLocalFile validates and resolves a workspace-relative or permitted
// local file path (workspace cwd or /tmp) so generated images and artifacts
// can be rendered inline in the Web UI.
func (a *webApp) ResolveLocalFile(_ context.Context, requestedPath string) (string, error) {
	p := strings.TrimSpace(requestedPath)
	if strings.HasPrefix(strings.ToLower(p), "file://") {
		if u, err := url.Parse(p); err == nil && strings.EqualFold(u.Scheme, "file") {
			if u.Host != "" && !strings.EqualFold(u.Host, "localhost") {
				return "", fmt.Errorf("unsupported file URL host")
			}
			p = u.Path
		} else {
			if idx := strings.IndexByte(p, '#'); idx >= 0 {
				p = p[:idx]
			}
			if idx := strings.IndexByte(p, '?'); idx >= 0 {
				p = p[:idx]
			}
			p = p[len("file://"):]
			if strings.HasPrefix(strings.ToLower(p), "localhost/") {
				p = p[len("localhost"):]
			}
			if unescaped, uerr := url.PathUnescape(p); uerr == nil {
				p = unescaped
			}
		}
	} else {
		if idx := strings.IndexByte(p, '#'); idx >= 0 {
			p = p[:idx]
		}
		if idx := strings.IndexByte(p, '?'); idx >= 0 {
			p = p[:idx]
		}
	}
	p = strings.TrimSpace(p)
	if p == "" {
		return "", fmt.Errorf("empty file path")
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(a.cwd, p)
	}
	p = filepath.Clean(p)
	resolved, err := filepath.EvalSymlinks(p)
	if err != nil {
		return "", fmt.Errorf("file not found")
	}
	info, err := os.Stat(resolved)
	if err != nil || !info.Mode().IsRegular() {
		return "", fmt.Errorf("not a regular file")
	}

	allowedRoots := []string{}
	if cwdReal, err := filepath.EvalSymlinks(a.cwd); err == nil {
		allowedRoots = append(allowedRoots, cwdReal)
	} else {
		allowedRoots = append(allowedRoots, filepath.Clean(a.cwd))
	}
	if tmpReal, err := filepath.EvalSymlinks(os.TempDir()); err == nil {
		allowedRoots = append(allowedRoots, tmpReal)
	}
	if privTmp, err := filepath.EvalSymlinks("/tmp"); err == nil {
		allowedRoots = append(allowedRoots, privTmp)
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		sandboxDir := filepath.Join(home, ".kh", "browser-sandbox")
		if sandboxReal, err := filepath.EvalSymlinks(sandboxDir); err == nil {
			allowedRoots = append(allowedRoots, sandboxReal)
		} else {
			allowedRoots = append(allowedRoots, filepath.Clean(sandboxDir))
		}
	}

	within := false
	for _, root := range allowedRoots {
		if resolved == root || strings.HasPrefix(resolved, root+string(filepath.Separator)) {
			within = true
			break
		}
	}
	if !within {
		return "", fmt.Errorf("file is outside workspace")
	}
	// Never expose hidden credential directories or .env files.
	base := strings.ToLower(filepath.Base(resolved))
	if base == ".env" || strings.HasPrefix(base, ".env.") {
		return "", fmt.Errorf("access denied")
	}
	return resolved, nil
}

// webChatSession adapts kh's chat engine to the SSE web frontend.
type webChatSession struct {
	broker             *webui.Broker
	chat               *chat
	closeMCP           func()
	baseTools          []tools.Tool
	exposedTools       []tools.Tool
	chatConfig         config.Config
	hostedWebSlot      *provider.OnDemandWebSearch
	imageGenSlot       *provider.ImageGenerator
	onFirstUserMessage func(sessionID, text string)
	onTurnFinished     func()

	cwd       string
	repo      string
	gitBranch string

	lines   chan string
	outPipe *webLineWriter
	errPipe *webLineWriter

	mu                  sync.Mutex
	closed              bool
	running             bool
	activity            string
	sessionTitle        string
	titleRequested      bool
	lastMemoryUsed      bool
	lastMemoryBytes     int
	lastMemorySummary   string
	lastRecallTrace     *memory.RecallTrace
	lastRecallElapsedMs int64
	turnCancel          context.CancelFunc
	turnDone            chan struct{}
	pendingNotes        []string
	timeline            []webui.TimelineItem
	attemptItems        map[string][]string // attemptID -> item IDs for clean rollback marking
	activeAttemptID     string
	pendingImagePreview string
	lastStats           *webui.TurnStats
	held                []string
	approvals           map[string]*pendingApproval
	approvalLock        chan struct{}
	seq                 int64
}

type pendingApproval struct {
	prompt webui.ApprovalPrompt
	ch     chan webui.ApprovalDecisionRequest
}

func newWebChatSession(broker *webui.Broker) *webChatSession {
	ws := &webChatSession{
		broker:       broker,
		lines:        make(chan string, 32),
		attemptItems: make(map[string][]string),
		approvals:    make(map[string]*pendingApproval),
		approvalLock: make(chan struct{}, 1),
	}
	ws.approvalLock <- struct{}{}
	ws.outPipe = &webLineWriter{emit: func(line string) { ws.Notice(line) }}
	ws.errPipe = &webLineWriter{emit: func(line string) { ws.Warning(line) }}
	return ws
}

func (s *webChatSession) Close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	s.pendingNotes = nil
	cancel := s.turnCancel
	done := s.turnDone
	s.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if done != nil {
		<-done
	}
	if s.chat != nil {
		if s.chat.hooks != nil {
			s.chat.hooks.end()
		}
		if s.chat.learn != nil {
			s.chat.learn.Close(5 * time.Second)
		}
		if s.chat.archive != nil {
			_ = s.chat.archive.Close()
		}
	}
	if s.closeMCP != nil {
		s.closeMCP()
	}
}

func (s *webChatSession) nextID(prefix string) string {
	s.seq++
	return fmt.Sprintf("%s-%d", prefix, s.seq)
}

func (s *webChatSession) IsRunning() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running
}

func (s *webChatSession) activeTurnDone() <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.running {
		return nil
	}
	return s.turnDone
}

func (s *webChatSession) Snapshot() webui.StateSnapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	timeline := make([]webui.TimelineItem, len(s.timeline))
	copy(timeline, s.timeline)
	snap := webui.StateSnapshot{
		Cwd:              s.cwd,
		Repo:             s.repo,
		GitBranch:        s.gitBranch,
		Running:          s.running,
		Activity:         s.activity,
		Timeline:         timeline,
		PendingApprovals: make([]webui.ApprovalPrompt, 0, len(s.approvals)),
		LastStats:        s.lastStats,
		Workers:          []webui.WorkerInfo{},
	}
	for _, p := range s.approvals {
		snap.PendingApprovals = append(snap.PendingApprovals, p.prompt)
	}
	if s.chat != nil {
		snap.SessionID = s.chat.id
		snap.SessionTitle = s.sessionTitle
		snap.Provider = backend.Normalize(s.chat.backend)
		if mod, ok := backend.Get(snap.Provider); ok {
			snap.ProviderCapabilities = mod.Capabilities
		}
		snap.Model, snap.Effort = s.chat.model.Use("", "")
		if s.chat.policy != nil {
			snap.Auto = s.chat.policy.Auto()
		}
		snap.MemoryHybrid = s.chat.memoryActive
		snap.LastMemoryUsed = s.lastMemoryUsed
		snap.LastMemoryBytes = s.lastMemoryBytes
		snap.LastMemorySummary = s.lastMemorySummary
		if s.chat.project != nil {
			snap.ProjectCommands = s.chat.project.CommandNames()
		}
		snap.ActiveImports = sessionActiveImports(s.chat)
	}
	return snap
}

// sessionActiveImports uses the session's loaded foundation and successful
// hook grants/connections, not the current configuration's requested selections.
func sessionActiveImports(c *chat) *config.ProviderImports {
	imports := &config.ProviderImports{}
	if c.project != nil {
		imports.Plugins = append(imports.Plugins, c.project.Imported.Plugins...)
		imports.Skills = append(imports.Skills, c.project.Imported.Skills...)
		imports.Rules = append(imports.Rules, c.project.Imported.Rules...)
		for _, conn := range c.connectors {
			if conn.Status != "connected" {
				continue
			}
			for _, name := range c.project.Imported.MCP {
				if conn.Name == name {
					imports.MCP = append(imports.MCP, name)
					break
				}
			}
		}
	}
	if c.hooks != nil {
		addHook := func(h projectconfig.Hook) {
			event := h.Event
			if h.DeclaredEvent != "" {
				event = h.DeclaredEvent
			}
			imports.Hooks = append(imports.Hooks, h.Plugin+" ("+event+")")
		}
		for _, h := range c.hooks.trusted {
			if h.UserOptIn {
				addHook(h)
			}
		}
		for _, h := range c.hooks.codex {
			addHook(h)
		}
	}
	if len(imports.Plugins)+len(imports.Skills)+len(imports.Rules)+len(imports.Hooks)+len(imports.MCP) == 0 {
		return nil
	}
	return imports
}

func (s *webChatSession) Submit(req webui.SendMessageRequest) error {
	text := strings.TrimSpace(req.Text)

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return fmt.Errorf("session closed")
	}
	if s.running {
		s.mu.Unlock()
		if req.ImageDataURL != "" {
			return fmt.Errorf("wait for the active turn to finish before attaching an image")
		}
		if text == "" {
			return fmt.Errorf("steering text cannot be empty")
		}
		select {
		case s.lines <- text:
			return nil
		default:
			return fmt.Errorf("steering queue is full")
		}
	}

	var validatedImage string
	if req.ImageDataURL != "" {
		s.mu.Unlock()
		var err error
		validatedImage, err = validateDataURLImage(req.ImageDataURL)
		if err != nil {
			return err
		}
		s.mu.Lock()
		if s.running || s.closed {
			s.mu.Unlock()
			return fmt.Errorf("session became busy")
		}
	}

	singleLine := !strings.ContainsAny(text, "\r\n") && validatedImage == ""
	if singleLine && strings.HasPrefix(text, "/") && (s.chat.project == nil || !s.chat.project.HasCommand(text)) {
		s.mu.Unlock()
		s.chat.command(context.Background(), text)
		_ = s.chat.snapshotFork()
		s.broker.Publish(webui.Event{Type: "state", Data: s.Snapshot()})
		return nil
	}

	if validatedImage != "" {
		attacher, ok := s.chat.model.(provider.ImageAttacher)
		if !ok {
			s.mu.Unlock()
			return fmt.Errorf("this provider does not support images")
		}
		attacher.AttachImage(validatedImage)
		s.pendingImagePreview = validatedImage
		if text == "" {
			text = "Describe this image."
		}
	}

	// Drain any leftover stale steering messages before starting a new turn.
	for {
		select {
		case <-s.lines:
		default:
			goto ready
		}
	}
ready:
	var triggerTitleText string
	var triggerSessionID string
	if !s.titleRequested && text != "" && !strings.HasPrefix(text, "/") && s.chat != nil {
		s.titleRequested = true
		triggerTitleText = text
		triggerSessionID = s.chat.id
	}
	s.startTurnLocked("working", func(turnCtx context.Context) {
		if err := s.chat.turn(turnCtx, text); err != nil {
			s.appendError(err.Error())
		}
	})
	s.mu.Unlock()

	s.publishStatus()
	if triggerTitleText != "" && s.onFirstUserMessage != nil {
		s.onFirstUserMessage(triggerSessionID, triggerTitleText)
	}
	return nil
}

// SwitchProvider swaps the underlying provider adapter in-place without
// starting a new session, carrying over prior conversation context to the new model.
func (s *webChatSession) SwitchProvider(targetProvider, targetModel, targetEffort string, auto *bool) error {
	s.mu.Lock()
	if s.closed || s.running {
		s.mu.Unlock()
		return fmt.Errorf("cannot switch providers while a turn is running")
	}
	if s.chat == nil {
		s.mu.Unlock()
		return fmt.Errorf("no active chat")
	}
	timelineCopy := append([]webui.TimelineItem(nil), s.timeline...)
	s.mu.Unlock()

	cfg := s.chatConfig
	cfg.Provider = targetProvider
	cfg.Model = targetModel
	if targetEffort != "" {
		cfg.Effort = targetEffort
	}
	if auto != nil {
		cfg.Auto = *auto
	} else if s.chat.policy != nil {
		cfg.Auto = s.chat.policy.Auto()
	}

	webSearchActive := false
	if cfg.WebSearch {
		supported, err := providerSupportsWebSearch(cfg)
		if err != nil {
			return err
		}
		webSearchActive = supported
	}

	var nextExposed []tools.Tool
	var nextDispatch []tools.Tool
	var nextLogicalCall func(provider.Call) (provider.Call, bool)
	enableWebTool := tools.EnableWebSearch(func() error {
		if s.hostedWebSlot == nil || *s.hostedWebSlot == nil {
			return fmt.Errorf("provider does not support on-demand web search")
		}
		return (*s.hostedWebSlot).EnableWebSearch()
	})

	if len(s.baseTools) > 0 {
		ts := append([]tools.Tool(nil), s.baseTools...)
		if webSearchActive {
			ts = append(ts, enableWebTool)
		}
		registry, err := tools.NewRegistry(ts)
		if err != nil {
			return err
		}
		nextExposed = registry.ToolsWithDirect(directCoreTools...)
		nextDispatch = append(append([]tools.Tool(nil), ts...), nextExposed...)
		nextLogicalCall = registry.LogicalCall
	} else {
		for _, tool := range s.exposedTools {
			if tool.Name == tools.EnableWebSearchToolName {
				continue
			}
			nextExposed = append(nextExposed, tool)
		}
		if webSearchActive {
			nextExposed = append(nextExposed, enableWebTool)
		}
	}

	p, err := backend.New(cfg, nextExposed, s)
	if err != nil {
		return err
	}
	s.exposedTools = nextExposed
	if nextDispatch != nil {
		s.chat.tools = nextDispatch
		s.chat.logicalCall = nextLogicalCall
	}
	if s.hostedWebSlot != nil {
		if webSearchActive {
			if hw, ok := p.(provider.OnDemandWebSearch); ok {
				hw.DeferWebSearch()
				*s.hostedWebSlot = hw
			} else {
				*s.hostedWebSlot = nil
			}
		} else {
			*s.hostedWebSlot = nil
		}
	}
	if s.imageGenSlot != nil {
		if ig, ok := p.(provider.ImageGenerator); ok {
			*s.imageGenSlot = ig
		} else {
			*s.imageGenSlot = nil
		}
	}
	if observed, ok := p.(provider.EventObserver); ok {
		archive := s.chat.archive
		observed.SetEventObserver(func(ev provider.Event) error {
			s.handleProviderEvent(ev)
			if archive != nil {
				return archive.Append(session.ArchiveRecord{Event: ev})
			}
			return nil
		})
	}

	handoff := buildProviderHandoff(timelineCopy)
	if handoff != "" {
		if setter, ok := p.(provider.ContextSetter); ok {
			setter.SetContext(handoff)
		}
	}

	s.chat.model = p
	s.chat.backend = targetProvider
	s.chat.seen.Provider = targetProvider
	s.chat.seen.Model = targetModel
	if targetEffort != "" {
		s.chat.seen.Effort = targetEffort
	}
	if auto != nil {
		applyAuto(s.chat.policy, *auto)
		s.chat.seen.Auto = *auto
	}
	s.chatConfig = cfg
	exportModel(p, targetProvider)
	s.chat.hooks.resetGuidance()
	if s.chat.id != "" {
		_ = s.chat.save()
	} else {
		_ = s.chat.snapshotFork()
	}

	providerLabel := targetProvider
	if m, ok := backend.Get(targetProvider); ok && m.DisplayName != "" {
		providerLabel = m.DisplayName
	}
	var switchNotice string
	if handoff != "" {
		switchNotice = fmt.Sprintf("Switched to %s (%s): carried over conversation context", providerLabel, targetModel)
	} else {
		switchNotice = fmt.Sprintf("Switched to %s (%s)", providerLabel, targetModel)
	}
	if s.chat.archive != nil {
		_ = s.chat.archive.AppendNotice(switchNotice)
	}
	s.Notice(switchNotice)
	return nil
}

func buildProviderHandoff(timeline []webui.TimelineItem) string {
	var entries []string
	for _, it := range timeline {
		switch it.Kind {
		case "user":
			if t := strings.TrimSpace(it.Text); t != "" {
				entries = append(entries, "User:\n"+clipHandoffText(t, 1600))
			}
		case "assistant":
			if t := strings.TrimSpace(it.Text); t != "" {
				entries = append(entries, "Assistant:\n"+clipHandoffText(t, 2000))
			}
		case "tool":
			summary := it.Description
			if summary == "" {
				summary = it.Name
			}
			line := fmt.Sprintf("Tool [%s]: %s", it.Name, summary)
			if it.Output != "" {
				line += "\nOutput: " + clipHandoffText(it.Output, 500)
			}
			entries = append(entries, line)
		}
	}
	if len(entries) == 0 {
		return ""
	}
	const maxTotal = 12000
	var selected []string
	total := 0
	for i := len(entries) - 1; i >= 0; i-- {
		if total+len(entries[i]) > maxTotal && len(selected) > 0 {
			break
		}
		selected = append(selected, entries[i])
		total += len(entries[i])
	}
	for i, j := 0, len(selected)-1; i < j; i, j = i+1, j-1 {
		selected[i], selected[j] = selected[j], selected[i]
	}
	return "Previous conversation context (before switching provider mid-session; continue seamlessly):\n\n" + strings.Join(selected, "\n\n")
}

func clipHandoffText(s string, maxChars int) string {
	s = strings.TrimSpace(s)
	if len(s) <= maxChars {
		return s
	}
	return s[:maxChars] + "… [truncated]"
}

func firstUserMessageFromArchive(id string) string {
	archivePath := filepath.Join(session.Folder(), id+".jsonl")
	f, err := os.Open(archivePath)
	if err != nil {
		return ""
	}
	defer f.Close()
	var found string
	_ = session.ReadArchive(f, func(rec session.ArchiveRecord) error {
		if rec.Type == "user_message" && strings.TrimSpace(rec.Text) != "" && found == "" {
			found = strings.TrimSpace(rec.Text)
			return io.EOF
		}
		return nil
	})
	return found
}

func (s *webChatSession) CancelTurn() error {
	s.mu.Lock()
	cancel := s.turnCancel
	running := s.running
	s.mu.Unlock()
	if !running || cancel == nil {
		return fmt.Errorf("no active turn to cancel")
	}
	cancel()
	return nil
}

func (s *webChatSession) StartCompact() error {
	s.mu.Lock()
	if s.closed || s.running {
		s.mu.Unlock()
		return fmt.Errorf("session is busy")
	}
	s.startTurnLocked("compacting context", func(turnCtx context.Context) {
		if err := s.chat.compact(turnCtx); err != nil {
			s.appendError("compact: " + err.Error())
		}
	})
	s.mu.Unlock()

	s.publishStatus()
	return nil
}

func (s *webChatSession) UpdateSettings(req webui.SettingsUpdateRequest) error {
	if s.chat == nil {
		return fmt.Errorf("no active chat")
	}
	var model, effort string
	if req.Model != nil {
		model = strings.TrimSpace(*req.Model)
	}
	if req.Effort != nil {
		effort = strings.TrimSpace(*req.Effort)
		if effort != "" && !validReasoningEffort(effort) {
			return fmt.Errorf("invalid reasoning effort %q", effort)
		}
	}
	if model != "" || effort != "" {
		latest, err := config.Load()
		if err != nil {
			return err
		}
		// A resumed chat can differ from the configured provider. In that
		// case fill omitted fields from this chat, not the other provider.
		if backend.Normalize(latest.Provider) != s.chat.backend {
			currentModel, currentEffort := s.chat.model.Use("", "")
			if model == "" {
				model = currentModel
			}
			if effort == "" {
				effort = currentEffort
			}
		}
		if err := config.SetModelSelection(s.chat.backend, model, effort); err != nil {
			return err
		}
		s.chat.model.Use(model, effort)
		if model != "" {
			s.chat.seen.Model = model
		}
		if effort != "" {
			s.chat.seen.Effort = effort
		}
		s.chat.seen.Provider = s.chat.backend
	}
	if req.Auto != nil {
		if err := config.Set("auto", *req.Auto); err != nil {
			return err
		}
		applyAuto(s.chat.policy, *req.Auto)
		s.chat.seen.Auto = *req.Auto
	}
	exportModel(s.chat.model, s.chat.backend)
	return nil
}

// chatInput implementation
func (s *webChatSession) LinesChan() <-chan string { return s.lines }
func (s *webChatSession) Stdout() io.Writer        { return s.outPipe }
func (s *webChatSession) Stderr() io.Writer        { return s.errPipe }
func (s *webChatSession) Held() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.held
	s.held = nil
	return out
}

// tools.Approver implementation
func (s *webChatSession) Approve(ctx context.Context, command string, safe bool) (bool, error) {
	select {
	case <-ctx.Done():
		return false, ctx.Err()
	case <-s.approvalLock:
	}
	defer func() { s.approvalLock <- struct{}{} }()
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if safe {
		return true, nil
	}

	s.SetActivity("waiting for approval")
	defer s.SetActivity("running bash")

	id := randomShortID()
	prompt := webui.ApprovalPrompt{
		ID:        id,
		Command:   command,
		Safe:      false,
		CreatedAt: time.Now().UTC(),
	}
	pa := &pendingApproval{
		prompt: prompt,
		ch:     make(chan webui.ApprovalDecisionRequest, 4),
	}
	s.mu.Lock()
	s.approvals[id] = pa
	s.mu.Unlock()
	s.broker.Publish(webui.Event{Type: "approval_request", Data: prompt})

	defer func() {
		s.mu.Lock()
		delete(s.approvals, id)
		s.mu.Unlock()
		s.broker.Publish(webui.Event{Type: "approval_resolved", Data: map[string]any{"id": id}})
	}()

	for {
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case decision := <-pa.ch:
			if note := strings.TrimSpace(decision.Note); note != "" {
				s.mu.Lock()
				s.held = append(s.held, note)
				s.mu.Unlock()
				s.Notice("(noted for the model)")
			}
			return decision.Approved, nil
		}
	}
}

func (s *webChatSession) ResolveApproval(id string, req webui.ApprovalDecisionRequest) error {
	s.mu.Lock()
	pa, ok := s.approvals[id]
	s.mu.Unlock()
	if !ok {
		return fmt.Errorf("approval %q is no longer pending", id)
	}
	select {
	case pa.ch <- req:
		return nil
	default:
		return fmt.Errorf("approval %q already answered", id)
	}
}

// provider.Output + chatPresenter implementation
func (s *webChatSession) Reply(string)      {}
func (s *webChatSession) Commentary(string) {}
func (s *webChatSession) FlushReply()       {}
func (s *webChatSession) Query(string)      {}
func (s *webChatSession) Progress(phase string) {
	s.SetActivity(phase)
}
func (s *webChatSession) Action(text string) {
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	s.mu.Lock()
	if n := len(s.timeline); n > 0 {
		last := s.timeline[n-1]
		if last.Kind == "hosted_action" && strings.TrimSpace(last.Text) == text {
			s.mu.Unlock()
			return
		}
		if last.Kind == "tool" {
			firstWord := text
			if i := strings.IndexAny(text, " \t\n"); i >= 0 {
				firstWord = text[:i]
			}
			if (last.Name != "" && last.Name == firstWord) || strings.TrimSpace(last.Description) == text {
				s.mu.Unlock()
				return
			}
		}
	}
	item := webui.TimelineItem{
		ID:        s.nextID("action"),
		Kind:      "action",
		Timestamp: time.Now().UTC(),
		Text:      text,
	}
	s.timeline = append(s.timeline, item)
	s.mu.Unlock()
	s.broker.Publish(webui.Event{Type: "item_upsert", Data: item})
}
func (s *webChatSession) Notice(text string) {
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	s.appendItem(webui.TimelineItem{Kind: "notice", Text: text})
}
func (s *webChatSession) Warning(text string) {
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	s.appendItem(webui.TimelineItem{Kind: "warning", Text: text})
}
func (s *webChatSession) Statistics(string) {}
func (s *webChatSession) AgentTaskResult(name, taskID string, task *string, conclusion string, truncated bool) {
	_ = s.deliverAgentTaskResult(name, taskID, task, conclusion, truncated)
}

func (s *webChatSession) deliverAgentTaskResult(name, taskID string, task *string, conclusion string, truncated bool) bool {
	// Keep worker output out of the main chat timeline (users can inspect the
	// worker's own nested session in the sidebar or the Workers drawer).
	// Reactively wake up or notify the manager so it presents the final outcome
	// cleanly in the main chat without blocking in `agents wait`.
	trimmed := strings.TrimSpace(conclusion)
	note := fmt.Sprintf("[from kh:%s] Worker finished task %s (worker output is not shown directly in the main chat; present the final result and embed any generated workspace files/images cleanly in your reply).\nConclusion:\n%s", name, taskID, trimmed)
	if trimmed == "" {
		note = fmt.Sprintf("[from kh:%s] Worker finished task %s with no conclusion text (worker output is not shown directly in the main chat; let the user know the outcome).", name, taskID)
	}
	return s.DeliverWorkerNotification(note)
}

// startTurnLocked starts a turn goroutine under s.mu and drains pendingNotes
// via finishTurnLocked when the turn finishes.
func (s *webChatSession) startTurnLocked(activity string, fn func(context.Context)) {
	turnCtx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	s.running = true
	s.activity = activity
	s.turnCancel = cancel
	s.turnDone = done
	go func() {
		defer close(done)
		defer func() {
			cancel()
			s.finishTurn()
		}()
		fn(turnCtx)
	}()
}

func (s *webChatSession) finishTurn() {
	s.mu.Lock()
	s.finishTurnLocked()
	s.mu.Unlock()
	s.publishStatus()
	if s.onTurnFinished != nil {
		s.onTurnFinished()
	}
}

func (s *webChatSession) finishTurnLocked() {
	s.pendingImagePreview = ""
	if !s.closed && s.chat != nil && len(s.pendingNotes) > 0 {
		note := s.pendingNotes[0]
		s.pendingNotes[0] = ""
		s.pendingNotes = s.pendingNotes[1:]
		s.startTurnLocked("reviewing worker result", func(turnCtx context.Context) {
			if err := s.chat.turn(turnCtx, note); err != nil {
				s.appendError(err.Error())
			}
		})
		return
	}
	s.running = false
	s.activity = ""
	s.turnCancel = nil
	s.turnDone = nil
}

// DeliverWorkerNotification wakes an idle manager with a worker's completion
// result, or queues it in pendingNotes if a turn is currently active.
func (s *webChatSession) DeliverWorkerNotification(note string) bool {
	s.mu.Lock()
	if s.closed || s.chat == nil {
		s.mu.Unlock()
		return false
	}
	if s.running {
		s.pendingNotes = append(s.pendingNotes, note)
		s.mu.Unlock()
		return true
	}
	s.startTurnLocked("reviewing worker result", func(turnCtx context.Context) {
		if err := s.chat.turn(turnCtx, note); err != nil {
			s.appendError(err.Error())
		}
	})
	s.mu.Unlock()

	s.publishStatus()
	return true
}
func (s *webChatSession) StartActivity(phase string) { s.SetActivity(phase) }
func (s *webChatSession) StopActivity()              { s.SetActivity("") }
func (s *webChatSession) SetActivity(phase string) {
	s.mu.Lock()
	if s.activity == phase {
		s.mu.Unlock()
		return
	}
	s.activity = phase
	running := s.running
	s.mu.Unlock()
	s.broker.Publish(webui.Event{Type: "status", Data: map[string]any{"running": running, "activity": phase}})
}

func (s *webChatSession) publishStatus() {
	s.mu.Lock()
	running := s.running
	activity := s.activity
	s.mu.Unlock()
	s.broker.Publish(webui.Event{Type: "status", Data: map[string]any{"running": running, "activity": activity}})
}

func (s *webChatSession) appendError(msg string) {
	s.appendItem(webui.TimelineItem{Kind: "error", Text: msg})
}

func (s *webChatSession) appendItem(item webui.TimelineItem) {
	s.mu.Lock()
	if item.ID == "" {
		item.ID = s.nextID(item.Kind)
	}
	if item.Timestamp.IsZero() {
		item.Timestamp = time.Now().UTC()
	}
	s.timeline = append(s.timeline, item)
	s.mu.Unlock()
	s.broker.Publish(webui.Event{Type: "item_upsert", Data: item})
}

func (s *webChatSession) handleTurnEvent(ev provider.Event) {
	switch ev.Type {
	case "user_message":
		// Reactive worker notifications already display as dedicated Worker Result cards.
		if strings.HasPrefix(ev.Text, "[from kh:") {
			return
		}
		s.mu.Lock()
		img := s.pendingImagePreview
		s.pendingImagePreview = ""
		item := webui.TimelineItem{
			ID:           s.nextID("user"),
			Kind:         "user",
			Timestamp:    time.Now().UTC(),
			Text:         ev.Text,
			ImagePreview: img,
			LoadedSkill:  ev.LoadedSkill,
		}
		s.timeline = append(s.timeline, item)
		s.mu.Unlock()
		s.broker.Publish(webui.Event{Type: "item_upsert", Data: item})

	case "tool_result":
		s.applyToolResult(ev)
	}
}

func (s *webChatSession) applyToolResult(ev provider.Event) {
	s.mu.Lock()
	var updated *webui.TimelineItem
	for i := len(s.timeline) - 1; i >= 0; i-- {
		if s.timeline[i].Kind == "tool" && s.timeline[i].CallID == ev.CallID {
			s.timeline[i].Output = ev.Text
			s.timeline[i].IsError = ev.IsError
			if ev.IsError {
				s.timeline[i].Status = "error"
			} else {
				s.timeline[i].Status = "done"
			}
			if ev.DurationMs > 0 {
				s.timeline[i].DurationMs = ev.DurationMs
			} else if !s.timeline[i].Timestamp.IsZero() {
				dur := time.Since(s.timeline[i].Timestamp).Milliseconds()
				if dur < 0 {
					dur = 0
				}
				s.timeline[i].DurationMs = dur
			}
			copyItem := s.timeline[i]
			updated = &copyItem
			break
		}
	}
	s.mu.Unlock()
	if updated != nil {
		s.broker.Publish(webui.Event{Type: "item_upsert", Data: *updated})
	}
}

func (s *webChatSession) handleProviderEvent(ev provider.Event) {
	switch ev.Type {
	case "attempt_start":
		s.mu.Lock()
		s.activeAttemptID = ev.AttemptID
		s.mu.Unlock()

	case "assistant_delta":
		kind := "assistant"
		if ev.Phase == "commentary" {
			kind = "commentary"
		}
		s.mu.Lock()
		idx := -1
		for i := len(s.timeline) - 1; i >= 0; i-- {
			if s.timeline[i].MessageID == ev.MessageID && s.timeline[i].Kind == kind {
				idx = i
				break
			}
		}
		var itemID string
		if idx == -1 {
			itemID = s.nextID(kind)
			item := webui.TimelineItem{
				ID:        itemID,
				Kind:      kind,
				Timestamp: time.Now().UTC(),
				MessageID: ev.MessageID,
				Text:      ev.Text,
				Streaming: true,
				Status:    "streaming",
			}
			s.timeline = append(s.timeline, item)
			if ev.AttemptID != "" {
				s.attemptItems[ev.AttemptID] = append(s.attemptItems[ev.AttemptID], itemID)
			}
			s.mu.Unlock()
			s.broker.Publish(webui.Event{Type: "item_upsert", Data: item})
			return
		}
		s.timeline[idx].Text += ev.Text
		itemID = s.timeline[idx].ID
		s.mu.Unlock()
		s.broker.Publish(webui.Event{
			Type: "assistant_delta",
			Data: map[string]any{
				"id":         itemID,
				"message_id": ev.MessageID,
				"kind":       kind,
				"delta":      ev.Text,
			},
		})

	case "assistant_end":
		s.mu.Lock()
		var updated *webui.TimelineItem
		for i := len(s.timeline) - 1; i >= 0; i-- {
			if s.timeline[i].MessageID == ev.MessageID {
				s.timeline[i].Streaming = false
				s.timeline[i].Status = ev.Status
				copyItem := s.timeline[i]
				updated = &copyItem
				break
			}
		}
		s.mu.Unlock()
		if updated != nil {
			s.broker.Publish(webui.Event{Type: "item_upsert", Data: *updated})
		}

	case "attempt_end":
		if ev.Status == "interrupted" || ev.Status == "failed" {
			s.mu.Lock()
			ids := s.attemptItems[ev.AttemptID]
			delete(s.attemptItems, ev.AttemptID)
			if len(ids) > 0 {
				drop := make(map[string]bool, len(ids))
				for _, id := range ids {
					drop[id] = true
				}
				filtered := s.timeline[:0]
				for _, it := range s.timeline {
					if drop[it.ID] {
						continue
					}
					filtered = append(filtered, it)
				}
				s.timeline = filtered
			}
			s.mu.Unlock()
			if len(ids) > 0 {
				s.broker.Publish(webui.Event{Type: "state", Data: s.Snapshot()})
			}
		} else {
			s.mu.Lock()
			delete(s.attemptItems, ev.AttemptID)
			s.mu.Unlock()
		}

	case "tool_call":
		desc := strings.Join(tools.DescribeCall(ev.Name, ev.Input), "; ")
		s.mu.Lock()
		item := webui.TimelineItem{
			ID:          s.nextID("tool"),
			Kind:        "tool",
			Timestamp:   time.Now().UTC(),
			CallID:      ev.CallID,
			Name:        ev.Name,
			Description: desc,
			Input:       append(json.RawMessage(nil), ev.Input...),
			Status:      "running",
		}
		s.timeline = append(s.timeline, item)
		if ev.AttemptID != "" {
			s.attemptItems[ev.AttemptID] = append(s.attemptItems[ev.AttemptID], item.ID)
		}
		s.mu.Unlock()
		s.SetActivity(formatToolActivity(ev.Name, desc))
		s.broker.Publish(webui.Event{Type: "item_upsert", Data: item})

	case "tool_result":
		s.applyToolResult(ev)

	case "hosted_action":
		s.appendItem(webui.TimelineItem{
			Kind: "hosted_action",
			Name: ev.Name,
			Text: ev.Text,
		})
	}
}

func formatToolActivity(name, desc string) string {
	name = strings.TrimSpace(name)
	desc = strings.Join(strings.Fields(desc), " ")
	var label string
	switch {
	case desc == "":
		if name == "" {
			return "running tool"
		}
		label = "running " + name
	case strings.HasPrefix(desc, "$ "):
		detail := strings.TrimSpace(strings.TrimPrefix(desc, "$ "))
		if name != "" && detail != "" {
			label = "running " + name + ": " + detail
		} else if name != "" {
			label = "running " + name
		} else {
			label = "running " + detail
		}
	case name != "" && (desc == name || strings.HasPrefix(desc, name+" ")):
		rest := strings.TrimSpace(strings.TrimPrefix(desc, name))
		if rest != "" {
			label = "running " + name + ": " + rest
		} else {
			label = "running " + name
		}
	case strings.HasPrefix(desc, "tool "):
		detail := strings.TrimSpace(strings.TrimPrefix(desc, "tool "))
		if detail != "" {
			label = "running " + detail
		} else {
			label = "running tool"
		}
	default:
		if name != "" {
			label = "running " + name + ": " + desc
		} else {
			label = "running " + desc
		}
	}
	return truncateActivity(label, 72)
}

func truncateActivity(s string, maxRunes int) string {
	if maxRunes <= 0 || utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	runes := []rune(s)
	if maxRunes == 1 {
		return "…"
	}
	return strings.TrimSpace(string(runes[:maxRunes-1])) + "…"
}

func (s *webChatSession) handleMemoryRecall(bytes int, summary, _ string, trace memory.RecallTrace, elapsed time.Duration) {
	used := bytes > 0
	traceCopy := trace
	s.mu.Lock()
	s.lastMemoryUsed = used
	s.lastMemoryBytes = bytes
	s.lastMemorySummary = summary
	s.lastRecallTrace = &traceCopy
	s.lastRecallElapsedMs = elapsed.Milliseconds()
	s.mu.Unlock()
	s.broker.Publish(webui.Event{
		Type: "memory_recall",
		Data: map[string]any{
			"used":    used,
			"bytes":   bytes,
			"summary": summary,
		},
	})
}

func (s *webChatSession) handleTurnStats(stats provider.Stats, elapsed time.Duration) {
	ts := &webui.TurnStats{
		Attempts:      stats.Attempts,
		Completed:     stats.Completed,
		UsageReports:  stats.UsageReports,
		InTokens:      stats.In,
		CachedTokens:  stats.Cached,
		OutTokens:     stats.Out,
		ThinkTokens:   stats.Think,
		ContextTokens: stats.Context,
		WindowTokens:  stats.Window,
		TTFTMs:        stats.TTFT.Milliseconds(),
		ElapsedMs:     elapsed.Milliseconds(),
		Summary:       turnStatistics(stats, elapsed, s.chat != nil && s.chat.learn != nil),
	}
	s.mu.Lock()
	s.lastStats = ts
	s.mu.Unlock()
	s.broker.Publish(webui.Event{Type: "stats", Data: ts})
}

func (s *webChatSession) hydrateFromHistory(id string, p provider.Provider) {
	archivePath := filepath.Join(session.Folder(), id+".jsonl")
	if f, err := os.Open(archivePath); err == nil {
		defer f.Close()
		var records []session.ArchiveRecord
		if err := session.ReadArchive(f, func(rec session.ArchiveRecord) error {
			records = append(records, rec)
			return nil
		}); err == nil && len(records) > 0 {
			s.replayArchiveRecords(records)
			return
		}
	}
	// Fallback for legacy sessions without a JSONL event archive.
	p.Replay(&webReplayOutput{s: s})
}

func (s *webChatSession) replayArchiveRecords(records []session.ArchiveRecord) {
	// Identify failed/interrupted attempts so rolled-back partials are skipped.
	rolledBack := map[string]bool{}
	for _, r := range records {
		if r.Type == "attempt_end" && (r.Status == "failed" || r.Status == "interrupted") && r.AttemptID != "" {
			rolledBack[r.AttemptID] = true
		}
	}
	for _, r := range records {
		if r.AttemptID != "" && rolledBack[r.AttemptID] {
			continue
		}
		switch r.Type {
		case "user_message":
			if strings.HasPrefix(r.Text, "[from kh:") {
				continue
			}
			s.timeline = append(s.timeline, webui.TimelineItem{
				ID:          s.nextID("user"),
				Kind:        "user",
				LoadedSkill: r.LoadedSkill,
				Timestamp:   r.Timestamp,
				Text:        r.Text,
			})
		case "assistant_delta":
			kind := "assistant"
			if r.Phase == "commentary" {
				kind = "commentary"
			}
			idx := -1
			for i := len(s.timeline) - 1; i >= 0; i-- {
				if s.timeline[i].MessageID == r.MessageID && s.timeline[i].Kind == kind {
					idx = i
					break
				}
			}
			if idx == -1 {
				s.timeline = append(s.timeline, webui.TimelineItem{
					ID:        s.nextID(kind),
					Kind:      kind,
					Timestamp: r.Timestamp,
					MessageID: r.MessageID,
					Text:      r.Text,
					Status:    "completed",
				})
			} else {
				s.timeline[idx].Text += r.Text
			}
		case "assistant_end":
			for i := len(s.timeline) - 1; i >= 0; i-- {
				if s.timeline[i].MessageID == r.MessageID {
					s.timeline[i].Status = r.Status
					s.timeline[i].Streaming = false
					break
				}
			}
		case "tool_call":
			desc := strings.Join(tools.DescribeCall(r.Name, r.Input), "; ")
			s.timeline = append(s.timeline, webui.TimelineItem{
				ID:          s.nextID("tool"),
				Kind:        "tool",
				Timestamp:   r.Timestamp,
				CallID:      r.CallID,
				Name:        r.Name,
				Description: desc,
				Input:       append(json.RawMessage(nil), r.Input...),
				Status:      "done",
			})
		case "tool_result":
			for i := len(s.timeline) - 1; i >= 0; i-- {
				if s.timeline[i].Kind == "tool" && s.timeline[i].CallID == r.CallID {
					s.timeline[i].Output = r.Text
					s.timeline[i].IsError = r.IsError
					if r.IsError {
						s.timeline[i].Status = "error"
					} else {
						s.timeline[i].Status = "done"
					}
					if r.DurationMs > 0 {
						s.timeline[i].DurationMs = r.DurationMs
					} else if !s.timeline[i].Timestamp.IsZero() && !r.Timestamp.IsZero() {
						dur := r.Timestamp.Sub(s.timeline[i].Timestamp).Milliseconds()
						if dur < 0 {
							dur = 0
						}
						s.timeline[i].DurationMs = dur
					}
					break
				}
			}
		case "hosted_action":
			s.timeline = append(s.timeline, webui.TimelineItem{
				ID:        s.nextID("hosted"),
				Kind:      "hosted_action",
				Timestamp: r.Timestamp,
				Name:      r.Name,
				Text:      r.Text,
			})
		case "notice":
			if strings.TrimSpace(r.Text) != "" {
				s.timeline = append(s.timeline, webui.TimelineItem{
					ID:        s.nextID("notice"),
					Kind:      "notice",
					Timestamp: r.Timestamp,
					Text:      r.Text,
				})
			}
		}
	}
}

type webReplayOutput struct{ s *webChatSession }

func (w *webReplayOutput) Query(text string) {
	if strings.HasPrefix(text, "[from kh:") {
		return
	}
	w.s.timeline = append(w.s.timeline, webui.TimelineItem{ID: w.s.nextID("user"), Kind: "user", Text: text})
}
func (w *webReplayOutput) Reply(text string) {
	w.s.timeline = append(w.s.timeline, webui.TimelineItem{ID: w.s.nextID("assistant"), Kind: "assistant", Text: strings.TrimRight(text, "\n"), Status: "completed"})
}
func (w *webReplayOutput) Commentary(text string) {
	w.s.timeline = append(w.s.timeline, webui.TimelineItem{ID: w.s.nextID("commentary"), Kind: "commentary", Text: strings.TrimRight(text, "\n"), Status: "completed"})
}
func (w *webReplayOutput) Action(text string) {
	w.s.timeline = append(w.s.timeline, webui.TimelineItem{ID: w.s.nextID("action"), Kind: "action", Text: text})
}
func (w *webReplayOutput) Notice(text string) {
	w.s.timeline = append(w.s.timeline, webui.TimelineItem{ID: w.s.nextID("notice"), Kind: "notice", Text: text})
}

type webLineWriter struct {
	mu   sync.Mutex
	buf  bytes.Buffer
	emit func(string)
}

func (w *webLineWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.buf.Write(p)
	for {
		b := w.buf.Bytes()
		idx := bytes.IndexByte(b, '\n')
		if idx < 0 {
			break
		}
		line := strings.TrimSpace(string(b[:idx]))
		w.buf.Next(idx + 1)
		if line != "" && w.emit != nil {
			w.emit(line)
		}
	}
	return len(p), nil
}

func validateDataURLImage(dataURL string) (string, error) {
	const prefix = "data:"
	if !strings.HasPrefix(dataURL, prefix) {
		return "", fmt.Errorf("image must be a base64 data URL")
	}
	comma := strings.IndexByte(dataURL, ',')
	if comma < 0 || !strings.Contains(dataURL[:comma], ";base64") {
		return "", fmt.Errorf("image must use base64 encoding")
	}
	raw, err := base64.StdEncoding.DecodeString(dataURL[comma+1:])
	if err != nil {
		return "", fmt.Errorf("invalid base64 image: %w", err)
	}
	return image.Encode(raw)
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
