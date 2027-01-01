package antigravity

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"kh/internal/provider"
)

// TitleModel is the lightweight Antigravity model used for background session titles.
const TitleModel = "gemini-helium-low"

// GenerateTitle asks Antigravity's gemini-helium-low to produce a concise 3-6 word
// title for a chat session.
func GenerateTitle(ctx context.Context, userMessage string) (string, error) {
	bin, err := resolveBinary()
	if err != nil {
		return "", err
	}
	reqPrompt, err := provider.TitlePrompt(userMessage)
	if err != nil {
		return "", err
	}

	prompt := provider.TitleSystemPrompt + "\n\n" + reqPrompt

	tctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	cmd := exec.CommandContext(
		tctx,
		bin,
		"--sandbox",
		"--disable-slash-commands",
		"--model", TitleModel,
		"--print-timeout", "25s",
		"--output-format", "json",
		"-p", prompt,
	)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		detail := strings.TrimSpace(stderr.String())
		if detail == "" {
			detail = err.Error()
		}
		return "", fmt.Errorf("title generation failed: %s", detail)
	}

	var resp struct {
		Status   string `json:"status"`
		Response string `json:"response"`
		Error    string `json:"error"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(stdout.Bytes()), &resp); err != nil {
		return "", fmt.Errorf("parse title response: %w", err)
	}
	if resp.Status != "" && resp.Status != "SUCCESS" {
		return "", fmt.Errorf("title status %s: %s", resp.Status, resp.Error)
	}
	title := CleanTitle(resp.Response)
	if title == "" {
		return "", fmt.Errorf("empty generated title")
	}
	return title, nil
}

// CleanTitle normalizes an LLM-generated title into a single clean sidebar line.
func CleanTitle(raw string) string {
	return provider.CleanTitle(raw)
}

func truncateRunes(s string, maxRunes int) string {
	return provider.TruncateRunes(s, maxRunes)
}
