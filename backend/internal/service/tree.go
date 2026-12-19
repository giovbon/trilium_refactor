package service

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"

	"trilium-go/internal/model"
	"trilium-go/internal/store"
	"trilium-go/internal/util"
)

var startupParentNoteIDs = []string{
	"_lbVisibleLaunchers", "_lbMobileVisibleLaunchers", "_lbBookmarks", "_taskStates",
}

var startupNoteIDs = []string{"_lbBackInHistory", "_lbForwardInHistory"}

// TreeNoteRow is the lightweight note shape returned by the tree routes.
type TreeNoteRow struct {
	NoteID            string `json:"noteId"`
	Title             string `json:"title"`
	IsProtected       bool   `json:"isProtected"`
	Type              string `json:"type"`
	Mime              string `json:"mime"`
	BlobID            string `json:"blobId"`
	IsContentWritable *bool  `json:"isContentWritable,omitempty"`
}

// TreeBranchRow is the lightweight branch shape returned by the tree routes.
type TreeBranchRow struct {
	BranchID     string  `json:"branchId"`
	NoteID       string  `json:"noteId"`
	ParentNoteID string  `json:"parentNoteId"`
	NotePosition int     `json:"notePosition"`
	Prefix       *string `json:"prefix"`
	IsExpanded   bool    `json:"isExpanded"`
}

// TreeAttributeRow is the lightweight attribute shape returned by the tree routes.
type TreeAttributeRow struct {
	AttributeID   string `json:"attributeId"`
	NoteID        string `json:"noteId"`
	Type          string `json:"type"`
	Name          string `json:"name"`
	Value         string `json:"value"`
	Position      int    `json:"position"`
	IsInheritable bool   `json:"isInheritable"`
}

// TreeResponse is the payload of GET /api/tree and POST /api/tree/load.
type TreeResponse struct {
	Notes      []TreeNoteRow      `json:"notes"`
	Branches   []TreeBranchRow    `json:"branches"`
	Attributes []TreeAttributeRow `json:"attributes"`
}

// getSavedTabNoteIDs extracts note IDs from the openNoteContexts option.
func (s *Service) getSavedTabNoteIDs(ctx context.Context) []string {
	raw, err := s.GetOption(ctx, "openNoteContexts")
	if err != nil || raw == "" {
		return nil
	}
	var tabs []struct {
		NotePath      string `json:"notePath"`
		HoistedNoteID string `json:"hoistedNoteId"`
	}
	if err := json.Unmarshal([]byte(raw), &tabs); err != nil {
		return nil
	}
	ids := []string{}
	for _, tab := range tabs {
		if tab.NotePath != "" {
			path := tab.NotePath
			for _, cut := range []string{"?", "#"} {
				if idx := strings.Index(path, cut); idx >= 0 {
					path = path[:idx]
				}
			}
			segments := strings.Split(path, "/")
			if last := segments[len(segments)-1]; last != "" {
				ids = append(ids, last)
			}
		}
		if tab.HoistedNoteID != "" {
			ids = append(ids, tab.HoistedNoteID)
		}
	}
	return ids
}

type treeCollector struct {
	ctx            context.Context
	q              *store.Queries
	noteIDs        map[string]bool
	branchIDs      map[string]bool
	attributeIDs   map[string]bool
	attributesByID map[string]*model.Attribute
}

func newTreeCollector(ctx context.Context, q *store.Queries) *treeCollector {
	return &treeCollector{
		ctx:            ctx,
		q:              q,
		noteIDs:        map[string]bool{},
		branchIDs:      map[string]bool{},
		attributeIDs:   map[string]bool{},
		attributesByID: map[string]*model.Attribute{},
	}
}

func (c *treeCollector) collect(noteID string) error {
	if noteID == "" || c.noteIDs[noteID] {
		return nil
	}
	note, err := c.q.GetActiveNote(c.ctx, noteID)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	c.noteIDs[noteID] = true

	parents, err := c.q.GetActiveBranchesByNote(c.ctx, noteID)
	if err != nil {
		return err
	}
	for _, branch := range parents {
		c.branchIDs[branch.BranchID] = true
		if err := c.collect(branch.ParentNoteID); err != nil {
			return err
		}
	}

	children, err := c.q.GetActiveBranchesByParent(c.ctx, noteID)
	if err != nil {
		return err
	}
	for _, branch := range children {
		c.branchIDs[branch.BranchID] = true
	}

	attrs, err := c.q.GetActiveAttributesByNote(c.ctx, note.NoteID)
	if err != nil {
		return err
	}
	for _, attr := range attrs {
		c.attributeIDs[attr.AttributeID] = true
		c.attributesByID[attr.AttributeID] = attr
		if attr.Type == "relation" && (attr.Name == "template" || attr.Name == "inherit") && attr.Value != "" {
			if err := c.collect(attr.Value); err != nil {
				return err
			}
		}
	}
	return nil
}

func (c *treeCollector) build(includeRootVirtualBranch bool) (*TreeResponse, error) {
	resp := &TreeResponse{
		Notes:      make([]TreeNoteRow, 0, len(c.noteIDs)),
		Branches:   make([]TreeBranchRow, 0, len(c.branchIDs)),
		Attributes: make([]TreeAttributeRow, 0, len(c.attributeIDs)),
	}
	noteIDs := make([]string, 0, len(c.noteIDs))
	for id := range c.noteIDs {
		noteIDs = append(noteIDs, id)
	}
	sort.Strings(noteIDs)
	for _, id := range noteIDs {
		note, err := c.q.GetActiveNote(c.ctx, id)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		row := TreeNoteRow{
			NoteID:      note.NoteID,
			Title:       note.Title,
			IsProtected: note.IsProtected,
			Type:        note.Type,
			Mime:        note.Mime,
			BlobID:      note.BlobID,
		}
		if note.IsProtected {
			falseVal := false
			row.IsContentWritable = &falseVal
		}
		resp.Notes = append(resp.Notes, row)
	}

	if includeRootVirtualBranch && c.noteIDs["root"] {
		empty := ""
		resp.Branches = append(resp.Branches, TreeBranchRow{
			BranchID:     "none_root",
			NoteID:       "root",
			ParentNoteID: "none",
			NotePosition: 0,
			Prefix:       &empty,
			IsExpanded:   true,
		})
	}
	branchIDs := make([]string, 0, len(c.branchIDs))
	for id := range c.branchIDs {
		branchIDs = append(branchIDs, id)
	}
	sort.Slice(branchIDs, func(i, j int) bool {
		a, _ := c.q.GetBranch(c.ctx, branchIDs[i])
		b, _ := c.q.GetBranch(c.ctx, branchIDs[j])
		if a == nil || b == nil {
			return branchIDs[i] < branchIDs[j]
		}
		if a.NotePosition != b.NotePosition {
			return a.NotePosition < b.NotePosition
		}
		return a.BranchID < b.BranchID
	})
	for _, id := range branchIDs {
		if id == "none_root" && includeRootVirtualBranch {
			continue
		}
		branch, err := c.q.GetBranch(c.ctx, id)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if branch.IsDeleted {
			continue
		}
		resp.Branches = append(resp.Branches, TreeBranchRow{
			BranchID:     branch.BranchID,
			NoteID:       branch.NoteID,
			ParentNoteID: branch.ParentNoteID,
			NotePosition: branch.NotePosition,
			Prefix:       branch.Prefix,
			IsExpanded:   branch.IsExpanded,
		})
	}

	attrIDs := make([]string, 0, len(c.attributeIDs))
	for id := range c.attributeIDs {
		attrIDs = append(attrIDs, id)
	}
	sort.Strings(attrIDs)
	for _, id := range attrIDs {
		attr := c.attributesByID[id]
		if attr == nil {
			continue
		}
		resp.Attributes = append(resp.Attributes, TreeAttributeRow{
			AttributeID:   attr.AttributeID,
			NoteID:        attr.NoteID,
			Type:          attr.Type,
			Name:          attr.Name,
			Value:         attr.Value,
			Position:      attr.Position,
			IsInheritable: attr.IsInheritable,
		})
	}
	return resp, nil
}

// GetTree implements GET /api/tree. It returns the expanded subtree of
// subTreeNoteID plus startup notes when subTreeNoteID is root.
func (s *Service) GetTree(ctx context.Context, subTreeNoteID string) (*TreeResponse, error) {
	if subTreeNoteID == "" {
		subTreeNoteID = "root"
	}
	note, err := s.Store.Read().GetActiveNote(ctx, subTreeNoteID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, NotFound("Note '%s' not found in the cache", subTreeNoteID)
	}
	if err != nil {
		return nil, err
	}
	collected := map[string]bool{note.NoteID: true}

	var collect func(noteID string) error
	collect = func(noteID string) error {
		children, err := s.Store.Read().GetActiveBranchesByParent(ctx, noteID)
		if err != nil {
			return err
		}
		for _, branch := range children {
			if !collected[branch.NoteID] {
				collected[branch.NoteID] = true
				if branch.IsExpanded {
					if err := collect(branch.NoteID); err != nil {
						return err
					}
				}
			}
		}
		return nil
	}
	if err := collect(note.NoteID); err != nil {
		return nil, err
	}

	if subTreeNoteID == "root" {
		q := s.Store.Read()
		for _, parentID := range startupParentNoteIDs {
			if _, err := q.GetActiveNote(ctx, parentID); err != nil {
				continue
			}
			collected[parentID] = true
			children, err := q.GetActiveBranchesByParent(ctx, parentID)
			if err != nil {
				return nil, err
			}
			for _, branch := range children {
				collected[branch.NoteID] = true
			}
		}
		for _, id := range startupNoteIDs {
			if _, err := q.GetActiveNote(ctx, id); err == nil {
				collected[id] = true
			}
		}
		for _, id := range s.getSavedTabNoteIDs(ctx) {
			if _, err := q.GetActiveNote(ctx, id); err == nil {
				collected[id] = true
			}
		}
	}

	return s.getNotesAndBranchesAndAttributes(ctx, collected, subTreeNoteID == "root")
}

// LoadTree implements POST /api/tree/load.
func (s *Service) LoadTree(ctx context.Context, noteIDs []string) (*TreeResponse, error) {
	collected := map[string]bool{}
	for _, id := range noteIDs {
		collected[id] = true
	}
	return s.getNotesAndBranchesAndAttributes(ctx, collected, collected["root"])
}

func (s *Service) getNotesAndBranchesAndAttributes(ctx context.Context, noteIDs map[string]bool, includeRootVirtual bool) (*TreeResponse, error) {
	collector := newTreeCollector(ctx, s.Store.Read())
	for id := range noteIDs {
		if err := collector.collect(id); err != nil {
			return nil, err
		}
	}
	return collector.build(includeRootVirtual)
}

// IsNoteInSubtree reports whether noteID is ancestorID or a descendant of it.
func (s *Service) IsNoteInSubtree(ctx context.Context, noteID, ancestorID string) bool {
	if noteID == ancestorID {
		return true
	}
	visited := map[string]bool{}
	queue := []string{noteID}
	for len(queue) > 0 {
		current := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		if visited[current] {
			continue
		}
		visited[current] = true
		parents, err := s.Store.Read().GetActiveBranchesByNote(ctx, current)
		if err != nil {
			return false
		}
		for _, branch := range parents {
			if branch.ParentNoteID == ancestorID {
				return true
			}
			queue = append(queue, branch.ParentNoteID)
		}
	}
	return false
}

// GetNotesByIDs returns active notes for ids, preserving the order of ids and
// skipping missing notes.
func (s *Service) GetNotesByIDs(ctx context.Context, noteIDs []string, includeContent bool) ([]*model.Note, error) {
	_ = includeContent
	q := s.Store.Read()
	notes := make([]*model.Note, 0, len(noteIDs))
	for _, id := range noteIDs {
		note, err := q.GetActiveNote(ctx, id)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		notes = append(notes, note)
	}
	return notes, nil
}

// getBestNotePath returns a note ID path from root to noteID. Paths through
// the hidden subtree are ranked last, then paths with fewer segments win.
func (s *Service) getBestNotePath(ctx context.Context, noteID string) ([]string, error) {
	if noteID == "root" {
		return []string{"root"}, nil
	}
	q := s.Store.Read()
	var paths [][]string
	var walk func(id string, suffix []string, visited map[string]bool)
	walk = func(id string, suffix []string, visited map[string]bool) {
		if len(paths) > 100 {
			return
		}
		if id == "root" {
			path := append([]string{"root"}, suffix...)
			paths = append(paths, path)
			return
		}
		if visited[id] {
			return
		}
		visited[id] = true
		parents, err := q.GetActiveBranchesByNote(ctx, id)
		if err != nil {
			return
		}
		for _, branch := range parents {
			next := make([]string, 0, len(suffix)+1)
			next = append(next, id)
			next = append(next, suffix...)
			walk(branch.ParentNoteID, next, visited)
		}
		delete(visited, id)
	}
	walk(noteID, nil, map[string]bool{})
	if len(paths) == 0 {
		return nil, nil
	}
	score := func(path []string) (int, int) {
		hidden := 0
		for _, id := range path {
			if id == "_hidden" {
				hidden = 1
			}
		}
		return hidden, len(path)
	}
	sort.SliceStable(paths, func(i, j int) bool {
		hi, li := score(paths[i])
		hj, lj := score(paths[j])
		if hi != hj {
			return hi < hj
		}
		if li != lj {
			return li < lj
		}
		return strings.Join(paths[i], "/") < strings.Join(paths[j], "/")
	})
	return paths[0], nil
}

type sortCriterion struct {
	key        string
	isLabel    bool
	descending *bool
	group      string
}

func parseSortCriteria(value string) []sortCriterion {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return []sortCriterion{{key: "title"}}
	}
	singleKeys := map[string]bool{
		"title": true, "dateCreated": true, "dateModified": true, "folders": true,
		"top": true, "bottom": true,
	}
	if !strings.ContainsAny(trimmed, ", ") && !strings.HasPrefix(trimmed, "#") {
		return []sortCriterion{{key: trimmed, isLabel: !singleKeys[trimmed]}}
	}
	if !strings.ContainsAny(trimmed, ", ") && strings.HasPrefix(trimmed, "#") {
		return []sortCriterion{{key: trimmed[1:], isLabel: true}}
	}
	var criteria []sortCriterion
	for _, level := range strings.Split(trimmed, ",") {
		words := strings.Fields(level)
		if len(words) == 0 {
			continue
		}
		last := strings.ToLower(words[len(words)-1])
		hasSuffix := len(words) > 1 && (last == "asc" || last == "desc" || last == "first" || last == "last")
		nameWords := words
		if hasSuffix {
			nameWords = words[:len(words)-1]
		}
		name := strings.Join(nameWords, " ")
		isLabel := strings.HasPrefix(name, "#")
		key := strings.TrimPrefix(name, "#")
		if key == "" {
			continue
		}
		criterion := sortCriterion{key: key, isLabel: isLabel}
		if hasSuffix && (last == "first" || last == "last") {
			criterion.group = last
		} else if hasSuffix {
			d := last == "desc"
			criterion.descending = &d
		}
		criteria = append(criteria, criterion)
	}
	if len(criteria) == 0 {
		return []sortCriterion{{key: "title"}}
	}
	return criteria
}

func withPinningLevels(criteria []sortCriterion, foldersFirst, reverse bool) []sortCriterion {
	hasLevel := func(key string, isLabel bool) bool {
		for _, c := range criteria {
			if c.key == key && c.isLabel == isLabel {
				return true
			}
		}
		return false
	}
	levels := []sortCriterion{}
	if !hasLevel("top", true) {
		f := false
		levels = append(levels, sortCriterion{key: "top", isLabel: true, descending: &f})
	}
	if !hasLevel("bottom", true) {
		f, t := false, true
		levels = append(levels,
			sortCriterion{key: "bottom", isLabel: true, group: "last"},
			sortCriterion{key: "bottom", isLabel: true, descending: &t},
		)
		_ = f
	}
	levels = append(levels, criteria...)
	if foldersFirst && !hasLevel("folders", false) {
		lastPinning := -1
		for i, c := range levels {
			if c.isLabel && (c.key == "top" || c.key == "bottom") {
				lastPinning = i
			}
		}
		group := "first"
		if reverse {
			group = "last"
		}
		insertAt := lastPinning + 1
		levels = append(levels, sortCriterion{})
		copy(levels[insertAt+1:], levels[insertAt:])
		levels[insertAt] = sortCriterion{key: "folders", group: group}
	}
	return levels
}

// sortChildrenTx sorts active child branches of parentNoteID inside q's
// transaction, recording branch changes.
func (s *Service) sortChildrenTx(ctx context.Context, q *store.Queries, parentNoteID, sortBy string, reverse, foldersFirst, natural bool, changes *[]*ChangePayload) error {
	if _, err := q.GetActiveNote(ctx, parentNoteID); errors.Is(err, store.ErrNotFound) {
		return nil
	} else if err != nil {
		return err
	}
	levels := withPinningLevels(parseSortCriteria(sortBy), foldersFirst, reverse)
	branches, err := q.GetActiveBranchesByParent(ctx, parentNoteID)
	if err != nil {
		return err
	}
	type child struct {
		branch *model.Branch
		note   *model.Note
		values map[string]*string
	}
	children := make([]*child, 0, len(branches))
	for _, branch := range branches {
		note, err := q.GetActiveNote(ctx, branch.NoteID)
		if err != nil {
			continue
		}
		children = append(children, &child{branch: branch, note: note, values: map[string]*string{}})
	}
	fetch := func(c *child, key string, isLabel bool) *string {
		cacheKey := key
		if isLabel {
			cacheKey = "#" + key
		}
		if v, ok := c.values[cacheKey]; ok {
			return v
		}
		var result *string
		switch {
		case isLabel:
			v := s.GetNoteLabelValue(ctx, q, c.note.NoteID, key)
			if v != "" {
				result = &v
			}
		case key == "title":
			v := c.note.Title
			if c.branch.Prefix != nil && *c.branch.Prefix != "" {
				v = *c.branch.Prefix + " - " + v
			}
			result = &v
		case key == "dateCreated":
			v := c.note.DateCreated
			result = &v
		case key == "dateModified":
			v := c.note.DateModified
			result = &v
		case key == "folders":
			has, _ := q.HasActiveChildBranches(ctx, c.note.NoteID)
			if has {
				v := ""
				result = &v
			}
		}
		c.values[cacheKey] = result
		return result
	}
	compare := func(a, b string) int {
		if natural {
			return naturalCompare(strings.ToLower(a), strings.ToLower(b))
		}
		return strings.Compare(strings.ToLower(a), strings.ToLower(b))
	}
	compareValues := func(a, b *string, descending bool, group string) int {
		if group != "" {
			hasA, hasB := a != nil, b != nil
			if hasA == hasB {
				return 0
			}
			sign := -1
			if group == "last" {
				sign = 1
			}
			if hasA {
				return sign
			}
			return -sign
		}
		if a == nil || b == nil {
			if a == nil && b == nil {
				return 0
			}
			if a == nil {
				return 1
			}
			return -1
		}
		res := compare(*a, *b)
		if descending {
			return -res
		}
		return res
	}
	sort.SliceStable(children, func(i, j int) bool {
		a, b := children[i], children[j]
		for _, level := range levels {
			descending := reverse
			if level.descending != nil {
				descending = *level.descending
			}
			res := compareValues(fetch(a, level.key, level.isLabel), fetch(b, level.key, level.isLabel), descending, level.group)
			if res != 0 {
				return res < 0
			}
		}
		return compareValues(fetch(a, "title", false), fetch(b, "title", false), reverse, "") < 0
	})

	// The note tree steps over _hidden only as the last child of root.
	hiddenIdx := -1
	for i, c := range children {
		if c.note.NoteID == "_hidden" {
			hiddenIdx = i
			break
		}
	}
	if hiddenIdx >= 0 {
		hiddenChild := children[hiddenIdx]
		children = append(children[:hiddenIdx], children[hiddenIdx+1:]...)
		children = append(children, hiddenChild)
	}

	position := 10
	for _, c := range children {
		if c.note.NoteID == "_hidden" {
			position = 999999999
		}
		if c.branch.NotePosition != position {
			c.branch.NotePosition = position
			_, utc := util.NowPair()
			c.branch.UTCDateModified = utc
			if err := q.UpdateBranch(ctx, c.branch); err != nil {
				return err
			}
			change, err := s.recordChange(ctx, q, "branches", c.branch.BranchID, true, BranchPOJO(c.branch), false)
			if err != nil {
				return err
			}
			*changes = append(*changes, change)
		}
		position += 10
	}
	return nil
}
