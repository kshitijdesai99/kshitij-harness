# Browser use

Delegates live browser navigation, interaction, and visual verification to an isolated `WorkflowBrowser` worker powered by native Go CDP (`chromedp`).

## Summary

- Isolated `WorkflowBrowser` worker runs with `browser` and sandbox-confined `view_image`. It has no `bash` or `edit` tools.
- Uses installed Chromium or Brave via native Go CDP (`chromedp`). Launches visibly by default (`KH_BROWSER_HEADLESS=1` for headless mode, `KH_BROWSER_BIN` to override the binary path, `KH_BROWSER_CDP_URL` to attach to an existing CDP endpoint).
- In visible mode, reuses a shared persistent browser window under `~/.kh/browser-profile/` (tracked via `cdp.json`) by opening a new tab per worker and detaching on close so logins remain intact. In headless mode or when `ProfileDir` is empty, runs an isolated ephemeral browser under `~/.kh/browser-sandbox/<id>/`.
- Stores screenshots and uploads under an isolated `~/.kh/browser-sandbox/<id>/` directory.
- Enforces origin guardrails: loopback origins auto-allow, external origins require parent `tools.Approver` approval in both CLI and Web UI (failing closed when no approver is attached), and unapproved navigation pauses with `ORIGIN_APPROVAL_REQUIRED`.
- Emits host-verified `BROWSER_HOST_FACTS` (visited origins and latest screenshot path) rather than trusting worker self-reports.

## Source ownership

- [`internal/browser/`](../internal/browser/): CDP controller, origin normalization/guardrails, sandbox management, and live integration test (`internal/browser/test/live_test.go`).
- [`internal/tools/browser.go`](../internal/tools/browser.go): `browser` tool schema and action dispatch.
- [`cmd/kh/agents.go`](../cmd/kh/agents.go) and [`cmd/kh/ecosystem_agents.go`](../cmd/kh/ecosystem_agents.go): parent `tools.Approver` wiring via `withBrowserApprover` and `approveBrowserOrigins`.

## History

- **2026-12-31:** Added shared persistent `~/.kh/browser-profile/` browser window with tab reuse (`cdp.json`) and `KH_BROWSER_CDP_URL` attachment support in `internal/browser/` and `cmd/kh/worker.go`.
- **2026-12-31:** Introduced isolated `WorkflowBrowser` worker, native Go CDP (`chromedp`) controller, origin approval guardrails (with fail-closed behavior when approver is nil), and host-verified `BROWSER_HOST_FACTS`.
