package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const binaryWatchDebounce = 500 * time.Millisecond

func resolvedExecutable() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		return real
	}
	return exe
}

// binaryFingerprint returns a deterministic identity for a regular file based on
// its resolved path, device/inode, size, and nanosecond modification time.
func binaryFingerprint(path string) (string, error) {
	resolved := path
	if real, err := filepath.EvalSymlinks(path); err == nil {
		resolved = real
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("not a regular file: %s", resolved)
	}
	dev, ino := fileDevIno(info)
	return fmt.Sprintf("%s:%d:%d:%d:%d", resolved, dev, ino, info.Size(), info.ModTime().UnixNano()), nil
}

func executableBinaryFingerprint(path string) (string, bool) {
	resolved := path
	if real, err := filepath.EvalSymlinks(path); err == nil {
		resolved = real
	}
	info, err := os.Stat(resolved)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
		return "", false
	}
	dev, ino := fileDevIno(info)
	return fmt.Sprintf("%s:%d:%d:%d:%d", resolved, dev, ino, info.Size(), info.ModTime().UnixNano()), true
}

// watchBinary watches exe for replacement or modification using OS directory
// events (zero polling). When a new regular executable binary is detected and
// remains stable across the debounce interval, it signals once on the returned
// channel and stops.
func watchBinary(ctx context.Context, exe, initialFP string) <-chan struct{} {
	return watchBinaryWithDebounce(ctx, exe, initialFP, binaryWatchDebounce)
}

func watchBinaryWithDebounce(ctx context.Context, exe, initialFP string, debounce time.Duration) <-chan struct{} {
	changed := make(chan struct{}, 1)
	if exe == "" || initialFP == "" {
		close(changed)
		return changed
	}
	dir := filepath.Dir(exe)
	go func() {
		defer close(changed)
		_ = watchDirEvents(ctx, dir, func() bool {
			fp, ok := executableBinaryFingerprint(exe)
			if !ok || fp == initialFP {
				return false
			}
			for {
				timer := time.NewTimer(debounce)
				select {
				case <-ctx.Done():
					timer.Stop()
					return true
				case <-timer.C:
				}
				stableFP, ok := executableBinaryFingerprint(exe)
				if !ok || stableFP == initialFP {
					return false
				}
				if stableFP == fp {
					select {
					case changed <- struct{}{}:
					default:
					}
					return true
				}
				fp = stableFP
			}
		})
	}()
	return changed
}

func uiRestartArgs(argv0, actualAddr, sessionID string) []string {
	if argv0 == "" {
		argv0 = "kh"
	}
	args := []string{argv0, "ui", "--addr", actualAddr, "--no-open"}
	if sessionID != "" {
		args = append(args, "-s", sessionID)
	}
	return args
}

func withEnv(env []string, key, value string) []string {
	prefix := key + "="
	out := make([]string, 0, len(env)+1)
	replaced := false
	for _, kv := range env {
		if strings.HasPrefix(kv, prefix) {
			if !replaced {
				out = append(out, prefix+value)
				replaced = true
			}
			continue
		}
		out = append(out, kv)
	}
	if !replaced {
		out = append(out, prefix+value)
	}
	return out
}
