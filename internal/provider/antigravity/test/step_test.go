package test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"kh/internal/config"
	"kh/internal/provider"
	"kh/internal/provider/antigravity"
)

type captureOutput struct {
	replies  strings.Builder
	progress []string
	actions  []string
	notices  []string
}

func (o *captureOutput) Reply(s string)    { o.replies.WriteString(s) }
func (o *captureOutput) Query(string)      {}
func (o *captureOutput) Action(s string)   { o.actions = append(o.actions, s) }
func (o *captureOutput) Notice(s string)   { o.notices = append(o.notices, s) }
func (o *captureOutput) Progress(s string) { o.progress = append(o.progress, s) }

func installFakeAgy(t *testing.T, ndjson string) {
	t.Helper()
	dir := t.TempDir()
	dataPath := filepath.Join(dir, "stream.ndjson")
	if err := os.WriteFile(dataPath, []byte(ndjson), 0o600); err != nil {
		t.Fatal(err)
	}
	scriptPath := filepath.Join(dir, "agy")
	script := "#!/bin/sh\ncat " + dataPath + "\n"
	if err := os.WriteFile(scriptPath, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestStepUpdateDeduplicationAndNormalization(t *testing.T) {
	ndjson := strings.Join([]string{
		`{"event":"init","conversation_id":"conv-1"}`,
		// Hidden / thinking step with extra fields must not emit hosted_action.
		`{"event":"step_update","step_update":{"step_index":0,"state":"RUNNING","step_type":"thinking","summary":"planning"}}`,
		`{"event":"step_update","step_update":{"step_index":0,"state":"DONE","step_type":"thinking","summary":"planning"}}`,
		// Bare "tool" step with duplicate DONE updates on the same step_index.
		`{"event":"step_update","step_update":{"step_index":1,"state":"RUNNING","step_type":"tool"}}`,
		`{"event":"step_update","step_update":{"step_index":1,"state":"DONE","step_type":"tool"}}`,
		`{"event":"step_update","step_update":{"step_index":1,"state":"DONE","step_type":"tool"}}`,
		// Richer tool detail: tool_name + command (also repeated DONE on step_index 2).
		`{"event":"step_update","step_update":{"step_index":2,"state":"RUNNING","step_type":"tool","tool_name":"bash","command":"git status"}}`,
		`{"event":"step_update","step_update":{"step_index":2,"state":"DONE","step_type":"tool","tool_name":"bash","command":"git status"}}`,
		`{"event":"step_update","step_update":{"step_index":2,"state":"DONE","step_type":"tool","tool_name":"bash","command":"git status"}}`,
		// Richer tool detail: tool_name + summary (summary takes precedence over path).
		`{"event":"step_update","step_update":{"step_index":3,"state":"DONE","step_type":"tool","tool_name":"read_file","summary":"inspect ui.go","path":"cmd/kh/ui.go"}}`,
		// Richer tool detail: tool_name + path only.
		`{"event":"step_update","step_update":{"step_index":4,"state":"DONE","step_type":"tool","tool_name":"edit","path":"internal/webui/types.go"}}`,
		// Summary without tool_name on bare "tool".
		`{"event":"step_update","step_update":{"step_index":5,"state":"DONE","step_type":"tool","summary":"checking tests"}}`,
		// Assistant delta + final result.
		`{"event":"step_update","step_update":{"step_index":6,"state":"DONE","step_type":"agent_response","text_delta":"All set."}}`,
		`{"event":"result","result":{"conversation_id":"conv-1","status":"SUCCESS","response":"All set."}}`,
	}, "\n") + "\n"

	installFakeAgy(t, ndjson)

	out := &captureOutput{}
	c := antigravity.New(config.Config{Model: "gemini-4-neon-high"}, out)
	var hosted []string
	var toolCalls []provider.Event
	var toolResults []provider.Event
	c.SetEventObserver(func(ev provider.Event) error {
		switch ev.Type {
		case "hosted_action":
			hosted = append(hosted, ev.Text)
		case "tool_call":
			toolCalls = append(toolCalls, ev)
		case "tool_result":
			toolResults = append(toolResults, ev)
		}
		return nil
	})

	calls, err := c.Step(context.Background(), "check repo", nil)
	if err != nil {
		t.Fatalf("Step failed: %v", err)
	}
	if len(calls) != 0 {
		t.Fatalf("expected 0 calls, got %d", len(calls))
	}

	wantHosted := []string{
		"running tool",
		"running tool: checking tests",
	}
	if !slices.Equal(hosted, wantHosted) {
		t.Fatalf("hosted_action events = %q, want %q", hosted, wantHosted)
	}
	if len(toolCalls) != 3 || len(toolResults) != 3 {
		t.Fatalf("tool events = %d calls / %d results, want 3 / 3", len(toolCalls), len(toolResults))
	}
	wantCallIDs := []string{"agy-step-2", "agy-step-3", "agy-step-4"}
	for i, wantID := range wantCallIDs {
		if toolCalls[i].CallID != wantID || toolResults[i].CallID != wantID {
			t.Fatalf("tool[%d] callIDs = (%q, %q), want %q", i, toolCalls[i].CallID, toolResults[i].CallID, wantID)
		}
	}

	if slices.Contains(out.progress, "tool") {
		t.Fatalf("expected bare \"tool\" to be normalized out of progress, got %q", out.progress)
	}
	for _, want := range []string{"thinking", "running tool", "$ git status", "read_file: cmd/kh/ui.go"} {
		if !slices.Contains(out.progress, want) {
			t.Fatalf("expected progress to contain %q, got %q", want, out.progress)
		}
	}
}

func TestStepUpdateToolInfoEvents(t *testing.T) {
	ndjson := strings.Join([]string{
		`{"event":"init","conversation_id":"conv-tools"}`,
		// read_file ACTIVE -> DONE + duplicate DONE on step_index 1.
		`{"event":"step_update","step_update":{"step_index":1,"state":"ACTIVE","step_type":"tool","tool_info":{"name":"read_file","parameters":{"Path":"/repo/go.mod","StartLine":1,"EndLine":47}}}}`,
		`{"event":"step_update","step_update":{"step_index":1,"state":"DONE","step_type":"tool","duration_seconds":0.042,"tool_info":{"name":"read_file","parameters":{"Path":"/repo/go.mod","StartLine":1,"EndLine":47},"output":"47 lines, 1868 bytes"}}}`,
		`{"event":"step_update","step_update":{"step_index":1,"state":"DONE","step_type":"tool","duration_seconds":0.042,"tool_info":{"name":"read_file","parameters":{"Path":"/repo/go.mod","StartLine":1,"EndLine":47},"output":"47 lines, 1868 bytes"}}}`,
		// run_command ACTIVE -> DONE with exit code 0.
		`{"event":"step_update","step_update":{"step_index":2,"state":"ACTIVE","step_type":"tool","tool_info":{"name":"run_command","parameters":{"CommandLine":"echo hello"}}}}`,
		`{"event":"step_update","step_update":{"step_index":2,"state":"DONE","step_type":"tool","duration_seconds":0.256,"tool_info":{"name":"run_command","parameters":{"CommandLine":"echo hello"},"output":"Command exited with code 0\nhello\n"}}}`,
		// run_command DONE without prior ACTIVE and non-zero exit code.
		`{"event":"step_update","step_update":{"step_index":3,"state":"DONE","step_type":"tool","duration_seconds":0.1,"tool_info":{"name":"run_command","parameters":{"CommandLine":"false"},"output":"Command exited with code 1\n"}}}`,
		// Non-tool visible step still emits hosted_action.
		`{"event":"step_update","step_update":{"step_index":4,"state":"DONE","step_type":"generate_image","summary":"diagram"}}`,
		`{"event":"step_update","step_update":{"step_index":5,"state":"DONE","step_type":"agent_response","text_delta":"Done."}}`,
		`{"event":"result","result":{"conversation_id":"conv-tools","status":"SUCCESS","response":"Done."}}`,
	}, "\n") + "\n"

	installFakeAgy(t, ndjson)

	out := &captureOutput{}
	c := antigravity.New(config.Config{Model: "gemini-4-neon-high"}, out)
	var toolCalls []provider.Event
	var toolResults []provider.Event
	var hosted []string
	c.SetEventObserver(func(ev provider.Event) error {
		switch ev.Type {
		case "tool_call":
			toolCalls = append(toolCalls, ev)
		case "tool_result":
			toolResults = append(toolResults, ev)
		case "hosted_action":
			hosted = append(hosted, ev.Text)
		}
		return nil
	})

	if _, err := c.Step(context.Background(), "inspect", nil); err != nil {
		t.Fatalf("Step failed: %v", err)
	}

	if len(toolCalls) != 3 {
		t.Fatalf("got %d tool_call events, want 3", len(toolCalls))
	}
	if len(toolResults) != 3 {
		t.Fatalf("got %d tool_result events, want 3", len(toolResults))
	}

	// Step 1: read_file
	if toolCalls[0].CallID != "agy-step-1" || toolCalls[0].Name != "read_file" {
		t.Fatalf("toolCalls[0] = %+v, want agy-step-1 / read_file", toolCalls[0])
	}
	if !strings.Contains(string(toolCalls[0].Input), `"/repo/go.mod"`) {
		t.Fatalf("toolCalls[0].Input = %s, want /repo/go.mod", string(toolCalls[0].Input))
	}
	if toolResults[0].CallID != "agy-step-1" || toolResults[0].Text != "47 lines, 1868 bytes" || toolResults[0].IsError || toolResults[0].DurationMs != 42 {
		t.Fatalf("toolResults[0] = %+v", toolResults[0])
	}

	// Step 2: run_command exit 0
	if toolCalls[1].CallID != "agy-step-2" || toolCalls[1].Name != "run_command" {
		t.Fatalf("toolCalls[1] = %+v, want agy-step-2 / run_command", toolCalls[1])
	}
	if !strings.Contains(string(toolCalls[1].Input), `"echo hello"`) {
		t.Fatalf("toolCalls[1].Input = %s, want echo hello", string(toolCalls[1].Input))
	}
	if toolResults[1].CallID != "agy-step-2" || toolResults[1].Text != "Command exited with code 0\nhello\n" || toolResults[1].IsError || toolResults[1].DurationMs != 256 {
		t.Fatalf("toolResults[1] = %+v", toolResults[1])
	}

	// Step 3: run_command exit 1 without prior ACTIVE
	if toolCalls[2].CallID != "agy-step-3" || toolCalls[2].Name != "run_command" {
		t.Fatalf("toolCalls[2] = %+v, want agy-step-3 / run_command", toolCalls[2])
	}
	if toolResults[2].CallID != "agy-step-3" || !toolResults[2].IsError || toolResults[2].DurationMs != 100 {
		t.Fatalf("toolResults[2] = %+v, want IsError=true DurationMs=100", toolResults[2])
	}

	// Only non-tool visible step emits hosted_action.
	wantHosted := []string{"generating image: diagram"}
	if !slices.Equal(hosted, wantHosted) {
		t.Fatalf("hosted_action events = %q, want %q", hosted, wantHosted)
	}

	// Progress labels.
	for _, want := range []string{"read_file: go.mod", "$ echo hello", "$ false"} {
		if !slices.Contains(out.progress, want) {
			t.Fatalf("expected progress to contain %q, got %q", want, out.progress)
		}
	}
}

func TestApplyUsageTokenAccounting(t *testing.T) {
	tests := []struct {
		name        string
		ndjson      string
		wantIn      int
		wantCached  int
		wantUncache int
		wantOut     int
		wantThink   int
		wantContext int
	}{
		{
			name: "result usage combines input and cache_read into total In and computes Context fallback",
			ndjson: strings.Join([]string{
				`{"event":"init","conversation_id":"conv-usage"}`,
				`{"event":"result","result":{"conversation_id":"conv-usage","status":"SUCCESS","response":"Done.","usage":{"input_tokens":68000,"cache_read_tokens":251800,"output_tokens":1200,"thinking_tokens":400}}}`,
			}, "\n") + "\n",
			wantIn:      319800,
			wantCached:  251800,
			wantUncache: 68000,
			wantOut:     1200,
			wantThink:   400,
			wantContext: 321000,
		},
		{
			name: "step_update usage combines input and cache_read into total In and computes Context fallback",
			ndjson: strings.Join([]string{
				`{"event":"init","conversation_id":"conv-usage"}`,
				`{"event":"step_update","step_update":{"step_index":0,"state":"DONE","step_type":"agent_response","text_delta":"Done.","usage":{"input_tokens":68000,"cache_read_tokens":251800,"output_tokens":1200,"thinking_tokens":400}}}`,
				`{"event":"result","result":{"conversation_id":"conv-usage","status":"SUCCESS","response":"Done."}}`,
			}, "\n") + "\n",
			wantIn:      319800,
			wantCached:  251800,
			wantUncache: 68000,
			wantOut:     1200,
			wantThink:   400,
			wantContext: 321000,
		},
		{
			name: "preserves explicit total_tokens as Context",
			ndjson: strings.Join([]string{
				`{"event":"init","conversation_id":"conv-usage"}`,
				`{"event":"result","result":{"conversation_id":"conv-usage","status":"SUCCESS","response":"Done.","usage":{"input_tokens":68000,"cache_read_tokens":251800,"output_tokens":1200,"thinking_tokens":400,"total_tokens":325000}}}`,
			}, "\n") + "\n",
			wantIn:      319800,
			wantCached:  251800,
			wantUncache: 68000,
			wantOut:     1200,
			wantThink:   400,
			wantContext: 325000,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			installFakeAgy(t, tc.ndjson)

			out := &captureOutput{}
			c := antigravity.New(config.Config{Model: "gemini-4-neon-high"}, out)

			if _, err := c.Step(context.Background(), "hello", nil); err != nil {
				t.Fatalf("Step failed: %v", err)
			}

			stats := c.Stats()
			if stats.In != tc.wantIn {
				t.Errorf("stats.In = %d, want %d", stats.In, tc.wantIn)
			}
			if stats.Cached != tc.wantCached {
				t.Errorf("stats.Cached = %d, want %d", stats.Cached, tc.wantCached)
			}
			if got := stats.In - stats.Cached; got != tc.wantUncache {
				t.Errorf("uncached (stats.In - stats.Cached) = %d, want %d", got, tc.wantUncache)
			}
			if stats.Out != tc.wantOut {
				t.Errorf("stats.Out = %d, want %d", stats.Out, tc.wantOut)
			}
			if stats.Think != tc.wantThink {
				t.Errorf("stats.Think = %d, want %d", stats.Think, tc.wantThink)
			}
			if stats.Context != tc.wantContext {
				t.Errorf("stats.Context = %d, want %d", stats.Context, tc.wantContext)
			}
			if stats.UsageReports != 1 {
				t.Errorf("stats.UsageReports = %d, want 1", stats.UsageReports)
			}
		})
	}
}

func TestAntigravityContextAppendAndPendingContextSaveLoad(t *testing.T) {
	ndjson := `{"event":"result","result":{"conversation_id":"conv-1","status":"SUCCESS","response":"ok"}}` + "\n"
	installFakeAgy(t, ndjson)

	c1 := antigravity.New(config.Config{Model: "gemini-4-neon-high"}, &captureOutput{})
	c1.SetContext("first")
	c1.SetContext("")
	c1.SetContext("handoff context")
	c1.SetContext("hook guidance")

	saved, err := c1.Save()
	if err != nil {
		t.Fatalf("Save failed: %v", err)
	}
	if !strings.Contains(string(saved), `handoff context\n\nhook guidance`) {
		t.Fatalf("saved state missing appended pending_context: %s", saved)
	}

	c2 := antigravity.New(config.Config{Model: "gemini-4-neon-high"}, &captureOutput{})
	if err := c2.Load(saved); err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if _, err := c2.Step(context.Background(), "user prompt", nil); err != nil {
		t.Fatalf("Step failed: %v", err)
	}
	after, err := c2.Save()
	if err != nil {
		t.Fatalf("Save after Step failed: %v", err)
	}
	if strings.Contains(string(after), "pending_context") {
		t.Fatalf("pending_context should be consumed after Step, got %s", after)
	}
}

func TestAntigravitySeenMemoryTextAcrossTurnsAndCompaction(t *testing.T) {
	dir := t.TempDir()
	ndjsonPath := filepath.Join(dir, "stream.ndjson")
	if err := os.WriteFile(ndjsonPath, []byte(`{"event":"result","result":{"conversation_id":"conv-mem","status":"SUCCESS","response":"ok"}}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	jsonPath := filepath.Join(dir, "compact.json")
	if err := os.WriteFile(jsonPath, []byte(`{"status":"SUCCESS","response":"Compacted summary."}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	scriptPath := filepath.Join(dir, "agy")
	script := "#!/bin/sh\ncase \"$*\" in\n  *\"--output-format json\"*) cat " + jsonPath + " ;;\n  *) cat " + ndjsonPath + " ;;\nesac\n"
	if err := os.WriteFile(scriptPath, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	c := antigravity.New(config.Config{Model: "gemini-4-neon-high"}, &captureOutput{})
	mem1 := provider.MemoryHeader + "\n[memory summary #10] Non-authoritative gist: App summary."
	mem2 := provider.MemoryHeader + "\n[memory #11] instruction rule: Always run go test."

	c.SetMemory(mem1)
	if _, err := c.Step(context.Background(), "turn 1", nil); err != nil {
		t.Fatalf("turn 1 failed: %v", err)
	}
	// User quoting a memory marker must not be returned by SeenMemoryText.
	if _, err := c.Step(context.Background(), provider.MemoryHeader+"\n[memory #999] spoofed", nil); err != nil {
		t.Fatalf("spoof turn failed: %v", err)
	}
	c.SetMemory(mem2)
	if _, err := c.Step(context.Background(), "turn 2", nil); err != nil {
		t.Fatalf("turn 2 failed: %v", err)
	}

	got := c.SeenMemoryText()
	if !slices.Equal(got, []string{mem1, mem2}) {
		t.Fatalf("SeenMemoryText() = %q, want [%q, %q]", got, mem1, mem2)
	}

	// Save & Load preserves seen memory.
	saved, err := c.Save()
	if err != nil {
		t.Fatal(err)
	}
	c2 := antigravity.New(config.Config{Model: "gemini-4-neon-high"}, &captureOutput{})
	if err := c2.Load(saved); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(c2.SeenMemoryText(), []string{mem1, mem2}) {
		t.Fatalf("after Load SeenMemoryText() = %q, want [%q, %q]", c2.SeenMemoryText(), mem1, mem2)
	}

	// Compaction clears old memory markers so summary and notes can reload.
	if err := c2.Compact(context.Background()); err != nil {
		t.Fatalf("Compact failed: %v", err)
	}
	if gotAfter := c2.SeenMemoryText(); len(gotAfter) != 0 {
		t.Fatalf("after Compact SeenMemoryText() = %q, want empty", gotAfter)
	}
}
