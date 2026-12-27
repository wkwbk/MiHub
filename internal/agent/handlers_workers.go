package agent

import (
	"cmp"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/cores"
	"github.com/wkwbk/MiHub/internal/agent/probe"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/certstore"
	"github.com/wkwbk/MiHub/internal/logging"
)

const (
	maxWorkerLogLines        = 500
	maxPendingWorkerCommands = 64
	probeCoresCacheTTL       = 30 * time.Second
	workerLogDemandWindow    = 30 * time.Second
	workerLogOnDemandWait    = 2500 * time.Millisecond
	workerLogFreshThreshold  = 5 * time.Second
)

// WorkerDiagnosticSnapshot holds redacted Worker status and cached logs for diagnostic bundles.
type WorkerDiagnosticSnapshot struct {
	ID                string                                `json:"id"`
	Name              string                                `json:"name"`
	Region            string                                `json:"region,omitempty"`
	OS                string                                `json:"os"`
	OSDistro          string                                `json:"osDistro,omitempty"`
	Arch              string                                `json:"arch"`
	Version           string                                `json:"version"`
	Online            bool                                  `json:"online"`
	LastSeen          time.Time                             `json:"lastSeen"`
	ConfigHash        string                                `json:"configHash,omitempty"`
	AppliedHash       string                                `json:"appliedHash,omitempty"`
	ConfigSync        *protocol.ConfigSyncStatus            `json:"configSync,omitempty"`
	Cores             map[string]protocol.CoreRuntimeStatus `json:"cores,omitempty"`
	DryRun            bool                                  `json:"dryRun"`
	LastError         string                                `json:"lastError,omitempty"`
	LastCommandResult *protocol.CommandResult               `json:"lastCommandResult,omitempty"`
	Metrics           *protocol.HostMetrics                 `json:"metrics,omitempty"`
	LogsUpdatedAt     *time.Time                            `json:"logsUpdatedAt,omitempty"`
	Logs              []string                              `json:"-"`
}

func (s *MasterServer) handleHealth(w http.ResponseWriter, _ *http.Request) {
	s.mu.RLock()
	totalWorkers := len(s.state.Workers)
	onlineWorkers := 0
	for _, wk := range s.state.Workers {
		if s.isWorkerOnlineLocked(wk.ID) {
			onlineWorkers++
		}
	}
	totalInbounds := len(s.state.Inbounds)
	totalUsers := len(s.state.Users)
	totalHosts := len(s.state.Hosts)
	totalGlobalOutbounds := len(s.state.GlobalOutbounds)
	totalRoutingProfiles := len(s.state.RoutingProfiles)
	totalBalancers := len(s.state.Balancers)
	s.mu.RUnlock()

	cores := s.detectProbeCoresCached()
	primaryCore := cores[probe.EngineSingBox]
	if primaryCore.Engine == "" {
		primaryCore = cores[probe.EngineXray]
	}
	if primaryCore.Engine == "" {
		primaryCore = cores[probe.EngineMihomo]
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"success":              true,
		"version":              GetMasterVersion(),
		"uptimeSeconds":        int64(time.Since(s.startedAt).Seconds()),
		"workersTotal":         totalWorkers,
		"workersOnline":        onlineWorkers,
		"inboundsTotal":        totalInbounds,
		"usersTotal":           totalUsers,
		"hostsTotal":           totalHosts,
		"globalOutboundsTotal": totalGlobalOutbounds,
		"routingProfilesTotal": totalRoutingProfiles,
		"balancersTotal":       totalBalancers,
		"probeCore":            primaryCore.Engine,
		"probeCorePath":        primaryCore.Path,
		"probeCoreSource":      primaryCore.Source,
		"probeCores":           cores,
		"timestamp":            time.Now().UTC().Format(time.RFC3339),
	})
}

func resolveWorkerConfigSync(wk *protocol.WorkerInfo, desiredHash, renderErr string) *protocol.ConfigSyncStatus {
	if wk == nil {
		return nil
	}
	if strings.TrimSpace(renderErr) != "" {
		return &protocol.ConfigSyncStatus{
			State:      protocol.ConfigSyncStateFailed,
			TargetHash: desiredHash,
			Error:      strings.TrimSpace(renderErr),
		}
	}
	appliedHash := strings.TrimSpace(wk.AppliedHash)
	if desiredHash != "" && appliedHash == desiredHash {
		return &protocol.ConfigSyncStatus{
			State:      protocol.ConfigSyncStateSynced,
			TargetHash: desiredHash,
		}
	}
	if wk.ConfigSync != nil &&
		wk.ConfigSync.TargetHash == desiredHash &&
		(wk.ConfigSync.State == protocol.ConfigSyncStateFailed || wk.ConfigSync.State == protocol.ConfigSyncStateRetrying) {
		return protocol.CloneConfigSyncStatus(wk.ConfigSync)
	}
	if desiredHash != "" {
		return &protocol.ConfigSyncStatus{
			State:      protocol.ConfigSyncStateSyncing,
			TargetHash: desiredHash,
		}
	}
	return protocol.CloneConfigSyncStatus(wk.ConfigSync)
}

func sanitizeWorkerResponse(wk *protocol.WorkerInfo, desiredHash string, renderErr string, inboundsCount int, online bool, wsConnected bool, onlineUsers map[string]int) protocol.WorkerInfo {
	cp := *wk
	if len(wk.Tags) > 0 {
		cp.Tags = append([]string(nil), wk.Tags...)
	} else {
		cp.Tags = nil
	}
	cp.HasToken = strings.TrimSpace(wk.Token) != ""
	cp.Token = ""
	cp.Online = online
	cp.WSConnected = wsConnected
	cp.ConfigHash = desiredHash
	cp.ConfigSync = resolveWorkerConfigSync(wk, desiredHash, renderErr)
	cp.InboundsCount = inboundsCount
	if len(wk.Cores) > 0 {
		cp.Cores = maps.Clone(wk.Cores)
	} else {
		cp.Cores = map[string]protocol.CoreRuntimeStatus{
			cores.CoreXray:    {},
			cores.CoreSingbox: {},
		}
	}
	if cp.Online {
		onlineCount := 0
		for _, cnt := range onlineUsers {
			if cnt > 0 {
				onlineCount++
			}
		}
		cp.OnlineUsersCount = onlineCount
	}
	return cp
}

func (s *MasterServer) effectiveWorkerTagsLocked() []string {
	out := protocol.NormalizeTags(s.state.WorkerTags)
	seen := make(map[string]struct{}, len(out))
	for _, t := range out {
		seen[strings.ToLower(t)] = struct{}{}
	}
	var extra []string
	for _, wk := range s.state.Workers {
		if wk == nil {
			continue
		}
		for _, rawTag := range wk.Tags {
			for _, t := range protocol.NormalizeTags([]string{rawTag}) {
				key := strings.ToLower(t)
				if _, ok := seen[key]; ok {
					continue
				}
				seen[key] = struct{}{}
				extra = append(extra, t)
			}
		}
	}
	if len(extra) > 0 {
		slices.Sort(extra)
		out = append(out, extra...)
	}
	if out == nil {
		return []string{}
	}
	return out
}

func (s *MasterServer) snapshotWorkerTags() []string {
	s.mu.RLock()
	tags := s.effectiveWorkerTagsLocked()
	s.mu.RUnlock()
	return tags
}

func (s *MasterServer) appendWorkerTagsIfMissingLocked(tags []string) {
	normalized := protocol.NormalizeTags(tags)
	if len(normalized) == 0 {
		return
	}
	seen := make(map[string]struct{}, len(s.state.WorkerTags))
	for _, existing := range s.state.WorkerTags {
		if clean := strings.TrimSpace(existing); clean != "" {
			seen[strings.ToLower(clean)] = struct{}{}
		}
	}
	appended := false
	for _, t := range normalized {
		key := strings.ToLower(t)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		s.state.WorkerTags = append(s.state.WorkerTags, t)
		appended = true
	}
	if appended {
		s.markDirtyTablesLocked(tableKVConfig)
	}
}

func (s *MasterServer) handleWorkers(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		list, _, _ := s.buildWorkersSnapshot()
		tags := s.snapshotWorkerTags()
		writeJSON(w, http.StatusOK, map[string]any{"success": true, "workers": list, "tags": tags})

	case http.MethodPost:
		s.handleWorkerCreateDial(w, r)

	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *MasterServer) handleWorkerTags(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]any{
			"success": true,
			"tags":    s.snapshotWorkerTags(),
		})

	case http.MethodPut:
		var req struct {
			Tags        []string            `json:"tags"`
			Assignments map[string][]string `json:"assignments,omitempty"`
		}
		if !decodeJSON(w, r, &req) {
			return
		}
		normalized := protocol.NormalizeTags(req.Tags)
		if normalized == nil {
			normalized = []string{}
		}
		allowed := make(map[string]string, len(normalized))
		for _, t := range normalized {
			allowed[strings.ToLower(t)] = t
		}
		filterAllowedTags := func(raw []string) []string {
			if len(raw) == 0 {
				return nil
			}
			seen := make(map[string]struct{}, len(raw))
			out := make([]string, 0, len(raw))
			for _, item := range raw {
				trimmed := strings.TrimSpace(item)
				if trimmed == "" {
					continue
				}
				key := strings.ToLower(trimmed)
				canonical, ok := allowed[key]
				if !ok {
					continue
				}
				if _, dup := seen[key]; dup {
					continue
				}
				seen[key] = struct{}{}
				out = append(out, canonical)
			}
			if len(out) == 0 {
				return nil
			}
			return out
		}

		s.mu.Lock()
		nowMs := time.Now().UnixMilli()
		beforeSigs := make(map[string]string, len(s.state.Workers))
		for wid := range s.state.Workers {
			beforeSigs[wid] = s.workerActiveSignatureLocked(wid, nowMs)
		}
		s.state.WorkerTags = normalized
		if s.dirtyWorkers == nil {
			s.dirtyWorkers = make(map[string]bool)
		}
		for wid, assigned := range req.Assignments {
			wk := s.state.Workers[wid]
			if wk == nil {
				continue
			}
			nextTags := filterAllowedTags(assigned)
			if !slices.Equal(wk.Tags, nextTags) {
				wk.Tags = nextTags
				s.dirtyWorkers[wid] = true
			}
		}
		for wid, wk := range s.state.Workers {
			if wk == nil {
				continue
			}
			nextTags := filterAllowedTags(wk.Tags)
			if !slices.Equal(wk.Tags, nextTags) {
				wk.Tags = nextTags
				s.dirtyWorkers[wid] = true
			}
		}
		bumped := make(map[string]struct{})
		for wid := range s.state.Workers {
			if afterSig := s.workerActiveSignatureLocked(wid, nowMs); beforeSigs[wid] != afterSig {
				bumped[wid] = struct{}{}
			}
		}
		if len(bumped) > 0 {
			s.bumpWorkersLocked(bumped, nowMs)
		}
		s.markDirtyTablesLocked(tableKVConfig | tableWorkers)
		if !s.persistOrAbortLocked(w, r) {
			return
		}
		s.mu.Unlock()

		s.publishPanelEvent(panelTopicWorkers)
		list, _, _ := s.buildWorkersSnapshot()
		writeJSON(w, http.StatusOK, map[string]any{
			"success": true,
			"tags":    normalized,
			"workers": list,
		})

	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *MasterServer) handleWorkerCreateDial(w http.ResponseWriter, r *http.Request) {
	var req protocol.UpsertDialWorkerRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	normalizedWS, err := protocol.HTTPToWSURL(req.DialEndpoint, "/ws", false)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid dialEndpoint: "+err.Error())
		return
	}
	if _, err := protocol.ValidateProxyURL(req.DialProxy); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	u, _ := url.Parse(normalizedWS)
	publicHost := strings.TrimSpace(req.PublicHost)
	if publicHost == "" && u != nil {
		publicHost = u.Hostname()
	}
	if publicHost == "" {
		writeError(w, http.StatusBadRequest, "publicHost is required")
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = publicHost
	}
	region := strings.TrimSpace(req.Region)
	if region == "" {
		region = "AUTO"
	}

	workerID := strings.TrimSpace(req.ID)
	if workerID == "" {
		raw := make([]byte, 4)
		if _, err := rand.Read(raw); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to generate worker id")
			return
		}
		workerID = "dial-" + hex.EncodeToString(raw)
	}

	preparedCerts := s.prepareAutoSyncCerts(nil)

	s.mu.Lock()
	if _, exists := s.state.Workers[workerID]; exists {
		s.mu.Unlock()
		writeError(w, http.StatusConflict, fmt.Sprintf("worker %q already exists", workerID))
		return
	}
	wk := &protocol.WorkerInfo{
		ID:                 workerID,
		Name:               name,
		Region:             region,
		Tags:               protocol.NormalizeTags(req.Tags),
		PublicHost:         publicHost,
		ReportedPublicHost: publicHost,
		ConnectionMode:     "dial",
		DialEndpoint:       normalizedWS,
		DialProxy:          strings.TrimSpace(req.DialProxy),
		DialInsecureTLS:    req.DialInsecureTLS,
		Token:              strings.TrimSpace(req.Token),
	}
	revokedWasPresent := false
	if s.state.RevokedWorkers != nil {
		if _, exists := s.state.RevokedWorkers[workerID]; exists {
			revokedWasPresent = true
			delete(s.state.RevokedWorkers, workerID)
		}
	}
	s.state.Workers[workerID] = wk
	s.appendWorkerTagsIfMissingLocked(wk.Tags)
	s.applyPreparedAutoSyncCertsLocked(workerID, nil, preparedCerts)
	s.invalidateWorkerConfigLocked(workerID)
	s.activeSnapshot[workerID] = s.workerActiveSignatureLocked(workerID, time.Now().UnixMilli())
	dirtyMask := tableWorkers
	if revokedWasPresent {
		dirtyMask |= tableKVConfig
	}
	s.markDirtyTablesLocked(dirtyMask)
	if !s.persistOrAbortLocked(w, r) {
		return
	}
	cp := sanitizeWorkerResponse(wk, "", "", 0, false, false, nil)
	s.mu.Unlock()

	_, desiredHash, _, renderErr := s.resolveWorkerDesiredConfig(workerID, time.Now())
	var renderErrText string
	if renderErr != nil {
		renderErrText = renderErr.Error()
	}
	cp.ConfigHash = desiredHash
	cp.ConfigSync = resolveWorkerConfigSync(&cp, desiredHash, renderErrText)

	s.syncDialWorker(workerID)
	logging.L(r.Context(), "worker").InfoContext(r.Context(), "dial worker created", "op", "worker.create_dial", "worker_id", workerID, "name", name, "endpoint", normalizedWS)
	writeJSON(w, http.StatusCreated, map[string]any{"success": true, "worker": cp})
}

func (s *MasterServer) handleWorkerUpdate(w http.ResponseWriter, r *http.Request, workerID string) {
	var req struct {
		Name            *string   `json:"name"`
		Region          *string   `json:"region"`
		Tags            *[]string `json:"tags"`
		PublicHost      *string   `json:"publicHost"`
		DialEndpoint    *string   `json:"dialEndpoint"`
		DialProxy       *string   `json:"dialProxy"`
		DialInsecureTLS *bool     `json:"dialInsecureTls"`
		Token           *string   `json:"token"`
		ClearToken      bool      `json:"clearToken"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.DialProxy != nil {
		if _, err := protocol.ValidateProxyURL(*req.DialProxy); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	var normalizedWS string
	if req.DialEndpoint != nil && strings.TrimSpace(*req.DialEndpoint) != "" {
		u, err := protocol.HTTPToWSURL(*req.DialEndpoint, "/ws", false)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid dialEndpoint: "+err.Error())
			return
		}
		normalizedWS = u
	}

	s.mu.Lock()
	wk, exists := s.state.Workers[workerID]
	if !exists {
		s.mu.Unlock()
		writeError(w, http.StatusNotFound, "worker not found")
		return
	}
	nowMs := time.Now().UnixMilli()
	beforeSig := s.workerActiveSignatureLocked(workerID, nowMs)
	connChanged := false
	if req.Name != nil && strings.TrimSpace(*req.Name) != "" {
		wk.Name = strings.TrimSpace(*req.Name)
	}
	if req.Region != nil {
		wk.Region = strings.TrimSpace(*req.Region)
	}
	if req.Tags != nil {
		wk.Tags = protocol.NormalizeTags(*req.Tags)
		s.appendWorkerTagsIfMissingLocked(wk.Tags)
	}
	if req.PublicHost != nil {
		trimmedHost := strings.TrimSpace(*req.PublicHost)
		if trimmedHost != "" {
			wk.PublicHost = trimmedHost
			wk.PublicHostOverride = strings.TrimSpace(wk.ReportedPublicHost) == "" || trimmedHost != strings.TrimSpace(wk.ReportedPublicHost)
		} else {
			wk.PublicHostOverride = false
			if strings.TrimSpace(wk.ReportedPublicHost) != "" {
				wk.PublicHost = strings.TrimSpace(wk.ReportedPublicHost)
			}
		}
	}
	if req.DialEndpoint != nil {
		if normalizedWS == "" && strings.EqualFold(strings.TrimSpace(wk.ConnectionMode), "dial") {
			s.mu.Unlock()
			writeError(w, http.StatusBadRequest, "dialEndpoint cannot be empty for dial worker")
			return
		}
		if normalizedWS != "" && wk.DialEndpoint != normalizedWS {
			wk.DialEndpoint = normalizedWS
			connChanged = true
		}
	}
	if req.DialProxy != nil {
		cleanProxy := strings.TrimSpace(*req.DialProxy)
		if wk.DialProxy != cleanProxy {
			wk.DialProxy = cleanProxy
			connChanged = true
		}
	}
	if req.DialInsecureTLS != nil && wk.DialInsecureTLS != *req.DialInsecureTLS {
		wk.DialInsecureTLS = *req.DialInsecureTLS
		connChanged = true
	}
	if req.ClearToken {
		if wk.Token != "" {
			wk.Token = ""
			connChanged = true
		}
	} else if req.Token != nil && strings.TrimSpace(*req.Token) != "" {
		newTok := strings.TrimSpace(*req.Token)
		if wk.Token != newTok {
			wk.Token = newTok
			connChanged = true
		}
	}
	if s.dirtyWorkers != nil {
		s.dirtyWorkers[workerID] = true
	}
	afterSig := s.workerActiveSignatureLocked(workerID, nowMs)
	if beforeSig != afterSig {
		s.bumpWorkersLocked(map[string]struct{}{workerID: {}}, nowMs)
	}
	s.markDirtyTablesLocked(tableWorkers)
	if !s.persistOrAbortLocked(w, r) {
		return
	}
	inboundsCount := 0
	for _, ib := range s.state.Inbounds {
		if ib.WorkerID == workerID {
			inboundsCount++
		}
	}
	online := s.isWorkerOnlineLocked(workerID)
	wsConn := s.hub != nil && s.hub.hasSession(workerID)
	isDial := strings.EqualFold(strings.TrimSpace(wk.ConnectionMode), "dial")
	cachedDesired, hasCachedDesired := s.getCachedDesiredConfigLocked(workerID)
	cp := sanitizeWorkerResponse(wk, cachedDesired.hash, cachedDesired.renderErr, inboundsCount, online, wsConn, s.workerOnlineUsers[workerID])
	var oldSess *workerSession
	if connChanged && !isDial {
		oldSess = s.closeWorkerSessionLocked(workerID)
	}
	s.mu.Unlock()

	if !hasCachedDesired {
		_, desiredHash, _, renderErr := s.resolveWorkerDesiredConfig(workerID, time.Now())
		var renderErrText string
		if renderErr != nil {
			renderErrText = renderErr.Error()
		}
		cp.ConfigHash = desiredHash
		cp.ConfigSync = resolveWorkerConfigSync(&cp, desiredHash, renderErrText)
	}

	if oldSess != nil {
		oldSess.closeNow()
	}
	if isDial && connChanged {
		s.syncDialWorker(workerID)
	}
	s.publishPanelEvent(panelTopicWorkers)
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "worker": cp})
}

func (s *MasterServer) handleWorkerReconnect(w http.ResponseWriter, r *http.Request, workerID string) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	s.mu.RLock()
	wk, exists := s.state.Workers[workerID]
	isDial := wk != nil && strings.EqualFold(strings.TrimSpace(wk.ConnectionMode), "dial")
	s.mu.RUnlock()
	if !exists {
		writeError(w, http.StatusNotFound, "worker not found")
		return
	}
	if !isDial {
		writeError(w, http.StatusBadRequest, "only dial-mode workers support active reconnect")
		return
	}
	s.triggerDialReconnect(workerID)
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "workerId": workerID})
}

func (s *MasterServer) handleWorkerDelete(w http.ResponseWriter, r *http.Request, workerID string) {
	revokeParam := strings.TrimSpace(r.URL.Query().Get("revoke"))
	wantRevoke := revokeParam == "1" || strings.EqualFold(revokeParam, "true")

	s.mu.Lock()
	wk, exists := s.state.Workers[workerID]
	if !exists {
		s.mu.Unlock()
		writeError(w, http.StatusNotFound, "worker not found")
		return
	}
	isDial := strings.EqualFold(strings.TrimSpace(wk.ConnectionMode), "dial")
	revoked := wantRevoke && !isDial

	deletedInboundIDs := make([]string, 0)
	for id, ib := range s.state.Inbounds {
		if ib.WorkerID == workerID {
			deletedInboundIDs = append(deletedInboundIDs, id)
			delete(s.state.Inbounds, id)
			continue
		}
		if ib.RelayTargetWorkerID == workerID {
			ib.RelayTargetWorkerID = ""
			ib.RelayLandingInboundID = ""
			s.removeRelayRuleLocked(ib.WorkerID, ib.ID)
			s.invalidateWorkerConfigLocked(ib.WorkerID)
		}
	}
	slices.Sort(deletedInboundIDs)
	s.pruneInboundsFromHostsLocked(deletedInboundIDs)
	s.pruneWorkerFromGlobalResourcesLocked(workerID)

	delete(s.state.Workers, workerID)
	delete(s.state.WorkerDefaultOutbound, workerID)
	delete(s.state.Outbounds, workerID)
	delete(s.state.Rules, workerID)
	delete(s.desiredGen, workerID)
	delete(s.desiredConfigs, workerID)
	delete(s.activeSnapshot, workerID)
	s.workerLogBuf.Delete(workerID)
	delete(s.pendingCommands, workerID)
	delete(s.pendingCertSyncDomains, workerID)
	delete(s.workerOnlineUsers, workerID)
	delete(s.workerOnlineUserIPs, workerID)
	delete(s.workerWasOnline, workerID)
	delete(s.state.TrafficHistory, workerID)
	delete(s.state.NetDiagHistory, workerID)
	s.metricsHist.Delete(workerID)
	workerTestPrefix := "worker:" + workerID + ":"
	for k := range s.outboundTests {
		if strings.HasPrefix(k, workerTestPrefix) {
			delete(s.outboundTests, k)
		}
	}
	dialCancel, oldSess := s.hub.stopDial(workerID)
	if revoked {
		if s.state.RevokedWorkers == nil {
			s.state.RevokedWorkers = make(map[string]int64)
		}
		s.state.RevokedWorkers[workerID] = time.Now().UnixMilli()
	}

	workerName := wk.Name
	s.markDirtyTablesLocked(
		tableWorkers | tableInbounds | tableWorkerState |
			tableHosts | tableGlobalOutbounds | tableRoutingProfiles | tableBalancers |
			tableManagedCerts | tableKVConfig | tableTrafficHistory | tableNetDiagHistory,
	)
	if !s.persistOrAbortLocked(w, r) {
		return
	}
	s.mu.Unlock()

	if dialCancel != nil {
		dialCancel()
	}
	if oldSess != nil {
		oldSess.closeNow()
	}

	logging.L(r.Context(), "worker").InfoContext(r.Context(), "worker deleted", "op", "worker.delete", "worker_id", workerID, "name", workerName, "deleted_inbounds", len(deletedInboundIDs), "revoked", revoked)
	writeJSON(w, http.StatusOK, map[string]any{
		"success":              true,
		"workerId":             workerID,
		"workerName":           workerName,
		"revoked":              revoked,
		"deletedInboundIds":    deletedInboundIDs,
		"deletedInboundsCount": len(deletedInboundIDs),
	})
}

func (s *MasterServer) handleWorkerRevoke(w http.ResponseWriter, r *http.Request, workerID string) {
	if r.Method != http.MethodDelete {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	s.mu.Lock()
	if s.state.RevokedWorkers != nil {
		delete(s.state.RevokedWorkers, workerID)
	}
	s.markDirtyTablesLocked(tableKVConfig)
	if !s.persistOrAbortLocked(w, r) {
		return
	}
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"success":  true,
		"workerId": workerID,
		"revoked":  false,
	})
}

func (s *MasterServer) handleWorkerSubroutes(w http.ResponseWriter, r *http.Request) {
	rel := strings.TrimPrefix(r.URL.Path, "/api/v1/workers/")
	parts := strings.Split(strings.Trim(rel, "/"), "/")
	if len(parts) == 1 && parts[0] != "" {
		switch r.Method {
		case http.MethodPut:
			s.handleWorkerUpdate(w, r, parts[0])
		case http.MethodDelete:
			s.handleWorkerDelete(w, r, parts[0])
		default:
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		}
		return
	}
	if len(parts) < 2 || parts[0] == "" {
		writeError(w, http.StatusBadRequest, "invalid worker subroute")
		return
	}
	workerID := parts[0]
	resource := parts[1]
	itemID := ""
	if len(parts) >= 3 {
		itemID = parts[2]
	}

	switch resource {
	case "outbounds":
		s.handleWorkerOutbounds(w, r, workerID, itemID)
	case "routing":
		s.handleWorkerRouting(w, r, workerID, itemID)
	case "command":
		s.handleWorkerCommand(w, r, workerID)
	case "logs":
		s.handleWorkerLogs(w, r, workerID)
	case "config-preview":
		s.handleWorkerConfigPreview(w, r, workerID)
	case "netdiag":
		s.handleWorkerNetDiag(w, r, workerID)
	case "metrics-history":
		s.handleWorkerMetricsHistory(w, r, workerID)
	case "token":
		s.handleWorkerToken(w, r, workerID)
	case "reconnect":
		s.handleWorkerReconnect(w, r, workerID)
	case "revoke":
		s.handleWorkerRevoke(w, r, workerID)
	case "ddns":
		s.handleWorkerDDNS(w, r, workerID, itemID)
	case "certs":
		if itemID == "issue" {
			s.handleWorkerCertIssue(w, r, workerID)
			return
		}
		writeError(w, http.StatusNotFound, "unknown certs action")
	default:
		writeError(w, http.StatusNotFound, "unknown worker resource")
	}
}

func (s *MasterServer) probeRuntimeBins() (coreBin, xrayBin, mihomoBin, dataDir string) {
	s.mu.RLock()
	coreBin = s.probeCoreBin
	dataDir = s.dataDir
	s.mu.RUnlock()
	xrayBin = s.getProbeXrayBin()
	mihomoBin = s.getProbeMihomoBin()
	return coreBin, xrayBin, mihomoBin, dataDir
}

func primaryProbeCoreEngine(cores map[string]probe.CoreInfo) string {
	if c, ok := cores[probe.EngineSingBox]; ok && c.Engine != "" {
		return c.Engine
	}
	if c, ok := cores[probe.EngineXray]; ok && c.Engine != "" {
		return c.Engine
	}
	if c, ok := cores[probe.EngineMihomo]; ok && c.Engine != "" {
		return c.Engine
	}
	return ""
}

func (s *MasterServer) detectProbeCoresCached() map[string]probe.CoreInfo {
	now := time.Now()
	s.probeCoresMu.Lock()
	if s.probeCoresCache != nil && now.Before(s.probeCoresExpiry) {
		cached := s.probeCoresCache
		s.probeCoresMu.Unlock()
		return cached
	}
	s.probeCoresMu.Unlock()

	coreBin, xrayBin, mihomoBin, dataDir := s.probeRuntimeBins()
	detected := probe.DetectAllCores(probe.DetectOptions{
		ExplicitBin:       coreBin,
		ExplicitXrayBin:   xrayBin,
		ExplicitMihomoBin: mihomoBin,
		DataDir:           dataDir,
	})

	s.probeCoresMu.Lock()
	s.probeCoresCache = detected
	s.probeCoresExpiry = time.Now().Add(probeCoresCacheTTL)
	s.probeCoresMu.Unlock()
	return detected
}

func (s *MasterServer) invalidateProbeCoresCache() {
	s.probeCoresMu.Lock()
	s.probeCoresCache = nil
	s.probeCoresExpiry = time.Time{}
	s.probeCoresMu.Unlock()
}

func (s *MasterServer) enqueueWorkerCommand(w http.ResponseWriter, workerID string, cmd protocol.WorkerCommand) {
	s.mu.Lock()
	if _, exists := s.state.Workers[workerID]; !exists {
		s.mu.Unlock()
		writeError(w, http.StatusNotFound, "worker not found")
		return
	}
	queuedCount := s.enqueuePendingCommandLocked(workerID, cmd)
	s.signalWorkerSessionLocked(workerID)
	s.mu.Unlock()

	writeJSON(w, http.StatusOK, map[string]any{
		"success":     true,
		"command":     cmd,
		"queuedCount": queuedCount,
	})
}

func (s *MasterServer) handleWorkerCertIssue(w http.ResponseWriter, r *http.Request, workerID string) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		Domain  string `json:"domain"`
		Email   string `json:"email,omitempty"`
		KeyType string `json:"keyType,omitempty"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	domain := strings.ToLower(strings.TrimSpace(req.Domain))
	if err := certstore.ValidateDomain(domain); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	keyType, err := certstore.NormalizeKeyType(req.KeyType)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	logging.L(r.Context(), "cert").InfoContext(r.Context(), "worker cert issue queued", "op", "cert.issue_http", "worker_id", workerID, "domain", domain, "key_type", keyType)
	s.enqueueWorkerCommand(w, workerID, protocol.WorkerCommand{
		ID:        fmt.Sprintf("cmd-%d", time.Now().UnixNano()),
		Action:    "issue_cert",
		Domain:    domain,
		Email:     strings.TrimSpace(req.Email),
		KeyType:   keyType,
		CreatedAt: time.Now().UTC(),
	})
}

func (s *MasterServer) handleWorkerCommand(w http.ResponseWriter, r *http.Request, workerID string) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		Action         string `json:"action"`
		ProxyPrefix    string `json:"proxyPrefix,omitempty"`
		UseMasterProxy bool   `json:"useMasterProxy,omitempty"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	action := strings.TrimSpace(req.Action)
	switch action {
	case "restart_xray", "upgrade_xray", "restart_singbox", "upgrade_singbox", "upgrade_worker", "update_geodata", "run_netdiag", "retry_config_sync":
	default:
		writeError(w, http.StatusBadRequest, "unsupported command action")
		return
	}

	if action == "retry_config_sync" {
		s.mu.RLock()
		var appliedHash string
		if wk := s.state.Workers[workerID]; wk != nil {
			appliedHash = strings.TrimSpace(wk.AppliedHash)
		}
		s.mu.RUnlock()
		if sess := s.hub.getSession(workerID); sess != nil {
			sess.setLastRenderFailedGen(0)
			if sess.getLastSentHash() != appliedHash {
				sess.setLastSentHash(appliedHash)
			}
		}
	}

	var cmdPayload string
	if action == "run_netdiag" {
		s.mu.RLock()
		targets, _ := s.effectiveNetDiagTargetsLocked()
		s.mu.RUnlock()
		if raw, err := json.Marshal(protocol.NetDiagConfig{Targets: targets}); err == nil {
			cmdPayload = string(raw)
		}
	}

	s.enqueueWorkerCommand(w, workerID, protocol.WorkerCommand{
		ID:             fmt.Sprintf("cmd-%d", time.Now().UnixNano()),
		Action:         action,
		ProxyPrefix:    strings.TrimSpace(req.ProxyPrefix),
		UseMasterProxy: req.UseMasterProxy,
		Payload:        cmdPayload,
		CreatedAt:      time.Now().UTC(),
	})
}

func (s *MasterServer) processWorkerCommandResult(workerID string, res protocol.CommandResult) {
	var waiter chan protocol.CommandResult
	s.mu.Lock()
	if wk := s.state.Workers[workerID]; wk != nil {
		wk.LastSeen = time.Now()
		resCopy := res
		wk.LastCommandResult = &resCopy
		s.dirtyWorkers[workerID] = true
		if res.OK {
			logging.Module("worker").Info("worker command completed", "op", "worker.command_result", "worker_id", workerID, "action", res.Action, "cmd_id", res.ID, "ok", res.OK, "message", res.Message)
		} else {
			logging.Module("worker").Warn("worker command failed", "op", "worker.command_result", "worker_id", workerID, "action", res.Action, "cmd_id", res.ID, "ok", res.OK, "message", res.Message)
		}
	}
	if s.cmdWaiters != nil && res.ID != "" {
		waiter = s.cmdWaiters[res.ID]
		delete(s.cmdWaiters, res.ID)
	}
	s.mu.Unlock()
	if waiter != nil {
		select {
		case waiter <- res:
		default:
		}
	}
	s.publishPanelEvent(panelTopicWorkers)
}

func (s *MasterServer) processWorkerLogsUpload(req *protocol.WorkerLogsUploadRequest) error {
	if req == nil {
		return fmt.Errorf("request is required")
	}
	reqID := strings.TrimSpace(req.ID)
	if reqID == "" {
		return fmt.Errorf("worker id is required")
	}

	s.mu.RLock()
	_, exists := s.state.Workers[reqID]
	s.mu.RUnlock()
	if !exists {
		return fmt.Errorf("worker not found")
	}
	s.workerLogBuf.Store(reqID, req.Lines, time.Now().UTC())
	return nil
}

func (s *MasterServer) handleWorkerLogs(w http.ResponseWriter, r *http.Request, workerID string) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	q := r.URL.Query()
	forceRefresh := q.Get("refresh") == "1" || strings.EqualFold(q.Get("refresh"), "true")
	now := time.Now().UTC()

	s.mu.RLock()
	_, exists := s.state.Workers[workerID]
	isOnline := exists && s.isWorkerOnlineLocked(workerID)
	s.mu.RUnlock()
	if !exists {
		writeError(w, http.StatusNotFound, "worker not found")
		return
	}

	waitCh, needWait := s.workerLogBuf.MarkWantedAndMaybeWait(workerID, now, isOnline, forceRefresh)
	if needWait {
		if sess := s.hub.getSession(workerID); sess != nil {
			sess.requestLogs(maxWorkerLogLines)
		}
	}

	if waitCh != nil {
		timer := time.NewTimer(workerLogOnDemandWait)
		select {
		case <-waitCh:
			timer.Stop()
		case <-timer.C:
			s.workerLogBuf.RemoveWaiter(workerID, waitCh)
		case <-r.Context().Done():
			timer.Stop()
			s.workerLogBuf.RemoveWaiter(workerID, waitCh)
			return
		}
	}

	s.mu.RLock()
	wk, exists := s.state.Workers[workerID]
	if !exists {
		s.mu.RUnlock()
		writeError(w, http.StatusNotFound, "worker not found")
		return
	}
	lastSeen := wk.LastSeen
	coresSnap := protocol.CloneCores(wk.Cores)
	lastError := wk.LastError
	lastCmd := wk.LastCommandResult
	s.mu.RUnlock()

	lines, updatedAt := s.workerLogBuf.Snapshot(workerID)
	var logsUpdatedAt *time.Time
	if !updatedAt.IsZero() {
		tCopy := updatedAt
		logsUpdatedAt = &tCopy
	}

	resp := map[string]any{
		"success":           true,
		"workerId":          workerID,
		"lines":             lines,
		"lineCount":         len(lines),
		"onDemandRequested": needWait,
		"lastSeen":          lastSeen,
		"cores":             coresSnap,
		"lastError":         lastError,
		"lastCommandResult": lastCmd,
	}
	if logsUpdatedAt != nil {
		resp["logsUpdatedAt"] = logsUpdatedAt
	}
	writeJSON(w, http.StatusOK, resp)
}

// SnapshotWorkerDiagnostics returns redacted worker summaries and cached logs for diagnostic bundles.
func (s *MasterServer) SnapshotWorkerDiagnostics() []WorkerDiagnosticSnapshot {
	s.resolveMissingDesiredConfigs(time.Now())

	s.mu.RLock()
	defer s.mu.RUnlock()

	out := make([]WorkerDiagnosticSnapshot, 0, len(s.state.Workers))
	for _, wk := range s.state.Workers {
		if wk == nil {
			continue
		}
		logsCopy, updatedAt := s.workerLogBuf.Snapshot(wk.ID)
		var logsUpdatedAt *time.Time
		if !updatedAt.IsZero() {
			tCopy := updatedAt
			logsUpdatedAt = &tCopy
		}

		var cmdCopy *protocol.CommandResult
		if wk.LastCommandResult != nil {
			c := *wk.LastCommandResult
			c.Message = logging.ScrubText(c.Message, false, 500)
			cmdCopy = &c
		}
		var metricsCopy *protocol.HostMetrics
		if wk.Metrics != nil {
			m := *wk.Metrics
			metricsCopy = &m
		}
		desired, _ := s.getCachedDesiredConfigLocked(wk.ID)
		syncCopy := resolveWorkerConfigSync(wk, desired.hash, desired.renderErr)
		if syncCopy != nil && syncCopy.Error != "" {
			syncCopy.Error = logging.ScrubText(syncCopy.Error, false, 500)
		}
		out = append(out, WorkerDiagnosticSnapshot{
			ID:                wk.ID,
			Name:              wk.Name,
			Region:            wk.Region,
			OS:                wk.OS,
			OSDistro:          wk.OSDistro,
			Arch:              wk.Arch,
			Version:           wk.Version,
			Online:            s.isWorkerOnlineLocked(wk.ID),
			LastSeen:          wk.LastSeen,
			ConfigHash:        desired.hash,
			AppliedHash:       wk.AppliedHash,
			ConfigSync:        syncCopy,
			Cores:             protocol.CloneCores(wk.Cores),
			DryRun:            wk.DryRun,
			LastError:         logging.ScrubText(wk.LastError, false, 500),
			LastCommandResult: cmdCopy,
			Metrics:           metricsCopy,
			LogsUpdatedAt:     logsUpdatedAt,
			Logs:              logsCopy,
		})
	}
	slices.SortFunc(out, func(a, b WorkerDiagnosticSnapshot) int {
		return cmp.Compare(a.ID, b.ID)
	})
	return out
}
