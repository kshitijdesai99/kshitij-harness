package test

import (
	"slices"
	"testing"

	"kh/internal/config"
	"kh/internal/provider/antigravity"
)

func TestParseModelsOutput(t *testing.T) {
	raw := "\r⠋ Fetching available models...\rgemini-4-neon-high\tGemini Neon (High)\n" +
		"gemini-4-neon-xhigh\tGemini Neon (XHigh)\n" +
		"gemini-helium-low  Gemini Helium (Low)\n" +
		"claude-opus-5-5-medium\tClaude Opus 5.5 (Medium)\n" +
		"gemini-pro-orchestrator\tOrchestrator (Carbon)\n" +
		"gemini-4-neon-high\tGemini Neon (High)\n"

	models := antigravity.ParseModelsOutput(raw)
	if len(models) != 5 {
		t.Fatalf("expected 5 unique models, got %d: %+v", len(models), models)
	}
	if models[0].ID != "gemini-4-neon-high" || models[0].DisplayName != "Gemini Neon (High)" || models[0].DefaultEffort != "high" {
		t.Fatalf("unexpected first model: %+v", models[0])
	}
	if !slices.Equal(models[0].SupportedEfforts, []string{"high", "xhigh"}) {
		t.Fatalf("expected sibling efforts [high xhigh], got %v", models[0].SupportedEfforts)
	}
	if models[2].ID != "gemini-helium-low" || models[2].DefaultEffort != "low" {
		t.Fatalf("unexpected third model: %+v", models[2])
	}
	if len(models[4].SupportedEfforts) != 0 {
		t.Fatalf("expected no effort variants for orchestrator, got %v", models[4].SupportedEfforts)
	}
}

func TestBuildArgsOmitsConflictingEffortForSuffixedModels(t *testing.T) {
	args := antigravity.BuildArgs("gemini-helium-low", "medium", true, "", "hello")
	if slices.Contains(args, "--effort") {
		t.Fatalf("expected --effort to be omitted for suffixed model, got %v", args)
	}
	if !slices.Contains(args, "gemini-helium-low") {
		t.Fatalf("expected model arg, got %v", args)
	}

	unsuffixed := antigravity.BuildArgs("gemini-pro-orchestrator", "high", false, "conv-1", "hello")
	idx := slices.Index(unsuffixed, "--effort")
	if idx < 0 || idx+1 >= len(unsuffixed) || unsuffixed[idx+1] != "high" {
		t.Fatalf("expected --effort high for unsuffixed model, got %v", unsuffixed)
	}
}

func TestClientUseSyncsEmbeddedEffort(t *testing.T) {
	c := antigravity.New(config.Config{Model: "gemini-helium-low", Effort: "medium"}, nil)
	m, e := c.Use("", "")
	if m != "gemini-helium-low" || e != "low" {
		t.Fatalf("expected initial effort synced to low, got (%q, %q)", m, e)
	}
	m, e = c.Use("gemini-4-neon-xhigh", "")
	if m != "gemini-4-neon-xhigh" || e != "xhigh" {
		t.Fatalf("expected switched effort synced to xhigh, got (%q, %q)", m, e)
	}
}

func TestCleanTitle(t *testing.T) {
	if got := antigravity.CleanTitle(`"Fix Antigravity Model Switching."` + "\nExtra line"); got != "Fix Antigravity Model Switching" {
		t.Fatalf("unexpected cleaned title: %q", got)
	}
	if got := antigravity.CleanTitle("Title: **Add Session Sidebar!**"); got != "Add Session Sidebar" {
		t.Fatalf("unexpected cleaned title: %q", got)
	}
}
