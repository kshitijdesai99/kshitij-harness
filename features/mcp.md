# Model Context Protocol (MCP)

Connect external MCP servers over stdio or Streamable HTTP with startup trust, per-call approval, connector inventory, and native HTTP OAuth.

Introduced **2026-10-30** · commit `752f184`.

## MCP and safety

Declare `mcpServers` in `mcp.json`, `.mcp.json`, `settings.json`, or `settings.local.json` within any supported configuration directory, or in an ancestor or home `.mcp.json` (plus [opt-in user-home imports](project-configuration.md#user-home-provider-imports)). At each location, standalone `.mcp.json` loads first; within `.claude` or `.agents`, the order is `mcp.json`, `.mcp.json`, settings, then local settings. Matching server names replace earlier definitions. Server definitions accept `command`, `args`, and `env` for stdio, or `url` and `headers` for HTTP, plus `type` to select transport. JSON values and environment variables act as configuration and never enter prompt instructions.

MCP servers expose real tools and advertised resources and prompts over stdio or Streamable HTTP. Connecting requires startup trust; individual calls, including content reads, require tool approval when [auto approval](write-approvals.md) is off. Auto mode can approve both steps automatically.

A successful tool result may include structured JSON and a text copy for compatibility. When the result has only one text block and both copies fit within the MCP output limit individually, kh keeps the original text and omits the structured copy only when the JSON objects match byte-for-byte apart from whitespace outside strings. Distinct content, multiple blocks, and tool error results retain their standard rendering.

With auto enabled, startup replaces per-server trust action lines and the loaded-tool notice with one concise status summary, such as `(MCP: 2 connected, 1 failed)`. It counts server startup results, including resource-only and zero-tool servers. Failed and not-connected counts appear when nonzero; startup skips the summary when no servers are configured. Use `/connector` for the detailed snapshot; connection errors and OAuth diagnostics remain visible. With auto off, each server asks for startup trust, and per-call action logging, approval, and explicit OAuth browser consent stay active.

Resource and prompt content is lazy: startup skips fetching their lists and bodies. For a server named `docs`, kh registers these operations only when the server advertises the relevant capability; discover and describe them through [`tool_registry`](tool-discovery.md#tool-discovery), then call them through `tool_invoke`:

| Tool | Input | Purpose |
|---|---|---|
| `mcp__docs__resources_list` | `{}` | List available resource URIs |
| `mcp__docs__resources_templates_list` | `{}` | List URI templates |
| `mcp__docs__resources_read` | `uri` | Read a resource at a concrete URI |
| `mcp__docs__prompts_list` | `{}` | List prompts and their arguments |
| `mcp__docs__prompts_get` | `name`, optional string-valued `arguments` | Get prompt messages |

Templates describe URI patterns; use a concrete URI for reading. Returned prompt messages are inert tool-result data. Resource bodies and prompt messages are serialized JSON, including nontext content.

**MCP tools have real external effects.** A server may run local processes, change files, use credentials, or contact remote services under its own permissions without kh filesystem confinement. Review server definitions and tool behavior before trusting them, especially with auto enabled.

Home JSON configuration and environment values used for server credentials stay out of model context. Avoid placing secrets in Markdown instructions or references, because binding instructions enter context at startup and indexed text can load on demand. External tool outputs are printed without secret redaction.

### Session connector inventory

Use `/connector` to list this session's MCP startup snapshot immediately without a model request, live probe, reconnection, or authorization. Connected servers appear first, followed by failed and not-connected servers, each group sorted by name. Counts include advertised tools only and exclude generated resource and prompt helpers; resource-only and zero-tool servers can still connect. Unsafe server labels are redacted and failure details stay generic.

Exposed service hints come conservatively from explicit tokens in discovered tool names, including camel-case operation names. Hints such as Jira, Confluence, and Slack are best-effort labels; generic gateway tools may leave some connected products unlisted. Registered availability reflects startup registration alone; restart kh to refresh startup discovery.

### Native HTTP OAuth

A trusted Streamable HTTP server can use native OAuth without a provider-specific bridge or credentials in its declaration. Configure its `url` as usual. When the server returns HTTP 401, kh discovers Protected Resource Metadata (PRM) from the Bearer challenge's `resource_metadata` URL, or the endpoint-path and root well-known locations when absent. It then discovers the first advertised authorization server through OAuth authorization-server metadata, with OpenID Connect metadata fallbacks. The issuer must match exactly; the protected resource must match the MCP endpoint without its query string.

Initial login uses dynamic client registration (DCR) for a native public client, authorization code flow with S256 PKCE and random state, and a temporary `127.0.0.1` callback. **Browser login is available only in an interactive root chat** with terminal stdin and stdout (headless `-p`, redirected sessions, and delegated agents use cached credentials only). kh asks for explicit consent before opening the browser, even with auto approval enabled; the prompt shows only the authorization origin and hides private URL parameters. macOS uses `open`; Linux uses `xdg-open`. The browser step has a separate five-minute deadline and can be interrupted with Ctrl-C; normal startup attempts retain their 15-second deadline.

Headless sessions and agents can reuse cached access tokens and refresh grants without opening a browser. Known token expiry triggers a refresh before sending the token; a 401 can also trigger a serialized refresh. Recovery is bounded: a cold connection can replay once with a discovered cached token and once more after refreshing a rejected token; requests with an already-loaded token allow one recovery replay. Ambiguous network failures skip authorization replay. Reconnect from an interactive root terminal when a fresh login is needed. Ordinary tool calls never launch a browser. Server trust and per-call approval still apply independently of login.

Explicit HTTP `Authorization` headers, matched case-insensitively, take precedence and disable native OAuth for that server. Other configured headers remain on MCP requests and are omitted from metadata, registration, and token endpoints.

Credentials are stored outside project configuration at `~/.kh/mcp/oauth`, keyed by MCP endpoint, issuer, and resource. The cache is **unencrypted** and relies on current-user ownership, a `0700` directory, and `0600` credential and lock files. Unsafe ownership, permissions, symlinks at the cache directory or files, and hard-linked files are rejected. Atomic writes and cross-process locks protect rotating refresh tokens across sessions. Treat the cache as secret material and keep it out of project instructions. OAuth diagnostics omit tokens, codes, and authorization URL parameters; external tool results remain unredacted.

Native OAuth requires an authorization server advertising S256 PKCE and supporting public-client DCR. Pre-registered client IDs, client secrets, confidential clients, and device-code login are unsupported. Discovery and token requests require public HTTPS destinations, except literal-loopback development servers; redirects and ambient proxies are skipped for those requests, and private-network authorization services are unsupported. Static-header authentication and stdio bridges remain alternatives when these requirements do not fit.

## Compatibility limits

MCP omits sampling and legacy SSE transport. HTTP supports POST response streams and omits GET streams and stream resumption. Startup discovery times out after 15 seconds per attempt, excluding the separate OAuth browser step; calls time out after 60 seconds. OAuth metadata and token requests have a 10-second HTTP timeout and 1 MiB JSON response limit. List operations follow pagination with bounded page, entry, and response sizes; incomplete lists fail cleanly. Large content output is bounded with a truncation marker.

## Evolution

| Date | Change | Commit |
|---|---|---|
| 2026-10-30 | Added stdio and Streamable HTTP MCP servers with startup trust, per-call approval, and lazy resources and prompts. | `752f184` |
| 2026-11-01 | Added `/connector` startup inventory, generic native HTTP OAuth with locked credential cache, and one-line auto-mode startup summary. | `ed825cc`, `27d6179`, `4a623c7` |
| 2026-11-22 | Omitted redundant structured JSON compatibility copies from single-block text MCP results. | `34fa328` |
| 2027-01-01 | Added opt-in user-home MCP imports across `openai` (including `config.toml` servers), `agy`, and `local`. | `b84a5b8`, `8b76248`, `60c7554` |

## Inspect

- Core client and operations: [MCP client](../internal/mcp/mcp.go), [stdio transport](../internal/mcp/stdio.go), [HTTP transport](../internal/mcp/http.go), [resource and prompt operations](../internal/mcp/content.go), [CLI trust and approval](../cmd/kh/project.go).
- Connector inventory: [formatter](../cmd/kh/connector.go), [CLI coverage](../cmd/kh/test/connector_test.go), [startup observation](../internal/mcp/test/connector_test.go), [native command reservation](../internal/projectconfig/test/connector_test.go).
- Native OAuth: [discovery and authorization](../internal/mcp/oauth.go), [credential cache](../internal/mcp/oauth_store.go), [CLI browser policy](../cmd/kh/mcp_oauth.go).
- Representative tests: [MCP content](../internal/mcp/test/content_test.go), [stdio and deduplication](../internal/mcp/test/stdio_test.go), [OAuth protocol](../internal/mcp/test/oauth_test.go), [OAuth CLI](../cmd/kh/test/mcp_oauth_test.go).

[Feature index](README.md)

## Decisions

- **2026-11-22 (Implemented):** Deduplicate successful single-block MCP results that include both `structuredContent` and a text block only when the two JSON objects match byte-for-byte outside string whitespace, keeping the original text and leaving errors, multi-block results, approvals, and call logging unchanged.
