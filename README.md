# kh

kh is a coding agent harness built in Go. You can use it in the terminal or a local browser to edit code, run commands and delegate work across agents.

The main agent can assign independent tasks to background workers while you continue the conversation. For example, one worker can investigate a failing test while another reviews a related change. You can inspect each worker’s session in the browser and ask the main agent to verify the results.

kh supports OpenAI Codex, Google Antigravity, and OpenRouter. You can switch providers between turns in the [Web UI](features/web-ui.md), inspect and generate [images](features/images.md), and recall relevant project knowledge across sessions.

![kh Web UI with nested worker delegation and inline image rendering](web-ui.jpg)

![kh terminal showing rendered Markdown responses](sample.png)

## Setup

See [SETUP.md](SETUP.md) for full first-time installation, `PATH` setup, prerequisites, and configuration.

Quick start on Unix (`/bin/bash`) with Go 1.25 or later:

```bash
go build -o kh ./cmd/kh
./kh login codex                 # ChatGPT/Codex login; no API key
./kh login antigravity           # optional: Google Antigravity (`agy`) login
./kh login openrouter            # optional: OpenRouter API key (or set OPENROUTER_API_KEY)
```

## Use

```bash
./kh ui                         # embedded local Web UI (http://127.0.0.1:4820)
./kh                            # interactive terminal chat
./kh "fix the failing tests"     # task, then stay in chat
./kh -p "fix the failing tests"  # headless task, then exit
./kh -r                         # resume this folder's latest session
./kh --sessions                 # list saved sessions
./kh -s SESSION_ID              # resume a specific session
```

Run `./kh --help` for command-line options or `/help` in chat. You can [redirect an active turn](features/steering.md), [compact a long conversation](features/compaction.md) or [resume a saved session](features/saved-sessions.md). The [feature index](features/README.md) covers [input](features/input.md), [tmux chats](features/tmux-chats.md) and other controls.

## Updates

Pull the latest commits in your checkout. New sessions rebuild kh automatically from local source, `kh ui` reloads when a new binary lands, and open terminal chats keep their current build until restarted. See [SETUP.md](SETUP.md#5-receiving-updates), [startup rebuild](features/startup-rebuild.md), and [dated release notes](release-notes/).

## Configuration and safety

To change the defaults, add the settings you want to override to `~/.kh/config.json`.

```json
{ "effort": "high" }
```

Command-line flags override saved settings. See [project configuration](features/project-configuration.md) for skills in `.claude`, `.codex` and `.agents` and slash commands, [local plugins and hooks](features/plugins-and-hooks.md) for bundles and lifecycle hooks, and [MCP](features/mcp.md) for Model Context Protocol tools.

**Commands run with automatic approval by default.** kh can access files anywhere your operating system permissions allow, including outside the launch folder. Review [approval controls](features/write-approvals.md) before delegating work and [inspect the workspace](features/project-configuration.md#target-workspaces) when targeting another project.

## Memory and agents

![Memory overview: recall for answers and selective background learning](diagrams/memory-architecture.svg)

The [memory overview](diagrams/memory-architecture.svg) shows how kh retrieves knowledge and learns from conversations.

kh stores [versioned notes](features/knowledge-store.md) and [reusable procedures](features/procedure-loading.md) in SQLite, separately from chat history. Before each reply, it prioritises critical notes and retrieves relevant context within a token budget. [Keyword search](features/keyword-recall.md) works without model downloads. [Hybrid retrieval](features/hybrid-retrieval.md) and [background learning](features/learning-hooks.md) are optional.

Ask the main agent to delegate when you want parallel work. [Native workers](features/native-agents.md) share project files, so coordinate changes to the same files. You can also use [external coding tools](features/external-clis.md) such as Claude Code.

## Contributing

Coding agents should start at [AGENTS.md](AGENTS.md). Read [architecture](features/architecture.md), [development](features/development.md), and [documentation maintenance](features/CONTRIBUTING.md) before making changes.

## License

kh is licensed under the MIT + No Capture License (MITNC-1.1) (`LicenseRef-MITNC-1.1`, source-available). See [LICENSE](LICENSE) for the full text.
