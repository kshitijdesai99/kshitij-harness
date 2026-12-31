package main

import (
	"encoding/json"
	"testing"

	"kh/internal/delegation"
)

func TestParseWorkerSpawnBrowserDefaultsDirectory(t *testing.T) {
	cwd, err := canonicalDirectory()
	if err != nil {
		t.Fatalf("canonicalDirectory: %v", err)
	}
	payload, err := json.Marshal(delegation.Handoff{
		Version:  1,
		Task:     "open example.com",
		Workflow: delegation.WorkflowBrowser,
	})
	if err != nil {
		t.Fatalf("marshal handoff: %v", err)
	}
	spawn, err := parseWorkerSpawn([]string{"spawn", "--handoff", "browser1", string(payload)})
	if err != nil {
		t.Fatalf("parseWorkerSpawn returned error for browser handoff with empty directory: %v", err)
	}
	if spawn.handoff == nil {
		t.Fatalf("expected non-nil handoff")
	}
	if spawn.handoff.Directory != cwd {
		t.Fatalf("got directory %q, want %q", spawn.handoff.Directory, cwd)
	}
}
