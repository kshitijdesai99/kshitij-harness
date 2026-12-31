package browser

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/cdproto/target"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/remote"
)

const (
	maxConsoleErrors     = 100
	defaultActionTimeout = 30 * time.Second
)

// Options configures a browser Controller.
type Options struct {
	SandboxDir     string
	ProfileDir     string
	CDPURL         string
	BinaryPath     string
	Headless       bool
	AllowedOrigins []string
	ApproveOrigin  func(ctx context.Context, origin string) (bool, error)
}

type cdpState struct {
	Port int `json:"port"`
	PID  int `json:"pid"`
}

// ResolveWebSocketURL resolves a CDP WebSocket URL from either a direct
// ws:// / wss:// URL or an HTTP(S) debugging endpoint serving /json/version.
func ResolveWebSocketURL(ctx context.Context, rawURL string) (string, error) {
	u := strings.TrimSpace(rawURL)
	if u == "" {
		return "", errors.New("CDP URL is empty")
	}
	if strings.HasPrefix(u, "ws://") || strings.HasPrefix(u, "wss://") {
		return u, nil
	}
	if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		return "", fmt.Errorf("unsupported CDP URL scheme: %q", u)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	reqCtx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()

	endpoint := strings.TrimRight(u, "/") + "/json/version"
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", fmt.Errorf("build CDP version request: %w", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("fetch %s: %w", endpoint, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("fetch %s: unexpected status %d", endpoint, resp.StatusCode)
	}
	var payload struct {
		WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return "", fmt.Errorf("decode %s: %w", endpoint, err)
	}
	if strings.TrimSpace(payload.WebSocketDebuggerURL) == "" {
		return "", fmt.Errorf("fetch %s: missing webSocketDebuggerUrl", endpoint)
	}
	return strings.TrimSpace(payload.WebSocketDebuggerURL), nil
}

// CreateSharedTab creates a new browser tab via the CDP HTTP endpoint
// (/json/new?about:blank) so Chromium owns the tab independently of chromedp.
func CreateSharedTab(ctx context.Context, httpBaseURL string) (target.ID, error) {
	u := strings.TrimRight(strings.TrimSpace(httpBaseURL), "/")
	if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		return "", fmt.Errorf("unsupported CDP HTTP URL scheme: %q", httpBaseURL)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	endpoint := u + "/json/new?about:blank"

	tryMethod := func(method string) (target.ID, int, error) {
		reqCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(reqCtx, method, endpoint, nil)
		if err != nil {
			return "", 0, fmt.Errorf("build %s request: %w", method, err)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return "", 0, fmt.Errorf("%s %s: %w", method, endpoint, err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return "", resp.StatusCode, fmt.Errorf("%s %s: unexpected status %d", method, endpoint, resp.StatusCode)
		}
		var payload struct {
			ID string `json:"id"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
			return "", resp.StatusCode, fmt.Errorf("decode %s: %w", endpoint, err)
		}
		id := strings.TrimSpace(payload.ID)
		if id == "" {
			return "", resp.StatusCode, fmt.Errorf("%s %s: missing tab id", method, endpoint)
		}
		return target.ID(id), resp.StatusCode, nil
	}

	id, status, err := tryMethod(http.MethodPut)
	if err == nil {
		return id, nil
	}
	if status == http.StatusMethodNotAllowed {
		id, _, getErr := tryMethod(http.MethodGet)
		if getErr == nil {
			return id, nil
		}
		return "", fmt.Errorf("create shared tab failed: PUT (%v); GET fallback (%w)", err, getErr)
	}
	return "", fmt.Errorf("create shared tab failed: %w", err)
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}

func pickFreeLoopbackPort() (int, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, fmt.Errorf("pick loopback debugging port: %w", err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port, nil
}

func launchSharedBrowser(bin, profileDir string) (string, string, error) {
	if err := os.MkdirAll(profileDir, 0o700); err != nil {
		return "", "", fmt.Errorf("create shared browser profile directory: %w", err)
	}
	statePath := filepath.Join(profileDir, "cdp.json")
	if data, err := os.ReadFile(statePath); err == nil {
		var state cdpState
		if json.Unmarshal(data, &state) == nil && state.Port > 0 {
			httpBase := fmt.Sprintf("http://127.0.0.1:%d", state.Port)
			if wsURL, err := ResolveWebSocketURL(context.Background(), httpBase); err == nil {
				return wsURL, httpBase, nil
			}
		}
	}

	port, err := pickFreeLoopbackPort()
	if err != nil {
		return "", "", err
	}
	cmd := exec.Command(bin,
		fmt.Sprintf("--remote-debugging-port=%d", port),
		"--user-data-dir="+profileDir,
		"--no-first-run",
		"--no-default-browser-check",
		"--window-size=1280,900",
		"about:blank",
	)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return "", "", fmt.Errorf("launch shared browser: %w", err)
	}
	pid := cmd.Process.Pid
	_ = cmd.Process.Release()

	endpoint := fmt.Sprintf("http://127.0.0.1:%d", port)
	deadline := time.Now().Add(8 * time.Second)
	var lastErr error
	for time.Now().Before(deadline) {
		wsURL, err := ResolveWebSocketURL(context.Background(), endpoint)
		if err == nil {
			if raw, mErr := json.Marshal(cdpState{Port: port, PID: pid}); mErr == nil {
				_ = os.WriteFile(statePath, raw, 0o600)
			}
			return wsURL, endpoint, nil
		}
		lastErr = err
		time.Sleep(150 * time.Millisecond)
	}
	return "", "", fmt.Errorf("shared browser CDP not ready at %s within 8s: %w", endpoint, lastErr)
}

// HostFacts summarizes observed browser activity for host reporting.
type HostFacts struct {
	VisitedOrigins   []string `json:"visited_origins"`
	BlockedOrigins   []string `json:"blocked_origins"`
	LatestScreenshot string   `json:"latest_screenshot,omitempty"`
	ConsoleErrors    []string `json:"console_errors"`
}

// Controller manages a single Chromium browser session over CDP.
type Controller struct {
	mu               sync.Mutex
	opts             Options
	policy           *OriginPolicy
	allocCtx         context.Context
	allocCancel      context.CancelFunc
	browserCtx       context.Context
	browserCancel    context.CancelFunc
	sharedBrowser    bool
	started          bool
	closed           bool
	visitedOrigins   map[string]bool
	latestScreenshot string
	screenshotSeq    int

	consoleMu     sync.Mutex
	consoleErrors []string
}

// NewController constructs a lazy browser Controller. The browser process is not
// launched until the first browser action executes.
func NewController(opts Options) (*Controller, error) {
	if strings.TrimSpace(opts.SandboxDir) == "" {
		return nil, errors.New("sandbox directory is required")
	}
	absSandbox, err := filepath.Abs(opts.SandboxDir)
	if err != nil {
		return nil, fmt.Errorf("resolve sandbox directory: %w", err)
	}
	opts.SandboxDir = absSandbox

	return &Controller{
		opts:           opts,
		policy:         NewOriginPolicy(opts.AllowedOrigins, opts.ApproveOrigin),
		visitedOrigins: make(map[string]bool),
	}, nil
}

// Close shuts down the browser process and allocator cleanly. It is safe to call multiple times.
func (c *Controller) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.closed {
		return nil
	}
	c.closed = true
	c.started = false

	if c.sharedBrowser {
		// Shared tabs are created via /json/new and attached with WithTargetID
		// and WithDetachOnCancel, so canceling detaches cleanly without
		// sending Target.closeTarget.
		if c.browserCancel != nil {
			c.browserCancel()
			c.browserCancel = nil
		}
		if c.allocCancel != nil {
			c.allocCancel()
			c.allocCancel = nil
		}
	} else {
		if c.browserCancel != nil {
			c.browserCancel()
			c.browserCancel = nil
		}
		if c.allocCancel != nil {
			c.allocCancel()
			c.allocCancel = nil
		}
	}
	c.browserCtx = nil
	c.allocCtx = nil
	return nil
}

// Facts returns a snapshot of observed origins, latest screenshot path, and console errors.
func (c *Controller) Facts() HostFacts {
	c.mu.Lock()
	visited := make([]string, 0, len(c.visitedOrigins))
	for o := range c.visitedOrigins {
		visited = append(visited, o)
	}
	sort.Strings(visited)
	latestScreenshot := c.latestScreenshot
	blocked := c.policy.BlockedOrigins()
	c.mu.Unlock()

	return HostFacts{
		VisitedOrigins:   visited,
		BlockedOrigins:   blocked,
		LatestScreenshot: latestScreenshot,
		ConsoleErrors:    c.copyConsoleErrors(),
	}
}

func (c *Controller) ensureStartedLocked() error {
	if c.closed {
		return errors.New("browser controller is closed")
	}
	if c.started {
		return nil
	}

	headless := c.opts.Headless || os.Getenv("KH_BROWSER_HEADLESS") == "1"

	// Case A: explicit CDP URL (option or KH_BROWSER_CDP_URL env var).
	if cdpURL := firstNonEmpty(c.opts.CDPURL, os.Getenv("KH_BROWSER_CDP_URL")); cdpURL != "" {
		wsURL, err := ResolveWebSocketURL(context.Background(), cdpURL)
		if err != nil {
			return fmt.Errorf("resolve CDP URL: %w", err)
		}
		allocCtx, allocCancel := remote.NewAllocator(context.Background(), wsURL)
		ctxOpts := []chromedp.ContextOption{
			chromedp.WithListener(c.handleTargetEvent),
			chromedp.WithDetachOnCancel(),
		}
		if strings.HasPrefix(cdpURL, "http://") || strings.HasPrefix(cdpURL, "https://") {
			tabID, err := CreateSharedTab(context.Background(), cdpURL)
			if err != nil {
				allocCancel()
				return fmt.Errorf("create tab on CDP browser: %w", err)
			}
			ctxOpts = append(ctxOpts, chromedp.WithTargetID(tabID))
		}
		browserCtx, browserCancel := chromedp.NewContext(allocCtx, ctxOpts...)
		if err := chromedp.Do(browserCtx); err != nil {
			browserCancel()
			allocCancel()
			return fmt.Errorf("attach to CDP browser: %w", err)
		}
		c.allocCtx = allocCtx
		c.allocCancel = allocCancel
		c.browserCtx = browserCtx
		c.browserCancel = browserCancel
		c.sharedBrowser = true
		c.started = true
		return nil
	}

	// Case B: shared persistent profile window when visible (not headless).
	if strings.TrimSpace(c.opts.ProfileDir) != "" && !headless {
		bin, err := FindBrowserBinary(c.opts.BinaryPath)
		if err != nil {
			return err
		}
		wsURL, httpBaseURL, err := launchSharedBrowser(bin, strings.TrimSpace(c.opts.ProfileDir))
		if err != nil {
			return err
		}
		tabID, err := CreateSharedTab(context.Background(), httpBaseURL)
		if err != nil {
			return fmt.Errorf("create tab on shared browser: %w", err)
		}
		allocCtx, allocCancel := remote.NewAllocator(context.Background(), wsURL)
		browserCtx, browserCancel := chromedp.NewContext(allocCtx, chromedp.WithTargetID(tabID), chromedp.WithDetachOnCancel(), chromedp.WithListener(c.handleTargetEvent))
		if err := chromedp.Do(browserCtx); err != nil {
			browserCancel()
			allocCancel()
			return fmt.Errorf("attach to shared browser: %w", err)
		}
		c.allocCtx = allocCtx
		c.allocCancel = allocCancel
		c.browserCtx = browserCtx
		c.browserCancel = browserCancel
		c.sharedBrowser = true
		c.started = true
		return nil
	}

	// Case C: isolated ephemeral browser (headless or empty ProfileDir).
	bin, err := FindBrowserBinary(c.opts.BinaryPath)
	if err != nil {
		return err
	}

	profileDir := filepath.Join(c.opts.SandboxDir, "profile")
	if err := os.MkdirAll(profileDir, 0o755); err != nil {
		return fmt.Errorf("create browser profile directory: %w", err)
	}

	allocOpts := make([]chromedp.ExecAllocatorOption, 0, len(chromedp.DefaultExecAllocatorOptions)+6)
	allocOpts = append(allocOpts, chromedp.DefaultExecAllocatorOptions[:]...)
	allocOpts = append(allocOpts,
		chromedp.ExecPath(bin),
		chromedp.UserDataDir(profileDir),
		chromedp.Flag("headless", headless),
		chromedp.Flag("no-first-run", true),
		chromedp.Flag("no-default-browser-check", true),
		chromedp.WindowSize(1280, 900),
	)

	allocCtx, allocCancel := chromedp.NewExecAllocator(context.Background(), allocOpts...)
	browserCtx, browserCancel := chromedp.NewContext(allocCtx, chromedp.WithListener(c.handleTargetEvent))

	// Allocate the browser on browserCtx itself without a per-action timeout so
	// subsequent derived action contexts can time out without stopping the browser.
	if err := chromedp.Do(browserCtx); err != nil {
		browserCancel()
		allocCancel()
		return fmt.Errorf("launch browser: %w", err)
	}

	c.allocCtx = allocCtx
	c.allocCancel = allocCancel
	c.browserCtx = browserCtx
	c.browserCancel = browserCancel
	c.sharedBrowser = false
	c.started = true
	return nil
}

// actionContextLocked derives a cancellable chromedp context bounded by timeout and caller ctx.
func (c *Controller) actionContextLocked(ctx context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	if ctx == nil {
		ctx = context.Background()
	}
	if timeout <= 0 {
		timeout = defaultActionTimeout
	}

	actCtx, cancel := context.WithTimeout(c.browserCtx, timeout)
	stop := context.AfterFunc(ctx, cancel)
	return actCtx, func() {
		stop()
		cancel()
	}
}

func (c *Controller) recordVisitedOriginLocked(rawURL string) {
	if origin, err := NormalizeOrigin(rawURL); err == nil {
		c.visitedOrigins[origin] = true
	}
}

func (c *Controller) handleTargetEvent(ev any) {
	switch e := ev.(type) {
	case *runtime.EventConsoleAPICalled:
		if e.Type != runtime.ConsoleAPICalledTypeError && e.Type != runtime.ConsoleAPICalledTypeWarning {
			return
		}
		parts := make([]string, 0, len(e.Args))
		for _, arg := range e.Args {
			if s := formatRemoteObject(arg); s != "" {
				parts = append(parts, s)
			}
		}
		msg := strings.Join(parts, " ")
		if msg == "" {
			msg = "(empty)"
		}
		c.appendConsoleError(fmt.Sprintf("[%s] %s", e.Type, msg))

	case *runtime.EventExceptionThrown:
		if e.ExceptionDetails == nil {
			return
		}
		msg := strings.TrimSpace(e.ExceptionDetails.Text)
		if e.ExceptionDetails.Exception != nil {
			if desc := formatRemoteObject(e.ExceptionDetails.Exception); desc != "" && !strings.Contains(msg, desc) {
				if msg != "" {
					msg += ": " + desc
				} else {
					msg = desc
				}
			}
		}
		if msg == "" {
			msg = "uncaught exception"
		}
		c.appendConsoleError("[exception] " + msg)
	}
}

func (c *Controller) appendConsoleError(entry string) {
	c.consoleMu.Lock()
	defer c.consoleMu.Unlock()
	if len(c.consoleErrors) >= maxConsoleErrors {
		copy(c.consoleErrors, c.consoleErrors[1:])
		c.consoleErrors[len(c.consoleErrors)-1] = entry
		return
	}
	c.consoleErrors = append(c.consoleErrors, entry)
}

func (c *Controller) copyConsoleErrors() []string {
	c.consoleMu.Lock()
	defer c.consoleMu.Unlock()
	out := make([]string, len(c.consoleErrors))
	copy(out, c.consoleErrors)
	return out
}

func formatRemoteObject(obj *runtime.RemoteObject) string {
	if obj == nil {
		return ""
	}
	if obj.Description != "" {
		return obj.Description
	}
	if len(obj.Value) > 0 {
		var s string
		if err := json.Unmarshal(obj.Value, &s); err == nil {
			return s
		}
		return string(obj.Value)
	}
	if obj.UnserializableValue != "" {
		return string(obj.UnserializableValue)
	}
	if obj.ClassName != "" {
		return obj.ClassName
	}
	return string(obj.Type)
}
