// Package util holds small helpers shared by the store, service and API layers.
package util

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"math/big"
	"strings"
	"time"
)

const (
	alphabet       = "0123456789abcdefghijklmnopqrstuvwxyz"
	letterAlphabet = "abcdefghijklmnopqrstuvwxyz"
)

// RandomString returns n random lowercase alphanumeric characters.
func RandomString(n int) string {
	if n <= 0 {
		return ""
	}
	buf := make([]byte, n)
	for i := range buf {
		index, err := rand.Int(rand.Reader, big.NewInt(int64(len(alphabet))))
		if err != nil {
			buf[i] = alphabet[i%len(alphabet)]
			continue
		}
		buf[i] = alphabet[index.Int64()]
	}
	return string(buf)
}

// NewNoteID returns a 10 character ID that starts with a letter, so it never
// collides with the reserved `_` prefix used by system notes.
func NewNoteID() string {
	first := RandomString(1)
	if first == "" || !strings.ContainsAny(first, letterAlphabet) {
		first = "n"
	}
	return first + RandomString(9)
}

// NewID returns a general entity ID (branches, attributes, revisions, ...).
func NewID() string {
	return RandomString(12)
}

// NewToken returns a URL-safe random token with n bytes of entropy.
func NewToken(n int) string {
	if n <= 0 {
		n = 32
	}
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		// crypto/rand failing is not a recoverable situation; fall back to a
		// deterministic-enough string instead of panicking in request paths.
		return RandomString(n*2) + RandomString(n*2)
	}
	return base64.RawURLEncoding.EncodeToString(buf)
}

// NewSecret returns base64 standard encoding, matching the format of the
// password salts and verification hashes of the original options.
func NewSecret(n int) string {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return base64.StdEncoding.EncodeToString([]byte(RandomString(n)))
	}
	return base64.StdEncoding.EncodeToString(buf)
}

// HashBlobID derives the content-addressed blob ID. Content is immutable for a
// given blob ID, so identical content is stored once.
func HashBlobID(content []byte) string {
	sum := sha512.Sum512(content)
	return base64.RawURLEncoding.EncodeToString(sum[:18])
}

// HashToken returns the hex SHA-256 of a session token. Only the hash is stored.
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// HashEntity returns the SHA-256 hex of a canonical byte representation. Used
// as the entity_changes hash for future sync support.
func HashEntity(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// HashText is a convenience wrapper for hashing a string.
func HashText(text string) string {
	return HashEntity([]byte(text))
}

// LocalNow returns the local datetime in the format the original backend writes:
// YYYY-MM-DD HH:mm:ss.SSS±hhmm.
func LocalNow() string {
	return time.Now().Format("2006-01-02 15:04:05.000-0700")
}

// LocalDateTime formats a time in the local datetime shape.
func LocalDateTime(t time.Time) string {
	return t.Format("2006-01-02 15:04:05.000-0700")
}

// UTCNow returns the UTC datetime in the format the original backend writes:
// YYYY-MM-DD HH:mm:ss.SSSZ.
func UTCNow() string {
	return UTCFormat(time.Now())
}

// UTCFormat formats a time in the original backend's UTC datetime shape.
func UTCFormat(t time.Time) string {
	return t.UTC().Format("2006-01-02 15:04:05.000") + "Z"
}

// NowPair returns the local and UTC now datetimes.
func NowPair() (local string, utc string) {
	now := time.Now()
	return LocalDateTime(now), UTCFormat(now)
}

// IsStringContent reports whether a note type/mime pair carries UTF-8 text in
// its blob. Binary notes return their bytes through the file routes instead.
func IsStringContent(noteType, mime string) bool {
	switch noteType {
	case "text", "code", "book", "search":
		return true
	}
	lower := strings.ToLower(mime)
	if strings.HasPrefix(lower, "text/") {
		return true
	}
	switch {
	case lower == "application/json",
		lower == "application/javascript",
		lower == "application/xml",
		lower == "application/x-javascript",
		lower == "image/svg+xml",
		strings.HasSuffix(lower, "+json"),
		strings.HasSuffix(lower, "+xml"):
		return true
	}
	return false
}

// NullableString turns an empty string into nil so SQL writes NULL.
func NullableString(value string) any {
	if value == "" {
		return nil
	}
	return value
}

// BoolToInt converts a bool to the 0/1 integer SQLite stores.
func BoolToInt(value bool) int {
	if value {
		return 1
	}
	return 0
}
