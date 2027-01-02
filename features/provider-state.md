# Provider separation and resumable state

Each provider manages its own conversation history so you can resume a session without rerunning earlier commands.

Introduced **2026-09-28** · commit `84d64c8` (provider-owned history contract; persistence followed that day).

## Current behavior

kh registers model providers through the [`ProviderModule` registry](../internal/backend/registry.go), supporting OpenAI Codex (`openai`, alias `codex`), Google Antigravity (`agy`, alias `antigravity`), and OpenRouter (`openrouter`), alongside the asset-only `local` module. Model providers implement the [provider interface](../internal/provider/provider.go) for running turns, saving state, restoring checkpoints, replaying conversations, and exposing seen memory text for cross-provider deduplication.

When you switch providers between turns in the [Web UI](web-ui.md), kh preserves and passes recent messages and selected tool output to the new provider. The handoff is limited in size, so earlier details may be omitted.

## State lifecycle

![Provider-owned state: supplied inputs, completion or rollback, checkpoint, and replay](../diagrams/provider-state.svg)

[Codex](../internal/provider/codex/client.go) records user input and tool results before generating a reply. If a step fails or you cancel it, Codex keeps those inputs and discards the incomplete reply and unpaired calls. You may still see partial output in the terminal. [Connection recovery](connection-recovery.md#current-behavior) retries selected failures.

[Antigravity](../internal/provider/antigravity/client.go) runs through the local `agy` command and uses its own tools. Its checkpoint includes the conversation ID, model, reasoning effort and message history.

[OpenRouter](../internal/provider/openrouter/) streams Chat Completions over SSE, discovers models from `/models`, authenticates via `OPENROUTER_API_KEY` or `~/.kh/openrouter.key`, and supports native title generation alongside OpenAI.

`Save` writes provider state to a JSON checkpoint. `Load` restores it and `Replay` displays the conversation without running tools again. kh keeps [long-term memory](knowledge-store.md) and the [conversation archive](saved-sessions.md#conversation-archive) separate. The archive may include interrupted output and is never loaded as provider context.

See [Codex streaming](../internal/provider/codex/stream.go) and [retry handling](../internal/provider/codex/retry.go) for the implementation. The [stream](../internal/provider/codex/test/stream_test.go), [flush](../internal/provider/codex/test/flush_test.go) and [retry](../internal/provider/codex/test/retry_test.go) tests cover these cases.

## Evolution

| Date | Change | Commit |
|---|---|---|
| 2026-09-28 | Initial provider contract kept wire history inside the backend. | `84d64c8` |
| 2026-09-28 | Added save/load and resumable chat. | `3354dc0` |
| 2026-09-28 | Added replay of earlier conversation on resume. | `3e21914` |
| 2026-10-01 | Decoupled orchestration and hardened incomplete-step handling. | `60e2bd1` |
| 2026-10-04 | Consolidated the Codex adapter and backend selection. | `17cb8d1` |
| 2026-11-02 | Observe public conversation events separately from provider wire history; keep interrupted archive output distinct from completed checkpoints. | `7617897` |
| 2026-12-22 | Added [Antigravity support](../internal/backend/backend.go) and [provider switching in the browser](../cmd/kh/ui.go). | `cc1bfbc` |
| 2027-01-01 | Introduced the pluggable [`ProviderModule` registry](../internal/backend/registry.go) and registered the [OpenRouter provider](../internal/provider/openrouter/). | `ea2285d`, `beca53d` |
| 2027-01-01 | Added native `GenerateTitle` support for OpenRouter and OpenAI. | `1bfd1e0` |
| 2027-01-01 | Preserved provider-switch handoff context and fixed `window_tokens`, timestamps, and hook deduplication. | `4c20ded` |
| 2027-01-02 | Added cross-provider `SeenMemoryText()` deduplication for OpenRouter and Antigravity. | `319a5ad` |

## Inspect

- [Provider contract](../internal/provider/provider.go), [`ProviderModule` registry](../internal/backend/registry.go), [conversation-event contract](../internal/provider/events.go), [Codex stream handling](../internal/provider/codex/stream.go), and [OpenRouter provider](../internal/provider/openrouter/)
- [Stream tests](../internal/provider/codex/test/stream_test.go)
- [Provider-owned history](architecture.md#provider-owned-history) and [saved sessions](saved-sessions.md)

[Feature index](README.md)
