package projectconfig_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kh/internal/projectconfig"
)

func TestStrictOptInDefaultLoadsZeroHomeItems(t *testing.T) {
	home := t.TempDir()
	repoDir := filepath.Join(home, "work", "my-repo")
	if err := os.MkdirAll(repoDir, 0o755); err != nil {
		t.Fatal(err)
	}

	write(t, repoDir, "AGENTS.md", "REPO_RULE_SENTINEL")
	write(t, home, "AGENTS.md", "HOME_RULE_SENTINEL")
	write(t, home, ".agents/skills/ask/SKILL.md", "---\nname: ask\ndescription: Ask\n---\nASK_BODY")
	write(t, home, ".codex/skills/x/SKILL.md", "---\nname: x\ndescription: X\n---\nX_BODY")

	cfg, err := projectconfig.LoadWithOptions(repoDir, projectconfig.LoadOptions{
		HomeDir:           home,
		SkipHomeAncestors: true,
		Selected:          nil,
	})
	if err != nil {
		t.Fatalf("LoadWithOptions error: %v", err)
	}

	if !strings.Contains(cfg.Prompt, "REPO_RULE_SENTINEL") {
		t.Fatalf("expected repo AGENTS.md in Prompt, got: %q", cfg.Prompt)
	}
	if strings.Contains(cfg.Prompt, "HOME_RULE_SENTINEL") {
		t.Fatalf("expected ~/AGENTS.md NOT to be loaded, got: %q", cfg.Prompt)
	}
	if _, ok := cfg.Commands["ask"]; ok {
		t.Fatal("expected unselected ~/.agents/skills/ask NOT to be loaded")
	}
	if _, ok := cfg.Commands["x"]; ok {
		t.Fatal("expected unselected ~/.codex/skills/x NOT to be loaded")
	}
}

func TestOptInSelectedItemsAndAgyPluginBundle(t *testing.T) {
	home := t.TempDir()
	repoDir := filepath.Join(home, "work", "my-repo")
	if err := os.MkdirAll(repoDir, 0o755); err != nil {
		t.Fatal(err)
	}

	askPath := write(t, home, ".agents/skills/ask/SKILL.md", "---\nname: ask\ndescription: Ask skill\n---\nASK_SKILL_BODY")
	write(t, home, ".agents/skills/unselected/SKILL.md", "---\nname: unselected\ndescription: Unselected\n---\nUNSELECTED_BODY")

	plugDir := filepath.Join(home, ".gemini", "config", "plugins", "my-plug")
	write(t, plugDir, "plugin.json", `{"name":"my-plug"}`)
	write(t, plugDir, "skills/p-skill/SKILL.md", "---\nname: p-skill\ndescription: Plugin skill\n---\nPLUGIN_SKILL_BODY")
	write(t, plugDir, "rules/p-rule.md", "PLUGIN_RULE_SENTINEL")
	write(t, plugDir, "hooks.json", `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"echo should-not-load"}]}]}}`)

	cfg, err := projectconfig.LoadWithOptions(repoDir, projectconfig.LoadOptions{
		HomeDir:           home,
		SkipHomeAncestors: true,
		Selected: []projectconfig.SelectedImport{
			{
				Provider: "local",
				ID:       "ask",
				Name:     "ask",
				Path:     askPath,
				Facet:    "skills",
			},
			{
				Provider:  "agy",
				ID:        "my-plug",
				Name:      "my-plug",
				Path:      filepath.Join(plugDir, "plugin.json"),
				Facet:     "plugins",
				BundleDir: plugDir,
			},
		},
	})
	if err != nil {
		t.Fatalf("LoadWithOptions error: %v", err)
	}

	if _, ok := cfg.Commands["ask"]; !ok {
		t.Fatalf("expected selected skill 'ask' to be loaded, commands=%v", cfg.CommandNames())
	}
	if _, ok := cfg.Commands["p-skill"]; !ok {
		t.Fatalf("expected plugin skill 'p-skill' to be loaded, commands=%v", cfg.CommandNames())
	}
	if _, ok := cfg.Commands["unselected"]; ok {
		t.Fatal("expected unselected sibling skill NOT to be loaded")
	}
	if !strings.Contains(cfg.Prompt, "PLUGIN_RULE_SENTINEL") {
		t.Fatalf("expected plugin rule to be loaded in Prompt, got: %q", cfg.Prompt)
	}
	if len(cfg.Hooks) != 0 {
		t.Fatalf("expected agy plugin hooks.json to be ignored, got hooks=%+v", cfg.Hooks)
	}
}

func TestFoundationCacheInvalidatesOnSelectionChange(t *testing.T) {
	home := t.TempDir()
	repoDir := filepath.Join(home, "repo")
	if err := os.MkdirAll(repoDir, 0o755); err != nil {
		t.Fatal(err)
	}

	write(t, repoDir, "AGENTS.md", "REPO_BASE")
	askPath := write(t, home, ".agents/skills/ask/SKILL.md", "---\nname: ask\ndescription: Ask\n---\nASK")
	otherPath := write(t, home, ".agents/skills/other/SKILL.md", "---\nname: other\ndescription: Other\n---\nOTHER")

	cache := projectconfig.NewFoundationCache()
	ctx := context.Background()

	snap1, err := cache.ResolveWithOptions(ctx, repoDir, projectconfig.LoadOptions{
		HomeDir:           home,
		SkipHomeAncestors: true,
		Selected: []projectconfig.SelectedImport{
			{Provider: "local", ID: "ask", Name: "ask", Path: askPath, Facet: "skills"},
		},
	})
	if err != nil {
		t.Fatalf("ResolveWithOptions #1 error: %v", err)
	}

	snap2, err := cache.ResolveWithOptions(ctx, repoDir, projectconfig.LoadOptions{
		HomeDir:           home,
		SkipHomeAncestors: true,
		Selected: []projectconfig.SelectedImport{
			{Provider: "local", ID: "other", Name: "other", Path: otherPath, Facet: "skills"},
		},
	})
	if err != nil {
		t.Fatalf("ResolveWithOptions #2 error: %v", err)
	}

	if snap1.Ref.ID == snap2.Ref.ID {
		t.Fatalf("expected distinct FoundationRef.ID values on selection change, both were %q", snap1.Ref.ID)
	}
	if _, ok := snap1.Config.Commands["ask"]; !ok {
		t.Fatal("expected snap1 to have 'ask'")
	}
	if _, ok := snap1.Config.Commands["other"]; ok {
		t.Fatal("expected snap1 NOT to have 'other'")
	}
	if _, ok := snap2.Config.Commands["other"]; !ok {
		t.Fatal("expected snap2 to have 'other'")
	}
	if _, ok := snap2.Config.Commands["ask"]; ok {
		t.Fatal("expected snap2 NOT to have 'ask'")
	}

	// Re-resolving snap1's selection should hit cache.
	snap1Again, err := cache.ResolveWithOptions(ctx, repoDir, projectconfig.LoadOptions{
		HomeDir:           home,
		SkipHomeAncestors: true,
		Selected: []projectconfig.SelectedImport{
			{Provider: "local", ID: "ask", Name: "ask", Path: askPath, Facet: "skills"},
		},
	})
	if err != nil {
		t.Fatalf("ResolveWithOptions #3 error: %v", err)
	}
	if !snap1Again.Hit {
		t.Fatalf("expected cache hit on repeated selection, got Hit=false reason=%q", snap1Again.Reason)
	}
	if snap1Again.Ref.ID != snap1.Ref.ID {
		t.Fatalf("expected identical Ref.ID on cache hit: %q != %q", snap1Again.Ref.ID, snap1.Ref.ID)
	}
}
