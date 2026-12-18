package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"trilium-go/internal/model"
)

const noteColumns = `noteId, title, isProtected, type, mime, blobId, isDeleted, deleteId, dateCreated, dateModified, utcDateCreated, utcDateModified`

func scanNote(scanner interface{ Scan(...any) error }) (*model.Note, error) {
	var (
		note        model.Note
		isProtected int
		isDeleted   int
		blobID      sql.NullString
		deleteID    sql.NullString
	)
	err := scanner.Scan(
		&note.NoteID, &note.Title, &isProtected, &note.Type, &note.Mime, &blobID,
		&isDeleted, &deleteID, &note.DateCreated, &note.DateModified,
		&note.UTCDateCreated, &note.UTCDateModified,
	)
	if err != nil {
		return nil, err
	}
	note.IsProtected = isProtected != 0
	note.IsDeleted = isDeleted != 0
	note.BlobID = blobID.String
	note.DeleteID = deleteID.String
	return &note, nil
}

// GetNote returns a note by ID, regardless of its deleted state.
func (qs *Queries) GetNote(ctx context.Context, noteID string) (*model.Note, error) {
	row := qs.q.QueryRowContext(ctx, `SELECT `+noteColumns+` FROM notes WHERE noteId = ?`, noteID)
	note, err := scanNote(row)
	if err != nil {
		if isNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("get note: %w", err)
	}
	return note, nil
}

// GetActiveNote returns a non-deleted note or ErrNotFound.
func (qs *Queries) GetActiveNote(ctx context.Context, noteID string) (*model.Note, error) {
	note, err := qs.GetNote(ctx, noteID)
	if err != nil {
		return nil, err
	}
	if note.IsDeleted {
		return nil, ErrNotFound
	}
	return note, nil
}

// InsertNote inserts a new note.
func (qs *Queries) InsertNote(ctx context.Context, note *model.Note) error {
	_, err := qs.q.ExecContext(ctx, `
		INSERT INTO notes (noteId, title, isProtected, type, mime, blobId, isDeleted, deleteId,
			dateCreated, dateModified, utcDateCreated, utcDateModified)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		note.NoteID, note.Title, boolInt(note.IsProtected), note.Type, note.Mime,
		nullable(note.BlobID), boolInt(note.IsDeleted), nullable(note.DeleteID),
		note.DateCreated, note.DateModified, note.UTCDateCreated, note.UTCDateModified,
	)
	if err != nil {
		return fmt.Errorf("insert note: %w", err)
	}
	return nil
}

// UpdateNote updates the mutable columns of a note.
func (qs *Queries) UpdateNote(ctx context.Context, note *model.Note) error {
	result, err := qs.q.ExecContext(ctx, `
		UPDATE notes
		SET title = ?, isProtected = ?, type = ?, mime = ?, blobId = ?, isDeleted = ?, deleteId = ?,
			dateModified = ?, utcDateModified = ?
		WHERE noteId = ?`,
		note.Title, boolInt(note.IsProtected), note.Type, note.Mime, nullable(note.BlobID),
		boolInt(note.IsDeleted), nullable(note.DeleteID), note.DateModified, note.UTCDateModified,
		note.NoteID,
	)
	if err != nil {
		return fmt.Errorf("update note: %w", err)
	}
	affected, _ := result.RowsAffected()
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

// ListActiveNotes returns every non-deleted note. Search and diagnostics use it.
func (qs *Queries) ListActiveNotes(ctx context.Context) ([]*model.Note, error) {
	rows, err := qs.q.QueryContext(ctx, `SELECT `+noteColumns+` FROM notes WHERE isDeleted = 0 ORDER BY noteId`)
	if err != nil {
		return nil, fmt.Errorf("list notes: %w", err)
	}
	defer rows.Close()

	var notes []*model.Note
	for rows.Next() {
		note, err := scanNote(rows)
		if err != nil {
			return nil, fmt.Errorf("scan note: %w", err)
		}
		notes = append(notes, note)
	}
	return notes, rows.Err()
}

// GetDeletedNotesByDeleteID returns soft-deleted notes sharing a delete ID.
func (qs *Queries) GetDeletedNotesByDeleteID(ctx context.Context, deleteID string) ([]*model.Note, error) {
	rows, err := qs.q.QueryContext(ctx, `SELECT `+noteColumns+` FROM notes WHERE isDeleted = 1 AND deleteId = ?`, deleteID)
	if err != nil {
		return nil, fmt.Errorf("get deleted notes: %w", err)
	}
	defer rows.Close()

	var notes []*model.Note
	for rows.Next() {
		note, err := scanNote(rows)
		if err != nil {
			return nil, err
		}
		notes = append(notes, note)
	}
	return notes, rows.Err()
}

// CountDeletedNotes counts soft-deleted notes awaiting erasure.
func (qs *Queries) CountDeletedNotes(ctx context.Context) (int, error) {
	var count int
	err := qs.q.QueryRowContext(ctx, `SELECT COUNT(*) FROM notes WHERE isDeleted = 1`).Scan(&count)
	return count, err
}

// HardDeleteNote removes a note row permanently.
func (qs *Queries) HardDeleteNote(ctx context.Context, noteID string) error {
	_, err := qs.q.ExecContext(ctx, `DELETE FROM notes WHERE noteId = ?`, noteID)
	if err != nil {
		return fmt.Errorf("hard delete note: %w", err)
	}
	return nil
}

// ListAllNotes returns every note row, deleted notes included.
func (qs *Queries) ListAllNotes(ctx context.Context) ([]*model.Note, error) {
	rows, err := qs.q.QueryContext(ctx, `SELECT `+noteColumns+` FROM notes ORDER BY noteId`)
	if err != nil {
		return nil, fmt.Errorf("list all notes: %w", err)
	}
	defer rows.Close()

	var notes []*model.Note
	for rows.Next() {
		note, err := scanNote(rows)
		if err != nil {
			return nil, fmt.Errorf("scan note: %w", err)
		}
		notes = append(notes, note)
	}
	return notes, rows.Err()
}

// HardDeleteNotesByDeleteID removes every deleted note sharing a delete ID and
// returns the removed rows.
func (qs *Queries) HardDeleteNotesByDeleteID(ctx context.Context, deleteID string) ([]*model.Note, error) {
	notes, err := qs.GetDeletedNotesByDeleteID(ctx, deleteID)
	if err != nil {
		return nil, err
	}
	_, err = qs.q.ExecContext(ctx, `DELETE FROM notes WHERE isDeleted = 1 AND deleteId = ?`, deleteID)
	if err != nil {
		return nil, fmt.Errorf("hard delete notes by deleteId: %w", err)
	}
	return notes, nil
}

// FindNotesWhereDeleted returns soft-deleted notes that match a delete ID
// (helper for erasure of a single note tree).
func (qs *Queries) ListDeletedNotes(ctx context.Context) ([]*model.Note, error) {
	rows, err := qs.q.QueryContext(ctx, `SELECT `+noteColumns+` FROM notes WHERE isDeleted = 1 ORDER BY utcDateModified, noteId`)
	if err != nil {
		return nil, fmt.Errorf("list deleted notes: %w", err)
	}
	defer rows.Close()
	var notes []*model.Note
	for rows.Next() {
		note, err := scanNote(rows)
		if err != nil {
			return nil, err
		}
		notes = append(notes, note)
	}
	return notes, rows.Err()
}

// boolInt converts a bool to SQLite's 0/1.
func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

// nullable turns an empty string into SQL NULL.
func nullable(value string) any {
	if value == "" {
		return nil
	}
	return value
}

var errUnused = errors.New("unused")

// CountNotes reports the total number of notes (including deleted). Used by
// initialization to decide whether the database is fresh.
func (qs *Queries) CountNotes(ctx context.Context) (int, error) {
	var count int
	if err := qs.q.QueryRowContext(ctx, `SELECT COUNT(*) FROM notes`).Scan(&count); err != nil {
		return 0, err
	}
	return count, nil
}
