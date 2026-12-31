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
					repo.SettingsKeyBackupStatus, repo.SettingsKeyRuleTemplates,
					repo.SettingsKeyClients, repo.SettingsKeyPublicCores, repo.SettingsKeyPublicLinks:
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

	existingSubs, err := s.data.ListSubscriptions(ctx)
	if err != nil {
		return nil, err
	}
	existingNodes, err := s.data.ListManualNodes(ctx)
	if err != nil {
		return nil, err
	}
	existingResources := make([]map[string]any, 0, len(existingSubs)+len(existingNodes))
	existingResources = append(existingResources, existingSubs...)
	existingResources = append(existingResources, existingNodes...)

	existingProfs, err := s.data.ListProfiles(ctx)
	if err != nil {
		return nil, err
	}
	var existingTemplates []map[string]any
	_, _ = s.settings.GetJSON(ctx, repo.SettingsKeyRuleTemplates, &existingTemplates)

	willRestoreSettings := scope != "dataOnly" && (payload.Data.Settings != nil || payload.Data.AuthSettings != nil || payload.Data.PanelTLSSettings != nil || len(payload.Data.ExtraSettings) > 0)
	willRestoreAgent := (opts.RestoreAgentState == nil || *opts.RestoreAgentState) && len(payload.Data.AgentMasterState) > 0

	if opts.DryRun {
		subDiff := computeCollectionDiff(existingResources, payload.Data.Subscriptions, true)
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
	incomingNodes := make([]map[string]any, 0, len(payload.Data.Subscriptions))
	incomingNodeIDs := make(map[string]struct{}, len(payload.Data.Subscriptions))
	for _, it := range payload.Data.Subscriptions {
		cp := stripOneVersion(it)
		id, _ := cp["id"].(string)
		if strings.TrimSpace(id) == "" {
			continue
		}
		if repo.IsManualNodeRecord(cp) {
			incomingNodeIDs[id] = struct{}{}
			incomingNodes = append(incomingNodes, cp)
		} else {
			incomingSubIDs[id] = struct{}{}
			incomingSubs = append(incomingSubs, cp)
		}
	}
	var deleteSubIDs []string
	for _, ex := range existingSubs {
		if id, _ := ex["id"].(string); id != "" {
			if _, keep := incomingSubIDs[id]; !keep {
				deleteSubIDs = append(deleteSubIDs, id)
			}
		}
	}
	var deleteNodeIDs []string
	for _, ex := range existingNodes {
		if id, _ := ex["id"].(string); id != "" {
			if _, keep := incomingNodeIDs[id]; !keep {
				deleteNodeIDs = append(deleteNodeIDs, id)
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

	restoredUserSubsCount := 0
	restoreCoreAndOutletsInTx := func(txCtx context.Context, tx *sql.Tx) error {
		// 1. Delete removed subscriptions/nodes & upsert incoming rows explicitly per table.
		if err := s.data.DeleteSubscriptionsByIDsInTx(txCtx, tx, deleteSubIDs, false); err != nil {
			return err
		}
		if err := s.data.PutManySubscriptionsInTx(txCtx, tx, incomingSubs); err != nil {
			return err
		}
		if err := s.data.DeleteManualNodesByIDsInTx(txCtx, tx, deleteNodeIDs); err != nil {
			return err
		}
		if err := s.data.PutManyManualNodesInTx(txCtx, tx, incomingNodes); err != nil {
			return err
		}

		// 2. Delete removed profiles & upsert incoming profiles.
		if err := s.data.DeleteProfilesByIDsInTx(txCtx, tx, deleteProfs); err != nil {
			return err
		}
		if err := s.data.PutManyProfilesInTx(txCtx, tx, incomingProfs); err != nil {
			return err
		}

		// 3. Restore user-FK-bound outlet tables against committed/in-tx agent_users.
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

		// 4. Member traffic history.
		if payload.Data.MemberTrafficHistory != nil {
			if err := s.data.ReplaceAllMemberTrafficHistoryInTx(txCtx, tx, payload.Data.MemberTrafficHistory); err != nil {
				return err
			}
		}

		// 5. Overwrite rule_templates.
		if err := s.settings.PutJSONInTx(txCtx, tx, repo.SettingsKeyRuleTemplates, payload.Data.RuleTemplates); err != nil {
			return err
		}

		// 6. Optional guestbook.
		if payload.Data.Guestbook != nil && s.guestbook != nil {
			if err := s.guestbook.ReplaceAllInTx(txCtx, tx, payload.Data.Guestbook); err != nil {
				return err
			}
		}

		// 7. Optional analytics_events.
		if payload.Data.AnalyticsEvents != nil && s.analytics != nil {
			if err := s.analytics.ReplaceAllInTx(txCtx, tx, payload.Data.AnalyticsEvents); err != nil {
				return err
			}
		}

		// 8. Full unfiltered settings restoration.
		if willRestoreSettings {
			if payload.Data.Settings != nil {
				restoredMain := cloneMapJSON(payload.Data.Settings)
				if restoredMain == nil {
					restoredMain = map[string]any{}
				}
				for _, bkKey := range []string{"webdavBackup", "r2Backup"} {
					if bkMap, ok := restoredMain[bkKey].(map[string]any); ok && bkMap != nil {
						for _, field := range repo.BackupRuntimeStatusFields {
							delete(bkMap, field)
						}
					}
				}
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
				if k == "" || k == repo.SettingsKeyBackupStatus || len(rawVal) == 0 || !json.Valid(rawVal) {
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
	}

	agentRestored := false
	if willRestoreAgent && s.agent != nil {
		if _, err = s.agent.RunAtomicRestore(ctx, payload.Data.AgentMasterState, restoreCoreAndOutletsInTx); err != nil {
			logging.L(ctx, "backup").ErrorContext(ctx, "atomic backup restore failed", "op", "backup.restore_tx", "err", err.Error())
			return nil, err
		}
		agentRestored = true
	} else {
		if err = s.db.WithTx(ctx, restoreCoreAndOutletsInTx); err != nil {
			logging.L(ctx, "backup").ErrorContext(ctx, "backup restore transaction failed", "op", "backup.restore_tx", "err", err.Error())
			return nil, err
		}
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
		"subscriptions":     len(incomingSubs) + len(incomingNodes),
		"profiles":          len(incomingProfs),
		"userSubscriptions": restoredUserSubsCount,
		"ruleTemplates":     len(payload.Data.RuleTemplates),
		"settings":          willRestoreSettings,
		"agentMasterState":  agentRestored,
	}

	return map[string]any{
		"success":  true,
		"message":  "备份恢复成功",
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
