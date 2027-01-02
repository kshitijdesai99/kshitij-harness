# Diagram index

Find existing system views and their owning feature pages. See [visual explanation standards](../features/CONTRIBUTING.md#visual-explanations) for maintenance guidance.

## Existing diagrams

| SVG | Purpose | Owning feature page |
|---|---|---|
| [Agent coordination](agent-coordination.svg) | Manager/worker direction, messaging, and shared files. | [Native agents](../features/native-agents.md) |
| [Browser use boundary](browser-use-boundary.svg) | Isolated browser worker, native CDP profiles/sandboxes, origin guardrails, and host-verified facts. | [Browser use](../features/browser-use.md) |
| [Procedure flow](procedure-flow.svg) | Learned references, explicit loading, and separate execution. | [Procedure loading](../features/procedure-loading.md) |
| [Compaction lifecycle](compaction-lifecycle.svg) | Context replacement, persistence, and failure boundaries. | [Compaction](../features/compaction.md) |
| [Conversation lifecycle](conversation-lifecycle.svg) | Save, resume, attach, fork, and fresh-chat relationships. | [Saved sessions](../features/saved-sessions.md) |
| [Learning flow](learning-flow.svg) | Eligible events, background jobs, and guarded memory saves. | [Learning hooks](../features/learning-hooks.md) |
| [Memory architecture](memory-architecture.svg) | Answer-time recall and separate background learning. | [System architecture](../features/architecture.md) |
| [Provider ecosystem](provider-ecosystem.svg) | Workspace-local discovery, opt-in user-home imports, trust boundary, and inert data vs bounded hooks. | [Project configuration](../features/project-configuration.md), [Local plugins and hooks](../features/plugins-and-hooks.md) |
| [Provider state](provider-state.svg) | Multi-provider wire history, rollback, checkpoints, replay, and bounded handoff. | [Provider state](../features/provider-state.md) |
| [Retrieval flow](retrieval-flow.svg) | Default Summary + Top-N Others recall, cross-provider deduplication, and `#id` trace. | [Keyword recall](../features/keyword-recall.md) |
| [Session archive](session-archive.svg) | Separate append-only JSONL conversation archive and resumable provider state snapshots. | [Saved sessions](../features/saved-sessions.md#conversation-archive) |
| [Turn steering](turn-steering.svg) | Turn execution, ordered tool results, and submitted steering. | [Execution](../features/execution.md) |
| [Visual companion](visual-companion.svg) | Session-owned servers, retained artifacts, and shared cache. | [Visual companion](../features/visual-companion.md) |
| [Web UI and headless workers](webui-and-headless-workers.svg) | Loopback HTTP/SSE server, embedded React UI live reload, security boundaries, and Unix-socket workers. | [Web UI](../features/web-ui.md), [Native agents](../features/native-agents.md) |

## Possible later views — not created

Edit-batch validation/write boundaries, memory-topic lifecycle, helper lifecycle, presentation flow, and startup-rebuild/settings propagation are candidates only. Simple commands, configuration, and release notes remain text; this is not a second feature inventory.
