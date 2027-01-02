# Security Policy

## Supported versions

Security fixes target the `main` branch.

| Branch | Supported |
|---|---|
| `main` | Yes |
| Older commits and detached builds | No |

## Reporting a vulnerability

Report security vulnerabilities privately through [GitHub Security Advisories](https://github.com/kshitijdesai99/kshitij-harness/security/advisories/new). Please avoid opening public GitHub issues for security bugs.

Include as much of the following as you can:

- Affected component, command, or file path
- Steps to reproduce or a proof of concept
- Expected security impact
- Operating system, Go version, and `kh` mode (Web UI or terminal)

## Response and disclosure process

`@kshitijdesai99` maintains this repository individually. Expect an initial acknowledgment within 7 days, followed by status updates as investigation and fixes progress. After a fix lands on `main`, we coordinate public disclosure through the GitHub Security Advisory.

## Security model and boundaries

`kh` runs locally as a developer tool under your OS user account. Review these canonical guides for exact behavior and limits:

- **Command approvals and filesystem access:** Automatic command approval is enabled by default. `kh` relies on OS privacy and filesystem permissions without a filesystem sandbox. See [`features/write-approvals.md`](features/write-approvals.md).
- **Local plugins and hooks:** Executable hooks run with your OS user permissions. Project hooks and personal Codex hooks require explicit fingerprinted trust via `kh plugins trust`, and opted-in user-home provider plugins receive fingerprinted auto-trust on startup. See [`features/plugins-and-hooks.md`](features/plugins-and-hooks.md).
- **MCP servers:** Connected MCP servers execute external tools under their own permissions. Native HTTP OAuth stores cached credentials in unencrypted local files under `~/.kh/mcp/oauth` protected by OS permissions (`0700` directories and `0600` files). See [`features/mcp.md`](features/mcp.md).
- **Browser use:** Browser automation runs in an isolated `WorkflowBrowser` worker with origin approval guardrails and isolated sandbox directories under `~/.kh/browser-sandbox/`. See [`features/browser-use.md`](features/browser-use.md).
- **Local tokens and transcripts:** Local configuration, OAuth tokens, and session transcripts stored under `~/.kh/` and `~/.claude/` remain unencrypted on disk and rely on OS filesystem permissions. Keep these directories out of shared repositories and untrusted backups.
