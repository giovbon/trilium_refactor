package api

import (
	"bytes"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"trilium-go/internal/model"
	"trilium-go/internal/service"
)

func (s *Server) registerFileRoutes() {
	s.route(http.MethodGet, "/api/notes/{noteId}/open", s.handleOpenNote, true, false)
	s.route(http.MethodGet, "/api/notes/{noteId}/open-partial", s.handleOpenNotePartial, true, false)
	s.route(http.MethodGet, "/api/attachments/{attachmentId}/open-partial", s.handleOpenAttachmentPartial, true, false)
	s.route(http.MethodGet, "/api/notes/{noteId}/download", s.handleDownloadNote, true, false)
	s.route(http.MethodGet, "/api/notes/download/{noteId}", s.handleDownloadNote, true, false)
	s.route(http.MethodGet, "/api/attachments/{attachmentId}/open", s.handleOpenAttachment, true, false)
	s.route(http.MethodGet, "/api/attachments/{attachmentId}/download", s.handleDownloadAttachment, true, false)
	s.route(http.MethodGet, "/api/attachments/download/{attachmentId}", s.handleDownloadAttachment, true, false)
	s.route(http.MethodGet, "/api/revisions/{revisionId}/download", s.handleDownloadRevision, true, false)
	s.route(http.MethodPut, "/api/notes/{noteId}/file", s.handleUpdateFile, true, true)
	s.route(http.MethodPut, "/api/attachments/{attachmentId}/file", s.handleUpdateAttachmentFile, true, true)

	s.route(http.MethodGet, "/api/images/{noteId}/{filename}", s.handleNoteImage, true, false)
	s.route(http.MethodGet, "/api/notes/{noteId}/image/{filename}", s.handleNoteImage, true, false)
	s.route(http.MethodGet, "/api/revisions/{revisionId}/image/{filename}", s.handleRevisionImage, true, false)
	s.route(http.MethodGet, "/api/attachments/{attachmentId}/image/{filename}", s.handleAttachmentImage, true, false)
	s.route(http.MethodPut, "/api/images/{noteId}", s.handleUpdateImage, true, true)
}

func writeTextError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(message))
}

func (s *Server) serveBytes(w http.ResponseWriter, r *http.Request, data []byte, mimeType string, download bool, title string) {
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	w.Header().Set("Content-Type", mimeType)
	if download {
		w.Header().Set("Content-Disposition", "attachment; filename=\""+strings.ReplaceAll(title, "\"", "")+"\"")
	}
	w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
	http.ServeContent(w, r, title, time.Time{}, bytes.NewReader(data))
}

func (s *Server) handleOpenNote(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	return s.serveNoteFile(w, r, pathParam(r, "noteId"), false)
}

func (s *Server) handleOpenNotePartial(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	return s.serveNoteFile(w, r, pathParam(r, "noteId"), false)
}

func (s *Server) handleDownloadNote(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	return s.serveNoteFile(w, r, pathParam(r, "noteId"), true)
}

func (s *Server) serveNoteFile(w http.ResponseWriter, r *http.Request, noteID string, download bool) (any, error) {
	data, note, err := s.svc.GetNoteContent(r.Context(), noteID)
	if err != nil {
		writeTextError(w, http.StatusNotFound, fmt.Sprintf("Note '%s' doesn't exist.", noteID))
		return handledResult, nil
	}
	if note.IsProtected {
		writeTextError(w, http.StatusUnauthorized, "Protected session not available")
		return handledResult, nil
	}
	title := fileTitle(note.Title, note.Type, note.Mime)
	s.serveBytes(w, r, data, note.Mime, download, title)
	return handledResult, nil
}

func (s *Server) handleOpenAttachment(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	return s.serveAttachmentFile(w, r, pathParam(r, "attachmentId"), false)
}

func (s *Server) handleOpenAttachmentPartial(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	return s.serveAttachmentFile(w, r, pathParam(r, "attachmentId"), false)
}

func (s *Server) handleDownloadAttachment(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	return s.serveAttachmentFile(w, r, pathParam(r, "attachmentId"), true)
}

func (s *Server) serveAttachmentFile(w http.ResponseWriter, r *http.Request, attachmentID string, download bool) (any, error) {
	data, att, err := s.svc.GetAttachmentContent(r.Context(), attachmentID)
	if err != nil {
		writeTextError(w, http.StatusNotFound, fmt.Sprintf("Attachment '%s' doesn't exist.", attachmentID))
		return handledResult, nil
	}
	if att.IsProtected {
		writeTextError(w, http.StatusUnauthorized, "Protected session not available")
		return handledResult, nil
	}
	title := att.Title
	if title == "" {
		title = attachmentID
	}
	s.serveBytes(w, r, data, att.Mime, download, title)
	return handledResult, nil
}

func (s *Server) handleDownloadRevision(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	data, rev, err := s.svc.GetRevisionContentBytes(r.Context(), pathParam(r, "revisionId"))
	if err != nil {
		writeTextError(w, http.StatusNotFound, "Revision not found")
		return handledResult, nil
	}
	if rev.IsProtected {
		writeTextError(w, http.StatusUnauthorized, "Protected session not available")
		return handledResult, nil
	}
	title := fileTitle(rev.Title, rev.Type, rev.Mime)
	s.serveBytes(w, r, data, rev.Mime, true, title)
	return handledResult, nil
}

func (s *Server) handleNoteImage(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	data, note, err := s.svc.GetNoteContent(r.Context(), pathParam(r, "noteId"))
	if err != nil {
		w.Header().Set("Content-Type", "image/png")
		w.WriteHeader(http.StatusNotFound)
		return handledResult, nil
	}
	if !isImageLikeNote(note) {
		w.WriteHeader(http.StatusBadRequest)
		return handledResult, nil
	}
	if note.IsProtected {
		writeTextError(w, http.StatusUnauthorized, "Protected session not available")
		return handledResult, nil
	}
	s.serveBytes(w, r, data, note.Mime, false, note.Title)
	return handledResult, nil
}

func isImageLikeNote(note *model.Note) bool {
	switch note.Type {
	case "image", "canvas", "mermaid", "mindMap", "spreadsheet", "plugin":
		return true
	}
	return strings.HasPrefix(note.Mime, "image/")
}

func (s *Server) handleRevisionImage(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	data, rev, err := s.svc.GetRevisionContentBytes(r.Context(), pathParam(r, "revisionId"))
	if err != nil {
		w.WriteHeader(http.StatusNotFound)
		return handledResult, nil
	}
	if rev.IsProtected {
		writeTextError(w, http.StatusUnauthorized, "Protected session not available")
		return handledResult, nil
	}
	s.serveBytes(w, r, data, rev.Mime, false, rev.Title)
	return handledResult, nil
}

func (s *Server) handleAttachmentImage(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	data, att, err := s.svc.GetAttachmentContent(r.Context(), pathParam(r, "attachmentId"))
	if err != nil {
		w.Header().Set("Content-Type", "image/png")
		w.WriteHeader(http.StatusNotFound)
		return handledResult, nil
	}
	if !strings.HasPrefix(att.Mime, "image/") {
		writeTextError(w, http.StatusBadRequest, fmt.Sprintf("Attachment '%s' has role '%s', but a picture was expected.", att.AttachmentID, att.Role))
		return handledResult, nil
	}
	s.serveBytes(w, r, data, att.Mime, false, att.Title)
	return handledResult, nil
}

func (s *Server) handleUpdateFile(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		return map[string]any{"uploaded": false, "message": "Missing file."}, nil
	}
	file, header, err := r.FormFile("upload")
	if err != nil {
		return map[string]any{"uploaded": false, "message": "Missing file."}, nil
	}
	defer file.Close()
	data, err := io.ReadAll(file)
	if err != nil {
		return nil, err
	}
	noteID := pathParam(r, "noteId")
	note, err := s.svc.GetNoteOrThrow(r.Context(), noteID)
	if err != nil {
		return nil, err
	}
	if r.URL.Query().Get("replace") != "1" {
		if _, err := s.svc.SaveRevision(r.Context(), noteID, ""); err != nil {
			return nil, err
		}
	}
	mimeType := strings.ToLower(strings.Split(header.Header.Get("Content-Type"), ";")[0])
	if mimeType == "" || mimeType == "application/octet-stream" {
		if detected := mime.TypeByExtension(filepath.Ext(header.Filename)); detected != "" {
			mimeType = strings.ToLower(strings.Split(detected, ";")[0])
		} else {
			mimeType = strings.ToLower(http.DetectContentType(data))
		}
	}
	if note.Mime != mimeType {
		if _, err := s.svc.SetNoteTypeMime(r.Context(), noteID, note.Type, mimeType); err != nil {
			return nil, err
		}
	}
	if _, err := s.svc.UpdateNoteData(r.Context(), noteID, string(data), nil, nil); err != nil {
		return nil, err
	}
	if err := s.svc.SetAttribute(r.Context(), noteID, service.AttributeInputParams{Type: "label", Name: "originalFileName", Value: header.Filename}); err != nil {
		return nil, err
	}
	updated, _ := s.svc.GetNoteOrThrow(r.Context(), noteID)
	blobID := ""
	if updated != nil {
		blobID = updated.BlobID
	}
	return map[string]any{"uploaded": true, "blobId": blobID}, nil
}

func (s *Server) handleUpdateAttachmentFile(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		return map[string]any{"uploaded": false, "message": "Missing file."}, nil
	}
	file, header, err := r.FormFile("upload")
	if err != nil {
		return map[string]any{"uploaded": false, "message": "Missing file."}, nil
	}
	defer file.Close()
	data, err := io.ReadAll(file)
	if err != nil {
		return nil, err
	}
	attachmentID := pathParam(r, "attachmentId")
	att, err := s.svc.GetAttachmentOrThrow(r.Context(), attachmentID)
	if err != nil {
		return nil, err
	}
	if _, err := s.svc.SaveRevision(r.Context(), att.OwnerID, ""); err != nil {
		return nil, err
	}
	mimeType := strings.ToLower(strings.Split(header.Header.Get("Content-Type"), ";")[0])
	if mimeType == "" || mimeType == "application/octet-stream" {
		if detected := mime.TypeByExtension(filepath.Ext(header.Filename)); detected != "" {
			mimeType = strings.ToLower(strings.Split(detected, ";")[0])
		} else {
			mimeType = strings.ToLower(http.DetectContentType(data))
		}
	}
	params := service.AttachmentSaveParams{
		AttachmentID: attachmentID, Role: att.Role, Mime: mimeType, Title: att.Title, Content: string(data), Position: att.Position,
	}
	if _, err := s.svc.SaveAttachment(r.Context(), att.OwnerID, params, false, "attachmentId"); err != nil {
		return nil, err
	}
	updated, _ := s.svc.GetAttachmentOrThrow(r.Context(), attachmentID)
	blobID := ""
	if updated != nil {
		blobID = updated.BlobID
	}
	return map[string]any{"uploaded": true, "blobId": blobID}, nil
}

func (s *Server) handleUpdateImage(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		return map[string]any{"uploaded": false, "message": "Missing image data."}, nil
	}
	file, header, err := r.FormFile("upload")
	if err != nil {
		return map[string]any{"uploaded": false, "message": "Missing image data."}, nil
	}
	defer file.Close()
	data, err := io.ReadAll(file)
	if err != nil {
		return nil, err
	}
	noteID := pathParam(r, "noteId")
	note, err := s.svc.GetNoteOrThrow(r.Context(), noteID)
	if err != nil {
		return nil, err
	}
	mimeType := strings.ToLower(strings.Split(header.Header.Get("Content-Type"), ";")[0])
	if mimeType == "" || mimeType == "application/octet-stream" {
		if detected := mime.TypeByExtension(filepath.Ext(header.Filename)); detected != "" {
			mimeType = strings.ToLower(strings.Split(detected, ";")[0])
		} else {
			mimeType = strings.ToLower(http.DetectContentType(data))
		}
	}
	if note.Type != "image" || note.Mime != mimeType {
		if _, err := s.svc.SetNoteTypeMime(r.Context(), noteID, "image", mimeType); err != nil {
			return nil, err
		}
	}
	if _, err := s.svc.UpdateNoteData(r.Context(), noteID, string(data), nil, nil); err != nil {
		return nil, err
	}
	updated, _ := s.svc.GetNoteOrThrow(r.Context(), noteID)
	blobID := ""
	if updated != nil {
		blobID = updated.BlobID
	}
	return map[string]any{"uploaded": true, "blobId": blobID}, nil
}

func fileTitle(title, noteType, mimeType string) string {
	if title == "" {
		title = "note"
	}
	if filepath.Ext(title) != "" {
		return title
	}
	ext := ""
	switch mimeType {
	case "text/html":
		ext = ".html"
	case "text/markdown":
		ext = ".md"
	case "text/plain":
		ext = ".txt"
	case "application/pdf":
		ext = ".pdf"
	case "image/png":
		ext = ".png"
	case "image/jpeg":
		ext = ".jpg"
	case "image/gif":
		ext = ".gif"
	case "image/svg+xml":
		ext = ".svg"
	case "application/json":
		ext = ".json"
	default:
		if exts, _ := mime.ExtensionsByType(mimeType); len(exts) > 0 {
			ext = exts[0]
		}
	}
	if ext == "" && noteType == "code" {
		ext = ".txt"
	}
	return title + ext
}

var _ = url.PathEscape
