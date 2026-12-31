package browser_test

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"kh/internal/browser"
)

func TestLiveBrowserNavigationClickAndScreenshot(t *testing.T) {
	if os.Getenv("KH_TEST_LIVE_BROWSER") != "1" {
		t.Skip("set KH_TEST_LIVE_BROWSER=1")
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<!doctype html>
<html>
<head><title>KH Live Browser Test</title></head>
<body>
  <input id="q" type="text" placeholder="Enter query">
  <button id="go" type="button" onclick="document.getElementById('out').textContent = document.getElementById('q').value">Go</button>
  <div id="out"></div>
</body>
</html>`))
	}))
	defer srv.Close()

	ctrl, err := browser.NewController(browser.Options{
		SandboxDir: t.TempDir(),
	})
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer func() {
		if err := ctrl.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if _, err := ctrl.Navigate(ctx, srv.URL); err != nil {
		t.Fatalf("Navigate(%s): %v", srv.URL, err)
	}
	if err := ctrl.Type(ctx, "#q", "kh-browser-ok", true); err != nil {
		t.Fatalf("Type: %v", err)
	}
	if err := ctrl.Click(ctx, "#go"); err != nil {
		t.Fatalf("Click: %v", err)
	}
	snap, err := ctrl.Snapshot(ctx)
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if !strings.Contains(snap.Text, "kh-browser-ok") {
		t.Fatalf("expected snapshot text to contain kh-browser-ok, got %q", snap.Text)
	}
	shot, err := ctrl.Screenshot(ctx, "verified", false)
	if err != nil {
		t.Fatalf("Screenshot: %v", err)
	}

	facts := ctrl.Facts()
	wantOrigin, err := browser.NormalizeOrigin(srv.URL)
	if err != nil {
		t.Fatalf("NormalizeOrigin: %v", err)
	}
	foundOrigin := false
	for _, o := range facts.VisitedOrigins {
		if o == wantOrigin {
			foundOrigin = true
			break
		}
	}
	if !foundOrigin {
		t.Fatalf("expected VisitedOrigins %v to contain %q", facts.VisitedOrigins, wantOrigin)
	}
	if facts.LatestScreenshot == "" {
		t.Fatalf("expected non-empty LatestScreenshot")
	}
	data, err := os.ReadFile(facts.LatestScreenshot)
	if err != nil {
		t.Fatalf("read screenshot %s: %v", facts.LatestScreenshot, err)
	}
	pngMagic := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}
	if len(data) <= len(pngMagic) || !bytes.HasPrefix(data, pngMagic) {
		t.Fatalf("screenshot %s is not a valid non-empty PNG (len=%d)", facts.LatestScreenshot, len(data))
	}

	t.Logf("Screenshot: path=%s bytes=%d (result path=%s)", facts.LatestScreenshot, len(data), shot.Path)
	t.Logf("VisitedOrigins: %v", facts.VisitedOrigins)
}
