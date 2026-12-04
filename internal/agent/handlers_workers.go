package agent

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/certmgr"
	"github.com/wkwbk/MiHub/internal/agent/probe"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/agent/singboxcfg"
	"github.com/wkwbk/MiHub/internal/agent/xraycfg"
	"github.com/wkwbk/MiHub/internal/logging"
)

const (
	maxWorkerLogLines       = 500
	workerLogDemandWindow   = 30 * time.Second
	workerLogOnDemandWait   = 2500 * time.Millisecond
	workerLogFreshThreshold = 5 * time.Second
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
		if now.Sub(wk.LastSeen) <= 30*time.Second {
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

	cores := probe.DetectAllCores(probe.DetectOptions{
		ExplicitBin:     s.probeCoreBin,
		ExplicitXrayBin: s.probeXrayBin,
		DataDir:         s.dataDir,
	})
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

func (s *MasterServer) handleWorkers(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	s.mu.RLock()
	now := time.Now()
	counts := make(map[string]int)
	for _, ib := range s.state.Inbounds {
		counts[ib.WorkerID]++
	}
	list := make([]protocol.WorkerInfo, 0, len(s.state.Workers))
	for _, wk := range s.state.Workers {
		cp := *wk
		cp.HasToken = strings.TrimSpace(wk.Token) != ""
		cp.Token = ""
		cp.Online = now.Sub(wk.LastSeen) <= 30*time.Second
		cp.ConfigVersion = s.state.Versions[wk.ID]
		cp.InboundsCount = counts[wk.ID]
		if cp.Online {
			onlineCount := 0
			for _, cnt := range s.workerOnlineUsers[wk.ID] {
				if cnt > 0 {
					onlineCount++
				}
			}
			cp.OnlineUsersCount = onlineCount
		}
		list = append(list, cp)
	}
	s.mu.RUnlock()

	sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "workers": list})
}

func (s *MasterServer) handleWorkerDelete(w http.ResponseWriter, r *http.Request, workerID string) {
	s.mu.Lock()
	wk, exists := s.state.Workers[workerID]
	if !exists {
		s.mu.Unlock()
		writeError(w, http.StatusNotFound, "worker not found")
		return
	}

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
	delete(s.workerOnlineUsers, workerID)
	delete(s.workerOnlineUserIPs, workerID)
	delete(s.workerWasOnline, workerID)
	delete(s.state.TrafficHistory, workerID)
	delete(s.state.NetDiagHistory, workerID)

	workerName := wk.Name
	if !s.persistOrAbortLocked(w, r) {
		return
	}
	s.mu.Unlock()

	log.Printf("[master] deleted worker %s (%s) and %d inbound(s)", workerID, workerName, len(deletedInboundIDs))
	writeJSON(w, http.StatusOK, map[string]any{
		"success":              true,
		"workerId":             workerID,
		"workerName":           workerName,
		"deletedInboundIds":    deletedInboundIDs,
		"deletedInboundsCount": len(deletedInboundIDs),
	})
}

func (s *MasterServer) handleWorkerSubroutes(w http.ResponseWriter, r *http.Request) {
	rel := strings.TrimPrefix(r.URL.Path, "/api/v1/workers/")
	parts := strings.Split(strings.Trim(rel, "/"), "/")
	if len(parts) == 1 && parts[0] != "" {
		if r.Method == http.MethodDelete {
			s.handleWorkerDelete(w, r, parts[0])
			return
		}
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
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
	case "token":
		s.handleWorkerToken(w, r, workerID)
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

func (s *MasterServer) enqueueWorkerCommand(w http.ResponseWriter, workerID string, cmd protocol.WorkerCommand) {
	s.mu.Lock()
	if _, exists := s.state.Workers[workerID]; !exists {
		s.mu.Unlock()
		writeError(w, http.StatusNotFound, "worker not found")
		return
	}
	s.pendingCommands[workerID] = append(s.pendingCommands[workerID], cmd)
	queuedCount := len(s.pendingCommands[workerID])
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

func (s *MasterServer) handleWorkerLogsUpload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req protocol.WorkerLogsUploadRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	req.ID = strings.TrimSpace(req.ID)
	if req.ID == "" {
		writeError(w, http.StatusBadRequest, "worker id is required")
		return
	}

	s.mu.Lock()
	if _, exists := s.state.Workers[req.ID]; !exists {
		s.mu.Unlock()
		writeError(w, http.StatusNotFound, "worker not found")
		return
	}
	stored := s.storeWorkerLogsLocked(req.ID, req.Lines, time.Now().UTC())
	s.mu.Unlock()

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"stored": stored,
	})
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

	isOnline := now.Sub(wk.LastSeen) <= 30*time.Second
	updatedAt := s.workerLogsUpdatedAt[workerID]
	needWait := isOnline && (forceRefresh || len(s.workerLogs[workerID]) == 0 || updatedAt.IsZero() || now.Sub(updatedAt) > workerLogFreshThreshold)
	var waitCh chan struct{}
	if needWait {
		if s.workerLogsWaiters == nil {
			s.workerLogsWaiters = make(map[string][]chan struct{})
		}
		waitCh = make(chan struct{})
		s.workerLogsWaiters[workerID] = append(s.workerLogsWaiters[workerID], waitCh)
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
			Online:            now.Sub(wk.LastSeen) <= 30*time.Second,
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
	xrayCfg, err := xraycfg.RenderXrayConfigFull(effectiveInbounds, outbounds, rules, balancers, obsCopy, now.UnixMilli())
	if err != nil {
		writeInternalError(w, http.StatusInternalServerError, "workers.render_xray", err, "failed to render xray config")
		return
	}
	sbCfg, err := singboxcfg.RenderSingboxConfigFull(effectiveInbounds, outbounds, rules, balancers, obsCopy)
	if err != nil {
		writeInternalError(w, http.StatusInternalServerError, "workers.render_singbox", err, "failed to render singbox config")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"success":       true,
		"workerId":      workerID,
		"workerName":    workerName,
		"configVersion": ver,
		"xrayConfig":    xrayCfg,
		"singboxConfig": sbCfg,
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

func (s *MasterServer) handleWorkerRegister(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req protocol.WorkerRegisterRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.ID) == "" {
		writeError(w, http.StatusBadRequest, "worker id is required")
		return
	}

	s.mu.Lock()
	wk := s.state.Workers[req.ID]
	if wk == nil {
		wk = &protocol.WorkerInfo{ID: req.ID}
		s.state.Workers[req.ID] = wk
	}
	wk.Name = req.Name
	if wk.Name == "" {
		wk.Name = req.ID
	}
	wk.Region = req.Region
	wk.PublicHost = req.PublicHost
	wk.OS = req.OS
	wk.Arch = req.Arch
	wk.Version = req.Version
	wk.XrayInstalled = req.XrayInstalled
	wk.XrayVersion = req.XrayVersion
	wk.SingboxInstalled = req.SingboxInstalled
	wk.SingboxVersion = req.SingboxVersion
	wk.DryRun = req.DryRun
	wk.Online = true
	wk.LastSeen = time.Now()
	if s.state.Versions[req.ID] == 0 {
		s.state.Versions[req.ID] = 1
	}
	ver := s.state.Versions[req.ID]
	s.activeSnapshot[req.ID] = s.workerActiveSignatureLocked(req.ID, time.Now().UnixMilli())
	if !s.persistOrAbortLocked(w, r) {
		return
	}
	wkID, wkName, wkPublicHost, wkXrayInstalled, wkDryRun := wk.ID, wk.Name, wk.PublicHost, wk.XrayInstalled, wk.DryRun
	s.mu.Unlock()

	log.Printf("[master] worker registered: id=%s name=%s host=%s xray=%v dryRun=%v", wkID, wkName, wkPublicHost, wkXrayInstalled, wkDryRun)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "configVersion": ver})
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
	pendingAlerts *[]heartbeatPendingAlert,
) {
	if len(req.OnlineUserIPs) == 0 {
		return
	}
	for _, u := range s.state.Users {
		if u == nil || !u.Enable || u.MaxOnlineIPs <= 0 {
			continue
		}
		hasActiveInboundOnWorker := false
		for _, ibID := range s.userAuthorizedInboundIDsLocked(u) {
			if ib := s.state.Inbounds[ibID]; ib != nil && ib.WorkerID == req.ID && ib.Enabled {
				hasActiveInboundOnWorker = true
				break
			}
		}
		if !hasActiveInboundOnWorker {
			continue
		}
		ipSet := make(map[string]struct{})
		for wkID, targetWk := range s.state.Workers {
			if targetWk == nil || now.Sub(targetWk.LastSeen) > 30*time.Second {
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
				*pendingAlerts = append(*pendingAlerts, heartbeatPendingAlert{
					key:       "maxip:" + u.ID,
					eventType: "max_ip_alert",
					title:     fmt.Sprintf("并发 IP 超限告警 · %s", u.Email),
					body:      fmt.Sprintf("用户 %s 当前全网活跃 IP 数 %d（上限 %d）：%s", u.Email, len(uniqueIPs), u.MaxOnlineIPs, strings.Join(uniqueIPs, ", ")),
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
		cmds := s.pendingCommands[workerID]
		if len(cmds) > 0 {
			delete(s.pendingCommands, workerID)
		}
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

	cfg, err := xraycfg.RenderXrayConfigFull(effectiveInbounds, snap.outbounds, snap.rules, snap.balancers, snap.observatory, nowMs)
	if err != nil {
		log.Printf("[agent] workers.heartbeat.render_xray failed: %v", err)
		return "", "", nil, nil, err
	}
	renderedConfig = cfg

	sbCfg, err := singboxcfg.RenderSingboxConfigFull(effectiveInbounds, snap.outbounds, snap.rules, snap.balancers, snap.observatory)
	if err != nil {
		log.Printf("[agent] workers.heartbeat.render_singbox failed: %v", err)
		return "", "", nil, nil, err
	}
	renderedSingboxConfig = sbCfg

	for _, ib := range snap.inbounds {
		if ib.Enabled && strings.EqualFold(ib.Protocol, "hysteria2") && ib.Hysteria2Settings != nil && strings.TrimSpace(ib.Hysteria2Settings.PortHopping) != "" {
			portHoppingRules = append(portHoppingRules, protocol.PortHopRule{
				Port:   ib.Port,
				Ranges: strings.TrimSpace(ib.Hysteria2Settings.PortHopping),
			})
		}
	}
	return renderedConfig, renderedSingboxConfig, portHoppingRules, sniMuxConfigs, nil
}

func (s *MasterServer) popWorkerPendingCommands(workerID string) []protocol.WorkerCommand {
	s.mu.Lock()
	defer s.mu.Unlock()
	cmds := s.pendingCommands[workerID]
	if len(cmds) > 0 {
		delete(s.pendingCommands, workerID)
	}
	return cmds
}

func (s *MasterServer) handleWorkerHeartbeat(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req protocol.WorkerHeartbeatRequest
	if !decodeJSON(w, r, &req) {
		return
	}

	s.mu.Lock()
	wk, exists := s.state.Workers[req.ID]
	if !exists {
		s.mu.Unlock()
		writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "worker not registered"})
		return
	}

	now := time.Now()
	nowMs := now.UnixMilli()
	var pendingAlerts []heartbeatPendingAlert
	s.mergeWorkerHeartbeatStatusLocked(wk, &req, now, &pendingAlerts)
	s.recordWorkerNetDiagLocked(wk, &req)

	bumpedWorkers := make(map[string]struct{})
	s.recordWorkerTrafficLocked(wk, &req, now, nowMs, bumpedWorkers, &pendingAlerts)
	// Evaluate per-user concurrent online IP limit across all online workers (2 consecutive over-limit strikes -> alert)
	s.evaluateWorkerOnlineIPLimitsLocked(&req, now, &pendingAlerts)

	if len(bumpedWorkers) > 0 {
		s.bumpWorkersLocked(bumpedWorkers, nowMs)
		if err := s.saveStateLocked(); err != nil {
			s.mu.Unlock()
			writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": "failed to persist state"})
			return
		}
	}

	snap, cmds := s.buildWorkerHeartbeatSnapshotLocked(req.ID, req.AppliedVersion, now)
	wantLogs := s.workerLogsWantedUntil != nil && now.Before(s.workerLogsWantedUntil[req.ID])
	s.mu.Unlock()

	var renderedConfig string
	var renderedSingboxConfig string
	var portHoppingRules []protocol.PortHopRule
	var sniMuxConfigs []protocol.SniMuxConfig
	if snap.needsUpdate {
		var err error
		renderedConfig, renderedSingboxConfig, portHoppingRules, sniMuxConfigs, err = renderWorkerHeartbeatConfigs(&snap, nowMs)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": "failed to render worker configuration"})
			return
		}
		cmds = s.popWorkerPendingCommands(req.ID)
	}

	for _, al := range pendingAlerts {
		s.dispatchAlertAsync(al.key, al.eventType, al.title, al.body)
	}

	logsLimit := 0
	if wantLogs {
		logsLimit = maxWorkerLogLines
	}

	writeJSON(w, http.StatusOK, protocol.WorkerHeartbeatResponse{
		OK:            true,
		ConfigVersion: snap.desiredVer,
		NeedsUpdate:   snap.needsUpdate,
		XrayConfig:    renderedConfig,
		SingboxConfig: renderedSingboxConfig,
		PortHopping:   portHoppingRules,
		SniMux:        sniMuxConfigs,
		Commands:      cmds,
		WantLogs:      wantLogs,
		LogsLimit:     logsLimit,
	})
}

func generatePerWorkerToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

// SetWorkerToken sets or clears (when empty) a dedicated per-worker authentication token.
func (s *MasterServer) SetWorkerToken(workerID, token string) error {
	cleanID := strings.TrimSpace(workerID)
	cleanTok := strings.TrimSpace(token)
	if cleanID == "" {
		return fmt.Errorf("worker id is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	wk, exists := s.state.Workers[cleanID]
	if !exists {
		return fmt.Errorf("worker not found")
	}
	prev := wk.Token
	wk.Token = cleanTok
	if err := s.saveStateLocked(); err != nil {
		wk.Token = prev
		return err
	}
	return nil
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
		s.mu.Lock()
		wk, exists := s.state.Workers[workerID]
		if !exists {
			s.mu.Unlock()
			writeError(w, http.StatusNotFound, "worker not found")
			return
		}
		prev := wk.Token
		wk.Token = tok
		if _, _, err := s.saveStateWithContextLocked(r.Context()); err != nil {
			wk.Token = prev
			s.mu.Unlock()
			writeError(w, http.StatusInternalServerError, "failed to persist state")
			return
		}
		s.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{
			"success":  true,
			"workerId": workerID,
			"token":    tok,
			"hasToken": true,
		})

	case http.MethodDelete:
		s.mu.Lock()
		wk, exists := s.state.Workers[workerID]
		if !exists {
			s.mu.Unlock()
			writeError(w, http.StatusNotFound, "worker not found")
			return
		}
		prev := wk.Token
		wk.Token = ""
		if _, _, err := s.saveStateWithContextLocked(r.Context()); err != nil {
			wk.Token = prev
			s.mu.Unlock()
			writeError(w, http.StatusInternalServerError, "failed to persist state")
			return
		}
		s.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{
			"success":  true,
			"workerId": workerID,
			"hasToken": false,
		})

	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}
