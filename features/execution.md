# Model/tool loop

Work through a request by alternating model replies and executable tool batches.

Introduced 2026-09-28 · commit `84d64c8`.

## Current behavior

Automatic: the runner asks the provider for the next step until no tool calls remain. Tool batches run concurrently and results return in call order. Tools share files, so dependent work requires coordination rather than relying on call ordering. The model is prompted to reuse known tool contracts, batch independent descriptions and targeted reads, and stop when sufficiently verified. This reduces avoidable model requests without limiting legitimate tool rounds or bypassing approvals.

Ordinary successful tool-result text shares an **8 KiB budget per batch**, with short results prioritized. Longer outputs show explicit head/tail excerpts and a clipping notice; never use an excerpt as the exact `old` text for an edit. Prefer narrow reads; [shell exact capture](shell.md#current-behavior) is available within its own cap. Errors, shell failure diagnostics, complete registry/workspace/project/memory references, and attached image data are excluded; an exceptionally wide batch can also exceed the budget just from clipping notices. Archives retain the original tool result as captured. The model receives one small, request-only ecosystem status for the latest message rather than a snapshot on every tool result; consult `agents` for current status.

## Turn execution and steering

![Turn execution and steering: execution, ordered tool results, and submitted steering](../diagrams/turn-steering.svg)

Solid blue arrows carry execution and results; dashed purple arrows carry submitted steering. Each nonempty message passes through pasted-image processing and `BeforeMessage` before `Provider.Step`. Image or hook failure aborts that message. Empty-message tool-result steps skip the hook.

A reply with tool calls starts a concurrent batch. The runner waits for every tool and preserves call order and IDs in the results supplied to the next step. No calls completes the turn. Queued steering takes the message path while retaining those results for the same next step; results are paired in provider history, not discarded.

Enter during a reply cancels it and waits for provider cleanup before processing the new message. Enter during tools waits for the batch instead. Neither path undoes completed side effects. See [steering controls](steering.md).

Verified against [`Runner.Run`, `step`, and `runAll`](../internal/agent/loop.go), public [steering tests](../internal/agent/test/loop_test.go), and [message-hook/order tests](../internal/agent/test/message_hook_test.go).

## Evolution

| Date | Change | Commit |
|---|---|---|
| 2026-09-28 | Introduced the model/tool loop with concurrent, ordered results. | `84d64c8` |
| 2026-10-01 | Separated backend protocol/state from runner orchestration. | `60e2bd1` |
| 2026-10-16 | Added a pre-message hook for actual initial, steering, and queued messages, preserving completed tool results on hook failure. | `46c225b` |
| 2026-11-22 | Guided batching, bounded ordinary model-facing result text, and stopped accumulating live ecosystem metadata in history. | Working tree |

## Inspect

- [Runner](../internal/agent/loop.go), [output budget coverage](../internal/agent/test/output_budget_test.go), and [hook/order tests](../internal/agent/test/message_hook_test.go).
- [Architecture and turn loop](architecture.md#application-and-turn-loop).

[Feature index](README.md)


## 2026-11-22 — Reduce routine chat model work without a hard context or round limit

- Status: implemented
- Rationale: Prompt for batching and contract reuse, bound ordinary result text, and keep one live ecosystem hint out of history. Preserve tool pairing, approvals, exact sources, diagnostics and canonical DB memory. Reduce default recall and require opt-in for background provider work; keep manual saves and provider compaction explicit so routine turns do not silently trigger extra requests.
- Affected: Execution, shell capture, Codex context/history and turn metrics, recall defaults, opt-in learning and their canonical feature guides.
- Verification / outstanding: Focused loop/provider/config/CLI tests and KH_AUTO_REBUILD=0 go test ./... passed; go vet ./... and git diff --check passed. Local fixtures verify one default response request, opt-in learning, explicit versioned corrections, retry/incomplete usage, bounded tool-less compaction with hosted history, and trusted plugin Bash execution through both dispatch paths. Live token/quota changes and model compliance were not measured; 5k remains a design target.
