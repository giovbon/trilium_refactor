package api

import (
	"encoding/json"
	"math"
	"net/http"

	"trilium-go/internal/model"
	"trilium-go/internal/service"
)

func (s *Server) registerRevisionRoutes() {
	s.apiRoute(http.MethodGet, "/api/notes/{noteId}/revisions", s.handleGetRevisions)
	s.apiRoute(http.MethodDelete, "/api/notes/{noteId}/revisions", s.handleEraseAllRevisions)
	s.apiRoute(http.MethodPost, "/api/notes/{noteId}/revisions/draft", s.handleSaveDraftRevision)
	s.apiRoute(http.MethodPost, "/api/revisions/erase-all-excess-revisions", s.handleEraseAllExcessRevisions)
	s.apiRoute(http.MethodGet, "/api/revisions/{revisionId}", s.handleGetRevision)
	s.apiRoute(http.MethodGet, "/api/revisions/{revisionId}/blob", s.handleGetRevisionBlob)
	s.apiRoute(http.MethodDelete, "/api/revisions/{revisionId}", s.handleEraseRevision)
	s.apiRoute(http.MethodPatch, "/api/revisions/{revisionId}", s.handleUpdateRevisionDescription)
	s.apiRoute(http.MethodPost, "/api/revisions/{revisionId}/restore", s.handleRestoreRevision)
	s.apiRoute(http.MethodGet, "/api/edited-notes/{date}", s.handleGetEditedNotes)
}

func (s *Server) handleGetRevisions(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	return s.svc.GetRevisions(r.Context(), pathParam(r, "noteId"))
}

func (s *Server) handleEraseAllRevisions(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	return nil, s.svc.EraseRevisionsForNote(r.Context(), pathParam(r, "noteId"))
}

func (s *Server) handleSaveDraftRevision(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	body, err := readJSONMap(r)
	if err != nil {
		return nil, err
	}
	data, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	var req service.SaveDraftRequest
	if err := json.Unmarshal(data, &req); err != nil {
		return nil, service.Validation("Invalid draft payload.")
	}
	return s.svc.SaveDraftRevision(r.Context(), pathParam(r, "noteId"), req)
}

func (s *Server) handleEraseAllExcessRevisions(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	body, err := readJSONMap(r)
	if err != nil {
		return nil, err
	}
	var snapshots *int
	if raw, exists := body["snapshotsToKeep"]; exists && raw != nil {
		value, ok := raw.(float64)
		if !ok || value != math.Trunc(value) || value < -1 {
			return nil, service.Validation("snapshotsToKeep must be an integer of -1 (keep every snapshot) or above.")
		}
		n := int(value)
		snapshots = &n
	}
	var keepNamed *bool
	if raw, exists := body["keepNamedSnapshots"]; exists && raw != nil {
		value, ok := raw.(bool)
		if !ok {
			return nil, service.Validation("keepNamedSnapshots must be a boolean.")
		}
		keepNamed = &value
	}
	count, err := s.svc.EraseAllExcessRevisions(r.Context(), snapshots, keepNamed)
	if err != nil {
		return nil, err
	}
	return map[string]any{"erasedCount": count}, nil
}

func (s *Server) handleGetRevision(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	return s.svc.GetRevisionWithContent(r.Context(), pathParam(r, "revisionId"))
}

func (s *Server) handleGetRevisionBlob(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	return s.svc.GetBlobPojo(r.Context(), "revisions", pathParam(r, "revisionId"))
}

func (s *Server) handleEraseRevision(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	return nil, s.svc.EraseRevision(r.Context(), pathParam(r, "revisionId"))
}

func (s *Server) handleUpdateRevisionDescription(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	body, err := readJSONMap(r)
	if err != nil {
		return nil, err
	}
	description, ok := body["description"].(string)
	if !ok {
		return nil, service.Validation("Description must be a string.")
	}
	if err := s.svc.UpdateRevisionDescription(r.Context(), pathParam(r, "revisionId"), description); err != nil {
		return nil, err
	}
	return nil, nil
}

func (s *Server) handleRestoreRevision(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	return nil, s.svc.RestoreRevision(r.Context(), pathParam(r, "revisionId"))
}

func (s *Server) handleGetEditedNotes(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	hoisted := r.Header.Get("trilium-hoisted-note-id")
	if hoisted == "" {
		hoisted = "root"
	}
	return s.svc.GetEditedNotes(r.Context(), pathParam(r, "date"), hoisted)
}
