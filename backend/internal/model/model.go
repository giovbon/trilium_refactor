// Package model contains the entities exchanged by the Go backend and the
// client. JSON field names match the original TypeScript POJOs.
package model

// Note is a Trilium note row (without its content, which lives in a blob).
type Note struct {
	NoteID          string `json:"noteId"`
	Title           string `json:"title"`
	IsProtected     bool   `json:"isProtected"`
	Type            string `json:"type"`
	Mime            string `json:"mime"`
	BlobID          string `json:"blobId"`
	IsDeleted       bool   `json:"isDeleted"`
	DeleteID        string `json:"deleteId,omitempty"`
	DateCreated     string `json:"dateCreated"`
	DateModified    string `json:"dateModified"`
	UTCDateCreated  string `json:"utcDateCreated"`
	UTCDateModified string `json:"utcDateModified"`
}

// Branch links a child note to a parent note. A note may have several
// branches (clones), but only one active branch per parent.
type Branch struct {
	BranchID        string  `json:"branchId"`
	NoteID          string  `json:"noteId"`
	ParentNoteID    string  `json:"parentNoteId"`
	NotePosition    int     `json:"notePosition"`
	Prefix          *string `json:"prefix"`
	IsExpanded      bool    `json:"isExpanded"`
	IsDeleted       bool    `json:"isDeleted,omitempty"`
	DeleteID        string  `json:"deleteId,omitempty"`
	UTCDateModified string  `json:"utcDateModified,omitempty"`
}

// Attribute is a label or a relation owned by a note.
type Attribute struct {
	AttributeID     string `json:"attributeId"`
	NoteID          string `json:"noteId"`
	Type            string `json:"type"`
	Name            string `json:"name"`
	Value           string `json:"value"`
	Position        int    `json:"position"`
	IsInheritable   bool   `json:"isInheritable"`
	IsDeleted       bool   `json:"isDeleted,omitempty"`
	DeleteID        string `json:"deleteId,omitempty"`
	UTCDateModified string `json:"utcDateModified,omitempty"`
}

// Blob holds content-addressed bytes.
type Blob struct {
	BlobID           string
	Content          []byte
	TextRepresentation *string
	DateModified     string
	UTCDateModified  string
	ContentLength    int64
}

// BlobPojo is the JSON shape returned by the /blob routes. For binary content
// Content is nil and clients fetch the bytes through the file routes.
type BlobPojo struct {
	BlobID           string  `json:"blobId"`
	Content          any     `json:"content"`
	ContentLength    int64   `json:"contentLength"`
	TextRepresentation *string `json:"textRepresentation"`
	DateModified     string  `json:"dateModified"`
	UTCDateModified  string  `json:"utcDateModified"`
	IsStubbed        bool    `json:"isStubbed"`
	Encoding         string  `json:"encoding,omitempty"`
}

// Revision snapshots a note at a point in time.
type Revision struct {
	RevisionID        string `json:"revisionId"`
	NoteID            string `json:"noteId"`
	Type              string `json:"type"`
	Mime              string `json:"mime"`
	Title             string `json:"title"`
	Description       string `json:"description"`
	Source            string `json:"source"`
	IsProtected       bool   `json:"isProtected"`
	BlobID            string `json:"blobId"`
	UTCDateLastEdited string `json:"utcDateLastEdited"`
	UTCDateCreated    string `json:"utcDateCreated"`
	UTCDateModified   string `json:"utcDateModified"`
	DateLastEdited    string `json:"dateLastEdited"`
	DateCreated       string `json:"dateCreated"`
	ContentLength     int64  `json:"contentLength,omitempty"`
	Content           any    `json:"content,omitempty"`
}

// Attachment is a blob owned by a note.
type Attachment struct {
	AttachmentID     string `json:"attachmentId"`
	OwnerID          string `json:"ownerId"`
	Role             string `json:"role"`
	Mime             string `json:"mime"`
	Title            string `json:"title"`
	IsProtected      bool   `json:"isProtected"`
	Position         int    `json:"position"`
	BlobID           string `json:"blobId"`
	DateModified     string `json:"dateModified"`
	UTCDateModified  string `json:"utcDateModified"`
	IsDeleted        bool   `json:"isDeleted,omitempty"`
	DeleteID         string `json:"deleteId,omitempty"`
	ContentLength    int64  `json:"contentLength,omitempty"`
	Content          any    `json:"content,omitempty"`
	Encoding         string `json:"encoding,omitempty"`
}

// Option is a key/value setting stored in the options table.
type Option struct {
	Name            string `json:"name"`
	Value           string `json:"value"`
	IsSynced        bool   `json:"isSynced"`
	UTCDateModified string `json:"utcDateModified"`
}

// Session is a server-side login session. TokenHash is the SHA-256 of the
// cookie token; the token itself is never stored.
type Session struct {
	SessionID  string `json:"sessionId"`
	TokenHash  string `json:"-"`
	Kind       string `json:"kind"`
	CSRFToken  string `json:"csrfToken"`
	CreatedAt  string `json:"createdAt"`
	ExpiresAt  string `json:"expiresAt"`
	LastSeenAt string `json:"lastSeenAt"`
}

// EntityChange is one row of the change log and the payload broadcast over the
// WebSocket. Entity carries the full JSON entity for non-erased changes.
type EntityChange struct {
	ID             int64  `json:"id"`
	EntityName     string `json:"entityName"`
	EntityID       string `json:"entityId"`
	Hash           string `json:"hash"`
	IsErased       bool   `json:"isErased"`
	ChangeID       string `json:"changeId"`
	ComponentID    string `json:"componentId"`
	InstanceID     string `json:"instanceId"`
	IsSynced       bool   `json:"isSynced"`
	UTCDateChanged string `json:"utcDateChanged"`
	Entity         any    `json:"entity,omitempty"`
	NoteID         string `json:"noteId,omitempty"`
}

// TreeData is the payload of GET /api/tree and POST /api/tree/load.
type TreeData struct {
	Notes      []*Note      `json:"notes"`
	Branches   []*Branch    `json:"branches"`
	Attributes []*Attribute `json:"attributes"`
}

// RecentNote is one entry of the recent notes list.
type RecentNote struct {
	NoteID         string `json:"noteId"`
	NotePath       string `json:"notePath"`
	UTCDateCreated string `json:"utcDateCreated"`
}

// NodeChange is one row of the WebSocket frontend-update payload. Entity
// carries the current POJO for non-erased changes, when available.
type NodeChange struct {
	ID         int64  `json:"id"`
	EntityName string `json:"entityName"`
	EntityID   string `json:"entityId"`
	Hash       string `json:"hash"`
	IsErased   bool   `json:"isErased"`
	ChangeID   string `json:"changeId"`
	ComponentID string `json:"componentId"`
	InstanceID string `json:"instanceId"`
	IsSynced   bool   `json:"isSynced"`
	UTCDateChanged string `json:"utcDateChanged"`
	Entity     any    `json:"entity,omitempty"`
	NoteID     string `json:"noteId,omitempty"`
	Positions  map[string]int `json:"positions,omitempty"`
}
