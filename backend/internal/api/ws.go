package api

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"trilium-go/internal/model"
	"trilium-go/internal/service"
)

const wsCSRFRefusedCloseCode = 4403

var wsUpgrader = websocket.Upgrader{
	CheckOrigin: func(r *http.Request) bool { return true },
}

type wsClient struct {
	conn *websocket.Conn
	mu   sync.Mutex
}

func (c *wsClient) write(data []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	_ = c.conn.WriteMessage(websocket.TextMessage, data)
}

func (c *wsClient) close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	_ = c.conn.Close()
}

type wsHub struct {
	svc     *service.Service
	mu      sync.Mutex
	clients map[*wsClient]bool
}

func newWSHub(svc *service.Service) *wsHub {
	h := &wsHub{svc: svc, clients: map[*wsClient]bool{}}
	svc.RegisterListener(func(data []byte) {
		h.mu.Lock()
		clients := make([]*wsClient, 0, len(h.clients))
		for c := range h.clients {
			clients = append(clients, c)
		}
		h.mu.Unlock()
		for _, c := range clients {
			c.write(data)
		}
	})
	return h
}

func (h *wsHub) add(c *wsClient) {
	h.mu.Lock()
	h.clients[c] = true
	h.mu.Unlock()
}

func (h *wsHub) remove(c *wsClient) {
	h.mu.Lock()
	delete(h.clients, c)
	h.mu.Unlock()
}

func (h *wsHub) broadcastRaw(data []byte) {
	h.mu.Lock()
	clients := make([]*wsClient, 0, len(h.clients))
	for c := range h.clients {
		clients = append(clients, c)
	}
	h.mu.Unlock()
	for _, c := range clients {
		c.write(data)
	}
}

func (s *Server) registerWebSocket() {
	s.mux.add(http.MethodGet, "/ws", s.handleWS)
}

func (s *Server) handleWS(w http.ResponseWriter, r *http.Request) {
	ctx := context.Background()
	session := s.sessionFromRequest(r)
	if s.svc.IsInitialized(ctx) && s.svc.IsPasswordSet(ctx) {
		if session == nil || session.Kind != "interactive" {
			http.Error(w, "WebSocket connection not allowed: session is not logged in.", http.StatusUnauthorized)
			return
		}
	}
	conn, err := wsUpgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	client := &wsClient{conn: conn}
	deadline := time.Now().Add(10 * time.Second)
	_ = conn.SetReadDeadline(deadline)
	_, message, err := conn.ReadMessage()
	if err != nil {
		_ = conn.Close()
		return
	}
	var envelope struct {
		Type  string `json:"type"`
		Token string `json:"token"`
	}
	if err := json.Unmarshal(message, &envelope); err != nil || envelope.Type != "csrf-token" {
		_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(wsCSRFRefusedCloseCode, "CSRF token refused"), time.Now().Add(time.Second))
		_ = conn.Close()
		return
	}
	valid := false
	if s.cfg.DisableCSRF && session == nil {
		valid = true
	} else if session != nil && service.ValidateCSRF(session, envelope.Token) {
		valid = true
	}
	if !valid {
		_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(wsCSRFRefusedCloseCode, "CSRF token refused"), time.Now().Add(time.Second))
		_ = conn.Close()
		return
	}
	_ = conn.SetReadDeadline(time.Time{})
	s.ws.add(client)
	defer func() {
		s.ws.remove(client)
		_ = conn.Close()
	}()
	for {
		if _, _, err := conn.ReadMessage(); err != nil {
			return
		}
	}
}

var _ *model.Session
