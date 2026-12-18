package service

import (
	"context"
	"strings"

	"trilium-go/internal/model"
	"trilium-go/internal/store"
	"trilium-go/internal/util"
)

// isPluginOptionName reports whether name belongs to a plugin. Plugin options
// are never returned by GET /api/options.
func isPluginOptionName(name string) bool {
	return strings.HasPrefix(name, "plugin:")
}

// IsReadableOption reports whether GET /api/options returns the option.
func IsReadableOption(name string) bool {
	if isPluginOptionName(name) {
		return false
	}
	return allowedOptions[name] || readOnlyOptions[name] ||
		strings.HasPrefix(name, "keyboardShortcuts") ||
		strings.HasSuffix(name, "Collapsed") ||
		strings.HasPrefix(name, "hideArchivedNotes")
}

// IsAllowedOption reports whether a client may write the option.
func IsAllowedOption(name string) bool {
	return (IsReadableOption(name) && !readOnlyOptions[name]) || writeOnlyOptions[name]
}

func defaultOptionSynced(name string) (bool, bool) {
	for _, row := range defaultOptionTable {
		if row.name == name {
			return row.synced, true
		}
	}
	return false, false
}

// SeedOptions inserts the default options into a fresh database without
// overwriting values that already exist.
func (s *Service) SeedOptions(ctx context.Context) error {
	_, utc := util.NowPair()
	return s.Store.Tx(ctx, func(q *store.Queries) error {
		for _, row := range defaultOptionTable {
			value := row.value
			switch row.name {
			case "dbVersion":
				value = "248"
			case "lastDailyBackupDate", "lastWeeklyBackupDate", "lastMonthlyBackupDate":
				value = util.UTCNow()
			}
			if err := q.InsertOptionIfMissing(ctx, row.name, value, row.synced, utc); err != nil {
				return err
			}
		}
		if err := q.InsertOptionIfMissing(ctx, "documentId", util.NewSecret(16), false, utc); err != nil {
			return err
		}
		if err := q.InsertOptionIfMissing(ctx, "documentSecret", util.NewSecret(16), false, utc); err != nil {
			return err
		}
		return nil
	})
}

// GetOption returns one option value or the empty string when missing.
func (s *Service) GetOption(ctx context.Context, name string) (string, error) {
	opt, err := s.Store.Read().GetOption(ctx, name)
	if err == store.ErrNotFound {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return opt.Value, nil
}

// GetOptionMap returns every option value keyed by name.
func (s *Service) GetOptionMap(ctx context.Context) (map[string]string, error) {
	return s.Store.Read().GetOptionMap(ctx)
}

// IsPasswordSet reports whether a password hash is stored.
func (s *Service) IsPasswordSet(ctx context.Context) bool {
	value, err := s.GetOption(ctx, "passwordVerificationHash")
	return err == nil && value != ""
}

// UpdateOption writes one option if allowed, recording an entity change. It
// returns false when the option is not allowed to be changed by clients.
func (s *Service) UpdateOption(ctx context.Context, name, value string) (bool, error) {
	if !IsAllowedOption(name) {
		return false, nil
	}
	changes, err := s.setOptionInternal(ctx, name, value)
	if err != nil {
		return false, err
	}
	s.publishChanges(changes)
	return true, nil
}

// UpdateOptions writes several options atomically. If any option is not allowed
// the whole update is rolled back with an error naming the option.
func (s *Service) UpdateOptions(ctx context.Context, values map[string]string) error {
	// Validate every name before opening the transaction so an error leaves no
	// partial write (matching the original route's rollback).
	for name := range values {
		if !IsAllowedOption(name) {
			return Validation("Option '%s' is not allowed to be changed", name)
		}
	}
	var changes []*ChangePayload
	err := s.Store.Tx(ctx, func(q *store.Queries) error {
		_, utc := util.NowPair()
		for name, value := range values {
			if err := s.writeOptionTx(ctx, q, name, value, utc, &changes); err != nil {
				return err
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

func (s *Service) setOptionInternal(ctx context.Context, name, value string) ([]*ChangePayload, error) {
	var changes []*ChangePayload
	err := s.Store.Tx(ctx, func(q *store.Queries) error {
		_, utc := util.NowPair()
		return s.writeOptionTx(ctx, q, name, value, utc, &changes)
	})
	if err != nil {
		return nil, err
	}
	return changes, nil
}

func (s *Service) writeOptionTx(ctx context.Context, q *store.Queries, name, value, utc string, changes *[]*ChangePayload) error {
	synced := false
	if existing, err := q.GetOption(ctx, name); err == nil {
		synced = existing.IsSynced
	} else if def, ok := defaultOptionSynced(name); ok {
		synced = def
	}
	if err := q.UpsertOption(ctx, name, value, synced, utc); err != nil {
		return err
	}
	pojo := OptionPOJO(&model.Option{Name: name, Value: value, IsSynced: synced, UTCDateModified: utc})
	change, err := s.recordChange(ctx, q, "options", name, synced, pojo, false)
	if err != nil {
		return err
	}
	*changes = append(*changes, change)
	return nil
}

// setOptionTx writes an internal option (such as password fields) inside an
// existing transaction.
func (s *Service) setOptionTx(ctx context.Context, q *store.Queries, name, value string, utc string, synced bool, changes *[]*ChangePayload) error {
	if err := q.UpsertOption(ctx, name, value, synced, utc); err != nil {
		return err
	}
	if changes != nil {
		pojo := OptionPOJO(&model.Option{Name: name, Value: value, IsSynced: synced, UTCDateModified: utc})
		change, err := s.recordChange(ctx, q, "options", name, synced, pojo, false)
		if err != nil {
			return err
		}
		*changes = append(*changes, change)
	}
	return nil
}

// OptionsForAPI returns the client-facing option map with secret options removed
// and computed flags added, matching GET /api/options.
func (s *Service) OptionsForAPI(ctx context.Context) (map[string]string, error) {
	optionMap, err := s.GetOptionMap(ctx)
	if err != nil {
		return nil, err
	}
	result := map[string]string{}
	for name, value := range optionMap {
		if IsReadableOption(name) {
			result[name] = value
		}
	}
	if optionMap["passwordVerificationHash"] != "" {
		result["isPasswordSet"] = "true"
	} else {
		result["isPasswordSet"] = "false"
	}
	for name := range writeOnlyOptions {
		flag := "is" + strings.ToUpper(name[:1]) + name[1:] + "Set"
		if optionMap[name] != "" {
			result[flag] = "true"
		} else {
			result[flag] = "false"
		}
	}
	result["backendScriptingEnabled"] = "false"
	result["sqlConsoleEnabled"] = "false"
	result["allowLanAccess"] = "true"
	result["effectiveSyncServerHost"] = ""
	result["syncServerHostOverridden"] = "false"
	result["isLastSyncUnfinished"] = "false"
	result["isSecondFactorLegacy"] = "false"
	result["hasUserBackendScripts"] = "false"
	return result, nil
}
