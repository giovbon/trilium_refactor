package api

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"trilium-go/internal/model"
	"trilium-go/internal/service"
)

func (s *Server) registerSpecialNoteRoutes() {
	s.apiRouteLegacy(http.MethodGet, "/api/special-notes/inbox-target", s.handleInboxTarget)
	s.apiRouteLegacy(http.MethodGet, "/api/special-notes/inbox/{date}", s.handleInboxNote)
	s.apiRouteLegacy(http.MethodGet, "/api/special-notes/days/{date}", s.handleDayNote)
	s.apiRouteLegacy(http.MethodGet, "/api/special-notes/week-first-day/{date}", s.handleDayNote)
	s.apiRouteLegacy(http.MethodGet, "/api/special-notes/weeks/{week}", s.handleWeekNote)
	s.apiRouteLegacy(http.MethodGet, "/api/special-notes/months/{month}", s.handleMonthNote)
	s.apiRouteLegacy(http.MethodGet, "/api/special-notes/quarters/{quarter}", s.handleQuarterNote)
	s.apiRouteLegacy(http.MethodGet, "/api/special-notes/years/{year}", s.handleYearNote)
	s.apiRouteLegacy(http.MethodGet, "/api/special-notes/notes-for-month/{month}", s.handleNotesForMonth)
	s.apiRouteLegacy(http.MethodPost, "/api/special-notes/sql-console", s.handleCreateSqlConsole)
	s.apiRouteLegacy(http.MethodPost, "/api/special-notes/save-sql-console", s.handleSaveSqlConsole)
	s.apiRouteLegacy(http.MethodPost, "/api/special-notes/search-note", s.handleCreateSearchNote)
	s.apiRouteLegacy(http.MethodPost, "/api/special-notes/save-search-note", s.handleSaveSearchNote)
	s.apiRouteLegacy(http.MethodPost, "/api/special-notes/launchers/{first}/{second}", s.handleLauncherTwoSegment)
	s.apiRouteLegacy(http.MethodPut, "/api/special-notes/api-script-launcher", s.handleApiScriptLauncher)
	s.apiRouteLegacy(http.MethodPost, "/api/special-notes/llm-chat", s.handleCreateLlmChat)
	s.apiRouteLegacy(http.MethodGet, "/api/special-notes/most-recent-llm-chat", func(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
		var none map[string]any
		return none, nil
	})
	s.apiRouteLegacy(http.MethodGet, "/api/special-notes/recent-llm-chats", func(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
		return []any{}, nil
	})
	s.apiRouteLegacy(http.MethodPost, "/api/special-notes/save-llm-chat", func(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
		return nil, nil
	})
}

func (s *Server) findNoteWithLabelValue(ctx context.Context, name, value string) *model.Note {
	notes, err := s.svc.GetNotesWithLabel(ctx, name)
	if err != nil {
		return nil
	}
	for _, note := range notes {
		attrs, err := s.svc.GetNoteAttributes(ctx, note.NoteID)
		if err != nil {
			continue
		}
		for _, a := range attrs {
			if a.NoteID == note.NoteID && a.Type == "label" && a.Name == name && a.Value == value {
				return note
			}
		}
	}
	return nil
}

func (s *Server) getOrCreateDateNote(ctx context.Context, date string, noteType, titlePrefix string) (*model.Note, error) {
	if note := s.findNoteWithLabelValue(ctx, "dateNote", date); note != nil {
		return note, nil
	}
	title := date
	if titlePrefix != "" {
		title = titlePrefix + " " + date
	}
	content := ""
	branchID := ""
	params := service.CreateNoteParams{
		Title: &title, Content: &content, Type: noteType, Mime: service.DefaultMimeForType(noteType),
		BranchID: branchID,
	}
	res, err := s.svc.CreateNote(ctx, "root", params, "into", "")
	if err != nil {
		return nil, err
	}
	_ = s.svc.SetAttribute(ctx, res.Note.NoteID, service.AttributeInputParams{Type: "label", Name: "dateNote", Value: date})
	return res.Note, nil
}

func (s *Server) handleInboxTarget(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	if note := s.findNoteWithLabelValue(r.Context(), "inbox", ""); note != nil {
		return map[string]any{"kind": "inbox", "noteId": note.NoteID, "title": note.Title}, nil
	}
	root, err := s.svc.GetNoteOrThrow(r.Context(), "root")
	if err != nil {
		return nil, err
	}
	return map[string]any{"kind": "root", "noteId": "root", "title": root.Title}, nil
}

func (s *Server) handleInboxNote(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	note, err := s.getOrCreateDateNote(r.Context(), pathParam(r, "date"), "text", "")
	if err != nil {
		return nil, err
	}
	return service.NotePOJO(note), nil
}

func (s *Server) handleDayNote(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	note, err := s.getOrCreateDateNote(r.Context(), pathParam(r, "date"), "text", "")
	if err != nil {
		return nil, err
	}
	return service.NotePOJO(note), nil
}

func (s *Server) handleWeekNote(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	note, err := s.getOrCreateDateNote(r.Context(), pathParam(r, "week"), "text", "Week")
	if err != nil {
		return nil, err
	}
	return service.NotePOJO(note), nil
}

func (s *Server) handleMonthNote(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	note, err := s.getOrCreateDateNote(r.Context(), pathParam(r, "month"), "book", "")
	if err != nil {
		return nil, err
	}
	return service.NotePOJO(note), nil
}

func (s *Server) handleQuarterNote(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	note, err := s.getOrCreateDateNote(r.Context(), pathParam(r, "quarter"), "book", "")
	if err != nil {
		return nil, err
	}
	return service.NotePOJO(note), nil
}

func (s *Server) handleYearNote(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	note, err := s.getOrCreateDateNote(r.Context(), pathParam(r, "year"), "book", "")
	if err != nil {
		return nil, err
	}
	return service.NotePOJO(note), nil
}

func (s *Server) handleNotesForMonth(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	month := pathParam(r, "month")
	notes, err := s.svc.GetNotesWithLabel(r.Context(), "dateNote")
	if err != nil {
		return nil, err
	}
	result := map[string]string{}
	for _, note := range notes {
		attrs, err := s.svc.GetNoteAttributes(r.Context(), note.NoteID)
		if err != nil {
			continue
		}
		for _, a := range attrs {
			if a.NoteID == note.NoteID && a.Type == "label" && a.Name == "dateNote" && strings.HasPrefix(a.Value, month) {
				result[a.Value] = note.NoteID
			}
		}
	}
	return result, nil
}

func (s *Server) handleCreateSqlConsole(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	title := "SQL Console - " + time.Now().Format("2006-01-02")
	content := "SELECT title, isDeleted, isProtected FROM notes WHERE noteId = ''\n\n\n\n"
	res, err := s.svc.CreateNote(r.Context(), "_sqlConsole", service.CreateNoteParams{
		Title: &title, Content: &content, Type: "code", Mime: "text/x-sqlite;schema=trilium",
	}, "into", "")
	if err != nil {
		return nil, err
	}
	_ = s.svc.SetAttribute(r.Context(), res.Note.NoteID, service.AttributeInputParams{Type: "label", Name: "iconClass", Value: "bx bx-data"})
	_ = s.svc.SetAttribute(r.Context(), res.Note.NoteID, service.AttributeInputParams{Type: "label", Name: "keepCurrentHoisting", Value: ""})
	return service.NotePOJO(res.Note), nil
}

func (s *Server) handleSaveSqlConsole(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	body, err := readJSONMap(r)
	if err != nil {
		return nil, err
	}
	noteID := bodyString(body, "sqlConsoleNoteId")
	if noteID == "" {
		return nil, service.Validation("Missing SQL console note ID.")
	}
	return s.svc.CloneNoteToParent(r.Context(), noteID, "root", nil)
}

func (s *Server) handleCreateSearchNote(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	body, err := readJSONMap(r)
	if err != nil {
		return nil, err
	}
	searchString := bodyString(body, "searchString")
	title := "Search " + searchString
	content := ""
	res, err := s.svc.CreateNote(r.Context(), "_search", service.CreateNoteParams{
		Title: &title, Content: &content, Type: "search", Mime: "application/json",
	}, "into", "")
	if err != nil {
		return nil, err
	}
	_ = s.svc.SetAttribute(r.Context(), res.Note.NoteID, service.AttributeInputParams{Type: "label", Name: "searchString", Value: searchString})
	if ancestor := bodyString(body, "ancestorNoteId"); ancestor != "" {
		_, _ = s.svc.SetRelation(r.Context(), res.Note.NoteID, "ancestor", ancestor)
	}
	return service.NotePOJO(res.Note), nil
}

func (s *Server) handleSaveSearchNote(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	body, err := readJSONMap(r)
	if err != nil {
		return nil, err
	}
	noteID := bodyString(body, "searchNoteId")
	if noteID == "" {
		return nil, service.Validation("Missing search note ID.")
	}
	return s.svc.CloneNoteToParent(r.Context(), noteID, "root", nil)
}

func (s *Server) handleLauncherTwoSegment(w http.ResponseWriter, r *http.Request, session *model.Session) (any, error) {
	first := pathParam(r, "first")
	second := pathParam(r, "second")
	if second == "reset" {
		return s.resetLauncher(r, first)
	}
	return s.createLauncher(r, first, second)
}

func (s *Server) handleResetLauncher(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	return s.resetLauncher(r, pathParam(r, "noteId"))
}

func (s *Server) resetLauncher(r *http.Request, noteID string) (any, error) {
	if noteID == "_lbRoot" || noteID == "_lbMobileRoot" {
		tree, err := s.svc.GetTree(r.Context(), noteID)
		if err != nil {
			return nil, err
		}
		for _, branch := range tree.Branches {
			if branch.ParentNoteID == noteID {
				_, _ = s.svc.DeleteBranch(r.Context(), branch.BranchID, false, false)
			}
		}
		return nil, nil
	}
	if _, err := s.svc.GetNoteOrThrow(r.Context(), noteID); err != nil {
		return nil, err
	}
	if _, err := s.svc.DeleteNote(r.Context(), noteID, ""); err != nil {
		return nil, err
	}
	return nil, nil
}

func (s *Server) handleCreateLauncher(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	return s.createLauncher(r, pathParam(r, "parentNoteId"), pathParam(r, "launcherType"))
}

func (s *Server) createLauncher(r *http.Request, parentNoteID, launcherType string) (any, error) {
	body, _ := readJSONMap(r)
	template := "_lbTplLauncherCommand"
	title := "Launcher"
	noteType := "launcher"
	switch launcherType {
	case "note":
		template = "_lbTplLauncherNote"
		title = "Note Launcher"
	case "script":
		template = "_lbTplLauncherScript"
		title = "Script Launcher"
	case "customWidget":
		template = "_lbTplCustomWidget"
		title = "Widget Launcher"
	case "spacer":
		template = "_lbTplSpacer"
		title = "Spacer"
	case "launcher":
		template = "_lbTplLauncherCommand"
	default:
		return nil, service.Validation("Unrecognized launcher type '%s'", launcherType)
	}
	content := ""
	params := service.CreateNoteParams{Title: &title, Content: &content, Type: noteType}
	if id := bodyString(body, "noteId"); id != "" {
		params.NoteID = id
	}
	if launcherType == "spacer" {
		if params.NoteID != "" {
			params.BranchID = params.NoteID
		}
	}
	res, err := s.svc.CreateNote(r.Context(), parentNoteID, params, "into", "")
	if err != nil {
		return nil, err
	}
	_, _ = s.svc.SetRelation(r.Context(), res.Note.NoteID, "template", template)
	return map[string]any{"success": true, "note": service.NotePOJO(res.Note)}, nil
}

func (s *Server) handleApiScriptLauncher(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	body, err := readJSONMap(r)
	if err != nil {
		return nil, err
	}
	id := bodyString(body, "id")
	title := bodyString(body, "title")
	if title == "" {
		return nil, service.Validation("Title is mandatory property to create or update a launcher.")
	}
	launcherID := id
	if launcherID == "" {
		cleaned := strings.Map(func(r rune) rune {
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
				return r
			}
			return -1
		}, strings.ToLower(title))
		launcherID = "tb_" + cleaned
	}
	action := bodyString(body, "action")
	content := "(" + action + ")()"
	note, _ := s.svc.GetNote(r.Context(), launcherID)
	if note == nil {
		res, err := s.svc.CreateNote(r.Context(), "_lbVisibleLaunchers", service.CreateNoteParams{
			NoteID: launcherID, Title: &title, Content: &content, Type: "launcher", Mime: "application/javascript;env=frontend",
		}, "into", "")
		if err != nil {
			return nil, err
		}
		note = res.Note
	} else {
		if _, err := s.svc.ChangeTitle(r.Context(), launcherID, title); err != nil {
			return nil, err
		}
		if _, err := s.svc.UpdateNoteData(r.Context(), launcherID, content, nil, nil); err != nil {
			return nil, err
		}
	}
	_, _ = s.svc.SetRelation(r.Context(), note.NoteID, "template", "_lbTplLauncherScript")
	_ = s.svc.SetAttribute(r.Context(), note.NoteID, service.AttributeInputParams{Type: "label", Name: "scriptInLauncherContent", Value: ""})
	if shortcut := bodyString(body, "shortcut"); shortcut != "" {
		_ = s.svc.SetAttribute(r.Context(), note.NoteID, service.AttributeInputParams{Type: "label", Name: "keyboardShortcut", Value: shortcut})
	}
	if icon := bodyString(body, "icon"); icon != "" {
		_ = s.svc.SetAttribute(r.Context(), note.NoteID, service.AttributeInputParams{Type: "label", Name: "iconClass", Value: "bx bx-" + icon})
	}
	updated, _ := s.svc.GetNote(r.Context(), launcherID)
	if updated != nil {
		return service.NotePOJO(updated), nil
	}
	return service.NotePOJO(note), nil
}

func (s *Server) handleCreateLlmChat(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	title := "AI Chat " + time.Now().Format("2006-01-02 15:04:05")
	content := `{"version":1,"messages":[]}`
	res, err := s.svc.CreateNote(r.Context(), "_llmChat", service.CreateNoteParams{
		Title: &title, Content: &content, Type: "llmChat", Mime: "application/json",
	}, "into", "")
	if err != nil {
		return nil, err
	}
	return service.NotePOJO(res.Note), nil
}

var _ = fmt.Sprintf
