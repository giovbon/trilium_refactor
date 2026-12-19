package api

import (
	"context"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"trilium-go/internal/service"
)

func (s *Server) registerInternalRoutes() {
	s.mux.add(http.MethodPost, "/internal/legacy/broadcast", func(w http.ResponseWriter, r *http.Request) {
		if s.cfg.LegacyBackendToken == "" || r.Header.Get("x-trilium-go-internal") != s.cfg.LegacyBackendToken {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		data, err := io.ReadAll(io.LimitReader(r.Body, 50<<20))
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if len(data) > 0 {
			s.ws.broadcastRaw(data)
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

func isLegacyFallbackPath(path string) bool {
	return path == "/api" || strings.HasPrefix(path, "/api/") ||
		strings.HasPrefix(path, "/etapi/") ||
		strings.HasPrefix(path, "/share/") ||
		path == "/mcp" || strings.HasPrefix(path, "/mcp/")
}

func (s *Server) handleNotFound(w http.ResponseWriter, r *http.Request) bool {
	if s.legacy != nil && isLegacyFallbackPath(r.URL.Path) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			session := s.sessionFromRequest(r)
			if err := s.requireAuth(r.Context(), session); err != nil {
				s.writeError(w, r, err)
				return true
			}
			if err := s.requireCSRF(r.Context(), r, session); err != nil {
				s.writeError(w, r, err)
				return true
			}
		}
		s.proxyLegacy(w, r)
		return true
	}
	return false
}

func (s *Server) proxyLegacy(w http.ResponseWriter, r *http.Request) {
	if s.legacy == nil {
		s.writeError(w, r, &service.Error{Status: http.StatusBadGateway, Message: "Legacy backend is not configured."})
		return
	}
	target := *s.legacy
	target.RawQuery = r.URL.RawQuery
	target.Path = singleJoiningSlash(s.legacy.Path, r.URL.Path)
	out, err := http.NewRequestWithContext(r.Context(), r.Method, target.String(), r.Body)
	if err != nil {
		s.writeError(w, r, &service.Error{Status: http.StatusBadGateway, Message: err.Error()})
		return
	}
	for key, values := range r.Header {
		lower := strings.ToLower(key)
		switch lower {
		case "connection", "proxy-connection", "keep-alive", "transfer-encoding", "upgrade", "te", "trailer", "host", "content-length":
			continue
		}
		for _, value := range values {
			out.Header.Add(key, value)
		}
	}
	out.Header.Set("x-trilium-go-internal", s.cfg.LegacyBackendToken)
	out.ContentLength = r.ContentLength
	client := s.legacyClient
	if client == nil {
		client = &http.Client{Timeout: 0, CheckRedirect: func(req *http.Request, via []*http.Request) error { return http.ErrUseLastResponse }}
		s.legacyClient = client
	}
	resp, err := client.Do(out)
	if err != nil {
		s.writeError(w, r, &service.Error{Status: http.StatusBadGateway, Message: "Legacy backend unavailable: " + err.Error()})
		return
	}
	defer resp.Body.Close()
	for key, values := range resp.Header {
		lower := strings.ToLower(key)
		if lower == "connection" || lower == "transfer-encoding" || lower == "keep-alive" || lower == "content-length" {
			continue
		}
		for _, value := range values {
			w.Header().Add(key, value)
		}
	}
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
}

func singleJoiningSlash(a, b string) string {
	aslash := strings.HasSuffix(a, "/")
	bslash := strings.HasPrefix(b, "/")
	switch {
	case aslash && bslash:
		return a + b[1:]
	case !aslash && !bslash:
		return a + "/" + b
	}
	return a + b
}

var _ = time.Second
var _ = url.URL{}

// notifyLegacyReload tells the temporary Node backend to refresh its in-memory
// becca cache after a mutation performed by the Go backend.
func (s *Server) notifyLegacyReload() {
	if s.legacy == nil {
		return
	}
	target := strings.TrimRight(s.cfg.LegacyBackendURL, "/") + "/internal/reload-becca"
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, nil)
	if err != nil {
		return
	}
	req.Header.Set("x-trilium-go-internal", s.cfg.LegacyBackendToken)
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		log.Printf("legacy backend reload failed: %v", err)
		return
	}
	_ = resp.Body.Close()
}
