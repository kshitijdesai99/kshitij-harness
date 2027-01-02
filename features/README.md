# Features

Each guide covers how to use a feature, its limits and how it has changed. Start with the [Web UI](web-ui.md) or [terminal](chat-modes.md), then explore [delegation](native-agents.md) and [memory](knowledge-store.md).

**Introduced** gives the first implementation date in Git. **What followed** highlights later changes. The index began with commit `dee1c86`, reviewed on 25 October 2026. The linked guides reference commits and relevant tests. Check the latest results before relying on a test outcome.

Shared guides include [architecture](architecture.md), [development](development.md) and [documentation maintenance](CONTRIBUTING.md).

## Execution and context

| Feature | Introduced | What followed |
|---|---|---|
| [Execution loop](execution.md) | 2026-09-28 | Steering, provider separation, user-message hooks |
| [Shell commands](shell.md) | 2026-09-28 | Output handling, OS-permission filesystem access, explicit verified-state Git push |
| [Structured editing](editing.md) | 2026-09-28 | Validated batches and cross-folder edits |
| [Web search](web-search.md) | 2026-09-28 | Visible search/open/find actions; hosted schema activated on demand |
| [Browser use](browser-use.md) | 2026-12-31 | Isolated `WorkflowBrowser` worker via native Go CDP (`chromedp`), origin approvals, and host-verified facts |
| [Repository map (retired)](repository-map.md) | 2026-09-28 | Opt-in from 2026-09-29; removed 2026-12-09 in favor of on-demand inspection |
| [Project configuration](project-configuration.md) | 2026-10-30 | Workspace-local `.claude`, `.codex`, and `.agents` discovery, opt-in user-home imports, target workspaces, and assignment foundations |
| [Local plugins and hooks](plugins-and-hooks.md) | 2026-10-30 | Namespaced plugin bundles, explicitly trusted bounded lifecycle hooks, and double-gated personal Codex hooks |
| [MCP connections and OAuth](mcp.md) | 2026-10-30 | Stdio and Streamable HTTP servers, startup trust, `/connector` inventory, and native HTTP OAuth |
| [Tool discovery and compact context](tool-discovery.md) | 2026-11-03 | On-demand `tool_registry` / `tool_invoke`, deferred web search activation, and `/project diagnostics` |

## Interactive control

| Feature | Introduced | What followed |
|---|---|---|
| [Chat and headless modes](chat-modes.md) | 2026-09-28 | Interactive default and explicit `-p` mode |
| [Steering and stopping](steering.md) | 2026-09-28 | Reply interruption and safer cleanup |
| [Input composition and history](input.md) | 2026-10-01 | Multiline drafts, isolated peer delivery, safe draft redraw |
| [Model and effort settings](model-settings.md) | 2026-09-28 | Persistent settings across chats, `/provider [id]`, and multi-provider switching |
| [Help](help.md) | 2026-09-28 | Contextual, tool-less one-off help |

## Sessions and branches

| Feature | Introduced | What followed |
|---|---|---|
| [Saved sessions](saved-sessions.md) | 2026-09-28 | Replay, previews, provider-owned JSON checkpoints and append-only JSONL archives |
| [Running tmux chats](tmux-chats.md) | 2026-09-29 | Fresh independent sessions on launch |
| [Chat branches](chat-branches.md) | 2026-10-05 | Right-pane forks and `/new` |
| [Context compaction](compaction.md) | 2026-10-04 | Tool-less enforcement, persistence fixes; interaction archives stay separate |

## Delegation

| Feature | Introduced | What followed |
|---|---|---|
| [Native agents](native-agents.md) | 2026-09-29 | Recursive roles, bounded handoffs, task-fresh reuse, headless Unix-socket workers, and non-blocking `delegate` |
| [Worker lifecycle and policy](worker-lifecycle.md) | 2026-09-29 | Opt-in idle-worker reuse, fenced task leases, retirement and shared live-agent cap |
| [External coding CLIs](external-clis.md) | 2026-09-28 | Documented coordination through shell tools |

## Memory and learning

| Feature | Introduced | What followed |
|---|---|---|
| [Knowledge store](knowledge-store.md) | 2026-09-29 | Append-only typed notes |
| [Memory history and provenance](memory-history.md) | 2026-10-05 | Discussion provenance and stale-update checks |
| [Memory inspection and forgetting](memory-controls.md) | 2026-09-29 | Version inspection, importance and expiry controls |
| [Learning hooks](learning-hooks.md) | 2026-10-05 | Steering coverage and selective extraction |
| [Learning queue and summaries](learning-queue.md) | 2026-10-05 | Context-aware extraction, importance classification and fresh whole-source summaries |
| [Learning-origin protections](learning-origin.md) | 2026-10-16 | Mixed-peer input, whole-run exclusion, host-only memory provenance |

## Retrieval and procedures

| Feature | Introduced | What followed |
|---|---|---|
| [Keyword recall](keyword-recall.md) | 2026-09-29 | Bounded critical-first hierarchy, Summary + Top-N Others recall, and cross-provider deduplication |
| [Hybrid retrieval](hybrid-retrieval.md) | 2026-10-16 | Unified 8-bit ONNX Harrier/GTE [runtime](hybrid-runtime.md) and applicability scoring |
| [Retrieval diagnostics](retrieval-diagnostics.md) | 2026-10-23 | Candidate scores, rejection and fallback details |
| [Procedure learning](procedure-learning.md) | 2026-10-23 | No later changes at baseline |
| [Procedure loading](procedure-loading.md) | 2026-10-23 | Relevance diagnostics and autonomous population |
| [Procedure portability](procedure-portability.md) | 2026-10-23 | Autonomous learning populates shareable references |

## Safety

| Feature | Introduced | What followed |
|---|---|---|
| [Shell sandbox (retired)](shell-sandbox.md) | 2026-09-28 | Removed 2026-10-31; OS permissions now govern filesystem access |
| [Command approvals](write-approvals.md) | 2026-09-28 | Default-on auto policy; folder grants removed |
| [Edit path safety](edit-path-safety.md) | 2026-09-28 | Pinned-file integrity without folder confinement |

## Presentation and visual input

| Feature | Introduced | What followed |
|---|---|---|
| [Markdown and math](markdown.md) | 2026-10-05 | Distinct commentary/stats, unified tool styling, correct hyphen wrapping |
| [Terminal feedback](terminal-feedback.md) | 2026-10-01 | Activity indicators, commentary, peer colors, URLs, live descendant counts and roles |
| [Turn metrics](turn-metrics.md) | 2026-09-28 | Thinking/context metrics, corrected TTFT and assignment phase timings |
| [Images](images.md) | 2026-09-30 | Visual input (`view_image`), clipboard attachments, and native provider image generation (`generate_image`) |
| [Web UI](web-ui.md) | 2026-12-22 | Embedded single-binary browser workspace (`kh ui`), multi-provider switching, nested worker sessions, and Memory/Stats/Config views |
| [Visual companion](visual-companion.md) | 2026-10-29 | Root-session marimo ownership survives worker exit; external artifacts and shared cache |

## Reliability and updates

| Feature | Introduced | What followed |
|---|---|---|
| [Provider state and boundaries](provider-state.md) | 2026-09-28 | `ProviderModule` registry, Codex, Antigravity, and OpenRouter checkpoints, conversation events, and provider switching |
| [Authentication and connection recovery](connection-recovery.md) | 2026-09-28 | Retry/idle handling and expired-token recovery |
| [Rebuild and updates](startup-rebuild.md) | 2026-10-04 | Automatic rebuild/re-exec at startup |
| [Managed hybrid runtime](hybrid-runtime.md) | 2026-10-23 | Unified ONNX `/embed` and `/rerank` helper, sequential single-session loading, and revision fencing |

## Using and maintaining this catalog

- For how the systems connect, see [architecture](architecture.md); for setup, see the [project README](../README.md); for implementation/test conventions, see [development](development.md).
- For recent changes across features, see [dated release notes](../release-notes/). Feature pages keep the history of their own capability.
- Follow the [maintenance guide](CONTRIBUTING.md) when adding, changing, splitting, replacing, or retiring a feature. Keep detailed history out of this index.
