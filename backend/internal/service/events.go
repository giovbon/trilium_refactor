package service

import (
	"encoding/json"
	"sync"
)

// WSMessage is the envelope every WebSocket server message uses.
type WSMessage struct {
	Type string `json:"type"`
	Data any    `json:"data,omitempty"`
}

// FrontendUpdateData is the payload of a "frontend-update" broadcast.
type FrontendUpdateData struct {
	LastSyncedPush int64            `json:"lastSyncedPush"`
	EntityChanges  []*ChangePayload `json:"entityChanges"`
}

// ChangePayload is one entity change as the client receives it.
type ChangePayload struct {
	ID             int64          `json:"id"`
	EntityName     string         `json:"entityName"`
	EntityID       string         `json:"entityId"`
	Entity         any            `json:"entity,omitempty"`
	NoteID         string         `json:"noteId,omitempty"`
	Hash           string         `json:"hash"`
	IsErased       bool           `json:"isErased"`
	ChangeID       string         `json:"changeId"`
	ComponentID    string         `json:"componentId"`
	InstanceID     string         `json:"instanceId"`
	IsSynced       bool           `json:"isSynced"`
	UTCDateChanged string         `json:"utcDateChanged"`
	Positions      map[string]int `json:"positions,omitempty"`
}

// Hub fans out server messages to WebSocket clients. The API layer registers
// the concrete transport through SetBroadcaster.
type Hub struct {
	mu        sync.RWMutex
	listeners map[int]func([]byte)
	nextID    int
}

// NewHub returns an empty broadcast hub.
func NewHub() *Hub {
	return &Hub{listeners: map[int]func([]byte){}}
}

// Register adds a listener and returns a function that removes it.
func (h *Hub) Register(listener func([]byte)) func() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.nextID++
	id := h.nextID
	h.listeners[id] = listener
	return func() {
		h.mu.Lock()
		delete(h.listeners, id)
		h.mu.Unlock()
	}
}

// Broadcast encodes v as JSON and hands it to every listener.
func (h *Hub) Broadcast(v any) {
	data, err := json.Marshal(v)
	if err != nil {
		return
	}
	h.mu.RLock()
	listeners := make([]func([]byte), 0, len(h.listeners))
	for _, listener := range h.listeners {
		listeners = append(listeners, listener)
	}
	h.mu.RUnlock()
	for _, listener := range listeners {
		listener(data)
	}
}

// BroadcastFrontendUpdate sends the changes to every connected client.
func (h *Hub) BroadcastFrontendUpdate(changes []*ChangePayload) {
	if len(changes) == 0 {
		return
	}
	var maxID int64
	for _, change := range changes {
		if change.ID > maxID {
			maxID = change.ID
		}
	}
	h.Broadcast(WSMessage{
		Type: "frontend-update",
		Data: FrontendUpdateData{LastSyncedPush: maxID, EntityChanges: changes},
	})
}
