# Project configuration

Use `.claude` and `.agents` for project configuration, plus `.codex/skills` for skills. Related capabilities live in [local plugins and hooks](plugins-and-hooks.md), [MCP connections and OAuth](mcp.md), [tool discovery](tool-discovery.md), and [keyword recall](keyword-recall.md).

Introduced **2026-10-30** · commit `752f184`.

Project content acts as inert reference data and grants no execution authority or approval bypass. Script or command execution still uses ordinary tools subject to [command approvals](write-approvals.md) and OS permissions. **Restart kh to refresh startup configuration**; resuming a saved session preserves the running process state.

## Discovery and precedence

- Session startup uses `LoadOptions{SkipHomeAncestors: true}` to read workspace-local ancestor directories below `$HOME` (and from the filesystem root through the startup working directory when outside `$HOME`), skipping `$HOME` and ancestors at or above it. This works inside and outside Git repositories; see [user-home provider imports](#user-home-provider-imports) for opting into personal home assets.
- At each ancestor, plain `CLAUDE.md` then `AGENTS.md` entry points load before dot-directory configuration. More specific locations override less specific ones. At the same level, kh searches `.claude`, then `.codex`, then `.agents`, and the last matching definition wins. Move any configuration from the retired `.agent` directory into `.agents` after checking for conflicts.
- Under project `.codex`, kh reads only `skills/<name>/SKILL.md` from visible skill directories, skipping internal skills (such as `.system`), settings, MCP declarations, and session data. [Personal Codex hooks](plugins-and-hooks.md#personal-codex-hooks) use separate home-only discovery.
- Each of the three roots accepts a directory symlink at `skills/<name>`. Linking `~/.codex/skills/review` to a checkout containing a regular `SKILL.md` exposes `/review`. Home links may point outside `$HOME`; project links must resolve within the directory containing the configuration root. kh reads only the regular `SKILL.md` file in a linked directory, names the command from the link, and reports broken links in `/project diagnostics`.
- Trash directories, root metadata/log/lock/database files, saved chats, plans, environment snapshots, and caches are skipped. Only the supported [local plugin layout](plugins-and-hooks.md#local-plugins) loads.

## User-home provider imports

![Provider ecosystem and trust boundaries: workspace-local discovery, opt-in user-home imports, explicit trust gate, and inert reference data vs bounded hook execution](../diagrams/provider-ecosystem.svg)

[Provider ecosystem SVG](../diagrams/provider-ecosystem.svg): workspace discovery stays local by default, user-home imports require explicit opt-in per provider module, and hook execution requires separate trust.

User-home assets remain unchecked by default and load only when explicitly opted into `providers.<id>.imports` in `~/.kh/config.json` (or under **Settings -> Providers & Imports** in the [Web UI](web-ui.md)) while `providers.<id>.enabled` is active (`true` when unset). Read-only scanners discover available items per provider module:

- **`openai` (alias `codex`):** `~/.codex/skills/<name>/SKILL.md`, `~/.codex/AGENTS.md`, `~/.codex/rules/*.md`, `~/.codex/plugins/cache/` bundles, `~/.codex/hooks.json` (`codex-home`), and `~/.codex/mcp.json` or `~/.codex/.mcp.json` (plus `config.toml` servers).
- **`agy` (alias `antigravity`):** `~/.gemini/config/plugins/<name>/` (nested skills, rules, commands, MCP declarations, and supported hook files; Antigravity `PreInvocation` maps to user-prompt submission), `~/.gemini/config/skills` and `~/.gemini/skills`, `~/.gemini/GEMINI.md` and `~/.gemini/config/rules/*.md`, plus `~/.gemini/mcp.json`, `~/.gemini/.mcp.json`, and `~/.gemini/config/mcp.json`.
- **`local` (asset-only):** shared `~/.agents`, `~/.claude`, `~/AGENTS.md`, `~/CLAUDE.md`, and `~/.mcp.json` (`Capabilities.Models` is `false`).

## Target workspaces

OS permissions govern filesystem access. Before working in another repository or folder, inspect its applicable guidance and capabilities with `workspace` (`directory` set to the existing target folder):

| Action | Purpose |
|---|---|
| `inspect` | Read binding guidance, aggregate capability counts, and the decision path without creating files or starting MCP or scripts. Use `detail: "decisions"` with optional `offset` and `limit` for bounded decision pages. |
| `prepare` | Explicitly create or reuse `.agents` at the Git or workspace root before changes, keeping subdirectories clean. |
| `record` | Append a dated decision with `title`, `status`, `rationale`, `affected`, and `verification` (including outstanding work). |

Git targets resolve to the nearest Git root. Outside Git, the root is the nearest ancestor with `.agents`, or the target itself; optional `root` selects an existing containing workspace. Nested target guidance stays scoped to that target.

Default inspection omits per-file capability listings and historical decision prose. Search capabilities with `project_capability`, using optional `directory` to inspect another target on demand without changing startup settings, slash commands, or MCP connections.

Decision pages use byte offsets with an 8,192-byte default limit (16,384 maximum); advance using the returned `next_offset`. Inspect the target repository's existing decision convention first. `decision_path` selects an existing root-relative Markdown file whose parent exists; omitting it defaults to `.agents/decisions.md` without persisting a repository selection.

In this repository, always pass the owning feature page explicitly for inspection and recording per [repository decisions](CONTRIBUTING.md#repository-decisions). Records distinguish `proposed`, `implemented`, and `superseded`, naming superseded decisions in the rationale, and omit secrets, transcripts, and routine logs. Inspection is strictly read-only.

## Instructions and on-demand capabilities

Binding `CLAUDE.md`, `AGENTS.md`, and unscoped rules (`.md`, `.txt`, `.rst`, `.adoc`) enter startup context. Even when `~/.kh/config.json` provides a custom `system` prompt, the shared runtime builder retains the short [runtime memory policy](keyword-recall.md#runtime-memory-policy).

Skills, commands, supporting references, scripts, assets, and configuration-directory root prose (such as `.agents/README.md` and decision records) stay indexed host-side for on-demand inspection. Startup displays aggregate source counts and a single configuration summary. Rules with `paths` or `globs` frontmatter are diagnosed as unsupported and skipped. Use `/project diagnostics` to inspect full startup diagnostics and component sizes without reloading configuration.

The model inspects the catalog through `project_capability` (registered under [tool discovery](tool-discovery.md)):

| Action | Input | Result |
|---|---|---|
| `search` | Optional `query` | Matching capability names, kinds, paths, and descriptions (at most 50 records with a truncation flag; 4,096 indexed files maximum). |
| `load` | Capability `name` | Bounded UTF-8 command or skill body (rechecking the file path on disk). |
| `read` | Exact indexed `path` | Readable text from an indexed reference or script (binary assets are indexed without returning text). |

Slash invocation loads the selected command or skill body on demand: `.agents/commands/review.md` defines `/review`, nested `commands/db/check.md` defines `/db:check`, and `skills/review/SKILL.md` defines `/review`. Pass arguments such as `/review current diff`.

Built-in kh slash commands take precedence over matching project names. Invocations expand `$ARGUMENTS`/`${ARGUMENTS}`, whitespace-separated `$1`, `$2`, and `${CLAUDE_SKILL_DIR}` literally without shell substitution.

A slash skill can start a multiline request; ordinary project commands take one line. You can also place a skill name on its own first or last line (for example, `guide-my-learning` or `Guide my learning`), matching case-insensitively with spaces in place of hyphens or underscores. Single-word skills require `/ask` or `use ask skill`.

Quoted blocks, fenced code, ambiguous names, and passing mentions skip selection. The Web UI displays a persistent **Skill loaded** badge on the original message when kh adds the skill to model input, without re-evaluating selection on reopen.

Text reads cap at 512 KiB per file, and aggregate automatic binding context caps at 768 KiB to preserve room for core provider instructions. Binding `CLAUDE.md`, `AGENTS.md`, and unscoped rules stay intact and trigger an explicit error if either budget overflows, keeping later precedence rules.

Symlinks are skipped except for [direct skill directory links](#discovery-and-precedence). Frontmatter descriptions support discovery; model selection, allowed tools, hooks, and invocation restrictions in frontmatter stay unenforced. Database-backed [procedures](procedure-loading.md) remain separate.

## Assignment foundations

Task assignment resolves an inert project foundation: the applicable binding guidance and capability catalog, identified by an opaque source digest and schema version. A process-local cache holds up to 32 directory snapshots and returns independent copies of mutable configuration. Separate worker processes can compare foundation identifiers while maintaining isolated process-local configuration and provider histories; no cache files or server credentials are written to disk.

Every resolution validates filesystem dependencies, detecting content edits that preserve file size and timestamps, additions, deletions, and symlink changes. A validated hit avoids reparsing and rebuilding the catalog while still performing validation I/O. Concurrent edits during discovery trigger an explicit failure to prevent stale snapshots.

Supporting asset bodies remain lazy and reread through `project_capability`. A foundation carries project context alone without task closures, execution permissions, or conversation state, and assignment resolution leaves ordinary running chats bound to the startup restart rule.

## Evolution

| Date | Change | Commit |
|---|---|---|
| 2026-10-30 | Added home/ancestor configuration, lazy skills/commands/assets, and local plugin references. | `752f184` |
| 2026-10-31 | Added plain ancestor entry points, explicit target workspace inspection/preparation/decisions, and directory-scoped capability lookup. | `cb61b31` |
| 2026-11-02 | Kept catalogs, root references, and decisions on demand; added compact workspace inspection with bounded decision paging. | `876ae1e` |
| 2026-11-05 | Added bounded process-local assignment foundations with source-content validation and independent configuration snapshots. | `334a149` |
| 2027-01-01 | Added multiline/standalone skill selection with persistent badges, linked skill directories, `.codex` skills-only scan, `SkipHomeAncestors` boundary, and strict opt-in user-home imports (`openai`, `agy`, `local`). | `2924c9d`, `eda7ee4`, `b84a5b8`, `c435e39`, `388aaed`, `8b76248` |

## Inspect

- Discovery and context: [projectconfig](../internal/projectconfig/projectconfig.go), [slash expansion](../internal/projectconfig/commands.go), [on-demand loading](../internal/projectconfig/tools.go).
- Configuration tests: [projectconfig](../internal/projectconfig/test/projectconfig_test.go), [commands](../internal/projectconfig/test/commands_test.go), [lazy loading](../internal/projectconfig/test/lazy_test.go), [skill selection](../internal/projectconfig/test/skill_selection_test.go), [CLI integration](../cmd/kh/test/project_config_test.go).
- User-home imports: [import loader](../internal/projectconfig/imports.go), [import tests](../internal/projectconfig/test/imports_test.go).
- Provider scanners: [OpenAI](../internal/backend/discover_openai.go), [Agy](../internal/backend/discover_agy.go), [local](../internal/backend/discover_local.go), [scanner tests](../internal/backend/test/discover_test.go).
- Target workspaces: [inspect/prepare/record](../internal/projectconfig/workspace.go), [workspace tests](../internal/projectconfig/test/workspace_test.go), [compact context and decision paging](../internal/projectconfig/test/compact_context_test.go).
- Assignment foundations: [cache and source validation](../internal/projectconfig/foundation.go), [invalidation and isolation tests](../internal/projectconfig/test/foundation_test.go).

[Feature index](README.md)
