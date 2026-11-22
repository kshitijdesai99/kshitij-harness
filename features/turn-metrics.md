# Turn metrics

Expose response latency and context costs alongside each turn.

Introduced **2026-09-28** · commit `0316225`.

## Current behavior

Per-turn statistics show foreground Codex response requests (including retry attempts and attempts not completed), time to first token (TTFT), elapsed time, reported fresh and cached input, output and reasoning, and the latest reported context (input plus output on the last request that reported usage). Token totals sum usage reported for all attempts, including incomplete or failed replies that report it, not just the last step. If some attempts do not report usage, the display shows coverage rather than estimating missing tokens. The attempt count is local to the transport: it includes requests that fail to reach the server and is not a count of billed calls. Auth refresh, catalog lookups, child sessions, explicit `/compact`, hosted search sub-actions, and [opt-in background learning](learning-hooks.md) are outside the turn count. Quota is not currently reported by this display; cache hits and context occupancy do not establish how much quota was used.

The context count does not wait for a model limit. The first statistics read with usage starts a bounded background catalog lookup, at most once per Codex provider instance. Later turns can display the limit for the selected model if it is available; pending, failed, or missing results leave the context count visible without a limit or percentage. The lookup does not refresh credentials or change usage totals.

The [roughly 5,000-token routine-context target](project-configuration.md#compact-context-and-tool-discovery) is not a universal history cap or a guaranteed measured total. Binding guidance, user input, loaded references, tool results, and accumulated conversation history can increase actual context; use provider-reported turn metrics to assess a real request.

An identical-prompt provider comparison reported **2,239 input tokens without hosted web search** versus **6,703 with it**, with zero tool calls in either run. This isolates hosted-schema overhead for that comparison, not the full CLI greeting or a universal saving. A subsequent fresh full CLI greeting using the unchanged real-HOME configuration exited successfully and displayed **2.3k input tokens** (rounded to 0.1k), with zero tool or hosted-search actions. That CLI reading is distinct from the exact controlled comparison.

## Assignment phase timings

Native `inspect`/`peek` adds `task_status` with the current lease, assignment status, reusable-worker flag, and `timings_ms`: `startup_ms`, `context_ms`, `execution_ms`, and `report_ms`. These host-side task measurements are separate from provider TTFT, token accounting, and billing. `startup_ms` measures setup inside the task-worker entry point for its initial task, not the entire parent-to-child launch or launcher rebuild. `context_ms` measures foundation resolution and, for model tasks, successful provider/tool/MCP setup before the turn; `execution_ms` measures the model turn itself or the Git workflow including its approval wait. `report_ms` measures final output preparation/flushing, not the subsequent registry write or timing notice. Reservation resets phase values for a new generation; task completion stores its measurements under the process- and generation-fenced lease. A zero value can mean a phase was not measured, not proof that it cost nothing.

The goal for [verified-state Git push](shell.md#verified-git-push) is roughly ten seconds to push and confirm an already-committed, previously checked change under normal conditions. This is a design target, **not a latency guarantee or a measured benchmark result**. Git hooks, credentials, network conditions, startup and source validation can change elapsed time. The [foundation cache](project-configuration.md#assignment-foundations) avoids reparsing on validated hits, but validation still performs filesystem I/O; caching alone is not evidence of a speedup.

## Evolution

| Date | Change | Commit |
|---|---|---|
| 2026-09-28 | Added TTFT, elapsed time, and input/cached/output token statistics. | `0316225` |
| 2026-09-28 | Added thinking-token reporting. | `6c5ea3e` |
| 2026-09-28 | Corrected TTFT timing. | `b1d3055` |
| 2026-09-28 | Added context used/limit reporting. | `8ad92f0` |
| 2026-10-16 | Gave statistics distinct visual styling. | `efde4fb` |
| 2026-11-03 | Distinguished the fresh-session baseline target and controlled hosted-schema comparison from actual CLI turn usage. | Current change |
| 2026-11-05 | Added assignment phase timing metadata separate from provider turn statistics. | Current change |
| 2026-11-22 | Distinguished local attempts, provider-reported usage coverage, fresh/cached input, and latest measured context. | Working tree |
| 2026-11-22 | Moved the optional Codex context-window catalog lookup off the foreground turn path. | Working tree |

## Inspect

- [Turn display](../cmd/kh/chat.go) and [provider metrics contract](../internal/provider/provider.go)
- [Codex usage accounting tests](../internal/provider/codex/test/turn_budget_test.go) and [nonblocking catalog regression](../internal/provider/codex/test/window_test.go)
- [Assignment timing boundaries](../cmd/kh/worker.go), [status and timing storage](../internal/ecosystem/tasks.go), [lease/timing coverage](../internal/ecosystem/test/tasks_test.go)
- [Presentation and context](architecture.md#presentation-and-context)

[Feature index](README.md)


## 2026-11-22 — Keep Codex context limits off the foreground turn path

- Status: implemented
- Rationale: Context-window limits are optional display data; usage accounting must not wait on the model catalog. Reuse one bounded snapshot per provider even across model changes, and do not refresh credentials for this lookup.
- Affected: Codex statistics and optional catalog authentication; turn metrics display behavior.
- Verification / outstanding: Local fake-transport tests covered a blocked request, exact usage and consumption, model switching, a missing model, and non-refresh of a near-expiry token. Codex package passed the race detector. No live account or paid request was used.
