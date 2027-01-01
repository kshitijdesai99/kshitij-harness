# Context compaction

Extend a long conversation by replacing its working context with a summary.

Introduced **2026-10-04** · commit `c8de1bf`.

## Current behavior

- On Codex requests, when total wire input exceeds 64 KiB (or on explicit `/compact`), newly recorded successful tool text before the latest two user messages is shown as a marked excerpt of at most 1 KiB per eligible result. Missing provenance, failures, exact references, and images are preserved; call/result IDs and ordering do not change. This projection does not modify the saved checkpoint. No automatic provider compaction call is added.
- `/compact` requests a tool-less summary and saves the resulting session.
- Cancellation or summary failure preserves the original history. If the later save fails, context is already compacted and the error reports that distinction. The summarizing request cannot execute local tools or use web search.
- Summarization is not lossless. A separate [JSONL conversation archive](saved-sessions.md#conversation-archive) preserves newly recorded interactions: compaction never replaces or deletes that log and does not archive its synthetic summarization request or response. Older unrecorded history is not backfilled, and the archive is not used to resume the session.

## Compaction lifecycle

![Compaction lifecycle and failure boundaries](../diagrams/compaction-lifecycle.svg)

Compaction summarizes a private copy with `tool_choice: "none"`, validates that the text is usable and reduces context, then replaces live history before saving. Cancellation or failure before replacement retains the original. Persistence failure after replacement reports an error without rolling back compacted live context.

## Evolution

| Date | Change | Commit |
|---|---|---|
| 2026-10-04 | Added `/compact`, provider summarization, and cancellation/failure coverage. | `c8de1bf` |
| 2026-10-17 | Hardened tool-less compaction, feedback, and persistence handling. | `77639f2` |
| 2026-11-02 | Keep the append-only interaction archive independent of compacted JSON state and exclude synthetic summary traffic. | Working tree (uncommitted) |
| 2026-11-22 | Excerpt older ordinary tool text in requests, including explicit `/compact`, without changing saved state. | Working tree |
| 2027-01-01 | Gate automatic older tool clipping on > 64 KiB wire input (always active for `/compact`) to avoid busting prompt cache on small histories. | Current change |

## Inspect

[Compaction implementation](../internal/provider/codex/compact.go) · [Provider tests](../internal/provider/codex/test/compact_test.go) · [CLI tests](../cmd/kh/test/compact_test.go) · [Saved sessions](saved-sessions.md)

[Feature index](README.md)
