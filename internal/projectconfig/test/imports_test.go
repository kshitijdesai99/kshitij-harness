package projectconfig_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kh/internal/projectconfig"
)

func TestStrictOptInDefaultLoadsZeroHomeItems(t *testing.T) {
	home := t.TempDir()
	repoDir := filepath.Join(home, "work", "my-repo")
	if err := os.MkdirAll(repoDir, 0o755); err != nil {
		t.Fatal(err)
	}

	write(t, repoDir, "AGENTS.md", "REPO_RULE_SENTINEL")
	write(t, home, "AGENTS.md", "HOME_RULE_SENTINEL")
	write(t, home, ".agents/skills/ask/SKILL.md", "---\nname: ask\ndescription: Ask\n---\nASK_BODY")
	write(t, home, ".codex/skills/x/SKILL.md", "---\nname: x\ndescription: X\n---\nX_BODY")

	cfg, err := projectconfig.LoadWithOptions(repoDir, projectconfig.LoadOptions{
		HomeDir:           home,
		SkipHomeAncestors: true,
		Selected:          nil,
	})
	if err != nil {
		t.Fatalf("LoadWithOptions error: %v", err)
	}

	if !strings.Contains(cfg.Prompt, "REPO_RULE_SENTINEL") {
		t.Fatalf("expected repo AGENTS.md in Prompt, got: %q", cfg.Prompt)
	}
	if strings.Contains(cfg.Prompt, "HOME_RULE_SENTINEL") {
		t.Fatalf("expected ~/AGENTS.md NOT to be loaded, got: %q", cfg.Prompt)
	}
	if _, ok := cfg.Commands["ask"]; ok {
		t.Fatal("expected unselected ~/.agents/skills/ask NOT to be loaded")
	}
	if _, ok := cfg.Commands["x"]; ok {
		t.Fatal("expected unselected ~/.codex/skills/x NOT to be loaded")
	}
}

func TestOptInSelectedItemsAndAgyPluginBundle(t *testing.T) {
	home := t.TempDir()
	repoDir := filepath.Join(home, "work", "my-repo")
	if err := os.MkdirAll(repoDir, 0o755); err != nil {
		t.Fatal(err)
	}

	askPath := write(t, home, ".agents/skills/ask/SKILL.md", "---\nname: ask\ndescription: Ask skill\n---\nASK_SKILL_BODY")
	write(t, home, ".agents/skills/unselected/SKILL.md", "---\nname: unselected\ndescription: Unselected\n---\nUNSELECTED_BODY")

	plugDir := filepath.Join(home, ".gemini", "config", "plugins", "my-plug")
	write(t, plugDir, "plugin.json", `{"name":"my-plug"}`)
	write(t, plugDir, "skills/p-skill/SKILL.md", "---\nname: p-skill\ndescription: Plugin skill\n---\nPLUGIN_SKILL_BODY")
	write(t, plugDir, "rules/p-rule.md", "PLUGIN_RULE_SENTINEL")
	write(t, plugDir, "hooks.json", `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"echo should-not-load"}]}]}}`)

	cfg, err := projectconfig.LoadWithOptions(repoDir, projectconfig.LoadOptions{
		HomeDir:           home,
		SkipHomeAncestors: true,
		Selected: []projectconfig.SelectedImport{
			{
				Provider: "local",
				ID:       "ask",
				Name:     "ask",
				Path:     askPath,
				Facet:    "skills",
			},
			{
				Provider:  "agy",
				ID:        "my-plug",
				Name:      "my-plug",
				Path:      filepath.Join(plugDir, "plugin.json"),
				Facet:     "plugins",
				BundleDir: plugDir,
			},
		},
	})
	if err != nil {
		t.Fatalf("LoadWithOptions error: %v", err)
	}

	if _, ok := cfg.Commands["ask"]; !ok {
		t.Fatalf("expected selected skill 'ask' to be loaded, commands=%v", cfg.CommandNames())
	}
	if _, ok := cfg.Commands["p-skill"]; !ok {
		t.Fatalf("expected plugin skill 'p-skill' to be loaded, commands=%v", cfg.CommandNames())
	}
	if _, ok := cfg.Commands["unselected"]; ok {
		t.Fatal("expected unselected sibling skill NOT to be loaded")
	}
	if !strings.Contains(cfg.Prompt, "PLUGIN_RULE_SENTINEL") {
		t.Fatalf("expected plugin rule to be loaded in Prompt, got: %q", cfg.Prompt)
	}
	if len(cfg.Hooks) != 1 || cfg.Hooks[0].Event != "Stop" || cfg.Hooks[0].TrustID == "" {
		t.Fatalf("expected agy plugin hooks.json to be loaded with TrustID, got hooks=%+v", cfg.Hooks)
	}
}

func TestOptInAgyPluginAntigravityHooks(t *testing.T) {
	home := t.TempDir()
	repoDir := filepath.Join(home, "work", "my-repo")
	if err := os.MkdirAll(repoDir, 0o755); err != nil {
		t.Fatal(err)
	}

	plugDir := filepath.Join(home, ".gemini", "config", "plugins", "kshitij-workflow")
	write(t, plugDir, "plugin.json", `{"name":"kshitij-workflow"}`)
	write(t, plugDir, "hooks.json", `{
  "mode-nudge": {
    "PreInvocation": [
      { "type": "command", "command": "/usr/bin/python3 -I ./scripts/mode_nudge.py", "timeout": 5 }
    ]
  },
  "session-workspace": {
    "SessionStart": [
      { "type": "command", "command": "/usr/bin/python3 -I ./scripts/session_workspace.py", "timeout": 5 }
    ],
    "PreInvocation": [
      { "type": "command", "command": "/usr/bin/python3 -I ./scripts/session_workspace.py", "timeout": 5 }
    ],
    "Stop": [
      { "type": "command", "command": "/usr/bin/python3 -I ./scripts/session_workspace.py", "timeout": 5 }
    ]
  }
}`)

	opts := projectconfig.LoadOptions{
		HomeDir:           home,
		SkipHomeAncestors: true,
		Selected: []projectconfig.SelectedImport{
			{
				Provider:  "agy",
				ID:        "kshitij-workflow",
				Name:      "kshitij-workflow",
				Path:      filepath.Join(plugDir, "plugin.json"),
				Facet:     "plugins",
				BundleDir: plugDir,
			},
		},
	}

	cfg1, err := projectconfig.LoadWithOptions(repoDir, opts)
	if err != nil {
		t.Fatalf("LoadWithOptions #1 error: %v", err)
	}
	if len(cfg1.Hooks) != 4 {
		t.Fatalf("expected 4 antigravity hooks, got %d: %+v warnings=%v", len(cfg1.Hooks), cfg1.Hooks, cfg1.Warnings)
	}

	events := map[string]int{}
	trustID := cfg1.Hooks[0].TrustID
	if trustID == "" {
		t.Fatal("expected non-empty TrustID")
	}
	for _, h := range cfg1.Hooks {
		events[h.Event]++
		if !h.UserOptIn {
			t.Fatalf("selected hook not marked UserOptIn: %+v", h)
		}
		if h.Protocol != "antigravity" {
			t.Fatalf("expected Protocol=antigravity, got %q for %+v", h.Protocol, h)
		}
		if h.Plugin != "kshitij-workflow" {
			t.Fatalf("expected Plugin=kshitij-workflow, got %q", h.Plugin)
		}
		if h.TrustID != trustID {
			t.Fatalf("expected shared TrustID %q, got %q", trustID, h.TrustID)
		}
	}
	if events["SessionStart"] != 1 || events["UserPromptSubmit"] != 2 || events["Stop"] != 1 {
		t.Fatalf("unexpected mapped events: %+v", events)
	}

	// Deterministic TrustID across reloads and DiscoverPluginBundleHooks.
	cfg2, err := projectconfig.LoadWithOptions(repoDir, opts)
	if err != nil {
		t.Fatalf("LoadWithOptions #2 error: %v", err)
	}
	if len(cfg2.Hooks) != 4 || cfg2.Hooks[0].TrustID != trustID {
		t.Fatalf("expected deterministic TrustID %q, got %+v", trustID, cfg2.Hooks)
	}
	discovered, _ := projectconfig.DiscoverPluginBundleHooks(plugDir, "kshitij-workflow")
	if len(discovered) != 4 || discovered[0].TrustID != trustID || discovered[0].UserOptIn {
		t.Fatalf("expected DiscoverPluginBundleHooks TrustID %q, got %+v", trustID, discovered)
	}
}

func TestOptInOpenAIPluginMCPAndHooks(t *testing.T) {
	home := t.TempDir()
	repoDir := filepath.Join(home, "work", "my-repo")
	if err := os.MkdirAll(repoDir, 0o755); err != nil {
		t.Fatal(err)
	}

	plugDir := filepath.Join(home, ".codex", "plugins", "cache", "local", "superpowers", "1.0.0")
	write(t, plugDir, ".codex-plugin/plugin.json", `{"name":"superpowers"}`)
	write(t, plugDir, ".mcp.json", `{
  "mcpServers": {
    "helper": {
      "command": "${CLAUDE_PLUGIN_ROOT}/bin/helper",
      "args": ["--root", "${PLUGIN_ROOT}"]
    }
  }
}`)
	write(t, plugDir, "hooks/hooks.json", `{
  "hooks": {
    "SessionStart": [
      {
        "matcher": "startup|clear|compact",
        "hooks": [
          {
            "type": "command",
            "command": "\"${CLAUDE_PLUGIN_ROOT}/hooks/run-hook.cmd\" session-start",
            "powershell": "& \"${CLAUDE_PLUGIN_ROOT}/hooks/run-hook.cmd\" session-start",
            "shell": "bash",
            "async": false
          }
        ]
      }
    ]
  }
}`)

	cfg, err := projectconfig.LoadWithOptions(repoDir, projectconfig.LoadOptions{
		HomeDir:           home,
		SkipHomeAncestors: true,
		Selected: []projectconfig.SelectedImport{
			{
				Provider:  "openai",
				ID:        "superpowers@local",
				Name:      "superpowers",
				Path:      plugDir,
				Facet:     "plugins",
				BundleDir: plugDir,
			},
		},
	})
	if err != nil {
		t.Fatalf("LoadWithOptions error: %v", err)
	}

	srv, ok := cfg.Servers["superpowers:helper"]
	if !ok {
		t.Fatalf("expected MCP server superpowers:helper, got servers=%+v warnings=%v", cfg.Servers, cfg.Warnings)
	}
	resolvedPlugDir, err := filepath.EvalSymlinks(plugDir)
	if err != nil {
		t.Fatal(err)
	}
	if srv.Command != filepath.Join(resolvedPlugDir, "bin", "helper") {
		t.Fatalf("Command = %q, want %q", srv.Command, filepath.Join(resolvedPlugDir, "bin", "helper"))
	}
	if len(srv.Args) != 2 || srv.Args[0] != "--root" || srv.Args[1] != resolvedPlugDir {
		t.Fatalf("Args = %+v, want [--root %s]", srv.Args, resolvedPlugDir)
	}

	if len(cfg.Hooks) != 1 {
		t.Fatalf("expected 1 hook from hooks/hooks.json, got %+v warnings=%v", cfg.Hooks, cfg.Warnings)
	}
	h := cfg.Hooks[0]
	if h.Event != "SessionStart" || h.Matcher != "startup|clear|compact" || h.Plugin != "superpowers@local" || h.TrustID == "" || h.Protocol != "" {
		t.Fatalf("unexpected hook: %+v", h)
	}
}

func TestFoundationCacheInvalidatesOnSelectionChange(t *testing.T) {
	home := t.TempDir()
	repoDir := filepath.Join(home, "repo")
	if err := os.MkdirAll(repoDir, 0o755); err != nil {
		t.Fatal(err)
	}

	write(t, repoDir, "AGENTS.md", "REPO_BASE")
	askPath := write(t, home, ".agents/skills/ask/SKILL.md", "---\nname: ask\ndescription: Ask\n---\nASK")
	otherPath := write(t, home, ".agents/skills/other/SKILL.md", "---\nname: other\ndescription: Other\n---\nOTHER")

	cache := projectconfig.NewFoundationCache()
	ctx := context.Background()

	snap1, err := cache.ResolveWithOptions(ctx, repoDir, projectconfig.LoadOptions{
		HomeDir:           home,
		SkipHomeAncestors: true,
		Selected: []projectconfig.SelectedImport{
			{Provider: "local", ID: "ask", Name: "ask", Path: askPath, Facet: "skills"},
		},
	})
	if err != nil {
		t.Fatalf("ResolveWithOptions #1 error: %v", err)
	}

	snap2, err := cache.ResolveWithOptions(ctx, repoDir, projectconfig.LoadOptions{
		HomeDir:           home,
		SkipHomeAncestors: true,
		Selected: []projectconfig.SelectedImport{
			{Provider: "local", ID: "other", Name: "other", Path: otherPath, Facet: "skills"},
		},
	})
	if err != nil {
		t.Fatalf("ResolveWithOptions #2 error: %v", err)
	}

	if snap1.Ref.ID == snap2.Ref.ID {
		t.Fatalf("expected distinct FoundationRef.ID values on selection change, both were %q", snap1.Ref.ID)
	}
	if _, ok := snap1.Config.Commands["ask"]; !ok {
		t.Fatal("expected snap1 to have 'ask'")
	}
	if _, ok := snap1.Config.Commands["other"]; ok {
		t.Fatal("expected snap1 NOT to have 'other'")
	}
	if _, ok := snap2.Config.Commands["other"]; !ok {
		t.Fatal("expected snap2 to have 'other'")
	}
	if _, ok := snap2.Config.Commands["ask"]; ok {
		t.Fatal("expected snap2 NOT to have 'ask'")
	}

	// Re-resolving snap1's selection should hit cache.
	snap1Again, err := cache.ResolveWithOptions(ctx, repoDir, projectconfig.LoadOptions{
		HomeDir:           home,
		SkipHomeAncestors: true,
		Selected: []projectconfig.SelectedImport{
			{Provider: "local", ID: "ask", Name: "ask", Path: askPath, Facet: "skills"},
		},
	})
	if err != nil {
		t.Fatalf("ResolveWithOptions #3 error: %v", err)
	}
	if !snap1Again.Hit {
		t.Fatalf("expected cache hit on repeated selection, got Hit=false reason=%q", snap1Again.Reason)
	}
	if snap1Again.Ref.ID != snap1.Ref.ID {
		t.Fatalf("expected identical Ref.ID on cache hit: %q != %q", snap1Again.Ref.ID, snap1.Ref.ID)
	}
}

func TestResolveWithOptionsDirectoryAndMissingSkillPaths(t *testing.T) {
	home := t.TempDir()
	repoDir := filepath.Join(home, "repo")
	if err := os.MkdirAll(repoDir, 0o755); err != nil {
		t.Fatal(err)
	}

	skillDir := filepath.Join(home, ".agents", "skills", "ask")
	write(t, skillDir, "SKILL.md", "---\nname: ask\ndescription: Ask\n---\nASK_BODY")

	cache := projectconfig.NewFoundationCache()
	ctx := context.Background()

	// Directory path as SelectedImport.Path should succeed and be cacheable.
	dirOpts := projectconfig.LoadOptions{
		HomeDir:           home,
		SkipHomeAncestors: true,
		Selected: []projectconfig.SelectedImport{
			{Provider: "local", ID: "ask", Name: "ask", Path: skillDir, Facet: "skills"},
		},
	}
	snap1, err := cache.ResolveWithOptions(ctx, repoDir, dirOpts)
	if err != nil {
		t.Fatalf("ResolveWithOptions (dir skill) #1 error: %v", err)
	}
	if _, ok := snap1.Config.Commands["ask"]; !ok {
		t.Fatalf("expected 'ask' skill from directory path, commands=%v", snap1.Config.CommandNames())
	}
	snap2, err := cache.ResolveWithOptions(ctx, repoDir, dirOpts)
	if err != nil {
		t.Fatalf("ResolveWithOptions (dir skill) #2 error: %v", err)
	}
	if !snap2.Hit {
		t.Fatalf("expected cache hit for directory skill path, got Hit=false reason=%q", snap2.Reason)
	}

	// Missing skill whose parent directory was deleted should not error and should be cacheable.
	missingPath := filepath.Join(home, ".agents", "skills", "deleted-parent", "SKILL.md")
	missingOpts := projectconfig.LoadOptions{
		HomeDir:           home,
		SkipHomeAncestors: true,
		Selected: []projectconfig.SelectedImport{
			{Provider: "local", ID: "deleted", Name: "deleted", Path: missingPath, Facet: "skills"},
		},
	}
	mSnap1, err := cache.ResolveWithOptions(ctx, repoDir, missingOpts)
	if err != nil {
		t.Fatalf("ResolveWithOptions (missing skill) #1 error: %v", err)
	}
	if mSnap1.Reason == "uncacheable_sources" {
		t.Fatalf("expected missing skill to remain cacheable, got reason=%q", mSnap1.Reason)
	}
	mSnap2, err := cache.ResolveWithOptions(ctx, repoDir, missingOpts)
	if err != nil {
		t.Fatalf("ResolveWithOptions (missing skill) #2 error: %v", err)
	}
	if !mSnap2.Hit {
		t.Fatalf("expected cache hit for missing skill path, got Hit=false reason=%q", mSnap2.Reason)
	}
}

func TestResolveWithOptionsSingleFacetPluginCacheable(t *testing.T) {
	home := t.TempDir()
	repoDir := filepath.Join(home, "repo")
	if err := os.MkdirAll(repoDir, 0o755); err != nil {
		t.Fatal(err)
	}

	plugDir := filepath.Join(home, ".gemini", "config", "plugins", "skills-only")
	write(t, plugDir, "plugin.json", `{"name":"skills-only"}`)
	write(t, plugDir, "skills/p-skill/SKILL.md", "---\nname: p-skill\ndescription: Skill only\n---\nBODY")

	opts := projectconfig.LoadOptions{
		HomeDir:           home,
		SkipHomeAncestors: true,
		Selected: []projectconfig.SelectedImport{
			{
				Provider:  "agy",
				ID:        "skills-only",
				Name:      "skills-only",
				Path:      filepath.Join(plugDir, "plugin.json"),
				Facet:     "plugins",
				BundleDir: plugDir,
			},
		},
	}

	cache := projectconfig.NewFoundationCache()
	ctx := context.Background()

	snap1, err := cache.ResolveWithOptions(ctx, repoDir, opts)
	if err != nil {
		t.Fatalf("ResolveWithOptions #1 error: %v", err)
	}
	if snap1.Reason == "uncacheable_sources" {
		t.Fatalf("single-facet plugin should be cacheable, got reason=%q", snap1.Reason)
	}

	snap2, err := cache.ResolveWithOptions(ctx, repoDir, opts)
	if err != nil {
		t.Fatalf("ResolveWithOptions #2 error: %v", err)
	}
	if !snap2.Hit || snap2.Reason != "validated" {
		t.Fatalf("expected cache hit on single-facet plugin, got Hit=%v reason=%q", snap2.Hit, snap2.Reason)
	}

	// Adding rules/ later should invalidate the cached snapshot.
	write(t, plugDir, "rules/late.md", "LATE_PLUGIN_RULE")
	snap3, err := cache.ResolveWithOptions(ctx, repoDir, opts)
	if err != nil {
		t.Fatalf("ResolveWithOptions #3 error: %v", err)
	}
	if snap3.Hit || snap3.Reason != "sources_changed" {
		t.Fatalf("expected invalidation after adding rules/, got Hit=%v reason=%q", snap3.Hit, snap3.Reason)
	}
	if !strings.Contains(snap3.Config.Prompt, "LATE_PLUGIN_RULE") {
		t.Fatalf("expected newly added plugin rule in Prompt, got: %q", snap3.Config.Prompt)
	}
}

func TestResolveWithOptionsTracksSelectedCodexHooks(t *testing.T) {
	home := t.TempDir()
	repoDir := filepath.Join(home, "repo")
	if err := os.MkdirAll(repoDir, 0o755); err != nil {
		t.Fatal(err)
	}

	write(t, home, ".codex/hooks.json", `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"/bin/sh \"$HOME/.codex/hooks/finish.sh\""}]}]}}`)
	write(t, home, ".codex/hooks/finish.sh", "#!/bin/sh\necho v1\n")

	opts := projectconfig.LoadOptions{
		HomeDir:           home,
		SkipHomeAncestors: true,
		Selected: []projectconfig.SelectedImport{
			{Provider: "openai", ID: "codex-home", Name: "codex-home", Facet: "hooks"},
		},
	}

	cache := projectconfig.NewFoundationCache()
	ctx := context.Background()

	snap1, err := cache.ResolveWithOptions(ctx, repoDir, opts)
	if err != nil {
		t.Fatalf("ResolveWithOptions #1 error: %v", err)
	}
	if len(snap1.Config.Hooks) != 1 || snap1.Config.Hooks[0].TrustID == "" {
		t.Fatalf("expected 1 codex home hook with TrustID, got: %+v", snap1.Config.Hooks)
	}

	snap2, err := cache.ResolveWithOptions(ctx, repoDir, opts)
	if err != nil {
		t.Fatalf("ResolveWithOptions #2 error: %v", err)
	}
	if !snap2.Hit {
		t.Fatalf("expected cache hit for unchanged codex hooks, got Hit=false reason=%q", snap2.Reason)
	}

	// Modify the hook script and verify cache invalidation + updated TrustID.
	write(t, home, ".codex/hooks/finish.sh", "#!/bin/sh\necho v2\n")
	snap3, err := cache.ResolveWithOptions(ctx, repoDir, opts)
	if err != nil {
		t.Fatalf("ResolveWithOptions #3 error: %v", err)
	}
	if snap3.Hit || snap3.Reason != "sources_changed" {
		t.Fatalf("expected invalidation after hook script edit, got Hit=%v reason=%q", snap3.Hit, snap3.Reason)
	}
	if snap3.Ref.ID == snap1.Ref.ID {
		t.Fatalf("expected FoundationRef.ID to change after hook script edit")
	}
	if len(snap3.Config.Hooks) != 1 || snap3.Config.Hooks[0].TrustID == snap1.Config.Hooks[0].TrustID {
		t.Fatalf("expected hook TrustID to change after script edit: before=%q after=%+v", snap1.Config.Hooks[0].TrustID, snap3.Config.Hooks)
	}
}

func TestOptInCodexConfigTOMLMCPServer(t *testing.T) {
	home := t.TempDir()
	repoDir := filepath.Join(home, "repo")
	if err := os.MkdirAll(repoDir, 0o755); err != nil {
		t.Fatal(err)
	}

	tomlPath := write(t, home, ".codex/config.toml", `
model = "gpt-5"

[mcp_servers.node_repl]
command = "/usr/local/bin/node_repl"
args = [
  "--stdio",
  "--fast",
]
startup_timeout_sec = 120

[mcp_servers.node_repl.env]
NODE_ENV = "production"
API_MODE = 'strict'

[mcp_servers.unselected_srv]
url = "https://example.com/ignored"
`)

	opts := projectconfig.LoadOptions{
		HomeDir:           home,
		SkipHomeAncestors: true,
		Selected: []projectconfig.SelectedImport{
			{
				Provider: "openai",
				ID:       "node_repl",
				Name:     "node_repl",
				Path:     tomlPath,
				Facet:    "mcp",
			},
		},
	}

	cache := projectconfig.NewFoundationCache()
	ctx := context.Background()

	snap1, err := cache.ResolveWithOptions(ctx, repoDir, opts)
	if err != nil {
		t.Fatalf("ResolveWithOptions #1 error: %v", err)
	}
	srv, ok := snap1.Config.Servers["node_repl"]
	if !ok {
		t.Fatalf("expected selected TOML MCP server 'node_repl' to load, got servers=%+v warnings=%v", snap1.Config.Servers, snap1.Config.Warnings)
	}
	if _, ok := snap1.Config.Servers["unselected_srv"]; ok {
		t.Fatal("expected unselected TOML MCP server NOT to load")
	}
	if srv.Command != "/usr/local/bin/node_repl" {
		t.Fatalf("Command = %q, want /usr/local/bin/node_repl", srv.Command)
	}
	if len(srv.Args) != 2 || srv.Args[0] != "--stdio" || srv.Args[1] != "--fast" {
		t.Fatalf("Args = %+v, want [--stdio --fast]", srv.Args)
	}
	if srv.Env["NODE_ENV"] != "production" || srv.Env["API_MODE"] != "strict" {
		t.Fatalf("Env = %+v, want NODE_ENV=production API_MODE=strict", srv.Env)
	}

	// Unchanged config.toml should hit cache.
	snap2, err := cache.ResolveWithOptions(ctx, repoDir, opts)
	if err != nil {
		t.Fatalf("ResolveWithOptions #2 error: %v", err)
	}
	if !snap2.Hit {
		t.Fatalf("expected cache hit for unchanged config.toml, got Hit=false reason=%q", snap2.Reason)
	}

	// Editing config.toml should invalidate cache and load updated server args.
	write(t, home, ".codex/config.toml", `
[mcp_servers.node_repl]
command = "/usr/local/bin/node_repl"
args = ["--updated"]
`)
	snap3, err := cache.ResolveWithOptions(ctx, repoDir, opts)
	if err != nil {
		t.Fatalf("ResolveWithOptions #3 error: %v", err)
	}
	if snap3.Hit || snap3.Reason != "sources_changed" {
		t.Fatalf("expected invalidation after config.toml edit, got Hit=%v reason=%q", snap3.Hit, snap3.Reason)
	}
	if got := snap3.Config.Servers["node_repl"].Args; len(got) != 1 || got[0] != "--updated" {
		t.Fatalf("updated Args = %+v, want [--updated]", got)
	}
}

func TestActiveImportMetadataTracksLoadedItems(t *testing.T) {
	home, repo := t.TempDir(), t.TempDir()
	keep := write(t, home, "skills/keep/SKILL.md", "KEEP")
	overridden := write(t, home, "skills/overridden/SKILL.md", "OVERRIDDEN")
	write(t, repo, ".agents/skills/overridden/SKILL.md", "REPO_OVERRIDE")
	rule := write(t, home, "rules/active.md", "ACTIVE_RULE")
	scoped := write(t, home, "rules/scoped.md", "---\npaths: src/**\n---\nSCOPED")
	plugin := filepath.Join(home, "plugin")
	write(t, plugin, "plugin.json", `{"name":"example"}`)
	write(t, plugin, "skills/nested/SKILL.md", "NESTED")
	write(t, plugin, "rules/plugin.md", "PLUGIN_RULE")
	write(t, plugin, ".mcp.json", `{"mcpServers":{"connector":{"command":"example"}}}`)
	mcp := write(t, home, ".mcp.json", `{"mcpServers":{"overridden":{"command":"home"},"keep":{"command":"home"}}}`)
	write(t, repo, ".mcp.json", `{"mcpServers":{"overridden":{"command":"repo"}}}`)

	opts := projectconfig.LoadOptions{HomeDir: home, SkipHomeAncestors: true, Selected: []projectconfig.SelectedImport{
		{ID: "keep", Path: keep, Facet: "skills"},
		{ID: "overridden", Path: overridden, Facet: "skills"},
		{ID: "missing", Path: filepath.Join(home, "missing", "SKILL.md"), Facet: "skills"},
		{ID: "active", Path: rule, Facet: "rules"},
		{ID: "scoped", Path: scoped, Facet: "rules"},
		{ID: "example", BundleDir: plugin, Facet: "plugins"},
		{ID: "overridden", Path: mcp, Facet: "mcp"},
		{ID: "keep", Path: mcp, Facet: "mcp"},
	}}
	cache := projectconfig.NewFoundationCache()
	first, err := cache.ResolveWithOptions(context.Background(), repo, opts)
	if err != nil {
		t.Fatal(err)
	}
	got := first.Config.Imported
	if strings.Join(got.Plugins, ",") != "example" ||
		strings.Join(got.Skills, ",") != "keep,nested" ||
		strings.Join(got.Rules, ",") != "active.md,plugin.md" ||
		strings.Join(got.MCP, ",") != "example:connector,keep" {
		t.Fatalf("unexpected active import metadata: %+v", got)
	}
	// Mutating one returned snapshot must not alter future cached snapshots.
	first.Config.Imported.Skills[0] = "mutated"
	second, err := cache.ResolveWithOptions(context.Background(), repo, opts)
	if err != nil {
		t.Fatal(err)
	}
	if second.Config.Imported.Skills[0] != "keep" {
		t.Fatalf("import metadata leaked between snapshots: %+v", second.Config.Imported)
	}
}

func TestPluginSkillsImportedUserHomePlugin(t *testing.T) {
	home, repo := t.TempDir(), t.TempDir()
	plugDir := filepath.Join(home, ".gemini", "config", "plugins", "workflow")
	write(t, plugDir, "plugin.json", `{"name":"workflow"}`)
	directPath := write(t, plugDir, "skills/session-ws/SKILL.md", "---\nname: session-ws\n---\nDIRECT")
	write(t, plugDir, "skills/overridden/SKILL.md", "---\nname: overridden\n---\nPLUGIN_OLD")
	write(t, plugDir, "commands/helper.md", "COMMAND_ONLY")

	// Symlinked skill directory inside the imported plugin bundle.
	extSkillDir := filepath.Join(home, "external-skills", "linked-skill")
	linkedPath := write(t, extSkillDir, "SKILL.md", "---\nname: linked-skill\n---\nLINKED")
	if err := os.Symlink(extSkillDir, filepath.Join(plugDir, "skills", "linked-skill")); err != nil {
		t.Fatal(err)
	}

	// Workspace-local skill overrides the plugin's overridden skill.
	write(t, repo, ".agents/skills/overridden/SKILL.md", "---\nname: overridden\n---\nREPO_NEW")

	// Non-.gemini imported plugin (local provider under ~/.claude/plugins/...) to verify provider/path neutrality.
	localPlugDir := filepath.Join(home, ".claude", "plugins", "local-tools")
	write(t, localPlugDir, "plugin.json", `{"name":"local-tools"}`)
	localSkillPath := write(t, localPlugDir, "skills/lint-check/SKILL.md", "---\nname: lint-check\n---\nLINT")

	// Directory without SKILL.md whose name matches an earlier selected skill must not claim it.
	standaloneSkill := write(t, home, ".agents/skills/standalone/SKILL.md", "---\nname: standalone\n---\nSTANDALONE")
	if err := os.MkdirAll(filepath.Join(plugDir, "skills", "standalone"), 0o755); err != nil {
		t.Fatal(err)
	}

	opts := projectconfig.LoadOptions{
		HomeDir:           home,
		SkipHomeAncestors: true,
		Selected: []projectconfig.SelectedImport{
			{Provider: "local", ID: "standalone", Name: "standalone", Path: standaloneSkill, Facet: "skills"},
			{Provider: "agy", ID: "workflow", Name: "workflow", BundleDir: plugDir, Facet: "plugins"},
			{Provider: "local", ID: "local-tools", Name: "local-tools", BundleDir: localPlugDir, Facet: "plugins"},
		},
	}
	cache := projectconfig.NewFoundationCache()
	snap, err := cache.ResolveWithOptions(context.Background(), repo, opts)
	if err != nil {
		t.Fatalf("ResolveWithOptions: %v", err)
	}
	resolvedPlug, err := filepath.EvalSymlinks(plugDir)
	if err != nil {
		t.Fatal(err)
	}
	resolvedDirect, err := filepath.EvalSymlinks(directPath)
	if err != nil {
		t.Fatal(err)
	}
	resolvedLinked, err := filepath.EvalSymlinks(linkedPath)
	if err != nil {
		t.Fatal(err)
	}
	resolvedLocalPlug, err := filepath.EvalSymlinks(localPlugDir)
	if err != nil {
		t.Fatal(err)
	}
	resolvedLocalSkill, err := filepath.EvalSymlinks(localSkillPath)
	if err != nil {
		t.Fatal(err)
	}

	got := snap.Config.PluginSkills(resolvedPlug)
	if len(got) != 2 || got["session-ws"] != resolvedDirect || got["linked-skill"] != resolvedLinked {
		t.Fatalf("PluginSkills(imported) = %#v, want session-ws=%q and linked-skill=%q", got, resolvedDirect, resolvedLinked)
	}
	if _, ok := got["helper"]; ok {
		t.Fatalf("command leaked into PluginSkills: %#v", got)
	}
	if _, ok := got["overridden"]; ok {
		t.Fatalf("overridden skill leaked into PluginSkills: %#v", got)
	}
	if _, ok := got["standalone"]; ok {
		t.Fatalf("missing SKILL.md claimed earlier skill in PluginSkills: %#v", got)
	}

	gotLocal := snap.Config.PluginSkills(resolvedLocalPlug)
	if len(gotLocal) != 1 || gotLocal["lint-check"] != resolvedLocalSkill {
		t.Fatalf("PluginSkills(local imported) = %#v, want lint-check=%q", gotLocal, resolvedLocalSkill)
	}

	// Warm cache hit preserves PluginSkills via cloneConfig.
	warm, err := cache.ResolveWithOptions(context.Background(), repo, opts)
	if err != nil || !warm.Hit {
		t.Fatalf("expected warm cache hit, err=%v hit=%v", err, warm.Hit)
	}
	warmGot := warm.Config.PluginSkills(resolvedPlug)
	if len(warmGot) != 2 || warmGot["session-ws"] != resolvedDirect || warmGot["linked-skill"] != resolvedLinked {
		t.Fatalf("warm PluginSkills(imported) = %#v", warmGot)
	}
	warmLocal := warm.Config.PluginSkills(resolvedLocalPlug)
	if len(warmLocal) != 1 || warmLocal["lint-check"] != resolvedLocalSkill {
		t.Fatalf("warm PluginSkills(local imported) = %#v", warmLocal)
	}
}
