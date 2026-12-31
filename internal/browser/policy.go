package browser

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

// NormalizeOrigin validates rawURL and returns its canonical "scheme://host[:port]" origin.
// Only http and https schemes are allowed.
func NormalizeOrigin(rawURL string) (string, error) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return "", errors.New("empty URL")
	}

	u, err := url.Parse(trimmed)
	if err != nil {
		return "", fmt.Errorf("invalid URL %q: %w", rawURL, err)
	}

	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", fmt.Errorf("unsupported URL scheme %q: only http and https are allowed", u.Scheme)
	}

	host := strings.ToLower(u.Hostname())
	if host == "" {
		return "", fmt.Errorf("URL %q is missing a host", rawURL)
	}

	port := u.Port()
	if (scheme == "http" && port == "80") || (scheme == "https" && port == "443") {
		port = ""
	}

	hostPort := host
	if strings.Contains(host, ":") {
		hostPort = "[" + host + "]"
	}
	if port != "" {
		hostPort = hostPort + ":" + port
	}

	return scheme + "://" + hostPort, nil
}

// IsLoopbackOrigin reports whether origin refers to localhost, 127.0.0.1, or [::1].
func IsLoopbackOrigin(origin string) bool {
	u, err := url.Parse(strings.TrimSpace(origin))
	if err != nil {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// OriginPolicy governs which origins a browser controller may visit.
type OriginPolicy struct {
	mu        sync.Mutex
	approved  map[string]bool
	blocked   map[string]bool
	approveFn func(ctx context.Context, origin string) (bool, error)
}

// NewOriginPolicy creates an OriginPolicy seeded with allowedOrigins and an optional approval callback.
func NewOriginPolicy(allowedOrigins []string, approveFn func(ctx context.Context, origin string) (bool, error)) *OriginPolicy {
	p := &OriginPolicy{
		approved:  make(map[string]bool),
		blocked:   make(map[string]bool),
		approveFn: approveFn,
	}
	for _, raw := range allowedOrigins {
		if norm, err := NormalizeOrigin(raw); err == nil {
			p.approved[norm] = true
		}
	}
	return p
}

// Check verifies whether rawURL is permitted. Loopback origins are automatically allowed.
// Non-loopback origins must be pre-approved or approved by the callback; otherwise they are
// recorded as blocked and an error containing "ORIGIN_APPROVAL_REQUIRED: <origin>" is returned.
func (p *OriginPolicy) Check(ctx context.Context, rawURL string) (string, error) {
	origin, err := NormalizeOrigin(rawURL)
	if err != nil {
		return "", err
	}
	if IsLoopbackOrigin(origin) {
		return origin, nil
	}

	p.mu.Lock()
	if p.approved[origin] {
		p.mu.Unlock()
		return origin, nil
	}
	approveFn := p.approveFn
	p.mu.Unlock()

	if approveFn != nil {
		ok, err := approveFn(ctx, origin)
		if err != nil {
			p.recordBlocked(origin)
			return "", fmt.Errorf("ORIGIN_APPROVAL_REQUIRED: %s: %w", origin, err)
		}
		if ok {
			p.mu.Lock()
			p.approved[origin] = true
			delete(p.blocked, origin)
			p.mu.Unlock()
			return origin, nil
		}
	}

	p.recordBlocked(origin)
	return "", fmt.Errorf("ORIGIN_APPROVAL_REQUIRED: %s", origin)
}

func (p *OriginPolicy) recordBlocked(origin string) {
	p.mu.Lock()
	p.blocked[origin] = true
	p.mu.Unlock()
}

// BlockedOrigins returns a sorted slice of origins that were denied.
func (p *OriginPolicy) BlockedOrigins() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]string, 0, len(p.blocked))
	for o := range p.blocked {
		out = append(out, o)
	}
	sort.Strings(out)
	return out
}

// ApprovedOrigins returns a sorted slice of explicitly approved non-loopback origins.
func (p *OriginPolicy) ApprovedOrigins() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]string, 0, len(p.approved))
	for o := range p.approved {
		out = append(out, o)
	}
	sort.Strings(out)
	return out
}

// SandboxPath resolves <sandboxDir>/<subdir>/<filename> and rejects any path traversal
// or symlink escaping <sandboxDir>/<subdir>/.
func SandboxPath(sandboxDir, subdir, filename string) (string, error) {
	if strings.TrimSpace(sandboxDir) == "" {
		return "", errors.New("sandbox directory is required")
	}
	if strings.TrimSpace(filename) == "" {
		return "", errors.New("filename is required")
	}
	if filepath.IsAbs(filename) {
		return "", fmt.Errorf("filename %q must be relative", filename)
	}
	if filepath.IsAbs(subdir) {
		return "", fmt.Errorf("subdir %q must be relative", subdir)
	}

	absSandbox, err := filepath.Abs(sandboxDir)
	if err != nil {
		return "", fmt.Errorf("resolve sandbox dir: %w", err)
	}
	baseDir := absSandbox
	if subdir != "" {
		baseDir = filepath.Join(absSandbox, subdir)
		if err := ensureWithin(absSandbox, baseDir); err != nil {
			return "", fmt.Errorf("subdir %q escapes sandbox: %w", subdir, err)
		}
	}

	target := filepath.Join(baseDir, filename)
	if err := ensureWithin(baseDir, target); err != nil {
		return "", fmt.Errorf("filename %q escapes sandbox: %w", filename, err)
	}

	resolvedBase, err := evalSymlinksWithMissing(baseDir)
	if err != nil {
		return "", fmt.Errorf("resolve sandbox base symlinks: %w", err)
	}
	resolvedTarget, err := evalSymlinksWithMissing(target)
	if err != nil {
		return "", fmt.Errorf("resolve target symlinks: %w", err)
	}
	if err := ensureWithin(resolvedBase, resolvedTarget); err != nil {
		return "", fmt.Errorf("symlink escapes sandbox: %w", err)
	}

	return target, nil
}

func ensureWithin(base, target string) error {
	rel, err := filepath.Rel(base, target)
	if err != nil {
		return err
	}
	if rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("path %q is outside %q", target, base)
	}
	return nil
}

func evalSymlinksWithMissing(path string) (string, error) {
	cleaned := filepath.Clean(path)
	var missing []string
	cur := cleaned
	for {
		resolved, err := filepath.EvalSymlinks(cur)
		if err == nil {
			for i := len(missing) - 1; i >= 0; i-- {
				resolved = filepath.Join(resolved, missing[i])
			}
			return resolved, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return cleaned, nil
		}
		missing = append(missing, filepath.Base(cur))
		cur = parent
	}
}
