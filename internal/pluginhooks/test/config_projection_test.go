package pluginhooks_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kh/internal/pluginhooks"
	"kh/internal/projectconfig"
)

func TestProjectionPreservesClaudeRuntimeConfig(t *testing.T) {
	for _, custom := range []bool{false, true} {
		name := "default"
		if custom {
			name = "custom"
		}
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("CLAUDE_CONFIG_DIR", "")
			if err := os.Unsetenv("CLAUDE_CONFIG_DIR"); err != nil {
				t.Fatal(err)
			}
			config := filepath.Join(home, ".claude")
			if custom {
				config = filepath.Join(home, "custom config")
				t.Setenv("CLAUDE_CONFIG_DIR", config)
			}
			if err := os.MkdirAll(config, 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(config, "auth-sentinel"), []byte("fixture, not a credential"), 0600); err != nil {
				t.Fatal(err)
			}
			tr, err := pluginhooks.OpenTranscript("", t.TempDir(), "auth-session")
			if err != nil {
				t.Fatal(err)
			}
			if tr.ConfigDir() != config {
				t.Fatal(tr.ConfigDir())
			}
			if err := tr.AppendUser("receipt", "actual user", time.Now()); err != nil {
				t.Fatal(err)
			}
			in := input(t)
			in.SessionID = "auth-session"
			in.TranscriptPath = tr.Path()
			r := pluginhooks.Runner{}
			if _, overridden := r.Environment(in, "")["CLAUDE_CONFIG_DIR"]; overridden {
				t.Fatal("runtime config overridden")
			}
			// Like a detached side recorder, the second process inherits the
			// hook environment and scans projects by session ID rather than input path.
			h := hook(`read line; /bin/sh -c 'root=${CLAUDE_CONFIG_DIR:-$HOME/.claude}; test -f "$root/auth-sentinel" || exit 11; found=0; for p in "$root"/projects/*/"$CLAUDE_SESSION_ID.jsonl"; do test ! -f "$p" || found=1; done; test "$found" = 1' || exit $?; printf '%s' '{"additionalContext":"auth-and-transcript-ok"}'`)
			got := r.Run(context.Background(), []projectconfig.Hook{h}, in)
			if len(got.Diagnostics) != 0 || len(got.Context) != 1 || got.Context[0].Text != "auth-and-transcript-ok" {
				t.Fatalf("%+v", got)
			}
			info, err := os.Stat(config)
			if err != nil || info.Mode().Perm() != 0755 {
				t.Fatalf("shared config permissions changed: %v %v", info, err)
			}
		})
	}
}

func TestProjectionNamespaceDoesNotTouchNativeData(t *testing.T) {
	config := t.TempDir()
	projects := filepath.Join(config, "projects")
	if err := os.Mkdir(projects, 0755); err != nil {
		t.Fatal(err)
	}
	native := filepath.Join(projects, "native-project")
	if err := os.Mkdir(native, 0755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(native, "session.jsonl")
	if err := os.WriteFile(file, []byte("native data\n"), 0644); err != nil {
		t.Fatal(err)
	}
	cwd := t.TempDir()
	a, err := pluginhooks.OpenTranscript(config, filepath.Join(cwd, "a.b"), "session")
	if err != nil {
		t.Fatal(err)
	}
	b, err := pluginhooks.OpenTranscript(config, filepath.Join(cwd, "a-b"), "session")
	if err != nil {
		t.Fatal(err)
	}
	if a.Path() == b.Path() || !strings.HasPrefix(filepath.Base(filepath.Dir(a.Path())), "kh-plugin-") {
		t.Fatal("namespace collision")
	}
	if err := a.AppendUser("id", "question", time.Now()); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(file)
	if err != nil || string(data) != "native data\n" {
		t.Fatal("native data modified", err)
	}
	for _, p := range []string{projects, native} {
		info, err := os.Stat(p)
		if err != nil || info.Mode().Perm() != 0755 {
			t.Fatalf("shared permissions changed: %v %v", info, err)
		}
	}
}

func TestProjectionRejectsHardLinkedNativeFile(t *testing.T) {
	config, cwd := t.TempDir(), t.TempDir()
	tr, err := pluginhooks.OpenTranscript(config, cwd, "session")
	if err != nil {
		t.Fatal(err)
	}
	native := filepath.Join(config, "native.jsonl")
	if err := os.WriteFile(native, []byte("native data\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(tr.Path()); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(native, tr.Path()); err != nil {
		t.Fatal(err)
	}
	if err := tr.AppendUser("id", "question", time.Now()); err == nil {
		t.Fatal("accepted hard link")
	}
	data, err := os.ReadFile(native)
	info, statErr := os.Stat(native)
	if err != nil || statErr != nil || string(data) != "native data\n" || info.Mode().Perm() != 0644 {
		t.Fatal("native hard-linked data or mode changed")
	}
}

func TestProjectionRejectsDirectoryReplacement(t *testing.T) {
	config, cwd := t.TempDir(), t.TempDir()
	tr, err := pluginhooks.OpenTranscript(config, cwd, "session")
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(tr.Path())
	if err := os.Rename(dir, dir+"-saved"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dir+"-saved", dir); err != nil {
		t.Fatal(err)
	}
	if err := tr.AppendUser("id", "question", time.Now()); err == nil {
		t.Fatal("followed replaced project symlink")
	}
	if _, err := pluginhooks.OpenTranscript(config, cwd, "session"); err == nil {
		t.Fatal("accepted project symlink")
	}
	config = t.TempDir()
	if err := os.Symlink(t.TempDir(), filepath.Join(config, "projects")); err != nil {
		t.Fatal(err)
	}
	if _, err := pluginhooks.OpenTranscript(config, cwd, "session"); err == nil {
		t.Fatal("accepted projects symlink")
	}
}
