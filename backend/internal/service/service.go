package service

import (
	"context"
	"encoding/json"
	"fmt"

	"trilium-go/internal/config"
	"trilium-go/internal/model"
	"trilium-go/internal/store"
	"trilium-go/internal/util"
)

// Service holds the backend's dependencies.
type Service struct {
	Store *store.Store
	Cfg   config.Config
	hub   *Hub
}

// New builds a Service bound to the store and configuration.
func New(st *store.Store, cfg config.Config) *Service {
	return &Service{Store: st, Cfg: cfg, hub: NewHub()}
}

// RegisterListener subscribes to broadcast server messages. The returned
// function unsubscribes.
func (s *Service) RegisterListener(listener func([]byte)) func() {
	return s.hub.Register(listener)
}

// Broadcast sends one WebSocket message to every connected client.
func (s *Service) Broadcast(v any) {
	s.hub.Broadcast(v)
}

// publishChanges broadcasts a frontend-update for committed changes.
func (s *Service) publishChanges(changes []*ChangePayload) {
	s.hub.BroadcastFrontendUpdate(changes)
}

// recordChange writes one entity_changes row inside q's transaction. The
// returned payload carries the entity POJO for the WebSocket update.
func (s *Service) recordChange(ctx context.Context, q *store.Queries, entityName, entityID string, isSynced bool, entity any, isErased bool) (*ChangePayload, error) {
	var hash string
	if entity != nil {
		if data, err := json.Marshal(entity); err == nil {
			hash = util.HashEntity(data)
		}
	} else {
		hash = util.HashText(entityName + ":" + entityID)
	}
	local, utc := util.NowPair()
	_ = local
	changeID := util.NewID()
	row := &model.EntityChange{
		EntityName:     entityName,
		EntityID:       entityID,
		Hash:           hash,
		IsErased:       isErased,
		ChangeID:       changeID,
		ComponentID:    s.Cfg.ComponentID,
		InstanceID:     s.Cfg.InstanceID,
		IsSynced:       isSynced,
		UTCDateChanged: utc,
	}
	id, err := q.InsertEntityChange(ctx, row)
	if err != nil {
		return nil, err
	}
	payload := &ChangePayload{
		ID:             id,
		EntityName:     entityName,
		EntityID:       entityID,
		Hash:           hash,
		IsErased:       isErased,
		ChangeID:       changeID,
		ComponentID:    s.Cfg.ComponentID,
		InstanceID:     s.Cfg.InstanceID,
		IsSynced:       isSynced,
		UTCDateChanged: utc,
	}
	if !isErased && entity != nil {
		payload.Entity = entity
	}
	return payload, nil
}

// MaxEntityChangeID returns the highest change id stored.
func (s *Service) MaxEntityChangeID(ctx context.Context) (int64, error) {
	return s.Store.Read().MaxEntityChangeID(ctx)
}

// syncFlag reports whether an entity of this kind participates in sync. The Go
// backend only serves local writes, so every entity is marked synced to stay
// compatible with the protocol.
func syncFlag(entityName string) bool {
	switch entityName {
	case "notes", "branches", "attributes", "blobs", "revisions", "attachments", "options":
		return true
	default:
		return false
	}
}

// NotePOJO converts the storage row to the JSON shape the client expects.
func NotePOJO(n *model.Note) map[string]any {
	return map[string]any{
		"noteId":          n.NoteID,
		"title":           n.Title,
		"isProtected":     n.IsProtected,
		"type":            n.Type,
		"mime":            n.Mime,
		"blobId":          n.BlobID,
		"isDeleted":       n.IsDeleted,
		"dateCreated":     n.DateCreated,
		"dateModified":    n.DateModified,
		"utcDateCreated":  n.UTCDateCreated,
		"utcDateModified": n.UTCDateModified,
		"deleteId":        n.DeleteID,
	}
}

// BranchPOJO converts a branch row to the client shape.
func BranchPOJO(b *model.Branch) map[string]any {
	var prefix any
	if b.Prefix != nil {
		prefix = *b.Prefix
	}
	return map[string]any{
		"branchId":        b.BranchID,
		"noteId":          b.NoteID,
		"parentNoteId":    b.ParentNoteID,
		"notePosition":    b.NotePosition,
		"prefix":          prefix,
		"isExpanded":      b.IsExpanded,
		"isDeleted":       b.IsDeleted,
		"dateModified":    b.UTCDateModified,
		"utcDateModified": b.UTCDateModified,
		"deleteId":        b.DeleteID,
	}
}

// AttributePOJO converts an attribute row to the client shape.
func AttributePOJO(a *model.Attribute) map[string]any {
	return map[string]any{
		"attributeId":     a.AttributeID,
		"noteId":          a.NoteID,
		"type":            a.Type,
		"name":            a.Name,
		"value":           a.Value,
		"position":        a.Position,
		"isInheritable":   a.IsInheritable,
		"isDeleted":       a.IsDeleted,
		"dateModified":    a.UTCDateModified,
		"utcDateModified": a.UTCDateModified,
		"deleteId":        a.DeleteID,
	}
}

// AttachmentPOJO converts an attachment row to the client shape.
func AttachmentPOJO(a *model.Attachment) map[string]any {
	return map[string]any{
		"attachmentId":     a.AttachmentID,
		"ownerId":          a.OwnerID,
		"role":             a.Role,
		"mime":             a.Mime,
		"title":            a.Title,
		"isProtected":      a.IsProtected,
		"position":         a.Position,
		"blobId":           a.BlobID,
		"isDeleted":        a.IsDeleted,
		"dateModified":     a.DateModified,
		"utcDateModified":  a.UTCDateModified,
		"utcDateScheduledForErasureSince": nil,
		"contentLength":    a.ContentLength,
		"deleteId":         a.DeleteID,
	}
}

// RevisionPOJO converts a revision row to the client shape.
func RevisionPOJO(r *model.Revision) map[string]any {
	return map[string]any{
		"revisionId":        r.RevisionID,
		"noteId":            r.NoteID,
		"type":              r.Type,
		"mime":              r.Mime,
		"isProtected":       r.IsProtected,
		"title":             r.Title,
		"description":       r.Description,
		"source":            r.Source,
		"blobId":            r.BlobID,
		"dateLastEdited":    r.DateLastEdited,
		"dateCreated":       r.DateCreated,
		"utcDateLastEdited": r.UTCDateLastEdited,
		"utcDateCreated":    r.UTCDateCreated,
		"utcDateModified":   r.UTCDateModified,
	}
}

// OptionPOJO converts an option row to the client shape.
func OptionPOJO(o *model.Option) map[string]any {
	return map[string]any{
		"name":           o.Name,
		"value":          o.Value,
		"isSynced":       o.IsSynced,
		"utcDateModified": o.UTCDateModified,
	}
}

// wrapError converts a store error into a NotFound app error when applicable.
func wrapNotFound(err error, format string, args ...any) error {
	if err == store.ErrNotFound {
		return NotFound(format, args...)
	}
	return fmt.Errorf(format, args...)
}
