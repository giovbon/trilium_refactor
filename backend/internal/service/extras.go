package service

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"

	"trilium-go/internal/model"
	"trilium-go/internal/store"
	"trilium-go/internal/util"
)

// AddRecentNote records the latest path a note was visited at.
func (s *Service) AddRecentNote(ctx context.Context, noteID, notePath string) error {
	if noteID == "" || notePath == "" {
		return Validation("Missing noteId or notePath.")
	}
	if _, err := s.GetNoteOrThrow(ctx, noteID); err != nil {
		return err
	}
	_, utc := util.NowPair()
	return s.Store.Tx(ctx, func(q *store.Queries) error {
		if err := q.UpsertRecentNote(ctx, noteID, notePath, utc); err != nil {
			return err
		}
		cutoff := util.UTCFormat(time.Now().Add(-24 * time.Hour))
		return q.DeleteRecentNotesBefore(ctx, cutoff)
	})
}

// GetRecentNotes lists recent notes ordered newest first.
func (s *Service) GetRecentNotes(ctx context.Context, limit int) ([]*model.RecentNote, error) {
	return s.Store.Read().ListRecentNotes(ctx, limit)
}

// GetNoteSize returns the total blob bytes attached to a note, its attachments and revisions.
func (s *Service) GetNoteSize(ctx context.Context, noteID string) (int64, error) {
	if _, err := s.GetNoteOrThrow(ctx, noteID); err != nil {
		return 0, err
	}
	var total int64
	row := s.Store.DB().QueryRowContext(ctx, `
		SELECT COALESCE(SUM(LENGTH(content)), 0)
		FROM blobs
		WHERE blobId IN (
			SELECT blobId FROM notes WHERE noteId = ? AND isDeleted = 0 AND blobId IS NOT NULL
			UNION SELECT blobId FROM attachments WHERE ownerId = ? AND isDeleted = 0 AND blobId IS NOT NULL
			UNION SELECT blobId FROM revisions WHERE noteId = ? AND blobId IS NOT NULL
		)`, noteID, noteID, noteID)
	if err := row.Scan(&total); err != nil {
		return 0, err
	}
	return total, nil
}

// subtreeNoteIDs returns noteID plus all active descendants.
func (s *Service) subtreeNoteIDs(ctx context.Context, noteID string) []string {
	seen := map[string]bool{}
	var result []string
	var walk func(id string)
	walk = func(id string) {
		if seen[id] {
			return
		}
		seen[id] = true
		result = append(result, id)
		children, err := s.Store.Read().GetActiveBranchesByParent(ctx, id)
		if err != nil {
			return
		}
		for _, child := range children {
			walk(child.NoteID)
		}
	}
	walk(noteID)
	return result
}

// GetSubtreeSize sums blob lengths for a note and its descendants.
func (s *Service) GetSubtreeSize(ctx context.Context, noteID string) (int64, int, error) {
	if _, err := s.GetNoteOrThrow(ctx, noteID); err != nil {
		return 0, 0, err
	}
	ids := s.subtreeNoteIDs(ctx, noteID)
	var total int64
	if len(ids) > 0 {
		placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
		args := make([]any, 0, len(ids)*3)
		for _, id := range ids {
			args = append(args, id)
		}
		args = append(args, args...)
		args = append(args, args[:len(ids)]...)
		charArgs := make([]any, 0, len(args))
		charArgs = append(charArgs, args...)
		row := s.Store.DB().QueryRowContext(ctx, `
			SELECT COALESCE(SUM(LENGTH(content)), 0) FROM blobs WHERE blobId IN (
				SELECT blobId FROM notes WHERE noteId IN (`+placeholders+`) AND isDeleted = 0 AND blobId IS NOT NULL
				UNION SELECT blobId FROM attachments WHERE ownerId IN (`+placeholders+`) AND isDeleted = 0 AND blobId IS NOT NULL
				UNION SELECT blobId FROM revisions WHERE noteId IN (`+placeholders+`) AND blobId IS NOT NULL
			)`, charArgs...)
		if err := row.Scan(&total); err != nil {
			return 0, 0, err
		}
	}
	return total, len(ids), nil
}

// GetDeletedNoteMetadata returns metadata for a soft-deleted note.
func (s *Service) GetDeletedNoteMetadata(ctx context.Context, noteID string) (map[string]any, error) {
	note, err := s.Store.Read().GetNote(ctx, noteID)
	if errors.Is(err, store.ErrNotFound) || (err == nil && !note.IsDeleted) {
		return nil, NotFound("Deleted note '%s' was not found.", noteID)
	}
	if err != nil {
		return nil, err
	}
	if note.BlobID == "" || note.Type == "" {
		return nil, NotFound("Deleted note '%s' was not found.", noteID)
	}
	title := note.Title
	if note.IsProtected {
		title = "[protected]"
	}
	return map[string]any{
		"noteId": note.NoteID, "title": title, "type": note.Type, "mime": note.Mime,
		"blobId": note.BlobID, "isProtected": note.IsProtected,
	}, nil
}

// GetDeletedNoteBlob returns the blob POJO of a soft-deleted note.
func (s *Service) GetDeletedNoteBlob(ctx context.Context, noteID string) (*model.BlobPojo, error) {
	q := s.Store.Read()
	note, err := q.GetNote(ctx, noteID)
	if errors.Is(err, store.ErrNotFound) || (err == nil && (!note.IsDeleted || note.BlobID == "")) {
		return nil, NotFound("Deleted note '%s' was not found.", noteID)
	}
	if err != nil {
		return nil, err
	}
	blob, err := q.GetBlob(ctx, note.BlobID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, NotFound("Deleted note '%s' was not found.", noteID)
	}
	if err != nil {
		return nil, err
	}
	pojo := &model.BlobPojo{
		BlobID: blob.BlobID, ContentLength: blob.ContentLength,
		TextRepresentation: blob.TextRepresentation, DateModified: blob.DateModified,
		UTCDateModified: blob.UTCDateModified,
	}
	if util.IsStringContent(note.Type, note.Mime) {
		pojo.Content = string(blob.Content)
	}
	return pojo, nil
}

// GetRecentChanges returns creation, modification, deletion and revision events.
func (s *Service) GetRecentChanges(ctx context.Context, ancestorNoteID string, deletedOnly bool) ([]map[string]any, error) {
	type entry struct {
		row    map[string]any
		utc    string
		noteID string
	}
	var entries []entry
	q := s.Store.Read()

	noteRows, err := q.ListAllNotes(ctx)
	if err != nil {
		return nil, err
	}
	inSubtree := func(noteID string) bool {
		if ancestorNoteID == "root" || ancestorNoteID == "" {
			return true
		}
		return s.IsNoteInSubtree(ctx, noteID, ancestorNoteID)
	}
	for _, note := range noteRows {
		if deletedOnly && !note.IsDeleted {
			continue
		}
		if !note.IsDeleted && !inSubtree(note.NoteID) {
			continue
		}
		title := note.Title
		if note.IsProtected {
			title = "[protected]"
		}
		makeRow := func(eventTitle, date, utc string) map[string]any {
			row := map[string]any{
				"noteId": note.NoteID, "current_isDeleted": note.IsDeleted,
				"current_deleteId": note.DeleteID, "current_title": title,
				"current_isProtected": note.IsProtected, "title": eventTitle,
				"utcDate": utc, "date": date,
			}
			if note.IsDeleted {
				row["canBeUndeleted"] = true
			}
			return row
		}
		if deletedOnly {
			entries = append(entries, entry{row: makeRow(title, note.DateModified, note.UTCDateModified), utc: note.UTCDateModified, noteID: note.NoteID})
		} else {
			entries = append(entries, entry{row: makeRow(title, note.DateCreated, note.UTCDateCreated), utc: note.UTCDateCreated, noteID: note.NoteID})
			if note.IsDeleted {
				entries = append(entries, entry{row: makeRow(title, note.DateModified, note.UTCDateModified), utc: note.UTCDateModified, noteID: note.NoteID})
			}
		}
	}
	if !deletedOnly {
		qtx := s.Store.Read()
		for _, note := range noteRows {
			revs, err := qtx.ListRevisionsByNote(ctx, note.NoteID)
			if err != nil {
				return nil, err
			}
			for _, rev := range revs {
				if !inSubtree(note.NoteID) {
					continue
				}
				title := rev.Title
				if rev.IsProtected {
					title = "[protected]"
				}
				entries = append(entries, entry{
					row: map[string]any{
						"noteId": note.NoteID, "current_isDeleted": note.IsDeleted,
						"current_deleteId": note.DeleteID, "current_title": note.Title,
						"current_isProtected": note.IsProtected, "title": title,
						"utcDate": rev.UTCDateCreated, "date": rev.DateCreated,
					},
					utc: rev.UTCDateCreated, noteID: note.NoteID,
				})
			}
		}
	}
	sort.SliceStable(entries, func(i, j int) bool { return entries[i].utc > entries[j].utc })
	if len(entries) > 500 {
		entries = entries[:500]
	}
	out := make([]map[string]any, 0, len(entries))
	for _, e := range entries {
		out = append(out, e.row)
	}
	return out, nil
}

// GetRecentlyChangedNoteIDs returns live notes under ancestor ordered by modification time.
func (s *Service) GetRecentlyChangedNoteIDs(ctx context.Context, ancestorNoteID string, limit int) ([]string, error) {
	if limit <= 0 {
		return nil, Validation("'limit' must be a positive integer.")
	}
	notes, err := s.Store.Read().ListActiveNotes(ctx)
	if err != nil {
		return nil, err
	}
	sort.SliceStable(notes, func(i, j int) bool { return notes[i].UTCDateModified > notes[j].UTCDateModified })
	ids := make([]string, 0, limit)
	for _, note := range notes {
		if ancestorNoteID == "root" && strings.HasPrefix(note.NoteID, "_") {
			continue
		}
		if !s.IsNoteInSubtree(ctx, note.NoteID, ancestorNoteID) {
			continue
		}
		ids = append(ids, note.NoteID)
		if len(ids) >= limit {
			break
		}
	}
	return ids, nil
}

func (s *Service) cloneNoteToParentTx(ctx context.Context, q *store.Queries, noteID, parentNoteID string, position int, prefix *string, changes *[]*ChangePayload) (*model.Branch, error) {
	if _, err := q.GetActiveNote(ctx, parentNoteID); errors.Is(err, store.ErrNotFound) {
		return nil, NotFound("Parent note '%s' was not found.", parentNoteID)
	} else if err != nil {
		return nil, err
	}
	if _, err := q.GetActiveNote(ctx, noteID); errors.Is(err, store.ErrNotFound) {
		return nil, NotFound("Note '%s' was not found.", noteID)
	} else if err != nil {
		return nil, err
	}
	if _, err := q.GetActiveBranchBetween(ctx, noteID, parentNoteID); err == nil {
		return nil, Validation("Note '%s' is already in parent '%s'.", noteID, parentNoteID)
	}
	if position == 0 {
		maxPos, err := q.MaxNotePosition(ctx, parentNoteID)
		if err != nil {
			return nil, err
		}
		position = maxPos + 10
	}
	_, utc := util.NowPair()
	branch := &model.Branch{
		BranchID: parentNoteID + "_" + noteID, NoteID: noteID, ParentNoteID: parentNoteID,
		NotePosition: position, Prefix: prefix, UTCDateModified: utc,
	}
	if err := q.InsertBranch(ctx, branch); err != nil {
		return nil, err
	}
	change, err := s.recordChange(ctx, q, "branches", branch.BranchID, true, BranchPOJO(branch), false)
	if err != nil {
		return nil, err
	}
	*changes = append(*changes, change)
	return branch, nil
}

// CloneNoteToParent clones noteID under parentNoteID.
func (s *Service) CloneNoteToParent(ctx context.Context, noteID, parentNoteID string, prefix *string) (map[string]any, error) {
	var result map[string]any
	var changes []*ChangePayload
	err := s.Store.Tx(ctx, func(q *store.Queries) error {
		branch, err := s.cloneNoteToParentTx(ctx, q, noteID, parentNoteID, 0, prefix, &changes)
		if err != nil {
			return err
		}
		result = map[string]any{"branch": BranchPOJO(branch), "success": true}
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.publishChanges(changes)
	return result, nil
}

// CloneNoteToBranch clones noteID under the parent note of parentBranchID.
func (s *Service) CloneNoteToBranch(ctx context.Context, noteID, parentBranchID string, prefix *string) (map[string]any, error) {
	parentBranch, err := s.Store.Read().GetActiveBranch(ctx, parentBranchID)
	if err != nil {
		return nil, NotFound("Branch '%s' was not found.", parentBranchID)
	}
	return s.CloneNoteToParent(ctx, noteID, parentBranch.ParentNoteID, prefix)
}

// CloneNoteAdjacent clones noteID next to targetBranchID (before or after it).
func (s *Service) CloneNoteAdjacent(ctx context.Context, noteID, targetBranchID string, after bool, prefix *string) (map[string]any, error) {
	var result map[string]any
	var changes []*ChangePayload
	err := s.Store.Tx(ctx, func(q *store.Queries) error {
		target, err := q.GetActiveBranch(ctx, targetBranchID)
		if err != nil {
			return NotFound("Branch '%s' was not found.", targetBranchID)
		}
		pos := target.NotePosition
		if after {
			if err := q.ShiftBranchPositionsGreaterThan(ctx, target.ParentNoteID, pos, 10); err != nil {
				return err
			}
			pos += 10
		} else {
			if err := q.ShiftBranchPositionsFrom(ctx, target.ParentNoteID, pos, 10); err != nil {
				return err
			}
		}
		branch, err := s.cloneNoteToParentTx(ctx, q, noteID, target.ParentNoteID, pos, prefix, &changes)
		if err != nil {
			return err
		}
		result = map[string]any{"branch": BranchPOJO(branch), "success": true}
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.publishChanges(changes)
	return result, nil
}

// ToggleNoteInParent adds or removes the clone branch between noteID and parentNoteID.
func (s *Service) ToggleNoteInParent(ctx context.Context, present bool, noteID, parentNoteID string) (map[string]any, error) {
	if present {
		return s.CloneNoteToParent(ctx, noteID, parentNoteID, nil)
	}
	branch, err := s.Store.Read().GetActiveBranchBetween(ctx, noteID, parentNoteID)
	if errors.Is(err, store.ErrNotFound) {
		return map[string]any{"success": true}, nil
	}
	if err != nil {
		return nil, err
	}
	var changes []*ChangePayload
	err = s.Store.Tx(ctx, func(q *store.Queries) error {
		_, utc := util.NowPair()
		branch.IsDeleted = true
		branch.DeleteID = util.RandomString(10)
		branch.UTCDateModified = utc
		if err := q.UpdateBranch(ctx, branch); err != nil {
			return err
		}
		change, err := s.recordChange(ctx, q, "branches", branch.BranchID, true, BranchPOJO(branch), false)
		if err != nil {
			return err
		}
		changes = append(changes, change)
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.publishChanges(changes)
	return map[string]any{"success": true}, nil
}

// GetNotesWithLabel returns notes carrying an active label, used for theme/font lists.
func (s *Service) GetNotesWithLabel(ctx context.Context, name string) ([]*model.Note, error) {
	ids, err := s.Store.Read().GetNotesWithLabel(ctx, name)
	if err != nil {
		return nil, err
	}
	notes := make([]*model.Note, 0, len(ids))
	for _, id := range ids {
		note, err := s.Store.Read().GetActiveNote(ctx, id)
		if err == nil {
			notes = append(notes, note)
		}
	}
	return notes, nil
}
