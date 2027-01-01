package openrouter

import (
	"context"
	"fmt"
	"strings"
	"time"

	"kh/internal/config"
	"kh/internal/provider"
)

// GenerateTitle runs a single tool-less OpenRouter request to produce a concise
// 3-6 word session title.
func GenerateTitle(ctx context.Context, cfg config.Config, firstUserText string) (string, error) {
	userPrompt, err := provider.TitlePrompt(firstUserText)
	if err != nil {
		return "", err
	}

	pcfg := cfg.ProviderSettings("openrouter")
	model := strings.TrimSpace(cfg.Model)
	if strings.EqualFold(strings.TrimSpace(cfg.MemoryProvider), "openrouter") {
		if mem := strings.TrimSpace(cfg.MemoryModel); mem != "" && mem != "off" {
			model = mem
		}
	}
	if model == "" {
		model = strings.TrimSpace(pcfg.DefaultModel)
	}
	if model == "" {
		return "", fmt.Errorf("openrouter: no model configured for title generation")
	}

	titleCfg := cfg
	titleCfg.Model = model
	titleCfg.Effort = "low"
	titleCfg.WebSearch = false
	titleCfg.System = provider.TitleSystemPrompt

	tctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	client := New(titleCfg, pcfg, nil, discardOutput{})
	calls, err := client.Step(tctx, userPrompt, nil)
	if err != nil {
		return "", err
	}
	if len(calls) > 0 {
		return "", fmt.Errorf("openrouter: title generation returned unexpected tool calls")
	}
	title := provider.CleanTitle(client.LastStepResponse())
	if title == "" {
		return "", fmt.Errorf("empty generated title")
	}
	return title, nil
}
