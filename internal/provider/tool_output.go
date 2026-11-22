package provider

import "unicode/utf8"

// ClipToolOutput preserves byte-exact excerpts and announces the omission.
// The byte budget is for text, not the protocol envelope or attached images.
func ClipToolOutput(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	const marker = "[kh: output clipped; rerun a narrower read for exact text]"
	const gap = "\n" + marker + "\n"
	if limit <= len(gap) {
		if len(text) <= len(marker) {
			return text // don't replace short results with a longer notice
		}
		return marker
	}
	head := (limit - len(gap)) / 2
	tail := len(text) - (limit - len(gap) - head)
	for head > 0 && !utf8.RuneStart(text[head]) {
		head--
	}
	for tail < len(text) && !utf8.RuneStart(text[tail]) {
		tail++
	}
	return text[:head] + gap + text[tail:]
}
