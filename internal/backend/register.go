package backend

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"

	"kh/internal/config"
	"kh/internal/provider"
	"kh/internal/provider/antigravity"
	"kh/internal/provider/codex"
	"kh/internal/provider/openrouter"
	"kh/internal/tools"
)

func init() {
	registerBuiltins(defaultRegistry)
}

func registerBuiltins(r *Registry) {
	r.Register(ProviderModule{
		ID:           "openai",
		Aliases:      []string{"codex"},
		DisplayName:  "OpenAI",
		Accent:       "#10a37f",
		AuthKind:     AuthOAuth,
		DefaultModel: "gpt-6-luna",
		Capabilities: Capabilities{
			Models:          true,
			Effort:          true,
			WebSearch:       true,
			TitleGeneration: true,
			EffortLevels:    []string{"low", "medium", "high"},
			ImportFacets:    []Facet{FacetSkills, FacetPlugins, FacetHooks, FacetRules, FacetMCP},
		},
		NewClient: func(c config.Config, ts []tools.Tool, out provider.Output) (provider.Provider, error) {
			return codex.New(c, ts, out), nil
		},
		ListModels: func(ctx context.Context, _ config.ProviderConfig) ([]provider.ModelInfo, error) {
			return codex.ListModels(ctx)
		},
		Login: codex.Login,
		AuthStatus: func(_ context.Context, _ config.ProviderConfig) AuthStatus {
			path := filepath.Join(config.Dir(), "codex.json")
			info, err := os.Stat(path)
			if err == nil && !info.IsDir() && info.Size() > 0 {
				return AuthStatus{
					Configured: true,
					Source:     path,
					Detail:     "OAuth credentials configured",
				}
			}
			return AuthStatus{
				Configured: false,
				Detail:     "Run kh login openai",
			}
		},
		GenerateTitle: codex.GenerateTitle,
		Discover: func(ctx context.Context, homeDir string) (EcosystemInventory, error) {
			return DiscoverOpenAI(ctx, homeDir)
		},
	})

	r.Register(ProviderModule{
		ID:           "agy",
		Aliases:      []string{"antigravity"},
		DisplayName:  "Antigravity",
		Accent:       "#4285f4",
		AuthKind:     AuthCLI,
		DefaultModel: "gemini-4-neon-high",
		Capabilities: Capabilities{
			Models:          true,
			Effort:          true,
			TitleGeneration: true,
			EffortLevels:    []string{"none", "low", "medium", "high", "xhigh", "max"},
			ImportFacets:    []Facet{FacetSkills, FacetPlugins, FacetRules, FacetMCP},
		},
		NewClient: func(c config.Config, _ []tools.Tool, out provider.Output) (provider.Provider, error) {
			return antigravity.New(c, out), nil
		},
		ListModels: func(ctx context.Context, _ config.ProviderConfig) ([]provider.ModelInfo, error) {
			return antigravity.ListModels(ctx)
		},
		Login: antigravity.Login,
		AuthStatus: func(_ context.Context, _ config.ProviderConfig) AuthStatus {
			if path, err := exec.LookPath("agy"); err == nil {
				return AuthStatus{
					Configured: true,
					Source:     path,
					Detail:     "Antigravity CLI available",
				}
			}
			if home, err := os.UserHomeDir(); err == nil {
				candidate := filepath.Join(home, ".local", "bin", "agy")
				if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
					return AuthStatus{
						Configured: true,
						Source:     candidate,
						Detail:     "Antigravity CLI available",
					}
				}
			}
			return AuthStatus{
				Configured: false,
				Detail:     "Install agy CLI and run kh login agy",
			}
		},
		NormalizeModelEffort: func(model, effort string) (string, string) {
			if _, embedded := antigravity.SplitEffortSuffix(model); embedded != "" {
				return model, embedded
			}
			return model, effort
		},
		GenerateTitle: func(ctx context.Context, _ config.Config, firstUserText string) (string, error) {
			return antigravity.GenerateTitle(ctx, firstUserText)
		},
		Discover: func(ctx context.Context, homeDir string) (EcosystemInventory, error) {
			return DiscoverAgy(ctx, homeDir)
		},
	})

	r.Register(ProviderModule{
		ID:          "openrouter",
		DisplayName: "OpenRouter",
		Accent:      "#6366f1",
		AuthKind:    AuthAPIKey,
		EnvVar:      openrouter.DefaultEnvVar,
		Capabilities: Capabilities{
			Models:          true,
			TitleGeneration: true,
		},
		GenerateTitle: openrouter.GenerateTitle,
		NewClient: func(c config.Config, ts []tools.Tool, out provider.Output) (provider.Provider, error) {
			return openrouter.New(c, c.ProviderSettings("openrouter"), ts, out), nil
		},
		ListModels: func(ctx context.Context, cfg config.ProviderConfig) ([]provider.ModelInfo, error) {
			return openrouter.ListModels(ctx, cfg)
		},
		Login:      openrouter.Login,
		SaveAPIKey: openrouter.SaveAPIKey,
		AuthStatus: func(_ context.Context, cfg config.ProviderConfig) AuthStatus {
			configured, source := openrouter.AuthStatus(cfg)
			if configured {
				return AuthStatus{
					Configured: true,
					Source:     source,
					Detail:     "API key configured",
				}
			}
			return AuthStatus{
				Configured: false,
				Detail:     "Set OPENROUTER_API_KEY or run kh login openrouter",
			}
		},
	})

	r.Register(ProviderModule{
		ID:          "local",
		DisplayName: "Local",
		Accent:      "#6b7280",
		AuthKind:    AuthNone,
		Capabilities: Capabilities{
			Models:       false,
			ImportFacets: []Facet{FacetSkills, FacetPlugins, FacetRules, FacetMCP},
		},
		AuthStatus: func(_ context.Context, _ config.ProviderConfig) AuthStatus {
			return AuthStatus{
				Configured: true,
				Detail:     "Local filesystem assets",
			}
		},
		Discover: func(ctx context.Context, homeDir string) (EcosystemInventory, error) {
			return DiscoverLocal(ctx, homeDir)
		},
	})
}
