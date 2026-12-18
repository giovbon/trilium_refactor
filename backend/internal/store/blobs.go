package store

import (
	"context"
	"database/sql"
	"fmt"

	"trilium-go/internal/model"
)

// GetBlob returns a blob row with its content length.
func (qs *Queries) GetBlob(ctx context.Context, blobID string) (*model.Blob, error) {
	row := qs.q.QueryRowContext(ctx, `
		SELECT blobId, content, textRepresentation, dateModified, utcDateModified,
			COALESCE(LENGTH(content), 0)
		FROM blobs WHERE blobId = ?`, blobID)
	var (
		blob        model.Blob
		content     []byte
		textRepr    sql.NullString
		contentLen  int64
	)
	err := row.Scan(&blob.BlobID, &content, &textRepr, &blob.DateModified, &blob.UTCDateModified, &contentLen)
	if err != nil {
		if isNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("get blob: %w", err)
	}
	blob.Content = content
	if textRepr.Valid {
		value := textRepr.String
		blob.TextRepresentation = &value
	}
	blob.ContentLength = contentLen
	return &blob, nil
}

// PutBlob inserts a blob if its content address is not stored yet. Blobs are
// content-addressed and immutable, so an existing row is left untouched.
func (qs *Queries) PutBlob(ctx context.Context, blob *model.Blob) error {
	var textRepr any
	if blob.TextRepresentation != nil {
		textRepr = *blob.TextRepresentation
	}
	_, err := qs.q.ExecContext(ctx, `
		INSERT OR IGNORE INTO blobs (blobId, content, textRepresentation, dateModified, utcDateModified)
		VALUES (?, ?, ?, ?, ?)`,
		blob.BlobID, blob.Content, textRepr, blob.DateModified, blob.UTCDateModified,
	)
	if err != nil {
		return fmt.Errorf("put blob: %w", err)
	}
	return nil
}

// BlobExists reports whether a blob row exists.
func (qs *Queries) BlobExists(ctx context.Context, blobID string) (bool, error) {
	var count int
	err := qs.q.QueryRowContext(ctx, `SELECT COUNT(*) FROM blobs WHERE blobId = ?`, blobID).Scan(&count)
	return count > 0, err
}

// DeleteUnusedBlob removes a blob row when no note, revision or attachment
// points at it any more.
func (qs *Queries) DeleteUnusedBlob(ctx context.Context, blobID string) error {
	_, err := qs.q.ExecContext(ctx, `
		DELETE FROM blobs WHERE blobId = ? AND NOT EXISTS (SELECT 1 FROM notes WHERE blobId = ?)
			AND NOT EXISTS (SELECT 1 FROM revisions WHERE blobId = ?)
			AND NOT EXISTS (SELECT 1 FROM attachments WHERE blobId = ?)`,
		blobID, blobID, blobID, blobID)
	if err != nil {
		return fmt.Errorf("delete unused blob: %w", err)
	}
	return nil
}

// DeleteUnusedBlobs removes every blob not referenced by any note, revision or
// attachment.
func (qs *Queries) DeleteUnusedBlobs(ctx context.Context) (int64, error) {
	result, err := qs.q.ExecContext(ctx, `
		DELETE FROM blobs WHERE blobId NOT IN (
			SELECT blobId FROM notes WHERE blobId IS NOT NULL
			UNION SELECT blobId FROM revisions WHERE blobId IS NOT NULL
			UNION SELECT blobId FROM attachments WHERE blobId IS NOT NULL
		)`)
	if err != nil {
		return 0, fmt.Errorf("delete unused blobs: %w", err)
	}
	affected, _ := result.RowsAffected()
	return affected, nil
}

// CountUnusedBlobs counts blobs not referenced by any note, revision or
// attachment.
func (qs *Queries) CountUnusedBlobs(ctx context.Context) (int, error) {
	var count int
	err := qs.q.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM blobs WHERE blobId NOT IN (
			SELECT blobId FROM notes WHERE blobId IS NOT NULL
			UNION SELECT blobId FROM revisions WHERE blobId IS NOT NULL
			UNION SELECT blobId FROM attachments WHERE blobId IS NOT NULL
		)`).Scan(&count)
	return count, err
}
