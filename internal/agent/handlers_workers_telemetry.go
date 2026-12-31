package agent

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/cores"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/agent/selfsigned"
	"github.com/wkwbk/MiHub/internal/agent/xraycfg"
	"github.com/wkwbk/MiHub/internal/logging"
)

func (s *MasterServer) processWorkerRegister(req *protocol.WorkerRegisterRequest, preserveMasterMetadata bool) (string, error) {
	if req == nil {
		return "", fmt.Errorf("request is required")
	}
	reqID := strings.TrimSpace(req.ID)
	if reqID == "" {
		return "", fmt.Errorf("worker id is required")
	}

	preparedCerts := s.prepareAutoSyncCertsForWorker(reqID)

	s.mu.Lock()
	wk := s.state.Workers[reqID]
	if wk == nil {
		if preserveMasterMetadata {
			s.mu.Unlock()
			return "", fmt.Errorf("dial worker %q not found", reqID)
		}
		wk = &protocol.WorkerInfo{ID: reqID, ConnectionMode: "pull"}
		s.state.Workers[reqID] = wk
	}
	reportedHost := strings.TrimSpace(req.PublicHost)
	if reportedHost != "" {
		wk.ReportedPublicHost = reportedHost
	}
	if !preserveMasterMetadata {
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
	s.applyPreparedAutoSyncCertsLocked(reqID, wk.Certs, preparedCerts)
	wk.OS = req.OS
	wk.OSDistro = strings.TrimSpace(req.OSDistro)
	wk.Arch = req.Arch
	wk.Version = req.Version
	wk.AppliedHash = strings.TrimSpace(req.AppliedHash)
	if req.ConfigSync != nil {
		wk.ConfigSync = protocol.CloneConfigSyncStatus(req.ConfigSync)
	}
	wk.Cores = protocol.CloneCores(req.Cores)
	wk.DryRun = req.DryRun
	wk.Online = true
	wk.DialLastError = ""
	wk.LastSeen = time.Now()
	if s.hub != nil && s.hub.hasSession(reqID) {
		wk.WSConnected = true
	}
	s.activeSnapshot[reqID] = s.workerActiveSignatureLocked(reqID, time.Now().UnixMilli())
	if s.dirtyWorkers != nil {
		s.dirtyWorkers[reqID] = true
	}
	s.markDirtyTablesLocked(tableWorkers)
	if err := s.saveStateLocked(); err != nil {
		s.mu.Unlock()
		return "", fmt.Errorf("failed to persist state: %w", err)
	}
	wkID, wkName, wkPublicHost, wkXrayInstalled, wkDryRun := wk.ID, wk.Name, wk.PublicHost, wk.CoreStatus(cores.CoreXray).Installed, wk.DryRun
	s.mu.Unlock()

	_, desiredHash, _, _ := s.resolveWorkerDesiredConfig(wkID, time.Now())
	logging.Module("worker").Info("worker registered", "op", "worker.register", "worker_id", wkID, "name", wkName, "host", wkPublicHost, "xray", wkXrayInstalled, "dry_run", wkDryRun, "dial", preserveMasterMetadata)
	return desiredHash, nil
}

type heartbeatPendingAlert struct {
	key, eventType, title, body string
}

type workerConfigSnapshot struct {
	inbounds    []protocol.InboundSpec
	outbounds   []protocol.OutboundSpec
	balancers   []protocol.BalancerSpec
	rules       []protocol.RoutingRuleSpec
	observatory *protocol.ObservatoryConfig
}

func workerCertsEqual(a, b []protocol.CertInfo) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Domain != b[i].Domain ||
			a[i].CertFile != b[i].CertFile ||
			a[i].KeyFile != b[i].KeyFile ||
			a[i].KeyType != b[i].KeyType ||
			a[i].Issuer != b[i].Issuer ||
			a[i].NotAfter != b[i].NotAfter ||
			a[i].UpdatedAt != b[i].UpdatedAt ||
			!slices.Equal(a[i].DNSNames, b[i].DNSNames) {
			return false
		}
	}
	return true
}

func (s *MasterServer) mergeWorkerHeartbeatStatusLocked(
	wk *protocol.WorkerInfo,
	req *protocol.WorkerHeartbeatRequest,
	now time.Time,
	pendingAlerts *[]heartbeatPendingAlert,
) bool {
	wasOnline := wk.Online
	prevMetricsNil := wk.Metrics == nil
	prevAppliedHash := wk.AppliedHash
	prevConfigSync := protocol.CloneConfigSyncStatus(wk.ConfigSync)
	prevCores := wk.Cores
	prevDryRun := wk.DryRun
	prevLastError := wk.LastError
	prevIPv4, prevIPv6 := wk.ReportedPublicIPv4, wk.ReportedPublicIPv6
	prevCerts := wk.Certs

	wk.LastSeen = now
	wk.Online = true
	s.workerWasOnline[req.ID] = true
	wk.AppliedHash = strings.TrimSpace(req.AppliedHash)
	if req.ConfigSync != nil {
		wk.ConfigSync = protocol.CloneConfigSyncStatus(req.ConfigSync)
	}
	if req.Cores != nil {
		wk.Cores = maps.Clone(req.Cores)
	}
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

	return !wasOnline ||
		(prevMetricsNil && wk.Metrics != nil) ||
		wk.AppliedHash != prevAppliedHash ||
		!protocol.ConfigSyncStatusEqual(prevConfigSync, wk.ConfigSync) ||
		!maps.Equal(prevCores, wk.Cores) ||
		wk.DryRun != prevDryRun ||
		wk.LastError != prevLastError ||
		wk.ReportedPublicIPv4 != prevIPv4 ||
		wk.ReportedPublicIPv6 != prevIPv6 ||
		(req.Certs != nil && !workerCertsEqual(prevCerts, wk.Certs))
}

const maxNetDiagHistoryPoints = 1500

func (s *MasterServer) recordWorkerNetDiagLocked(wk *protocol.WorkerInfo, rep *protocol.NetDiagReport) {
	if wk == nil || rep == nil {
		return
	}
	diagCopy := *rep
	diagCopy.Results = make([]protocol.NetDiagItem, len(rep.Results))
	for i, item := range rep.Results {
		diagCopy.Results[i] = item
		if len(item.Hops) > 0 {
			diagCopy.Results[i].Hops = append([]string(nil), item.Hops...)
		}
	}

	if diagCopy.Mode == "latency" && wk.NetDiag != nil {
		prevByKey := make(map[string]protocol.NetDiagItem, len(wk.NetDiag.Results))
		prevHasRoute := false
		for _, prev := range wk.NetDiag.Results {
			prevByKey[prev.Carrier+"\x00"+prev.Target] = prev
			if prev.Route != "" || len(prev.Hops) > 0 {
				prevHasRoute = true
			}
		}
		for i := range diagCopy.Results {
			item := &diagCopy.Results[i]
			if item.Route == "" && len(item.Hops) == 0 {
				if prev, ok := prevByKey[item.Carrier+"\x00"+item.Target]; ok {
					item.Route = prev.Route
					if len(prev.Hops) > 0 {
						item.Hops = append([]string(nil), prev.Hops...)
					}
				}
			}
		}
		if diagCopy.RouteTestedAt == "" {
			if wk.NetDiag.RouteTestedAt != "" {
				diagCopy.RouteTestedAt = wk.NetDiag.RouteTestedAt
			} else if prevHasRoute {
				diagCopy.RouteTestedAt = wk.NetDiag.TestedAt
			}
		}
	} else if diagCopy.Mode != "latency" && diagCopy.RouteTestedAt == "" {
		diagCopy.RouteTestedAt = diagCopy.TestedAt
	}

	wk.NetDiag = &diagCopy

	latMap := make(map[string]int64, len(diagCopy.Results))
	lossMap := make(map[string]float64, len(diagCopy.Results))
	for _, item := range diagCopy.Results {
		if item.Carrier == "" {
			continue
		}
		lossMap[item.Carrier] = item.LossPct
		if item.Error == "" && item.AvgMs > 0 {
			latMap[item.Carrier] = item.AvgMs
		}
	}
	if s.state.NetDiagHistory == nil {
		s.state.NetDiagHistory = make(map[string][]protocol.NetDiagHistoryPoint)
	}
	nextPt := protocol.NetDiagHistoryPoint{
		TestedAt:  diagCopy.TestedAt,
		Latencies: latMap,
		Losses:    lossMap,
	}
	hist := s.state.NetDiagHistory[wk.ID]
	if n := len(hist); n > 0 && hist[n-1].TestedAt == nextPt.TestedAt {
		hist[n-1] = nextPt
	} else {
		hist = append(hist, nextPt)
	}

	refTime := time.Now().UTC()
	if parsed, err := time.Parse(time.RFC3339, diagCopy.TestedAt); err == nil {
		refTime = parsed.UTC()
	}
	cutoff := refTime.Add(-24 * time.Hour)
	trimmed := make([]protocol.NetDiagHistoryPoint, 0, len(hist))
	for _, pt := range hist {
		if ts, err := time.Parse(time.RFC3339, pt.TestedAt); err == nil {
			if ts.Before(cutoff) {
				continue
			}
		}
		trimmed = append(trimmed, pt)
	}
	if len(trimmed) > maxNetDiagHistoryPoints {
		trimmed = trimmed[len(trimmed)-maxNetDiagHistoryPoints:]
	}
	s.state.NetDiagHistory[wk.ID] = trimmed
	if s.dirtyWorkers != nil {
		s.dirtyWorkers[wk.ID] = true
	}
	if s.dirtyNetDiagWorkers != nil {
		s.dirtyNetDiagWorkers[wk.ID] = true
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
	hasUserTraffic := len(req.Traffic.Users) > 0
	hourKey := now.Format("2006-01-02 15:00")
	keyIndex := s.buildMemberKeyIndexLocked()
	var workerDeltaUp, workerDeltaDown int64
	workerInbounds := make([]*protocol.InboundSpec, 0, len(s.state.Inbounds))
	inboundByTag := make(map[string]*protocol.InboundSpec)
	for _, ib := range s.state.Inbounds {
		if ib == nil || ib.WorkerID != req.ID {
			continue
		}
		workerInbounds = append(workerInbounds, ib)
		if tag := strings.TrimSpace(ib.Tag); tag != "" {
			inboundByTag[tag] = ib
		}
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
		}
		if wasActive && !protocol.InboundActive(*ib, nowMs) {
			bumpedWorkers[req.ID] = struct{}{}
			logging.Module("api").Info("inbound auto-disabled", "op", "inbound.auto_disable", "inbound_id", ib.ID, "worker_id", req.ID, "used_bytes", ib.Up+ib.Down, "total_bytes", ib.TotalGB)
		}
	}

	if s.dirtyMemberTraffic == nil {
		s.dirtyMemberTraffic = make(map[memberTrafficBucketKey]protocol.TrafficCounter)
	}
	addMemberTraffic := func(memberID, inboundID string, up, down int64) {
		if memberID == "" || (up <= 0 && down <= 0) {
			return
		}
		bk := memberTrafficBucketKey{
			MemberID:  memberID,
			WorkerID:  req.ID,
			InboundID: inboundID,
			Hour:      hourKey,
		}
		cur := s.dirtyMemberTraffic[bk]
		cur.Up += up
		cur.Down += down
		s.dirtyMemberTraffic[bk] = cur
	}

	// Step A: attribute explicit cross-dimensional UserInbounds (e.g. Sing-box "{telemetryKey}|{inboundTag}").
	attributedByUser := make(map[string]protocol.TrafficCounter)
	for rawUIKey, delta := range req.Traffic.UserInbounds {
		if delta.Up <= 0 && delta.Down <= 0 {
			continue
		}
		sep := strings.LastIndex(rawUIKey, "|")
		if sep <= 0 {
			continue
		}
		uKey := strings.TrimSpace(rawUIKey[:sep])
		ibTag := strings.TrimSpace(rawUIKey[sep+1:])
		u := keyIndex[uKey]
		if u == nil {
			continue
		}
		ibID := ""
		if ib := inboundByTag[ibTag]; ib != nil {
			ibID = ib.ID
		}
		addMemberTraffic(u.ID, ibID, delta.Up, delta.Down)
		cur := attributedByUser[u.ID]
		cur.Up += delta.Up
		cur.Down += delta.Down
		attributedByUser[u.ID] = cur
	}

	// Step B: aggregate per-user counters via O(1) TelemetryKey lookup.
	userDeltaByID := make(map[string]protocol.TrafficCounter)
	if hasUserTraffic {
		for rawKey, uDelta := range req.Traffic.Users {
			if uDelta.Up <= 0 && uDelta.Down <= 0 {
				continue
			}
			u := keyIndex[strings.TrimSpace(rawKey)]
			if u == nil {
				continue
			}
			cur := userDeltaByID[u.ID]
			cur.Up += uDelta.Up
			cur.Down += uDelta.Down
			userDeltaByID[u.ID] = cur
		}
	}

	for _, u := range s.state.Users {
		if u == nil {
			continue
		}
		uDelta := userDeltaByID[u.ID]
		hasDelta := uDelta.Up > 0 || uDelta.Down > 0
		matchedWorkerInbounds := make([]*protocol.InboundSpec, 0, len(workerInbounds))
		for _, ib := range workerInbounds {
			if s.userAuthorizedForInboundLocked(u, ib, nowMs) {
				matchedWorkerInbounds = append(matchedWorkerInbounds, ib)
			}
		}
		if !hasDelta && len(matchedWorkerInbounds) == 0 {
			continue
		}
		if hasDelta {
			u.Up += uDelta.Up
			u.Down += uDelta.Down
			if !hasInboundMap {
				workerDeltaUp += uDelta.Up
				workerDeltaDown += uDelta.Down
			}
			if s.dirtyUsers != nil {
				s.dirtyUsers[u.ID] = true
			}
			// Attribute remaining Xray user traffic not already covered by UserInbounds.
			// When a user matches exactly 1 inbound on this worker, map directly to that inbound_id; otherwise keep worker-level ("").
			remUp := uDelta.Up - attributedByUser[u.ID].Up
			remDown := uDelta.Down - attributedByUser[u.ID].Down
			if remUp < 0 {
				remUp = 0
			}
			if remDown < 0 {
				remDown = 0
			}
			if remUp > 0 || remDown > 0 {
				mappedInboundID := ""
				if len(matchedWorkerInbounds) == 1 {
					mappedInboundID = matchedWorkerInbounds[0].ID
				}
				addMemberTraffic(u.ID, mappedInboundID, remUp, remDown)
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
			affectedWks := make(map[string]struct{})
			affectedWks[req.ID] = struct{}{}
			for _, ibID := range s.userAuthorizedInboundIDsLocked(u) {
				if ib := s.state.Inbounds[ibID]; ib != nil && ib.WorkerID != "" {
					affectedWks[ib.WorkerID] = struct{}{}
				}
			}
			tKey := u.EffectiveTelemetryKey()
			for wkID := range affectedWks {
				bumpedWorkers[wkID] = struct{}{}
			}
			s.kickUserOnWorkersLocked(u, affectedWks, "kick-quota", now)
			if s.dirtyUsers != nil {
				s.dirtyUsers[u.ID] = true
			}
			logging.Module("api").Info("user auto-disabled", "op", "user.auto_disable", "email", u.Email, "telemetry_key", tKey, "worker_id", req.ID, "quota_exceeded", quotaExceeded, "expired", expired, "used_bytes", u.Up+u.Down, "total_bytes", u.TotalGB)
		}
	}

	if workerDeltaUp > 0 || workerDeltaDown > 0 {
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
	var limitUsers []*protocol.UserSpec
	for _, u := range s.state.Users {
		if u != nil && u.Enable && u.MaxOnlineIPs > 0 && s.userHasActiveInboundOnWorkerLocked(u, req.ID) {
			limitUsers = append(limitUsers, u)
		}
	}
	if len(limitUsers) == 0 {
		return
	}
	onlineWorkers := make([]string, 0, len(s.state.Workers))
	for wkID := range s.state.Workers {
		if len(s.workerOnlineUserIPs[wkID]) > 0 && s.isWorkerOnlineLocked(wkID) {
			onlineWorkers = append(onlineWorkers, wkID)
		}
	}
	for _, u := range limitUsers {
		ipSet := make(map[string]struct{})
		for _, wkID := range onlineWorkers {
			for _, ip := range lookupOnlineIPsByUser(s.workerOnlineUserIPs[wkID], u) {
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
			slices.Sort(uniqueIPs)
			s.ipLimitStrikes[u.ID]++
			if s.ipLimitStrikes[u.ID] >= 2 {
				body := fmt.Sprintf("用户 %s 当前全网活跃 IP 数 %d（上限 %d）：%s", u.Email, len(uniqueIPs), u.MaxOnlineIPs, strings.Join(uniqueIPs, ", "))
				if strings.EqualFold(strings.TrimSpace(u.MaxIPAction), "disable") {
					u.Enable = false
					u.UpdatedAt = now.UTC().Format(time.RFC3339)
					if s.dirtyUsers == nil {
						s.dirtyUsers = make(map[string]bool)
					}
					s.dirtyUsers[u.ID] = true
					s.markDirtyTablesLocked(tableUsers)
					delete(s.ipLimitStrikes, u.ID)
					affected := s.affectedWorkersForInboundsLocked(s.userAuthorizedInboundIDsLocked(u))
					if bumpedWorkers != nil {
						for wkID := range affected {
							bumpedWorkers[wkID] = struct{}{}
						}
					}
					s.kickUserOnWorkersLocked(u, affected, "kick-maxip", now)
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

func (s *MasterServer) buildWorkerConfigSnapshotLocked(
	workerID string,
	now time.Time,
) workerConfigSnapshot {
	snap := workerConfigSnapshot{}
	snap.inbounds = make([]protocol.InboundSpec, 0)
	for _, ib := range s.state.Inbounds {
		if ib.WorkerID == workerID {
			snap.inbounds = append(snap.inbounds, s.materializeInboundLocked(ib, now))
		}
	}
	slices.SortFunc(snap.inbounds, func(a, b protocol.InboundSpec) int {
		if c := cmp.Compare(a.Port, b.Port); c != 0 {
			return c
		}
		return cmp.Compare(a.ID, b.ID)
	})
	snap.outbounds = s.compileWorkerOutboundsLocked(workerID)
	snap.balancers = s.compileWorkerBalancersLocked(workerID, snap.outbounds)
	snap.rules = s.compileWorkerRoutingRulesLocked(workerID, snap.outbounds, snap.balancers)
	if s.state.Observatory != nil {
		c := *s.state.Observatory
		c.SubjectSelector = append([]string(nil), s.state.Observatory.SubjectSelector...)
		snap.observatory = &c
	}
	return snap
}

func collectSelfSignedDomains(inbounds []protocol.InboundSpec, nowMs int64) []string {
	seen := make(map[string]struct{})
	var domains []string
	for _, ib := range inbounds {
		if !protocol.InboundActive(ib, nowMs) {
			continue
		}
		if !cores.IsClientless(ib.Core, ib.Protocol) && len(xraycfg.ActiveClients(ib, nowMs)) == 0 {
			continue
		}
		if !strings.EqualFold(strings.TrimSpace(ib.StreamSettings.Security), "tls") {
			continue
		}
		t := ib.StreamSettings.TLSSettings
		hasCertFiles := t != nil && strings.TrimSpace(t.CertFile) != "" && strings.TrimSpace(t.KeyFile) != ""
		hasCertPEM := t != nil && strings.TrimSpace(t.CertPEM) != "" && strings.TrimSpace(t.KeyPEM) != ""
		if hasCertFiles || hasCertPEM {
			continue
		}
		sni := "bing.com"
		if t != nil && strings.TrimSpace(t.ServerName) != "" {
			sni = strings.TrimSpace(t.ServerName)
		}
		safe := selfsigned.SanitizeDomain(sni)
		if _, ok := seen[safe]; !ok {
			seen[safe] = struct{}{}
			domains = append(domains, safe)
		}
	}
	if len(domains) == 0 {
		return nil
	}
	slices.Sort(domains)
	return domains
}

func renderWorkerConfigs(
	snap *workerConfigSnapshot,
	nowMs int64,
) (renderedConfig, renderedSingboxConfig string, portHoppingRules []protocol.PortHopRule, sniMuxConfigs []protocol.SniMuxConfig, selfSignedDomains []string, err error) {
	effectiveInbounds, muxConfigs := planWorkerSniMux(snap.inbounds)
	sniMuxConfigs = muxConfigs
	selfSignedDomains = collectSelfSignedDomains(effectiveInbounds, nowMs)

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
			logging.Module("worker").Error("worker xray config render failed", "op", "worker.render_xray", "err", err.Error())
			return "", "", nil, nil, nil, err
		}
		renderedConfig = cfg
	}
	if sbDrv, ok := cores.Get(cores.CoreSingbox); ok {
		sbCfg, err := sbDrv.RenderConfig(renderCtx)
		if err != nil {
			logging.Module("worker").Error("worker sing-box config render failed", "op", "worker.render_singbox", "err", err.Error())
			return "", "", nil, nil, nil, err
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
	slices.SortFunc(portHoppingRules, func(a, b protocol.PortHopRule) int {
		if c := cmp.Compare(a.Port, b.Port); c != 0 {
			return c
		}
		return cmp.Compare(a.Ranges, b.Ranges)
	})
	return renderedConfig, renderedSingboxConfig, portHoppingRules, sniMuxConfigs, selfSignedDomains, nil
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
	prevWSConnected := wk.WSConnected
	immediateChanged := s.mergeWorkerHeartbeatStatusLocked(wk, req, now, &pendingAlerts)
	s.recordWorkerMetricsSampleLocked(req.ID, now, req.Metrics)
	if s.hub != nil && s.hub.hasSession(req.ID) {
		wk.WSConnected = true
	}

	bumpedWorkers := make(map[string]struct{})
	s.recordWorkerTrafficLocked(wk, req, now, nowMs, bumpedWorkers, &pendingAlerts)
	// Evaluate per-user concurrent online IP limit across all online workers (2 consecutive over-limit strikes -> alert/auto-disable)
	s.evaluateWorkerOnlineIPLimitsLocked(req, now, bumpedWorkers, &pendingAlerts)
	s.maybeTriggerWorkerDDNSLocked(wk, now)
	if (!prevWSConnected && wk.WSConnected) || len(bumpedWorkers) > 0 {
		immediateChanged = true
	}

	if len(bumpedWorkers) > 0 {
		s.bumpWorkersLocked(bumpedWorkers, nowMs)
		s.markDirtyTablesLocked(tableWorkers | tableInbounds | tableUsers | tableTrafficHistory | tableNetDiagHistory)
		if err := s.saveStateLocked(); err != nil {
			s.mu.Unlock()
			return fmt.Errorf("failed to persist state: %w", err)
		}
	}
	s.mu.Unlock()

	eventMask := panelTopicTelemetry
	if immediateChanged {
		eventMask = panelTopicWorkers
	}
	if len(bumpedWorkers) > 0 {
		eventMask |= panelTopicResources
	}
	if req.Traffic != nil && (len(req.Traffic.Inbounds) > 0 || len(req.Traffic.Users) > 0) {
		eventMask |= panelTopicTraffic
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
	s.markDirtyTablesLocked(tableWorkers)
	if err := s.saveStateWithContextLocked(ctx); err != nil {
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

type preparedAutoSyncCert struct {
	domain  string
	certPEM []byte
	keyPEM  []byte
}

func (s *MasterServer) prepareAutoSyncCerts(reportedCerts []protocol.CertInfo) []preparedAutoSyncCert {
	s.mu.RLock()
	mgr := s.certStore
	if mgr == nil || len(s.state.ManagedCerts) == 0 {
		s.mu.RUnlock()
		return nil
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
	s.mu.RUnlock()

	if len(domains) == 0 {
		return nil
	}
	slices.Sort(domains)
	out := make([]preparedAutoSyncCert, 0, len(domains))
	for _, dom := range domains {
		certPEM, keyPEM, err := mgr.ReadCertPEM(dom)
		if err != nil || len(certPEM) == 0 || len(keyPEM) == 0 {
			continue
		}
		out = append(out, preparedAutoSyncCert{
			domain:  dom,
			certPEM: certPEM,
			keyPEM:  keyPEM,
		})
	}
	return out
}

func (s *MasterServer) prepareAutoSyncCertsForWorker(workerID string) []preparedAutoSyncCert {
	if strings.TrimSpace(workerID) == "" {
		return nil
	}
	s.mu.RLock()
	var reported []protocol.CertInfo
	if existing := s.state.Workers[workerID]; existing != nil {
		reported = append([]protocol.CertInfo(nil), existing.Certs...)
	}
	s.mu.RUnlock()
	return s.prepareAutoSyncCerts(reported)
}

func (s *MasterServer) applyPreparedAutoSyncCertsLocked(workerID string, reportedCerts []protocol.CertInfo, prepared []preparedAutoSyncCert) {
	if len(prepared) == 0 || strings.TrimSpace(workerID) == "" {
		return
	}
	hasReported := make(map[string]struct{}, len(reportedCerts))
	for _, c := range reportedCerts {
		if d := strings.ToLower(strings.TrimSpace(c.Domain)); d != "" {
			hasReported[d] = struct{}{}
		}
	}
	for _, item := range prepared {
		if _, ok := hasReported[item.domain]; ok {
			continue
		}
		meta := s.state.ManagedCerts[item.domain]
		if meta == nil || !meta.AutoSyncNewWorkers {
			continue
		}
		exists := false
		for _, id := range meta.TargetWorkerIDs {
			if id == workerID {
				exists = true
				break
			}
		}
		if !exists {
			meta.TargetWorkerIDs = append(meta.TargetWorkerIDs, workerID)
			slices.Sort(meta.TargetWorkerIDs)
			s.markDirtyTablesLocked(tableManagedCerts)
		}
		s.enqueuePendingCommandLocked(workerID, protocol.WorkerCommand{
			ID:        fmt.Sprintf("cmd-%d-%s-autosync", time.Now().UnixNano(), workerID),
			Action:    "sync_cert",
			Domain:    item.domain,
			CertPEM:   string(item.certPEM),
			KeyPEM:    string(item.keyPEM),
			CreatedAt: time.Now().UTC(),
		})
	}
}
