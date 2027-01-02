package test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"kh/internal/memory"
)

func TestTopNRecallSummaryLifecycleAndNoStarvation(t *testing.T) {
	s, ctx := open(t), context.Background()

	// Add 5 notes of ~300 chars each plus a 2000-char repo summary.
	var notes []memory.Note
	for i, kind := range []string{"instruction", "gotcha", "fact", "decision", "instruction"} {
		notes = append(notes, add(t, s, memory.Note{
			Kind:       kind,
			Key:        fmt.Sprintf("topic-%d", i),
			Text:       fmt.Sprintf("build pipeline detail %d: %s", i, strings.Repeat("x", 260)),
			Importance: memory.ImportanceNormal,
		}))
	}
	snap, err := s.SourceSnapshot(ctx, repo)
	if err != nil {
		t.Fatal(err)
	}
	largeSummary := "Repo gist: " + strings.Repeat("s", 1989)
	if len(largeSummary) != 2000 {
		t.Fatalf("expected 2000 char summary, got %d", len(largeSummary))
	}
	sum, err := s.SaveSummary(ctx, memory.Note{
		Repo:   repo,
		Kind:   "summary",
		Key:    memory.SummaryKey,
		Text:   largeSummary,
		Source: "summary",
	}, snap.SummaryID, snap.Revision)
	if err != nil {
		t.Fatal(err)
	}

	b := memory.Budget{
		SummaryChars: 2000,
		MaxNotes:     5,
	}

	// Turn 1: summary + all 5 notes load without summary starving the notes.
	turn1, trace1, err := s.RecallWithTrace(ctx, repo, "build pipeline detail", map[int64]bool{}, b)
	if err != nil {
		t.Fatalf("turn 1 recall: %v", err)
	}
	if !strings.Contains(turn1, largeSummary) {
		t.Fatalf("turn 1 missing summary:\n%s", turn1)
	}
	for _, n := range notes {
		if !strings.Contains(turn1, n.Text) {
			t.Fatalf("turn 1 starved note #%d (%s)", n.ID, n.Key)
		}
	}
	if len(trace1.LoadedIDs) != 6 || trace1.LoadedIDs[0] != sum.ID {
		t.Fatalf("turn 1 LoadedIDs = %v, want summary #%d + 5 notes", trace1.LoadedIDs, sum.ID)
	}

	// Turn 2: seen contains turn 1's memory text -> summary and already-seen notes do NOT reload.
	seen := memory.SeenTexts([]string{turn1})
	turn2, trace2, err := s.RecallWithTrace(ctx, repo, "build pipeline detail", seen, b)
	if err != nil {
		t.Fatalf("turn 2 recall: %v", err)
	}
	if turn2 != "" || len(trace2.LoadedIDs) != 0 {
		t.Fatalf("turn 2 should not reload seen summary or notes: %q trace=%+v", turn2, trace2)
	}

	// After compaction: seen is empty -> summary and notes reload.
	compacted, trace3, err := s.RecallWithTrace(ctx, repo, "build pipeline detail", map[int64]bool{}, b)
	if err != nil {
		t.Fatalf("post-compaction recall: %v", err)
	}
	if !strings.Contains(compacted, largeSummary) || len(trace3.LoadedIDs) != 6 {
		t.Fatalf("post-compaction did not reload summary and notes: len=%d loaded=%v", len(compacted), trace3.LoadedIDs)
	}
}

func TestTopNRecallMixedKindsRankOrderAndSeenPagination(t *testing.T) {
	s, ctx := open(t), context.Background()

	// Create 7 notes across mixed kinds and normal/critical importance.
	// Use semantic rankings so exact rank order is deterministic across all 7.
	n1 := add(t, s, memory.Note{Kind: "gotcha", Key: "k1", Text: "alpha deploy step one", Importance: memory.ImportanceNormal})
	n2 := add(t, s, memory.Note{Kind: "fact", Key: "k2", Text: "alpha deploy step two", Importance: memory.ImportanceCritical})
	n3 := add(t, s, memory.Note{Kind: "decision", Key: "k3", Text: "alpha deploy step three", Importance: memory.ImportanceNormal})
	n4 := add(t, s, memory.Note{Kind: "instruction", Key: "k4", Text: "alpha deploy step four", Importance: memory.ImportanceNormal})
	n5 := add(t, s, memory.Note{Kind: "fact", Key: "k5", Text: "alpha deploy step five", Importance: memory.ImportanceNormal})
	n6 := add(t, s, memory.Note{Kind: "gotcha", Key: "k6", Text: "alpha deploy step six", Importance: memory.ImportanceCritical})
	n7 := add(t, s, memory.Note{Kind: "decision", Key: "k7", Text: "alpha deploy step seven", Importance: memory.ImportanceNormal})

	scoreByKey := map[string]float64{
		"k1": 0.95,
		"k2": 0.90,
		"k3": 0.85,
		"k4": 0.80,
		"k5": 0.75,
		"k6": 0.70,
		"k7": 0.65,
	}
	configureSemantic(t, s, &hybridTestEmbedder{fn: func(_ context.Context, texts []string) ([][]float32, error) {
		out := make([][]float32, len(texts))
		for i, text := range texts {
			if strings.HasPrefix(text, "query: ") || text == "alpha deploy" {
				out[i] = []float32{1, 0}
				continue
			}
			out[i] = []float32{0.5, 0.866}
		}
		return out, nil
	}})
	if err := s.ConfigureReranker(&fakeReranker{fn: func(_ context.Context, _ string, docs []memory.Note) ([]float64, error) {
		scores := make([]float64, len(docs))
		for i, doc := range docs {
			if sc, ok := scoreByKey[doc.Key]; ok {
				scores[i] = sc
			} else {
				scores[i] = 0.4
			}
		}
		return scores, nil
	}}, nil); err != nil {
		t.Fatal(err)
	}

	b := memory.Budget{SummaryChars: 10000, MaxNotes: 5}

	// Turn 1: loads top 5 in rank order [n1, n2, n3, n4, n5].
	turn1, trace1, err := s.RecallWithTrace(ctx, repo, "alpha deploy", map[int64]bool{}, b)
	if err != nil {
		t.Fatalf("turn 1: %v", err)
	}
	want1 := []int64{n1.ID, n2.ID, n3.ID, n4.ID, n5.ID}
	if len(trace1.LoadedIDs) != len(want1) {
		t.Fatalf("turn 1 LoadedIDs = %v, want %v", trace1.LoadedIDs, want1)
	}
	for i, id := range want1 {
		if trace1.LoadedIDs[i] != id {
			t.Fatalf("turn 1 rank order = %v, want %v", trace1.LoadedIDs, want1)
		}
	}
	if strings.Contains(turn1, n6.Text) || strings.Contains(turn1, n7.Text) {
		t.Fatalf("turn 1 loaded beyond top 5:\n%s", turn1)
	}

	// Turn 2: seen contains turn 1's 5 IDs -> skips them and loads next unseen [n6, n7].
	seen := memory.SeenTexts([]string{turn1})
	turn2, trace2, err := s.RecallWithTrace(ctx, repo, "alpha deploy", seen, b)
	if err != nil {
		t.Fatalf("turn 2: %v", err)
	}
	want2 := []int64{n6.ID, n7.ID}
	if len(trace2.LoadedIDs) != len(want2) {
		t.Fatalf("turn 2 LoadedIDs = %v, want %v\ntext:\n%s", trace2.LoadedIDs, want2, turn2)
	}
	for i, id := range want2 {
		if trace2.LoadedIDs[i] != id {
			t.Fatalf("turn 2 rank order = %v, want %v", trace2.LoadedIDs, want2)
		}
	}
	if !strings.Contains(turn2, n6.Text) || !strings.Contains(turn2, n7.Text) {
		t.Fatalf("turn 2 missing remaining notes:\n%s", turn2)
	}
}

func TestTopNRecallDeliversReplacementNotices(t *testing.T) {
	s, ctx := open(t), context.Background()
	orig := add(t, s, memory.Note{Kind: "instruction", Key: "build-cmd", Text: "Use make test."})
	b := memory.Budget{SummaryChars: 4000, MaxNotes: 5}

	turn1, _, err := s.RecallWithTrace(ctx, repo, "build", map[int64]bool{}, b)
	if err != nil || !strings.Contains(turn1, orig.Text) {
		t.Fatalf("turn 1: %q %v", turn1, err)
	}
	seen := memory.SeenTexts([]string{turn1})

	if _, _, err := s.Add(ctx, memory.Note{Repo: repo, Kind: "instruction", Key: "build-cmd", Text: "Use go test ./...", Source: "you"}, orig.ID); err != nil {
		t.Fatal(err)
	}
	turn2, trace2, err := s.RecallWithTrace(ctx, repo, "unrelated topic", seen, b)
	if err != nil || !strings.Contains(turn2, "(replaces earlier note): Use go test ./...") || len(trace2.LoadedIDs) != 1 {
		t.Fatalf("replacement notice missing: %q trace=%+v err=%v", turn2, trace2, err)
	}
}
