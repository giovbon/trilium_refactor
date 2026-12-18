package service

import (
	"context"
	"crypto/subtle"
	"encoding/base64"
	"strings"
	"time"

	"golang.org/x/crypto/scrypt"

	"trilium-go/internal/model"
	"trilium-go/internal/store"
	"trilium-go/internal/util"
)

const (
	scryptN = 16384
	scryptR = 8
	scryptP = 1
	scryptKeyLength = 32
)

// deriveKey runs scrypt over the password and salt.
func deriveKey(password, salt string) ([]byte, error) {
	return scrypt.Key([]byte(password), []byte(salt), scryptN, scryptR, scryptP, scryptKeyLength)
}

// hashPassword returns the base64 scrypt hash the password options store.
func hashPassword(password, salt string) (string, error) {
	key, err := deriveKey(password, salt)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(key), nil
}

// SetPassword sets the initial password of the knowledge base. It validates
// matching passwords and a minimum length, matching POST /set-password.
func (s *Service) SetPassword(ctx context.Context, password1, password2 string) error {
	if s.IsPasswordSet(ctx) {
		return Validation("Password has been already set")
	}
	password1 = strings.TrimSpace(password1)
	password2 = strings.TrimSpace(password2)
	if password1 != password2 {
		return Validation("Entered passwords don't match.")
	}
	if len(password1) < 4 {
		return Validation("Password must be at least 4 characters long.")
	}

	verificationSalt := util.NewSecret(32)
	derivedKeySalt := util.NewSecret(32)
	verificationHash, err := hashPassword(password1, verificationSalt)
	if err != nil {
		return err
	}
	dataKey := util.NewSecret(16)
	// The encrypted data key is kept as a versioned opaque value. Protected
	// notes are out of scope for the Go backend, so no content is encrypted
	// with it, but its presence keeps the original option contract.
	encryptedDataKey := "go-v1:" + dataKey

	var changes []*ChangePayload
	err = s.Store.Tx(ctx, func(q *store.Queries) error {
		_, utc := util.NowPair()
		values := []struct{ name, value string }{
			{"passwordVerificationSalt", verificationSalt},
			{"passwordDerivedKeySalt", derivedKeySalt},
			{"passwordVerificationHash", verificationHash},
			{"encryptedDataKey", encryptedDataKey},
		}
		for _, item := range values {
			if err := s.setOptionTx(ctx, q, item.name, item.value, utc, true, &changes); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	s.publishChanges(changes)
	return nil
}

// VerifyPassword reports whether password matches the stored hash.
func (s *Service) VerifyPassword(ctx context.Context, password string) bool {
	hashValue, _ := s.GetOption(ctx, "passwordVerificationHash")
	salt, _ := s.GetOption(ctx, "passwordVerificationSalt")
	if hashValue == "" || salt == "" {
		return false
	}
	candidate, err := hashPassword(password, salt)
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(candidate), []byte(hashValue)) == 1
}

// ChangePassword changes the password after verifying the current one. It
// mirrors the ChangePasswordResponse contract: a wrong current password is not
// an HTTP error but a `{success:false,message}` result.
func (s *Service) ChangePassword(ctx context.Context, currentPassword, newPassword string) (map[string]any, error) {
	if !s.IsPasswordSet(ctx) {
		return nil, &Error{Status: 500, Message: "Password has not been set yet, so it cannot be changed. Use 'setPassword' instead."}
	}
	if !s.VerifyPassword(ctx, currentPassword) {
		return map[string]any{"success": false, "message": "Given current password doesn't match hash"}, nil
	}
	if strings.TrimSpace(newPassword) == "" {
		return map[string]any{"success": false, "message": "New password must not be empty"}, nil
	}

	verificationSalt := util.NewSecret(32)
	derivedKeySalt := util.NewSecret(32)
	verificationHash, err := hashPassword(newPassword, verificationSalt)
	if err != nil {
		return nil, err
	}
	encryptedDataKey := "go-v1:" + util.NewSecret(16)

	var changes []*ChangePayload
	err = s.Store.Tx(ctx, func(q *store.Queries) error {
		_, utc := util.NowPair()
		values := []struct{ name, value string }{
			{"passwordVerificationSalt", verificationSalt},
			{"passwordDerivedKeySalt", derivedKeySalt},
			{"passwordVerificationHash", verificationHash},
			{"encryptedDataKey", encryptedDataKey},
		}
		for _, item := range values {
			if err := s.setOptionTx(ctx, q, item.name, item.value, utc, true, &changes); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.publishChanges(changes)
	return map[string]any{"success": true}, nil
}

// CreateSession creates a new persisted session and returns the session plus
// the opaque cookie token. The database stores only the token's SHA-256 hash.
func (s *Service) CreateSession(ctx context.Context, kind string) (*model.Session, string, error) {
	token := util.NewToken(32)
	now := time.Now().UTC()
	session := &model.Session{
		SessionID:  util.NewID(),
		TokenHash:  util.HashToken(token),
		Kind:       kind,
		CSRFToken:  util.NewToken(32),
		CreatedAt:  now.Format(time.RFC3339Nano),
		ExpiresAt:  now.Add(s.Cfg.SessionTTL).Format(time.RFC3339Nano),
		LastSeenAt: now.Format(time.RFC3339Nano),
	}
	if err := s.Store.Read().InsertSession(ctx, session); err != nil {
		return nil, "", err
	}
	return session, token, nil
}

// Authenticate resolves a cookie token to a live session, extending its
// sliding expiry. It returns nil for unknown or expired tokens.
func (s *Service) Authenticate(ctx context.Context, token string) *model.Session {
	if token == "" {
		return nil
	}
	q := s.Store.Read()
	session, err := q.GetSessionByTokenHash(ctx, util.HashToken(token))
	if err != nil {
		return nil
	}
	now := time.Now().UTC()
	expires, err := time.Parse(time.RFC3339Nano, session.ExpiresAt)
	if err != nil || now.After(expires) {
		_ = q.DeleteSession(ctx, session.SessionID)
		return nil
	}
	// Touch at most once a minute so busy clients do not write on every request.
	lastSeen, err := time.Parse(time.RFC3339Nano, session.LastSeenAt)
	if err != nil || now.Sub(lastSeen) >= time.Minute {
		session.LastSeenAt = now.Format(time.RFC3339Nano)
		session.ExpiresAt = now.Add(s.Cfg.SessionTTL).Format(time.RFC3339Nano)
		_ = q.TouchSession(ctx, session.SessionID, session.LastSeenAt, session.ExpiresAt)
	}
	return session
}

// DeleteSession removes a session by ID.
func (s *Service) DeleteSession(ctx context.Context, sessionID string) {
	if sessionID != "" {
		_ = s.Store.Read().DeleteSession(ctx, sessionID)
	}
}

// ValidateCSRF reports whether token matches the session's CSRF token.
func ValidateCSRF(session *model.Session, token string) bool {
	if session == nil || token == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(token), []byte(session.CSRFToken)) == 1
}

// CleanupExpiredSessions removes expired rows.
func (s *Service) CleanupExpiredSessions(ctx context.Context) {
	_, _ = s.Store.Read().DeleteExpiredSessions(ctx, time.Now().UTC().Format(time.RFC3339Nano))
}

var _ = base64.StdEncoding
