# Web UI

Run `kh ui` to open a local browser workspace. You can switch providers, review worker sessions and manage saved knowledge without installing tmux.

Introduced **2026-12-22** · commit `cc1bfbc`.

![kh Web UI with nested worker delegation and inline image rendering](../web-ui.jpg)

## Current behavior

The browser opens at `http://127.0.0.1:4820` by default. If the port is busy, kh picks another local port and prints the address in the terminal. Use `kh ui -no-open` to start the server without opening a browser.

- **Providers.** Switch between registered model providers (`openai`, `agy`, and `openrouter`) between turns. The new provider receives recent messages and selected tool output from the same session. A metadata-driven `ModelPicker` uses provider capabilities from `GET /api/providers` and live catalogs from `/api/models`, showing effort controls (`capabilities.effort_levels`) only for providers that support reasoning effort.
- **Sessions.** Search, fork, compact or delete chats in the sidebar. Worker sessions appear under their parent. Deleting the parent also removes its child sessions. kh generates automatic titles natively on OpenAI and OpenRouter, and uses `gemini-helium-low` on Antigravity when available.
- **Workers.** Continue chatting while workers run. The manager receives a notification when a worker finishes. Open the nested session or the **Workers** drawer to review its work.
- **Session imports and activity.** Open **Plugins**, **Skills**, **Hooks** or **Rules** beside the workspace in the top bar to see the exact names imported for the session. Each badge counts the entries in its list. Empty categories stay hidden. Hover over the MCP count for server names. As the window narrows, controls move closer together and then wrap onto new rows. Open lists follow their buttons and stay inside the window horizontally. Hook executions appear in the compact, expandable activity groups with their source and lifecycle event. A successful model-initiated skill load is labeled **Skill loaded · name**; commands are labeled **Command loaded**, and unknown capabilities, loading, failed or incomplete requests have corresponding neutral labels. User-invoked slash skills retain their badge on the user message.
- **Files.** View workspace images inline and click to enlarge them. The `/api/file` endpoint restricts access as described [below](#security).
- **Memory & Learning.** Search, add, forget or pin critical notes, and jump directly to active notes from clickable `#id` tokens in the **Last recall trace** banner (switching repo/global scope and clearing filters automatically). Each card shows its `#id` badge (`summary` and `reference` cards hide the importance toggle), and the Retrieval Pipeline card displays `memory_max_notes` and `summary_max_tokens`. You can also enable hybrid retrieval and background learning. The Memory icon indicates when kh used recall.
- **Stats.** Monitor live telemetry refreshed over SSE: last turn and context fill, cumulative session and workspace analytics, recent turns, knowledge store and hybrid ONNX retrieval health, tool call leaderboard, worker capacity and phase timings, bootstrap prompt budget, provider catalogs, MCP connectors, and project configuration.
- **Config.** Review and save settings in `~/.kh/config.json`. kh validates changes (including `provider` and `memory_provider` against registered model providers) before saving. Under **Memory & Retrieval**, configure **Summary Max Tokens** (`summary_max_tokens`; changing this asynchronously rewrites the repo summary to fit) and **Retrieved Notes (Others)** (`memory_max_notes`). Under **Providers & Imports**, toggle provider `enabled` flags, save write-only API keys (`POST /api/providers/{id}/key`), and opt into user-home `skills`, `plugins`, `hooks`, `rules`, and `mcp` imports across `openai`, `agy`, and the asset-only `local` module (all unchecked by default; see [user-home provider imports](project-configuration.md#user-home-provider-imports)). Hook rows display `Trusted` or `Untrusted` status, and granting hook trust still requires CLI `kh plugins trust`. Under **Background Learning**, set **Learning Provider** (`memory_provider`) independently of the active chat provider (`gpt-6.2-sol` is the default custom model suggestion).

### Equations in replies

Use `\(x^2\)` or `$x^2$` for inline expressions and `\[x^2\]` or `$$x^2$$` for display equations. KaTeX renders supported expressions in live and reopened replies. Multi-line `\[ ... \]` blocks parse at the Markdown block level so standalone `=` or `-` lines, blank lines, headings, and blockquote markers stay inside the equation, and unclosed blocks stay plain text while streaming. Inline code and ordinary fenced code blocks keep the original examples. Wide display equations scroll horizontally.

### How it runs

![Web UI and headless workers: single-binary loopback HTTP/SSE server, security boundary, and Unix-socket worker transport](../diagrams/webui-and-headless-workers.svg)

[Web UI and headless workers SVG](../diagrams/webui-and-headless-workers.svg): `kh ui` serves embedded React assets over loopback HTTP/SSE, enforces same-origin and `/api/file` boundaries, and coordinates headless workers via private Unix sockets and `~/.kh/ecosystem.db`.

Vite builds the React frontend into `internal/webui/dist/`. Go embeds those assets in the kh binary with `//go:embed`. The local server streams updates through server-sent events.

`kh ui` watches its own executable directory through OS file events (`kqueue` on macOS, `inotify` on Linux). When a new binary lands, the server waits until the active turn is idle, frees its listening address, and execs the new binary on the same address and session with `--no-open` and `KH_AUTO_REBUILD=0`. Connected browsers compare `build_id` on SSE `state` reconnect and reload automatically. Set `KH_UI_AUTO_RELOAD=0` to disable automatic restarts.

`kh ui` sets `KH_HEADLESS_WORKERS=1`. [Background workers](native-agents.md) communicate over private Unix sockets (`/tmp/kh-w-<uid>-<hash>.sock`) and write logs to `~/.kh/workers/<id>.log`. The main process receives `agents send` messages while a task is running.

## Security

- The server listens on loopback (`127.0.0.1`) by default. Keep this default for local use. The `-addr` flag overrides the listening address.
- Mutating HTTP endpoints enforce same-origin checks against `Origin` / `Sec-Fetch-Site`.
- `/api/file` resolves symlinks and confines reads to the workspace, the system temporary directory and `/tmp`. It rejects `.env` and `.env.*` files.
- `POST /api/providers/{id}/key` is write-only: keys are saved locally (`0600` for `~/.kh/openrouter.key`) and omitted from `GET /api/providers` and `GET /api/config` responses.

## Evolution

| Date | Change | Commit |
|---|---|---|
| 2026-12-22 | Added embedded Web UI (`kh ui`), tmux-free headless workers, Antigravity + OpenAI live model catalogs, nested worker sessions, async `delegate` wakeup, dedicated Memory/Stats/Config pages, and inline workspace image serving. | `cc1bfbc` |
| 2027-01-01 | Added backslash math delimiters and same-line double-dollar display equations. Incomplete blocks wait for their closing delimiter during streaming. | `2924c9d` |
| 2027-01-01 | Added `GET /api/providers`, `POST /api/providers/{id}/key`, capability-driven `ModelPicker`, **Providers & Imports** opt-in controls across `openai`, `agy`, and `local`, and **Learning Provider** (`memory_provider`) settings. | `1b3f2de`, `85ff2b4` |
| 2027-01-01 | Reused the searchable `ModelPicker` in Background Learning settings and added native `GenerateTitle` for OpenRouter and OpenAI. | `a3f8092`, `1bfd1e0` |
| 2027-01-01 | Added chat-level active session import indicators, compact hook execution steps, and skill-load labels in the activity timeline. | `1a0c184` |
| 2027-01-02 | Replaced the separate chat import row with [top-bar import dropdowns](../release-notes/2027-01-02.md) using worker-style count badges, responsive wrapping (with at least 12 px spacing before the provider group), and measured button anchoring. | `3516bdb` |
| 2027-01-02 | Simplified **Memory & Retrieval** settings (`summary_max_tokens` and `memory_max_notes`), added `#id` badges and clickable **Last recall trace** note-ID navigation on the Memory page, and wired automatic summary rewrite on budget changes. | `319a5ad` |
| 2027-01-02 | Hid the importance toggle on `summary` and `reference` cards in the Memory view. | `b2ceb4a` |
| 2027-01-02 | Added block-level parsing for multi-line `\[ ... \]` display math so standalone `=` or `-` lines, blank lines, and other Markdown block markers stay inside KaTeX equations, while unclosed streaming blocks stay plain text without Setext heading flicker. | Pending |

## Inspect

- [Web UI wiring](../cmd/kh/ui.go) and [headless worker transport](../cmd/kh/headless.go)
- [HTTP/SSE server & embedded assets](../internal/webui/)
- [Frontend source](../web/src/), [TeX parser](../web/src/components/remarkTex.ts) and [rendering tests](../web/test/markdown.test.mjs) (`npm test` from `web/`)
- [Provider registry](../internal/backend/registry.go), [OpenRouter provider](../internal/provider/openrouter/), [Antigravity provider](../internal/provider/antigravity/) and [Codex catalog](../internal/provider/codex/catalog.go)
- [Metadata-driven model picker](../web/src/components/ModelPicker.tsx), [settings page](../web/src/components/SettingsPage.tsx), [provider import helpers](../web/src/providerImports.ts), and [provider UI tests](../web/test/providers.test.mjs)
- [Session import and activity rendering tests](../web/test/sessionIndicators.test.mjs) cover the import dropdown labels and lists, direct and registry-wrapped capability loads, failure/loading states, and hook folding.
- [Import placement check](../web/test/importPlacement.browser.mjs): with Playwright and Chromium available, run `node web/test/importPlacement.browser.mjs http://127.0.0.1:PORT` against an isolated built UI session with all four categories loaded. It checks counts against list entries, control visibility, provider spacing, resizing with Rules open and opening without an implicit anchor.
- [Server tests](../internal/webui/test/server_test.go), [provider endpoint tests](../cmd/kh/ui_providers_test.go), and [headless worker tests](../cmd/kh/test/headless_worker_test.go)

[Feature index](README.md)
