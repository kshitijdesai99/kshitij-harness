package session

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// ToolMetric summarizes tool call volume, error count, and mean latency.
type ToolMetric struct {
	Name         string `json:"name"`
	Calls        int    `json:"calls"`
	Errors       int    `json:"errors"`
	AvgLatencyMs int64  `json:"avg_latency_ms"`
}

// WorkspaceStats aggregates read-only session, token, latency, and tool metrics
// across all saved snapshots and JSONL archives in a workspace session folder.
type WorkspaceStats struct {
	SessionsTotal       int `json:"sessions_total"`
	MainSessions        int `json:"main_sessions"`
	SubagentSessions    int `json:"subagent_sessions"`
	UserTurns           int `json:"user_turns"`
	AttemptsTotal       int `json:"attempts_total"`
	AttemptsCompleted   int `json:"attempts_completed"`
	AttemptsFailed      int `json:"attempts_failed"`
	AttemptsInterrupted int `json:"attempts_interrupted"`

	RecordedTurns     int   `json:"recorded_turns"`
	TotalInTokens     int   `json:"total_in_tokens"`
	TotalCachedTokens int   `json:"total_cached_tokens"`
	TotalOutTokens    int   `json:"total_out_tokens"`
	TotalThinkTokens  int   `json:"total_think_tokens"`
	AvgTTFTMs         int64 `json:"avg_ttft_ms"`
	AvgElapsedMs      int64 `json:"avg_elapsed_ms"`

	CurrentSessionTurns int               `json:"current_session_turns"`
	CurrentInTokens     int               `json:"current_in_tokens"`
	CurrentCachedTokens int               `json:"current_cached_tokens"`
	CurrentOutTokens    int               `json:"current_out_tokens"`
	CurrentThinkTokens  int               `json:"current_think_tokens"`
	CurrentAvgTTFTMs    int64             `json:"current_avg_ttft_ms"`
	CurrentAvgElapsedMs int64             `json:"current_avg_elapsed_ms"`
	CurrentRecentTurns  []TurnStatsRecord `json:"current_recent_turns,omitempty"`

	HostedActions   int          `json:"hosted_actions"`
	ToolLeaderboard []ToolMetric `json:"tool_leaderboard,omitempty"`
}

// WorkspaceAnalytics scans saved session snapshots (*.json) and event archives
// (*.jsonl) in folder (defaulting to Folder() when empty) in read-only mode.
// When currentSessionID is provided, it also computes per-session totals and
// retains up to 10 most recent turn_stats records for that session.
func WorkspaceAnalytics(folder string, currentSessionID ...string) WorkspaceStats {
	if folder == "" {
		folder = Folder()
	}
	var currentID string
	if len(currentSessionID) > 0 {
		currentID = currentSessionID[0]
	}

	var stats WorkspaceStats
	entries, err := os.ReadDir(folder)
	if err != nil {
		return stats
	}

	type toolAccum struct {
		calls        int
		errors       int
		latencySumMs int64
		latencyCount int64
	}
	tools := map[string]*toolAccum{}
	getTool := func(name string) *toolAccum {
		t, ok := tools[name]
		if !ok {
			t = &toolAccum{}
			tools[name] = t
		}
		return t
	}

	var ttftSum, ttftCount int64
	var elapsedSum, elapsedCount int64
	var curTTFTSum, curTTFTCount int64
	var curElapsedSum, curElapsedCount int64
	var recentTurns []TurnStatsRecord

	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		fullPath := filepath.Join(folder, name)

		if strings.HasSuffix(name, ".json") && !strings.HasSuffix(name, ".meta.json") {
			id := strings.TrimSuffix(name, ".json")
			if !validID.MatchString(id) {
				continue
			}
			stats.SessionsTotal++
			b, err := os.ReadFile(fullPath)
			if err == nil {
				if rec, err := Decode(b); err == nil && rec.Identity != nil && rec.Identity.Role == "subagent" {
					stats.SubagentSessions++
					continue
				}
			}
			stats.MainSessions++
			continue
		}

		if !strings.HasSuffix(name, ".jsonl") {
			continue
		}
		sid := strings.TrimSuffix(name, ".jsonl")
		if !validID.MatchString(sid) {
			continue
		}
		f, err := os.Open(fullPath)
		if err != nil {
			continue
		}

		type pendingCall struct {
			name string
			at   time.Time
		}
		callStarts := map[string]pendingCall{}
		_ = ReadArchive(f, func(rec ArchiveRecord) error {
			switch rec.Type {
			case "user_message":
				if rec.Origin != "peer" && !strings.HasPrefix(rec.Text, "[from kh:") {
					stats.UserTurns++
				}
			case "attempt_end":
				stats.AttemptsTotal++
				switch rec.Status {
				case "completed":
					stats.AttemptsCompleted++
				case "failed":
					stats.AttemptsFailed++
				case "interrupted":
					stats.AttemptsInterrupted++
				}
			case "tool_call":
				if rec.Name != "" {
					getTool(rec.Name).calls++
					if rec.CallID != "" {
						callStarts[rec.CallID] = pendingCall{name: rec.Name, at: rec.Timestamp}
					}
				}
			case "tool_result":
				if start, ok := callStarts[rec.CallID]; ok {
					delete(callStarts, rec.CallID)
					acc := getTool(start.name)
					if rec.IsError {
						acc.errors++
					}
					if !start.at.IsZero() && !rec.Timestamp.IsZero() {
						if d := rec.Timestamp.Sub(start.at).Milliseconds(); d >= 0 {
							acc.latencySumMs += d
							acc.latencyCount++
						}
					}
				} else if rec.IsError && rec.Name != "" {
					getTool(rec.Name).errors++
				}
			case "hosted_action":
				stats.HostedActions++
			case "turn_stats":
				if rec.TurnStats == nil {
					return nil
				}
				ts := *rec.TurnStats
				if ts.Timestamp.IsZero() {
					ts.Timestamp = rec.Timestamp
				}
				if ts.Provider == "antigravity" && ts.CachedTokens > ts.InTokens {
					ts.InTokens += ts.CachedTokens
				}
				stats.RecordedTurns++
				stats.TotalInTokens += ts.InTokens
				stats.TotalCachedTokens += ts.CachedTokens
				stats.TotalOutTokens += ts.OutTokens
				stats.TotalThinkTokens += ts.ThinkTokens
				if ts.TTFTMs > 0 {
					ttftSum += ts.TTFTMs
					ttftCount++
				}
				if ts.ElapsedMs > 0 {
					elapsedSum += ts.ElapsedMs
					elapsedCount++
				}
				if currentID != "" && sid == currentID {
					stats.CurrentSessionTurns++
					stats.CurrentInTokens += ts.InTokens
					stats.CurrentCachedTokens += ts.CachedTokens
					stats.CurrentOutTokens += ts.OutTokens
					stats.CurrentThinkTokens += ts.ThinkTokens
					if ts.TTFTMs > 0 {
						curTTFTSum += ts.TTFTMs
						curTTFTCount++
					}
					if ts.ElapsedMs > 0 {
						curElapsedSum += ts.ElapsedMs
						curElapsedCount++
					}
					recentTurns = append(recentTurns, ts)
				}
			}
			return nil
		})
		_ = f.Close()
	}

	if ttftCount > 0 {
		stats.AvgTTFTMs = ttftSum / ttftCount
	}
	if elapsedCount > 0 {
		stats.AvgElapsedMs = elapsedSum / elapsedCount
	}
	if curTTFTCount > 0 {
		stats.CurrentAvgTTFTMs = curTTFTSum / curTTFTCount
	}
	if curElapsedCount > 0 {
		stats.CurrentAvgElapsedMs = curElapsedSum / curElapsedCount
	}
	if len(recentTurns) > 10 {
		recentTurns = recentTurns[len(recentTurns)-10:]
	}
	stats.CurrentRecentTurns = recentTurns

	if len(tools) > 0 {
		board := make([]ToolMetric, 0, len(tools))
		for name, acc := range tools {
			var avgMs int64
			if acc.latencyCount > 0 {
				avgMs = acc.latencySumMs / acc.latencyCount
			}
			board = append(board, ToolMetric{
				Name:         name,
				Calls:        acc.calls,
				Errors:       acc.errors,
				AvgLatencyMs: avgMs,
			})
		}
		sort.Slice(board, func(i, j int) bool {
			if board[i].Calls != board[j].Calls {
				return board[i].Calls > board[j].Calls
			}
			return board[i].Name < board[j].Name
		})
		if len(board) > 15 {
			board = board[:15]
		}
		stats.ToolLeaderboard = board
	}

	return stats
}
