package agent

import (
	"fmt"
	"log"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/probe"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/agent/xraycfg"
)

func (s *MasterServer) validateRelayTargetLocked(entryWorkerID, rawTarget string) (string, int, string) {
	targetID := strings.TrimSpace(rawTarget)
	if targetID == "" {
		return "", 0, ""
	}
	if targetID == entryWorkerID {
		return "", http.StatusBadRequest, "relayTargetWorkerId cannot match entry workerId"
	}
	if _, ok := s.state.Workers[targetID]; !ok {
		return "", http.StatusNotFound, "relay target worker not found"
	}

	// Detect direct or transitive relay cycles (e.g. A -> B -> A or A -> B -> C -> A).
	adj := make(map[string]map[string]struct{})
	for _, ib := range s.state.Inbounds {
		if ib == nil || strings.TrimSpace(ib.RelayTargetWorkerID) == "" {
			continue
		}
		if adj[ib.WorkerID] == nil {
			adj[ib.WorkerID] = make(map[string]struct{})
		}
		adj[ib.WorkerID][ib.RelayTargetWorkerID] = struct{}{}
	}

	visited := map[string]bool{targetID: true}
	queue := []string{targetID}
	for len(queue) > 0 {
		curr := queue[0]
		queue = queue[1:]
		for next := range adj[curr] {
			if next == entryWorkerID {
				return "", http.StatusBadRequest, fmt.Sprintf("检测到跨机中转环路：目标主机 %s 已直接或间接中转至 %s", targetID, entryWorkerID)
			}
			if !visited[next] {
				visited[next] = true
				queue = append(queue, next)
			}
		}
	}

	return targetID, 0, ""
}

func (s *MasterServer) findRelayDependentsLocked(ib *protocol.InboundSpec) []string {
	if ib == nil {
		return nil
	}
	var deps []string
	for _, other := range s.state.Inbounds {
		if other == nil || other.ID == ib.ID {
			continue
		}
		if other.RelayTargetWorkerID != ib.WorkerID {
			continue
		}
		if other.RelayLandingInboundID == ib.ID ||
			(other.RelayLandingInboundID == "" && strings.HasPrefix(ib.Tag, "relay-in-")) {
			label := strings.TrimSpace(other.Remark)
			if label == "" {
				label = other.ID
			}
			deps = append(deps, label)
		}
	}
	sort.Strings(deps)
	return deps
}

func inboundUsesTCPUDP(ib protocol.InboundSpec) (tcp bool, udp bool) {
	proto := strings.ToLower(strings.TrimSpace(ib.Protocol))
	netType := strings.ToLower(strings.TrimSpace(ib.StreamSettings.Network))
	switch proto {
	case "hysteria2", "tuic", "wireguard":
		return false, true
	case "shadowsocks":
		n := strings.ToLower(strings.TrimSpace(ib.SSNetwork))
		if n == "tcp" {
			return true, false
		}
		if n == "udp" {
			return false, true
		}
		return true, true
	case "dokodemo-door":
		n := "tcp,udp"
		if ib.TunnelSettings != nil && strings.TrimSpace(ib.TunnelSettings.Network) != "" {
			n = strings.ToLower(strings.TrimSpace(ib.TunnelSettings.Network))
		}
		return strings.Contains(n, "tcp"), strings.Contains(n, "udp")
	case "mixed":
		udp := ib.MixedSettings != nil && ib.MixedSettings.UDP
		return true, udp
	default:
		if netType == "kcp" || netType == "udp" {
			return false, true
		}
		return true, false
	}
}

func (s *MasterServer) validatePortConflictLocked(workerID, excludeInboundID string, cand protocol.InboundSpec) (int, string) {
	tcp, udp := inboundUsesTCPUDP(cand)
	if tcp && (cand.Port == 10085 || cand.Port == 10086) {
		return http.StatusConflict, fmt.Sprintf("端口 %d 为内核本地 API 保留端口（Xray 10085 / sing-box 10086），请改用其他端口", cand.Port)
	}
	candMux := cand.SniMux && tcp && supportsSniMux(cand.Protocol, cand.StreamSettings.Security)
	candSNIs := extractInboundSNIs(cand)
	candTag := strings.TrimSpace(cand.Tag)

	for _, other := range s.state.Inbounds {
		if other == nil || other.ID == excludeInboundID || other.WorkerID != workerID {
			continue
		}
		if candTag != "" && strings.EqualFold(strings.TrimSpace(other.Tag), candTag) {
			return http.StatusConflict, fmt.Sprintf("入站 Tag %q 已在当前主机存在，请使用唯一的 Tag", candTag)
		}
		if !other.Enabled {
			continue
		}
		if other.Port != cand.Port {
			continue
		}
		otherName := strings.TrimSpace(other.Remark)
		if otherName == "" {
			otherName = other.Tag
		}
		oTCP, oUDP := inboundUsesTCPUDP(*other)
		if tcp && oTCP {
			otherMux := other.SniMux && supportsSniMux(other.Protocol, other.StreamSettings.Security)
			if candMux && otherMux {
				otherSNIs := extractInboundSNIs(*other)
				if len(candSNIs) == 0 || len(otherSNIs) == 0 {
					return http.StatusConflict, formatSniMuxConflict(otherName, cand.Port, "开启同端口 SNI 复用时，两侧入站都必须填写非空的 TLS ServerName 或 REALITY serverNames")
				}
				if dup := findSNIOverlap(candSNIs, otherSNIs); dup != "" {
					return http.StatusConflict, formatSniMuxConflict(otherName, cand.Port, "检测到重复 SNI 域名 "+dup)
				}
				continue
			}
			return http.StatusConflict, fmt.Sprintf("端口冲突：当前主机已存在启用中的入站「%s」占用了端口 %d", otherName, cand.Port)
		}
		if udp && oUDP {
			return http.StatusConflict, fmt.Sprintf("端口冲突：当前主机已存在启用中的 UDP 入站「%s」占用了端口 %d", otherName, cand.Port)
		}
	}
	return 0, ""
}

func (s *MasterServer) handleInbounds(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		now := time.Now()
		s.mu.RLock()
		list := make([]protocol.InboundSpec, 0, len(s.state.Inbounds))
		for _, ib := range s.state.Inbounds {
			list = append(list, s.materializeInboundLocked(ib, now))
		}
		s.mu.RUnlock()
		sort.Slice(list, func(i, j int) bool { return list[i].CreatedAt > list[j].CreatedAt })
		writeJSON(w, http.StatusOK, map[string]any{"success": true, "inbounds": list})

	case http.MethodPost:
		var req protocol.UpsertInboundRequest
		if !decodeJSON(w, r, &req) {
			return
		}
		if strings.TrimSpace(req.WorkerID) == "" {
			writeError(w, http.StatusBadRequest, "workerId is required")
			return
		}

		s.mu.Lock()
		wk, exists := s.state.Workers[req.WorkerID]
		if !exists {
			s.mu.Unlock()
			writeError(w, http.StatusNotFound, "worker not found")
			return
		}

		ib, err := normalizeInboundSpec(req, nil, wk.Name)
		if err != nil {
			s.mu.Unlock()
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if ib.Enabled {
			if code, msg := s.validatePortConflictLocked(wk.ID, "", *ib); msg != "" {
				s.mu.Unlock()
				writeError(w, code, msg)
				return
			}
		}
		targetRelayID, statusCode, errMsg := s.validateRelayTargetLocked(wk.ID, req.RelayTargetWorkerID)
		if errMsg != "" {
			s.mu.Unlock()
			writeError(w, statusCode, errMsg)
			return
		}

		s.state.Inbounds[ib.ID] = ib
		relayInfo, err := s.reconcileInboundRelayLocked(ib, "", targetRelayID)
		if err != nil {
			delete(s.state.Inbounds, ib.ID)
			s.mu.Unlock()
			writeInternalError(w, http.StatusInternalServerError, "inbounds.create.reconcile_relay", err, "failed to configure inbound relay")
			return
		}
		now := time.Now()
		s.state.Versions[wk.ID]++
		ver := s.state.Versions[wk.ID]
		s.activeSnapshot[wk.ID] = s.workerActiveSignatureLocked(wk.ID, now.UnixMilli())
		mat := s.materializeInboundLocked(ib, now)
		if !s.persistOrAbortLocked(w, r) {
			return
		}
		s.mu.Unlock()

		log.Printf("[master] created inbound %s (%s/%s/%s :%d, clients=%d, relay=%q) on worker %s (v%d)",
			mat.ID, mat.Protocol, mat.StreamSettings.Network, mat.StreamSettings.Security, mat.Port, len(mat.Clients), mat.RelayTargetWorkerID, wk.ID, ver)
		respPayload := map[string]any{
			"success":       true,
			"inbound":       mat,
			"configVersion": ver,
		}
		if relayInfo != nil {
			respPayload["relay"] = relayInfo
		}
		writeJSON(w, http.StatusCreated, respPayload)

	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *MasterServer) handleInboundSubroutes(w http.ResponseWriter, r *http.Request) {
	rel := strings.TrimPrefix(r.URL.Path, "/api/v1/inbounds/")
	parts := strings.Split(strings.Trim(rel, "/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		writeError(w, http.StatusBadRequest, "missing inbound id")
		return
	}
	inboundID := parts[0]

	if len(parts) == 1 && inboundID == "batch" {
		s.handleInboundsBatch(w, r)
		return
	}
	if len(parts) == 1 && inboundID == "deploy-template" {
		s.handleDeployInboundTemplate(w, r)
		return
	}
	if len(parts) == 2 && parts[1] == "reset-traffic" {
		s.handleResetInboundTraffic(w, r, inboundID)
		return
	}
	if len(parts) == 2 && parts[1] == "toggle" {
		s.handleToggleInbound(w, r, inboundID)
		return
	}
	if len(parts) >= 2 && parts[1] == "clients" {
		clientID := ""
		if len(parts) >= 3 {
			clientID = parts[2]
		}
		if len(parts) == 4 && parts[3] == "reset-traffic" {
			s.handleResetClientTraffic(w, r, inboundID, clientID)
			return
		}
		s.handleInboundClientOp(w, r, inboundID, clientID)
		return
	}

	switch r.Method {
	case http.MethodGet:
		now := time.Now()
		s.mu.RLock()
		ib, exists := s.state.Inbounds[inboundID]
		if !exists {
			s.mu.RUnlock()
			writeError(w, http.StatusNotFound, "inbound not found")
			return
		}
		cp := s.materializeInboundLocked(ib, now)
		s.mu.RUnlock()
		writeJSON(w, http.StatusOK, map[string]any{"success": true, "inbound": cp})

	case http.MethodPut:
		var req protocol.UpsertInboundRequest
		if !decodeJSON(w, r, &req) {
			return
		}
		s.mu.Lock()
		existing, exists := s.state.Inbounds[inboundID]
		if !exists {
			s.mu.Unlock()
			writeError(w, http.StatusNotFound, "inbound not found")
			return
		}
		if strings.TrimSpace(req.WorkerID) == "" {
			req.WorkerID = existing.WorkerID
		}
		wk, wkOk := s.state.Workers[req.WorkerID]
		if !wkOk {
			s.mu.Unlock()
			writeError(w, http.StatusNotFound, "worker not found")
			return
		}
		oldWorkerID := existing.WorkerID
		targetRelayID, statusCode, errMsg := s.validateRelayTargetLocked(wk.ID, req.RelayTargetWorkerID)
		if errMsg != "" {
			s.mu.Unlock()
			writeError(w, statusCode, errMsg)
			return
		}
		updated, err := normalizeInboundSpec(req, existing, wk.Name)
		if err != nil {
			s.mu.Unlock()
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if updated.Enabled {
			if code, msg := s.validatePortConflictLocked(wk.ID, inboundID, *updated); msg != "" {
				s.mu.Unlock()
				writeError(w, code, msg)
				return
			}
		}
		relayInfo, err := s.reconcileInboundRelayLocked(updated, oldWorkerID, targetRelayID)
		if err != nil {
			s.mu.Unlock()
			writeInternalError(w, http.StatusInternalServerError, "inbounds.update.reconcile_relay", err, "failed to update inbound relay")
			return
		}
		s.state.Inbounds[inboundID] = updated
		s.state.Versions[wk.ID]++
		ver := s.state.Versions[wk.ID]
		now := time.Now()
		nowMs := now.UnixMilli()
		s.activeSnapshot[wk.ID] = s.workerActiveSignatureLocked(wk.ID, nowMs)
		if oldWorkerID != wk.ID {
			s.state.Versions[oldWorkerID]++
			s.activeSnapshot[oldWorkerID] = s.workerActiveSignatureLocked(oldWorkerID, nowMs)
		}
		mat := s.materializeInboundLocked(updated, now)
		if !s.persistOrAbortLocked(w, r) {
			return
		}
		s.mu.Unlock()

		log.Printf("[master] updated inbound %s on worker %s (v%d, relay=%q)", inboundID, wk.ID, ver, mat.RelayTargetWorkerID)
		respPayload := map[string]any{
			"success":       true,
			"inbound":       mat,
			"configVersion": ver,
		}
		if relayInfo != nil {
			respPayload["relay"] = relayInfo
		}
		writeJSON(w, http.StatusOK, respPayload)

	case http.MethodDelete:
		s.mu.Lock()
		ib, exists := s.state.Inbounds[inboundID]
		if !exists {
			s.mu.Unlock()
			writeError(w, http.StatusNotFound, "inbound not found")
			return
		}
		if deps := s.findRelayDependentsLocked(ib); len(deps) > 0 {
			s.mu.Unlock()
			writeError(w, http.StatusConflict, fmt.Sprintf("该入站正被跨机中转入口 [%s] 作为落地节点引用，请先解除对应中转后再删除", strings.Join(deps, ", ")))
			return
		}
		deletedClients := append([]protocol.ClientSpec(nil), ib.Clients...)
		delete(s.state.Inbounds, inboundID)
		s.pruneInboundsFromUsersLocked([]string{inboundID})
		s.pruneInboundsFromHostsLocked([]string{inboundID})
		workerID := ib.WorkerID
		s.removeRelayRuleLocked(workerID, inboundID)
		s.state.Versions[workerID]++
		ver := s.state.Versions[workerID]
		s.activeSnapshot[workerID] = s.workerActiveSignatureLocked(workerID, time.Now().UnixMilli())
		if !s.persistOrAbortLocked(w, r) {
			return
		}
		s.mu.Unlock()

		log.Printf("[master] deleted inbound %s from worker %s (v%d)", inboundID, workerID, ver)
		writeJSON(w, http.StatusOK, map[string]any{
			"success":        true,
			"deletedId":      inboundID,
			"deletedClients": deletedClients,
			"configVersion":  ver,
		})

	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *MasterServer) handleInboundClientOp(w http.ResponseWriter, r *http.Request, inboundID, clientID string) {
	switch r.Method {
	case http.MethodPost:
		var req protocol.ClientSpec
		if !decodeJSON(w, r, &req) {
			return
		}
		s.mu.Lock()
		ib, exists := s.state.Inbounds[inboundID]
		if !exists {
			s.mu.Unlock()
			writeError(w, http.StatusNotFound, "inbound not found")
			return
		}
		nc, err := normalizeClientSpec(req, ib.Protocol, ib.Method, ib.StreamSettings, fmt.Sprintf("%s-%d", ib.Remark, len(ib.Clients)+1))
		if err != nil {
			s.mu.Unlock()
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		now := time.Now()
		ib.Clients = append(ib.Clients, nc)
		ib.UpdatedAt = now.UTC().Format(time.RFC3339)
		s.hydrateShareLinksLocked(ib)
		s.state.Versions[ib.WorkerID]++
		ver := s.state.Versions[ib.WorkerID]
		s.activeSnapshot[ib.WorkerID] = s.workerActiveSignatureLocked(ib.WorkerID, now.UnixMilli())
		if !s.persistOrAbortLocked(w, r) {
			return
		}
		mat := s.materializeInboundLocked(ib, now)
		clientSnap := ib.Clients[len(ib.Clients)-1]
		s.mu.Unlock()

		writeJSON(w, http.StatusCreated, map[string]any{
			"success":       true,
			"inbound":       mat,
			"client":        clientSnap,
			"configVersion": ver,
		})

	case http.MethodPut:
		if clientID == "" {
			writeError(w, http.StatusBadRequest, "missing client id")
			return
		}
		var req protocol.ClientSpec
		if !decodeJSON(w, r, &req) {
			return
		}
		s.mu.Lock()
		ib, exists := s.state.Inbounds[inboundID]
		if !exists {
			s.mu.Unlock()
			writeError(w, http.StatusNotFound, "inbound not found")
			return
		}
		foundIdx := -1
		for i := range ib.Clients {
			if ib.Clients[i].ID == clientID {
				foundIdx = i
				break
			}
		}
		if foundIdx == -1 {
			s.mu.Unlock()
			writeError(w, http.StatusNotFound, "client not found")
			return
		}
		req.ID = clientID
		nc, err := normalizeClientSpec(req, ib.Protocol, ib.Method, ib.StreamSettings, ib.Clients[foundIdx].Email)
		if err != nil {
			s.mu.Unlock()
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		now := time.Now()
		nc.Up = ib.Clients[foundIdx].Up
		nc.Down = ib.Clients[foundIdx].Down
		if ib.Clients[foundIdx].LastResetAt > 0 {
			nc.LastResetAt = ib.Clients[foundIdx].LastResetAt
		}
		if nc.ResetDay > 0 && nc.LastResetAt == 0 {
			nc.LastResetAt = now.UnixMilli()
		}
		if nc.Enable {
			nc.QuotaDisabled = false
		} else {
			nc.QuotaDisabled = ib.Clients[foundIdx].QuotaDisabled
		}
		ib.Clients[foundIdx] = nc
		ib.UpdatedAt = now.UTC().Format(time.RFC3339)
		s.hydrateShareLinksLocked(ib)
		s.state.Versions[ib.WorkerID]++
		ver := s.state.Versions[ib.WorkerID]
		s.activeSnapshot[ib.WorkerID] = s.workerActiveSignatureLocked(ib.WorkerID, now.UnixMilli())
		if !s.persistOrAbortLocked(w, r) {
			return
		}
		mat := s.materializeInboundLocked(ib, now)
		clientSnap := ib.Clients[foundIdx]
		s.mu.Unlock()

		writeJSON(w, http.StatusOK, map[string]any{
			"success":       true,
			"inbound":       mat,
			"client":        clientSnap,
			"configVersion": ver,
		})

	case http.MethodDelete:
		if clientID == "" {
			writeError(w, http.StatusBadRequest, "missing client id")
			return
		}
		s.mu.Lock()
		ib, exists := s.state.Inbounds[inboundID]
		if !exists {
			s.mu.Unlock()
			writeError(w, http.StatusNotFound, "inbound not found")
			return
		}
		foundIdx := -1
		for i := range ib.Clients {
			if ib.Clients[i].ID == clientID {
				foundIdx = i
				break
			}
		}
		if foundIdx == -1 {
			s.mu.Unlock()
			writeError(w, http.StatusNotFound, "client not found")
			return
		}
		now := time.Now()
		ib.Clients = append(ib.Clients[:foundIdx], ib.Clients[foundIdx+1:]...)
		ib.UpdatedAt = now.UTC().Format(time.RFC3339)
		s.hydrateShareLinksLocked(ib)
		s.state.Versions[ib.WorkerID]++
		ver := s.state.Versions[ib.WorkerID]
		s.activeSnapshot[ib.WorkerID] = s.workerActiveSignatureLocked(ib.WorkerID, now.UnixMilli())
		if !s.persistOrAbortLocked(w, r) {
			return
		}
		mat := s.materializeInboundLocked(ib, now)
		s.mu.Unlock()

		writeJSON(w, http.StatusOK, map[string]any{
			"success":         true,
			"inbound":         mat,
			"deletedClientId": clientID,
			"configVersion":   ver,
		})

	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *MasterServer) handleResetInboundTraffic(w http.ResponseWriter, r *http.Request, inboundID string) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	s.mu.Lock()
	ib, exists := s.state.Inbounds[inboundID]
	if !exists {
		s.mu.Unlock()
		writeError(w, http.StatusNotFound, "inbound not found")
		return
	}
	ib.Up = 0
	ib.Down = 0
	now := time.Now()
	nowMs := now.UnixMilli()
	if isInternalRelayInbound(ib) {
		for i := range ib.Clients {
			ib.Clients[i].Up = 0
			ib.Clients[i].Down = 0
			ib.Clients[i].QuotaDisabled = false
			if ib.Clients[i].ResetDay > 0 {
				ib.Clients[i].LastResetAt = nowMs
			}
		}
	}
	ib.UpdatedAt = now.UTC().Format(time.RFC3339)
	if !s.persistOrAbortLocked(w, r) {
		return
	}
	mat := s.materializeInboundLocked(ib, now)
	s.mu.Unlock()

	log.Printf("[master] reset traffic for inbound %s", inboundID)
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "inbound": mat})
}

func (s *MasterServer) handleResetClientTraffic(w http.ResponseWriter, r *http.Request, inboundID, clientID string) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var body struct {
		ReEnable bool `json:"reEnable"`
	}
	_ = decodeOptionalJSON(r, &body)

	s.mu.Lock()
	ib, exists := s.state.Inbounds[inboundID]
	if !exists {
		s.mu.Unlock()
		writeError(w, http.StatusNotFound, "inbound not found")
		return
	}
	foundIdx := -1
	for i := range ib.Clients {
		if ib.Clients[i].ID == clientID {
			foundIdx = i
			break
		}
	}
	if foundIdx == -1 {
		s.mu.Unlock()
		writeError(w, http.StatusNotFound, "client not found")
		return
	}

	c := &ib.Clients[foundIdx]
	c.Up = 0
	c.Down = 0
	c.QuotaDisabled = false
	now := time.Now()
	nowMs := now.UnixMilli()
	if c.ResetDay > 0 {
		c.LastResetAt = nowMs
	}
	bumped := false
	if body.ReEnable && !c.Enable && (c.ExpiryTime == 0 || c.ExpiryTime > nowMs) {
		c.Enable = true
		s.state.Versions[ib.WorkerID]++
		s.activeSnapshot[ib.WorkerID] = s.workerActiveSignatureLocked(ib.WorkerID, nowMs)
		bumped = true
	}
	ib.UpdatedAt = now.UTC().Format(time.RFC3339)
	s.hydrateShareLinksLocked(ib)
	if !s.persistOrAbortLocked(w, r) {
		return
	}
	ver := s.state.Versions[ib.WorkerID]
	mat := s.materializeInboundLocked(ib, now)
	clientSnap := ib.Clients[foundIdx]
	s.mu.Unlock()

	log.Printf("[master] reset traffic for client %s in inbound %s (reEnabled=%v)", clientSnap.Email, inboundID, bumped)
	writeJSON(w, http.StatusOK, map[string]any{
		"success":       true,
		"inbound":       mat,
		"client":        clientSnap,
		"configVersion": ver,
	})
}

func (s *MasterServer) handleRealityKeyPair(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost && r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	priv, pub, err := xraycfg.GenerateRealityKeyPair()
	if err != nil {
		writeInternalError(w, http.StatusInternalServerError, "xray.reality_keypair", err, "failed to generate reality keypair")
		return
	}
	sid, _ := xraycfg.GenerateShortID()
	writeJSON(w, http.StatusOK, map[string]any{
		"success":    true,
		"privateKey": priv,
		"publicKey":  pub,
		"shortId":    sid,
	})
}

func (s *MasterServer) handleWireguardKeyPair(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost && r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	priv, pub, err := xraycfg.GenerateWireguardKeyPair()
	if err != nil {
		writeInternalError(w, http.StatusInternalServerError, "xray.wireguard_keypair", err, "failed to generate wireguard keypair")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success":    true,
		"privateKey": priv,
		"publicKey":  pub,
	})
}

func (s *MasterServer) handleRealityScan(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req protocol.RealityScanRequest
	if !decodeJSON(w, r, &req) {
		return
	}

	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode == "" {
		if strings.TrimSpace(req.Target) != "" && len(req.Targets) == 0 {
			mode = "single"
		} else {
			mode = "discover"
		}
	}

	if mode == "single" {
		res, err := probe.ScanRealityTarget(r.Context(), req.Target, req.SNI, req.Xver, req.AllowPrivate)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"success": true,
			"mode":    "single",
			"result":  res,
			"results": []protocol.RealityScanResult{res},
		})
		return
	}

	inputs := req.Targets
	if len(inputs) == 0 && strings.TrimSpace(req.Target) != "" {
		inputs = []string{req.Target}
	}
	results := probe.ScanRealityCandidates(r.Context(), inputs, req.AllowPrivate)
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"mode":    "discover",
		"results": results,
	})
}

func (s *MasterServer) handleUUID(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	uuid, err := xraycfg.GenerateUUIDv4()
	if err != nil {
		writeInternalError(w, http.StatusInternalServerError, "xray.uuid", err, "failed to generate uuid")
		return
	}
	sid, _ := xraycfg.GenerateShortID()
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"uuid":    uuid,
		"shortId": sid,
	})
}

func (s *MasterServer) handleProbe(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req protocol.ProbeRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if len(req.Targets) == 0 {
		writeError(w, http.StatusBadRequest, "targets cannot be empty")
		return
	}
	if len(req.Targets) > 100 {
		writeError(w, http.StatusBadRequest, "max 100 targets per probe")
		return
	}
	timeout := time.Duration(req.TimeoutMs) * time.Millisecond
	speedTimeout := time.Duration(req.SpeedTimeoutMs) * time.Millisecond
	cores := probe.DetectAllCores(probe.DetectOptions{
		ExplicitBin:     s.probeCoreBin,
		ExplicitXrayBin: s.probeXrayBin,
		DataDir:         s.dataDir,
	})
	results := probe.RunWithOptions(r.Context(), req.Targets, probe.Options{
		CoreBin:      s.probeCoreBin,
		XrayBin:      s.probeXrayBin,
		DataDir:      s.dataDir,
		Engine:       req.Engine,
		Mode:         req.Mode,
		TestURL:      req.TestURL,
		DownloadURL:  req.DownloadURL,
		Timeout:      timeout,
		SpeedTimeout: speedTimeout,
		Concurrency:  req.Concurrency,
	})
	usedEngines := make([]string, 0, 2)
	seenEngine := make(map[string]bool, 2)
	for _, item := range results {
		if item.CoreEngine != "" && !seenEngine[item.CoreEngine] {
			seenEngine[item.CoreEngine] = true
			usedEngines = append(usedEngines, item.CoreEngine)
		}
	}
	probeCoreSummary := strings.Join(usedEngines, " + ")
	if probeCoreSummary == "" {
		if c, ok := cores[probe.EngineSingBox]; ok {
			probeCoreSummary = c.Engine
		} else if c, ok := cores[probe.EngineXray]; ok {
			probeCoreSummary = c.Engine
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success":   true,
		"probeCore": probeCoreSummary,
		"results":   results,
	})
}

func (s *MasterServer) handleToggleInbound(w http.ResponseWriter, r *http.Request, inboundID string) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		Enabled *bool `json:"enabled"`
	}
	_ = decodeOptionalJSON(r, &req)

	s.mu.Lock()
	ib, exists := s.state.Inbounds[inboundID]
	if !exists {
		s.mu.Unlock()
		writeError(w, http.StatusNotFound, "inbound not found")
		return
	}
	nextEnabled := !ib.Enabled
	if req.Enabled != nil {
		nextEnabled = *req.Enabled
	}
	if nextEnabled {
		if code, msg := s.validatePortConflictLocked(ib.WorkerID, ib.ID, *ib); msg != "" {
			s.mu.Unlock()
			writeError(w, code, msg)
			return
		}
	}
	now := time.Now()
	ib.Enabled = nextEnabled
	ib.UpdatedAt = now.UTC().Format(time.RFC3339)
	s.state.Versions[ib.WorkerID]++
	ver := s.state.Versions[ib.WorkerID]
	s.activeSnapshot[ib.WorkerID] = s.workerActiveSignatureLocked(ib.WorkerID, now.UnixMilli())
	if !s.persistOrAbortLocked(w, r) {
		return
	}
	cp := s.materializeInboundLocked(ib, now)
	s.mu.Unlock()

	log.Printf("[master] toggled inbound %s enabled=%v on worker %s (v%d)", inboundID, cp.Enabled, cp.WorkerID, ver)
	writeJSON(w, http.StatusOK, map[string]any{
		"success":       true,
		"inbound":       cp,
		"configVersion": ver,
	})
}

func (s *MasterServer) handleInboundsBatch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		Action string   `json:"action"` // enable | disable | delete
		IDs    []string `json:"ids"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	action := strings.ToLower(strings.TrimSpace(req.Action))
	switch action {
	case "enable", "disable", "delete":
	default:
		writeError(w, http.StatusBadRequest, "invalid batch action (use enable, disable, delete)")
		return
	}

	seen := make(map[string]bool)
	ids := make([]string, 0, len(req.IDs))
	for _, raw := range req.IDs {
		id := strings.TrimSpace(raw)
		if id != "" && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		writeError(w, http.StatusBadRequest, "ids cannot be empty")
		return
	}

	s.mu.Lock()
	now := time.Now()
	nowMs := now.UnixMilli()
	affectedWorkers := make(map[string]bool)
	updatedInbounds := make([]protocol.InboundSpec, 0)
	deletedIDs := make([]string, 0)
	errs := make([]string, 0)

	for _, id := range ids {
		ib, exists := s.state.Inbounds[id]
		if !exists {
			continue
		}
		switch action {
		case "enable":
			if !ib.Enabled {
				if _, msg := s.validatePortConflictLocked(ib.WorkerID, ib.ID, *ib); msg != "" {
					errs = append(errs, msg)
					continue
				}
				ib.Enabled = true
				ib.UpdatedAt = now.UTC().Format(time.RFC3339)
				affectedWorkers[ib.WorkerID] = true
			}
			updatedInbounds = append(updatedInbounds, s.materializeInboundLocked(ib, now))

		case "disable":
			if ib.Enabled {
				ib.Enabled = false
				ib.UpdatedAt = now.UTC().Format(time.RFC3339)
				affectedWorkers[ib.WorkerID] = true
			}
			updatedInbounds = append(updatedInbounds, s.materializeInboundLocked(ib, now))

		case "delete":
			if deps := s.findRelayDependentsLocked(ib); len(deps) > 0 {
				errs = append(errs, fmt.Sprintf("入站「%s」正被中转入口 [%s] 引用", ib.Remark, strings.Join(deps, ", ")))
				continue
			}
			delete(s.state.Inbounds, id)
			s.pruneInboundsFromUsersLocked([]string{id})
			s.pruneInboundsFromHostsLocked([]string{id})
			s.removeRelayRuleLocked(ib.WorkerID, id)
			affectedWorkers[ib.WorkerID] = true
			deletedIDs = append(deletedIDs, id)
		}
	}

	if len(affectedWorkers) == 0 && len(updatedInbounds) == 0 && len(deletedIDs) == 0 && len(errs) > 0 {
		s.mu.Unlock()
		writeError(w, http.StatusConflict, strings.Join(errs, "；"))
		return
	}

	for workerID := range affectedWorkers {
		s.state.Versions[workerID]++
		s.activeSnapshot[workerID] = s.workerActiveSignatureLocked(workerID, nowMs)
	}
	if len(affectedWorkers) > 0 {
		if !s.persistOrAbortLocked(w, r) {
			return
		}
	}
	s.mu.Unlock()

	log.Printf("[master] batch inbound action=%s workers=%d updated=%d deleted=%d errors=%d",
		action, len(affectedWorkers), len(updatedInbounds), len(deletedIDs), len(errs))
	writeJSON(w, http.StatusOK, map[string]any{
		"success":         true,
		"action":          action,
		"updatedInbounds": updatedInbounds,
		"deletedIds":      deletedIDs,
		"errors":          errs,
	})
}
