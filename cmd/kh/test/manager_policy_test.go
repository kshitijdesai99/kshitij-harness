package test

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kh/internal/ecosystem"
	"kh/internal/session"
)

// Verify instruction delivery, not model compliance or a deterministic tool ban.
func TestEcosystemRolePolicyRootResumeAndTransitions(t *testing.T) {
	binary, requests := newEcosystemProviderRequests(t, func(step int) *projectCLICall {
		switch step {
		case 2: // Fresh root and resumed root finish; a worker promotes.
			return &projectCLICall{Name: "tool_invoke", Arguments: `{"name":"agents","arguments":{"action":"set_role","role":"manager"}}`}
		case 3: // The promoted worker returns to its original role.
			return &projectCLICall{Name: "tool_invoke", Arguments: `{"name":"agents","arguments":{"action":"set_role","role":"worker"}}`}
		}
		return nil
	})
	const customSystem = "CUSTOM-SYSTEM\n\nKeep my original instructions."
	const workspaceRules = "# Binding guidance\n\nKeep all fixture whitespace and rules intact."
	projectCLIWrite(t, filepath.Join(os.Getenv("HOME"), ".kh", "config.json"), `{"system":"CUSTOM-SYSTEM\n\nKeep my original instructions.","auto":true,"memory_model":"off","memory_hybrid":false,"web_search":false}`)
	projectCLIWrite(t, "AGENTS.md", workspaceRules+"\n")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	run := func(env []string, args ...string) {
		t.Helper()
		cmd := exec.CommandContext(ctx, binary, args...)
		cmd.Stdin = strings.NewReader("")
		cmd.Env = append(os.Environ(), env...)
		if out, err := cmd.CombinedOutput(); err != nil || !strings.Contains(string(out), "PROJECT-CLI-DONE") {
			t.Fatalf("fixture %v: %s: %v", args, out, err)
		}
	}
	checkPolicy := func(label string) projectCLIRequest {
		t.Helper()
		select {
		case request := <-requests:
			if !strings.HasPrefix(request.Instructions, customSystem+"\n\n") {
				t.Errorf("%s: configured system text changed", label)
			}
			for _, want := range []string{
				workspaceRules, "Root is always manager; descendants start as workers",
				"use set_role. Follow the current role; only managers spawn",
				"Don't switch to evade delegation or become a worker with live descendants",
				"Delegate implementation and integration edits, routine tests, builds, installs, restarts, and substantial investigation/source or document exploration",
				"On promotion, hand off current execution before continuing",
				"Don't repeat delegated exploration; use concise conclusions and targeted follow-ups first",
				"Direct answers to ordinary questions, initial scoping and narrow reads for missing evidence, conflicts or verification are allowed",
				"Managers do not take over execution when workers finish or capacity is full",
				"reuse, reassign or spawn a scoped worker when able; wait, inspect or stop work if full",
				"Capacity is ecosystem-wide; never bypass admission",
				"Workers execute their scope and report conclusions, exact references, checks and uncertainty, not raw history or bulk source. They need not promote or delegate.",
				"Workers report to their parent",
				"Manager (Leader):", "Define objectives, standards and constraints", "Evaluate outcomes, decisions and gaps",
				"Improve capabilities and processes and mistake-proof the system", "durable guardrails where appropriate and authorized",
				"Worker:", "Execution: achieve the intended objective within the assigned scope and verify the result",
				"Judgment: when instructions are incomplete, make sound independent decisions within scope, safety rules and approvals",
				"escalate material ambiguity", "Learning: apply feedback to current and subsequent authorized work",
				"do not persist feedback automatically", "Existing memory opt-in and explicit user authorization still apply",
			} {
				if !strings.Contains(request.Instructions, want) {
					t.Errorf("%s instructions missing %q", label, want)
				}
			}
			assertCompactToolSchemas(t, request)
			return request
		default:
			t.Fatalf("%s: no provider request", label)
			return projectCLIRequest{}
		}
	}
	checkSnapshot := func(request projectCLIRequest, agent ecosystem.Agent, role string) {
		t.Helper()
		want := "Ecosystem at latest message: " + agent.EcosystemID + "; self: " + agent.Address + " (kh:" + agent.Name + ")"
		if agent.ParentID != "" {
			want += "; parent: kh:" + agent.ParentID
		}
		want += "; role " + role + "; "
		wire, err := json.Marshal(request.Input)
		if err != nil || len(request.Input) == 0 {
			t.Fatalf("missing request input: %v", err)
		}
		last := request.Input[len(request.Input)-1]
		payload, err := json.Marshal(last["content"])
		if err != nil || last["role"] != "developer" || !strings.Contains(string(payload), want) || strings.Count(string(wire), "Ecosystem at latest message:") != 1 || strings.Contains(request.Instructions, agent.ID) {
			t.Fatalf("wanted one transient developer snapshot with %q, got %s; err=%v", want, wire, err)
		}
	}
	run(nil, "-p", "complete root task")
	fresh := checkPolicy("fresh root")
	store, err := ecosystem.Open(ecosystem.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	original := onlyEcosystemRoot(t, store)
	checkSnapshot(fresh, original, "manager")
	// Loading the actual saved root history must preserve current runtime policy.
	savedID, err := session.Latest()
	if err != nil {
		t.Fatal(err)
	}
	run(nil, "-s", savedID, "-p", "complete resumed task")
	resumed := checkPolicy("resumed root")
	checkSnapshot(resumed, original, "manager")
	checkpoint, err := session.Load(savedID)
	if err != nil || strings.Contains(string(checkpoint), original.ID) || strings.Contains(string(checkpoint), "Ecosystem at latest message:") {
		t.Fatalf("checkpoint unreadable or contained live ecosystem metadata: %v", err)
	}
	history, _ := json.Marshal(resumed.Input)
	if !strings.Contains(string(history), "complete root task") {
		t.Fatalf("resumed provider history missing original root task: %s", history)
	}

	process, err := ecosystem.CurrentProcess()
	if err != nil {
		t.Fatal(err)
	}
	root, err := store.CreateRoot(ctx, ecosystem.RootOptions{Name: "policy-manager", MaxAgents: 3, Process: process})
	if err != nil {
		t.Fatal(err)
	}
	reservation, err := store.Reserve(ctx, root.ID, "policy-worker", "assigned coding task")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.BeginLaunch(ctx, reservation.Agent.ID, reservation.Token, process); err != nil {
		t.Fatal(err)
	}
	run([]string{"KH_ECOSYSTEM_ID=" + root.EcosystemID, "KH_ECOSYSTEM_AGENT_ID=" + reservation.Agent.ID, "KH_ECOSYSTEM_TOKEN=" + reservation.Token, "KH_PARENT=" + root.Address}, "-p", "complete worker task")
	spawned := checkPolicy("spawned worker")
	checkSnapshot(spawned, reservation.Agent, "worker")
	promoted := checkPolicy("promoted manager")
	demoted := checkPolicy("demoted worker")
	// The snapshot is from message receipt; each native result carries the
	// newer role and reuses its startup guidance on the continuation.
	checkSnapshot(promoted, reservation.Agent, "worker")
	checkSnapshot(demoted, reservation.Agent, "worker")
	for _, request := range []projectCLIRequest{resumed, spawned, promoted, demoted} {
		if fresh.PromptCacheKey == "" || request.PromptCacheKey != fresh.PromptCacheKey || request.Instructions != fresh.Instructions {
			t.Fatal("equivalent sessions/steps must share static instructions and cache key")
		}
	}
	_, roles, _ := strings.Cut(fresh.Instructions, "\nManager (Leader):\n")
	managerGuide, workerGuide, _ := strings.Cut(roles, "\nWorker:\n")
	workerGuide, _, _ = strings.Cut(workerGuide, "\n\n")
	checkTransition := func(request projectCLIRequest, callID string, role ecosystem.Role, guide string) {
		t.Helper()
		for _, item := range request.Input {
			if item["type"] != "function_call_output" || item["call_id"] != callID {
				continue
			}
			output, _ := item["output"].(string)
			state, reminder, _ := strings.Cut(output, "\n\n")
			var snapshot struct {
				Self ecosystem.Agent `json:"self"`
			}
			if err := json.Unmarshal([]byte(state), &snapshot); err != nil || snapshot.Self.Role != role || reminder != guide {
				t.Fatalf("%s: expected role %s and its startup guidance; output: %s", callID, role, output)
			}
			return
		}
		t.Fatalf("missing transition result for %s", callID)
	}
	checkTransition(promoted, "cli-call-2", ecosystem.Manager, "Manager (Leader):\n"+managerGuide)
	checkTransition(demoted, "cli-call-3", ecosystem.Worker, "Worker:\n"+workerGuide)
	worker, err := store.Get(ctx, reservation.Agent.ID)
	if err != nil || worker.Role != ecosystem.Worker {
		t.Fatalf("demotion not applied: %+v: %v", worker, err)
	}
	// The same operation through the CLI remains a pure JSON snapshot, without
	// the native tool's instruction reminder or tool-result snapshot suffix.
	cmd := exec.CommandContext(ctx, binary, "set_role", "manager")
	cmd.Stdin = strings.NewReader("")
	cmd.Env = append(os.Environ(), "KH_ECOSYSTEM_ID="+root.EcosystemID, "KH_ECOSYSTEM_AGENT_ID="+root.ID)
	out, err := cmd.CombinedOutput()
	var snapshot struct {
		Self ecosystem.Agent `json:"self"`
	}
	if err != nil || json.Unmarshal(out, &snapshot) != nil || snapshot.Self.Role != ecosystem.Manager {
		t.Fatalf("CLI set_role JSON contract changed: %s: %v", out, err)
	}
}
