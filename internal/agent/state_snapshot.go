package agent

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/netdiag"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/certstore"
	"github.com/wkwbk/MiHub/internal/events"
	"github.com/wkwbk/MiHub/internal/logging"
	"github.com/wkwbk/MiHub/internal/releaseutil"
)

func pruneWorkerMap[V any](m map[string]V, workers map[string]*protocol.WorkerInfo) {
	for wid := range m {
		if workers[wid] == nil {
			delete(m, wid)
		}
	}
}

type certFileBackup struct {
	FullchainPEM string `json:"fullchainPem"`
	PrivkeyPEM   string `json:"privkeyPem"`
}

func (s *MasterServer) ensureNonNilStateMapsLocked(snapshot persistedState) persistedState {
	if snapshot.Workers == nil {
		snapshot.Workers = make(map[string]*protocol.WorkerInfo)
	}
	if snapshot.Inbounds == nil {
		snapshot.Inbounds = make(map[string]*protocol.InboundSpec)
	}
	if snapshot.Users == nil {
		snapshot.Users = make(map[string]*protocol.UserSpec)
	}
	if snapshot.Hosts == nil {
		snapshot.Hosts = make(map[string]*protocol.HostOverrideSpec)
	}
	if snapshot.GlobalOutbounds == nil {
		snapshot.GlobalOutbounds = make(map[string]*protocol.GlobalOutboundSpec)
	}
	if snapshot.RoutingProfiles == nil {
		snapshot.RoutingProfiles = make(map[string]*protocol.RoutingProfileSpec)
	}
	if snapshot.Balancers == nil {
		snapshot.Balancers = make(map[string]*protocol.BalancerSpec)
	}
	if snapshot.WorkerDefaultOutbound == nil {
		snapshot.WorkerDefaultOutbound = make(map[string]string)
	}
	if snapshot.Outbounds == nil {
		snapshot.Outbounds = make(map[string][]protocol.OutboundSpec)
	}
	if snapshot.Rules == nil {
		snapshot.Rules = make(map[string][]protocol.RoutingRuleSpec)
	}
	if snapshot.DNSProviders == nil {
		snapshot.DNSProviders = make(map[string]*dnsProviderRecord)
	}
	if snapshot.ManagedCerts == nil {
		snapshot.ManagedCerts = make(map[string]*managedCertRecord)
	}
	return snapshot
}

func (s *MasterServer) buildRedactedExportSnapshotLocked() persistedState {
	snapshot := s.ensureNonNilStateMapsLocked(s.state)

	// Clone and redact workers without mutating live in-memory state.
	redactedWorkers := make(map[string]*protocol.WorkerInfo, len(s.state.Workers))
	for id, wk := range s.state.Workers {
		if wk == nil {
			continue
		}
		cp := *wk
		cp.Token = ""
		cp.HasToken = false
		cp.WSConnected = false
		cp.DialLastError = ""
		cp.DialProxy = protocol.RedactProxyURL(wk.DialProxy)
		cp.ConfigSync = protocol.CloneConfigSyncStatus(wk.ConfigSync)
		redactedWorkers[id] = &cp
	}
	snapshot.Workers = redactedWorkers

	// Never export plaintext DNS provider, notification, per-worker tokens, or proxy passwords outside Master local state.
	snapshot.DNSProviders = nil
	if snapshot.Notify != nil {
		redactedNotify := *snapshot.Notify
		redactedNotify.TelegramBotToken = ""
		redactedNotify.WebhookSecret = ""
		snapshot.Notify = &redactedNotify
	}
	return snapshot
}

func (s *MasterServer) buildFullExportSnapshotLocked() persistedState {
	snapshot := s.ensureNonNilStateMapsLocked(s.state)
	fullWorkers := make(map[string]*protocol.WorkerInfo, len(s.state.Workers))
	for id, wk := range s.state.Workers {
		if wk == nil {
			continue
		}
		cp := *wk
		cp.HasToken = false
		cp.WSConnected = false
		cp.DialLastError = ""
		cp.ConfigSync = protocol.CloneConfigSyncStatus(wk.ConfigSync)
		fullWorkers[id] = &cp
	}
	snapshot.Workers = fullWorkers
	return snapshot
}

func (s *MasterServer) exportStateSnapshotBytes() ([]byte, error) {
	s.mu.RLock()
	snapshot := s.buildRedactedExportSnapshotLocked()
	out := map[string]any{
		"success":    true,
		"version":    GetMasterVersion(),
		"exportedAt": time.Now().UTC().Format(time.RFC3339),
		"state":      snapshot,
	}
	raw, err := json.Marshal(out)
	s.mu.RUnlock()
	return raw, err
}

func (s *MasterServer) exportFullStateSnapshotBytes() ([]byte, error) {
	s.mu.RLock()
	snapshot := s.buildFullExportSnapshotLocked()
	pendingSyncs := s.buildPendingCertSyncSnapshotLocked()
	cs := s.certStore
	stateRaw, err := json.Marshal(snapshot)
	s.mu.RUnlock()
	if err != nil {
		return nil, err
	}

	out := map[string]any{
		"success":    true,
		"version":    GetMasterVersion(),
		"exportedAt": time.Now().UTC().Format(time.RFC3339),
		"state":      json.RawMessage(stateRaw),
	}
	if len(pendingSyncs) > 0 {
		out["pendingCertSyncs"] = pendingSyncs
	}
	if cs != nil {
		certFiles := make(map[string]certFileBackup)
		for _, ci := range cs.ListCerts() {
			certPEM, keyPEM, err := cs.ReadCertPEM(ci.Domain)
			if err == nil && len(certPEM) > 0 && len(keyPEM) > 0 {
				certFiles[ci.Domain] = certFileBackup{
					FullchainPEM: string(certPEM),
					PrivkeyPEM:   string(keyPEM),
				}
			}
		}
		if len(certFiles) > 0 {
			out["certFiles"] = certFiles
		}
		if acctRaw, err := os.ReadFile(filepath.Join(cs.CertsDir, "_acme_account.pem")); err == nil && len(acctRaw) > 0 {
			out["acmeAccountPem"] = string(acctRaw)
		}
	}
	return json.Marshal(out)
}

// ExportStateSnapshot returns the full unredacted Master Agent state snapshot (including tokens, DNS keys, and TLS PEMs) for full backup export.
func (s *MasterServer) ExportStateSnapshot() (map[string]any, error) {
	rawOut, err := s.exportFullStateSnapshotBytes()
	if err != nil {
		return nil, err
	}
	var generic map[string]any
	if err := json.Unmarshal(rawOut, &generic); err != nil {
		return nil, err
	}
	return generic, nil
}

// ImportStateSnapshot restores Master Agent state from a backup snapshot (and atomically syncs agent nodes in SQLite).
func (s *MasterServer) ImportStateSnapshot(raw any) (map[string]int, error) {
	return s.RunAtomicRestore(context.Background(), raw, nil)
}

// RunAtomicRestore validates and restores rawSnapshot together with an optional caller SQLite callback
// inside one single SQLite transaction, preserving canonical lock order (s.mu -> s.persistMu -> store.WithTx)
// and rolling back both SQLite and in-memory MasterServer state on any error.
func (s *MasterServer) RunAtomicRestore(
	ctx context.Context,
	rawSnapshot any,
	txFn func(txCtx context.Context, tx *sql.Tx) error,
) (map[string]int, error) {
	encoded, err := json.Marshal(rawSnapshot)
	if err != nil {
		return nil, err
	}
	return s.runAtomicRestoreBytes(ctx, encoded, txFn)
}

func (s *MasterServer) importStateSnapshotBytes(raw []byte) (map[string]int, error) {
	return s.runAtomicRestoreBytes(context.Background(), raw, nil)
}

func (s *MasterServer) runAtomicRestoreBytes(
	ctx context.Context,
	raw []byte,
	txFn func(txCtx context.Context, tx *sql.Tx) error,
) (map[string]int, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	var payload struct {
		State            *persistedState           `json:"state"`
		PendingCertSyncs map[string][]string       `json:"pendingCertSyncs"`
		CertFiles        map[string]certFileBackup `json:"certFiles"`
		AcmeAccountPEM   string                    `json:"acmeAccountPem"`
	}
	var rawMeta struct {
		State struct {
			ManagedCerts map[string]struct {
				AutoRenew *bool `json:"autoRenew"`
			} `json:"managedCerts"`
		} `json:"state"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, err
	}
	_ = json.Unmarshal(raw, &rawMeta)
	if payload.State == nil {
		return nil, fmt.Errorf("invalid backup JSON: missing state object")
	}
	imported := *payload.State

	if imported.Workers == nil && imported.Inbounds == nil && imported.Users == nil &&
		imported.Hosts == nil && imported.GlobalOutbounds == nil && imported.RoutingProfiles == nil &&
		imported.Balancers == nil && imported.Outbounds == nil && imported.Rules == nil {
		return nil, fmt.Errorf("invalid backup JSON: missing state fields")
	}

	imported = s.ensureNonNilStateMapsLocked(imported)

	s.mu.Lock()
	s.persistMu.Lock()

	prevState := s.state
	prevPendingCerts := maps.Clone(s.pendingCertSyncDomains)
	prevDirtyTables := s.dirtyTables

	for id, wk := range imported.Workers {
		if wk == nil {
			continue
		}
		if strings.TrimSpace(wk.ConnectionMode) == "" {
			wk.ConnectionMode = "pull"
		}
		wk.HasToken = false
		wk.WSConnected = false
		prev := prevState.Workers[id]
		if strings.TrimSpace(wk.Token) == "" {
			if prev != nil && strings.TrimSpace(prev.Token) != "" {
				wk.Token = prev.Token
			}
		}
		if prev != nil && strings.TrimSpace(prev.DialProxy) != "" &&
			(prev.DialEndpoint == wk.DialEndpoint || prev.PublicHost == wk.PublicHost) {
			if strings.TrimSpace(wk.DialProxy) == "" || wk.DialProxy == protocol.RedactProxyURL(prev.DialProxy) {
				wk.DialProxy = prev.DialProxy
			}
		}
	}
	for domain, mc := range imported.ManagedCerts {
		if mc == nil {
			continue
		}
		if rawCert, ok := rawMeta.State.ManagedCerts[domain]; ok && rawCert.AutoRenew == nil {
			mc.AutoRenew = mc.Method != "custom"
		}
	}
	for id, ib := range imported.Inbounds {
		if ib == nil || imported.Workers[ib.WorkerID] == nil {
			delete(imported.Inbounds, id)
			continue
		}
		if ib.Hysteria2Settings == nil || strings.TrimSpace(ib.Hysteria2Settings.PortHopping) == "" {
			continue
		}
		if hop, err := protocol.ValidatePortHopping(ib.Hysteria2Settings.PortHopping); err == nil {
			ib.Hysteria2Settings.PortHopping = hop
		} else {
			ib.Hysteria2Settings.PortHopping = ""
		}
	}
	pruneWorkerMap(imported.WorkerDefaultOutbound, imported.Workers)
	pruneWorkerMap(imported.Outbounds, imported.Workers)
	pruneWorkerMap(imported.Rules, imported.Workers)
	pruneWorkerMap(imported.TrafficHistory, imported.Workers)
	pruneWorkerMap(imported.NetDiagHistory, imported.Workers)
	if len(imported.DNSProviders) == 0 {
		imported.DNSProviders = prevState.DNSProviders
	} else {
		for id, p := range imported.DNSProviders {
			if p == nil {
				continue
			}
			prev := prevState.DNSProviders[id]
			if prev == nil {
				continue
			}
			if strings.TrimSpace(p.Config.APIToken) == "" && strings.TrimSpace(prev.Config.APIToken) != "" {
				p.Config.APIToken = prev.Config.APIToken
			}
			if strings.TrimSpace(p.Config.AccessKeyID) == "" && strings.TrimSpace(prev.Config.AccessKeyID) != "" {
				p.Config.AccessKeyID = prev.Config.AccessKeyID
			}
			if strings.TrimSpace(p.Config.AccessKeySecret) == "" && strings.TrimSpace(prev.Config.AccessKeySecret) != "" {
				p.Config.AccessKeySecret = prev.Config.AccessKeySecret
			}
		}
	}
	if imported.Notify == nil {
		imported.Notify = prevState.Notify
	} else if prevState.Notify != nil {
		if imported.Notify.TelegramBotToken == "" {
			imported.Notify.TelegramBotToken = prevState.Notify.TelegramBotToken
		}
		if imported.Notify.WebhookSecret == "" {
			imported.Notify.WebhookSecret = prevState.Notify.WebhookSecret
		}
	}
	if imported.TrafficHistory == nil {
		imported.TrafficHistory = make(map[string][]protocol.TrafficBucket)
	}
	if imported.NetDiagHistory == nil {
		imported.NetDiagHistory = make(map[string][]protocol.NetDiagHistoryPoint)
	}
	if imported.NetDiagConfig != nil {
		if norm, normErr := netdiag.NormalizeTargets(imported.NetDiagConfig.Targets); normErr == nil && len(norm) > 0 {
			imported.NetDiagConfig = &protocol.NetDiagConfig{Targets: norm}
		} else {
			imported.NetDiagConfig = nil
		}
	}
	if imported.RevokedWorkers == nil {
		imported.RevokedWorkers = make(map[string]int64)
	}
	imported.WorkerTags = protocol.NormalizeTags(imported.WorkerTags)

	nextPendingCerts := make(map[string][]string)
	if len(payload.PendingCertSyncs) > 0 {
		for wid, domains := range payload.PendingCertSyncs {
			if _, exists := imported.Workers[wid]; !exists || len(domains) == 0 {
				continue
			}
			nextPendingCerts[wid] = append([]string(nil), domains...)
		}
	} else {
		for wid, domains := range prevPendingCerts {
			if _, exists := imported.Workers[wid]; !exists || len(domains) == 0 {
				continue
			}
			nextPendingCerts[wid] = append([]string(nil), domains...)
		}
	}

	s.state = imported
	for _, u := range s.state.Users {
		if u != nil {
			u.Scope = protocol.NormalizeInboundScope(u.Scope)
			u.Tags = protocol.NormalizeTags(u.Tags)
		}
	}
	s.pendingCertSyncDomains = nextPendingCerts
	s.ensureDefaultDNSProviderLocked()
	for _, ib := range s.state.Inbounds {
		if ib != nil && isInternalRelayInbound(ib) {
			s.hydrateShareLinksLocked(ib)
		}
	}
	s.markDirtyTablesLocked(tableAll)

	var (
		topologyChanged bool
		applyMeta       func()
	)
	if s.store != nil {
		txErr := s.store.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
			var err error
			topologyChanged, applyMeta, err = s.persistStateToTxLocked(txCtx, tx, true)
			if err != nil {
				return err
			}
			if txFn != nil {
				return txFn(txCtx, tx)
			}
			return nil
		})
		if txErr != nil {
			s.state = prevState
			s.pendingCertSyncDomains = prevPendingCerts
			s.dirtyTables = prevDirtyTables
			s.persistMu.Unlock()
			s.mu.Unlock()
			return nil, txErr
		}
	} else if txFn != nil {
		s.state = prevState
		s.pendingCertSyncDomains = prevPendingCerts
		s.dirtyTables = prevDirtyTables
		s.persistMu.Unlock()
		s.mu.Unlock()
		return nil, fmt.Errorf("agent store is not initialized for transactional restore")
	}

	if applyMeta != nil {
		applyMeta()
	}

	bumpedWorkers := make(map[string]struct{})
	for id := range s.state.Workers {
		bumpedWorkers[id] = struct{}{}
	}
	for _, ib := range s.state.Inbounds {
		if ib != nil && strings.TrimSpace(ib.WorkerID) != "" {
			bumpedWorkers[ib.WorkerID] = struct{}{}
		}
	}
	clear(s.desiredConfigs)
	clear(s.desiredGen)
	for id := range bumpedWorkers {
		s.invalidateWorkerConfigLocked(id)
	}
	s.refreshAllSnapshotsLocked(time.Now().UnixMilli())
	var staleDialCancels []context.CancelFunc
	pruneWorkerMap(s.activeSnapshot, s.state.Workers)
	s.workerLogBuf.PruneExcept(s.state.Workers)
	pruneWorkerMap(s.pendingCommands, s.state.Workers)
	pruneWorkerMap(s.workerOnlineUsers, s.state.Workers)
	pruneWorkerMap(s.workerOnlineUserIPs, s.state.Workers)
	pruneWorkerMap(s.workerWasOnline, s.state.Workers)
	s.metricsHist.PruneExcept(s.state.Workers)
	hubCancels, staleSessions := s.hub.pruneMissing(func(wid string) bool {
		_, exists := s.state.Workers[wid]
		return exists
	})
	staleDialCancels = append(staleDialCancels, hubCancels...)
	for k := range s.outboundTests {
		if rest, ok := strings.CutPrefix(k, "worker:"); ok {
			wid, _, hasColon := strings.Cut(rest, ":")
			if hasColon {
				if _, exists := s.state.Workers[wid]; !exists {
					delete(s.outboundTests, k)
				}
			}
		}
	}
	for uid := range s.ipLimitStrikes {
		if _, exists := s.state.Users[uid]; !exists {
			delete(s.ipLimitStrikes, uid)
		}
	}

	s.clearDirtyMapsLocked()
	s.notifyAllPendingConfigPushesLocked()
	s.publishPanelEvent(panelTopicAll)
	s.topologyRev.Add(1)
	for id := range bumpedWorkers {
		s.signalWorkerSessionLocked(id)
	}
	cs := s.certStore
	bus := s.eventBus
	workersCount := len(s.state.Workers)
	inboundsCount := len(s.state.Inbounds)
	usersCount := len(s.state.Users)
	s.persistMu.Unlock()
	s.mu.Unlock()

	if topologyChanged && bus != nil {
		bus.Publish(context.Background(), events.TopicNodesSynced, events.NodesSyncedEvent{})
	}

	if cs != nil {
		if strings.TrimSpace(payload.AcmeAccountPEM) != "" {
			if mkErr := os.MkdirAll(cs.CertsDir, 0o755); mkErr == nil {
				_ = releaseutil.AtomicWriteFile(filepath.Join(cs.CertsDir, "_acme_account.pem"), []byte(payload.AcmeAccountPEM), 0o600)
			}
		}
		for dom, pair := range payload.CertFiles {
			if strings.TrimSpace(pair.FullchainPEM) == "" || strings.TrimSpace(pair.PrivkeyPEM) == "" {
				continue
			}
			_, _ = cs.InstallCertPEM(dom, []byte(pair.FullchainPEM), []byte(pair.PrivkeyPEM))
		}
		cs.InvalidateCache()
	}

	for _, cancel := range staleDialCancels {
		cancel()
	}
	for _, sess := range staleSessions {
		sess.closeNow()
	}

	s.reconcileDialWorkers()

	logging.Module("system").Info("state snapshot imported", "op", "state.import", "workers", workersCount, "inbounds", inboundsCount, "users", usersCount)
	return map[string]int{
		"workersCount":  workersCount,
		"inboundsCount": inboundsCount,
		"usersCount":    usersCount,
	}, nil
}

func (s *MasterServer) handleStateExport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	raw, err := s.exportStateSnapshotBytes()
	if err != nil {
		writeInternalError(w, r, http.StatusInternalServerError, "system", "state.export", err, "failed to export state")
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(raw)
}

func (s *MasterServer) handleStateImport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var rawBody json.RawMessage
	if !decodeJSONWithLimit(w, r, &rawBody, maxAgentImportBodyBytes) {
		return
	}
	counts, err := s.importStateSnapshotBytes(rawBody)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success":       true,
		"workersCount":  counts["workersCount"],
		"inboundsCount": counts["inboundsCount"],
		"usersCount":    counts["usersCount"],
	})
}

func (s *MasterServer) addPendingCertSyncDomainLocked(workerID, domain string) {
	dom := strings.ToLower(strings.TrimSpace(domain))
	if workerID == "" || dom == "" {
		return
	}
	if s.pendingCertSyncDomains == nil {
		s.pendingCertSyncDomains = make(map[string][]string)
	}
	existing := s.pendingCertSyncDomains[workerID]
	for _, item := range existing {
		if strings.EqualFold(strings.TrimSpace(item), dom) {
			return
		}
	}
	next := append(existing, dom)
	slices.Sort(next)
	s.pendingCertSyncDomains[workerID] = next
	s.markDirtyTablesLocked(tableKVConfig)
}

// WorkerSummarySnapshot is a lightweight status summary of an Agent Worker for Telegram/API diagnostics.
type WorkerSummarySnapshot struct {
	ID         string
	Name       string
	Region     string
	PublicHost string
	Online     bool
	Cores      map[string]protocol.CoreRuntimeStatus
	LastError  string
}

// CertSummarySnapshot summarizes a Master-managed or Worker-local TLS certificate.
type CertSummarySnapshot struct {
	Domain     string
	Source     string // "master" | "worker"
	WorkerName string
	DaysLeft   int
	Method     string
}

// ListWorkerSummaries returns a sorted list of worker status snapshots.
func (s *MasterServer) ListWorkerSummaries() []WorkerSummarySnapshot {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]WorkerSummarySnapshot, 0, len(s.state.Workers))
	for wid, wk := range s.state.Workers {
		if wk == nil {
			continue
		}
		out = append(out, WorkerSummarySnapshot{
			ID:         wid,
			Name:       wk.Name,
			Region:     wk.Region,
			PublicHost: wk.PublicHost,
			Online:     s.isWorkerOnlineLocked(wid),
			Cores:      protocol.CloneCores(wk.Cores),
			LastError:  strings.TrimSpace(wk.LastError),
		})
	}
	slices.SortFunc(out, func(a, b WorkerSummarySnapshot) int {
		if a.Online != b.Online {
			if a.Online {
				return -1
			}
			return 1
		}
		return cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return out
}

// ListCertSummaries returns Master-managed and Worker-local certificates sorted by DaysLeft ascending.
func (s *MasterServer) ListCertSummaries() []CertSummarySnapshot {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	certMgr, metaSnap, providerNames, usageChecker := s.snapshotManagedCertMetaLocked()
	var out []CertSummarySnapshot
	for wid, wk := range s.state.Workers {
		if wk == nil {
			continue
		}
		wName := strings.TrimSpace(wk.Name)
		if wName == "" {
			wName = wid
		}
		for _, c := range wk.Certs {
			out = append(out, CertSummarySnapshot{
				Domain:     c.Domain,
				Source:     "worker",
				WorkerName: wName,
				DaysLeft:   c.DaysLeft,
				Method:     "worker",
			})
		}
	}
	s.mu.RUnlock()

	for _, mc := range buildManagedCertInfos(certMgr, metaSnap, providerNames, usageChecker) {
		out = append(out, CertSummarySnapshot{
			Domain:   mc.Domain,
			Source:   "master",
			DaysLeft: mc.DaysLeft,
			Method:   mc.Method,
		})
	}
	slices.SortFunc(out, func(a, b CertSummarySnapshot) int {
		if c := cmp.Compare(a.DaysLeft, b.DaysLeft); c != 0 {
			return c
		}
		return cmp.Compare(strings.ToLower(a.Domain), strings.ToLower(b.Domain))
	})
	return out
}

// DispatchRestartCommand finds a matching worker by ID/name and enqueues restart_xray or restart_singbox.
func (s *MasterServer) DispatchRestartCommand(workerQuery, core string) (string, string, error) {
	if s == nil {
		return "", "", fmt.Errorf("agent hub is disabled")
	}
	q := strings.ToLower(strings.TrimSpace(workerQuery))
	if q == "" {
		return "", "", fmt.Errorf("请指定主机名称或 ID")
	}
	s.mu.Lock()
	var matchedID string
	var matchedWk *protocol.WorkerInfo
	var partialMatches []string
	for wid, wk := range s.state.Workers {
		if wk == nil {
			continue
		}
		if strings.EqualFold(wid, q) || strings.EqualFold(strings.TrimSpace(wk.Name), q) {
			matchedID = wid
			matchedWk = wk
			break
		}
		if strings.Contains(strings.ToLower(wid), q) || strings.Contains(strings.ToLower(wk.Name), q) {
			partialMatches = append(partialMatches, wid)
		}
	}
	if matchedWk == nil {
		if len(partialMatches) == 1 {
			matchedID = partialMatches[0]
			matchedWk = s.state.Workers[matchedID]
		} else if len(partialMatches) > 1 {
			s.mu.Unlock()
			return "", "", fmt.Errorf("匹配到多台主机 (%s)，请使用更精确的名称或 ID", strings.Join(partialMatches, ", "))
		} else {
			s.mu.Unlock()
			return "", "", fmt.Errorf("未找到匹配主机 %q", workerQuery)
		}
	}
	wName := strings.TrimSpace(matchedWk.Name)
	if wName == "" {
		wName = matchedID
	}
	if !s.isWorkerOnlineLocked(matchedID) {
		s.mu.Unlock()
		return wName, "", fmt.Errorf("主机 %s 当前离线，无法下发重启命令", wName)
	}
	normCore := strings.ToLower(strings.TrimSpace(core))
	action := "restart_xray"
	switch normCore {
	case "singbox", "sing-box", "sb":
		action = "restart_singbox"
	case "xray", "":
		xr := matchedWk.CoreStatus("xray")
		sb := matchedWk.CoreStatus("sing-box")
		if normCore == "" && !xr.Installed && !xr.Running && (sb.Installed || sb.Running) {
			action = "restart_singbox"
		}
	default:
		s.mu.Unlock()
		return wName, "", fmt.Errorf("不支持的内核参数 %q（可选 xray / sing-box）", core)
	}
	s.enqueuePendingCommandLocked(matchedID, protocol.WorkerCommand{
		ID:        fmt.Sprintf("tg-%d", time.Now().UnixNano()),
		Action:    action,
		CreatedAt: time.Now().UTC(),
	})
	s.signalWorkerSessionLocked(matchedID)
	s.mu.Unlock()
	return wName, action, nil
}

// ExecuteWorkerCommandSync dispatches a command to an online WS worker session and awaits its CommandResult.
func (s *MasterServer) ExecuteWorkerCommandSync(ctx context.Context, workerID string, cmd protocol.WorkerCommand) (protocol.CommandResult, error) {
	if s == nil {
		return protocol.CommandResult{}, fmt.Errorf("agent master not initialized")
	}
	if strings.TrimSpace(cmd.ID) == "" {
		cmd.ID = fmt.Sprintf("sync-%d", time.Now().UnixNano())
	}
	if cmd.CreatedAt.IsZero() {
		cmd.CreatedAt = time.Now().UTC()
	}
	ch := make(chan protocol.CommandResult, 1)

	s.mu.Lock()
	wk := s.state.Workers[workerID]
	sess := s.hub.getSession(workerID)
	if wk == nil || sess == nil {
		s.mu.Unlock()
		return protocol.CommandResult{}, fmt.Errorf("worker %s is not connected via WebSocket", workerID)
	}
	if s.cmdWaiters == nil {
		s.cmdWaiters = make(map[string]chan protocol.CommandResult)
	}
	s.cmdWaiters[cmd.ID] = ch
	s.enqueuePendingCommandLocked(workerID, cmd)
	sess.signalPush()
	s.mu.Unlock()

	defer func() {
		s.mu.Lock()
		delete(s.cmdWaiters, cmd.ID)
		s.mu.Unlock()
	}()

	select {
	case res := <-ch:
		return res, nil
	case <-ctx.Done():
		return protocol.CommandResult{}, ctx.Err()
	}
}

func (s *MasterServer) enqueuePendingCommandLocked(workerID string, cmd protocol.WorkerCommand) int {
	if s.pendingCommands == nil {
		s.pendingCommands = make(map[string][]protocol.WorkerCommand)
	}
	if s.pendingCertSyncDomains == nil {
		s.pendingCertSyncDomains = make(map[string][]string)
	}
	queue := s.pendingCommands[workerID]
	if cmd.Action == "sync_cert" {
		dom := strings.ToLower(strings.TrimSpace(cmd.Domain))
		cmd.Domain = dom
		replaced := false
		for i := range queue {
			if queue[i].Action == "sync_cert" && strings.EqualFold(strings.TrimSpace(queue[i].Domain), dom) {
				queue[i] = cmd
				replaced = true
				break
			}
		}
		if !replaced {
			queue = append(queue, cmd)
		}
		if dom != "" {
			s.addPendingCertSyncDomainLocked(workerID, dom)
		}
	} else {
		queue = append(queue, cmd)
	}
	if len(queue) > maxPendingWorkerCommands {
		over := len(queue) - maxPendingWorkerCommands
		compacted := make([]protocol.WorkerCommand, 0, len(queue))
		for _, item := range queue {
			if over > 0 && item.Action != "sync_cert" {
				over--
				continue
			}
			compacted = append(compacted, item)
		}
		if len(compacted) > maxPendingWorkerCommands {
			compacted = append([]protocol.WorkerCommand(nil), compacted[len(compacted)-maxPendingWorkerCommands:]...)
		}
		queue = compacted
	}
	s.pendingCommands[workerID] = queue
	return len(queue)
}

func (s *MasterServer) takeWorkerCommandsAndPendingCertsLocked(workerID string) ([]protocol.WorkerCommand, []string, *certstore.Store, bool) {
	cmds := append([]protocol.WorkerCommand(nil), s.pendingCommands[workerID]...)
	delete(s.pendingCommands, workerID)
	persistedDomains := append([]string(nil), s.pendingCertSyncDomains[workerID]...)
	delete(s.pendingCertSyncDomains, workerID)
	if len(persistedDomains) > 0 {
		s.markDirtyTablesLocked(tableKVConfig)
	}

	hadSyncCert := len(persistedDomains) > 0
	for _, c := range cmds {
		if c.Action == "sync_cert" {
			hadSyncCert = true
			break
		}
	}
	return cmds, persistedDomains, s.certStore, hadSyncCert
}

func hydratePendingCertCommands(workerID string, certStore *certstore.Store, cmds []protocol.WorkerCommand, persistedDomains []string) []protocol.WorkerCommand {
	if certStore == nil || len(persistedDomains) == 0 {
		return cmds
	}
	seenSync := make(map[string]struct{}, len(cmds))
	for _, c := range cmds {
		if c.Action == "sync_cert" {
			if d := strings.ToLower(strings.TrimSpace(c.Domain)); d != "" {
				seenSync[d] = struct{}{}
			}
		}
	}
	for _, rawDom := range persistedDomains {
		dom := strings.ToLower(strings.TrimSpace(rawDom))
		if dom == "" {
			continue
		}
		if _, ok := seenSync[dom]; ok {
			continue
		}
		certPEM, keyPEM, err := certStore.ReadCertPEM(dom)
		if err != nil {
			continue
		}
		seenSync[dom] = struct{}{}
		cmds = append(cmds, protocol.WorkerCommand{
			ID:        fmt.Sprintf("cmd-%d-%s", time.Now().UnixNano(), workerID),
			Action:    "sync_cert",
			Domain:    dom,
			CertPEM:   string(certPEM),
			KeyPEM:    string(keyPEM),
			CreatedAt: time.Now().UTC(),
		})
	}
	return cmds
}

func (s *MasterServer) drainWorkerCommandsLocked(workerID string) ([]protocol.WorkerCommand, bool) {
	cmds, persistedDomains, certMgr, hadSyncCert := s.takeWorkerCommandsAndPendingCertsLocked(workerID)
	return hydratePendingCertCommands(workerID, certMgr, cmds, persistedDomains), hadSyncCert
}

func (s *MasterServer) buildPendingCertSyncSnapshotLocked() map[string][]string {
	out := make(map[string][]string)
	addWorkerDom := func(wid, rawDom string) {
		if _, exists := s.state.Workers[wid]; !exists {
			return
		}
		dom := strings.ToLower(strings.TrimSpace(rawDom))
		if dom == "" {
			return
		}
		for _, existing := range out[wid] {
			if existing == dom {
				return
			}
		}
		out[wid] = append(out[wid], dom)
	}
	for wid, domains := range s.pendingCertSyncDomains {
		for _, dom := range domains {
			addWorkerDom(wid, dom)
		}
	}
	for wid, cmds := range s.pendingCommands {
		for _, cmd := range cmds {
			if cmd.Action == "sync_cert" {
				addWorkerDom(wid, cmd.Domain)
			}
		}
	}
	for wid := range out {
		slices.Sort(out[wid])
	}
	return out
}
