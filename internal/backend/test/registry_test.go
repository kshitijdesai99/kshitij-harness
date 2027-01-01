package test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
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
		GenerateTitle: func(ctx context.Context, cfg config.Config, firstUserText string) (string, error) {
			return "Fallback Title", nil
		},
	})
	reg.Register(backend.ProviderModule{
		ID:          "active-title",
		DisplayName: "Active Title",
		Capabilities: backend.Capabilities{
			TitleGeneration: true,
		},
		GenerateTitle: func(ctx context.Context, cfg config.Config, firstUserText string) (string, error) {
			return "Active Title:" + cfg.Model, nil
		},
	})

	cfg := config.Defaults
	cfg.Provider = "active-title"
	cfg.Model = "m-test"
	title, err := reg.GenerateTitle(context.Background(), cfg, "fix login bug")
	if err != nil {
		t.Fatalf("GenerateTitle active error: %v", err)
	}
	if title != "Active Title:m-test" {
		t.Fatalf("GenerateTitle active = %q, want %q", title, "Active Title:m-test")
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

func TestRegistryGenerateTitleUsesActiveProviderWithoutAgyFallback(t *testing.T) {
	for _, id := range []string{"openrouter", "openai"} {
		mod, ok := backend.Get(id)
		if !ok {
			t.Fatalf("backend.Get(%q) returned ok=false", id)
		}
		if !mod.Capabilities.TitleGeneration || mod.GenerateTitle == nil {
			t.Fatalf("provider %q missing native TitleGeneration capability or callback", id)
		}
	}

	binDir := t.TempDir()
	marker := filepath.Join(t.TempDir(), "agy-invoked")
	agyStub := filepath.Join(binDir, "agy")
	if err := os.WriteFile(agyStub, []byte("#!/bin/sh\ntouch "+marker+"\necho '{\"status\":\"SUCCESS\",\"response\":\"Agy Fallback Title\"}'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("OPENROUTER_API_KEY", "sk-or-test-registry-title")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"id\":\"gen-reg\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"OpenRouter Native Title\"},\"finish_reason\":\"stop\"}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	orCfg := config.Defaults
	orCfg.Provider = "openrouter"
	orCfg.Model = "openai/gpt-4o-mini"
	orCfg.Providers = map[string]config.ProviderConfig{
		"openrouter": {BaseURL: srv.URL},
	}

	title, err := backend.GenerateTitle(context.Background(), orCfg, "Refactor auth middleware")
	if err != nil {
		t.Fatalf("backend.GenerateTitle(openrouter) error: %v", err)
	}
	if title != "OpenRouter Native Title" {
		t.Fatalf("backend.GenerateTitle(openrouter) = %q, want %q", title, "OpenRouter Native Title")
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("expected agy CLI not to be invoked for openrouter, marker stat err=%v", err)
	}

	// An error from the active provider must not fall back to agy CLI.
	t.Setenv("OPENROUTER_API_KEY", "")
	if _, err := backend.GenerateTitle(context.Background(), orCfg, "Refactor auth middleware"); err == nil {
		t.Fatal("expected error when openrouter key is missing, got nil")
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("expected agy CLI not to be invoked on openrouter error, marker stat err=%v", err)
	}

	// OpenAI (including alias codex) must route to codex without invoking agy CLI.
	oaiCfg := config.Defaults
	oaiCfg.Provider = "codex"
	if _, err := backend.GenerateTitle(context.Background(), oaiCfg, "Refactor auth middleware"); err == nil {
		t.Fatal("expected openai auth error with empty HOME, got nil")
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("expected agy CLI not to be invoked for openai, marker stat err=%v", err)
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

func TestRegistryCatalogsNeverNilModels(t *testing.T) {
	reg := backend.NewRegistry()
	reg.Register(backend.ProviderModule{
		ID:          "nil-ok",
		DisplayName: "Nil OK",
		Capabilities: backend.Capabilities{
			Models: true,
		},
		ListModels: func(ctx context.Context, cfg config.ProviderConfig) ([]provider.ModelInfo, error) {
			return nil, nil
		},
	})
	reg.Register(backend.ProviderModule{
		ID:          "nil-err",
		DisplayName: "Nil Err",
		Capabilities: backend.Capabilities{
			Models: true,
		},
		ListModels: func(ctx context.Context, cfg config.ProviderConfig) ([]provider.ModelInfo, error) {
			return nil, errors.New("backend unavailable")
		},
	})

	cats := reg.Catalogs(context.Background(), config.Defaults)
	if len(cats) != 2 {
		t.Fatalf("len(cats) = %d, want 2", len(cats))
	}
	for _, cat := range cats {
		if cat.Models == nil {
			t.Fatalf("catalog %q has nil Models slice", cat.ID)
		}
	}
	raw, err := json.Marshal(cats)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), `"models":null`) {
		t.Fatalf("serialized JSON must not contain \"models\":null: %s", raw)
	}
	if strings.Count(string(raw), `"models":[]`) != 2 {
		t.Fatalf("expected two \"models\":[] entries in JSON: %s", raw)
	}
}
