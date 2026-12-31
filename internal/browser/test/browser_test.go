package browser_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"kh/internal/browser"
)

func TestNormalizeOrigin(t *testing.T) {
	t.Parallel()

	valid := []struct {
		in   string
		want string
	}{
		{"http://example.com/path?a=1", "http://example.com"},
		{"HTTP://EXAMPLE.COM:80/foo", "http://example.com"},
		{"https://example.com:443/bar", "https://example.com"},
		{"https://example.com:8443/bar", "https://example.com:8443"},
		{"http://127.0.0.1:4820/app", "http://127.0.0.1:4820"},
		{"http://[::1]:8080/test", "http://[::1]:8080"},
		{"http://[::1]:80/test", "http://[::1]"},
	}

	for _, tc := range valid {
		got, err := browser.NormalizeOrigin(tc.in)
		if err != nil {
			t.Fatalf("NormalizeOrigin(%q) unexpected error: %v", tc.in, err)
		}
		if got != tc.want {
			t.Errorf("NormalizeOrigin(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	invalid := []string{
		"",
		"   ",
		"file:///etc/passwd",
		"javascript:alert(1)",
		"chrome://settings",
		"data:text/html,<h1>hi</h1>",
		"ftp://example.com/file",
		"http:///no-host",
	}

	for _, raw := range invalid {
		if got, err := browser.NormalizeOrigin(raw); err == nil {
			t.Errorf("NormalizeOrigin(%q) = %q, want error", raw, got)
		}
	}
}

func TestIsLoopbackOrigin(t *testing.T) {
	t.Parallel()

	loopback := []string{
		"http://127.0.0.1:4820",
		"http://localhost:3000",
		"https://localhost",
		"http://[::1]:8080",
	}
	for _, origin := range loopback {
		if !browser.IsLoopbackOrigin(origin) {
			t.Errorf("IsLoopbackOrigin(%q) = false, want true", origin)
		}
	}

	external := []string{
		"https://example.com",
		"http://192.168.1.10:8080",
		"file:///localhost/index.html",
		"",
	}
	for _, origin := range external {
		if browser.IsLoopbackOrigin(origin) {
			t.Errorf("IsLoopbackOrigin(%q) = true, want false", origin)
		}
	}
}

func TestOriginPolicy(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	t.Run("auto-allows loopback and pre-approved origins", func(t *testing.T) {
		policy := browser.NewOriginPolicy([]string{"https://docs.example.com/guide"}, nil)

		origin, err := policy.Check(ctx, "http://127.0.0.1:4820/dashboard")
		if err != nil {
			t.Fatalf("loopback check failed: %v", err)
		}
		if origin != "http://127.0.0.1:4820" {
			t.Fatalf("got origin %q, want http://127.0.0.1:4820", origin)
		}

		origin, err = policy.Check(ctx, "https://docs.example.com/other")
		if err != nil {
			t.Fatalf("pre-approved check failed: %v", err)
		}
		if origin != "https://docs.example.com" {
			t.Fatalf("got origin %q, want https://docs.example.com", origin)
		}
	})

	t.Run("blocks unapproved external origin and records it", func(t *testing.T) {
		policy := browser.NewOriginPolicy(nil, nil)

		_, err := policy.Check(ctx, "https://unapproved.example.com/page")
		if err == nil {
			t.Fatal("expected error for unapproved origin, got nil")
		}
		if !strings.Contains(err.Error(), "ORIGIN_APPROVAL_REQUIRED: https://unapproved.example.com") {
			t.Fatalf("unexpected error: %v", err)
		}

		blocked := policy.BlockedOrigins()
		if !slices.Equal(blocked, []string{"https://unapproved.example.com"}) {
			t.Fatalf("BlockedOrigins() = %v, want [https://unapproved.example.com]", blocked)
		}
	})

	t.Run("prompts via ApproveOrigin callback", func(t *testing.T) {
		var prompted []string
		policy := browser.NewOriginPolicy(nil, func(_ context.Context, origin string) (bool, error) {
			prompted = append(prompted, origin)
			return origin == "https://approved.example.com", nil
		})

		origin, err := policy.Check(ctx, "https://approved.example.com/home")
		if err != nil {
			t.Fatalf("approved callback failed: %v", err)
		}
		if origin != "https://approved.example.com" {
			t.Fatalf("got origin %q, want https://approved.example.com", origin)
		}

		// Second check should hit cached approved set without re-prompting.
		if _, err := policy.Check(ctx, "https://approved.example.com/next"); err != nil {
			t.Fatalf("cached approved check failed: %v", err)
		}
		if len(prompted) != 1 {
			t.Fatalf("expected 1 prompt for cached origin, got %d (%v)", len(prompted), prompted)
		}

		// Denied origin should fail and be recorded in BlockedOrigins.
		_, err = policy.Check(ctx, "https://denied.example.com/secret")
		if err == nil || !strings.Contains(err.Error(), "ORIGIN_APPROVAL_REQUIRED: https://denied.example.com") {
			t.Fatalf("expected ORIGIN_APPROVAL_REQUIRED for denied origin, got: %v", err)
		}
		if blocked := policy.BlockedOrigins(); !slices.Equal(blocked, []string{"https://denied.example.com"}) {
			t.Fatalf("BlockedOrigins() = %v, want [https://denied.example.com]", blocked)
		}
	})
}

func TestSandboxPath(t *testing.T) {
	t.Parallel()

	sandbox := t.TempDir()

	got, err := browser.SandboxPath(sandbox, "screenshots", "step-1-home.png")
	if err != nil {
		t.Fatalf("SandboxPath valid filename failed: %v", err)
	}
	want := filepath.Join(sandbox, "screenshots", "step-1-home.png")
	if got != want {
		t.Fatalf("SandboxPath = %q, want %q", got, want)
	}

	rejected := []string{
		"../escape.png",
		"../../escape.png",
		"/tmp/escape.png",
		"",
		".",
		"..",
	}
	for _, name := range rejected {
		if path, err := browser.SandboxPath(sandbox, "screenshots", name); err == nil {
			t.Errorf("SandboxPath(%q) = %q, want error", name, path)
		}
	}

	// Reject symlinks escaping the sandbox directory.
	outside := t.TempDir()
	screenshotsDir := filepath.Join(sandbox, "screenshots")
	if err := os.MkdirAll(screenshotsDir, 0o755); err != nil {
		t.Fatalf("mkdir screenshots: %v", err)
	}
	linkPath := filepath.Join(screenshotsDir, "escape-link")
	if err := os.Symlink(outside, linkPath); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	if path, err := browser.SandboxPath(sandbox, "screenshots", "escape-link/leak.png"); err == nil {
		t.Errorf("SandboxPath via escaping symlink = %q, want error", path)
	}
}

func TestFindBrowserBinary(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	execPath := filepath.Join(dir, "fake-browser")
	if err := os.WriteFile(execPath, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatalf("write fake browser: %v", err)
	}

	got, err := browser.FindBrowserBinary(execPath)
	if err != nil {
		t.Fatalf("FindBrowserBinary(%q) unexpected error: %v", execPath, err)
	}
	if got != execPath {
		t.Fatalf("FindBrowserBinary = %q, want %q", got, execPath)
	}

	nonExec := filepath.Join(dir, "not-exec")
	if err := os.WriteFile(nonExec, []byte("plain"), 0o644); err != nil {
		t.Fatalf("write non-exec: %v", err)
	}
	if _, err := browser.FindBrowserBinary(nonExec); err == nil {
		t.Errorf("FindBrowserBinary(%q) succeeded for non-executable file, want error", nonExec)
	}

	if _, err := browser.FindBrowserBinary(filepath.Join(dir, "missing-browser")); err == nil {
		t.Error("FindBrowserBinary succeeded for missing override, want error")
	}
}

func TestControllerPolicyBeforeLaunchAndClose(t *testing.T) {
	t.Parallel()

	sandbox := t.TempDir()
	ctrl, err := browser.NewController(browser.Options{
		SandboxDir: sandbox,
		BinaryPath: filepath.Join(sandbox, "does-not-exist"),
	})
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}

	// Navigating to an unapproved origin should fail on policy before attempting to launch the browser.
	_, err = ctrl.Navigate(context.Background(), "https://blocked.example.com")
	if err == nil || !strings.Contains(err.Error(), "ORIGIN_APPROVAL_REQUIRED: https://blocked.example.com") {
		t.Fatalf("expected ORIGIN_APPROVAL_REQUIRED, got: %v", err)
	}

	facts := ctrl.Facts()
	if !slices.Equal(facts.BlockedOrigins, []string{"https://blocked.example.com"}) {
		t.Fatalf("Facts().BlockedOrigins = %v, want [https://blocked.example.com]", facts.BlockedOrigins)
	}

	// Close must be idempotent even when the browser was never started.
	if err := ctrl.Close(); err != nil {
		t.Fatalf("first Close: %v", err)
	}
	if err := ctrl.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
}

func TestResolveWebSocketURL(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	t.Run("ws passthrough", func(t *testing.T) {
		raw := "ws://127.0.0.1:9222/devtools/browser/abc"
		got, err := browser.ResolveWebSocketURL(ctx, raw)
		if err != nil {
			t.Fatalf("ResolveWebSocketURL(%q) error: %v", raw, err)
		}
		if got != raw {
			t.Fatalf("got %q, want %q", got, raw)
		}
	})

	t.Run("http json/version lookup", func(t *testing.T) {
		const want = "ws://127.0.0.1:9222/devtools/browser/mock-id"
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/json/version" {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"webSocketDebuggerUrl":"` + want + `"}`))
		}))
		defer srv.Close()

		got, err := browser.ResolveWebSocketURL(ctx, srv.URL)
		if err != nil {
			t.Fatalf("ResolveWebSocketURL(%q) error: %v", srv.URL, err)
		}
		if got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	})

	t.Run("unreachable endpoint returns error", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
		addr := srv.URL
		srv.Close()

		if got, err := browser.ResolveWebSocketURL(ctx, addr); err == nil {
			t.Fatalf("expected error for unreachable endpoint, got %q", got)
		}
	})
}

func TestCreateSharedTab(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	t.Run("PUT json/new returns target id", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPut || r.URL.Path != "/json/new" || r.URL.RawQuery != "about:blank" {
				http.Error(w, "unexpected request", http.StatusBadRequest)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"TAB123"}`))
		}))
		defer srv.Close()

		got, err := browser.CreateSharedTab(ctx, srv.URL)
		if err != nil {
			t.Fatalf("CreateSharedTab error: %v", err)
		}
		if string(got) != "TAB123" {
			t.Fatalf("got %q, want TAB123", got)
		}
	})

	t.Run("falls back to GET when PUT returns 405", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodPut {
				http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
				return
			}
			if r.Method != http.MethodGet || r.URL.Path != "/json/new" || r.URL.RawQuery != "about:blank" {
				http.Error(w, "unexpected request", http.StatusBadRequest)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"TAB456"}`))
		}))
		defer srv.Close()

		got, err := browser.CreateSharedTab(ctx, srv.URL)
		if err != nil {
			t.Fatalf("CreateSharedTab fallback error: %v", err)
		}
		if string(got) != "TAB456" {
			t.Fatalf("got %q, want TAB456", got)
		}
	})
}
