package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"kh/internal/agent"
	"kh/internal/backend"
	"kh/internal/config"
	"kh/internal/learn"
	"kh/internal/mcp"
	"kh/internal/memory"
	"kh/internal/projectconfig"
	"kh/internal/provider"
	"kh/internal/session"
	"kh/internal/terminal"
	"kh/internal/tools"
)

type chatInput interface {
	LinesChan() <-chan string
	Held() []string
	Stdout() io.Writer
	Stderr() io.Writer
}

type chatPresenter interface {
	provider.Output
	Warning(string)
	Statistics(string)
	AgentTaskResult(name, taskID string, task *string, conclusion string, truncated bool)
	StartActivity(phase string)
	SetActivity(phase string)
	StopActivity()
}

type terminalChatInput struct{ *terminal.Console }

func (t terminalChatInput) LinesChan() <-chan string { return t.Console.Lines }

type terminalChatPresenter struct{ terminal.Renderer }

func (t terminalChatPresenter) StartActivity(phase string) {
	if t.Activity != nil {
		t.Activity.Start(phase)
	}
}
func (t terminalChatPresenter) SetActivity(phase string) {
	if t.Activity != nil {
		t.Activity.Set(phase)
	}
}
func (t terminalChatPresenter) StopActivity() {
	if t.Activity != nil {
		t.Activity.Stop()
	}
}

// chat owns the application lifecycle for one session. Its model is an
// interface; adapter selection and CLI flags stay in main.
type chat struct {
	hooks             *pluginLifecycle
	taskFresh         bool // conclusions finalized only through the process+task lease fence
	model             provider.Provider
	backend, id, repo string
	identity          *session.Identity
	archive           *session.Archive
	memory            *memory.Store
	memoryActive      bool // applied pipeline, distinct from persisted opt-in after startup failure
	budget            memory.Budget
	learn             *learn.Learner // nil when automatic memory is off
	input             chatInput
	ui                chatPresenter
	tools             []tools.Tool
	bootstrap         bootstrapDiagnostic
	logicalCall       func(provider.Call) (provider.Call, bool) // evidence only; never rewrites provider/archive history
	seen              config.Config
	recentContext     string // bounded last exchange; never a second transcript archive
	policy            *tools.ApprovalPolicy
	project           *projectconfig.Config
	connectors        []mcp.ConnectionResult
	forkMu            sync.Mutex
	forkState         []byte // last completed conversation; never read a streaming model
	forkModel         string
	forkEffort        string
	onTurnEvent       func(provider.Event)
	onTurnStats       func(provider.Stats, time.Duration)
	onMemoryRecall    func(bytes int, summary, diagnostic string, trace memory.RecallTrace, elapsed time.Duration)
	noSignalCancel    bool

	lastMemoryDiagnostic string // last retrieval only; no query or note bodies
	lastMemoryBytes      int
	lastMemoryTrace      *memory.RecallTrace
	lastMemoryElapsedMs  int64
}

func (c *chat) turn(ctx context.Context, msg string) error {
	c.ui.StartActivity("working")
	defer c.ui.StopActivity()
	setAgentState("busy")
	defer setAgentState("waiting")
	// Flags hold until the file changes. A different backend starts a new
	// chat rather than switching the interpretation of an existing history.
	if now, err := config.Load(); err == nil {
		if now.Provider == c.backend {
			if now.Model != c.seen.Model {
				c.model.Use(now.Model, "")
			}
			if now.Effort != c.seen.Effort {
				c.model.Use("", now.Effort)
			}
			c.seen.Model, c.seen.Effort = now.Model, now.Effort
		}
		if now.Auto != c.seen.Auto {
			applyAuto(c.policy, now.Auto)
		}
		c.seen.Auto = now.Auto
	}
	exportModel(c.model, c.backend)
	if err := c.snapshotFork(); err != nil {
		return err
	}
	tctx := ctx
	stop := func() {}
	if !c.noSignalCancel {
		tctx, stop = signal.NotifyContext(ctx, os.Interrupt)
	}
	defer stop()
	start := time.Now()
	c.showMemory()
	recent := c.recentContext
	if recent == "" {
		if r, ok := c.model.(provider.LastResponder); ok {
			recent = memoryContext(r.LastResponse())
		}
	}
	currentQuery := msg
	var origin learn.RunOrigin
	var ecosystemSnapshot, expandedMessage string
	beforeMessage := func(ctx context.Context, query string) error {
		if currentEcosystem != nil {
			self, err := currentEcosystem.store.Get(ctx, currentEcosystem.self.ID)
			if err != nil {
				return err
			}
			if self.State == "stopping" || !self.State.Live() {
				return fmt.Errorf("agent is no longer accepting turns (%s)", self.State)
			}
			var queryOrigin learn.RunOrigin
			queryOrigin.Observe(query)
			if queryOrigin.Eligible() {
				if err := currentEcosystem.refreshLimit(ctx); err != nil {
					return err
				}
			}
			ecosystemSnapshot, err = currentEcosystem.modelSnapshot(ctx, string(self.Role))
			if err != nil {
				return err
			}
		}
		origin.Observe(query)
		// Fence immediately, even if this run is later cancelled or fails.
		recent = origin.Context(recent)
		c.recentContext = origin.Context(c.recentContext)
		if c.memory != nil {
			c.reloadMemory(ctx)
		}
		currentQuery = query
		var messageOrigin learn.RunOrigin
		messageOrigin.Observe(query)
		actualUser := messageOrigin.Eligible() && (c.identity == nil || c.identity.Role != "subagent") && os.Getenv("KH_PARENT") == ""
		if c.learn != nil && actualUser {
			c.learn.MessageAt(query, recent, time.Now())
		}
		if setter, ok := c.model.(provider.MemorySetter); ok && c.memory != nil {
			// Includes steering and queued queries, not only the initial prompt.
			var seen map[int64]bool
			if reader, ok := c.model.(interface{ SeenMemoryText() []string }); ok {
				seen = memory.SeenTexts(reader.SeenMemoryText())
			} else {
				state, err := c.model.Save()
				if err != nil {
					return fmt.Errorf("retrieve memory: %w", err)
				}
				seen = memory.Seen(state)
			}
			retrievalStart := time.Now()
			relevant, trace, err := c.memory.RecallWithTrace(ctx, c.repo, query, seen, c.budget)
			elapsed := time.Since(retrievalStart).Round(time.Millisecond)
			traceCopy := trace
			c.lastMemoryTrace = &traceCopy
			c.lastMemoryElapsedMs = elapsed.Milliseconds()
			c.lastMemoryDiagnostic = fmt.Sprintf("%s (%s)", trace.Diagnostic(err), elapsed)
			summaryText := fmt.Sprintf("%s (%s)", trace.Summary(err), elapsed)
			if err != nil {
				c.ui.Warning(summaryText)
				return fmt.Errorf("retrieve memory: %w", err)
			}
			c.lastMemoryBytes = len(relevant)
			if c.onMemoryRecall != nil {
				c.onMemoryRecall(len(relevant), summaryText, c.lastMemoryDiagnostic, trace, elapsed)
			} else {
				c.ui.Notice(summaryText)
			}
			setter.SetMemory(relevant)
		}
		// Prompt hooks run before expanding the submitted skill. Defer their
		// action labels until the user message is shown so they belong to this turn.
		var hookActions []string
		defer func() {
			for _, label := range hookActions {
				c.ui.Action(label)
			}
		}()
		if actualUser && c.hooks != nil {
			if err := c.hooks.user(ctx, query, func(label string) { hookActions = append(hookActions, label) }); err != nil {
				return err
			}
			if c.hooks.pending != "" {
				setter, ok := c.model.(provider.ContextSetter)
				if !ok {
					return fmt.Errorf("provider does not support plugin hook context")
				}
				setter.SetContext(c.hooks.pending)
				c.hooks.pending = ""
			}
		}
		// Expand once after hooks. Preserve the submitted text in both timelines.
		event := provider.Event{Type: "user_message", Text: query}
		expandedMessage = query
		if actualUser {
			expandedMessage, event.LoadedSkill = c.project.ExpandUserMessage(query)
		}
		if c.onTurnEvent != nil {
			c.onTurnEvent(event)
		}
		if c.archive != nil {
			source := "user"
			if !messageOrigin.Eligible() {
				source = "peer"
			} else if c.identity != nil && c.identity.Role == "subagent" {
				source = "delegated"
			}
			return c.archive.Append(session.ArchiveRecord{Event: event, Origin: source})
		}
		return nil
	}
	var steps []learn.Step
	runner := agent.Runner{Model: c.model, Tools: c.tools, Input: c.input.LinesChan(),
		Held: c.input.Held, Notice: c.ui.Notice, BeforeMessage: beforeMessage,
		Completed: func(ctx context.Context, active bool) (bool, error) {
			if c.hooks == nil {
				return false, nil
			}
			if err := ctx.Err(); err != nil {
				return false, err
			}
			reply := ""
			if r, ok := c.model.(provider.LastStepResponder); ok {
				reply = r.LastStepResponse()
			}
			if reply == "" {
				return false, nil
			}
			if origin.Eligible() && c.hooks.transcript != nil {
				if err := c.hooks.transcript.AppendAssistant(session.New(), reply, time.Now()); err != nil {
					return false, err
				}
			}
			extra := c.hooks.run(ctx, "Stop", "", "", nil, !origin.Eligible() || active)
			if err := ctx.Err(); err != nil {
				return false, err
			}
			if !origin.Eligible() || active || extra == "" {
				return false, nil
			}
			setter, ok := c.model.(provider.ContextSetter)
			if !ok {
				return false, fmt.Errorf("provider does not support plugin Stop continuation context")
			}
			setter.SetContext(extra)
			return true, nil
		},
		AfterTools: func(calls []provider.Call, results []provider.Result) error {
			if c.onTurnEvent != nil {
				for _, r := range results {
					c.onTurnEvent(provider.Event{Type: "tool_result", CallID: r.ID, Text: r.Output, IsError: r.IsError})
				}
			}
			if c.archive == nil || len(results) == 0 {
				return nil
			}
			records := make([]session.ArchiveRecord, 0, len(results))
			for _, r := range results {
				records = append(records, session.ArchiveRecord{Event: provider.Event{Type: "tool_result", CallID: r.ID, Text: r.Output, IsError: r.IsError}})
			}
			return c.archive.AppendBatch(records)
		}, ExpandMessage: func(message string) string {
			if setter, ok := c.model.(provider.RuntimeContextSetter); ok {
				setter.SetRuntimeContext(ecosystemSnapshot)
			}
			return expandedMessage
		},
	}
	if c.learn != nil {
		runner.Observe = func(calls []provider.Call, results []provider.Result) {
			for i := range min(len(calls), len(results)) {
				call := calls[i]
				if c.logicalCall != nil {
					var eligible bool
					call, eligible = c.logicalCall(call)
					if !eligible {
						continue
					}
				}
				steps = append(steps, learn.Step{Name: call.Name, Input: string(call.Input),
					Output: results[i].Output, Failed: learn.Failed(results[i].IsError, results[i].Output)})
			}
		}
	}
	runner.Activity = c.ui.SetActivity
	// Allocate once before this actual turn; retries retain the same publication.
	publicationID := session.New()
	err := runner.Run(tctx, msg)
	if currentEcosystem != nil && !c.taskFresh {
		currentEcosystem.conclusion(publicationID, c.model, err)
	}
	if tctx.Err() == context.Canceled {
		c.ui.Notice("\n(stopped)")
		if c.taskFresh {
			err = context.Canceled
		} else {
			err = nil
		}
	}
	if err == nil && tctx.Err() == nil {
		reply := ""
		if r, ok := c.model.(provider.LastStepResponder); ok {
			reply = r.LastStepResponse()
		}
		// Tools and replies span message boundaries. A clean follow-up cannot
		// relabel evidence from a peer-coordinated run for durable learning.
		if origin.Eligible() {
			if c.learn != nil {
				c.learn.FinishedAt(currentQuery, recent, steps, reply, time.Now())
			}
			c.recentContext = memoryContext("User: "+currentQuery) + "\n" + memoryContext("Assistant: "+reply)
		}
	}
	c.showMemory()
	if s := c.model.Stats(); s.Attempts > 0 {
		elapsed := time.Since(start)
		c.ui.Statistics(turnStatistics(s, elapsed, c.learn != nil))
		if c.archive != nil {
			modelName, effort := "", ""
			if c.model != nil {
				modelName, effort = c.model.Use("", "")
			}
			_ = c.archive.AppendTurnStats(session.TurnStatsRecord{
				Timestamp:     time.Now().UTC(),
				Provider:      c.backend,
				Model:         modelName,
				Effort:        effort,
				InTokens:      s.In,
				CachedTokens:  s.Cached,
				OutTokens:     s.Out,
				ThinkTokens:   s.Think,
				ContextTokens: s.Context,
				WindowTokens:  s.Window,
				TTFTMs:        s.TTFT.Milliseconds(),
				ElapsedMs:     elapsed.Milliseconds(),
				Attempts:      s.Attempts,
				Completed:     s.Completed,
			})
		}
		if c.onTurnStats != nil {
			c.onTurnStats(s, elapsed)
		}
	}
	c.ui.SetActivity("saving session")
	var archiveErr error
	if c.archive != nil {
		archiveErr = c.archive.Err()
	}
	return errors.Join(err, c.save(), archiveErr)
}

// showMemory reports what the background hooks saved, between turns so it
// never interleaves with a streaming reply.
func (c *chat) showMemory() {
	if c.learn == nil {
		return
	}
	for _, n := range c.learn.Notices() {
		c.ui.Notice("(memory) " + n)
	}
}

// hookConfig builds the config used by background memory hooks, routing the
// provider via MemoryProvider when set, or inferring it from MemoryModel when
// it belongs to a different backend than the active chat session.
func hookConfig(cfg config.Config) config.Config {
	c := cfg
	c.Provider = backend.Normalize(c.Provider)
	c.WebSearch, c.Effort = false, "low"
	if cfg.MemoryModel != "" && cfg.MemoryModel != "off" {
		c.Model = cfg.MemoryModel
		if mp := backend.Normalize(cfg.MemoryProvider); mp != "" {
			c.Provider = mp
			return c
		}
		lower := strings.ToLower(strings.TrimSpace(cfg.MemoryModel))
		switch {
		case strings.HasPrefix(lower, "gpt-"),
			strings.HasPrefix(lower, "o1"),
			strings.HasPrefix(lower, "o3"),
			strings.HasPrefix(lower, "o4"),
			strings.Contains(lower, "codex"):
			c.Provider = "openai"
		case strings.HasPrefix(lower, "gemini-"),
			strings.HasPrefix(lower, "orchestrator"):
			c.Provider = "agy"
		}
	}
	return c
}

// hookModel makes the cheap, tool-less provider the memory hooks use.
func hookModel(cfg config.Config) learn.Model {
	return func(system string, out provider.Output) (provider.Provider, error) {
		c := hookConfig(cfg)
		c.System = system
		return backend.New(c, nil, out)
	}
}

func (c *chat) save() error {
	b, saveErr := c.model.Save()
	if saveErr == nil {
		b, saveErr = session.EncodeWithIdentity(c.backend, b, c.identity)
	}
	if saveErr == nil {
		saveErr = session.Save(c.id, b)
	}
	if saveErr != nil {
		return fmt.Errorf("save session %s: %w", c.id, saveErr)
	}
	c.storeForkSnapshot(b)
	return nil
}

// snapshotFork runs only while the provider is idle. Input can fork this
// immutable checkpoint without racing a reply or copying unpaired tool calls.
func (c *chat) snapshotFork() error {
	state, err := c.model.Save()
	if err != nil {
		return err
	}
	state, err = session.EncodeWithIdentity(c.backend, state, c.identity)
	if err != nil {
		return err
	}
	c.storeForkSnapshot(state)
	return nil
}

func (c *chat) storeForkSnapshot(state []byte) {
	if r, ok := c.model.(provider.LastResponder); ok && r.LastResponse() == "" {
		state = nil
	}
	model, effort := c.model.Use("", "")
	c.forkMu.Lock()
	c.forkState, c.forkModel, c.forkEffort = state, model, effort
	c.forkMu.Unlock()
}

func (c *chat) compact(ctx context.Context) error {
	compacter, ok := c.model.(provider.Compacter)
	if !ok {
		return fmt.Errorf("this provider does not support compaction")
	}
	tctx := ctx
	stop := func() {}
	if !c.noSignalCancel {
		tctx, stop = signal.NotifyContext(ctx, os.Interrupt)
	}
	defer stop()
	setAgentState("busy")
	defer setAgentState("waiting")
	started := time.Now()
	c.ui.StartActivity("compacting context")
	defer c.ui.StopActivity()
	if c.noSignalCancel {
		c.ui.Notice("(compacting context...)")
	} else {
		c.ui.Notice("(compacting context... Ctrl-C to cancel)")
	}
	if err := compacter.Compact(tctx); err != nil {
		if errors.Is(err, context.Canceled) || tctx.Err() == context.Canceled {
			c.ui.Notice("(compaction cancelled; conversation unchanged)")
			return nil
		}
		return fmt.Errorf("failed; conversation unchanged: %w", err)
	}
	c.ui.SetActivity("saving compacted context")
	if err := c.save(); err != nil {
		return fmt.Errorf("context compacted, but session/checkpoint save failed: %w", err)
	}
	c.ui.Notice(fmt.Sprintf("(context compacted and session saved in %s)", secs(time.Since(started))))
	return nil
}

// Child agents inherit the active selection, including command-line model
// overrides, instead of silently falling back to the config file's backend.
func exportModel(p provider.Provider, backend string) {
	model, effort := p.Use("", "")
	os.Setenv("KH_PROVIDER", backend)
	os.Setenv("KH_MODEL", model)
	os.Setenv("KH_EFFORT", effort)
}

func k(n int) string {
	if n < 1000 {
		return fmt.Sprint(n)
	}
	return fmt.Sprintf("%.1fk", float64(n)/1000)
}

func turnStatistics(s provider.Stats, elapsed time.Duration, background bool) string {
	learning := "background learning off"
	if background {
		learning = "background learning separate"
	}
	usage := "usage not reported"
	if s.UsageReports > 0 {
		usage = fmt.Sprintf("%s fresh + %s cached input, %s output (%s thinking), %s", k(max(0, s.In-s.Cached)),
			k(s.Cached), k(s.Out), k(s.Think), contextUsed(s))
		if s.UsageReports < s.Attempts {
			usage += fmt.Sprintf("; usage reported for %d/%d calls", s.UsageReports, s.Attempts)
		}
	}
	return fmt.Sprintf("(foreground model calls: %d (%d completed, %d not completed); ttft %s, total %s; %s; %s; quota not reported)",
		s.Attempts, s.Completed, s.Attempts-s.Completed, secs(s.TTFT), secs(elapsed), usage, learning)
}

func contextUsed(s provider.Stats) string {
	if s.Window == 0 {
		return "latest reported context " + k(s.Context)
	}
	return fmt.Sprintf("latest reported context %s/%s %d%%", k(s.Context), k(s.Window), s.Context*100/s.Window)
}

// memoryContext keeps recent evidence bounded without cutting a UTF-8 rune.
func memoryContext(text string) string {
	if len(text) <= 1800 {
		return text
	}
	n := 1800
	for n > 0 && !utf8.RuneStart(text[n]) {
		n--
	}
	return text[:n] + "…"
}

func secs(d time.Duration) string {
	if d == 0 {
		return "-"
	}
	return fmt.Sprintf("%.1fs", d.Seconds())
}
