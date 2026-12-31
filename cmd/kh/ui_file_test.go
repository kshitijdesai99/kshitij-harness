package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveLocalFile(t *testing.T) {
	ws := t.TempDir()
	wsReal, err := filepath.EvalSymlinks(ws)
	if err != nil {
		t.Fatalf("eval symlinks workspace: %v", err)
	}

	goModPath := filepath.Join(ws, "go.mod")
	if err := os.WriteFile(goModPath, []byte("module example.com/test\n\ngo 1.24\n"), 0o644); err != nil {
		t.Fatalf("write go.mod: %v", err)
	}
	goModReal := filepath.Join(wsReal, "go.mod")

	spacedDir := filepath.Join(ws, "my notes")
	if err := os.MkdirAll(spacedDir, 0o755); err != nil {
		t.Fatalf("mkdir spaced dir: %v", err)
	}
	spacedFile := filepath.Join(spacedDir, "hello world.md")
	if err := os.WriteFile(spacedFile, []byte("# Hello\n"), 0o644); err != nil {
		t.Fatalf("write spaced file: %v", err)
	}
	spacedFileReal := filepath.Join(wsReal, "my notes", "hello world.md")

	envFile := filepath.Join(ws, ".env")
	if err := os.WriteFile(envFile, []byte("SECRET=1\n"), 0o644); err != nil {
		t.Fatalf("write .env: %v", err)
	}

	app := &webApp{cwd: ws}
	ctx := context.Background()

	t.Run("file URL", func(t *testing.T) {
		got, err := app.ResolveLocalFile(ctx, "file://"+goModPath)
		if err != nil {
			t.Fatalf("ResolveLocalFile failed: %v", err)
		}
		if got != goModReal {
			t.Fatalf("got %q, want %q", got, goModReal)
		}
	})

	t.Run("file URL with line anchor", func(t *testing.T) {
		got, err := app.ResolveLocalFile(ctx, "file://"+goModPath+"#L1-L5")
		if err != nil {
			t.Fatalf("ResolveLocalFile failed: %v", err)
		}
		if got != goModReal {
			t.Fatalf("got %q, want %q", got, goModReal)
		}
	})

	t.Run("file URL with localhost query and fragment", func(t *testing.T) {
		got, err := app.ResolveLocalFile(ctx, "file://localhost"+goModPath+"?raw=1#L1")
		if err != nil {
			t.Fatalf("ResolveLocalFile failed: %v", err)
		}
		if got != goModReal {
			t.Fatalf("got %q, want %q", got, goModReal)
		}
	})

	t.Run("relative path", func(t *testing.T) {
		got, err := app.ResolveLocalFile(ctx, "go.mod")
		if err != nil {
			t.Fatalf("ResolveLocalFile failed: %v", err)
		}
		if got != goModReal {
			t.Fatalf("got %q, want %q", got, goModReal)
		}
	})

	t.Run("relative path with anchor and query", func(t *testing.T) {
		got, err := app.ResolveLocalFile(ctx, "go.mod?view=1#L1-L5")
		if err != nil {
			t.Fatalf("ResolveLocalFile failed: %v", err)
		}
		if got != goModReal {
			t.Fatalf("got %q, want %q", got, goModReal)
		}
	})

	t.Run("file URL with percent-encoded spaces", func(t *testing.T) {
		encoded := "file://" + strings.ReplaceAll(spacedFile, " ", "%20") + "#L1"
		got, err := app.ResolveLocalFile(ctx, encoded)
		if err != nil {
			t.Fatalf("ResolveLocalFile(%q) failed: %v", encoded, err)
		}
		if got != spacedFileReal {
			t.Fatalf("got %q, want %q", got, spacedFileReal)
		}
	})

	t.Run("rejects out-of-root path", func(t *testing.T) {
		outside := "/etc/hosts"
		if _, err := os.Stat(outside); err != nil {
			t.Skipf("%s not available: %v", outside, err)
		}
		if _, err := app.ResolveLocalFile(ctx, outside); err == nil {
			t.Fatalf("expected error for out-of-root path %q", outside)
		}
		if _, err := app.ResolveLocalFile(ctx, "file://"+outside); err == nil {
			t.Fatalf("expected error for out-of-root file URL %q", outside)
		}
	})

	t.Run("rejects .env file", func(t *testing.T) {
		if _, err := app.ResolveLocalFile(ctx, ".env"); err == nil {
			t.Fatalf("expected error for .env")
		}
	})

	t.Run("rejects remote file URL host", func(t *testing.T) {
		if _, err := app.ResolveLocalFile(ctx, "file://evil.example"+goModPath); err == nil {
			t.Fatalf("expected error for non-localhost file URL host")
		}
	})

	t.Run("allows browser sandbox screenshots and blocks other ~/.kh files", func(t *testing.T) {
		fakeHome := t.TempDir()
		t.Setenv("HOME", fakeHome)
		t.Setenv("TMPDIR", filepath.Join(fakeHome, "tmp"))
		shotDir := filepath.Join(fakeHome, ".kh", "browser-sandbox", "session-1", "screenshots")
		if err := os.MkdirAll(shotDir, 0o755); err != nil {
			t.Fatalf("mkdir screenshots: %v", err)
		}
		shotFile := filepath.Join(shotDir, "page.png")
		if err := os.WriteFile(shotFile, []byte("png"), 0o644); err != nil {
			t.Fatalf("write screenshot: %v", err)
		}
		shotReal, err := filepath.EvalSymlinks(shotFile)
		if err != nil {
			t.Fatalf("eval symlinks screenshot: %v", err)
		}
		got, err := app.ResolveLocalFile(ctx, shotFile)
		if err != nil {
			t.Fatalf("expected browser sandbox screenshot to be allowed: %v", err)
		}
		if got != shotReal {
			t.Fatalf("got %q, want %q", got, shotReal)
		}

		configFile := filepath.Join(fakeHome, ".kh", "config.json")
		if err := os.WriteFile(configFile, []byte("{}"), 0o644); err != nil {
			t.Fatalf("write config.json: %v", err)
		}
		if _, err := app.ResolveLocalFile(ctx, configFile); err == nil {
			t.Fatalf("expected ~/.kh/config.json to be rejected")
		}
	})
}
