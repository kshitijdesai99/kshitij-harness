// Package backend selects adapters without coupling the provider contract to them.
package backend

import (
	"context"

	"kh/internal/config"
	"kh/internal/provider"
	"kh/internal/tools"
)

var defaultRegistry = NewRegistry()

// Register adds or replaces a provider module on the default registry.
func Register(m ProviderModule) {
	defaultRegistry.Register(m)
}

// Get looks up a registered provider module by canonical ID or alias.
func Get(name string) (ProviderModule, bool) {
	return defaultRegistry.Get(name)
}

// List returns all registered provider modules in registration order.
func List() []ProviderModule {
	return defaultRegistry.List()
}

// Normalize resolves user-friendly provider aliases to canonical backend IDs.
func Normalize(name string) string {
	return defaultRegistry.Normalize(name)
}

// New is the only backend-selection point. New models within a backend use
// Config.Model; a different API needs a new adapter, not changes to the loop.
func New(c config.Config, ts []tools.Tool, out provider.Output) (provider.Provider, error) {
	return defaultRegistry.New(c, ts, out)
}

// Login runs interactive authentication for the named provider.
func Login(ctx context.Context, name string) error {
	return defaultRegistry.Login(ctx, name)
}

// Catalogs concurrently loads live model catalogs using default provider settings.
func Catalogs(ctx context.Context) []provider.ProviderCatalog {
	return CatalogsWithConfig(ctx, config.Defaults)
}

// CatalogsWithConfig concurrently loads live model catalogs for enabled providers.
func CatalogsWithConfig(ctx context.Context, cfg config.Config) []provider.ProviderCatalog {
	return defaultRegistry.Catalogs(ctx, cfg)
}

// GenerateTitle delegates title generation to the active provider when supported,
// falling back to the first enabled registered provider supporting TitleGeneration.
func GenerateTitle(ctx context.Context, cfg config.Config, firstUserText string) (string, error) {
	return defaultRegistry.GenerateTitle(ctx, cfg, firstUserText)
}
