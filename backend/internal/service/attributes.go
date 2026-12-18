package service

import (
	"context"
	"errors"
	"strings"

	"trilium-go/internal/model"
	"trilium-go/internal/store"
	"trilium-go/internal/util"
)

// ReminderServiceLabels are the labels written by reminder code; clients cannot
// write them directly.
var ReminderServiceLabels = []string{"reminder:state", "reminder:activated", "reminder:mark"}

func isReminderServiceLabel(name string) bool {
	for _, label := range ReminderServiceLabels {
		if label == name {
			return true
		}
	}
	return false
}

// checkWritableAttributeName rejects the labels reserved for reminder code.
func checkWritableAttributeName(name string) error {
	if isReminderServiceLabel(name) {
		return Validation("The label '%s' is kept by Trilium and cannot be changed.", name)
	}
	return nil
}

// AttributeInputParams is the client payload for creating or updating an
// attribute.
type AttributeInputParams struct {
	AttributeID   string `json:"attributeId"`
	Type          string `json:"type"`
	Name          string `json:"name"`
	Value         string `json:"value"`
	Position      int    `json:"position"`
	IsInheritable bool   `json:"isInheritable"`
}

// GetEffectiveAttributes returns a note's owned attributes plus the attributes
// inherited from its ancestors and templates, mirroring BNote.getAttributes.
func GetEffectiveAttributes(ctx context.Context, q *store.Queries, noteID string) ([]*model.Attribute, error) {
	return getEffectiveAttributesPath(ctx, q, noteID, map[string]bool{})
}

func getEffectiveAttributesPath(ctx context.Context, q *store.Queries, noteID string, path map[string]bool) ([]*model.Attribute, error) {
	if path[noteID] {
		return nil, nil
	}
	owned, err := q.GetActiveAttributesByNote(ctx, noteID)
	if err != nil {
		return nil, err
	}
	parentAttrs := append([]*model.Attribute{}, owned...)
	newPath := map[string]bool{noteID: true}
	for k := range path {
		newPath[k] = true
	}

	if noteID != "root" && noteID != "_hidden" {
		parents, err := q.GetActiveBranchesByNote(ctx, noteID)
		if err != nil {
			return nil, err
		}
		seenParent := map[string]bool{}
		for _, branch := range parents {
			if seenParent[branch.ParentNoteID] {
				continue
			}
			seenParent[branch.ParentNoteID] = true
			parentEffective, err := getEffectiveAttributesPath(ctx, q, branch.ParentNoteID, newPath)
			if err != nil {
				return nil, err
			}
			for _, attr := range parentEffective {
				if attr.IsInheritable {
					parentAttrs = append(parentAttrs, attr)
				}
			}
		}
	}

	templateAttrs := []*model.Attribute{}
	for _, attr := range parentAttrs {
		if attr.Type == "relation" && (attr.Name == "template" || attr.Name == "inherit") {
			templateOwned, err := getEffectiveAttributesPath(ctx, q, attr.Value, newPath)
			if err != nil {
				return nil, err
			}
			for _, ta := range templateOwned {
				if ta.Type == "label" && (ta.Name == "template" || ta.Name == "workspaceTemplate") {
					continue
				}
				templateAttrs = append(templateAttrs, ta)
			}
		}
	}

	result := make([]*model.Attribute, 0, len(parentAttrs)+len(templateAttrs))
	added := map[string]bool{}
	for _, attr := range append(parentAttrs, templateAttrs...) {
		if !added[attr.AttributeID] {
			added[attr.AttributeID] = true
			result = append(result, attr)
		}
	}
	return result, nil
}

// GetNoteLabelValue returns the first effective label value with name, or "".
func (s *Service) GetNoteLabelValue(ctx context.Context, q *store.Queries, noteID, name string) string {
	attrs, err := GetEffectiveAttributes(ctx, q, noteID)
	if err != nil {
		return ""
	}
	for _, attr := range attrs {
		if attr.Type == "label" && attr.Name == name {
			return attr.Value
		}
	}
	return ""
}

// GetNoteLabel returns the first effective label with name, or nil.
func (s *Service) GetNoteLabel(ctx context.Context, q *store.Queries, noteID, name string) *model.Attribute {
	attrs, err := GetEffectiveAttributes(ctx, q, noteID)
	if err != nil {
		return nil
	}
	for _, attr := range attrs {
		if attr.Type == "label" && attr.Name == name {
			return attr
		}
	}
	return nil
}

// GetNoteRelationValue returns the first effective relation value with name.
func (s *Service) GetNoteRelationValue(ctx context.Context, q *store.Queries, noteID, name string) string {
	attrs, err := GetEffectiveAttributes(ctx, q, noteID)
	if err != nil {
		return ""
	}
	for _, attr := range attrs {
		if attr.Type == "relation" && attr.Name == name {
			return attr.Value
		}
	}
	return ""
}

// HasNoteLabel reports whether the note has an effective label with the name
// and optional value (empty value matches any value).
func (s *Service) HasNoteLabel(ctx context.Context, q *store.Queries, noteID, name, value string) bool {
	attrs, err := GetEffectiveAttributes(ctx, q, noteID)
	if err != nil {
		return false
	}
	for _, attr := range attrs {
		if attr.Type == "label" && attr.Name == name && (value == "" || attr.Value == value) {
			return true
		}
	}
	return false
}

// GetNoteAttributes returns the effective attributes of a note, sorted with
// owned attributes first as the cache exposes them.
func (s *Service) GetNoteAttributes(ctx context.Context, noteID string) ([]*model.Attribute, error) {
	return GetEffectiveAttributes(ctx, s.Store.Read(), noteID)
}

// getOwnedAttributeByID returns an attribute row owned by noteID.
func (s *Service) getOwnedAttributeOrThrow(ctx context.Context, q *store.Queries, noteID, attributeID string) (*model.Attribute, error) {
	attr, err := q.GetAttribute(ctx, attributeID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, NotFound("Attribute '%s' was not found.", attributeID)
	}
	if err != nil {
		return nil, err
	}
	if attr.NoteID != noteID {
		return nil, Validation("Attribute '%s' is not owned by %s", attributeID, noteID)
	}
	return attr, nil
}

func normalizeAttrType(attrType string) string {
	if attrType == "" {
		return "label"
	}
	return attrType
}

// CreateAttribute creates a new label or relation owned by noteID.
func (s *Service) CreateAttribute(ctx context.Context, noteID string, params AttributeInputParams) (*model.Attribute, error) {
	params.Type = normalizeAttrType(params.Type)
	if params.Type != "label" && params.Type != "relation" {
		return nil, Validation("Unrecognized attribute type '%s'. Only 'label' and 'relation' are possible values.", params.Type)
	}
	if params.Name == "" || strings.HasPrefix(params.Name, "#") || strings.HasPrefix(params.Name, "~") {
		return nil, Validation("Detect '#' or '~' in the attribute's name. In the API, attribute names should be set without these characters.")
	}
	if err := checkWritableAttributeName(params.Name); err != nil {
		return nil, err
	}
	var created *model.Attribute
	var changes []*ChangePayload
	err := s.Store.Tx(ctx, func(q *store.Queries) error {
		note, err := q.GetActiveNote(ctx, noteID)
		if errors.Is(err, store.ErrNotFound) {
			return Validation("Cannot find note with ID %s.", noteID)
		}
		if err != nil {
			return err
		}
		if params.Type == "relation" && params.Value != "" {
			if _, err := q.GetActiveNote(ctx, params.Value); errors.Is(err, store.ErrNotFound) {
				return Validation("Cannot find target note '%s' of relation '%s'.", params.Value, params.Name)
			} else if err != nil {
				return err
			}
		}
		_, utc := util.NowPair()
		attrID := params.AttributeID
		if attrID == "" {
			attrID = util.NewID()
		}
		attr := &model.Attribute{
			AttributeID:     attrID,
			NoteID:          note.NoteID,
			Type:            params.Type,
			Name:            params.Name,
			Value:           params.Value,
			Position:        params.Position,
			IsInheritable:   params.IsInheritable,
			UTCDateModified: utc,
		}
		if err := q.InsertAttribute(ctx, attr); err != nil {
			return err
		}
		change, err := s.recordChange(ctx, q, "attributes", attr.AttributeID, true, AttributePOJO(attr), false)
		if err != nil {
			return err
		}
		changes = append(changes, change)
		created = attr
		// child: prefixed attributes on a parent are copied to newly created
		// notes by copying during creation; nothing else to do here.
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.publishChanges(changes)
	return created, nil
}

// UpdateAttribute implements PUT /api/notes/:noteId/attribute. When attributeId
// is set it replaces the attribute under a new ID when its type, name or
// relation target changed; otherwise it creates a new attribute.
func (s *Service) UpdateAttribute(ctx context.Context, noteID string, params AttributeInputParams) (map[string]any, error) {
	params.Type = normalizeAttrType(params.Type)
	if err := checkWritableAttributeName(params.Name); err != nil {
		return nil, err
	}
	var result = map[string]any{}
	var changes []*ChangePayload
	err := s.Store.Tx(ctx, func(q *store.Queries) error {
		note, err := q.GetActiveNote(ctx, noteID)
		if errors.Is(err, store.ErrNotFound) {
			return Validation("Cannot find note with ID %s.", noteID)
		}
		if err != nil {
			return err
		}
		_, utc := util.NowPair()
		if params.AttributeID != "" {
			oldAttr, err := q.GetAttribute(ctx, params.AttributeID)
			if errors.Is(err, store.ErrNotFound) {
				return NotFound("Attribute '%s' was not found.", params.AttributeID)
			}
			if err != nil {
				return err
			}
			if oldAttr.NoteID != noteID {
				return Validation("Attribute '%s' is not owned by %s", params.AttributeID, noteID)
			}
			if err := checkWritableAttributeName(oldAttr.Name); err != nil {
				return err
			}
			changesHappened := oldAttr.Type != params.Type || oldAttr.Name != params.Name ||
				(oldAttr.Type == "relation" && oldAttr.Value != params.Value)
			if changesHappened {
				if params.Type == "relation" && params.Value == "" {
					// Clearing a relation removes the old attribute without a replacement.
					oldAttr.IsDeleted = true
					oldAttr.UTCDateModified = utc
					if err := q.UpdateAttribute(ctx, oldAttr); err != nil {
						return err
					}
					change, err := s.recordChange(ctx, q, "attributes", oldAttr.AttributeID, true, AttributePOJO(oldAttr), false)
					if err != nil {
						return err
					}
					changes = append(changes, change)
					result["attributeId"] = nil
					return nil
				}
				newAttr := &model.Attribute{
					AttributeID:     util.NewID(),
					NoteID:          noteID,
					Type:            params.Type,
					Name:            params.Name,
					Value:           params.Value,
					Position:        params.Position,
					IsInheritable:   params.IsInheritable,
					UTCDateModified: utc,
				}
				if err := q.InsertAttribute(ctx, newAttr); err != nil {
					return err
				}
				change, err := s.recordChange(ctx, q, "attributes", newAttr.AttributeID, true, AttributePOJO(newAttr), false)
				if err != nil {
					return err
				}
				changes = append(changes, change)
				oldAttr.IsDeleted = true
				oldAttr.UTCDateModified = utc
				if err := q.UpdateAttribute(ctx, oldAttr); err != nil {
					return err
				}
				oldChange, err := s.recordChange(ctx, q, "attributes", oldAttr.AttributeID, true, AttributePOJO(oldAttr), false)
				if err != nil {
					return err
				}
				changes = append(changes, oldChange)
				result["attributeId"] = newAttr.AttributeID
				return nil
			}
			oldAttr.Value = params.Value
			oldAttr.Position = params.Position
			oldAttr.IsInheritable = params.IsInheritable
			oldAttr.UTCDateModified = utc
			if err := q.UpdateAttribute(ctx, oldAttr); err != nil {
				return err
			}
			change, err := s.recordChange(ctx, q, "attributes", oldAttr.AttributeID, true, AttributePOJO(oldAttr), false)
			if err != nil {
				return err
			}
			changes = append(changes, change)
			result["attributeId"] = oldAttr.AttributeID
			return nil
		}

		if params.Type == "relation" && strings.TrimSpace(params.Value) == "" {
			return nil
		}
		if params.Name == "" {
			return nil
		}
		attr := &model.Attribute{
			AttributeID:     util.NewID(),
			NoteID:          note.NoteID,
			Type:            params.Type,
			Name:            params.Name,
			Value:           params.Value,
			Position:        params.Position,
			IsInheritable:   params.IsInheritable,
			UTCDateModified: utc,
		}
		if params.Type == "relation" {
			if _, err := q.GetActiveNote(ctx, params.Value); errors.Is(err, store.ErrNotFound) {
				return nil
			} else if err != nil {
				return err
			}
		}
		if err := q.InsertAttribute(ctx, attr); err != nil {
			return err
		}
		change, err := s.recordChange(ctx, q, "attributes", attr.AttributeID, true, AttributePOJO(attr), false)
		if err != nil {
			return err
		}
		changes = append(changes, change)
		result["attributeId"] = attr.AttributeID
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.publishChanges(changes)
	return result, nil
}

// SetAttribute implements PUT /api/notes/:noteId/set-attribute: updates the
// first matching active attribute or creates it.
func (s *Service) SetAttribute(ctx context.Context, noteID string, params AttributeInputParams) error {
	params.Type = normalizeAttrType(params.Type)
	if err := checkWritableAttributeName(params.Name); err != nil {
		return err
	}
	var changes []*ChangePayload
	err := s.Store.Tx(ctx, func(q *store.Queries) error {
		if _, err := q.GetActiveNote(ctx, noteID); errors.Is(err, store.ErrNotFound) {
			return Validation("Cannot find note with ID %s.", noteID)
		} else if err != nil {
			return err
		}
		_, utc := util.NowPair()
		existing, err := q.GetActiveAttributeByName(ctx, noteID, params.Type, params.Name)
		if err == nil {
			existing.Value = params.Value
			if params.Position != 0 {
				existing.Position = params.Position
			}
			if existing.IsInheritable != params.IsInheritable {
				existing.IsInheritable = params.IsInheritable
			}
			existing.UTCDateModified = utc
			if err := q.UpdateAttribute(ctx, existing); err != nil {
				return err
			}
			change, err := s.recordChange(ctx, q, "attributes", existing.AttributeID, true, AttributePOJO(existing), false)
			if err != nil {
				return err
			}
			changes = append(changes, change)
			return nil
		}
		if !errors.Is(err, store.ErrNotFound) {
			return err
		}
		attr := &model.Attribute{
			AttributeID:     util.NewID(),
			NoteID:          noteID,
			Type:            params.Type,
			Name:            params.Name,
			Value:           params.Value,
			Position:        params.Position,
			IsInheritable:   params.IsInheritable,
			UTCDateModified: utc,
		}
		if err := q.InsertAttribute(ctx, attr); err != nil {
			return err
		}
		change, err := s.recordChange(ctx, q, "attributes", attr.AttributeID, true, AttributePOJO(attr), false)
		if err != nil {
			return err
		}
		changes = append(changes, change)
		return nil
	})
	if err != nil {
		return err
	}
	s.publishChanges(changes)
	return nil
}

// DeleteAttribute soft-deletes an attribute owned by noteID.
func (s *Service) DeleteAttribute(ctx context.Context, noteID, attributeID string) error {
	var changes []*ChangePayload
	err := s.Store.Tx(ctx, func(q *store.Queries) error {
		attr, err := q.GetActiveAttribute(ctx, attributeID)
		if errors.Is(err, store.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := checkWritableAttributeName(attr.Name); err != nil {
			return err
		}
		if attr.NoteID != noteID {
			return Validation("Attribute %s is not owned by %s", attributeID, noteID)
		}
		_, utc := util.NowPair()
		attr.IsDeleted = true
		attr.UTCDateModified = utc
		if err := q.UpdateAttribute(ctx, attr); err != nil {
			return err
		}
		change, err := s.recordChange(ctx, q, "attributes", attr.AttributeID, true, AttributePOJO(attr), false)
		if err != nil {
			return err
		}
		changes = append(changes, change)
		return nil
	})
	if err != nil {
		return err
	}
	s.publishChanges(changes)
	return nil
}

// UpdateAttributesList implements PUT /api/notes/:noteId/attributes: reconciles
// the note's owned attributes with the incoming list.
func (s *Service) UpdateAttributesList(ctx context.Context, noteID string, incoming []AttributeInputParams, autoLink bool) error {
	var changes []*ChangePayload
	err := s.Store.Tx(ctx, func(q *store.Queries) error {
		if _, err := q.GetActiveNote(ctx, noteID); errors.Is(err, store.ErrNotFound) {
			return Validation("Cannot find note with ID %s.", noteID)
		} else if err != nil {
			return err
		}
		existing, err := q.GetActiveAttributesByNote(ctx, noteID)
		if err != nil {
			return err
		}
		remaining := make([]*model.Attribute, 0, len(existing))
		for _, attr := range existing {
			if isReminderServiceLabel(attr.Name) {
				continue
			}
			remaining = append(remaining, attr)
		}
		_, utc := util.NowPair()
		position := 0
		for _, inc := range incoming {
			if isReminderServiceLabel(inc.Name) {
				continue
			}
			inc.Type = normalizeAttrType(inc.Type)
			position += 10

			// Exact match: update position and consume.
			matchedExact := -1
			for i, attr := range remaining {
				if attr.Type == inc.Type && attr.Name == inc.Name && attr.IsInheritable == inc.IsInheritable && attr.Value == inc.Value {
					matchedExact = i
					break
				}
			}
			if matchedExact >= 0 {
				attr := remaining[matchedExact]
				remaining = append(remaining[:matchedExact], remaining[matchedExact+1:]...)
				if attr.Position != inc.Position && inc.Position != 0 {
					attr.Position = inc.Position
				} else if attr.Position != position {
					attr.Position = position
				}
				attr.UTCDateModified = utc
				if err := q.UpdateAttribute(ctx, attr); err != nil {
					return err
				}
				change, err := s.recordChange(ctx, q, "attributes", attr.AttributeID, true, AttributePOJO(attr), false)
				if err != nil {
					return err
				}
				changes = append(changes, change)
				continue
			}
			if inc.Type == "relation" {
				if _, err := q.GetActiveNote(ctx, inc.Value); errors.Is(err, store.ErrNotFound) {
					continue
				} else if err != nil {
					return err
				}
			}
			// Match by type, name and inheritable ignoring value.
			matchedLoose := -1
			for i, attr := range remaining {
				if attr.Type == inc.Type && attr.Name == inc.Name && attr.IsInheritable == inc.IsInheritable {
					matchedLoose = i
					break
				}
			}
			if matchedLoose >= 0 {
				attr := remaining[matchedLoose]
				remaining = append(remaining[:matchedLoose], remaining[matchedLoose+1:]...)
				attr.Value = inc.Value
				attr.Position = position
				attr.UTCDateModified = utc
				if err := q.UpdateAttribute(ctx, attr); err != nil {
					return err
				}
				change, err := s.recordChange(ctx, q, "attributes", attr.AttributeID, true, AttributePOJO(attr), false)
				if err != nil {
					return err
				}
				changes = append(changes, change)
				continue
			}
			newAttr := &model.Attribute{
				AttributeID:     util.NewID(),
				NoteID:          noteID,
				Type:            inc.Type,
				Name:            inc.Name,
				Value:           inc.Value,
				Position:        position,
				IsInheritable:   inc.IsInheritable,
				UTCDateModified: utc,
			}
			if err := q.InsertAttribute(ctx, newAttr); err != nil {
				return err
			}
			change, err := s.recordChange(ctx, q, "attributes", newAttr.AttributeID, true, AttributePOJO(newAttr), false)
			if err != nil {
				return err
			}
			changes = append(changes, change)
		}
		if !autoLink {
			for _, attr := range remaining {
				attr.IsDeleted = true
				attr.UTCDateModified = utc
				if err := q.UpdateAttribute(ctx, attr); err != nil {
					return err
				}
				change, err := s.recordChange(ctx, q, "attributes", attr.AttributeID, true, AttributePOJO(attr), false)
				if err != nil {
					return err
				}
				changes = append(changes, change)
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	s.publishChanges(changes)
	return nil
}

// SetRelation implements PUT /api/notes/:noteId/relations/:name/to/:target.
func (s *Service) SetRelation(ctx context.Context, noteID, name, targetNoteID string) (*model.Attribute, error) {
	if err := checkWritableAttributeName(name); err != nil {
		return nil, err
	}
	var result *model.Attribute
	var changes []*ChangePayload
	err := s.Store.Tx(ctx, func(q *store.Queries) error {
		if _, err := q.GetActiveNote(ctx, noteID); errors.Is(err, store.ErrNotFound) {
			return NotFound("Note '%s' doesn't exist.", noteID)
		} else if err != nil {
			return err
		}
		if _, err := q.GetActiveNote(ctx, targetNoteID); errors.Is(err, store.ErrNotFound) {
			return NotFound("Note '%s' doesn't exist.", targetNoteID)
		} else if err != nil {
			return err
		}
		_, utc := util.NowPair()
		attr, err := q.GetActiveRelation(ctx, noteID, name, targetNoteID)
		if err == nil {
			result = attr
			return nil
		}
		if !errors.Is(err, store.ErrNotFound) {
			return err
		}
		attr = &model.Attribute{
			AttributeID:     util.NewID(),
			NoteID:          noteID,
			Type:            "relation",
			Name:            name,
			Value:           targetNoteID,
			UTCDateModified: utc,
		}
		if err := q.InsertAttribute(ctx, attr); err != nil {
			return err
		}
		change, err := s.recordChange(ctx, q, "attributes", attr.AttributeID, true, AttributePOJO(attr), false)
		if err != nil {
			return err
		}
		changes = append(changes, change)
		result = attr
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.publishChanges(changes)
	return result, nil
}

// DeleteRelation implements DELETE /api/notes/:noteId/relations/:name/to/:target.
func (s *Service) DeleteRelation(ctx context.Context, noteID, name, targetNoteID string) error {
	if err := checkWritableAttributeName(name); err != nil {
		return err
	}
	var changes []*ChangePayload
	err := s.Store.Tx(ctx, func(q *store.Queries) error {
		attr, err := q.GetActiveRelation(ctx, noteID, name, targetNoteID)
		if errors.Is(err, store.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		_, utc := util.NowPair()
		attr.IsDeleted = true
		attr.UTCDateModified = utc
		if err := q.UpdateAttribute(ctx, attr); err != nil {
			return err
		}
		change, err := s.recordChange(ctx, q, "attributes", attr.AttributeID, true, AttributePOJO(attr), false)
		if err != nil {
			return err
		}
		changes = append(changes, change)
		return nil
	})
	if err != nil {
		return err
	}
	s.publishChanges(changes)
	return nil
}

// GetAttributeNames implements GET /api/attribute-names.
func (s *Service) GetAttributeNames(ctx context.Context, attrType, query string) ([]string, error) {
	found, err := s.Store.Read().GetAttributeNames(ctx, attrType, query)
	if err != nil {
		return nil, err
	}
	queryLower := strings.ToLower(query)
	names := append([]string{}, found...)
	exists := map[string]bool{}
	for _, n := range names {
		exists[n] = true
	}
	for _, builtin := range builtinAttributes {
		if builtin.Type == attrType && strings.Contains(strings.ToLower(builtin.Name), queryLower) && !exists[builtin.Name] {
			exists[builtin.Name] = true
			names = append(names, builtin.Name)
		}
	}
	linkNames := map[string]bool{
		"internalLink": true, "imageLink": true, "includeNoteLink": true,
		"relationMapLink": true, "internalBookmark": true,
	}
	filtered := make([]string, 0, len(names))
	for _, name := range names {
		if linkNames[name] || isReminderServiceLabel(name) {
			continue
		}
		filtered = append(filtered, name)
	}
	// Names starting with the query first, then alphabetical.
	sortStringsStable(filtered, func(a, b string) bool {
		aLow, bLow := strings.ToLower(a), strings.ToLower(b)
		ap := strings.HasPrefix(aLow, queryLower)
		bp := strings.HasPrefix(bLow, queryLower)
		if ap != bp {
			return ap
		}
		return aLow < bLow
	})
	return filtered, nil
}

// sortStringsStable sorts a string slice with a less function.
func sortStringsStable(items []string, less func(a, b string) bool) {
	for i := 1; i < len(items); i++ {
		for j := i; j > 0 && less(items[j], items[j-1]); j-- {
			items[j], items[j-1] = items[j-1], items[j]
		}
	}
}

// GetAttributeValues implements GET /api/attribute-values/:name.
func (s *Service) GetAttributeValues(ctx context.Context, name string) ([]string, error) {
	if isReminderServiceLabel(name) {
		return []string{}, nil
	}
	values, err := s.Store.Read().GetAttributeValues(ctx, name)
	if values == nil {
		values = []string{}
	}
	return values, err
}
