# Model/effort controls

Tune the model and reasoning effort for subsequent conversation turns.

Introduced 2026-09-28 · commit `84d64c8` (model flag; effort and in-chat controls came later).

## Current behavior

OpenAI Codex is the default provider. You can switch between Codex and Google Antigravity in the [Web UI](web-ui.md) between turns.

The Web UI saves your model and reasoning effort in `~/.kh/config.json`. When you reopen a chat, it keeps its provider. If that provider matches the one in your settings, the chat uses your latest selection.

In the terminal, use `/model` or `/effort` to check the current settings. Use `/model ID` or `/effort low|medium|high` to change them. kh saves your preferences and applies them to open chats on later turns. Command-line flags override saved settings at launch.

## Evolution

| Date | Change | Commit |
|---|---|---|
| 2026-09-28 | Introduced model selection through a CLI flag. | `84d64c8` |
| 2026-09-28 | Added configured reasoning effort and the `-effort` flag alongside model selection. | `4f09a5a` |
| 2026-09-28 | Added `/model` and `/effort` for switching mid-chat from the next message while keeping history. | `be53ef2` |
| 2026-09-29 | Persisted changes and made other open chats follow them on later messages. | `595802d` |
| 2026-10-01 | Added a backend-neutral provider contract and selector, with Codex implemented. | `60e2bd1` |
| 2026-12-22 | Added [Antigravity support](../internal/backend/backend.go) and [provider switching in the browser](../cmd/kh/ui.go). | `cc1bfbc` |
| 2026-12-30 | Fixed a bug that reset the model and effort to their startup values when [switching chats](../cmd/kh/test/ui_settings_test.go). | Working tree |

## Inspect

- [Commands](../cmd/kh/main.go), [configuration](../internal/config/config.go), and [provider tests](../cmd/kh/test/provider_test.go).
- [Provider-owned state](provider-state.md) and [worker policy inheritance](worker-lifecycle.md).

[Feature index](README.md)
