package projectconfig

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
)

// Only admit direct interpreter + local script commands. Never evaluate shell
// syntax or load executable declarations from a project's .codex directory.
var codexScriptCommand = regexp.MustCompile(`^(/usr/bin/python3 -I|/bin/sh|/bin/bash) "\$HOME/\.codex/hooks/([A-Za-z0-9_-][A-Za-z0-9_.-]*)"$`)

// CodexHomeHooks is separate from project discovery. Only user-facing sessions
// and the explicit trust CLI need these personal declarations.
func CodexHomeHooks() ([]Hook, []string) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, nil
	}
	return CodexHomeHooksIn(home)
}

// CodexHomeHooksIn discovers personal Codex home hooks under an explicit home
// directory without mutating process environment variables.
func CodexHomeHooksIn(home string) ([]Hook, []string) {
	return codexHomeHooksIn(home, nil)
}

func codexHomeHooksIn(home string, trace *sourceTrace) ([]Hook, []string) {
	if home == "" {
		return nil, nil
	}
	home, err := filepath.EvalSymlinks(home)
	if err != nil {
		return nil, nil
	}
	root := filepath.Join(home, ".codex")
	path := filepath.Join(root, "hooks.json")
	l := loader{config: &Config{}, trace: trace}
	if _, err := l.lstat(path); os.IsNotExist(err) {
		return nil, nil
	}
	if err := l.safePath(path, root); err != nil {
		return nil, []string{err.Error()}
	}
	data, ok := l.read(path)
	if !ok {
		return nil, l.config.Warnings
	}
	hooks := l.parsePluginHooks(root, "codex-home", path, data)
	if len(hooks) > maxPluginHooks {
		return nil, []string{"too many Codex home hooks"}
	}
	var accepted []Hook
	for _, h := range hooks {
		switch h.Event {
		case "SessionStart", "UserPromptSubmit", "Stop":
		default:
			l.warn(path, "unsupported Codex home event "+h.Event)
			continue
		}
		var match []string
		if h.Command == "/bin/sh" && len(h.Args) == 2 && h.Args[0] == "-c" && len(h.Env) == 0 && !h.RequiresNode {
			match = codexScriptCommand.FindStringSubmatch(h.Args[1])
		}
		if match == nil {
			l.warn(path, "unsupported Codex hook command for "+h.Event)
			continue
		}
		script := filepath.Join(root, "hooks", match[2])
		if err := l.safePath(script, root); err != nil {
			l.warn(path, err.Error())
			continue
		}
		body, ok := l.read(script)
		if !ok {
			continue
		}
		h.Command, h.Args = match[1], nil
		if h.Command == "/usr/bin/python3 -I" {
			h.Command, h.Args = "/usr/bin/python3", []string{"-I"}
		}
		h.ScriptPath, h.ScriptDigest = script, digest(body)
		accepted = append(accepted, h)
	}
	encoded, _ := json.Marshal(accepted)
	id := digest(encoded)
	for i := range accepted {
		accepted[i].TrustID = id
	}
	return accepted, l.config.Warnings
}

// OpenHookScript verifies the same file descriptor the interpreter will read.
// A replacement after startup must never inherit the previous script's grant.
func (h Hook) OpenHookScript() (*os.File, error) {
	if err := safeAssetPath(h.ScriptPath, h.PluginRoot); err != nil {
		return nil, err
	}
	f, err := openRegularSource(h.ScriptPath)
	if err != nil {
		return nil, err
	}
	body, err := io.ReadAll(io.LimitReader(f, maxFile+1))
	if err != nil || digest(body) != h.ScriptDigest {
		f.Close()
		return nil, fmt.Errorf("hook script changed")
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}
