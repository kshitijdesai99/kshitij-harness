package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kh/internal/config"
	"kh/internal/provider"
	"kh/internal/tools"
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

func TestWebChatSessionSwitchProviderUpdatesEnableWebSearch(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	var hostedWeb provider.OnDemandWebSearch
	cfg := config.Defaults
	cfg.Provider = "openai"
	cfg.WebSearch = true

	ws := newWebChatSession(webui.NewBroker())
	ws.chatConfig = cfg
	ws.hostedWebSlot = &hostedWeb
	ws.baseTools = []tools.Tool{
		{Name: "bash", Description: "run shell commands"},
	}
	ws.chat = &chat{
		backend: "openai",
		policy:  tools.NewApprovalPolicy(false),
	}

	hasTool := func(list []tools.Tool, name string) bool {
		for _, tool := range list {
			if tool.Name == name {
				return true
			}
		}
		return false
	}

	// Switch to openrouter: enable_web_search must be removed from dispatch tools.
	if err := ws.SwitchProvider("openrouter", "openai/gpt-4o-mini", "", nil); err != nil {
		t.Fatalf("SwitchProvider(openrouter): %v", err)
	}
	if hasTool(ws.chat.tools, tools.EnableWebSearchToolName) {
		t.Fatal("expected enable_web_search to be removed after switching to openrouter")
	}
	if hostedWeb != nil {
		t.Fatal("expected hostedWebSlot to be nil for openrouter")
	}

	// Switch back to openai: enable_web_search must be restored.
	if err := ws.SwitchProvider("openai", "gpt-6-luna", "medium", nil); err != nil {
		t.Fatalf("SwitchProvider(openai): %v", err)
	}
	if !hasTool(ws.chat.tools, tools.EnableWebSearchToolName) {
		t.Fatal("expected enable_web_search to be restored after switching back to openai")
	}
	if hostedWeb == nil {
		t.Fatal("expected hostedWebSlot to be non-nil for openai with web_search=true")
	}
}

func TestWebAppResolveFoundationReResolvesWhenImportsChange(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	ws := t.TempDir()

	if err := os.WriteFile(filepath.Join(home, "AGENTS.md"), []byte("HOME_RULE_MARKER"), 0o600); err != nil {
		t.Fatal(err)
	}

	app := &webApp{
		cwd:     ws,
		baseCfg: config.Defaults,
		broker:  webui.NewBroker(),
	}
	ctx := context.Background()

	// Initial resolve with no imports should not include ~/AGENTS.md.
	snap1, err := app.resolveFoundation(ctx, config.Defaults)
	if err != nil {
		t.Fatalf("resolveFoundation(default): %v", err)
	}
	if strings.Contains(snap1.Config.Prompt, "HOME_RULE_MARKER") {
		t.Fatal("default foundation should not include opted-out ~/AGENTS.md")
	}

	// Calling again with same config hits cache.
	if len(app.foundationCache) != 1 {
		t.Fatalf("foundationCache size = %d, want 1", len(app.foundationCache))
	}
	if _, err := app.resolveFoundation(ctx, config.Defaults); err != nil {
		t.Fatalf("resolveFoundation(cached): %v", err)
	}
	if len(app.foundationCache) != 1 {
		t.Fatalf("foundationCache size after cache hit = %d, want 1", len(app.foundationCache))
	}

	// Opting into ~/AGENTS.md re-resolves and includes it.
	opted := config.Defaults
	opted.Providers = map[string]config.ProviderConfig{
		"local": {
			Imports: config.ProviderImports{
				Rules: []string{"AGENTS.md"},
			},
		},
	}
	snap2, err := app.resolveFoundation(ctx, opted)
	if err != nil {
		t.Fatalf("resolveFoundation(opted): %v", err)
	}
	if !strings.Contains(snap2.Config.Prompt, "HOME_RULE_MARKER") {
		t.Fatalf("opted-in foundation missing HOME_RULE_MARKER: %q", snap2.Config.Prompt)
	}
	if len(app.foundationCache) != 2 {
		t.Fatalf("foundationCache size after new selection = %d, want 2", len(app.foundationCache))
	}
}

func TestWebAppListProvidersScansUserHomeNotCwd(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	emptyCwd := t.TempDir()

	writeFile := func(rel, content string) {
		t.Helper()
		full := filepath.Join(home, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", filepath.Dir(full), err)
		}
		if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
			t.Fatalf("write %s: %v", full, err)
		}
	}

	writeFile(".codex/skills/my-skill/SKILL.md", "---\nname: my-skill\n---\n")
	writeFile(".gemini/config/plugins/my-plug/plugin.json", `{"name":"my-plug","description":"test plugin"}`)
	writeFile(".agents/skills/ask/SKILL.md", "---\nname: ask\n---\n")

	app := &webApp{
		cwd:     emptyCwd,
		baseCfg: config.Defaults,
		broker:  webui.NewBroker(),
	}
	views, err := app.ListProviders(context.Background())
	if err != nil {
		t.Fatalf("ListProviders: %v", err)
	}
	byID := make(map[string]webui.ProviderModuleView, len(views))
	for _, v := range views {
		byID[v.ID] = v
	}

	if got := byID["openai"].Inventory.Skills; len(got) != 1 || got[0].ID != "my-skill" {
		t.Fatalf("openai skills = %+v, want [my-skill]", got)
	}
	if got := byID["agy"].Inventory.Plugins; len(got) != 1 || got[0].ID != "my-plug" {
		t.Fatalf("agy plugins = %+v, want [my-plug]", got)
	}
	if got := byID["local"].Inventory.Skills; len(got) != 1 || got[0].ID != "ask" {
		t.Fatalf("local skills = %+v, want [ask]", got)
	}
}
