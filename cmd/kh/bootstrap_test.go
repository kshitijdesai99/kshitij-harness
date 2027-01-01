package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"kh/internal/config"
	"kh/internal/projectconfig"
	"kh/internal/tools"
)

func TestBuildProviderOpenRouterWithWebSearchEnabled(t *testing.T) {
	cfg := config.Defaults
	cfg.Provider = "openrouter"
	cfg.Model = "openai/gpt-4o-mini"
	cfg.WebSearch = true

	baseTools := []tools.Tool{
		{Name: "bash", Description: "run shell commands"},
	}

	p, gotTools, err := buildProviderAndTools(context.Background(), cfg, baseTools, nil)
	if err != nil {
		t.Fatalf("buildProviderAndTools(openrouter, web_search=true) returned error: %v", err)
	}
	if p == nil {
		t.Fatal("expected non-nil provider")
	}
	for _, tool := range gotTools {
		if tool.Name == "enable_web_search" {
			t.Fatal("expected enable_web_search to be omitted for openrouter")
		}
	}
}

func TestCodexHooksDoubleGate(t *testing.T) {
	cases := []struct {
		name      string
		optedIn   bool
		trusted   bool
		wantHooks bool
	}{
		{name: "neither opted in nor trusted", optedIn: false, trusted: false, wantHooks: false},
		{name: "opted in but not trusted", optedIn: true, trusted: false, wantHooks: false},
		{name: "trusted but not opted in", optedIn: false, trusted: true, wantHooks: false},
		{name: "both opted in and trusted", optedIn: true, trusted: true, wantHooks: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)

			hooksDir := filepath.Join(home, ".codex")
			if err := os.MkdirAll(filepath.Join(hooksDir, "hooks"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(hooksDir, "hooks", "personal.py"), []byte("print('{}')\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			hookCfg, err := json.Marshal(map[string]any{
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
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(hooksDir, "hooks.json"), hookCfg, 0o600); err != nil {
				t.Fatal(err)
			}

			discovered, diags := projectconfig.CodexHomeHooks()
			if len(diags) != 0 || len(discovered) == 0 {
				t.Fatalf("CodexHomeHooks() = %d hooks, diags=%v; want >=1 hook", len(discovered), diags)
			}
			trustID := discovered[0].TrustID

			if tc.trusted {
				trustPath, err := projectconfig.HookTrustPath()
				if err != nil {
					t.Fatal(err)
				}
				if err := projectconfig.SetHookTrust(trustPath, trustID, true); err != nil {
					t.Fatal(err)
				}
			}

			cfg := config.Defaults
			if tc.optedIn {
				cfg.Providers = map[string]config.ProviderConfig{
					"openai": {
						Imports: config.ProviderImports{
							Hooks: []string{"codex-home"},
						},
					},
				}
			}

			project := &projectconfig.Config{}
			lifecycle, err := newPluginLifecycle(cfg, project, home, "sess-1", true, func(string) {})
			if err != nil {
				t.Fatalf("newPluginLifecycle returned error: %v", err)
			}

			gotActive := lifecycle != nil && len(lifecycle.codex) > 0
			if gotActive != tc.wantHooks {
				t.Fatalf("codex hooks active = %v, want %v", gotActive, tc.wantHooks)
			}
		})
	}
}

func TestBuildProviderOpenAIWithWebSearchEnabled(t *testing.T) {
	cfg := config.Defaults
	cfg.Provider = "openai"
	cfg.WebSearch = true

	p, gotTools, err := buildProviderAndTools(context.Background(), cfg, nil, nil)
	if err != nil {
		t.Fatalf("buildProviderAndTools(openai, web_search=true) returned error: %v", err)
	}
	if p == nil {
		t.Fatal("expected non-nil provider")
	}
	found := false
	for _, tool := range gotTools {
		if tool.Name == "enable_web_search" {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("expected enable_web_search to be registered for openai when web_search=true")
	}
}

func TestCollectSelectedImportsRespectsOptIn(t *testing.T) {
	home := t.TempDir()
	skillDir := filepath.Join(home, ".codex", "skills", "focus-skill")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("---\nname: focus-skill\n---\nbody\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Default config has no imports opted in.
	cfg := config.Defaults
	if got := collectSelectedImports(context.Background(), cfg, home); len(got) != 0 {
		t.Fatalf("default collectSelectedImports = %v, want empty", got)
	}

	// Opt in to focus-skill via openai provider.
	cfg.Providers = map[string]config.ProviderConfig{
		"openai": {
			Imports: config.ProviderImports{
				Skills: []string{"focus-skill"},
			},
		},
	}
	got := collectSelectedImports(context.Background(), cfg, home)
	if len(got) != 1 || got[0].Provider != "openai" || got[0].ID != "focus-skill" || got[0].Facet != "skills" {
		t.Fatalf("opted-in collectSelectedImports = %+v, want 1 openai skill focus-skill", got)
	}
}

func TestCollectSelectedImportsStrictIDMatching(t *testing.T) {
	home := t.TempDir()
	rootAgents := filepath.Join(home, "AGENTS.md")
	claudeAgents := filepath.Join(home, ".claude", "AGENTS.md")
	if err := os.MkdirAll(filepath.Dir(claudeAgents), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(rootAgents, []byte("# Root AGENTS\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(claudeAgents, []byte("# Claude AGENTS\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg := config.Defaults
	cfg.Providers = map[string]config.ProviderConfig{
		"local": {
			Imports: config.ProviderImports{
				Rules: []string{"AGENTS.md"},
			},
		},
	}

	got := collectSelectedImports(context.Background(), cfg, home)
	if len(got) != 1 {
		t.Fatalf("collectSelectedImports returned %d items (%+v), want exactly 1 (~/AGENTS.md only)", len(got), got)
	}
	if got[0].ID != "AGENTS.md" || got[0].Provider != "local" || got[0].Facet != "rules" {
		t.Fatalf("unexpected selected import: %+v", got[0])
	}
	resolvedRoot, err := filepath.EvalSymlinks(rootAgents)
	if err != nil {
		resolvedRoot = rootAgents
	}
	if got[0].Path != resolvedRoot {
		t.Fatalf("selected path = %q, want %q", got[0].Path, resolvedRoot)
	}
}
