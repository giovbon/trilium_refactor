package service

import (
	"context"
	"encoding/base64"
	"errors"
	"strings"

	"trilium-go/internal/model"
	"trilium-go/internal/store"
	"trilium-go/internal/util"
)

// AttachmentSaveParams is the payload of attachment saves and uploads.
type AttachmentSaveParams struct {
	AttachmentID string `json:"attachmentId"`
	Role         string `json:"role"`
	Mime         string `json:"mime"`
	Title        string `json:"title"`
	Content      string `json:"content"`
	Encoding     string `json:"encoding"`
	Position     int    `json:"position"`
	BlobID       string `json:"blobId"`
}

func (p AttachmentSaveParams) contentBytes() ([]byte, error) {
	if p.Encoding == "base64" && p.Content != "" {
		return base64.StdEncoding.DecodeString(p.Content)
	}
	return []byte(p.Content), nil
}

// GetAttachments lists the active attachments of a note as POJOs.
func (s *Service) GetAttachments(ctx context.Context, noteID string) ([]map[string]any, error) {
	if _, err := s.GetNoteOrThrow(ctx, noteID); err != nil {
		return nil, err
	}
	attachments, err := s.Store.Read().ListActiveAttachmentsByOwner(ctx, noteID)
	if err != nil {
		return nil, err
	}
	result := make([]map[string]any, 0, len(attachments))
	for _, att := range attachments {
		result = append(result, AttachmentPOJO(att))
	}
	return result, nil
}

// GetAttachmentOrThrow returns an active attachment or a 404 error.
func (s *Service) GetAttachmentOrThrow(ctx context.Context, attachmentID string) (*model.Attachment, error) {
	att, err := s.Store.Read().GetActiveAttachment(ctx, attachmentID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, NotFound("Attachment '%s' was not found.", attachmentID)
	}
	if err != nil {
		return nil, err
	}
	return att, nil
}

// GetAllAttachmentsOfOwner returns all active attachments of the note that owns
// attachmentID.
func (s *Service) GetAllAttachmentsOfOwner(ctx context.Context, attachmentID string) ([]map[string]any, error) {
	att, err := s.GetAttachmentOrThrow(ctx, attachmentID)
	if err != nil {
		return nil, err
	}
	attachments, err := s.Store.Read().ListActiveAttachmentsByOwner(ctx, att.OwnerID)
	if err != nil {
		return nil, err
	}
	result := make([]map[string]any, 0, len(attachments))
	for _, item := range attachments {
		result = append(result, AttachmentPOJO(item))
	}
	return result, nil
}

// GetAttachmentContent returns the raw bytes of an attachment plus the
// attachment row.
func (s *Service) GetAttachmentContent(ctx context.Context, attachmentID string) ([]byte, *model.Attachment, error) {
	att, err := s.GetAttachmentOrThrow(ctx, attachmentID)
	if err != nil {
		return nil, nil, err
	}
	if att.BlobID == "" {
		return []byte{}, att, nil
	}
	blob, err := s.Store.Read().GetBlob(ctx, att.BlobID)
	if errors.Is(err, store.ErrNotFound) {
		return []byte{}, att, nil
	}
	if err != nil {
		return nil, nil, err
	}
	return blob.Content, att, nil
}

// saveAttachmentTx creates or updates an attachment owned by note. matchBy is
// "attachmentId" or "title".
func (s *Service) saveAttachmentTx(ctx context.Context, q *store.Queries, note *model.Note, params AttachmentSaveParams, matchBy string, changes *[]*ChangePayload) (*model.Attachment, error) {
	if params.Role == "" {
		params.Role = "file"
	}
	if params.Mime == "" {
		params.Mime = "application/octet-stream"
	}
	var existing *model.Attachment
	if matchBy == "title" && params.Title != "" {
		found, err := q.FindActiveAttachmentByTitle(ctx, note.NoteID, params.Title)
		if err == nil {
			existing = found
		}
	} else if params.AttachmentID != "" {
		found, err := q.GetActiveAttachment(ctx, params.AttachmentID)
		if err == nil {
			if found.OwnerID != note.NoteID {
				return nil, Validation("Attachment '%s' is not owned by note '%s'.", params.AttachmentID, note.NoteID)
			}
			existing = found
		} else if !errors.Is(err, store.ErrNotFound) {
			return nil, err
		} else {
			return nil, NotFound("Attachment '%s' was not found.", params.AttachmentID)
		}
	}

	content, err := params.contentBytes()
	if err != nil {
		return nil, Validation("Invalid base64 content for attachment '%s'.", params.Title)
	}
	blobID, err := s.saveBlobTx(ctx, q, content, true)
	if err != nil {
		return nil, err
	}
	localNow, utcNow := util.NowPair()

	if existing != nil {
		if params.Title != "" && existing.Title != params.Title {
			existing.Title = params.Title
		}
		if params.Role != "" {
			existing.Role = params.Role
		}
		if params.Mime != "" {
			existing.Mime = params.Mime
		}
		if params.Position != 0 {
			existing.Position = params.Position
		}
		existing.BlobID = blobID
		existing.DateModified = localNow
		existing.UTCDateModified = utcNow
		if err := q.UpdateAttachment(ctx, existing); err != nil {
			return nil, err
		}
		existing.ContentLength = int64(len(content))
		change, err := s.recordChange(ctx, q, "attachments", existing.AttachmentID, true, AttachmentPOJO(existing), false)
		if err != nil {
			return nil, err
		}
		*changes = append(*changes, change)
		return existing, nil
	}

	if params.Title == "" {
		params.Title = "attachment"
	}
	position := params.Position
	if position == 0 {
		maxPos, err := q.MaxAttachmentPosition(ctx, note.NoteID)
		if err != nil {
			return nil, err
		}
		position = maxPos + 10
	}
	attachmentID := params.AttachmentID
	if attachmentID == "" {
		attachmentID = util.NewID()
	}
	att := &model.Attachment{
		AttachmentID:    attachmentID,
		OwnerID:         note.NoteID,
		Role:            params.Role,
		Mime:            params.Mime,
		Title:           params.Title,
		IsProtected:     note.IsProtected,
		Position:        position,
		BlobID:          blobID,
		DateModified:    localNow,
		UTCDateModified: utcNow,
		ContentLength:   int64(len(content)),
	}
	if err := q.InsertAttachment(ctx, att); err != nil {
		return nil, err
	}
	change, err := s.recordChange(ctx, q, "attachments", att.AttachmentID, true, AttachmentPOJO(att), false)
	if err != nil {
		return nil, err
	}
	*changes = append(*changes, change)
	return att, nil
}

// SaveAttachment implements POST /api/notes/:noteId/attachments. With blobId
// set it checks the replaced attachment is still at that blob (409 otherwise);
// without it returns an empty result.
func (s *Service) SaveAttachment(ctx context.Context, noteID string, params AttachmentSaveParams, keepOther bool, matchBy string) (map[string]any, error) {
	if params.AttachmentID == "" && params.Title == "" {
		return nil, Validation("Missing title or attachmentId.")
	}
	var changes []*ChangePayload
	var saved *model.Attachment
	err := s.Store.Tx(ctx, func(q *store.Queries) error {
		note, err := q.GetActiveNote(ctx, noteID)
		if errors.Is(err, store.ErrNotFound) {
			return NotFound("Note '%s' doesn't exist.", noteID)
		}
		if err != nil {
			return err
		}
		if params.BlobID != "" {
			var replaced *model.Attachment
			if matchBy == "title" && params.Title != "" {
				replaced, _ = q.FindActiveAttachmentByTitle(ctx, noteID, params.Title)
			} else if params.AttachmentID != "" {
				replaced, _ = q.GetActiveAttachment(ctx, params.AttachmentID)
			}
			if replaced != nil && replaced.BlobID != params.BlobID {
				message := "Attachment '" + replaced.AttachmentID + "' of note '" + noteID + "' has changed since the version that the save is based on."
				return &Error{Status: 409, Message: message, Details: map[string]any{
					"reason":      "version",
					"message":     message,
					"blobId":      note.BlobID,
					"type":        note.Type,
					"mime":        note.Mime,
					"isVersioned": s.isNoteVersioned(ctx, q, note),
					"attachments": []map[string]any{{
						"attachmentId": replaced.AttachmentID,
						"title":        replaced.Title,
						"blobId":       replaced.BlobID,
					}},
				}}
			}
			if keepOther && s.isNoteVersioned(ctx, q, note) {
				if _, err := s.saveRevisionTx(ctx, q, note, SaveRevisionOptions{Source: "auto"}, &changes); err != nil {
					return err
				}
			}
		}
		saved, err = s.saveAttachmentTx(ctx, q, note, params, matchBy, &changes)
		return err
	})
	if err != nil {
		return nil, err
	}
	s.publishChanges(changes)
	if params.BlobID == "" {
		return map[string]any{}, nil
	}
	return map[string]any{
		"attachmentId": saved.AttachmentID,
		"title":        saved.Title,
		"blobId":       saved.BlobID,
	}, nil
}

// RenameAttachment changes an attachment's title.
func (s *Service) RenameAttachment(ctx context.Context, attachmentID, title string) error {
	if strings.TrimSpace(title) == "" {
		return Validation("Title must not be empty")
	}
	var changes []*ChangePayload
	err := s.Store.Tx(ctx, func(q *store.Queries) error {
		att, err := q.GetActiveAttachment(ctx, attachmentID)
		if errors.Is(err, store.ErrNotFound) {
			return NotFound("Attachment '%s' was not found.", attachmentID)
		}
		if err != nil {
			return err
		}
		localNow, utcNow := util.NowPair()
		att.Title = title
		att.DateModified = localNow
		att.UTCDateModified = utcNow
		if err := q.UpdateAttachment(ctx, att); err != nil {
			return err
		}
		change, err := s.recordChange(ctx, q, "attachments", att.AttachmentID, true, AttachmentPOJO(att), false)
		if err != nil {
			return err
		}
		changes = append(changes, change)
		return nil
	})
	if err != nil {
		return err
	}
	s.publishChanges(changes)
	return nil
}

// DeleteAttachment marks an attachment deleted. Missing attachments are ignored.
func (s *Service) DeleteAttachment(ctx context.Context, attachmentID string) error {
	var changes []*ChangePayload
	err := s.Store.Tx(ctx, func(q *store.Queries) error {
		att, err := q.GetActiveAttachment(ctx, attachmentID)
		if errors.Is(err, store.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		_, utc := util.NowPair()
		att.IsDeleted = true
		att.UTCDateModified = utc
		if err := q.UpdateAttachment(ctx, att); err != nil {
			return err
		}
		change, err := s.recordChange(ctx, q, "attachments", att.AttachmentID, true, AttachmentPOJO(att), false)
		if err != nil {
			return err
		}
		changes = append(changes, change)
		return nil
	})
	if err != nil {
		return err
	}
	s.publishChanges(changes)
	return nil
}

// EraseUnusedAttachmentsNow erases attachments that are not owned by any active
// note and returns how many were erased.
func (s *Service) EraseUnusedAttachmentsNow(ctx context.Context) (int64, error) {
	var erased int64
	var changes []*ChangePayload
	err := s.Store.Tx(ctx, func(q *store.Queries) error {
		attachments, err := q.ListAttachmentsScheduledForErasure(ctx)
		if err != nil {
			return err
		}
		for _, att := range attachments {
			if err := q.HardDeleteAttachment(ctx, att.AttachmentID); err != nil {
				return err
			}
			change, err := s.recordChange(ctx, q, "attachments", att.AttachmentID, true, nil, true)
			if err != nil {
				return err
			}
			changes = append(changes, change)
			erased++
		}
		_, err = q.DeleteUnusedBlobs(ctx)
		return err
	})
	if err != nil {
		return 0, err
	}
	s.publishChanges(changes)
	return erased, nil
}
