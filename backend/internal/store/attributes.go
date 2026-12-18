package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"trilium-go/internal/model"
)

const attributeColumns = `attributeId, noteId, type, name, value, position, isInheritable, isDeleted, deleteId, utcDateModified`

func scanAttribute(scanner interface{ Scan(...any) error }) (*model.Attribute, error) {
	var (
		attr          model.Attribute
		isInheritable int
		isDeleted     int
		deleteID      sql.NullString
	)
	err := scanner.Scan(
		&attr.AttributeID, &attr.NoteID, &attr.Type, &attr.Name, &attr.Value, &attr.Position,
		&isInheritable, &isDeleted, &deleteID, &attr.UTCDateModified,
	)
	if err != nil {
		return nil, err
	}
	attr.IsInheritable = isInheritable != 0
	attr.IsDeleted = isDeleted != 0
	attr.DeleteID = deleteID.String
	return &attr, nil
}

// GetAttribute returns an attribute by ID, including soft-deleted rows.
func (qs *Queries) GetAttribute(ctx context.Context, attributeID string) (*model.Attribute, error) {
	row := qs.q.QueryRowContext(ctx, `SELECT `+attributeColumns+` FROM attributes WHERE attributeId = ?`, attributeID)
	attr, err := scanAttribute(row)
	if err != nil {
		if isNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("get attribute: %w", err)
	}
	return attr, nil
}

// GetActiveAttribute returns a non-deleted attribute or ErrNotFound.
func (qs *Queries) GetActiveAttribute(ctx context.Context, attributeID string) (*model.Attribute, error) {
	attr, err := qs.GetAttribute(ctx, attributeID)
	if err != nil {
		return nil, err
	}
	if attr.IsDeleted {
		return nil, ErrNotFound
	}
	return attr, nil
}

// GetActiveAttributesByNote returns the active attributes owned by a note.
func (qs *Queries) GetActiveAttributesByNote(ctx context.Context, noteID string) ([]*model.Attribute, error) {
	rows, err := qs.q.QueryContext(ctx, `SELECT `+attributeColumns+` FROM attributes
		WHERE noteId = ? AND isDeleted = 0 ORDER BY position, attributeId`, noteID)
	if err != nil {
		return nil, fmt.Errorf("get attributes: %w", err)
	}
	defer rows.Close()

	var attrs []*model.Attribute
	for rows.Next() {
		attr, err := scanAttribute(rows)
		if err != nil {
			return nil, fmt.Errorf("scan attribute: %w", err)
		}
		attrs = append(attrs, attr)
	}
	return attrs, rows.Err()
}

// GetActiveAttributeByName returns the first active attribute of a note with
// the given type and name.
func (qs *Queries) GetActiveAttributeByName(ctx context.Context, noteID, attrType, name string) (*model.Attribute, error) {
	row := qs.q.QueryRowContext(ctx, `SELECT `+attributeColumns+` FROM attributes
		WHERE noteId = ? AND type = ? AND name = ? AND isDeleted = 0 ORDER BY position, attributeId LIMIT 1`,
		noteID, attrType, name)
	attr, err := scanAttribute(row)
	if err != nil {
		if isNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("get attribute by name: %w", err)
	}
	return attr, nil
}

// GetActiveRelation returns the active relation from noteID with name targeting targetNoteID.
func (qs *Queries) GetActiveRelation(ctx context.Context, noteID, name, targetNoteID string) (*model.Attribute, error) {
	row := qs.q.QueryRowContext(ctx, `SELECT `+attributeColumns+` FROM attributes
		WHERE noteId = ? AND type = 'relation' AND name = ? AND value = ? AND isDeleted = 0 LIMIT 1`,
		noteID, name, targetNoteID)
	attr, err := scanAttribute(row)
	if err != nil {
		if isNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("get relation: %w", err)
	}
	return attr, nil
}

// InsertAttribute inserts a new attribute.
func (qs *Queries) InsertAttribute(ctx context.Context, attr *model.Attribute) error {
	_, err := qs.q.ExecContext(ctx, `
		INSERT INTO attributes (attributeId, noteId, type, name, value, position, isInheritable, isDeleted, deleteId, utcDateModified)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		attr.AttributeID, attr.NoteID, attr.Type, attr.Name, attr.Value, attr.Position,
		boolInt(attr.IsInheritable), boolInt(attr.IsDeleted), nullable(attr.DeleteID), attr.UTCDateModified,
	)
	if err != nil {
		return fmt.Errorf("insert attribute: %w", err)
	}
	return nil
}

// UpdateAttribute updates an existing attribute row.
func (qs *Queries) UpdateAttribute(ctx context.Context, attr *model.Attribute) error {
	result, err := qs.q.ExecContext(ctx, `
		UPDATE attributes SET type = ?, name = ?, value = ?, position = ?, isInheritable = ?, isDeleted = ?, deleteId = ?, utcDateModified = ?
		WHERE attributeId = ?`,
		attr.Type, attr.Name, attr.Value, attr.Position, boolInt(attr.IsInheritable),
		boolInt(attr.IsDeleted), nullable(attr.DeleteID), attr.UTCDateModified, attr.AttributeID,
	)
	if err != nil {
		return fmt.Errorf("update attribute: %w", err)
	}
	affected, _ := result.RowsAffected()
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

// HardDeleteAttribute removes an attribute row permanently.
func (qs *Queries) HardDeleteAttribute(ctx context.Context, attributeID string) error {
	_, err := qs.q.ExecContext(ctx, `DELETE FROM attributes WHERE attributeId = ?`, attributeID)
	if err != nil {
		return fmt.Errorf("hard delete attribute: %w", err)
	}
	return nil
}

// HardDeleteAttributesByNote removes every attribute owned by a note.
func (qs *Queries) HardDeleteAttributesByNote(ctx context.Context, noteID string) error {
	_, err := qs.q.ExecContext(ctx, `DELETE FROM attributes WHERE noteId = ?`, noteID)
	if err != nil {
		return fmt.Errorf("hard delete attributes by note: %w", err)
	}
	return nil
}

// GetAttributeNames returns distinct active attribute names of a type matching
// a case-insensitive substring.
func (qs *Queries) GetAttributeNames(ctx context.Context, attrType, query string) ([]string, error) {
	const base = `SELECT DISTINCT name FROM attributes WHERE isDeleted = 0 AND type = ?`
	args := []any{attrType}
	sqlText := base
	if query != "" {
		sqlText += ` AND LOWER(name) LIKE ? ESCAPE '\'`
		args = append(args, "%"+escapeLike(strings.ToLower(query))+"%")
	}
	sqlText += ` ORDER BY name LIMIT 100`

	rows, err := qs.q.QueryContext(ctx, sqlText, args...)
	if err != nil {
		return nil, fmt.Errorf("get attribute names: %w", err)
	}
	defer rows.Close()

	names := make([]string, 0)
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		names = append(names, name)
	}
	return names, rows.Err()
}

// GetAttributeValues returns distinct active label values for a name.
func (qs *Queries) GetAttributeValues(ctx context.Context, name string) ([]string, error) {
	rows, err := qs.q.QueryContext(ctx, `
		SELECT DISTINCT value FROM attributes
		WHERE isDeleted = 0 AND type = 'label' AND name = ? AND value != ''
		ORDER BY value`, name)
	if err != nil {
		return nil, fmt.Errorf("get attribute values: %w", err)
	}
	defer rows.Close()

	values := make([]string, 0)
	for rows.Next() {
		var value string
		if err := rows.Scan(&value); err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	return values, rows.Err()
}

// HasActiveLabel reports whether a note owns an active label of that name.
func (qs *Queries) HasActiveLabel(ctx context.Context, noteID, name string) (bool, error) {
	var count int
	err := qs.q.QueryRowContext(ctx, `SELECT COUNT(*) FROM attributes
		WHERE noteId = ? AND type = 'label' AND name = ? AND isDeleted = 0`, noteID, name).Scan(&count)
	return count > 0, err
}

// GetNotesWithLabel returns note IDs owning an active label of that name.
func (qs *Queries) GetNotesWithLabel(ctx context.Context, name string) ([]string, error) {
	rows, err := qs.q.QueryContext(ctx, `SELECT DISTINCT noteId FROM attributes
		WHERE type = 'label' AND name = ? AND isDeleted = 0 ORDER BY noteId`, name)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func escapeLike(value string) string {
	out := make([]byte, 0, len(value)+8)
	for i := 0; i < len(value); i++ {
		switch value[i] {
		case '\\', '%', '_':
			out = append(out, '\\', value[i])
		default:
			out = append(out, value[i])
		}
	}
	return string(out)
}

// GetActiveLabel returns the first active label with the given name owned by
// noteID, or ErrNotFound.
func (qs *Queries) GetActiveLabel(ctx context.Context, noteID, name string) (*model.Attribute, error) {
	row := qs.q.QueryRowContext(ctx, `SELECT `+attributeColumns+` FROM attributes
		WHERE noteId = ? AND type = 'label' AND name = ? AND isDeleted = 0
		ORDER BY position, attributeId LIMIT 1`, noteID, name)
	attr, err := scanAttribute(row)
	if err != nil {
		if isNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("get active label: %w", err)
	}
	return attr, nil
}

// ListActiveAttributesByName returns every active attribute with the name.
func (qs *Queries) ListActiveAttributesByName(ctx context.Context, name string) ([]*model.Attribute, error) {
	rows, err := qs.q.QueryContext(ctx, `SELECT `+attributeColumns+` FROM attributes
		WHERE name = ? AND isDeleted = 0 ORDER BY noteId, position, attributeId`, name)
	if err != nil {
		return nil, fmt.Errorf("list attributes by name: %w", err)
	}
	defer rows.Close()
	var attrs []*model.Attribute
	for rows.Next() {
		attr, err := scanAttribute(rows)
		if err != nil {
			return nil, err
		}
		attrs = append(attrs, attr)
	}
	return attrs, rows.Err()
}

// ListActiveRelationTargets returns active relations of a note with the name.
func (qs *Queries) ListActiveRelations(ctx context.Context, noteID, name string) ([]*model.Attribute, error) {
	rows, err := qs.q.QueryContext(ctx, `SELECT `+attributeColumns+` FROM attributes
		WHERE noteId = ? AND type = 'relation' AND name = ? AND isDeleted = 0
		ORDER BY position, attributeId`, noteID, name)
	if err != nil {
		return nil, fmt.Errorf("list relations: %w", err)
	}
	defer rows.Close()
	var attrs []*model.Attribute
	for rows.Next() {
		attr, err := scanAttribute(rows)
		if err != nil {
			return nil, err
		}
		attrs = append(attrs, attr)
	}
	return attrs, rows.Err()
}

// ListActiveRelationsToNotes returns active relations whose value is one of
// targetIDs. Used by delete preview to report dangling relations.
func (qs *Queries) ListActiveRelationsToNotes(ctx context.Context, targetIDs []string) ([]*model.Attribute, error) {
	if len(targetIDs) == 0 {
		return nil, nil
	}
	placeholders := make([]string, len(targetIDs))
	args := make([]any, len(targetIDs))
	for i, id := range targetIDs {
		placeholders[i] = "?"
		args[i] = id
	}
	rows, err := qs.q.QueryContext(ctx, `SELECT `+attributeColumns+` FROM attributes
		WHERE type = 'relation' AND isDeleted = 0 AND value IN (`+strings.Join(placeholders, ",")+`)`, args...)
	if err != nil {
		return nil, fmt.Errorf("list relations to notes: %w", err)
	}
	defer rows.Close()
	var attrs []*model.Attribute
	for rows.Next() {
		attr, err := scanAttribute(rows)
		if err != nil {
			return nil, err
		}
		attrs = append(attrs, attr)
	}
	return attrs, rows.Err()
}

// GetDeletedAttributesByDeleteID returns soft-deleted attributes sharing a
// delete ID.
func (qs *Queries) GetDeletedAttributesByDeleteID(ctx context.Context, deleteID string) ([]*model.Attribute, error) {
	rows, err := qs.q.QueryContext(ctx, `SELECT `+attributeColumns+` FROM attributes
		WHERE isDeleted = 1 AND deleteId = ?`, deleteID)
	if err != nil {
		return nil, fmt.Errorf("attributes by delete id: %w", err)
	}
	defer rows.Close()
	var attrs []*model.Attribute
	for rows.Next() {
		attr, err := scanAttribute(rows)
		if err != nil {
			return nil, err
		}
		attrs = append(attrs, attr)
	}
	return attrs, rows.Err()
}

// DeleteAttributesByName removes attributes of a note with one name (hard,
// used when wiping a note).
func (qs *Queries) HardDeleteAttributesByNoteAndName(ctx context.Context, noteID, name string) error {
	_, err := qs.q.ExecContext(ctx, `DELETE FROM attributes WHERE noteId = ? AND name = ?`, noteID, name)
	return err
}

// ListActiveRelationsByTarget returns active relations pointing at targetID.
func (qs *Queries) ListActiveRelationsByTarget(ctx context.Context, targetID string) ([]*model.Attribute, error) {
	rows, err := qs.q.QueryContext(ctx, `SELECT `+attributeColumns+` FROM attributes
		WHERE type = 'relation' AND isDeleted = 0 AND value = ?`, targetID)
	if err != nil {
		return nil, fmt.Errorf("list relations by target: %w", err)
	}
	defer rows.Close()
	var attrs []*model.Attribute
	for rows.Next() {
		attr, err := scanAttribute(rows)
		if err != nil {
			return nil, err
		}
		attrs = append(attrs, attr)
	}
	return attrs, rows.Err()
}

