package test

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kh/internal/config"
	"kh/internal/session"
	"kh/internal/webui"
)

func TestWebUIResumeSettings(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "kh")
	build := exec.Command("go", "build", "-o", binary, "./cmd/kh")
	build.Dir = "../../.."
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %s: %v", out, err)
	}
	isolateCLIFixture(t)
	for id, provider := range map[string]string{"first": "codex", "second": "codex", "other": "antigravity"} {
		data, err := session.Encode(provider, []byte(`{"model":"saved-low","effort":"low"}`))
		if err != nil {
			t.Fatal(err)
		}
		if err := session.Save(id, data); err != nil {
			t.Fatal(err)
		}
	}

	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, "-model", "startup", "-effort", "low", "ui", "-s", "first", "-addr", "127.0.0.1:0", "-no-open")
	cmd.Env = append(os.Environ(), "KH_AUTO_REBUILD=0", "KH_PROVIDER=codex", "KH_PARENT=", "KH_AGENT=", "PATH=")
	cmd.Stdin = strings.NewReader("")
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = cmd.Process.Signal(os.Interrupt)
		_ = cmd.Wait()
	}()
	var url string
	lines := bufio.NewScanner(stderr)
	for lines.Scan() {
		if _, err := fmt.Sscanf(lines.Text(), "kh UI listening at %s", &url); err == nil {
			break
		}
		t.Log(lines.Text())
	}
	if url == "" {
		t.Fatal("UI failed to start")
	}

	check := func(path, body, provider, model, effort string) {
		t.Helper()
		method := http.MethodPost
		if body == "" {
			method = http.MethodGet
		}
		req, err := http.NewRequestWithContext(ctx, method, url+"/api/"+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var snap webui.StateSnapshot
		if err := json.NewDecoder(resp.Body).Decode(&snap); err != nil || resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: %s: %v", path, resp.Status, err)
		}
		if snap.Provider != provider || snap.Model != model || snap.Effort != effort {
			t.Fatalf("%s %s: got %s/%s/%s, want %s/%s/%s", path, body, snap.Provider, snap.Model, snap.Effort, provider, model, effort)
		}
	}
	check("state", "", "codex", "startup", "low")
	check("settings", `{"model":"chosen","effort":"high"}`, "codex", "chosen", "high")
	check("sessions/resume", `{"id":"second"}`, "codex", "chosen", "high")
	check("sessions/resume", `{"id":"other"}`, "antigravity", "saved-low", "low")
	check("sessions/resume", `{"id":"first"}`, "codex", "chosen", "high")
	check("state", "", "codex", "chosen", "high")
	check("settings", `{"effort":"medium"}`, "codex", "chosen", "medium")
	check("sessions/resume", `{"id":"second"}`, "codex", "chosen", "medium")
	check("settings", `{"model":"revised"}`, "codex", "revised", "medium")
	check("sessions/resume", `{"id":"first"}`, "codex", "revised", "medium")

	// Another open chat can change the shared preferences.
	cfg := config.Defaults
	cfg.Provider, cfg.Model, cfg.Effort = "antigravity", "updated-high", "high"
	if err := config.Save(cfg); err != nil {
		t.Fatal(err)
	}
	check("sessions/resume", `{"id":"other"}`, "antigravity", "updated-high", "high")
	check("sessions/resume", `{"id":"first"}`, "codex", "revised", "medium")
	check("settings", `{"effort":"low"}`, "codex", "revised", "low")
	check("sessions/new", `{}`, "codex", "revised", "low")
	cfg, err = config.Load()
	if err != nil || cfg.Provider != "codex" || cfg.Model != "revised" || cfg.Effort != "low" {
		t.Fatalf("saved selection: %s/%s/%s, %v", cfg.Provider, cfg.Model, cfg.Effort, err)
	}
}
