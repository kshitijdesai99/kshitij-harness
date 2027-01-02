package projectconfig

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// SelectedImport identifies one explicitly opted-in ecosystem item from a provider.
type SelectedImport struct {
	Provider  string
	ID        string
	Name      string
	Path      string
	Facet     string
	BundleDir string
}

// LoadOptions configures workspace discovery and explicit user-home opt-in imports.
type LoadOptions struct {
	HomeDir           string
	SkipHomeAncestors bool
	Selected          []SelectedImport
}

// LoadWithOptions discovers project context with explicit home-ancestor and opt-in import controls.
func LoadWithOptions(cwd string, opts LoadOptions) (*Config, error) {
	return loadConfigWithOptions(cwd, opts, nil)
}

func optionsDigest(opts LoadOptions) string {
	payload, _ := json.Marshal(struct {
		SkipHomeAncestors bool             `json:"skip_home_ancestors"`
		Selected          []SelectedImport `json:"selected"`
	}{
		SkipHomeAncestors: opts.SkipHomeAncestors,
		Selected:          opts.Selected,
	})
	return digest(payload)
}

func (l *loader) loadSelectedImports(selected []SelectedImport) {
	l.selectedImport = true
	defer func() { l.selectedImport = false }()
	for _, item := range selected {
		facet := strings.ToLower(strings.TrimSpace(item.Facet))
		switch facet {
		case "skills", "skill":
			l.loadSelectedSkill(item)
		case "rules", "rule":
			l.loadSelectedRule(item)
		case "plugins", "plugin":
			l.loadSelectedPlugin(item)
		case "mcp":
			l.loadSelectedMCP(item)
		case "hooks", "hook":
			l.loadSelectedHook(item)
		}
	}
}

func (l *loader) loadSelectedSkill(item SelectedImport) {
	if item.Path == "" {
		return
	}
	if l.trace != nil {
		l.trace.stat(item.Path)
	}
	skillPath := item.Path
	if info, err := os.Stat(skillPath); err == nil && info.IsDir() {
		skillPath = filepath.Join(skillPath, "SKILL.md")
	}
	parentDir := filepath.Dir(skillPath)
	parent, err := filepath.EvalSymlinks(parentDir)
	if l.trace != nil {
		l.trace.record(sourceKey{parentDir, "skill-target"}, parent)
	}
	if err != nil {
		l.warn(item.Path, "unresolved selected skill path skipped")
		return
	}
	resolved := filepath.Join(parent, filepath.Base(skillPath))
	key := strings.TrimSpace(item.Name)
	if key == "" {
		key = strings.TrimSpace(item.ID)
	}
	if key == "" {
		key = filepath.Base(parent)
	}
	l.command(key, resolved)
}

func (l *loader) loadSelectedRule(item SelectedImport) {
	if item.Path == "" {
		return
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(item.Path))
	if err != nil {
		l.warn(item.Path, "unresolved selected rule path skipped")
		return
	}
	resolved := filepath.Join(parent, filepath.Base(item.Path))
	l.rule(resolved)
}

func (l *loader) loadSelectedPlugin(item SelectedImport) {
	bundleDir := strings.TrimSpace(item.BundleDir)
	if bundleDir == "" && item.Path != "" {
		if filepath.Base(item.Path) == "plugin.json" {
			bundleDir = filepath.Dir(item.Path)
		} else {
			bundleDir = item.Path
		}
	}
	if bundleDir == "" {
		return
	}
	resolved, err := filepath.EvalSymlinks(bundleDir)
	if l.trace != nil {
		l.trace.record(sourceKey{bundleDir, "skill-target"}, resolved)
	}
	if err != nil {
		l.warn(bundleDir, "unresolved selected plugin bundle skipped")
		return
	}
	info, err := l.lstat(resolved)
	if err != nil || !info.IsDir() {
		l.warn(resolved, "selected plugin bundle is not a directory")
		return
	}

	// Load plugin nested skills (<bundleDir>/skills/*/SKILL.md).
	skillsDir := filepath.Join(resolved, "skills")
	if info, err := l.lstat(skillsDir); err == nil && info.IsDir() {
		if entries, err := l.readDir(skillsDir); err == nil {
			for _, entry := range entries {
				name := entry.Name()
				if strings.HasPrefix(name, ".") || sensitive(name) {
					continue
				}
				entryPath := filepath.Join(skillsDir, name)
				if entry.Type()&os.ModeSymlink != 0 {
					target, err := filepath.EvalSymlinks(entryPath)
					if l.trace != nil {
						l.trace.record(sourceKey{entryPath, "skill-target"}, target)
					}
					if err != nil {
						l.warn(entryPath, "unresolved plugin skill symlink skipped")
						continue
					}
					if tInfo, err := l.lstat(target); err == nil && tInfo.IsDir() {
						skillPath := filepath.Join(target, "SKILL.md")
						l.command(name, skillPath)
						if l.config.commandPaths[name] == skillPath {
							l.config.commandRoots[name] = resolved
						}
					}
					continue
				}
				if entry.IsDir() {
					skillPath := filepath.Join(entryPath, "SKILL.md")
					l.command(name, skillPath)
					if l.config.commandPaths[name] == skillPath {
						l.config.commandRoots[name] = resolved
					}
				}
			}
		}
	}

	// Load plugin nested commands (<bundleDir>/commands/*.md).
	commandsDir := filepath.Join(resolved, "commands")
	if info, err := l.lstat(commandsDir); err == nil && info.IsDir() {
		if entries, err := l.readDir(commandsDir); err == nil {
			for _, entry := range entries {
				name := entry.Name()
				if strings.HasPrefix(name, ".") || sensitive(name) || entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
					continue
				}
				if strings.ToLower(filepath.Ext(name)) == ".md" {
					key := strings.TrimSuffix(name, filepath.Ext(name))
					cmdPath := filepath.Join(commandsDir, name)
					l.command(key, cmdPath)
					if l.config.commandPaths[key] == cmdPath {
						l.config.commandRoots[key] = resolved
					}
				}
			}
		}
	}

	// Load plugin nested rules (<bundleDir>/rules/*.{md,txt,rst,adoc}).
	rulesDir := filepath.Join(resolved, "rules")
	if info, err := l.lstat(rulesDir); err == nil && info.IsDir() {
		if entries, err := l.readDir(rulesDir); err == nil {
			for _, entry := range entries {
				name := entry.Name()
				if strings.HasPrefix(name, ".") || sensitive(name) || entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
					continue
				}
				ext := strings.ToLower(filepath.Ext(name))
				if ext == ".md" || ext == ".txt" || ext == ".rst" || ext == ".adoc" {
					l.rule(filepath.Join(rulesDir, name))
				}
			}
		}
	}

	identity := strings.TrimSpace(item.ID)
	if identity == "" {
		identity = strings.TrimSpace(item.Name)
	}
	if identity == "" {
		identity = filepath.Base(resolved)
	}
	namespace := strings.TrimSpace(item.Name)
	if namespace == "" {
		namespace = identity
	}

	setImportedName(&l.config.Imported.Plugins, namespace, true)

	// Load plugin MCP servers (<bundleDir>/.mcp.json and <bundleDir>/mcp.json).
	for _, mcpName := range []string{".mcp.json", "mcp.json"} {
		l.pluginMCPFile(filepath.Join(resolved, mcpName), resolved, resolved, namespace)
	}

	// Load plugin hooks (<bundleDir>/hooks.json and <bundleDir>/hooks/hooks.json).
	l.loadSelectedPluginHooks(resolved, identity, true)
}

func (l *loader) loadSelectedMCP(item SelectedImport) {
	if item.Path == "" {
		return
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(item.Path))
	if err != nil {
		l.warn(item.Path, "unresolved selected MCP path skipped")
		return
	}
	resolved := filepath.Join(parent, filepath.Base(item.Path))
	targetName := strings.TrimSpace(item.ID)
	if targetName == "" {
		targetName = strings.TrimSpace(item.Name)
	}
	if targetName == "" {
		l.settings(resolved, parent)
		return
	}
	data, ok := l.read(resolved)
	if !ok {
		return
	}
	if strings.HasSuffix(strings.ToLower(resolved), ".toml") {
		servers := ParseCodexMCPTOML(data)
		server, ok := servers[targetName]
		if !ok {
			return
		}
		if strings.TrimSpace(server.Command) == "" && strings.TrimSpace(server.URL) == "" {
			l.warn(resolved, "MCP server "+targetName+" has neither command nor URL")
			return
		}
		server.Dir = parent
		l.setServer(targetName, server)
		return
	}
	var values map[string]json.RawMessage
	if err := json.Unmarshal(data, &values); err != nil {
		l.warn(resolved, "invalid JSON: "+err.Error())
		return
	}
	raw, ok := values["mcpServers"]
	if !ok {
		return
	}
	var servers map[string]json.RawMessage
	if err := json.Unmarshal(raw, &servers); err != nil {
		l.warn(resolved, "invalid mcpServers object")
		return
	}
	rawServer, ok := servers[targetName]
	if !ok {
		return
	}
	var server Server
	if err := json.Unmarshal(rawServer, &server); err != nil {
		l.warn(resolved, "invalid MCP server "+targetName)
		return
	}
	if server.Command == "" && server.URL == "" {
		l.warn(resolved, "MCP server "+targetName+" has neither command nor URL")
		return
	}
	var fields map[string]json.RawMessage
	_ = json.Unmarshal(rawServer, &fields)
	var unknown []string
	for key := range fields {
		switch key {
		case "command", "args", "env", "url", "headers", "type":
		default:
			unknown = append(unknown, key)
		}
	}
	sort.Strings(unknown)
	for _, key := range unknown {
		l.warn(resolved, "unsupported MCP server field "+targetName+"."+key)
	}
	server.Dir = parent
	l.setServer(targetName, server)
}

func (l *loader) loadSelectedHook(item SelectedImport) {
	if item.Provider == "openai" || item.ID == "codex-home" {
		hooks, warnings := codexHomeHooksIn(l.home, l.trace)
		l.config.Hooks = append(l.config.Hooks, hooks...)
		l.config.Warnings = append(l.config.Warnings, warnings...)
	}
}

// setImportedName tracks only the winning declaration for an import name.
func setImportedName(names *[]string, name string, imported bool) {
	for i, existing := range *names {
		if existing == name {
			if !imported {
				*names = append((*names)[:i], (*names)[i+1:]...)
			}
			return
		}
	}
	if imported {
		*names = append(*names, name)
	}
}

func (l *loader) setServer(name string, server Server) {
	l.config.Servers[name] = server
	setImportedName(&l.config.Imported.MCP, name, l.selectedImport)
}
