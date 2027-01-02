package main

import (
	"context"

	"kh/internal/hybrid"
	"kh/internal/provider"
	"kh/internal/session"
	"kh/internal/webui"
)

func (a *webApp) GetDiagnostics(ctx context.Context) webui.DiagnosticsPayload {
	a.mu.Lock()
	sess := a.session
	baseCfg := a.baseCfg
	workers := append([]webui.WorkerInfo(nil), a.workers...)
	a.mu.Unlock()

	live := 0
	for _, w := range workers {
		if w.State == "reserved" || w.State == "starting" || w.State == "running" || w.State == "idle" || w.State == "stopping" {
			live++
		}
	}
	out := webui.DiagnosticsPayload{
		Cwd:          a.cwd,
		WorkersLive:  live,
		WorkersTotal: len(workers),
		Connectors:   []webui.ConnectorView{},
	}

	// Providers from cached catalogs (non-blocking).
	a.catalogMu.Lock()
	cats := append([]provider.ProviderCatalog(nil), a.catalogs...)
	a.catalogMu.Unlock()
	if len(cats) > 0 {
		providers := make([]webui.ProviderStatusView, 0, len(cats))
		for _, cat := range cats {
			providers = append(providers, webui.ProviderStatusView{
				ID:          cat.ID,
				DisplayName: cat.DisplayName,
				Available:   cat.Available,
				ModelCount:  len(cat.Models),
				Error:       cat.Error,
			})
		}
		out.Providers = providers
	}

	// Non-mutating hybrid ONNX helper health check.
	hs := hybrid.Status(ctx)
	out.HybridStatus = &webui.HybridStatusView{
		Ready:          hs.Ready,
		RevisionMatch:  hs.RevisionMatch,
		VenvExists:     hs.VenvExists,
		CacheReady:     hs.CacheReady,
		EmbeddingModel: hs.EmbeddingModel,
		RerankerModel:  hs.RerankerModel,
		Endpoint:       hs.Endpoint,
		Error:          hs.Error,
	}

	// Durable memory store & vector cache stats.
	if a.db != nil {
		if ms, err := a.db.Stats(ctx, a.repoScope); err == nil {
			out.MemoryStats = &webui.MemoryStatsView{
				DBBytes:              ms.DBBytes,
				TotalNotes:           ms.TotalNotes,
				ActiveNotes:          ms.ActiveNotes,
				SupersededNotes:      ms.SupersededNotes,
				ForgottenNotes:       ms.ForgottenNotes,
				ExpiredNotes:         ms.ExpiredNotes,
				RepoActiveNotes:      ms.RepoActiveNotes,
				GlobalActiveNotes:    ms.GlobalActiveNotes,
				OtherRepoActiveNotes: ms.OtherRepoActiveNotes,
				CriticalNotes:        ms.CriticalNotes,
				ByKind:               ms.ByKind,
				BySource:             ms.BySource,
				ProceduresCount:      ms.ProceduresCount,
				ProcedureBytes:       ms.ProcedureBytes,
				VectorModel:          ms.VectorModel,
				VectorsCurrentModel:  ms.VectorsCurrentModel,
				VectorsStaleRows:     ms.VectorsStaleRows,
				VectorEligibleNotes:  ms.VectorEligibleNotes,
			}
		}
	}

	// Ecosystem capacity & average worker task timings.
	if a.eco != nil && a.eco.store != nil {
		if es, err := a.eco.store.Stats(ctx, a.eco.self.EcosystemID); err == nil {
			states := make(map[string]int, len(es.States))
			for k, v := range es.States {
				states[string(k)] = v
			}
			ecoView := &webui.EcosystemStatsView{
				MaxAgents: es.MaxAgents,
				Live:      es.Live,
				Available: es.Available,
				Managers:  es.Managers,
				Workers:   es.Workers,
				States:    states,
			}
			if timings, err := a.eco.store.AverageTaskTimings(ctx, a.eco.self.EcosystemID); err == nil {
				ecoView.TaskTimings = &webui.TaskTimingsView{
					StartupMs:      timings.StartupMS,
					ContextMs:      timings.ContextMS,
					ExecutionMs:    timings.ExecutionMS,
					ReportMs:       timings.ReportMS,
					CompletedTasks: timings.CompletedTasks,
				}
			}
			out.EcosystemStats = ecoView
		}
	}

	var activeSessionID string
	if sess != nil && sess.chat != nil {
		c := sess.chat
		activeSessionID = c.id
		out.SessionID = c.id
		out.Provider = c.backend
		out.Model, out.Effort = c.model.Use("", "")
		out.BootstrapAwareness = c.bootstrap.awareness()
		out.BootstrapSummary = c.bootstrap.summary()
		out.BootstrapWarning = c.bootstrap.warning()
		bd := c.bootstrap.breakdown()
		out.BootstrapStats = &bd
		if c.project != nil {
			out.ProjectSummary = c.project.Summary()
			out.ProjectWarnings = append([]string(nil), c.project.Warnings...)
			out.ProjectCommands = c.project.CommandNames()
		}
		for _, conn := range c.connectors {
			out.Connectors = append(out.Connectors, webui.ConnectorView{
				Name:      conn.Name,
				Status:    conn.Status,
				Tools:     append([]string(nil), conn.ToolNames...),
				Resources: conn.Resources,
				Prompts:   conn.Prompts,
				Services:  connectorServices(conn.ToolNames),
				Error:     conn.Error,
			})
		}
		out.MemoryBudgetBytes = c.budget.TotalChars
		out.LastMemoryBytes = c.lastMemoryBytes
		out.LastMemoryTrace = c.lastMemoryDiagnostic

		learnerModel := c.seen.MemoryModel
		if learnerModel == "" {
			learnerModel = baseCfg.MemoryModel
		}
		lStats := c.learn.Stats()
		out.LearnerStats = &webui.LearnerStatusView{
			Enabled:    c.learn != nil,
			Model:      learnerModel,
			QueueDepth: lStats.QueueDepth,
			QueueCap:   lStats.QueueCap,
		}

		sess.mu.Lock()
		out.LastStats = sess.lastStats
		recallTrace := sess.lastRecallTrace
		recallElapsedMs := sess.lastRecallElapsedMs
		sess.mu.Unlock()
		if recallTrace != nil {
			s := recallTrace.Search
			out.RecallStats = &webui.RecallStatsView{
				ElapsedMs:          recallElapsedMs,
				LoadedCount:        len(recallTrace.LoadedIDs),
				SkipReason:         s.SkipReason,
				CriticalConsidered: len(recallTrace.CriticalConsideredIDs),
				CriticalSelected:   len(recallTrace.CriticalSelectedIDs),
				CriticalPresent:    len(recallTrace.CriticalPresentIDs),
				CriticalOverflow:   len(recallTrace.CriticalOverflowIDs),
				LexicalAttempted:   s.LexicalAttempted,
				LexicalComplete:    s.LexicalComplete,
				LexicalTerms:       s.LexicalTerms,
				LexicalHits:        len(s.LexicalIDs),
				SemanticEnabled:    s.SemanticEnabled,
				SemanticAttempted:  s.SemanticAttempted,
				SemanticComplete:   s.SemanticComplete,
				SemanticFallback:   s.SemanticFallback,
				SemanticHits:       len(s.SemanticIDs),
				RerankEnabled:      s.RerankEnabled,
				RerankAttempted:    s.RerankAttempted,
				RerankComplete:     s.RerankComplete,
				RerankFallback:     s.RerankFallback,
				RerankCandidates:   s.RerankCandidates,
				RerankScored:       len(s.RerankScores),
				RerankRejected:     len(s.RejectedIDs),
				ProceduresSelected: len(recallTrace.ProcedureSelectedIDs),
				ProceduresLoaded:   len(recallTrace.ProcedureLoadedIDs),
				ProceduresOverflow: len(recallTrace.ProcedureOverflowIDs),
			}
		}
	}

	// Workspace and per-session archive analytics (read-only).
	wa := session.WorkspaceAnalytics(session.Folder(), activeSessionID)
	leaderboard := make([]webui.ToolMetricView, 0, len(wa.ToolLeaderboard))
	for _, tm := range wa.ToolLeaderboard {
		leaderboard = append(leaderboard, webui.ToolMetricView{
			Name:         tm.Name,
			Calls:        tm.Calls,
			Errors:       tm.Errors,
			AvgLatencyMs: tm.AvgLatencyMs,
		})
	}
	out.WorkspaceStats = &webui.WorkspaceStatsView{
		SessionsTotal:       wa.SessionsTotal,
		MainSessions:        wa.MainSessions,
		SubagentSessions:    wa.SubagentSessions,
		UserTurns:           wa.UserTurns,
		AttemptsTotal:       wa.AttemptsTotal,
		AttemptsCompleted:   wa.AttemptsCompleted,
		AttemptsFailed:      wa.AttemptsFailed,
		AttemptsInterrupted: wa.AttemptsInterrupted,
		RecordedTurns:       wa.RecordedTurns,
		TotalInTokens:       wa.TotalInTokens,
		TotalCachedTokens:   wa.TotalCachedTokens,
		TotalOutTokens:      wa.TotalOutTokens,
		TotalThinkTokens:    wa.TotalThinkTokens,
		AvgTTFTMs:           wa.AvgTTFTMs,
		AvgElapsedMs:        wa.AvgElapsedMs,
		HostedActions:       wa.HostedActions,
		ToolLeaderboard:     leaderboard,
	}
	if activeSessionID != "" {
		recent := make([]webui.TurnStatSummary, 0, len(wa.CurrentRecentTurns))
		for _, r := range wa.CurrentRecentTurns {
			recent = append(recent, webui.TurnStatSummary{
				Timestamp:     r.Timestamp,
				Provider:      r.Provider,
				Model:         r.Model,
				Effort:        r.Effort,
				InTokens:      r.InTokens,
				CachedTokens:  r.CachedTokens,
				OutTokens:     r.OutTokens,
				ThinkTokens:   r.ThinkTokens,
				ContextTokens: r.ContextTokens,
				WindowTokens:  r.WindowTokens,
				TTFTMs:        r.TTFTMs,
				ElapsedMs:     r.ElapsedMs,
				Attempts:      r.Attempts,
				Completed:     r.Completed,
			})
		}
		out.SessionStats = &webui.SessionStatsView{
			Turns:        wa.CurrentSessionTurns,
			InTokens:     wa.CurrentInTokens,
			CachedTokens: wa.CurrentCachedTokens,
			OutTokens:    wa.CurrentOutTokens,
			ThinkTokens:  wa.CurrentThinkTokens,
			AvgTTFTMs:    wa.CurrentAvgTTFTMs,
			AvgElapsedMs: wa.CurrentAvgElapsedMs,
			RecentTurns:  recent,
		}
	}

	return out
}
