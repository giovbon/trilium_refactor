package service

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"unicode"

	"trilium-go/internal/model"
	"trilium-go/internal/store"
	"trilium-go/internal/util"
)

// Default MIME types per note type, matching the original backend's
// DEFAULT_MIMES mapping.
var defaultMimes = map[string]string{
	"text":          "text/html",
	"code":          "text/plain",
	"render":        "",
	"file":          "application/octet-stream",
	"image":         "",
	"search":        "",
	"relationMap":   "application/json",
	"book":          "",
	"noteMap":       "",
	"mermaid":       "text/vnd.mermaid",
	"canvas":        "application/json",
	"webView":       "",
	"launcher":      "",
	"doc":           "",
	"contentWidget": "",
	"mindMap":       "application/json",
	"spreadsheet":   "application/json",
	"llmChat":       "application/json",
	"plugin":        "",
}

// AllowedNoteTypes lists every note type accepted by the backend.
var AllowedNoteTypes = []string{
	"file", "image", "search", "noteMap", "launcher", "doc", "contentWidget",
	"text", "relationMap", "render", "canvas", "mermaid", "book", "webView",
	"code", "mindMap", "spreadsheet", "llmChat", "plugin",
}

// IsValidNoteType reports whether type is one of the supported note types.
func IsValidNoteType(noteType string) bool {
	for _, candidate := range AllowedNoteTypes {
		if candidate == noteType {
			return true
		}
	}
	return false
}

// DefaultMimeForType returns the default MIME type of a note type.
func DefaultMimeForType(noteType string) string {
	return defaultMimes[noteType]
}

var entityIDPattern = regexp.MustCompile(`^[a-zA-Z0-9_]{4,128}$`)

// CreateNoteParams describes a new note as sent by the client.
type CreateNoteParams struct {
	NoteID         string                 `json:"noteId"`
	BranchID       string                 `json:"branchId"`
	ParentNoteID   string                 `json:"-"`
	Title          *string                `json:"title"`
	Content        *string                `json:"content"`
	Type           string                 `json:"type"`
	Mime           string                 `json:"mime"`
	IsProtected    bool                   `json:"isProtected"`
	IsExpanded     bool                   `json:"isExpanded"`
	Prefix         *string                `json:"prefix"`
	NotePosition   *int                   `json:"notePosition"`
	DateCreated    string                 `json:"dateCreated"`
	UTCDateCreated string                 `json:"utcDateCreated"`
	TemplateNoteID string                 `json:"templateNoteId"`
	Attributes     []AttributeInputParams `json:"attributes"`
}

// CreateNoteResult carries the two entities created by a note creation.
type CreateNoteResult struct {
	Note   *model.Note
	Branch *model.Branch
}

// GetNoteOrThrow returns a note by ID or a 404 application error.
func (s *Service) GetNoteOrThrow(ctx context.Context, noteID string) (*model.Note, error) {
	note, err := s.Store.Read().GetActiveNote(ctx, noteID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, NotFound("Note '%s' doesn't exist.", noteID)
	}
	if err != nil {
		return nil, err
	}
	return note, nil
}

// GetNote returns the active note or nil when missing.
func (s *Service) GetNote(ctx context.Context, noteID string) (*model.Note, error) {
	note, err := s.Store.Read().GetActiveNote(ctx, noteID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil
	}
	return note, err
}

// GetNoteMetadata returns the timestamps of a note.
func (s *Service) GetNoteMetadata(ctx context.Context, noteID string) (map[string]string, error) {
	note, err := s.GetNoteOrThrow(ctx, noteID)
	if err != nil {
		return nil, err
	}
	return map[string]string{
		"dateCreated":     note.DateCreated,
		"utcDateCreated":  note.UTCDateCreated,
		"dateModified":    note.DateModified,
		"utcDateModified": note.UTCDateModified,
	}, nil
}

// GetNotesMetadata returns timestamps for the known notes among noteIDs.
func (s *Service) GetNotesMetadata(ctx context.Context, noteIDs []string) (map[string]map[string]string, error) {
	result := map[string]map[string]string{}
	q := s.Store.Read()
	for _, noteID := range noteIDs {
		note, err := q.GetActiveNote(ctx, noteID)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		result[noteID] = map[string]string{
			"dateCreated":     note.DateCreated,
			"utcDateCreated":  note.UTCDateCreated,
			"dateModified":    note.DateModified,
			"utcDateModified": note.UTCDateModified,
		}
	}
	return result, nil
}

// validateParent enforces the original restrictions on where notes may be
// created.
func validateParent(parent *model.Note, noteType string) error {
	if parent == nil {
		return Validation("Parent note was not found.")
	}
	if parent.Type == "launcher" && parent.NoteID != "_lbBookmarks" {
		return Validation("Creating child notes into launcher notes is not allowed.")
	}
	if (parent.NoteID == "_lbAvailableLaunchers" || parent.NoteID == "_lbVisibleLaunchers") && noteType != "launcher" {
		return Validation("Only 'launcher' notes can be created in parent '%s'", parent.NoteID)
	}
	if parent.NoteID == "_lbRoot" || parent.NoteID == "_hidden" ||
		strings.HasPrefix(parent.NoteID, "_lbTpl") ||
		strings.HasPrefix(parent.NoteID, "_help") {
		return Validation("Creating child notes into '%s' is not allowed.", parent.NoteID)
	}
	return nil
}

// CreateNote creates a note and its branch under parentNoteID. target is one
// of "into", "after" or "before"; targetBranchID positions the new branch
// relative to an existing sibling.
func (s *Service) CreateNote(ctx context.Context, parentNoteID string, params CreateNoteParams, target, targetBranchID string) (*CreateNoteResult, error) {
	params.ParentNoteID = parentNoteID
	if target == "" {
		target = "into"
	}
	if target != "into" && target != "after" && target != "before" {
		return nil, Validation("Invalid target type.")
	}

	// Derive type and MIME from the parent when not provided.
	parent, err := s.Store.Read().GetActiveNote(ctx, parentNoteID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, Validation("Parent note '%s' was not found.", parentNoteID)
	}
	if err != nil {
		return nil, err
	}
	if params.Type == "" {
		if parent.Type == "code" {
			params.Type = "code"
			if params.Mime == "" {
				params.Mime = parent.Mime
			}
		} else {
			params.Type = "text"
			if params.Mime == "" {
				params.Mime = "text/html"
			}
		}
	}
	if !IsValidNoteType(params.Type) {
		return nil, Validation("'%s' is not a valid note type", params.Type)
	}
	if params.Mime == "" {
		params.Mime = DefaultMimeForType(params.Type)
	}
	if err := validateParent(parent, params.Type); err != nil {
		return nil, err
	}
	if params.Content == nil {
		return nil, Validation("Note content must be set")
	}
	if params.Title == nil {
		title := "New note"
		params.Title = &title
	}
	if params.NoteID != "" {
		if !entityIDPattern.MatchString(params.NoteID) {
			return nil, Validation("Note ID '%s' is not valid. Only letters, digits and underscores are allowed, with a length of 4 to 128.", params.NoteID)
		}
		if existing, _ := s.Store.Read().GetNote(ctx, params.NoteID); existing != nil {
			return nil, Validation("Note '%s' already exists.", params.NoteID)
		}
	}
	if params.NotePosition != nil && target != "into" {
		// Explicit position wins, but target still computes a default below.
	}

	var result *CreateNoteResult
	var changes []*ChangePayload
	err = s.Store.Tx(ctx, func(q *store.Queries) error {
		localNow, utcNow := util.NowPair()
		dateCreated := params.DateCreated
		utcDateCreated := params.UTCDateCreated
		if dateCreated == "" {
			dateCreated = localNow
		}
		if utcDateCreated == "" {
			utcDateCreated = utcNow
		}

		noteID := params.NoteID
		if noteID == "" {
			noteID = util.NewNoteID()
		}
		blobID, err := s.saveBlobTx(ctx, q, []byte(*params.Content), true)
		if err != nil {
			return err
		}
		note := &model.Note{
			NoteID:          noteID,
			Title:           *params.Title,
			IsProtected:     params.IsProtected,
			Type:            params.Type,
			Mime:            params.Mime,
			BlobID:          blobID,
			DateCreated:     dateCreated,
			DateModified:    dateCreated,
			UTCDateCreated:  utcDateCreated,
			UTCDateModified: utcDateCreated,
		}
		if err := q.InsertNote(ctx, note); err != nil {
			return err
		}
		change, err := s.recordChange(ctx, q, "notes", note.NoteID, true, NotePOJO(note), false)
		if err != nil {
			return err
		}
		changes = append(changes, change)

		for _, attr := range params.Attributes {
			if isReminderServiceLabel(attr.Name) {
				continue
			}
			position := attr.Position
			attrType := attr.Type
			if attrType == "" {
				attrType = "label"
			}
			if attrType == "relation" {
				target, err := q.GetActiveNote(ctx, attr.Value)
				if err != nil || target == nil {
					continue
				}
			}
			if position == 0 {
				position = len(changes) * 10
			}
			row := &model.Attribute{
				AttributeID:     util.NewID(),
				NoteID:          noteID,
				Type:            attrType,
				Name:            attr.Name,
				Value:           attr.Value,
				Position:        position,
				IsInheritable:   attr.IsInheritable,
				UTCDateModified: utcNow,
			}
			if err := q.InsertAttribute(ctx, row); err != nil {
				return err
			}
		}

		branchID := params.BranchID
		if branchID == "" {
			branchID = parentNoteID + "_" + noteID
		}
		position := 0
		switch {
		case params.NotePosition != nil:
			position = *params.NotePosition
		case target == "after" && targetBranchID != "":
			after, err := q.GetActiveBranch(ctx, targetBranchID)
			if err != nil {
				return Validation("Branch '%s' was not found.", targetBranchID)
			}
			if err := q.ShiftBranchPositionsGreaterThan(ctx, parentNoteID, after.NotePosition, 10); err != nil {
				return err
			}
			position = after.NotePosition + 10
		case target == "before" && targetBranchID != "":
			before, err := q.GetActiveBranch(ctx, targetBranchID)
			if err != nil {
				return Validation("Branch '%s' was not found.", targetBranchID)
			}
			if err := q.ShiftBranchPositionsFrom(ctx, parentNoteID, before.NotePosition, -10); err != nil {
				return err
			}
			position = before.NotePosition - 10
		default:
			maxPos, err := q.MaxNotePosition(ctx, parentNoteID)
			if err != nil {
				return err
			}
			position = maxPos + 10
		}

		var prefix *string
		if params.Prefix != nil {
			p := *params.Prefix
			prefix = &p
		}
		branch := &model.Branch{
			BranchID:        branchID,
			NoteID:          noteID,
			ParentNoteID:    parentNoteID,
			NotePosition:    position,
			Prefix:          prefix,
			IsExpanded:      params.IsExpanded,
			UTCDateModified: utcNow,
		}
		if err := q.InsertBranch(ctx, branch); err != nil {
			return err
		}
		branchChange, err := s.recordChange(ctx, q, "branches", branch.BranchID, true, BranchPOJO(branch), false)
		if err != nil {
			return err
		}
		changes = append(changes, branchChange)

		result = &CreateNoteResult{Note: note, Branch: branch}
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.publishChanges(changes)
	return result, nil
}

// UpdateNoteData saves new content for a note, creating a revision when
// needed. base, when provided, must match the current note version or a 409
// conflict is returned.
func (s *Service) UpdateNoteData(ctx context.Context, noteID, content string, attachments []AttachmentSaveParams, base *SaveNoteBase) (map[string]any, error) {
	var result map[string]any
	var changes []*ChangePayload
	err := s.Store.Tx(ctx, func(q *store.Queries) error {
		note, err := q.GetActiveNote(ctx, noteID)
		if errors.Is(err, store.ErrNotFound) {
			return Validation("Note '%s' is not available for change!", noteID)
		}
		if err != nil {
			return err
		}
		if base != nil {
			if getContentFormat(note.Type, note.Mime) != getContentFormat(base.Type, base.Mime) {
				return &Error{Status: 409, Message: "Note '" + noteID + "' has another format than the save is based on.", Details: map[string]any{
					"reason":  "format",
					"message": "Note '" + noteID + "' has another format than the save is based on.",
				}}
			}
			if note.BlobID != base.BlobID {
				return &Error{Status: 409, Message: "Note '" + noteID + "' has changed since the version that the save is based on.", Details: map[string]any{
					"reason":  "version",
					"message": "Note '" + noteID + "' has changed since the version that the save is based on.",
				}}
			}
		}

		if err := s.saveRevisionIfNeededTx(ctx, q, note, &changes); err != nil {
			return err
		}

		savedAttachments := make([]map[string]any, 0, len(attachments))
		for _, att := range attachments {
			saved, err := s.saveAttachmentTx(ctx, q, note, AttachmentSaveParams{
				AttachmentID: att.AttachmentID,
				Role:         att.Role,
				Mime:         att.Mime,
				Title:        att.Title,
				Content:      att.Content,
				Position:     att.Position,
			}, "attachmentId", &changes)
			if err != nil {
				return err
			}
			if saved != nil {
				savedAttachments = append(savedAttachments, map[string]any{
					"attachmentId": saved.AttachmentID,
					"title":        saved.Title,
					"blobId":       saved.BlobID,
				})
			}
		}

		blobID, err := s.saveBlobTx(ctx, q, []byte(content), true)
		if err != nil {
			return err
		}
		localNow, utcNow := util.NowPair()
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

		result = map[string]any{
			"blobId":      blobID,
			"attachments": savedAttachments,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.publishChanges(changes)
	return result, nil
}

// SaveNoteBase identifies the note version a save is based on.
type SaveNoteBase struct {
	BlobID string `json:"blobId"`
	Type   string `json:"type"`
	Mime   string `json:"mime"`
}

// getContentFormat mirrors commons getContentFormat for the formats that
// affect conflict checks.
func getContentFormat(noteType, mime string) string {
	if noteType == "code" {
		if strings.Contains(strings.ToLower(mime), "markdown") {
			return "markdown"
		}
		return "code"
	}
	return noteType
}

// ChangeTitle sets the note title, saving a revision when it changed.
func (s *Service) ChangeTitle(ctx context.Context, noteID, title string) (*model.Note, error) {
	var updated *model.Note
	var changes []*ChangePayload
	err := s.Store.Tx(ctx, func(q *store.Queries) error {
		note, err := q.GetActiveNote(ctx, noteID)
		if errors.Is(err, store.ErrNotFound) {
			return NotFound("Note '%s' doesn't exist.", noteID)
		}
		if err != nil {
			return err
		}
		changed := note.Title != title
		if changed {
			if err := s.saveRevisionIfNeededTx(ctx, q, note, &changes); err != nil {
				return err
			}
		}
		localNow, utcNow := util.NowPair()
		note.Title = title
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
		updated = note
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.publishChanges(changes)
	return updated, nil
}

// SetNoteTypeMime changes a note's type and MIME type.
func (s *Service) SetNoteTypeMime(ctx context.Context, noteID, noteType, mime string) (*model.Note, error) {
	if !IsValidNoteType(noteType) {
		return nil, Validation("'%s' is not a valid note type", noteType)
	}
	var updated *model.Note
	var changes []*ChangePayload
	err := s.Store.Tx(ctx, func(q *store.Queries) error {
		note, err := q.GetActiveNote(ctx, noteID)
		if errors.Is(err, store.ErrNotFound) {
			return NotFound("Note '%s' doesn't exist.", noteID)
		}
		if err != nil {
			return err
		}
		localNow, utcNow := util.NowPair()
		note.Type = noteType
		note.Mime = mime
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
		updated = note
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.publishChanges(changes)
	return updated, nil
}

// ProtectNoteRecursively sets the isProtected flag on a note and optionally its
// subtree. Protected notes are out of scope for encryption, but the flag and
// change records stay compatible with the original API.
func (s *Service) ProtectNoteRecursively(ctx context.Context, noteID string, protect, subtree bool) error {
	var changes []*ChangePayload
	visited := map[string]bool{}
	var walk func(noteID string) error
	walk = func(noteID string) error {
		if visited[noteID] {
			return nil
		}
		visited[noteID] = true
		err := s.Store.Tx(ctx, func(q *store.Queries) error {
			note, err := q.GetActiveNote(ctx, noteID)
			if errors.Is(err, store.ErrNotFound) {
				return nil
			}
			if err != nil {
				return err
			}
			if note.IsProtected != protect {
				localNow, utcNow := util.NowPair()
				note.IsProtected = protect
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
			}
			return nil
		})
		if err != nil || !subtree {
			return err
		}
		children, err := s.Store.Read().GetActiveBranchesByParent(ctx, noteID)
		if err != nil {
			return err
		}
		for _, child := range children {
			if err := walk(child.NoteID); err != nil {
				return err
			}
		}
		return nil
	}
	if err := walk(noteID); err != nil {
		return err
	}
	s.publishChanges(changes)
	return nil
}

// SortChildren sorts the active child branches of parentNoteID.
func (s *Service) SortChildren(ctx context.Context, parentNoteID, sortBy string, reverse, foldersFirst, natural bool) error {
	if sortBy == "" {
		sortBy = "title"
	}
	var changes []*ChangePayload
	err := s.Store.Tx(ctx, func(q *store.Queries) error {
		return s.sortChildrenTx(ctx, q, parentNoteID, sortBy, reverse, foldersFirst, natural, &changes)
	})
	if err != nil {
		return err
	}
	s.publishChanges(changes)
	return nil
}

// naturalCompare compares two strings treating runs of digits as numbers.
func naturalCompare(a, b string) int {
	ar, br := []rune(a), []rune(b)
	i, j := 0, 0
	for i < len(ar) && j < len(br) {
		if unicode.IsDigit(ar[i]) && unicode.IsDigit(br[j]) {
			si, sj := i, j
			for i < len(ar) && unicode.IsDigit(ar[i]) {
				i++
			}
			for j < len(br) && unicode.IsDigit(br[j]) {
				j++
			}
			na := strings.TrimLeft(string(ar[si:i]), "0")
			nb := strings.TrimLeft(string(br[sj:j]), "0")
			if len(na) != len(nb) {
				if len(na) < len(nb) {
					return -1
				}
				return 1
			}
			if cmp := strings.Compare(na, nb); cmp != 0 {
				return cmp
			}
			continue
		}
		if ar[i] != br[j] {
			if ar[i] < br[j] {
				return -1
			}
			return 1
		}
		i++
		j++
	}
	switch {
	case i < len(ar):
		return 1
	case j < len(br):
		return -1
	default:
		return 0
	}
}

// DuplicateSubtree duplicates a note (optionally with its children) under a
// new parent and returns the duplicated note and branch.
func (s *Service) DuplicateSubtree(ctx context.Context, origNoteID, newParentNoteID string, withChildren bool) (*CreateNoteResult, error) {
	if origNoteID == "root" {
		return nil, Validation("Duplicating root is not possible")
	}
	origNote, err := s.GetNoteOrThrow(ctx, origNoteID)
	if err != nil {
		return nil, err
	}
	origParent, err := s.GetNoteOrThrow(ctx, newParentNoteID)
	if err != nil {
		return nil, err
	}
	if err := validateParent(origParent, origNote.Type); err != nil {
		return nil, err
	}

	title := origNote.Title
	suffix := "(dup)"
	if strings.HasSuffix(title, suffix) || strings.HasPrefix(title, suffix) {
		title = title + " " + suffix
	} else {
		title = title + " " + suffix
	}

	content := ""
	if blob, err := s.getNoteContentBytes(ctx, s.Store.Read(), origNote); err == nil {
		content = string(blob)
	}
	result, err := s.CreateNote(ctx, newParentNoteID, CreateNoteParams{
		Title:       &title,
		Content:     &content,
		Type:        origNote.Type,
		Mime:        origNote.Mime,
		IsProtected: origNote.IsProtected,
	}, "into", "")
	if err != nil {
		return nil, err
	}

	// Copy non-template attributes.
	origAttrs, _ := s.Store.Read().GetActiveAttributesByNote(ctx, origNoteID)
	for _, attr := range origAttrs {
		if attr.Type == "relation" && (attr.Name == "template" || attr.Name == "inherit") {
			continue
		}
		_, _ = s.UpdateAttribute(ctx, result.Note.NoteID, AttributeInputParams{
			Type:          attr.Type,
			Name:          attr.Name,
			Value:         attr.Value,
			IsInheritable: attr.IsInheritable,
			Position:      attr.Position,
		})
	}

	if withChildren {
		children, err := s.Store.Read().GetActiveBranchesByParent(ctx, origNoteID)
		if err != nil {
			return nil, err
		}
		for _, child := range children {
			if _, err := s.DuplicateSubtree(ctx, child.NoteID, result.Note.NoteID, true); err != nil {
				return nil, err
			}
		}
	}
	return result, nil
}

// DeleteNote soft-deletes a note and all its branches/descendants, using a
// fresh delete ID. It returns the delete ID.
func (s *Service) DeleteNote(ctx context.Context, noteID string, deleteID string) (string, error) {
	if deleteID == "" {
		deleteID = util.RandomString(10)
	}
	var changes []*ChangePayload
	err := s.Store.Tx(ctx, func(q *store.Queries) error {
		note, err := q.GetActiveNote(ctx, noteID)
		if errors.Is(err, store.ErrNotFound) {
			return NotFound("Note '%s' doesn't exist.", noteID)
		}
		if err != nil {
			return err
		}
		return s.deleteNoteTx(ctx, q, note, deleteID, &changes)
	})
	if err != nil {
		return "", err
	}
	s.publishChanges(changes)
	return deleteID, nil
}

func (s *Service) deleteNoteTx(ctx context.Context, q *store.Queries, note *model.Note, deleteID string, changes *[]*ChangePayload) error {
	if note.IsDeleted {
		return nil
	}
	localNow, utcNow := util.NowPair()
	note.IsDeleted = true
	note.DeleteID = deleteID
	note.DateModified = localNow
	note.UTCDateModified = utcNow
	if err := q.UpdateNote(ctx, note); err != nil {
		return err
	}
	change, err := s.recordChange(ctx, q, "notes", note.NoteID, true, NotePOJO(note), false)
	if err != nil {
		return err
	}
	*changes = append(*changes, change)

	// Attributes owned by the note.
	attrs, err := q.GetActiveAttributesByNote(ctx, note.NoteID)
	if err != nil {
		return err
	}
	for _, attr := range attrs {
		attr.IsDeleted = true
		attr.DeleteID = deleteID
		attr.UTCDateModified = utcNow
		if err := q.UpdateAttribute(ctx, attr); err != nil {
			return err
		}
		attrChange, err := s.recordChange(ctx, q, "attributes", attr.AttributeID, true, AttributePOJO(attr), false)
		if err != nil {
			return err
		}
		*changes = append(*changes, attrChange)
	}

	// Relations pointing at this note.
	relations, err := q.ListActiveRelationsByTarget(ctx, note.NoteID)
	if err != nil {
		return err
	}
	for _, rel := range relations {
		rel.IsDeleted = true
		rel.DeleteID = deleteID
		rel.UTCDateModified = utcNow
		if err := q.UpdateAttribute(ctx, rel); err != nil {
			return err
		}
		relChange, err := s.recordChange(ctx, q, "attributes", rel.AttributeID, true, AttributePOJO(rel), false)
		if err != nil {
			return err
		}
		*changes = append(*changes, relChange)
	}

	// Attachments owned by the note.
	attachments, err := q.ListActiveAttachmentsByOwner(ctx, note.NoteID)
	if err != nil {
		return err
	}
	for _, att := range attachments {
		att.IsDeleted = true
		att.DeleteID = deleteID
		att.UTCDateModified = utcNow
		if err := q.UpdateAttachment(ctx, att); err != nil {
			return err
		}
		attChange, err := s.recordChange(ctx, q, "attachments", att.AttachmentID, true, AttachmentPOJO(att), false)
		if err != nil {
			return err
		}
		*changes = append(*changes, attChange)
	}

	// Parent branches of this note and child branches leading away from it.
	parentBranches, err := q.GetActiveBranchesByNote(ctx, note.NoteID)
	if err != nil {
		return err
	}
	for _, branch := range parentBranches {
		if err := s.deleteBranchTx(ctx, q, branch, deleteID, changes); err != nil {
			return err
		}
	}
	childBranches, err := q.GetActiveBranchesByParent(ctx, note.NoteID)
	if err != nil {
		return err
	}
	for _, branch := range childBranches {
		if err := s.deleteBranchTx(ctx, q, branch, deleteID, changes); err != nil {
			return err
		}
	}
	return nil
}

// deleteBranchTx soft-deletes a branch and, when it was the note's last active
// branch, deletes the note and its subtree.
func (s *Service) deleteBranchTx(ctx context.Context, q *store.Queries, branch *model.Branch, deleteID string, changes *[]*ChangePayload) error {
	if branch.IsDeleted {
		return nil
	}
	_, utcNow := util.NowPair()
	branch.IsDeleted = true
	branch.DeleteID = deleteID
	branch.UTCDateModified = utcNow
	if err := q.UpdateBranch(ctx, branch); err != nil {
		return err
	}
	change, err := s.recordChange(ctx, q, "branches", branch.BranchID, true, BranchPOJO(branch), false)
	if err != nil {
		return err
	}
	*changes = append(*changes, change)

	remaining, err := q.GetActiveBranchesByNote(ctx, branch.NoteID)
	if err != nil {
		return err
	}
	if len(remaining) > 0 {
		return nil
	}
	note, err := q.GetActiveNote(ctx, branch.NoteID)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	return s.deleteNoteTx(ctx, q, note, deleteID, changes)
}

// UndeleteNote restores a soft-deleted note if its original parents still
// exist, optionally creating a branch under a fallback parent.
func (s *Service) UndeleteNote(ctx context.Context, noteID, fallbackParentNoteID string) (map[string]bool, error) {
	result := map[string]bool{"undeleted": false, "restoredToFallbackParent": false}
	var changes []*ChangePayload
	err := s.Store.Tx(ctx, func(q *store.Queries) error {
		note, err := q.GetNote(ctx, noteID)
		if errors.Is(err, store.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if !note.IsDeleted || note.DeleteID == "" {
			return nil
		}
		deleteID := note.DeleteID
		localNow, utcNow := util.NowPair()

		// Restore any deleted branch that shares the delete ID and whose parent
		// is currently active.
		deletedBranches, err := q.GetBranchesByDeleteID(ctx, deleteID)
		if err != nil {
			return err
		}
		restored := false
		for _, branch := range deletedBranches {
			if branch.NoteID != noteID {
				continue
			}
			parent, err := q.GetActiveNote(ctx, branch.ParentNoteID)
			if err != nil || parent == nil {
				continue
			}
			branch.IsDeleted = false
			branch.DeleteID = ""
			branch.UTCDateModified = utcNow
			if err := q.UpdateBranch(ctx, branch); err != nil {
				return err
			}
			change, err := s.recordChange(ctx, q, "branches", branch.BranchID, true, BranchPOJO(branch), false)
			if err != nil {
				return err
			}
			changes = append(changes, change)
			restored = true
		}

		if !restored {
			if fallbackParentNoteID == "" {
				return nil
			}
			fallback, err := q.GetActiveNote(ctx, fallbackParentNoteID)
			if err != nil { // includes not found
				return nil
			}
			maxPos, err := q.MaxNotePosition(ctx, fallback.NoteID)
			if err != nil {
				return err
			}
			branch := &model.Branch{
				BranchID:        util.NewID(),
				NoteID:          noteID,
				ParentNoteID:    fallback.NoteID,
				NotePosition:    maxPos + 10,
				UTCDateModified: utcNow,
			}
			if err := q.InsertBranch(ctx, branch); err != nil {
				return err
			}
			change, err := s.recordChange(ctx, q, "branches", branch.BranchID, true, BranchPOJO(branch), false)
			if err != nil {
				return err
			}
			changes = append(changes, change)
			result["restoredToFallbackParent"] = true
		}

		note.IsDeleted = false
		note.DeleteID = ""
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

		// Restore attributes sharing the delete ID.
		attrs, err := q.GetActiveAttributesByNote(ctx, noteID) // active attrs only; restore deleted below
		_ = attrs
		if err != nil {
			return err
		}
		allAttrs, err := q.GetDeletedAttributesByDeleteID(ctx, deleteID)
		if err != nil {
			return err
		}
		for _, attr := range allAttrs {
			attr.IsDeleted = false
			attr.DeleteID = ""
			attr.UTCDateModified = utcNow
			if err := q.UpdateAttribute(ctx, attr); err != nil {
				return err
			}
			attrChange, err := s.recordChange(ctx, q, "attributes", attr.AttributeID, true, AttributePOJO(attr), false)
			if err != nil {
				return err
			}
			changes = append(changes, attrChange)
		}

		// Restore attachments sharing the delete ID.
		attachments, err := q.GetAttachmentsByDeleteID(ctx, deleteID)
		if err != nil {
			return err
		}
		for _, att := range attachments {
			att.IsDeleted = false
			att.DeleteID = ""
			att.UTCDateModified = utcNow
			if err := q.UpdateAttachment(ctx, att); err != nil {
				return err
			}
			attChange, err := s.recordChange(ctx, q, "attachments", att.AttachmentID, true, AttachmentPOJO(att), false)
			if err != nil {
				return err
			}
			changes = append(changes, attChange)
		}

		result["undeleted"] = true
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.publishChanges(changes)
	return result, nil
}

// EraseNoteAndDescendants hard-deletes a note with the given delete ID (all
// rows sharing that ID) and removes now-unused blobs. It is used by erasure
// routes and by delete-with-erase.
func (s *Service) EraseNotesWithDeleteID(ctx context.Context, deleteID string) error {
	var changes []*ChangePayload
	err := s.Store.Tx(ctx, func(q *store.Queries) error {
		if err := s.eraseNotesTx(ctx, q, []string{deleteID}, &changes); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return err
	}
	s.publishChanges(changes)
	return nil
}

func (s *Service) eraseNotesTx(ctx context.Context, q *store.Queries, deleteIDs []string, changes *[]*ChangePayload) error {
	if len(deleteIDs) == 0 {
		return nil
	}
	for _, deleteID := range deleteIDs {
		if deleteID == "" {
			continue
		}
		notes, err := q.GetDeletedNotesByDeleteID(ctx, deleteID)
		if err != nil {
			return err
		}
		for _, note := range notes {
			if err := q.HardDeleteNote(ctx, note.NoteID); err != nil {
				return err
			}
			change, err := s.recordChange(ctx, q, "notes", note.NoteID, true, nil, true)
			if err != nil {
				return err
			}
			*changes = append(*changes, change)
		}
		branches, err := q.GetBranchesByDeleteID(ctx, deleteID)
		if err != nil {
			return err
		}
		for _, branch := range branches {
			if err := q.HardDeleteBranch(ctx, branch.BranchID); err != nil {
				return err
			}
			change, err := s.recordChange(ctx, q, "branches", branch.BranchID, true, nil, true)
			if err != nil {
				return err
			}
			*changes = append(*changes, change)
		}
		attrs, err := q.GetDeletedAttributesByDeleteID(ctx, deleteID)
		if err != nil {
			return err
		}
		for _, attr := range attrs {
			if err := q.HardDeleteAttribute(ctx, attr.AttributeID); err != nil {
				return err
			}
			change, err := s.recordChange(ctx, q, "attributes", attr.AttributeID, true, nil, true)
			if err != nil {
				return err
			}
			*changes = append(*changes, change)
		}
		atts, err := q.GetAttachmentsByDeleteID(ctx, deleteID)
		if err != nil {
			return err
		}
		for _, att := range atts {
			if err := q.HardDeleteAttachment(ctx, att.AttachmentID); err != nil {
				return err
			}
			change, err := s.recordChange(ctx, q, "attachments", att.AttachmentID, true, nil, true)
			if err != nil {
				return err
			}
			*changes = append(*changes, change)
		}
	}
	_, err := q.DeleteUnusedBlobs(ctx)
	return err
}

// EraseDeletedNotesNow erases all soft-deleted notes whose delete IDs have no
// remaining active branch.
func (s *Service) EraseDeletedNotesNow(ctx context.Context) error {
	var changes []*ChangePayload
	err := s.Store.Tx(ctx, func(q *store.Queries) error {
		notes, err := q.ListDeletedNotes(ctx)
		if err != nil {
			return err
		}
		ids := map[string]bool{}
		for _, note := range notes {
			if note.DeleteID != "" {
				ids[note.DeleteID] = true
			}
		}
		deleteIDs := make([]string, 0, len(ids))
		for id := range ids {
			deleteIDs = append(deleteIDs, id)
		}
		return s.eraseNotesTx(ctx, q, deleteIDs, &changes)
	})
	if err != nil {
		return err
	}
	s.publishChanges(changes)
	return nil
}

// DeleteNotesPreview computes which notes would be deleted for the given
// branch IDs, together with relations that would dangle.
func (s *Service) DeleteNotesPreview(ctx context.Context, branchIDs []string, deleteAllClones bool) (map[string]any, error) {
	q := s.Store.Read()
	noteIDsToBeDeleted := map[string]bool{}
	strongBranchCount := map[string]int{}

	var walk func(branch *model.Branch) error
	walk = func(branch *model.Branch) error {
		strongBranchCount[branch.BranchID]++
		note, err := q.GetActiveNote(ctx, branch.NoteID)
		if err != nil {
			return nil
		}
		parents, err := q.GetActiveBranchesByNote(ctx, note.NoteID)
		if err != nil {
			return err
		}
		if deleteAllClones || len(parents) <= strongBranchCount[branch.BranchID] {
			noteIDsToBeDeleted[note.NoteID] = true
			children, err := q.GetActiveBranchesByParent(ctx, note.NoteID)
			if err != nil {
				return err
			}
			for _, child := range children {
				if err := walk(child); err != nil {
					return err
				}
			}
		}
		return nil
	}

	for _, branchID := range branchIDs {
		branch, err := q.GetActiveBranch(ctx, branchID)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if err := walk(branch); err != nil {
			return nil, err
		}
	}

	ids := make([]string, 0, len(noteIDsToBeDeleted))
	for id := range noteIDsToBeDeleted {
		ids = append(ids, id)
	}
	broken := make([]map[string]any, 0)
	if len(ids) > 0 {
		relations, err := q.ListActiveRelationsToNotes(ctx, ids)
		if err != nil {
			return nil, err
		}
		for _, rel := range relations {
			if noteIDsToBeDeleted[rel.NoteID] {
				continue
			}
			broken = append(broken, map[string]any{
				"noteId": rel.NoteID,
				"name":   rel.Name,
				"value":  rel.Value,
			})
		}
	}
	return map[string]any{
		"noteIdsToBeDeleted": ids,
		"brokenRelations":    broken,
	}, nil
}

// DeleteNotes deletes a selection of branches atomically, matching POST
// /api/delete-notes.
func (s *Service) DeleteNotes(ctx context.Context, branchIDs []string, deleteAllClones, eraseNotes bool) error {
	var changes []*ChangePayload
	var deleteIDsToErase []string
	err := s.Store.Tx(ctx, func(q *store.Queries) error {
		for _, branchID := range branchIDs {
			branch, err := q.GetActiveBranch(ctx, branchID)
			if errors.Is(err, store.ErrNotFound) {
				continue
			}
			if err != nil {
				return err
			}
			deleteID := util.RandomString(10)
			if deleteAllClones || eraseNotes {
				note, err := q.GetActiveNote(ctx, branch.NoteID)
				if err != nil {
					continue
				}
				if err := s.deleteNoteTx(ctx, q, note, deleteID, &changes); err != nil {
					return err
				}
			} else {
				if err := s.deleteBranchTx(ctx, q, branch, deleteID, &changes); err != nil {
					return err
				}
			}
			if eraseNotes {
				deleteIDsToErase = append(deleteIDsToErase, deleteID)
			}
		}
		if len(deleteIDsToErase) > 0 {
			return s.eraseNotesTx(ctx, q, deleteIDsToErase, &changes)
		}
		return nil
	})
	if err != nil {
		return err
	}
	s.publishChanges(changes)
	return nil
}
