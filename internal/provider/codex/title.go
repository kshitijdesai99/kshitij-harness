package codex

import (
	"context"
	"fmt"
	"strings"
	"time"

	"kh/internal/config"
	"kh/internal/provider"
)

// GenerateTitle runs a single tool-less Codex request at low effort to produce a
// concise 3-6 word session title.
func GenerateTitle(ctx context.Context, cfg config.Config, firstUserText string) (string, error) {
	userPrompt, err := provider.TitlePrompt(firstUserText)
	if err != nil {
		return "", err
	}

	model := strings.TrimSpace(cfg.Model)
	memProvider := strings.ToLower(strings.TrimSpace(cfg.MemoryProvider))
	memModel := strings.TrimSpace(cfg.MemoryModel)
	if memModel != "" && memModel != "off" && (memProvider == "" || memProvider == "openai" || memProvider == "codex") {
		model = memModel
	}
	if model == "" {
		model = strings.TrimSpace(cfg.ProviderSettings("openai", "codex").DefaultModel)
	}
	if model == "" {
		model = config.Defaults.Model
	}

	titleCfg := cfg
	titleCfg.Model = model
	titleCfg.Effort = "low"
	titleCfg.WebSearch = false
	titleCfg.System = provider.TitleSystemPrompt

	tctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	client := New(titleCfg, nil, discardOutput{})
	calls, err := client.Step(tctx, userPrompt, nil)
	if err != nil {
		return "", err
	}
	if len(calls) > 0 {
		return "", fmt.Errorf("codex: title generation returned unexpected tool calls")
	}
	title := provider.CleanTitle(client.LastStepResponse())
	if title == "" {
		return "", fmt.Errorf("empty generated title")
	}
	return title, nil
}
