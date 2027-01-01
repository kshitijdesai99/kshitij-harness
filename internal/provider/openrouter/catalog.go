package openrouter

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"kh/internal/config"
	"kh/internal/provider"
)

type modelsResponse struct {
	Data []struct {
		ID            string `json:"id"`
		Name          string `json:"name"`
		ContextLength int    `json:"context_length"`
	} `json:"data"`
}

// ListModels fetches the live OpenRouter model catalog from GET <baseURL>/models.
func ListModels(ctx context.Context, pcfg config.ProviderConfig) ([]provider.ModelInfo, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	apiKey, _, _ := ResolveAPIKey(pcfg)
	endpoint := resolveBaseURL(pcfg) + "/models"

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("openrouter: build models request: %s", redactKey(err.Error(), apiKey))
	}
	setHeaders(req, apiKey)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("openrouter: fetch models: %s", redactKey(err.Error(), apiKey))
	}
	defer resp.Body.Close()

	const maxCatalogBytes = 4 << 20
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxCatalogBytes+1))
	if err != nil {
		return nil, fmt.Errorf("openrouter: read models response: %s", redactKey(err.Error(), apiKey))
	}
	if len(body) > maxCatalogBytes {
		return nil, fmt.Errorf("openrouter: models catalog too large")
	}
	if resp.StatusCode != http.StatusOK {
		msg := strings.TrimSpace(redactKey(string(body), apiKey))
		if len(msg) > 256 {
			msg = msg[:256]
		}
		if msg != "" {
			return nil, fmt.Errorf("openrouter: models returned status %d: %s", resp.StatusCode, msg)
		}
		return nil, fmt.Errorf("openrouter: models returned status %d", resp.StatusCode)
	}

	var payload modelsResponse
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("openrouter: decode models catalog: %w", err)
	}

	out := make([]provider.ModelInfo, 0, len(payload.Data))
	for _, m := range payload.Data {
		id := strings.TrimSpace(m.ID)
		if id == "" {
			continue
		}
		name := strings.TrimSpace(m.Name)
		if name == "" {
			name = id
		}
		out = append(out, provider.ModelInfo{
			ID:            id,
			DisplayName:   name,
			Provider:      "openrouter",
			ContextWindow: m.ContextLength,
		})
	}
	cacheModelWindows(resolveBaseURL(pcfg), out)
	return out, nil
}

var (
	windowCacheMu sync.RWMutex
	windowCache   = map[string]map[string]int{}
)

func cacheModelWindows(baseURL string, models []provider.ModelInfo) {
	if len(models) == 0 {
		return
	}
	windows := make(map[string]int, len(models))
	for _, m := range models {
		if m.ID != "" && m.ContextWindow > 0 {
			windows[m.ID] = m.ContextWindow
		}
	}
	if len(windows) == 0 {
		return
	}
	windowCacheMu.Lock()
	windowCache[baseURL] = windows
	windowCacheMu.Unlock()
}

func cachedModelWindow(pcfg config.ProviderConfig, model string) (int, bool) {
	baseURL := resolveBaseURL(pcfg)
	windowCacheMu.RLock()
	windows, ok := windowCache[baseURL]
	var w int
	if ok {
		w = windows[model]
	}
	windowCacheMu.RUnlock()
	return w, ok
}

type windowCatalog struct {
	done    chan struct{}
	windows map[string]int
}

func startWindowCatalog(pcfg config.ProviderConfig) *windowCatalog {
	cat := &windowCatalog{done: make(chan struct{})}
	go func() {
		defer close(cat.done)
		models, err := ListModels(context.Background(), pcfg)
		if err != nil {
			return
		}
		windows := make(map[string]int, len(models))
		for _, m := range models {
			if m.ID != "" && m.ContextWindow > 0 {
				windows[m.ID] = m.ContextWindow
			}
		}
		cat.windows = windows
	}()
	return cat
}

func (cat *windowCatalog) readyWindow(model string) int {
	select {
	case <-cat.done:
		return cat.windows[model]
	default:
		return 0
	}
}
