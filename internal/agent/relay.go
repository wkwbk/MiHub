package agent

import (
	"fmt"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/agent/xraycfg"
	"github.com/wkwbk/MiHub/internal/logging"
)

func (s *MasterServer) removeRelayRuleLocked(workerID, inboundID string) {
	if workerID == "" || inboundID == "" {
		return
	}
	ruleID := "rule-relay-" + inboundID
	rules := s.state.Rules[workerID]
	if len(rules) == 0 {
		return
	}
	filtered := make([]protocol.RoutingRuleSpec, 0, len(rules))
	removed := false
	for _, rule := range rules {
		if rule.ID == ruleID {
			removed = true
			continue
		}
		filtered = append(filtered, rule)
	}
	s.state.Rules[workerID] = filtered
	if removed {
		s.markDirtyTablesLocked(tableWorkerState)
	}
}

func (s *MasterServer) nextAvailablePortLocked(workerID string, startPort int) int {
	used := make(map[int]bool)
	for _, ib := range s.state.Inbounds {
		if ib.WorkerID == workerID {
			used[ib.Port] = true
		}
	}
	for port := startPort; port < 65000; port++ {
		if !used[port] {
			return port
		}
	}
	return startPort
}

func (s *MasterServer) ensureLandingInboundLocked(targetWk *protocol.WorkerInfo) (*protocol.InboundSpec, protocol.ClientSpec, bool, error) {
	now := time.Now()
	nowMs := now.UnixMilli()
	var preferred, fallback *protocol.InboundSpec
	var preferredClient, fallbackClient protocol.ClientSpec

	for _, ib := range s.state.Inbounds {
		if ib.WorkerID != targetWk.ID || !ib.Enabled {
			continue
		}
		if !strings.EqualFold(ib.Protocol, "vless") || !strings.EqualFold(ib.StreamSettings.Security, "reality") || ib.StreamSettings.RealitySettings == nil {
			continue
		}
		mat := s.materializeInboundLocked(ib, now)
		var activeClient *protocol.ClientSpec
		for i := range mat.Clients {
			if xraycfg.IsClientActive(mat.Clients[i], nowMs) {
				cp := mat.Clients[i]
				activeClient = &cp
				break
			}
		}
		if activeClient == nil {
			continue
		}
		if strings.HasPrefix(ib.Tag, "relay-in-") {
			preferred = ib
			preferredClient = *activeClient
			break
		}
		if fallback == nil {
			fallback = ib
			fallbackClient = *activeClient
		}
	}
	if preferred != nil {
		return preferred, preferredClient, false, nil
	}
	if fallback != nil {
		return fallback, fallbackClient, false, nil
	}

	port := s.nextAvailablePortLocked(targetWk.ID, 34443)
	rawID, err := xraycfg.GenerateUUIDv4()
	if err != nil {
		return nil, protocol.ClientSpec{}, false, err
	}
	priv, pub, err := xraycfg.GenerateRealityKeyPair()
	if err != nil {
		return nil, protocol.ClientSpec{}, false, err
	}
	sid, err := xraycfg.GenerateShortID()
	if err != nil {
		return nil, protocol.ClientSpec{}, false, err
	}
	clientUUID, err := xraycfg.GenerateUUIDv4()
	if err != nil {
		return nil, protocol.ClientSpec{}, false, err
	}

	landingIB := &protocol.InboundSpec{
		ID:       "ib-" + rawID[:8],
		WorkerID: targetWk.ID,
		Tag:      fmt.Sprintf("relay-in-%d", port),
		Remark:   fmt.Sprintf("%s-Internal-Relay", targetWk.Name),
		Protocol: "vless",
		Listen:   "0.0.0.0",
		Port:     port,
		Enabled:  true,
		StreamSettings: protocol.StreamSettings{
			Network:  "tcp",
			Security: "reality",
			RealitySettings: &protocol.RealitySettings{
				Dest:        "www.microsoft.com:443",
				ServerNames: []string{"www.microsoft.com"},
				PrivateKey:  priv,
				PublicKey:   pub,
				ShortIds:    []string{sid},
				Fingerprint: "chrome",
				SpiderX:     "/",
			},
		},
		Sniffing: protocol.SniffingSettings{
			Enabled:      true,
			DestOverride: xraycfg.DefaultSniffingDestOverride,
		},
		Clients: []protocol.ClientSpec{
			{
				ID:     "cl-" + clientUUID[:8],
				Email:  fmt.Sprintf("relay-%s", targetWk.ID),
				UUID:   clientUUID,
				Flow:   "xtls-rprx-vision",
				Enable: true,
			},
		},
		CreatedAt: time.Now().UTC().Format(time.RFC3339),
	}
	s.hydrateShareLinksLocked(landingIB)
	s.state.Inbounds[landingIB.ID] = landingIB
	s.markDirtyTablesLocked(tableInbounds)
	s.activeSnapshot[targetWk.ID] = s.workerActiveSignatureLocked(targetWk.ID, nowMs)
	s.invalidateWorkerConfigLocked(targetWk.ID)
	logging.Module("api").Info("internal relay inbound created", "op", "inbound.relay_auto_create", "inbound_id", landingIB.ID, "port", landingIB.Port, "worker_id", targetWk.ID)
	return landingIB, landingIB.Clients[0], true, nil
}

func (s *MasterServer) reconcileInboundRelayLocked(entryInbound *protocol.InboundSpec, oldWorkerID, targetWorkerID string) (map[string]any, error) {
	s.removeRelayRuleLocked(entryInbound.WorkerID, entryInbound.ID)
	if oldWorkerID != "" && oldWorkerID != entryInbound.WorkerID {
		s.removeRelayRuleLocked(oldWorkerID, entryInbound.ID)
	}

	targetID := strings.TrimSpace(targetWorkerID)
	if targetID == "" {
		entryInbound.RelayTargetWorkerID = ""
		entryInbound.RelayLandingInboundID = ""
		return nil, nil
	}
	targetWk, exists := s.state.Workers[targetID]
	if !exists {
		return nil, fmt.Errorf("relay target worker %q not found", targetID)
	}

	landingIB, landingClient, landingCreated, err := s.ensureLandingInboundLocked(targetWk)
	if err != nil {
		return nil, err
	}

	shareLink := xraycfg.BuildClientShareLink(*landingIB, landingClient, targetWk.PublicHost)
	outboundTag := "relay-to-" + targetID
	relayRemark := fmt.Sprintf("中转落地 → %s", targetWk.Name)
	importedOb, err := xraycfg.ImportOutboundFromURI(shareLink, outboundTag, relayRemark)
	if err != nil {
		return nil, fmt.Errorf("build relay outbound: %w", err)
	}

	outbounds := s.ensureDefaultOutboundsLocked(entryInbound.WorkerID)
	replaced := false
	for i := range outbounds {
		if outbounds[i].Tag == outboundTag {
			importedOb.ID = outbounds[i].ID
			importedOb.IsDefault = outbounds[i].IsDefault
			outbounds[i] = *importedOb
			replaced = true
			break
		}
	}
	if !replaced {
		outbounds = append(outbounds, *importedOb)
	}
	s.state.Outbounds[entryInbound.WorkerID] = outbounds

	ruleID := "rule-relay-" + entryInbound.ID
	relayRule := protocol.RoutingRuleSpec{
		ID:          ruleID,
		Remark:      fmt.Sprintf("一键中转: %s → %s", entryInbound.Remark, targetWk.Name),
		Enabled:     true,
		Type:        "field",
		InboundTag:  []string{entryInbound.Tag},
		OutboundTag: outboundTag,
	}
	s.state.Rules[entryInbound.WorkerID] = append([]protocol.RoutingRuleSpec{relayRule}, s.state.Rules[entryInbound.WorkerID]...)
	s.markDirtyTablesLocked(tableWorkerState)
	entryInbound.RelayTargetWorkerID = targetID
	entryInbound.RelayLandingInboundID = landingIB.ID

	return map[string]any{
		"targetWorkerId":   targetID,
		"targetWorkerName": targetWk.Name,
		"landingInboundId": landingIB.ID,
		"landingCreated":   landingCreated,
		"outboundTag":      outboundTag,
		"ruleId":           ruleID,
	}, nil
}
