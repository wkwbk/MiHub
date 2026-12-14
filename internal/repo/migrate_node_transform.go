package repo

import (
	"context"
	"database/sql"
	"strings"

	"github.com/wkwbk/MiHub/internal/core"
)

func hasNonEmptyRuleList(raw any) bool {
	if raw == nil {
		return false
	}
	switch s := raw.(type) {
	case []any:
		return len(s) > 0
	case []core.OperatorRule:
		return len(s) > 0
	default:
		return false
	}
}

func resolveLegacyPresetNodeTransform(profile map[string]any, presets map[string]map[string]any) map[string]any {
	if nt, ok := profile["nodeTransform"].(map[string]any); ok && len(nt) > 0 {
		return nt
	}
	presetID, _ := profile["nodeTransformPresetId"].(string)
	presetID = strings.TrimSpace(presetID)
	if presetID != "" && presets != nil {
		if cfg, ok := presets[presetID]; ok && len(cfg) > 0 {
			return cfg
		}
	}
	return nil
}

// MigrateLegacyNodeTransform idempotently converts any persisted legacy `nodeTransform`
// and `nodeTransformPresetId` configs on subscriptions, profiles, and settings into
// unified `operators` rules, gated by a one-time settings completion marker.
func MigrateLegacyNodeTransform(ctx context.Context, data *DataRepo, settings *SettingsRepo) error {
	if data == nil || settings == nil {
		return nil
	}
	var done bool
	if ok, err := settings.GetJSON(ctx, SettingsKeyLegacyNodeTransformDone, &done); err == nil && ok && done {
		return nil
	}

	settingsMain, settingsFound, err := settings.GetMap(ctx, SettingsKeyMain)
	if err != nil {
		return err
	}

	presetByID := make(map[string]map[string]any)
	if presets, ok := settingsMain["nodeTransformPresets"].([]any); ok {
		for _, el := range presets {
			item, ok := el.(map[string]any)
			if !ok {
				continue
			}
			id, _ := item["id"].(string)
			id = strings.TrimSpace(id)
			if id == "" {
				continue
			}
			if cfg, ok := item["config"].(map[string]any); ok && len(cfg) > 0 {
				presetByID[id] = cfg
			}
		}
	}

	subs, err := data.ListRemoteSubscriptions(ctx)
	if err != nil {
		return err
	}
	var updatedSubs []map[string]any
	for _, sub := range subs {
		rawNT, hasNT := sub["nodeTransform"]
		if !hasNT {
			continue
		}
		if !hasNonEmptyRuleList(sub["operators"]) {
			if ntMap, ok := rawNT.(map[string]any); ok {
				if ops := core.ConvertLegacyNodeTransformToOperators(ntMap); len(ops) > 0 {
					sub["operators"] = ops
				}
			}
		}
		delete(sub, "nodeTransform")
		sub["configVersion"] = NormalizeConfigVersion(sub["configVersion"]) + 1
		updatedSubs = append(updatedSubs, sub)
	}

	profiles, err := data.ListProfiles(ctx)
	if err != nil {
		return err
	}
	var updatedProfiles []map[string]any
	for _, p := range profiles {
		_, hasNT := p["nodeTransform"]
		_, hasPreset := p["nodeTransformPresetId"]
		if !hasNT && !hasPreset {
			continue
		}
		if !hasNonEmptyRuleList(p["operators"]) {
			if effectiveNT := resolveLegacyPresetNodeTransform(p, presetByID); len(effectiveNT) > 0 {
				if ops := core.ConvertLegacyNodeTransformToOperators(effectiveNT); len(ops) > 0 {
					p["operators"] = ops
				}
			}
		}
		delete(p, "nodeTransform")
		delete(p, "nodeTransformPresetId")
		p["configVersion"] = NormalizeConfigVersion(p["configVersion"]) + 1
		updatedProfiles = append(updatedProfiles, p)
	}

	needSettingsSave := false
	if settingsFound {
		_, hasPresetsKey := settingsMain["nodeTransformPresets"]
		_, hasLegacyNTKey := settingsMain["nodeTransform"]
		if hasPresetsKey || hasLegacyNTKey {
			delete(settingsMain, "nodeTransformPresets")
			delete(settingsMain, "nodeTransform")
			needSettingsSave = true
		}
	}

	return settings.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		if len(updatedSubs) > 0 {
			if err := data.PutManyResourcesInTx(txCtx, tx, updatedSubs); err != nil {
				return err
			}
		}
		if len(updatedProfiles) > 0 {
			if err := data.PutManyProfilesInTx(txCtx, tx, updatedProfiles); err != nil {
				return err
			}
		}
		if needSettingsSave {
			if err := settings.PutJSONInTx(txCtx, tx, SettingsKeyMain, settingsMain); err != nil {
				return err
			}
		}
		return settings.PutJSONInTx(txCtx, tx, SettingsKeyLegacyNodeTransformDone, true)
	})
}
