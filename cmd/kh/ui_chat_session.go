package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"kh/internal/backend"
	"kh/internal/config"
	"kh/internal/image"
	"kh/internal/memory"
	"kh/internal/provider"
	"kh/internal/session"
	"kh/internal/tools"
	"kh/internal/webui"
)

// webChatSession adapts kh's chat engine to the SSE web frontend.
type webChatSession struct {
	broker             *webui.Broker
	chat               *chat
	closeMCP           func()
	baseTools          []tools.Tool
	exposedTools       []tools.Tool
	chatConfig         config.Config
	hostedWebSlot      *provider.OnDemandWebSearch
	imageGenSlot       *provider.ImageGenerator
	onFirstUserMessage func(sessionID, text string)
	onTurnFinished     func()

	cwd       string
	repo      string
	gitBranch string

	lines   chan string
	outPipe *webLineWriter
	errPipe *webLineWriter

	mu                  sync.Mutex
	closed              bool
	running             bool
	activity            string
	sessionTitle        string
	titleRequested      bool
	lastMemoryUsed      bool
	lastMemoryBytes     int
	lastMemorySummary   string
	lastRecallTrace     *memory.RecallTrace
	lastRecallElapsedMs int64
	turnCancel          context.CancelFunc
	turnDone            chan struct{}
	pendingNotes        []string
	timeline            []webui.TimelineItem
	attemptItems        map[string][]string // attemptID -> item IDs for clean rollback marking
	activeAttemptID     string
	pendingImagePreview string
	lastStats           *webui.TurnStats
	held                []string
	approvals           map[string]*pendingApproval
	approvalLock        chan struct{}
	seq                 int64
}

type pendingApproval struct {
	prompt webui.ApprovalPrompt
	ch     chan webui.ApprovalDecisionRequest
}

func newWebChatSession(broker *webui.Broker) *webChatSession {
	ws := &webChatSession{
		broker:       broker,
		lines:        make(chan string, 32),
		attemptItems: make(map[string][]string),
		approvals:    make(map[string]*pendingApproval),
		approvalLock: make(chan struct{}, 1),
	}
	ws.approvalLock <- struct{}{}
	ws.outPipe = &webLineWriter{emit: func(line string) { ws.Notice(line) }}
	ws.errPipe = &webLineWriter{emit: func(line string) { ws.Warning(line) }}
	return ws
}

func (s *webChatSession) Close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	s.pendingNotes = nil
	cancel := s.turnCancel
	done := s.turnDone
	s.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if done != nil {
		<-done
	}
	if s.chat != nil {
		if s.chat.hooks != nil {
			s.chat.hooks.end()
		}
		if s.chat.learn != nil {
			s.chat.learn.Close(5 * time.Second)
		}
		if s.chat.archive != nil {
			_ = s.chat.archive.Close()
		}
	}
	if s.closeMCP != nil {
		s.closeMCP()
	}
}

func (s *webChatSession) nextID(prefix string) string {
	s.seq++
	return fmt.Sprintf("%s-%d", prefix, s.seq)
}

func (s *webChatSession) IsRunning() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running
}

func (s *webChatSession) activeTurnDone() <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.running {
		return nil
	}
	return s.turnDone
}

func (s *webChatSession) Submit(req webui.SendMessageRequest) error {
	text := strings.TrimSpace(req.Text)

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return fmt.Errorf("session closed")
	}
	if s.running {
		s.mu.Unlock()
		if req.ImageDataURL != "" {
			return fmt.Errorf("wait for the active turn to finish before attaching an image")
		}
		if text == "" {
			return fmt.Errorf("steering text cannot be empty")
		}
		select {
		case s.lines <- text:
			return nil
		default:
			return fmt.Errorf("steering queue is full")
		}
	}

	var validatedImage string
	if req.ImageDataURL != "" {
		s.mu.Unlock()
		var err error
		validatedImage, err = validateDataURLImage(req.ImageDataURL)
		if err != nil {
			return err
		}
		s.mu.Lock()
		if s.running || s.closed {
			s.mu.Unlock()
			return fmt.Errorf("session became busy")
		}
	}

	singleLine := !strings.ContainsAny(text, "\r\n") && validatedImage == ""
	if singleLine && strings.HasPrefix(text, "/") && (s.chat.project == nil || !s.chat.project.HasCommand(text)) {
		s.mu.Unlock()
		s.chat.command(context.Background(), text)
		_ = s.chat.snapshotFork()
		s.broker.Publish(webui.Event{Type: "state", Data: s.Snapshot()})
		return nil
	}

	if validatedImage != "" {
		attacher, ok := s.chat.model.(provider.ImageAttacher)
		if !ok {
			s.mu.Unlock()
			return fmt.Errorf("this provider does not support images")
		}
		attacher.AttachImage(validatedImage)
		s.pendingImagePreview = validatedImage
		if text == "" {
			text = "Describe this image."
		}
	}

	// Drain any leftover stale steering messages before starting a new turn.
	for {
		select {
		case <-s.lines:
		default:
			goto ready
		}
	}
ready:
	var triggerTitleText string
	var triggerSessionID string
	if !s.titleRequested && text != "" && !strings.HasPrefix(text, "/") && s.chat != nil {
		s.titleRequested = true
		triggerTitleText = text
		triggerSessionID = s.chat.id
	}
	s.startTurnLocked("working", func(turnCtx context.Context) {
		if err := s.chat.turn(turnCtx, text); err != nil {
			s.appendError(err.Error())
		}
	})
	s.mu.Unlock()

	s.publishStatus()
	if triggerTitleText != "" && s.onFirstUserMessage != nil {
		s.onFirstUserMessage(triggerSessionID, triggerTitleText)
	}
	return nil
}

// SwitchProvider swaps the underlying provider adapter in-place without
// starting a new session, carrying over prior conversation context to the new model.
func (s *webChatSession) SwitchProvider(targetProvider, targetModel, targetEffort string, auto *bool) error {
	s.mu.Lock()
	if s.closed || s.running {
		s.mu.Unlock()
		return fmt.Errorf("cannot switch providers while a turn is running")
	}
	if s.chat == nil {
		s.mu.Unlock()
		return fmt.Errorf("no active chat")
	}
	timelineCopy := append([]webui.TimelineItem(nil), s.timeline...)
	s.mu.Unlock()

	cfg := s.chatConfig
	cfg.Provider = targetProvider
	cfg.Model = targetModel
	if targetEffort != "" {
		cfg.Effort = targetEffort
	}
	if auto != nil {
		cfg.Auto = *auto
	} else if s.chat.policy != nil {
		cfg.Auto = s.chat.policy.Auto()
	}

	webSearchActive := false
	if cfg.WebSearch {
		supported, err := providerSupportsWebSearch(cfg)
		if err != nil {
			return err
		}
		webSearchActive = supported
	}

	var nextExposed []tools.Tool
	var nextDispatch []tools.Tool
	var nextLogicalCall func(provider.Call) (provider.Call, bool)
	enableWebTool := tools.EnableWebSearch(func() error {
		if s.hostedWebSlot == nil || *s.hostedWebSlot == nil {
			return fmt.Errorf("provider does not support on-demand web search")
		}
		return (*s.hostedWebSlot).EnableWebSearch()
	})

	if len(s.baseTools) > 0 {
		ts := append([]tools.Tool(nil), s.baseTools...)
		if webSearchActive {
			ts = append(ts, enableWebTool)
		}
		registry, err := tools.NewRegistry(ts)
		if err != nil {
			return err
		}
		nextExposed = registry.ToolsWithDirect(directCoreTools...)
		nextDispatch = append(append([]tools.Tool(nil), ts...), nextExposed...)
		nextLogicalCall = registry.LogicalCall
	} else {
		for _, tool := range s.exposedTools {
			if tool.Name == tools.EnableWebSearchToolName {
				continue
			}
			nextExposed = append(nextExposed, tool)
		}
		if webSearchActive {
			nextExposed = append(nextExposed, enableWebTool)
		}
	}

	p, err := backend.New(cfg, nextExposed, s)
	if err != nil {
		return err
	}
	s.exposedTools = nextExposed
	if nextDispatch != nil {
		s.chat.tools = nextDispatch
		s.chat.logicalCall = nextLogicalCall
	}
	if s.hostedWebSlot != nil {
		if webSearchActive {
			if hw, ok := p.(provider.OnDemandWebSearch); ok {
				hw.DeferWebSearch()
				*s.hostedWebSlot = hw
			} else {
				*s.hostedWebSlot = nil
			}
		} else {
			*s.hostedWebSlot = nil
		}
	}
	if s.imageGenSlot != nil {
		if ig, ok := p.(provider.ImageGenerator); ok {
			*s.imageGenSlot = ig
		} else {
			*s.imageGenSlot = nil
		}
	}
	if observed, ok := p.(provider.EventObserver); ok {
		archive := s.chat.archive
		observed.SetEventObserver(func(ev provider.Event) error {
			s.handleProviderEvent(ev)
			if archive != nil {
				return archive.Append(session.ArchiveRecord{Event: ev})
			}
			return nil
		})
	}

	handoff := buildProviderHandoff(timelineCopy)
	if handoff != "" {
		if setter, ok := p.(provider.ContextSetter); ok {
			setter.SetContext(handoff)
		}
	}

	s.chat.model = p
	s.chat.backend = targetProvider
	s.chat.seen.Provider = targetProvider
	s.chat.seen.Model = targetModel
	if targetEffort != "" {
		s.chat.seen.Effort = targetEffort
	}
	if auto != nil {
		applyAuto(s.chat.policy, *auto)
		s.chat.seen.Auto = *auto
	}
	s.chatConfig = cfg
	exportModel(p, targetProvider)
	s.chat.hooks.resetGuidance()
	if s.chat.id != "" {
		_ = s.chat.save()
	} else {
		_ = s.chat.snapshotFork()
	}

	providerLabel := targetProvider
	if m, ok := backend.Get(targetProvider); ok && m.DisplayName != "" {
		providerLabel = m.DisplayName
	}
	var switchNotice string
	if handoff != "" {
		switchNotice = fmt.Sprintf("Switched to %s (%s): carried over conversation context", providerLabel, targetModel)
	} else {
		switchNotice = fmt.Sprintf("Switched to %s (%s)", providerLabel, targetModel)
	}
	if s.chat.archive != nil {
		_ = s.chat.archive.AppendNotice(switchNotice)
	}
	s.Notice(switchNotice)
	return nil
}

func buildProviderHandoff(timeline []webui.TimelineItem) string {
	var entries []string
	for _, it := range timeline {
		switch it.Kind {
		case "user":
			if t := strings.TrimSpace(it.Text); t != "" {
				entries = append(entries, "User:\n"+clipHandoffText(t, 1600))
			}
		case "assistant":
			if t := strings.TrimSpace(it.Text); t != "" {
				entries = append(entries, "Assistant:\n"+clipHandoffText(t, 2000))
			}
		case "tool":
			summary := it.Description
			if summary == "" {
				summary = it.Name
			}
			line := fmt.Sprintf("Tool [%s]: %s", it.Name, summary)
			if it.Output != "" {
				line += "\nOutput: " + clipHandoffText(it.Output, 500)
			}
			entries = append(entries, line)
		}
	}
	if len(entries) == 0 {
		return ""
	}
	const maxTotal = 12000
	var selected []string
	total := 0
	for i := len(entries) - 1; i >= 0; i-- {
		if total+len(entries[i]) > maxTotal && len(selected) > 0 {
			break
		}
		selected = append(selected, entries[i])
		total += len(entries[i])
	}
	for i, j := 0, len(selected)-1; i < j; i, j = i+1, j-1 {
		selected[i], selected[j] = selected[j], selected[i]
	}
	return "Previous conversation context (before switching provider mid-session; continue seamlessly):\n\n" + strings.Join(selected, "\n\n")
}

func clipHandoffText(s string, maxChars int) string {
	s = strings.TrimSpace(s)
	if len(s) <= maxChars {
		return s
	}
	return s[:maxChars] + "… [truncated]"
}

func (s *webChatSession) CancelTurn() error {
	s.mu.Lock()
	cancel := s.turnCancel
	running := s.running
	s.mu.Unlock()
	if !running || cancel == nil {
		return fmt.Errorf("no active turn to cancel")
	}
	cancel()
	return nil
}

func (s *webChatSession) StartCompact() error {
	s.mu.Lock()
	if s.closed || s.running {
		s.mu.Unlock()
		return fmt.Errorf("session is busy")
	}
	s.startTurnLocked("compacting context", func(turnCtx context.Context) {
		if err := s.chat.compact(turnCtx); err != nil {
			s.appendError("compact: " + err.Error())
		}
	})
	s.mu.Unlock()

	s.publishStatus()
	return nil
}

func (s *webChatSession) UpdateSettings(req webui.SettingsUpdateRequest) error {
	if s.chat == nil {
		return fmt.Errorf("no active chat")
	}
	var model, effort string
	if req.Model != nil {
		model = strings.TrimSpace(*req.Model)
	}
	if req.Effort != nil {
		effort = strings.TrimSpace(*req.Effort)
		if effort != "" && !validReasoningEffort(effort) {
			return fmt.Errorf("invalid reasoning effort %q", effort)
		}
	}
	if model != "" || effort != "" {
		latest, err := config.Load()
		if err != nil {
			return err
		}
		// A resumed chat can differ from the configured provider. In that
		// case fill omitted fields from this chat, not the other provider.
		if backend.Normalize(latest.Provider) != s.chat.backend {
			currentModel, currentEffort := s.chat.model.Use("", "")
			if model == "" {
				model = currentModel
			}
			if effort == "" {
				effort = currentEffort
			}
		}
		if err := config.SetModelSelection(s.chat.backend, model, effort); err != nil {
			return err
		}
		s.chat.model.Use(model, effort)
		if model != "" {
			s.chat.seen.Model = model
		}
		if effort != "" {
			s.chat.seen.Effort = effort
		}
		s.chat.seen.Provider = s.chat.backend
	}
	if req.Auto != nil {
		if err := config.Set("auto", *req.Auto); err != nil {
			return err
		}
		applyAuto(s.chat.policy, *req.Auto)
		s.chat.seen.Auto = *req.Auto
	}
	exportModel(s.chat.model, s.chat.backend)
	return nil
}

// chatInput implementation
func (s *webChatSession) LinesChan() <-chan string { return s.lines }

func (s *webChatSession) Stdout() io.Writer { return s.outPipe }

func (s *webChatSession) Stderr() io.Writer { return s.errPipe }

func (s *webChatSession) Held() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.held
	s.held = nil
	return out
}

// tools.Approver implementation
func (s *webChatSession) Approve(ctx context.Context, command string, safe bool) (bool, error) {
	select {
	case <-ctx.Done():
		return false, ctx.Err()
	case <-s.approvalLock:
	}
	defer func() { s.approvalLock <- struct{}{} }()
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if safe {
		return true, nil
	}

	s.SetActivity("waiting for approval")
	defer s.SetActivity("running bash")

	id := randomShortID()
	prompt := webui.ApprovalPrompt{
		ID:        id,
		Command:   command,
		Safe:      false,
		CreatedAt: time.Now().UTC(),
	}
	pa := &pendingApproval{
		prompt: prompt,
		ch:     make(chan webui.ApprovalDecisionRequest, 4),
	}
	s.mu.Lock()
	s.approvals[id] = pa
	s.mu.Unlock()
	s.broker.Publish(webui.Event{Type: "approval_request", Data: prompt})

	defer func() {
		s.mu.Lock()
		delete(s.approvals, id)
		s.mu.Unlock()
		s.broker.Publish(webui.Event{Type: "approval_resolved", Data: map[string]any{"id": id}})
	}()

	for {
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case decision := <-pa.ch:
			if note := strings.TrimSpace(decision.Note); note != "" {
				s.mu.Lock()
				s.held = append(s.held, note)
				s.mu.Unlock()
				s.Notice("(noted for the model)")
			}
			return decision.Approved, nil
		}
	}
}

func (s *webChatSession) ResolveApproval(id string, req webui.ApprovalDecisionRequest) error {
	s.mu.Lock()
	pa, ok := s.approvals[id]
	s.mu.Unlock()
	if !ok {
		return fmt.Errorf("approval %q is no longer pending", id)
	}
	select {
	case pa.ch <- req:
		return nil
	default:
		return fmt.Errorf("approval %q already answered", id)
	}
}

// provider.Output + chatPresenter implementation
func (s *webChatSession) Reply(string) {}

func (s *webChatSession) Commentary(string) {}

func (s *webChatSession) FlushReply() {}

func (s *webChatSession) Query(string) {}

func (s *webChatSession) Progress(phase string) {
	s.SetActivity(phase)
}

func (s *webChatSession) Action(text string) {
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	s.mu.Lock()
	if n := len(s.timeline); n > 0 {
		last := s.timeline[n-1]
		if last.Kind == "hosted_action" && strings.TrimSpace(last.Text) == text {
			s.mu.Unlock()
			return
		}
		if last.Kind == "tool" {
			firstWord := text
			if i := strings.IndexAny(text, " \t\n"); i >= 0 {
				firstWord = text[:i]
			}
			if (last.Name != "" && last.Name == firstWord) || strings.TrimSpace(last.Description) == text {
				s.mu.Unlock()
				return
			}
		}
	}
	item := webui.TimelineItem{
		ID:        s.nextID("action"),
		Kind:      "action",
		Timestamp: time.Now().UTC(),
		Text:      text,
	}
	s.timeline = append(s.timeline, item)
	s.mu.Unlock()
	s.broker.Publish(webui.Event{Type: "item_upsert", Data: item})
}

func (s *webChatSession) Notice(text string) {
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	s.appendItem(webui.TimelineItem{Kind: "notice", Text: text})
}

func (s *webChatSession) Warning(text string) {
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	s.appendItem(webui.TimelineItem{Kind: "warning", Text: text})
}

func (s *webChatSession) Statistics(string) {}

func (s *webChatSession) AgentTaskResult(name, taskID string, task *string, conclusion string, truncated bool) {
	_ = s.deliverAgentTaskResult(name, taskID, task, conclusion, truncated)
}

func (s *webChatSession) deliverAgentTaskResult(name, taskID string, task *string, conclusion string, truncated bool) bool {
	// Keep worker output out of the main chat timeline (users can inspect the
	// worker's own nested session in the sidebar or the Workers drawer).
	// Reactively wake up or notify the manager so it presents the final outcome
	// cleanly in the main chat without blocking in `agents wait`.
	trimmed := strings.TrimSpace(conclusion)
	note := fmt.Sprintf("[from kh:%s] Worker finished task %s (worker output is not shown directly in the main chat; present the final result and embed any generated workspace files/images cleanly in your reply).\nConclusion:\n%s", name, taskID, trimmed)
	if trimmed == "" {
		note = fmt.Sprintf("[from kh:%s] Worker finished task %s with no conclusion text (worker output is not shown directly in the main chat; let the user know the outcome).", name, taskID)
	}
	return s.DeliverWorkerNotification(note)
}

// startTurnLocked starts a turn goroutine under s.mu and drains pendingNotes
// via finishTurnLocked when the turn finishes.
func (s *webChatSession) startTurnLocked(activity string, fn func(context.Context)) {
	turnCtx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	s.running = true
	s.activity = activity
	s.turnCancel = cancel
	s.turnDone = done
	go func() {
		defer close(done)
		defer func() {
			cancel()
			s.finishTurn()
		}()
		fn(turnCtx)
	}()
}

func (s *webChatSession) finishTurn() {
	s.mu.Lock()
	s.finishTurnLocked()
	s.mu.Unlock()
	s.publishStatus()
	if s.onTurnFinished != nil {
		s.onTurnFinished()
	}
}

func (s *webChatSession) finishTurnLocked() {
	s.pendingImagePreview = ""
	if !s.closed && s.chat != nil && len(s.pendingNotes) > 0 {
		note := s.pendingNotes[0]
		s.pendingNotes[0] = ""
		s.pendingNotes = s.pendingNotes[1:]
		s.startTurnLocked("reviewing worker result", func(turnCtx context.Context) {
			if err := s.chat.turn(turnCtx, note); err != nil {
				s.appendError(err.Error())
			}
		})
		return
	}
	s.running = false
	s.activity = ""
	s.turnCancel = nil
	s.turnDone = nil
}

// DeliverWorkerNotification wakes an idle manager with a worker's completion
// result, or queues it in pendingNotes if a turn is currently active.
func (s *webChatSession) DeliverWorkerNotification(note string) bool {
	s.mu.Lock()
	if s.closed || s.chat == nil {
		s.mu.Unlock()
		return false
	}
	if s.running {
		s.pendingNotes = append(s.pendingNotes, note)
		s.mu.Unlock()
		return true
	}
	s.startTurnLocked("reviewing worker result", func(turnCtx context.Context) {
		if err := s.chat.turn(turnCtx, note); err != nil {
			s.appendError(err.Error())
		}
	})
	s.mu.Unlock()

	s.publishStatus()
	return true
}

func (s *webChatSession) StartActivity(phase string) { s.SetActivity(phase) }

func (s *webChatSession) StopActivity() { s.SetActivity("") }

func (s *webChatSession) SetActivity(phase string) {
	s.mu.Lock()
	if s.activity == phase {
		s.mu.Unlock()
		return
	}
	s.activity = phase
	running := s.running
	s.mu.Unlock()
	s.broker.Publish(webui.Event{Type: "status", Data: map[string]any{"running": running, "activity": phase}})
}

func (s *webChatSession) publishStatus() {
	s.mu.Lock()
	running := s.running
	activity := s.activity
	s.mu.Unlock()
	s.broker.Publish(webui.Event{Type: "status", Data: map[string]any{"running": running, "activity": activity}})
}

func (s *webChatSession) appendError(msg string) {
	s.appendItem(webui.TimelineItem{Kind: "error", Text: msg})
}

func (s *webChatSession) appendItem(item webui.TimelineItem) {
	s.mu.Lock()
	if item.ID == "" {
		item.ID = s.nextID(item.Kind)
	}
	if item.Timestamp.IsZero() {
		item.Timestamp = time.Now().UTC()
	}
	s.timeline = append(s.timeline, item)
	s.mu.Unlock()
	s.broker.Publish(webui.Event{Type: "item_upsert", Data: item})
}

func (s *webChatSession) handleTurnEvent(ev provider.Event) {
	switch ev.Type {
	case "user_message":
		// Reactive worker notifications already display as dedicated Worker Result cards.
		if strings.HasPrefix(ev.Text, "[from kh:") {
			return
		}
		s.mu.Lock()
		img := s.pendingImagePreview
		s.pendingImagePreview = ""
		item := webui.TimelineItem{
			ID:           s.nextID("user"),
			Kind:         "user",
			Timestamp:    time.Now().UTC(),
			Text:         ev.Text,
			ImagePreview: img,
			LoadedSkill:  ev.LoadedSkill,
		}
		s.timeline = append(s.timeline, item)
		s.mu.Unlock()
		s.broker.Publish(webui.Event{Type: "item_upsert", Data: item})

	case "tool_result":
		s.applyToolResult(ev)
	}
}

func (s *webChatSession) applyToolResult(ev provider.Event) {
	s.mu.Lock()
	var updated *webui.TimelineItem
	for i := len(s.timeline) - 1; i >= 0; i-- {
		if s.timeline[i].Kind == "tool" && s.timeline[i].CallID == ev.CallID {
			s.timeline[i].Output = ev.Text
			s.timeline[i].IsError = ev.IsError
			if ev.IsError {
				s.timeline[i].Status = "error"
			} else {
				s.timeline[i].Status = "done"
			}
			if ev.DurationMs > 0 {
				s.timeline[i].DurationMs = ev.DurationMs
			} else if !s.timeline[i].Timestamp.IsZero() {
				dur := time.Since(s.timeline[i].Timestamp).Milliseconds()
				if dur < 0 {
					dur = 0
				}
				s.timeline[i].DurationMs = dur
			}
			copyItem := s.timeline[i]
			updated = &copyItem
			break
		}
	}
	s.mu.Unlock()
	if updated != nil {
		s.broker.Publish(webui.Event{Type: "item_upsert", Data: *updated})
	}
}

func (s *webChatSession) handleProviderEvent(ev provider.Event) {
	switch ev.Type {
	case "attempt_start":
		s.mu.Lock()
		s.activeAttemptID = ev.AttemptID
		s.mu.Unlock()

	case "assistant_delta":
		kind := "assistant"
		if ev.Phase == "commentary" {
			kind = "commentary"
		}
		s.mu.Lock()
		idx := -1
		for i := len(s.timeline) - 1; i >= 0; i-- {
			if s.timeline[i].MessageID == ev.MessageID && s.timeline[i].Kind == kind {
				idx = i
				break
			}
		}
		var itemID string
		if idx == -1 {
			itemID = s.nextID(kind)
			item := webui.TimelineItem{
				ID:        itemID,
				Kind:      kind,
				Timestamp: time.Now().UTC(),
				MessageID: ev.MessageID,
				Text:      ev.Text,
				Streaming: true,
				Status:    "streaming",
			}
			s.timeline = append(s.timeline, item)
			if ev.AttemptID != "" {
				s.attemptItems[ev.AttemptID] = append(s.attemptItems[ev.AttemptID], itemID)
			}
			s.mu.Unlock()
			s.broker.Publish(webui.Event{Type: "item_upsert", Data: item})
			return
		}
		s.timeline[idx].Text += ev.Text
		itemID = s.timeline[idx].ID
		s.mu.Unlock()
		s.broker.Publish(webui.Event{
			Type: "assistant_delta",
			Data: map[string]any{
				"id":         itemID,
				"message_id": ev.MessageID,
				"kind":       kind,
				"delta":      ev.Text,
			},
		})

	case "assistant_end":
		s.mu.Lock()
		var updated *webui.TimelineItem
		for i := len(s.timeline) - 1; i >= 0; i-- {
			if s.timeline[i].MessageID == ev.MessageID {
				s.timeline[i].Streaming = false
				s.timeline[i].Status = ev.Status
				copyItem := s.timeline[i]
				updated = &copyItem
				break
			}
		}
		s.mu.Unlock()
		if updated != nil {
			s.broker.Publish(webui.Event{Type: "item_upsert", Data: *updated})
		}

	case "attempt_end":
		if ev.Status == "interrupted" || ev.Status == "failed" {
			s.mu.Lock()
			ids := s.attemptItems[ev.AttemptID]
			delete(s.attemptItems, ev.AttemptID)
			if len(ids) > 0 {
				drop := make(map[string]bool, len(ids))
				for _, id := range ids {
					drop[id] = true
				}
				filtered := s.timeline[:0]
				for _, it := range s.timeline {
					if drop[it.ID] {
						continue
					}
					filtered = append(filtered, it)
				}
				s.timeline = filtered
			}
			s.mu.Unlock()
			if len(ids) > 0 {
				s.broker.Publish(webui.Event{Type: "state", Data: s.Snapshot()})
			}
		} else {
			s.mu.Lock()
			delete(s.attemptItems, ev.AttemptID)
			s.mu.Unlock()
		}

	case "tool_call":
		desc := strings.Join(tools.DescribeCall(ev.Name, ev.Input), "; ")
		s.mu.Lock()
		item := webui.TimelineItem{
			ID:          s.nextID("tool"),
			Kind:        "tool",
			Timestamp:   time.Now().UTC(),
			CallID:      ev.CallID,
			Name:        ev.Name,
			Description: desc,
			Input:       append(json.RawMessage(nil), ev.Input...),
			Status:      "running",
		}
		s.timeline = append(s.timeline, item)
		if ev.AttemptID != "" {
			s.attemptItems[ev.AttemptID] = append(s.attemptItems[ev.AttemptID], item.ID)
		}
		s.mu.Unlock()
		s.SetActivity(formatToolActivity(ev.Name, desc))
		s.broker.Publish(webui.Event{Type: "item_upsert", Data: item})

	case "tool_result":
		s.applyToolResult(ev)

	case "hosted_action":
		s.appendItem(webui.TimelineItem{
			Kind: "hosted_action",
			Name: ev.Name,
			Text: ev.Text,
		})
	}
}

func formatToolActivity(name, desc string) string {
	name = strings.TrimSpace(name)
	desc = strings.Join(strings.Fields(desc), " ")
	var label string
	switch {
	case desc == "":
		if name == "" {
			return "running tool"
		}
		label = "running " + name
	case strings.HasPrefix(desc, "$ "):
		detail := strings.TrimSpace(strings.TrimPrefix(desc, "$ "))
		if name != "" && detail != "" {
			label = "running " + name + ": " + detail
		} else if name != "" {
			label = "running " + name
		} else {
			label = "running " + detail
		}
	case name != "" && (desc == name || strings.HasPrefix(desc, name+" ")):
		rest := strings.TrimSpace(strings.TrimPrefix(desc, name))
		if rest != "" {
			label = "running " + name + ": " + rest
		} else {
			label = "running " + name
		}
	case strings.HasPrefix(desc, "tool "):
		detail := strings.TrimSpace(strings.TrimPrefix(desc, "tool "))
		if detail != "" {
			label = "running " + detail
		} else {
			label = "running tool"
		}
	default:
		if name != "" {
			label = "running " + name + ": " + desc
		} else {
			label = "running " + desc
		}
	}
	return truncateActivity(label, 72)
}

func truncateActivity(s string, maxRunes int) string {
	if maxRunes <= 0 || utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	runes := []rune(s)
	if maxRunes == 1 {
		return "…"
	}
	return strings.TrimSpace(string(runes[:maxRunes-1])) + "…"
}

func (s *webChatSession) handleMemoryRecall(bytes int, summary, _ string, trace memory.RecallTrace, elapsed time.Duration) {
	used := bytes > 0
	traceCopy := trace
	s.mu.Lock()
	s.lastMemoryUsed = used
	s.lastMemoryBytes = bytes
	s.lastMemorySummary = summary
	s.lastRecallTrace = &traceCopy
	s.lastRecallElapsedMs = elapsed.Milliseconds()
	s.mu.Unlock()
	s.broker.Publish(webui.Event{
		Type: "memory_recall",
		Data: map[string]any{
			"used":    used,
			"bytes":   bytes,
			"summary": summary,
		},
	})
}

func (s *webChatSession) handleTurnStats(stats provider.Stats, elapsed time.Duration) {
	ts := &webui.TurnStats{
		Attempts:      stats.Attempts,
		Completed:     stats.Completed,
		UsageReports:  stats.UsageReports,
		InTokens:      stats.In,
		CachedTokens:  stats.Cached,
		OutTokens:     stats.Out,
		ThinkTokens:   stats.Think,
		ContextTokens: stats.Context,
		WindowTokens:  stats.Window,
		TTFTMs:        stats.TTFT.Milliseconds(),
		ElapsedMs:     elapsed.Milliseconds(),
		Summary:       turnStatistics(stats, elapsed, s.chat != nil && s.chat.learn != nil),
	}
	s.mu.Lock()
	s.lastStats = ts
	s.mu.Unlock()
	s.broker.Publish(webui.Event{Type: "stats", Data: ts})
}

type webLineWriter struct {
	mu   sync.Mutex
	buf  bytes.Buffer
	emit func(string)
}

func (w *webLineWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.buf.Write(p)
	for {
		b := w.buf.Bytes()
		idx := bytes.IndexByte(b, '\n')
		if idx < 0 {
			break
		}
		line := strings.TrimSpace(string(b[:idx]))
		w.buf.Next(idx + 1)
		if line != "" && w.emit != nil {
			w.emit(line)
		}
	}
	return len(p), nil
}

func validateDataURLImage(dataURL string) (string, error) {
	const prefix = "data:"
	if !strings.HasPrefix(dataURL, prefix) {
		return "", fmt.Errorf("image must be a base64 data URL")
	}
	comma := strings.IndexByte(dataURL, ',')
	if comma < 0 || !strings.Contains(dataURL[:comma], ";base64") {
		return "", fmt.Errorf("image must use base64 encoding")
	}
	raw, err := base64.StdEncoding.DecodeString(dataURL[comma+1:])
	if err != nil {
		return "", fmt.Errorf("invalid base64 image: %w", err)
	}
	return image.Encode(raw)
}
