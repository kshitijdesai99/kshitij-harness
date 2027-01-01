package provider

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// TitleSystemPrompt instructs a model to return a concise plain-text session title.
const TitleSystemPrompt = "Generate a concise 3 to 6 word title summarizing this coding chat request. " +
	"Output ONLY the plain title text with no quotes, markdown, numbering, or trailing punctuation."

// TitlePrompt formats a bounded user request snippet for title generation.
func TitlePrompt(userMessage string) (string, error) {
	snippet := TruncateRunes(strings.TrimSpace(userMessage), 600)
	if snippet == "" {
		return "", fmt.Errorf("empty prompt for title")
	}
	return "Request:\n" + snippet, nil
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
	return TruncateRunes(s, 72)
}

// TruncateRunes bounds s to at most maxRunes Unicode code points.
func TruncateRunes(s string, maxRunes int) string {
	if utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	runes := []rune(s)
	return strings.TrimSpace(string(runes[:maxRunes]))
}
