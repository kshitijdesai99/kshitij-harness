// Package config loads ~/.kh/config.json on top of built-in defaults.
package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// AgentsConfig controls ecosystem admission. Only the root refreshes the shared
// limit on user turns or resume; descendants never override it locally.
type AgentsConfig struct {
	MaxLive        int `json:"max_live"`
	IdleTimeoutSec int `json:"idle_timeout_sec"`
}

// ProviderImports lists explicit opt-in imports enabled for a provider.
type ProviderImports struct {
	Skills  []string `json:"skills,omitempty"`
	Plugins []string `json:"plugins,omitempty"`
	Hooks   []string `json:"hooks,omitempty"`
	Rules   []string `json:"rules,omitempty"`
	MCP     []string `json:"mcp,omitempty"`
}

// ProviderConfig holds per-provider overrides and opt-in import allowlists.
type ProviderConfig struct {
	Enabled      *bool           `json:"enabled,omitempty"`
	DefaultModel string          `json:"default_model,omitempty"`
	BaseURL      string          `json:"base_url,omitempty"`
	APIKeyEnv    string          `json:"api_key_env,omitempty"`
	Imports      ProviderImports `json:"imports,omitempty"`
}

// IsEnabled reports whether the provider is active, defaulting to true when unset.
func (p ProviderConfig) IsEnabled() bool {
	if p.Enabled == nil {
		return true
	}
	return *p.Enabled
}

type Config struct {
	Agents              AgentsConfig `json:"agents"`
	Provider            string       `json:"provider"` // backend adapter; model ids are independent
	Model               string       `json:"model"`
	Effort              string       `json:"effort"`     // reasoning: low, medium, high
	WebSearch           bool         `json:"web_search"` // Codex's built-in search, run on OpenAI's side
	System              string       `json:"system"`
	ModelIdleTimeoutSec int          `json:"model_idle_timeout_sec"` // model connection silence; <=0 uses 120s
	TimeoutSec          int          `json:"timeout_sec"`            // per bash command
	OutputCap           int          `json:"output_cap"`             // bytes of command output sent to the model
	Safe                []string     `json:"safe"`                   // commands (or "cmd sub") that run without asking
	Auto                bool         `json:"auto"`                   // automatically approve command execution
	MemoryProvider      string       `json:"memory_provider,omitempty"`
	MemoryModel         string       `json:"memory_model"`       // opt-in background memory model; "" = chat model, "off" = disabled
	SummaryMaxTokens    int          `json:"summary_max_tokens"` // memory summary size, estimated as chars/4
	MemoryMaxNotes      int          `json:"memory_max_notes"`   // top-N unseen ranked non-summary notes loaded per turn
	TopInstructions     int          `json:"top_instructions"`   // matching instructions sent per message
	TopGotchas          int          `json:"top_gotchas"`        // matching gotchas sent per message

	TopKnowledge            int                       `json:"top_knowledge"`              // matching facts and decisions per kind
	MemoryMaxTokens         int                       `json:"memory_max_tokens"`          // total injected memory budget, estimated as chars/4
	CriticalMemoryMaxTokens int                       `json:"critical_memory_max_tokens"` // 0 = half total automatically; negative = disable critical section
	MemoryHybrid            *bool                     `json:"memory_hybrid"`              // explicit opt-in; nil preserves legacy endpoint/model opt-in
	MemoryEmbeddingURL      string                    `json:"memory_embedding_url"`       // empty uses the managed local embedding endpoint
	MemoryEmbeddingModel    string                    `json:"memory_embedding_model"`     // empty uses the managed embedding model
	MemoryRerankerURL       string                    `json:"memory_reranker_url"`        // empty uses the managed local reranker
	Providers               map[string]ProviderConfig `json:"providers,omitempty"`
}

// Short and fixed on purpose: short = fast, fixed = cacheable.
var Defaults = Config{
	Agents:    AgentsConfig{MaxLive: 50, IdleTimeoutSec: 60},
	Provider:  "codex",
	Model:     "gpt-6-luna",
	Effort:    "medium",
	WebSearch: true,
	// Short grouped rules, most important first: models follow these better
	// than one long paragraph. General on purpose, never tuned to one query.
	System: `You are kh, an autonomous coding assistant with terminal access.

- Try tools before asking. Ask one short question only if the user must choose between materially different outcomes or provide a secret.
- Verify before claiming success; qualify unchecked or stale facts. Inspect local image pixels with view_image, not source or metadata.
- Use edit for source changes; batch coherent edits and read exact, unclipped replacement ranges. No destructive actions without user authorization.
- OS permissions apply beyond the starting directory. Use directory-scoped project_capability for target skills. For changes, use workspace prepare at the workspace root, not subdirectories. Read-only lookups must not write.
- Use workspace record for meaningful decisions: follow local conventions for date, status, rationale, affected areas, verification and outstanding work. Mark superseded decisions; omit secrets, transcripts and routine logs.`,
	ModelIdleTimeoutSec: 120,
	TimeoutSec:          120, // enough for builds/tests/git push without background sleep polling
	OutputCap:           20000,
	Safe: []string{
		"rg", "grep", "cat", "head", "tail", "ls", "wc", "sed", "find", "pwd", "file", "tree", "echo", "printf",
		"git status", "git diff", "git log", "git show",
		"kh peek", "kh inspect", "kh stats", "kh agents",
	},
	Auto:             true,
	MemoryModel:      "off",
	SummaryMaxTokens: 2500,
	MemoryMaxNotes:   5,
	TopInstructions:  10,
	TopGotchas:       10,
	TopKnowledge:     5,
	MemoryMaxTokens:  300, // compact automatic recall; explicit configured budgets still win
}

// CriticalMemoryChars converts the critical sub-budget without scaling its
// disabled sentinel. Recall normalizes the automatic share against the total.
func (c Config) CriticalMemoryChars() int {
	if c.CriticalMemoryMaxTokens < 0 {
		return -1
	}
	maxInt := int(^uint(0) >> 1)
	if c.CriticalMemoryMaxTokens > maxInt/4 {
		return maxInt // keep oversized positive budgets positive for recall's clamp
	}
	return c.CriticalMemoryMaxTokens * 4
}

// HybridMemory preserves legacy opt-in unless an explicit mode was saved.
func (c Config) HybridMemory() bool {
	if c.MemoryHybrid != nil {
		return *c.MemoryHybrid
	}
	return c.MemoryEmbeddingURL != "" && c.MemoryEmbeddingModel != ""
}

// ProviderSettings returns the configured settings for canonicalID, falling back
// to aliases in order and returning enabled defaults when no entry is configured.
func (c Config) ProviderSettings(canonicalID string, aliases ...string) ProviderConfig {
	if canonicalID != "" {
		if cfg, ok := c.Providers[canonicalID]; ok {
			return cfg
		}
	}
	for _, alias := range aliases {
		if alias == "" {
			continue
		}
		if cfg, ok := c.Providers[alias]; ok {
			return cfg
		}
	}
	return ProviderConfig{}
}

// Dir is where kh keeps its config and login.
func Dir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".kh")
}

// Path returns the user's config.json path.
func Path() string {
	return filepath.Join(Dir(), "config.json")
}

// Normalize applies defaults for positive-only settings loaded from older configs.
func (c Config) Normalize() Config {
	if c.MemoryMaxNotes <= 0 {
		c.MemoryMaxNotes = Defaults.MemoryMaxNotes
	}
	return c
}

// Validate checks configuration invariants before saving or applying.
func (c Config) Validate() error {
	if c.Agents.MaxLive < 1 {
		return fmt.Errorf("agents.max_live must be at least 1 (including the root)")
	}
	if c.Agents.IdleTimeoutSec < 0 {
		return fmt.Errorf("agents.idle_timeout_sec must be nonnegative")
	}
	if c.TimeoutSec <= 0 {
		return fmt.Errorf("timeout_sec must be positive")
	}
	if c.OutputCap <= 0 {
		return fmt.Errorf("output_cap must be positive")
	}
	return nil
}

// Save writes a complete validated Config atomically to ~/.kh/config.json.
func Save(c Config) error {
	c = c.Normalize()
	if err := c.Validate(); err != nil {
		return err
	}
	if err := os.MkdirAll(Dir(), 0o700); err != nil {
		return err
	}
	return writeConfig(c)
}

func writeConfig(value any) error {
	b, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	path := Path()
	f, err := os.CreateTemp(Dir(), ".config-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if _, err := f.Write(append(b, '\n')); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Chmod(f.Name(), 0o600); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// Load returns defaults, overridden by any fields set in the file. No file is fine.
func Load() (Config, error) {
	c := Defaults
	path := filepath.Join(Dir(), "config.json")
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	// Decoding onto the defaults only replaces fields present in the file.
	if err := json.Unmarshal(b, &c); err != nil {
		return c, fmt.Errorf("%s: %w", path, err)
	}
	c = c.Normalize()
	if c.Agents.MaxLive < 1 {
		return c, fmt.Errorf("%s: agents.max_live must be at least 1 (including the root)", path)
	}
	if c.Agents.IdleTimeoutSec < 0 {
		return c, fmt.Errorf("%s: agents.idle_timeout_sec must be nonnegative", path)
	}
	return c, nil
}

// Set writes one key to the config file and keeps everything else in it, so
// a /model or /effort switch sticks for every session.
func Set(key string, v any) error {
	return setFields(map[string]any{key: v})
}

// SetModelSelection persists a provider and its settings together, keeping
// omitted preferences and unrelated config keys intact.
func SetModelSelection(provider, model, effort string) error {
	fields := map[string]any{"provider": provider}
	if model != "" {
		fields["model"] = model
	}
	if effort != "" {
		fields["effort"] = effort
	}
	return setFields(fields)
}

func setFields(fields map[string]any) error {
	path := filepath.Join(Dir(), "config.json")
	m := map[string]any{}
	if b, err := os.ReadFile(path); err == nil {
		if err := json.Unmarshal(b, &m); err != nil {
			return fmt.Errorf("%s: %w", path, err) // don't overwrite a file we can't read
		}
	}
	// Drop retired filesystem-access settings whenever configuration is saved.
	for _, retired := range []string{"sandbox", "writable", "auto_write"} {
		delete(m, retired)
	}
	for key, v := range fields {
		m[key] = v
	}
	if err := os.MkdirAll(Dir(), 0o700); err != nil {
		return err
	}
	return writeConfig(m)
}
