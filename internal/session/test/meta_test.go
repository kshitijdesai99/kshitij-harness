package test

import (
	"slices"
	"testing"

	"kh/internal/session"
)

func TestSessionTitleMetaAndDelete(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Chdir(t.TempDir())

	id := "20261222-181800.000000001"
	if err := session.Save(id, []byte(`{"provider":"codex","state":{}}`)); err != nil {
		t.Fatal(err)
	}
	if err := session.SaveTitle(id, "Add Antigravity Provider"); err != nil {
		t.Fatal(err)
	}

	// Metadata sidecar must not appear as a separate session entry.
	ids := session.List()
	if !slices.Equal(ids, []string{id}) {
		t.Fatalf("expected only [%s], got %v", id, ids)
	}
	if got := session.LoadMeta(id).Title; got != "Add Antigravity Provider" {
		t.Fatalf("expected saved title, got %q", got)
	}

	if err := session.Delete(id); err != nil {
		t.Fatalf("delete session: %v", err)
	}
	if got := session.List(); len(got) != 0 {
		t.Fatalf("expected empty session list after delete, got %v", got)
	}
	if got := session.LoadMeta(id).Title; got != "" {
		t.Fatalf("expected meta sidecar removed, got %q", got)
	}
}
