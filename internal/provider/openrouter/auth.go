// Package openrouter implements the OpenRouter Chat Completions provider.
package openrouter

import (
	"bufio"
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"kh/internal/config"
)

const (
	DefaultBaseURL = "https://openrouter.ai/api/v1"
	DefaultEnvVar  = "OPENROUTER_API_KEY"

	defaultReferer = "https://github.com/kshitijdesai/kshitij-harness"
	defaultTitle   = "kh"
)

// KeyPath returns the path where kh stores the OpenRouter API key.
func KeyPath() string {
	return filepath.Join(config.Dir(), "openrouter.key")
}

// ResolveAPIKey looks up the OpenRouter API key from the configured environment
// variable (defaulting to OPENROUTER_API_KEY) and falls back to KeyPath().
func ResolveAPIKey(pcfg config.ProviderConfig) (key, source string, err error) {
	envVar := strings.TrimSpace(pcfg.APIKeyEnv)
	if envVar == "" {
		envVar = DefaultEnvVar
	}
	if v := strings.TrimSpace(os.Getenv(envVar)); v != "" {
		return v, "env:" + envVar, nil
	}
	path := KeyPath()
	b, readErr := os.ReadFile(path)
	if readErr == nil {
		if v := strings.TrimSpace(string(b)); v != "" {
			return v, path, nil
		}
	}
	return "", "", fmt.Errorf("openrouter API key not configured (set %s or run kh login openrouter)", envVar)
}

// SaveAPIKey writes the trimmed OpenRouter API key to KeyPath() with 0600 permissions.
func SaveAPIKey(key string) error {
	trimmed := strings.TrimSpace(key)
	if trimmed == "" {
		return fmt.Errorf("openrouter API key cannot be empty")
	}
	dir := config.Dir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".openrouter-key-*")
	if err != nil {
		return err
	}
	tmpName := f.Name()
	defer os.Remove(tmpName)
	if err := f.Chmod(0o600); err != nil {
		f.Close()
		return err
	}
	if _, err := f.WriteString(trimmed + "\n"); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpName, 0o600); err != nil {
		return err
	}
	return os.Rename(tmpName, KeyPath())
}

// AuthStatus reports whether an OpenRouter API key is configured and its source
// without exposing the key value.
func AuthStatus(pcfg config.ProviderConfig) (configured bool, source string) {
	key, src, err := ResolveAPIKey(pcfg)
	if err != nil || key == "" {
		return false, ""
	}
	return true, src
}

// Login saves an OpenRouter API key from OPENROUTER_API_KEY or prompts via stdin.
func Login(ctx context.Context) error {
	if v := strings.TrimSpace(os.Getenv(DefaultEnvVar)); v != "" {
		return SaveAPIKey(v)
	}
	fmt.Fprint(os.Stderr, "OpenRouter API key: ")
	type readResult struct {
		line string
		err  error
	}
	ch := make(chan readResult, 1)
	go func() {
		line, err := bufio.NewReader(os.Stdin).ReadString('\n')
		ch <- readResult{line: line, err: err}
	}()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case res := <-ch:
		if res.err != nil && strings.TrimSpace(res.line) == "" {
			return fmt.Errorf("read openrouter API key: %w", res.err)
		}
		return SaveAPIKey(res.line)
	}
}

func resolveBaseURL(pcfg config.ProviderConfig) string {
	u := strings.TrimRight(strings.TrimSpace(pcfg.BaseURL), "/")
	if u == "" {
		return DefaultBaseURL
	}
	return u
}

func setHeaders(req *http.Request, apiKey string) {
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}
	req.Header.Set("HTTP-Referer", defaultReferer)
	req.Header.Set("X-Title", defaultTitle)
}

func redactKey(s, key string) string {
	if key == "" || s == "" {
		return s
	}
	return strings.ReplaceAll(s, key, "[REDACTED]")
}
