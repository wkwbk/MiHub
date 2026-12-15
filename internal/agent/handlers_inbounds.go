package agent

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"time"

	certstore "github.com/wkwbk/MiHub/internal/agent/certmgr/store"
	"github.com/wkwbk/MiHub/internal/agent/cores"
	"github.com/wkwbk/MiHub/internal/agent/probe"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/agent/realityscan"
	"github.com/wkwbk/MiHub/internal/agent/xraycfg"
	"github.com/wkwbk/MiHub/internal/logging"
)

func (s *MasterServer) resolveManagedCertForInbound(rawDomain string) (string, []byte, []byte, int, error) {
	dom := strings.ToLower(strings.TrimSpace(rawDomain))
	if dom == "" {
		return "", nil, nil, 0, nil
	}
	if err := certstore.ValidateCertDomain(dom); err != nil {
		return "", nil, nil, http.StatusBadRequest, err
	}
	s.mu.RLock()
	certMgr := s.certStore
	s.mu.RUnlock()
	if certMgr == nil {
		return "", nil, nil, http.StatusInternalServerError, fmt.Errorf("certificate manager unavailable")
	}
	certPEM, keyPEM, err := certMgr.ReadCertPEM(dom)
	if err != nil || len(certPEM) == 0 || len(keyPEM) == 0 {
		return "", nil, nil, http.StatusNotFound, fmt.Errorf("managed certificate %q not found on master", dom)
	}
	return dom, certPEM, keyPEM, 0, nil
}

func applyManagedCertToInboundSpec(ib *protocol.InboundSpec, wk *protocol.WorkerInfo, dom string) {
	if ib == nil || dom == "" {
		return
	}
	if ib.StreamSettings.Security == "" || ib.StreamSettings.Security == "none" {
		ib.StreamSettings.Security = "tls"
	}
	if ib.StreamSettings.TLSSettings == nil {
		ib.StreamSettings.TLSSettings = &protocol.TLSSettings{}
	}
	baseCertDir := "./certs"
	if wk != nil {
		for _, c := range wk.Certs {
			if cf := strings.TrimSpace(c.CertFile); cf != "" {
				baseCertDir = filepath.Dir(filepath.Dir(cf))
				break
			}
		}
	}
	safeDir := certstore.SafeDomainDir(dom)
	ib.StreamSettings.TLSSettings.CertFile = filepath.Join(baseCertDir, safeDir, "fullchain.pem")
	ib.StreamSettings.TLSSettings.KeyFile = filepath.Join(baseCertDir, safeDir, "privkey.pem")
	ib.StreamSettings.TLSSettings.CertPEM = ""
	ib.StreamSettings.TLSSettings.KeyPEM = ""
	ib.StreamSettings.TLSSettings.AllowInsecure = false
	if strings.TrimSpace(ib.StreamSettings.TLSSettings.ServerName) == "" {
		if strings.HasPrefix(dom, "*.") {
			ib.StreamSettings.TLSSettings.ServerName = "node." + strings.TrimPrefix(dom, "*.")
		} else {
			ib.StreamSettings.TLSSettings.ServerName = dom
		}
	}
}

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
		if other.RelayLandingInboundID == ib.ID {
			label := strings.TrimSpace(other.Remark)
			if label == "" {
				label = other.ID
			}
			deps = append(deps, label)
		}
	}
	slices.Sort(deps)
	return deps
}

func inboundUsesTCPUDP(ib protocol.InboundSpec) (tcp bool, udp bool) {
	proto := strings.ToLower(strings.TrimSpace(ib.Protocol))
	netType := strings.ToLower(strings.TrimSpace(ib.StreamSettings.Network))
	switch proto {
	case "hysteria2", "hysteria", "tuic", "wireguard", "tailscale":
		return false, true
	case "masque":
		if strings.EqualFold(ib.Core, "sing-box") {
			return true, true
		}
		return false, true
	case "naive":
		n := ""
		if ib.ProtocolSettings != nil {
			if s, ok := ib.ProtocolSettings["network"].(string); ok {
				n = strings.ToLower(strings.TrimSpace(s))
			}
		}
		if n == "tcp" {
			return true, false
		}
		if n == "udp" {
			return false, true
		}
		return true, true
	case "direct":
		n := ""
		if ib.ProtocolSettings != nil {
			if s, ok := ib.ProtocolSettings["network"].(string); ok {
				n = strings.ToLower(strings.TrimSpace(s))
			}
		}
		if n == "tcp" {
			return true, false
		}
		if n == "udp" {
			return false, true
		}
		return true, true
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
	if tcp {
		if coreName, reserved := cores.ReservedPorts()[cand.Port]; reserved {
			return http.StatusConflict, fmt.Sprintf("端口 %d 为内核本地 API 保留端口（%s），请改用其他端口", cand.Port, coreName)
		}
	}
	candMux := cand.SniMux && tcp && cores.SupportsSniMux(cand.Core, cand.Protocol, cand.StreamSettings.Security)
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
			otherMux := other.SniMux && cores.SupportsSniMux(other.Core, other.Protocol, other.StreamSettings.Security)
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
		nowMs := now.UnixMilli()
		s.mu.RLock()
		list := make([]protocol.InboundSpec, 0, len(s.state.Inbounds))
		for _, ib := range s.state.Inbounds {
			cp := s.materializeInboundLocked(ib, now)
			if wk := s.state.Workers[ib.WorkerID]; wk != nil {
				cp.ReferencedProfiles = s.inboundReferencingProfilesLocked(wk, ib, nowMs)
			}
			list = append(list, cp)
		}
		s.mu.RUnlock()
		slices.SortFunc(list, func(a, b protocol.InboundSpec) int { return cmp.Compare(b.CreatedAt, a.CreatedAt) })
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

		managedDom, managedCertPEM, managedKeyPEM, certCode, certErr := s.resolveManagedCertForInbound(req.ManagedCertDomain)
		if certErr != nil {
			writeError(w, certCode, certErr.Error())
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
		if managedDom != "" {
			applyManagedCertToInboundSpec(ib, wk, managedDom)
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
			writeInternalError(w, r, http.StatusInternalServerError, "api", "inbounds.create.reconcile_relay", err, "failed to configure inbound relay", "inbound_id", ib.ID)
			return
		}
		if managedDom != "" {
			if _, _, syncErr := s.queueCertSyncLocked(managedDom, managedCertPEM, managedKeyPEM, []string{wk.ID}, false); syncErr != nil {
				delete(s.state.Inbounds, ib.ID)
				s.mu.Unlock()
				writeError(w, http.StatusInternalServerError, syncErr.Error())
				return
			}
		}
		now := time.Now()
		s.state.Versions[wk.ID]++
		ver := s.state.Versions[wk.ID]
		s.activeSnapshot[wk.ID] = s.workerActiveSignatureLocked(wk.ID, now.UnixMilli())
		mat := s.materializeInboundLocked(ib, now)
		s.markDirtyTablesLocked(tableInbounds | tableWorkerState)
		if !s.persistOrAbortLocked(w, r) {
			return
		}
		s.mu.Unlock()

		logging.L(r.Context(), "api").InfoContext(
			r.Context(),
			"inbound created",
			"op", "inbound.create",
			"inbound_id", mat.ID,
			"worker_id", wk.ID,
			"protocol", mat.Protocol,
			"network", mat.StreamSettings.Network,
			"security", mat.StreamSettings.Security,
			"port", mat.Port,
			"clients", len(mat.Clients),
			"relay_worker", mat.RelayTargetWorkerID,
			"version", ver,
		)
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
		if wk := s.state.Workers[ib.WorkerID]; wk != nil {
			cp.ReferencedProfiles = s.inboundReferencingProfilesLocked(wk, ib, now.UnixMilli())
		}
		s.mu.RUnlock()
		writeJSON(w, http.StatusOK, map[string]any{"success": true, "inbound": cp})

	case http.MethodPut:
		var req protocol.UpsertInboundRequest
		if !decodeJSON(w, r, &req) {
			return
		}
		managedDom, managedCertPEM, managedKeyPEM, certCode, certErr := s.resolveManagedCertForInbound(req.ManagedCertDomain)
		if certErr != nil {
			writeError(w, certCode, certErr.Error())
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
		if managedDom != "" {
			applyManagedCertToInboundSpec(updated, wk, managedDom)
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
			writeInternalError(w, r, http.StatusInternalServerError, "api", "inbounds.update.reconcile_relay", err, "failed to update inbound relay", "inbound_id", inboundID)
			return
		}
		s.state.Inbounds[inboundID] = updated
		if managedDom != "" {
			if _, _, syncErr := s.queueCertSyncLocked(managedDom, managedCertPEM, managedKeyPEM, []string{wk.ID}, false); syncErr != nil {
				s.state.Inbounds[inboundID] = existing
				s.mu.Unlock()
				writeError(w, http.StatusInternalServerError, syncErr.Error())
				return
			}
		}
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
		s.markDirtyTablesLocked(tableInbounds | tableWorkerState)
		if !s.persistOrAbortLocked(w, r) {
			return
		}
		s.mu.Unlock()

		logging.L(r.Context(), "api").InfoContext(r.Context(), "inbound updated", "op", "inbound.update", "inbound_id", inboundID, "worker_id", wk.ID, "version", ver, "relay_worker", mat.RelayTargetWorkerID)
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
		s.markDirtyTablesLocked(tableInbounds | tableUsers | tableHosts | tableWorkerState)
		if !s.persistOrAbortLocked(w, r) {
			return
		}
		s.mu.Unlock()

		logging.L(r.Context(), "api").InfoContext(r.Context(), "inbound deleted", "op", "inbound.delete", "inbound_id", inboundID, "worker_id", workerID, "version", ver)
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
	s.markDirtyTablesLocked(tableInbounds)
	if !s.persistOrAbortLocked(w, r) {
		return
	}
	mat := s.materializeInboundLocked(ib, now)
	s.mu.Unlock()

	logging.L(r.Context(), "api").InfoContext(r.Context(), "inbound traffic reset", "op", "inbound.reset_traffic", "inbound_id", inboundID)
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "inbound": mat})
}

func (s *MasterServer) handleRealityKeyPair(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost && r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	priv, pub, err := xraycfg.GenerateRealityKeyPair()
	if err != nil {
		writeInternalError(w, r, http.StatusInternalServerError, "api", "xray.reality_keypair", err, "failed to generate reality keypair")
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
		writeInternalError(w, r, http.StatusInternalServerError, "api", "xray.wireguard_keypair", err, "failed to generate wireguard keypair")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success":    true,
		"privateKey": priv,
		"publicKey":  pub,
	})
}

func (s *MasterServer) handleVLESSEncryptionKeyPair(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost && r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	auth := strings.TrimSpace(r.URL.Query().Get("auth"))
	decryption, encryption, resolvedAuth, err := xraycfg.GenerateVLESSEncryptionKeyPair(auth)
	if err != nil {
		if strings.Contains(err.Error(), "unsupported vless encryption auth") {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeInternalError(w, r, http.StatusInternalServerError, "api", "xray.vless_encryption_keypair", err, "failed to generate vless encryption keypair")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success":    true,
		"auth":       resolvedAuth,
		"decryption": decryption,
		"encryption": encryption,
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

	var fallbackReason string
	if workerID := strings.TrimSpace(req.WorkerID); workerID != "" {
		if payloadBytes, err := json.Marshal(req); err == nil {
			scanCtx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
			cmdRes, cmdErr := s.ExecuteWorkerCommandSync(scanCtx, workerID, protocol.WorkerCommand{
				Action:  "reality_scan",
				Payload: string(payloadBytes),
			})
			cancel()
			if cmdErr == nil && cmdRes.OK && strings.TrimSpace(cmdRes.Data) != "" {
				var out map[string]any
				if jsonErr := json.Unmarshal([]byte(cmdRes.Data), &out); jsonErr == nil && out != nil {
					out["success"] = true
					out["executedOn"] = "worker"
					out["workerId"] = workerID
					writeJSON(w, http.StatusOK, out)
					return
				} else if jsonErr != nil {
					fallbackReason = jsonErr.Error()
				}
			} else if cmdErr != nil {
				fallbackReason = cmdErr.Error()
			} else if cmdRes.Message != "" {
				fallbackReason = cmdRes.Message
			}
			if fallbackReason != "" {
				logging.L(r.Context(), "api").WarnContext(r.Context(), "reality scan worker fallback", "op", "inbound.reality_scan", "worker_id", workerID, "reason", fallbackReason)
			}
		}
	}

	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode == "" {
		if strings.TrimSpace(req.Target) != "" && len(req.Targets) == 0 {
			mode = "single"
		} else {
			mode = "discover"
		}
	}

	allowPrivate := s.getOutboundPolicy().AllowPrivate
	if mode == "single" {
		res, err := realityscan.ScanRealityTarget(r.Context(), req.Target, req.SNI, req.Xver, allowPrivate)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		out := map[string]any{
			"success":    true,
			"mode":       "single",
			"result":     res,
			"results":    []protocol.RealityScanResult{res},
			"executedOn": "master",
		}
		if fallbackReason != "" {
			out["fallbackReason"] = fallbackReason
		}
		writeJSON(w, http.StatusOK, out)
		return
	}

	inputs := req.Targets
	if len(inputs) == 0 && strings.TrimSpace(req.Target) != "" {
		inputs = []string{req.Target}
	}
	results, filteredCloudflare := realityscan.ScanRealityCandidatesWithStats(r.Context(), inputs, allowPrivate)
	out := map[string]any{
		"success":            true,
		"mode":               "discover",
		"results":            results,
		"filteredCloudflare": filteredCloudflare,
		"executedOn":         "master",
	}
	if fallbackReason != "" {
		out["fallbackReason"] = fallbackReason
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *MasterServer) handleUUID(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	uuid, err := xraycfg.GenerateUUIDv4()
	if err != nil {
		writeInternalError(w, r, http.StatusInternalServerError, "api", "xray.uuid", err, "failed to generate uuid")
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
	xrayBin := s.getProbeXrayBin()
	cores := probe.DetectAllCores(probe.DetectOptions{
		ExplicitBin:     s.probeCoreBin,
		ExplicitXrayBin: xrayBin,
		DataDir:         s.dataDir,
	})
	results := probe.RunWithOptions(r.Context(), req.Targets, probe.Options{
		CoreBin:      s.probeCoreBin,
		XrayBin:      xrayBin,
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
	s.markDirtyTablesLocked(tableInbounds | tableWorkerState)
	if !s.persistOrAbortLocked(w, r) {
		return
	}
	cp := s.materializeInboundLocked(ib, now)
	s.mu.Unlock()

	logging.L(r.Context(), "api").InfoContext(r.Context(), "inbound toggled", "op", "inbound.toggle", "inbound_id", inboundID, "enabled", cp.Enabled, "worker_id", cp.WorkerID, "version", ver)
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
		s.markDirtyTablesLocked(tableInbounds | tableUsers | tableHosts | tableWorkerState)
		if !s.persistOrAbortLocked(w, r) {
			return
		}
	}
	s.mu.Unlock()

	logging.L(r.Context(), "api").InfoContext(
		r.Context(),
		"inbounds batch completed",
		"op", "inbound.batch",
		"action", action,
		"worker_count", len(affectedWorkers),
		"updated", len(updatedInbounds),
		"deleted", len(deletedIDs),
		"err_count", len(errs),
	)
	writeJSON(w, http.StatusOK, map[string]any{
		"success":         true,
		"action":          action,
		"updatedInbounds": updatedInbounds,
		"deletedIds":      deletedIDs,
		"errors":          errs,
	})
}
