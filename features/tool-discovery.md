# Tool discovery and compact context

Keep fresh model-facing context lean by holding full tool schemas and capability catalogs host-side until requested.

Introduced **2026-11-03** · commit `876ae1e`.

## Tool discovery

Native and connected MCP tools are discoverable through two fixed model-facing tools:

| Tool | Input | Result or effect |
|---|---|---|
| `tool_registry` | `action: "search"`, keyword `query`, optional `limit` | Matching exact names and short summaries (default limit 6, maximum 12). |
| `tool_registry` | `action: "describe"`, exact `name` | Complete tool description, input schema, parameters, and required fields. |
| `tool_invoke` | Exact `name`, object-valued `arguments` | Execute the registered host implementation using the described contract. |

Search requires a nonempty keyword query of at most 256 bytes. Describe fails explicitly if the complete serialized contract JSON exceeds 32 KiB; it always returns the full contract when within budget. Search and describe return untrusted reference data without executing registered tools or granting permissions. Discover the needed operation, describe its contract, then invoke that exact name. This flow applies across `workspace`, `project_capability`, memory, agents, visual tools, and generated [MCP resource and prompt helpers](mcp.md#mcp-and-safety).

Invocation reaches the original implementation, including its existing approval wrappers and safety checks. It preserves existing approval gates, avoids starting newly declared MCP servers, and avoids launching discovered scripts. Startup MCP trust and explicit browser consent remain unchanged. Call presentation identifies the underlying tool while omitting nested argument values; approval policy belongs to [command approvals](write-approvals.md).

[Hosted web search](web-search.md) is also activated on demand in the CLI through `enable_web_search` when `web_search` permits it; ordinary fresh requests omit its hosted schema. Hosted-call history retains its separate schema and compaction rules on that owning page.

## Context target and diagnostics

Routine fresh model-facing context aims for **around 5,000 tokens or less**: fresh bootstrap keeps [capability catalogs](project-configuration.md#instructions-and-on-demand-capabilities) and full tool contracts host-side, while [turn execution](execution.md) bounds ordinary tool text and keeps live ecosystem metadata out of history. This is a design target; binding workspace guidance is preserved intact, and user input, requested references, diagnostics, tool calls and results, explicit memory settings, and accumulated history can grow context. [Provider compaction](compaction.md) remains explicit.

See [execution](execution.md) for prompt brevity, request-only agent identity in the prompt cache key, and the 8 KiB batch result budget. See [turn metrics](turn-metrics.md) for provider-reported usage and measured baseline tokens.

`/project diagnostics` reports startup component byte counts, adapter-neutral tool-metadata JSON size, and a bytes/4 estimate of the instruction floor without reloading configuration. It warns when that floor exceeds the target while keeping all binding guidance intact. The floor excludes tool metadata, history, user input, recalled memory, provider framing, and hosted tools; the tool JSON excludes provider wire framing. Use [turn metrics](turn-metrics.md) for actual provider usage. Automatic memory uses a smaller [default budget](keyword-recall.md), while explicit saved settings remain intact.

## Evolution

| Date | Change | Commit |
|---|---|---|
| 2026-11-03 | Kept capability catalogs and full tool contracts host-side behind `tool_registry` and `tool_invoke`, added `/project diagnostics` component accounting, and deferred CLI hosted web search until `enable_web_search`. | `876ae1e` |
| 2026-11-22 | Updated compact prompt and batch result text limits while keeping registry contracts complete. | `d6d4139` |
| 2026-12-09 | Removed `repo_map` reporting from `/project diagnostics` after retiring the repository map. | `b81ef13` |

## Inspect

- Host registry and facade: [registry](../internal/tools/registry.go), [call presentation](../internal/tools/describe.go), [hosted search activation](../internal/tools/web_search.go).
- Diagnostics and wiring: [component accounting](../cmd/kh/bootstrap.go), [bootstrap tests](../cmd/kh/test/bootstrap_test.go).
- Representative tests: [registry, approval, and result coverage](../internal/tools/test/registry_test.go), [web search activation tests](../internal/tools/test/web_search_test.go).

[Feature index](README.md)
