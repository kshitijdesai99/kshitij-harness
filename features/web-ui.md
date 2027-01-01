# Web UI

Run `kh ui` to open a local browser workspace. You can switch providers, review worker sessions and manage saved knowledge without installing tmux.

Introduced **2026-12-22** · commit `cc1bfbc`.

![kh Web UI with nested worker delegation and inline image rendering](../web-ui.jpg)

## Current behavior

The browser opens at `http://127.0.0.1:4820` by default. If the port is busy, kh picks another local port and prints the address in the terminal. Use `kh ui -no-open` to start the server without opening a browser.

- **Providers.** Switch between OpenAI Codex and Google Antigravity between turns. The new provider receives recent messages and selected tool output from the same session. The model picker loads each provider’s live catalogue. Choose reasoning effort directly for Codex. For Antigravity, kh uses the effort specified in the model name when available.
- **Sessions.** Search, fork, compact or delete chats in the sidebar. Worker sessions appear under their parent. Deleting the parent also removes its child sessions. kh uses `gemini-helium-low` for automatic titles when available.
- **Workers.** Continue chatting while workers run. The manager receives a notification when a worker finishes. Open the nested session or the **Workers** drawer to review its work.
- **Files.** View workspace images inline and click to enlarge them. The `/api/file` endpoint restricts access as described [below](#security).
- **Memory & Learning.** Search, add, forget or pin critical notes. You can also enable hybrid retrieval and background learning. The Memory icon indicates when kh used recall.
- **Stats.** Monitor live telemetry refreshed over SSE: last turn and context fill, cumulative session and workspace analytics, recent turns, knowledge store and hybrid ONNX retrieval health, tool call leaderboard, worker capacity and phase timings, bootstrap prompt budget, provider catalogs, MCP connectors, and project configuration.
- **Config.** Review and save settings in `~/.kh/config.json`. kh validates changes before saving.

### Equations in replies

Use `\(x^2\)` or `$x^2$` for inline expressions and `\[x^2\]` or `$$x^2$$` for display equations. KaTeX renders supported expressions in live and reopened replies. Inline code and ordinary fenced code blocks keep the original examples. Wide display equations scroll horizontally.

### How it runs

Vite builds the React frontend into `internal/webui/dist/`. Go embeds those assets in the kh binary with `//go:embed`. The local server streams updates through server-sent events.

`kh ui` watches its own executable directory through OS file events (`kqueue` on macOS, `inotify` on Linux). When a new binary lands, the server waits until the active turn is idle, frees its listening address, and execs the new binary on the same address and session with `--no-open` and `KH_AUTO_REBUILD=0`. Connected browsers compare `build_id` on SSE `state` reconnect and reload automatically. Set `KH_UI_AUTO_RELOAD=0` to disable automatic restarts.

`kh ui` sets `KH_HEADLESS_WORKERS=1`. [Background workers](native-agents.md) communicate over private Unix sockets (`/tmp/kh-w-<uid>-<hash>.sock`) and write logs to `~/.kh/workers/<id>.log`. The main process receives `agents send` messages while a task is running.

## Security

- The server listens on loopback (`127.0.0.1`) by default. Keep this default for local use. The `-addr` flag overrides the listening address.
- Mutating HTTP endpoints enforce same-origin checks against `Origin` / `Sec-Fetch-Site`.
- `/api/file` resolves symlinks and confines reads to the workspace, the system temporary directory and `/tmp`. It rejects `.env` and `.env.*` files.

## Evolution

| Date | Change | Commit |
|---|---|---|
| 2026-12-22 | Added embedded Web UI (`kh ui`), tmux-free headless workers, Antigravity + OpenAI live model catalogs, nested worker sessions, async `delegate` wakeup, dedicated Memory/Stats/Config pages, and inline workspace image serving. | `cc1bfbc` |
| 2027-01-01 | Added backslash math delimiters and same-line double-dollar display equations. Incomplete blocks wait for their closing delimiter during streaming. | Working tree |

## Inspect

- [Web UI wiring](../cmd/kh/ui.go) and [headless worker transport](../cmd/kh/headless.go)
- [HTTP/SSE server & embedded assets](../internal/webui/)
- [Frontend source](../web/src/), [TeX parser](../web/src/components/remarkTex.ts) and [rendering tests](../web/test/markdown.test.mjs) (`npm test` from `web/`)
- [Antigravity provider](../internal/provider/antigravity/) and [Codex catalog](../internal/provider/codex/catalog.go)
- [Server tests](../internal/webui/test/server_test.go) and [headless worker tests](../cmd/kh/test/headless_worker_test.go)

[Feature index](README.md)
