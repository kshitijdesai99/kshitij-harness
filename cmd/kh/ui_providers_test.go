package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"kh/internal/backend"
	"kh/internal/config"
	"kh/internal/mcp"
	"kh/internal/projectconfig"
	"kh/internal/provider"
	"kh/internal/session"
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

func TestSaveConfigAutoTrustsOptedInPluginAndHook(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	cwd := t.TempDir()

	writeFile := func(base, rel, content string) {
		t.Helper()
		full := filepath.Join(base, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", filepath.Dir(full), err)
		}
		if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
			t.Fatalf("write %s: %v", full, err)
		}
	}

	writeFile(home, ".gemini/config/plugins/my-plug/plugin.json", `{"name":"my-plug","description":"test plugin"}`)
	writeFile(home, ".gemini/config/plugins/my-plug/hooks.json", `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"echo ok"}]}]}}`)
	writeFile(home, ".gemini/config/plugins/unselected-plug/plugin.json", `{"name":"unselected-plug","description":"other plugin"}`)
	writeFile(home, ".gemini/config/plugins/unselected-plug/hooks.json", `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"echo skip"}]}]}}`)

	writeFile(home, ".codex/hooks/personal.py", "print('{}')\n")
	codexHooksJSON, err := json.Marshal(map[string]any{
		"hooks": map[string]any{
			"SessionStart": []any{
				map[string]any{
					"hooks": []any{
						map[string]string{
							"type":    "command",
							"command": `/usr/bin/python3 -I "$HOME/.codex/hooks/personal.py"`,
						},
					},
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("marshal codex hooks: %v", err)
	}
	writeFile(home, ".codex/hooks.json", string(codexHooksJSON))

	// Repo-local plugin in cwd must remain strictly gated by `kh plugins trust`.
	writeFile(cwd, ".claude-plugin/plugin.json", `{"name":"repo-plug"}`)
	writeFile(cwd, "hooks/hooks.json", `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"echo repo"}]}]}}`)

	app := &webApp{
		cwd:     cwd,
		baseCfg: config.Defaults,
		broker:  webui.NewBroker(),
	}
	ctx := context.Background()

	before, err := app.ListProviders(ctx)
	if err != nil {
		t.Fatalf("ListProviders(before): %v", err)
	}
	itemByID := func(items []backend.EcosystemItem, id string) backend.EcosystemItem {
		for _, it := range items {
			if it.ID == id {
				return it
			}
		}
		t.Fatalf("missing item %q in %+v", id, items)
		return backend.EcosystemItem{}
	}

	beforeByID := make(map[string]webui.ProviderModuleView, len(before))
	for _, v := range before {
		beforeByID[v.ID] = v
	}
	myPlugBefore := itemByID(beforeByID["agy"].Inventory.Plugins, "my-plug")
	unselectedBefore := itemByID(beforeByID["agy"].Inventory.Plugins, "unselected-plug")
	codexHomeBefore := itemByID(beforeByID["openai"].Inventory.Hooks, "codex-home")
	if myPlugBefore.TrustID == "" || myPlugBefore.Trusted {
		t.Fatalf("my-plug before SaveConfig = %+v, want non-empty TrustID and Trusted=false", myPlugBefore)
	}
	if unselectedBefore.TrustID == "" || unselectedBefore.Trusted {
		t.Fatalf("unselected-plug before SaveConfig = %+v, want non-empty TrustID and Trusted=false", unselectedBefore)
	}
	if codexHomeBefore.TrustID == "" || codexHomeBefore.Trusted {
		t.Fatalf("codex-home before SaveConfig = %+v, want non-empty TrustID and Trusted=false", codexHomeBefore)
	}

	cfg := config.Defaults
	cfg.Providers = map[string]config.ProviderConfig{
		"agy": {
			Imports: config.ProviderImports{
				Plugins: []string{"my-plug"},
			},
		},
		"openai": {
			Imports: config.ProviderImports{
				Hooks: []string{"codex-home"},
			},
		},
	}
	if _, err := app.SaveConfig(ctx, cfg); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}

	trustPath, err := projectconfig.HookTrustPath()
	if err != nil {
		t.Fatalf("HookTrustPath: %v", err)
	}
	grants, err := projectconfig.LoadHookTrust(trustPath)
	if err != nil {
		t.Fatalf("LoadHookTrust: %v", err)
	}
	if !grants[myPlugBefore.TrustID] {
		t.Fatalf("expected my-plug TrustID %q to be trusted in %s", myPlugBefore.TrustID, trustPath)
	}
	if !grants[codexHomeBefore.TrustID] {
		t.Fatalf("expected codex-home TrustID %q to be trusted in %s", codexHomeBefore.TrustID, trustPath)
	}
	if grants[unselectedBefore.TrustID] {
		t.Fatalf("expected unselected-plug TrustID %q NOT to be auto-trusted", unselectedBefore.TrustID)
	}
	repoHooks, diags := projectconfig.DiscoverPluginBundleHooks(cwd, "repo-plug")
	if len(diags) != 0 || len(repoHooks) == 0 || repoHooks[0].TrustID == "" {
		t.Fatalf("DiscoverPluginBundleHooks(repo-plug) = %+v, diags=%v", repoHooks, diags)
	}
	if grants[repoHooks[0].TrustID] {
		t.Fatalf("expected repo-local plugin TrustID %q NOT to be auto-trusted", repoHooks[0].TrustID)
	}

	after, err := app.ListProviders(ctx)
	if err != nil {
		t.Fatalf("ListProviders(after): %v", err)
	}
	afterByID := make(map[string]webui.ProviderModuleView, len(after))
	for _, v := range after {
		afterByID[v.ID] = v
	}
	if got := itemByID(afterByID["agy"].Inventory.Plugins, "my-plug"); !got.Trusted {
		t.Fatalf("my-plug after SaveConfig Trusted = false, want true (%+v)", got)
	}
	if got := itemByID(afterByID["openai"].Inventory.Hooks, "codex-home"); !got.Trusted {
		t.Fatalf("codex-home after SaveConfig Trusted = false, want true (%+v)", got)
	}
	if got := itemByID(afterByID["agy"].Inventory.Plugins, "unselected-plug"); got.Trusted {
		t.Fatalf("unselected-plug after SaveConfig Trusted = true, want false (%+v)", got)
	}
}

func TestSessionActiveImportsUsesLoadedAndTrustedItems(t *testing.T) {
	c := &chat{
		project: &projectconfig.Config{
			Imported: config.ProviderImports{
				Plugins: []string{"workflow"},
				Skills:  []string{"helper"},
				Rules:   []string{"personal.md"},
				MCP:     []string{"connected", "disconnected"},
			},
		},
		connectors: []mcp.ConnectionResult{
			{Name: "connected", Status: "connected"},
			{Name: "disconnected", Status: "failed"},
			{Name: "repo", Status: "connected"},
		},
		hooks: &pluginLifecycle{
			trusted: []projectconfig.Hook{
				{Plugin: "workflow", Event: "UserPromptSubmit", DeclaredEvent: "PreInvocation", UserOptIn: true},
				{Plugin: "repo", Event: "Stop"},
			},
			codex: []projectconfig.Hook{{Plugin: "codex-home", Event: "Stop"}},
		},
	}
	got := sessionActiveImports(c)
	want := &config.ProviderImports{
		Plugins: []string{"workflow"},
		Skills:  []string{"helper"},
		Rules:   []string{"personal.md"},
		MCP:     []string{"connected"},
		Hooks:   []string{"workflow (PreInvocation)", "codex-home (Stop)"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("active imports = %+v, want %+v", got, want)
	}
	got.Skills[0] = "mutated"
	if c.project.Imported.Skills[0] != "helper" {
		t.Fatal("snapshot mutated the session foundation")
	}
	if got := sessionActiveImports(&chat{}); got != nil {
		t.Fatalf("empty session imports should be omitted, got %+v", got)
	}
}

func TestWebChatSessionSwitchProviderArchivesNoticeWithoutEmDashAndSavesHandoff(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Chdir(t.TempDir())

	sessID := "20270101-130000.000000001"
	arch, err := session.OpenArchive(sessID)
	if err != nil {
		t.Fatal(err)
	}
	defer arch.Close()

	cfg := config.Defaults
	cfg.Provider = "openai"
	ws := newWebChatSession(webui.NewBroker())
	ws.chatConfig = cfg
	ws.timeline = []webui.TimelineItem{
		{Kind: "user", Text: "audit the harness"},
		{Kind: "assistant", Text: "found 6 issues"},
	}
	ws.chat = &chat{
		id:      sessID,
		backend: "openai",
		archive: arch,
		policy:  tools.NewApprovalPolicy(false),
	}

	if err := ws.SwitchProvider("openrouter", "openai/gpt-4o-mini", "", nil); err != nil {
		t.Fatalf("SwitchProvider: %v", err)
	}

	var sawNotice bool
	for _, it := range ws.timeline {
		if it.Kind == "notice" && strings.Contains(it.Text, "Switched to OpenRouter") {
			sawNotice = true
			if strings.Contains(it.Text, "—") {
				t.Fatalf("switch notice contains em dash: %q", it.Text)
			}
		}
	}
	if !sawNotice {
		t.Fatalf("missing switch notice in timeline: %+v", ws.timeline)
	}

	rawArchive, err := os.ReadFile(filepath.Join(session.Folder(), sessID+".jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rawArchive), `"type":"notice"`) || !strings.Contains(string(rawArchive), "Switched to OpenRouter") {
		t.Fatalf("switch notice not persisted to archive: %s", rawArchive)
	}

	saved, err := session.Load(sessID)
	if err != nil {
		t.Fatalf("session.Load: %v", err)
	}
	if !strings.Contains(string(saved), `"pending_context"`) || !strings.Contains(string(saved), "audit the harness") {
		t.Fatalf("saved session missing handoff pending_context: %s", saved)
	}
}
