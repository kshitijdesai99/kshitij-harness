package backend

import (
	"context"
	"path/filepath"

	"kh/internal/projectconfig"
)

// DiscoverOpenAI scans user-home OpenAI/Codex ecosystem assets under ~/.codex.
// It is strictly read-only and never modifies ~/.codex.
func DiscoverOpenAI(ctx context.Context, homeDir string) (EcosystemInventory, error) {
	if err := ctx.Err(); err != nil {
		return EcosystemInventory{}, err
	}
	home, err := resolveDiscoverHome(homeDir)
	if err != nil || home == "" {
		return EcosystemInventory{}, nil
	}

	codexRoot := filepath.Join(home, ".codex")
	var inv EcosystemInventory

	// Skills: ~/.codex/skills/<name>/SKILL.md (including direct symlinks).
	inv.Skills = append(inv.Skills, scanSkillsDir(filepath.Join(codexRoot, "skills"))...)

	// Rules: ~/.codex/AGENTS.md and ~/.codex/rules/*.md.
	if item, ok := scanRuleFile(filepath.Join(codexRoot, "AGENTS.md")); ok {
		inv.Rules = append(inv.Rules, item)
	}
	inv.Rules = append(inv.Rules, scanRulesDir(filepath.Join(codexRoot, "rules"))...)

	// Hooks: ~/.codex/hooks.json validated via projectconfig.CodexHomeHooksIn.
	hooks, _ := projectconfig.CodexHomeHooksIn(home)
	if len(hooks) > 0 {
		trustID := hooks[0].TrustID
		trusted := false
		if grants, err := projectconfig.LoadHookTrust(filepath.Join(home, ".kh", "plugin-trust.json")); err == nil {
			trusted = grants[trustID]
		}
		inv.Hooks = append(inv.Hooks, EcosystemItem{
			ID:      "codex-home",
			Name:    "codex-home",
			Facet:   FacetHooks,
			Path:    filepath.Join(codexRoot, "hooks.json"),
			TrustID: trustID,
			Trusted: trusted,
		})
	}

	// MCP servers: ~/.codex/mcp.json and ~/.codex/.mcp.json.
	seenMCP := map[string]bool{}
	for _, path := range []string{
		filepath.Join(codexRoot, "mcp.json"),
		filepath.Join(codexRoot, ".mcp.json"),
	} {
		for _, item := range scanMCPFile(path) {
			if seenMCP[item.ID] {
				continue
			}
			seenMCP[item.ID] = true
			inv.MCP = append(inv.MCP, item)
		}
	}

	sortInventory(&inv)
	return inv, nil
}
