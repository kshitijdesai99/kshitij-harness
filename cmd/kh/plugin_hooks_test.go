package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kh/internal/config"
	"kh/internal/pluginhooks"
	"kh/internal/projectconfig"
)

func TestPluginLifecycleDeduplicatesUserPromptGuidanceAndReinjectsOnChange(t *testing.T) {
	dir := t.TempDir()
	modeFile := filepath.Join(dir, "mode.txt")
	if err := os.WriteFile(modeFile, []byte("ask"), 0o600); err != nil {
		t.Fatal(err)
	}

	hookCmd := `mode=$(cat "` + modeFile + `"); printf '{"systemMessage":"Mode: %s"}' "$mode"`
	h := &pluginLifecycle{
		input: pluginhooks.Input{Cwd: dir, SessionID: "sess-1"},
		trusted: []projectconfig.Hook{
			{
				Plugin:     "kshitij-workflow",
				PluginRoot: "/plugins/kshitij-workflow",
				Event:      pluginhooks.UserPromptSubmit,
				Command:    "/bin/sh",
				Args:       []string{"-c", hookCmd},
				UserOptIn:  true,
			},
		},
	}

	runTurn := func(prompt string) (string, []string) {
		h.pending = ""
		var actions []string
		if err := h.user(context.Background(), prompt, func(label string) { actions = append(actions, label) }); err != nil {
			t.Fatalf("user(%q): %v", prompt, err)
		}
		return h.pending, actions
	}

	// Turn 1: injects ask guidance and plugin_root.
	got1, act1 := runTurn("first")
	if !strings.Contains(got1, "Mode: ask") || !strings.Contains(got1, `"plugin_root":"/plugins/kshitij-workflow"`) {
		t.Fatalf("turn 1 missing guidance/plugin_root: %q", got1)
	}
	if len(act1) != 1 || act1[0] != "Hook · kshitij-workflow (UserPromptSubmit)" {
		t.Fatalf("turn 1 actions = %v", act1)
	}

	// Turn 2: identical guidance is deduplicated, but hook still runs and emits action.
	got2, act2 := runTurn("second")
	if got2 != "" {
		t.Fatalf("turn 2 expected empty pending guidance on duplicate, got %q", got2)
	}
	if len(act2) != 1 || act2[0] != "Hook · kshitij-workflow (UserPromptSubmit)" {
		t.Fatalf("turn 2 actions = %v", act2)
	}

	// Turn 3: switching to execute changes text, so guidance is injected.
	if err := os.WriteFile(modeFile, []byte("execute"), 0o600); err != nil {
		t.Fatal(err)
	}
	got3, _ := runTurn("third")
	if !strings.Contains(got3, "Mode: execute") {
		t.Fatalf("turn 3 expected execute guidance, got %q", got3)
	}

	// Turn 4: switching back to ask re-injects ask guidance.
	if err := os.WriteFile(modeFile, []byte("ask"), 0o600); err != nil {
		t.Fatal(err)
	}
	got4, _ := runTurn("fourth")
	if !strings.Contains(got4, "Mode: ask") {
		t.Fatalf("turn 4 expected ask guidance when switching back, got %q", got4)
	}

	// Resetting guidance (e.g. on provider switch) forces re-injection even if unchanged.
	h.resetGuidance()
	got5, _ := runTurn("fifth")
	if !strings.Contains(got5, "Mode: ask") {
		t.Fatalf("turn 5 expected guidance after resetGuidance, got %q", got5)
	}
}

func TestPluginLifecycleAttachesSkillsToEnvelopes(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, ".claude"))

	repo := filepath.Join(home, "repo")
	writeFile := func(path, body string) string {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}

	// Opted-in user-home plugin with a skill and multi-message SessionStart hook.
	homePlug := filepath.Join(home, ".gemini", "config", "plugins", "kshitij-workflow")
	homeSkill := writeFile(filepath.Join(homePlug, "skills", "session-ws", "SKILL.md"), "---\nname: session-ws\n---\nWS")
	writeFile(filepath.Join(homePlug, "commands", "helper.md"), "CMD")
	writeFile(filepath.Join(homePlug, "hooks.json"), `{
  "hooks": {
    "SessionStart": [{"hooks": [{"type": "command", "command": "printf '%s' '{\"systemMessage\":\"home-msg-1\",\"additionalContext\":\"home-msg-2\"}'"}]}],
    "UserPromptSubmit": [{"hooks": [{"type": "command", "command": "printf '%s' '{\"systemMessage\":\"home-prompt\"}'"}]}],
    "Stop": [{"hooks": [{"type": "command", "command": "printf '%s' '{\"systemMessage\":\"home-stop\"}'"}]}],
    "PreToolUse": [{"hooks": [{"type": "command", "command": "printf '%s' '{\"additionalContext\":\"home-pretool\"}'"}]}]
  }
}`)

	// Local project plugin with a skill.
	localPlug := filepath.Join(repo, ".agents", "plugins", "atlas")
	localSkill := writeFile(filepath.Join(localPlug, "skills", "archive", "SKILL.md"), "---\nname: archive\n---\nARCHIVE")
	writeFile(filepath.Join(localPlug, ".claude-plugin", "plugin.json"), `{"name":"atlas"}`)
	writeFile(filepath.Join(localPlug, "hooks", "hooks.json"), `{
  "hooks": {
    "SessionStart": [{"hooks": [{"type": "command", "command": "printf '%s' '{\"systemMessage\":\"local-msg-1\",\"additionalContext\":\"local-msg-2\"}'"}]}],
    "UserPromptSubmit": [{"hooks": [{"type": "command", "command": "printf '%s' '{\"additionalContext\":\"local-prompt\"}'"}]}],
    "PreToolUse": [{"hooks": [{"type": "command", "command": "printf '%s' '{\"additionalContext\":\"local-pretool\"}'"}]}]
  }
}`)

	// Skill-less local plugin.
	barePlug := filepath.Join(repo, ".agents", "plugins", "bare")
	writeFile(filepath.Join(barePlug, ".claude-plugin", "plugin.json"), `{"name":"bare"}`)
	writeFile(filepath.Join(barePlug, "hooks", "hooks.json"), `{
  "hooks": {
    "SessionStart": [{"hooks": [{"type": "command", "command": "printf '%s' '{\"additionalContext\":\"bare-msg\"}'"}]}]
  }
}`)

	// Local plugin with 35 skills to verify maxHookEnvelopeSkills cap (32).
	manyPlug := filepath.Join(repo, ".agents", "plugins", "many")
	writeFile(filepath.Join(manyPlug, ".claude-plugin", "plugin.json"), `{"name":"many"}`)
	for i := 1; i <= 35; i++ {
		name := fmt.Sprintf("skill-%02d", i)
		writeFile(filepath.Join(manyPlug, "skills", name, "SKILL.md"), "---\nname: "+name+"\n---\nBODY")
	}
	writeFile(filepath.Join(manyPlug, "hooks", "hooks.json"), `{
  "hooks": {
    "Stop": [{"hooks": [{"type": "command", "command": "printf '%s' '{\"additionalContext\":\"many-stop\"}'"}]}]
  }
}`)

	writeFile(filepath.Join(repo, ".agents", "settings.json"), `{"enabledPlugins":{"atlas":true,"bare":true,"many":true}}`)

	// Personal codex-home hook (must omit skills).
	writeFile(filepath.Join(home, ".codex", "hooks", "personal.py"), "print('{\"additionalContext\":\"codex-msg\"}')\n")
	writeFile(filepath.Join(home, ".codex", "hooks.json"), `{"hooks":{"SessionStart":[{"hooks":[{"type":"command","command":"/usr/bin/python3 -I \"$HOME/.codex/hooks/personal.py\""}]}]}}`)

	project, err := projectconfig.LoadWithOptions(repo, projectconfig.LoadOptions{
		HomeDir:           home,
		SkipHomeAncestors: true,
		Selected: []projectconfig.SelectedImport{
			{Provider: "agy", ID: "kshitij-workflow", Name: "kshitij-workflow", BundleDir: homePlug, Facet: "plugins"},
		},
	})
	if err != nil {
		t.Fatalf("LoadWithOptions: %v", err)
	}

	trustPath, err := projectconfig.HookTrustPath()
	if err != nil {
		t.Fatal(err)
	}
	for _, hook := range project.Hooks {
		if err := projectconfig.SetHookTrust(trustPath, hook.TrustID, true); err != nil {
			t.Fatal(err)
		}
	}
	codexHooks, diags := projectconfig.CodexHomeHooks()
	if len(diags) != 0 || len(codexHooks) == 0 {
		t.Fatalf("CodexHomeHooks: hooks=%d diags=%v", len(codexHooks), diags)
	}
	if err := projectconfig.SetHookTrust(trustPath, codexHooks[0].TrustID, true); err != nil {
		t.Fatal(err)
	}

	cfg := config.Defaults
	cfg.Providers = map[string]config.ProviderConfig{
		"openai": {Imports: config.ProviderImports{Hooks: []string{"codex-home"}}},
	}

	lifecycle, err := newPluginLifecycle(cfg, project, repo, "sess-skills", true, nil)
	if err != nil {
		t.Fatalf("newPluginLifecycle: %v", err)
	}

	resolvedHomeSkill, err := filepath.EvalSymlinks(homeSkill)
	if err != nil {
		t.Fatal(err)
	}
	resolvedLocalSkill, err := filepath.EvalSymlinks(localSkill)
	if err != nil {
		t.Fatal(err)
	}

	extractArrays := func(output string) [][]pluginhooks.Context {
		var arrays [][]pluginhooks.Context
		for _, block := range strings.Split(output, "\n\n") {
			idx := strings.Index(block, "\n[")
			if idx < 0 {
				continue
			}
			var entries []pluginhooks.Context
			if err := json.Unmarshal([]byte(block[idx+1:]), &entries); err != nil {
				t.Fatalf("unmarshal envelope %q: %v", block, err)
			}
			arrays = append(arrays, entries)
		}
		return arrays
	}

	// 1. SessionStart: codex-home (no skills), home-plug (skills attached once across 2 entries),
	// local-plug (skills attached once across 2 entries), bare-plug (no skills).
	startOut := lifecycle.run(context.Background(), pluginhooks.SessionStart, "", "", nil, false)
	startArrays := extractArrays(startOut)
	if len(startArrays) != 3 {
		t.Fatalf("expected 3 envelopes (codex, personal, reference), got %d:\n%s", len(startArrays), startOut)
	}
	// Codex envelope omits skills.
	if len(startArrays[0]) != 1 || startArrays[0][0].Skills != nil {
		t.Fatalf("codex envelope should omit skills: %+v", startArrays[0])
	}
	// Personal opted-in envelope: 2 entries from same PluginRoot; only first carries skills.
	if len(startArrays[1]) != 2 {
		t.Fatalf("expected 2 home entries, got %+v", startArrays[1])
	}
	if len(startArrays[1][0].Skills) != 1 || startArrays[1][0].Skills["session-ws"] != resolvedHomeSkill {
		t.Fatalf("home entry 0 skills = %#v, want session-ws=%q", startArrays[1][0].Skills, resolvedHomeSkill)
	}
	if startArrays[1][1].Skills != nil {
		t.Fatalf("home entry 1 should omit duplicate skills, got %#v", startArrays[1][1].Skills)
	}
	// Reference envelope: atlas (2 entries, skills once) + bare (1 entry, nil skills).
	atlasWithSkills := 0
	for _, entry := range startArrays[2] {
		switch entry.Plugin {
		case "atlas":
			if entry.Skills != nil {
				atlasWithSkills++
				if len(entry.Skills) != 1 || entry.Skills["atlas:archive"] != resolvedLocalSkill {
					t.Fatalf("atlas skills = %#v, want atlas:archive=%q", entry.Skills, resolvedLocalSkill)
				}
			}
		case "bare":
			if entry.Skills != nil {
				t.Fatalf("bare plugin should omit skills, got %#v", entry.Skills)
			}
		}
	}
	if atlasWithSkills != 1 {
		t.Fatalf("expected atlas skills attached exactly once, got %d in %+v", atlasWithSkills, startArrays[2])
	}

	// 2. UserPromptSubmit: both opted-in and local plugins include skills.
	promptOut := lifecycle.run(context.Background(), pluginhooks.UserPromptSubmit, "hello", "", nil, false)
	promptArrays := extractArrays(promptOut)
	if len(promptArrays) != 2 {
		t.Fatalf("expected 2 prompt envelopes, got %d:\n%s", len(promptArrays), promptOut)
	}
	if promptArrays[0][0].Skills["session-ws"] != resolvedHomeSkill {
		t.Fatalf("prompt home skills = %#v, want %q", promptArrays[0][0].Skills, resolvedHomeSkill)
	}
	if promptArrays[1][0].Skills["atlas:archive"] != resolvedLocalSkill {
		t.Fatalf("prompt local skills = %#v, want %q", promptArrays[1][0].Skills, resolvedLocalSkill)
	}

	// 3. Stop: includes skills and caps many-skill plugin at 32 sorted keys.
	stopOut := lifecycle.run(context.Background(), pluginhooks.Stop, "", "", nil, false)
	stopArrays := extractArrays(stopOut)
	if len(stopArrays) != 2 {
		t.Fatalf("expected 2 stop envelopes, got %d:\n%s", len(stopArrays), stopOut)
	}
	if stopArrays[0][0].Skills["session-ws"] != resolvedHomeSkill {
		t.Fatalf("stop home skills = %#v", stopArrays[0][0].Skills)
	}
	manySkills := stopArrays[1][0].Skills
	if len(manySkills) != maxHookEnvelopeSkills {
		t.Fatalf("expected capped %d skills, got %d", maxHookEnvelopeSkills, len(manySkills))
	}
	if _, ok := manySkills["many:skill-01"]; !ok {
		t.Fatalf("expected first sorted skill many:skill-01 in capped map")
	}
	if _, ok := manySkills["many:skill-33"]; ok {
		t.Fatalf("expected skill beyond cap (many:skill-33) excluded")
	}

	// 4. PreToolUse: omits skills for both opted-in and local plugins.
	preOut := lifecycle.run(context.Background(), pluginhooks.PreToolUse, "", "Edit", json.RawMessage(`{}`), false)
	if strings.Contains(preOut, `"skills"`) {
		t.Fatalf("PreToolUse must omit skills, got:\n%s", preOut)
	}
}
