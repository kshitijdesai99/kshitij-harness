package codex

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"time"
)

// A high client_version avoids being served an older, gated model catalog.
const codexModelsURL = "https://chatgpt.com/backend-api/codex/models?client_version=99.0.0"

// One snapshot per provider, including failures. Only the background lookup
// writes windows; close(done) publishes the immutable map without touching Client.
type windowCatalog struct {
	done    chan struct{}
	windows map[string]int
}

func startWindowCatalog() *windowCatalog {
	cat := &windowCatalog{done: make(chan struct{})}
	path, transport := tokenPath(), http.DefaultClient.Transport
	if transport == nil {
		transport = http.DefaultTransport
	}
	go func() {
		defer close(cat.done)
		cat.windows = fetchWindows(path, transport)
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

// A missing or unavailable limit is harmless: keep the context-used count.
func fetchWindows(path string, transport http.RoundTripper) map[string]int {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	access, account := catalogCredentials(path)
	if access == "" || account == "" {
		return nil
	}
	client := http.Client{
		Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse // do not forward account headers to another URL
		},
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, codexModelsURL, nil)
	setHeaders(req, access, account)
	resp, err := client.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	const maxCatalogBytes = 1 << 20
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxCatalogBytes+1))
	if err != nil || len(b) > maxCatalogBytes {
		return nil
	}
	var catalog struct {
		Models []struct {
			Slug   string `json:"slug"`
			Window int    `json:"context_window"`
		} `json:"models"`
	}
	if json.Unmarshal(b, &catalog) != nil {
		return nil
	}
	windows := make(map[string]int, len(catalog.Models))
	for _, model := range catalog.Models {
		if model.Slug != "" && model.Window > 0 {
			windows[model.Slug] = model.Window
		}
	}
	return windows
}
