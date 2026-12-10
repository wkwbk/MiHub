package agent

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/certmgr"
	"github.com/wkwbk/MiHub/internal/agent/cores"
	"github.com/wkwbk/MiHub/internal/agent/probe"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/agent/xraycfg"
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
	ID                string                  `json:"id"`
	Name              string                  `json:"name"`
	Region            string                  `json:"region,omitempty"`
	OS                string                  `json:"os"`
	Arch              string                  `json:"arch"`
	Version           string                  `json:"version"`
	Online            bool                    `json:"online"`
	LastSeen          time.Time               `json:"lastSeen"`
	ConfigVersion     int64                   `json:"configVersion"`
	AppliedVersion    int64                   `json:"appliedVersion"`
	XrayInstalled     bool                    `json:"xrayInstalled"`
	XrayRunning       bool                    `json:"xrayRunning"`
	XrayVersion       string                  `json:"xrayVersion,omitempty"`
	SingboxInstalled  bool                    `json:"singboxInstalled"`
	SingboxRunning    bool                    `json:"singboxRunning"`
	SingboxVersion    string                  `json:"singboxVersion,omitempty"`
	DryRun            bool                    `json:"dryRun"`
	LastError         string                  `json:"lastError,omitempty"`
	LastCommandResult *protocol.CommandResult `json:"lastCommandResult,omitempty"`
	Metrics           *protocol.HostMetrics   `json:"metrics,omitempty"`
	LogsUpdatedAt     *time.Time              `json:"logsUpdatedAt,omitempty"`
	Logs              []string                `json:"-"`
}

func (s *MasterServer) handleHealth(w http.ResponseWriter, _ *http.Request) {
	s.mu.RLock()
	totalWorkers := len(s.state.Workers)
	onlineWorkers := 0
	now := time.Now()
	for _, wk := range s.state.Workers {
		if s.isWorkerOnlineLocked(wk.ID, wk, now) {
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

func sanitizeWorkerResponse(wk *protocol.WorkerInfo, configVer int64, inboundsCount int, online bool, wsConnected bool, onlineUsers map[string]int) protocol.WorkerInfo {
	cp := *wk
	cp.HasToken = strings.TrimSpace(wk.Token) != ""
	cp.Token = ""
	if strings.TrimSpace(cp.ConnectionMode) == "" {
		cp.ConnectionMode = "pull"
	}
	cp.Online = online
	cp.WSConnected = wsConnected
	cp.ConfigVersion = configVer
	cp.InboundsCount = inboundsCount
	cp.Cores = map[string]protocol.CoreRuntimeStatus{
		cores.CoreXray: {
			Installed: cp.XrayInstalled,
			Running:   cp.XrayRunning,
			Version:   cp.XrayVersion,
		},
		cores.CoreSingbox: {
			Installed: cp.SingboxInstalled,
			Running:   cp.SingboxRunning,
			Version:   cp.SingboxVersion,
		},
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

func normalizeWorkerGroups(groups []string) []string {
	if len(groups) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(groups))
	out := make([]string, 0, len(groups))
	for _, g := range groups {
		trimmed := strings.TrimSpace(g)
		if trimmed == "" {
			continue
		}
		if _, ok := seen[trimmed]; ok {
			continue
		}
		seen[trimmed] = struct{}{}
		out = append(out, trimmed)
	}
	return out
}

func (s *MasterServer) effectiveWorkerGroupsLocked() []string {
	out := normalizeWorkerGroups(s.state.WorkerGroups)
	seen := make(map[string]struct{}, len(out))
	for _, g := range out {
		seen[g] = struct{}{}
	}
	var extra []string
	for _, wk := range s.state.Workers {
		if wk == nil {
			continue
		}
		g := strings.TrimSpace(wk.Group)
		if g == "" {
			continue
		}
		if _, ok := seen[g]; ok {
			continue
		}
		seen[g] = struct{}{}
		extra = append(extra, g)
	}
	if len(extra) > 0 {
		sort.Strings(extra)
		out = append(out, extra...)
	}
	if out == nil {
		return []string{}
	}
	return out
}

func (s *MasterServer) snapshotWorkerGroups() []string {
	s.mu.RLock()
	groups := s.effectiveWorkerGroupsLocked()
	s.mu.RUnlock()
	return groups
}

func (s *MasterServer) appendWorkerGroupIfMissingLocked(group string) {
	g := strings.TrimSpace(group)
	if g == "" {
		return
	}
	for _, existing := range s.state.WorkerGroups {
		if strings.TrimSpace(existing) == g {
			return
		}
	}
	s.state.WorkerGroups = append(s.state.WorkerGroups, g)
}

func (s *MasterServer) handleWorkers(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		list, _, _ := s.buildWorkersSnapshot()
		groups := s.snapshotWorkerGroups()
		writeJSON(w, http.StatusOK, map[string]any{"success": true, "workers": list, "groups": groups})

	case http.MethodPost:
		s.handleWorkerCreateDial(w, r)

	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *MasterServer) handleWorkerGroups(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]any{
			"success": true,
			"groups":  s.snapshotWorkerGroups(),
		})

	case http.MethodPut:
		var req struct {
			Groups      []string          `json:"groups"`
			Assignments map[string]string `json:"assignments,omitempty"`
		}
		if !decodeJSON(w, r, &req) {
			return
		}
		normalized := normalizeWorkerGroups(req.Groups)
		if normalized == nil {
			normalized = []string{}
		}
		allowed := make(map[string]struct{}, len(normalized))
		for _, g := range normalized {
			allowed[g] = struct{}{}
		}

		s.mu.Lock()
		s.state.WorkerGroups = normalized
		if s.dirtyWorkers == nil {
			s.dirtyWorkers = make(map[string]bool)
		}
		for wid, g := range req.Assignments {
			wk := s.state.Workers[wid]
			if wk == nil {
				continue
			}
			nextGroup := strings.TrimSpace(g)
			if _, ok := allowed[nextGroup]; !ok {
				nextGroup = ""
			}
			if wk.Group != nextGroup {
				wk.Group = nextGroup
				s.dirtyWorkers[wid] = true
			}
		}
		for wid, wk := range s.state.Workers {
			if wk == nil {
				continue
			}
			trimmed := strings.TrimSpace(wk.Group)
			if trimmed == "" {
				if wk.Group != "" {
					wk.Group = ""
					s.dirtyWorkers[wid] = true
				}
				continue
			}
			if _, ok := allowed[trimmed]; !ok {
				wk.Group = ""
				s.dirtyWorkers[wid] = true
			} else if wk.Group != trimmed {
				wk.Group = trimmed
				s.dirtyWorkers[wid] = true
			}
		}
		if !s.persistOrAbortLocked(w, r) {
			return
		}
		s.mu.Unlock()

		s.publishPanelEvent(panelTopicWorkers)
		list, _, _ := s.buildWorkersSnapshot()
		writeJSON(w, http.StatusOK, map[string]any{
			"success": true,
			"groups":  normalized,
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

	s.mu.Lock()
	if _, exists := s.state.Workers[workerID]; exists {
		s.mu.Unlock()
		writeError(w, http.StatusConflict, fmt.Sprintf("worker %q already exists", workerID))
		return
	}
	group := strings.TrimSpace(req.Group)
	wk := &protocol.WorkerInfo{
		ID:                 workerID,
		Name:               name,
		Region:             region,
		Group:              group,
		PublicHost:         publicHost,
		ReportedPublicHost: publicHost,
		ConnectionMode:     "dial",
		DialEndpoint:       normalizedWS,
		DialProxy:          strings.TrimSpace(req.DialProxy),
		DialInsecureTLS:    req.DialInsecureTLS,
		Token:              strings.TrimSpace(req.Token),
	}
	if s.state.RevokedWorkers != nil {
		delete(s.state.RevokedWorkers, workerID)
	}
	s.state.Workers[workerID] = wk
	s.appendWorkerGroupIfMissingLocked(group)
	s.enqueueAutoSyncCertsForWorkerLocked(workerID, nil)
	if s.state.Versions[workerID] == 0 {
		s.state.Versions[workerID] = 1
	}
	ver := s.state.Versions[workerID]
	s.activeSnapshot[workerID] = s.workerActiveSignatureLocked(workerID, time.Now().UnixMilli())
	if !s.persistOrAbortLocked(w, r) {
		return
	}
	cp := sanitizeWorkerResponse(wk, ver, 0, false, false, nil)
	s.mu.Unlock()

	s.syncDialWorker(workerID)
	log.Printf("[master] created dial worker %s (%s -> %s)", workerID, name, normalizedWS)
	writeJSON(w, http.StatusCreated, map[string]any{"success": true, "worker": cp})
}

func (s *MasterServer) handleWorkerUpdate(w http.ResponseWriter, r *http.Request, workerID string) {
	var req struct {
		Name            *string `json:"name"`
		Region          *string `json:"region"`
		Group           *string `json:"group"`
		PublicHost      *string `json:"publicHost"`
		DialEndpoint    *string `json:"dialEndpoint"`
		DialProxy       *string `json:"dialProxy"`
		DialInsecureTLS *bool   `json:"dialInsecureTls"`
		Token           *string `json:"token"`
		ClearToken      bool    `json:"clearToken"`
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
	connChanged := false
	if req.Name != nil && strings.TrimSpace(*req.Name) != "" {
		wk.Name = strings.TrimSpace(*req.Name)
	}
	if req.Region != nil {
		wk.Region = strings.TrimSpace(*req.Region)
	}
	if req.Group != nil {
		wk.Group = strings.TrimSpace(*req.Group)
		s.appendWorkerGroupIfMissingLocked(wk.Group)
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
	if !s.persistOrAbortLocked(w, r) {
		return
	}
	inboundsCount := 0
	for _, ib := range s.state.Inbounds {
		if ib.WorkerID == workerID {
			inboundsCount++
		}
	}
	now := time.Now()
	online := s.isWorkerOnlineLocked(workerID, wk, now)
	wsConn := s.sessions != nil && s.sessions[workerID] != nil
	isDial := strings.EqualFold(strings.TrimSpace(wk.ConnectionMode), "dial")
	cp := sanitizeWorkerResponse(wk, s.state.Versions[workerID], inboundsCount, online, wsConn, s.workerOnlineUsers[workerID])
	var oldSess *workerSession
	if connChanged && !isDial {
		oldSess = s.closeWorkerSessionLocked(workerID)
	}
	s.mu.Unlock()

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
			s.state.Versions[ib.WorkerID]++
		}
	}
	sort.Strings(deletedInboundIDs)
	s.pruneInboundsFromUsersLocked(deletedInboundIDs)
	s.pruneInboundsFromHostsLocked(deletedInboundIDs)
	s.pruneWorkerFromGlobalResourcesLocked(workerID)

	delete(s.state.Workers, workerID)
	delete(s.state.Outbounds, workerID)
	delete(s.state.Rules, workerID)
	delete(s.state.Versions, workerID)
	delete(s.activeSnapshot, workerID)
	delete(s.workerLogs, workerID)
	delete(s.workerLogsUpdatedAt, workerID)
	delete(s.workerLogsWantedUntil, workerID)
	for _, ch := range s.workerLogsWaiters[workerID] {
		close(ch)
	}
	delete(s.workerLogsWaiters, workerID)
	delete(s.pendingCommands, workerID)
	delete(s.pendingCertSyncDomains, workerID)
	delete(s.workerOnlineUsers, workerID)
	delete(s.workerOnlineUserIPs, workerID)
	delete(s.workerWasOnline, workerID)
	delete(s.workerEverWS, workerID)
	delete(s.state.TrafficHistory, workerID)
	delete(s.state.NetDiagHistory, workerID)
	delete(s.metricsHistory, workerID)
	workerTestPrefix := "worker:" + workerID + ":"
	for k := range s.outboundTests {
		if strings.HasPrefix(k, workerTestPrefix) {
			delete(s.outboundTests, k)
		}
	}
	dialCancel := s.dialCancels[workerID]
	delete(s.dialCancels, workerID)
	delete(s.dialWake, workerID)
	oldSess := s.closeWorkerSessionLocked(workerID)
	if revoked {
		if s.state.RevokedWorkers == nil {
			s.state.RevokedWorkers = make(map[string]int64)
		}
		s.state.RevokedWorkers[workerID] = time.Now().UnixMilli()
	}

	workerName := wk.Name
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

	log.Printf("[master] deleted worker %s (%s) and %d inbound(s) (revoked=%v)", workerID, workerName, len(deletedInboundIDs), revoked)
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

func (s *MasterServer) detectProbeCoresCached() map[string]probe.CoreInfo {
	now := time.Now()
	s.probeCoresMu.Lock()
	if s.probeCoresCache != nil && now.Before(s.probeCoresExpiry) {
		cached := s.probeCoresCache
		s.probeCoresMu.Unlock()
		return cached
	}
	s.probeCoresMu.Unlock()

	s.mu.RLock()
	coreBin := s.probeCoreBin
	xrayBin := s.probeXrayBin
	dataDir := s.dataDir
	s.mu.RUnlock()

	detected := probe.DetectAllCores(probe.DetectOptions{
		ExplicitBin:     coreBin,
		ExplicitXrayBin: xrayBin,
		DataDir:         dataDir,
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
		Domain string `json:"domain"`
		Email  string `json:"email,omitempty"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	domain := strings.ToLower(strings.TrimSpace(req.Domain))
	if err := certmgr.ValidateDomain(domain); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	log.Printf("[master] queued issue_cert (%s) for worker %s", domain, workerID)
	s.enqueueWorkerCommand(w, workerID, protocol.WorkerCommand{
		ID:        fmt.Sprintf("cmd-%d", time.Now().UnixNano()),
		Action:    "issue_cert",
		Domain:    domain,
		Email:     strings.TrimSpace(req.Email),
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
	case "restart_xray", "upgrade_xray", "restart_singbox", "upgrade_singbox", "upgrade_worker", "update_geodata", "run_netdiag":
	default:
		writeError(w, http.StatusBadRequest, "unsupported command action")
		return
	}

	s.enqueueWorkerCommand(w, workerID, protocol.WorkerCommand{
		ID:             fmt.Sprintf("cmd-%d", time.Now().UnixNano()),
		Action:         action,
		ProxyPrefix:    strings.TrimSpace(req.ProxyPrefix),
		UseMasterProxy: req.UseMasterProxy,
		CreatedAt:      time.Now().UTC(),
	})
}

func (s *MasterServer) storeWorkerLogsLocked(workerID string, rawLines []string, now time.Time) int {
	if s.workerLogs == nil {
		s.workerLogs = make(map[string][]string)
	}
	if s.workerLogsUpdatedAt == nil {
		s.workerLogsUpdatedAt = make(map[string]time.Time)
	}
	start := 0
	if len(rawLines) > maxWorkerLogLines {
		start = len(rawLines) - maxWorkerLogLines
	}
	lines := make([]string, 0, len(rawLines[start:]))
	for _, line := range rawLines[start:] {
		cleaned := logging.ScrubText(line, false, 2000)
		if strings.TrimSpace(cleaned) != "" {
			lines = append(lines, cleaned)
		}
	}
	s.workerLogs[workerID] = lines
	s.workerLogsUpdatedAt[workerID] = now
	if waiters := s.workerLogsWaiters[workerID]; len(waiters) > 0 {
		for _, ch := range waiters {
			close(ch)
		}
		delete(s.workerLogsWaiters, workerID)
	}
	return len(lines)
}

func (s *MasterServer) removeWorkerLogWaiter(workerID string, target chan struct{}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := s.workerLogsWaiters[workerID]
	for i, ch := range list {
		if ch == target {
			s.workerLogsWaiters[workerID] = append(list[:i], list[i+1:]...)
			break
		}
	}
	if len(s.workerLogsWaiters[workerID]) == 0 {
		delete(s.workerLogsWaiters, workerID)
	}
}

func (s *MasterServer) processWorkerLogsUpload(req *protocol.WorkerLogsUploadRequest) error {
	if req == nil {
		return fmt.Errorf("request is required")
	}
	reqID := strings.TrimSpace(req.ID)
	if reqID == "" {
		return fmt.Errorf("worker id is required")
	}

	s.mu.Lock()
	if _, exists := s.state.Workers[reqID]; !exists {
		s.mu.Unlock()
		return fmt.Errorf("worker not found")
	}
	s.storeWorkerLogsLocked(reqID, req.Lines, time.Now().UTC())
	s.mu.Unlock()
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

	s.mu.Lock()
	wk, exists := s.state.Workers[workerID]
	if !exists {
		s.mu.Unlock()
		writeError(w, http.StatusNotFound, "worker not found")
		return
	}
	if s.workerLogsWantedUntil == nil {
		s.workerLogsWantedUntil = make(map[string]time.Time)
	}
	s.workerLogsWantedUntil[workerID] = now.Add(workerLogDemandWindow)

	isOnline := s.isWorkerOnlineLocked(workerID, wk, now)
	updatedAt := s.workerLogsUpdatedAt[workerID]
	needWait := isOnline && (forceRefresh || len(s.workerLogs[workerID]) == 0 || updatedAt.IsZero() || now.Sub(updatedAt) > workerLogFreshThreshold)
	var waitCh chan struct{}
	if needWait {
		if s.workerLogsWaiters == nil {
			s.workerLogsWaiters = make(map[string][]chan struct{})
		}
		waitCh = make(chan struct{})
		s.workerLogsWaiters[workerID] = append(s.workerLogsWaiters[workerID], waitCh)
		if sess := s.sessions[workerID]; sess != nil {
			sess.requestLogs(maxWorkerLogLines)
		}
	}
	s.mu.Unlock()

	if waitCh != nil {
		timer := time.NewTimer(workerLogOnDemandWait)
		select {
		case <-waitCh:
			timer.Stop()
		case <-timer.C:
			s.removeWorkerLogWaiter(workerID, waitCh)
		case <-r.Context().Done():
			timer.Stop()
			s.removeWorkerLogWaiter(workerID, waitCh)
			return
		}
	}

	s.mu.RLock()
	wk, exists = s.state.Workers[workerID]
	if !exists {
		s.mu.RUnlock()
		writeError(w, http.StatusNotFound, "worker not found")
		return
	}
	rawLines := s.workerLogs[workerID]
	lines := make([]string, len(rawLines))
	copy(lines, rawLines)
	var logsUpdatedAt *time.Time
	if ts := s.workerLogsUpdatedAt[workerID]; !ts.IsZero() {
		tCopy := ts
		logsUpdatedAt = &tCopy
	}
	lastSeen := wk.LastSeen
	xrayRunning := wk.XrayRunning
	xrayVersion := wk.XrayVersion
	singboxRunning := wk.SingboxRunning
	singboxVersion := wk.SingboxVersion
	lastError := wk.LastError
	lastCmd := wk.LastCommandResult
	s.mu.RUnlock()

	resp := map[string]any{
		"success":           true,
		"workerId":          workerID,
		"lines":             lines,
		"lineCount":         len(lines),
		"onDemandRequested": needWait,
		"lastSeen":          lastSeen,
		"xrayRunning":       xrayRunning,
		"xrayVersion":       xrayVersion,
		"singboxRunning":    singboxRunning,
		"singboxVersion":    singboxVersion,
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
	s.mu.RLock()
	defer s.mu.RUnlock()

	now := time.Now().UTC()
	out := make([]WorkerDiagnosticSnapshot, 0, len(s.state.Workers))
	for _, wk := range s.state.Workers {
		if wk == nil {
			continue
		}
		var logsUpdatedAt *time.Time
		if ts := s.workerLogsUpdatedAt[wk.ID]; !ts.IsZero() {
			tCopy := ts
			logsUpdatedAt = &tCopy
		}
		rawLines := s.workerLogs[wk.ID]
		logsCopy := make([]string, len(rawLines))
		copy(logsCopy, rawLines)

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
		out = append(out, WorkerDiagnosticSnapshot{
			ID:                wk.ID,
			Name:              wk.Name,
			Region:            wk.Region,
			OS:                wk.OS,
			Arch:              wk.Arch,
			Version:           wk.Version,
			Online:            s.isWorkerOnlineLocked(wk.ID, wk, now),
			LastSeen:          wk.LastSeen,
			ConfigVersion:     wk.ConfigVersion,
			AppliedVersion:    wk.AppliedVersion,
			XrayInstalled:     wk.XrayInstalled,
			XrayRunning:       wk.XrayRunning,
			XrayVersion:       wk.XrayVersion,
			SingboxInstalled:  wk.SingboxInstalled,
			SingboxRunning:    wk.SingboxRunning,
			SingboxVersion:    wk.SingboxVersion,
			DryRun:            wk.DryRun,
			LastError:         logging.ScrubText(wk.LastError, false, 500),
			LastCommandResult: cmdCopy,
			Metrics:           metricsCopy,
			LogsUpdatedAt:     logsUpdatedAt,
			Logs:              logsCopy,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].ID < out[j].ID
	})
	return out
}

func (s *MasterServer) handleWorkerConfigPreview(w http.ResponseWriter, r *http.Request, workerID string) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	s.mu.Lock()
	wk, exists := s.state.Workers[workerID]
	if !exists {
		s.mu.Unlock()
		writeError(w, http.StatusNotFound, "worker not found")
		return
	}
	now := time.Now()
	inbounds := make([]protocol.InboundSpec, 0)
	for _, ib := range s.state.Inbounds {
		if ib.WorkerID == workerID {
			inbounds = append(inbounds, s.materializeInboundLocked(ib, now))
		}
	}
	sort.Slice(inbounds, func(i, j int) bool { return inbounds[i].Port < inbounds[j].Port })
	outbounds := s.compileWorkerOutboundsLocked(workerID)
	balancers := s.compileWorkerBalancersLocked(workerID, outbounds)
	rules := s.compileWorkerRoutingRulesLocked(workerID, outbounds, balancers)
	var obsCopy *protocol.ObservatoryConfig
	if s.state.Observatory != nil {
		c := *s.state.Observatory
		obsCopy = &c
	}
	ver := s.state.Versions[workerID]
	workerName := wk.Name
	s.mu.Unlock()

	effectiveInbounds, _ := planWorkerSniMux(inbounds)
	renderCtx := cores.RenderContext{
		Inbounds:    effectiveInbounds,
		Outbounds:   outbounds,
		Rules:       rules,
		Balancers:   balancers,
		Observatory: obsCopy,
		NowMs:       now.UnixMilli(),
	}
	coreConfigs := make(map[string]string)
	for _, drv := range cores.List() {
		rendered, err := drv.RenderConfig(renderCtx)
		if err != nil {
			writeInternalError(w, http.StatusInternalServerError, "workers.render_"+drv.ID(), err, "failed to render "+drv.ID()+" config")
			return
		}
		if rendered != "" {
			coreConfigs[drv.ID()] = rendered
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"success":       true,
		"workerId":      workerID,
		"workerName":    workerName,
		"configVersion": ver,
		"xrayConfig":    coreConfigs[cores.CoreXray],
		"singboxConfig": coreConfigs[cores.CoreSingbox],
		"coreConfigs":   coreConfigs,
	})
}

func (s *MasterServer) handleWorkerOutbounds(w http.ResponseWriter, r *http.Request, workerID, outboundID string) {
	switch r.Method {
	case http.MethodGet:
		s.mu.Lock()
		if _, exists := s.state.Workers[workerID]; !exists {
			s.mu.Unlock()
			writeError(w, http.StatusNotFound, "worker not found")
			return
		}
		_ = s.ensureDefaultOutboundsLocked(workerID)
		compiled := s.compileWorkerOutboundsLocked(workerID)
		for i := range compiled {
			if cached, ok := s.outboundTests["worker:"+workerID+":"+compiled[i].Tag]; ok {
				tCopy := cached
				compiled[i].LastTest = &tCopy
			} else if compiled[i].ID != "" {
				if cached, ok := s.outboundTests["global:"+compiled[i].ID]; ok {
					tCopy := cached
					compiled[i].LastTest = &tCopy
				}
			}
		}
		s.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"success": true, "outbounds": compiled})

	case http.MethodPost:
		if outboundID == "test" {
			var req struct {
				Tags      []string `json:"tags"`
				TimeoutMs int      `json:"timeoutMs"`
				TestURL   string   `json:"testUrl"`
			}
			_ = decodeOptionalJSON(r, &req)
			filterSet := make(map[string]bool, len(req.Tags))
			for _, t := range req.Tags {
				if clean := strings.TrimSpace(t); clean != "" {
					filterSet[clean] = true
				}
			}

			s.mu.Lock()
			if _, exists := s.state.Workers[workerID]; !exists {
				s.mu.Unlock()
				writeError(w, http.StatusNotFound, "worker not found")
				return
			}
			_ = s.ensureDefaultOutboundsLocked(workerID)
			compiled := s.compileWorkerOutboundsLocked(workerID)
			s.mu.Unlock()

			targets := make([]protocol.OutboundSpec, 0, len(compiled))
			for _, ob := range compiled {
				if len(filterSet) > 0 && !filterSet[ob.Tag] && !filterSet[ob.ID] {
					continue
				}
				targets = append(targets, ob)
			}
			cores := probe.DetectAllCores(probe.DetectOptions{
				ExplicitBin:     s.probeCoreBin,
				ExplicitXrayBin: s.probeXrayBin,
				DataDir:         s.dataDir,
			})
			core := cores[probe.EngineSingBox]
			if core.Engine == "" {
				core = cores[probe.EngineXray]
			}
			results := probe.TestOutbounds(r.Context(), s.probeCoreBin, targets, probe.Options{
				CoreBin: s.probeCoreBin,
				XrayBin: s.probeXrayBin,
				DataDir: s.dataDir,
				TestURL: req.TestURL,
				Timeout: time.Duration(req.TimeoutMs) * time.Millisecond,
			})

			s.mu.Lock()
			if s.outboundTests == nil {
				s.outboundTests = make(map[string]protocol.OutboundTestResult)
			}
			for _, res := range results {
				s.outboundTests["worker:"+workerID+":"+res.Tag] = res
			}
			s.mu.Unlock()

			writeJSON(w, http.StatusOK, map[string]any{
				"success":   true,
				"probeCore": core.Engine,
				"results":   results,
			})
			return
		}
		var req struct {
			Tag            string                   `json:"tag"`
			Remark         string                   `json:"remark"`
			Protocol       string                   `json:"protocol"`
			IsDefault      bool                     `json:"isDefault"`
			DomainStrategy string                   `json:"domainStrategy"`
			SourceURI      string                   `json:"sourceUri"`
			Settings       map[string]any           `json:"settings"`
			StreamSettings *protocol.StreamSettings `json:"streamSettings"`
			SecretKey      string                   `json:"secretKey"`
			LocalAddress   string                   `json:"localAddress"`
			PeerPublicKey  string                   `json:"peerPublicKey"`
			Endpoint       string                   `json:"endpoint"`
			Reserved       []int                    `json:"reserved"`
			MTU            int                      `json:"mtu"`
		}
		if !decodeJSON(w, r, &req) {
			return
		}

		domainStrategy, err := xraycfg.NormalizeOutboundIPStrategy(req.DomainStrategy)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}

		var ob protocol.OutboundSpec
		if strings.TrimSpace(req.SourceURI) != "" {
			imported, err := xraycfg.ImportOutboundFromURI(req.SourceURI, req.Tag, req.Remark)
			if err != nil {
				writeError(w, http.StatusBadRequest, err.Error())
				return
			}
			ob = *imported
			ob.IsDefault = req.IsDefault
			ob.DomainStrategy = domainStrategy
		} else {
			proto := strings.ToLower(strings.TrimSpace(req.Protocol))
			if proto == "" {
				writeError(w, http.StatusBadRequest, "protocol or sourceUri is required")
				return
			}
			tag := strings.TrimSpace(req.Tag)
			if proto == "wireguard" && len(req.Settings) == 0 {
				ob = xraycfg.BuildWireGuardOutbound(tag, req.Remark, req.SecretKey, req.LocalAddress, req.PeerPublicKey, req.Endpoint, req.Reserved, req.MTU)
				ob.IsDefault = req.IsDefault
				ob.DomainStrategy = domainStrategy
			} else {
				rawID, _ := xraycfg.GenerateUUIDv4()
				if tag == "" {
					tag = proto + "-" + rawID[:4]
				}
				ob = protocol.OutboundSpec{
					ID:             "ob-" + rawID[:8],
					Tag:            tag,
					Remark:         strings.TrimSpace(req.Remark),
					Protocol:       proto,
					IsDefault:      req.IsDefault,
					DomainStrategy: domainStrategy,
					Settings:       req.Settings,
					StreamSettings: req.StreamSettings,
					CreatedAt:      time.Now().UTC().Format(time.RFC3339),
				}
			}
		}

		s.mu.Lock()
		if _, exists := s.state.Workers[workerID]; !exists {
			s.mu.Unlock()
			writeError(w, http.StatusNotFound, "worker not found")
			return
		}
		list := s.ensureDefaultOutboundsLocked(workerID)
		for _, existing := range list {
			if existing.Tag == ob.Tag {
				s.mu.Unlock()
				writeError(w, http.StatusConflict, fmt.Sprintf("outbound tag %q already exists", ob.Tag))
				return
			}
		}

		if ob.IsDefault {
			for i := range list {
				list[i].IsDefault = false
			}
		}
		list = append(list, ob)
		s.state.Outbounds[workerID] = list
		s.state.Versions[workerID]++
		ver := s.state.Versions[workerID]
		if !s.persistOrAbortLocked(w, r) {
			return
		}
		outboundsSnap := slices.Clone(list)
		s.mu.Unlock()

		log.Printf("[master] added outbound %s (%s) to worker %s (v%d)", ob.Tag, ob.Protocol, workerID, ver)
		writeJSON(w, http.StatusCreated, map[string]any{"success": true, "outbound": ob, "outbounds": outboundsSnap, "configVersion": ver})

	case http.MethodPut:
		if outboundID == "" {
			writeError(w, http.StatusBadRequest, "missing outbound id")
			return
		}
		var req struct {
			Tag            string                   `json:"tag"`
			Remark         string                   `json:"remark"`
			Protocol       string                   `json:"protocol"`
			IsDefault      *bool                    `json:"isDefault"`
			DomainStrategy *string                  `json:"domainStrategy"`
			Settings       map[string]any           `json:"settings"`
			StreamSettings *protocol.StreamSettings `json:"streamSettings"`
		}
		if !decodeJSON(w, r, &req) {
			return
		}

		s.mu.Lock()
		if _, exists := s.state.Workers[workerID]; !exists {
			s.mu.Unlock()
			writeError(w, http.StatusNotFound, "worker not found")
			return
		}
		list := s.ensureDefaultOutboundsLocked(workerID)
		idx := -1
		for i := range list {
			if list[i].ID == outboundID || list[i].Tag == outboundID {
				idx = i
				break
			}
		}
		if idx < 0 {
			// Check if the caller is selecting a compiled global outbound as this worker's default outbound.
			var matchedGlobal *protocol.GlobalOutboundSpec
			for _, gob := range s.state.GlobalOutbounds {
				if globalOutboundMatchesWorker(gob, workerID) && (gob.ID == outboundID || gob.Tag == outboundID) {
					matchedGlobal = gob
					break
				}
			}
			if matchedGlobal != nil && req.IsDefault != nil && *req.IsDefault {
				if s.state.WorkerDefaultOutbound == nil {
					s.state.WorkerDefaultOutbound = make(map[string]string)
				}
				s.state.WorkerDefaultOutbound[workerID] = matchedGlobal.Tag
				for i := range list {
					list[i].IsDefault = false
				}
				s.state.Outbounds[workerID] = list
				s.state.Versions[workerID]++
				ver := s.state.Versions[workerID]
				if !s.persistOrAbortLocked(w, r) {
					return
				}
				compiled := s.compileWorkerOutboundsLocked(workerID)
				var updated protocol.OutboundSpec
				for _, ob := range compiled {
					if ob.Tag == matchedGlobal.Tag {
						updated = ob
						break
					}
				}
				s.mu.Unlock()
				writeJSON(w, http.StatusOK, map[string]any{"success": true, "outbound": updated, "outbounds": compiled, "configVersion": ver})
				return
			}
			s.mu.Unlock()
			writeError(w, http.StatusNotFound, "outbound not found")
			return
		}
		if req.DomainStrategy != nil {
			ds, err := xraycfg.NormalizeOutboundIPStrategy(*req.DomainStrategy)
			if err != nil {
				s.mu.Unlock()
				writeError(w, http.StatusBadRequest, err.Error())
				return
			}
			list[idx].DomainStrategy = ds
		}
		if req.IsDefault != nil {
			if s.state.WorkerDefaultOutbound == nil {
				s.state.WorkerDefaultOutbound = make(map[string]string)
			}
			if *req.IsDefault {
				for i := range list {
					list[i].IsDefault = false
				}
				list[idx].IsDefault = true
				s.state.WorkerDefaultOutbound[workerID] = list[idx].Tag
			} else {
				list[idx].IsDefault = false
				if s.state.WorkerDefaultOutbound[workerID] == list[idx].Tag {
					delete(s.state.WorkerDefaultOutbound, workerID)
				}
			}
		}
		if strings.TrimSpace(req.Tag) != "" {
			list[idx].Tag = strings.TrimSpace(req.Tag)
		}
		if strings.TrimSpace(req.Remark) != "" {
			list[idx].Remark = strings.TrimSpace(req.Remark)
		}
		if req.Settings != nil {
			list[idx].Settings = req.Settings
		}
		if req.StreamSettings != nil {
			list[idx].StreamSettings = req.StreamSettings
		}
		s.state.Outbounds[workerID] = list
		s.state.Versions[workerID]++
		ver := s.state.Versions[workerID]
		if !s.persistOrAbortLocked(w, r) {
			return
		}
		updated := list[idx]
		compiled := s.compileWorkerOutboundsLocked(workerID)
		s.mu.Unlock()

		writeJSON(w, http.StatusOK, map[string]any{"success": true, "outbound": updated, "outbounds": compiled, "configVersion": ver})

	case http.MethodDelete:
		if outboundID == "" {
			writeError(w, http.StatusBadRequest, "missing outbound id")
			return
		}
		s.mu.Lock()
		if _, exists := s.state.Workers[workerID]; !exists {
			s.mu.Unlock()
			writeError(w, http.StatusNotFound, "worker not found")
			return
		}
		list := s.ensureDefaultOutboundsLocked(workerID)
		idx := -1
		for i := range list {
			if list[i].ID == outboundID || list[i].Tag == outboundID {
				idx = i
				break
			}
		}
		if idx < 0 {
			s.mu.Unlock()
			writeError(w, http.StatusNotFound, "outbound not found")
			return
		}
		if list[idx].Tag == "direct" || list[idx].Tag == "blocked" {
			s.mu.Unlock()
			writeError(w, http.StatusBadRequest, "cannot delete built-in direct/blocked outbound")
			return
		}
		wasDefault := list[idx].IsDefault
		list = append(list[:idx], list[idx+1:]...)
		if wasDefault {
			for i := range list {
				if list[i].Tag == "direct" {
					list[i].IsDefault = true
					break
				}
			}
		}
		s.state.Outbounds[workerID] = list
		s.state.Versions[workerID]++
		ver := s.state.Versions[workerID]
		if !s.persistOrAbortLocked(w, r) {
			return
		}
		outboundsSnap := slices.Clone(list)
		s.mu.Unlock()

		writeJSON(w, http.StatusOK, map[string]any{"success": true, "outbounds": outboundsSnap, "configVersion": ver})

	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *MasterServer) handleWorkerRouting(w http.ResponseWriter, r *http.Request, workerID, ruleID string) {
	switch r.Method {
	case http.MethodGet:
		s.mu.Lock()
		if _, exists := s.state.Workers[workerID]; !exists {
			s.mu.Unlock()
			writeError(w, http.StatusNotFound, "worker not found")
			return
		}
		compiledOutbounds := s.compileWorkerOutboundsLocked(workerID)
		compiledBalancers := s.compileWorkerBalancersLocked(workerID, compiledOutbounds)
		compiled := s.compileWorkerRoutingRulesLocked(workerID, compiledOutbounds, compiledBalancers)
		s.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"success": true, "rules": compiled})

	case http.MethodPost:
		var req struct {
			Preset      string   `json:"preset"`
			Remark      string   `json:"remark"`
			Enabled     *bool    `json:"enabled"`
			InboundTag  []string `json:"inboundTag"`
			Domain      []string `json:"domain"`
			IP          []string `json:"ip"`
			Port        string   `json:"port"`
			Network     string   `json:"network"`
			Protocol    []string `json:"protocol"`
			OutboundTag string   `json:"outboundTag"`
			BalancerTag string   `json:"balancerTag"`
		}
		if !decodeJSON(w, r, &req) {
			return
		}

		var toAdd []protocol.RoutingRuleSpec
		newID := func(prefix string) string {
			u, _ := xraycfg.GenerateUUIDv4()
			if len(u) >= 8 {
				return prefix + "-" + u[:8]
			}
			return prefix
		}

		switch strings.TrimSpace(req.Preset) {
		case "block-bt-ads":
			toAdd = append(toAdd,
				protocol.RoutingRuleSpec{
					ID: newID("rt"), Remark: "屏蔽 BT 下载", Enabled: true, Type: "field",
					Protocol: []string{"bittorrent"}, OutboundTag: "blocked",
				},
				protocol.RoutingRuleSpec{
					ID: newID("rt"), Remark: "屏蔽广告域名", Enabled: true, Type: "field",
					Domain: []string{"geosite:category-ads-all"}, OutboundTag: "blocked",
				},
			)
		case "inbound-chain":
			if len(req.InboundTag) == 0 || strings.TrimSpace(req.OutboundTag) == "" {
				writeError(w, http.StatusBadRequest, "inboundTag and outboundTag are required for inbound-chain preset")
				return
			}
			toAdd = append(toAdd, protocol.RoutingRuleSpec{
				ID: newID("rt"), Remark: fmt.Sprintf("入站 %s 走落地 %s", strings.Join(req.InboundTag, ","), req.OutboundTag),
				Enabled: true, Type: "field", InboundTag: req.InboundTag, OutboundTag: req.OutboundTag,
			})
		case "ai-streaming":
			outTag := strings.TrimSpace(req.OutboundTag)
			if outTag == "" {
				outTag = "direct"
			}
			toAdd = append(toAdd, protocol.RoutingRuleSpec{
				ID: newID("rt"), Remark: fmt.Sprintf("AI / 流媒体分流 -> %s", outTag),
				Enabled: true, Type: "field",
				Domain:      []string{"geosite:openai", "geosite:anthropic", "geosite:netflix", "geosite:disney", "geosite:youtube"},
				OutboundTag: outTag,
			})
		case "":
			outTag := strings.TrimSpace(req.OutboundTag)
			bTag := strings.TrimSpace(req.BalancerTag)
			if outTag == "" && bTag == "" {
				writeError(w, http.StatusBadRequest, "outboundTag or balancerTag is required")
				return
			}
			if bTag != "" {
				outTag = ""
			}
			enabled := true
			if req.Enabled != nil {
				enabled = *req.Enabled
			}
			toAdd = append(toAdd, protocol.RoutingRuleSpec{
				ID:          newID("rt"),
				Remark:      strings.TrimSpace(req.Remark),
				Enabled:     enabled,
				Type:        "field",
				InboundTag:  req.InboundTag,
				Domain:      req.Domain,
				IP:          req.IP,
				Port:        strings.TrimSpace(req.Port),
				Network:     strings.TrimSpace(req.Network),
				Protocol:    req.Protocol,
				OutboundTag: outTag,
				BalancerTag: bTag,
			})
		default:
			writeError(w, http.StatusBadRequest, "unknown routing preset")
			return
		}

		s.mu.Lock()
		if _, exists := s.state.Workers[workerID]; !exists {
			s.mu.Unlock()
			writeError(w, http.StatusNotFound, "worker not found")
			return
		}
		rules := append([]protocol.RoutingRuleSpec(nil), s.state.Rules[workerID]...)
		rules = append(rules, toAdd...)
		s.state.Rules[workerID] = rules
		s.state.Versions[workerID]++
		ver := s.state.Versions[workerID]
		if !s.persistOrAbortLocked(w, r) {
			return
		}
		rulesSnap := slices.Clone(rules)
		s.mu.Unlock()

		log.Printf("[master] added %d routing rule(s) on worker %s (v%d)", len(toAdd), workerID, ver)
		writeJSON(w, http.StatusCreated, map[string]any{"success": true, "rules": rulesSnap, "configVersion": ver})

	case http.MethodPut:
		var req struct {
			Rules []protocol.RoutingRuleSpec `json:"rules"`
			Rule  *protocol.RoutingRuleSpec  `json:"rule"`
		}
		if !decodeJSON(w, r, &req) {
			return
		}

		s.mu.Lock()
		if _, exists := s.state.Workers[workerID]; !exists {
			s.mu.Unlock()
			writeError(w, http.StatusNotFound, "worker not found")
			return
		}
		rules := append([]protocol.RoutingRuleSpec(nil), s.state.Rules[workerID]...)
		if req.Rules != nil {
			rules = slices.Clone(req.Rules)
		} else if req.Rule != nil {
			targetID := ruleID
			if targetID == "" {
				targetID = req.Rule.ID
			}
			for i := range rules {
				if rules[i].ID == targetID {
					rules[i] = *req.Rule
					rules[i].ID = targetID
					break
				}
			}
		}
		s.state.Rules[workerID] = rules
		s.state.Versions[workerID]++
		ver := s.state.Versions[workerID]
		if !s.persistOrAbortLocked(w, r) {
			return
		}
		rulesSnap := slices.Clone(rules)
		s.mu.Unlock()

		writeJSON(w, http.StatusOK, map[string]any{"success": true, "rules": rulesSnap, "configVersion": ver})

	case http.MethodDelete:
		if ruleID == "" {
			writeError(w, http.StatusBadRequest, "missing rule id")
			return
		}
		s.mu.Lock()
		if _, exists := s.state.Workers[workerID]; !exists {
			s.mu.Unlock()
			writeError(w, http.StatusNotFound, "worker not found")
			return
		}
		rules := append([]protocol.RoutingRuleSpec(nil), s.state.Rules[workerID]...)
		idx := -1
		for i := range rules {
			if rules[i].ID == ruleID {
				idx = i
				break
			}
		}
		if idx < 0 {
			s.mu.Unlock()
			writeError(w, http.StatusNotFound, "rule not found")
			return
		}
		rules = append(rules[:idx], rules[idx+1:]...)
		s.state.Rules[workerID] = rules
		s.state.Versions[workerID]++
		ver := s.state.Versions[workerID]
		if !s.persistOrAbortLocked(w, r) {
			return
		}
		rulesSnap := slices.Clone(rules)
		s.mu.Unlock()

		writeJSON(w, http.StatusOK, map[string]any{"success": true, "rules": rulesSnap, "configVersion": ver})

	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *MasterServer) processWorkerRegister(req *protocol.WorkerRegisterRequest, preserveMasterMetadata bool) (int64, error) {
	if req == nil {
		return 0, fmt.Errorf("request is required")
	}
	reqID := strings.TrimSpace(req.ID)
	if reqID == "" {
		return 0, fmt.Errorf("worker id is required")
	}

	s.mu.Lock()
	wk := s.state.Workers[reqID]
	if wk == nil {
		if preserveMasterMetadata {
			s.mu.Unlock()
			return 0, fmt.Errorf("dial worker %q not found", reqID)
		}
		wk = &protocol.WorkerInfo{ID: reqID, ConnectionMode: "pull"}
		s.state.Workers[reqID] = wk
	}
	reportedHost := strings.TrimSpace(req.PublicHost)
	if reportedHost != "" {
		wk.ReportedPublicHost = reportedHost
	}
	if !preserveMasterMetadata {
		if strings.TrimSpace(wk.ConnectionMode) == "" {
			wk.ConnectionMode = "pull"
		}
		if strings.TrimSpace(req.Name) != "" {
			wk.Name = strings.TrimSpace(req.Name)
		} else if wk.Name == "" {
			wk.Name = reqID
		}
		if strings.TrimSpace(req.Region) != "" || wk.Region == "" {
			wk.Region = req.Region
		}
		if reportedHost != "" && (!wk.PublicHostOverride || strings.TrimSpace(wk.PublicHost) == "") {
			wk.PublicHost = reportedHost
		}
	} else {
		if wk.Name == "" {
			wk.Name = strings.TrimSpace(req.Name)
			if wk.Name == "" {
				wk.Name = reqID
			}
		}
		if wk.Region == "" {
			wk.Region = req.Region
		}
		if wk.PublicHost == "" && reportedHost != "" {
			wk.PublicHost = reportedHost
		}
	}
	s.enqueueAutoSyncCertsForWorkerLocked(reqID, wk.Certs)
	wk.OS = req.OS
	wk.Arch = req.Arch
	wk.Version = req.Version
	if req.AppliedVersion > 0 {
		wk.AppliedVersion = req.AppliedVersion
	}
	wk.XrayInstalled = req.XrayInstalled
	wk.XrayVersion = req.XrayVersion
	wk.SingboxInstalled = req.SingboxInstalled
	wk.SingboxVersion = req.SingboxVersion
	wk.DryRun = req.DryRun
	wk.Online = true
	wk.DialLastError = ""
	wk.LastSeen = time.Now()
	if s.sessions != nil && s.sessions[reqID] != nil {
		wk.WSConnected = true
	}
	if s.state.Versions[reqID] == 0 {
		s.state.Versions[reqID] = 1
	}
	ver := s.state.Versions[reqID]
	s.activeSnapshot[reqID] = s.workerActiveSignatureLocked(reqID, time.Now().UnixMilli())
	if s.dirtyWorkers != nil {
		s.dirtyWorkers[reqID] = true
	}
	if err := s.saveStateLocked(); err != nil {
		s.mu.Unlock()
		return 0, fmt.Errorf("failed to persist state: %w", err)
	}
	wkID, wkName, wkPublicHost, wkXrayInstalled, wkDryRun := wk.ID, wk.Name, wk.PublicHost, wk.XrayInstalled, wk.DryRun
	s.mu.Unlock()

	log.Printf("[master] worker registered: id=%s name=%s host=%s xray=%v dryRun=%v dial=%v", wkID, wkName, wkPublicHost, wkXrayInstalled, wkDryRun, preserveMasterMetadata)
	return ver, nil
}

type heartbeatPendingAlert struct {
	key, eventType, title, body string
}

type workerHeartbeatConfigSnapshot struct {
	desiredVer  int64
	needsUpdate bool
	inbounds    []protocol.InboundSpec
	outbounds   []protocol.OutboundSpec
	balancers   []protocol.BalancerSpec
	rules       []protocol.RoutingRuleSpec
	observatory *protocol.ObservatoryConfig
}

func (s *MasterServer) mergeWorkerHeartbeatStatusLocked(
	wk *protocol.WorkerInfo,
	req *protocol.WorkerHeartbeatRequest,
	now time.Time,
	pendingAlerts *[]heartbeatPendingAlert,
) {
	prevLastError := wk.LastError
	wk.LastSeen = now
	wk.Online = true
	s.workerWasOnline[req.ID] = true
	wk.AppliedVersion = req.AppliedVersion
	wk.XrayInstalled = req.XrayInstalled
	wk.XrayRunning = req.XrayRunning
	wk.XrayVersion = req.XrayVersion
	wk.SingboxInstalled = req.SingboxInstalled
	wk.SingboxRunning = req.SingboxRunning
	wk.SingboxVersion = req.SingboxVersion
	wk.DryRun = req.DryRun
	wk.LastError = req.LastError
	if v4 := strings.TrimSpace(req.ReportedPublicIPv4); v4 != "" {
		wk.ReportedPublicIPv4 = v4
	}
	if v6 := strings.TrimSpace(req.ReportedPublicIPv6); v6 != "" {
		wk.ReportedPublicIPv6 = v6
	}

	if strings.TrimSpace(req.LastError) != "" && req.LastError != prevLastError {
		*pendingAlerts = append(*pendingAlerts, heartbeatPendingAlert{
			key:       "coreerr:" + req.ID,
			eventType: "core_error",
			title:     fmt.Sprintf("内核运行异常 · %s", wk.Name),
			body:      req.LastError,
		})
	}
	if req.Metrics != nil {
		mc := *req.Metrics
		wk.Metrics = &mc
	}
	if len(req.RecentLogs) > 0 {
		s.storeWorkerLogsLocked(req.ID, req.RecentLogs, now.UTC())
	}
	if len(req.CommandResults) > 0 {
		last := req.CommandResults[len(req.CommandResults)-1]
		wk.LastCommandResult = &last
		for _, res := range req.CommandResults {
			log.Printf("[master] worker %s command %s (%s): ok=%v msg=%s", req.ID, res.Action, res.ID, res.OK, res.Message)
		}
	}
	if req.Certs != nil {
		wk.Certs = append([]protocol.CertInfo(nil), req.Certs...)
	}
	if len(req.OnlineUsers) > 0 {
		cloned := make(map[string]int, len(req.OnlineUsers))
		for email, cnt := range req.OnlineUsers {
			clean := strings.TrimSpace(email)
			if clean != "" && cnt > 0 {
				cloned[clean] = cnt
			}
		}
		if len(cloned) > 0 {
			s.workerOnlineUsers[req.ID] = cloned
		} else {
			delete(s.workerOnlineUsers, req.ID)
		}
	} else {
		delete(s.workerOnlineUsers, req.ID)
	}

	if len(req.OnlineUserIPs) > 0 {
		clonedIPs := make(map[string][]string, len(req.OnlineUserIPs))
		for email, ips := range req.OnlineUserIPs {
			clean := strings.TrimSpace(email)
			if clean != "" && len(ips) > 0 {
				clonedIPs[clean] = append([]string(nil), ips...)
			}
		}
		if len(clonedIPs) > 0 {
			s.workerOnlineUserIPs[req.ID] = clonedIPs
		} else {
			delete(s.workerOnlineUserIPs, req.ID)
		}
	} else {
		delete(s.workerOnlineUserIPs, req.ID)
	}

	if s.dirtyWorkers != nil {
		s.dirtyWorkers[req.ID] = true
	}
}

func (s *MasterServer) recordWorkerNetDiagLocked(wk *protocol.WorkerInfo, req *protocol.WorkerHeartbeatRequest) {
	if req.NetDiag == nil {
		return
	}
	diagCopy := *req.NetDiag
	diagCopy.Results = append([]protocol.NetDiagItem(nil), req.NetDiag.Results...)
	wk.NetDiag = &diagCopy

	latMap := make(map[string]int64, len(diagCopy.Results))
	for _, item := range diagCopy.Results {
		if item.Error == "" && item.AvgMs > 0 {
			latMap[item.Carrier] = item.AvgMs
		}
	}
	if s.state.NetDiagHistory == nil {
		s.state.NetDiagHistory = make(map[string][]protocol.NetDiagHistoryPoint)
	}
	hist := append(s.state.NetDiagHistory[req.ID], protocol.NetDiagHistoryPoint{
		TestedAt:  diagCopy.TestedAt,
		Latencies: latMap,
	})
	if len(hist) > 24 {
		hist = hist[len(hist)-24:]
	}
	s.state.NetDiagHistory[req.ID] = hist
	if s.dirtyNetDiagWorkers != nil {
		s.dirtyNetDiagWorkers[req.ID] = true
	}
}

func (s *MasterServer) recordWorkerTrafficLocked(
	wk *protocol.WorkerInfo,
	req *protocol.WorkerHeartbeatRequest,
	now time.Time,
	nowMs int64,
	bumpedWorkers map[string]struct{},
	pendingAlerts *[]heartbeatPendingAlert,
) {
	if req.Traffic == nil {
		return
	}
	hasInboundMap := len(req.Traffic.Inbounds) > 0
	var workerDeltaUp, workerDeltaDown int64
	workerInboundIDs := make(map[string]bool)
	for _, ib := range s.state.Inbounds {
		if ib.WorkerID != req.ID {
			continue
		}
		workerInboundIDs[ib.ID] = true
		wasActive := protocol.InboundActive(*ib, nowMs)
		if hasInboundMap {
			if ibDelta, ok := req.Traffic.Inbounds[ib.Tag]; ok && (ibDelta.Up > 0 || ibDelta.Down > 0) {
				ib.Up += ibDelta.Up
				ib.Down += ibDelta.Down
				workerDeltaUp += ibDelta.Up
				workerDeltaDown += ibDelta.Down
				if s.dirtyInbounds != nil {
					s.dirtyInbounds[ib.ID] = true
				}
			}
		} else {
			for _, u := range s.state.Users {
				if !userMatchesInbound(u, ib) {
					continue
				}
				if uDelta, ok := req.Traffic.Users[u.Email]; ok && (uDelta.Up > 0 || uDelta.Down > 0) {
					ib.Up += uDelta.Up
					ib.Down += uDelta.Down
					if s.dirtyInbounds != nil {
						s.dirtyInbounds[ib.ID] = true
					}
				}
			}
		}
		if wasActive && !protocol.InboundActive(*ib, nowMs) {
			bumpedWorkers[req.ID] = struct{}{}
			log.Printf("[master] inbound %s reached quota/expiry on worker %s (used=%d/%d)",
				ib.ID, req.ID, ib.Up+ib.Down, ib.TotalGB)
		}
	}

	for _, u := range s.state.Users {
		if u == nil {
			continue
		}
		effectiveIDs := s.userAuthorizedInboundIDsLocked(u)
		hasOnWorker := false
		for _, ibID := range effectiveIDs {
			if workerInboundIDs[ibID] {
				hasOnWorker = true
				break
			}
		}
		if !hasOnWorker {
			continue
		}
		if uDelta, ok := req.Traffic.Users[u.Email]; ok && (uDelta.Up > 0 || uDelta.Down > 0) {
			u.Up += uDelta.Up
			u.Down += uDelta.Down
			if !hasInboundMap {
				workerDeltaUp += uDelta.Up
				workerDeltaDown += uDelta.Down
			}
			if s.dirtyUsers != nil {
				s.dirtyUsers[u.ID] = true
			}
		}
		if u.TotalGB > 0 && u.Enable {
			used := u.Up + u.Down
			if used*10 >= u.TotalGB*9 && used < u.TotalGB {
				*pendingAlerts = append(*pendingAlerts, heartbeatPendingAlert{
					key:       fmt.Sprintf("quota90:%s", u.ID),
					eventType: "quota_warning",
					title:     fmt.Sprintf("用户流量达 90%% · %s", u.Email),
					body:      fmt.Sprintf("用户 %s（经主机 %s 上报）已用 %.2f GB / %.2f GB。", u.Email, wk.Name, float64(used)/(1024*1024*1024), float64(u.TotalGB)/(1024*1024*1024)),
				})
			}
		}
		quotaExceeded := u.TotalGB > 0 && (u.Up+u.Down) >= u.TotalGB
		expired := u.ExpiryTime > 0 && u.ExpiryTime <= nowMs
		if u.Enable && (quotaExceeded || expired) {
			u.Enable = false
			if quotaExceeded && !expired {
				u.QuotaDisabled = true
				*pendingAlerts = append(*pendingAlerts, heartbeatPendingAlert{
					key:       fmt.Sprintf("quota100:%s", u.ID),
					eventType: "quota_warning",
					title:     fmt.Sprintf("用户流量耗尽已停用 · %s", u.Email),
					body:      fmt.Sprintf("用户 %s 已触发全局配额上限并自动停用，所有授权入站同步下线。", u.Email),
				})
			}
			for _, ibID := range effectiveIDs {
				if ib := s.state.Inbounds[ibID]; ib != nil && ib.WorkerID != "" {
					bumpedWorkers[ib.WorkerID] = struct{}{}
				}
			}
			bumpedWorkers[req.ID] = struct{}{}
			if s.dirtyUsers != nil {
				s.dirtyUsers[u.ID] = true
			}
			log.Printf("[master] auto-disabled user %s on worker %s (quotaExceeded=%v expired=%v, used=%d/%d)",
				u.Email, req.ID, quotaExceeded, expired, u.Up+u.Down, u.TotalGB)
		}
	}

	if workerDeltaUp > 0 || workerDeltaDown > 0 {
		hourKey := now.Format("2006-01-02 15:00")
		if s.state.TrafficHistory == nil {
			s.state.TrafficHistory = make(map[string][]protocol.TrafficBucket)
		}
		buckets := s.state.TrafficHistory[req.ID]
		if len(buckets) > 0 && buckets[len(buckets)-1].Hour == hourKey {
			buckets[len(buckets)-1].Up += workerDeltaUp
			buckets[len(buckets)-1].Down += workerDeltaDown
		} else {
			buckets = append(buckets, protocol.TrafficBucket{
				Hour: hourKey,
				Up:   workerDeltaUp,
				Down: workerDeltaDown,
			})
			if len(buckets) > 24 {
				buckets = buckets[len(buckets)-24:]
			}
		}
		s.state.TrafficHistory[req.ID] = buckets
		if s.dirtyTrafficWorkers != nil {
			s.dirtyTrafficWorkers[req.ID] = true
		}
	}
}

func (s *MasterServer) evaluateWorkerOnlineIPLimitsLocked(
	req *protocol.WorkerHeartbeatRequest,
	now time.Time,
	bumpedWorkers map[string]struct{},
	pendingAlerts *[]heartbeatPendingAlert,
) {
	if len(req.OnlineUserIPs) == 0 {
		return
	}
	for _, u := range s.state.Users {
		if u == nil || !u.Enable || u.MaxOnlineIPs <= 0 {
			continue
		}
		if !s.userHasActiveInboundOnWorkerLocked(u, req.ID) {
			continue
		}
		ipSet := make(map[string]struct{})
		for wkID, targetWk := range s.state.Workers {
			if !s.isWorkerOnlineLocked(wkID, targetWk, now) {
				continue
			}
			for _, ip := range s.workerOnlineUserIPs[wkID][u.Email] {
				cleanIP := strings.TrimSpace(ip)
				if cleanIP != "" {
					ipSet[cleanIP] = struct{}{}
				}
			}
		}
		if len(ipSet) > u.MaxOnlineIPs {
			uniqueIPs := make([]string, 0, len(ipSet))
			for ip := range ipSet {
				uniqueIPs = append(uniqueIPs, ip)
			}
			sort.Strings(uniqueIPs)
			s.ipLimitStrikes[u.ID]++
			if s.ipLimitStrikes[u.ID] >= 2 {
				body := fmt.Sprintf("用户 %s 当前全网活跃 IP 数 %d（上限 %d）：%s", u.Email, len(uniqueIPs), u.MaxOnlineIPs, strings.Join(uniqueIPs, ", "))
				if strings.EqualFold(strings.TrimSpace(u.MaxIPAction), "disable") {
					u.Enable = false
					u.UpdatedAt = now.UTC().Format(time.RFC3339)
					delete(s.ipLimitStrikes, u.ID)
					affected := s.affectedWorkersForInboundsLocked(s.userAuthorizedInboundIDsLocked(u))
					for wkID := range affected {
						if bumpedWorkers != nil {
							bumpedWorkers[wkID] = struct{}{}
						}
						if s.workerOnlineUserIPs[wkID] != nil {
							delete(s.workerOnlineUserIPs[wkID], u.Email)
						}
						if s.workerOnlineUsers[wkID] != nil {
							delete(s.workerOnlineUsers[wkID], u.Email)
						}
						if wk := s.state.Workers[wkID]; s.isWorkerOnlineLocked(wkID, wk, now) {
							s.enqueuePendingCommandLocked(wkID, protocol.WorkerCommand{
								ID:        fmt.Sprintf("kick-maxip-%d-%s", now.UnixNano(), wkID),
								Action:    "kick_user",
								Email:     u.Email,
								Payload:   u.Email,
								CreatedAt: now.UTC(),
							})
							s.signalWorkerSessionLocked(wkID)
						}
					}
					body += "（已按策略自动停用并踢下线）"
				}
				*pendingAlerts = append(*pendingAlerts, heartbeatPendingAlert{
					key:       "maxip:" + u.ID,
					eventType: "max_ip_alert",
					title:     fmt.Sprintf("并发 IP 超限告警 · %s", u.Email),
					body:      body,
				})
			}
		} else {
			delete(s.ipLimitStrikes, u.ID)
		}
	}
}

func (s *MasterServer) buildWorkerHeartbeatSnapshotLocked(
	workerID string,
	appliedVersion int64,
	now time.Time,
) (workerHeartbeatConfigSnapshot, []protocol.WorkerCommand) {
	desiredVer := s.state.Versions[workerID]
	needsUpdate := appliedVersion < desiredVer
	snap := workerHeartbeatConfigSnapshot{
		desiredVer:  desiredVer,
		needsUpdate: needsUpdate,
	}
	if !needsUpdate {
		cmds, _ := s.drainWorkerCommandsLocked(workerID)
		return snap, cmds
	}
	snap.inbounds = make([]protocol.InboundSpec, 0)
	for _, ib := range s.state.Inbounds {
		if ib.WorkerID == workerID {
			snap.inbounds = append(snap.inbounds, s.materializeInboundLocked(ib, now))
		}
	}
	snap.outbounds = s.compileWorkerOutboundsLocked(workerID)
	snap.balancers = s.compileWorkerBalancersLocked(workerID, snap.outbounds)
	snap.rules = s.compileWorkerRoutingRulesLocked(workerID, snap.outbounds, snap.balancers)
	if s.state.Observatory != nil {
		c := *s.state.Observatory
		c.SubjectSelector = append([]string(nil), s.state.Observatory.SubjectSelector...)
		snap.observatory = &c
	}
	return snap, nil
}

func renderWorkerHeartbeatConfigs(
	snap *workerHeartbeatConfigSnapshot,
	nowMs int64,
) (renderedConfig, renderedSingboxConfig string, portHoppingRules []protocol.PortHopRule, sniMuxConfigs []protocol.SniMuxConfig, err error) {
	effectiveInbounds, muxConfigs := planWorkerSniMux(snap.inbounds)
	sniMuxConfigs = muxConfigs

	renderCtx := cores.RenderContext{
		Inbounds:    effectiveInbounds,
		Outbounds:   snap.outbounds,
		Rules:       snap.rules,
		Balancers:   snap.balancers,
		Observatory: snap.observatory,
		NowMs:       nowMs,
	}
	if xrayDrv, ok := cores.Get(cores.CoreXray); ok {
		cfg, err := xrayDrv.RenderConfig(renderCtx)
		if err != nil {
			log.Printf("[agent] workers.heartbeat.render_xray failed: %v", err)
			return "", "", nil, nil, err
		}
		renderedConfig = cfg
	}
	if sbDrv, ok := cores.Get(cores.CoreSingbox); ok {
		sbCfg, err := sbDrv.RenderConfig(renderCtx)
		if err != nil {
			log.Printf("[agent] workers.heartbeat.render_singbox failed: %v", err)
			return "", "", nil, nil, err
		}
		renderedSingboxConfig = sbCfg
	}

	for _, ib := range snap.inbounds {
		if ib.Enabled && (strings.EqualFold(ib.Protocol, "hysteria2") || strings.EqualFold(ib.Protocol, "hysteria")) && ib.Hysteria2Settings != nil && strings.TrimSpace(ib.Hysteria2Settings.PortHopping) != "" {
			portHoppingRules = append(portHoppingRules, protocol.PortHopRule{
				Port:   ib.Port,
				Ranges: strings.TrimSpace(ib.Hysteria2Settings.PortHopping),
			})
		}
	}
	return renderedConfig, renderedSingboxConfig, portHoppingRules, sniMuxConfigs, nil
}

func (s *MasterServer) processWorkerTelemetry(req *protocol.WorkerHeartbeatRequest) error {
	if req == nil {
		return fmt.Errorf("request is required")
	}
	reqID := strings.TrimSpace(req.ID)
	if reqID == "" {
		return fmt.Errorf("worker id is required")
	}
	req.ID = reqID

	s.mu.Lock()
	wk, exists := s.state.Workers[req.ID]
	if !exists {
		s.mu.Unlock()
		return fmt.Errorf("worker not registered")
	}

	now := time.Now()
	nowMs := now.UnixMilli()
	var pendingAlerts []heartbeatPendingAlert
	s.mergeWorkerHeartbeatStatusLocked(wk, req, now, &pendingAlerts)
	s.recordWorkerMetricsSampleLocked(req.ID, now, req.Metrics)
	if s.sessions != nil && s.sessions[req.ID] != nil {
		wk.WSConnected = true
	}
	s.recordWorkerNetDiagLocked(wk, req)

	bumpedWorkers := make(map[string]struct{})
	s.recordWorkerTrafficLocked(wk, req, now, nowMs, bumpedWorkers, &pendingAlerts)
	// Evaluate per-user concurrent online IP limit across all online workers (2 consecutive over-limit strikes -> alert/auto-disable)
	s.evaluateWorkerOnlineIPLimitsLocked(req, now, bumpedWorkers, &pendingAlerts)
	s.maybeTriggerWorkerDDNSLocked(wk, now)

	if len(bumpedWorkers) > 0 {
		s.bumpWorkersLocked(bumpedWorkers, nowMs)
		if err := s.saveStateLocked(); err != nil {
			s.mu.Unlock()
			return fmt.Errorf("failed to persist state: %w", err)
		}
	}
	s.mu.Unlock()

	eventMask := panelTopicWorkers
	if req.Traffic != nil && (len(req.Traffic.Inbounds) > 0 || len(req.Traffic.Users) > 0) {
		eventMask = panelTopicAll
	}
	s.publishPanelEvent(eventMask)

	for _, al := range pendingAlerts {
		s.dispatchAlertAsync(al.key, al.eventType, al.title, al.body)
	}
	return nil
}

func generatePerWorkerToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

var errWorkerNotFound = errors.New("worker not found")

func (s *MasterServer) setWorkerTokenCtx(ctx context.Context, workerID, token string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	cleanTok := strings.TrimSpace(token)
	s.mu.Lock()
	wk, exists := s.state.Workers[workerID]
	if !exists {
		s.mu.Unlock()
		return errWorkerNotFound
	}
	prev := wk.Token
	wk.Token = cleanTok
	if _, _, err := s.saveStateWithContextLocked(ctx); err != nil {
		wk.Token = prev
		s.mu.Unlock()
		return err
	}
	isDial := strings.EqualFold(strings.TrimSpace(wk.ConnectionMode), "dial")
	oldSess := s.closeWorkerSessionLocked(workerID)
	s.mu.Unlock()

	if oldSess != nil {
		oldSess.closeNow()
	}
	if isDial {
		s.syncDialWorker(workerID)
	}
	return nil
}

// SetWorkerToken sets or clears (when empty) a dedicated per-worker authentication token.
func (s *MasterServer) SetWorkerToken(workerID, token string) error {
	cleanID := strings.TrimSpace(workerID)
	if cleanID == "" {
		return fmt.Errorf("worker id is required")
	}
	return s.setWorkerTokenCtx(context.Background(), cleanID, token)
}

func (s *MasterServer) handleWorkerToken(w http.ResponseWriter, r *http.Request, workerID string) {
	switch r.Method {
	case http.MethodPost:
		var req struct {
			Token string `json:"token"`
		}
		_ = decodeOptionalJSON(r, &req)
		tok := strings.TrimSpace(req.Token)
		if tok == "" {
			generated, err := generatePerWorkerToken()
			if err != nil {
				writeError(w, http.StatusInternalServerError, "failed to generate worker token")
				return
			}
			tok = generated
		}
		if err := s.setWorkerTokenCtx(r.Context(), workerID, tok); err != nil {
			if errors.Is(err, errWorkerNotFound) {
				writeError(w, http.StatusNotFound, "worker not found")
				return
			}
			writeError(w, http.StatusInternalServerError, "failed to persist state")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"success":  true,
			"workerId": workerID,
			"token":    tok,
			"hasToken": true,
		})

	case http.MethodDelete:
		if err := s.setWorkerTokenCtx(r.Context(), workerID, ""); err != nil {
			if errors.Is(err, errWorkerNotFound) {
				writeError(w, http.StatusNotFound, "worker not found")
				return
			}
			writeError(w, http.StatusInternalServerError, "failed to persist state")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"success":  true,
			"workerId": workerID,
			"hasToken": false,
		})

	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *MasterServer) enqueueAutoSyncCertsForWorkerLocked(workerID string, reportedCerts []protocol.CertInfo) {
	if s.certMgr == nil || len(s.state.ManagedCerts) == 0 || strings.TrimSpace(workerID) == "" {
		return
	}
	hasReported := make(map[string]struct{}, len(reportedCerts))
	for _, c := range reportedCerts {
		if d := strings.ToLower(strings.TrimSpace(c.Domain)); d != "" {
			hasReported[d] = struct{}{}
		}
	}
	domains := make([]string, 0)
	for domain, meta := range s.state.ManagedCerts {
		if meta == nil || !meta.AutoSyncNewWorkers {
			continue
		}
		cleanDom := strings.ToLower(strings.TrimSpace(domain))
		if cleanDom == "" {
			continue
		}
		if _, ok := hasReported[cleanDom]; ok {
			continue
		}
		domains = append(domains, cleanDom)
	}
	sort.Strings(domains)
	for _, dom := range domains {
		certPEM, keyPEM, err := s.certMgr.ReadCertPEM(dom)
		if err != nil || len(certPEM) == 0 || len(keyPEM) == 0 {
			continue
		}
		if meta := s.state.ManagedCerts[dom]; meta != nil {
			exists := false
			for _, id := range meta.TargetWorkerIDs {
				if id == workerID {
					exists = true
					break
				}
			}
			if !exists {
				meta.TargetWorkerIDs = append(meta.TargetWorkerIDs, workerID)
				sort.Strings(meta.TargetWorkerIDs)
			}
		}
		s.enqueuePendingCommandLocked(workerID, protocol.WorkerCommand{
			ID:        fmt.Sprintf("cmd-%d-%s-autosync", time.Now().UnixNano(), workerID),
			Action:    "sync_cert",
			Domain:    dom,
			CertPEM:   string(certPEM),
			KeyPEM:    string(keyPEM),
			CreatedAt: time.Now().UTC(),
		})
	}
}
