# Images (visual input and native generation)

Let the model inspect actual local image contents and generate or edit images natively through the active provider.

Introduced **2026-09-30** · commit `c344a45`.

## Current behavior

### Visual input (`view_image` and attachments)

Attach a local file for the next message with `/image PATH`, use `/image` for the macOS clipboard, paste/upload images directly in `kh ui`, or let the model inspect a file with the direct first-class `view_image` tool, which sends actual image contents to the active model. Local PNG, JPEG, WebP, and GIF files up to 10 MB are supported. `view_image` accepts repository-relative, absolute, and `~/` paths, including files outside the project subject to OS read permissions; it does not read URLs or the clipboard. Clipboard capture requires Swift on macOS. Image input does not itself verify the model's interpretation.

### Native provider image generation (`generate_image`)

`generate_image` is exposed as a direct first-class tool so managers and workers can generate or edit images on turn 1 without discovery round-trips or hand-coded SVG/procedural fallbacks.

- **OpenAI / Codex**: Invokes the native Codex Responses API `{"type": "image_generation"}` tool in a dedicated stateless request (keeping large base64 payloads out of conversation history), supporting optional `size`, `quality`, `background`, `output_format` (`png`, `jpeg`, `webp`), and `input_images` for native image editing.
- **Antigravity (`agy`)**: Uses Antigravity's built-in native image generation capability during turns.
- **Workspace outputs & immediate verification**: `generate_image` writes atomically to the requested path in the current working directory (defaulting to `./generated-<timestamp>.<format>`) and returns the rendered image directly in `Result.Images`, allowing immediate visual verification without an extra `view_image` turn. Markdown image links (e.g. `![description](./cat.png)`) render inline in the [Web UI](web-ui.md).

## Evolution

| Date | Change | Commit |
|---|---|---|
| 2026-09-30 | Added interactive image and clipboard attachments. | `c344a45` |
| 2026-09-30 | Simplified image encoding return values. | `1205bdd` |
| 2026-10-17 | Added model-invoked local image viewing. | `8c523b0` |
| 2026-12-22 | Promoted `view_image` to direct core tools and added native provider `generate_image` (with image editing via `input_images`, workspace output, and immediate visual verification). | Current change |

## Inspect

- [Image viewing tool](../internal/tools/image.go), [native image generation tool](../internal/tools/generate_image.go), and [image loader](../internal/image/image.go)
- [Codex native image generation](../internal/provider/codex/image_gen.go) and [provider contract](../internal/provider/provider.go)
- [Tool tests](../internal/tools/test/image_test.go), [generation tool tests](../internal/tools/test/generate_image_test.go), [Codex generation tests](../internal/provider/codex/test/image_gen_test.go), and [attachment tests](../cmd/kh/test/image_paste_test.go)
- [Input controls](input.md) and [Web UI](web-ui.md)

[Feature index](README.md)
