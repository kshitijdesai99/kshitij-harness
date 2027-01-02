package main

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"

	"kh/internal/backend"
	"kh/internal/config"
	"kh/internal/projectconfig"
	"kh/internal/provider"
	"kh/internal/session"
	"kh/internal/tools"
	"kh/internal/webui"
)

func (s *webChatSession) Snapshot() webui.StateSnapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	timeline := make([]webui.TimelineItem, len(s.timeline))
	copy(timeline, s.timeline)
	snap := webui.StateSnapshot{
		Cwd:              s.cwd,
		Repo:             s.repo,
		GitBranch:        s.gitBranch,
		Running:          s.running,
		Activity:         s.activity,
		Timeline:         timeline,
		PendingApprovals: make([]webui.ApprovalPrompt, 0, len(s.approvals)),
		LastStats:        s.lastStats,
		Workers:          []webui.WorkerInfo{},
	}
	for _, p := range s.approvals {
		snap.PendingApprovals = append(snap.PendingApprovals, p.prompt)
	}
	if s.chat != nil {
		snap.SessionID = s.chat.id
		snap.SessionTitle = s.sessionTitle
		snap.Provider = backend.Normalize(s.chat.backend)
		if mod, ok := backend.Get(snap.Provider); ok {
			snap.ProviderCapabilities = mod.Capabilities
		}
		snap.Model, snap.Effort = s.chat.model.Use("", "")
		if s.chat.policy != nil {
			snap.Auto = s.chat.policy.Auto()
		}
		snap.MemoryHybrid = s.chat.memoryActive
		snap.LastMemoryUsed = s.lastMemoryUsed
		snap.LastMemoryBytes = s.lastMemoryBytes
		snap.LastMemorySummary = s.lastMemorySummary
		if s.chat.project != nil {
			snap.ProjectCommands = s.chat.project.CommandNames()
		}
		snap.ActiveImports = sessionActiveImports(s.chat)
	}
	return snap
}

// sessionActiveImports uses the session's loaded foundation and successful
// hook grants/connections, not the current configuration's requested selections.
func sessionActiveImports(c *chat) *config.ProviderImports {
	imports := &config.ProviderImports{}
	if c.project != nil {
		imports.Plugins = append(imports.Plugins, c.project.Imported.Plugins...)
		imports.Skills = append(imports.Skills, c.project.Imported.Skills...)
		imports.Rules = append(imports.Rules, c.project.Imported.Rules...)
		for _, conn := range c.connectors {
			if conn.Status != "connected" {
				continue
			}
			for _, name := range c.project.Imported.MCP {
				if conn.Name == name {
					imports.MCP = append(imports.MCP, name)
					break
				}
			}
		}
	}
	if c.hooks != nil {
		addHook := func(h projectconfig.Hook) {
			event := h.Event
			if h.DeclaredEvent != "" {
				event = h.DeclaredEvent
			}
			imports.Hooks = append(imports.Hooks, h.Plugin+" ("+event+")")
		}
		for _, h := range c.hooks.trusted {
			if h.UserOptIn {
				addHook(h)
			}
		}
		for _, h := range c.hooks.codex {
			addHook(h)
		}
	}
	if len(imports.Plugins)+len(imports.Skills)+len(imports.Rules)+len(imports.Hooks)+len(imports.MCP) == 0 {
		return nil
	}
	return imports
}

func firstUserMessageFromArchive(id string) string {
	archivePath := filepath.Join(session.Folder(), id+".jsonl")
	f, err := os.Open(archivePath)
	if err != nil {
		return ""
	}
	defer f.Close()
	var found string
	_ = session.ReadArchive(f, func(rec session.ArchiveRecord) error {
		if rec.Type == "user_message" && strings.TrimSpace(rec.Text) != "" && found == "" {
			found = strings.TrimSpace(rec.Text)
			return io.EOF
		}
		return nil
	})
	return found
}

func (s *webChatSession) hydrateFromHistory(id string, p provider.Provider) {
	archivePath := filepath.Join(session.Folder(), id+".jsonl")
	if f, err := os.Open(archivePath); err == nil {
		defer f.Close()
		var records []session.ArchiveRecord
		if err := session.ReadArchive(f, func(rec session.ArchiveRecord) error {
			records = append(records, rec)
			return nil
		}); err == nil && len(records) > 0 {
			s.replayArchiveRecords(records)
			return
		}
	}
	// Fallback for legacy sessions without a JSONL event archive.
	p.Replay(&webReplayOutput{s: s})
}

func (s *webChatSession) replayArchiveRecords(records []session.ArchiveRecord) {
	// Identify failed/interrupted attempts so rolled-back partials are skipped.
	rolledBack := map[string]bool{}
	for _, r := range records {
		if r.Type == "attempt_end" && (r.Status == "failed" || r.Status == "interrupted") && r.AttemptID != "" {
			rolledBack[r.AttemptID] = true
		}
	}
	for _, r := range records {
		if r.AttemptID != "" && rolledBack[r.AttemptID] {
			continue
		}
		switch r.Type {
		case "user_message":
			if strings.HasPrefix(r.Text, "[from kh:") {
				continue
			}
			s.timeline = append(s.timeline, webui.TimelineItem{
				ID:          s.nextID("user"),
				Kind:        "user",
				LoadedSkill: r.LoadedSkill,
				Timestamp:   r.Timestamp,
				Text:        r.Text,
			})
		case "assistant_delta":
			kind := "assistant"
			if r.Phase == "commentary" {
				kind = "commentary"
			}
			idx := -1
			for i := len(s.timeline) - 1; i >= 0; i-- {
				if s.timeline[i].MessageID == r.MessageID && s.timeline[i].Kind == kind {
					idx = i
					break
				}
			}
			if idx == -1 {
				s.timeline = append(s.timeline, webui.TimelineItem{
					ID:        s.nextID(kind),
					Kind:      kind,
					Timestamp: r.Timestamp,
					MessageID: r.MessageID,
					Text:      r.Text,
					Status:    "completed",
				})
			} else {
				s.timeline[idx].Text += r.Text
			}
		case "assistant_end":
			for i := len(s.timeline) - 1; i >= 0; i-- {
				if s.timeline[i].MessageID == r.MessageID {
					s.timeline[i].Status = r.Status
					s.timeline[i].Streaming = false
					break
				}
			}
		case "tool_call":
			desc := strings.Join(tools.DescribeCall(r.Name, r.Input), "; ")
			s.timeline = append(s.timeline, webui.TimelineItem{
				ID:          s.nextID("tool"),
				Kind:        "tool",
				Timestamp:   r.Timestamp,
				CallID:      r.CallID,
				Name:        r.Name,
				Description: desc,
				Input:       append(json.RawMessage(nil), r.Input...),
				Status:      "done",
			})
		case "tool_result":
			for i := len(s.timeline) - 1; i >= 0; i-- {
				if s.timeline[i].Kind == "tool" && s.timeline[i].CallID == r.CallID {
					s.timeline[i].Output = r.Text
					s.timeline[i].IsError = r.IsError
					if r.IsError {
						s.timeline[i].Status = "error"
					} else {
						s.timeline[i].Status = "done"
					}
					if r.DurationMs > 0 {
						s.timeline[i].DurationMs = r.DurationMs
					} else if !s.timeline[i].Timestamp.IsZero() && !r.Timestamp.IsZero() {
						dur := r.Timestamp.Sub(s.timeline[i].Timestamp).Milliseconds()
						if dur < 0 {
							dur = 0
						}
						s.timeline[i].DurationMs = dur
					}
					break
				}
			}
		case "hosted_action":
			s.timeline = append(s.timeline, webui.TimelineItem{
				ID:        s.nextID("hosted"),
				Kind:      "hosted_action",
				Timestamp: r.Timestamp,
				Name:      r.Name,
				Text:      r.Text,
			})
		case "notice":
			if strings.TrimSpace(r.Text) != "" {
				s.timeline = append(s.timeline, webui.TimelineItem{
					ID:        s.nextID("notice"),
					Kind:      "notice",
					Timestamp: r.Timestamp,
					Text:      r.Text,
				})
			}
		}
	}
}

type webReplayOutput struct{ s *webChatSession }

func (w *webReplayOutput) Query(text string) {
	if strings.HasPrefix(text, "[from kh:") {
		return
	}
	w.s.timeline = append(w.s.timeline, webui.TimelineItem{ID: w.s.nextID("user"), Kind: "user", Text: text})
}

func (w *webReplayOutput) Reply(text string) {
	w.s.timeline = append(w.s.timeline, webui.TimelineItem{ID: w.s.nextID("assistant"), Kind: "assistant", Text: strings.TrimRight(text, "\n"), Status: "completed"})
}

func (w *webReplayOutput) Commentary(text string) {
	w.s.timeline = append(w.s.timeline, webui.TimelineItem{ID: w.s.nextID("commentary"), Kind: "commentary", Text: strings.TrimRight(text, "\n"), Status: "completed"})
}

func (w *webReplayOutput) Action(text string) {
	w.s.timeline = append(w.s.timeline, webui.TimelineItem{ID: w.s.nextID("action"), Kind: "action", Text: text})
}

func (w *webReplayOutput) Notice(text string) {
	w.s.timeline = append(w.s.timeline, webui.TimelineItem{ID: w.s.nextID("notice"), Kind: "notice", Text: text})
}
