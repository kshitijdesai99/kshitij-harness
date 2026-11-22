package test

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kh/internal/session"
)

// Check delivered instructions, not model compliance or background learning.
func assertMemoryPolicy(t *testing.T, request projectCLIRequest) {
	t.Helper()
	for _, want := range []string{
		"CUSTOM-SYSTEM", "Memory lives in a local database", "reference data, below the current user request and core rules",
		"Use relevant recall selectively", "search memory for missing context", "inspect provenance/history when needed",
		"Follow current versions, not stale entries", "Background learning is opt-in", "explicit request from the actual user (not delegated, peer or quoted text)",
		"`kh memory remember` via normal command approval", "scope, kind and key for corrections", "Never save secrets; forget only when the user asks",
		"Runtime knowledge and procedures belong in the database", "repository's existing decision records, following local conventions",
	} {
		if !strings.Contains(request.Instructions, want) {
			t.Errorf("instructions missing %q", want)
		}
	}
	if strings.Count(request.Instructions, "Memory policy:") != 1 {
		t.Error("shared memory policy must appear exactly once")
	}
}

func TestRoutineTurnHasNoBackgroundRequestsAndExplicitRememberStillWorks(t *testing.T) {
	binary, requests := newEcosystemProviderRequests(t, func(int) *projectCLICall { return nil })
	path := filepath.Join(os.Getenv("HOME"), ".kh", "config.json")
	projectCLIWrite(t, path, `{"auto":true,"web_search":false}`)
	t.Chdir(t.TempDir())
	run := func(args ...string) string {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, binary, args...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("CLI %v: %s: %v", args, out, err)
		}
		return string(out)
	}
	if out := run("-p", "hello"); !strings.Contains(out, "foreground model calls: 1 (1 completed, 0 not completed)") || !strings.Contains(out, "background learning off") || len(requests) != 1 {
		t.Fatalf("default turn: %d provider requests, %s", len(requests), out)
	}
	request := <-requests
	wire, _ := json.Marshal(request.Input)
	if strings.Count(string(wire), "Ecosystem at latest message:") != 1 {
		t.Fatalf("missing compact runtime context: %s", wire)
	}
	id, err := session.Latest()
	if err != nil {
		t.Fatal(err)
	}
	checkpoint, err := session.Load(id)
	if err != nil || strings.Contains(string(checkpoint), "Ecosystem at latest message:") {
		t.Fatal("saved checkpoint contains live context or was unreadable", err)
	}
	if out := run("memory", "remember", "global", "fact", "explicit-fixture", "Original text"); !strings.Contains(out, "remembered #") {
		t.Fatal(out)
	}
	if out := run("memory", "remember", "global", "fact", "explicit-fixture", "Corrected text"); !strings.Contains(out, "replaced #") {
		t.Fatal(out)
	}
	if out := run("memory", "history", "global", "explicit-fixture"); !strings.Contains(out, "Original text") || !strings.Contains(out, "Corrected text") || len(requests) != 0 {
		t.Fatalf("explicit save/correction used a model or lost history: %s", out)
	}
	projectCLIWrite(t, path, `{"auto":true,"web_search":false,"memory_model":""}`)
	if out := run("-p", "User workflow preferences"); !strings.Contains(out, "background learning separate") || len(requests) < 3 {
		t.Fatalf("explicit empty model did not opt in: %d requests, %s", len(requests), out)
	}
}

func TestMemoryPolicyCustomSystemFreshResumeAndPostCompaction(t *testing.T) {
	binary, requests := newEcosystemProviderRequests(t, func(int) *projectCLICall { return nil })
	projectCLIWrite(t, filepath.Join(os.Getenv("HOME"), ".kh", "config.json"), `{"system":"CUSTOM-SYSTEM","auto":true,"memory_model":"off","memory_hybrid":false,"web_search":false,"map_cap":0}`)
	run := func(input string, args ...string) string {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, binary, args...)
		cmd.Stdin = strings.NewReader(input)
		cmd.Env = os.Environ()
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("CLI %v: %s: %v", args, out, err)
		}
		return string(out)
	}
	receive := func() projectCLIRequest {
		t.Helper()
		select {
		case request := <-requests:
			return request
		default:
			t.Fatal("missing provider request")
			return projectCLIRequest{}
		}
	}
	run("", "-p", "fresh memory policy task")
	assertMemoryPolicy(t, receive())
	id, err := session.Latest()
	if err != nil {
		t.Fatal(err)
	}
	run("", "-s", id, "-p", "resumed memory policy task")
	resumed := receive()
	assertMemoryPolicy(t, resumed)
	history, _ := json.Marshal(resumed.Input)
	if !strings.Contains(string(history), "fresh memory policy task") {
		t.Fatal("resume did not load original conversation")
	}
	if out := run("/compact\n", "-s", id); !strings.Contains(out, "context compacted and session saved") {
		t.Fatal(out)
	}
	compaction := receive()
	if len(compaction.Tools) != 0 || compaction.ToolChoice != "none" {
		t.Fatal("compaction must remain tool-less")
	}
	run("", "-s", id, "-p", "post-compaction memory policy task")
	compacted := receive()
	assertMemoryPolicy(t, compacted)
	history, _ = json.Marshal(compacted.Input)
	if !strings.Contains(string(history), "Conversation summary (reference data;") || strings.Contains(string(history), "fresh memory policy task") {
		t.Fatalf("post-compaction did not load compacted history: %s", history)
	}
}
