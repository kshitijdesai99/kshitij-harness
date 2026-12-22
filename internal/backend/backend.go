// Package backend selects adapters without coupling the provider contract to them.
package backend

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"

	"kh/internal/config"
	"kh/internal/provider"
	"kh/internal/provider/antigravity"
	"kh/internal/provider/codex"
	"kh/internal/tools"
)

// Normalize resolves user-friendly provider aliases to canonical backend IDs.
func Normalize(name string) string {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "openai", "codex":
		return "codex"
	case "antigravity", "agy":
		return "antigravity"
	default:
		return strings.ToLower(strings.TrimSpace(name))
	}
}

// New is the only backend-selection point. New models within a backend use
// Config.Model; a different API needs a new adapter, not changes to the loop.
func New(c config.Config, ts []tools.Tool, out provider.Output) (provider.Provider, error) {
	// In ecosystem sessions, self/parent identity is delivered via transient
	// runtime context so every root and worker shares one static prompt cache key.
	if parent := os.Getenv("KH_PARENT"); parent != "" && os.Getenv("KH_ECOSYSTEM_ID") == "" {
		for _, tool := range ts {
			if tool.Name == "agents" {
				c.System += "\nYour address is " + os.Getenv("KH_AGENT") + "; parent: " + parent + ". Use the native agents tool to coordinate directly with peers and send results to your parent."
				break
			}
		}
	}
	switch Normalize(c.Provider) {
	case "codex":
		return codex.New(c, ts, out), nil
	case "antigravity":
		return antigravity.New(c, out), nil
	default:
		return nil, fmt.Errorf("unsupported provider %q", c.Provider)
	}
}

func Login(ctx context.Context, name string) error {
	switch Normalize(name) {
	case "codex":
		return codex.Login(ctx)
	case "antigravity":
		return antigravity.Login(ctx)
	default:
		return fmt.Errorf("unsupported provider %q", name)
	}
}

// Catalogs concurrently loads live model catalogs for OpenAI (Codex) and Antigravity.
func Catalogs(ctx context.Context) []provider.ProviderCatalog {
	out := make([]provider.ProviderCatalog, 2)
	var wg sync.WaitGroup
	wg.Add(2)

	go func() {
		defer wg.Done()
		models, err := codex.ListModels(ctx)
		cat := provider.ProviderCatalog{
			ID:          "codex",
			DisplayName: "OpenAI",
			Available:   err == nil && len(models) > 0,
			Models:      models,
		}
		if err != nil {
			cat.Error = err.Error()
		}
		out[0] = cat
	}()

	go func() {
		defer wg.Done()
		models, err := antigravity.ListModels(ctx)
		cat := provider.ProviderCatalog{
			ID:          "antigravity",
			DisplayName: "Antigravity",
			Available:   err == nil && len(models) > 0,
			Models:      models,
		}
		if err != nil {
			cat.Error = err.Error()
		}
		out[1] = cat
	}()

	wg.Wait()
	return out
}
