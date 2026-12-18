-- Schema for the Go rewrite of the Trilium backend.
-- Table and column names follow the original schema so the HTTP payloads and,
-- where practical, an existing database stay compatible.

CREATE TABLE IF NOT EXISTS "notes" (
    "noteId"          TEXT NOT NULL PRIMARY KEY,
    "title"           TEXT NOT NULL DEFAULT 'note',
    "isProtected"     INTEGER NOT NULL DEFAULT 0,
    "type"            TEXT NOT NULL DEFAULT 'text',
    "mime"            TEXT NOT NULL DEFAULT 'text/html',
    "blobId"          TEXT DEFAULT NULL,
    "isDeleted"       INTEGER NOT NULL DEFAULT 0,
    "deleteId"        TEXT DEFAULT NULL,
    "dateCreated"     TEXT NOT NULL,
    "dateModified"    TEXT NOT NULL,
    "utcDateCreated"  TEXT NOT NULL,
    "utcDateModified" TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS "branches" (
    "branchId"        TEXT NOT NULL PRIMARY KEY,
    "noteId"          TEXT NOT NULL,
    "parentNoteId"    TEXT NOT NULL,
    "notePosition"    INTEGER NOT NULL,
    "prefix"          TEXT,
    "isExpanded"      INTEGER NOT NULL DEFAULT 0,
    "isDeleted"       INTEGER NOT NULL DEFAULT 0,
    "deleteId"        TEXT DEFAULT NULL,
    "utcDateModified" TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS "attributes" (
    "attributeId"     TEXT NOT NULL PRIMARY KEY,
    "noteId"          TEXT NOT NULL,
    "type"            TEXT NOT NULL,
    "name"            TEXT NOT NULL,
    "value"           TEXT NOT NULL DEFAULT '',
    "position"        INTEGER NOT NULL DEFAULT 0,
    "utcDateModified" TEXT NOT NULL,
    "isDeleted"       INTEGER NOT NULL,
    "deleteId"        TEXT DEFAULT NULL,
    "isInheritable"   INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS "blobs" (
    "blobId"           TEXT NOT NULL PRIMARY KEY,
    "content"          BLOB DEFAULT NULL,
    "textRepresentation" TEXT DEFAULT NULL,
    "dateModified"     TEXT NOT NULL,
    "utcDateModified"  TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS "revisions" (
    "revisionId"        TEXT NOT NULL PRIMARY KEY,
    "noteId"            TEXT NOT NULL,
    "type"              TEXT NOT NULL DEFAULT '',
    "mime"              TEXT NOT NULL DEFAULT '',
    "title"             TEXT NOT NULL,
    "description"       TEXT NOT NULL DEFAULT '',
    "source"            TEXT NOT NULL DEFAULT 'auto',
    "isProtected"       INTEGER NOT NULL DEFAULT 0,
    "blobId"            TEXT DEFAULT NULL,
    "utcDateLastEdited" TEXT NOT NULL,
    "utcDateCreated"    TEXT NOT NULL,
    "utcDateModified"   TEXT NOT NULL,
    "dateLastEdited"    TEXT NOT NULL,
    "dateCreated"       TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS "attachments" (
    "attachmentId"                     TEXT NOT NULL PRIMARY KEY,
    "ownerId"                          TEXT NOT NULL,
    "role"                             TEXT NOT NULL,
    "mime"                             TEXT NOT NULL,
    "title"                            TEXT NOT NULL,
    "isProtected"                      INTEGER NOT NULL DEFAULT 0,
    "position"                         INTEGER NOT NULL DEFAULT 0,
    "blobId"                           TEXT DEFAULT NULL,
    "dateModified"                     TEXT NOT NULL,
    "utcDateModified"                  TEXT NOT NULL,
    "utcDateScheduledForErasureSince"  TEXT DEFAULT NULL,
    "isDeleted"                        INTEGER NOT NULL DEFAULT 0,
    "deleteId"                         TEXT DEFAULT NULL
);

CREATE TABLE IF NOT EXISTS "options" (
    "name"            TEXT NOT NULL PRIMARY KEY,
    "value"           TEXT NOT NULL,
    "isSynced"        INTEGER NOT NULL DEFAULT 0,
    "utcDateModified" TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS "recent_notes" (
    "noteId"          TEXT NOT NULL PRIMARY KEY,
    "notePath"        TEXT NOT NULL,
    "utcDateCreated"  TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS "entity_changes" (
    "id"             INTEGER NOT NULL PRIMARY KEY AUTOINCREMENT,
    "entityName"     TEXT NOT NULL,
    "entityId"       TEXT NOT NULL,
    "hash"           TEXT NOT NULL,
    "isErased"       INTEGER NOT NULL,
    "changeId"       TEXT NOT NULL,
    "componentId"    TEXT NOT NULL,
    "instanceId"     TEXT NOT NULL,
    "isSynced"       INTEGER NOT NULL,
    "utcDateChanged" TEXT NOT NULL
);

-- Server-side sessions. Named go_sessions because the original application's
-- sessions table has a different layout.
CREATE TABLE IF NOT EXISTS "go_sessions" (
    "sessionId"  TEXT NOT NULL PRIMARY KEY,
    "tokenHash"  TEXT NOT NULL UNIQUE,
    "kind"       TEXT NOT NULL DEFAULT 'interactive',
    "csrfToken"  TEXT NOT NULL,
    "createdAt"  TEXT NOT NULL,
    "expiresAt"  TEXT NOT NULL,
    "lastSeenAt" TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS IDX_notes_title ON notes (title);
CREATE INDEX IF NOT EXISTS IDX_notes_type ON notes (type);
CREATE INDEX IF NOT EXISTS IDX_notes_isDeleted_utcDateModified ON notes (isDeleted, utcDateModified);
CREATE INDEX IF NOT EXISTS IDX_branches_noteId_parentNoteId ON branches (noteId, parentNoteId);
CREATE INDEX IF NOT EXISTS IDX_branches_parentNoteId_isDeleted_notePosition ON branches (parentNoteId, isDeleted, notePosition);
CREATE INDEX IF NOT EXISTS IDX_attributes_noteId_index ON attributes (noteId);
CREATE INDEX IF NOT EXISTS IDX_attributes_name_value ON attributes (name, value);
CREATE INDEX IF NOT EXISTS IDX_attributes_isDeleted_utcDateModified ON attributes (isDeleted, utcDateModified);
CREATE INDEX IF NOT EXISTS IDX_revisions_noteId ON revisions (noteId);
CREATE INDEX IF NOT EXISTS IDX_revisions_utcDateCreated ON revisions (utcDateCreated);
CREATE INDEX IF NOT EXISTS IDX_attachments_ownerId_role ON attachments (ownerId, role);
CREATE INDEX IF NOT EXISTS IDX_attachments_isDeleted_utcDateModified ON attachments (isDeleted, utcDateModified);
CREATE INDEX IF NOT EXISTS IDX_entity_changes_changeId ON entity_changes (changeId);
CREATE INDEX IF NOT EXISTS IDX_entity_changes_isSynced_id ON entity_changes (isSynced, id);
CREATE INDEX IF NOT EXISTS IDX_notes_blobId ON notes (blobId);
CREATE INDEX IF NOT EXISTS IDX_revisions_blobId ON revisions (blobId);
CREATE INDEX IF NOT EXISTS IDX_attachments_blobId ON attachments (blobId);
