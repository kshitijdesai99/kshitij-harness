package main

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// ResolveLocalFile validates and resolves a workspace-relative or permitted
// local file path (workspace cwd or /tmp) so generated images and artifacts
// can be rendered inline in the Web UI.
func (a *webApp) ResolveLocalFile(_ context.Context, requestedPath string) (string, error) {
	p := strings.TrimSpace(requestedPath)
	if strings.HasPrefix(strings.ToLower(p), "file://") {
		if u, err := url.Parse(p); err == nil && strings.EqualFold(u.Scheme, "file") {
			if u.Host != "" && !strings.EqualFold(u.Host, "localhost") {
				return "", fmt.Errorf("unsupported file URL host")
			}
			p = u.Path
		} else {
			if idx := strings.IndexByte(p, '#'); idx >= 0 {
				p = p[:idx]
			}
			if idx := strings.IndexByte(p, '?'); idx >= 0 {
				p = p[:idx]
			}
			p = p[len("file://"):]
			if strings.HasPrefix(strings.ToLower(p), "localhost/") {
				p = p[len("localhost"):]
			}
			if unescaped, uerr := url.PathUnescape(p); uerr == nil {
				p = unescaped
			}
		}
	} else {
		if idx := strings.IndexByte(p, '#'); idx >= 0 {
			p = p[:idx]
		}
		if idx := strings.IndexByte(p, '?'); idx >= 0 {
			p = p[:idx]
		}
	}
	p = strings.TrimSpace(p)
	if p == "" {
		return "", fmt.Errorf("empty file path")
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(a.cwd, p)
	}
	p = filepath.Clean(p)
	resolved, err := filepath.EvalSymlinks(p)
	if err != nil {
		return "", fmt.Errorf("file not found")
	}
	info, err := os.Stat(resolved)
	if err != nil || !info.Mode().IsRegular() {
		return "", fmt.Errorf("not a regular file")
	}

	allowedRoots := []string{}
	if cwdReal, err := filepath.EvalSymlinks(a.cwd); err == nil {
		allowedRoots = append(allowedRoots, cwdReal)
	} else {
		allowedRoots = append(allowedRoots, filepath.Clean(a.cwd))
	}
	if tmpReal, err := filepath.EvalSymlinks(os.TempDir()); err == nil {
		allowedRoots = append(allowedRoots, tmpReal)
	}
	if privTmp, err := filepath.EvalSymlinks("/tmp"); err == nil {
		allowedRoots = append(allowedRoots, privTmp)
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		sandboxDir := filepath.Join(home, ".kh", "browser-sandbox")
		if sandboxReal, err := filepath.EvalSymlinks(sandboxDir); err == nil {
			allowedRoots = append(allowedRoots, sandboxReal)
		} else {
			allowedRoots = append(allowedRoots, filepath.Clean(sandboxDir))
		}
	}

	within := false
	for _, root := range allowedRoots {
		if resolved == root || strings.HasPrefix(resolved, root+string(filepath.Separator)) {
			within = true
			break
		}
	}
	if !within {
		return "", fmt.Errorf("file is outside workspace")
	}
	// Never expose hidden credential directories or .env files.
	base := strings.ToLower(filepath.Base(resolved))
	if base == ".env" || strings.HasPrefix(base, ".env.") {
		return "", fmt.Errorf("access denied")
	}
	return resolved, nil
}
