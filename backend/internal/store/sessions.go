package store

import (
	"context"
	"database/sql"
	"fmt"

	"trilium-go/internal/model"
)

// InsertSession stores a new login session. The caller stores only the hash of
// the cookie token.
func (qs *Queries) InsertSession(ctx context.Context, session *model.Session) error {
	_, err := qs.q.ExecContext(ctx, `
		INSERT INTO go_sessions (sessionId, tokenHash, kind, csrfToken, createdAt, expiresAt, lastSeenAt)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		session.SessionID, session.TokenHash, session.Kind, session.CSRFToken,
		session.CreatedAt, session.ExpiresAt, session.LastSeenAt,
	)
	if err != nil {
		return fmt.Errorf("insert session: %w", err)
	}
	return nil
}

func scanSession(scanner interface{ Scan(...any) error }) (*model.Session, error) {
	var session model.Session
	err := scanner.Scan(
		&session.SessionID, &session.TokenHash, &session.Kind, &session.CSRFToken,
		&session.CreatedAt, &session.ExpiresAt, &session.LastSeenAt,
	)
	if err != nil {
		return nil, err
	}
	return &session, nil
}

// GetSessionByTokenHash looks up a session by the SHA-256 hash of its cookie
// token.
func (qs *Queries) GetSessionByTokenHash(ctx context.Context, tokenHash string) (*model.Session, error) {
	row := qs.q.QueryRowContext(ctx, `
		SELECT sessionId, tokenHash, kind, csrfToken, createdAt, expiresAt, lastSeenAt
		FROM go_sessions WHERE tokenHash = ?`, tokenHash)
	session, err := scanSession(row)
	if err != nil {
		if isNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("get session by token: %w", err)
	}
	return session, nil
}

// GetSessionByID looks up a session by its ID.
func (qs *Queries) GetSessionByID(ctx context.Context, sessionID string) (*model.Session, error) {
	row := qs.q.QueryRowContext(ctx, `
		SELECT sessionId, tokenHash, kind, csrfToken, createdAt, expiresAt, lastSeenAt
		FROM go_sessions WHERE sessionId = ?`, sessionID)
	session, err := scanSession(row)
	if err != nil {
		if isNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("get session by id: %w", err)
	}
	return session, nil
}

// TouchSession updates when a session was last seen and pushes its expiry.
func (qs *Queries) TouchSession(ctx context.Context, sessionID, lastSeenAt, expiresAt string) error {
	_, err := qs.q.ExecContext(ctx,
		`UPDATE go_sessions SET lastSeenAt = ?, expiresAt = ? WHERE sessionId = ?`,
		lastSeenAt, expiresAt, sessionID)
	if err != nil {
		return fmt.Errorf("touch session: %w", err)
	}
	return nil
}

// DeleteSession removes one session.
func (qs *Queries) DeleteSession(ctx context.Context, sessionID string) error {
	_, err := qs.q.ExecContext(ctx, `DELETE FROM go_sessions WHERE sessionId = ?`, sessionID)
	if err != nil {
		return fmt.Errorf("delete session: %w", err)
	}
	return nil
}

// DeleteExpiredSessions removes sessions whose expiry has passed.
func (qs *Queries) DeleteExpiredSessions(ctx context.Context, nowUTC string) (int64, error) {
	res, err := qs.q.ExecContext(ctx, `DELETE FROM go_sessions WHERE expiresAt <= ?`, nowUTC)
	if err != nil {
		return 0, fmt.Errorf("delete expired sessions: %w", err)
	}
	return res.RowsAffected()
}

// CountSessions reports the number of stored sessions (diagnostics/tests).
func (qs *Queries) CountSessions(ctx context.Context) (int, error) {
	var count int
	err := qs.q.QueryRowContext(ctx, `SELECT COUNT(*) FROM go_sessions`).Scan(&count)
	return count, err
}

var _ = sql.ErrNoRows
