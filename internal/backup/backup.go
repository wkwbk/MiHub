package backup

import (
	"compress/gzip"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/db"
	"github.com/wkwbk/MiHub/internal/repo"
)

const RestoreSnapshotCacheKey = "mihub_restore_snapshot_latest"

var secretStripKeys = []string{
	"webdavBackup",
	"adminPassword",
	"ADMIN_PASSWORD",
	"password",
	"cookieSecret",
	"COOKIE_SECRET",
	"githubToken",
	"GITHUB_TOKEN",
	"sessionSecret",
	"lastBackupAt",
	"lastBackupStatus",
	"lastBackupMessage",
	"lastBackupFile",
	"publicLinks",
	"publicCores",
	"twoFactor",
}

// Service implements v1/v2 backup export, atomic D1 migration restore, dry-run diff, WebDAV sync, and SQLite hot backup.
type Service struct {
	db        *db.DB
	settings  *repo.SettingsRepo
	cache     *repo.CacheRepo
	data      *repo.DataRepo
	guestbook *repo.GuestbookRepo
	agent     AgentStateSyncer
	webdavOpt WebdavTestOptions
}

// NewService constructs a backup service backed by SQLite repositories.
func NewService(
	database *db.DB,
	settings *repo.SettingsRepo,
	cache *repo.CacheRepo,
	data *repo.DataRepo,
	guestbook *repo.GuestbookRepo,
	agent AgentStateSyncer,
) *Service {
	return &Service{
		db:        database,
		settings:  settings,
		cache:     cache,
		data:      data,
		guestbook: guestbook,
		agent:     agent,
	}
}

// SetWebdavTestOptions injects test HTTP transport / local test allowance cleanly for unit tests.
func (s *Service) SetWebdavTestOptions(opts WebdavTestOptions) {
	s.webdavOpt = opts
}

func nowISO() string {
	return time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
}

// SanitizeSettings deep-clones settings and strips runtime secrets and sensitive fields.
func SanitizeSettings(settings map[string]any) map[string]any {
	if settings == nil {
		return nil
	}
	raw, err := json.Marshal(settings)
	if err != nil {
		return nil
	}
	var cloned map[string]any
	if err := json.Unmarshal(raw, &cloned); err != nil || cloned == nil {
		return nil
	}
	for _, k := range secretStripKeys {
		delete(cloned, k)
	}
	if ah, ok := cloned["agentHub"].(map[string]any); ok && ah != nil {
		ahCopy := make(map[string]any, len(ah))
		for k, v := range ah {
			ahCopy[k] = v
		}
		ahCopy["token"] = ""
		cloned["agentHub"] = ahCopy
	}
	return cloned
}

func stripEntityVersions(items []map[string]any) []map[string]any {
	out := make([]map[string]any, 0, len(items))
	for _, it := range items {
		cp := make(map[string]any, len(it))
		for k, v := range it {
			if k == "configVersion" || k == "version" {
				continue
			}
			cp[k] = v
		}
		out = append(out, cp)
	}
	return out
}

// Export produces a v1 (default) or v2 BackupPayload.
func (s *Service) Export(ctx context.Context, opts ExportOptions) (*BackupPayload, error) {
	scope := "dataOnly"
	if opts.Scope == "dataAndSettings" {
		scope = "dataAndSettings"
	}
	trigger := opts.Trigger
	if strings.TrimSpace(trigger) == "" {
		trigger = "manual"
	}
	ver := 1
	if strings.EqualFold(opts.Format, "v2") {
		ver = 2
	}

	subs, err := s.data.ListResources(ctx)
	if err != nil {
		return nil, err
	}
	profiles, err := s.data.ListProfiles(ctx)
	if err != nil {
		return nil, err
	}
	var ruleTemplates []map[string]any
	if found, _ := s.settings.GetJSON(ctx, repo.SettingsKeyRuleTemplates, &ruleTemplates); !found || ruleTemplates == nil {
		ruleTemplates = []map[string]any{}
	}

	settingsMain, _, _ := s.settings.GetMap(ctx, repo.SettingsKeyMain)
	includeAgent := false
	if opts.IncludeAgentState != nil {
		includeAgent = *opts.IncludeAgentState
	} else if wd, ok := settingsMain["webdavBackup"].(map[string]any); ok && wd != nil {
		if b, ok := wd["includeAgentState"].(bool); ok {
			includeAgent = b
		}
	}

	dataBlock := BackupDataBlock{
		Subscriptions: stripEntityVersions(subs),
		Profiles:      stripEntityVersions(profiles),
		RuleTemplates: ruleTemplates,
		Settings:      nil,
	}

	if scope == "dataAndSettings" {
		dataBlock.Settings = SanitizeSettings(settingsMain)
		var clientsAny, coresAny, linksAny any
		if ok, _ := s.settings.GetJSON(ctx, repo.SettingsKeyClients, &clientsAny); ok && clientsAny != nil {
			dataBlock.Clients = clientsAny
		}
		if ok, _ := s.settings.GetJSON(ctx, repo.SettingsKeyPublicCores, &coresAny); ok && coresAny != nil {
			dataBlock.PublicCores = coresAny
		}
		if ok, _ := s.settings.GetJSON(ctx, repo.SettingsKeyPublicLinks, &linksAny); ok && linksAny != nil {
			dataBlock.PublicLinks = linksAny
		}
	}

	if ver == 2 && s.guestbook != nil {
		if gb, err := s.guestbook.List(ctx); err == nil && gb != nil {
			dataBlock.Guestbook = gb
		}
	}

	agentStatus := ""
	if includeAgent && s.agent != nil {
		snap, err := s.agent.ExportStateSnapshot()
		if err != nil {
			agentStatus = "failed: " + err.Error()
		} else {
			dataBlock.AgentMasterState = snap
			agentStatus = "included"
		}
	}

	return &BackupPayload{
		Version:           ver,
		App:               "MiHub",
		Type:              "mihub-backup",
		Scope:             scope,
		ExportedAt:        nowISO(),
		Source:            map[string]any{"storageType": "sqlite", "trigger": trigger},
		AgentBackupStatus: agentStatus,
		Data:              dataBlock,
	}, nil
}

// NormalizePayload validates and converts v1, v2, or legacy local backups into a unified BackupPayload.
func NormalizePayload(raw any) (*BackupPayload, error) {
	m, ok := raw.(map[string]any)
	if !ok || m == nil {
		return nil, fmt.Errorf("无效的备份文件格式")
	}
	encoded, err := json.Marshal(m)
	if err != nil {
		return nil, fmt.Errorf("无效的备份文件格式")
	}

	if typ, _ := m["type"].(string); typ == "mihub-backup" {
		if dataMap, hasData := m["data"].(map[string]any); hasData && dataMap != nil {
			var parsed BackupPayload
			if err := json.Unmarshal(encoded, &parsed); err != nil {
				return nil, fmt.Errorf("无效的备份文件格式")
			}
			if parsed.Data.Subscriptions == nil {
				parsed.Data.Subscriptions = []map[string]any{}
			}
			if parsed.Data.Profiles == nil {
				parsed.Data.Profiles = []map[string]any{}
			}
			if parsed.Data.RuleTemplates == nil {
				parsed.Data.RuleTemplates = []map[string]any{}
			}
			if parsed.Scope != "dataAndSettings" {
				parsed.Scope = "dataOnly"
			}
			// Fallback publicCores/publicLinks from data.settings if absent at data level
			if parsed.Data.PublicCores == nil && parsed.Data.Settings != nil {
				if v, exists := parsed.Data.Settings["publicCores"]; exists {
					parsed.Data.PublicCores = v
				}
			}
			if parsed.Data.PublicLinks == nil && parsed.Data.Settings != nil {
				if v, exists := parsed.Data.Settings["publicLinks"]; exists {
					parsed.Data.PublicLinks = v
				}
			}
			return &parsed, nil
		}
	}

	// Legacy format: top-level subscriptions[] + optional manualNodes[]
	if _, hasSubs := m["subscriptions"].([]any); hasSubs {
		var legacy struct {
			Subscriptions []map[string]any `json:"subscriptions"`
			ManualNodes   []map[string]any `json:"manualNodes"`
			Profiles      []map[string]any `json:"profiles"`
			RuleTemplates []map[string]any `json:"ruleTemplates"`
		}
		if err := json.Unmarshal(encoded, &legacy); err != nil {
			return nil, fmt.Errorf("无效的备份文件格式")
		}
		merged := append([]map[string]any{}, legacy.Subscriptions...)
		merged = append(merged, legacy.ManualNodes...)
		if legacy.Profiles == nil {
			legacy.Profiles = []map[string]any{}
		}
		if legacy.RuleTemplates == nil {
			legacy.RuleTemplates = []map[string]any{}
		}
		return &BackupPayload{
			Version:    1,
			App:        "MiHub",
			Type:       "mihub-backup",
			Scope:      "dataOnly",
			ExportedAt: nowISO(),
			Source:     map[string]any{"storageType": "legacy-local", "trigger": "import"},
			Data: BackupDataBlock{
				Subscriptions: merged,
				Profiles:      legacy.Profiles,
				RuleTemplates: legacy.RuleTemplates,
			},
		}, nil
	}

	return nil, fmt.Errorf("无效的备份文件格式")
}

func computeCollectionDiff(existing, incoming []map[string]any, countManualSplit bool) CollectionDiff {
	existByID := make(map[string]string, len(existing))
	for _, it := range existing {
		id, _ := it["id"].(string)
		if strings.TrimSpace(id) == "" {
			continue
		}
		b, _ := json.Marshal(stripOneVersion(it))
		existByID[id] = string(b)
	}
	seen := make(map[string]struct{}, len(incoming))
	var d CollectionDiff
	for _, it := range incoming {
		id, _ := it["id"].(string)
		id = strings.TrimSpace(id)
		if countManualSplit {
			if repo.IsManualNodeRecord(it) {
				d.Manual++
			} else {
				d.Remote++
			}
		}
		seen[id] = struct{}{}
		b, _ := json.Marshal(stripOneVersion(it))
		prevJSON, existed := existByID[id]
		if !existed {
			d.Add++
		} else if prevJSON != string(b) {
			d.Update++
		} else {
			d.Unchanged++
		}
	}
	for eid := range existByID {
		if _, kept := seen[eid]; !kept {
			d.Delete++
		}
	}
	return d
}

func stripOneVersion(it map[string]any) map[string]any {
	cp := make(map[string]any, len(it))
	for k, v := range it {
		if k == "configVersion" || k == "version" {
			continue
		}
		cp[k] = v
	}
	return cp
}

// Restore restores a v1/v2/legacy backup atomically (or returns dry-run diff preview without writing).
func (s *Service) Restore(ctx context.Context, raw any, opts RestoreOptions) (map[string]any, error) {
	payload, err := NormalizePayload(raw)
	if err != nil {
		return nil, err
	}
	scope := payload.Scope
	if opts.Scope == "dataOnly" || opts.Scope == "dataAndSettings" {
		scope = opts.Scope
	}
	if scope != "dataAndSettings" {
		scope = "dataOnly"
	}

	existingSubs, err := s.data.ListResources(ctx)
	if err != nil {
		return nil, err
	}
	existingProfs, err := s.data.ListProfiles(ctx)
	if err != nil {
		return nil, err
	}
	var existingTemplates []map[string]any
	_, _ = s.settings.GetJSON(ctx, repo.SettingsKeyRuleTemplates, &existingTemplates)

	willRestoreSettings := scope == "dataAndSettings" && payload.Data.Settings != nil
	willRestoreAgent := (opts.RestoreAgentState == nil || *opts.RestoreAgentState) && len(payload.Data.AgentMasterState) > 0

	if opts.DryRun {
		subDiff := computeCollectionDiff(existingSubs, payload.Data.Subscriptions, true)
		profDiff := computeCollectionDiff(existingProfs, payload.Data.Profiles, false)
		return map[string]any{
			"success": true,
			"dryRun":  true,
			"message": "预检完成（未写入任何数据）",
			"scope":   scope,
			"restored": map[string]any{
				"subscriptions":    len(payload.Data.Subscriptions),
				"profiles":         len(payload.Data.Profiles),
				"ruleTemplates":    len(payload.Data.RuleTemplates),
				"settings":         willRestoreSettings,
				"agentMasterState": willRestoreAgent,
			},
			"diff": map[string]any{
				"subscriptions": subDiff,
				"profiles":      profDiff,
				"ruleTemplates": map[string]any{
					"before": len(existingTemplates),
					"after":  len(payload.Data.RuleTemplates),
				},
			},
		}, nil
	}

	// Pre-restore snapshot unless disabled
	if opts.CreateSnapshot == nil || *opts.CreateSnapshot {
		snapScope := "dataOnly"
		if scope == "dataAndSettings" {
			snapScope = "dataAndSettings"
		}
		if snap, snapErr := s.Export(ctx, ExportOptions{Scope: snapScope, Trigger: "pre-restore"}); snapErr == nil && s.cache != nil {
			_ = s.cache.PutJSON(ctx, RestoreSnapshotCacheKey, snap, nil)
		}
	}

	currentSettings, _, _ := s.settings.GetMap(ctx, repo.SettingsKeyMain)

	// Normalize incoming subscriptions & profiles IDs/versions before transaction
	incomingSubs := make([]map[string]any, 0, len(payload.Data.Subscriptions))
	incomingSubIDs := make(map[string]struct{}, len(payload.Data.Subscriptions))
	for _, it := range payload.Data.Subscriptions {
		cp := stripOneVersion(it)
		id, _ := cp["id"].(string)
		if strings.TrimSpace(id) == "" {
			continue
		}
		incomingSubIDs[id] = struct{}{}
		incomingSubs = append(incomingSubs, cp)
	}
	var deleteSubIDs []string
	for _, ex := range existingSubs {
		if id, _ := ex["id"].(string); id != "" {
			if _, keep := incomingSubIDs[id]; !keep {
				deleteSubIDs = append(deleteSubIDs, id)
			}
		}
	}

	incomingProfs := make([]map[string]any, 0, len(payload.Data.Profiles))
	incomingProfIDs := make(map[string]struct{}, len(payload.Data.Profiles))
	for _, p := range payload.Data.Profiles {
		cp := stripOneVersion(p)
		id, _ := cp["id"].(string)
		if strings.TrimSpace(id) == "" {
			continue
		}
		cp, _ = repo.EnsureProfileLinkID(cp)
		incomingProfIDs[id] = struct{}{}
		incomingProfs = append(incomingProfs, cp)
	}
	var deleteProfs []map[string]any
	for _, ex := range existingProfs {
		if id, _ := ex["id"].(string); id != "" {
			if _, keep := incomingProfIDs[id]; !keep {
				deleteProfs = append(deleteProfs, ex)
			}
		}
	}

	err = s.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		// 1. Delete removed subs/nodes
		for _, delID := range deleteSubIDs {
			if _, err := tx.ExecContext(txCtx, `DELETE FROM subscriptions WHERE id = ?`, delID); err != nil {
				return err
			}
			if _, err := tx.ExecContext(txCtx, `DELETE FROM nodes WHERE id = ?`, delID); err != nil {
				return err
			}
		}
		// 2. Upsert subscriptions/nodes with table routing
		if err := s.data.PutManyResourcesInTx(txCtx, tx, incomingSubs); err != nil {
			return err
		}
		// 3. Delete removed profiles & upsert incoming profiles
		for _, dp := range deleteProfs {
			if _, err := tx.ExecContext(txCtx, `DELETE FROM profiles WHERE id = ?`, dp["id"]); err != nil {
				return err
			}
		}
		if err := s.data.PutManyProfilesInTx(txCtx, tx, incomingProfs); err != nil {
			return err
		}
		// 4. Overwrite rule_templates
		tplJSON, _ := json.Marshal(payload.Data.RuleTemplates)
		if _, err := tx.ExecContext(
			txCtx,
			`INSERT INTO settings (key, value, created_at, updated_at) VALUES (?, ?, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
			 ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = CURRENT_TIMESTAMP`,
			repo.SettingsKeyRuleTemplates,
			string(tplJSON),
		); err != nil {
			return err
		}
		// 5. Optional v2 guestbook
		if payload.Version >= 2 && payload.Data.Guestbook != nil && s.guestbook != nil {
			if err := s.guestbook.ReplaceAllInTx(txCtx, tx, payload.Data.Guestbook); err != nil {
				return err
			}
		}
		// 6. Optional dataAndSettings settings restoration (preserving target secrets!)
		if willRestoreSettings {
			sanitized := SanitizeSettings(payload.Data.Settings)
			// Preserve target webdavBackup, twoFactor, and agentHub.token whenever omitted/blank
			if currentSettings["webdavBackup"] != nil {
				sanitized["webdavBackup"] = currentSettings["webdavBackup"]
			}
			if sanitized["twoFactor"] == nil && currentSettings["twoFactor"] != nil {
				sanitized["twoFactor"] = currentSettings["twoFactor"]
			}
			if curHub, ok := currentSettings["agentHub"].(map[string]any); ok && curHub != nil {
				if curTok, _ := curHub["token"].(string); strings.TrimSpace(curTok) != "" {
					nextHub, _ := sanitized["agentHub"].(map[string]any)
					if nextHub == nil {
						nextHub = map[string]any{}
					}
					if nextTok, _ := nextHub["token"].(string); strings.TrimSpace(nextTok) == "" {
						nextHub["token"] = curTok
					}
					sanitized["agentHub"] = nextHub
				}
			}
			setRaw, _ := json.Marshal(sanitized)
			if _, err := tx.ExecContext(
				txCtx,
				`INSERT INTO settings (key, value, created_at, updated_at) VALUES (?, ?, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
				 ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = CURRENT_TIMESTAMP`,
				repo.SettingsKeyMain,
				string(setRaw),
			); err != nil {
				return err
			}
			for key, val := range map[string]any{
				repo.SettingsKeyClients:     payload.Data.Clients,
				repo.SettingsKeyPublicCores: payload.Data.PublicCores,
				repo.SettingsKeyPublicLinks: payload.Data.PublicLinks,
			} {
				if val != nil {
					b, _ := json.Marshal(val)
					if _, err := tx.ExecContext(
						txCtx,
						`INSERT INTO settings (key, value, created_at, updated_at) VALUES (?, ?, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
						 ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = CURRENT_TIMESTAMP`,
						key,
						string(b),
					); err != nil {
						return err
					}
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	if s.cache != nil {
		_, _ = s.cache.DeleteNodeCaches(ctx, nil)
	}

	agentRestored := false
	agentWarning := ""
	if willRestoreAgent && s.agent != nil {
		if _, err := s.agent.ImportStateSnapshot(payload.Data.AgentMasterState); err != nil {
			agentWarning = err.Error()
		} else {
			agentRestored = true
		}
	}

	restoredMap := map[string]any{
		"subscriptions":    len(incomingSubs),
		"profiles":         len(incomingProfs),
		"ruleTemplates":    len(payload.Data.RuleTemplates),
		"settings":         willRestoreSettings,
		"agentMasterState": agentRestored,
	}
	msg := "备份恢复成功"
	if agentWarning != "" {
		restoredMap["agentRestoreWarning"] = agentWarning
		msg = "备份恢复完成（Agent 状态恢复警告: " + agentWarning + "）"
	}

	return map[string]any{
		"success":  true,
		"message":  msg,
		"scope":    scope,
		"restored": restoredMap,
	}, nil
}

// HotBackupGzip performs an online SQLite VACUUM INTO snapshot and streams gzip-compressed bytes into w.
func (s *Service) HotBackupGzip(ctx context.Context, w io.Writer) error {
	var b [6]byte
	_, _ = rand.Read(b[:])
	tmpPath := filepath.Join(os.TempDir(), fmt.Sprintf("mihub-hotbackup-%s.db", hex.EncodeToString(b[:])))
	defer os.Remove(tmpPath)

	if err := s.db.BackupTo(ctx, tmpPath); err != nil {
		return err
	}
	f, err := os.Open(tmpPath)
	if err != nil {
		return err
	}
	defer f.Close()

	gz := gzip.NewWriter(w)
	if _, err := io.Copy(gz, f); err != nil {
		_ = gz.Close()
		return err
	}
	return gz.Close()
}
