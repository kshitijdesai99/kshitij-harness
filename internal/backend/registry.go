package backend

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"

	"kh/internal/config"
	"kh/internal/provider"
	"kh/internal/tools"
)

// ProviderModule describes one pluggable model or ecosystem provider.
type ProviderModule struct {
	ID                   string
	Aliases              []string
	DisplayName          string
	Accent               string
	AuthKind             AuthKind
	EnvVar               string
	Capabilities         Capabilities
	DefaultModel         string
	NewClient            func(c config.Config, ts []tools.Tool, out provider.Output) (provider.Provider, error)
	ListModels           func(ctx context.Context, cfg config.ProviderConfig) ([]provider.ModelInfo, error)
	Login                func(ctx context.Context) error
	SaveAPIKey           func(key string) error
	AuthStatus           func(ctx context.Context, cfg config.ProviderConfig) AuthStatus
	NormalizeModelEffort func(model, effort string) (string, string)
	GenerateTitle        func(ctx context.Context, cfg config.Config, firstUserText string) (string, error)
	Discover             func(ctx context.Context, cwd string) (EcosystemInventory, error)
}

// Registry stores registered provider modules and resolves canonical IDs and aliases.
type Registry struct {
	mu      sync.RWMutex
	order   []string
	modules map[string]ProviderModule
	aliases map[string]string
}

// NewRegistry creates an empty provider registry.
func NewRegistry() *Registry {
	return &Registry{
		modules: make(map[string]ProviderModule),
		aliases: make(map[string]string),
	}
}

// Register adds or replaces a provider module and indexes its canonical ID and aliases.
func (r *Registry) Register(m ProviderModule) {
	id := strings.ToLower(strings.TrimSpace(m.ID))
	if id == "" {
		return
	}
	m.ID = id
	aliases := make([]string, 0, len(m.Aliases))
	for _, alias := range m.Aliases {
		if norm := strings.ToLower(strings.TrimSpace(alias)); norm != "" && norm != id {
			aliases = append(aliases, norm)
		}
	}
	m.Aliases = aliases

	r.mu.Lock()
	defer r.mu.Unlock()
	if prev, exists := r.modules[id]; exists {
		for _, oldAlias := range prev.Aliases {
			if r.aliases[oldAlias] == id {
				delete(r.aliases, oldAlias)
			}
		}
	} else {
		r.order = append(r.order, id)
	}
	r.modules[id] = m
	r.aliases[id] = id
	for _, alias := range aliases {
		r.aliases[alias] = id
	}
}

// Get looks up a provider module by canonical ID or alias.
func (r *Registry) Get(name string) (ProviderModule, bool) {
	key := strings.ToLower(strings.TrimSpace(name))
	r.mu.RLock()
	defer r.mu.RUnlock()
	id, ok := r.aliases[key]
	if !ok {
		return ProviderModule{}, false
	}
	m, ok := r.modules[id]
	return m, ok
}

// List returns all registered provider modules in registration order.
func (r *Registry) List() []ProviderModule {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]ProviderModule, 0, len(r.order))
	for _, id := range r.order {
		out = append(out, r.modules[id])
	}
	return out
}

// Normalize resolves a provider alias to its canonical registered ID, or returns
// the trimmed lowercase input if unregistered.
func (r *Registry) Normalize(name string) string {
	key := strings.ToLower(strings.TrimSpace(name))
	r.mu.RLock()
	defer r.mu.RUnlock()
	if id, ok := r.aliases[key]; ok {
		return id
	}
	return key
}

func (r *Registry) registeredIDs() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]string, len(r.order))
	copy(out, r.order)
	return out
}

// New constructs a provider client for c.Provider using the registered module.
func (r *Registry) New(c config.Config, ts []tools.Tool, out provider.Output) (provider.Provider, error) {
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
	m, ok := r.Get(c.Provider)
	if !ok {
		return nil, fmt.Errorf("unsupported provider %q (registered: %s)", c.Provider, strings.Join(r.registeredIDs(), ", "))
	}
	if m.NewClient == nil {
		return nil, fmt.Errorf("provider %q does not support model execution", m.ID)
	}
	return m.NewClient(c, ts, out)
}

// Login runs interactive authentication for the named provider.
func (r *Registry) Login(ctx context.Context, name string) error {
	m, ok := r.Get(name)
	if !ok {
		return fmt.Errorf("unsupported provider %q (registered: %s)", name, strings.Join(r.registeredIDs(), ", "))
	}
	if m.Login == nil {
		return fmt.Errorf("provider %q does not support interactive login", m.ID)
	}
	return m.Login(ctx)
}

// Catalogs concurrently queries live model catalogs for all enabled model providers.
func (r *Registry) Catalogs(ctx context.Context, cfg config.Config) []provider.ProviderCatalog {
	modules := r.List()
	type entry struct {
		mod ProviderModule
		cfg config.ProviderConfig
	}
	active := make([]entry, 0, len(modules))
	for _, m := range modules {
		if !m.Capabilities.Models || m.ListModels == nil {
			continue
		}
		pcfg := cfg.ProviderSettings(m.ID, m.Aliases...)
		if !pcfg.IsEnabled() {
			continue
		}
		active = append(active, entry{mod: m, cfg: pcfg})
	}

	out := make([]provider.ProviderCatalog, len(active))
	var wg sync.WaitGroup
	wg.Add(len(active))
	for i, item := range active {
		go func(idx int, e entry) {
			defer wg.Done()
			models, err := e.mod.ListModels(ctx, e.cfg)
			if models == nil {
				models = []provider.ModelInfo{}
			}
			cat := provider.ProviderCatalog{
				ID:          e.mod.ID,
				DisplayName: e.mod.DisplayName,
				Available:   err == nil && len(models) > 0,
				Models:      models,
			}
			if err != nil {
				cat.Error = err.Error()
			}
			out[idx] = cat
		}(i, item)
	}
	wg.Wait()
	return out
}

// GenerateTitle delegates title generation to the active provider when supported,
// falling back to the first enabled registered provider supporting TitleGeneration.
func (r *Registry) GenerateTitle(ctx context.Context, cfg config.Config, firstUserText string) (string, error) {
	if m, ok := r.Get(cfg.Provider); ok && m.Capabilities.TitleGeneration && m.GenerateTitle != nil {
		if cfg.ProviderSettings(m.ID, m.Aliases...).IsEnabled() {
			return m.GenerateTitle(ctx, cfg, firstUserText)
		}
	}
	for _, m := range r.List() {
		if !m.Capabilities.TitleGeneration || m.GenerateTitle == nil {
			continue
		}
		if !cfg.ProviderSettings(m.ID, m.Aliases...).IsEnabled() {
			continue
		}
		return m.GenerateTitle(ctx, cfg, firstUserText)
	}
	return "", fmt.Errorf("no enabled provider supports title generation")
}
