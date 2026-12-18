package store

import (
	"context"
	"database/sql"
	"fmt"

	"trilium-go/internal/model"
)

const branchColumns = `branchId, noteId, parentNoteId, notePosition, prefix, isExpanded, isDeleted, deleteId, utcDateModified`

func scanBranch(scanner interface{ Scan(...any) error }) (*model.Branch, error) {
	var (
		branch     model.Branch
		prefix     sql.NullString
		isExpanded int
		isDeleted  int
		deleteID   sql.NullString
	)
	err := scanner.Scan(
		&branch.BranchID, &branch.NoteID, &branch.ParentNoteID, &branch.NotePosition,
		&prefix, &isExpanded, &isDeleted, &deleteID, &branch.UTCDateModified,
	)
	if err != nil {
		return nil, err
	}
	branch.Prefix = nullStringPtr(prefix)
	branch.IsExpanded = isExpanded != 0
	branch.IsDeleted = isDeleted != 0
	branch.DeleteID = deleteID.String
	return &branch, nil
}

func nullStringPtr(value sql.NullString) *string {
	if !value.Valid {
		return nil
	}
	text := value.String
	return &text
}

// GetBranch returns a branch by ID, deleted or not.
func (qs *Queries) GetBranch(ctx context.Context, branchID string) (*model.Branch, error) {
	row := qs.q.QueryRowContext(ctx, `SELECT `+branchColumns+` FROM branches WHERE branchId = ?`, branchID)
	branch, err := scanBranch(row)
	if err != nil {
		if isNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("get branch: %w", err)
	}
	return branch, nil
}

// GetActiveBranch returns a non-deleted branch or ErrNotFound.
func (qs *Queries) GetActiveBranch(ctx context.Context, branchID string) (*model.Branch, error) {
	branch, err := qs.GetBranch(ctx, branchID)
	if err != nil {
		return nil, err
	}
	if branch.IsDeleted {
		return nil, ErrNotFound
	}
	return branch, nil
}

// GetActiveBranchBetween returns the active branch linking child to parent.
func (qs *Queries) GetActiveBranchBetween(ctx context.Context, noteID, parentNoteID string) (*model.Branch, error) {
	row := qs.q.QueryRowContext(ctx, `SELECT `+branchColumns+` FROM branches
		WHERE noteId = ? AND parentNoteId = ? AND isDeleted = 0 LIMIT 1`, noteID, parentNoteID)
	branch, err := scanBranch(row)
	if err != nil {
		if isNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("get branch between: %w", err)
	}
	return branch, nil
}

// GetActiveBranchesByParent returns the active children branches of a note,
// ordered by position.
func (qs *Queries) GetActiveBranchesByParent(ctx context.Context, parentNoteID string) ([]*model.Branch, error) {
	rows, err := qs.q.QueryContext(ctx, `SELECT `+branchColumns+` FROM branches
		WHERE parentNoteId = ? AND isDeleted = 0 ORDER BY notePosition, branchId`, parentNoteID)
	if err != nil {
		return nil, fmt.Errorf("get child branches: %w", err)
	}
	defer rows.Close()
	return collectBranches(rows)
}

// GetActiveBranchesByNote returns the active parent branches of a note.
func (qs *Queries) GetActiveBranchesByNote(ctx context.Context, noteID string) ([]*model.Branch, error) {
	rows, err := qs.q.QueryContext(ctx, `SELECT `+branchColumns+` FROM branches
		WHERE noteId = ? AND isDeleted = 0 ORDER BY notePosition, branchId`, noteID)
	if err != nil {
		return nil, fmt.Errorf("get parent branches: %w", err)
	}
	defer rows.Close()
	return collectBranches(rows)
}

// GetActiveBranches returns every active branch. Used by tree and diagnostics.
func (qs *Queries) GetActiveBranches(ctx context.Context) ([]*model.Branch, error) {
	rows, err := qs.q.QueryContext(ctx, `SELECT `+branchColumns+` FROM branches WHERE isDeleted = 0`)
	if err != nil {
		return nil, fmt.Errorf("get active branches: %w", err)
	}
	defer rows.Close()
	return collectBranches(rows)
}

// GetBranchesByDeleteID returns soft-deleted branches sharing a delete ID.
func (qs *Queries) GetBranchesByDeleteID(ctx context.Context, deleteID string) ([]*model.Branch, error) {
	rows, err := qs.q.QueryContext(ctx, `SELECT `+branchColumns+` FROM branches WHERE isDeleted = 1 AND deleteId = ?`, deleteID)
	if err != nil {
		return nil, fmt.Errorf("get branches by deleteId: %w", err)
	}
	defer rows.Close()
	return collectBranches(rows)
}

func collectBranches(rows *sql.Rows) ([]*model.Branch, error) {
	var branches []*model.Branch
	for rows.Next() {
		branch, err := scanBranch(rows)
		if err != nil {
			return nil, fmt.Errorf("scan branch: %w", err)
		}
		branches = append(branches, branch)
	}
	return branches, rows.Err()
}

// MaxNotePosition returns the highest notePosition of the active children of a
// parent, or 0 when there are none.
func (qs *Queries) MaxNotePosition(ctx context.Context, parentNoteID string) (int, error) {
	var max sql.NullInt64
	err := qs.q.QueryRowContext(ctx, `SELECT MAX(notePosition) FROM branches WHERE parentNoteId = ? AND isDeleted = 0`, parentNoteID).Scan(&max)
	if err != nil {
		return 0, fmt.Errorf("max note position: %w", err)
	}
	return int(max.Int64), nil
}

// InsertBranch inserts a new branch row.
func (qs *Queries) InsertBranch(ctx context.Context, branch *model.Branch) error {
	_, err := qs.q.ExecContext(ctx, `
		INSERT INTO branches (branchId, noteId, parentNoteId, notePosition, prefix, isExpanded, isDeleted, deleteId, utcDateModified)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		branch.BranchID, branch.NoteID, branch.ParentNoteID, branch.NotePosition,
		prefixValue(branch.Prefix), boolInt(branch.IsExpanded), boolInt(branch.IsDeleted),
		nullable(branch.DeleteID), branch.UTCDateModified,
	)
	if err != nil {
		return fmt.Errorf("insert branch: %w", err)
	}
	return nil
}

// UpdateBranch updates the mutable branch columns.
func (qs *Queries) UpdateBranch(ctx context.Context, branch *model.Branch) error {
	result, err := qs.q.ExecContext(ctx, `
		UPDATE branches SET noteId = ?, parentNoteId = ?, notePosition = ?, prefix = ?, isExpanded = ?, isDeleted = ?, deleteId = ?, utcDateModified = ?
		WHERE branchId = ?`,
		branch.NoteID, branch.ParentNoteID, branch.NotePosition, prefixValue(branch.Prefix),
		boolInt(branch.IsExpanded), boolInt(branch.IsDeleted), nullable(branch.DeleteID),
		branch.UTCDateModified, branch.BranchID,
	)
	if err != nil {
		return fmt.Errorf("update branch: %w", err)
	}
	affected, _ := result.RowsAffected()
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

// HardDeleteBranch removes a branch row permanently.
func (qs *Queries) HardDeleteBranch(ctx context.Context, branchID string) error {
	_, err := qs.q.ExecContext(ctx, `DELETE FROM branches WHERE branchId = ?`, branchID)
	if err != nil {
		return fmt.Errorf("hard delete branch: %w", err)
	}
	return nil
}

// RestoreBranchesByDeleteID clears the deleted flag of branches with deleteId.
func (qs *Queries) RestoreBranchesByDeleteID(ctx context.Context, deleteID, utcNow string) ([]*model.Branch, error) {
	branches, err := qs.GetBranchesByDeleteID(ctx, deleteID)
	if err != nil {
		return nil, err
	}
	for _, branch := range branches {
		branch.IsDeleted = false
		branch.DeleteID = ""
		branch.UTCDateModified = utcNow
		if err := qs.UpdateBranch(ctx, branch); err != nil {
			return nil, err
		}
	}
	return branches, nil
}

// HardDeleteBranchesByDeleteID removes branches sharing a delete ID.
func (qs *Queries) HardDeleteBranchesByDeleteID(ctx context.Context, deleteID string) error {
	_, err := qs.q.ExecContext(ctx, `DELETE FROM branches WHERE deleteId = ?`, deleteID)
	if err != nil {
		return fmt.Errorf("hard delete branches by deleteId: %w", err)
	}
	return nil
}

// HardDeleteBranchesByNote removes every branch of a note.
func (qs *Queries) HardDeleteBranchesByNote(ctx context.Context, noteID string) error {
	_, err := qs.q.ExecContext(ctx, `DELETE FROM branches WHERE noteId = ? OR parentNoteId = ?`, noteID, noteID)
	if err != nil {
		return fmt.Errorf("hard delete branches by note: %w", err)
	}
	return nil
}

func prefixValue(prefix *string) any {
	if prefix == nil {
		return nil
	}
	if *prefix == "" {
		return ""
	}
	return *prefix
}

// ShiftBranchPositionsFrom moves every active child of parentNoteID at or after
// fromPosition by delta.
func (qs *Queries) ShiftBranchPositionsFrom(ctx context.Context, parentNoteID string, fromPosition, delta int) error {
	_, err := qs.q.ExecContext(ctx, `
		UPDATE branches SET notePosition = notePosition + ?
		WHERE parentNoteId = ? AND isDeleted = 0 AND notePosition >= ?`,
		delta, parentNoteID, fromPosition)
	if err != nil {
		return fmt.Errorf("shift branch positions: %w", err)
	}
	return nil
}

// ShiftBranchPositionsGreaterThan moves every active child of parentNoteID
// strictly after afterPosition by delta.
func (qs *Queries) ShiftBranchPositionsGreaterThan(ctx context.Context, parentNoteID string, afterPosition, delta int) error {
	_, err := qs.q.ExecContext(ctx, `
		UPDATE branches SET notePosition = notePosition + ?
		WHERE parentNoteId = ? AND isDeleted = 0 AND notePosition > ?`,
		delta, parentNoteID, afterPosition)
	if err != nil {
		return fmt.Errorf("shift branch positions: %w", err)
	}
	return nil
}

// SetBranchExpanded updates the expanded flag of one branch.
func (qs *Queries) SetBranchExpanded(ctx context.Context, branchID string, expanded bool) error {
	_, err := qs.q.ExecContext(ctx, `UPDATE branches SET isExpanded = ? WHERE branchId = ?`, boolInt(expanded), branchID)
	if err != nil {
		return fmt.Errorf("set branch expanded: %w", err)
	}
	return nil
}

// GetActiveBranchIDsAndNotes returns every active branch, used for descendant
// walks and checks.
func (qs *Queries) HasActiveChildBranches(ctx context.Context, parentNoteID string) (bool, error) {
	var count int
	err := qs.q.QueryRowContext(ctx, `SELECT COUNT(*) FROM branches WHERE parentNoteId = ? AND isDeleted = 0`, parentNoteID).Scan(&count)
	return count > 0, err
}
