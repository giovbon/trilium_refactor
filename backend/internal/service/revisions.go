package service

import (
	"context"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"

	"trilium-go/internal/model"
	"trilium-go/internal/store"
	"trilium-go/internal/util"
)

// SaveRevisionOptions controls a revision snapshot.
type SaveRevisionOptions struct {
	RevisionID  string
	Description string
	Source      string
	Type        string
	Mime        string
	Content     *string
}

var revisionIDPattern = regexp.MustCompile(`^[a-zA-Z0-9_]{1,32}$`)

func parseUTCDateTime(value string) time.Time {
	layouts := []string{
		"2006-01-02 15:04:05.000Z",
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02 15:04:05Z",
		"2006-01-02 15:04:05.000-0700",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, value); err == nil {
			return t
		}
	}
	return time.Time{}
}

func (s *Service) parseOptionInt(ctx context.Context, q *store.Queries, name string, fallback int) int {
	opt, err := q.GetOption(ctx, name)
	if err != nil {
		return fallback
	}
	value, err := strconv.Atoi(strings.TrimSpace(opt.Value))
	if err != nil {
		return fallback
	}
	return value
}

func (s *Service) parseOptionBool(ctx context.Context, q *store.Queries, name string, fallback bool) bool {
	opt, err := q.GetOption(ctx, name)
	if err != nil {
		return fallback
	}
	return opt.Value == "true"
}

// isNoteVersioned reports whether the note keeps revisions.
func (s *Service) isNoteVersioned(ctx context.Context, q *store.Queries, note *model.Note) bool {
	if s.GetNoteLabelValue(ctx, q, note.NoteID, "disableVersioning") == "true" {
		return false
	}
	limitStr := s.GetNoteLabelValue(ctx, q, note.NoteID, "versioningLimit")
	if limit, err := strconv.Atoi(strings.TrimSpace(limitStr)); err == nil {
		return limit != 0
	}
	return s.parseOptionInt(ctx, q, "revisionSnapshotNumberLimit", -1) != 0
}

// saveRevisionIfNeededTx stores an automatic snapshot when the note changed
// after the configured interval and no snapshot exists within it.
func (s *Service) saveRevisionIfNeededTx(ctx context.Context, q *store.Queries, note *model.Note, changes *[]*ChangePayload) error {
	if note.Type == "file" || note.Type == "image" {
		return nil
	}
	if s.GetNoteLabelValue(ctx, q, note.NoteID, "disableVersioning") == "true" {
		return nil
	}
	interval := s.parseOptionInt(ctx, q, "revisionSnapshotTimeInterval", 600)
	now := time.Now().UTC()
	cutoff := util.UTCFormat(now.Add(-time.Duration(interval) * time.Second))
	existing, err := q.GetRevisionByCreated(ctx, note.NoteID, cutoff)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	if existing != nil {
		return nil
	}
	created := parseUTCDateTime(note.UTCDateCreated)
	if !created.IsZero() && now.Sub(created) >= time.Duration(interval)*time.Second {
		_, err := s.saveRevisionTx(ctx, q, note, SaveRevisionOptions{Source: "auto"}, changes)
		return err
	}
	return nil
}

// saveRevisionTx creates a revision snapshot of note inside q's transaction.
func (s *Service) saveRevisionTx(ctx context.Context, q *store.Queries, note *model.Note, opts SaveRevisionOptions, changes *[]*ChangePayload) (*model.Revision, error) {
	revisionID := opts.RevisionID
	if revisionID == "" {
		revisionID = util.NewID()
	}
	revType := opts.Type
	if revType == "" {
		revType = note.Type
	}
	revMime := opts.Mime
	if revMime == "" {
		revMime = note.Mime
	}
	source := opts.Source
	if source == "" {
		source = "auto"
	}
	nowLocal, nowUTC := util.NowPair()
	rev := &model.Revision{
		RevisionID:        revisionID,
		NoteID:            note.NoteID,
		Type:              revType,
		Mime:              revMime,
		Title:             note.Title,
		Description:       opts.Description,
		Source:            source,
		IsProtected:       note.IsProtected,
		UTCDateLastEdited: note.UTCDateModified,
		UTCDateCreated:    nowUTC,
		UTCDateModified:   nowUTC,
		DateLastEdited:    note.DateModified,
		DateCreated:       nowLocal,
	}

	var contentBytes []byte
	if opts.Content != nil {
		contentBytes = []byte(*opts.Content)
	} else {
		existing, err := s.getNoteContentBytes(ctx, q, note)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return nil, err
		}
		contentBytes = existing
	}
	blobID, err := s.saveBlobTx(ctx, q, contentBytes, true)
	if err != nil {
		return nil, err
	}
	rev.BlobID = blobID
	if err := q.InsertRevision(ctx, rev); err != nil {
		return nil, err
	}
	change, err := s.recordChange(ctx, q, "revisions", rev.RevisionID, true, RevisionPOJO(rev), false)
	if err != nil {
		return nil, err
	}
	*changes = append(*changes, change)

	// Copy the note's attachments onto the revision owner.
	attachments, err := q.ListActiveAttachmentsByOwner(ctx, note.NoteID)
	if err != nil {
		return nil, err
	}
	for _, att := range attachments {
		content := []byte{}
		if att.BlobID != "" {
			if blob, err := q.GetBlob(ctx, att.BlobID); err == nil {
				content = blob.Content
			}
		}
		attBlobID, err := s.saveBlobTx(ctx, q, content, true)
		if err != nil {
			return nil, err
		}
		copyAtt := &model.Attachment{
			AttachmentID:    util.NewID(),
			OwnerID:         rev.RevisionID,
			Role:            att.Role,
			Mime:            att.Mime,
			Title:           att.Title,
			IsProtected:     note.IsProtected,
			Position:        att.Position,
			BlobID:          attBlobID,
			DateModified:    nowLocal,
			UTCDateModified: nowUTC,
			ContentLength:   int64(len(content)),
		}
		if err := q.InsertAttachment(ctx, copyAtt); err != nil {
			return nil, err
		}
		attChange, err := s.recordChange(ctx, q, "attachments", copyAtt.AttachmentID, true, AttachmentPOJO(copyAtt), false)
		if err != nil {
			return nil, err
		}
		*changes = append(*changes, attChange)
	}

	if _, err := s.eraseExcessRevisionSnapshotsTx(ctx, q, note, nil, nil, changes); err != nil {
		return nil, err
	}
	return rev, nil
}

// resolveSnapshotLimit determines how many revisions the note keeps.
func (s *Service) resolveSnapshotLimit(ctx context.Context, q *store.Queries, note *model.Note, override *int) int {
	label := s.GetNoteLabelValue(ctx, q, note.NoteID, "versioningLimit")
	if limit, err := strconv.Atoi(strings.TrimSpace(label)); err == nil {
		return limit
	}
	if override != nil {
		return *override
	}
	return s.parseOptionInt(ctx, q, "revisionSnapshotNumberLimit", -1)
}

// eraseExcessRevisionSnapshotsTx erases the oldest snapshots above the limit.
func (s *Service) eraseExcessRevisionSnapshotsTx(ctx context.Context, q *store.Queries, note *model.Note, snapshotsToKeep *int, keepNamedSnapshots *bool, changes *[]*ChangePayload) (int, error) {
	limit := s.resolveSnapshotLimit(ctx, q, note, snapshotsToKeep)
	if limit < 0 {
		return 0, nil
	}
	keepNamed := s.parseOptionBool(ctx, q, "revisionIgnoreNamedSnapshots", true)
	if keepNamedSnapshots != nil {
		keepNamed = *keepNamedSnapshots
	}
	revisions, err := q.ListRevisionsByNoteAsc(ctx, note.NoteID)
	if err != nil {
		return 0, err
	}
	candidates := make([]*model.Revision, 0, len(revisions))
	for _, rev := range revisions {
		if keepNamed && rev.Description != "" {
			continue
		}
		candidates = append(candidates, rev)
	}
	excess := len(candidates) - limit
	if excess <= 0 {
		return 0, nil
	}
	erased := 0
	for _, rev := range candidates[:excess] {
		if err := s.eraseRevisionTx(ctx, q, rev.RevisionID, changes); err != nil {
			return erased, err
		}
		erased++
	}
	return erased, nil
}

func (s *Service) eraseRevisionTx(ctx context.Context, q *store.Queries, revisionID string, changes *[]*ChangePayload) error {
	rev, err := q.GetRevision(ctx, revisionID)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	// Erase attachments owned by the revision.
	attachments, err := q.ListActiveAttachmentsByOwner(ctx, revisionID)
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
		*changes = append(*changes, change)
	}
	if err := q.DeleteRevision(ctx, revisionID); err != nil {
		return err
	}
	change, err := s.recordChange(ctx, q, "revisions", revisionID, true, nil, true)
	if err != nil {
		return err
	}
	*changes = append(*changes, change)
	_ = rev
	return nil
}

// SaveRevision creates a manual snapshot and returns it.
func (s *Service) SaveRevision(ctx context.Context, noteID, description string) (*model.Revision, error) {
	var rev *model.Revision
	var changes []*ChangePayload
	err := s.Store.Tx(ctx, func(q *store.Queries) error {
		note, err := q.GetActiveNote(ctx, noteID)
		if errors.Is(err, store.ErrNotFound) {
			return NotFound("Note '%s' doesn't exist.", noteID)
		}
		if err != nil {
			return err
		}
		rev, err = s.saveRevisionTx(ctx, q, note, SaveRevisionOptions{Description: description, Source: "manual"}, &changes)
		return err
	})
	if err != nil {
		return nil, err
	}
	s.publishChanges(changes)
	return rev, nil
}

// GetRevisions lists the revisions of a note newest first.
func (s *Service) GetRevisions(ctx context.Context, noteID string) ([]map[string]any, error) {
	revisions, err := s.Store.Read().ListRevisionsByNote(ctx, noteID)
	if err != nil {
		return nil, err
	}
	result := make([]map[string]any, 0, len(revisions))
	for _, rev := range revisions {
		pojo := RevisionPOJO(rev)
		pojo["contentLength"] = rev.ContentLength
		result = append(result, pojo)
	}
	return result, nil
}

// GetRevisionOrThrow returns a revision row or a 404 error.
func (s *Service) GetRevisionOrThrow(ctx context.Context, revisionID string) (*model.Revision, error) {
	rev, err := s.Store.Read().GetRevision(ctx, revisionID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, NotFound("Revision '%s' was not found.", revisionID)
	}
	if err != nil {
		return nil, err
	}
	return rev, nil
}

// GetRevisionWithContent implements GET /api/revisions/:revisionId.
func (s *Service) GetRevisionWithContent(ctx context.Context, revisionID string) (map[string]any, error) {
	rev, err := s.GetRevisionOrThrow(ctx, revisionID)
	if err != nil {
		return nil, err
	}
	pojo := RevisionPOJO(rev)
	pojo["contentLength"] = rev.ContentLength
	var content []byte
	if rev.BlobID != "" {
		if blob, err := s.Store.Read().GetBlob(ctx, rev.BlobID); err == nil {
			content = blob.Content
		}
	}
	isString := util.IsStringContent(rev.Type, rev.Mime)
	if isString {
		text := string(content)
		if rev.Type == "file" && len(text) > 10000 {
			text = text[:10000]
		}
		pojo["content"] = text
	} else {
		if rev.Type == "image" && rev.Mime != "image/svg+xml" {
			pojo["content"] = EncodeBase64(content)
		} else {
			pojo["content"] = string(content)
		}
	}
	return pojo, nil
}

// GetRevisionContentBytes returns a revision's raw content and row.
func (s *Service) GetRevisionContentBytes(ctx context.Context, revisionID string) ([]byte, *model.Revision, error) {
	rev, err := s.GetRevisionOrThrow(ctx, revisionID)
	if err != nil {
		return nil, nil, err
	}
	if rev.BlobID == "" {
		return []byte{}, rev, nil
	}
	blob, err := s.Store.Read().GetBlob(ctx, rev.BlobID)
	if errors.Is(err, store.ErrNotFound) {
		return []byte{}, rev, nil
	}
	if err != nil {
		return nil, nil, err
	}
	return blob.Content, rev, nil
}

// EraseRevisionsForNote erases every revision of a note.
func (s *Service) EraseRevisionsForNote(ctx context.Context, noteID string) error {
	var changes []*ChangePayload
	err := s.Store.Tx(ctx, func(q *store.Queries) error {
		revisions, err := q.ListRevisionsByNoteAsc(ctx, noteID)
		if err != nil {
			return err
		}
		for _, rev := range revisions {
			if err := s.eraseRevisionTx(ctx, q, rev.RevisionID, &changes); err != nil {
				return err
			}
		}
		_, err = q.DeleteUnusedBlobs(ctx)
		return err
	})
	if err != nil {
		return err
	}
	s.publishChanges(changes)
	return nil
}

// EraseRevision erases one revision.
func (s *Service) EraseRevision(ctx context.Context, revisionID string) error {
	var changes []*ChangePayload
	err := s.Store.Tx(ctx, func(q *store.Queries) error {
		if err := s.eraseRevisionTx(ctx, q, revisionID, &changes); err != nil {
			return err
		}
		_, err := q.DeleteUnusedBlobs(ctx)
		return err
	})
	if err != nil {
		return err
	}
	s.publishChanges(changes)
	return nil
}

// UpdateRevisionDescription sets a revision description.
func (s *Service) UpdateRevisionDescription(ctx context.Context, revisionID, description string) error {
	var changes []*ChangePayload
	err := s.Store.Tx(ctx, func(q *store.Queries) error {
		rev, err := q.GetRevision(ctx, revisionID)
		if errors.Is(err, store.ErrNotFound) {
			return NotFound("Revision '%s' was not found.", revisionID)
		}
		if err != nil {
			return err
		}
		_, utc := util.NowPair()
		rev.Description = description
		rev.UTCDateModified = utc
		if err := q.UpdateRevision(ctx, rev); err != nil {
			return err
		}
		change, err := s.recordChange(ctx, q, "revisions", rev.RevisionID, true, RevisionPOJO(rev), false)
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

// EraseAllExcessRevisions trims snapshots of every non-system note.
func (s *Service) EraseAllExcessRevisions(ctx context.Context, snapshotsToKeep *int, keepNamedSnapshots *bool) (int, error) {
	total := 0
	var changes []*ChangePayload
	err := s.Store.Tx(ctx, func(q *store.Queries) error {
		notes, err := q.ListActiveNotes(ctx)
		if err != nil {
			return err
		}
		for _, note := range notes {
			if strings.HasPrefix(note.NoteID, "_") {
				continue
			}
			erased, err := s.eraseExcessRevisionSnapshotsTx(ctx, q, note, snapshotsToKeep, keepNamedSnapshots, &changes)
			if err != nil {
				return err
			}
			total += erased
		}
		if total > 0 {
			_, err = q.DeleteUnusedBlobs(ctx)
			return err
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	s.publishChanges(changes)
	return total, nil
}

// SaveDraftRequest is the body of POST /api/notes/:noteId/revisions/draft.
type SaveDraftRequest struct {
	RevisionID  string                   `json:"revisionId"`
	Type        string                   `json:"type"`
	Mime        string                   `json:"mime"`
	Content     *string                  `json:"content"`
	Fragment    *DraftFragment           `json:"fragment"`
	Attachments []map[string]any         `json:"attachments"`
}

// DraftFragment holds edited blocks of an excerpt.
type DraftFragment struct {
	Content string       `json:"content"`
	Block   string       `json:"block"`
	Base    *DraftBase   `json:"base"`
}

// DraftBase identifies the note and hash a fragment is based on.
type DraftBase struct {
	Note string `json:"note"`
	Hash string `json:"hash"`
}

// SaveDraftRevision stores a draft or fragment revision.
func (s *Service) SaveDraftRevision(ctx context.Context, noteID string, req SaveDraftRequest) (map[string]any, error) {
	if req.RevisionID == "" || !revisionIDPattern.MatchString(req.RevisionID) ||
		!IsValidNoteType(req.Type) || req.Mime == "" ||
		(req.Content == nil) == (req.Fragment == nil) {
		return nil, Validation("Expected a 'revisionId', a 'type', a 'mime', and either the 'content' or the 'fragment' of a draft.")
	}
	if req.Content == nil && (req.Fragment.Content == "" && req.Fragment.Block == "") {
		// Empty strings are valid content; only structural validation above matters.
	}
	for _, row := range req.Attachments {
		for _, key := range []string{"title", "role", "mime", "content"} {
			if _, ok := row[key].(string); !ok {
				return nil, Validation("Expected 'attachments' to be a list of attachments.")
			}
		}
	}
	note, err := s.GetNoteOrThrow(ctx, noteID)
	if err != nil {
		return nil, err
	}
	existing, err := s.GetNote(ctx, noteID)
	_ = existing
	if err != nil {
		return nil, err
	}
	existingRev, err := s.Store.Read().GetRevision(ctx, req.RevisionID)
	if err == nil {
		if existingRev.NoteID != note.NoteID {
			return nil, Validation("Revision '%s' belongs to another note.", req.RevisionID)
		}
		return map[string]any{
			"revisionId": req.RevisionID,
			"isKept":     true,
			"isFragment": existingRev.Source == "fragment",
		}, nil
	}
	if !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}

	isFragment := req.Content == nil
	content := ""
	if isFragment {
		content = req.Fragment.Content
	} else {
		content = *req.Content
	}
	var changes []*ChangePayload
	var kept bool
	err = s.Store.Tx(ctx, func(q *store.Queries) error {
		txNote, err := q.GetActiveNote(ctx, noteID)
		if err != nil {
			return err
		}
		if !s.isNoteVersioned(ctx, q, txNote) {
			return nil
		}
		description := "Unsaved changes"
		source := "draft"
		if isFragment {
			source = "fragment"
			description = "Unsaved changes to an excerpt"
		}
		if _, err := s.saveRevisionTx(ctx, q, txNote, SaveRevisionOptions{
			RevisionID:  req.RevisionID,
			Description: description,
			Source:      source,
			Type:        req.Type,
			Mime:        req.Mime,
			Content:     &content,
		}, &changes); err != nil {
			return err
		}
		// Check whether the revision survived trimming.
		_, err = q.GetRevision(ctx, req.RevisionID)
		kept = err == nil
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.publishChanges(changes)
	return map[string]any{
		"revisionId": req.RevisionID,
		"isKept":     kept,
		"isFragment": isFragment,
	}, nil
}

// RestoreRevision restores a note from one of its revisions.
func (s *Service) RestoreRevision(ctx context.Context, revisionID string) error {
	var changes []*ChangePayload
	err := s.Store.Tx(ctx, func(q *store.Queries) error {
		rev, err := q.GetRevision(ctx, revisionID)
		if errors.Is(err, store.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if rev.Source == "fragment" {
			return Validation("Revision '%s' holds some blocks of its note and cannot be restored.", rev.RevisionID)
		}
		note, err := q.GetActiveNote(ctx, rev.NoteID)
		if errors.Is(err, store.ErrNotFound) {
			return NotFound("Note '%s' doesn't exist.", note.NoteID)
		}
		if err != nil {
			return err
		}
		// Snapshot the current state first.
		if _, err := s.saveRevisionTx(ctx, q, note, SaveRevisionOptions{Source: "restore"}, &changes); err != nil {
			return err
		}

		// Delete current attachment copies.
		noteAttachments, err := q.ListActiveAttachmentsByOwner(ctx, note.NoteID)
		if err != nil {
			return err
		}
		_, utc := util.NowPair()
		for _, att := range noteAttachments {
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
		}
		// Copy revision attachments back to the note.
		revAttachments, err := q.ListActiveAttachmentsByOwner(ctx, rev.RevisionID)
		if err != nil {
			return err
		}
		localNow, utcNow := util.NowPair()
		for _, att := range revAttachments {
			var content []byte
			if att.BlobID != "" {
				if blob, err := q.GetBlob(ctx, att.BlobID); err == nil {
					content = blob.Content
				}
			}
			blobID, err := s.saveBlobTx(ctx, q, content, true)
			if err != nil {
				return err
			}
			copyAtt := &model.Attachment{
				AttachmentID:    util.NewID(),
				OwnerID:         note.NoteID,
				Role:            att.Role,
				Mime:            att.Mime,
				Title:           att.Title,
				IsProtected:     note.IsProtected,
				Position:        att.Position,
				BlobID:          blobID,
				DateModified:    localNow,
				UTCDateModified: utcNow,
				ContentLength:   int64(len(content)),
			}
			if err := q.InsertAttachment(ctx, copyAtt); err != nil {
				return err
			}
			change, err := s.recordChange(ctx, q, "attachments", copyAtt.AttachmentID, true, AttachmentPOJO(copyAtt), false)
			if err != nil {
				return err
			}
			changes = append(changes, change)
		}

		var contentBytes []byte
		if rev.BlobID != "" {
			if blob, err := q.GetBlob(ctx, rev.BlobID); err == nil {
				content := blob.Content
				contentBytes = content
			}
		}
		blobID, err := s.saveBlobTx(ctx, q, contentBytes, true)
		if err != nil {
			return err
		}
		note.Title = rev.Title
		note.Mime = rev.Mime
		note.Type = rev.Type
		note.BlobID = blobID
		note.DateModified = localNow
		note.UTCDateModified = utcNow
		if err := q.UpdateNote(ctx, note); err != nil {
			return err
		}
		change, err := s.recordChange(ctx, q, "notes", note.NoteID, true, NotePOJO(note), false)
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

// GetEditedNotes returns notes created, modified or snapshotted on date.
func (s *Service) GetEditedNotes(ctx context.Context, date, hoistedNoteID string) ([]map[string]any, error) {
	ids, err := s.Store.Read().ListEditedNoteIDs(ctx, date)
	if err != nil {
		return nil, err
	}
	notes, err := s.GetNotesByIDs(ctx, ids, true)
	if err != nil {
		return nil, err
	}
	result := make([]map[string]any, 0, len(notes))
	for _, note := range notes {
		if hoistedNoteID != "" && hoistedNoteID != "root" && !s.IsNoteInSubtree(ctx, note.NoteID, hoistedNoteID) {
			continue
		}
		pojo := NotePOJO(note)
		path, _ := s.getBestNotePath(ctx, note.NoteID)
		if path == nil {
			pojo["notePath"] = nil
		} else {
			pojo["notePath"] = path
		}
		result = append(result, pojo)
	}
	return result, nil
}
