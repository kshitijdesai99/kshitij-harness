package test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"kh/internal/memory"
)

func TestStoreStats(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "memory.db")
	store, err := memory.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	repo := "github.com/example/repo"
	otherRepo := "github.com/example/other"

	// Active repo instruction (critical) + superseded version
	_, first, err := store.Add(ctx, memory.Note{
		Repo: repo, Kind: "instruction", Key: "build", Text: "run go test", Source: "you", Importance: memory.ImportanceCritical,
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.Add(ctx, memory.Note{
		Repo: repo, Kind: "instruction", Key: "build", Text: "run go test ./...", Source: "you", Importance: memory.ImportanceCritical,
	}, first.ID); err != nil {
		t.Fatal(err)
	}

	// Active global fact
	if _, _, err := store.Add(ctx, memory.Note{
		Repo: memory.Global, Kind: "fact", Key: "style", Text: "use active voice", Source: "pre-hook",
	}, 0); err != nil {
		t.Fatal(err)
	}

	// Active other-repo gotcha
	if _, _, err := store.Add(ctx, memory.Note{
		Repo: otherRepo, Kind: "gotcha", Key: "quirk", Text: "other repo quirk", Source: "post-hook",
	}, 0); err != nil {
		t.Fatal(err)
	}

	// Forgotten note
	if _, _, err := store.Add(ctx, memory.Note{
		Repo: repo, Kind: "decision", Key: "old-dec", Text: "deprecated", Source: "you",
	}, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Forget(ctx, repo, "old-dec", "tester", "you"); err != nil {
		t.Fatal(err)
	}

	// Expired note
	if _, _, err := store.Add(ctx, memory.Note{
		Repo: repo, Kind: "fact", Key: "temp", Text: "expires soon", Source: "you", ExpiresAt: time.Now().Add(-1 * time.Hour),
	}, 0); err != nil {
		t.Fatal(err)
	}

	stats, err := store.Stats(ctx, repo)
	if err != nil {
		t.Fatal(err)
	}
	if stats.DBBytes <= 0 {
		t.Fatalf("DBBytes = %d, want > 0", stats.DBBytes)
	}
	if stats.TotalNotes != 7 {
		t.Fatalf("TotalNotes = %d, want 7", stats.TotalNotes)
	}
	if stats.ActiveNotes != 3 {
		t.Fatalf("ActiveNotes = %d, want 3", stats.ActiveNotes)
	}
	if stats.SupersededNotes != 2 {
		t.Fatalf("SupersededNotes = %d, want 2", stats.SupersededNotes)
	}
	if stats.ForgottenNotes != 1 {
		t.Fatalf("ForgottenNotes = %d, want 1", stats.ForgottenNotes)
	}
	if stats.ExpiredNotes != 1 {
		t.Fatalf("ExpiredNotes = %d, want 1", stats.ExpiredNotes)
	}
	if stats.RepoActiveNotes != 1 || stats.GlobalActiveNotes != 1 || stats.OtherRepoActiveNotes != 1 {
		t.Fatalf("scope breakdown = repo:%d global:%d other:%d, want 1/1/1", stats.RepoActiveNotes, stats.GlobalActiveNotes, stats.OtherRepoActiveNotes)
	}
	if stats.CriticalNotes != 1 {
		t.Fatalf("CriticalNotes = %d, want 1", stats.CriticalNotes)
	}
	if stats.ByKind["instruction"] != 1 || stats.ByKind["fact"] != 1 || stats.ByKind["gotcha"] != 1 {
		t.Fatalf("ByKind = %+v", stats.ByKind)
	}
	if stats.BySource["you"] != 1 || stats.BySource["pre-hook"] != 1 || stats.BySource["post-hook"] != 1 {
		t.Fatalf("BySource = %+v", stats.BySource)
	}
	if stats.VectorEligibleNotes != 2 {
		t.Fatalf("VectorEligibleNotes = %d, want 2", stats.VectorEligibleNotes)
	}
}
