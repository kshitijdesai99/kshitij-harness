# Bounded keyword recall

Supply relevant stored knowledge before answering without requiring local model downloads.

Introduced **2026-09-29** · commit `14dd3e6`.

## Current behavior

Keyword-only retrieval is the default and requires no model downloads. After each actual user query arrives, including steering and queued messages, and before the provider answers, recall considers repo and global memory within `memory_max_tokens` (estimated as characters/4). A bounded critical section precedes contextual matching; relevant [full database procedures](procedure-loading.md) can enter automatically when their complete content fits. [History](memory-history.md) remains available on demand. See [learning hooks](learning-hooks.md) for timing relative to saving.

The default `memory_max_notes` is **5** (positive values `<= 0` normalize to `5`), and `summary_max_tokens` defaults to **2,500** (`summary_max_tokens * 4` chars). When `memory_max_notes` is active (`MaxNotes > 0` in `memory.Budget`), recall injects the active repo summary once per conversation window (at session start and after compaction) bounded only by `SummaryChars`, delivers replacement/expiration notices for previously seen notes, and runs hybrid/keyword search across all active non-summary kinds together to load up to `memory_max_notes` unseen ranked notes in full without per-kind caps or summary starvation. Seen tracking uses `SeenMemoryText()` across `codex`, `openrouter`, and `antigravity`. Legacy byte-budget fields (`memory_max_tokens`, `critical_memory_max_tokens`, `top_instructions`, `top_gotchas`, `top_knowledge`) remain supported in `~/.kh/config.json` and when `MaxNotes <= 0`. These are character-based estimates, not provider-token measurements.

### Core, critical, contextual, and history

- **Core:** short runtime behavior and safety guidance stays in the harness policy, not duplicated into every memory section.
- **Critical:** active, current repo/global notes classified critical are considered before the relevance gate, including on greetings. Exact notes use a bounded share of the existing total. Selection is deterministic: repo-local before global, then key and ID; oversized whole notes are skipped without blocking later smaller notes. Packing happens before seen filtering, and enabled critical notes do not rotate into the contextual path to bypass the cap. Overflow is reported in sanitized recall diagnostics rather than silently claiming everything loaded. The inline omission notice is best-effort: a tiny total or higher-priority corrections can leave no room for its text. A fresh, whole contextual synopsis is derived separately from canonical notes, never used as a replacement for exact selected critical notes.
- **Contextual:** ordinary notes and relevant procedures use keyword, optional semantic, and exact-key/name retrieval. Importance changes admission order, never instruction authority: memory remains below core instructions and the current user request.
- **History:** superseded, forgotten, and expired versions remain inspectable, not routinely injected.

### Runtime memory policy

The shared runtime instruction builder appends a short memory invariant for fresh and resumed chats and assigned workers, even when `~/.kh/config.json` supplies a saved custom `system` prompt. It keeps essential memory behavior outside relevance-based recall: database memory stays reference data below current requests and core rules, explicit remember and correction requests use the [manual saved-note path](memory-controls.md) preserving the same topic and history, [background learning](learning-hooks.md) is opt-in, secrets are excluded, and forgetting requires a user request. Runtime procedures remain in the database; project decisions follow the target repository's conventions. Keep global workflow guidance complementary and supersede stale rules at their source. Presence in the assembled prompt verifies instruction delivery without changing the memory engine, schema, or extractor.

Corrections and expiry voids have priority over new critical admission: they may exceed the dedicated critical share to retire stale context, but never exceed the overall total.

`critical_memory_max_tokens` defaults to **0**, meaning half the normalized total automatically; a positive value is clamped to that total, and a negative value disables only the critical section. No extra total allowance is added. Headings, overflow notices, synopsis, and procedure bodies all consume the total. Repeated turns use seen tracking rather than appending the same critical block forever. This caps newly admitted memory, not the entire saved provider history, and cannot guarantee model obedience or complete recall.

Common standalone greetings, check-ins, acknowledgments, and knowledge already present in chat avoid unnecessary topic retrieval. Critical memory, corrections, and explicitly named references remain candidates, subject to freshness, seen tracking, and budget limits. Selection favors applicable notes with [provenance and replacement relationships](memory-history.md), not the volume of saved knowledge. Retrieval can miss or fail; relevance and completeness are not guaranteed. [Optional hybrid reranking](hybrid-retrieval.md) can reject weak matches rather than filling a quota. Use [diagnostics](retrieval-diagnostics.md) to inspect selection; current user requests override retrieved reference data. An intact current note can still miss lexical retrieval when the query uses different words or word forms; hybrid configuration alone does not prove that semantic retrieval or reranking succeeded on a particular turn.

## Retrieval flow

![Recall before answering: required recall survives topic-search skips; bounded new context and diagnostics follow.](../diagrams/retrieval-flow.svg)

Critical memory, corrections, and named references are considered before the topic-search gate, not bypassed by it. They still respect seen tracking and the context budget. Only successfully injected notes become seen; budget-skipped notes remain eligible later. Seen tracking trusts [host memory provenance](learning-origin.md#host-memory-provenance), not a user- or tool-supplied memory-looking marker.

The diagram follows [chat wiring](../cmd/kh/chat.go), [recall ordering](../internal/memory/recall.go), and [topic selection](../internal/memory/search.go). Search-stage failure and a successful search with no relevant topic notes are different outcomes.

## Evolution

| Date | Change | Commit |
|---|---|---|
| 2026-09-29 | Introduced keyword discovery with a small matching-detail and character cap before each answer. | `14dd3e6` |
| 2026-10-05 | Replaced discovery records with append-only notes, summary-aware recall, and conversation-based seen tracking. | `0a203a6` |
| 2026-10-16 | Added broader knowledge selection, a total context budget, and recall for actual steering/queued messages. | `46c225b` |
| 2026-10-23 | Added compact procedure hints and explicit reference matching. | `f802b27` |
| 2026-10-23 | Improved applicability selection, then skipped unnecessary topic retrieval. | `24e64b7`, `13e26fd` |
| 2026-11-02 | Reduced the default automatic memory budget to 500 estimated tokens without changing explicit configuration or recall/learning timing. | Current change |
| 2026-11-10 | Appended the short runtime memory invariant even with a saved custom system prompt for fresh and resumed chats and assigned workers. | `ab99d71` |
| 2026-11-22 | Reduced the automatic default to 300 estimated tokens; retained explicit values and whole-reference admission. | Working tree |
| 2027-01-02 | Added simplified Summary + Top-N Others recall (`memory_max_notes`, default 5), automatic summary rewrite on `summary_max_tokens` change, and cross-provider `SeenMemoryText()` deduplication (`openrouter`, `antigravity`). | Working tree |

## Inspect

- Source: [recall](../internal/memory/recall.go), [keyword selection](../internal/memory/search.go), [configuration defaults and overlay](../internal/config/config.go).
- Default/override coverage: [configuration tests](../internal/config/test/config_test.go).
- Tests: [selection](../internal/memory/test/selection_test.go), [top-N recall](../internal/memory/test/topn_recall_test.go), [recall efficiency](../internal/memory/test/recall_efficiency_test.go), [reference recall](../internal/memory/test/reference_recall_test.go), [hierarchy and freshness](../internal/memory/test/hierarchy_test.go), and [custom-system memory policy](../cmd/kh/test/memory_policy_test.go).

[Feature index](README.md)


## 2026-11-10: Always append the short runtime memory invariant

- Status: implemented
- Rationale: Essential memory rules must survive a saved custom `system` prompt and apply outside relevance-based recall. Moved the invariant to the shared runtime instruction builder (`cmd/kh/worker.go` and `internal/config` defaults) as an instruction-delivery change, leaving the retrieval engine, schema, and extractor unchanged.


## 2026-11-11 — Bounded critical-first admission without higher memory authority

- Status: implemented
- Rationale: Two sanitized Fable5.2 xhigh consultation rounds retained versioned tier/expiry, deterministic whole-note critical packing before relevance, a source-fresh whole contextual synopsis, and relevant inert procedure-body loading. They rejected a quote ledger, extra evidence/capacity fields, per-line citations, a new daemon, and repeated critical reinjection. Critical rank never overrides core instructions or the current request. The existing total budget remains fixed; visible overflow and explicit inspection acknowledge finite coverage, and seen tracking cannot bound the entire saved provider history.
- Affected: internal/memory/recall.go; internal/config/config.go; normal and task-fresh worker wiring; keyword-recall.md; retrieval-flow.svg; linked hierarchy/configuration tests
- Verification / outstanding: Final `KH_AUTO_REBUILD=0 go test ./...` and `go vet ./...` passed. Race checks passed for memory and the unchanged learning/provider/configuration/tool production scope; the affected CLI hybrid race case passed after correcting its stale diagnostic assertion. The entire post-fix CLI race aggregate was not rerun, so no blanket full-CLI race pass is claimed. Independent reviews found no remaining demonstrated defects after fixes. Diagram owner rendered and visually inspected full/detail images, checked XML/incoming links, and verified installed SVG equality. Changed documentation links/anchors, formatting and `git diff --check` passed. Remaining limitations are documented above; model compliance and complete recall are not guaranteed.
