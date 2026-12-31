package main

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
	"time"
)

func TestWatchBinaryDetectsAtomicRename(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("OS directory event watcher only runs on darwin/linux")
	}

	dir := t.TempDir()
	bin := filepath.Join(dir, "kh")
	if err := os.WriteFile(bin, []byte("v1"), 0o755); err != nil {
		t.Fatalf("write initial binary: %v", err)
	}
	initialFP, err := binaryFingerprint(bin)
	if err != nil {
		t.Fatalf("initial fingerprint: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	ch := watchBinary(ctx, bin, initialFP)

	// Give the watcher goroutine a brief moment to register the OS watch.
	time.Sleep(50 * time.Millisecond)

	tmp := filepath.Join(dir, ".kh-rebuild-tmp")
	if err := os.WriteFile(tmp, []byte("v2-new-binary"), 0o755); err != nil {
		t.Fatalf("write replacement binary: %v", err)
	}
	if err := os.Rename(tmp, bin); err != nil {
		t.Fatalf("rename replacement binary: %v", err)
	}

	select {
	case _, ok := <-ch:
		if !ok {
			t.Fatal("watcher channel closed without signaling binary change")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for watchBinary to detect atomic rename")
	}
}

func TestWatchBinaryCancelsCleanly(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "kh")
	if err := os.WriteFile(bin, []byte("v1"), 0o755); err != nil {
		t.Fatalf("write initial binary: %v", err)
	}
	initialFP, err := binaryFingerprint(bin)
	if err != nil {
		t.Fatalf("initial fingerprint: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	ch := watchBinary(ctx, bin, initialFP)

	time.Sleep(30 * time.Millisecond)
	cancel()

	select {
	case _, ok := <-ch:
		if ok {
			t.Fatal("expected channel close on cancel, got change signal")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for watchBinary to exit after context cancel")
	}
}

func TestUIRestartArgs(t *testing.T) {
	t.Run("with session", func(t *testing.T) {
		got := uiRestartArgs("/usr/local/bin/kh", "127.0.0.1:4820", "sess-123")
		want := []string{"/usr/local/bin/kh", "ui", "--addr", "127.0.0.1:4820", "--no-open", "-s", "sess-123"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("uiRestartArgs = %v, want %v", got, want)
		}
	})

	t.Run("without session", func(t *testing.T) {
		got := uiRestartArgs("", "127.0.0.1:51234", "")
		want := []string{"kh", "ui", "--addr", "127.0.0.1:51234", "--no-open"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("uiRestartArgs = %v, want %v", got, want)
		}
	})
}

func TestWithEnvReplacesAndAppends(t *testing.T) {
	replaced := withEnv([]string{"A=1", "KH_AUTO_REBUILD=1", "B=2", "KH_AUTO_REBUILD=true"}, "KH_AUTO_REBUILD", "0")
	wantReplaced := []string{"A=1", "KH_AUTO_REBUILD=0", "B=2"}
	if !reflect.DeepEqual(replaced, wantReplaced) {
		t.Fatalf("withEnv replaced = %v, want %v", replaced, wantReplaced)
	}

	appended := withEnv([]string{"A=1"}, "KH_AUTO_REBUILD", "0")
	wantAppended := []string{"A=1", "KH_AUTO_REBUILD=0"}
	if !reflect.DeepEqual(appended, wantAppended) {
		t.Fatalf("withEnv appended = %v, want %v", appended, wantAppended)
	}
}

func TestWebAppWaitIdle(t *testing.T) {
	sess := &webChatSession{
		running:  true,
		turnDone: make(chan struct{}),
	}
	app := &webApp{session: sess}
	if !app.IsBusy() {
		t.Fatal("expected app.IsBusy() to be true")
	}

	waited := make(chan error, 1)
	go func() {
		waited <- app.WaitIdle(context.Background())
	}()

	select {
	case err := <-waited:
		t.Fatalf("WaitIdle returned early while busy: %v", err)
	case <-time.After(30 * time.Millisecond):
	}

	sess.mu.Lock()
	done := sess.turnDone
	sess.running = false
	sess.turnDone = nil
	sess.mu.Unlock()
	close(done)

	select {
	case err := <-waited:
		if err != nil {
			t.Fatalf("WaitIdle returned error: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("WaitIdle did not unblock after turn finished")
	}
	if app.IsBusy() {
		t.Fatal("expected app.IsBusy() to be false after turn finished")
	}
}
