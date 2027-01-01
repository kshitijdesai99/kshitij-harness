package projectconfig_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSkillSelection(t *testing.T) {
	_, root := fixture(t)
	for _, key := range []string{"study-together", "ask", "new", "other-skill"} {
		write(t, root, ".agents/skills/"+key+"/SKILL.md", "REFERENCE $ARGUMENTS")
	}
	write(t, root, ".agents/commands/stand-alone.md", "COMMAND")
	c := load(t, root)
	for _, tc := range []struct{ message, key, args string }{
		{"/study-together\nline 1\nline 2", "study-together", "line 1\nline 2"},
		{"/study-together first\r\nsecond", "study-together", "first\r\nsecond"},
		{"Study together\nline 1\nline 2", "study-together", "line 1\nline 2"},
		{"line 1\nline 2\nSTUDY-TOGETHER", "study-together", "line 1\nline 2"},
		{"~~~go\ncode\n~~~\n\nstudy together", "study-together", "~~~go\ncode\n~~~"},
		{"  /ask question  ", "ask", "question"},
		{"use ask skill\nquestion", "ask", "question"},
	} {
		got, skill := c.ExpandUserMessage(tc.message)
		if skill != tc.key || !strings.HasPrefix(got, tc.message+"\n") || !strings.Contains(got, "REFERENCE "+tc.args) || !strings.Contains(got, "not authorization") {
			t.Errorf("expand %q: skill %q, got %q", tc.message, skill, got)
		}
	}
	for _, msg := range []string{"ask", "stand alone", "use new skill", "/new\nX", "we study together", "study together?", "> study together", "    study together", "`study together`", "text\nstudy together\ntext", "study together\nother skill", "```md\nstudy together", "~~~~md\n~~~\nstudy together", "text\n/other-skill", "/unknown\nstudy together"} {
		if got, skill := c.ExpandUserMessage(msg); skill != "" || got != msg {
			t.Errorf("unexpected activation %q: %q", msg, got)
		}
	}
	if got, skill := c.ExpandUserMessage("/stand-alone"); !strings.Contains(got, "COMMAND") || skill != "" {
		t.Fatalf("command incorrectly marked as skill: %q, %q", got, skill)
	}
	if err := os.Remove(filepath.Join(root, ".agents/skills/study-together/SKILL.md")); err != nil {
		t.Fatal(err)
	}
	if got, skill := c.ExpandUserMessage("study together"); skill != "" || !strings.Contains(got, "could not be loaded") {
		t.Fatalf("failed load incorrectly marked as skill: %q, %q", got, skill)
	}
}
