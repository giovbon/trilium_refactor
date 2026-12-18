package store

import (
	"context"
	"fmt"

	"trilium-go/internal/model"
)

// UpsertRecentNote records the latest path a note was visited at.
func (qs *Queries) UpsertRecentNote(ctx context.Context, noteID, notePath, utcNow string) error {
	_, err := qs.q.ExecContext(ctx, `
		INSERT INTO recent_notes (noteId, notePath, utcDateCreated) VALUES (?, ?, ?)
		ON CONFLICT(noteId) DO UPDATE SET notePath = excluded.notePath, utcDateCreated = excluded.utcDateCreated`,
		noteID, notePath, utcNow)
	if err != nil {
		return fmt.Errorf("upsert recent note: %w", err)
	}
	return nil
}

// DeleteRecentNotesBefore removes recent notes older than the cutoff.
func (qs *Queries) DeleteRecentNotesBefore(ctx context.Context, cutoffUTC string) error {
	_, err := qs.q.ExecContext(ctx, `DELETE FROM recent_notes WHERE utcDateCreated < ?`, cutoffUTC)
	if err != nil {
		return fmt.Errorf("delete old recent notes: %w", err)
	}
	return nil
}

// ListRecentNotes returns recent notes newest first.
func (qs *Queries) ListRecentNotes(ctx context.Context, limit int) ([]*model.RecentNote, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := qs.q.QueryContext(ctx,
		`SELECT noteId, notePath, utcDateCreated FROM recent_notes ORDER BY utcDateCreated DESC LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("list recent notes: %w", err)
	}
	defer rows.Close()
	var result []*model.RecentNote
	for rows.Next() {
		var note model.RecentNote
		if err := rows.Scan(&note.NoteID, &note.NotePath, &note.UTCDateCreated); err != nil {
			return nil, err
		}
		result = append(result, &note)
	}
	return result, rows.Err()
}
