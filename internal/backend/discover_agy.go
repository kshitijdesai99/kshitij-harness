package backend

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"kh/internal/projectconfig"
)

// DiscoverAgy scans user-home Antigravity/Gemini ecosystem assets under ~/.gemini.
func DiscoverAgy(ctx context.Context, homeDir string) (EcosystemInventory, error) {
	if err := ctx.Err(); err != nil {
		return EcosystemInventory{}, err
	}
	home, err := resolveDiscoverHome(homeDir)
	if err != nil || home == "" {
		return EcosystemInventory{}, nil
	}

	geminiRoot := filepath.Join(home, ".gemini")
	configRoot := filepath.Join(geminiRoot, "config")
	grants, _ := projectconfig.LoadHookTrust(filepath.Join(home, ".kh", "plugin-trust.json"))
	var inv EcosystemInventory

	// Plugins: ~/.gemini/config/plugins/<name>/
	inv.Plugins = append(inv.Plugins, scanPluginsDir(filepath.Join(configRoot, "plugins"), grants)...)

	// Standalone skills (separate from plugin skills): ~/.gemini/config/skills,
	// ~/.gemini/skills, and ~/.gemini/antigravity/builtin/skills.
	seenSkills := map[string]bool{}
	for _, dir := range []string{
		filepath.Join(configRoot, "skills"),
		filepath.Join(geminiRoot, "skills"),
		filepath.Join(geminiRoot, "antigravity", "builtin", "skills"),
	} {
		for _, item := range scanSkillsDir(dir) {
			if seenSkills[item.ID] {
				continue
			}
			seenSkills[item.ID] = true
			inv.Skills = append(inv.Skills, item)
		}
	}

	// Rules: ~/.gemini/GEMINI.md and ~/.gemini/config/rules/*.md.
	if item, ok := scanRuleFile(filepath.Join(geminiRoot, "GEMINI.md")); ok {
		inv.Rules = append(inv.Rules, item)
	}
	inv.Rules = append(inv.Rules, scanRulesDir(filepath.Join(configRoot, "rules"))...)

	// MCP servers: ~/.gemini/mcp.json, ~/.gemini/.mcp.json, ~/.gemini/config/mcp.json,
	// and ~/.gemini/config/mcp_config.json.
	seenMCP := map[string]bool{}
	for _, path := range []string{
		filepath.Join(geminiRoot, "mcp.json"),
		filepath.Join(geminiRoot, ".mcp.json"),
		filepath.Join(configRoot, "mcp.json"),
		filepath.Join(configRoot, "mcp_config.json"),
	} {
		for _, item := range scanMCPFile(path) {
			if seenMCP[item.ID] {
				continue
			}
			seenMCP[item.ID] = true
			inv.MCP = append(inv.MCP, item)
		}
	}

	// Hooks remain empty for agy in this phase.
	sortInventory(&inv)
	return inv, nil
}

func scanPluginsDir(dir string, grants map[string]bool) []EcosystemItem {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var items []EcosystemItem
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".") || isSensitiveName(name) {
			continue
		}
		entryPath := filepath.Join(dir, name)
		bundleDir := entryPath
		if entry.Type()&os.ModeSymlink != 0 {
			resolved, err := filepath.EvalSymlinks(entryPath)
			if err != nil {
				continue
			}
			info, err := os.Stat(resolved)
			if err != nil || !info.IsDir() {
				continue
			}
			bundleDir = resolved
		} else if !entry.IsDir() {
			continue
		}

		displayName := name
		description := ""
		itemPath := bundleDir
		hasManifest := false

		for _, manifestPath := range []string{
			filepath.Join(bundleDir, "plugin.json"),
			filepath.Join(bundleDir, ".claude-plugin", "plugin.json"),
		} {
			if info, err := os.Lstat(manifestPath); err == nil && info.Mode().IsRegular() {
				hasManifest = true
				itemPath = manifestPath
				if data, err := readBoundedFile(manifestPath, maxDiscoverRead); err == nil {
					var meta struct {
						Name        string `json:"name"`
						Description string `json:"description"`
					}
					if json.Unmarshal(data, &meta) == nil {
						if strings.TrimSpace(meta.Name) != "" {
							displayName = strings.TrimSpace(meta.Name)
						}
						description = strings.TrimSpace(meta.Description)
					}
				}
				break
			}
		}

		if !hasManifest && !dirExists(filepath.Join(bundleDir, "skills")) && !dirExists(filepath.Join(bundleDir, "rules")) && !dirExists(filepath.Join(bundleDir, "commands")) && !fileExists(filepath.Join(bundleDir, "hooks.json")) && !fileExists(filepath.Join(bundleDir, "hooks", "hooks.json")) && !fileExists(filepath.Join(bundleDir, ".mcp.json")) && !fileExists(filepath.Join(bundleDir, "mcp.json")) {
			continue
		}

		item := EcosystemItem{
			ID:          name,
			Name:        displayName,
			Facet:       FacetPlugins,
			Path:        itemPath,
			Description: description,
			Meta: map[string]string{
				"bundle_dir": bundleDir,
			},
		}
		if hooks, _ := projectconfig.DiscoverPluginBundleHooks(bundleDir, name); len(hooks) > 0 {
			item.TrustID = hooks[0].TrustID
			item.Trusted = grants[item.TrustID]
		}
		items = append(items, item)
	}
	return items
}

func dirExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func fileExists(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode().IsRegular()
}
