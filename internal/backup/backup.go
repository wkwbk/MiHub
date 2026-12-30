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
	"sync"
	"time"

	"github.com/wkwbk/MiHub/internal/db"
	"github.com/wkwbk/MiHub/internal/events"
	"github.com/wkwbk/MiHub/internal/httpx"
	"github.com/wkwbk/MiHub/internal/logging"
	"github.com/wkwbk/MiHub/internal/netutil"
	"github.com/wkwbk/MiHub/internal/repo"
	"github.com/wkwbk/MiHub/internal/secrets"
)

const (
	CurrentVersion          = 3
	RestoreSnapshotCacheKey = "mihub_restore_snapshot_latest"
	RestoreSnapshotCacheTTL = 24 * time.Hour
)

// Service implements full unfiltered backup export, Bitwarden-style encryption,
// atomic SQLite restore, dry-run diff, WebDAV/R2 sync, and SQLite hot backup.
type Service struct {
	mu             sync.RWMutex
	db             *db.DB
	settings       *repo.SettingsRepo
	cache          *repo.CacheRepo
	data           *repo.DataRepo
	guestbook      *repo.GuestbookRepo
	analytics      *repo.AnalyticsRepo
	publicIcons    *repo.PublicIconRepo
	agent          AgentStateSyncer
	events         *events.Bus
	outboundPolicy netutil.OutboundPolicy
	keyring        *secrets.Keyring
}

// Deps supplies database, repository, agent, and event dependencies to backup.Service.
type Deps struct {
	DB          *db.DB
	Settings    *repo.SettingsRepo
	Cache       *repo.CacheRepo
	Data        *repo.DataRepo
	Guestbook   *repo.GuestbookRepo
	Analytics   *repo.AnalyticsRepo
	PublicIcons *repo.PublicIconRepo
	Agent       AgentStateSyncer
	Events      *events.Bus
}

// NewService constructs a backup service backed by injected repositories.
func NewService(deps Deps) *Service {
	analytics := deps.Analytics
	publicIcons := deps.PublicIcons
	if deps.DB != nil {
		if analytics == nil {
			analytics = repo.NewAnalyticsRepo(deps.DB)
		}
		if publicIcons == nil {
			publicIcons = repo.NewPublicIconRepo(deps.DB)
		}
	}
	return &Service{
		db:          deps.DB,
		settings:    deps.Settings,
		cache:       deps.Cache,
		data:        deps.Data,
		guestbook:   deps.Guestbook,
		analytics:   analytics,
		publicIcons: publicIcons,
		agent:       deps.Agent,
		events:      deps.Events,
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

func (s *Service) getOutboundPolicy() netutil.OutboundPolicy {
	if s == nil {
		return netutil.OutboundPolicy{}
	}
	s.mu.RLock()
	policy := s.outboundPolicy
	s.mu.RUnlock()
	return policy
}

// SetKeyring attaches a field-level encryption keyring for protecting cached pre-restore snapshots.
func (s *Service) SetKeyring(kr *secrets.Keyring) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.keyring = kr
	s.mu.Unlock()
}

func (s *Service) getKeyring() *secrets.Keyring {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	kr := s.keyring
	s.mu.RUnlock()
	return kr
}

// ReadRestoreSnapshot loads and transparently decrypts the latest pre-restore snapshot from cache.
func (s *Service) ReadRestoreSnapshot(ctx context.Context) (*BackupPayload, bool, error) {
	if s == nil || s.cache == nil {
		return nil, false, nil
	}
	entry, found, err := s.cache.GetEntry(ctx, RestoreSnapshotCacheKey)
	if err != nil || !found || entry == nil {
		return nil, found, err
	}
	var env struct {
		Encrypted bool   `json:"encrypted"`
		Payload   string `json:"payload"`
	}
	if uErr := json.Unmarshal([]byte(entry.RawValue), &env); uErr == nil && env.Encrypted && env.Payload != "" {
		kr := s.getKeyring()
		if kr == nil {
			return nil, true, fmt.Errorf("secrets keyring required to decrypt restore snapshot")
		}
		plain, decErr := kr.DecryptString(env.Payload)
		if decErr != nil {
			return nil, true, decErr
		}
		var out BackupPayload
		if pErr := json.Unmarshal([]byte(plain), &out); pErr != nil {
			return nil, true, pErr
		}
		return &out, true, nil
	}
	var out BackupPayload
	if pErr := json.Unmarshal([]byte(entry.RawValue), &out); pErr != nil {
		return nil, true, pErr
	}
	return &out, true, nil
}

func cloneMapJSON(src map[string]any) map[string]any {
	if src == nil {
		return nil
	}
	raw, err := json.Marshal(src)
	if err != nil {
		return nil
	}
	var cloned map[string]any
	if err := json.Unmarshal(raw, &cloned); err != nil || cloned == nil {
		return nil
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

func normalizeExportScope(raw string) string {
	switch strings.TrimSpace(raw) {
	case "dataOnly":
		return "dataOnly"
	case "dataAndSettings":
		return "dataAndSettings"
	default:
		return "full"
	}
}

// Export produces a full unfiltered v3 BackupPayload (zero secret stripping).
func (s *Service) Export(ctx context.Context, opts ExportOptions) (*BackupPayload, error) {
	scope := normalizeExportScope(opts.Scope)
	trigger := opts.Trigger
	if strings.TrimSpace(trigger) == "" {
		trigger = "manual"
	}

	if s.data != nil {
		_ = s.data.FlushTelemetry(ctx)
	}
	subs, err := s.data.ListResources(ctx)
	if err != nil {
		return nil, err
	}
	profiles, err := s.data.ListProfiles(ctx)
	if err != nil {
		return nil, err
	}
	userSubscriptions, err := s.data.ListAllUserSubscriptions(ctx, time.Now().UnixMilli())
	if err != nil {
		return nil, err
	}
	userSubIPs, err := s.data.ListAllUserSubIPs(ctx)
	if err != nil {
		return nil, err
	}
	userShortLinks, err := s.data.ListAllUserShortLinks(ctx)
	if err != nil {
		return nil, err
	}
	memberTrafficHistory, err := s.data.ListAllMemberTrafficHistory(ctx)
	if err != nil {
		return nil, err
	}
	var ruleTemplates []map[string]any
	if found, _ := s.settings.GetJSON(ctx, repo.SettingsKeyRuleTemplates, &ruleTemplates); !found || ruleTemplates == nil {
		ruleTemplates = []map[string]any{}
	}

	includeAgent := true
	if opts.IncludeAgentState != nil {
		includeAgent = *opts.IncludeAgentState
	}

	dataBlock := BackupDataBlock{
		Subscriptions:        stripEntityVersions(subs),
		Profiles:             stripEntityVersions(profiles),
		UserSubscriptions:    userSubscriptions,
		UserSubIPs:           userSubIPs,
		UserShortLinks:       userShortLinks,
		MemberTrafficHistory: memberTrafficHistory,
		RuleTemplates:        ruleTemplates,
		Settings:             nil,
	}

	if scope != "dataOnly" {
		settingsMain, mainFound, _ := s.settings.GetMap(ctx, repo.SettingsKeyMain)
		if mainFound {
			dataBlock.Settings = cloneMapJSON(settingsMain)
		}
		var authMap map[string]any
		if ok, _ := s.settings.GetJSON(ctx, repo.SettingsKeyAuth, &authMap); ok && authMap != nil {
			dataBlock.AuthSettings = authMap
		}
		var tlsMap map[string]any
		if ok, _ := s.settings.GetJSON(ctx, repo.SettingsKeyPanelTLS, &tlsMap); ok && tlsMap != nil {
			dataBlock.PanelTLSSettings = tlsMap
		}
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
		if s.publicIcons != nil {
			if icons, iconErr := s.publicIcons.ListAll(ctx); iconErr == nil && len(icons) > 0 {
				dataBlock.PublicIcons = icons
			}
		}
		if allRaw, listErr := s.settings.ListAllRaw(ctx); listErr == nil && len(allRaw) > 0 {
			extra := make(map[string]json.RawMessage)
			for k, v := range allRaw {
				switch k {
				case repo.SettingsKeyMain, repo.SettingsKeyAuth, repo.SettingsKeyPanelTLS,
					repo.SettingsKeyRuleTemplates, repo.SettingsKeyClients,
					repo.SettingsKeyPublicCores, repo.SettingsKeyPublicLinks:
					continue
				default:
					extra[k] = v
				}
			}
			if len(extra) > 0 {
				dataBlock.ExtraSettings = extra
			}
		}
	}

	if s.guestbook != nil {
		if gb, err := s.guestbook.List(ctx); err == nil && gb != nil {
			dataBlock.Guestbook = gb
		}
	}

	if opts.IncludeAccessLogs && s.analytics != nil {
		if events, err := s.analytics.ListAll(ctx); err == nil && events != nil {
			dataBlock.AnalyticsEvents = events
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

// NormalizePayload validates and normalizes a v3 mihub-backup payload.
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

	verNum, hasVer := repo.ToInt64(m["version"])
	if !hasVer {
		return nil, fmt.Errorf("无效的备份文件格式")
	}
	if verNum != CurrentVersion {
		return nil, fmt.Errorf("不支持的备份版本: %d", verNum)
	}

	encoded, err := json.Marshal(m)
	if err != nil {
		return nil, fmt.Errorf("无效的备份文件格式")
	}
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
	parsed.Scope = normalizeExportScope(parsed.Scope)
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

// Restore decrypts (if encrypted), validates the v3 backup payload,
// and atomically restores a full MiHub backup (or returns dry-run diff preview without writing).
func (s *Service) Restore(ctx context.Context, raw any, opts RestoreOptions) (map[string]any, error) {
	plainRaw := raw
	if IsEncryptedEnvelope(raw) {
		decrypted, err := DecryptEnvelope(raw, opts.Password)
		if err != nil {
			return nil, err
		}
		plainRaw = decrypted
	}

	payload, err := NormalizePayload(plainRaw)
	if err != nil {
		return nil, err
	}
	scope := payload.Scope
	if opts.Scope == "dataOnly" || opts.Scope == "dataAndSettings" || opts.Scope == "full" {
		scope = opts.Scope
	}
	scope = normalizeExportScope(scope)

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

	willRestoreSettings := scope != "dataOnly" && (payload.Data.Settings != nil || payload.Data.AuthSettings != nil || payload.Data.PanelTLSSettings != nil || len(payload.Data.ExtraSettings) > 0)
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
				"subscriptions":     len(payload.Data.Subscriptions),
				"profiles":          len(payload.Data.Profiles),
				"userSubscriptions": len(payload.Data.UserSubscriptions),
				"ruleTemplates":     len(payload.Data.RuleTemplates),
				"settings":          willRestoreSettings,
				"agentMasterState":  willRestoreAgent,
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

	// Pre-restore snapshot unless disabled (24h bounded TTL, encrypted at rest when keyring is attached)
	if opts.CreateSnapshot == nil || *opts.CreateSnapshot {
		snapScope := "dataOnly"
		if scope != "dataOnly" {
			snapScope = scope
		}
		if snap, snapErr := s.Export(ctx, ExportOptions{Scope: snapScope, Trigger: "pre-restore"}); snapErr == nil && s.cache != nil {
			expAtMs := time.Now().Add(RestoreSnapshotCacheTTL).UnixMilli()
			var cachePayload any = snap
			if kr := s.getKeyring(); kr != nil {
				if rawSnap, mErr := json.Marshal(snap); mErr == nil {
					if encSnap, encErr := kr.EncryptString(string(rawSnap)); encErr == nil {
						cachePayload = map[string]any{
							"encrypted": true,
							"payload":   encSnap,
						}
					}
				}
			}
			_ = s.cache.PutJSON(ctx, RestoreSnapshotCacheKey, cachePayload, &expAtMs)
		}
	}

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

	rawIncomingProfs := make([]map[string]any, 0, len(payload.Data.Profiles))
	incomingProfs := make([]map[string]any, 0, len(payload.Data.Profiles))
	incomingProfIDs := make(map[string]struct{}, len(payload.Data.Profiles))
	deprecatedProfileOutletKeys := []string{
		"linkId", "shortLink", "isPublic", "expiresAt", "downloadCount",
		"notifyOnAccess", "fetchMinInterval", "fetchLimitMode",
		"portalMode", "portalRedirectUrl", "portalNotice",
	}
	for _, p := range payload.Data.Profiles {
		cp := stripOneVersion(p)
		id, _ := cp["id"].(string)
		if strings.TrimSpace(id) == "" {
			continue
		}
		rawIncomingProfs = append(rawIncomingProfs, cloneMapJSON(cp))
		for _, k := range deprecatedProfileOutletKeys {
			delete(cp, k)
		}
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
		// 1. Delete removed subs/nodes & upsert incoming
		if err := s.data.DeleteResourcesByIDsInTx(txCtx, tx, deleteSubIDs, false); err != nil {
			return err
		}
		if err := s.data.PutManyResourcesInTx(txCtx, tx, incomingSubs); err != nil {
			return err
		}
		// 2. Delete removed profiles & upsert incoming profiles
		if err := s.data.DeleteProfilesByIDsInTx(txCtx, tx, deleteProfs); err != nil {
			return err
		}
		if err := s.data.PutManyProfilesInTx(txCtx, tx, incomingProfs); err != nil {
			return err
		}
		// 3. Member traffic history
		if payload.Data.MemberTrafficHistory != nil {
			if err := s.data.ReplaceAllMemberTrafficHistoryInTx(txCtx, tx, payload.Data.MemberTrafficHistory); err != nil {
				return err
			}
		}
		// 7. Overwrite rule_templates
		if err := s.settings.PutJSONInTx(txCtx, tx, repo.SettingsKeyRuleTemplates, payload.Data.RuleTemplates); err != nil {
			return err
		}
		// 8. Optional guestbook
		if payload.Data.Guestbook != nil && s.guestbook != nil {
			if err := s.guestbook.ReplaceAllInTx(txCtx, tx, payload.Data.Guestbook); err != nil {
				return err
			}
		}
		// 9. Optional analytics_events (legacy payload.Data.AccessLogs is silently ignored)
		if payload.Data.AnalyticsEvents != nil && s.analytics != nil {
			if err := s.analytics.ReplaceAllInTx(txCtx, tx, payload.Data.AnalyticsEvents); err != nil {
				return err
			}
		}
		// 10. Full unfiltered settings restoration (preserving auth/panel_tls only if absent from legacy/partial backups)
		if willRestoreSettings {
			if payload.Data.Settings != nil {
				restoredMain := cloneMapJSON(payload.Data.Settings)
				if restoredMain == nil {
					restoredMain = map[string]any{}
				}
				delete(restoredMain, "myToken")
				delete(restoredMain, "tokenAutoRotate")
				if err := s.settings.PutJSONInTx(txCtx, tx, repo.SettingsKeyMain, restoredMain); err != nil {
					return err
				}
			}
			if payload.Data.AuthSettings != nil {
				if err := s.settings.PutJSONInTx(txCtx, tx, repo.SettingsKeyAuth, payload.Data.AuthSettings); err != nil {
					return err
				}
			}
			if payload.Data.PanelTLSSettings != nil {
				if err := s.settings.PutJSONInTx(txCtx, tx, repo.SettingsKeyPanelTLS, payload.Data.PanelTLSSettings); err != nil {
					return err
				}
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
			for k, rawVal := range payload.Data.ExtraSettings {
				if k == "" || len(rawVal) == 0 || !json.Valid(rawVal) {
					continue
				}
				if execErr := s.settings.PutRawJSONInTx(txCtx, tx, k, rawVal); execErr != nil {
					return execErr
				}
			}
			if payload.Data.PublicIcons != nil && s.publicIcons != nil {
				if err := s.publicIcons.ReplaceAllInTx(txCtx, tx, payload.Data.PublicIcons); err != nil {
					return err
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
		_, _ = s.cache.DeleteByPrefix(ctx, repo.CachePrefixPublicPreview)
		s.cache.RuntimeClear()
	}
	if s.data != nil {
		s.data.ClearPendingTelemetry()
		s.data.InvalidateCatalog()
	}
	if s.settings != nil {
		s.settings.InvalidateSnapshot()
	}

	hasNewOutletData := len(payload.Data.UserSubscriptions) > 0 ||
		len(payload.Data.UserSubIPs) > 0 || len(payload.Data.UserShortLinks) > 0

	var legacyUpgrade legacyUpgradeResult
	if !hasNewOutletData {
		legacyUpgrade = translateLegacyBackupUpgrade(payload.Data, rawIncomingProfs, incomingProfIDs)
	}

	agentRestored := false
	agentWarning := ""
	if willRestoreAgent && s.agent != nil {
		snapToImport := payload.Data.AgentMasterState
		if len(legacyUpgrade.SynthesizedUsers) > 0 {
			snapToImport = mergeUsersIntoAgentSnapshot(snapToImport, legacyUpgrade.SynthesizedUsers)
		}
		if _, err := s.agent.ImportStateSnapshot(snapToImport); err != nil {
			agentWarning = err.Error()
		} else {
			agentRestored = true
		}
	} else if !willRestoreAgent && s.agent != nil && len(legacyUpgrade.SynthesizedUsers) > 0 {
		if curSnap, expErr := s.agent.ExportStateSnapshot(); expErr == nil && curSnap != nil {
			merged := mergeUsersIntoAgentSnapshot(curSnap, legacyUpgrade.SynthesizedUsers)
			_, _ = s.agent.ImportStateSnapshot(merged)
		}
	}

	// Restore user-FK-bound tables AFTER AgentMasterState so agent_users rows exist for FK validation
	// and cannot be cascade-deleted by agent state import.
	restoredUserSubsCount := 0
	if err := s.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		if s.agent == nil && len(legacyUpgrade.SynthesizedUsers) > 0 {
			for _, uMap := range legacyUpgrade.SynthesizedUsers {
				if insErr := insertSynthesizedAgentUserInTx(txCtx, tx, uMap); insErr != nil {
					return insErr
				}
			}
		}

		validUserIDs := make(map[string]struct{})
		uRows, uErr := tx.QueryContext(txCtx, `SELECT id FROM agent_users`)
		if uErr != nil {
			return uErr
		}
		for uRows.Next() {
			var uid string
			if sErr := uRows.Scan(&uid); sErr == nil && strings.TrimSpace(uid) != "" {
				validUserIDs[uid] = struct{}{}
			}
		}
		if rErr := uRows.Err(); rErr != nil {
			uRows.Close()
			return rErr
		}
		uRows.Close()

		if hasNewOutletData {
			validSubs := make([]repo.UserSubscription, 0, len(payload.Data.UserSubscriptions))
			for _, sub := range payload.Data.UserSubscriptions {
				uid := strings.TrimSpace(sub.UserID)
				if _, ok := validUserIDs[uid]; ok && strings.TrimSpace(sub.Token) != "" {
					sub.PlanID = strings.TrimSpace(sub.PlanID)
					if sub.PlanID != "" {
						if _, okP := incomingProfIDs[sub.PlanID]; !okP {
							sub.PlanID = ""
						}
					}
					validSubs = append(validSubs, sub)
				}
			}
			if err := s.data.ReplaceAllUserSubscriptionsInTx(txCtx, tx, validSubs); err != nil {
				return err
			}
			restoredUserSubsCount = len(validSubs)

			validIPs := make([]repo.UserSubIPRecord, 0, len(payload.Data.UserSubIPs))
			for _, ipRec := range payload.Data.UserSubIPs {
				if _, ok := validUserIDs[strings.TrimSpace(ipRec.UserID)]; ok {
					validIPs = append(validIPs, ipRec)
				}
			}
			if err := s.data.ReplaceAllUserSubIPsInTx(txCtx, tx, validIPs); err != nil {
				return err
			}

			validLinks := make([]repo.UserShortLinkRecord, 0, len(payload.Data.UserShortLinks))
			for _, ln := range payload.Data.UserShortLinks {
				if _, ok := validUserIDs[strings.TrimSpace(ln.UserID)]; ok && strings.TrimSpace(ln.Slug) != "" {
					validLinks = append(validLinks, ln)
				}
			}
			if err := s.data.ReplaceAllUserShortLinksInTx(txCtx, tx, validLinks); err != nil {
				return err
			}
			return nil
		}

		if len(legacyUpgrade.Subs) > 0 ||
			len(legacyUpgrade.SubIPs) > 0 || len(legacyUpgrade.ShortLinks) > 0 {
			validSubs := make([]repo.UserSubscription, 0, len(legacyUpgrade.Subs))
			for _, sub := range legacyUpgrade.Subs {
				if _, ok := validUserIDs[sub.UserID]; ok && strings.TrimSpace(sub.Token) != "" {
					sub.PlanID = strings.TrimSpace(sub.PlanID)
					if sub.PlanID != "" {
						if _, okP := incomingProfIDs[sub.PlanID]; !okP {
							sub.PlanID = ""
						}
					}
					validSubs = append(validSubs, sub)
				}
			}
			if err := s.data.ReplaceAllUserSubscriptionsInTx(txCtx, tx, validSubs); err != nil {
				return err
			}
			restoredUserSubsCount = len(validSubs)

			validIPs := make([]repo.UserSubIPRecord, 0, len(legacyUpgrade.SubIPs))
			for _, ipRec := range legacyUpgrade.SubIPs {
				if _, ok := validUserIDs[ipRec.UserID]; ok {
					validIPs = append(validIPs, ipRec)
				}
			}
			if err := s.data.ReplaceAllUserSubIPsInTx(txCtx, tx, validIPs); err != nil {
				return err
			}

			validLinks := make([]repo.UserShortLinkRecord, 0, len(legacyUpgrade.ShortLinks))
			for _, ln := range legacyUpgrade.ShortLinks {
				if _, ok := validUserIDs[ln.UserID]; ok && strings.TrimSpace(ln.Slug) != "" {
					validLinks = append(validLinks, ln)
				}
			}
			if err := s.data.ReplaceAllUserShortLinksInTx(txCtx, tx, validLinks); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		logging.L(ctx, "backup").ErrorContext(ctx, "backup user outlet restore failed", "op", "backup.restore_users_tx", "err", err.Error())
		return nil, err
	}

	if s.events != nil {
		var latestSettings map[string]any
		if s.settings != nil {
			latestSettings, _, _ = s.settings.GetMap(ctx, repo.SettingsKeyMain)
		}
		s.events.Publish(ctx, events.TopicBackupRestored, events.BackupRestoredEvent{
			SettingsMain: latestSettings,
		})
	}

	restoredMap := map[string]any{
		"subscriptions":     len(incomingSubs),
		"profiles":          len(incomingProfs),
		"userSubscriptions": restoredUserSubsCount,
		"ruleTemplates":     len(payload.Data.RuleTemplates),
		"settings":          willRestoreSettings,
		"agentMasterState":  agentRestored,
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

type legacyUpgradeResult struct {
	SynthesizedUsers []map[string]any
	Subs             []repo.UserSubscription
	SubIPs           []repo.UserSubIPRecord
	ShortLinks       []repo.UserShortLinkRecord
}

func generateBackupUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func generateBackupSecret() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func mergeUsersIntoAgentSnapshot(snapshot map[string]any, extraUsers []map[string]any) map[string]any {
	cloned := cloneMapJSON(snapshot)
	if cloned == nil {
		cloned = map[string]any{}
	}
	stateMap, _ := cloned["state"].(map[string]any)
	if stateMap == nil {
		stateMap = map[string]any{}
	} else {
		stateMap = cloneMapJSON(stateMap)
	}
	usersMap, _ := stateMap["users"].(map[string]any)
	if usersMap == nil {
		usersMap = map[string]any{}
	} else {
		usersMap = cloneMapJSON(usersMap)
	}
	for _, u := range extraUsers {
		id, _ := u["id"].(string)
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, exists := usersMap[id]; !exists {
			usersMap[id] = cloneMapJSON(u)
		}
	}
	stateMap["users"] = usersMap
	cloned["state"] = stateMap
	return cloned
}

func insertSynthesizedAgentUserInTx(txCtx context.Context, tx *sql.Tx, u map[string]any) error {
	id, _ := u["id"].(string)
	kind, _ := u["kind"].(string)
	email, _ := u["email"].(string)
	enabled := 1
	if b, ok := u["enable"].(bool); ok && !b {
		enabled = 0
	}
	exp, _ := repo.ToInt64(u["expiryTime"])
	rawJSON, err := json.Marshal(u)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(
		txCtx,
		`INSERT OR IGNORE INTO agent_users (id, kind, enabled, email, expiry_time, total_bytes, up, down, data, updated_at)
		 VALUES (?, ?, ?, ?, ?, 0, 0, 0, ?, CURRENT_TIMESTAMP)`,
		id, kind, enabled, email, exp, string(rawJSON),
	)
	return err
}

func applyLegacyProfileOutletToUserSub(sub *repo.UserSubscription, prof map[string]any) {
	if sub == nil || prof == nil {
		return
	}
	if b, ok := prof["notifyOnAccess"].(bool); ok && !b {
		sub.NotifyOnAccess = false
	}
	if sub.FetchMinInterval == nil && prof["fetchMinInterval"] != nil && strings.TrimSpace(fmt.Sprint(prof["fetchMinInterval"])) != "" {
		if n, ok := repo.ToInt64(prof["fetchMinInterval"]); ok && n >= 0 {
			v := n
			sub.FetchMinInterval = &v
		}
	}
	if sub.FetchLimitMode == "" {
		if fm, _ := prof["fetchLimitMode"].(string); strings.TrimSpace(fm) != "" {
			sub.FetchLimitMode = strings.ToLower(strings.TrimSpace(fm))
		}
	}
	if sub.PortalMode == "" || sub.PortalMode == "inherit" {
		if pm, _ := prof["portalMode"].(string); strings.TrimSpace(pm) != "" && strings.ToLower(strings.TrimSpace(pm)) != "inherit" {
			sub.PortalMode = strings.ToLower(strings.TrimSpace(pm))
		}
	}
	if sub.PortalRedirectURL == "" {
		if pru, _ := prof["portalRedirectUrl"].(string); strings.TrimSpace(pru) != "" {
			sub.PortalRedirectURL = strings.TrimSpace(pru)
		}
	}
	if sub.PortalNotice == "" {
		if pn, _ := prof["portalNotice"].(string); strings.TrimSpace(pn) != "" {
			sub.PortalNotice = strings.TrimSpace(pn)
		}
	}
}

// translateLegacyBackupUpgrade translates legacy v3 backup collections (profileMembers,
// profileShares, isPublic profiles, profileShareIps, profileShortLinks) directly into
// clean single-outlet entities without generating any runtime compatibility aliases.
func translateLegacyBackupUpgrade(
	data BackupDataBlock,
	rawProfiles []map[string]any,
	validPlanIDs map[string]struct{},
) legacyUpgradeResult {
	var out legacyUpgradeResult
	nowMs := time.Now().UnixMilli()
	nowISO := time.Now().UTC().Format(time.RFC3339)

	strVal := func(m map[string]any, key string) string {
		if m == nil {
			return ""
		}
		s, _ := m[key].(string)
		return strings.TrimSpace(s)
	}
	boolVal := func(m map[string]any, key string, def bool) bool {
		if m == nil || m[key] == nil {
			return def
		}
		b, ok := m[key].(bool)
		if !ok {
			return def
		}
		return b
	}
	int64Val := func(m map[string]any, key string) int64 {
		if m == nil {
			return 0
		}
		n, _ := repo.ToInt64(m[key])
		return n
	}

	rawProfByID := make(map[string]map[string]any, len(rawProfiles))
	for _, p := range rawProfiles {
		if pid := strVal(p, "id"); pid != "" {
			rawProfByID[pid] = p
		}
	}

	snapshotUsers := make(map[string]struct{})
	if st, _ := data.AgentMasterState["state"].(map[string]any); st != nil {
		if uMap, _ := st["users"].(map[string]any); uMap != nil {
			for uid := range uMap {
				if trimmed := strings.TrimSpace(uid); trimmed != "" {
					snapshotUsers[trimmed] = struct{}{}
				}
			}
		}
	}

	// 1. Standard user first-plan binding from profileMembers (1:N outlet)
	primaryShareByUser := make(map[string]string)
	firstPlanByUser := make(map[string]string)
	for _, pm := range data.ProfileMembers {
		uid := strVal(pm, "memberId")
		pid := strVal(pm, "profileId")
		if uid == "" {
			continue
		}
		if _, ok := validPlanIDs[pid]; !ok {
			continue
		}
		if ps := strVal(pm, "primaryShareId"); ps != "" && primaryShareByUser[uid] == "" {
			primaryShareByUser[uid] = ps
		}
		if firstPlanByUser[uid] == "" {
			firstPlanByUser[uid] = pid
		}
	}

	claimedTokens := make(map[string]struct{})
	claimUniqueToken := func(preferred string) string {
		cand := strings.TrimSpace(preferred)
		if cand != "" {
			if _, dup := claimedTokens[strings.ToLower(cand)]; !dup {
				claimedTokens[strings.ToLower(cand)] = struct{}{}
				return cand
			}
		}
		for {
			gen := repo.GenerateUserSubToken()
			if _, dup := claimedTokens[strings.ToLower(gen)]; !dup {
				claimedTokens[strings.ToLower(gen)] = struct{}{}
				return gen
			}
		}
	}

	// 2. Standard member shares -> user_subscriptions (primary share per user; no legacy aliases)
	memberSubByUser := make(map[string]repo.UserSubscription)
	selectedShareIDByUser := make(map[string]string)
	shareIPTargets := make(map[string]string) // legacy shareId -> target userId
	tempUserIDs := make(map[string]struct{})

	for _, sh := range data.ProfileShares {
		kind := strVal(sh, "shareKind")
		tok := strVal(sh, "token")
		if tok == "" {
			continue
		}
		sid := strVal(sh, "id")
		pid := strVal(sh, "profileId")
		var allowed []string
		if rawAC, ok := sh["allowedClients"].([]any); ok {
			for _, item := range rawAC {
				if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
					allowed = append(allowed, strings.TrimSpace(s))
				}
			}
		}
		var expPtr *int64
		if exp := int64Val(sh, "expiresAt"); exp > 0 {
			expPtr = &exp
		}

		if kind == "member" {
			uid := strVal(sh, "memberId")
			if uid == "" {
				continue
			}
			if len(snapshotUsers) > 0 {
				if _, exists := snapshotUsers[uid]; !exists {
					continue
				}
			}
			_, hasPrimary := memberSubByUser[uid]
			isPreferred := primaryShareByUser[uid] != "" && primaryShareByUser[uid] == sid
			if !hasPrimary || isPreferred {
				boundPlanID := ""
				if _, ok := validPlanIDs[pid]; ok {
					boundPlanID = pid
				} else if fp := firstPlanByUser[uid]; fp != "" {
					boundPlanID = fp
				}
				sub := repo.UserSubscription{
					UserID:            uid,
					PlanID:            boundPlanID,
					Token:             tok,
					DisplayName:       strVal(sh, "displayName"),
					BurnAfterRead:     boolVal(sh, "burnAfterRead", false),
					MaxUses:           int64Val(sh, "maxUses"),
					UsedCount:         int64Val(sh, "usedCount"),
					GraceSeconds:      int64Val(sh, "graceSeconds"),
					ExpireMode:        strVal(sh, "expireMode"),
					ExpireDurationSec: int64Val(sh, "expireDurationSec"),
					ExpiresAt:         expPtr,
					Passcode:          strVal(sh, "passcode"),
					LockedTarget:      strVal(sh, "lockedTarget"),
					HideTrafficInfo:   boolVal(sh, "hideTrafficInfo", false),
					ClientPolicy:      strVal(sh, "clientPolicy"),
					AllowedClients:    allowed,
					MaxUniqueIPs:      int64Val(sh, "maxUniqueIps"),
					IPWindowHours:     int64Val(sh, "ipWindowHours"),
					FailAction:        strVal(sh, "failAction"),
					NotifyOnAccess:    true,
					PortalMode:        "inherit",
					CreatedAt:         nowMs,
					UpdatedAt:         nowMs,
				}
				if p := rawProfByID[pid]; p != nil {
					applyLegacyProfileOutletToUserSub(&sub, p)
				} else if fp := firstPlanByUser[uid]; fp != "" {
					applyLegacyProfileOutletToUserSub(&sub, rawProfByID[fp])
				}
				memberSubByUser[uid] = sub
				if sid != "" {
					selectedShareIDByUser[uid] = sid
				}
			}
			continue
		}

		// 3. Temporary shares -> synthesize kind="temporary" user + user_subscription + user_plans
		if kind == "temporary" {
			if _, ok := validPlanIDs[pid]; !ok {
				continue
			}
			if sid == "" {
				sid = generateBackupSecret()[:8]
			}
			tmpUID := "tmp-" + sid
			if _, dup := tempUserIDs[tmpUID]; dup {
				continue
			}
			tempUserIDs[tmpUID] = struct{}{}
			remark := strVal(sh, "remark")
			email := remark
			if email == "" {
				email = "tmp-" + tok
			}
			en := boolVal(sh, "enabled", true)
			var expVal int64
			if expPtr != nil {
				expVal = *expPtr
			}
			out.SynthesizedUsers = append(out.SynthesizedUsers, map[string]any{
				"id":           tmpUID,
				"telemetryKey": tmpUID,
				"kind":         "temporary",
				"email":        email,
				"note":         remark,
				"uuid":         generateBackupUUID(),
				"password":     generateBackupSecret(),
				"enable":       en,
				"expiryTime":   expVal,
				"totalGB":      int64(0),
				"up":           int64(0),
				"down":         int64(0),
				"createdAt":    nowISO,
			})
			assignedTok := claimUniqueToken(tok)
			sub := repo.UserSubscription{
				UserID:            tmpUID,
				PlanID:            pid,
				Token:             assignedTok,
				DisplayName:       strVal(sh, "displayName"),
				BurnAfterRead:     boolVal(sh, "burnAfterRead", false),
				MaxUses:           int64Val(sh, "maxUses"),
				UsedCount:         int64Val(sh, "usedCount"),
				GraceSeconds:      int64Val(sh, "graceSeconds"),
				ExpireMode:        strVal(sh, "expireMode"),
				ExpireDurationSec: int64Val(sh, "expireDurationSec"),
				ExpiresAt:         expPtr,
				Passcode:          strVal(sh, "passcode"),
				LockedTarget:      strVal(sh, "lockedTarget"),
				HideTrafficInfo:   boolVal(sh, "hideTrafficInfo", false),
				ClientPolicy:      strVal(sh, "clientPolicy"),
				AllowedClients:    allowed,
				MaxUniqueIPs:      int64Val(sh, "maxUniqueIps"),
				IPWindowHours:     int64Val(sh, "ipWindowHours"),
				FailAction:        strVal(sh, "failAction"),
				NotifyOnAccess:    true,
				PortalMode:        "inherit",
				CreatedAt:         nowMs,
				UpdatedAt:         nowMs,
			}
			if sub.FailAction == "" {
				sub.FailAction = "disguise"
			}
			applyLegacyProfileOutletToUserSub(&sub, rawProfByID[pid])
			out.Subs = append(out.Subs, sub)
			shareIPTargets[sid] = tmpUID
		}
	}

	// Ensure every standard member who had a plan binding also gets a UserSubscription even if they lacked a share.
	for uid, fp := range firstPlanByUser {
		if len(snapshotUsers) > 0 {
			if _, exists := snapshotUsers[uid]; !exists {
				continue
			}
		}
		if _, hasSub := memberSubByUser[uid]; !hasSub {
			sub := repo.UserSubscription{
				UserID:         uid,
				PlanID:         fp,
				Token:          claimUniqueToken(""),
				GraceSeconds:   60,
				ExpireMode:     "never",
				ClientPolicy:   "inherit",
				IPWindowHours:  24,
				FailAction:     "notice_node",
				NotifyOnAccess: true,
				PortalMode:     "inherit",
				CreatedAt:      nowMs,
				UpdatedAt:      nowMs,
			}
			applyLegacyProfileOutletToUserSub(&sub, rawProfByID[fp])
			memberSubByUser[uid] = sub
		}
	}

	for uid, sid := range selectedShareIDByUser {
		shareIPTargets[sid] = uid
	}
	for _, sub := range memberSubByUser {
		sub.Token = claimUniqueToken(sub.Token)
		out.Subs = append(out.Subs, sub)
	}

	// Migrate tracked IPs for selected member shares and temporary shares.
	for _, ipMap := range data.ProfileShareIPs {
		sid := strVal(ipMap, "shareId")
		ipKey := strVal(ipMap, "ipKey")
		if sid == "" || ipKey == "" {
			continue
		}
		targetUID := shareIPTargets[sid]
		if targetUID == "" {
			continue
		}
		out.SubIPs = append(out.SubIPs, repo.UserSubIPRecord{
			UserID:      targetUID,
			IPKey:       ipKey,
			FirstSeenAt: int64Val(ipMap, "firstSeenAt"),
			LastSeenAt:  int64Val(ipMap, "lastSeenAt"),
			HitCount:    max(int64(1), int64Val(ipMap, "hitCount")),
		})
	}

	// 4. Legacy isPublic profiles -> synthesize kind="public" user + user_subscription + user_short_links
	publicUserByProfile := make(map[string]string)
	for _, p := range rawProfiles {
		if !boolVal(p, "isPublic", false) {
			continue
		}
		pid := strVal(p, "id")
		if pid == "" {
			continue
		}
		pubUID := "pub-" + pid
		name := strVal(p, "name")
		if name == "" {
			name = pid
		}
		desc := strVal(p, "description")
		en := boolVal(p, "enabled", true)
		tags := repo.NormalizeTagArray(p["tags"])

		out.SynthesizedUsers = append(out.SynthesizedUsers, map[string]any{
			"id":           pubUID,
			"telemetryKey": pubUID,
			"kind":         "public",
			"email":        name,
			"note":         desc,
			"enable":       en,
			"expiryTime":   int64(0),
			"totalGB":      int64(0),
			"up":           int64(0),
			"down":         int64(0),
			"createdAt":    nowISO,
		})
		preferredTok := strVal(p, "linkId")
		if preferredTok == "" {
			preferredTok = pid
		}
		sub := repo.UserSubscription{
			UserID:          pubUID,
			PlanID:          pid,
			Token:           claimUniqueToken(preferredTok),
			DisplayName:     name,
			Description:     desc,
			Tags:            tags,
			GraceSeconds:    60,
			ExpireMode:      "never",
			HideTrafficInfo: true,
			ClientPolicy:    "inherit",
			IPWindowHours:   24,
			FailAction:      "disguise",
			ShortLink:       strVal(p, "shortLink"),
			NotifyOnAccess:  true,
			PortalMode:      "inherit",
			CreatedAt:       nowMs,
			UpdatedAt:       nowMs,
		}
		applyLegacyProfileOutletToUserSub(&sub, p)
		out.Subs = append(out.Subs, sub)
		publicUserByProfile[pid] = pubUID
	}

	for _, psl := range data.ProfileShortLinks {
		pid := strVal(psl, "profileId")
		slug := strVal(psl, "slug")
		targetUID := publicUserByProfile[pid]
		if targetUID == "" || slug == "" {
			continue
		}
		out.ShortLinks = append(out.ShortLinks, repo.UserShortLinkRecord{
			UserID:    targetUID,
			Slug:      slug,
			ShortURL:  strVal(psl, "shortUrl"),
			TargetURL: strVal(psl, "targetUrl"),
			APIURL:    strVal(psl, "apiUrl"),
		})
	}

	return out
}
