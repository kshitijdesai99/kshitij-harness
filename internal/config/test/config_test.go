package test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"kh/internal/config"
)

func TestCompactMemoryBudgetDefaultsAndExplicitOverrides(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	defaults, err := config.Load()
	if err != nil || defaults.MemoryMaxTokens != 300 || defaults.SummaryMaxTokens != 2500 {
		t.Fatalf("compact defaults: %+v: %v", defaults, err)
	}
	for _, budget := range []int{0, 500, 4000, 12345} {
		if err := config.Set("memory_max_tokens", budget); err != nil {
			t.Fatal(err)
		}
		got, err := config.Load()
		if err != nil || got.MemoryMaxTokens != budget {
			t.Fatalf("explicit budget %d: %+v: %v", budget, got, err)
		}
	}
}

func TestBackgroundLearningExplicitConfig(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if err := os.MkdirAll(config.Dir(), 0700); err != nil {
		t.Fatal(err)
	}
	for json, want := range map[string]string{
		`{}`: "off", `{"memory_model":null}`: "off", `{"memory_model":"off"}`: "off",
		`{"memory_model":""}`: "", `{"memory_model":"custom"}`: "custom",
	} {
		if err := os.WriteFile(filepath.Join(config.Dir(), "config.json"), []byte(json), 0600); err != nil {
			t.Fatal(err)
		}
		cfg, err := config.Load()
		if err != nil || cfg.MemoryModel != want {
			t.Fatalf("%s: model=%q err=%v, want %q", json, cfg.MemoryModel, err, want)
		}
	}
}

func TestCriticalMemoryBudgetRoundTrip(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	defaults, err := config.Load()
	if err != nil || defaults.CriticalMemoryMaxTokens != 0 || defaults.CriticalMemoryChars() != 0 {
		t.Fatalf("automatic critical share: %+v: %v", defaults, err)
	}
	for _, value := range []int{0, -1, -17, 125, 4000, int(^uint(0) >> 1)} {
		if err := config.Set("critical_memory_max_tokens", value); err != nil {
			t.Fatal(err)
		}
		got, err := config.Load()
		wantChars := value * 4
		if value < 0 {
			wantChars = -1
		} else if value > int(^uint(0)>>1)/4 {
			wantChars = int(^uint(0) >> 1)
		}
		if err != nil || got.CriticalMemoryMaxTokens != value || got.CriticalMemoryChars() != wantChars || got.MemoryMaxTokens != 300 {
			t.Fatalf("critical budget %d: %+v: %v", value, got, err)
		}
	}
}

func TestCustomSystemRemainsAnExactOverride(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if err := config.Set("system", "CUSTOM-SYSTEM"); err != nil {
		t.Fatal(err)
	}
	got, err := config.Load()
	if err != nil || got.System != "CUSTOM-SYSTEM" {
		t.Fatalf("custom system changed: %q: %v", got.System, err)
	}
	if strings.Contains(config.Defaults.System, "Memory policy:") || strings.Contains(config.Defaults.System, "Memory lives in a local database") {
		t.Fatal("memory policy belongs in shared runtime guidance, not replaceable defaults")
	}
}

// Set changes one key and keeps the rest of the user's file.
func TestSetKeepsOtherKeys(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	os.MkdirAll(filepath.Join(home, ".kh"), 0o700)
	os.WriteFile(filepath.Join(home, ".kh", "config.json"), []byte(`{"timeout_sec": 99}`), 0o600)

	if err := config.Set("model", "gpt-5.5"); err != nil {
		t.Fatal(err)
	}
	c, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.Model != "gpt-5.5" || c.TimeoutSec != 99 || c.Effort != config.Defaults.Effort {
		t.Errorf("got model %q timeout %d effort %q", c.Model, c.TimeoutSec, c.Effort)
	}
}

func TestSetRefusesBrokenFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	os.MkdirAll(filepath.Join(home, ".kh"), 0o700)
	os.WriteFile(filepath.Join(home, ".kh", "config.json"), []byte(`{broken`), 0o600)
	if err := config.Set("model", "x"); err == nil {
		t.Error("should not overwrite a file it can't read")
	}
	if b, _ := os.ReadFile(filepath.Join(home, ".kh", "config.json")); !strings.Contains(string(b), "broken") {
		t.Error("broken file was overwritten")
	}
}

func boolPtr(v bool) *bool { return &v }

func TestProviderSettingsDefaultsAndRoundTrip(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	if err := os.MkdirAll(filepath.Join(home, ".kh"), 0o700); err != nil {
		t.Fatal(err)
	}
	legacyJSON := `{"provider":"codex","model":"gpt-5.4"}`
	if err := os.WriteFile(filepath.Join(home, ".kh", "config.json"), []byte(legacyJSON), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.MemoryProvider != "" {
		t.Fatalf("legacy MemoryProvider = %q, want empty", cfg.MemoryProvider)
	}
	gotOpenAI := cfg.ProviderSettings("openai", "codex")
	if !gotOpenAI.IsEnabled() {
		t.Fatal("default ProviderSettings.IsEnabled() = false, want true")
	}
	if len(gotOpenAI.Imports.Skills) != 0 ||
		len(gotOpenAI.Imports.Plugins) != 0 ||
		len(gotOpenAI.Imports.Hooks) != 0 ||
		len(gotOpenAI.Imports.Rules) != 0 ||
		len(gotOpenAI.Imports.MCP) != 0 {
		t.Fatalf("default Imports not empty: %+v", gotOpenAI.Imports)
	}

	disabled := config.ProviderConfig{Enabled: boolPtr(false)}
	if disabled.IsEnabled() {
		t.Fatal("disabled ProviderConfig.IsEnabled() = true, want false")
	}

	want := config.Defaults
	want.MemoryProvider = "openrouter"
	want.Providers = map[string]config.ProviderConfig{
		"openai": {
			Enabled:      boolPtr(true),
			DefaultModel: "gpt-5.4",
			BaseURL:      "https://api.openai.com/v1",
			APIKeyEnv:    "OPENAI_API_KEY",
			Imports: config.ProviderImports{
				Skills:  []string{"guide-my-learning"},
				Plugins: []string{"superpowers"},
				Hooks:   []string{"pre-tool"},
				Rules:   []string{"style"},
				MCP:     []string{"github"},
			},
		},
		"codex": {
			Enabled:      boolPtr(false),
			DefaultModel: "codex-mini",
		},
	}
	if err := config.Save(want); err != nil {
		t.Fatal(err)
	}
	reloaded, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.MemoryProvider != want.MemoryProvider {
		t.Fatalf("MemoryProvider = %q, want %q", reloaded.MemoryProvider, want.MemoryProvider)
	}
	if !reflect.DeepEqual(reloaded.Providers, want.Providers) {
		t.Fatalf("Providers round-trip mismatch:\ngot:  %+v\nwant: %+v", reloaded.Providers, want.Providers)
	}

	// Canonical ID takes precedence over aliases, and alias resolves when canonical is absent.
	if got := reloaded.ProviderSettings("openai", "codex"); !got.IsEnabled() || got.DefaultModel != "gpt-5.4" {
		t.Fatalf("ProviderSettings canonical lookup = %+v, want openai entry", got)
	}
	reloaded.Providers = map[string]config.ProviderConfig{
		"codex": {
			Enabled:      boolPtr(false),
			DefaultModel: "codex-legacy",
			Imports:      config.ProviderImports{Skills: []string{"ask"}},
		},
	}
	if got := reloaded.ProviderSettings("openai", "codex"); got.IsEnabled() || got.DefaultModel != "codex-legacy" || !reflect.DeepEqual(got.Imports.Skills, []string{"ask"}) {
		t.Fatalf("ProviderSettings alias lookup = %+v, want codex entry", got)
	}
}

func TestMemoryMaxNotesDefaultsNormalizeAndLegacyCompat(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	defaults, err := config.Load()
	if err != nil || defaults.MemoryMaxNotes != 5 {
		t.Fatalf("default MemoryMaxNotes = %d, err = %v, want 5", defaults.MemoryMaxNotes, err)
	}

	if err := os.MkdirAll(config.Dir(), 0o700); err != nil {
		t.Fatal(err)
	}
	legacyJSON := `{"memory_max_tokens":400,"critical_memory_max_tokens":100,"top_instructions":7,"top_gotchas":4,"top_knowledge":3}`
	if err := os.WriteFile(config.Path(), []byte(legacyJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	legacyLoaded, err := config.Load()
	if err != nil {
		t.Fatalf("legacy load failed: %v", err)
	}
	if legacyLoaded.MemoryMaxNotes != 5 || legacyLoaded.MemoryMaxTokens != 400 || legacyLoaded.CriticalMemoryMaxTokens != 100 || legacyLoaded.TopInstructions != 7 || legacyLoaded.TopGotchas != 4 || legacyLoaded.TopKnowledge != 3 {
		t.Fatalf("legacy fields or default MemoryMaxNotes wrong: %+v", legacyLoaded)
	}

	for _, invalid := range []int{0, -1, -25} {
		if err := config.Set("memory_max_notes", invalid); err != nil {
			t.Fatal(err)
		}
		got, err := config.Load()
		if err != nil || got.MemoryMaxNotes != 5 {
			t.Fatalf("invalid memory_max_notes=%d: got %d, err=%v, want 5", invalid, got.MemoryMaxNotes, err)
		}
		norm := (config.Config{MemoryMaxNotes: invalid}).Normalize()
		if norm.MemoryMaxNotes != 5 {
			t.Fatalf("Normalize(%d) = %d, want 5", invalid, norm.MemoryMaxNotes)
		}
	}

	cfg := config.Defaults
	cfg.MemoryMaxNotes = 12
	if err := config.Save(cfg); err != nil {
		t.Fatal(err)
	}
	got, err := config.Load()
	if err != nil || got.MemoryMaxNotes != 12 {
		t.Fatalf("explicit MemoryMaxNotes=12 round-trip: got %d, err=%v", got.MemoryMaxNotes, err)
	}
}
