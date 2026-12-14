package agent

import (
	"cmp"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/agent/singboxcfg"
	"github.com/wkwbk/MiHub/internal/agent/xraycfg"
	"github.com/wkwbk/MiHub/internal/logging"
)

func balancerMatchesWorker(b *protocol.BalancerSpec, workerID string) bool {
	if b == nil || !b.Enabled {
		return false
	}
	return b.ApplyAllWorkers || slices.Contains(b.WorkerIDs, workerID)
}

func cloneBalancerSpec(b *protocol.BalancerSpec) protocol.BalancerSpec {
	cp := *b
	cp.Selector = append([]string(nil), b.Selector...)
	cp.WorkerIDs = append([]string(nil), b.WorkerIDs...)
	return cp
}

func (s *MasterServer) compileWorkerBalancersLocked(workerID string, compiledOutbounds []protocol.OutboundSpec) []protocol.BalancerSpec {
	if len(s.state.Balancers) == 0 {
		return nil
	}
	list := make([]*protocol.BalancerSpec, 0)
	for _, b := range s.state.Balancers {
		if balancerMatchesWorker(b, workerID) {
			list = append(list, b)
		}
	}
	slices.SortFunc(list, func(a, b *protocol.BalancerSpec) int {
		if c := cmp.Compare(a.Tag, b.Tag); c != 0 {
			return c
		}
		return cmp.Compare(a.ID, b.ID)
	})

	out := make([]protocol.BalancerSpec, 0, len(list))
	for _, b := range list {
		if len(xraycfg.MatchSelectorOutboundTags(b.Selector, compiledOutbounds)) == 0 {
			continue
		}
		out = append(out, cloneBalancerSpec(b))
	}
	return out
}

func (s *MasterServer) normalizeBalancerSpecLocked(
	req protocol.UpsertBalancerRequest,
	existing *protocol.BalancerSpec,
) (*protocol.BalancerSpec, error) {
	tag := strings.TrimSpace(req.Tag)
	if tag == "" && existing != nil {
		tag = existing.Tag
	}
	if tag == "" {
		return nil, fmt.Errorf("负载均衡器 Tag 不能为空")
	}
	if tag == "direct" || tag == "blocked" || tag == "api" {
		return nil, fmt.Errorf("负载均衡器 Tag %q 为保留关键字", tag)
	}
	for _, other := range s.state.Balancers {
		if other == nil {
			continue
		}
		if existing != nil && other.ID == existing.ID {
			continue
		}
		if other.Tag == tag {
			return nil, fmt.Errorf("负载均衡器 Tag %q 已存在", tag)
		}
	}

	selSeen := make(map[string]bool)
	selector := make([]string, 0, len(req.Selector))
	for _, raw := range req.Selector {
		sVal := strings.TrimSpace(raw)
		if sVal != "" && !selSeen[sVal] {
			selSeen[sVal] = true
			selector = append(selector, sVal)
		}
	}
	if len(selector) == 0 {
		return nil, fmt.Errorf("请至少填写一个出站 Tag 前缀选择器 (selector)")
	}

	strategy := strings.TrimSpace(req.Strategy)
	if strategy == "" {
		strategy = "random"
	}
	switch strategy {
	case "random", "leastPing", "roundRobin", "leastLoad":
	default:
		return nil, fmt.Errorf("不支持的负载均衡策略 %q（可选 random / leastPing / roundRobin / leastLoad）", strategy)
	}

	fallback := strings.TrimSpace(req.FallbackTag)
	if fallback == tag {
		return nil, fmt.Errorf("fallbackTag 不能指向自身")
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
		id = "bal-" + rawID[:8]
		createdAt = nowStr
	}

	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	} else if existing != nil {
		enabled = existing.Enabled
	}

	return &protocol.BalancerSpec{
		ID:              id,
		Tag:             tag,
		Remark:          strings.TrimSpace(req.Remark),
		Selector:        selector,
		Strategy:        strategy,
		FallbackTag:     fallback,
		Enabled:         enabled,
		ApplyAllWorkers: req.ApplyAllWorkers,
		WorkerIDs:       s.normalizeWorkerIDsLocked(req.WorkerIDs),
		CreatedAt:       createdAt,
		UpdatedAt:       nowStr,
	}, nil
}

func (s *MasterServer) handleBalancers(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		s.mu.RLock()
		list := make([]protocol.BalancerSpec, 0, len(s.state.Balancers))
		for _, b := range s.state.Balancers {
			if b != nil {
				list = append(list, cloneBalancerSpec(b))
			}
		}
		s.mu.RUnlock()
		slices.SortFunc(list, func(a, b protocol.BalancerSpec) int {
			if c := cmp.Compare(b.CreatedAt, a.CreatedAt); c != 0 {
				return c
			}
			return cmp.Compare(a.Tag, b.Tag)
		})
		writeJSON(w, http.StatusOK, map[string]any{"success": true, "balancers": list})

	case http.MethodPost:
		var req protocol.UpsertBalancerRequest
		if !decodeJSON(w, r, &req) {
			return
		}
		s.mu.Lock()
		if s.state.Balancers == nil {
			s.state.Balancers = make(map[string]*protocol.BalancerSpec)
		}
		b, err := s.normalizeBalancerSpecLocked(req, nil)
		if err != nil {
			s.mu.Unlock()
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		s.state.Balancers[b.ID] = b
		affected := s.targetWorkersForScopeLocked(b.ApplyAllWorkers, b.WorkerIDs)
		if b.Enabled {
			s.bumpWorkersLocked(affected, time.Now().UnixMilli())
		}
		cp := cloneBalancerSpec(b)
		s.markDirtyTablesLocked(tableBalancers)
		if !s.persistOrAbortLocked(w, r) {
			return
		}
		s.mu.Unlock()

		logging.L(r.Context(), "api").InfoContext(r.Context(), "balancer created", "op", "routing.balancer_create", "tag", cp.Tag, "balancer_id", cp.ID, "strategy", cp.Strategy)
		writeJSON(w, http.StatusCreated, map[string]any{"success": true, "balancer": cp})

	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *MasterServer) handleBalancerSubroutes(w http.ResponseWriter, r *http.Request) {
	rel := strings.TrimPrefix(r.URL.Path, "/api/v1/balancers/")
	parts := strings.Split(strings.Trim(rel, "/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		writeError(w, http.StatusBadRequest, "missing balancer id")
		return
	}
	balancerID := parts[0]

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
		b, exists := s.state.Balancers[balancerID]
		if !exists || b == nil {
			s.mu.Unlock()
			writeError(w, http.StatusNotFound, "balancer not found")
			return
		}
		nextEnabled := !b.Enabled
		if req.Enabled != nil {
			nextEnabled = *req.Enabled
		}
		b.Enabled = nextEnabled
		b.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
		affected := s.targetWorkersForScopeLocked(b.ApplyAllWorkers, b.WorkerIDs)
		s.bumpWorkersLocked(affected, time.Now().UnixMilli())
		cp := cloneBalancerSpec(b)
		s.markDirtyTablesLocked(tableBalancers)
		if !s.persistOrAbortLocked(w, r) {
			return
		}
		s.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"success": true, "balancer": cp})
		return
	}

	switch r.Method {
	case http.MethodGet:
		s.mu.RLock()
		b, exists := s.state.Balancers[balancerID]
		if !exists || b == nil {
			s.mu.RUnlock()
			writeError(w, http.StatusNotFound, "balancer not found")
			return
		}
		cp := cloneBalancerSpec(b)
		s.mu.RUnlock()
		writeJSON(w, http.StatusOK, map[string]any{"success": true, "balancer": cp})

	case http.MethodPut:
		var req protocol.UpsertBalancerRequest
		if !decodeJSON(w, r, &req) {
			return
		}
		s.mu.Lock()
		existing, exists := s.state.Balancers[balancerID]
		if !exists || existing == nil {
			s.mu.Unlock()
			writeError(w, http.StatusNotFound, "balancer not found")
			return
		}
		oldAffected := s.targetWorkersForScopeLocked(existing.ApplyAllWorkers, existing.WorkerIDs)
		updated, err := s.normalizeBalancerSpecLocked(req, existing)
		if err != nil {
			s.mu.Unlock()
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		s.state.Balancers[balancerID] = updated
		newAffected := s.targetWorkersForScopeLocked(updated.ApplyAllWorkers, updated.WorkerIDs)
		s.bumpWorkersLocked(mergeWorkerSets(oldAffected, newAffected), time.Now().UnixMilli())
		cp := cloneBalancerSpec(updated)
		s.markDirtyTablesLocked(tableBalancers)
		if !s.persistOrAbortLocked(w, r) {
			return
		}
		s.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"success": true, "balancer": cp})

	case http.MethodDelete:
		s.mu.Lock()
		b, exists := s.state.Balancers[balancerID]
		if !exists || b == nil {
			s.mu.Unlock()
			writeError(w, http.StatusNotFound, "balancer not found")
			return
		}
		bTag := b.Tag
		affected := s.targetWorkersForScopeLocked(b.ApplyAllWorkers, b.WorkerIDs)
		delete(s.state.Balancers, balancerID)
		s.bumpWorkersLocked(affected, time.Now().UnixMilli())
		s.markDirtyTablesLocked(tableBalancers)
		if !s.persistOrAbortLocked(w, r) {
			return
		}
		s.mu.Unlock()
		logging.L(r.Context(), "api").InfoContext(r.Context(), "balancer deleted", "op", "routing.balancer_delete", "balancer_id", balancerID, "tag", bTag)
		writeJSON(w, http.StatusOK, map[string]any{"success": true, "deletedId": balancerID})

	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func defaultObservatoryConfig() protocol.ObservatoryConfig {
	return protocol.ObservatoryConfig{
		Enabled:           false,
		ProbeURL:          "https://www.gstatic.com/generate_204",
		ProbeInterval:     "1m",
		EnableConcurrency: false,
	}
}

func (s *MasterServer) handleObservatory(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		s.mu.RLock()
		cfg := defaultObservatoryConfig()
		if s.state.Observatory != nil {
			cfg = *s.state.Observatory
			cfg.SubjectSelector = append([]string(nil), s.state.Observatory.SubjectSelector...)
		}
		s.mu.RUnlock()
		writeJSON(w, http.StatusOK, map[string]any{"success": true, "observatory": cfg})

	case http.MethodPost, http.MethodPut:
		var req protocol.ObservatoryConfig
		if !decodeJSON(w, r, &req) {
			return
		}
		if strings.TrimSpace(req.ProbeURL) == "" {
			req.ProbeURL = "https://www.gstatic.com/generate_204"
		} else {
			req.ProbeURL = strings.TrimSpace(req.ProbeURL)
		}
		if strings.TrimSpace(req.ProbeInterval) == "" {
			req.ProbeInterval = "1m"
		} else {
			req.ProbeInterval = strings.TrimSpace(req.ProbeInterval)
		}
		var cleanSel []string
		for _, sVal := range req.SubjectSelector {
			if t := strings.TrimSpace(sVal); t != "" {
				cleanSel = append(cleanSel, t)
			}
		}
		req.SubjectSelector = cleanSel

		s.mu.Lock()
		s.state.Observatory = &req
		allWorkers := make(map[string]struct{}, len(s.state.Workers))
		for id := range s.state.Workers {
			allWorkers[id] = struct{}{}
		}
		s.bumpWorkersLocked(allWorkers, time.Now().UnixMilli())
		s.markDirtyTablesLocked(tableKVConfig)
		if !s.persistOrAbortLocked(w, r) {
			return
		}
		s.mu.Unlock()

		writeJSON(w, http.StatusOK, map[string]any{"success": true, "observatory": req})

	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *MasterServer) handleRoutingTest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req protocol.RouteTestRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	req.WorkerID = strings.TrimSpace(req.WorkerID)
	if req.WorkerID == "" {
		writeError(w, http.StatusBadRequest, "workerId is required")
		return
	}

	s.mu.Lock()
	if _, exists := s.state.Workers[req.WorkerID]; !exists {
		s.mu.Unlock()
		writeError(w, http.StatusNotFound, "worker not found")
		return
	}
	outbounds := s.compileWorkerOutboundsLocked(req.WorkerID)
	balancers := s.compileWorkerBalancersLocked(req.WorkerID, outbounds)
	rules := s.compileWorkerRoutingRulesWithSourceLocked(req.WorkerID, outbounds, balancers)
	sbInboundTags := make(map[string]bool)
	hasXrayInbound := false
	hasSingboxInbound := false
	inboundCoreByTag := make(map[string]string)
	for _, ib := range s.state.Inbounds {
		if ib == nil || ib.WorkerID != req.WorkerID || !protocol.InboundActive(*ib, time.Now().UnixMilli()) {
			continue
		}
		core := "xray"
		if singboxcfg.IsSingboxInbound(*ib) {
			core = "sing-box"
		}
		tag := strings.TrimSpace(ib.Tag)
		if tag != "" {
			inboundCoreByTag[strings.ToLower(tag)] = core
		}
		if core == "sing-box" {
			hasSingboxInbound = true
			if tag != "" {
				sbInboundTags[tag] = true
			}
		} else {
			hasXrayInbound = true
		}
	}
	s.mu.Unlock()

	targetCore := strings.ToLower(strings.TrimSpace(req.Core))
	switch targetCore {
	case "sing-box", "singbox":
		targetCore = "sing-box"
	case "xray":
		targetCore = "xray"
	default:
		targetCore = ""
		if inTag := strings.ToLower(strings.TrimSpace(req.InboundTag)); inTag != "" {
			if c, ok := inboundCoreByTag[inTag]; ok {
				targetCore = c
			}
		}
		if targetCore == "" {
			if hasSingboxInbound && !hasXrayInbound {
				targetCore = "sing-box"
			} else {
				targetCore = "xray"
			}
		}
	}

	var result protocol.RouteTestResponse
	if targetCore == "sing-box" {
		result = singboxcfg.EvaluateRoute(req, rules, outbounds, balancers, sbInboundTags)
	} else {
		result = xraycfg.EvaluateRoute(req, rules, outbounds, balancers)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"result":  result,
	})
}
