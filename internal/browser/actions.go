package browser

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"
)

const (
	defaultWaitTimeout = 5 * time.Second
	maxWaitTimeout     = 30 * time.Second
	maxDelayTimeout    = 5 * time.Second
	maxSnapshotTextLen = 4096
	maxSnapshotElems   = 80
	maxSnapshotBytes   = 12 * 1024
)

// NavigateResult is returned by Controller.Navigate.
type NavigateResult struct {
	URL   string `json:"url"`
	Title string `json:"title"`
}

// ScrollResult is returned by Controller.Scroll.
type ScrollResult struct {
	ScrollX      float64 `json:"scrollX"`
	ScrollY      float64 `json:"scrollY"`
	ScrollHeight float64 `json:"scrollHeight"`
	ClientHeight float64 `json:"clientHeight"`
}

// SnapshotElement describes an interactive element on the page.
type SnapshotElement struct {
	Tag         string `json:"tag"`
	Role        string `json:"role,omitempty"`
	Text        string `json:"text,omitempty"`
	AriaLabel   string `json:"ariaLabel,omitempty"`
	Placeholder string `json:"placeholder,omitempty"`
	Href        string `json:"href,omitempty"`
	Selector    string `json:"selector"`
}

// SnapshotResult is returned by Controller.Snapshot.
type SnapshotResult struct {
	URL      string            `json:"url"`
	Title    string            `json:"title"`
	Text     string            `json:"text"`
	Elements []SnapshotElement `json:"elements"`
}

// ScreenshotResult is returned by Controller.Screenshot.
type ScreenshotResult struct {
	Path  string `json:"path"`
	Bytes int    `json:"bytes"`
}

// TabInfo describes an open browser page target.
type TabInfo struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	URL   string `json:"url"`
}

// Navigate checks origin policy, navigates to rawURL, verifies the final redirected origin,
// and records visited origins.
func (c *Controller) Navigate(ctx context.Context, rawURL string) (NavigateResult, error) {
	initialOrigin, err := c.policy.Check(ctx, rawURL)
	if err != nil {
		return NavigateResult{}, err
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if err := c.ensureStartedLocked(); err != nil {
		return NavigateResult{}, err
	}

	actCtx, cancel := c.actionContextLocked(ctx, defaultActionTimeout)
	defer cancel()

	if err := chromedp.Do(actCtx,
		chromedp.Navigate(rawURL),
		chromedp.WaitReady(chromedp.CSS("body")),
	); err != nil {
		return NavigateResult{}, fmt.Errorf("navigate to %q: %w", rawURL, err)
	}

	finalURL, err := chromedp.Run(actCtx, chromedp.Location())
	if err != nil {
		return NavigateResult{}, fmt.Errorf("read location after navigate: %w", err)
	}

	finalOrigin, err := c.policy.Check(ctx, finalURL)
	if err != nil {
		// Best-effort clear of the unauthorized page so subsequent actions cannot inspect it.
		_ = chromedp.Do(actCtx, chromedp.Navigate("about:blank"))
		return NavigateResult{}, fmt.Errorf("redirect to %q blocked: %w", finalURL, err)
	}

	title, err := chromedp.Run(actCtx, chromedp.Title())
	if err != nil {
		return NavigateResult{}, fmt.Errorf("read title after navigate: %w", err)
	}

	c.visitedOrigins[initialOrigin] = true
	c.visitedOrigins[finalOrigin] = true
	return NavigateResult{URL: finalURL, Title: title}, nil
}

// Click waits for selector to become visible, clicks it, and records the current origin.
func (c *Controller) Click(ctx context.Context, selector string) error {
	if strings.TrimSpace(selector) == "" {
		return errors.New("selector is required")
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if err := c.ensureStartedLocked(); err != nil {
		return err
	}

	actCtx, cancel := c.actionContextLocked(ctx, defaultActionTimeout)
	defer cancel()

	if err := chromedp.Do(actCtx,
		chromedp.WaitVisible(chromedp.CSS(selector)),
		chromedp.Click(chromedp.CSS(selector)),
	); err != nil {
		return fmt.Errorf("click %q: %w", selector, err)
	}

	if loc, err := chromedp.Run(actCtx, chromedp.Location()); err == nil {
		c.recordVisitedOriginLocked(loc)
	}
	return nil
}

// Type waits for selector to become visible, optionally clears it, and types text.
func (c *Controller) Type(ctx context.Context, selector, text string, clear bool) error {
	if strings.TrimSpace(selector) == "" {
		return errors.New("selector is required")
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if err := c.ensureStartedLocked(); err != nil {
		return err
	}

	actCtx, cancel := c.actionContextLocked(ctx, defaultActionTimeout)
	defer cancel()

	steps := make([]chromedp.Action[chromedp.Void], 0, 3)
	steps = append(steps, chromedp.WaitVisible(chromedp.CSS(selector)))
	if clear {
		steps = append(steps, chromedp.Clear(chromedp.CSS(selector)))
	}
	steps = append(steps, chromedp.SendKeys(chromedp.CSS(selector), text))

	if err := chromedp.Do(actCtx, steps...); err != nil {
		return fmt.Errorf("type into %q: %w", selector, err)
	}
	return nil
}

// Press dispatches a keyboard key event to the focused element.
func (c *Controller) Press(ctx context.Context, key string) error {
	if key == "" {
		return errors.New("key is required")
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if err := c.ensureStartedLocked(); err != nil {
		return err
	}

	actCtx, cancel := c.actionContextLocked(ctx, defaultActionTimeout)
	defer cancel()

	if err := chromedp.Do(actCtx, chromedp.KeyEvent(mapKeyName(key))); err != nil {
		return fmt.Errorf("press key %q: %w", key, err)
	}
	return nil
}

// Scroll scrolls the window vertically by deltaY pixels and returns the new scroll position.
func (c *Controller) Scroll(ctx context.Context, deltaY int) (ScrollResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if err := c.ensureStartedLocked(); err != nil {
		return ScrollResult{}, err
	}

	actCtx, cancel := c.actionContextLocked(ctx, defaultActionTimeout)
	defer cancel()

	expr := fmt.Sprintf(`(() => {
		window.scrollBy(0, %d);
		return {
			scrollX: window.scrollX || 0,
			scrollY: window.scrollY || 0,
			scrollHeight: document.documentElement ? document.documentElement.scrollHeight : 0,
			clientHeight: window.innerHeight || 0
		};
	})()`, deltaY)

	res, err := chromedp.Run(actCtx, chromedp.Evaluate[ScrollResult](expr))
	if err != nil {
		return ScrollResult{}, fmt.Errorf("scroll by %d: %w", deltaY, err)
	}
	return res, nil
}

// Wait waits for selector to become visible (default 5s, max 30s) or delays if selector is empty (capped at 5s).
func (c *Controller) Wait(ctx context.Context, selector string, timeoutMs int) error {
	if strings.TrimSpace(selector) == "" {
		delay := 500 * time.Millisecond
		if timeoutMs > 0 {
			delay = time.Duration(timeoutMs) * time.Millisecond
		}
		if delay > maxDelayTimeout {
			delay = maxDelayTimeout
		}
		if ctx == nil {
			ctx = context.Background()
		}
		timer := time.NewTimer(delay)
		defer timer.Stop()
		select {
		case <-timer.C:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}

	timeout := defaultWaitTimeout
	if timeoutMs > 0 {
		timeout = time.Duration(timeoutMs) * time.Millisecond
	}
	if timeout > maxWaitTimeout {
		timeout = maxWaitTimeout
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if err := c.ensureStartedLocked(); err != nil {
		return err
	}

	actCtx, cancel := c.actionContextLocked(ctx, timeout)
	defer cancel()

	if err := chromedp.Do(actCtx, chromedp.WaitVisible(chromedp.CSS(selector))); err != nil {
		return fmt.Errorf("wait for %q: %w", selector, err)
	}
	return nil
}

const snapshotScript = `(() => {
	const MAX_TEXT = 4096;
	const MAX_ELEMS = 80;

	const clean = (s, limit) => {
		if (!s) return "";
		const t = String(s).replace(/\s+/g, " ").trim();
		return t.length > limit ? t.slice(0, limit) : t;
	};

	const cssEscape = (val) => {
		if (window.CSS && typeof window.CSS.escape === "function") {
			return window.CSS.escape(val);
		}
		return String(val).replace(/([ !"#$%&'()*+,./:;<=>?@[\\\]^` + "`" + `{|}~])/g, "\\$1");
	};

	const buildSelector = (el) => {
		if (el.id) {
			return "#" + cssEscape(el.id);
		}
		const testId = el.getAttribute("data-testid");
		if (testId) {
			return '[data-testid="' + testId.replace(/"/g, '\\"') + '"]';
		}
		const name = el.getAttribute("name");
		if (name) {
			const tag = el.tagName.toLowerCase();
			const cand = tag + '[name="' + name.replace(/"/g, '\\"') + '"]';
			if (document.querySelectorAll(cand).length === 1) {
				return cand;
			}
		}
		const parts = [];
		let cur = el;
		for (let depth = 0; cur && cur.nodeType === 1 && depth < 5; depth++) {
			const tag = cur.tagName.toLowerCase();
			if (cur.id) {
				parts.unshift("#" + cssEscape(cur.id));
				break;
			}
			let nth = 1;
			let sib = cur.previousElementSibling;
			while (sib) {
				if (sib.tagName === cur.tagName) nth++;
				sib = sib.previousElementSibling;
			}
			parts.unshift(tag + ":nth-of-type(" + nth + ")");
			cur = cur.parentElement;
		}
		return parts.join(" > ");
	};

	const isVisible = (el) => {
		const style = window.getComputedStyle(el);
		if (!style || style.display === "none" || style.visibility === "hidden" || style.opacity === "0") {
			return false;
		}
		const rect = el.getBoundingClientRect();
		return rect.width > 0 && rect.height > 0;
	};

	const rawText = document.body ? (document.body.innerText || "") : "";
	const text = clean(rawText, MAX_TEXT);

	const query = 'a[href], button, input, select, textarea, [role="button"], [role="link"], [role="textbox"], [role="checkbox"], [role="radio"], [role="tab"], [contenteditable="true"]';
	const nodes = document.querySelectorAll(query);
	const elements = [];
	for (let i = 0; i < nodes.length && elements.length < MAX_ELEMS; i++) {
		const el = nodes[i];
		if (!isVisible(el)) continue;
		const item = {
			tag: el.tagName.toLowerCase(),
			role: clean(el.getAttribute("role"), 40),
			text: clean(el.innerText || el.value || "", 120),
			ariaLabel: clean(el.getAttribute("aria-label"), 120),
			placeholder: clean(el.getAttribute("placeholder"), 120),
			href: clean(el.getAttribute("href"), 200),
			selector: buildSelector(el)
		};
		elements.push(item);
	}

	return {
		url: window.location.href || "",
		title: document.title || "",
		text,
		elements
	};
})()`

// Snapshot captures the page URL, title, visible text excerpt (<= 4 KiB),
// and up to 80 interactive elements capped at ~12 KiB total.
func (c *Controller) Snapshot(ctx context.Context) (SnapshotResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if err := c.ensureStartedLocked(); err != nil {
		return SnapshotResult{}, err
	}

	actCtx, cancel := c.actionContextLocked(ctx, defaultActionTimeout)
	defer cancel()

	res, err := chromedp.Run(actCtx, chromedp.Evaluate[SnapshotResult](snapshotScript))
	if err != nil {
		return SnapshotResult{}, fmt.Errorf("snapshot page: %w", err)
	}

	if res.URL != "" {
		c.recordVisitedOriginLocked(res.URL)
	}
	res = capSnapshot(res)
	return res, nil
}

// Screenshot captures a PNG screenshot (viewport or full page) inside <sandboxDir>/screenshots/.
func (c *Controller) Screenshot(ctx context.Context, label string, fullPage bool) (ScreenshotResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if err := c.ensureStartedLocked(); err != nil {
		return ScreenshotResult{}, err
	}

	actCtx, cancel := c.actionContextLocked(ctx, defaultActionTimeout)
	defer cancel()

	var (
		buf []byte
		err error
	)
	if fullPage {
		buf, err = chromedp.Run(actCtx, chromedp.FullScreenshot(100))
	} else {
		buf, err = chromedp.Run(actCtx, chromedp.CaptureScreenshot())
	}
	if err != nil {
		return ScreenshotResult{}, fmt.Errorf("capture screenshot: %w", err)
	}

	c.screenshotSeq++
	filename := fmt.Sprintf("step-%d-%s.png", c.screenshotSeq, sanitizeLabel(label))
	targetPath, err := SandboxPath(c.opts.SandboxDir, "screenshots", filename)
	if err != nil {
		return ScreenshotResult{}, fmt.Errorf("resolve screenshot path: %w", err)
	}

	if err := os.MkdirAll(filepath.Dir(targetPath), 0o755); err != nil {
		return ScreenshotResult{}, fmt.Errorf("create screenshots directory: %w", err)
	}
	if err := os.WriteFile(targetPath, buf, 0o644); err != nil {
		return ScreenshotResult{}, fmt.Errorf("write screenshot: %w", err)
	}

	c.latestScreenshot = targetPath
	return ScreenshotResult{Path: targetPath, Bytes: len(buf)}, nil
}

// Console returns captured browser console errors, warnings, and uncaught exceptions.
func (c *Controller) Console(_ context.Context) []string {
	return c.copyConsoleErrors()
}

// Tabs lists open page targets in the current browser session.
func (c *Controller) Tabs(ctx context.Context) ([]TabInfo, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if err := c.ensureStartedLocked(); err != nil {
		return nil, err
	}

	actCtx, cancel := c.actionContextLocked(ctx, defaultActionTimeout)
	defer cancel()

	targets, err := chromedp.Targets(actCtx)
	if err != nil {
		return nil, fmt.Errorf("list browser targets: %w", err)
	}

	tabs := make([]TabInfo, 0, len(targets))
	for _, t := range targets {
		if t.Type != "page" {
			continue
		}
		tabs = append(tabs, TabInfo{
			ID:    string(t.TargetID),
			Title: t.Title,
			URL:   t.URL,
		})
	}
	return tabs, nil
}

func mapKeyName(key string) string {
	switch strings.ToLower(strings.TrimSpace(key)) {
	case "enter", "return":
		return kb.Enter
	case "tab":
		return kb.Tab
	case "escape", "esc":
		return kb.Escape
	case "backspace":
		return kb.Backspace
	case "delete":
		return kb.Delete
	case "arrowup", "up":
		return kb.ArrowUp
	case "arrowdown", "down":
		return kb.ArrowDown
	case "arrowleft", "left":
		return kb.ArrowLeft
	case "arrowright", "right":
		return kb.ArrowRight
	case "home":
		return kb.Home
	case "end":
		return kb.End
	case "pageup":
		return kb.PageUp
	case "pagedown":
		return kb.PageDown
	case "space":
		return " "
	default:
		return key
	}
}

func sanitizeLabel(label string) string {
	trimmed := strings.TrimSpace(strings.ToLower(label))
	if trimmed == "" {
		return "capture"
	}
	var b strings.Builder
	for _, r := range trimmed {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_':
			b.WriteRune(r)
		case r == ' ' || r == '.':
			b.WriteByte('-')
		}
		if b.Len() >= 48 {
			break
		}
	}
	out := strings.Trim(b.String(), "-_")
	if out == "" {
		return "capture"
	}
	return out
}

func capSnapshot(s SnapshotResult) SnapshotResult {
	if len(s.Text) > maxSnapshotTextLen {
		s.Text = s.Text[:maxSnapshotTextLen]
	}
	if len(s.Elements) > maxSnapshotElems {
		s.Elements = s.Elements[:maxSnapshotElems]
	}

	budget := maxSnapshotBytes - len(s.URL) - len(s.Title) - len(s.Text)
	if budget < 0 {
		budget = 0
	}
	kept := make([]SnapshotElement, 0, len(s.Elements))
	used := 0
	for _, el := range s.Elements {
		cost := len(el.Tag) + len(el.Role) + len(el.Text) + len(el.AriaLabel) + len(el.Placeholder) + len(el.Href) + len(el.Selector) + 32
		if used+cost > budget {
			break
		}
		used += cost
		kept = append(kept, el)
	}
	s.Elements = kept
	return s
}
