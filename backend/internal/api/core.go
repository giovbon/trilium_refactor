package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"trilium-go/internal/model"
	"trilium-go/internal/service"
)

func (s *Server) registerCoreRoutes() {
	s.apiRoute(http.MethodGet, "/api/tree", s.handleGetTree)
	s.apiRoute(http.MethodPost, "/api/tree/load", s.handleLoadTree)

	s.apiRoute(http.MethodGet, "/api/options", s.handleGetOptions)
	s.apiRoute(http.MethodPut, "/api/options/{name}/{value}", s.handleUpdateOption)
	s.apiRoute(http.MethodPut, "/api/options", s.handleUpdateOptions)
	s.apiRoute(http.MethodGet, "/api/options/user-themes", s.handleUserThemes)
	s.apiRoute(http.MethodGet, "/api/options/user-fonts", s.handleUserFonts)

	s.apiRoute(http.MethodGet, "/api/notes/{noteId}", s.handleGetNote)
	s.apiRoute(http.MethodGet, "/api/notes/{noteId}/blob", s.handleGetNoteBlob)
	s.apiRoute(http.MethodGet, "/api/notes/{noteId}/metadata", s.handleGetNoteMetadata)
	s.apiRoute(http.MethodPost, "/api/notes/metadata", s.handleGetNotesMetadata)
	s.apiRoute(http.MethodPut, "/api/notes/{noteId}/data", s.handleUpdateNoteData)
	s.apiRoute(http.MethodDelete, "/api/notes/{noteId}", s.handleDeleteNote)
	s.apiRoute(http.MethodPut, "/api/notes/{noteId}/undelete", s.handleUndeleteNote)
	s.apiRoute(http.MethodPost, "/api/notes/{noteId}/revision", s.handleForceSaveRevision)
	s.apiRoute(http.MethodPost, "/api/notes/{parentNoteId}/children", s.handleCreateNote)
	s.apiRoute(http.MethodPut, "/api/notes/{noteId}/sort-children", s.handleSortChildren)
	s.apiRoute(http.MethodPut, "/api/notes/{noteId}/protect/{isProtected}", s.handleProtectNote)
	s.apiRoute(http.MethodPut, "/api/notes/{noteId}/type", s.handleSetNoteTypeMime)
	s.apiRoute(http.MethodPut, "/api/notes/{noteId}/title", s.handleChangeTitle)
	s.apiRoute(http.MethodPost, "/api/notes/{noteId}/duplicate/{parentNoteId}", s.handleDuplicateSubtree)
	s.apiRoute(http.MethodPost, "/api/notes/erase-deleted-notes-now", s.handleEraseDeletedNotesNow)
	s.apiRoute(http.MethodPost, "/api/notes/erase-unused-attachments-now", s.handleEraseUnusedAttachmentsNow)
	s.apiRoute(http.MethodPost, "/api/delete-notes-preview", s.handleDeleteNotesPreview)
	s.apiRoute(http.MethodPost, "/api/delete-notes", s.handleDeleteNotes)

	// Cloning
	s.apiRoute(http.MethodPut, "/api/notes/{noteId}/clone-to-branch/{parentBranchId}", s.handleCloneToBranch)
	s.apiRoute(http.MethodPut, "/api/notes/{noteId}/clone-to-note/{parentNoteId}", s.handleCloneToParent)
	s.apiRoute(http.MethodPut, "/api/notes/{noteId}/clone-after/{afterBranchId}", s.handleCloneAfter)
	s.apiRoute(http.MethodPut, "/api/notes/{noteId}/clone-before/{beforeBranchId}", s.handleCloneBefore)
	s.apiRoute(http.MethodPut, "/api/notes/{noteId}/toggle-in-parent/{parentNoteId}/{present}", s.handleToggleInParent)

	// Recent notes / changes / deleted notes / stats / app info
	s.apiRoute(http.MethodPost, "/api/recent-notes", s.handleAddRecentNote)
	s.apiRoute(http.MethodGet, "/api/recent-changes/{ancestorNoteId}", s.handleGetRecentChanges)
	s.apiRoute(http.MethodGet, "/api/recent-changes/{ancestorNoteId}/note-ids", s.handleGetRecentlyChangedNoteIDs)
	s.apiRoute(http.MethodGet, "/api/deleted-notes/{noteId}/metadata", s.handleGetDeletedNoteMetadata)
	s.apiRoute(http.MethodGet, "/api/deleted-notes/{noteId}/blob", s.handleGetDeletedNoteBlob)
	s.apiRoute(http.MethodGet, "/api/stats/note-size/{noteId}", s.handleGetNoteSize)
	s.apiRoute(http.MethodGet, "/api/stats/subtree-size/{noteId}", s.handleGetSubtreeSize)
	s.apiRoute(http.MethodGet, "/api/app-info", s.handleGetAppInfo)
}

func (s *Server) handleGetTree(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	noteID := r.URL.Query().Get("subTreeNoteId")
	if noteID == "" {
		noteID = "root"
	}
	return s.svc.GetTree(r.Context(), noteID)
}

func (s *Server) handleLoadTree(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	body, err := readJSONMap(r)
	if err != nil {
		return nil, err
	}
	ids, err := stringSlice(body["noteIds"], "Expected 'noteIds' to be an array of note IDs.")
	if err != nil {
		return nil, err
	}
	return s.svc.LoadTree(r.Context(), ids)
}

func (s *Server) handleGetOptions(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	if !s.svc.IsInitialized(r.Context()) {
		return nil, service.Validation("Options are not available before the database opens.")
	}
	return s.svc.OptionsForAPI(r.Context())
}

func (s *Server) handleUpdateOption(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	if !s.svc.IsInitialized(r.Context()) {
		return nil, service.Validation("Options are not available before the database opens.")
	}
	name := pathParam(r, "name")
	value := pathParam(r, "value")
	ok, err := s.svc.UpdateOption(r.Context(), name, value)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, service.Validation("not allowed option to change")
	}
	return nil, nil
}

func (s *Server) handleUpdateOptions(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	if !s.svc.IsInitialized(r.Context()) {
		return nil, service.Validation("Options are not available before the database opens.")
	}
	values := map[string]string{}
	if err := decodeJSON(r, &values); err != nil {
		return nil, err
	}
	if err := s.svc.UpdateOptions(r.Context(), values); err != nil {
		return nil, err
	}
	return nil, nil
}

func (s *Server) handleUserThemes(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	notes, err := s.svc.GetNotesWithLabel(r.Context(), "appTheme")
	if err != nil {
		return nil, err
	}
	out := make([]map[string]any, 0, len(notes))
	for _, note := range notes {
		attrs, _ := s.svc.GetNoteAttributes(r.Context(), note.NoteID)
		value := ""
		base := ""
		for _, a := range attrs {
			if a.NoteID == note.NoteID && a.Type == "label" && a.Name == "appTheme" {
				value = a.Value
			}
			if a.NoteID == note.NoteID && a.Type == "label" && a.Name == "appThemeBase" {
				base = a.Value
			}
		}
		if value == "" {
			value = strings.ToLower(strings.Map(func(r rune) rune {
				if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
					return r
				}
				return '-'
			}, note.Title))
		}
		entry := map[string]any{"val": value, "title": note.Title, "noteId": note.NoteID}
		if base != "" {
			entry["appThemeBase"] = base
		}
		out = append(out, entry)
	}
	return out, nil
}

func (s *Server) handleUserFonts(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	notes, err := s.svc.GetNotesWithLabel(r.Context(), "customFont")
	if err != nil {
		return nil, err
	}
	out := make([]map[string]any, 0, len(notes))
	for _, note := range notes {
		out = append(out, map[string]any{"noteId": note.NoteID, "title": note.Title, "blobId": note.BlobID})
	}
	return out, nil
}

func (s *Server) handleGetNote(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	note, err := s.svc.GetNoteOrThrow(r.Context(), pathParam(r, "noteId"))
	if err != nil {
		return nil, err
	}
	return service.NotePOJO(note), nil
}

func (s *Server) handleGetNoteBlob(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	return s.svc.GetBlobPojo(r.Context(), "notes", pathParam(r, "noteId"))
}

func (s *Server) handleGetNoteMetadata(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	return s.svc.GetNoteMetadata(r.Context(), pathParam(r, "noteId"))
}

func (s *Server) handleGetNotesMetadata(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	body, err := readJSONMap(r)
	if err != nil {
		return nil, err
	}
	ids, err := stringSlice(body["noteIds"], "Expected 'noteIds' to be an array of note IDs.")
	if err != nil {
		return nil, err
	}
	return s.svc.GetNotesMetadata(r.Context(), ids)
}

func (s *Server) handleUpdateNoteData(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	body, err := readJSONMap(r)
	if err != nil {
		return nil, err
	}
	content, ok := body["content"].(string)
	if !ok {
		return nil, service.Validation("Missing note content.")
	}
	attachments, err := decodeAttachments(body["attachments"])
	if err != nil {
		return nil, err
	}
	keepOther := bodyBool(body, "keepOther", false)
	baseRaw, hasBase := body["base"]
	if !hasBase || baseRaw == nil {
		if keepOther {
			return nil, service.Validation("A save that keeps its version needs the base it is based on.")
		}
		if _, err := s.svc.UpdateNoteData(r.Context(), pathParam(r, "noteId"), content, attachments, nil); err != nil {
			return nil, err
		}
		return nil, nil
	}
	baseMap, ok := baseRaw.(map[string]any)
	if !ok {
		return nil, service.Validation("Expected the 'blobId', the 'type' and the 'mime' of the base.")
	}
	blobID, _ := baseMap["blobId"].(string)
	noteType, _ := baseMap["type"].(string)
	mime, _ := baseMap["mime"].(string)
	if blobID == "" || !service.IsValidNoteType(noteType) || mime == "" {
		return nil, service.Validation("Expected the 'blobId', the 'type' and the 'mime' of the base.")
	}
	return s.svc.UpdateNoteData(r.Context(), pathParam(r, "noteId"), content, attachments, &service.SaveNoteBase{
		BlobID: blobID, Type: noteType, Mime: mime,
	})
}

func decodeAttachments(raw any) ([]service.AttachmentSaveParams, error) {
	if raw == nil {
		return nil, nil
	}
	data, err := json.Marshal(raw)
	if err != nil {
		return nil, service.Validation("Expected 'attachments' to be a list.")
	}
	var rows []service.AttachmentSaveParams
	if err := json.Unmarshal(data, &rows); err != nil {
		return nil, service.Validation("Expected 'attachments' to be a list.")
	}
	return rows, nil
}

func (s *Server) handleDeleteNote(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	if _, ok := r.URL.Query()["taskId"]; !ok {
		return nil, service.Validation("Missing or incorrect type for task ID.")
	}
	noteID := pathParam(r, "noteId")
	deleteID, err := s.svc.DeleteNote(r.Context(), noteID, "")
	if err != nil {
		return nil, err
	}
	if queryBool(r, "eraseNotes") {
		if err := s.svc.EraseNotesWithDeleteID(r.Context(), deleteID); err != nil {
			return nil, err
		}
	}
	return nil, nil
}

func (s *Server) handleUndeleteNote(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	body, err := readJSONMap(r)
	if err != nil {
		return nil, err
	}
	fallback := ""
	if raw, exists := body["fallbackParentNoteId"]; exists && raw != nil {
		str, ok := raw.(string)
		if !ok {
			return nil, service.Validation("'fallbackParentNoteId' must be a note id.")
		}
		fallback = str
	}
	return s.svc.UndeleteNote(r.Context(), pathParam(r, "noteId"), fallback)
}

func (s *Server) handleForceSaveRevision(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	body, err := readJSONMap(r)
	if err != nil {
		return nil, err
	}
	description := ""
	if s, ok := body["description"].(string); ok {
		description = s
	}
	rev, err := s.svc.SaveRevision(r.Context(), pathParam(r, "noteId"), description)
	if err != nil {
		return nil, err
	}
	return map[string]any{"revisionId": rev.RevisionID}, nil
}

func (s *Server) handleCreateNote(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	target := r.URL.Query().Get("target")
	if target != "into" && target != "after" && target != "before" {
		return nil, service.Validation("Invalid target type.")
	}
	targetBranchID := r.URL.Query().Get("targetBranchId")
	var params service.CreateNoteParams
	if err := decodeJSON(r, &params); err != nil {
		return nil, err
	}
	res, err := s.svc.CreateNote(r.Context(), pathParam(r, "parentNoteId"), params, target, targetBranchID)
	if err != nil {
		return nil, err
	}
	return map[string]any{"note": service.NotePOJO(res.Note), "branch": service.BranchPOJO(res.Branch)}, nil
}

func (s *Server) handleSortChildren(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	body, err := readJSONMap(r)
	if err != nil {
		return nil, err
	}
	sortBy := bodyString(body, "sortBy")
	if sortBy == "" {
		sortBy = "title"
	}
	reverse := bodyString(body, "sortDirection") == "desc"
	foldersFirst := bodyBool(body, "foldersFirst", false)
	natural := bodyBool(body, "sortNatural", false)
	if err := s.svc.SortChildren(r.Context(), pathParam(r, "noteId"), sortBy, reverse, foldersFirst, natural); err != nil {
		return nil, err
	}
	return nil, nil
}

func parseParamInt(value string) int {
	n, _ := strconv.Atoi(value)
	return n
}

func (s *Server) handleProtectNote(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	protect := parseParamInt(pathParam(r, "isProtected")) != 0
	subtree := parseParamInt(r.URL.Query().Get("subtree")) != 0
	if err := s.svc.ProtectNoteRecursively(r.Context(), pathParam(r, "noteId"), protect, subtree); err != nil {
		return nil, err
	}
	return nil, nil
}

func (s *Server) handleSetNoteTypeMime(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	body, err := readJSONMap(r)
	if err != nil {
		return nil, err
	}
	noteType := bodyString(body, "type")
	if !service.IsValidNoteType(noteType) {
		return nil, service.Validation("'%s' is not a valid note type", noteType)
	}
	mime := bodyString(body, "mime")
	if _, err := s.svc.SetNoteTypeMime(r.Context(), pathParam(r, "noteId"), noteType, mime); err != nil {
		return nil, err
	}
	return nil, nil
}

func (s *Server) handleChangeTitle(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	body, err := readJSONMap(r)
	if err != nil {
		return nil, err
	}
	title, ok := body["title"].(string)
	if !ok {
		return nil, service.Validation("Missing title.")
	}
	note, err := s.svc.ChangeTitle(r.Context(), pathParam(r, "noteId"), title)
	if err != nil {
		return nil, err
	}
	return service.NotePOJO(note), nil
}

func (s *Server) handleDuplicateSubtree(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	body, err := readJSONMap(r)
	if err != nil {
		return nil, err
	}
	withChildren := bodyBool(body, "withChildren", true)
	res, err := s.svc.DuplicateSubtree(r.Context(), pathParam(r, "noteId"), pathParam(r, "parentNoteId"), withChildren)
	if err != nil {
		return nil, err
	}
	return map[string]any{"note": service.NotePOJO(res.Note), "branch": service.BranchPOJO(res.Branch)}, nil
}

func (s *Server) handleEraseDeletedNotesNow(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	return nil, s.svc.EraseDeletedNotesNow(r.Context())
}

func (s *Server) handleEraseUnusedAttachmentsNow(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	if _, err := s.svc.EraseUnusedAttachmentsNow(r.Context()); err != nil {
		return nil, err
	}
	return nil, nil
}

func (s *Server) handleDeleteNotesPreview(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	body, err := readJSONMap(r)
	if err != nil {
		return nil, err
	}
	ids, err := stringSlice(body["branchIdsToDelete"], "Expected 'branchIdsToDelete' to be an array of branch IDs.")
	if err != nil {
		return nil, err
	}
	return s.svc.DeleteNotesPreview(r.Context(), ids, bodyBool(body, "deleteAllClones", false))
}

func (s *Server) handleDeleteNotes(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	body, err := readJSONMap(r)
	if err != nil {
		return nil, err
	}
	ids, err := stringSlice(body["branchIdsToDelete"], "'branchIdsToDelete' must be an array of branch IDs.")
	if err != nil {
		return nil, err
	}
	if _, ok := body["taskId"].(string); !ok {
		return nil, service.Validation("Missing or incorrect type for task ID.")
	}
	if err := s.svc.DeleteNotes(r.Context(), ids, bodyBool(body, "deleteAllClones", false), bodyBool(body, "eraseNotes", false)); err != nil {
		return nil, err
	}
	return nil, nil
}

func optionalPrefix(body map[string]any) *string {
	if raw, ok := body["prefix"]; ok && raw != nil {
		if str, ok := raw.(string); ok {
			return &str
		}
	}
	return nil
}

func (s *Server) handleCloneToBranch(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	body, err := readJSONMap(r)
	if err != nil {
		return nil, err
	}
	return s.svc.CloneNoteToBranch(r.Context(), pathParam(r, "noteId"), pathParam(r, "parentBranchId"), optionalPrefix(body))
}

func (s *Server) handleCloneToParent(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	body, err := readJSONMap(r)
	if err != nil {
		return nil, err
	}
	return s.svc.CloneNoteToParent(r.Context(), pathParam(r, "noteId"), pathParam(r, "parentNoteId"), optionalPrefix(body))
}

func (s *Server) handleCloneAfter(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	body, err := readJSONMap(r)
	if err != nil {
		return nil, err
	}
	return s.svc.CloneNoteAdjacent(r.Context(), pathParam(r, "noteId"), pathParam(r, "afterBranchId"), true, optionalPrefix(body))
}

func (s *Server) handleCloneBefore(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	body, err := readJSONMap(r)
	if err != nil {
		return nil, err
	}
	return s.svc.CloneNoteAdjacent(r.Context(), pathParam(r, "noteId"), pathParam(r, "beforeBranchId"), false, optionalPrefix(body))
}

func (s *Server) handleToggleInParent(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	return s.svc.ToggleNoteInParent(r.Context(), pathParam(r, "present") == "true", pathParam(r, "noteId"), pathParam(r, "parentNoteId"))
}

func (s *Server) handleAddRecentNote(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	body, err := readJSONMap(r)
	if err != nil {
		return nil, err
	}
	if err := s.svc.AddRecentNote(r.Context(), bodyString(body, "noteId"), bodyString(body, "notePath")); err != nil {
		return nil, err
	}
	return nil, nil
}

func (s *Server) handleGetRecentChanges(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	return s.svc.GetRecentChanges(r.Context(), pathParam(r, "ancestorNoteId"), queryBool(r, "deletedOnly"))
}

func (s *Server) handleGetRecentlyChangedNoteIDs(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	limit, err := strconv.Atoi(r.URL.Query().Get("limit"))
	if err != nil || limit <= 0 {
		return nil, service.Validation("'limit' must be a positive integer.")
	}
	return s.svc.GetRecentlyChangedNoteIDs(r.Context(), pathParam(r, "ancestorNoteId"), limit)
}

func (s *Server) handleGetDeletedNoteMetadata(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	return s.svc.GetDeletedNoteMetadata(r.Context(), pathParam(r, "noteId"))
}

func (s *Server) handleGetDeletedNoteBlob(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	return s.svc.GetDeletedNoteBlob(r.Context(), pathParam(r, "noteId"))
}

func (s *Server) handleGetNoteSize(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	size, err := s.svc.GetNoteSize(r.Context(), pathParam(r, "noteId"))
	if err != nil {
		return nil, err
	}
	return map[string]any{"noteSize": size}, nil
}

func (s *Server) handleGetSubtreeSize(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	size, count, err := s.svc.GetSubtreeSize(r.Context(), pathParam(r, "noteId"))
	if err != nil {
		return nil, err
	}
	return map[string]any{"subTreeSize": size, "subTreeNoteCount": count}, nil
}

func (s *Server) handleGetAppInfo(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	return map[string]any{
		"appVersion":             s.cfg.AppVersion,
		"dbVersion":              248,
		"syncVersion":            42,
		"buildDate":              s.cfg.BuildDate,
		"buildRevision":          s.cfg.BuildRevision,
		"clipperProtocolVersion": "1.1",
		"utcDateTime":            time.Now().UTC().Format(time.RFC3339Nano),
	}, nil
}

// stringSlice accepts JSON arrays of strings and rejects anything else.
func stringSlice(raw any, message string) ([]string, error) {
	if raw == nil {
		return nil, service.Validation("%s", message)
	}
	arr, ok := raw.([]any)
	if !ok {
		return nil, service.Validation("%s", message)
	}
	out := make([]string, 0, len(arr))
	for _, item := range arr {
		str, ok := item.(string)
		if !ok {
			return nil, service.Validation("%s", message)
		}
		out = append(out, str)
	}
	return out, nil
}

var _ = context.Background
var _ = fmt.Sprintf
