package backend

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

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

	// Skills: ~/.codex/skills/<name>/SKILL.md and ~/.codex/skills/.system/<name>/SKILL.md.
	seenSkills := map[string]bool{}
	for _, dir := range []string{
		filepath.Join(codexRoot, "skills"),
		filepath.Join(codexRoot, "skills", ".system"),
	} {
		for _, item := range scanSkillsDir(dir) {
			if seenSkills[item.ID] {
				continue
			}
			seenSkills[item.ID] = true
			inv.Skills = append(inv.Skills, item)
		}
	}

	// Plugins: ~/.codex/plugins/cache/<marketplace>/<plugin>/<version>/ (or unversioned).
	grants, _ := projectconfig.LoadHookTrust(filepath.Join(home, ".kh", "plugin-trust.json"))
	inv.Plugins = append(inv.Plugins, scanCodexPluginCache(filepath.Join(codexRoot, "plugins", "cache"), grants)...)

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

	// MCP servers: ~/.codex/mcp.json, ~/.codex/.mcp.json, and ~/.codex/config.toml.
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
	for _, item := range scanCodexMCPTOML(filepath.Join(codexRoot, "config.toml")) {
		if seenMCP[item.ID] {
			continue
		}
		seenMCP[item.ID] = true
		inv.MCP = append(inv.MCP, item)
	}

	sortInventory(&inv)
	return inv, nil
}

func scanCodexPluginCache(cacheDir string, grants map[string]bool) []EcosystemItem {
	marketplaces, err := os.ReadDir(cacheDir)
	if err != nil {
		return nil
	}
	seen := map[string]bool{}
	var items []EcosystemItem

	for _, mp := range marketplaces {
		mpName := mp.Name()
		if strings.HasPrefix(mpName, ".") || isSensitiveName(mpName) {
			continue
		}
		mpDir, ok := resolveDirEntry(cacheDir, mp)
		if !ok {
			continue
		}
		plugins, err := os.ReadDir(mpDir)
		if err != nil {
			continue
		}
		for _, plug := range plugins {
			plugName := plug.Name()
			if strings.HasPrefix(plugName, ".") || isSensitiveName(plugName) {
				continue
			}
			plugDir, ok := resolveDirEntry(mpDir, plug)
			if !ok {
				continue
			}

			bundleDir := ""
			versionName := ""
			if isCodexPluginRoot(plugDir) {
				bundleDir = plugDir
			} else {
				verEntries, err := os.ReadDir(plugDir)
				if err != nil {
					continue
				}
				for _, ve := range verEntries {
					vName := ve.Name()
					if strings.HasPrefix(vName, ".") || isSensitiveName(vName) {
						continue
					}
					vDir, ok := resolveDirEntry(plugDir, ve)
					if !ok || !isCodexPluginRoot(vDir) {
						continue
					}
					if bundleDir == "" || compareVersions(vName, versionName) > 0 {
						bundleDir = vDir
						versionName = vName
					}
				}
			}
			if bundleDir == "" {
				continue
			}

			id := plugName + "@" + mpName
			if seen[id] {
				continue
			}
			seen[id] = true

			displayName, description := readCodexPluginManifest(bundleDir, plugName)
			meta := map[string]string{
				"bundle_dir":  bundleDir,
				"marketplace": mpName,
			}
			if versionName != "" {
				meta["version"] = versionName
			}

			item := EcosystemItem{
				ID:          id,
				Name:        displayName,
				Facet:       FacetPlugins,
				Path:        bundleDir,
				Description: description,
				Meta:        meta,
			}
			if hooks, _ := projectconfig.DiscoverPluginBundleHooks(bundleDir, id); len(hooks) > 0 {
				item.TrustID = hooks[0].TrustID
				item.Trusted = grants[item.TrustID]
			}
			items = append(items, item)
		}
	}
	return items
}

func resolveDirEntry(parent string, entry os.DirEntry) (string, bool) {
	entryPath := filepath.Join(parent, entry.Name())
	if entry.Type()&os.ModeSymlink != 0 {
		resolved, err := filepath.EvalSymlinks(entryPath)
		if err != nil {
			return "", false
		}
		info, err := os.Stat(resolved)
		if err != nil || !info.IsDir() {
			return "", false
		}
		return resolved, true
	}
	if !entry.IsDir() {
		return "", false
	}
	return entryPath, true
}

func isCodexPluginRoot(dir string) bool {
	for _, manifest := range []string{
		filepath.Join(dir, ".codex-plugin", "plugin.json"),
		filepath.Join(dir, "plugin.json"),
		filepath.Join(dir, ".claude-plugin", "plugin.json"),
	} {
		if info, err := os.Lstat(manifest); err == nil && info.Mode().IsRegular() {
			return true
		}
	}
	return dirExists(filepath.Join(dir, "skills")) ||
		dirExists(filepath.Join(dir, "rules")) ||
		dirExists(filepath.Join(dir, "commands")) ||
		fileExists(filepath.Join(dir, "hooks.json")) ||
		fileExists(filepath.Join(dir, "hooks", "hooks.json")) ||
		fileExists(filepath.Join(dir, ".mcp.json")) ||
		fileExists(filepath.Join(dir, "mcp.json"))
}

func readCodexPluginManifest(bundleDir, fallbackName string) (string, string) {
	displayName := fallbackName
	description := ""
	for _, manifest := range []string{
		filepath.Join(bundleDir, ".codex-plugin", "plugin.json"),
		filepath.Join(bundleDir, "plugin.json"),
		filepath.Join(bundleDir, ".claude-plugin", "plugin.json"),
	} {
		info, err := os.Lstat(manifest)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		data, err := readBoundedFile(manifest, maxDiscoverRead)
		if err != nil {
			break
		}
		var meta struct {
			Name        string `json:"name"`
			Description string `json:"description"`
			Interface   struct {
				DisplayName      string `json:"displayName"`
				ShortDescription string `json:"shortDescription"`
			} `json:"interface"`
		}
		if json.Unmarshal(data, &meta) == nil {
			if n := strings.TrimSpace(meta.Name); n != "" {
				displayName = n
			} else if dn := strings.TrimSpace(meta.Interface.DisplayName); dn != "" {
				displayName = dn
			}
			if d := strings.TrimSpace(meta.Description); d != "" {
				description = d
			} else if sd := strings.TrimSpace(meta.Interface.ShortDescription); sd != "" {
				description = sd
			}
		}
		break
	}
	return displayName, description
}

func compareVersions(a, b string) int {
	aCore, aPre, aHasPre := strings.Cut(a, "-")
	bCore, bPre, bHasPre := strings.Cut(b, "-")

	aParts := strings.Split(aCore, ".")
	bParts := strings.Split(bCore, ".")
	maxLen := len(aParts)
	if len(bParts) > maxLen {
		maxLen = len(bParts)
	}
	for i := 0; i < maxLen; i++ {
		var ap, bp string
		if i < len(aParts) {
			ap = aParts[i]
		}
		if i < len(bParts) {
			bp = bParts[i]
		}
		if ap == bp {
			continue
		}
		ai, aErr := strconv.Atoi(ap)
		bi, bErr := strconv.Atoi(bp)
		if aErr == nil && bErr == nil {
			if ai < bi {
				return -1
			}
			if ai > bi {
				return 1
			}
			continue
		}
		if ap < bp {
			return -1
		}
		return 1
	}

	// Release version sorts higher than prerelease of the same core version.
	if aHasPre != bHasPre {
		if aHasPre {
			return -1
		}
		return 1
	}
	if aPre < bPre {
		return -1
	}
	if aPre > bPre {
		return 1
	}
	return 0
}

func scanCodexMCPTOML(path string) []EcosystemItem {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil
	}
	data, err := readBoundedFile(path, maxDiscoverRead)
	if err != nil {
		return nil
	}
	servers := projectconfig.ParseCodexMCPTOML(data)
	names := make([]string, 0, len(servers))
	for name := range servers {
		names = append(names, name)
	}
	sort.Strings(names)
	var items []EcosystemItem
	for _, name := range names {
		srv := servers[name]
		if strings.TrimSpace(srv.Command) == "" && strings.TrimSpace(srv.URL) == "" {
			continue
		}
		items = append(items, EcosystemItem{
			ID:    name,
			Name:  name,
			Facet: FacetMCP,
			Path:  path,
		})
	}
	return items
}
