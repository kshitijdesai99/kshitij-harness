package test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"kh/internal/backend"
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
	writeFile(t, home, ".codex/AGENTS.md", "# OpenAI global rules\n")
	writeFile(t, home, ".codex/hooks/finish.sh", "#!/bin/sh\necho ok\n")
	writeFile(t, home, ".codex/hooks.json", `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"/bin/sh \"$HOME/.codex/hooks/finish.sh\""}]}]}}`)

	mod, ok := backend.Get("openai")
	if !ok {
		t.Fatal("expected openai module to be registered")
	}
	if mod.Discover == nil {
		t.Fatal("expected openai module to wire Discover")
	}

	inv, err := mod.Discover(context.Background(), "")
	if err != nil {
		t.Fatalf("Discover(openai) error: %v", err)
	}

	if len(inv.Skills) != 1 || inv.Skills[0].ID != "my-skill" || inv.Skills[0].Facet != backend.FacetSkills {
		t.Fatalf("unexpected openai skills: %+v", inv.Skills)
	}
	if inv.Skills[0].Description != "OpenAI test skill" {
		t.Fatalf("unexpected skill description: %q", inv.Skills[0].Description)
	}

	if len(inv.Rules) != 1 || inv.Rules[0].Name != "AGENTS.md" || inv.Rules[0].Facet != backend.FacetRules {
		t.Fatalf("unexpected openai rules: %+v", inv.Rules)
	}

	if len(inv.Hooks) != 1 || inv.Hooks[0].ID != "codex-home" || inv.Hooks[0].TrustID == "" || inv.Hooks[0].Facet != backend.FacetHooks {
		t.Fatalf("unexpected openai hooks: %+v", inv.Hooks)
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
