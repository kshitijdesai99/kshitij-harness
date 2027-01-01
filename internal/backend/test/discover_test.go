package test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"kh/internal/backend"
	"kh/internal/projectconfig"
)

func writeFile(t *testing.T, root, rel, content string) string {
	t.Helper()
	path := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestDiscoverOpenAI(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	writeFile(t, home, ".codex/skills/my-skill/SKILL.md", "---\nname: my-skill\ndescription: OpenAI test skill\n---\nBody\n")
	writeFile(t, home, ".codex/skills/.system/sys-skill/SKILL.md", "---\nname: sys-skill\ndescription: System test skill\n---\nSys body\n")
	writeFile(t, home, ".codex/skills/.system/my-skill/SKILL.md", "---\nname: my-skill\ndescription: Duplicate system skill\n---\nDup\n")
	writeFile(t, home, ".codex/skills/.system/.codex-system-skills.marker", "marker\n")

	// Versioned plugins under ~/.codex/plugins/cache/<marketplace>/<plugin>/<version>/
	writeFile(t, home, ".codex/plugins/cache/openai-curated-remote/templates/0.1.2/.codex-plugin/plugin.json", `{"name":"templates","description":"Old version"}`)
	writeFile(t, home, ".codex/plugins/cache/openai-curated-remote/templates/0.1.10/.codex-plugin/plugin.json", `{"name":"templates","description":"Latest templates plugin"}`)
	writeFile(t, home, ".codex/plugins/cache/openai-curated-remote/templates/0.1.10/skills/doc/SKILL.md", "---\nname: doc\ndescription: Doc\n---\n")
	writeFile(t, home, ".codex/plugins/cache/openai-bundled/templates/1.0.0/.codex-plugin/plugin.json", `{"name":"templates","description":"Bundled templates plugin"}`)

	writeFile(t, home, ".codex/AGENTS.md", "# OpenAI global rules\n")
	writeFile(t, home, ".codex/hooks/finish.sh", "#!/bin/sh\necho ok\n")
	writeFile(t, home, ".codex/hooks.json", `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"/bin/sh \"$HOME/.codex/hooks/finish.sh\""}]}]}}`)
	writeFile(t, home, ".codex/config.toml", `
model = "gpt-5"

[mcp_servers.node_repl]
command = "/usr/local/bin/node_repl"
args = ["--stdio"]
startup_timeout_sec = 120

[mcp_servers.node_repl.env]
NODE_ENV = "production"

[mcp_servers."remote.docs"]
url = "https://mcp.example.com/docs"
`)

	mod, ok := backend.Get("openai")
	if !ok {
		t.Fatal("expected openai module to be registered")
	}
	if mod.Discover == nil {
		t.Fatal("expected openai module to wire Discover")
	}
	hasPluginsFacet := false
	for _, f := range mod.Capabilities.ImportFacets {
		if f == backend.FacetPlugins {
			hasPluginsFacet = true
			break
		}
	}
	if !hasPluginsFacet {
		t.Fatalf("expected openai ImportFacets to include plugins, got: %+v", mod.Capabilities.ImportFacets)
	}

	inv, err := mod.Discover(context.Background(), "")
	if err != nil {
		t.Fatalf("Discover(openai) error: %v", err)
	}

	if len(inv.Skills) != 2 || inv.Skills[0].ID != "my-skill" || inv.Skills[1].ID != "sys-skill" {
		t.Fatalf("unexpected openai skills: %+v", inv.Skills)
	}
	if inv.Skills[0].Description != "OpenAI test skill" {
		t.Fatalf("expected user skill to win dedup over .system skill, got: %q", inv.Skills[0].Description)
	}
	if inv.Skills[1].Description != "System test skill" || inv.Skills[1].Facet != backend.FacetSkills {
		t.Fatalf("unexpected system skill: %+v", inv.Skills[1])
	}

	if len(inv.Plugins) != 2 {
		t.Fatalf("expected 2 openai plugins, got: %+v", inv.Plugins)
	}
	if inv.Plugins[0].ID != "templates@openai-bundled" || inv.Plugins[1].ID != "templates@openai-curated-remote" {
		t.Fatalf("unexpected openai plugin IDs: %+v", inv.Plugins)
	}
	curated := inv.Plugins[1]
	wantRoot, _ := filepath.EvalSymlinks(filepath.Join(home, ".codex/plugins/cache/openai-curated-remote/templates/0.1.10"))
	if curated.Path != wantRoot || curated.Meta["bundle_dir"] != wantRoot {
		t.Fatalf("expected latest plugin root %q for Path and bundle_dir, got Path=%q Meta=%+v", wantRoot, curated.Path, curated.Meta)
	}
	if curated.Description != "Latest templates plugin" {
		t.Fatalf("unexpected plugin description: %q", curated.Description)
	}

	if len(inv.Rules) != 1 || inv.Rules[0].Name != "AGENTS.md" || inv.Rules[0].Facet != backend.FacetRules {
		t.Fatalf("unexpected openai rules: %+v", inv.Rules)
	}

	if len(inv.Hooks) != 1 || inv.Hooks[0].ID != "codex-home" || inv.Hooks[0].TrustID == "" || inv.Hooks[0].Facet != backend.FacetHooks {
		t.Fatalf("unexpected openai hooks: %+v", inv.Hooks)
	}

	wantConfigTOML, _ := filepath.EvalSymlinks(filepath.Join(home, ".codex/config.toml"))
	if len(inv.MCP) != 2 || inv.MCP[0].ID != "node_repl" || inv.MCP[1].ID != "remote.docs" {
		t.Fatalf("unexpected openai MCP servers: %+v", inv.MCP)
	}
	for _, m := range inv.MCP {
		if m.Facet != backend.FacetMCP || m.Path != wantConfigTOML {
			t.Fatalf("unexpected openai MCP item: %+v (want Path=%q)", m, wantConfigTOML)
		}
	}
}

func TestDiscoverAgy(t *testing.T) {
	home := t.TempDir()

	writeFile(t, home, ".gemini/config/plugins/my-plug/plugin.json", `{"name":"my-plug","description":"Test plugin"}`)
	writeFile(t, home, ".gemini/config/plugins/my-plug/skills/p-skill/SKILL.md", "---\nname: p-skill\ndescription: Plugin skill\n---\n")
	writeFile(t, home, ".gemini/config/plugins/my-plug/rules/p-rule.md", "# Plugin rule\n")
	writeFile(t, home, ".gemini/config/plugins/my-plug/hooks.json", `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"echo hi"}]}]}}`)
	writeFile(t, home, ".gemini/config/skills/solo/SKILL.md", "---\nname: solo\ndescription: Solo skill\n---\n")
	writeFile(t, home, ".gemini/antigravity/builtin/skills/builtin-skill/SKILL.md", "---\nname: builtin-skill\ndescription: Builtin skill\n---\n")
	writeFile(t, home, ".gemini/GEMINI.md", "# Gemini global rules\n")
	writeFile(t, home, ".gemini/config/mcp.json", `{"mcpServers":{"shared":{"command":"echo","args":["from-mcp"]}}}`)
	writeFile(t, home, ".gemini/config/mcp_config.json", `{"mcpServers":{"shared":{"command":"echo","args":["dup"]},"agy-mcp":{"url":"https://mcp.example.com/agy"}}}`)

	mod, ok := backend.Get("agy")
	if !ok {
		t.Fatal("expected agy module to be registered")
	}
	if mod.Discover == nil {
		t.Fatal("expected agy module to wire Discover")
	}
	for _, facet := range mod.Capabilities.ImportFacets {
		if facet == backend.FacetHooks {
			t.Fatalf("expected agy ImportFacets to omit hooks, got: %+v", mod.Capabilities.ImportFacets)
		}
	}

	// Pass home explicitly to verify mod.Discover forwards homeDir without relying on $HOME.
	inv, err := mod.Discover(context.Background(), home)
	if err != nil {
		t.Fatalf("Discover(agy) error: %v", err)
	}

	if len(inv.Plugins) != 1 || inv.Plugins[0].ID != "my-plug" || inv.Plugins[0].Facet != backend.FacetPlugins {
		t.Fatalf("unexpected agy plugins: %+v", inv.Plugins)
	}
	if inv.Plugins[0].Meta["bundle_dir"] == "" {
		t.Fatalf("expected plugin bundle_dir metadata, got: %+v", inv.Plugins[0])
	}

	if len(inv.Skills) != 2 || inv.Skills[0].ID != "builtin-skill" || inv.Skills[1].ID != "solo" {
		t.Fatalf("expected builtin-skill and solo skills (separate from plugin skills), got: %+v", inv.Skills)
	}

	if len(inv.Rules) != 1 || inv.Rules[0].Name != "GEMINI.md" || inv.Rules[0].Facet != backend.FacetRules {
		t.Fatalf("unexpected agy rules: %+v", inv.Rules)
	}

	if len(inv.Hooks) != 0 {
		t.Fatalf("expected agy hooks to be empty in this phase, got: %+v", inv.Hooks)
	}

	if len(inv.MCP) != 2 || inv.MCP[0].ID != "agy-mcp" || inv.MCP[1].ID != "shared" {
		t.Fatalf("unexpected agy MCP servers: %+v", inv.MCP)
	}
}

func TestDiscoverLocal(t *testing.T) {
	home := t.TempDir()

	writeFile(t, home, ".agents/skills/ask/SKILL.md", "---\nname: ask\ndescription: Ask mode\n---\n")
	writeFile(t, home, ".claude/commands/review.md", "---\ndescription: Review command\n---\nReview body\n")
	writeFile(t, home, ".claude/commands/db/check.md", "---\ndescription: DB check\n---\nCheck body\n")
	writeFile(t, home, ".claude/plugins/claude-plug/plugin.json", `{"name":"claude-plug","description":"Claude plugin"}`)
	writeFile(t, home, ".agents/plugins/agents-plug/skills/plug-skill/SKILL.md", "---\nname: plug-skill\ndescription: Agents plugin skill\n---\n")
	writeFile(t, home, "AGENTS.md", "# Root agents\n")
	writeFile(t, home, ".claude/AGENTS.md", "# Claude agents\n")
	writeFile(t, home, ".claude/rules/style.md", "# Style guide\n")
	writeFile(t, home, ".mcp.json", `{"mcpServers":{"local-fs":{"command":"echo","args":["hi"]}}}`)

	mod, ok := backend.Get("local")
	if !ok {
		t.Fatal("expected local module to be registered")
	}
	if mod.Capabilities.Models {
		t.Fatal("expected local module Capabilities.Models to be false")
	}
	if mod.AuthKind != backend.AuthNone {
		t.Fatalf("expected local AuthKind=%q, got %q", backend.AuthNone, mod.AuthKind)
	}
	if mod.Discover == nil {
		t.Fatal("expected local module to wire Discover")
	}

	inv, err := mod.Discover(context.Background(), home)
	if err != nil {
		t.Fatalf("Discover(local) error: %v", err)
	}

	wantSkills := map[string]bool{"ask": true, "review": true, "db:check": true}
	if len(inv.Skills) != len(wantSkills) {
		t.Fatalf("unexpected local skills/commands count: %+v", inv.Skills)
	}
	for _, s := range inv.Skills {
		if !wantSkills[s.ID] || s.Facet != backend.FacetSkills {
			t.Fatalf("unexpected local skill/command: %+v", s)
		}
		delete(wantSkills, s.ID)
	}
	if len(wantSkills) != 0 {
		t.Fatalf("missing expected local skills/commands: %+v", wantSkills)
	}

	wantPlugins := map[string]bool{"claude-plug": true, "agents-plug": true}
	if len(inv.Plugins) != len(wantPlugins) {
		t.Fatalf("unexpected local plugins count: %+v", inv.Plugins)
	}
	for _, p := range inv.Plugins {
		if !wantPlugins[p.ID] || p.Facet != backend.FacetPlugins || p.Meta["bundle_dir"] == "" {
			t.Fatalf("unexpected local plugin: %+v", p)
		}
		delete(wantPlugins, p.ID)
	}
	if len(wantPlugins) != 0 {
		t.Fatalf("missing expected local plugins: %+v", wantPlugins)
	}
	if len(inv.Rules) != 3 {
		t.Fatalf("expected 3 local rules with distinct home-relative IDs, got: %+v", inv.Rules)
	}
	wantRules := map[string]string{
		".claude/AGENTS.md":      "AGENTS.md",
		".claude/rules/style.md": "style.md",
		"AGENTS.md":              "AGENTS.md",
	}
	for _, r := range inv.Rules {
		wantName, ok := wantRules[r.ID]
		if !ok {
			t.Fatalf("unexpected rule ID %q in %+v", r.ID, inv.Rules)
		}
		if r.Name != wantName || r.Facet != backend.FacetRules {
			t.Fatalf("unexpected rule %+v: want Name=%q Facet=%q", r, wantName, backend.FacetRules)
		}
		delete(wantRules, r.ID)
	}
	if len(wantRules) != 0 {
		t.Fatalf("missing expected rules: %+v", wantRules)
	}
	if len(inv.MCP) != 1 || inv.MCP[0].ID != "local-fs" || inv.MCP[0].Facet != backend.FacetMCP {
		t.Fatalf("unexpected local mcp: %+v", inv.MCP)
	}
}

func TestDiscoverPluginHooksTrustStatus(t *testing.T) {
	home := t.TempDir()

	agyPlug := filepath.Join(home, ".gemini", "config", "plugins", "kshitij-workflow")
	writeFile(t, agyPlug, "plugin.json", `{"name":"kshitij-workflow"}`)
	writeFile(t, agyPlug, "hooks.json", `{"mode-nudge":{"PreInvocation":[{"type":"command","command":"true","timeout":5}]}}`)

	openaiPlug := filepath.Join(home, ".codex", "plugins", "cache", "local", "superpowers", "1.0.0")
	writeFile(t, openaiPlug, ".codex-plugin/plugin.json", `{"name":"superpowers"}`)
	writeFile(t, openaiPlug, "hooks/hooks.json", `{"hooks":{"SessionStart":[{"hooks":[{"type":"command","command":"true"}]}]}}`)

	agyInv, err := backend.DiscoverAgy(context.Background(), home)
	if err != nil {
		t.Fatalf("DiscoverAgy error: %v", err)
	}
	if len(agyInv.Plugins) != 1 || agyInv.Plugins[0].TrustID == "" || agyInv.Plugins[0].Trusted {
		t.Fatalf("expected untrusted agy plugin with TrustID, got %+v", agyInv.Plugins)
	}

	openaiInv, err := backend.DiscoverOpenAI(context.Background(), home)
	if err != nil {
		t.Fatalf("DiscoverOpenAI error: %v", err)
	}
	if len(openaiInv.Plugins) != 1 || openaiInv.Plugins[0].TrustID == "" || openaiInv.Plugins[0].Trusted {
		t.Fatalf("expected untrusted openai plugin with TrustID, got %+v", openaiInv.Plugins)
	}

	trustPath := filepath.Join(home, ".kh", "plugin-trust.json")
	if err := projectconfig.SetHookTrust(trustPath, agyInv.Plugins[0].TrustID, true); err != nil {
		t.Fatal(err)
	}
	if err := projectconfig.SetHookTrust(trustPath, openaiInv.Plugins[0].TrustID, true); err != nil {
		t.Fatal(err)
	}

	agyInv, err = backend.DiscoverAgy(context.Background(), home)
	if err != nil || len(agyInv.Plugins) != 1 || !agyInv.Plugins[0].Trusted {
		t.Fatalf("expected trusted agy plugin after SetHookTrust, got %+v err=%v", agyInv.Plugins, err)
	}
	openaiInv, err = backend.DiscoverOpenAI(context.Background(), home)
	if err != nil || len(openaiInv.Plugins) != 1 || !openaiInv.Plugins[0].Trusted {
		t.Fatalf("expected trusted openai plugin after SetHookTrust, got %+v err=%v", openaiInv.Plugins, err)
	}
}
