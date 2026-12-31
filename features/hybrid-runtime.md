# Managed hybrid helper

Bound local retrieval-model contention while keeping optional hybrid search recoverable.

Introduced **2026-10-23** · commit `6fc58c6`.

## Current behavior

This helper supports [optional hybrid retrieval](hybrid-retrieval.md), which owns setup requirements, mode controls, and keyword fallback behavior.

Managed runtime files live in `~/.kh/hybrid` (private Python 3.10+ venv, model cache, ready marker, and lock file). The unified ONNX helper installs `onnxruntime`, `tokenizers`, `numpy`, and `huggingface-hub` and serves both `/embed` and `/rerank` on `127.0.0.1:11435`. Ollama and PyTorch are removed from the managed runtime.

To stay under 1.5 GB combined peak RSS, the HTTP helper runs at most one active role worker subprocess (`embed` or `rerank`) under `inference_lock`, terminating the old worker before spawning the next role so the OS reclaims memory cleanly. Each worker loads a single ONNX `InferenceSession` on `CPUExecutionProvider` with `enable_cpu_mem_arena=False`, `enable_mem_pattern=False`, and `ORT_ENABLE_BASIC`. Each `/embed` and `/rerank` request has a 25-second client budget, including up to 16 seconds waiting for `inference_lock` and 8 seconds for inference.

The runtime authenticates helper revisions across both `/embed` and `/rerank`. Startup keeps another build's helper running; mismatched requests fail explicitly so stale prompts or models are never used silently. Explicit hybrid setup can gracefully upgrade an authenticated owned helper. Unknown listeners and legacy helpers stay untouched and require a manual stop. [Retrieval diagnostics](retrieval-diagnostics.md) expose helper and fallback status.

## Evolution

| Date | Change | Commit |
|---|---|---|
| 2026-10-23 | Added opt-in hybrid memory and the managed local runtime. | `6fc58c6` |
| 2026-10-23 | Bounded reranker contention and request timeouts. | `d49942b` |
| 2026-10-23 | Fixed hybrid worker bursts. | `5581835` |
| 2026-10-23 | Fenced helper revisions and authenticated upgrades. | `13e26fd` |
| 2026-12-31 | Replaced the PyTorch reranker and Ollama setup with a unified ONNX helper serving `/embed` and `/rerank` under sequential single-session loading and shared revision fencing. | Working tree |

## Inspect

- [Runtime](../internal/hybrid/runtime.go) and [helper](../internal/hybrid/reranker.py)
- [Runtime tests](../internal/hybrid/test/runtime_test.go) and [helper tests](../internal/hybrid/test/helper_test.py)
- [Hybrid setup and fallback](hybrid-retrieval.md)

[Feature index](README.md)
