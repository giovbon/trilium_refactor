package store

import (
	"context"
	"fmt"

	"trilium-go/internal/model"
)

// GetOption returns an option row by name.
func (qs *Queries) GetOption(ctx context.Context, name string) (*model.Option, error) {
	var (
		opt      model.Option
		isSynced int
	)
	err := qs.q.QueryRowContext(ctx,
		`SELECT name, value, isSynced, utcDateModified FROM options WHERE name = ?`, name).
		Scan(&opt.Name, &opt.Value, &isSynced, &opt.UTCDateModified)
	if err != nil {
		if isNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("get option: %w", err)
	}
	opt.IsSynced = isSynced != 0
	return &opt, nil
}

// GetOptionMap returns every option as a name/value map.
func (qs *Queries) GetOptionMap(ctx context.Context) (map[string]string, error) {
	rows, err := qs.q.QueryContext(ctx, `SELECT name, value FROM options`)
	if err != nil {
		return nil, fmt.Errorf("get option map: %w", err)
	}
	defer rows.Close()

	result := map[string]string{}
	for rows.Next() {
		var name, value string
		if err := rows.Scan(&name, &value); err != nil {
			return nil, err
		}
		result[name] = value
	}
	return result, rows.Err()
}

// ListOptions returns all option rows ordered by name.
func (qs *Queries) ListOptions(ctx context.Context) ([]*model.Option, error) {
	rows, err := qs.q.QueryContext(ctx, `SELECT name, value, isSynced, utcDateModified FROM options ORDER BY name`)
	if err != nil {
		return nil, fmt.Errorf("list options: %w", err)
	}
	defer rows.Close()

	var options []*model.Option
	for rows.Next() {
		var (
			opt      model.Option
			isSynced int
		)
		if err := rows.Scan(&opt.Name, &opt.Value, &isSynced, &opt.UTCDateModified); err != nil {
			return nil, err
		}
		opt.IsSynced = isSynced != 0
		options = append(options, &opt)
	}
	return options, rows.Err()
}

// UpsertOption writes an option, replacing any value it had.
func (qs *Queries) UpsertOption(ctx context.Context, name, value string, isSynced bool, utcNow string) error {
	_, err := qs.q.ExecContext(ctx, `
		INSERT INTO options (name, value, isSynced, utcDateModified) VALUES (?, ?, ?, ?)
		ON CONFLICT(name) DO UPDATE SET value = excluded.value, isSynced = excluded.isSynced,
			utcDateModified = excluded.utcDateModified`,
		name, value, boolInt(isSynced), utcNow)
	if err != nil {
		return fmt.Errorf("upsert option: %w", err)
	}
	return nil
}

// InsertOptionIfMissing seeds an option without overwriting an existing value.
func (qs *Queries) InsertOptionIfMissing(ctx context.Context, name, value string, isSynced bool, utcNow string) error {
	_, err := qs.q.ExecContext(ctx, `
		INSERT OR IGNORE INTO options (name, value, isSynced, utcDateModified) VALUES (?, ?, ?, ?)`,
		name, value, boolInt(isSynced), utcNow)
	if err != nil {
		return fmt.Errorf("seed option: %w", err)
	}
	return nil
}

// DeleteOption removes an option row.
func (qs *Queries) DeleteOption(ctx context.Context, name string) error {
	res, err := qs.q.ExecContext(ctx, `DELETE FROM options WHERE name = ?`, name)
	if err != nil {
		return fmt.Errorf("delete option: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
