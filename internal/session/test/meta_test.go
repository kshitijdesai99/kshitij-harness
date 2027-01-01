package test

import (
	"slices"
	"testing"
	"time"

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

func TestSessionSaveTouchesUpdatedAtPreservingMeta(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Chdir(t.TempDir())

	id := "20270101-120000.000000001"
	if err := session.Save(id, []byte(`{"v":1}`)); err != nil {
		t.Fatal(err)
	}
	if err := session.SaveTitle(id, "Keep Title"); err != nil {
		t.Fatal(err)
	}
	if err := session.SaveParentSession(id, "parent-123"); err != nil {
		t.Fatal(err)
	}
	before := session.LoadMeta(id)
	if before.UpdatedAt.IsZero() {
		t.Fatal("expected initial UpdatedAt to be non-zero")
	}

	time.Sleep(5 * time.Millisecond)
	if err := session.Save(id, []byte(`{"v":2}`)); err != nil {
		t.Fatal(err)
	}
	after := session.LoadMeta(id)
	if after.Title != "Keep Title" {
		t.Fatalf("Title overwritten: got %q", after.Title)
	}
	if after.ParentSessionID != "parent-123" {
		t.Fatalf("ParentSessionID overwritten: got %q", after.ParentSessionID)
	}
	if !after.UpdatedAt.After(before.UpdatedAt) {
		t.Fatalf("UpdatedAt did not advance: before=%v after=%v", before.UpdatedAt, after.UpdatedAt)
	}
}
