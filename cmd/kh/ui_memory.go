package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"kh/internal/config"
	"kh/internal/memory"
	"kh/internal/webui"
)

func (a *webApp) GetMemory(ctx context.Context, scope, kind, query string) (webui.MemoryOverviewPayload, error) {
	cfg, _ := config.Load()
	sess := a.currentSession()

	repoNotes, _ := a.db.Current(ctx, a.repoScope, "")
	globalNotes, _ := a.db.Current(ctx, memory.Global, "")

	targetRepo := a.repoScope
	if strings.EqualFold(strings.TrimSpace(scope), "global") {
		targetRepo = memory.Global
	}

	var notes []memory.Note
	var err error
	q := strings.TrimSpace(query)
	if q != "" {
		notes, err = a.db.Search(ctx, targetRepo, strings.TrimSpace(kind), q, 100)
	} else {
		notes, err = a.db.Current(ctx, targetRepo, strings.TrimSpace(kind))
	}
	if err != nil {
		return webui.MemoryOverviewPayload{}, err
	}

	views := make([]webui.MemoryNoteView, 0, len(notes))
	for _, n := range notes {
		views = append(views, toMemoryNoteView(n))
	}

	payload := webui.MemoryOverviewPayload{
		RepoScope:         a.repoScope,
		DBPath:            memory.Path(),
		HybridConfigured:  cfg.HybridMemory(),
		LearningEnabled:   cfg.MemoryModel != "off",
		LearningModel:     cfg.MemoryModel,
		MemoryMaxNotes:    cfg.MemoryMaxNotes,
		SummaryMaxTokens:  cfg.SummaryMaxTokens,
		MemoryBudgetBytes: cfg.MemoryMaxTokens * 4,
		Notes:             views,
		RepoCount:         len(repoNotes),
		GlobalCount:       len(globalNotes),
	}
	if sess != nil && sess.chat != nil {
		payload.HybridActive = sess.chat.memoryActive
		payload.LastRecalledBytes = sess.chat.lastMemoryBytes
		payload.LastDiagnostic = sess.chat.lastMemoryDiagnostic
	}
	return payload, nil
}

func (a *webApp) AddMemory(ctx context.Context, req webui.AddMemoryRequest) (webui.MemoryNoteView, error) {
	repo := a.repoScope
	if strings.EqualFold(strings.TrimSpace(req.Scope), "global") {
		repo = memory.Global
	}
	kind := strings.TrimSpace(req.Kind)
	if kind == "" {
		kind = "instruction"
	}
	key := strings.TrimSpace(req.Key)
	text := strings.TrimSpace(req.Text)
	if key == "" || text == "" {
		return webui.MemoryNoteView{}, fmt.Errorf("key and text are required")
	}
	imp := strings.TrimSpace(req.Importance)
	if imp == "" {
		imp = "normal"
	}
	_, saved, err := a.db.Add(ctx, memory.Note{
		Repo:       repo,
		Kind:       kind,
		Key:        key,
		Text:       text,
		Owner:      a.owner,
		Source:     "you",
		Importance: imp,
		StatedAt:   time.Now().UTC(),
	}, memory.Any)
	if err != nil {
		return webui.MemoryNoteView{}, err
	}
	return toMemoryNoteView(saved), nil
}

func (a *webApp) ForgetMemory(ctx context.Context, req webui.ForgetMemoryRequest) error {
	repo := strings.TrimSpace(req.Repo)
	if repo == "" {
		repo = a.repoScope
	}
	key := strings.TrimSpace(req.Key)
	if key == "" {
		return fmt.Errorf("key is required")
	}
	ok, err := a.db.Forget(ctx, repo, key, a.owner, "you")
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("memory note %q not found", key)
	}
	return nil
}

func (a *webApp) SetMemoryImportance(ctx context.Context, id int64, importance string) (webui.MemoryNoteView, error) {
	updated, err := a.db.SetImportance(ctx, id, strings.TrimSpace(importance), false)
	if err != nil {
		return webui.MemoryNoteView{}, err
	}
	return toMemoryNoteView(updated), nil
}

func toMemoryNoteView(n memory.Note) webui.MemoryNoteView {
	return webui.MemoryNoteView{
		ID:             n.ID,
		Repo:           n.Repo,
		Kind:           n.Kind,
		Key:            n.Key,
		Text:           n.Text,
		Owner:          n.Owner,
		Source:         n.Source,
		Importance:     n.Importance,
		ContextSummary: n.ContextSummary,
		CreatedAt:      n.CreatedAt,
	}
}
