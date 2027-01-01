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
)

func TestCodexHomeLifecycleCLI(t *testing.T) {
	home, cwd := t.TempDir(), t.TempDir()
	binary := filepath.Join(t.TempDir(), "kh")
	build := exec.Command("go", "build", "-o", binary, "./cmd/kh")
	build.Dir = "../../.."
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %s %v", out, err)
	}
	projectCLIWrite(t, filepath.Join(home, ".kh", "config.json"), `{"auto":true,"memory_model":"off","memory_hybrid":false,"web_search":false,"providers":{"openai":{"imports":{"hooks":["codex-home"]}}}}`)
	// Simulate the assistant staging a change during each turn.
	proxy, requests := projectCLIProxyScript(t, home, func(step int) *projectCLICall {
		paths, _ := filepath.Glob(filepath.Join(home, "kh-*"))
		if len(paths) == 1 && step < 2 {
			if err := os.WriteFile(filepath.Join(paths[0], "updates.json"), []byte([]string{"startup", "resume"}[step]), 0600); err != nil {
				t.Error(err)
			}
		}
		return nil
	})
	ca := projectCLIProxyCA(home, proxy)
	run := func(args ...string) string {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		c := exec.CommandContext(ctx, binary, args...)
		c.Dir = cwd
		c.Stdin = strings.NewReader("")
		c.Env = append(os.Environ(), "HOME="+home, "TMPDIR="+home, "KH_AUTO_REBUILD=0", "KH_PARENT=", "KH_AGENT=", "KH_PROVIDER=codex", "TMUX=", "TMUX_PANE=", "HTTPS_PROXY="+proxy, "HTTP_PROXY="+proxy, "ALL_PROXY=", "NO_PROXY=", "SSL_CERT_FILE="+ca, "SSL_CERT_DIR="+filepath.Dir(ca), "GODEBUG=x509sslcertoverrideplatform=1")
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("kh %v: %s %v", args, out, err)
		}
		return string(out)
	}
	// A home hook returns personal context and maintains state by session ID.
	if _, err := os.Stat("/usr/bin/python3"); err != nil {
		t.Skip("needs /usr/bin/python3")
	}
	events := map[string]any{}
	for _, event := range []string{"SessionStart", "UserPromptSubmit", "Stop"} {
		events[event] = []any{map[string]any{"hooks": []any{map[string]string{"type": "command", "command": `/usr/bin/python3 -I "$HOME/.codex/hooks/personal.py"`}}}}
	}
	config, _ := json.Marshal(map[string]any{"hooks": events})
	projectCLIWrite(t, filepath.Join(home, ".codex", "hooks.json"), string(config))
	projectCLIWrite(t, filepath.Join(home, ".codex", "hooks", "personal.py"), `import json, pathlib, re, sys
e=json.load(sys.stdin)
assert re.fullmatch(r"kh-[a-zA-Z0-9-]{1,95}", e["session_id"])
folder=pathlib.Path.home()/e["session_id"]
folder.mkdir(exist_ok=True)
event=e["hook_event_name"]
if event=="Stop":
    (folder/"updates.json").replace(folder/"merged.json")
elif event=="UserPromptSubmit":
    assert e["prompt"]=="actual human"
    print(json.dumps({"hookSpecificOutput":{"additionalContext":"personal-submit"}}))
else:
    print(json.dumps({"hookSpecificOutput":{"additionalContext":"personal-"+e["source"]}}))
`)
	sessionDirs := func() []string {
		paths, err := filepath.Glob(filepath.Join(home, "kh-*"))
		if err != nil {
			t.Fatal(err)
		}
		return paths
	}
	listed := run("plugins", "list")
	if !strings.Contains(listed, "codex-home") || !strings.Contains(listed, "trusted=false") || len(sessionDirs()) != 0 {
		t.Fatal(listed)
	}
	run("plugins", "trust", strings.Fields(listed)[0])
	for i, source := range []string{"startup", "resume"} {
		args := []string{"-p", "actual human"}
		if i == 1 {
			args = append([]string{"-r"}, args...)
		}
		out := run(args...)
		if strings.Contains(out, "hook command failed") {
			t.Fatal(out)
		}
		select {
		case request := <-requests:
			body, _ := json.Marshal(request.Input)
			if !strings.Contains(string(body), "personal-"+source) || !strings.Contains(string(body), "personal-submit") {
				t.Fatalf("missing %s context: %s", source, body)
			}
		case <-time.After(time.Second):
			t.Fatal("missing provider request")
		}
		if len(sessionDirs()) != 1 {
			t.Fatal("workspace not reused", sessionDirs())
		}
		folder := sessionDirs()[0]
		data, err := os.ReadFile(filepath.Join(folder, "merged.json"))
		if err != nil || string(data) != source {
			t.Fatalf("Stop: %s %v", data, err)
		}
	}
	if _, err := os.Stat(filepath.Join(home, ".claude", "projects")); !os.IsNotExist(err) {
		t.Fatal("home hooks created Claude transcript")
	}
}
