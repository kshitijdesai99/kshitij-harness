# Local plugins and hooks

Extend kh with local plugin bundles, namespaced skills and commands, and explicitly trusted lifecycle hooks.

Introduced **2026-10-30** · commit `752f184` (local plugins); bounded plugin hooks added **2026-11-07** · commit `b88255b`.

## Local plugins

A local bundle lives under a configuration directory's `plugins/<bundle>/` and needs `.claude-plugin/plugin.json` with a `name`. Standard `skills/`, `commands/`, `rules/`, `scripts/`, `references/`, and `assets/` content is indexed lazily; plugin rules act as on-demand references and do not load as startup rules.

The supported manifest subset accepts `skills`, `commands`, and `rules` as a `./relative` path or an array of paths. Custom command paths replace the standard `commands/` scan; custom skill paths supplement `skills/`. The local `rules` extension indexes lazy references alongside `rules/`. `mcpServers` can be an inline server map or a `./relative` JSON file, loaded after the bundle's `.mcp.json`, with matching server names replaced by the later declaration. Paths stay inside the local bundle, without symlinks or parent traversal. Slash expansion and MCP declarations substitute `${CLAUDE_PLUGIN_ROOT}` with the bundle directory. A `project_capability` load reports the skill directory and plugin root alongside the source text.

Plugin commands and skills are namespaced: a bundle named `demo` exposes `/demo:review`, and `commands/db/check.md` becomes `/demo:db:check`. MCP server names are prefixed with the plugin name, such as `demo:api`; connecting them uses the [MCP startup trust policy](mcp.md#mcp-and-safety).

Direct bundles load unless disabled by `enabledPlugins` in that configuration directory's settings, using a plugin name or `name@marketplace` key; local settings override settings. Version-2 `plugins/installed_plugins.json` records require an explicitly enabled qualified key and an absolute `installPath` under that same configuration directory's `plugins/` tree. User-scoped records are accepted; project and local records must match the declaring project directory.

This reads existing local bundles only; kh does not resolve marketplaces, download, install, or update plugins. Unsupported manifest fields gain no runtime behavior. Loading a command, skill, script, or other Markdown reference remains inert; the executable exception is the bounded [plugin hook subset](#plugin-hooks).

## Personal Codex hooks

To reuse your own session procedures, personal Codex hooks require two explicit gates. First, enable `codex-home` under `providers.openai.imports.hooks` in `~/.kh/config.json` (or in **Settings -> Providers & Imports**). Second, review `~/.codex/hooks.json` and its scripts, run `kh plugins list` to check the `codex-home` row and home path, and run `kh plugins trust TRUST_ID` with that row's full fingerprint before restarting kh. The grant covers the supported declarations and script contents together. Editing a script invalidates the grant; review changes before granting trust again. Project-local `.codex/hooks.json` files are ignored.

The supported subset uses command hooks for `SessionStart`, `UserPromptSubmit`, and `Stop`. Use a direct invocation such as `/usr/bin/python3 -I "$HOME/.codex/hooks/workspace.py"`. The other supported interpreters are `/bin/sh` and `/bin/bash`, with the same quoted script path and no flags. Scripts must be regular files directly under `~/.codex/hooks/`. kh checks the script fingerprint before each call and applies the same [runtime limits](#runtime-bounds) as plugin hooks.

Each root chat gets a stable `kh-` identifier derived from its session ID. A resume sends `source: resume` with the same identifier so a workspace hook can reopen the same folder. Startup and prompt hooks can supply preferences and session procedures through `additionalContext` without authorizing actions. A `systemMessage` appears as a notice. Personal hooks alone omit Claude transcript creation.

A workspace hook can use `Stop` to merge changes that the assistant staged during the turn. The hook defines the workspace location, file format, and merge behavior. kh skips saving raw messages into those records and skips triggering another turn from the personal hook's output.

## Plugin hooks

![Provider ecosystem and trust boundaries: explicit trust gate separates inert reference data from bounded hook execution](../diagrams/provider-ecosystem.svg)

[Provider ecosystem SVG](../diagrams/provider-ecosystem.svg): project and personal Codex hooks require `kh plugins trust`, opted-in provider plugins receive fingerprinted auto-trust, and reference data stays inert.

Plugin hooks implement a generic, bounded compatibility subset. Ordinary inert project plugin references load by default; executable hook discovery requires explicit `enabledPlugins` enablement. Neither project discovery nor project enablement authorizes execution, and project hook execution requires separate explicit plugin trust. An explicitly opted-in provider plugin from [user-home imports](project-configuration.md#user-home-provider-imports) receives its fingerprinted grant automatically on startup, and its hook output is handled as personal guidance. Project plugin trust applies only to executable code; Markdown text and project hook output remain reference data.

Hooks default to `hooks/hooks.json`. The manifest's `hooks` field can specify an inline hook map, a `./relative.json` path, or an array of such paths confined to the bundle. Files can wrap event maps in `{"hooks": {...}}`; each event contains matcher groups with a `hooks` array of `type: "command"` declarations. A `command` without `args` runs via `/bin/sh -c`; `command` with `args`, or a nonempty `argv` array, runs directly. Optional `env`, `timeout` in seconds, and `requiresNode` are supported. Unknown command fields, unsupported events, and unsafe paths are diagnosed and skipped.

List current plugin identities and grant or revoke a specific identity explicitly:

```bash
kh plugins list
kh plugins trust TRUST_ID
kh plugins revoke TRUST_ID
```

The grant is stored in `~/.kh/plugin-trust.json`, separately from `enabledPlugins`. Use the full fingerprint shown by `list`; it covers the plugin root, plugin identity, and normalized hook definitions. Changing those definitions invalidates the old grant. `revoke` also accepts an old identity. Environment flags and [auto approval](write-approvals.md) never override hook trust. Restart the chat to use changed startup declarations or trust grants.

**Review a plugin before trusting it.** Hook commands run with the current user's permissions and can change project files, install or alter Git hooks, launch detached processes, invoke an external recorder, or sync data to another service. Hook timeouts limit how long kh waits; they provide no containment and cannot undo file changes or stop detached descendants. Trusting hooks is separate from MCP trust and ordinary tool-call approval.

### Runtime bounds

Hooks receive JSON on stdin, including `hook_event_name`, `session_id`, `cwd`, `transcript_path`, and `stop_hook_active`; event-specific fields include `prompt`, `source`, `tool_name`, and `tool_input`. Each hook subprocess receives its own plugin's `CLAUDE_PLUGIN_ROOT`, plus `CLAUDE_PROJECT_DIR`, `CLAUDE_SESSION_ID`, and `CLAUDE_CODE_SESSION_ID`. The caller's `CLAUDE_CONFIG_DIR` remains unchanged (including when unset), preserving external Claude recorder authentication. Generic Bash receives the session and project variables with an empty `CLAUDE_PLUGIN_ROOT`. Explicit plugin tool calls must use the literal root returned by capability discovery or loading, or a command-local assignment, subject to [command approval](write-approvals.md).

Each hook defaults to **five seconds** and accepts a positive timeout of at most **30 seconds**; longer declarations are diagnosed and skipped. Stdout and stderr each have a 64 KiB limit. Exceeding output limits cancels the command; invalid JSON, nonzero exits, and timeouts become diagnostics without granting permissions or triggering automatic retries. Project-local hook output remains untrusted reference data. Output from explicitly selected user-home plugin hooks is separately framed as personal preferences and session procedures, subject to the current request and higher-priority instructions. This distinction comes from host import provenance alone. `systemMessage` and supported `additionalContext` fields are JSON-quoted with plugin and event provenance in their respective envelopes without granting approval, replacing system instructions, or changing execution policy. On lifecycle events (`SessionStart`, `UserPromptSubmit`, and `Stop`), each envelope can also include an optional bounded `skills` map (`name` to `SKILL.md` path, capped at 32 sorted entries and attached at most once per `plugin_root` per batch). Plugins with no indexed skills, `codex-home` hooks, `PreToolUse`, and `SessionEnd` omit `skills`. Lifecycle context stays in the existing non-user context container; `PreToolUse` uses the same framing in the tool result.

### Lifecycle and transcript boundary

Hooks run only in user-facing root chats with a matching trust grant; delegated workers skip hooks. Each matched hook declaration emits a compact action label even when output is empty; unmatched declarations emit none. Prompt-hook labels appear after the user message so they group with the current turn. The five supported events are:

| Event | Boundary |
|---|---|
| `SessionStart` | Once at startup, with `source` distinguishing `startup` and `resume`. |
| `UserPromptSubmit` | Each nonempty actual user message, including initial, steering, and queued input, before provider execution. |
| `PreToolUse` | Supported native edits after preflight and required approval, before mutation; Claude-compatible `Edit`, `Write`, and `MultiEdit` labels support matchers. |
| `Stop` | After a completed assistant response; may request at most one bounded continuation. |
| `SessionEnd` | Best-effort shutdown with a separate five-second budget; abrupt termination cannot guarantee delivery. |

The continuation carries `stop_hook_active` so it cannot request another continuation, and its model and tool work has a two-minute deadline. Actual steering or queued user input ends that continuation boundary and restores the caller's cancellation context. Unsupported Claude events or response features acquire no runtime behavior.

Hooks consume a separate private, Claude-compatible conversation projection, distinct from resumable provider history and the [conversation archive](saved-sessions.md#conversation-archive). It lives under `<claude-config>/projects/kh-plugin-<cwd-sha256>/<session-id>.jsonl`, using the caller's `CLAUDE_CONFIG_DIR` or `~/.claude` by default. This separate namespace lets Claude-compatible recorders find the projection by session ID without redirecting spawned processes away from authenticated configuration or overwriting native Claude transcripts. The kh namespace is `0700` and its files `0600`; existing shared configuration and project directory permissions stay unchanged. These files are unencrypted; treat the text as private before copying or syncing it.

Its conversation content includes only actual user input and completed assistant replies, excluding delegated task prompts and peer messages. Compaction leaves this projection intact, and plugin edits to it leave provider history untouched. Stable receipt IDs prevent duplicate appends; messages are limited to 1 MiB and the projection to 64 MiB. Reopening a session creates an empty current projection when only a legacy projection exists, without copying from `~/.kh/plugin-transcripts`.

### On-demand hook skills

Hook prose can refer to any plugin skill, for example "consider atlas-notes:archive before finishing." The host skips slash parsing, plugin preference selection, and automatic skill loading. Lifecycle hook envelopes (`SessionStart`, `UserPromptSubmit`, and `Stop`) attach a bounded `skills` map of the firing plugin's own indexed skill names to their `SKILL.md` paths (up to 32 entries, once per `plugin_root` per batch, omitted when empty or on `PreToolUse`) while keeping `SKILL.md` bodies lazy and inert. Fixed context framing directs the model to discover and load relevant skills through `project_capability`, then invoke normally approved tools. Skill names embedded in ordinary prose follow the same flow. Hook trust grants no approval for a skill's suggested commands.

Markdown commands and skills remain inert references without shell expansion, inline backtick execution, or command inference. Use the loaded skill's literal plugin root for an explicit Bash command when needed. For Claude-style file-writing instructions, native `edit` creates a new file with `{"path":"...","old":"","new":"..."}`; an existing file requires exact old text. Native edits retain preflight and approval before `PreToolUse`, mapping creates to `Write`, single replacements to `Edit`, and batches to `MultiEdit` per affected path.

## Evolution

| Date | Change | Commit |
|---|---|---|
| 2026-10-30 | Added local plugin bundles with namespaced skills, commands, and MCP declarations. | `752f184` |
| 2026-11-07 | Added explicitly enabled and separately trusted plugin command hooks, kh-only Claude projection namespace, and generic on-demand skill flow. | `b88255b`, `6b1e1de`, `27fb874` |
| 2026-12-09 | Removed legacy `~/.kh/plugin-transcripts` copy on reopen and recorder-specific guidance. | `b81ef13` |
| 2027-01-01 | Added double-gated personal Codex hooks (`codex-home`), opted-in user-home plugin hook execution with auto-trust, personal provenance framing, and hook deduplication. | `2924c9d`, `60c7554`, `c4cc52c`, `1a0c184`, `4c20ded` |
| 2027-01-02 | Attached bounded firing-plugin skill paths (`skills`, up to 32 entries, once per `plugin_root` per batch) to lifecycle hook envelopes (`SessionStart`, `UserPromptSubmit`, `Stop`). | `7064cc0` |

## Inspect

- Local plugins: [plugin loader](../internal/projectconfig/plugins.go), [plugin tests](../internal/projectconfig/test/plugins_test.go).
- Personal Codex hooks: [hook discovery](../internal/projectconfig/codex_hooks.go), [trust boundaries](../internal/projectconfig/test/codex_hooks_test.go), [CLI lifecycle tests](../cmd/kh/test/codex_home_hooks_test.go).
- Plugin hooks: [inert discovery](../internal/projectconfig/hooks.go), [fingerprinted trust grants](../internal/projectconfig/hooktrust.go), [discovery and trust tests](../internal/projectconfig/test/hooks_test.go), [bounded runner](../internal/pluginhooks/runner.go), [private projection](../internal/pluginhooks/transcript.go), [runner tests](../internal/pluginhooks/test/pluginhooks_test.go), [CLI lifecycle and trust commands](../cmd/kh/plugin_hooks.go), [CLI hook tests](../cmd/kh/plugin_hooks_test.go), [CLI lifecycle suite](../cmd/kh/test/plugin_lifecycle_test.go).

[Feature index](README.md)

## Decisions

- **2026-11-07 (Implemented):** Supported generic local plugin command hooks with separate `enabledPlugins` enablement and fingerprinted execution trust (`kh plugins trust`), an auth-preserving `kh-plugin-<cwd-sha256>` transcript projection under `CLAUDE_CONFIG_DIR`, and JSON-quoted untrusted provenance with on-demand `project_capability` skill loading.
- **2027-01-01 (Implemented):** Separated opted-in user-home plugin hook output as personal preferences and session procedures while keeping repository-local plugin hooks as untrusted reference data; provenance comes solely from the host's opted-in import loader.
