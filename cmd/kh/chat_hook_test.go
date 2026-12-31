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
			name: "openai memory model routes to codex when active chat is antigravity",
			cfg: config.Config{
				Provider:    "antigravity",
				Model:       "gemini-3-flash",
				MemoryModel: "gpt-5.4-mini",
				WebSearch:   true,
				Effort:      "high",
			},
			wantProvider: "codex",
			wantModel:    "gpt-5.4-mini",
		},
		{
			name: "o3 memory model routes to codex when active chat is antigravity",
			cfg: config.Config{
				Provider:    "antigravity",
				Model:       "gemini-3-flash",
				MemoryModel: "o3-mini",
			},
			wantProvider: "codex",
			wantModel:    "o3-mini",
		},
		{
			name: "codex slug routes to codex when active chat is antigravity",
			cfg: config.Config{
				Provider:    "antigravity",
				Model:       "gemini-3-flash",
				MemoryModel: "codex-mini-latest",
			},
			wantProvider: "codex",
			wantModel:    "codex-mini-latest",
		},
		{
			name: "gemini memory model routes to antigravity when active chat is codex",
			cfg: config.Config{
				Provider:    "codex",
				Model:       "gpt-5",
				MemoryModel: "gemini-2.5-flash",
			},
			wantProvider: "antigravity",
			wantModel:    "gemini-2.5-flash",
		},
		{
			name: "orchestrator memory model routes to antigravity when active chat is codex",
			cfg: config.Config{
				Provider:    "codex",
				Model:       "gpt-5",
				MemoryModel: "orchestrator-v1",
			},
			wantProvider: "antigravity",
			wantModel:    "orchestrator-v1",
		},
		{
			name: "empty memory model preserves active provider and model",
			cfg: config.Config{
				Provider:    "antigravity",
				Model:       "gemini-3-flash",
				MemoryModel: "",
			},
			wantProvider: "antigravity",
			wantModel:    "gemini-3-flash",
		},
		{
			name: "off memory model preserves active provider and model",
			cfg: config.Config{
				Provider:    "codex",
				Model:       "gpt-5",
				MemoryModel: "off",
			},
			wantProvider: "codex",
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
