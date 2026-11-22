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
func TestEcosystemManagerPolicyRootResumeAndPromotion(t *testing.T) {
	binary, requests := newEcosystemProviderRequests(t, func(step int) *projectCLICall {
		if step == 2 { // Fresh root and resumed root finish; a worker promotes.
			return &projectCLICall{Name: "tool_invoke", Arguments: `{"name":"agents","arguments":{"action":"set_role","role":"manager"}}`}
		}
		return nil
	})
	const customSystem = "CUSTOM-SYSTEM\n\nKeep my original instructions."
	const workspaceRules = "# Binding guidance\n\nKeep all fixture whitespace and rules intact."
	projectCLIWrite(t, filepath.Join(os.Getenv("HOME"), ".kh", "config.json"), `{"system":"CUSTOM-SYSTEM\n\nKeep my original instructions.","auto":true,"memory_model":"off","memory_hybrid":false,"web_search":false,"map_cap":0}`)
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
	// The snapshot is from message receipt; the promotion tool result below
	// carries the newer role on this same-message continuation.
	checkSnapshot(promoted, reservation.Agent, "worker")
	for _, request := range []projectCLIRequest{resumed, spawned, promoted} {
		if fresh.PromptCacheKey == "" || request.PromptCacheKey != fresh.PromptCacheKey || request.Instructions != fresh.Instructions {
			t.Fatal("equivalent sessions/steps must share static instructions and cache key")
		}
	}
	encoded, _ := json.Marshal(promoted.Input)
	for _, want := range []string{`\"role\":\"manager\"`, "Manager role: hand any existing coding or execution task to workers before continuing", "routine tests, builds, installation and restart execution", "no workers are active or capacity is full", "Delegate substantial investigation and source/document exploration", "Once delegated, do not independently repeat broad exploration", "use concise worker conclusions and targeted follow-ups first", "Initial scoping and narrow reads for specific missing evidence, conflicts or verification remain allowed", "Workers return conclusions, exact references, checks and uncertainty, not raw history or bulk source"} {
		if !strings.Contains(string(encoded), want) {
			t.Errorf("promotion result missing %q: %s", want, encoded)
		}
	}
	worker, err := store.Get(ctx, reservation.Agent.ID)
	if err != nil || worker.Role != ecosystem.Manager {
		t.Fatalf("promotion not applied: %+v: %v", worker, err)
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
