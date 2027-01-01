package projectconfig_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"kh/internal/pluginhooks"
	"kh/internal/projectconfig"
)

func TestCodexHomeHookTrustBoundary(t *testing.T) {
	home, root := fixture(t)
	const decl = `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"/bin/sh \"$HOME/.codex/hooks/finish.sh\""}]}]}}`
	write(t, root, ".codex/hooks.json", decl)
	if h, _ := projectconfig.CodexHomeHooks(); len(h) != 0 || len(load(t, root).Hooks) != 0 {
		t.Fatal("project supplied personal hooks")
	}
	write(t, home, ".codex/hooks.json", decl)
	script := write(t, home, ".codex/hooks/finish.sh", "touch ran")
	hooks, warnings := projectconfig.CodexHomeHooks()
	if len(hooks) != 1 || hooks[0].TrustID == "" || len(warnings) != 0 {
		t.Fatalf("hooks=%v warnings=%v", hooks, warnings)
	}
	write(t, home, ".codex/hooks/finish.sh", "touch changed")
	updated, _ := projectconfig.CodexHomeHooks()
	if len(updated) != 1 || hooks[0].TrustID == updated[0].TrustID {
		t.Fatal("script change did not invalidate trust")
	}
	r := (pluginhooks.Runner{}).Run(context.Background(), hooks, pluginhooks.Input{Event: "Stop", Cwd: root})
	if len(r.Diagnostics) != 1 {
		t.Fatalf("expected stale script diagnostic: %v", r)
	}
	if _, err := os.Stat(filepath.Join(root, "changed")); !os.IsNotExist(err) {
		t.Fatal("stale grant ran modified code")
	}
	if err := os.Remove(script); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(write(t, root, "other.sh", "touch ran"), script); err != nil {
		t.Fatal(err)
	}
	if h, _ := projectconfig.CodexHomeHooks(); len(h) != 0 {
		t.Fatal("accepted linked code")
	}
	write(t, home, ".codex/hooks.json", `{"Stop":[{"hooks":[{"type":"command","command":"touch ran"}]}]}`)
	if h, w := projectconfig.CodexHomeHooks(); len(h) != 0 || len(w) == 0 {
		t.Fatal("accepted arbitrary shell syntax")
	}
}
