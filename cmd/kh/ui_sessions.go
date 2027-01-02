package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"kh/internal/backend"
	"kh/internal/config"
	"kh/internal/learn"
	"kh/internal/memory"
	"kh/internal/provider"
	"kh/internal/session"
	"kh/internal/tools"
	"kh/internal/webui"
)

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
