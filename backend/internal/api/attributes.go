package api

import (
	"encoding/json"
	"net/http"

	"trilium-go/internal/model"
	"trilium-go/internal/service"
)

func (s *Server) registerAttributeRoutes() {
	s.apiRoute(http.MethodGet, "/api/notes/{noteId}/attributes", s.handleGetNoteAttributes)
	s.apiRoute(http.MethodPost, "/api/notes/{noteId}/attributes", s.handleAddNoteAttribute)
	s.apiRoute(http.MethodPut, "/api/notes/{noteId}/attributes", s.handleUpdateNoteAttributes)
	s.apiRoute(http.MethodPut, "/api/notes/{noteId}/attribute", s.handleUpdateNoteAttribute)
	s.apiRoute(http.MethodPut, "/api/notes/{noteId}/set-attribute", s.handleSetNoteAttribute)
	s.apiRoute(http.MethodPut, "/api/notes/{noteId}/relations/{name}/to/{targetNoteId}", s.handleCreateRelation)
	s.apiRoute(http.MethodDelete, "/api/notes/{noteId}/relations/{name}/to/{targetNoteId}", s.handleDeleteRelation)
	s.apiRoute(http.MethodDelete, "/api/notes/{noteId}/attributes/{attributeId}", s.handleDeleteNoteAttribute)
	s.apiRoute(http.MethodGet, "/api/attribute-names/{$}", s.handleGetAttributeNames)
	s.apiRoute(http.MethodGet, "/api/attribute-names", s.handleGetAttributeNames)
	s.apiRoute(http.MethodGet, "/api/attribute-values/{attributeName}", s.handleGetAttributeValues)
}

func (s *Server) handleGetNoteAttributes(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	attrs, err := s.svc.GetNoteAttributes(r.Context(), pathParam(r, "noteId"))
	if err != nil {
		return nil, err
	}
	if attrs == nil {
		attrs = []*model.Attribute{}
	}
	out := make([]map[string]any, 0, len(attrs))
	for _, attr := range attrs {
		out = append(out, service.AttributePOJO(attr))
	}
	return out, nil
}

func attributeParamsFromBody(body map[string]any) (service.AttributeInputParams, error) {
	data, err := json.Marshal(body)
	if err != nil {
		return service.AttributeInputParams{}, err
	}
	var params service.AttributeInputParams
	if err := json.Unmarshal(data, &params); err != nil {
		return service.AttributeInputParams{}, service.Validation("Invalid attribute payload.")
	}
	if params.Type == "" {
		params.Type = "label"
	}
	return params, nil
}

func (s *Server) handleAddNoteAttribute(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	body, err := readJSONMap(r)
	if err != nil {
		return nil, err
	}
	params, err := attributeParamsFromBody(body)
	if err != nil {
		return nil, err
	}
	if _, err := s.svc.CreateAttribute(r.Context(), pathParam(r, "noteId"), params); err != nil {
		return nil, err
	}
	return nil, nil
}

func (s *Server) handleUpdateNoteAttribute(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	body, err := readJSONMap(r)
	if err != nil {
		return nil, err
	}
	params, err := attributeParamsFromBody(body)
	if err != nil {
		return nil, err
	}
	return s.svc.UpdateAttribute(r.Context(), pathParam(r, "noteId"), params)
}

func (s *Server) handleSetNoteAttribute(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	body, err := readJSONMap(r)
	if err != nil {
		return nil, err
	}
	params, err := attributeParamsFromBody(body)
	if err != nil {
		return nil, err
	}
	if err := s.svc.SetAttribute(r.Context(), pathParam(r, "noteId"), params); err != nil {
		return nil, err
	}
	return nil, nil
}

func (s *Server) handleDeleteNoteAttribute(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	return nil, s.svc.DeleteAttribute(r.Context(), pathParam(r, "noteId"), pathParam(r, "attributeId"))
}

func (s *Server) handleUpdateNoteAttributes(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	var params []service.AttributeInputParams
	if err := decodeJSON(r, &params); err != nil {
		return nil, err
	}
	if params == nil {
		return nil, service.Validation("Expected an array of attributes.")
	}
	if err := s.svc.UpdateAttributesList(r.Context(), pathParam(r, "noteId"), params, false); err != nil {
		return nil, err
	}
	return nil, nil
}

func (s *Server) handleGetAttributeNames(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	query := r.URL.Query()
	if _, ok := query["type"]; !ok {
		return nil, service.Validation("Invalid data type.")
	}
	if _, ok := query["query"]; !ok {
		return nil, service.Validation("Invalid data type.")
	}
	return s.svc.GetAttributeNames(r.Context(), query.Get("type"), query.Get("query"))
}

func (s *Server) handleGetAttributeValues(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	return s.svc.GetAttributeValues(r.Context(), pathParam(r, "attributeName"))
}

func (s *Server) handleCreateRelation(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	attr, err := s.svc.SetRelation(r.Context(), pathParam(r, "noteId"), pathParam(r, "name"), pathParam(r, "targetNoteId"))
	if err != nil {
		return nil, err
	}
	return service.AttributePOJO(attr), nil
}

func (s *Server) handleDeleteRelation(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	return nil, s.svc.DeleteRelation(r.Context(), pathParam(r, "noteId"), pathParam(r, "name"), pathParam(r, "targetNoteId"))
}
