package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"kh/internal/backend"
	"kh/internal/config"
	"kh/internal/learn"
	"kh/internal/memory"
	"kh/internal/provider"
	"kh/internal/webui"
)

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
