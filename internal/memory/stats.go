package memory

import (
	"context"
	"database/sql"
	"os"
	"time"
)

// StoreStats summarizes durable memory database size, note lifecycle counts,
// procedure payload usage, and vector index coverage.
type StoreStats struct {
	DBBytes              int64          `json:"db_bytes"`
	TotalNotes           int            `json:"total_notes"`
	ActiveNotes          int            `json:"active_notes"`
	SupersededNotes      int            `json:"superseded_notes"`
	ForgottenNotes       int            `json:"forgotten_notes"`
	ExpiredNotes         int            `json:"expired_notes"`
	RepoActiveNotes      int            `json:"repo_active_notes"`
	GlobalActiveNotes    int            `json:"global_active_notes"`
	OtherRepoActiveNotes int            `json:"other_repo_active_notes"`
	CriticalNotes        int            `json:"critical_notes"`
	ByKind               map[string]int `json:"by_kind"`
	BySource             map[string]int `json:"by_source"`
	ProceduresCount      int            `json:"procedures_count"`
	ProcedureBytes       int64          `json:"procedure_bytes"`
	VectorModel          string         `json:"vector_model,omitempty"`
	VectorsCurrentModel  int            `json:"vectors_current_model"`
	VectorsStaleRows     int            `json:"vectors_stale_rows"`
	VectorEligibleNotes  int            `json:"vector_eligible_notes"`
}

// Stats returns a read-only diagnostic snapshot of the memory database.
func (s *Store) Stats(ctx context.Context, currentRepo string) (StoreStats, error) {
	stats := StoreStats{
		ByKind:   map[string]int{},
		BySource: map[string]int{},
	}
	if s.path != "" {
		if info, err := os.Stat(s.path); err == nil {
			stats.DBBytes = info.Size()
		}
	}
	if state := s.semanticConfig(); state != nil {
		stats.VectorModel = state.model
	}

	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return stats, err
	}
	defer tx.Rollback()

	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM notes`).Scan(&stats.TotalNotes); err != nil {
		return stats, err
	}

	nowText := expiryText(time.Now())
	rows, err := tx.QueryContext(ctx, `
		WITH all_latest AS (
			SELECT n.id, n.repo, n.kind, n.source, n.forgotten, n.importance, n.expires_at
			FROM notes n
			WHERE n.id = (
				SELECT m.id FROM notes m
				WHERE m.repo = n.repo AND m.key = n.key
				ORDER BY m.created_at DESC, m.id DESC LIMIT 1
			)
		)
		SELECT repo, kind, source, forgotten, importance, expires_at FROM all_latest`)
	if err != nil {
		return stats, err
	}
	latestTotal := 0
	for rows.Next() {
		var repo, kind, source, importance, expiresAt string
		var forgotten bool
		if err := rows.Scan(&repo, &kind, &source, &forgotten, &importance, &expiresAt); err != nil {
			rows.Close()
			return stats, err
		}
		latestTotal++
		if forgotten {
			stats.ForgottenNotes++
			continue
		}
		if expiresAt != "" && expiresAt <= nowText {
			stats.ExpiredNotes++
			continue
		}
		stats.ActiveNotes++
		switch {
		case currentRepo != "" && repo == currentRepo:
			stats.RepoActiveNotes++
		case repo == Global:
			stats.GlobalActiveNotes++
		default:
			stats.OtherRepoActiveNotes++
		}
		if importance == ImportanceCritical {
			stats.CriticalNotes++
		}
		stats.ByKind[kind]++
		stats.BySource[source]++
		if (repo == currentRepo || repo == Global) && kind != "summary" {
			stats.VectorEligibleNotes++
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return stats, err
	}
	rows.Close()
	stats.SupersededNotes = max(0, stats.TotalNotes-latestTotal)

	err = tx.QueryRowContext(ctx, `
		WITH all_latest AS (
			SELECT n.id, n.forgotten, n.expires_at
			FROM notes n
			WHERE n.id = (
				SELECT m.id FROM notes m
				WHERE m.repo = n.repo AND m.key = n.key
				ORDER BY m.created_at DESC, m.id DESC LIMIT 1
			)
		)
		SELECT count(*), coalesce(sum(length(CAST(rp.procedure AS BLOB))), 0)
		FROM reference_payloads rp
		JOIN all_latest l ON l.id = rp.note_id
		WHERE l.forgotten = 0 AND (l.expires_at = '' OR l.expires_at > ?)`, nowText).
		Scan(&stats.ProceduresCount, &stats.ProcedureBytes)
	if err != nil {
		return stats, err
	}

	var hasVectors int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = 'notes_vectors'`).Scan(&hasVectors); err != nil {
		return stats, err
	}
	if hasVectors > 0 {
		if stats.VectorModel != "" {
			err = tx.QueryRowContext(ctx, `
				WITH all_latest AS (
					SELECT n.id, n.repo, n.kind, n.forgotten, n.expires_at
					FROM notes n
					WHERE n.id = (
						SELECT m.id FROM notes m
						WHERE m.repo = n.repo AND m.key = n.key
						ORDER BY m.created_at DESC, m.id DESC LIMIT 1
					)
				)
				SELECT count(*)
				FROM notes_vectors v
				JOIN all_latest l ON l.id = v.note_id
				WHERE v.model = ?
					AND l.repo IN (?, 'global')
					AND l.forgotten = 0
					AND (l.expires_at = '' OR l.expires_at > ?)
					AND l.kind != 'summary'`, stats.VectorModel, currentRepo, nowText).
				Scan(&stats.VectorsCurrentModel)
			if err != nil {
				return stats, err
			}
			if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM notes_vectors WHERE model != ?`, stats.VectorModel).Scan(&stats.VectorsStaleRows); err != nil {
				return stats, err
			}
		} else {
			if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM notes_vectors`).Scan(&stats.VectorsStaleRows); err != nil {
				return stats, err
			}
		}
	}

	return stats, tx.Commit()
}
