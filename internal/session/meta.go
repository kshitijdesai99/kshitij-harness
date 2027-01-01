package session

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

var metaMu sync.Mutex

// Meta stores lightweight UI metadata beside a session snapshot without
// modifying opaque provider-owned conversation state.
type Meta struct {
	Title           string    `json:"title,omitempty"`
	ParentSessionID string    `json:"parent_session_id,omitempty"`
	UpdatedAt       time.Time `json:"updated_at,omitempty"`
}

func metaPath(id string) (string, error) {
	base, err := path(id)
	if err != nil {
		return "", err
	}
	return strings.TrimSuffix(base, ".json") + ".meta.json", nil
}

// LoadMeta reads stored metadata for a session. Missing files return an empty Meta.
func LoadMeta(id string) Meta {
	p, err := metaPath(id)
	if err != nil {
		return Meta{}
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return Meta{}
	}
	var m Meta
	if json.Unmarshal(b, &m) != nil {
		return Meta{}
	}
	return m
}

func saveMeta(id string, mutate func(*Meta)) error {
	p, err := metaPath(id)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	metaMu.Lock()
	defer metaMu.Unlock()
	m := LoadMeta(id)
	mutate(&m)
	m.UpdatedAt = time.Now().UTC()
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(p), ".meta-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if _, err := f.Write(b); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), p)
}

// SaveTitle atomically persists a human-readable title for the given session ID.
func SaveTitle(id, title string) error {
	title = strings.TrimSpace(title)
	if title == "" {
		return nil
	}
	return saveMeta(id, func(m *Meta) { m.Title = title })
}

// SaveParentSession records which parent chat session spawned a worker session.
func SaveParentSession(id, parentSessionID string) error {
	parentSessionID = strings.TrimSpace(parentSessionID)
	if parentSessionID == "" {
		return nil
	}
	return saveMeta(id, func(m *Meta) { m.ParentSessionID = parentSessionID })
}

// TouchMeta refreshes UpdatedAt in the session's metadata sidecar while
// preserving existing Title and ParentSessionID fields.
func TouchMeta(id string) error {
	return saveMeta(id, func(*Meta) {})
}

// Delete removes a saved session snapshot, its JSONL event archive, metadata
// sidecar, and ecosystem identity sidecar from the current workspace namespace.
func Delete(id string) error {
	base, err := path(id)
	if err != nil {
		return err
	}
	candidates := []string{
		base,
		base + "l", // .jsonl archive
		strings.TrimSuffix(base, ".json") + ".meta.json",
		filepath.Join(Folder(), "ecosystems", id+".json"),
		filepath.Join(legacyDir(), id+".json"),
	}
	removed := false
	for _, file := range candidates {
		if err := os.Remove(file); err == nil {
			removed = true
		} else if !os.IsNotExist(err) {
			return err
		}
	}
	if !removed {
		return os.ErrNotExist
	}
	return nil
}
