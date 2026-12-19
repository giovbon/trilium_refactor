package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"trilium-go/internal/model"
)

const entityChangeColumns = `id, entityName, entityId, hash, isErased, changeId, componentId,
	instanceId, isSynced, utcDateChanged`

func scanEntityChange(scanner interface{ Scan(...any) error }) (*model.EntityChange, error) {
	var (
		change   model.EntityChange
		isErased int
		isSynced int
	)
	err := scanner.Scan(
		&change.ID, &change.EntityName, &change.EntityID, &change.Hash, &isErased,
		&change.ChangeID, &change.ComponentID, &change.InstanceID, &isSynced,
		&change.UTCDateChanged,
	)
	if err != nil {
		return nil, err
	}
	change.IsErased = isErased != 0
	change.IsSynced = isSynced != 0
	return &change, nil
}

// InsertEntityChange appends one row to the change log and returns its ID.
func (qs *Queries) InsertEntityChange(ctx context.Context, change *model.EntityChange) (int64, error) {
	res, err := qs.q.ExecContext(ctx, `
		INSERT OR REPLACE INTO entity_changes (entityName, entityId, hash, isErased, changeId, componentId,
			instanceId, isSynced, utcDateChanged)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		change.EntityName, change.EntityID, change.Hash, boolInt(change.IsErased),
		change.ChangeID, change.ComponentID, change.InstanceID, boolInt(change.IsSynced),
		change.UTCDateChanged,
	)
	if err != nil {
		return 0, fmt.Errorf("insert entity change: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("entity change id: %w", err)
	}
	change.ID = id
	return id, nil
}

// GetEntityChange returns one change row.
func (qs *Queries) GetEntityChange(ctx context.Context, id int64) (*model.EntityChange, error) {
	row := qs.q.QueryRowContext(ctx, `SELECT `+entityChangeColumns+` FROM entity_changes WHERE id = ?`, id)
	change, err := scanEntityChange(row)
	if err != nil {
		if isNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("get entity change: %w", err)
	}
	return change, nil
}

// ListEntityChangesByIDs returns change rows for the given IDs.
func (qs *Queries) ListEntityChangesByIDs(ctx context.Context, ids []int64) ([]*model.EntityChange, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	placeholders := make([]string, len(ids))
	args := make([]any, len(ids))
	for i, id := range ids {
		placeholders[i] = "?"
		args[i] = id
	}
	rows, err := qs.q.QueryContext(ctx,
		`SELECT `+entityChangeColumns+` FROM entity_changes WHERE id IN (`+strings.Join(placeholders, ",")+`)`, args...)
	if err != nil {
		return nil, fmt.Errorf("list entity changes: %w", err)
	}
	defer rows.Close()
	var result []*model.EntityChange
	for rows.Next() {
		change, err := scanEntityChange(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, change)
	}
	return result, rows.Err()
}

// MaxEntityChangeID returns the highest change ID (0 when empty).
func (qs *Queries) MaxEntityChangeID(ctx context.Context) (int64, error) {
	var max sql.NullInt64
	if err := qs.q.QueryRowContext(ctx, `SELECT MAX(id) FROM entity_changes`).Scan(&max); err != nil {
		return 0, err
	}
	return max.Int64, nil
}

// ClearEntityChanges removes the whole change log. Used by tests and by an
// explicit reset.
func (qs *Queries) ClearEntityChanges(ctx context.Context) error {
	_, err := qs.q.ExecContext(ctx, `DELETE FROM entity_changes WHERE isErased = 0`)
	return err
}
