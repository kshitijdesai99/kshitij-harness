package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"kh/internal/backend"
	"kh/internal/config"
	"kh/internal/projectconfig"
	"kh/internal/provider"
	"kh/internal/tools"
	"kh/internal/webui"
)

// These are component bytes, not provider wire sizes or tokenizer counts.
// Keep this diagnostic independent of the provider's private request format.
type bootstrapDiagnostic struct {
	core, runtime, project, toolMetadata int
	exposed, available                   int
}

func newBootstrapDiagnostic(core, system, project string, exposed []tools.Tool, available int) bootstrapDiagnostic {
	metadata := make([]map[string]any, 0, len(exposed))
	for _, tool := range exposed {
		metadata = append(metadata, map[string]any{"name": tool.Name, "description": tool.Description, "params": tool.Params, "required": tool.Required, "input_schema": tool.InputSchema})
	}
	encoded, _ := json.Marshal(metadata)
	return bootstrapDiagnostic{core: len(core), runtime: len(system) - len(core) - len(project), project: len(project), toolMetadata: len(encoded), exposed: len(exposed), available: available}
}

func (d bootstrapDiagnostic) awareness() string {
	return fmt.Sprintf("(context) %d tool wrappers; %d native/MCP operations discoverable; project guidance loaded, capabilities on demand (/project diagnostics)", d.exposed, d.available)
}

func (d bootstrapDiagnostic) warning() string {
	// Instructions cannot be silently evicted to meet the compact design target.
	floor := d.core + d.runtime + d.project
	if floor > 5000*4 {
		return "(context) mandatory instruction floor exceeds the ~5,000-token design target by the bytes/4 heuristic; preserved without dropping guidance. Inspect /project diagnostics."
	}
	return ""
}

func (d bootstrapDiagnostic) summary() string {
	var out strings.Builder
	floor := d.core + d.runtime + d.project
	fmt.Fprintf(&out, "Startup context components (bytes, not provider tokens): core=%d runtime=%d project=%d tool_metadata_json=%d; %d exposed wrappers / %d discoverable operations.\n", d.core, d.runtime, d.project, d.toolMetadata, d.exposed, d.available)
	fmt.Fprintf(&out, "Known instruction floor: %d bytes (~%d tokens by bytes/4 heuristic). Tool metadata is adapter-neutral JSON, not the wire schema. Excludes history, user input, recalled memory, provider framing and hosted tools. Actual provider input tokens appear in turn metrics.\n", floor, (floor+3)/4)
	if warning := d.warning(); warning != "" {
		fmt.Fprintln(&out, warning)
	}
	return out.String()
}

func (d bootstrapDiagnostic) breakdown() webui.BootstrapBreakdown {
	return webui.BootstrapBreakdown{
		CoreBytes:         d.core,
		RuntimeBytes:      d.runtime,
		ProjectBytes:      d.project,
		ToolMetadataBytes: d.toolMetadata,
		TotalBytes:        d.core + d.runtime + d.project + d.toolMetadata,
		ExposedTools:      d.exposed,
		AvailableTools:    d.available,
	}
}

// collectSelectedImports gathers all explicitly opted-in user-home ecosystem
// assets across enabled providers. Nothing is imported unless its provider is
// enabled and its ID appears in that provider's imports allowlist.
func collectSelectedImports(ctx context.Context, cfg config.Config, homeDir string) []projectconfig.SelectedImport {
	var selected []projectconfig.SelectedImport
	for _, mod := range backend.List() {
		pcfg := cfg.ProviderSettings(mod.ID, mod.Aliases...)
		if !pcfg.IsEnabled() {
			continue
		}
		imp := pcfg.Imports
		if len(imp.Skills) == 0 && len(imp.Plugins) == 0 && len(imp.Hooks) == 0 && len(imp.Rules) == 0 && len(imp.MCP) == 0 {
			continue
		}
		inv, err := discoverProviderInventory(ctx, mod, homeDir)
		if err != nil {
			continue
		}
		selected = appendMatchingImports(selected, mod.ID, inv.Skills, imp.Skills)
		selected = appendMatchingImports(selected, mod.ID, inv.Plugins, imp.Plugins)
		selected = appendMatchingImports(selected, mod.ID, inv.Hooks, imp.Hooks)
		selected = appendMatchingImports(selected, mod.ID, inv.Rules, imp.Rules)
		selected = appendMatchingImports(selected, mod.ID, inv.MCP, imp.MCP)
	}
	return selected
}

func discoverProviderInventory(ctx context.Context, mod backend.ProviderModule, homeDir string) (backend.EcosystemInventory, error) {
	if strings.TrimSpace(homeDir) != "" {
		switch mod.ID {
		case "openai":
			return backend.DiscoverOpenAI(ctx, homeDir)
		case "agy":
			return backend.DiscoverAgy(ctx, homeDir)
		case "local":
			return backend.DiscoverLocal(ctx, homeDir)
		}
	}
	if mod.Discover == nil {
		return backend.EcosystemInventory{}, nil
	}
	return mod.Discover(ctx, homeDir)
}

func appendMatchingImports(dst []projectconfig.SelectedImport, providerID string, items []backend.EcosystemItem, wanted []string) []projectconfig.SelectedImport {
	if len(wanted) == 0 || len(items) == 0 {
		return dst
	}
	allow := make(map[string]bool, len(wanted))
	for _, id := range wanted {
		if norm := strings.TrimSpace(id); norm != "" {
			allow[norm] = true
		}
	}
	for _, item := range items {
		if !allow[item.ID] && !allow[item.Name] {
			continue
		}
		dst = append(dst, projectconfig.SelectedImport{
			Provider:  providerID,
			ID:        item.ID,
			Name:      item.Name,
			Path:      item.Path,
			Facet:     string(item.Facet),
			BundleDir: item.Meta["bundle_dir"],
		})
	}
	return dst
}

// resolveProjectFoundation loads project configuration with home-directory
// auto-import disabled and only explicitly selected provider imports attached.
func resolveProjectFoundation(ctx context.Context, cfg config.Config, cwd string) (projectconfig.FoundationSnapshot, error) {
	homeDir, _ := os.UserHomeDir()
	selected := collectSelectedImports(ctx, cfg, homeDir)
	return projectconfig.ResolveWithOptions(ctx, cwd, projectconfig.LoadOptions{
		HomeDir:           homeDir,
		SkipHomeAncestors: true,
		Selected:          selected,
	})
}

func providerSupportsWebSearch(cfg config.Config) (bool, error) {
	probe, err := backend.New(cfg, nil, nil)
	if err != nil {
		return false, err
	}
	_, ok := probe.(provider.OnDemandWebSearch)
	return ok, nil
}

// buildProviderAndTools constructs the provider client and effective tool list.
// When cfg.WebSearch is true, enable_web_search is registered only if the
// provider implements provider.OnDemandWebSearch; otherwise web search is
// skipped cleanly without failing session startup.
func buildProviderAndTools(ctx context.Context, cfg config.Config, baseTools []tools.Tool, out provider.Output) (provider.Provider, []tools.Tool, error) {
	_ = ctx
	ts := append([]tools.Tool(nil), baseTools...)
	var hostedWeb provider.OnDemandWebSearch
	if cfg.WebSearch {
		supported, err := providerSupportsWebSearch(cfg)
		if err != nil {
			return nil, nil, err
		}
		if supported {
			ts = append(ts, tools.EnableWebSearch(func() error {
				if hostedWeb == nil {
					return fmt.Errorf("provider does not support on-demand web search")
				}
				return hostedWeb.EnableWebSearch()
			}))
		}
	}
	p, err := backend.New(cfg, ts, out)
	if err != nil {
		return nil, nil, err
	}
	if cfg.WebSearch {
		if hw, ok := p.(provider.OnDemandWebSearch); ok {
			hostedWeb = hw
			hostedWeb.DeferWebSearch()
		}
	}
	return p, ts, nil
}

type sessionBootstrap struct {
	provider        provider.Provider
	registry        *tools.Registry
	exposed         []tools.Tool
	dispatch        []tools.Tool
	chatConfig      config.Config
	webSearchActive bool
	totalTools      int
}

// bootstrapSession unifies tool registration, runtime instructions, provider
// construction, and graceful capability wiring across CLI, Web UI, and workers.
func bootstrapSession(
	ctx context.Context,
	cfg config.Config,
	project *projectconfig.Config,
	cwd string,
	baseTools []tools.Tool,
	out provider.Output,
	imageGenSlot *provider.ImageGenerator,
	hostedWebSlot *provider.OnDemandWebSearch,
) (*sessionBootstrap, error) {
	_ = ctx
	ts := append([]tools.Tool(nil), baseTools...)
	var localHostedWeb provider.OnDemandWebSearch
	webSlot := hostedWebSlot
	if webSlot == nil {
		webSlot = &localHostedWeb
	}

	webSearchActive := false
	if cfg.WebSearch {
		supported, err := providerSupportsWebSearch(cfg)
		if err != nil {
			return nil, err
		}
		if supported {
			webSearchActive = true
			ts = append(ts, tools.EnableWebSearch(func() error {
				if *webSlot == nil {
					return fmt.Errorf("provider does not support on-demand web search")
				}
				return (*webSlot).EnableWebSearch()
			}))
		}
	}

	registry, err := tools.NewRegistry(ts)
	if err != nil {
		return nil, err
	}
	exposed := registry.ToolsWithDirect(directCoreTools...)
	dispatch := append(append([]tools.Tool(nil), ts...), exposed...)

	chatConfig := cfg
	chatConfig.System += runtimeInstructions(project, cwd, webSearchActive)

	p, err := backend.New(chatConfig, exposed, out)
	if err != nil {
		return nil, err
	}
	if imageGenSlot != nil {
		if ig, ok := p.(provider.ImageGenerator); ok {
			*imageGenSlot = ig
		} else {
			*imageGenSlot = nil
		}
	}
	if webSearchActive {
		if hw, ok := p.(provider.OnDemandWebSearch); ok {
			*webSlot = hw
			hw.DeferWebSearch()
		}
	}

	return &sessionBootstrap{
		provider:        p,
		registry:        registry,
		exposed:         exposed,
		dispatch:        dispatch,
		chatConfig:      chatConfig,
		webSearchActive: webSearchActive,
		totalTools:      len(ts),
	}, nil
}
