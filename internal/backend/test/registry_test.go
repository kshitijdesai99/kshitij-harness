package test

import (
	"context"
	"strings"
	"testing"

	"kh/internal/backend"
	"kh/internal/config"
	"kh/internal/provider"
)

func boolPtr(v bool) *bool { return &v }

func TestRegistryAliasNormalization(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"codex", "openai"},
		{"openai", "openai"},
		{"  Codex  ", "openai"},
		{"antigravity", "agy"},
		{"agy", "agy"},
		{"ANTIGRAVITY", "agy"},
	}
	for _, tc := range cases {
		if got := backend.Normalize(tc.in); got != tc.want {
			t.Fatalf("Normalize(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	mod, ok := backend.Get("codex")
	if !ok {
		t.Fatal("Get(\"codex\") returned ok=false")
	}
	if mod.ID != "openai" {
		t.Fatalf("Get(\"codex\").ID = %q, want %q", mod.ID, "openai")
	}

	agyMod, ok := backend.Get("antigravity")
	if !ok {
		t.Fatal("Get(\"antigravity\") returned ok=false")
	}
	if agyMod.ID != "agy" {
		t.Fatalf("Get(\"antigravity\").ID = %q, want %q", agyMod.ID, "agy")
	}
}

func TestRegistryCatalogsRespectsEnabledFlag(t *testing.T) {
	reg := backend.NewRegistry()
	calledA := false
	calledB := false

	reg.Register(backend.ProviderModule{
		ID:          "mock-a",
		DisplayName: "Mock A",
		Capabilities: backend.Capabilities{
			Models: true,
		},
		ListModels: func(ctx context.Context, cfg config.ProviderConfig) ([]provider.ModelInfo, error) {
			calledA = true
			return []provider.ModelInfo{{ID: "model-a", DisplayName: "Model A", Provider: "mock-a"}}, nil
		},
	})
	reg.Register(backend.ProviderModule{
		ID:          "mock-b",
		Aliases:     []string{"mock-b-alias"},
		DisplayName: "Mock B",
		Capabilities: backend.Capabilities{
			Models: true,
		},
		ListModels: func(ctx context.Context, cfg config.ProviderConfig) ([]provider.ModelInfo, error) {
			calledB = true
			return []provider.ModelInfo{{ID: "model-b", DisplayName: "Model B", Provider: "mock-b"}}, nil
		},
	})

	cfg := config.Defaults
	cfg.Providers = map[string]config.ProviderConfig{
		"mock-b": {Enabled: boolPtr(false)},
	}

	cats := reg.Catalogs(context.Background(), cfg)
	if !calledA {
		t.Fatal("expected mock-a ListModels to be called")
	}
	if calledB {
		t.Fatal("expected disabled mock-b ListModels not to be called")
	}
	if len(cats) != 1 {
		t.Fatalf("len(cats) = %d, want 1", len(cats))
	}
	if cats[0].ID != "mock-a" || !cats[0].Available || len(cats[0].Models) != 1 {
		t.Fatalf("unexpected catalog: %+v", cats[0])
	}
}

func TestRegistryNormalizeModelEffortAndTitle(t *testing.T) {
	mod, ok := backend.Get("agy")
	if !ok {
		t.Fatal("Get(\"agy\") returned ok=false")
	}
	if mod.NormalizeModelEffort == nil {
		t.Fatal("agy module missing NormalizeModelEffort")
	}
	model, effort := mod.NormalizeModelEffort("gemini-4-neon-high", "")
	if model != "gemini-4-neon-high" || effort != "high" {
		t.Fatalf("NormalizeModelEffort(\"gemini-4-neon-high\", \"\") = (%q, %q), want (%q, %q)", model, effort, "gemini-4-neon-high", "high")
	}
	model2, effort2 := mod.NormalizeModelEffort("claude-sonnet-4", "medium")
	if model2 != "claude-sonnet-4" || effort2 != "medium" {
		t.Fatalf("NormalizeModelEffort(\"claude-sonnet-4\", \"medium\") = (%q, %q), want (%q, %q)", model2, effort2, "claude-sonnet-4", "medium")
	}

	reg := backend.NewRegistry()
	reg.Register(backend.ProviderModule{
		ID:          "no-title",
		DisplayName: "No Title",
	})
	reg.Register(backend.ProviderModule{
		ID:          "fallback-title",
		DisplayName: "Fallback Title",
		Capabilities: backend.Capabilities{
			TitleGeneration: true,
		},
		GenerateTitle: func(ctx context.Context, firstUserText string) (string, error) {
			return "Fallback Title", nil
		},
	})
	reg.Register(backend.ProviderModule{
		ID:          "active-title",
		DisplayName: "Active Title",
		Capabilities: backend.Capabilities{
			TitleGeneration: true,
		},
		GenerateTitle: func(ctx context.Context, firstUserText string) (string, error) {
			return "Active Title", nil
		},
	})

	cfg := config.Defaults
	cfg.Provider = "active-title"
	title, err := reg.GenerateTitle(context.Background(), cfg, "fix login bug")
	if err != nil {
		t.Fatalf("GenerateTitle active error: %v", err)
	}
	if title != "Active Title" {
		t.Fatalf("GenerateTitle active = %q, want %q", title, "Active Title")
	}

	cfg.Provider = "no-title"
	title, err = reg.GenerateTitle(context.Background(), cfg, "fix login bug")
	if err != nil {
		t.Fatalf("GenerateTitle fallback error: %v", err)
	}
	if title != "Fallback Title" {
		t.Fatalf("GenerateTitle fallback = %q, want %q", title, "Fallback Title")
	}
}

func TestRegistryUnknownProviderReturnsError(t *testing.T) {
	c := config.Defaults
	c.Provider = "nonexistent"
	_, err := backend.New(c, nil, nil)
	if err == nil {
		t.Fatal("expected error for unknown provider in New")
	}
	if !strings.Contains(err.Error(), "openai") || !strings.Contains(err.Error(), "agy") {
		t.Fatalf("New error should list registered provider IDs, got: %v", err)
	}

	err = backend.Login(context.Background(), "nonexistent")
	if err == nil {
		t.Fatal("expected error for unknown provider in Login")
	}
	if !strings.Contains(err.Error(), "openai") || !strings.Contains(err.Error(), "agy") {
		t.Fatalf("Login error should list registered provider IDs, got: %v", err)
	}
}
