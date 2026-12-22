package codex

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"kh/internal/provider"
)

type codexCatalogPayload struct {
	Models []struct {
		Slug                     string `json:"slug"`
		DisplayName              string `json:"display_name"`
		ContextWindow            int    `json:"context_window"`
		Visibility               string `json:"visibility"`
		DefaultReasoningLevel    string `json:"default_reasoning_level"`
		SupportedReasoningLevels []struct {
			Effort string `json:"effort"`
		} `json:"supported_reasoning_levels"`
	} `json:"models"`
}

// ListModels fetches the live OpenAI Codex model catalog using kh's OAuth
// credentials (refreshing if needed), falling back to the local Codex CLI
// models_cache.json when offline or unauthenticated.
func ListModels(ctx context.Context) ([]provider.ModelInfo, error) {
	live, liveErr := fetchLiveModels(ctx)
	if liveErr == nil && len(live) > 0 {
		return live, nil
	}
	cached, cacheErr := loadCachedCodexModels()
	if cacheErr == nil && len(cached) > 0 {
		return cached, nil
	}
	if liveErr != nil {
		return nil, liveErr
	}
	return nil, cacheErr
}

func fetchLiveModels(ctx context.Context) ([]provider.ModelInfo, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	access, account, err := Token(ctx)
	if err != nil {
		return nil, err
	}
	transport := http.DefaultClient.Transport
	if transport == nil {
		transport = http.DefaultTransport
	}
	client := http.Client{
		Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, codexModelsURL, nil)
	if err != nil {
		return nil, err
	}
	setHeaders(req, access, account)
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("codex models returned status %d", resp.StatusCode)
	}
	const maxCatalogBytes = 2 << 20
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxCatalogBytes+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxCatalogBytes {
		return nil, fmt.Errorf("codex models catalog too large")
	}
	return parseCodexCatalog(b)
}

func loadCachedCodexModels() ([]provider.ModelInfo, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(filepath.Join(home, ".codex", "models_cache.json"))
	if err != nil {
		return nil, err
	}
	return parseCodexCatalog(b)
}

func parseCodexCatalog(b []byte) ([]provider.ModelInfo, error) {
	var payload codexCatalogPayload
	if err := json.Unmarshal(b, &payload); err != nil {
		return nil, err
	}
	out := make([]provider.ModelInfo, 0, len(payload.Models))
	for _, m := range payload.Models {
		if m.Slug == "" {
			continue
		}
		if m.Visibility != "" && m.Visibility != "list" {
			continue
		}
		name := m.DisplayName
		if name == "" {
			name = m.Slug
		}
		efforts := make([]string, 0, len(m.SupportedReasoningLevels))
		for _, lvl := range m.SupportedReasoningLevels {
			if lvl.Effort != "" {
				efforts = append(efforts, lvl.Effort)
			}
		}
		if len(efforts) == 0 {
			efforts = []string{"low", "medium", "high"}
		}
		out = append(out, provider.ModelInfo{
			ID:               m.Slug,
			DisplayName:      name,
			Provider:         "codex",
			ContextWindow:    m.ContextWindow,
			DefaultEffort:    m.DefaultReasoningLevel,
			SupportedEfforts: efforts,
		})
	}
	return out, nil
}
