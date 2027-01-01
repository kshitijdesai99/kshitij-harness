package test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"kh/internal/config"
	"kh/internal/provider"
	"kh/internal/provider/codex"
)

func TestCodexTurnUsageCountsRetryAndLatestReportedContext(t *testing.T) {
	p := mockCodex(t, "")
	requests := 0
	http.DefaultClient.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		if r.Method == http.MethodGet {
			return retryResponse(200, `{"models":[]}`), nil
		}
		requests++
		switch requests {
		case 1:
			return retryResponse(503, "retry me"), nil
		case 2:
			return retryResponse(200, completeEvent), nil
		case 3:
			return retryResponse(200, `data: {"type":"response.completed","response":{"usage":{"input_tokens":20,"output_tokens":8,"input_tokens_details":{"cached_tokens":12},"output_tokens_details":{"reasoning_tokens":3}}}}`+"\n"), nil
		case 4:
			return retryResponse(200, `data: {"type":"response.incomplete","response":{"usage":{"input_tokens":24,"output_tokens":9,"input_tokens_details":{"cached_tokens":14},"output_tokens_details":{"reasoning_tokens":4}}}}`+"\n"), nil
		default:
			return retryResponse(200, `data: {"type":"response.completed","response":{}}`+"\n"), nil
		}
	})
	ctx := retryContext(t)
	for i, msg := range []string{"question", "", "", ""} {
		_, err := p.Step(ctx, msg, nil)
		if i == 2 {
			if err == nil || !strings.Contains(err.Error(), "cut off") {
				t.Fatalf("incomplete response did not fail: %v", err)
			}
		} else if err != nil {
			t.Fatal(err)
		}
	}
	got := p.Stats()
	if got.Attempts != 5 || got.Completed != 3 || got.UsageReports != 3 || got.In != 54 || got.Cached != 26 || got.Out != 22 || got.Think != 7 || got.Context != 33 {
		t.Fatalf("unexpected turn metrics: %+v", got)
	}
	if got := p.Stats(); got != (provider.Stats{}) {
		t.Fatalf("metrics not consumed: %+v", got)
	}
}

func TestCodexLeanHistoryPreservesCheckpointAndRuntimeIsEphemeral(t *testing.T) {
	p := mockCodex(t, "")
	var wire string
	http.DefaultClient.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		var req struct{ Input json.RawMessage }
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		wire = string(req.Input)
		return retryResponse(200, completeEvent), nil
	})
	ctx := context.Background()
	step := func(msg string, results []provider.Result) {
		t.Helper()
		if _, err := p.Step(ctx, msg, results); err != nil {
			t.Fatal(err)
		}
	}

	// Small histories (< 64 KiB) keep older tool results unclipped so prompt cache is preserved.
	smallBody := "SMALL-HEAD:" + strings.Repeat("a", 1700) + "SMALL-MIDDLE" + strings.Repeat("b", 1700) + ":SMALL-TAIL"
	step("s1", nil)
	step("", []provider.Result{{ID: "small-ordinary", Output: smallBody}})
	step("s2", nil)
	step("s3", nil)
	if !strings.Contains(wire, smallBody) || strings.Contains(wire, "output clipped") {
		t.Fatal("small history clipped older output unnecessarily, breaking prompt cache")
	}

	// Large histories (> 64 KiB) clip ordinary results after 2 user messages while preserving errors/exact outputs.
	p2 := codex.New(config.Defaults, nil, nil)
	step2 := func(msg string, results []provider.Result) {
		t.Helper()
		if _, err := p2.Step(ctx, msg, results); err != nil {
			t.Fatal(err)
		}
	}
	body := "HEAD:" + strings.Repeat("x", 12000) + "THIS-MIDDLE" + strings.Repeat("y", 12000) + ":TAIL"
	p2.SetRuntimeContext("live role one")
	step2("first", nil)
	step2("", []provider.Result{{ID: "ordinary", Output: body}, {ID: "failure", Output: "FAIL:" + body, IsError: true}, {ID: "exact", Output: "EXACT:" + body, PreserveOutput: true}})
	p2.SetRuntimeContext("live role two")
	step2("second", nil)
	if !strings.Contains(wire, body) || !strings.Contains(wire, "live role two") || strings.Contains(wire, "live role one") || strings.Count(wire, "THIS-MIDDLE") != 3 {
		t.Fatal("immediate follow-up lost exact output or retained stale runtime state")
	}
	state, err := p2.Save()
	if err != nil || strings.Contains(string(state), "live role") || !strings.Contains(string(state), body) {
		t.Fatal("checkpoint lost result text or saved runtime context", err)
	}
	p2.SetRuntimeContext("")
	if err := p2.Load(state); err != nil {
		t.Fatal(err)
	}
	p2.SetMemory(provider.MemoryHeader + "\n[memory #1] fact fixture: reference")
	step2("third", nil)
	if strings.Count(wire, "THIS-MIDDLE") != 2 || !strings.Contains(wire, `"call_id":"ordinary","output":"HEAD:`) || !strings.Contains(wire, "output clipped") || strings.Contains(wire, "kh_compact_output") || strings.Contains(wire, "live role") {
		t.Fatal("wire projection lost protected output, failed to clip old output, or exposed metadata")
	}
	state, err = p2.Save()
	if err != nil || strings.Count(string(state), "THIS-MIDDLE") != 3 {
		t.Fatal("projection mutated the checkpoint", err)
	}
}
