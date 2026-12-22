# Web UI

Embedded single-binary local browser workspace for kh, with tmux-free headless workers, multi-provider switching, session management, and dedicated Memory, Stats, and Config views.

Introduced **2026-12-22**.

![kh Web UI with nested worker delegation and inline image rendering](../web-ui.jpg)

## Current behavior

Run `kh ui` to start a loopback HTTP + SSE server (default `http://127.0.0.1:4820`, falling back to an ephemeral loopback port) serving the embedded React + Vite frontend from `internal/webui/dist/`.

- **Single-binary delivery**: Frontend assets are compiled into `internal/webui/dist/` and embedded directly into the `kh` binary via `//go:embed`.
- **Multi-provider & live catalogs**: Switch between **OpenAI (Codex)** and **Antigravity (`agy`)** in place without starting a new session; prior conversation context is carried over automatically. Model pickers load live provider catalogs. Reasoning effort is shown as a dropdown for OpenAI and automatically synced from Antigravity effort-suffixed model slugs.
- **Sessions sidebar**: Browse, search, fork, compact, and delete sessions. Auto-generated titles use `gemini-helium-low` when available. Worker sessions (`role: "subagent"`) nest cleanly under their parent session rather than cluttering top-level sessions, and deleting a parent cleans up its nested child sessions.
- **Clean chat timeline & reactive delegation**: Startup bootstrap diagnostics and memory traces stay out of the chat timeline (surfaced via a glowing Memory icon when recall is used and the **Stats** page). Delegated workers run headlessly in the background without blocking the manager; when a worker finishes, the harness silently wakes the manager to present the verified outcome while keeping full worker transcripts in the nested sidebar session and **Workers** drawer.
- **Inline workspace images & files**: Generated images and files saved in the workspace render inline via `/api/file` (restricted to the active workspace and `/tmp`, blocking `.env` and credential paths) with click-to-zoom lightbox support.
- **Dedicated pages**:
  - **Memory & Learning**: Browse, search, add, forget, and pin critical memories, plus toggle hybrid retrieval and background learning.
  - **Stats**: Inspect bootstrap diagnostics, loaded project config, MCP connectors, turn token/timing metrics, and last memory recall trace.
  - **Config**: View and persist all `~/.kh/config.json` parameters with validation.
- **Headless workers**: `kh ui` sets `KH_HEADLESS_WORKERS=1` so spawned workers communicate over private Unix domain sockets (`/tmp/kh-w-<uid>-<hash>.sock`) and log to `~/.kh/workers/<id>.log` with zero tmux dependency. The root UI process also runs a headless peer receiver so mid-task `agents send` messages reach the active manager.

## Security

- Binds strictly to loopback (`127.0.0.1`).
- Mutating HTTP endpoints enforce same-origin checks against `Origin` / `Sec-Fetch-Site`.
- `/api/file` resolves symlinks and confines reads to the workspace root and `/tmp`, rejecting `.env*` files.

## Evolution

| Date | Change | Commit |
|---|---|---|
| 2026-12-22 | Added embedded Web UI (`kh ui`), tmux-free headless workers, Antigravity + OpenAI live model catalogs, nested worker sessions, async `delegate` wakeup, dedicated Memory/Stats/Config pages, and inline workspace image serving. | Current change |

## Inspect

- [Web UI wiring](../cmd/kh/ui.go) and [headless worker transport](../cmd/kh/headless.go)
- [HTTP/SSE server & embedded assets](../internal/webui/)
- [Frontend source](../web/src/)
- [Antigravity provider](../internal/provider/antigravity/) and [Codex catalog](../internal/provider/codex/catalog.go)
- [Server tests](../internal/webui/test/server_test.go) and [headless worker tests](../cmd/kh/test/headless_worker_test.go)

[Feature index](README.md)
