package api

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

func (s *Server) registerStaticRoutes() {
	s.mux.add(http.MethodGet, "/", s.handleStatic)
}

func (s *Server) handleStatic(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	if strings.HasPrefix(path, "/api/") || path == "/ws" {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"message":"Not found"}`))
		return
	}
	if s.cfg.FrontendDir == "" {
		if path == "/" || path == "/index.html" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
			_, _ = w.Write([]byte(`<!doctype html><html><head><title>Trilium</title></head><body><p>Trilium Go backend is running. Configure TRILIUM_GO_FRONTEND_DIR to serve the original frontend.</p></body></html>`))
			return
		}
		http.NotFound(w, r)
		return
	}
	root, err := filepath.Abs(s.cfg.FrontendDir)
	if err != nil {
		http.Error(w, "Frontend directory is invalid", http.StatusInternalServerError)
		return
	}
	rel := strings.TrimPrefix(filepath.Clean("/"+path), "/")
	if strings.HasSuffix(rel, "manifest.webmanifest") {
		w.Header().Set("Content-Type", "application/manifest+json")
	}
	candidates := []string{rel}
	switch rel {
	case "manifest.webmanifest", "robots.txt", "icon.png", "apple-touch-icon.png":
		candidates = append(candidates, "assets/"+rel)
	}
	if strings.HasPrefix(rel, "assets/v") {
		rest := strings.TrimPrefix(rel, "assets/v")
		if idx := strings.IndexByte(rest, '/'); idx >= 0 {
			candidates = append(candidates, rest[idx+1:])
		}
	}
	for _, candidate := range candidates {
		full := filepath.Join(root, candidate)
		if !strings.HasPrefix(full, root) {
			continue
		}
		info, err := os.Stat(full)
		if err == nil && !info.IsDir() {
			if candidate == "index.html" || path == "/" {
				w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
			}
			http.ServeFile(w, r, full)
			return
		}
	}
	// Asset-looking requests must 404 rather than receive the SPA HTML.
	ext := filepath.Ext(path)
	if ext != "" || strings.HasPrefix(path, "/src/") || strings.HasPrefix(path, "/assets/") ||
		strings.HasPrefix(path, "/stylesheets/") || strings.HasPrefix(path, "/fonts/") ||
		strings.HasPrefix(path, "/translations/") || strings.HasPrefix(path, "/node_modules/") {
		http.NotFound(w, r)
		return
	}
	if path == "/manifest.webmanifest" {
		w.Header().Set("Content-Type", "application/manifest+json")
	}
	// SPA fallback.
	index := filepath.Join(root, "index.html")
	if info, err := os.Stat(index); err == nil && !info.IsDir() {
		w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
		http.ServeFile(w, r, index)
		return
	}
	http.NotFound(w, r)
}
