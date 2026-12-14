package agent

import (
	"cmp"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/probe"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/agent/xraycfg"
	"github.com/wkwbk/MiHub/internal/logging"
)

func (s *MasterServer) targetWorkersForScopeLocked(applyAll bool, workerIDs []string) map[string]struct{} {
	out := make(map[string]struct{})
	if applyAll {
		for id := range s.state.Workers {
			out[id] = struct{}{}
		}
		return out
	}
	for _, id := range workerIDs {
		clean := strings.TrimSpace(id)
		if clean != "" {
			if _, ok := s.state.Workers[clean]; ok {
				out[clean] = struct{}{}
			}
		}
	}
	return out
}

func mergeWorkerSets(sets ...map[string]struct{}) map[string]struct{} {
	out := make(map[string]struct{})
	for _, set := range sets {
		for id := range set {
			out[id] = struct{}{}
		}
	}
	return out
}

func (s *MasterServer) normalizeWorkerIDsLocked(rawIDs []string) []string {
	seen := make(map[string]bool)
	out := make([]string, 0, len(rawIDs))
	for _, raw := range rawIDs {
		id := strings.TrimSpace(raw)
		if id == "" || seen[id] {
			continue
		}
		if _, ok := s.state.Workers[id]; ok {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

func (s *MasterServer) pruneWorkerFromGlobalResourcesLocked(workerID string) {
	if workerID == "" {
		return
	}
	delete(s.state.WorkerDefaultOutbound, workerID)
	for _, gob := range s.state.GlobalOutbounds {
		if gob == nil || len(gob.WorkerIDs) == 0 {
			continue
		}
		filtered := make([]string, 0, len(gob.WorkerIDs))
		for _, id := range gob.WorkerIDs {
			if id != workerID {
				filtered = append(filtered, id)
			}
		}
		gob.WorkerIDs = filtered
	}
	for _, rp := range s.state.RoutingProfiles {
		if rp == nil || len(rp.WorkerIDs) == 0 {
			continue
		}
		filtered := make([]string, 0, len(rp.WorkerIDs))
		for _, id := range rp.WorkerIDs {
			if id != workerID {
				filtered = append(filtered, id)
			}
		}
		rp.WorkerIDs = filtered
	}
	for _, u := range s.state.Users {
		if u == nil || len(u.AllowedWorkerIDs) == 0 {
			continue
		}
		filtered := make([]string, 0, len(u.AllowedWorkerIDs))
		for _, id := range u.AllowedWorkerIDs {
			if id != workerID {
				filtered = append(filtered, id)
			}
		}
		u.AllowedWorkerIDs = filtered
	}
	for _, b := range s.state.Balancers {
		if b == nil || len(b.WorkerIDs) == 0 {
			continue
		}
		filtered := make([]string, 0, len(b.WorkerIDs))
		for _, id := range b.WorkerIDs {
			if id != workerID {
				filtered = append(filtered, id)
			}
		}
		b.WorkerIDs = filtered
	}
	for _, meta := range s.state.ManagedCerts {
		if meta == nil || len(meta.TargetWorkerIDs) == 0 {
			continue
		}
		filtered := make([]string, 0, len(meta.TargetWorkerIDs))
		for _, id := range meta.TargetWorkerIDs {
			if id != workerID {
				filtered = append(filtered, id)
			}
		}
		meta.TargetWorkerIDs = filtered
	}
}

func (s *MasterServer) normalizeGlobalOutboundSpecLocked(
	req protocol.UpsertGlobalOutboundRequest,
	existing *protocol.GlobalOutboundSpec,
) (*protocol.GlobalOutboundSpec, error) {
	domainStrategy, err := xraycfg.NormalizeOutboundIPStrategy(req.DomainStrategy)
	if err != nil {
		return nil, err
	}

	var ob protocol.OutboundSpec
	if strings.TrimSpace(req.SourceURI) != "" {
		imported, err := xraycfg.ImportOutboundFromURI(req.SourceURI, req.Tag, req.Remark)
		if err != nil {
			return nil, err
		}
		ob = *imported
		ob.DomainStrategy = domainStrategy
	} else {
		proto := strings.ToLower(strings.TrimSpace(req.Protocol))
		if proto == "" && existing != nil {
			proto = existing.Protocol
		}
		if proto == "" {
			return nil, fmt.Errorf("protocol or sourceUri is required")
		}
		tag := strings.TrimSpace(req.Tag)
		if tag == "" && existing != nil {
			tag = existing.Tag
		}
		if proto == "wireguard" && len(req.Settings) == 0 {
			if existing != nil && strings.TrimSpace(req.SecretKey) == "" && strings.TrimSpace(req.PeerPublicKey) == "" && existing.Settings != nil {
				ob = protocol.OutboundSpec{
					Tag:            tag,
					Remark:         strings.TrimSpace(req.Remark),
					Protocol:       proto,
					DomainStrategy: domainStrategy,
					Settings:       existing.Settings,
					StreamSettings: existing.StreamSettings,
				}
			} else {
				ob = xraycfg.BuildWireGuardOutbound(tag, req.Remark, req.SecretKey, req.LocalAddress, req.PeerPublicKey, req.Endpoint, req.Reserved, req.MTU)
				ob.DomainStrategy = domainStrategy
			}
		} else {
			rawID, _ := xraycfg.GenerateUUIDv4()
			if tag == "" {
				tag = proto + "-" + rawID[:4]
			}
			settings := req.Settings
			if settings == nil && existing != nil {
				settings = existing.Settings
			}
			stream := req.StreamSettings
			if stream == nil && existing != nil {
				stream = existing.StreamSettings
			}
			sourceURI := ""
			if existing != nil {
				sourceURI = existing.SourceURI
			}
			ob = protocol.OutboundSpec{
				Tag:            tag,
				Remark:         strings.TrimSpace(req.Remark),
				Protocol:       proto,
				DomainStrategy: domainStrategy,
				SourceURI:      sourceURI,
				Settings:       settings,
				StreamSettings: stream,
			}
		}
	}

	ob.Tag = strings.TrimSpace(ob.Tag)
	if ob.Tag == "" {
		return nil, fmt.Errorf("outbound tag cannot be empty")
	}
	if ob.Tag == "direct" || ob.Tag == "blocked" || strings.HasPrefix(ob.Tag, "relay-to-") {
		return nil, fmt.Errorf("outbound tag %q is reserved", ob.Tag)
	}
	for _, other := range s.state.GlobalOutbounds {
		if other == nil {
			continue
		}
		if existing != nil && other.ID == existing.ID {
			continue
		}
		if other.Tag == ob.Tag {
			return nil, fmt.Errorf("global outbound tag %q already exists", ob.Tag)
		}
	}

	nowStr := time.Now().UTC().Format(time.RFC3339)
	var id, createdAt string
	if existing != nil {
		id = existing.ID
		createdAt = existing.CreatedAt
	} else {
		rawID, err := xraycfg.GenerateUUIDv4()
		if err != nil {
			return nil, err
		}
		id = "gob-" + rawID[:8]
		createdAt = nowStr
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	} else if existing != nil {
		enabled = existing.Enabled
	}

	return &protocol.GlobalOutboundSpec{
		ID:              id,
		Tag:             ob.Tag,
		Remark:          strings.TrimSpace(ob.Remark),
		Protocol:        ob.Protocol,
		DomainStrategy:  ob.DomainStrategy,
		SourceURI:       ob.SourceURI,
		Settings:        ob.Settings,
		StreamSettings:  ob.StreamSettings,
		Enabled:         enabled,
		ApplyAllWorkers: req.ApplyAllWorkers,
		WorkerIDs:       s.normalizeWorkerIDsLocked(req.WorkerIDs),
		CreatedAt:       createdAt,
		UpdatedAt:       nowStr,
	}, nil
}

func (s *MasterServer) handleGlobalOutbounds(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		s.mu.RLock()
		list := make([]protocol.GlobalOutboundSpec, 0, len(s.state.GlobalOutbounds))
		for _, gob := range s.state.GlobalOutbounds {
			if gob != nil {
				cp := *gob
				cp.WorkerIDs = append([]string(nil), gob.WorkerIDs...)
				if cached, ok := s.outboundTests["global:"+gob.ID]; ok {
					tCopy := cached
					cp.LastTest = &tCopy
				}
				list = append(list, cp)
			}
		}
		s.mu.RUnlock()
		slices.SortFunc(list, func(a, b protocol.GlobalOutboundSpec) int {
			if c := cmp.Compare(b.CreatedAt, a.CreatedAt); c != 0 {
				return c
			}
			return cmp.Compare(a.Tag, b.Tag)
		})
		writeJSON(w, http.StatusOK, map[string]any{"success": true, "outbounds": list})

	case http.MethodPost:
		var req protocol.UpsertGlobalOutboundRequest
		if !decodeJSON(w, r, &req) {
			return
		}
		s.mu.Lock()
		if s.state.GlobalOutbounds == nil {
			s.state.GlobalOutbounds = make(map[string]*protocol.GlobalOutboundSpec)
		}
		gob, err := s.normalizeGlobalOutboundSpecLocked(req, nil)
		if err != nil {
			s.mu.Unlock()
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		s.state.GlobalOutbounds[gob.ID] = gob
		affected := s.targetWorkersForScopeLocked(gob.ApplyAllWorkers, gob.WorkerIDs)
		if gob.Enabled {
			s.bumpWorkersLocked(affected, time.Now().UnixMilli())
		}
		cp := *gob
		cp.WorkerIDs = append([]string(nil), gob.WorkerIDs...)
		s.markDirtyTablesLocked(tableGlobalOutbounds)
		if !s.persistOrAbortLocked(w, r) {
			return
		}
		s.mu.Unlock()

		logging.L(r.Context(), "api").InfoContext(r.Context(), "global outbound created", "op", "routing.outbound_create", "tag", cp.Tag, "protocol", cp.Protocol, "apply_all", cp.ApplyAllWorkers, "worker_count", len(cp.WorkerIDs))
		writeJSON(w, http.StatusCreated, map[string]any{"success": true, "outbound": cp})

	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *MasterServer) handleGlobalOutboundSubroutes(w http.ResponseWriter, r *http.Request) {
	rel := strings.TrimPrefix(r.URL.Path, "/api/v1/outbounds/")
	parts := strings.Split(strings.Trim(rel, "/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		writeError(w, http.StatusBadRequest, "missing outbound id")
		return
	}
	outboundID := parts[0]

	if len(parts) == 1 && outboundID == "test" {
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var req struct {
			IDs       []string `json:"ids"`
			TimeoutMs int      `json:"timeoutMs"`
			TestURL   string   `json:"testUrl"`
		}
		_ = decodeOptionalJSON(r, &req)
		filterSet := make(map[string]bool, len(req.IDs))
		for _, id := range req.IDs {
			if t := strings.TrimSpace(id); t != "" {
				filterSet[t] = true
			}
		}

		s.mu.RLock()
		specs := make([]protocol.OutboundSpec, 0, len(s.state.GlobalOutbounds))
		for _, gob := range s.state.GlobalOutbounds {
			if gob == nil {
				continue
			}
			if len(filterSet) > 0 && !filterSet[gob.ID] && !filterSet[gob.Tag] {
				continue
			}
			specs = append(specs, protocol.OutboundSpec{
				ID:             gob.ID,
				Tag:            gob.Tag,
				Remark:         gob.Remark,
				Protocol:       gob.Protocol,
				DomainStrategy: gob.DomainStrategy,
				SourceURI:      gob.SourceURI,
				Settings:       gob.Settings,
				StreamSettings: gob.StreamSettings,
			})
		}
		s.mu.RUnlock()

		slices.SortFunc(specs, func(a, b protocol.OutboundSpec) int { return cmp.Compare(a.Tag, b.Tag) })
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
		results := probe.TestOutbounds(r.Context(), s.probeCoreBin, specs, probe.Options{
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
			if res.ID != "" {
				s.outboundTests["global:"+res.ID] = res
			}
		}
		s.mu.Unlock()

		writeJSON(w, http.StatusOK, map[string]any{
			"success":   true,
			"probeCore": core.Engine,
			"results":   results,
		})
		return
	}

	if len(parts) == 2 && parts[1] == "toggle" {
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var req struct {
			Enabled *bool `json:"enabled"`
		}
		_ = decodeOptionalJSON(r, &req)

		s.mu.Lock()
		gob, exists := s.state.GlobalOutbounds[outboundID]
		if !exists {
			s.mu.Unlock()
			writeError(w, http.StatusNotFound, "global outbound not found")
			return
		}
		nextEnabled := !gob.Enabled
		if req.Enabled != nil {
			nextEnabled = *req.Enabled
		}
		gob.Enabled = nextEnabled
		gob.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
		if !gob.Enabled {
			for wkID, defTag := range s.state.WorkerDefaultOutbound {
				if defTag == gob.Tag || defTag == gob.ID {
					s.state.WorkerDefaultOutbound[wkID] = "direct"
				}
			}
		}
		affected := s.targetWorkersForScopeLocked(gob.ApplyAllWorkers, gob.WorkerIDs)
		s.bumpWorkersLocked(affected, time.Now().UnixMilli())
		cp := *gob
		cp.WorkerIDs = append([]string(nil), gob.WorkerIDs...)
		s.markDirtyTablesLocked(tableGlobalOutbounds | tableWorkerState)
		if !s.persistOrAbortLocked(w, r) {
			return
		}
		s.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"success": true, "outbound": cp})
		return
	}

	switch r.Method {
	case http.MethodGet:
		s.mu.RLock()
		gob, exists := s.state.GlobalOutbounds[outboundID]
		if !exists {
			s.mu.RUnlock()
			writeError(w, http.StatusNotFound, "global outbound not found")
			return
		}
		cp := *gob
		cp.WorkerIDs = append([]string(nil), gob.WorkerIDs...)
		s.mu.RUnlock()
		writeJSON(w, http.StatusOK, map[string]any{"success": true, "outbound": cp})

	case http.MethodPut:
		var req protocol.UpsertGlobalOutboundRequest
		if !decodeJSON(w, r, &req) {
			return
		}
		s.mu.Lock()
		existing, exists := s.state.GlobalOutbounds[outboundID]
		if !exists {
			s.mu.Unlock()
			writeError(w, http.StatusNotFound, "global outbound not found")
			return
		}
		oldTag := existing.Tag
		oldAffected := s.targetWorkersForScopeLocked(existing.ApplyAllWorkers, existing.WorkerIDs)
		updated, err := s.normalizeGlobalOutboundSpecLocked(req, existing)
		if err != nil {
			s.mu.Unlock()
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		s.state.GlobalOutbounds[outboundID] = updated
		if !updated.Enabled {
			for wkID, defTag := range s.state.WorkerDefaultOutbound {
				if defTag == oldTag || defTag == updated.Tag || defTag == updated.ID {
					s.state.WorkerDefaultOutbound[wkID] = "direct"
				}
			}
		} else if oldTag != updated.Tag {
			for wkID, defTag := range s.state.WorkerDefaultOutbound {
				if defTag == oldTag {
					s.state.WorkerDefaultOutbound[wkID] = updated.Tag
				}
			}
		}
		newAffected := s.targetWorkersForScopeLocked(updated.ApplyAllWorkers, updated.WorkerIDs)
		s.bumpWorkersLocked(mergeWorkerSets(oldAffected, newAffected), time.Now().UnixMilli())
		cp := *updated
		cp.WorkerIDs = append([]string(nil), updated.WorkerIDs...)
		s.markDirtyTablesLocked(tableGlobalOutbounds | tableWorkerState)
		if !s.persistOrAbortLocked(w, r) {
			return
		}
		s.mu.Unlock()

		writeJSON(w, http.StatusOK, map[string]any{"success": true, "outbound": cp})

	case http.MethodDelete:
		s.mu.Lock()
		gob, exists := s.state.GlobalOutbounds[outboundID]
		if !exists {
			s.mu.Unlock()
			writeError(w, http.StatusNotFound, "global outbound not found")
			return
		}
		affected := s.targetWorkersForScopeLocked(gob.ApplyAllWorkers, gob.WorkerIDs)
		for wkID, defTag := range s.state.WorkerDefaultOutbound {
			if defTag == gob.Tag || defTag == gob.ID {
				s.state.WorkerDefaultOutbound[wkID] = "direct"
			}
		}
		gobTag := gob.Tag
		delete(s.state.GlobalOutbounds, outboundID)
		delete(s.outboundTests, "global:"+outboundID)
		s.bumpWorkersLocked(affected, time.Now().UnixMilli())
		s.markDirtyTablesLocked(tableGlobalOutbounds | tableWorkerState)
		if !s.persistOrAbortLocked(w, r) {
			return
		}
		s.mu.Unlock()

		logging.L(r.Context(), "api").InfoContext(r.Context(), "global outbound deleted", "op", "routing.outbound_delete", "outbound_id", outboundID, "tag", gobTag)
		writeJSON(w, http.StatusOK, map[string]any{"success": true, "deletedId": outboundID})

	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func buildRoutingProfilePreset(preset string) (name, desc string, priority int, rules []protocol.RoutingRuleSpec) {
	newID := func(prefix string) string {
		u, _ := xraycfg.GenerateUUIDv4()
		if len(u) >= 8 {
			return prefix + "-" + u[:8]
		}
		return prefix
	}
	switch strings.TrimSpace(preset) {
	case "basic-guard":
		return "防滥用安全策略集", "拦截 BT 下载、常见广告域名及内网私有 IP 回环探测", 10, []protocol.RoutingRuleSpec{
			{ID: newID("rt"), Remark: "屏蔽私有 IP", Enabled: true, Type: "field", IP: []string{"geoip:private"}, OutboundTag: "blocked"},
			{ID: newID("rt"), Remark: "屏蔽 BitTorrent", Enabled: true, Type: "field", Protocol: []string{"bittorrent"}, OutboundTag: "blocked"},
			{ID: newID("rt"), Remark: "屏蔽广告域名", Enabled: true, Type: "field", Domain: []string{"geosite:category-ads-all"}, OutboundTag: "blocked"},
		}
	case "ai-streaming":
		return "AI 与流媒体分流", "将 OpenAI / Anthropic / Netflix / Disney+ / YouTube 流量引导至指定出站", 50, []protocol.RoutingRuleSpec{
			{ID: newID("rt"), Remark: "AI 服务分流", Enabled: true, Type: "field", Domain: []string{"geosite:openai", "geosite:anthropic"}, OutboundTag: "direct"},
			{ID: newID("rt"), Remark: "流媒体分流", Enabled: true, Type: "field", Domain: []string{"geosite:netflix", "geosite:disney", "geosite:youtube"}, OutboundTag: "direct"},
		}
	case "block-cn":
		return "屏蔽回国流量", "拦截中国大陆常见域名与 IP（防止节点被用于回溯国内站点）", 20, []protocol.RoutingRuleSpec{
			{ID: newID("rt"), Remark: "拦截国内 IP", Enabled: true, Type: "field", IP: []string{"geoip:cn"}, OutboundTag: "blocked"},
			{ID: newID("rt"), Remark: "拦截国内域名", Enabled: true, Type: "field", Domain: []string{"geosite:cn"}, OutboundTag: "blocked"},
		}
	default:
		return "", "", 100, nil
	}
}

func (s *MasterServer) normalizeRoutingProfileSpecLocked(
	req protocol.UpsertRoutingProfileRequest,
	existing *protocol.RoutingProfileSpec,
) (*protocol.RoutingProfileSpec, error) {
	name := strings.TrimSpace(req.Name)
	desc := strings.TrimSpace(req.Description)
	priority := req.Priority
	rules := req.Rules

	if strings.TrimSpace(req.Preset) != "" && existing == nil && len(rules) == 0 {
		pName, pDesc, pPrio, pRules := buildRoutingProfilePreset(req.Preset)
		if len(pRules) == 0 {
			return nil, fmt.Errorf("unknown routing profile preset %q", req.Preset)
		}
		if name == "" {
			name = pName
		}
		if desc == "" {
			desc = pDesc
		}
		if priority == 0 {
			priority = pPrio
		}
		rules = pRules
	}

	if name == "" && existing != nil {
		name = existing.Name
	}
	if name == "" {
		return nil, fmt.Errorf("策略集名称不能为空")
	}
	if priority == 0 {
		if existing != nil && existing.Priority != 0 {
			priority = existing.Priority
		} else {
			priority = 100
		}
	}

	normalizedRules := make([]protocol.RoutingRuleSpec, 0, len(rules))
	for _, r := range rules {
		rid := strings.TrimSpace(r.ID)
		if rid == "" {
			u, _ := xraycfg.GenerateUUIDv4()
			if len(u) >= 8 {
				rid = "rt-" + u[:8]
			} else {
				rid = fmt.Sprintf("rt-%d", len(normalizedRules)+1)
			}
		}
		outTag := strings.TrimSpace(r.OutboundTag)
		bTag := strings.TrimSpace(r.BalancerTag)
		if outTag == "" && bTag == "" {
			return nil, fmt.Errorf("每条路由规则都必须指定目标出站 (outboundTag) 或负载均衡器 (balancerTag)")
		}
		if bTag != "" {
			outTag = ""
		}
		ruleType := strings.TrimSpace(r.Type)
		if ruleType == "" {
			ruleType = "field"
		}
		normalizedRules = append(normalizedRules, protocol.RoutingRuleSpec{
			ID:          rid,
			Remark:      strings.TrimSpace(r.Remark),
			Enabled:     r.Enabled,
			Type:        ruleType,
			Domain:      append([]string(nil), r.Domain...),
			IP:          append([]string(nil), r.IP...),
			Port:        strings.TrimSpace(r.Port),
			Network:     strings.TrimSpace(r.Network),
			InboundTag:  append([]string(nil), r.InboundTag...),
			Protocol:    append([]string(nil), r.Protocol...),
			OutboundTag: outTag,
			BalancerTag: bTag,
		})
	}

	nowStr := time.Now().UTC().Format(time.RFC3339)
	var id, createdAt string
	if existing != nil {
		id = existing.ID
		createdAt = existing.CreatedAt
	} else {
		rawID, err := xraycfg.GenerateUUIDv4()
		if err != nil {
			return nil, err
		}
		id = "rp-" + rawID[:8]
		createdAt = nowStr
	}

	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	} else if existing != nil {
		enabled = existing.Enabled
	}

	return &protocol.RoutingProfileSpec{
		ID:              id,
		Name:            name,
		Description:     desc,
		Enabled:         enabled,
		Priority:        priority,
		ApplyAllWorkers: req.ApplyAllWorkers,
		WorkerIDs:       s.normalizeWorkerIDsLocked(req.WorkerIDs),
		Rules:           normalizedRules,
		CreatedAt:       createdAt,
		UpdatedAt:       nowStr,
	}, nil
}

func (s *MasterServer) handleRoutingProfiles(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		s.mu.RLock()
		list := make([]protocol.RoutingProfileSpec, 0, len(s.state.RoutingProfiles))
		for _, rp := range s.state.RoutingProfiles {
			if rp != nil {
				cp := *rp
				cp.WorkerIDs = append([]string(nil), rp.WorkerIDs...)
				cp.Rules = append([]protocol.RoutingRuleSpec(nil), rp.Rules...)
				list = append(list, cp)
			}
		}
		s.mu.RUnlock()
		slices.SortFunc(list, func(a, b protocol.RoutingProfileSpec) int {
			if c := cmp.Compare(a.Priority, b.Priority); c != 0 {
				return c
			}
			if c := cmp.Compare(a.Name, b.Name); c != 0 {
				return c
			}
			return cmp.Compare(a.ID, b.ID)
		})
		writeJSON(w, http.StatusOK, map[string]any{"success": true, "profiles": list})

	case http.MethodPost:
		var req protocol.UpsertRoutingProfileRequest
		if !decodeJSON(w, r, &req) {
			return
		}
		s.mu.Lock()
		if s.state.RoutingProfiles == nil {
			s.state.RoutingProfiles = make(map[string]*protocol.RoutingProfileSpec)
		}
		rp, err := s.normalizeRoutingProfileSpecLocked(req, nil)
		if err != nil {
			s.mu.Unlock()
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		s.state.RoutingProfiles[rp.ID] = rp
		affected := s.targetWorkersForScopeLocked(rp.ApplyAllWorkers, rp.WorkerIDs)
		if rp.Enabled {
			s.bumpWorkersLocked(affected, time.Now().UnixMilli())
		}
		cp := *rp
		cp.WorkerIDs = append([]string(nil), rp.WorkerIDs...)
		cp.Rules = append([]protocol.RoutingRuleSpec(nil), rp.Rules...)
		s.markDirtyTablesLocked(tableRoutingProfiles)
		if !s.persistOrAbortLocked(w, r) {
			return
		}
		s.mu.Unlock()

		logging.L(r.Context(), "api").InfoContext(r.Context(), "routing profile created", "op", "routing.profile_create", "profile_id", cp.ID, "name", cp.Name, "rule_count", len(cp.Rules), "apply_all", cp.ApplyAllWorkers)
		writeJSON(w, http.StatusCreated, map[string]any{"success": true, "profile": cp})

	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *MasterServer) handleRoutingProfileSubroutes(w http.ResponseWriter, r *http.Request) {
	rel := strings.TrimPrefix(r.URL.Path, "/api/v1/routing-profiles/")
	parts := strings.Split(strings.Trim(rel, "/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		writeError(w, http.StatusBadRequest, "missing routing profile id")
		return
	}
	profileID := parts[0]

	if len(parts) == 2 && parts[1] == "toggle" {
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var req struct {
			Enabled *bool `json:"enabled"`
		}
		_ = decodeOptionalJSON(r, &req)

		s.mu.Lock()
		rp, exists := s.state.RoutingProfiles[profileID]
		if !exists {
			s.mu.Unlock()
			writeError(w, http.StatusNotFound, "routing profile not found")
			return
		}
		nextEnabled := !rp.Enabled
		if req.Enabled != nil {
			nextEnabled = *req.Enabled
		}
		rp.Enabled = nextEnabled
		rp.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
		affected := s.targetWorkersForScopeLocked(rp.ApplyAllWorkers, rp.WorkerIDs)
		s.bumpWorkersLocked(affected, time.Now().UnixMilli())
		cp := *rp
		cp.WorkerIDs = append([]string(nil), rp.WorkerIDs...)
		cp.Rules = append([]protocol.RoutingRuleSpec(nil), rp.Rules...)
		s.markDirtyTablesLocked(tableRoutingProfiles)
		if !s.persistOrAbortLocked(w, r) {
			return
		}
		s.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"success": true, "profile": cp})
		return
	}

	switch r.Method {
	case http.MethodGet:
		s.mu.RLock()
		rp, exists := s.state.RoutingProfiles[profileID]
		if !exists {
			s.mu.RUnlock()
			writeError(w, http.StatusNotFound, "routing profile not found")
			return
		}
		cp := *rp
		cp.WorkerIDs = append([]string(nil), rp.WorkerIDs...)
		cp.Rules = append([]protocol.RoutingRuleSpec(nil), rp.Rules...)
		s.mu.RUnlock()
		writeJSON(w, http.StatusOK, map[string]any{"success": true, "profile": cp})

	case http.MethodPut:
		var req protocol.UpsertRoutingProfileRequest
		if !decodeJSON(w, r, &req) {
			return
		}
		s.mu.Lock()
		existing, exists := s.state.RoutingProfiles[profileID]
		if !exists {
			s.mu.Unlock()
			writeError(w, http.StatusNotFound, "routing profile not found")
			return
		}
		oldAffected := s.targetWorkersForScopeLocked(existing.ApplyAllWorkers, existing.WorkerIDs)
		updated, err := s.normalizeRoutingProfileSpecLocked(req, existing)
		if err != nil {
			s.mu.Unlock()
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		s.state.RoutingProfiles[profileID] = updated
		newAffected := s.targetWorkersForScopeLocked(updated.ApplyAllWorkers, updated.WorkerIDs)
		s.bumpWorkersLocked(mergeWorkerSets(oldAffected, newAffected), time.Now().UnixMilli())
		cp := *updated
		cp.WorkerIDs = append([]string(nil), updated.WorkerIDs...)
		cp.Rules = append([]protocol.RoutingRuleSpec(nil), updated.Rules...)
		s.markDirtyTablesLocked(tableRoutingProfiles)
		if !s.persistOrAbortLocked(w, r) {
			return
		}
		s.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"success": true, "profile": cp})

	case http.MethodDelete:
		s.mu.Lock()
		rp, exists := s.state.RoutingProfiles[profileID]
		if !exists {
			s.mu.Unlock()
			writeError(w, http.StatusNotFound, "routing profile not found")
			return
		}
		rpName := rp.Name
		affected := s.targetWorkersForScopeLocked(rp.ApplyAllWorkers, rp.WorkerIDs)
		delete(s.state.RoutingProfiles, profileID)
		s.bumpWorkersLocked(affected, time.Now().UnixMilli())
		s.markDirtyTablesLocked(tableRoutingProfiles)
		if !s.persistOrAbortLocked(w, r) {
			return
		}
		s.mu.Unlock()

		logging.L(r.Context(), "api").InfoContext(r.Context(), "routing profile deleted", "op", "routing.profile_delete", "profile_id", profileID, "name", rpName)
		writeJSON(w, http.StatusOK, map[string]any{"success": true, "deletedId": profileID})

	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func presetRequiresCert(preset string) bool {
	switch strings.TrimSpace(preset) {
	case "ws-tls-cf", "httpupgrade-tls-cf":
		return true
	default:
		return false
	}
}

func certMatchesDomain(certDomain, sni string) bool {
	cd := strings.ToLower(strings.TrimSpace(certDomain))
	target := strings.ToLower(strings.TrimSpace(sni))
	if cd == "" || target == "" {
		return false
	}
	if cd == target {
		return true
	}
	if strings.HasPrefix(cd, "*.") {
		suffix := cd[1:] // ".example.com"
		if strings.HasSuffix(target, suffix) {
			sub := strings.TrimSuffix(target, suffix)
			return sub != "" && !strings.Contains(sub, ".")
		}
	}
	return false
}

func certCandidateNames(c protocol.CertInfo) []string {
	seen := make(map[string]struct{}, 1+len(c.DNSNames))
	out := make([]string, 0, 1+len(c.DNSNames))
	add := func(raw string) {
		norm := strings.ToLower(strings.TrimSpace(raw))
		if norm == "" {
			return
		}
		if _, exists := seen[norm]; exists {
			return
		}
		seen[norm] = struct{}{}
		out = append(out, norm)
	}
	add(c.Domain)
	for _, san := range c.DNSNames {
		add(san)
	}
	return out
}

func matchWorkerCert(wk *protocol.WorkerInfo, rawSNI string) (*protocol.CertInfo, string, string) {
	if wk == nil {
		return nil, "", "主机不存在"
	}
	usable := make([]protocol.CertInfo, 0, len(wk.Certs))
	for _, c := range wk.Certs {
		if strings.TrimSpace(c.CertFile) != "" && strings.TrimSpace(c.KeyFile) != "" && c.DaysLeft >= 0 {
			usable = append(usable, c)
		}
	}
	if len(usable) == 0 {
		return nil, "", "主机未安装任何可用 TLS 证书（请先申请或下发域名证书）"
	}

	sni := strings.ToLower(strings.TrimSpace(rawSNI))
	if sni != "" {
		for i := range usable {
			for _, candidate := range certCandidateNames(usable[i]) {
				if candidate == sni {
					cp := usable[i]
					return &cp, sni, ""
				}
			}
		}
		for i := range usable {
			for _, candidate := range certCandidateNames(usable[i]) {
				if certMatchesDomain(candidate, sni) {
					cp := usable[i]
					return &cp, sni, ""
				}
			}
		}
		return nil, "", fmt.Sprintf("未找到匹配域名 %q 的有效证书", sni)
	}

	for i := range usable {
		for _, candidate := range certCandidateNames(usable[i]) {
			if candidate != "" && !strings.HasPrefix(candidate, "*.") {
				cp := usable[i]
				return &cp, candidate, ""
			}
		}
	}
	return nil, "", "当前仅存在泛域名证书，请填写具体的 TLS ServerName (SNI) 子域名"
}

func buildInboundTemplateRequest(
	workerID, workerName, preset, tlsServerName, shareHost string,
	cert *protocol.CertInfo,
) (protocol.UpsertInboundRequest, error) {
	enabled := true
	req := protocol.UpsertInboundRequest{
		WorkerID:  workerID,
		ShareHost: strings.TrimSpace(shareHost),
		Enabled:   &enabled,
		Sniffing:  &protocol.SniffingSettings{Enabled: true, DestOverride: xraycfg.DefaultSniffingDestOverride},
	}
	sni := strings.TrimSpace(tlsServerName)
	hasCert := cert != nil && strings.TrimSpace(cert.CertFile) != "" && strings.TrimSpace(cert.KeyFile) != ""
	switch strings.TrimSpace(preset) {
	case "reality-vision":
		req.Remark = fmt.Sprintf("%s-vless-reality", workerName)
		req.Protocol = "vless"
		req.Port = 24443
		req.StreamSettings = &protocol.StreamSettings{
			Network:  "tcp",
			Security: "reality",
			RealitySettings: &protocol.RealitySettings{
				Dest:        "www.microsoft.com:443",
				ServerNames: []string{"www.microsoft.com"},
				Fingerprint: "chrome",
				SpiderX:     "/",
			},
		}
	case "xhttp-reality":
		req.Remark = fmt.Sprintf("%s-xhttp-reality", workerName)
		req.Protocol = "vless"
		req.Port = 24444
		req.StreamSettings = &protocol.StreamSettings{
			Network:  "xhttp",
			Security: "reality",
			XHTTPSettings: &protocol.XHTTPSettings{
				Path: "/xhttp",
				Mode: "auto",
			},
			RealitySettings: &protocol.RealitySettings{
				Dest:        "www.microsoft.com:443",
				ServerNames: []string{"www.microsoft.com"},
				Fingerprint: "chrome",
				SpiderX:     "/",
			},
		}
	case "ws-tls-cf":
		if !hasCert {
			return req, fmt.Errorf("模板 %q 需要主机已安装匹配的 TLS 证书", preset)
		}
		if sni == "" {
			sni = strings.TrimSpace(cert.Domain)
		}
		req.Remark = fmt.Sprintf("%s-vless-ws", workerName)
		req.Protocol = "vless"
		req.Port = 443
		req.StreamSettings = &protocol.StreamSettings{
			Network:  "ws",
			Security: "tls",
			WSSettings: &protocol.WSSettings{
				Path: "/ws",
				Host: sni,
			},
			TLSSettings: &protocol.TLSSettings{
				ServerName:    sni,
				ALPN:          []string{"http/1.1"},
				CertFile:      cert.CertFile,
				KeyFile:       cert.KeyFile,
				AllowInsecure: false,
			},
		}
	case "httpupgrade-tls-cf":
		if !hasCert {
			return req, fmt.Errorf("模板 %q 需要主机已安装匹配的 TLS 证书", preset)
		}
		if sni == "" {
			sni = strings.TrimSpace(cert.Domain)
		}
		req.Remark = fmt.Sprintf("%s-vless-hu", workerName)
		req.Protocol = "vless"
		req.Port = 2053
		req.StreamSettings = &protocol.StreamSettings{
			Network:  "httpupgrade",
			Security: "tls",
			HTTPUpgradeSettings: &protocol.HTTPUpgradeSettings{
				Path: "/hu",
				Host: sni,
			},
			TLSSettings: &protocol.TLSSettings{
				ServerName:    sni,
				ALPN:          []string{"http/1.1"},
				CertFile:      cert.CertFile,
				KeyFile:       cert.KeyFile,
				AllowInsecure: false,
			},
		}
	case "hysteria2":
		if sni == "" {
			sni = "bing.com"
		}
		req.Remark = fmt.Sprintf("%s-hysteria2", workerName)
		req.Protocol = "hysteria2"
		req.Port = 8443
		tlsCfg := &protocol.TLSSettings{
			ServerName:    sni,
			ALPN:          []string{"h3"},
			AllowInsecure: true,
		}
		if hasCert {
			tlsCfg.CertFile = cert.CertFile
			tlsCfg.KeyFile = cert.KeyFile
			tlsCfg.AllowInsecure = false
		}
		req.StreamSettings = &protocol.StreamSettings{
			Network:     "udp",
			Security:    "tls",
			TLSSettings: tlsCfg,
		}
	case "tuic":
		if sni == "" {
			sni = "bing.com"
		}
		req.Remark = fmt.Sprintf("%s-tuic", workerName)
		req.Protocol = "tuic"
		req.Port = 9443
		tlsCfg := &protocol.TLSSettings{
			ServerName:    sni,
			ALPN:          []string{"h3"},
			AllowInsecure: true,
		}
		if hasCert {
			tlsCfg.CertFile = cert.CertFile
			tlsCfg.KeyFile = cert.KeyFile
			tlsCfg.AllowInsecure = false
		}
		req.StreamSettings = &protocol.StreamSettings{
			Network:     "udp",
			Security:    "tls",
			TLSSettings: tlsCfg,
		}
		req.TuicSettings = &protocol.TuicSettings{CongestionControl: "bbr"}
	case "anytls":
		if sni == "" {
			sni = "bing.com"
		}
		req.Remark = fmt.Sprintf("%s-anytls", workerName)
		req.Protocol = "anytls"
		req.Port = 10443
		tlsCfg := &protocol.TLSSettings{
			ServerName:    sni,
			ALPN:          []string{"h2", "http/1.1"},
			AllowInsecure: true,
		}
		if hasCert {
			tlsCfg.CertFile = cert.CertFile
			tlsCfg.KeyFile = cert.KeyFile
			tlsCfg.AllowInsecure = false
		}
		req.StreamSettings = &protocol.StreamSettings{
			Network:     "tcp",
			Security:    "tls",
			TLSSettings: tlsCfg,
		}
	default:
		return req, fmt.Errorf("未知模板预设 %q", preset)
	}
	return req, nil
}

func (s *MasterServer) handleDeployInboundTemplate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req protocol.DeployInboundTemplateRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if len(req.WorkerIDs) == 0 {
		writeError(w, http.StatusBadRequest, "请选择至少一台目标主机")
		return
	}
	if len(req.Presets) == 0 {
		writeError(w, http.StatusBadRequest, "请选择至少一个入站模板预设")
		return
	}

	s.mu.Lock()
	now := time.Now()
	nowMs := now.UnixMilli()
	created := make([]protocol.InboundSpec, 0)
	skipped := make([]string, 0)
	affectedWorkers := make(map[string]struct{})

	for _, rawWid := range req.WorkerIDs {
		wkID := strings.TrimSpace(rawWid)
		wk, ok := s.state.Workers[wkID]
		if !ok || wk == nil {
			skipped = append(skipped, fmt.Sprintf("主机 %s 不存在", wkID))
			continue
		}
		matchedCert, resolvedSNI, certErr := matchWorkerCert(wk, req.TlsServerName)
		for _, preset := range req.Presets {
			var useCert *protocol.CertInfo
			useSNI := strings.TrimSpace(req.TlsServerName)
			if presetRequiresCert(preset) {
				if certErr != "" {
					skipped = append(skipped, fmt.Sprintf("%s/%s: %s", wk.Name, preset, certErr))
					continue
				}
				useCert = matchedCert
				useSNI = resolvedSNI
			} else if useSNI != "" && matchedCert != nil {
				useCert = matchedCert
				useSNI = resolvedSNI
			}

			tmplReq, err := buildInboundTemplateRequest(wk.ID, wk.Name, preset, useSNI, req.ShareHost, useCert)
			if err != nil {
				skipped = append(skipped, err.Error())
				continue
			}
			// Auto-increment port if the preset default port is already occupied on this worker.
			candSpec, err := normalizeInboundSpec(tmplReq, nil, wk.Name)
			if err != nil {
				skipped = append(skipped, fmt.Sprintf("%s/%s: %v", wk.Name, preset, err))
				continue
			}
			basePort := tmplReq.Port
			foundPort := false
			for offset := 0; offset < 200; offset++ {
				tryPort := basePort + offset
				if tryPort > 65535 {
					break
				}
				if tryPort == 10085 || tryPort == 10086 {
					continue
				}
				candSpec.Port = tryPort
				if _, msg := s.validatePortConflictLocked(wk.ID, "", *candSpec); msg == "" {
					tmplReq.Port = tryPort
					foundPort = true
					break
				}
			}
			if !foundPort {
				skipped = append(skipped, fmt.Sprintf("%s/%s: 未找到可用端口", wk.Name, preset))
				continue
			}
			ib, err := normalizeInboundSpec(tmplReq, nil, wk.Name)
			if err != nil {
				skipped = append(skipped, fmt.Sprintf("%s/%s: %v", wk.Name, preset, err))
				continue
			}
			s.state.Inbounds[ib.ID] = ib
			affectedWorkers[wk.ID] = struct{}{}
			created = append(created, s.materializeInboundLocked(ib, now))
		}
	}

	if len(created) == 0 && len(skipped) > 0 {
		s.mu.Unlock()
		writeError(w, http.StatusBadRequest, strings.Join(skipped, "；"))
		return
	}
	if len(affectedWorkers) > 0 {
		s.bumpWorkersLocked(affectedWorkers, nowMs)
		s.markDirtyTablesLocked(tableInbounds | tableWorkerState)
		if !s.persistOrAbortLocked(w, r) {
			return
		}
	}
	s.mu.Unlock()

	logging.L(r.Context(), "api").InfoContext(r.Context(), "inbound templates deployed", "op", "routing.deploy_templates", "created", len(created), "skipped", len(skipped), "worker_count", len(affectedWorkers))
	writeJSON(w, http.StatusCreated, map[string]any{
		"success":         true,
		"createdInbounds": created,
		"skipped":         skipped,
	})
}
