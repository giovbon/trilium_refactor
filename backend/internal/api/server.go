// Package api implements the HTTP and WebSocket transport of the Trilium Go backend.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"trilium-go/internal/config"
	"trilium-go/internal/model"
	"trilium-go/internal/service"
)

const (
	sessionCookieName = "trilium.sid"
	csrfCookieName    = "trilium-csrf"
)

type contextKey string

const sessionContextKey contextKey = "session"

// Server holds the service, config and HTTP router.
type Server struct {
	svc          *service.Service
	cfg          config.Config
	mux          *router
	h            http.Handler
	ws           *wsHub
	legacy       *url.URL
	legacyClient *http.Client
}

// New builds an API server bound to svc.
func New(svc *service.Service, cfg config.Config) *Server {
	s := &Server{svc: svc, cfg: cfg, mux: newRouter()}
	s.ws = newWSHub(svc)
	if cfg.LegacyBackendURL != "" {
		if parsed, err := url.Parse(cfg.LegacyBackendURL); err == nil && parsed.Scheme != "" && parsed.Host != "" {
			s.legacy = parsed
			s.legacyClient = &http.Client{
				CheckRedirect: func(req *http.Request, via []*http.Request) error {
					return http.ErrUseLastResponse
				},
			}
		}
	}
	s.mux.notFound = s.handleNotFound
	s.registerWebSocket()
	s.registerInternalRoutes()
	s.registerRoutes()
	s.h = s.middleware(s.mux)
	return s
}

// Handler returns the root HTTP handler.
func (s *Server) Handler() http.Handler { return s.h }

func (s *Server) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.applyCORS(w, r) {
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		next.ServeHTTP(w, r)
	})
}

func (s *Server) applyCORS(w http.ResponseWriter, r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return false
	}
	allowed := false
	for _, candidate := range s.cfg.CORSOrigins {
		if candidate == origin || candidate == "*" {
			allowed = true
			break
		}
	}
	if !allowed {
		return false
	}
	w.Header().Set("Access-Control-Allow-Origin", origin)
	w.Header().Set("Access-Control-Allow-Credentials", "true")
	w.Header().Set("Vary", "Origin")
	if r.Method == http.MethodOptions {
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, x-csrf-token, trilium-component-id, trilium-hoisted-note-id, trilium-local-now-datetime")
		w.WriteHeader(http.StatusNoContent)
		return true
	}
	return false
}

// apiHandler receives the resolved session (may be nil on open/setup databases).
type apiHandler func(w http.ResponseWriter, r *http.Request, session *model.Session) (any, error)

// authRequiredHandler is like apiHandler but refuses requests when auth is needed and absent.
func (s *Server) route(method, pattern string, fn apiHandler, auth bool, csrf bool) {
	s.mux.add(method, pattern, func(w http.ResponseWriter, r *http.Request) {
		ctx := context.Background()
		session := s.sessionFromRequest(r)
		if session != nil {
			r = r.WithContext(context.WithValue(r.Context(), sessionContextKey, session))
		}
		if auth {
			if err := s.requireAuth(ctx, session); err != nil {
				s.writeError(w, r, err)
				return
			}
		}
		if csrf {
			if err := s.requireCSRF(ctx, r, session); err != nil {
				s.writeError(w, r, err)
				return
			}
		}
		result, err := fn(w, r, session)
		if err != nil {
			s.writeError(w, r, err)
			return
		}
		if r.Context().Err() != nil {
			return
		}
		if s.legacy != nil && result != handledResult && r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
			s.notifyLegacyReload()
		}
		s.writeResult(w, r, result)
	})
}

func (s *Server) apiRoute(method, pattern string, fn apiHandler) {
	s.route(method, pattern, fn, true, true)
}

// apiRouteLegacy uses the Go implementation when no legacy backend is configured
// and transparently forwards the route to the Node legacy backend otherwise.
func (s *Server) apiRouteLegacy(method, pattern string, fn apiHandler) {
	if s.legacy != nil {
		s.route(method, pattern, func(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
			s.proxyLegacy(w, r)
			return handledResult, nil
		}, true, true)
		return
	}
	s.route(method, pattern, fn, true, true)
}

func (s *Server) rawRoute(method, pattern string, fn apiHandler, auth bool, csrf bool) {
	s.route(method, pattern, fn, auth, csrf)
}

func (s *Server) sessionFromRequest(r *http.Request) *model.Session {
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil || cookie.Value == "" {
		return nil
	}
	return s.svc.Authenticate(context.Background(), cookie.Value)
}

func (s *Server) requireAuth(ctx context.Context, session *model.Session) error {
	if !s.svc.IsInitialized(ctx) {
		return nil
	}
	if session == nil || session.Kind != "interactive" {
		return service.Unauthorized("Logged in session not found")
	}
	return nil
}

func (s *Server) requireCSRF(ctx context.Context, r *http.Request, session *model.Session) error {
	if s.cfg.DisableCSRF || !s.svc.IsInitialized(ctx) {
		return nil
	}
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return nil
	}
	// Non-browser setup requests before a password exists are allowed just
	// like the original route; once a session exists validate its token.
	token := r.Header.Get("x-csrf-token")
	if token == "" && strings.HasPrefix(r.Header.Get("Content-Type"), "application/x-www-form-urlencoded") {
		_ = r.ParseForm()
		token = r.FormValue("x-csrf-token")
	}
	if session == nil {
		if !s.svc.IsPasswordSet(ctx) && !s.svc.IsInitialized(ctx) {
			return nil
		}
		return service.Forbidden("Invalid CSRF token")
	}
	if !service.ValidateCSRF(session, token) {
		return service.Forbidden("Invalid CSRF token")
	}
	return nil
}

// writeResult implements the shared apiResultHandler: max change header, 204
// for nil/empty results, JSON otherwise.
func (s *Server) writeResult(w http.ResponseWriter, r *http.Request, result any) {
	if maxID, err := s.svc.MaxEntityChangeID(context.Background()); err == nil {
		w.Header().Set("trilium-max-entity-change-id", fmt.Sprintf("%d", maxID))
	}
	if result == nil || result == struct{}{} {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if resp, ok := result.(*response); ok {
		if resp.handled {
			return
		}
		if resp.noResult {
			w.WriteHeader(resp.status)
			return
		}
		result = resp.body
		if resp.status != 0 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(resp.status)
			_ = json.NewEncoder(w).Encode(result)
			return
		}
	}
	if str, ok := result.(string); ok {
		if w.Header().Get("Content-Type") == "" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
		}
		_, _ = io.WriteString(w, str)
		return
	}
	if w.Header().Get("Content-Type") == "" {
		w.Header().Set("Content-Type", "application/json")
	}
	_ = json.NewEncoder(w).Encode(result)
}

type response struct {
	status   int
	body     any
	noResult bool
	handled  bool
}

// handledResult tells the result writer that the handler already wrote the response.
var handledResult = &response{handled: true, status: http.StatusOK}

func (s *Server) writeError(w http.ResponseWriter, r *http.Request, err error) {
	if maxID, merr := s.svc.MaxEntityChangeID(context.Background()); merr == nil {
		w.Header().Set("trilium-max-entity-change-id", fmt.Sprintf("%d", maxID))
	}
	status := http.StatusInternalServerError
	body := map[string]any{"message": err.Error()}
	var appErr *service.Error
	if errors.As(err, &appErr) {
		status = appErr.Status
		body["message"] = appErr.Message
		for k, v := range appErr.Details {
			body[k] = v
		}
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func (s *Server) redirect(w http.ResponseWriter, r *http.Request, target string) {
	http.Redirect(w, r, target, http.StatusFound)
}

func decodeJSON(r *http.Request, dst any) error {
	if r.Body == nil {
		return nil
	}
	data, err := io.ReadAll(r.Body)
	if err != nil {
		return err
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return nil
	}
	if err := json.Unmarshal(data, dst); err != nil {
		return service.Validation("Invalid JSON body: %v", err)
	}
	return nil
}

func readJSONMap(r *http.Request) (map[string]any, error) {
	body := map[string]any{}
	if err := decodeJSON(r, &body); err != nil {
		return nil, err
	}
	if body == nil {
		body = map[string]any{}
	}
	return body, nil
}

func bodyString(body map[string]any, key string) string {
	if v, ok := body[key]; ok {
		if str, ok := v.(string); ok {
			return str
		}
		if v != nil {
			return fmt.Sprint(v)
		}
	}
	return ""
}

func bodyBool(body map[string]any, key string, fallback bool) bool {
	if v, ok := body[key]; ok {
		switch t := v.(type) {
		case bool:
			return t
		case string:
			return t == "true" || t == "1"
		case float64:
			return t != 0
		}
	}
	return fallback
}

func queryBool(r *http.Request, key string) bool {
	return r.URL.Query().Get(key) == "true"
}

func queryInt(r *http.Request, key string, fallback int) (int, error) {
	raw := r.URL.Query().Get(key)
	if raw == "" {
		return fallback, nil
	}
	var value int
	if _, err := fmt.Sscanf(raw, "%d", &value); err != nil {
		return fallback, service.Validation("'%s' must be an integer.", key)
	}
	return value, nil
}

// registerRoutes wires every supported endpoint. Handlers live in the other
// files of this package to keep the registration list readable.
func (s *Server) registerRoutes() {
	s.registerAuthRoutes()
	s.registerCoreRoutes()
	s.registerAttachmentRoutes()
	s.registerRevisionRoutes()
	s.registerAttributeRoutes()
	s.registerBranchRoutes()
	s.registerFileRoutes()
	s.registerMiscRoutes()
	s.registerStaticRoutes()
}

// Serve starts the HTTP server until ctx is cancelled or ListenAndServe fails.
func Serve(ctx context.Context, srv *Server, addr string) error {
	httpServer := &http.Server{Addr: addr, Handler: srv.Handler()}
	errCh := make(chan error, 1)
	go func() {
		log.Printf("Trilium Go backend listening on %s", addr)
		errCh <- httpServer.ListenAndServe()
	}()
	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5e9)
		defer cancel()
		_ = httpServer.Shutdown(shutdownCtx)
		return nil
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func cleanPath(p string) string {
	return filepath.Clean(p)
}
