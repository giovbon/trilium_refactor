package store

import (
	"context"
	"database/sql"
	"fmt"

	"trilium-go/internal/model"
)

const attachmentColumns = `a.attachmentId, a.ownerId, a.role, a.mime, a.title, a.isProtected,
	a.position, a.blobId, a.dateModified, a.utcDateModified, a.isDeleted, a.deleteId,
	a.utcDateScheduledForErasureSince, COALESCE(LENGTH(b.content), 0)`

func scanAttachment(scanner interface{ Scan(...any) error }) (*model.Attachment, error) {
	var (
		att            model.Attachment
		isProtected    int
		isDeleted      int
		blobID         sql.NullString
		deleteID       sql.NullString
		scheduledSince sql.NullString
	)
	err := scanner.Scan(
		&att.AttachmentID, &att.OwnerID, &att.Role, &att.Mime, &att.Title, &isProtected,
		&att.Position, &blobID, &att.DateModified, &att.UTCDateModified, &isDeleted, &deleteID,
		&scheduledSince, &att.ContentLength,
	)
	if err != nil {
		return nil, err
	}
	att.IsProtected = isProtected != 0
	att.BlobID = blobID.String
	att.IsDeleted = isDeleted != 0
	att.DeleteID = deleteID.String
	return &att, nil
}

// GetAttachment returns an attachment row by ID, deleted or not.
func (qs *Queries) GetAttachment(ctx context.Context, attachmentID string) (*model.Attachment, error) {
	row := qs.q.QueryRowContext(ctx, `SELECT `+attachmentColumns+`
		FROM attachments a LEFT JOIN blobs b ON b.blobId = a.blobId WHERE a.attachmentId = ?`, attachmentID)
	att, err := scanAttachment(row)
	if err != nil {
		if isNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("get attachment: %w", err)
	}
	return att, nil
}

// GetActiveAttachment returns a non-deleted attachment or ErrNotFound.
func (qs *Queries) GetActiveAttachment(ctx context.Context, attachmentID string) (*model.Attachment, error) {
	att, err := qs.GetAttachment(ctx, attachmentID)
	if err != nil {
		return nil, err
	}
	if att.IsDeleted {
		return nil, ErrNotFound
	}
	return att, nil
}

// ListActiveAttachmentsByOwner returns the active attachments of a note ordered
// by position.
func (qs *Queries) ListActiveAttachmentsByOwner(ctx context.Context, ownerID string) ([]*model.Attachment, error) {
	rows, err := qs.q.QueryContext(ctx, `SELECT `+attachmentColumns+`
		FROM attachments a LEFT JOIN blobs b ON b.blobId = a.blobId
		WHERE a.ownerId = ? AND a.isDeleted = 0 ORDER BY a.position, a.attachmentId`, ownerID)
	if err != nil {
		return nil, fmt.Errorf("list attachments: %w", err)
	}
	defer rows.Close()
	return collectAttachments(rows)
}

func collectAttachments(rows *sql.Rows) ([]*model.Attachment, error) {
	var result []*model.Attachment
	for rows.Next() {
		att, err := scanAttachment(rows)
		if err != nil {
			return nil, fmt.Errorf("scan attachment: %w", err)
		}
		result = append(result, att)
	}
	return result, rows.Err()
}

// FindActiveAttachmentByTitle finds an active attachment of a note by title.
func (qs *Queries) FindActiveAttachmentByTitle(ctx context.Context, ownerID, title string) (*model.Attachment, error) {
	row := qs.q.QueryRowContext(ctx, `SELECT `+attachmentColumns+`
		FROM attachments a LEFT JOIN blobs b ON b.blobId = a.blobId
		WHERE a.ownerId = ? AND a.title = ? AND a.isDeleted = 0 LIMIT 1`, ownerID, title)
	att, err := scanAttachment(row)
	if err != nil {
		if isNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("find attachment by title: %w", err)
	}
	return att, nil
}

// GetAttachmentsByDeleteID returns deleted attachments sharing a delete ID.
func (qs *Queries) GetAttachmentsByDeleteID(ctx context.Context, deleteID string) ([]*model.Attachment, error) {
	rows, err := qs.q.QueryContext(ctx, `SELECT `+attachmentColumns+`
		FROM attachments a LEFT JOIN blobs b ON b.blobId = a.blobId
		WHERE a.isDeleted = 1 AND a.deleteId = ?`, deleteID)
	if err != nil {
		return nil, fmt.Errorf("attachments by delete id: %w", err)
	}
	defer rows.Close()
	return collectAttachments(rows)
}

// GetAttachmentsByBlob returns attachments pointing at a blob (all states).
func (qs *Queries) GetAttachmentsByBlob(ctx context.Context, blobID string) ([]*model.Attachment, error) {
	rows, err := qs.q.QueryContext(ctx, `SELECT `+attachmentColumns+`
		FROM attachments a LEFT JOIN blobs b ON b.blobId = a.blobId WHERE a.blobId = ?`, blobID)
	if err != nil {
		return nil, fmt.Errorf("attachments by blob: %w", err)
	}
	defer rows.Close()
	return collectAttachments(rows)
}

// InsertAttachment inserts a new attachment row.
func (qs *Queries) InsertAttachment(ctx context.Context, att *model.Attachment) error {
	_, err := qs.q.ExecContext(ctx, `
		INSERT INTO attachments (attachmentId, ownerId, role, mime, title, isProtected, position,
			blobId, dateModified, utcDateModified, isDeleted, deleteId, utcDateScheduledForErasureSince)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULL)`,
		att.AttachmentID, att.OwnerID, att.Role, att.Mime, att.Title, boolInt(att.IsProtected),
		att.Position, nullable(att.BlobID), att.DateModified, att.UTCDateModified,
		boolInt(att.IsDeleted), nullable(att.DeleteID),
	)
	if err != nil {
		return fmt.Errorf("insert attachment: %w", err)
	}
	return nil
}

// UpdateAttachment updates a full attachment row.
func (qs *Queries) UpdateAttachment(ctx context.Context, att *model.Attachment) error {
	result, err := qs.q.ExecContext(ctx, `
		UPDATE attachments SET ownerId = ?, role = ?, mime = ?, title = ?, isProtected = ?,
			position = ?, blobId = ?, dateModified = ?, utcDateModified = ?, isDeleted = ?, deleteId = ?
		WHERE attachmentId = ?`,
		att.OwnerID, att.Role, att.Mime, att.Title, boolInt(att.IsProtected), att.Position,
		nullable(att.BlobID), att.DateModified, att.UTCDateModified, boolInt(att.IsDeleted),
		nullable(att.DeleteID), att.AttachmentID,
	)
	if err != nil {
		return fmt.Errorf("update attachment: %w", err)
	}
	affected, _ := result.RowsAffected()
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

// MarkAttachmentDeleted soft-deletes an attachment.
func (qs *Queries) MarkAttachmentDeleted(ctx context.Context, attachmentID, deleteID, utcNow string) error {
	_, err := qs.q.ExecContext(ctx, `
		UPDATE attachments SET isDeleted = 1, deleteId = ?, utcDateModified = ? WHERE attachmentId = ?`,
		nullable(deleteID), utcNow, attachmentID)
	if err != nil {
		return fmt.Errorf("mark attachment deleted: %w", err)
	}
	return nil
}

// RestoreAttachmentsByDeleteID clears the deleted flag of attachments with a
// delete ID.
func (qs *Queries) RestoreAttachmentsByDeleteID(ctx context.Context, deleteID, utcNow string) error {
	_, err := qs.q.ExecContext(ctx, `
		UPDATE attachments SET isDeleted = 0, deleteId = NULL, utcDateModified = ?
		WHERE isDeleted = 1 AND deleteId = ?`, utcNow, deleteID)
	if err != nil {
		return fmt.Errorf("restore attachments: %w", err)
	}
	return nil
}

// HardDeleteAttachment removes an attachment row permanently.
func (qs *Queries) HardDeleteAttachment(ctx context.Context, attachmentID string) error {
	_, err := qs.q.ExecContext(ctx, `DELETE FROM attachments WHERE attachmentId = ?`, attachmentID)
	if err != nil {
		return fmt.Errorf("hard delete attachment: %w", err)
	}
	return nil
}

// HardDeleteAttachmentsByDeleteID removes attachments sharing a delete ID.
func (qs *Queries) HardDeleteAttachmentsByDeleteID(ctx context.Context, deleteID string) error {
	_, err := qs.q.ExecContext(ctx, `DELETE FROM attachments WHERE deleteId = ?`, deleteID)
	if err != nil {
		return fmt.Errorf("hard delete attachments by deleteId: %w", err)
	}
	return nil
}

// HardDeleteAttachmentsByOwner removes every attachment of a note.
func (qs *Queries) HardDeleteAttachmentsByOwner(ctx context.Context, ownerID string) error {
	_, err := qs.q.ExecContext(ctx, `DELETE FROM attachments WHERE ownerId = ?`, ownerID)
	if err != nil {
		return fmt.Errorf("hard delete attachments by owner: %w", err)
	}
	return nil
}

// MaxAttachmentPosition returns the highest position among active attachments
// of a note, or 0 when there are none.
func (qs *Queries) MaxAttachmentPosition(ctx context.Context, ownerID string) (int, error) {
	var max sql.NullInt64
	err := qs.q.QueryRowContext(ctx,
		`SELECT MAX(position) FROM attachments WHERE ownerId = ? AND isDeleted = 0`, ownerID).Scan(&max)
	if err != nil {
		return 0, err
	}
	return int(max.Int64), nil
}

// ListAttachmentsScheduledForErasure returns deleted attachments whose erase
// date is set.
func (qs *Queries) ListAttachmentsScheduledForErasure(ctx context.Context) ([]*model.Attachment, error) {
	rows, err := qs.q.QueryContext(ctx, `SELECT `+attachmentColumns+`
		FROM attachments a LEFT JOIN blobs b ON b.blobId = a.blobId
		WHERE a.isDeleted = 1 AND a.utcDateScheduledForErasureSince IS NOT NULL`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return collectAttachments(rows)
}
