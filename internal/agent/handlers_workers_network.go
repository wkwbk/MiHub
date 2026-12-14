package agent

import (
	"cmp"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/cores"
	"github.com/wkwbk/MiHub/internal/agent/probe"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/agent/xraycfg"
	"github.com/wkwbk/MiHub/internal/logging"
)

func (s *MasterServer) handleWorkerConfigPreview(w http.ResponseWriter, r *http.Request, workerID string) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	s.mu.RLock()
	wk, exists := s.state.Workers[workerID]
	if !exists {
		s.mu.RUnlock()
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
	slices.SortFunc(inbounds, func(a, b protocol.InboundSpec) int { return cmp.Compare(a.Port, b.Port) })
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
	s.mu.RUnlock()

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
			writeInternalError(w, r, http.StatusInternalServerError, "worker", "workers.render_"+drv.ID(), err, "failed to render "+drv.ID()+" config", "worker_id", workerID)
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
		s.mu.RLock()
		if _, exists := s.state.Workers[workerID]; !exists {
			s.mu.RUnlock()
			writeError(w, http.StatusNotFound, "worker not found")
			return
		}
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
		s.mu.RUnlock()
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
			xrayBin := s.getProbeXrayBin()
			cores := probe.DetectAllCores(probe.DetectOptions{
				ExplicitBin:     s.probeCoreBin,
				ExplicitXrayBin: xrayBin,
				DataDir:         s.dataDir,
			})
			core := cores[probe.EngineSingBox]
			if core.Engine == "" {
				core = cores[probe.EngineXray]
			}
			results := probe.TestOutbounds(r.Context(), s.probeCoreBin, targets, probe.Options{
				CoreBin: s.probeCoreBin,
				XrayBin: xrayBin,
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
		s.markDirtyTablesLocked(tableWorkerState)
		if !s.persistOrAbortLocked(w, r) {
			return
		}
		outboundsSnap := slices.Clone(list)
		s.mu.Unlock()

		logging.L(r.Context(), "api").InfoContext(r.Context(), "worker outbound added", "op", "worker.outbound_add", "worker_id", workerID, "tag", ob.Tag, "protocol", ob.Protocol, "version", ver)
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
				s.markDirtyTablesLocked(tableWorkerState)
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
		s.markDirtyTablesLocked(tableWorkerState)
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
		s.markDirtyTablesLocked(tableWorkerState)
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
		s.mu.RLock()
		if _, exists := s.state.Workers[workerID]; !exists {
			s.mu.RUnlock()
			writeError(w, http.StatusNotFound, "worker not found")
			return
		}
		compiledOutbounds := s.compileWorkerOutboundsLocked(workerID)
		compiledBalancers := s.compileWorkerBalancersLocked(workerID, compiledOutbounds)
		compiled := s.compileWorkerRoutingRulesLocked(workerID, compiledOutbounds, compiledBalancers)
		s.mu.RUnlock()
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
		s.markDirtyTablesLocked(tableWorkerState)
		if !s.persistOrAbortLocked(w, r) {
			return
		}
		rulesSnap := slices.Clone(rules)
		s.mu.Unlock()

		logging.L(r.Context(), "api").InfoContext(r.Context(), "worker routing rules added", "op", "worker.rule_add", "worker_id", workerID, "count", len(toAdd), "version", ver)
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
		s.markDirtyTablesLocked(tableWorkerState)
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
		s.markDirtyTablesLocked(tableWorkerState)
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
