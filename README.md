# kh

A lightweight coding harness with agent delegation and a database-backed memory architecture for continuous learning and relevant context retrieval.

You set the direction; the main agent manages the work, delegates implementation and inspection to native headless or tmux workers or external coding tools such as Claude Code, and coordinates verification of their results. Workers execute scoped tasks so routine implementation and inspection stay off the main chat's plate.

kh provides both a terminal workflow and an embedded local browser workspace (`kh ui`), with OpenAI (Codex) and Antigravity (`agy`) providers, shell commands, file edits, native image generation & inspection, shared memory, and non-blocking agent delegation. The manager model is the working philosophy, not a guarantee of automatic delegation.

Start with the [feature index](features/README.md) to see what exists, when it began, and what followed. Each feature page owns its operating instructions, limitations, development history, and source/test evidence.

![kh Web UI with nested worker delegation and inline image rendering](web-ui.jpg)

![kh terminal showing rendered Markdown responses](sample.png)

## Setup

Requires Go 1.24+ and Unix with `/bin/bash`. The embedded Web UI (`kh ui`) and headless workers require no tmux; install tmux only if you want tmux-backed terminal agent panes.

From this checkout:

```bash
go build -o kh ./cmd/kh
./kh login codex                 # ChatGPT/Codex login; no API key
./kh login antigravity           # optional: Google Antigravity (`agy`) login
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

Run `./kh --help` for CLI options or `/help` in chat. See [Web UI](features/web-ui.md), [input](features/input.md), [steering](features/steering.md), [images](features/images.md), and [compaction](features/compaction.md) for chat controls; [saved sessions](features/saved-sessions.md) and [tmux chats](features/tmux-chats.md) explain how to continue work.

## Updates

Session startup rebuilds from local sources; already-running chats keep their current build. See [rebuild and updates](features/startup-rebuild.md) for requirements, controls, and restart instructions, and [dated release notes](release-notes/) for changes.

## Configuration and safety

Optionally create `~/.kh/config.json`, specifying only overrides:

```json
{ "effort": "high" }
```

CLI flags override configuration. See [project configuration](features/project-configuration.md) for `.agents`/`.claude` configuration, on-demand skills, local plugins, slash commands, and MCP capabilities (`.agent` remains an alias). Automatic command approval is on by default. Filesystem access is unrestricted by kh and subject to OS permissions, including outside the launch folder. Read [approval controls](features/write-approvals.md) before running autonomous work; use [workspace inspection](features/project-configuration.md#target-workspaces) before working in another target.

## Memory and agents

![Memory overview: recall for answers and selective background learning](diagrams/memory-architecture.svg)

[Memory overview SVG](diagrams/memory-architecture.svg): answers use relevant recall; opt-in learning saves useful lessons separately. See [architecture](features/architecture.md) for system boundaries.

kh retrieves useful knowledge with provenance and can learn selectively from conversations when opted in. Runtime notes and reusable procedures live in the database, separately from chat history and these docs. See [knowledge storage](features/knowledge-store.md), [learning](features/learning-hooks.md), [retrieval](features/keyword-recall.md), and [procedures](features/procedure-loading.md). Keyword search works without model downloads; hybrid retrieval is optional.

Ask kh to delegate independent work, then integrate and verify the results. See [native agents](features/native-agents.md) for coordination and [external coding CLIs](features/external-clis.md) for shell-based integration.

## Contributing

Coding agents should start at [AGENTS.md](AGENTS.md). Read [architecture](features/architecture.md), [development](features/development.md), and [documentation maintenance](features/CONTRIBUTING.md) before making changes.
