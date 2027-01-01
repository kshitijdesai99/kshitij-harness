package test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"kh/internal/config"
	"kh/internal/provider/codex"
)

func TestCodexGenerateTitle(t *testing.T) {
	mockCodex(t, "")
	t.Setenv("PATH", t.TempDir())

	var requests []map[string]any
	http.DefaultClient.Transport = roundTrip(func(req *http.Request) (*http.Response, error) {
		raw, _ := io.ReadAll(req.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		requests = append(requests, body)

		sse := strings.Join([]string{
			`data: {"type":"response.output_text.delta","delta":"**Add Session Titles!**"}`,
			`data: {"type":"response.output_item.done","item":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"**Add Session Titles!**"}]}}`,
			`data: {"type":"response.completed"}`,
			`data: [DONE]`,
			"",
		}, "\n")
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
			Body:       io.NopCloser(bytes.NewBufferString(sse)),
		}, nil
	})

	baseCfg := config.Defaults
	baseCfg.Provider = "openai"
	baseCfg.Model = "gpt-6-luna"
	baseCfg.Effort = "high"
	baseCfg.WebSearch = true
	baseCfg.MemoryProvider = "openrouter"
	baseCfg.MemoryModel = "google/gemini-2.5-flash"

	title, err := codex.GenerateTitle(context.Background(), baseCfg, "Add native session title generation")
	if err != nil {
		t.Fatalf("GenerateTitle returned error: %v", err)
	}
	if title != "Add Session Titles" {
		t.Fatalf("GenerateTitle = %q, want %q", title, "Add Session Titles")
	}

	memCfg := baseCfg
	memCfg.MemoryProvider = ""
	memCfg.MemoryModel = "gpt-5.4-mini"
	if _, err := codex.GenerateTitle(context.Background(), memCfg, "Add native session title generation"); err != nil {
		t.Fatalf("GenerateTitle with default memory provider returned error: %v", err)
	}

	aliasCfg := baseCfg
	aliasCfg.MemoryProvider = "codex"
	aliasCfg.MemoryModel = "gpt-5.4-nano"
	if _, err := codex.GenerateTitle(context.Background(), aliasCfg, "Add native session title generation"); err != nil {
		t.Fatalf("GenerateTitle with codex memory provider returned error: %v", err)
	}

	if len(requests) != 3 {
		t.Fatalf("len(requests) = %d, want 3", len(requests))
	}
	wantModels := []string{"gpt-6-luna", "gpt-5.4-mini", "gpt-5.4-nano"}
	for i, wantModel := range wantModels {
		if got, _ := requests[i]["model"].(string); got != wantModel {
			t.Fatalf("request %d model = %q, want %q", i, got, wantModel)
		}
		reasoning, _ := requests[i]["reasoning"].(map[string]any)
		if effort, _ := reasoning["effort"].(string); effort != "low" {
			t.Fatalf("request %d reasoning.effort = %q, want %q", i, effort, "low")
		}
		if tools, ok := requests[i]["tools"].([]any); ok && len(tools) > 0 {
			t.Fatalf("request %d unexpectedly included tools: %#v", i, tools)
		}
	}
}
