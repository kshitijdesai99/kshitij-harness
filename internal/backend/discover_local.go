package backend

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"kh/internal/projectconfig"
)

const maxDiscoverRead = 64 * 1024

// DiscoverLocal scans shared user-home agent assets under ~/.agents, ~/.claude,
// ~/AGENTS.md, ~/CLAUDE.md, and ~/.mcp.json. It is strictly read-only.
func DiscoverLocal(ctx context.Context, homeDir string) (EcosystemInventory, error) {
	if err := ctx.Err(); err != nil {
		return EcosystemInventory{}, err
	}
	home, err := resolveDiscoverHome(homeDir)
	if err != nil || home == "" {
		return EcosystemInventory{}, nil
	}

	var inv EcosystemInventory

	// Skills from ~/.agents/skills, ~/.claude/skills, and ~/.claude/commands.
	seenSkills := map[string]bool{}
	for _, dir := range []string{
		filepath.Join(home, ".agents", "skills"),
		filepath.Join(home, ".claude", "skills"),
	} {
		for _, item := range scanSkillsDir(dir) {
			if seenSkills[item.ID] {
				continue
			}
			seenSkills[item.ID] = true
			inv.Skills = append(inv.Skills, item)
		}
	}
	for _, item := range scanCommandsDir(filepath.Join(home, ".claude", "commands")) {
		if seenSkills[item.ID] {
			continue
		}
		seenSkills[item.ID] = true
		inv.Skills = append(inv.Skills, item)
	}

	// Plugins from ~/.claude/plugins and ~/.agents/plugins.
	grants, _ := projectconfig.LoadHookTrust(filepath.Join(home, ".kh", "plugin-trust.json"))
	seenPlugins := map[string]bool{}
	for _, dir := range []string{
		filepath.Join(home, ".claude", "plugins"),
		filepath.Join(home, ".agents", "plugins"),
	} {
		for _, item := range scanPluginsDir(dir, grants) {
			if seenPlugins[item.ID] {
				continue
			}
			seenPlugins[item.ID] = true
			inv.Plugins = append(inv.Plugins, item)
		}
	}

	// Rules from ~/AGENTS.md, ~/CLAUDE.md, ~/.claude/rules, ~/.agents/rules, and root claude/agents docs.
	seenRules := map[string]bool{}
	addRule := func(item EcosystemItem) {
		if rel, err := filepath.Rel(home, item.Path); err == nil && rel != "" && !strings.HasPrefix(rel, "..") {
			item.ID = filepath.ToSlash(rel)
		}
		key := item.Path
		if seenRules[key] {
			return
		}
		seenRules[key] = true
		inv.Rules = append(inv.Rules, item)
	}
	for _, path := range []string{
		filepath.Join(home, "AGENTS.md"),
		filepath.Join(home, "CLAUDE.md"),
		filepath.Join(home, ".claude", "CLAUDE.md"),
		filepath.Join(home, ".claude", "AGENTS.md"),
		filepath.Join(home, ".agents", "AGENTS.md"),
	} {
		if item, ok := scanRuleFile(path); ok {
			addRule(item)
		}
	}
	for _, dir := range []string{
		filepath.Join(home, ".claude", "rules"),
		filepath.Join(home, ".agents", "rules"),
	} {
		for _, item := range scanRulesDir(dir) {
			addRule(item)
		}
	}

	// MCP servers from ~/.mcp.json and shared ~/.claude / ~/.agents configs.
	seenMCP := map[string]bool{}
	for _, path := range []string{
		filepath.Join(home, ".mcp.json"),
		filepath.Join(home, ".claude", ".mcp.json"),
		filepath.Join(home, ".claude", "mcp.json"),
		filepath.Join(home, ".claude", "settings.json"),
		filepath.Join(home, ".agents", ".mcp.json"),
		filepath.Join(home, ".agents", "mcp.json"),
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

func resolveDiscoverHome(homeDir string) (string, error) {
	home := strings.TrimSpace(homeDir)
	if home == "" {
		var err error
		home, err = os.UserHomeDir()
		if err != nil {
			return "", err
		}
	}
	if resolved, err := filepath.EvalSymlinks(home); err == nil {
		return resolved, nil
	}
	return home, nil
}

func isSensitiveName(name string) bool {
	lower := strings.ToLower(name)
	for _, word := range []string{"secret", "credential", "token", "password", "private_key"} {
		if strings.Contains(lower, word) {
			return true
		}
	}
	return lower == ".env" || strings.HasPrefix(lower, ".env.") || lower == "auth.json" ||
		lower == "id_rsa" || lower == "id_ed25519" ||
		strings.HasSuffix(lower, ".pem") || strings.HasSuffix(lower, ".key") || strings.HasSuffix(lower, ".p12")
}

func scanSkillsDir(dir string) []EcosystemItem {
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
		targetDir := entryPath
		if entry.Type()&os.ModeSymlink != 0 {
			resolved, err := filepath.EvalSymlinks(entryPath)
			if err != nil {
				continue
			}
			info, err := os.Stat(resolved)
			if err != nil || !info.IsDir() {
				continue
			}
			targetDir = resolved
		} else if !entry.IsDir() {
			continue
		}
		skillMD := filepath.Join(targetDir, "SKILL.md")
		info, err := os.Lstat(skillMD)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		items = append(items, EcosystemItem{
			ID:          name,
			Name:        name,
			Facet:       FacetSkills,
			Path:        skillMD,
			Description: readSkillDescription(skillMD),
		})
	}
	return items
}

func scanCommandsDir(dir string) []EcosystemItem {
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return nil
	}
	var items []EcosystemItem
	_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if path == dir {
			return nil
		}
		name := d.Name()
		if strings.HasPrefix(name, ".") || isSensitiveName(name) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if strings.ToLower(filepath.Ext(name)) != ".md" {
			return nil
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil || rel == "" || strings.HasPrefix(rel, "..") {
			return nil
		}
		cmdID := strings.ReplaceAll(strings.TrimSuffix(filepath.ToSlash(rel), filepath.Ext(rel)), "/", ":")
		if cmdID == "" {
			return nil
		}
		items = append(items, EcosystemItem{
			ID:          cmdID,
			Name:        cmdID,
			Facet:       FacetSkills,
			Path:        path,
			Description: readSkillDescription(path),
		})
		return nil
	})
	return items
}

func scanRuleFile(path string) (EcosystemItem, bool) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return EcosystemItem{}, false
	}
	base := filepath.Base(path)
	return EcosystemItem{
		ID:    base,
		Name:  base,
		Facet: FacetRules,
		Path:  path,
	}, true
}

func scanRulesDir(dir string) []EcosystemItem {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var items []EcosystemItem
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".") || isSensitiveName(name) || entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
			continue
		}
		ext := strings.ToLower(filepath.Ext(name))
		if ext != ".md" && ext != ".txt" && ext != ".rst" && ext != ".adoc" {
			continue
		}
		if item, ok := scanRuleFile(filepath.Join(dir, name)); ok {
			items = append(items, item)
		}
	}
	return items
}

func scanMCPFile(path string) []EcosystemItem {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil
	}
	data, err := readBoundedFile(path, maxDiscoverRead)
	if err != nil {
		return nil
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil
	}
	serversRaw, ok := raw["mcpServers"]
	if !ok {
		return nil
	}
	var servers map[string]struct {
		Command string `json:"command"`
		URL     string `json:"url"`
	}
	if err := json.Unmarshal(serversRaw, &servers); err != nil {
		return nil
	}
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

func readBoundedFile(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, limit))
}

func readSkillDescription(path string) string {
	data, err := readBoundedFile(path, 8*1024)
	if err != nil {
		return ""
	}
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	lines := strings.Split(text, "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return ""
	}
	for i := 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "---" {
			break
		}
		if strings.HasPrefix(lines[i], "description:") {
			val := strings.TrimSpace(strings.TrimPrefix(lines[i], "description:"))
			val = strings.Trim(val, "\"'")
			return val
		}
	}
	return ""
}

func sortInventory(inv *EcosystemInventory) {
	sortItems := func(items []EcosystemItem) {
		sort.Slice(items, func(i, j int) bool {
			if items[i].ID == items[j].ID {
				return items[i].Path < items[j].Path
			}
			return items[i].ID < items[j].ID
		})
	}
	sortItems(inv.Skills)
	sortItems(inv.Plugins)
	sortItems(inv.Hooks)
	sortItems(inv.Rules)
	sortItems(inv.MCP)
}
