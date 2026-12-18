package service

import (
	"context"
	"errors"
	"strings"

	"trilium-go/internal/model"
	"trilium-go/internal/store"
	"trilium-go/internal/util"
)

// GetBranchOrThrow returns a branch by ID (deleted or not) or 404.
func (s *Service) GetBranchOrThrow(ctx context.Context, branchID string) (*model.Branch, error) {
	branch, err := s.Store.Read().GetBranch(ctx, branchID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, NotFound("Branch '%s' was not found in becca.", branchID)
	}
	if err != nil {
		return nil, err
	}
	return branch, nil
}

// wouldAddingBranchCreateCycle reports whether placing child under parent
// would introduce a cycle in the note tree.
func (s *Service) wouldAddingBranchCreateCycle(ctx context.Context, q *store.Queries, parentNoteID, childNoteID string) bool {
	if parentNoteID == childNoteID {
		return true
	}
	// Collect the subtree of childNoteID and the ancestors of parentNoteID.
	subtree := map[string]bool{}
	var collect func(id string)
	collect = func(id string) {
		if subtree[id] {
			return
		}
		subtree[id] = true
		children, err := q.GetActiveBranchesByParent(ctx, id)
		if err != nil {
			return
		}
		for _, branch := range children {
			collect(branch.NoteID)
		}
	}
	collect(childNoteID)

	ancestors := map[string]bool{}
	current := parentNoteID
	for current != "" && !ancestors[current] {
		ancestors[current] = true
		parents, err := q.GetActiveBranchesByNote(ctx, current)
		if err != nil || len(parents) == 0 {
			break
		}
		current = parents[0].ParentNoteID
	}
	for id := range ancestors {
		if subtree[id] {
			return true
		}
	}
	return false
}

// validateParentChild mirrors treeService.validateParentChild. It returns nil
// when the move is allowed, or the validation response payload otherwise.
func (s *Service) validateParentChild(ctx context.Context, q *store.Queries, parentNoteID, childNoteID, branchIDToIgnore string) (map[string]any, error) {
	fail := func(branch any, message string) map[string]any {
		return map[string]any{"branch": branch, "success": false, "message": message}
	}
	for _, locked := range []string{"root", "_hidden", "_share", "_lbRoot", "_lbAvailableLaunchers", "_lbVisibleLaunchers"} {
		if childNoteID == locked {
			return fail(nil, "Cannot change this note's location."), nil
		}
	}
	if parentNoteID == "none" {
		return fail(nil, "Cannot move anything into 'none' parent."), nil
	}
	existing, err := q.GetActiveBranchBetween(ctx, childNoteID, parentNoteID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	if existing != nil && existing.BranchID != branchIDToIgnore {
		parent, _ := q.GetActiveNote(ctx, parentNoteID)
		child, _ := q.GetActiveNote(ctx, childNoteID)
		parentTitle, childTitle := "", ""
		if parent != nil {
			parentTitle = parent.Title
		}
		if child != nil {
			childTitle = child.Title
		}
		return fail(BranchPOJO(existing), `Note "`+childTitle+`" note already exists in the "`+parentTitle+`".`), nil
	}
	if s.wouldAddingBranchCreateCycle(ctx, q, parentNoteID, childNoteID) {
		return fail(nil, "Moving/cloning note here would create cycle."), nil
	}
	parent, err := q.GetActiveNote(ctx, parentNoteID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	if parentNoteID != "_lbBookmarks" && parent != nil && parent.Type == "launcher" {
		return fail(nil, "Launcher note cannot have any children."), nil
	}
	return nil, nil
}

// moveBranchToNoteTx moves a branch under targetParentNoteID by cloning the
// branch and soft-deleting the old one.
func (s *Service) moveBranchToNoteTx(ctx context.Context, q *store.Queries, branchToMove *model.Branch, targetParentNoteID, ignoreBranchID string, changes *[]*ChangePayload) (map[string]any, error) {
	if branchToMove.ParentNoteID == targetParentNoteID {
		return map[string]any{"success": true}, nil
	}
	validation, err := s.validateParentChild(ctx, q, targetParentNoteID, branchToMove.NoteID, ignoreBranchID)
	if err != nil {
		return nil, err
	}
	if validation != nil {
		return validation, nil
	}
	maxPos, err := q.MaxNotePosition(ctx, targetParentNoteID)
	if err != nil {
		return nil, err
	}
	newPos := maxPos + 10
	newBranch, err := s.cloneBranchTx(ctx, q, branchToMove, targetParentNoteID, newPos, changes)
	if err != nil {
		return nil, err
	}
	if err := s.softDeleteMovedBranchTx(ctx, q, branchToMove, changes); err != nil {
		return nil, err
	}
	return map[string]any{"success": true, "branch": BranchPOJO(newBranch)}, nil
}

func (s *Service) cloneBranchTx(ctx context.Context, q *store.Queries, source *model.Branch, targetParentNoteID string, position int, changes *[]*ChangePayload) (*model.Branch, error) {
	_, utcNow := util.NowPair()
	var prefix *string
	if source.Prefix != nil {
		p := *source.Prefix
		prefix = &p
	}
	branch := &model.Branch{
		BranchID:        targetParentNoteID + "_" + source.NoteID,
		NoteID:          source.NoteID,
		ParentNoteID:    targetParentNoteID,
		NotePosition:    position,
		Prefix:          prefix,
		IsExpanded:      false,
		UTCDateModified: utcNow,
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

func (s *Service) softDeleteMovedBranchTx(ctx context.Context, q *store.Queries, branch *model.Branch, changes *[]*ChangePayload) error {
	_, utcNow := util.NowPair()
	branch.IsDeleted = true
	branch.DeleteID = util.RandomString(10)
	branch.UTCDateModified = utcNow
	if err := q.UpdateBranch(ctx, branch); err != nil {
		return err
	}
	change, err := s.recordChange(ctx, q, "branches", branch.BranchID, true, BranchPOJO(branch), false)
	if err != nil {
		return err
	}
	*changes = append(*changes, change)
	return nil
}

// MoveBranchesToParent moves each branch in order under parentBranchID's note.
// Validation failures stop the batch and are returned as the response payload.
func (s *Service) MoveBranchesToParent(ctx context.Context, parentBranchID string, branchIDs []string) (map[string]any, error) {
	var result map[string]any
	var changes []*ChangePayload
	err := s.Store.Tx(ctx, func(q *store.Queries) error {
		target, err := q.GetBranch(ctx, parentBranchID)
		if errors.Is(err, store.ErrNotFound) {
			return Validation("Target branch '%s' has not been found", parentBranchID)
		}
		if err != nil {
			return err
		}
		branches := make([]*model.Branch, 0, len(branchIDs))
		for _, branchID := range branchIDs {
			branch, err := q.GetBranch(ctx, branchID)
			if errors.Is(err, store.ErrNotFound) {
				return Validation("Branch '%s' has not been found", branchID)
			}
			if err != nil {
				return err
			}
			branches = append(branches, branch)
		}
		for _, branch := range branches {
			res, err := s.moveBranchToNoteTx(ctx, q, branch, target.NoteID, branch.BranchID, &changes)
			if err != nil {
				return err
			}
			if success, _ := res["success"].(bool); !success {
				result = res
				return nil
			}
			if target.IsExpanded == false {
				target.IsExpanded = true
				_, utcNow := util.NowPair()
				target.UTCDateModified = utcNow
				if err := q.UpdateBranch(ctx, target); err != nil {
					return err
				}
				change, err := s.recordChange(ctx, q, "branches", target.BranchID, true, BranchPOJO(target), false)
				if err != nil {
					return err
				}
				changes = append(changes, change)
			}
		}
		if result == nil {
			result = map[string]any{"success": true}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.publishChanges(changes)
	return result, nil
}

func (s *Service) sortChildNotesIfNeeded(ctx context.Context, q *store.Queries, parentNoteID string, changes *[]*ChangePayload) error {
	sortBy := s.GetNoteLabelValue(ctx, q, parentNoteID, "sortBy")
	if sortBy == "" {
		return nil
	}
	sortDirection := s.GetNoteLabelValue(ctx, q, parentNoteID, "sortDirection")
	foldersFirst := s.GetNoteLabelValue(ctx, q, parentNoteID, "sortFoldersFirst") == "true"
	natural := s.GetNoteLabelValue(ctx, q, parentNoteID, "sortNatural") == "true"
	return s.sortChildrenTx(ctx, q, parentNoteID, sortBy, sortDirection == "desc", foldersFirst, natural, changes)
}

// MoveBranchBeforeNote positions branchID immediately before beforeBranchID in
// its parent.
func (s *Service) MoveBranchBeforeNote(ctx context.Context, branchID, beforeBranchID string) (map[string]any, error) {
	var result map[string]any
	var changes []*ChangePayload
	err := s.Store.Tx(ctx, func(q *store.Queries) error {
		branchToMove, err := q.GetBranch(ctx, branchID)
		if errors.Is(err, store.ErrNotFound) {
			return NotFound("Branch '%s' was not found in becca.", branchID)
		}
		if err != nil {
			return err
		}
		beforeBranch, err := q.GetBranch(ctx, beforeBranchID)
		if errors.Is(err, store.ErrNotFound) {
			return NotFound("Branch '%s' was not found in becca.", beforeBranchID)
		}
		if err != nil {
			return err
		}
		validation, err := s.validateParentChild(ctx, q, beforeBranch.ParentNoteID, branchToMove.NoteID, branchID)
		if err != nil {
			return err
		}
		if validation != nil {
			result = validation
			return nil
		}
		origPos := beforeBranch.NotePosition
		if err := q.ShiftBranchPositionsFrom(ctx, beforeBranch.ParentNoteID, origPos, 10); err != nil {
			return err
		}
		if branchToMove.ParentNoteID == beforeBranch.ParentNoteID {
			branchToMove.NotePosition = origPos
			_, utc := util.NowPair()
			branchToMove.UTCDateModified = utc
			if err := q.UpdateBranch(ctx, branchToMove); err != nil {
				return err
			}
			change, err := s.recordChange(ctx, q, "branches", branchToMove.BranchID, true, BranchPOJO(branchToMove), false)
			if err != nil {
				return err
			}
			changes = append(changes, change)
		} else {
			if _, err := s.cloneBranchTx(ctx, q, branchToMove, beforeBranch.ParentNoteID, origPos, &changes); err != nil {
				return err
			}
			if err := s.softDeleteMovedBranchTx(ctx, q, branchToMove, &changes); err != nil {
				return err
			}
		}
		if err := s.sortChildNotesIfNeeded(ctx, q, beforeBranch.ParentNoteID, &changes); err != nil {
			return err
		}
		result = map[string]any{"success": true}
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.publishChanges(changes)
	return result, nil
}

// MoveBranchAfterNote positions branchID immediately after afterBranchID.
func (s *Service) MoveBranchAfterNote(ctx context.Context, branchID, afterBranchID string) (map[string]any, error) {
	var result map[string]any
	var changes []*ChangePayload
	err := s.Store.Tx(ctx, func(q *store.Queries) error {
		branchToMove, err := q.GetBranch(ctx, branchID)
		if errors.Is(err, store.ErrNotFound) {
			return NotFound("Branch '%s' was not found in becca.", branchID)
		}
		if err != nil {
			return err
		}
		afterBranch, err := q.GetBranch(ctx, afterBranchID)
		if errors.Is(err, store.ErrNotFound) {
			return NotFound("Branch '%s' was not found in becca.", afterBranchID)
		}
		if err != nil {
			return err
		}
		validation, err := s.validateParentChild(ctx, q, afterBranch.ParentNoteID, branchToMove.NoteID, branchID)
		if err != nil {
			return err
		}
		if validation != nil {
			result = validation
			return nil
		}
		origPos := afterBranch.NotePosition
		if err := q.ShiftBranchPositionsGreaterThan(ctx, afterBranch.ParentNoteID, origPos, 10); err != nil {
			return err
		}
		movedPos := origPos + 10
		if branchToMove.ParentNoteID == afterBranch.ParentNoteID {
			branchToMove.NotePosition = movedPos
			_, utc := util.NowPair()
			branchToMove.UTCDateModified = utc
			if err := q.UpdateBranch(ctx, branchToMove); err != nil {
				return err
			}
			change, err := s.recordChange(ctx, q, "branches", branchToMove.BranchID, true, BranchPOJO(branchToMove), false)
			if err != nil {
				return err
			}
			changes = append(changes, change)
		} else {
			if _, err := s.cloneBranchTx(ctx, q, branchToMove, afterBranch.ParentNoteID, movedPos, &changes); err != nil {
				return err
			}
			if err := s.softDeleteMovedBranchTx(ctx, q, branchToMove, &changes); err != nil {
				return err
			}
		}
		if err := s.sortChildNotesIfNeeded(ctx, q, afterBranch.ParentNoteID, &changes); err != nil {
			return err
		}
		result = map[string]any{"success": true}
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.publishChanges(changes)
	return result, nil
}

// SetExpanded toggles a branch's expanded state without broadcasting.
func (s *Service) SetExpanded(ctx context.Context, branchID string, expanded bool) error {
	if branchID == "none_root" {
		return nil
	}
	return s.Store.Read().SetBranchExpanded(ctx, branchID, expanded)
}

// SetExpandedForSubtree sets the expanded state of a branch subtree and
// returns the branch IDs that changed.
func (s *Service) SetExpandedForSubtree(ctx context.Context, branchID string, expanded bool) ([]string, error) {
	q := s.Store.Read()
	start, err := q.GetBranch(ctx, branchID)
	if errors.Is(err, store.ErrNotFound) {
		return []string{}, nil
	}
	if err != nil {
		return nil, err
	}
	visited := map[string]bool{}
	pending := []*model.Branch{start}
	changed := []string{}
	for len(pending) > 0 {
		branch := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		hasChildren, err := q.HasActiveChildBranches(ctx, branch.NoteID)
		if err != nil {
			return nil, err
		}
		isFolder := hasChildren && s.GetNoteLabelValue(ctx, q, branch.NoteID, "subtreeHidden") != "true"
		if expanded && !isFolder {
			continue
		}
		if branch.BranchID != "none_root" && branch.IsExpanded != expanded {
			changed = append(changed, branch.BranchID)
		}
		if !visited[branch.NoteID] {
			visited[branch.NoteID] = true
			children, err := q.GetActiveBranchesByParent(ctx, branch.NoteID)
			if err != nil {
				return nil, err
			}
			pending = append(pending, children...)
		}
	}
	var changes []*ChangePayload
	err = s.Store.Tx(ctx, func(tx *store.Queries) error {
		_, utc := util.NowPair()
		for _, id := range changed {
			branch, err := tx.GetBranch(ctx, id)
			if err != nil {
				continue
			}
			branch.IsExpanded = expanded
			branch.UTCDateModified = utc
			if err := tx.UpdateBranch(ctx, branch); err != nil {
				return err
			}
			// Expanded state is not synced in the original backend; skip change records.
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.publishChanges(changes)
	return changed, nil
}

// DeleteBranch soft-deletes a branch (deleting its note when it was the last
// branch) and optionally erases it immediately. It returns whether the note was
// deleted.
func (s *Service) DeleteBranch(ctx context.Context, branchID string, last, eraseNotes bool) (bool, error) {
	var noteDeleted bool
	var changes []*ChangePayload
	err := s.Store.Tx(ctx, func(q *store.Queries) error {
		branch, err := q.GetBranch(ctx, branchID)
		if errors.Is(err, store.ErrNotFound) {
			return NotFound("Branch '%s' was not found in becca.", branchID)
		}
		if err != nil {
			return err
		}
		if branch.NoteID == "root" {
			return Validation("Can't delete root branch/note.")
		}
		deleteID := util.RandomString(10)
		if eraseNotes {
			note, err := q.GetActiveNote(ctx, branch.NoteID)
			if errors.Is(err, store.ErrNotFound) {
				return NotFound("Note '%s' doesn't exist.", branch.NoteID)
			}
			if err != nil {
				return err
			}
			if err := s.deleteNoteTx(ctx, q, note, deleteID, &changes); err != nil {
				return err
			}
			noteDeleted = true
			if last {
				if err := s.eraseNotesTx(ctx, q, []string{deleteID}, &changes); err != nil {
					return err
				}
			}
			return nil
		}
		parentBranches, err := q.GetActiveBranchesByNote(ctx, branch.NoteID)
		if err != nil {
			return err
		}
		willDeleteNote := len(parentBranches) == 1
		if err := s.deleteBranchTx(ctx, q, branch, deleteID, &changes); err != nil {
			return err
		}
		noteDeleted = willDeleteNote
		if last && willDeleteNote {
			if err := s.eraseNotesTx(ctx, q, []string{deleteID}, &changes); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return false, err
	}
	s.publishChanges(changes)
	return noteDeleted, nil
}

func normalizePrefix(prefix *string) *string {
	if prefix == nil {
		return nil
	}
	if strings.TrimSpace(*prefix) == "" {
		return nil
	}
	trimmed := strings.TrimSpace(*prefix)
	return &trimmed
}

// SetPrefix updates a branch prefix.
func (s *Service) SetPrefix(ctx context.Context, branchID string, prefix *string) error {
	normalized := normalizePrefix(prefix)
	var changes []*ChangePayload
	err := s.Store.Tx(ctx, func(q *store.Queries) error {
		branch, err := q.GetBranch(ctx, branchID)
		if errors.Is(err, store.ErrNotFound) {
			return NotFound("Branch '%s' was not found in becca.", branchID)
		}
		if err != nil {
			return err
		}
		_, utc := util.NowPair()
		branch.Prefix = normalized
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
		return err
	}
	s.publishChanges(changes)
	return nil
}

// SetPrefixBatch updates the prefix of several branches and returns how many
// were updated.
func (s *Service) SetPrefixBatch(ctx context.Context, branchIDs []string, prefix *string) (int, error) {
	normalized := normalizePrefix(prefix)
	count := 0
	var changes []*ChangePayload
	err := s.Store.Tx(ctx, func(q *store.Queries) error {
		_, utc := util.NowPair()
		for _, branchID := range branchIDs {
			branch, err := q.GetBranch(ctx, branchID)
			if errors.Is(err, store.ErrNotFound) {
				continue
			}
			if err != nil {
				return err
			}
			branch.Prefix = normalized
			branch.UTCDateModified = utc
			if err := q.UpdateBranch(ctx, branch); err != nil {
				return err
			}
			change, err := s.recordChange(ctx, q, "branches", branch.BranchID, true, BranchPOJO(branch), false)
			if err != nil {
				return err
			}
			changes = append(changes, change)
			count++
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	s.publishChanges(changes)
	return count, nil
}
