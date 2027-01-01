package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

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
