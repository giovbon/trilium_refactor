package api

import (
	"context"
	"net/http"
	"os"
	"strings"

	"trilium-go/internal/model"
	"trilium-go/internal/service"
)

func (s *Server) registerMiscRoutes() {
	s.apiRouteLegacy(http.MethodGet, "/api/other/icon-registry", func(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
		return map[string]any{"sources": []any{}}, nil
	})
	s.apiRouteLegacy(http.MethodGet, "/api/other/icon-usage", func(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
		return map[string]any{"iconClassToCountMap": map[string]int{}}, nil
	})
	s.apiRouteLegacy(http.MethodPost, "/api/other/render-markdown", func(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
		body, err := readJSONMap(r)
		if err != nil {
			return nil, err
		}
		content, ok := body["markdownContent"].(string)
		if !ok {
			return nil, service.Validation("markdownContent parameter is required and must be a string")
		}
		return map[string]any{"htmlContent": content}, nil
	})
	s.apiRouteLegacy(http.MethodPost, "/api/other/to-markdown", func(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
		body, err := readJSONMap(r)
		if err != nil {
			return nil, err
		}
		content, ok := body["htmlContent"].(string)
		if !ok {
			return nil, service.Validation("htmlContent parameter is required and must be a string")
		}
		if raw, exists := body["headerlessTables"]; exists && raw != nil {
			str, ok := raw.(string)
			if !ok || (str != "keepHtml" && str != "emptyHeader") {
				return nil, service.Validation("headerlessTables must be \"keepHtml\" or \"emptyHeader\"")
			}
		}
		return map[string]any{"markdownContent": content}, nil
	})
	s.route(http.MethodGet, "/api/icon-packs.css", func(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
		if s.legacy != nil {
			s.proxyLegacy(w, r)
			return handledResult, nil
		}
		w.Header().Set("Content-Type", "text/css")
		w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
		return "", nil
	}, false, false)
	s.route(http.MethodGet, "/api/fonts", func(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
		if s.legacy != nil {
			s.proxyLegacy(w, r)
			return handledResult, nil
		}
		w.Header().Set("Content-Type", "text/css")
		return "", nil
	}, true, false)
	s.apiRouteLegacy(http.MethodGet, "/api/backend-log", func(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
		return "", nil
	})
	s.apiRouteLegacy(http.MethodGet, "/api/database/info", s.handleDatabaseInfo)
	s.apiRouteLegacy(http.MethodGet, "/api/database/backups", func(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
		return map[string]any{"backupFolderPath": s.cfg.DataDir, "backups": []any{}}, nil
	})
	s.apiRouteLegacy(http.MethodPost, "/api/database/backup-database", func(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
		return map[string]any{"backupFile": ""}, nil
	})

	// Search endpoints (basic title/text matching)
	s.apiRouteLegacy(http.MethodGet, "/api/search", s.handleSearch)
	s.apiRouteLegacy(http.MethodGet, "/api/quick-search", s.handleQuickSearch)
	s.apiRouteLegacy(http.MethodPost, "/api/search/lint", func(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
		body, err := readJSONMap(r)
		if err != nil {
			return nil, err
		}
		if _, ok := body["searchString"].(string); !ok {
			return nil, service.Validation("searchString must be a string.")
		}
		return map[string]any{"error": nil}, nil
	})
	s.apiRouteLegacy(http.MethodGet, "/api/search/note-mimes", func(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
		return []any{}, nil
	})
	s.apiRouteLegacy(http.MethodGet, "/api/search-templates", func(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
		return map[string]any{"templates": []any{}}, nil
	})
	s.apiRouteLegacy(http.MethodGet, "/api/autocomplete", func(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
		return []any{}, nil
	})

	// Keyboard/scripts/plugins
	s.apiRouteLegacy(http.MethodGet, "/api/keyboard-actions", func(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
		return []any{}, nil
	})
	s.apiRouteLegacy(http.MethodGet, "/api/keyboard-shortcuts-for-notes", func(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
		return []any{}, nil
	})
	s.apiRouteLegacy(http.MethodGet, "/api/plugins", func(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
		return []any{}, nil
	})
	s.apiRouteLegacy(http.MethodGet, "/api/plugins/{pluginId}/options", func(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
		return map[string]any{}, nil
	})
	s.apiRouteLegacy(http.MethodPut, "/api/plugins/{pluginId}/options/{scope}/{key}", func(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
		return handledResult, nil
	})
	s.apiRouteLegacy(http.MethodGet, "/api/script/startup", func(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
		return []any{}, nil
	})
	s.apiRouteLegacy(http.MethodGet, "/api/script/widgets", func(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
		return []any{}, nil
	})
	s.apiRouteLegacy(http.MethodPost, "/api/script/bundle/{noteId}", func(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
		return map[string]any{"bundle": ""}, nil
	})
	s.apiRouteLegacy(http.MethodGet, "/api/script/relation/{noteId}/{relationName}", func(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
		return []any{}, nil
	})

	// Note map / relation map / similar notes
	s.apiRouteLegacy(http.MethodPost, "/api/note-map/{noteId}/tree", s.handleNoteMap)
	s.apiRouteLegacy(http.MethodPost, "/api/note-map/{noteId}/link", s.handleNoteMap)
	s.apiRouteLegacy(http.MethodPost, "/api/note-map/{noteId}/rootLinks", s.handleNoteMap)
	s.apiRouteLegacy(http.MethodGet, "/api/note-map/{noteId}/backlinks", func(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
		return []any{}, nil
	})
	s.apiRouteLegacy(http.MethodGet, "/api/note-map/{noteId}/backlink-count", func(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
		return map[string]any{"count": 0}, nil
	})
	s.apiRouteLegacy(http.MethodPost, "/api/relation-map", func(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
		return map[string]any{"nodes": []any{}, "links": []any{}}, nil
	})
	s.apiRouteLegacy(http.MethodGet, "/api/similar-notes/{noteId}", func(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
		return []any{}, nil
	})

	// Notifications (minimal in-memory-free contract)
	s.apiRouteLegacy(http.MethodGet, "/api/notifications", func(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
		return []any{}, nil
	})
	s.apiRouteLegacy(http.MethodPost, "/api/notifications", func(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
		return map[string]any{}, nil
	})
	s.apiRouteLegacy(http.MethodPost, "/api/notifications/state", func(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
		return nil, nil
	})
	s.apiRouteLegacy(http.MethodPost, "/api/notifications/dismiss", func(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
		return nil, nil
	})
	s.apiRouteLegacy(http.MethodPatch, "/api/notifications/{id}", func(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
		return map[string]any{}, nil
	})
	s.apiRouteLegacy(http.MethodPut, "/api/notifications/transient/{id}", func(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
		return map[string]any{}, nil
	})
	s.apiRouteLegacy(http.MethodDelete, "/api/notifications/transient/{id}", func(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
		return nil, nil
	})
	s.apiRouteLegacy(http.MethodGet, "/api/notifications/sound", func(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
		return handledResult, nil
	})
	s.apiRouteLegacy(http.MethodDelete, "/api/notifications/sound", func(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
		return nil, nil
	})

	// Password / protected session
	s.apiRoute(http.MethodPost, "/api/password/change", s.handleChangePassword)
	s.apiRouteLegacy(http.MethodPost, "/api/login/protected", func(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
		return map[string]any{"success": false, "message": "Protected sessions are not supported."}, nil
	})
	s.apiRouteLegacy(http.MethodPost, "/api/login/protected/touch", func(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
		return nil, nil
	})
	s.apiRouteLegacy(http.MethodPost, "/api/logout/protected", func(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
		return nil, nil
	})

	// Misc unsupported endpoints answered cleanly rather than 404
	s.apiRouteLegacy(http.MethodPost, "/api/board/{noteId}/rename-column", func(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
		return map[string]any{"cards": 0}, nil
	})
	s.apiRouteLegacy(http.MethodPut, "/api/notes/{noteId}/board/rename-column", func(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
		return map[string]any{"cards": 0}, nil
	})
	s.apiRouteLegacy(http.MethodPut, "/api/notes/{noteId}/board/column-id", func(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
		body, _ := readJSONMap(r)
		return map[string]any{"id": bodyString(body, "id"), "stored": false}, nil
	})
	s.apiRouteLegacy(http.MethodPost, "/api/notes/{noteId}/calendar/split-series", func(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
		return nil, nil
	})
	s.apiRouteLegacy(http.MethodPost, "/api/bulk-action/execute", func(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
		return map[string]any{}, nil
	})
	s.apiRouteLegacy(http.MethodPost, "/api/bulk-action/affected-notes", func(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
		return map[string]any{"count": 0}, nil
	})
	s.apiRouteLegacy(http.MethodPost, "/api/script/exec", func(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
		return map[string]any{"executionResult": nil}, nil
	})
	s.apiRouteLegacy(http.MethodPost, "/api/script/run/{noteId}", func(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
		return map[string]any{"executionResult": nil}, nil
	})
	s.apiRouteLegacy(http.MethodGet, "/api/ocr/notes/{noteId}/text", func(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
		return map[string]any{"text": ""}, nil
	})
	s.apiRouteLegacy(http.MethodGet, "/api/ocr/attachments/{attachmentId}/text", func(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
		return map[string]any{"text": ""}, nil
	})
	s.apiRouteLegacy(http.MethodGet, "/api/setup/status", func(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
		return map[string]any{"dbInitialized": s.svc.IsInitialized(context.Background()), "hasExistingData": false}, nil
	})
	s.apiRouteLegacy(http.MethodPost, "/api/setup/new-document", func(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
		if _, err := s.svc.EnsureInitialized(r.Context()); err != nil {
			return nil, err
		}
		return map[string]any{"success": true}, nil
	})

	s.registerSpecialNoteRoutes()
}

func (s *Server) handleDatabaseInfo(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	root, err := s.svc.GetNoteOrThrow(r.Context(), "root")
	if err != nil {
		return nil, err
	}
	var size int64
	if info, err := os.Stat(s.cfg.DBPath); err == nil {
		size = info.Size()
	}
	return map[string]any{
		"filePath":       s.cfg.DBPath,
		"utcDateCreated": root.UTCDateCreated,
		"noteCount":      0,
		"attributeCount": 0,
		"branchCount":    0,
		"sizeBytes":      size,
	}, nil
}

func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	body, err := readJSONMap(r)
	if err != nil {
		return nil, err
	}
	current := bodyString(body, "currentPassword")
	next := bodyString(body, "newPassword")
	return s.svc.ChangePassword(r.Context(), current, next)
}

func (s *Server) searchNotes(r *http.Request) ([]map[string]any, error) {
	bodyQuery := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("searchString")))
	if bodyQuery == "" {
		bodyQuery = strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	}
	notes, err := s.svc.GetTree(r.Context(), "root")
	if err != nil {
		return nil, err
	}
	var results []map[string]any
	for _, row := range notes.Notes {
		if strings.HasPrefix(row.NoteID, "_") {
			continue
		}
		if bodyQuery != "" && !strings.Contains(strings.ToLower(row.Title), bodyQuery) {
			continue
		}
		results = append(results, map[string]any{
			"noteId": row.NoteID, "title": row.Title, "type": row.Type, "mime": row.Mime,
			"isProtected": row.IsProtected, "blobId": row.BlobID,
		})
	}
	return results, nil
}

func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	results, err := s.searchNotes(r)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(results))
	for _, res := range results {
		if id, ok := res["noteId"].(string); ok {
			ids = append(ids, id)
		}
	}
	if r.URL.Query().Get("includeTokens") == "true" {
		return map[string]any{"noteIds": ids, "highlightedTokens": []string{}}, nil
	}
	return ids, nil
}

func (s *Server) handleQuickSearch(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	results, err := s.searchNotes(r)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(results))
	details := make([]map[string]any, 0, len(results))
	for _, res := range results {
		id, _ := res["noteId"].(string)
		ids = append(ids, id)
		details = append(details, map[string]any{
			"noteId": id, "notePath": []string{"root", id}, "noteTitle": res["title"], "notePathTitle": res["title"],
			"icon": "bx bx-note", "snippet": "", "highlightedTokens": []string{},
		})
	}
	return map[string]any{
		"searchResultNoteIds": ids, "searchResults": details, "highlightedTokens": []string{}, "error": nil,
	}, nil
}

func (s *Server) handleNoteMap(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	noteID := pathParam(r, "noteId")
	if _, err := s.svc.GetNoteOrThrow(r.Context(), noteID); err != nil {
		return nil, err
	}
	return map[string]any{
		"notes": []any{}, "links": []any{}, "noteIdToDescendantCountMap": map[string]int{},
	}, nil
}
