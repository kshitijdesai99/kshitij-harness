// Package memory keeps instructions, gotchas and a summary per repo in one
// append-only SQLite table. A change adds a row; the newest row for a
// repo+key is the current version and older rows are history.
package memory

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	_ "modernc.org/sqlite"
)

const (
	Global     = "global"                         // repo value for rules that apply everywhere
	SummaryKey = "summary"                        // the one summary topic per repo
	MaxText    = 800                              // notes stay short so loading them stays cheap
	timeLayout = "2006-01-02T15:04:05.000000000Z" // fixed width, so text order is time order
)

var (
	Kinds   = []string{"instruction", "gotcha", "summary", "fact", "decision", "reference"}
	Sources = []string{"you", "pre-hook", "post-hook", "summary", "import"}
	// ErrStale means the topic changed after a hook read it, or the incoming
	// statement predates its current version; stale decisions are not saved.
	ErrStale = errors.New("memory: topic changed since it was read")
)

// Any skips the expected-revision check in Add.
const Any int64 = -1

type Note struct {
	ID             int64
	Repo           string // Global, a normalized Git remote, or an absolute path
	Kind           string // instruction, gotcha, summary, fact, decision
	Key            string
	Text           string
	Refs           []string // summary only: keys that are always loaded
	Owner          string
	Source         string
	Forgotten      bool
	CreatedAt      time.Time
	ContextSummary string    // discussion context explaining when and why this was stated
	StatedAt       time.Time // time of the original statement, independent of insertion
	Overridden     int64     // previous version of this topic, or zero
	Importance     string    // empty only for legacy unclassified rows; normal or critical
	ExpiresAt      time.Time // zero means no expiry; expired versions remain in history
	SourceRevision string    // summary only: fingerprint of its canonical source snapshot
}

type Store struct {
	db         *sql.DB
	path       string
	semantic   *semanticState
	semanticMu sync.Mutex
	rerankMu   sync.Mutex
	reranker   *rerankState
}

func Path() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".kh", "memory.db")
}

func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // one writer per process; other kh processes wait on busy_timeout
	for _, stmt := range []string{
		"PRAGMA busy_timeout=5000",
		"PRAGMA journal_mode=WAL", // spawned agents read while another writes
		"PRAGMA secure_delete=ON", // purge overwrites deleted text instead of leaving it in free pages
		`CREATE TABLE IF NOT EXISTS notes (
            id INTEGER PRIMARY KEY,
            repo TEXT NOT NULL, kind TEXT NOT NULL, key TEXT NOT NULL, text TEXT NOT NULL,
            refs TEXT NOT NULL DEFAULT '', owner TEXT NOT NULL DEFAULT '', source TEXT NOT NULL,
            forgotten INTEGER NOT NULL DEFAULT 0, created_at TEXT NOT NULL)`,
		`CREATE INDEX IF NOT EXISTS notes_topic ON notes(repo, key, created_at, id)`,
		`CREATE TABLE IF NOT EXISTS reference_payloads (
            note_id INTEGER PRIMARY KEY, reference_id TEXT NOT NULL, version INTEGER NOT NULL,
            aliases TEXT NOT NULL, procedure TEXT NOT NULL, assets TEXT NOT NULL,
            origin TEXT NOT NULL DEFAULT '')`,
		`CREATE TRIGGER IF NOT EXISTS notes_reference_ad AFTER DELETE ON notes BEGIN
            DELETE FROM reference_payloads WHERE note_id = old.id; END`,
		`CREATE VIRTUAL TABLE IF NOT EXISTS notes_fts USING fts5(key, text, content='notes', content_rowid='id')`,
		// Rows are never updated, so insert and delete (purge) keep the index in step.
		`CREATE TRIGGER IF NOT EXISTS notes_ai AFTER INSERT ON notes BEGIN
            INSERT INTO notes_fts(rowid, key, text) VALUES (new.id, new.key, new.text); END`,
		`CREATE TRIGGER IF NOT EXISTS notes_ad AFTER DELETE ON notes BEGIN
            INSERT INTO notes_fts(notes_fts, rowid, key, text) VALUES ('delete', old.id, old.key, old.text); END`,
	} {
		// Changing journal mode can return SQLITE_BUSY immediately despite
		// busy_timeout when another process is starting against the same file.
		// Retry only that startup statement, within the same five-second budget.
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		for {
			_, err = db.ExecContext(ctx, stmt)
			var busy interface{ Code() int }
			if err == nil || stmt != "PRAGMA journal_mode=WAL" || !errors.As(err, &busy) || busy.Code()&0xff != 5 || ctx.Err() != nil {
				break
			}
			select {
			case <-ctx.Done():
			case <-time.After(10 * time.Millisecond):
			}
		}
		cancel()
		if err != nil {
			db.Close()
			return nil, fmt.Errorf("memory: startup %q: %w", stmt, err)
		}
	}
	s := &Store{db: db, path: path}
	if err = s.migrateProvenance(); err != nil {
		db.Close()
		return nil, fmt.Errorf("memory: migrate provenance: %w", err)
	}
	if err = s.migrateHierarchy(); err != nil {
		db.Close()
		return nil, fmt.Errorf("memory: migrate hierarchy: %w", err)
	}
	if err = s.migrateReferenceOrigin(); err != nil {
		db.Close()
		return nil, fmt.Errorf("memory: migrate reference origin: %w", err)
	}
	if err = s.migrate(); err != nil {
		db.Close()
		return nil, fmt.Errorf("memory: migrate: %w", err)
	}
	if err = os.Chmod(path, 0600); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

// latest selects the newest row per topic for one repo plus global.
const latest = `WITH latest AS (
    SELECT n.* FROM notes n WHERE n.repo IN (?, 'global') AND n.id = (
        SELECT m.id FROM notes m WHERE m.repo = n.repo AND m.key = n.key
        ORDER BY m.created_at DESC, m.id DESC LIMIT 1))`

const columns = `id, repo, kind, key, text, refs, owner, source, forgotten, created_at, context_summary, stated_at, overridden, importance, expires_at, source_revision`

func scan(rows *sql.Rows) ([]Note, error) {
	defer rows.Close()
	var out []Note
	for rows.Next() {
		var n Note
		var refs, at, stated, expiry string
		if err := rows.Scan(&n.ID, &n.Repo, &n.Kind, &n.Key, &n.Text, &refs, &n.Owner, &n.Source, &n.Forgotten, &at, &n.ContextSummary, &stated, &n.Overridden, &n.Importance, &expiry, &n.SourceRevision); err != nil {
			return nil, err
		}
		if refs != "" {
			n.Refs = strings.Split(refs, "\n")
		}
		n.CreatedAt, _ = time.Parse(timeLayout, at)
		n.StatedAt, _ = time.Parse(timeLayout, stated)
		if expiry != "" {
			var err error
			n.ExpiresAt, err = time.Parse(timeLayout, expiry)
			if err != nil {
				return nil, fmt.Errorf("memory: invalid stored expiry: %w", err)
			}
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

func valid(n Note) error {
	if n.Importance != "" && n.Importance != ImportanceNormal && n.Importance != ImportanceCritical {
		return fmt.Errorf("memory: importance must be normal or critical")
	}
	if !n.ExpiresAt.IsZero() && (n.ExpiresAt.UTC().Year() < 1 || n.ExpiresAt.UTC().Year() > 9999) {
		return fmt.Errorf("memory: expiry must be a valid RFC3339 timestamp")
	}
	if n.SourceRevision != "" && n.Kind != "summary" {
		return fmt.Errorf("memory: source revision is only valid on summaries")
	}
	if n.Repo == "" || !one(n.Kind, Kinds) || !one(n.Source, Sources) {
		return fmt.Errorf("memory: repo, kind (instruction|gotcha|summary|fact|decision|reference) and source are required")
	}
	if strings.TrimSpace(n.Key) == "" || len(n.Key) > 100 || strings.ContainsAny(n.Key, "\n\r") {
		return fmt.Errorf("memory: key must be one short line")
	}
	if (n.Kind == "summary") != (n.Key == SummaryKey) {
		return fmt.Errorf("memory: only the summary uses the %q key", SummaryKey)
	}
	if !n.Forgotten && strings.TrimSpace(n.Text) == "" {
		return fmt.Errorf("memory: text is required")
	}
	if n.Kind != "summary" && utf8.RuneCountInString(n.Text) > MaxText {
		return fmt.Errorf("memory: keep notes under %d characters", MaxText)
	}
	if utf8.RuneCountInString(n.ContextSummary) > MaxText {
		return fmt.Errorf("memory: keep context summaries under %d characters", MaxText)
	}
	if Secret(n.Text) || Secret(n.Key) || Secret(n.ContextSummary) {
		return fmt.Errorf("memory: refusing to store what looks like a secret")
	}
	return nil
}

func one(v string, set []string) bool {
	for _, s := range set {
		if v == s {
			return true
		}
	}
	return false
}

// Add appends a new version of a topic and returns the version it replaced,
// if any. expect is the current row id the caller decided against (0 = the
// topic did not exist); a mismatch returns ErrStale. Only the user may move
// a topic to a different kind, so a gotcha can never overwrite an instruction.
// A zero StatedAt defaults to insertion time; explicit older statements return
// ErrStale. Overridden is always assigned from the current topic revision.
// Empty Importance preserves an existing classified tier or defaults to normal.
// ExpiresAt is a full-version field: callers clone it to preserve omitted expiry;
// zero explicitly clears expiry.
func (s *Store) Add(ctx context.Context, n Note, expect int64) (prev *Note, saved Note, err error) {
	if n.Kind == "reference" {
		return nil, n, fmt.Errorf("memory: references require PutReference or Forget")
	}
	return s.add(ctx, n, expect)
}

func (s *Store) add(ctx context.Context, n Note, expect int64) (prev *Note, saved Note, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, n, err
	}
	defer tx.Rollback()
	prev, saved, err = s.addTx(ctx, tx, n, expect)
	if err != nil {
		return nil, n, err
	}
	return prev, saved, tx.Commit()
}

// addTx is the single validation, CAS and provenance path for note writes.
func (s *Store) addTx(ctx context.Context, tx *sql.Tx, n Note, expect int64) (prev *Note, saved Note, err error) {
	if err = valid(n); err != nil {
		return nil, n, err
	}
	n.ID, err = allocateNoteID(ctx, tx)
	if err != nil {
		return nil, n, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT `+columns+` FROM notes WHERE repo = ? AND key = ?
        ORDER BY created_at DESC, id DESC LIMIT 1`, n.Repo, n.Key)
	if err != nil {
		return nil, n, err
	}
	cur, err := scan(rows)
	if err != nil {
		return nil, n, err
	}
	var curID int64
	if len(cur) == 1 {
		curID = cur[0].ID
		if !cur[0].Forgotten {
			prev = &cur[0]
		}
	}
	if expect != Any && expect != curID {
		return nil, n, ErrStale
	}
	if prev != nil && prev.Kind != n.Kind && n.Source != "you" {
		return nil, n, fmt.Errorf("memory: %s %q cannot be replaced by a %s", prev.Kind, n.Key, n.Kind)
	}
	now := time.Now().UTC()
	if n.StatedAt.IsZero() {
		n.StatedAt = now
		// Unspecified statement times must not regress if the clock steps back.
		if len(cur) == 1 && n.StatedAt.Before(cur[0].StatedAt) {
			n.StatedAt = cur[0].StatedAt
		}
	} else {
		n.StatedAt = n.StatedAt.UTC()
		if len(cur) == 1 && n.StatedAt.Before(cur[0].StatedAt) {
			return nil, n, ErrStale
		}
	}
	if n.Importance == "" {
		if prev != nil && prev.Importance != "" {
			n.Importance = prev.Importance
		} else {
			n.Importance = ImportanceNormal
		}
	}
	n.ExpiresAt = n.ExpiresAt.UTC()
	n.Overridden = curID
	// Clocks can tie or step back; never order a new version before the old one.
	if len(cur) == 1 && !now.After(cur[0].CreatedAt) {
		now = cur[0].CreatedAt.Add(time.Nanosecond)
	}
	n.CreatedAt = now
	err = tx.QueryRowContext(ctx, `INSERT INTO notes(id, repo, kind, key, text, refs, owner, source, forgotten, created_at, context_summary, stated_at, overridden, importance, expires_at, source_revision)
        VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?) RETURNING id`, n.ID, n.Repo, n.Kind, n.Key, n.Text, strings.Join(n.Refs, "\n"),
		n.Owner, n.Source, n.Forgotten, now.Format(timeLayout), n.ContextSummary, n.StatedAt.Format(timeLayout), n.Overridden, n.Importance, expiryText(n.ExpiresAt), n.SourceRevision).Scan(&n.ID)
	if err != nil {
		return nil, n, err
	}
	return prev, n, nil
}

// Forget appends a row that removes the topic; history stays until Purge.
func (s *Store) Forget(ctx context.Context, repo, key, owner, source string) (bool, error) {
	cur, ok, err := s.Latest(ctx, repo, key)
	if err != nil || !ok || cur.Forgotten {
		return false, err
	}
	_, _, err = s.add(ctx, Note{Repo: repo, Kind: cur.Kind, Key: key, Owner: owner, Source: source, Forgotten: true}, cur.ID)
	return err == nil, err
}

// Purge deletes every version of a topic, for things that must not be kept.
func (s *Store) Purge(ctx context.Context, repo, key string) (int64, error) {
	r, err := s.db.ExecContext(ctx, `DELETE FROM notes WHERE repo = ? AND key = ?`, repo, key)
	if err != nil {
		return 0, err
	}
	return r.RowsAffected()
}

// Latest is the newest row of one topic, forgotten or not.
func (s *Store) Latest(ctx context.Context, repo, key string) (Note, bool, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+columns+` FROM notes WHERE repo = ? AND key = ?
        ORDER BY created_at DESC, id DESC LIMIT 1`, repo, key)
	if err != nil {
		return Note{}, false, err
	}
	ns, err := scan(rows)
	if err != nil || len(ns) == 0 {
		return Note{}, false, err
	}
	return ns[0], true, nil
}

// Get fetches a version by ID, including superseded and forgotten notes.
func (s *Store) Get(ctx context.Context, id int64) (Note, bool, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+columns+` FROM notes WHERE id = ?`, id)
	if err != nil {
		return Note{}, false, err
	}
	ns, err := scan(rows)
	if err != nil || len(ns) == 0 {
		return Note{}, false, err
	}
	return ns[0], true, nil
}

// Current lists active newest notes of one kind ("" = all non-summary kinds)
// for a repo and global, oldest first. Expiry never resurrects an older version.
func (s *Store) Current(ctx context.Context, repo, kind string) ([]Note, error) {
	if kind == "summary" {
		return s.currentSummaries(ctx, repo)
	}
	rows, err := s.db.QueryContext(ctx, latest+` SELECT `+columns+` FROM latest
        WHERE forgotten = 0 AND (expires_at = '' OR expires_at > ?) AND (kind = ? OR (? = '' AND kind != 'summary')) ORDER BY id`, repo, expiryText(time.Now()), kind, kind)
	if err != nil {
		return nil, err
	}
	return scan(rows)
}

// History lists every version of a topic by statement time, newest first.
func (s *Store) History(ctx context.Context, repo, key string) ([]Note, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+columns+` FROM notes WHERE repo = ? AND key = ?
        ORDER BY stated_at DESC, id DESC`, repo, key)
	if err != nil {
		return nil, err
	}
	return scan(rows)
}

func (s *Store) byIDs(ctx context.Context, ids []int64) ([]Note, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	rows, err := s.db.QueryContext(ctx, `SELECT `+columns+` FROM notes WHERE id IN (?`+strings.Repeat(",?", len(ids)-1)+`)`, args...)
	if err != nil {
		return nil, err
	}
	return scan(rows)
}

// migrateReferenceOrigin upgrades the already-deployed payload table in place.
func (s *Store) migrateReferenceOrigin() error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Reserve the writer before inspecting schema, just like migrateProvenance.
	if _, err = tx.Exec(`UPDATE reference_payloads SET note_id=note_id WHERE 0`); err != nil {
		return err
	}
	rows, err := tx.Query(`PRAGMA table_info(reference_payloads)`)
	if err != nil {
		return err
	}
	present := false
	for rows.Next() {
		var cid, notnull, pk int
		var name, typ string
		var def sql.NullString
		if err = rows.Scan(&cid, &name, &typ, &notnull, &def, &pk); err != nil {
			rows.Close()
			return err
		}
		present = present || name == "origin"
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	if !present {
		if _, err = tx.Exec(`ALTER TABLE reference_payloads ADD COLUMN origin TEXT NOT NULL DEFAULT ''`); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// migrateProvenance adds metadata without rewriting or deleting historical rows.
func (s *Store) migrateProvenance() error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Acquire the write reservation before reading schema state. Concurrent
	// startups must not both read the old schema then race a lock upgrade.
	if _, err := tx.Exec(`UPDATE notes SET id = id WHERE 0`); err != nil {
		return err
	}
	rows, err := tx.Query(`PRAGMA table_info(notes)`)
	if err != nil {
		return err
	}
	present := make(map[string]bool)
	for rows.Next() {
		var cid, notnull, pk int
		var name, typ string
		var def sql.NullString
		if err := rows.Scan(&cid, &name, &typ, &notnull, &def, &pk); err != nil {
			rows.Close()
			return err
		}
		present[name] = true
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, col := range []struct{ name, definition string }{
		{"context_summary", "TEXT DEFAULT ''"},
		{"stated_at", "TEXT DEFAULT ''"},
		{"overridden", "INTEGER DEFAULT 0"},
	} {
		if !present[col.name] {
			if _, err := tx.Exec(`ALTER TABLE notes ADD COLUMN ` + col.name + ` ` + col.definition); err != nil {
				return err
			}
		}
	}
	if _, err := tx.Exec(`UPDATE notes SET stated_at = created_at WHERE stated_at = ''`); err != nil {
		return err
	}
	// Only initialize links when introducing the column. Zero is meaningful for
	// new topics; reopening must not reconstruct links removed by a purge.
	if !present["overridden"] {
		if _, err := tx.Exec(`UPDATE notes SET overridden = coalesce((
            SELECT p.id FROM notes p WHERE p.repo = notes.repo AND p.key = notes.key
            AND (p.created_at < notes.created_at OR (p.created_at = notes.created_at AND p.id < notes.id))
            ORDER BY p.created_at DESC, p.id DESC LIMIT 1), 0)`); err != nil {
			return err
		}
	}
	// Older running kh processes can still insert without the new fields.
	// Fill only that legacy form; explicit event timestamps are never changed.
	if _, err := tx.Exec(`CREATE TRIGGER IF NOT EXISTS notes_provenance_ai AFTER INSERT ON notes
        WHEN new.stated_at = '' BEGIN
        UPDATE notes SET stated_at = new.created_at, overridden = coalesce((
            SELECT p.id FROM notes p WHERE p.repo = new.repo AND p.key = new.key AND p.id != new.id
            ORDER BY p.created_at DESC, p.id DESC LIMIT 1), 0) WHERE id = new.id;
        END`); err != nil {
		return err
	}
	return tx.Commit()
}

// migrate moves records from the earlier discovery/detail tables into notes
// once, then drops the old tables. Preferences and workflows were stated by
// the user, so they become instructions; facts become gotchas.
func (s *Store) migrate() error {
	var n int
	if err := s.db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = 'discovery'`).Scan(&n); err != nil || n == 0 {
		return err
	}
	rows, err := s.db.Query(`SELECT d.scope, d.kind, d.key, d.title, coalesce(t.body, d.summary), d.updated_at
        FROM discovery d LEFT JOIN detail t ON t.discovery_id = d.id ORDER BY d.id`)
	if err != nil {
		return err
	}
	type old struct{ scope, kind, key, title, body, at string }
	var olds []old
	for rows.Next() {
		var o old
		if err := rows.Scan(&o.scope, &o.kind, &o.key, &o.title, &o.body, &o.at); err != nil {
			rows.Close()
			return err
		}
		olds = append(olds, o)
	}
	rows.Close()
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, o := range olds {
		repo := Global
		if path, ok := strings.CutPrefix(o.scope, "repo:"); ok {
			repo = path
			if _, err := os.Stat(path); err == nil {
				repo = RepoScope(path)
			}
		}
		kind := "instruction"
		if o.kind == "fact" {
			kind = "gotcha"
		}
		text := truncate(o.title+": "+o.body, MaxText)
		if Secret(text) {
			continue
		}
		at, err := time.Parse("2006-01-02 15:04:05", o.at)
		if err != nil {
			at = time.Now().UTC()
		}
		var previous int64
		var created string
		err = tx.QueryRow(`SELECT id, created_at FROM notes WHERE repo = ? AND key = ?
            ORDER BY created_at DESC, id DESC LIMIT 1`, repo, o.key).Scan(&previous, &created)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		now := time.Now().UTC()
		if last, err := time.Parse(timeLayout, created); err == nil && !now.After(last) {
			now = last.Add(time.Nanosecond)
		}
		id, err := allocateNoteID(context.Background(), tx)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO notes(id, repo, kind, key, text, source, created_at, stated_at, overridden) VALUES (?,?,?,?,?,?,?,?,?)`,
			id, repo, kind, o.key, text, "you", now.Format(timeLayout), at.UTC().Format(timeLayout), previous); err != nil {
			return err
		}
	}
	for _, stmt := range []string{`DROP TABLE detail`, `DROP TABLE discovery`} {
		if _, err := tx.Exec(stmt); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func truncate(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n-1]) + "…"
}
