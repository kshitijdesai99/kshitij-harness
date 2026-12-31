package test

import (
	"context"
	"errors"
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

func TestFormatModelsError(t *testing.T) {
	cases := []struct {
		name   string
		stderr string
		ctxErr error
		runErr error
		want   string
	}{
		{
			name:   "timeout with spinner-only stderr",
			stderr: "\r⠋ Fetching available models...",
			ctxErr: context.DeadlineExceeded,
			runErr: errors.New("signal: killed"),
			want:   "agy models timed out after 15s",
		},
		{
			name:   "timeout with ANSI spinner frames",
			stderr: "\x1b[?25l\r\x1b[2K⠋ Fetching available models...\r\x1b[2K⠙ Fetching available models...\x1b[?25h",
			ctxErr: context.DeadlineExceeded,
			runErr: errors.New("signal: killed"),
			want:   "agy models timed out after 15s",
		},
		{
			name:   "timeout with real stderr detail",
			stderr: "\r⠋ Fetching available models...\r\x1b[31mbackend unavailable\x1b[0m\n",
			ctxErr: context.DeadlineExceeded,
			runErr: errors.New("signal: killed"),
			want:   "agy models timed out after 15s: backend unavailable",
		},
		{
			name:   "non-timeout with spinner-only stderr falls back to runErr",
			stderr: "\r⠋ Fetching available models...",
			ctxErr: nil,
			runErr: errors.New("exit status 1"),
			want:   "agy models failed: exit status 1",
		},
		{
			name:   "non-timeout preserves real stderr auth error",
			stderr: "\x1b[?25l\r⠋ Fetching available models...\r\x1b[2K\x1b[31mError: not logged in, run `agy login`\x1b[0m\x1b[?25h\n",
			ctxErr: nil,
			runErr: errors.New("exit status 1"),
			want:   "agy models failed: Error: not logged in, run `agy login`",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := antigravity.FormatModelsError(tc.stderr, tc.ctxErr, tc.runErr)
			if got == nil || got.Error() != tc.want {
				t.Fatalf("FormatModelsError() = %v, want %q", got, tc.want)
			}
		})
	}
}
