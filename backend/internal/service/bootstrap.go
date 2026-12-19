package service

import (
	"context"
	"errors"

	"trilium-go/internal/model"
	"trilium-go/internal/store"
	"trilium-go/internal/util"
)

// EnsureInitialized creates the root note, the startup hidden subtree and the
// default options on a fresh database. It is idempotent and reports whether the
// database is initialized afterwards.
func (s *Service) EnsureInitialized(ctx context.Context) (bool, error) {
	if _, err := s.Store.Read().GetActiveNote(ctx, "root"); err == nil {
		return true, nil
	} else if !errors.Is(err, store.ErrNotFound) {
		return false, err
	}

	if err := s.SeedOptions(ctx); err != nil {
		return false, err
	}
	if err := s.seedNotes(ctx); err != nil {
		return false, err
	}
	return true, nil
}

// IsInitialized reports whether the database contains the root note.
func (s *Service) IsInitialized(ctx context.Context) bool {
	_, err := s.Store.Read().GetActiveNote(ctx, "root")
	return err == nil
}

type seedNoteDef struct {
	id       string
	title    string
	noteType string
	mime     string
	parent   string
	position int
	expanded bool
	content  string
	attrs    [][3]string // type, name, value
}

func (s *Service) seedNotes(ctx context.Context) error {
	defs := []seedNoteDef{
		{id: "root", title: "root", noteType: "text", mime: "text/html", parent: "none", position: 10, expanded: true, content: ""},

		{id: "_hidden", title: "Hidden Notes", noteType: "doc", parent: "root", position: 999999999, expanded: true, attrs: [][3]string{{"label", "docName", "hidden"}}},

		{id: "_search", title: "Search History", noteType: "doc", parent: "_hidden", position: 10},
		{id: "_globalNoteMap", title: "Note Map", noteType: "noteMap", parent: "_hidden", position: 20},
		{id: "_sqlConsole", title: "SQL Console History", noteType: "doc", parent: "_hidden", position: 30},
		{id: "_llmChat", title: "AI Chat History", noteType: "book", parent: "_hidden", position: 40},
		{id: "_share", title: "Shared Notes", noteType: "doc", parent: "_hidden", position: 50, attrs: [][3]string{{"label", "docName", "share"}}},
		{id: "_bulkAction", title: "Bulk Action", noteType: "doc", parent: "_hidden", position: 60},
		{id: "_taskStates", title: "Task States", noteType: "doc", parent: "_hidden", position: 70, expanded: true},
		{id: "_taskStateNone", title: "Not started", noteType: "doc", parent: "_taskStates", position: 10, attrs: [][3]string{{"label", "docName", "system_state"}}},
		{id: "_taskStateDone", title: "Done", noteType: "doc", parent: "_taskStates", position: 20, attrs: [][3]string{{"label", "docName", "system_state"}, {"label", "color", "#4de64d"}}},
		{id: "_spaceUsage", title: "Space Usage", noteType: "contentWidget", parent: "_hidden", position: 80},
		{id: "_backendLog", title: "Backend Log", noteType: "contentWidget", parent: "_hidden", position: 90},
		{id: "_customDictionary", title: "Custom Dictionary", noteType: "code", parent: "_hidden", position: 100},
		{id: "_resources", title: "Resources", noteType: "book", parent: "_hidden", position: 110},
		{id: "_plugins", title: "Plugins", noteType: "book", parent: "_hidden", position: 120},
		{id: "_userHidden", title: "User Hidden", noteType: "doc", parent: "_hidden", position: 130, attrs: [][3]string{{"label", "docName", "user_hidden"}}},

		{id: "_lbTplRoot", title: "Launch Bar Templates", noteType: "doc", parent: "_hidden", position: 140},
		{id: "_lbTplBase", title: "Base Abstract Launcher", noteType: "doc", parent: "_lbTplRoot", position: 10},
		{id: "_lbTplLauncherCommand", title: "Command Launcher", noteType: "doc", parent: "_lbTplRoot", position: 20, attrs: [][3]string{{"relation", "template", "_lbTplBase"}, {"label", "launcherType", "command"}}},
		{id: "_lbTplLauncherNote", title: "Note Launcher", noteType: "doc", parent: "_lbTplRoot", position: 30, attrs: [][3]string{{"relation", "template", "_lbTplBase"}, {"label", "launcherType", "note"}}},
		{id: "_lbTplLauncherScript", title: "Script Launcher", noteType: "doc", parent: "_lbTplRoot", position: 40, attrs: [][3]string{{"relation", "template", "_lbTplBase"}, {"label", "launcherType", "script"}}},
		{id: "_lbTplLauncherWidget", title: "Built-in Widget", noteType: "doc", parent: "_lbTplRoot", position: 50, attrs: [][3]string{{"relation", "template", "_lbTplBase"}, {"label", "launcherType", "builtinWidget"}}},
		{id: "_lbTplSpacer", title: "Spacer", noteType: "doc", parent: "_lbTplRoot", position: 60, attrs: [][3]string{{"relation", "template", "_lbTplLauncherWidget"}, {"label", "builtinWidget", "spacer"}}},
		{id: "_lbTplCustomWidget", title: "Custom Widget", noteType: "doc", parent: "_lbTplRoot", position: 70, attrs: [][3]string{{"relation", "template", "_lbTplBase"}, {"label", "launcherType", "customWidget"}}},

		{id: "_lbRoot", title: "Launch Bar", noteType: "doc", parent: "_hidden", position: 150, expanded: true, attrs: [][3]string{{"label", "docName", "launchbar_intro"}}},
		{id: "_lbAvailableLaunchers", title: "Available Launchers", noteType: "doc", parent: "_lbRoot", position: 10, expanded: true},
		{id: "_lbVisibleLaunchers", title: "Visible Launchers", noteType: "doc", parent: "_lbRoot", position: 20, expanded: true},
		{id: "_lbBackInHistory", title: "Back in History", noteType: "launcher", parent: "_lbAvailableLaunchers", position: 10, attrs: [][3]string{{"relation", "template", "_lbTplLauncherWidget"}, {"label", "builtinWidget", "backInHistoryButton"}}},
		{id: "_lbForwardInHistory", title: "Forward in History", noteType: "launcher", parent: "_lbAvailableLaunchers", position: 20, attrs: [][3]string{{"relation", "template", "_lbTplLauncherWidget"}, {"label", "builtinWidget", "forwardInHistoryButton"}}},
		{id: "_lbNewNote", title: "New Note", noteType: "launcher", parent: "_lbVisibleLaunchers", position: 10, attrs: [][3]string{{"relation", "template", "_lbTplLauncherCommand"}, {"label", "command", "createNoteIntoInbox"}, {"label", "iconClass", "bx bx-file-blank"}}},
		{id: "_lbSearch", title: "Search Notes", noteType: "launcher", parent: "_lbVisibleLaunchers", position: 20, attrs: [][3]string{{"relation", "template", "_lbTplLauncherCommand"}, {"label", "command", "searchNotes"}, {"label", "iconClass", "bx bx-search"}}},
		{id: "_lbBookmarks", title: "Bookmarks", noteType: "launcher", parent: "_lbVisibleLaunchers", position: 30, attrs: [][3]string{{"relation", "template", "_lbTplLauncherWidget"}, {"label", "builtinWidget", "bookmarks"}, {"label", "iconClass", "bx bx-bookmark"}}},
		{id: "_lbCalendar", title: "Calendar", noteType: "launcher", parent: "_lbVisibleLaunchers", position: 40, attrs: [][3]string{{"relation", "template", "_lbTplLauncherWidget"}, {"label", "builtinWidget", "calendar"}, {"label", "iconClass", "bx bx-calendar"}}},
		{id: "_lbRecentChanges", title: "Recent Changes", noteType: "launcher", parent: "_lbVisibleLaunchers", position: 50, attrs: [][3]string{{"relation", "template", "_lbTplLauncherCommand"}, {"label", "command", "showRecentChanges"}, {"label", "iconClass", "bx bx-history"}}},
		{id: "_lbToday", title: "Open Today's Journal Note", noteType: "launcher", parent: "_lbVisibleLaunchers", position: 60, attrs: [][3]string{{"relation", "template", "_lbTplLauncherWidget"}, {"label", "builtinWidget", "todayInJournal"}, {"label", "iconClass", "bx bx-calendar-star"}}},
		{id: "_lbQuickSearch", title: "Quick Search", noteType: "launcher", parent: "_lbVisibleLaunchers", position: 70, attrs: [][3]string{{"relation", "template", "_lbTplLauncherWidget"}, {"label", "builtinWidget", "quickSearch"}, {"label", "iconClass", "bx bx-rectangle"}}},
		{id: "_lbSettings", title: "Settings", noteType: "launcher", parent: "_lbVisibleLaunchers", position: 80, attrs: [][3]string{{"relation", "template", "_lbTplLauncherCommand"}, {"label", "command", "showOptions"}, {"label", "iconClass", "bx bx-cog"}}},

		{id: "_lbMobileRoot", title: "Mobile Launch Bar", noteType: "doc", parent: "_hidden", position: 160, expanded: true},
		{id: "_lbMobileAvailableLaunchers", title: "Available Launchers", noteType: "doc", parent: "_lbMobileRoot", position: 10, expanded: true},
		{id: "_lbMobileVisibleLaunchers", title: "Visible Launchers", noteType: "doc", parent: "_lbMobileRoot", position: 20, expanded: true},
		{id: "_lbMobileBackInHistory", title: "Back in History", noteType: "launcher", parent: "_lbMobileVisibleLaunchers", position: 10, attrs: [][3]string{{"relation", "template", "_lbTplLauncherWidget"}, {"label", "builtinWidget", "backInHistoryButton"}}},
		{id: "_lbMobileForwardInHistory", title: "Forward in History", noteType: "launcher", parent: "_lbMobileVisibleLaunchers", position: 20, attrs: [][3]string{{"relation", "template", "_lbTplLauncherWidget"}, {"label", "builtinWidget", "forwardInHistoryButton"}}},
		{id: "_lbMobileJumpTo", title: "Jump to Note", noteType: "launcher", parent: "_lbMobileVisibleLaunchers", position: 30, attrs: [][3]string{{"relation", "template", "_lbTplLauncherCommand"}, {"label", "command", "jumpToNote"}, {"label", "iconClass", "bx bx-plus-circle"}}},

		{id: "_templates", title: "Templates", noteType: "doc", parent: "_hidden", position: 170},
		{id: "_templateText", title: "Text Note Template", noteType: "text", parent: "_templates", position: 10},
		{id: "_templateCode", title: "Code Note Template", noteType: "code", parent: "_templates", position: 20},
	}

	return s.Store.Tx(ctx, func(q *store.Queries) error {
		local, utc := util.NowPair()
		blobIDs := map[string]string{}
		for _, def := range defs {
			if _, err := q.GetNote(ctx, def.id); err == nil {
				continue
			} else if !errors.Is(err, store.ErrNotFound) {
				return err
			}
			mime := def.mime
			if mime == "" {
				mime = DefaultMimeForType(def.noteType)
			}
			blobID, err := s.saveBlobTx(ctx, q, []byte(def.content), false)
			if err != nil {
				return err
			}
			blobIDs[def.id] = blobID
			note := &model.Note{
				NoteID: def.id, Title: def.title, Type: def.noteType, Mime: mime, BlobID: blobID,
				DateCreated: local, DateModified: local, UTCDateCreated: utc, UTCDateModified: utc,
			}
			if err := q.InsertNote(ctx, note); err != nil {
				return err
			}
			if def.parent != "" {
				branchID := def.parent + "_" + def.id
				// The root branch uses the canonical none_root id.
				branch := &model.Branch{
					BranchID: branchID, NoteID: def.id, ParentNoteID: def.parent,
					NotePosition: def.position, IsExpanded: def.expanded, UTCDateModified: utc,
				}
				if err := q.InsertBranch(ctx, branch); err != nil {
					return err
				}
			}
			for i, attr := range def.attrs {
				attrID := def.id + "_" + attr[0][:1] + attr[1]
				if _, err := q.GetAttribute(ctx, attrID); err == nil {
					continue
				}
				a := &model.Attribute{
					AttributeID: attrID, NoteID: def.id, Type: attr[0], Name: attr[1], Value: attr[2],
					Position: (i + 1) * 10, UTCDateModified: utc,
					IsInheritable: attr[0] == "relation" && attr[1] == "template",
				}
				if err := q.InsertAttribute(ctx, a); err != nil {
					return err
				}
			}
		}

		// Default task state labels are optional; the client only needs the container.
		openTabs := `[{"notePath":"root","active":true}]`
		if err := q.UpsertOption(ctx, "openNoteContexts", openTabs, true, utc); err != nil {
			return err
		}
		return nil
	})
}
