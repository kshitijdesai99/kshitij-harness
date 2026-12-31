# Images (visual input and native generation)

Ask the model to inspect a screenshot, generate an image or edit an existing one. The available tools depend on the provider.

Introduced **2026-09-30** · commit `c344a45`.

## Current behavior

### Visual input (`view_image` and attachments)

With Codex, use `/image PATH` to attach a file to your next message or paste an image into the [Web UI](web-ui.md). On macOS, `/image` reads the clipboard using Swift.

The `view_image` tool reads local PNG, JPEG, WebP and GIF files up to 10 MB. It accepts repository-relative paths, absolute paths and `~/` paths. It can read files outside the project when operating system permissions allow. URLs and clipboard input are unsupported.

### Native provider image generation (`generate_image`)

**OpenAI Codex.** Managers and workers can call `generate_image` directly. Codex makes a separate request to the Responses API so large image payloads stay out of the conversation history. Use `input_images` for edits. Optional settings include `size`, `quality`, `background` and `output_format` (`png`, `jpeg` or `webp`).

The tool saves the image atomically to the requested path and returns it in `Result.Images` for inspection. By default it writes `./generated-<timestamp>.<format>` in the working directory.

**Google Antigravity.** The local [`agy` command](../internal/provider/antigravity/client.go) handles generation through its own built-in tools.

The [Web UI](web-ui.md) displays images linked in Markdown, such as `![description](./cat.png)`.

## Evolution

| Date | Change | Commit |
|---|---|---|
| 2026-09-30 | Added interactive image and clipboard attachments. | `c344a45` |
| 2026-09-30 | Simplified image encoding return values. | `1205bdd` |
| 2026-10-17 | Added model-invoked local image viewing. | `8c523b0` |
| 2026-12-22 | Promoted `view_image` to direct core tools and added native provider `generate_image` (with image editing via `input_images`, workspace output, and immediate visual verification). | `cc1bfbc` |

## Inspect

- [Image viewing tool](../internal/tools/image.go), [native image generation tool](../internal/tools/generate_image.go), and [image loader](../internal/image/image.go)
- [Codex native image generation](../internal/provider/codex/image_gen.go) and [provider contract](../internal/provider/provider.go)
- [Tool tests](../internal/tools/test/image_test.go), [generation tool tests](../internal/tools/test/generate_image_test.go), [Codex generation tests](../internal/provider/codex/test/image_gen_test.go), and [attachment tests](../cmd/kh/test/image_paste_test.go)
- [Input controls](input.md) and [Web UI](web-ui.md)

[Feature index](README.md)
