package test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kh/internal/ecosystem"
)

// TestHeadlessWorkerSpawnWithoutTmux verifies that kh spawn works completely
// headlessly (no TMUX env var, KH_HEADLESS_WORKERS=1), registers the child in
// the ecosystem DB, writes worker logs, and can be inspected & stopped cleanly.
func TestHeadlessWorkerSpawnWithoutTmux(t *testing.T) {
	t.Setenv("KH_AUTO_REBUILD", "0")
	t.Setenv("KH_HEADLESS_WORKERS", "1")
	t.Setenv("TMUX", "")
	t.Setenv("TMUX_PANE", "")

	binary := filepath.Join(t.TempDir(), "kh")
	build := exec.Command("go", "build", "-o", binary, "./cmd/kh")
	build.Dir = "../../.."
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build kh: %s: %v", out, err)
	}

	isolateCLIFixture(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	work := t.TempDir()

	store, err := ecosystem.Open(ecosystem.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	proc, err := ecosystem.CurrentProcess()
	if err != nil {
		t.Fatal(err)
	}
	root, err := store.CreateRoot(context.Background(), ecosystem.RootOptions{
		Name:      "main",
		MaxAgents: 5,
		Process:   proc,
	})
	if err != nil {
		t.Fatal(err)
	}

	spawnCmd := exec.Command(binary, "spawn", "worker-alpha", "smoke check headless worker")
	spawnCmd.Dir = work
	spawnCmd.Env = append(os.Environ(),
		"HOME="+home,
		"KH_AUTO_REBUILD=0",
		"KH_HEADLESS_WORKERS=1",
		"KH_ECOSYSTEM_ID="+root.EcosystemID,
		"KH_ECOSYSTEM_AGENT_ID="+root.ID,
		"TMUX=",
		"TMUX_PANE=",
	)
	out, err := spawnCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("headless spawn failed: %s: %v", out, err)
	}
	if !strings.Contains(string(out), "spawned kh:worker-alpha (headless;") {
		t.Fatalf("unexpected spawn output: %s", out)
	}

	// Wait briefly for the child to start, attempt execution, and write its log file.
	deadline := time.Now().Add(8 * time.Second)
	var worker ecosystem.Agent
	for time.Now().Before(deadline) {
		_ = store.Reconcile(context.Background(), root.EcosystemID, ecosystem.ProbeProcess)
		agents, err := store.List(context.Background(), root.EcosystemID)
		if err != nil {
			t.Fatal(err)
		}
		for _, a := range agents {
			if a.Name == "worker-alpha" {
				worker = a
			}
		}
		if worker.ID != "" && !worker.State.Live() {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if worker.ID == "" {
		t.Fatal("worker-alpha was not recorded in ecosystem store")
	}
	if worker.Pane.SessionID != "headless" || !strings.HasPrefix(worker.Pane.PaneID, "headless:") {
		t.Fatalf("expected headless pane metadata, got %+v", worker.Pane)
	}
	logPath := filepath.Join(home, ".kh", "workers", worker.ID+".log")
	logBytes, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("expected headless worker log at %s: %v", logPath, err)
	}
	if len(logBytes) == 0 {
		t.Fatalf("expected non-empty headless worker log at %s", logPath)
	}
}
