package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"kh/internal/browser"
	"kh/internal/config"
	"kh/internal/delegation"
	"kh/internal/ecosystem"
	"kh/internal/tools"
)

type spawnReservationKey struct{}
type spawnAttemptKey struct{}
type spawnAttempt struct{ attempted, created bool }
type browserApproverKey struct{}

type browserApproval struct {
	approver tools.Approver
	policy   *tools.ApprovalPolicy
}

func withBrowserApprover(ctx context.Context, approver tools.Approver, policy *tools.ApprovalPolicy) context.Context {
	if approver == nil && policy == nil {
		return ctx
	}
	return context.WithValue(ctx, browserApproverKey{}, browserApproval{approver: approver, policy: policy})
}

func approveBrowserOrigins(ctx context.Context, h *delegation.Handoff) error {
	if h == nil || h.Workflow != delegation.WorkflowBrowser {
		return nil
	}
	approval, _ := ctx.Value(browserApproverKey{}).(browserApproval)
	for _, raw := range h.AllowedOrigins {
		origin, err := browser.NormalizeOrigin(raw)
		if err != nil {
			return fmt.Errorf("invalid browser origin %q: %w", raw, err)
		}
		if browser.IsLoopbackOrigin(origin) {
			continue
		}
		if approval.policy != nil && approval.policy.Auto() {
			continue
		}
		if approval.approver == nil {
			return fmt.Errorf("browser access requires user approval for %s", origin)
		}
		ok, err := approval.approver.Approve(ctx, "browser access: "+origin, false)
		if err != nil {
			return fmt.Errorf("browser access approval failed for %s: %w", origin, err)
		}
		if !ok {
			return fmt.Errorf("browser access declined by user for %s", origin)
		}
	}
	return nil
}

func agentOperation(ctx context.Context, args []string, cfg config.Config) (string, error) {
	if len(args) == 0 {
		return "", fmt.Errorf("need agent command")
	}
	e, close, err := operationEcosystem(ctx)
	if err != nil {
		return "", err
	}
	defer close()
	switch args[0] {
	case "stats":
		if len(args) != 1 {
			return "", fmt.Errorf("usage: kh stats")
		}
		return e.snapshot(ctx)
	case "inspect", "peek":
		if len(args) != 2 || !validAddress(args[1]) {
			return "", fmt.Errorf("usage: kh %s kh:<address>", args[0])
		}
		a, err := e.store.Resolve(ctx, e.self.EcosystemID, args[1])
		if err != nil {
			return "", err
		}
		status, err := e.store.TaskStatus(ctx, a.ID)
		if err != nil {
			return "", err
		}
		b, err := json.Marshal(struct {
			ecosystem.Agent
			TaskStatus ecosystem.TaskStatus `json:"task_status"`
		}{a, status})
		return string(b), err
	case "wait":
		return e.waitAgent(ctx, args[1:])
	case "agents":
		if len(args) != 1 {
			return "", fmt.Errorf("usage: kh agents")
		}
		agents, err := e.store.List(ctx, e.self.EcosystemID)
		if err != nil {
			return "", err
		}
		var out strings.Builder
		for _, a := range agents {
			fmt.Fprintf(&out, "kh:%s  %s  %s  %s parent=%s\n", a.Name, a.State, a.Role, a.Address, a.ParentID)
		}
		snapshot, err := e.snapshot(ctx)
		return strings.TrimSpace(out.String()) + "\n" + snapshot, err
	case "set_role":
		if len(args) != 2 {
			return "", fmt.Errorf("usage: kh set_role manager|worker")
		}
		if err := e.store.SetRole(ctx, e.self.ID, ecosystem.Role(args[1])); err != nil {
			return "", err
		}
		return e.snapshot(ctx)
	case "stop":
		if len(args) < 2 || len(args) > 3 || !validAddress(args[1]) {
			return "", fmt.Errorf("usage: kh stop kh:<address> [agent|subtree]")
		}
		scope := "agent"
		if len(args) == 3 && args[2] != "" {
			scope = args[2]
		}
		if scope != "agent" && scope != "subtree" {
			return "", fmt.Errorf("stop scope must be agent or subtree")
		}
		return e.stop(ctx, args[1], scope)
	case "assign":
		if len(args) == 3 {
			var h delegation.Handoff
			if err := json.Unmarshal([]byte(args[2]), &h); err == nil {
				if err := approveBrowserOrigins(ctx, &h); err != nil {
					return "", err
				}
			}
		}
		return e.assignTask(ctx, args, cfg)
	case "send":
		return e.agentTransport(ctx, args, cfg)
	case "spawn":
		spawn, err := parseWorkerSpawn(args)
		if err != nil {
			return "", err
		}
		if err := approveBrowserOrigins(ctx, spawn.handoff); err != nil {
			return "", err
		}
		if spawn.reuse {
			if out, reused, err := e.reuseTask(ctx, spawn, cfg); err != nil || reused {
				return out, err
			}
		}
		spawnArgs := []string{spawn.name, spawn.task}
		// Every path, including a CLI spawned by bash, uses this shared transaction.
		reservation, err := e.store.Reserve(ctx, e.self.ID, spawnArgs[0], spawnArgs[1], spawn.task)
		if err != nil {
			return "", err
		}
		launcher, err := ecosystem.CurrentProcess()
		if err != nil {
			_ = e.store.CancelReservation(context.Background(), reservation.Agent.ID, reservation.Token)
			return "", err
		}
		if err := e.store.BeginLaunch(ctx, reservation.Agent.ID, reservation.Token, launcher); err != nil {
			_ = e.store.CancelReservation(context.Background(), reservation.Agent.ID, reservation.Token)
			return "", err
		}
		attempt := &spawnAttempt{}
		ctx = context.WithValue(ctx, spawnReservationKey{}, reservation)
		ctx = context.WithValue(ctx, spawnAttemptKey{}, attempt)
		out, err := e.agentTransport(ctx, args, cfg)
		if err != nil {
			// Pre-launch failures prove no child. A nonzero tmux server response from
			// our single split command also proves no pane, but cancellation does not.
			if !attempt.attempted || (!attempt.created && ctx.Err() == nil) {
				_ = e.store.FailLaunch(context.Background(), reservation.Agent.ID, reservation.Token, true)
			}
			return out, err
		}
		return out + "; address " + reservation.Agent.Address, nil
	}
	return "", fmt.Errorf("unknown agent command: %s", args[0])
}

func (e *ecosystemRuntime) waitAgent(ctx context.Context, args []string) (string, error) {
	var address string
	timeout := 60 * time.Second
	if len(args) >= 1 && args[0] != "" {
		if !validAddress(args[0]) {
			return "", fmt.Errorf("usage: kh wait [kh:<address>] [timeout_sec]")
		}
		address = args[0]
	}
	if len(args) >= 2 && args[1] != "" {
		sec, err := strconv.Atoi(args[1])
		if err != nil || sec < 1 || sec > 300 {
			return "", fmt.Errorf("wait timeout_sec must be between 1 and 300")
		}
		timeout = time.Duration(sec) * time.Second
	}
	if len(args) > 2 {
		return "", fmt.Errorf("usage: kh wait [kh:<address>] [timeout_sec]")
	}
	deadline := time.Now().Add(timeout)
	// Track active children on entry when waiting for any child to finish.
	initialActive := map[string]bool{}
	if address == "" {
		_ = e.reconcile(ctx)
		all, err := e.store.List(ctx, e.self.EcosystemID)
		if err != nil {
			return "", err
		}
		for _, a := range all {
			if a.ParentID == e.self.ID && (a.State == ecosystem.Reserved || a.State == ecosystem.Starting || a.State == ecosystem.Running || a.State == ecosystem.Stopping) {
				initialActive[a.ID] = true
			}
		}
		if len(initialActive) == 0 {
			b, err := json.Marshal(map[string]any{"status": "no_active_children"})
			return string(b), err
		}
	}
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	for {
		_ = e.reconcile(ctx)
		if address != "" {
			a, err := e.store.Resolve(ctx, e.self.EcosystemID, address)
			if err != nil {
				return "", err
			}
			status, err := e.store.TaskStatus(ctx, a.ID)
			if err != nil {
				return "", err
			}
			done := a.State != ecosystem.Reserved && a.State != ecosystem.Starting && a.State != ecosystem.Running && a.State != ecosystem.Stopping
			if done || time.Now().After(deadline) {
				b, err := json.Marshal(struct {
					ecosystem.Agent
					TaskStatus ecosystem.TaskStatus `json:"task_status"`
					TimedOut   bool                 `json:"timed_out,omitempty"`
				}{a, status, !done})
				return string(b), err
			}
		} else {
			all, err := e.store.List(ctx, e.self.EcosystemID)
			if err != nil {
				return "", err
			}
			var finished []ecosystem.Agent
			remaining := 0
			for _, a := range all {
				if !initialActive[a.ID] {
					continue
				}
				if a.State == ecosystem.Reserved || a.State == ecosystem.Starting || a.State == ecosystem.Running || a.State == ecosystem.Stopping {
					remaining++
				} else {
					finished = append(finished, a)
				}
			}
			if len(finished) > 0 || remaining == 0 || time.Now().After(deadline) {
				b, err := json.Marshal(map[string]any{
					"finished":  finished,
					"remaining": remaining,
					"timed_out": len(finished) == 0 && remaining > 0,
				})
				return string(b), err
			}
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-tick.C:
		}
	}
}

// read-only shell helpers must use the active registry address even when the
// user moves panes between windows or sessions.
func registryAddress() (string, bool) {
	if currentEcosystem != nil {
		return currentEcosystem.self.Address, true
	}
	id := os.Getenv("KH_ECOSYSTEM_AGENT_ID")
	if id == "" {
		return "", false
	}
	return "kh:" + id, true
}
