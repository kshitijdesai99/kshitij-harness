# Setup and updates

Install kh from source, connect a model provider, start a session, and keep your local build up to date.

## Prerequisites

Required:

- Unix environment with `/bin/bash` (macOS or Linux)
- Go 1.25 or later (matches [`go.mod`](go.mod))
- Git

Optional:

- `tmux` to run terminal workers in separate panes ([tmux chats](features/tmux-chats.md))
- `agy` CLI to use Google Antigravity
- Node.js and `npm` when editing frontend source under `web/` (prebuilt assets live in `internal/webui/dist/`)
- Chromium or Brave for [Browser use](features/browser-use.md)

## 1. Clone and build

Clone the repository and build the binary from the repository root:

```bash
git clone https://github.com/kshitijdesai99/kshitij-harness.git
cd kshitij-harness
go build -o kh ./cmd/kh
```

To run `kh` from any directory, symlink the binary onto your `PATH`:

```bash
mkdir -p ~/.local/bin
ln -sf "$(pwd)/kh" ~/.local/bin/kh
```

Keep the source checkout in place so kh can rebuild itself automatically on startup. If you move the checkout later, point `KH_SOURCE_DIR` at the new path.

## 2. Connect a provider

Log in to at least one model provider:

```bash
./kh login codex                 # OpenAI ChatGPT/Codex OAuth (alias: openai)
./kh login antigravity           # optional: Google Antigravity via agy (alias: agy)
./kh login openrouter            # optional: OpenRouter API key (or set OPENROUTER_API_KEY)
```

You can also save API keys and toggle providers under **Settings -> Providers & Imports** in the [Web UI](features/web-ui.md).

## 3. Start your first session

Open the local Web UI or start a terminal chat from any project folder:

```bash
./kh ui                          # open local Web UI at http://127.0.0.1:4820
./kh                             # start an interactive terminal chat
```

Use `./kh --help` for command-line flags and `/help` inside chat for slash commands. See [Web UI](features/web-ui.md), [saved sessions](features/saved-sessions.md), and the [feature index](features/README.md) for daily controls.

## 4. Optional configuration

Store personal defaults in `~/.kh/config.json`:

```json
{ "effort": "high" }
```

Command-line flags override saved settings.

- **Command approvals:** automatic command approval is enabled by default. Review [approval controls](features/write-approvals.md) to require prompts (`--auto=false` or `/auto off`) and understand filesystem boundaries.
- **Project and home imports:** workspace discovery stays local by default. Opt into personal skills, plugins, hooks, rules, and MCP servers through [user-home provider imports](features/project-configuration.md#user-home-provider-imports) and [local plugins and hooks](features/plugins-and-hooks.md).
- **Memory and learning:** keyword recall works out of the box. Enable [hybrid retrieval](features/hybrid-retrieval.md) and [background learning](features/learning-hooks.md) when needed.

## 5. Receiving updates

Pull the latest commits in your kh checkout:

```bash
cd /path/to/kshitij-harness
git pull
```

- **Automatic startup rebuild:** starting a new kh session rebuilds the invoked binary from your local checkout before launching. Set `KH_AUTO_REBUILD=0` to skip automatic rebuilds. See [startup rebuild](features/startup-rebuild.md) for full details.
- **Manual rebuild:** run `kh --rebuild` (or `go build -o kh ./cmd/kh` in the checkout) to rebuild immediately and exit.
- **Web UI auto-reload:** a running `kh ui` server watches its executable directory for a new binary. Once active turns finish, it restarts on the same address and session, and connected browsers reload automatically. Set `KH_UI_AUTO_RELOAD=0` to disable automatic reloads. See [Web UI](features/web-ui.md#how-it-runs).
- **Running terminal chats:** open terminal chats keep their running build. Exit with `Ctrl-D` on empty input, then resume with `kh -r` (latest session in the folder) or `kh -s SESSION_ID`.
- **Changes:** review dated [release notes](release-notes/) after pulling updates.
