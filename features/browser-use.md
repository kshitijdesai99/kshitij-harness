# Browser use

Delegates live browser navigation, interaction, and visual verification to an isolated `WorkflowBrowser` worker powered by native Go CDP (`chromedp`).

Introduced **2026-12-31** · commit `71ac47f`.

## Summary

![Browser use isolation and origin boundary: isolated WorkflowBrowser worker, Go CDP profiles and sandboxes, parent origin guardrail, and host-verified BROWSER_HOST_FACTS](../diagrams/browser-use-boundary.svg)

[Browser use boundary SVG](../diagrams/browser-use-boundary.svg): the isolated `WorkflowBrowser` worker calls native Go CDP (`chromedp`), external origins require parent `tools.Approver` approval, and the host emits verified `BROWSER_HOST_FACTS`.

- Isolated `WorkflowBrowser` worker runs with `browser` and sandbox-confined `view_image`. It has no `bash` or `edit` tools.
- Uses installed Chromium or Brave via native Go CDP (`chromedp`). Launches visibly by default (`KH_BROWSER_HEADLESS=1` for headless mode, `KH_BROWSER_BIN` to override the binary path, `KH_BROWSER_CDP_URL` to attach to an existing CDP endpoint).
- In visible mode, reuses a shared persistent browser window under `~/.kh/browser-profile/` (tracked via `cdp.json`) by opening a new tab per worker and attaching via `WithTargetID` so detaching on worker exit leaves the tab and logins intact. In headless mode or when `ProfileDir` is empty, runs an isolated ephemeral browser under `~/.kh/browser-sandbox/<id>/`.
- Stores screenshots and uploads under an isolated `~/.kh/browser-sandbox/<id>/` directory.
- Enforces origin guardrails: loopback origins auto-allow, external origins auto-approve when the Auto approval policy is enabled, and otherwise require parent `tools.Approver` approval in both CLI and Web UI (failing closed when no approver is attached). Unapproved navigation pauses with `ORIGIN_APPROVAL_REQUIRED`.
- Emits host-verified `BROWSER_HOST_FACTS` (visited origins and latest screenshot path) instead of trusting worker self-reports.

## Source ownership

- [`internal/browser/`](../internal/browser/): CDP controller, origin normalization/guardrails, sandbox management, and live integration test (`internal/browser/test/live_test.go`).
- [`internal/tools/browser.go`](../internal/tools/browser.go): `browser` tool schema and action dispatch.
- [`cmd/kh/agents.go`](../cmd/kh/agents.go) and [`cmd/kh/ecosystem_agents.go`](../cmd/kh/ecosystem_agents.go): parent `tools.Approver` wiring via `withBrowserApprover` and `approveBrowserOrigins`.

## Evolution

| Date | Change | Commit |
|---|---|---|
| 2026-12-31 | Introduced isolated `WorkflowBrowser` worker, native Go CDP (`chromedp`) controller, shared persistent `~/.kh/browser-profile/` tab reuse (`cdp.json`), `KH_BROWSER_CDP_URL` attachment, origin approval guardrails, and host-verified `BROWSER_HOST_FACTS`. | `71ac47f` |
| 2026-12-31 | Added automatic origin approval when the Auto approval policy is enabled. | `f159262` |
| 2026-12-31 | Kept shared browser tabs open on worker exit by attaching via `WithTargetID`. | `42d3a36`, `9f7c725` |

[Feature index](README.md)
