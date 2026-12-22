package antigravity

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"time"
	"unicode/utf8"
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
	snippet := truncateRunes(strings.TrimSpace(userMessage), 600)
	if snippet == "" {
		return "", fmt.Errorf("empty prompt for title")
	}

	prompt := "Generate a concise 3 to 6 word title summarizing this coding chat request. " +
		"Output ONLY the plain title text with no quotes, markdown, numbering, or trailing punctuation.\n\n" +
		"Request:\n" + snippet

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
	s := strings.TrimSpace(raw)
	if nl := strings.IndexAny(s, "\r\n"); nl >= 0 {
		s = strings.TrimSpace(s[:nl])
	}
	s = strings.TrimPrefix(s, "Title:")
	s = strings.TrimPrefix(s, "title:")
	s = strings.TrimSpace(s)
	s = strings.Trim(s, `"'`+"`*_#")
	s = strings.TrimRight(s, ".:;!?")
	s = strings.Join(strings.Fields(s), " ")
	return truncateRunes(s, 72)
}

func truncateRunes(s string, maxRunes int) string {
	if utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	runes := []rune(s)
	return strings.TrimSpace(string(runes[:maxRunes]))
}
