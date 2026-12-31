package browser

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

var macOSBrowserCandidates = []string{
	"/Applications/Brave Browser.app/Contents/MacOS/Brave Browser",
	"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
	"/Applications/Chromium.app/Contents/MacOS/Chromium",
	"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
}

var pathBrowserCandidates = []string{
	"brave-browser",
	"google-chrome",
	"chromium",
	"chromium-browser",
	"microsoft-edge",
}

// FindBrowserBinary locates a Chromium-based browser executable.
// Lookup order: explicit override, KH_BROWSER_BIN, macOS app bundles, PATH.
func FindBrowserBinary(override string) (string, error) {
	if trimmed := strings.TrimSpace(override); trimmed != "" {
		resolved, err := resolveBrowserExecutable(trimmed)
		if err != nil {
			return "", fmt.Errorf("browser binary override %q: %w", trimmed, err)
		}
		return resolved, nil
	}

	if envBin := strings.TrimSpace(os.Getenv("KH_BROWSER_BIN")); envBin != "" {
		resolved, err := resolveBrowserExecutable(envBin)
		if err != nil {
			return "", fmt.Errorf("KH_BROWSER_BIN %q: %w", envBin, err)
		}
		return resolved, nil
	}

	for _, candidate := range macOSBrowserCandidates {
		if isExecutableFile(candidate) {
			return candidate, nil
		}
	}

	for _, name := range pathBrowserCandidates {
		if found, err := exec.LookPath(name); err == nil && isExecutableFile(found) {
			return found, nil
		}
	}

	return "", errors.New("no supported Chromium-based browser found; set KH_BROWSER_BIN or pass an explicit binary path")
}

func resolveBrowserExecutable(candidate string) (string, error) {
	if strings.ContainsRune(candidate, os.PathSeparator) || filepath.IsAbs(candidate) {
		abs, err := filepath.Abs(candidate)
		if err != nil {
			return "", err
		}
		if !isExecutableFile(abs) {
			return "", fmt.Errorf("not an executable file: %s", abs)
		}
		return abs, nil
	}

	found, err := exec.LookPath(candidate)
	if err != nil {
		return "", err
	}
	if !isExecutableFile(found) {
		return "", fmt.Errorf("not an executable file: %s", found)
	}
	return found, nil
}

func isExecutableFile(path string) bool {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return false
	}
	return info.Mode()&0o111 != 0
}
