package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"kh/internal/config"
	"kh/internal/ecosystem"
	"kh/internal/provider"
	"kh/internal/session"
)

// Runtime identity is independent of the private provider conversation. Only
// explicit task metadata and conclusions are visible through the registry.
type ecosystemRuntime struct {
	store         *ecosystem.Store
	self          ecosystem.Agent
	process       ecosystem.ProcessIdentity
	configuredMax int
	stopTitles    func()
	stopResults   func()
	resultSeq     int64
	headlessInput *headlessInputServer
}

var currentEcosystem *ecosystemRuntime

func ecosystemPane(ctx context.Context) ecosystem.PaneInfo {
	if os.Getenv("TMUX") == "" {
		if os.Getenv("KH_HEADLESS_WORKERS") == "1" {
			if id := os.Getenv("KH_ECOSYSTEM_AGENT_ID"); id != "" {
				return ecosystem.PaneInfo{SessionID: "headless", PaneID: headlessPaneID(id)}
			}
		}
		return ecosystem.PaneInfo{}
	}
	pane, err := currentPane(ctx)
	if err != nil {
		return ecosystem.PaneInfo{}
	}
	sid, _ := tmuxContext(ctx, "display-message", "-p", "-t", pane, "#{session_id}")
	return ecosystem.PaneInfo{SessionID: sid, PaneID: pane}
}
func (e *ecosystemRuntime) reconcile(ctx context.Context) error {
	return e.store.Reconcile(ctx, e.self.EcosystemID, ecosystem.ProbeProcess)
}
func (e *ecosystemRuntime) snapshot(ctx context.Context) (string, error) {
	if err := e.reconcile(ctx); err != nil {
		return "", err
	}
	stats, err := e.store.Stats(ctx, e.self.EcosystemID)
	if err != nil {
		return "", err
	}
	self, err := e.store.Get(ctx, e.self.ID)
	if err != nil {
		return "", err
	}
	// Snapshots deliberately omit tasks, conclusions and process details;
	// explicit inspect loads shared details without bloating every tool result.
	b, err := json.Marshal(struct {
		Self  map[string]any  `json:"self"`
		Stats ecosystem.Stats `json:"stats"`
	}{map[string]any{"id": self.ID, "ecosystem_id": self.EcosystemID, "parent_id": self.ParentID,
		"address": self.Address, "name": self.Name, "role": self.Role, "state": self.State}, stats})
	return string(b), err
}
func (e *ecosystemRuntime) publishPane(ctx context.Context) error {
	if e.self.Pane.PaneID == "" || isHeadlessPane(e.self.Pane.PaneID) || os.Getenv("TMUX") == "" {
		return nil
	}
	_, err := tmuxContext(ctx, "set-option", "-p", "-t", e.self.Pane.PaneID, "@kh_ecosystem", e.self.EcosystemID, ";",
		"set-option", "-p", "-t", e.self.Pane.PaneID, "@kh_agent_id", e.self.ID)
	return err
}
func (e *ecosystemRuntime) export() {
	os.Setenv("KH_ECOSYSTEM_ID", e.self.EcosystemID)
	os.Setenv("KH_ECOSYSTEM_AGENT_ID", e.self.ID)
	os.Unsetenv("KH_ECOSYSTEM_TOKEN")
}

// startEcosystem is the admission gate: no model or task runs before Claim.
// A redirected nested chat must not impersonate the pane's existing receiver.
func startEcosystem(ctx context.Context, cfg config.Config, conversation string, resuming bool) (*ecosystemRuntime, error) {
	if currentEcosystem != nil {
		return currentEcosystem, nil
	}
	store, err := ecosystem.Open(ecosystem.Path())
	if err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			store.Close()
		}
	}()
	process, err := ecosystem.CurrentProcess()
	if err != nil {
		return nil, err
	}
	pane := ecosystemPane(ctx)
	if !chatTerminal() && os.Getenv("KH_ECOSYSTEM_TOKEN") == "" {
		pane = ecosystem.PaneInfo{}
	}
	if os.Getenv("TMUX") == "" && os.Getenv("KH_HEADLESS_WORKERS") == "1" && pane.PaneID == "" {
		pane = ecosystem.PaneInfo{SessionID: "headless", PaneID: headlessPanePrefix + "root"}
	}
	e := &ecosystemRuntime{store: store, process: process}
	defer func() {
		if !ok && e.self.ID != "" {
			_ = store.PublishConclusion(context.Background(), e.self.ID, "startup failed before model execution")
			// The exiting process remains counted until an exact exit probe.
			// Do not stop surviving descendants of a failed root resume.
		}
	}()
	// Spawned chats were already claimed by claimInheritedStartup, before
	// rebuilding/configuration. Only independent roots reach this point.
	if os.Getenv("KH_ECOSYSTEM_AGENT_ID") != "" || os.Getenv("KH_ECOSYSTEM_ID") != "" {
		return nil, fmt.Errorf("scoped kh startup requires a spawn reservation; use native agents or /new for an independent user chat")
	}
	// Clearing inherited variables is not admission: an existing live pane
	// still owns its scope. /new and /fork create a genuinely fresh pane.
	if paneID, paneErr := currentPane(ctx); paneErr == nil {
		priorID, readErr := tmuxContext(ctx, "display-message", "-p", "-t", paneID, "#{@kh_agent_id}")
		if readErr != nil {
			return nil, readErr
		}
		if priorID != "" {
			prior, readErr := store.Get(ctx, priorID)
			if readErr != nil {
				return nil, readErr
			}
			identity := prior.Process
			if !identity.Valid() {
				identity = prior.Launcher
			}
			if identity.Valid() {
				alive, probeErr := ecosystem.ProbeProcess(identity)
				if probeErr != nil {
					return nil, probeErr
				}
				if alive {
					return nil, fmt.Errorf("pane already belongs to a live ecosystem; use native agents or /new")
				}
			}
		}
	}
	sidecar := filepath.Join(session.Folder(), "ecosystems", conversation+".json")
	var rootID string
	if resuming {
		data, readErr := os.ReadFile(sidecar)
		if readErr == nil {
			if err := json.Unmarshal(data, &rootID); err != nil {
				return nil, err
			}
		} else if !os.IsNotExist(readErr) {
			return nil, readErr
		}
	}
	if rootID != "" {
		old, err := store.Get(ctx, rootID)
		if err != nil {
			return nil, err
		}
		if old.ParentID != "" {
			return nil, fmt.Errorf("only root conversations can resume an ecosystem")
		}
		alive, probeErr := ecosystem.ProbeProcess(old.Process)
		if probeErr != nil {
			return nil, probeErr
		}
		if alive {
			return nil, fmt.Errorf("saved ecosystem root is still running")
		}
		if err := store.SetMax(ctx, old.ID, cfg.Agents.MaxLive); err != nil {
			return nil, err
		}
		if err := store.Reconcile(ctx, old.EcosystemID, ecosystem.ProbeProcess); err != nil {
			return nil, err
		}
		e.self, err = store.ResumeRoot(ctx, rootID, process, pane, ecosystem.ProbeProcess)
		if err != nil {
			return nil, err
		}
	} else {
		name := strings.TrimPrefix(os.Getenv("KH_AGENT"), "kh:")
		if !agentName.MatchString(name) {
			name = "main"
		}
		e.self, err = store.CreateRoot(ctx, ecosystem.RootOptions{Name: name, MaxAgents: cfg.Agents.MaxLive, Process: process, Pane: pane})
		if err != nil {
			return nil, err
		}
		if err := saveEcosystemIdentity(sidecar, e.self.ID); err != nil {
			return nil, fmt.Errorf("save session ecosystem identity: %w", err)
		}
	}
	if err := e.publishPane(ctx); err != nil {
		return nil, err
	}
	e.export()
	e.configuredMax = cfg.Agents.MaxLive
	if err := e.captureResultWatermark(ctx); err != nil {
		return nil, err
	}
	currentEcosystem = e
	ok = true
	return e, nil
}

func saveEcosystemIdentity(path, id string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".ecosystem-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	defer file.Close()
	data, _ := json.Marshal(id)
	if _, err := file.Write(data); err != nil {
		return err
	}
	if err := file.Sync(); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}

// CLI operations use the inherited scope, or the pane's published identity.
// Environment scope is authoritative: it never falls back to another root.
func operationEcosystem(ctx context.Context) (*ecosystemRuntime, func(), error) {
	if currentEcosystem != nil {
		return currentEcosystem, func() {}, nil
	}
	store, err := ecosystem.Open(ecosystem.Path())
	if err != nil {
		return nil, nil, err
	}
	fail := func(err error) (*ecosystemRuntime, func(), error) { store.Close(); return nil, nil, err }
	id, eco := os.Getenv("KH_ECOSYSTEM_AGENT_ID"), os.Getenv("KH_ECOSYSTEM_ID")
	if id == "" && eco == "" && os.Getenv("TMUX") != "" {
		pane, err := currentPane(ctx)
		if err != nil {
			return fail(err)
		}
		value, err := tmuxContext(ctx, "display-message", "-p", "-t", pane, "#{@kh_ecosystem}|#{@kh_agent_id}")
		if err != nil {
			return fail(err)
		}
		parts := strings.SplitN(value, "|", 2)
		if len(parts) == 2 {
			eco, id = parts[0], parts[1]
		}
	}
	if id == "" || eco == "" {
		return fail(fmt.Errorf("no active ecosystem in this pane; start a kh chat first"))
	}
	self, err := store.Get(ctx, id)
	if err != nil {
		return fail(err)
	}
	if self.EcosystemID != eco {
		return fail(fmt.Errorf("ecosystem scope mismatch"))
	}
	e := &ecosystemRuntime{store: store, self: self}
	if err := e.reconcile(ctx); err != nil {
		return fail(err)
	}
	return e, func() { store.Close() }, nil
}

func claimInheritedStartup(ctx context.Context) error {
	id, eco := os.Getenv("KH_ECOSYSTEM_AGENT_ID"), os.Getenv("KH_ECOSYSTEM_ID")
	if id == "" && eco == "" && os.Getenv("KH_ECOSYSTEM_TOKEN") == "" {
		return nil
	}
	if id == "" || eco == "" {
		return fmt.Errorf("incomplete ecosystem scope")
	}
	store, err := ecosystem.Open(ecosystem.Path())
	if err != nil {
		return err
	}
	ok := false
	defer func() {
		if !ok {
			store.Close()
		}
	}()
	process, err := ecosystem.CurrentProcess()
	if err != nil {
		return err
	}
	a, err := store.Get(ctx, id)
	if err != nil {
		return err
	}
	if a.EcosystemID != eco {
		return fmt.Errorf("ecosystem scope mismatch")
	}
	if token := os.Getenv("KH_ECOSYSTEM_TOKEN"); token != "" {
		a, err = store.Claim(ctx, id, token, process, ecosystemPane(ctx))
		if err != nil {
			return err
		}
	} else if a.Process != process || (a.State != ecosystem.Running && a.State != ecosystem.Idle) {
		// CLI operations are deliberately allowed to act in their inherited scope;
		// they do not run a model or start a new chat.
		return nil
	}
	e := &ecosystemRuntime{store: store, self: a, process: process}
	// Once claimed, retain the store for exit's durable startup diagnostic
	// even if publishing pane metadata fails before normal chat setup.
	currentEcosystem = e
	ok = true
	if err := e.captureResultWatermark(ctx); err != nil {
		return err
	}
	if err := e.publishPane(ctx); err != nil {
		return err
	}
	e.export()
	return nil
}

func (e *ecosystemRuntime) refreshLimit(ctx context.Context) error {
	if e.self.ParentID != "" {
		return nil
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if cfg.Agents.MaxLive == e.configuredMax {
		return nil
	}
	if err := e.store.SetMax(ctx, e.self.ID, cfg.Agents.MaxLive); err != nil {
		return err
	}
	e.configuredMax = cfg.Agents.MaxLive
	return nil
}

func (e *ecosystemRuntime) modelSnapshot(ctx context.Context, role string) (string, error) {
	if err := e.reconcile(ctx); err != nil {
		return "", err
	}
	stats, err := e.store.Stats(ctx, e.self.EcosystemID)
	if err != nil {
		return "", err
	}
	// Identity is stable within an agent, but is not part of reusable system
	// instructions. Send it with the role snapshot on each model step.
	parent := ""
	if e.self.ParentID != "" {
		parent = "; parent: kh:" + e.self.ParentID
	}
	return fmt.Sprintf("Ecosystem at latest message: %s; self: %s (kh:%s)%s; role %s; %d/%d live. Newer agents results take precedence.", e.self.EcosystemID, e.self.Address, e.self.Name, parent, role, stats.Live, stats.MaxAgents), nil
}

const ecosystemInstructions = `Use native agents for orchestration; members may discover, message, safely inspect or stop peers in their ecosystem. Share conclusions and statistics, not conversation histories. Workers report to their parent.
Root is always manager; descendants start as workers and can use set_role. Follow the current role; only managers spawn. Don't switch to evade delegation or become a worker with live descendants.
` + managerRoleInstructions + "\n" + workerRoleInstructions

const managerRoleInstructions = `Manager (Leader):
Define objectives, standards and constraints for delegated work; coordinate execution. Delegate implementation and integration edits, routine tests, builds, installs, restarts, image/asset generation, and substantial investigation/source or document exploration. On promotion, hand off current execution before continuing. Managers do not take over execution when workers finish or capacity is full: reuse, reassign or spawn a scoped worker when able; inspect or stop work if full. Capacity is ecosystem-wide; never bypass admission.
Prefer the direct delegate tool for asynchronous worker execution: once you delegate to one or more workers, do NOT block in agents wait or bash sleep loops — briefly tell the user what you delegated and end your turn immediately (or continue independent work). Workers run in the background, stop automatically when finished, and the harness will automatically wake you with their results when they finish.
Evaluate outcomes, decisions and gaps against the objective and standards; assess evidence, resolve conflicts and report verified outcomes. Don't repeat delegated exploration; use concise conclusions and targeted follow-ups first. Direct answers to ordinary questions, initial scoping and narrow reads for missing evidence, conflicts or verification are allowed.
Improve capabilities and processes and mistake-proof the system: turn feedback and recurring failure modes into durable guardrails where appropriate and authorized, such as tests or clearer checks. This does not authorize memory writes or bypass existing approvals.`

const workerRoleInstructions = `Worker:
Execution: achieve the intended objective within the assigned scope and verify the result. Workers execute their scope and report conclusions, exact references, checks and uncertainty directly in their final reply — the harness automatically publishes and delivers your final reply to your parent when your turn finishes. Do NOT call agents send to report task completion (reserve agents send only for urgent mid-task escalation to a live peer). Workers need not promote or delegate.
Efficiency: act directly with your first-class tools (bash, edit, view_image, generate_image, workspace, agents) without redundant discovery or environment probing. Do not run workspace inspect on the starting directory if its guidance was already loaded or empty; do not call workspace prepare unless writing .agents/decisions.md; do not invoke project_capability when no project capabilities exist.
Judgment: when instructions are incomplete, make sound independent decisions within scope, safety rules and approvals; escalate material ambiguity or decisions outside those bounds rather than guessing or expanding scope.
Learning: apply feedback to current and subsequent authorized work to avoid repeating mistakes; do not persist feedback automatically. Existing memory opt-in and explicit user authorization still apply.`

// Stop releases a slot only after exact process identity is confirmed absent.
// A self-stop runs last and exits after the tool result has been returned.
func (e *ecosystemRuntime) stop(ctx context.Context, address, scope string) (string, error) {
	target, err := e.store.Resolve(ctx, e.self.EcosystemID, address)
	if err != nil {
		return "", err
	}
	targets, err := e.store.Stop(ctx, e.self.ID, target.ID, scope == "subtree")
	if err != nil {
		return "", err
	}
	// Once the registry transition commits, steering/cancellation cannot leave
	// half a subtree marked stopping but never signalled. Signal everyone first,
	// then bound the shared wait (not one timeout per agent).
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 4*time.Second)
	defer cancel()
	var errs []error
	selfStop := false
	pending := make(map[string]ecosystem.ProcessIdentity)
	for _, a := range targets {
		process := a.Process
		if !process.Valid() {
			// Before observation Launcher can be the parent. A recorded pane
			// instead identifies the child which is fenced from late Claim.
			if a.Pane.PaneID == "" {
				continue
			}
			process = a.Launcher
		}
		if !process.Valid() {
			continue
		}
		if process.PID == os.Getpid() {
			selfStop = true
			continue
		}
		alive, probeErr := ecosystem.ProbeProcess(process)
		if probeErr != nil {
			errs = append(errs, probeErr)
			continue
		}
		if !alive {
			continue
		}
		if signalErr := syscall.Kill(process.PID, syscall.SIGTERM); signalErr != nil && signalErr != syscall.ESRCH {
			errs = append(errs, signalErr)
			continue
		}
		pending[a.Address] = process
	}
	for attempt := 0; len(pending) > 0 && attempt < 40; attempt++ {
		for address, process := range pending {
			alive, probeErr := ecosystem.ProbeProcess(process)
			if probeErr != nil {
				errs = append(errs, probeErr)
				delete(pending, address)
				continue
			}
			if !alive {
				delete(pending, address)
				continue
			}
			if attempt == 20 {
				_ = syscall.Kill(process.PID, syscall.SIGKILL)
			}
		}
		if len(pending) == 0 {
			break
		}
		select {
		case <-cleanup.Done():
			attempt = 40
		case <-time.After(50 * time.Millisecond):
		}
	}
	for address := range pending {
		errs = append(errs, fmt.Errorf("%s exit not confirmed", address))
	}
	// Reconcile probes exact incarnations again before releasing any slot.
	errs = append(errs, e.reconcile(cleanup))
	if selfStop {
		go func() { time.Sleep(150 * time.Millisecond); _ = syscall.Kill(os.Getpid(), syscall.SIGTERM) }()
	}
	return fmt.Sprintf("stop requested for %d agent(s)", len(targets)), errors.Join(errs...)
}

func (e *ecosystemRuntime) failureConclusion(ctx context.Context, err error) string {
	if errors.Is(err, context.Canceled) && e != nil && e.store != nil {
		checkCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer cancel()
		if self, getErr := e.store.Get(checkCtx, e.self.ID); getErr == nil && self.State == ecosystem.Stopping {
			return "Stopped by request"
		}
	}
	return "Failed: " + err.Error()
}

func (e *ecosystemRuntime) conclusion(publicationID string, model provider.Provider, err error) {
	// Root replies belong to the private user conversation, not to a delegated
	// task. Promoted descendants still publish their bounded task results.
	if e.self.ParentID == "" {
		return
	}
	text := ""
	if err != nil {
		// A failed step may leave an older assistant reply in provider-owned
		// history. Never mistake that private prior reply for this task's result.
		text = e.failureConclusion(context.Background(), err)
	} else if r, ok := model.(provider.LastResponder); ok {
		text = r.LastResponse()
	}
	publish, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = e.store.PublishResult(publish, e.self.ID, publicationID, text)
}
