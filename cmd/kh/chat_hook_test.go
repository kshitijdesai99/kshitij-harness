package main

import (
	"testing"

	"kh/internal/config"
)

func TestHookConfigProviderRouting(t *testing.T) {
	tests := []struct {
		name         string
		cfg          config.Config
		wantProvider string
		wantModel    string
	}{
		{
			name: "openai memory model routes to openai when active chat is antigravity",
			cfg: config.Config{
				Provider:    "antigravity",
				Model:       "gemini-3-flash",
				MemoryModel: "gpt-5.4-mini",
				WebSearch:   true,
				Effort:      "high",
			},
			wantProvider: "openai",
			wantModel:    "gpt-5.4-mini",
		},
		{
			name: "o3 memory model routes to openai when active chat is antigravity",
			cfg: config.Config{
				Provider:    "antigravity",
				Model:       "gemini-3-flash",
				MemoryModel: "o3-mini",
			},
			wantProvider: "openai",
			wantModel:    "o3-mini",
		},
		{
			name: "codex slug routes to openai when active chat is antigravity",
			cfg: config.Config{
				Provider:    "antigravity",
				Model:       "gemini-3-flash",
				MemoryModel: "codex-mini-latest",
			},
			wantProvider: "openai",
			wantModel:    "codex-mini-latest",
		},
		{
			name: "gemini memory model routes to agy when active chat is codex",
			cfg: config.Config{
				Provider:    "codex",
				Model:       "gpt-5",
				MemoryModel: "gemini-2.5-flash",
			},
			wantProvider: "agy",
			wantModel:    "gemini-2.5-flash",
		},
		{
			name: "orchestrator memory model routes to agy when active chat is codex",
			cfg: config.Config{
				Provider:    "codex",
				Model:       "gpt-5",
				MemoryModel: "orchestrator-v1",
			},
			wantProvider: "agy",
			wantModel:    "orchestrator-v1",
		},
		{
			name: "empty memory model preserves active provider and model",
			cfg: config.Config{
				Provider:    "antigravity",
				Model:       "gemini-3-flash",
				MemoryModel: "",
			},
			wantProvider: "agy",
			wantModel:    "gemini-3-flash",
		},
		{
			name: "off memory model preserves active provider and model",
			cfg: config.Config{
				Provider:    "codex",
				Model:       "gpt-5",
				MemoryModel: "off",
			},
			wantProvider: "openai",
			wantModel:    "gpt-5",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := hookConfig(tc.cfg)
			if got.Provider != tc.wantProvider {
				t.Errorf("Provider = %q, want %q", got.Provider, tc.wantProvider)
			}
			if got.Model != tc.wantModel {
				t.Errorf("Model = %q, want %q", got.Model, tc.wantModel)
			}
			if got.WebSearch {
				t.Errorf("WebSearch = true, want false")
			}
			if got.Effort != "low" {
				t.Errorf("Effort = %q, want %q", got.Effort, "low")
			}
		})
	}
}

func TestHookConfigExplicitMemoryProvider(t *testing.T) {
	cfg := config.Config{
		Provider:       "openai",
		Model:          "gpt-6-luna",
		MemoryProvider: "openrouter",
		MemoryModel:    "openai/gpt-4o-mini",
		WebSearch:      true,
		Effort:         "high",
	}
	got := hookConfig(cfg)
	if got.Provider != "openrouter" {
		t.Errorf("Provider = %q, want %q", got.Provider, "openrouter")
	}
	if got.Model != "openai/gpt-4o-mini" {
		t.Errorf("Model = %q, want %q", got.Model, "openai/gpt-4o-mini")
	}
	if got.WebSearch {
		t.Errorf("WebSearch = true, want false")
	}
	if got.Effort != "low" {
		t.Errorf("Effort = %q, want %q", got.Effort, "low")
	}
}

func TestHookConfigLegacyPrefixFallback(t *testing.T) {
	cfg := config.Config{
		Provider:       "agy",
		Model:          "gemini-4-neon-high",
		MemoryProvider: "",
		MemoryModel:    "gpt-6.2-sol",
	}
	got := hookConfig(cfg)
	if got.Provider != "openai" {
		t.Errorf("Provider = %q, want %q", got.Provider, "openai")
	}
	if got.Model != "gpt-6.2-sol" {
		t.Errorf("Model = %q, want %q", got.Model, "gpt-6.2-sol")
	}
}
