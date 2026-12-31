package test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"kh/internal/provider"
	"kh/internal/session"
)

func TestWorkspaceAnalyticsAndTurnStats(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}

	mainID := "sess-main-1"
	subID := "sess-sub-1"

	mainState, err := session.EncodeWithIdentity("codex", []byte(`{"ok":true}`), session.NewIdentity("", "main"))
	if err != nil {
		t.Fatal(err)
	}
	if err := session.Save(mainID, mainState); err != nil {
		t.Fatal(err)
	}
	subState, err := session.EncodeWithIdentity("codex", []byte(`{"ok":true}`), session.NewIdentity("kh:root", "worker-1"))
	if err != nil {
		t.Fatal(err)
	}
	if err := session.Save(subID, subState); err != nil {
		t.Fatal(err)
	}

	arch, err := session.OpenArchive(mainID)
	if err != nil {
		t.Fatal(err)
	}
	if err := arch.Append(session.ArchiveRecord{Event: provider.Event{Type: "user_message", Text: "hello"}, Origin: "user"}); err != nil {
		t.Fatal(err)
	}
	if err := arch.Append(session.ArchiveRecord{Event: provider.Event{Type: "tool_call", CallID: "c1", Name: "bash"}}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(5 * time.Millisecond)
	if err := arch.Append(session.ArchiveRecord{Event: provider.Event{Type: "tool_result", CallID: "c1", IsError: false}}); err != nil {
		t.Fatal(err)
	}
	if err := arch.Append(session.ArchiveRecord{Event: provider.Event{Type: "tool_call", CallID: "c2", Name: "bash"}}); err != nil {
		t.Fatal(err)
	}
	if err := arch.Append(session.ArchiveRecord{Event: provider.Event{Type: "tool_result", CallID: "c2", IsError: true}}); err != nil {
		t.Fatal(err)
	}
	if err := arch.Append(session.ArchiveRecord{Event: provider.Event{Type: "hosted_action", Name: "web_search"}}); err != nil {
		t.Fatal(err)
	}
	if err := arch.Append(session.ArchiveRecord{Event: provider.Event{Type: "attempt_end", Status: "completed"}}); err != nil {
		t.Fatal(err)
	}
	if err := arch.Append(session.ArchiveRecord{Event: provider.Event{Type: "attempt_end", Status: "failed"}}); err != nil {
		t.Fatal(err)
	}
	// Write 12 turn_stats records to verify recent turns cap at 10.
	for i := 0; i < 12; i++ {
		if err := arch.AppendTurnStats(session.TurnStatsRecord{
			Provider:      "codex",
			Model:         "gpt-5",
			Effort:        "medium",
			InTokens:      100,
			CachedTokens:  20,
			OutTokens:     50,
			ThinkTokens:   10,
			ContextTokens: 200,
			WindowTokens:  128000,
			TTFTMs:        400,
			ElapsedMs:     1200,
			Attempts:      1,
			Completed:     1,
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := arch.Close(); err != nil {
		t.Fatal(err)
	}

	got := session.WorkspaceAnalytics(filepath.Join(session.Folder()), mainID)
	if got.SessionsTotal != 2 || got.MainSessions != 1 || got.SubagentSessions != 1 {
		t.Fatalf("sessions = %d (main=%d, sub=%d), want 2 (1, 1)", got.SessionsTotal, got.MainSessions, got.SubagentSessions)
	}
	if got.UserTurns != 1 {
		t.Fatalf("UserTurns = %d, want 1", got.UserTurns)
	}
	if got.AttemptsTotal != 2 || got.AttemptsCompleted != 1 || got.AttemptsFailed != 1 {
		t.Fatalf("attempts = %+v, want total=2 completed=1 failed=1", got)
	}
	if got.RecordedTurns != 12 || got.TotalInTokens != 1200 || got.TotalCachedTokens != 240 || got.TotalOutTokens != 600 || got.TotalThinkTokens != 120 {
		t.Fatalf("tokens/turns = %+v", got)
	}
	if got.AvgTTFTMs != 400 || got.AvgElapsedMs != 1200 {
		t.Fatalf("avg latency = ttft:%d elapsed:%d, want 400/1200", got.AvgTTFTMs, got.AvgElapsedMs)
	}
	if got.CurrentSessionTurns != 12 || len(got.CurrentRecentTurns) != 10 {
		t.Fatalf("current session turns=%d recent=%d, want 12/10", got.CurrentSessionTurns, len(got.CurrentRecentTurns))
	}
	if got.HostedActions != 1 {
		t.Fatalf("HostedActions = %d, want 1", got.HostedActions)
	}
	if len(got.ToolLeaderboard) != 1 || got.ToolLeaderboard[0].Name != "bash" || got.ToolLeaderboard[0].Calls != 2 || got.ToolLeaderboard[0].Errors != 1 {
		t.Fatalf("ToolLeaderboard = %+v", got.ToolLeaderboard)
	}
}

func TestWorkspaceAnalyticsNormalizesLegacyAntigravityTurnStats(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}

	sid := "sess-agy-legacy"
	arch, err := session.OpenArchive(sid)
	if err != nil {
		t.Fatal(err)
	}
	// Legacy pre-fix antigravity turn where InTokens stored uncached-only (< CachedTokens).
	if err := arch.AppendTurnStats(session.TurnStatsRecord{
		Provider:     "antigravity",
		Model:        "gemini-3-flash",
		InTokens:     200,
		CachedTokens: 800,
		OutTokens:    50,
	}); err != nil {
		t.Fatal(err)
	}
	// Post-fix antigravity turn where InTokens already includes CachedTokens.
	if err := arch.AppendTurnStats(session.TurnStatsRecord{
		Provider:     "antigravity",
		Model:        "gemini-3-flash",
		InTokens:     1000,
		CachedTokens: 800,
		OutTokens:    60,
	}); err != nil {
		t.Fatal(err)
	}
	if err := arch.Close(); err != nil {
		t.Fatal(err)
	}

	got := session.WorkspaceAnalytics(filepath.Join(session.Folder()), sid)
	if got.RecordedTurns != 2 {
		t.Fatalf("RecordedTurns = %d, want 2", got.RecordedTurns)
	}
	if got.TotalInTokens != 2000 || got.TotalCachedTokens != 1600 {
		t.Fatalf("TotalInTokens=%d TotalCachedTokens=%d, want 2000/1600", got.TotalInTokens, got.TotalCachedTokens)
	}
	if got.CurrentInTokens != 2000 || got.CurrentCachedTokens != 1600 {
		t.Fatalf("CurrentInTokens=%d CurrentCachedTokens=%d, want 2000/1600", got.CurrentInTokens, got.CurrentCachedTokens)
	}
	if len(got.CurrentRecentTurns) != 2 {
		t.Fatalf("len(CurrentRecentTurns) = %d, want 2", len(got.CurrentRecentTurns))
	}
	if got.CurrentRecentTurns[0].InTokens != 1000 || got.CurrentRecentTurns[0].CachedTokens != 800 {
		t.Fatalf("recent[0] = %+v, want InTokens=1000 CachedTokens=800", got.CurrentRecentTurns[0])
	}
	if got.CurrentRecentTurns[1].InTokens != 1000 || got.CurrentRecentTurns[1].CachedTokens != 800 {
		t.Fatalf("recent[1] = %+v, want InTokens=1000 CachedTokens=800", got.CurrentRecentTurns[1])
	}
}
