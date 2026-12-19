package api

import (
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"

	"trilium-go/internal/model"
	"trilium-go/internal/service"
)

func (s *Server) registerAttachmentRoutes() {
	s.apiRoute(http.MethodGet, "/api/notes/{noteId}/attachments", s.handleGetAttachments)
	s.apiRoute(http.MethodPost, "/api/notes/{noteId}/attachments", s.handleSaveAttachment)
	s.apiRoute(http.MethodPost, "/api/notes/{noteId}/attachments/upload", s.handleUploadAttachment)
	s.apiRoute(http.MethodGet, "/api/attachments/{attachmentId}", s.handleGetAttachment)
	s.apiRoute(http.MethodGet, "/api/attachments/{attachmentId}/all", s.handleGetAllAttachments)
	s.apiRoute(http.MethodDelete, "/api/attachments/{attachmentId}", s.handleDeleteAttachment)
	s.apiRoute(http.MethodPut, "/api/attachments/{attachmentId}/rename", s.handleRenameAttachment)
	s.apiRoute(http.MethodGet, "/api/attachments/{attachmentId}/blob", s.handleGetAttachmentBlob)
}

func (s *Server) handleGetAttachments(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	return s.svc.GetAttachments(r.Context(), pathParam(r, "noteId"))
}

func (s *Server) handleSaveAttachment(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	body, err := readJSONMap(r)
	if err != nil {
		return nil, err
	}
	data, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	var params service.AttachmentSaveParams
	if err := json.Unmarshal(data, &params); err != nil {
		return nil, service.Validation("Invalid attachment payload.")
	}
	matchBy := r.URL.Query().Get("matchBy")
	if matchBy != "attachmentId" && matchBy != "title" {
		matchBy = ""
	}
	_, hasBlob := body["blobId"]
	keepOther := bodyBool(body, "keepOther", false)
	if !hasBlob && keepOther {
		return nil, service.Validation("A save that keeps its version needs its 'blobId'.")
	}
	if hasBlob {
		if _, ok := body["blobId"].(string); !ok {
			return nil, service.Validation("Expected the 'blobId' that the attachment was read at.")
		}
	}
	result, err := s.svc.SaveAttachment(r.Context(), pathParam(r, "noteId"), params, keepOther, matchBy)
	if err != nil {
		return nil, err
	}
	if !hasBlob {
		return nil, nil
	}
	return result, nil
}

func (s *Server) handleGetAttachment(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	att, err := s.svc.GetAttachmentOrThrow(r.Context(), pathParam(r, "attachmentId"))
	if err != nil {
		return nil, err
	}
	return service.AttachmentPOJO(att), nil
}

func (s *Server) handleGetAllAttachments(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	return s.svc.GetAllAttachmentsOfOwner(r.Context(), pathParam(r, "attachmentId"))
}

func (s *Server) handleDeleteAttachment(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	return nil, s.svc.DeleteAttachment(r.Context(), pathParam(r, "attachmentId"))
}

func (s *Server) handleRenameAttachment(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	body, err := readJSONMap(r)
	if err != nil {
		return nil, err
	}
	title, _ := body["title"].(string)
	if err := s.svc.RenameAttachment(r.Context(), pathParam(r, "attachmentId"), title); err != nil {
		return nil, err
	}
	return nil, nil
}

func (s *Server) handleGetAttachmentBlob(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	return s.svc.GetBlobPojo(r.Context(), "attachments", pathParam(r, "attachmentId"))
}

func (s *Server) handleUploadAttachment(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		return nil, service.Validation("Missing attachment data.")
	}
	file, header, err := r.FormFile("upload")
	if err != nil {
		return map[string]any{"uploaded": false, "message": "Missing attachment data."}, nil
	}
	defer file.Close()
	content, err := io.ReadAll(file)
	if err != nil {
		return nil, err
	}
	filename := header.Filename
	if filename == "" {
		filename = "attachment"
	}
	mimeType := header.Header.Get("Content-Type")
	if mimeType == "" || mimeType == "application/octet-stream" {
		if detected := mime.TypeByExtension(filepath.Ext(filename)); detected != "" {
			mimeType = detected
		} else {
			mimeType = http.DetectContentType(content)
		}
	}
	mimeType = strings.Split(mimeType, ";")[0]
	noteID := pathParam(r, "noteId")
	isImage := strings.HasPrefix(mimeType, "image/")
	role := "file"
	if isImage {
		role = "image"
	}
	params := service.AttachmentSaveParams{
		Role: role, Mime: mimeType, Title: filename, Content: string(content),
	}
	if _, err := s.svc.SaveAttachment(r.Context(), noteID, params, false, ""); err != nil {
		return nil, err
	}
	attachments, err := s.svc.GetAttachments(r.Context(), noteID)
	if err != nil {
		return nil, err
	}
	attachmentID := ""
	for _, row := range attachments {
		if title, _ := row["title"].(string); title == filename {
			if id, _ := row["attachmentId"].(string); id != "" {
				attachmentID = id
			}
		}
	}
	if attachmentID == "" && len(attachments) > 0 {
		attachmentID, _ = attachments[len(attachments)-1]["attachmentId"].(string)
	}
	isLinkRequested := queryBool(r, "link")
	var linkURL string
	if isLinkRequested || !isImage {
		linkURL = "#root/" + noteID + "?viewMode=attachments&attachmentId=" + attachmentID
	} else {
		linkURL = "api/attachments/" + attachmentID + "/image/" + url.PathEscape(filename)
	}
	return map[string]any{"uploaded": true, "url": linkURL}, nil
}

var _ = mime.ParseMediaType
