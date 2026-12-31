# Local hybrid retrieval

Find related lessons beyond exact keywords and rerank them for applicability.

Introduced **2026-10-16** · commit `46c225b` (semantic/keyword hybrid support). Managed Qwen setup and reranking followed on **2026-10-23**, commit `6fc58c6`.

## Current behavior

Hybrid retrieval is opt-in through `/memory hybrid on`; keyword-only retrieval remains the default. Explicit setup downloads and verifies 8-bit ONNX `onnx-community/harrier-oss-v1-0.6b-ONNX` (using asymmetric query instruction prefixing with raw document text) and 8-bit ONNX `onnx-community/gte-multilingual-reranker-base` through the unified local ONNX helper on `127.0.0.1:11435`. Managed setup requires Python 3.10+ with venv support; Ollama and PyTorch are no longer required. Startup uses cached models only. `/memory hybrid off` restores keywords without deleting models or vectors; open chats apply changes on their next message.

Optional `memory_embedding_url`, `memory_embedding_model`, and `memory_reranker_url` configuration settings remain supported to override defaults. Custom embedding overrides continue to use Ollama `/api/embed`. The `notes_vectors` cache fills lazily during semantic searches with bounded backfill for missing or changed vectors. Rows are isolated by model key, so existing `qwen3-embedding:0.6b` vectors stay untouched while Harrier vectors backfill lazily.

Applicability filtering can return zero relevant notes when candidates score below the calibrated rerank thresholds (`minRerankRelevance = 0.35`, `minRerankFraction = 0.5`). Embedding or reranking failures fall back to keywords with stage-specific notices; [retrieval diagnostics](retrieval-diagnostics.md) expose fallback status. Retry `/memory hybrid on` to repeat setup and verification. The [managed helper](hybrid-runtime.md) owns runtime files, contention limits, and revision/upgrade policy.

## Retrieval path

See the [retrieval flow](keyword-recall.md#retrieval-flow) for the required-recall path and optional topic search. A model-stage failure uses keyword fallback; a successful relevance filter can select zero topic notes without triggering fallback. Neither outcome removes corrections, named-reference hints, or summary-required notes already selected within budget.

## Evolution

| Date | Change | Commit |
|---|---|---|
| 2026-10-16 | Introduced embeddings, lazy vector caching, and keyword/semantic hybrid search with fallback. | `46c225b` |
| 2026-10-23 | Added opt-in managed Qwen embedding/reranking setup and chat controls. | `6fc58c6` |
| 2026-10-23 | Bounded local contention/timeouts and corrected worker bursts. | `d49942b`, `5581835` |
| 2026-10-23 | Improved applicability filtering and exposed retrieval diagnostics. | `24e64b7` |
| 2026-10-23 | Fenced helper revisions and avoided unnecessary retrieval. | `13e26fd` |
| 2026-12-31 | Switched managed hybrid mode to 8-bit ONNX Harrier embeddings and GTE reranking through the unified local ONNX helper, removing Ollama and PyTorch. | Working tree |

## Inspect

- Source: [semantic search](../internal/memory/semantic.go), [HTTP embedder](../internal/memory/embedder.go), [reranker](../internal/memory/rerank.go), [ranking](../internal/memory/search.go), [managed runtime](../internal/hybrid/runtime.go).
- Tests: [hybrid search](../internal/memory/test/hybrid_test.go), [embedder](../internal/memory/test/embedder_test.go), [rerank](../internal/memory/test/rerank_test.go), [relevance](../internal/memory/test/relevance_test.go), [runtime](../internal/hybrid/test/runtime_test.go).

[Feature index](README.md)

## 2026-12-31: Unified 8-bit ONNX Harrier and GTE hybrid retrieval

- Status: implemented
- Rationale: Moved managed hybrid mode to `microsoft/harrier-oss-v1-0.6b` (`onnx-community/harrier-oss-v1-0.6b-ONNX`) and `Alibaba-NLP/gte-multilingual-reranker-base` (`onnx-community/gte-multilingual-reranker-base`) in 8-bit ONNX via `onnxruntime`. This removes Ollama and PyTorch from managed setup and keeps combined peak RSS under 1.5 GB through sequential single-session loading. Calibrated rerank cutoffs to `minRerankRelevance = 0.35` and `minRerankFraction = 0.5`.
- Affected: `internal/hybrid/runtime.go`, `internal/hybrid/reranker.py`, `internal/memory/embedder.go`, `internal/memory/rerank.go`, `internal/memory/semantic.go`, `cmd/kh/memory.go`, `web/src/components/SettingsPage.tsx`, `features/hybrid-retrieval.md`, `features/hybrid-runtime.md`, and linked tests.
- Verification / outstanding: Go and Python test suites cover asymmetric embedding, revision fencing, sequential single-session loading, rerank threshold calibration, and Ollama override compatibility. Known limitation: the GTE cross-encoder can score indirect policy queries conservatively compared with direct topical matches.
