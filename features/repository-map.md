# Repository map (retired)

Introduced **2026-09-28** · commit `0c70fd0`. Off by default from 2026-09-29. Removed **2026-12-09**.

kh no longer builds a repository map (Git filenames plus top-level Go symbols) for the system prompt, and the `map_cap` setting is gone. Existing `map_cap` entries in configuration are ignored. Saved sessions that stored a map still resume; the stored map is dropped on load.

The model locates relevant files on demand through [shell commands](shell.md) and targeted reads, as default operation already did.

[Feature index](README.md)
