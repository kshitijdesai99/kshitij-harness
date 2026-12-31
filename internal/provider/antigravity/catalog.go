package antigravity

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"kh/internal/provider"
)

var effortSuffixes = []string{"xhigh", "high", "medium", "low", "max", "none"}
var effortOrder = []string{"none", "low", "medium", "high", "xhigh", "max"}

func resolveBinary() (string, error) {
	if path, err := exec.LookPath("agy"); err == nil {
		return path, nil
	}
	if home, err := os.UserHomeDir(); err == nil {
		candidate := filepath.Join(home, ".local", "bin", "agy")
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("antigravity CLI (agy) not found on PATH")
}

// SplitEffortSuffix splits an Antigravity model slug like "gemini-helium-low"
// into ("gemini-helium", "low"). Models without a baked-in effort suffix
// return (slug, "").
func SplitEffortSuffix(slug string) (base, effort string) {
	lower := strings.ToLower(strings.TrimSpace(slug))
	for _, suf := range effortSuffixes {
		suffix := "-" + suf
		if strings.HasSuffix(lower, suffix) && len(lower) > len(suffix) {
			return slug[:len(slug)-len(suffix)], suf
		}
	}
	return slug, ""
}

// ListModels queries the signed-in Antigravity CLI (`agy models`) and parses
// its live model catalog.
func ListModels(ctx context.Context) ([]provider.ModelInfo, error) {
	bin, err := resolveBinary()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "models")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, FormatModelsError(stderr.String(), ctx.Err(), err)
	}
	models := ParseModelsOutput(stdout.String())
	if len(models) == 0 {
		return nil, fmt.Errorf("agy models returned no models (check `agy login`)")
	}
	return models, nil
}

func cleanModelsStderr(raw string) string {
	stripped := ansi.Strip(raw)
	stripped = strings.ReplaceAll(stripped, "\r", "\n")
	lines := strings.Split(stripped, "\n")
	kept := make([]string, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.Contains(line, "Fetching available models...") {
			continue
		}
		kept = append(kept, line)
	}
	return strings.Join(kept, "\n")
}

// FormatModelsError formats an `agy models` command failure, stripping ANSI
// escapes and spinner-only lines from stderr and surfacing timeouts clearly.
func FormatModelsError(stderr string, ctxErr, runErr error) error {
	detail := cleanModelsStderr(stderr)
	if errors.Is(ctxErr, context.DeadlineExceeded) {
		if detail != "" {
			return fmt.Errorf("agy models timed out after 15s: %s", detail)
		}
		return fmt.Errorf("agy models timed out after 15s")
	}
	if detail == "" && runErr != nil {
		detail = runErr.Error()
	}
	return fmt.Errorf("agy models failed: %s", detail)
}

// ParseModelsOutput parses `agy models` stdout lines (`<slug>\t<Display Name>`
// or space-separated columns) into ModelInfo entries, deriving exact
// SupportedEfforts from sibling effort variants in the catalog.
func ParseModelsOutput(raw string) []provider.ModelInfo {
	lines := strings.Split(raw, "\n")
	out := make([]provider.ModelInfo, 0, len(lines))
	seen := make(map[string]bool)
	familyEfforts := make(map[string]map[string]bool)

	for _, line := range lines {
		if idx := strings.LastIndexByte(line, '\r'); idx >= 0 {
			line = line[idx+1:]
		}
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "Fetching") || strings.HasPrefix(line, "Usage:") {
			continue
		}
		var slug, display string
		if tab := strings.IndexByte(line, '\t'); tab > 0 {
			slug = strings.TrimSpace(line[:tab])
			display = strings.TrimSpace(line[tab+1:])
		} else {
			fields := strings.Fields(line)
			if len(fields) == 0 {
				continue
			}
			slug = fields[0]
			if len(fields) > 1 {
				display = strings.Join(fields[1:], " ")
			}
		}
		if slug == "" || seen[slug] || strings.ContainsAny(slug, " \t:/") {
			continue
		}
		seen[slug] = true
		if display == "" {
			display = slug
		}
		base, effort := SplitEffortSuffix(slug)
		if effort != "" {
			if familyEfforts[base] == nil {
				familyEfforts[base] = make(map[string]bool)
			}
			familyEfforts[base][effort] = true
		}
		out = append(out, provider.ModelInfo{
			ID:            slug,
			DisplayName:   display,
			Provider:      "antigravity",
			DefaultEffort: effort,
		})
	}

	for i := range out {
		base, effort := SplitEffortSuffix(out[i].ID)
		if effort != "" {
			available := familyEfforts[base]
			ordered := make([]string, 0, len(available))
			for _, level := range effortOrder {
				if available[level] {
					ordered = append(ordered, level)
				}
			}
			out[i].SupportedEfforts = ordered
		}
	}
	return out
}
