package api

import (
	"net/http"

	"trilium-go/internal/model"
	"trilium-go/internal/service"
)

func (s *Server) registerBranchRoutes() {
	s.apiRoute(http.MethodPut, "/api/branches/{branchId}/move-before/{beforeBranchId}", s.handleMoveBranchBefore)
	s.apiRoute(http.MethodPut, "/api/branches/{branchId}/move-after/{afterBranchId}", s.handleMoveBranchAfter)
	s.apiRoute(http.MethodPut, "/api/branches/{branchId}/expanded/{expanded}", s.handleSetExpanded)
	s.apiRoute(http.MethodPut, "/api/branches/{branchId}/expanded-subtree/{expanded}", s.handleSetExpandedForSubtree)
	s.apiRoute(http.MethodDelete, "/api/branches/{branchId}", s.handleDeleteBranch)
	s.apiRoute(http.MethodPut, "/api/branches/{first}/{second}", s.handleBranchTwoSegment)
	s.apiRoute(http.MethodPut, "/api/branches/set-prefix-batch", s.handleSetPrefixBatch)
}

func (s *Server) handleMoveBranchesToParent(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	body, err := readJSONMap(r)
	if err != nil {
		return nil, err
	}
	ids, err := stringSlice(body["branchIds"], "branchIds must be an array")
	if err != nil {
		return nil, err
	}
	return s.svc.MoveBranchesToParent(r.Context(), pathParam(r, "parentBranchId"), ids)
}

func (s *Server) handleMoveBranchBefore(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	return s.svc.MoveBranchBeforeNote(r.Context(), pathParam(r, "branchId"), pathParam(r, "beforeBranchId"))
}

func (s *Server) handleMoveBranchAfter(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	return s.svc.MoveBranchAfterNote(r.Context(), pathParam(r, "branchId"), pathParam(r, "afterBranchId"))
}

func (s *Server) handleSetExpanded(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	expanded := parseParamInt(pathParam(r, "expanded")) != 0
	if err := s.svc.SetExpanded(r.Context(), pathParam(r, "branchId"), expanded); err != nil {
		return nil, err
	}
	return nil, nil
}

func (s *Server) handleSetExpandedForSubtree(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	expanded := pathParam(r, "expanded") == "1"
	branchIDs, err := s.svc.SetExpandedForSubtree(r.Context(), pathParam(r, "branchId"), expanded)
	if err != nil {
		return nil, err
	}
	return map[string]any{"branchIds": branchIDs}, nil
}

func (s *Server) handleDeleteBranch(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	noteDeleted, err := s.svc.DeleteBranch(r.Context(), pathParam(r, "branchId"), queryBool(r, "last"), queryBool(r, "eraseNotes"))
	if err != nil {
		return nil, err
	}
	return map[string]any{"noteDeleted": noteDeleted}, nil
}

func (s *Server) handleBranchTwoSegment(w http.ResponseWriter, r *http.Request, session *model.Session) (any, error) {
	first := pathParam(r, "first")
	second := pathParam(r, "second")
	if first == "move-to" {
		body, err := readJSONMap(r)
		if err != nil {
			return nil, err
		}
		ids, err := stringSlice(body["branchIds"], "branchIds must be an array")
		if err != nil {
			return nil, err
		}
		return s.svc.MoveBranchesToParent(r.Context(), second, ids)
	}
	if second == "set-prefix" {
		body, err := readJSONMap(r)
		if err != nil {
			return nil, err
		}
		prefix := optionalPrefix(body)
		if err := s.svc.SetPrefix(r.Context(), first, prefix); err != nil {
			return nil, err
		}
		return nil, nil
	}
	return nil, service.NotFound("Route not found.")
}

func (s *Server) handleSetPrefix(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	body, err := readJSONMap(r)
	if err != nil {
		return nil, err
	}
	prefix := optionalPrefix(body)
	if err := s.svc.SetPrefix(r.Context(), pathParam(r, "branchId"), prefix); err != nil {
		return nil, err
	}
	return nil, nil
}

func (s *Server) handleSetPrefixBatch(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	body, err := readJSONMap(r)
	if err != nil {
		return nil, err
	}
	ids, err := stringSlice(body["branchIds"], "branchIds must be an array")
	if err != nil {
		return nil, err
	}
	if raw, exists := body["prefix"]; exists && raw != nil {
		if _, ok := raw.(string); !ok {
			return nil, service.Validation("prefix must be a string or null")
		}
	}
	count, err := s.svc.SetPrefixBatch(r.Context(), ids, optionalPrefix(body))
	if err != nil {
		return nil, err
	}
	return map[string]any{"success": true, "count": count}, nil
}
