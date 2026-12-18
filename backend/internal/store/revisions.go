package store

import (
	"context"
	"database/sql"
	"fmt"

	"trilium-go/internal/model"
)

const revisionColumns = `r.revisionId, r.noteId, r.type, r.mime, r.title, r.description, r.source,
	r.isProtected, r.blobId, r.utcDateLastEdited, r.utcDateCreated, r.utcDateModified,
	r.dateLastEdited, r.dateCreated, COALESCE(LENGTH(b.content), 0)`

func scanRevision(scanner interface{ Scan(...any) error }) (*model.Revision, error) {
	var (
		rev         model.Revision
		isProtected int
		blobID      sql.NullString
	)
	err := scanner.Scan(
		&rev.RevisionID, &rev.NoteID, &rev.Type, &rev.Mime, &rev.Title, &rev.Description,
		&rev.Source, &isProtected, &blobID, &rev.UTCDateLastEdited, &rev.UTCDateCreated,
		&rev.UTCDateModified, &rev.DateLastEdited, &rev.DateCreated, &rev.ContentLength,
	)
	if err != nil {
		return nil, err
	}
	rev.IsProtected = isProtected != 0
	rev.BlobID = blobID.String
	return &rev, nil
}

// GetRevision returns a revision row with its content length.
func (qs *Queries) GetRevision(ctx context.Context, revisionID string) (*model.Revision, error) {
	row := qs.q.QueryRowContext(ctx, `SELECT `+revisionColumns+`
		FROM revisions r LEFT JOIN blobs b ON b.blobId = r.blobId WHERE r.revisionId = ?`, revisionID)
	rev, err := scanRevision(row)
	if err != nil {
		if isNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("get revision: %w", err)
	}
	return rev, nil
}

// ListRevisionsByNote returns the revisions of a note, newest first.
func (qs *Queries) ListRevisionsByNote(ctx context.Context, noteID string) ([]*model.Revision, error) {
	rows, err := qs.q.QueryContext(ctx, `SELECT `+revisionColumns+`
		FROM revisions r LEFT JOIN blobs b ON b.blobId = r.blobId
		WHERE r.noteId = ? ORDER BY r.utcDateCreated DESC`, noteID)
	if err != nil {
		return nil, fmt.Errorf("list revisions: %w", err)
	}
	defer rows.Close()

	var revisions []*model.Revision
	for rows.Next() {
		rev, err := scanRevision(rows)
		if err != nil {
			return nil, fmt.Errorf("scan revision: %w", err)
		}
		revisions = append(revisions, rev)
	}
	return revisions, rows.Err()
}

// ListRevisionsByNoteAsc returns the revisions of a note, oldest first.
func (qs *Queries) ListRevisionsByNoteAsc(ctx context.Context, noteID string) ([]*model.Revision, error) {
	rows, err := qs.q.QueryContext(ctx, `SELECT `+revisionColumns+`
		FROM revisions r LEFT JOIN blobs b ON b.blobId = r.blobId
		WHERE r.noteId = ? ORDER BY r.utcDateCreated ASC`, noteID)
	if err != nil {
		return nil, fmt.Errorf("list revisions: %w", err)
	}
	defer rows.Close()

	var revisions []*model.Revision
	for rows.Next() {
		rev, err := scanRevision(rows)
		if err != nil {
			return nil, fmt.Errorf("scan revision: %w", err)
		}
		revisions = append(revisions, rev)
	}
	return revisions, rows.Err()
}

// InsertRevision inserts a new revision row.
func (qs *Queries) InsertRevision(ctx context.Context, rev *model.Revision) error {
	_, err := qs.q.ExecContext(ctx, `
		INSERT INTO revisions (revisionId, noteId, type, mime, title, description, source,
			isProtected, blobId, utcDateLastEdited, utcDateCreated, utcDateModified,
			dateLastEdited, dateCreated)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		rev.RevisionID, rev.NoteID, rev.Type, rev.Mime, rev.Title, rev.Description, rev.Source,
		boolInt(rev.IsProtected), nullable(rev.BlobID), rev.UTCDateLastEdited, rev.UTCDateCreated,
		rev.UTCDateModified, rev.DateLastEdited, rev.DateCreated,
	)
	if err != nil {
		return fmt.Errorf("insert revision: %w", err)
	}
	return nil
}

// UpdateRevision updates the mutable revision columns.
func (qs *Queries) UpdateRevision(ctx context.Context, rev *model.Revision) error {
	result, err := qs.q.ExecContext(ctx, `
		UPDATE revisions SET type = ?, mime = ?, title = ?, description = ?, source = ?,
			isProtected = ?, blobId = ?, utcDateLastEdited = ?, utcDateCreated = ?, utcDateModified = ?,
			dateLastEdited = ?, dateCreated = ?
		WHERE revisionId = ?`,
		rev.Type, rev.Mime, rev.Title, rev.Description, rev.Source, boolInt(rev.IsProtected),
		nullable(rev.BlobID), rev.UTCDateLastEdited, rev.UTCDateCreated, rev.UTCDateModified,
		rev.DateLastEdited, rev.DateCreated, rev.RevisionID,
	)
	if err != nil {
		return fmt.Errorf("update revision: %w", err)
	}
	affected, _ := result.RowsAffected()
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteRevision removes a revision row permanently.
func (qs *Queries) DeleteRevision(ctx context.Context, revisionID string) error {
	_, err := qs.q.ExecContext(ctx, `DELETE FROM revisions WHERE revisionId = ?`, revisionID)
	if err != nil {
		return fmt.Errorf("delete revision: %w", err)
	}
	return nil
}

// DeleteRevisionsByNote removes every revision of a note.
func (qs *Queries) DeleteRevisionsByNote(ctx context.Context, noteID string) error {
	_, err := qs.q.ExecContext(ctx, `DELETE FROM revisions WHERE noteId = ?`, noteID)
	if err != nil {
		return fmt.Errorf("delete revisions by note: %w", err)
	}
	return nil
}

// CountRevisionsByNoteSince counts revisions of a note created at or after the
// given UTC datetime.
func (qs *Queries) CountRevisionsByNoteSince(ctx context.Context, noteID, sinceUTC string) (int, error) {
	var count int
	err := qs.q.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM revisions WHERE noteId = ? AND utcDateCreated >= ?`,
		noteID, sinceUTC).Scan(&count)
	return count, err
}

// GetRevisionByCreated returns the first revision created at or after sinceUTC.
func (qs *Queries) GetRevisionByCreated(ctx context.Context, noteID, sinceUTC string) (*model.Revision, error) {
	row := qs.q.QueryRowContext(ctx, `SELECT `+revisionColumns+`
		FROM revisions r LEFT JOIN blobs b ON b.blobId = r.blobId
		WHERE r.noteId = ? AND r.utcDateCreated >= ? ORDER BY r.utcDateCreated ASC LIMIT 1`, noteID, sinceUTC)
	rev, err := scanRevision(row)
	if err != nil {
		if isNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("get revision by created: %w", err)
	}
	return rev, nil
}

// CountRevisions reports how many revisions exist (optionally for a note when
// noteID is non-empty).
func (qs *Queries) CountRevisions(ctx context.Context, noteID string) (int, error) {
	var count int
	var err error
	if noteID == "" {
		err = qs.q.QueryRowContext(ctx, `SELECT COUNT(*) FROM revisions`).Scan(&count)
	} else {
		err = qs.q.QueryRowContext(ctx, `SELECT COUNT(*) FROM revisions WHERE noteId = ?`, noteID).Scan(&count)
	}
	return count, err
}

// ListEditedNoteIDs returns up to 50 note IDs created, modified or having a
// revision on date (YYYY-MM-DD), ordered by isDeleted.
func (qs *Queries) ListEditedNoteIDs(ctx context.Context, date string) ([]string, error) {
	rows, err := qs.q.QueryContext(ctx, `
		SELECT notes.noteId
		FROM notes
		WHERE notes.noteId IN (
			SELECT noteId FROM notes
			WHERE (notes.dateCreated LIKE ? OR notes.dateModified LIKE ?)
				AND notes.noteId NOT LIKE '\_%' ESCAPE '\'
			UNION ALL
			SELECT noteId FROM revisions WHERE revisions.dateCreated LIKE ?
		)
		ORDER BY notes.isDeleted
		LIMIT 50`, date+"%", date+"%", date+"%")
	if err != nil {
		return nil, fmt.Errorf("list edited notes: %w", err)
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
