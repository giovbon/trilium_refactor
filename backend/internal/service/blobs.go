package service

import (
	"context"
	"encoding/base64"
	"errors"

	"trilium-go/internal/model"
	"trilium-go/internal/store"
	"trilium-go/internal/util"
)

// MaxBlobContentLength mirrors the original per-blob size limit.
const MaxBlobContentLength = 250 * 1024 * 1024

// saveBlobTx stores content in the content-addressed blobs table and returns
// its blob ID. Identical content is stored only once.
func (s *Service) saveBlobTx(ctx context.Context, q *store.Queries, content []byte, forceSave bool) (string, error) {
	if len(content) > MaxBlobContentLength {
		return "", Validation("Content is too large to store: the maximum is %d bytes", MaxBlobContentLength)
	}
	blobID := util.HashBlobID(content)
	exists, err := q.BlobExists(ctx, blobID)
	if err != nil {
		return "", err
	}
	if exists {
		return blobID, nil
	}
	localNow, utcNow := util.NowPair()
	if err := q.PutBlob(ctx, &model.Blob{
		BlobID:          blobID,
		Content:         content,
		DateModified:    localNow,
		UTCDateModified: utcNow,
		ContentLength:   int64(len(content)),
	}); err != nil {
		return "", err
	}
	return blobID, nil
}

// GetBlobContent returns the raw bytes of a blob.
func (s *Service) GetBlobContent(ctx context.Context, blobID string) ([]byte, error) {
	blob, err := s.Store.Read().GetBlob(ctx, blobID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, NotFound("Blob '%s' was not found.", blobID)
	}
	if err != nil {
		return nil, err
	}
	return blob.Content, nil
}

// getNoteContentBytes returns the raw content of a note.
func (s *Service) getNoteContentBytes(ctx context.Context, q *store.Queries, note *model.Note) ([]byte, error) {
	if note.BlobID == "" {
		return nil, store.ErrNotFound
	}
	blob, err := q.GetBlob(ctx, note.BlobID)
	if err != nil {
		return nil, err
	}
	return blob.Content, nil
}

// getNoteContent returns a note's content as a string. The second return
// value is false when the note or blob has no content.
func (s *Service) getNoteContent(ctx context.Context, q *store.Queries, note *model.Note) (string, bool) {
	content, err := s.getNoteContentBytes(ctx, q, note)
	if err != nil {
		return "", false
	}
	return string(content), true
}

// GetNoteContent returns a note's content as raw bytes.
func (s *Service) GetNoteContent(ctx context.Context, noteID string) ([]byte, *model.Note, error) {
	note, err := s.GetNoteOrThrow(ctx, noteID)
	if err != nil {
		return nil, nil, err
	}
	content, err := s.getNoteContentBytes(ctx, s.Store.Read(), note)
	if errors.Is(err, store.ErrNotFound) {
		return []byte{}, note, nil
	}
	if err != nil {
		return nil, nil, err
	}
	return content, note, nil
}

// GetBlobPojo implements the /blob routes for notes, revisions and
// attachments. Binary entities get a null content field; text ones get their
// UTF-8 content.
func (s *Service) GetBlobPojo(ctx context.Context, entityName, entityID string) (*model.BlobPojo, error) {
	q := s.Store.Read()
	var (
		blobID       string
		stringEntity bool
	)
	switch entityName {
	case "notes":
		note, err := q.GetActiveNote(ctx, entityID)
		if errors.Is(err, store.ErrNotFound) {
			return nil, NotFound("Entity %s '%s' was not found.", entityName, entityID)
		}
		if err != nil {
			return nil, err
		}
		blobID = note.BlobID
		stringEntity = util.IsStringContent(note.Type, note.Mime)
	case "revisions":
		rev, err := q.GetRevision(ctx, entityID)
		if errors.Is(err, store.ErrNotFound) {
			return nil, NotFound("Entity %s '%s' was not found.", entityName, entityID)
		}
		if err != nil {
			return nil, err
		}
		blobID = rev.BlobID
		stringEntity = util.IsStringContent(rev.Type, rev.Mime)
	case "attachments":
		att, err := q.GetActiveAttachment(ctx, entityID)
		if errors.Is(err, store.ErrNotFound) {
			return nil, NotFound("Entity %s '%s' was not found.", entityName, entityID)
		}
		if err != nil {
			return nil, err
		}
		blobID = att.BlobID
		stringEntity = util.IsStringContent("", att.Mime)
	default:
		return nil, Validation("Unsupported entity name '%s'.", entityName)
	}
	if blobID == "" {
		return nil, NotFound("Blob for %s '%s' was not found.", entityName, entityID)
	}
	blob, err := q.GetBlob(ctx, blobID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, NotFound("Blob %s for %s '%s' was not found.", blobID, entityName, entityID)
	}
	if err != nil {
		return nil, err
	}
	pojo := &model.BlobPojo{
		BlobID:             blob.BlobID,
		ContentLength:      blob.ContentLength,
		TextRepresentation: blob.TextRepresentation,
		DateModified:       blob.DateModified,
		UTCDateModified:    blob.UTCDateModified,
		IsStubbed:          false,
	}
	if stringEntity {
		pojo.Content = string(blob.Content)
	} else {
		pojo.Content = nil
	}
	return pojo, nil
}

// EncodeBase64 is a helper used where the client expects base64 strings.
func EncodeBase64(content []byte) string {
	return base64.StdEncoding.EncodeToString(content)
}

// EraseUnusedBlobs removes blobs not referenced by notes, revisions or
// attachments and returns the number removed.
func (s *Service) EraseUnusedBlobs(ctx context.Context) (int64, error) {
	return s.Store.Read().DeleteUnusedBlobs(ctx)
}
