package backup

import (
	"compress/gzip"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/wkwbk/MiHub/internal/db"
	"github.com/wkwbk/MiHub/internal/httpx"
	"github.com/wkwbk/MiHub/internal/logging"
	"github.com/wkwbk/MiHub/internal/netutil"
	"github.com/wkwbk/MiHub/internal/repo"
)

const (
	CurrentVersion          = 2
	RestoreSnapshotCacheKey = "mihub_restore_snapshot_latest"
)

var alwaysStripKeys = []string{
	"webdavBackup",
	"r2Backup",
	"adminPassword",
	"password",
	"cookieSecret",
	"github",
	"sessionSecret",
	"twoFactor",
}

var integrationSecretKeys = []string{
	"notifications",
	"telegramPushConfig",
	"turnstile",
	"shortLink",
	"externalApi",
	"cronSecret",
}

// Service implements v2 backup export, atomic SQLite restore, dry-run diff, WebDAV sync, and SQLite hot backup.
type Service struct {
	mu             sync.RWMutex
	db             *db.DB
	settings       *repo.SettingsRepo
	cache          *repo.CacheRepo
	data           *repo.DataRepo
	guestbook      *repo.GuestbookRepo
	agent          AgentStateSyncer
	afterRestore   func(ctx context.Context, settings map[string]any)
	outboundPolicy netutil.OutboundPolicy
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

// SetOutboundPolicy updates the outbound HTTP policy for remote backup backends (WebDAV / R2).
func (s *Service) SetOutboundPolicy(policy netutil.OutboundPolicy) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.outboundPolicy = policy
	s.mu.Unlock()
}

// SetAfterRestoreHook registers a callback invoked after a non-dry-run restore updates settings or agent state.
func (s *Service) SetAfterRestoreHook(fn func(ctx context.Context, settings map[string]any)) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.afterRestore = fn
	s.mu.Unlock()
}

func (s *Service) getOutboundPolicy() netutil.OutboundPolicy {
	if s == nil {
		return netutil.OutboundPolicy{}
	}
	s.mu.RLock()
	policy := s.outboundPolicy
	s.mu.RUnlock()
	return policy
}

// SanitizeSettings deep-clones settings and strips instance-bound credentials and runtime metadata,
// while preserving integration settings (shortLink, notifications, telegramPushConfig, turnstile, externalApi, cronSecret).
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
	for _, k := range alwaysStripKeys {
		delete(cloned, k)
	}
	return cloned
}

func stripEntityVersions(items []map[string]any) []map[string]any {
	out := make([]map[string]any, 0, len(items))
	for _, it := range items {
		out = append(out, stripOneVersion(it))
	}
	return out
}

func isLegacyAgentNodeRecord(it map[string]any) bool {
	if it == nil {
		return false
	}
	if id, _ := it["id"].(string); strings.HasPrefix(strings.ToLower(strings.TrimSpace(id)), "agent:") {
		return true
	}
	if src, _ := it["source"].(string); strings.EqualFold(strings.TrimSpace(src), "agent") {
		return true
	}
	return false
}

func filterPureResources(items []map[string]any) []map[string]any {
	out := make([]map[string]any, 0, len(items))
	for _, it := range items {
		if isLegacyAgentNodeRecord(it) {
			continue
		}
		out = append(out, it)
	}
	return out
}

// Export produces a v2 BackupPayload.
func (s *Service) Export(ctx context.Context, opts ExportOptions) (*BackupPayload, error) {
	scope := "dataOnly"
	if opts.Scope == "dataAndSettings" {
		scope = "dataAndSettings"
	}
	trigger := opts.Trigger
	if strings.TrimSpace(trigger) == "" {
		trigger = "manual"
	}

	subs, err := s.data.ListResources(ctx)
	if err != nil {
		return nil, err
	}
	subs = filterPureResources(subs)
	profiles, err := s.data.ListProfiles(ctx)
	if err != nil {
		return nil, err
	}
	profileMembers, err := s.data.ListAllProfileMembers(ctx)
	if err != nil {
		return nil, err
	}
	profileShares, err := s.data.ListAllProfileShares(ctx)
	if err != nil {
		return nil, err
	}
	profileShortLinks, err := s.data.ListAllProfileShortLinks(ctx)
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
		Subscriptions:     stripEntityVersions(subs),
		Profiles:          stripEntityVersions(profiles),
		ProfileMembers:    profileMembers,
		ProfileShares:     profileShares,
		ProfileShortLinks: profileShortLinks,
		RuleTemplates:     ruleTemplates,
		Settings:          nil,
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

	if s.guestbook != nil {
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
		Version:           CurrentVersion,
		App:               "MiHub",
		Type:              "mihub-backup",
		Scope:             scope,
		ExportedAt:        httpx.NowISO(),
		Source:            map[string]any{"storageType": "sqlite", "trigger": trigger},
		AgentBackupStatus: agentStatus,
		Data:              dataBlock,
	}, nil
}

// NormalizePayload validates and normalizes a mihub-backup payload into a unified BackupPayload.
func NormalizePayload(raw any) (*BackupPayload, error) {
	m, ok := raw.(map[string]any)
	if !ok || m == nil {
		return nil, fmt.Errorf("无效的备份文件格式")
	}
	typ, _ := m["type"].(string)
	dataMap, hasData := m["data"].(map[string]any)
	if typ != "mihub-backup" || !hasData || dataMap == nil {
		return nil, fmt.Errorf("无效的备份文件格式")
	}

	encoded, err := json.Marshal(m)
	if err != nil {
		return nil, fmt.Errorf("无效的备份文件格式")
	}
	var parsed BackupPayload
	if err := json.Unmarshal(encoded, &parsed); err != nil {
		return nil, fmt.Errorf("无效的备份文件格式")
	}
	if parsed.Version != CurrentVersion {
		return nil, fmt.Errorf("不支持的备份版本: %d", parsed.Version)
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
	return &parsed, nil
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
		if k == "configVersion" {
			continue
		}
		cp[k] = v
	}
	return cp
}

// Restore restores a v2 backup atomically (or returns dry-run diff preview without writing).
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

	purePayloadSubs := filterPureResources(payload.Data.Subscriptions)
	if opts.DryRun {
		subDiff := computeCollectionDiff(existingSubs, purePayloadSubs, true)
		profDiff := computeCollectionDiff(existingProfs, payload.Data.Profiles, false)
		return map[string]any{
			"success": true,
			"dryRun":  true,
			"message": "预检完成（未写入任何数据）",
			"scope":   scope,
			"restored": map[string]any{
				"subscriptions":    len(purePayloadSubs),
				"profiles":         len(payload.Data.Profiles),
				"profileMembers":   len(payload.Data.ProfileMembers),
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

	// Normalize incoming subscriptions & profiles IDs/versions before transaction (strip legacy agent:* nodes).
	incomingSubs := make([]map[string]any, 0, len(purePayloadSubs))
	incomingSubIDs := make(map[string]struct{}, len(purePayloadSubs))
	for _, it := range purePayloadSubs {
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
		if err := s.data.DeleteResourcesByIDsInTx(txCtx, tx, deleteSubIDs, false); err != nil {
			return err
		}
		// 2. Upsert subscriptions/nodes with table routing
		if err := s.data.PutManyResourcesInTx(txCtx, tx, incomingSubs); err != nil {
			return err
		}
		// 3. Delete removed profiles & upsert incoming profiles
		if err := s.data.DeleteProfilesByIDsInTx(txCtx, tx, deleteProfs, false); err != nil {
			return err
		}
		if err := s.data.PutManyProfilesInTx(txCtx, tx, incomingProfs); err != nil {
			return err
		}
		validMembers := make([]repo.ProfileMemberRecord, 0, len(payload.Data.ProfileMembers))
		for _, pm := range payload.Data.ProfileMembers {
			pid := strings.TrimSpace(pm.ProfileID)
			mid := strings.TrimSpace(pm.MemberID)
			if pid == "" || mid == "" {
				continue
			}
			if _, ok := incomingProfIDs[pid]; !ok {
				continue
			}
			validMembers = append(validMembers, pm)
		}
		if err := s.data.ReplaceAllProfileMembersInTx(txCtx, tx, validMembers); err != nil {
			return err
		}
		if payload.Data.ProfileShares != nil {
			validShares := make([]repo.ProfileShare, 0, len(payload.Data.ProfileShares))
			for _, sh := range payload.Data.ProfileShares {
				pid := strings.TrimSpace(sh.ProfileID)
				if _, ok := incomingProfIDs[pid]; !ok {
					continue
				}
				if strings.TrimSpace(sh.ID) == "" || strings.TrimSpace(sh.Token) == "" {
					continue
				}
				validShares = append(validShares, sh)
			}
			if err := s.data.ReplaceAllProfileSharesInTx(txCtx, tx, validShares); err != nil {
				return err
			}
		}
		if payload.Data.ProfileShortLinks != nil {
			validLinks := make([]repo.ProfileShortLinkRecord, 0, len(payload.Data.ProfileShortLinks))
			for _, ln := range payload.Data.ProfileShortLinks {
				pid := strings.TrimSpace(ln.ProfileID)
				if _, ok := incomingProfIDs[pid]; !ok {
					continue
				}
				if strings.TrimSpace(ln.Slug) == "" {
					continue
				}
				validLinks = append(validLinks, ln)
			}
			if err := s.data.ReplaceAllProfileShortLinksInTx(txCtx, tx, validLinks); err != nil {
				return err
			}
		}
		// 4. Overwrite rule_templates
		if err := s.settings.PutJSONInTx(txCtx, tx, repo.SettingsKeyRuleTemplates, payload.Data.RuleTemplates); err != nil {
			return err
		}
		// 5. Optional guestbook
		if payload.Data.Guestbook != nil && s.guestbook != nil {
			if err := s.guestbook.ReplaceAllInTx(txCtx, tx, payload.Data.Guestbook); err != nil {
				return err
			}
		}
		// 6. Optional dataAndSettings settings restoration (preserving instance-bound secrets!)
		if willRestoreSettings {
			sanitized := SanitizeSettings(payload.Data.Settings)
			if sanitized == nil {
				sanitized = map[string]any{}
			}
			// Always preserve target instance-bound credentials & backup configs.
			for _, keepKey := range []string{
				"webdavBackup",
				"r2Backup",
				"twoFactor",
				"github",
			} {
				if currentSettings[keepKey] != nil {
					sanitized[keepKey] = currentSettings[keepKey]
				}
			}
			// Preserve existing integration configs only if absent from the incoming backup.
			for _, intKey := range integrationSecretKeys {
				if sanitized[intKey] == nil && currentSettings[intKey] != nil {
					sanitized[intKey] = currentSettings[intKey]
				}
			}
			if err := s.settings.PutJSONInTx(txCtx, tx, repo.SettingsKeyMain, sanitized); err != nil {
				return err
			}
			for key, val := range map[string]any{
				repo.SettingsKeyClients:     payload.Data.Clients,
				repo.SettingsKeyPublicCores: payload.Data.PublicCores,
				repo.SettingsKeyPublicLinks: payload.Data.PublicLinks,
			} {
				if val != nil {
					if err := s.settings.PutJSONInTx(txCtx, tx, key, val); err != nil {
						return err
					}
				}
			}
		}
		return nil
	})
	if err != nil {
		logging.L(ctx, "backup").ErrorContext(ctx, "backup restore transaction failed", "op", "backup.restore_tx", "err", err.Error())
		return nil, err
	}

	if s.cache != nil {
		_, _ = s.cache.DeleteNodeCaches(ctx, nil)
		_, _ = s.cache.DeleteByPrefix(ctx, repo.CachePrefixSubResp)
		_, _ = s.cache.DeleteByPrefix(ctx, repo.CachePrefixSubFetchGuard)
		_, _ = s.cache.DeleteByPrefix(ctx, repo.CachePrefixShareGrace)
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

	s.mu.RLock()
	hook := s.afterRestore
	s.mu.RUnlock()
	if hook != nil {
		var latestSettings map[string]any
		if s.settings != nil {
			latestSettings, _, _ = s.settings.GetMap(ctx, repo.SettingsKeyMain)
		}
		hook(ctx, latestSettings)
	}

	restoredMap := map[string]any{
		"subscriptions":    len(incomingSubs),
		"profiles":         len(incomingProfs),
		"profileMembers":   len(payload.Data.ProfileMembers),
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

// CreateHotBackupFile performs an online SQLite VACUUM INTO snapshot inside a private 0700 temp directory.
func (s *Service) CreateHotBackupFile(ctx context.Context) (*os.File, func(), error) {
	tmpDir, err := os.MkdirTemp("", "mihub-hotbackup-*")
	if err != nil {
		return nil, func() {}, err
	}
	cleanup := func() {
		_ = os.RemoveAll(tmpDir)
	}
	tmpPath := filepath.Join(tmpDir, "snapshot.db")
	if err := s.db.BackupTo(ctx, tmpPath); err != nil {
		cleanup()
		return nil, func() {}, err
	}
	f, err := os.Open(tmpPath)
	if err != nil {
		cleanup()
		return nil, func() {}, err
	}
	return f, func() {
		_ = f.Close()
		cleanup()
	}, nil
}

// HotBackupGzip performs an online SQLite VACUUM INTO snapshot and streams gzip-compressed bytes into w.
func (s *Service) HotBackupGzip(ctx context.Context, w io.Writer) error {
	f, cleanup, err := s.CreateHotBackupFile(ctx)
	if err != nil {
		return err
	}
	defer cleanup()

	return WriteGzipStream(f, w)
}

// WriteGzipStream compresses src into w using gzip.
func WriteGzipStream(src io.Reader, w io.Writer) error {
	gz := gzip.NewWriter(w)
	if _, err := io.Copy(gz, src); err != nil {
		_ = gz.Close()
		return err
	}
	return gz.Close()
}
