package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kh/internal/config"
	"kh/internal/webui"
)

func TestWebAppListProvidersAndSaveProviderKey(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("OPENROUTER_API_KEY", "")

	ws := t.TempDir()
	app := &webApp{
		cwd:     ws,
		baseCfg: config.Defaults,
		broker:  webui.NewBroker(),
	}
	ctx := context.Background()

	views, err := app.ListProviders(ctx)
	if err != nil {
		t.Fatalf("ListProviders: %v", err)
	}
	byID := make(map[string]webui.ProviderModuleView, len(views))
	for _, v := range views {
		byID[v.ID] = v
	}
	for _, want := range []string{"openai", "agy", "openrouter", "local"} {
		v, ok := byID[want]
		if !ok {
			t.Fatalf("missing provider %q in ListProviders", want)
		}
		imp := v.Config.Imports
		if len(imp.Skills) != 0 || len(imp.Plugins) != 0 || len(imp.Hooks) != 0 || len(imp.Rules) != 0 || len(imp.MCP) != 0 {
			t.Fatalf("provider %q expected empty default imports, got %+v", want, imp)
		}
	}
	if byID["openrouter"].AuthStatus.Configured {
		t.Fatalf("expected openrouter unconfigured before saving key, got %+v", byID["openrouter"].AuthStatus)
	}

	const testKey = "sk-or-secret-test-key"
	savedView, err := app.SaveProviderKey(ctx, "openrouter", testKey)
	if err != nil {
		t.Fatalf("SaveProviderKey: %v", err)
	}
	if !savedView.AuthStatus.Configured {
		t.Fatalf("expected configured=true after SaveProviderKey, got %+v", savedView.AuthStatus)
	}
	rawJSON, err := json.Marshal(savedView)
	if err != nil {
		t.Fatalf("marshal savedView: %v", err)
	}
	if strings.Contains(string(rawJSON), testKey) {
		t.Fatalf("SaveProviderKey response leaked raw key")
	}

	keyFile := filepath.Join(home, ".kh", "openrouter.key")
	info, err := os.Stat(keyFile)
	if err != nil {
		t.Fatalf("stat openrouter.key: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("expected openrouter.key mode 0600, got %o", perm)
	}

	if _, err := app.SaveProviderKey(ctx, "openai", "sk-nope"); err == nil {
		t.Fatalf("expected error saving API key for OAuth provider openai")
	}
	if _, err := app.SaveProviderKey(ctx, "unknown", "sk-nope"); err == nil {
		t.Fatalf("expected error saving API key for unknown provider")
	}
	if _, err := app.SaveProviderKey(ctx, "openrouter", "   "); err == nil {
		t.Fatalf("expected error saving empty API key")
	}
}

func TestWebAppSaveConfigAndSnapshotCapabilities(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	app := &webApp{
		cwd:     t.TempDir(),
		baseCfg: config.Defaults,
		broker:  webui.NewBroker(),
	}
	ctx := context.Background()

	// Snapshot includes provider capabilities for active provider.
	snap := app.Snapshot(ctx)
	if snap.Provider != "openai" {
		t.Fatalf("expected normalized provider openai, got %q", snap.Provider)
	}
	if !snap.ProviderCapabilities.Effort || len(snap.ProviderCapabilities.EffortLevels) == 0 {
		t.Fatalf("expected openai effort capabilities in snapshot, got %+v", snap.ProviderCapabilities)
	}

	// SaveConfig accepts openrouter dynamically via backend.Get.
	cfg := config.Defaults
	cfg.Provider = "openrouter"
	cfg.Model = "openai/gpt-4o"
	payload, err := app.SaveConfig(ctx, cfg)
	if err != nil {
		t.Fatalf("SaveConfig(openrouter): %v", err)
	}
	if payload.Config.Provider != "openrouter" {
		t.Fatalf("expected openrouter, got %q", payload.Config.Provider)
	}
	snap = app.Snapshot(ctx)
	if snap.Provider != "openrouter" || snap.ProviderCapabilities.Effort {
		t.Fatalf("expected openrouter with effort=false in snapshot, got provider=%q caps=%+v", snap.Provider, snap.ProviderCapabilities)
	}

	// SaveConfig trims whitespace-only memory_provider to empty string.
	wsMem := config.Defaults
	wsMem.MemoryProvider = "   "
	payload, err = app.SaveConfig(ctx, wsMem)
	if err != nil {
		t.Fatalf("SaveConfig(whitespace memory_provider): %v", err)
	}
	if payload.Config.MemoryProvider != "" {
		t.Fatalf("expected trimmed empty memory_provider, got %q", payload.Config.MemoryProvider)
	}

	// SaveConfig rejects non-model provider "local" and unknown memory_provider.
	bad := config.Defaults
	bad.Provider = "local"
	if _, err := app.SaveConfig(ctx, bad); err == nil {
		t.Fatalf("expected error saving non-model provider local")
	}
	badMem := config.Defaults
	badMem.MemoryProvider = "nonexistent"
	if _, err := app.SaveConfig(ctx, badMem); err == nil {
		t.Fatalf("expected error saving unknown memory_provider")
	}
}
