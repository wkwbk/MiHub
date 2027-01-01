package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"

	"github.com/wkwbk/MiHub/internal/repo"
)

type captureResponseWriter struct {
	header http.Header
	body   bytes.Buffer
	status int
}

func newCaptureResponseWriter() *captureResponseWriter {
	return &captureResponseWriter{
		header: make(http.Header),
		status: http.StatusOK,
	}
}

func (c *captureResponseWriter) Header() http.Header { return c.header }
func (c *captureResponseWriter) WriteHeader(code int) {
	c.status = code
}
func (c *captureResponseWriter) Write(p []byte) (int, error) {
	return c.body.Write(p)
}

func isAgentNodeCacheInvalidatingRoute(method, subPath string) bool {
	if method != http.MethodPost && method != http.MethodPut && method != http.MethodPatch && method != http.MethodDelete {
		return false
	}
	return strings.HasPrefix(subPath, "/users") ||
		strings.HasPrefix(subPath, "/workers") ||
		strings.HasPrefix(subPath, "/worker-tags") ||
		strings.HasPrefix(subPath, "/inbounds") ||
		strings.HasPrefix(subPath, "/hosts") ||
		subPath == "/state/import"
}

func (rt *Router) resolveAgentEndpoint(r *http.Request) string {
	if orig := resolvePublicOrRequestOrigin(r, rt.publicURL); orig != "" {
		return orig
	}
	return "http://127.0.0.1:18080"
}

func (rt *Router) handleAgentConfig(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "Method Not Allowed")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	workerToken := ""
	if rt.master != nil {
		workerToken = strings.TrimSpace(rt.master.WorkerToken())
	}
	_, ghProxy := rt.resolveSavedGitHubConfig(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"config": map[string]any{
			"enabled":     true,
			"endpoint":    rt.resolveAgentEndpoint(r),
			"hasToken":    workerToken != "",
			"workerToken": workerToken,
			"githubProxy": ghProxy,
		},
	})
}

func (rt *Router) handleAgentControlPlane(w http.ResponseWriter, r *http.Request) {
	// Rewrite /api/agent/* -> /api/v1/* for direct in-process dispatch on MasterServer.
	cloned := r.Clone(r.Context())
	subPath := "/"
	if cloned.URL != nil {
		urlCopy := *cloned.URL
		suffix := strings.TrimPrefix(urlCopy.Path, "/api/agent")
		if suffix == "" {
			suffix = "/"
		}
		subPath = suffix
		urlCopy.Path = "/api/v1" + suffix
		cloned.URL = &urlCopy
	}

	if r.Method == http.MethodPost && subPath == "/probe" {
		rt.handleAgentProbeControlPlane(w, r, cloned)
		return
	}

	isMutating := r.Method == http.MethodPost || r.Method == http.MethodPut || r.Method == http.MethodPatch || r.Method == http.MethodDelete
	if !isMutating {
		rt.master.ServeInProcessPanel(w, cloned)
		return
	}

	var batchDeleteUserIDs []string
	if r.Method == http.MethodPost && subPath == "/users/batch" && cloned.Body != nil {
		if bodyBytes, err := io.ReadAll(io.LimitReader(cloned.Body, 1<<20)); err == nil {
			cloned.Body = io.NopCloser(bytes.NewReader(bodyBytes))
			var batchReq struct {
				Action string   `json:"action"`
				IDs    []string `json:"ids"`
			}
			if json.Unmarshal(bodyBytes, &batchReq) == nil && strings.EqualFold(strings.TrimSpace(batchReq.Action), "delete") {
				batchDeleteUserIDs = batchReq.IDs
			}
		}
	}

	srw := &statusResponseWriter{ResponseWriter: w}
	rt.master.ServeInProcessPanel(srw, cloned)
	st := srw.status
	if st == 0 {
		st = http.StatusOK
	}
	if st >= 200 && st < 300 {
		if r.Method == http.MethodDelete && strings.HasPrefix(subPath, "/users/") {
			deletedID := strings.Trim(strings.TrimPrefix(subPath, "/users/"), "/")
			if deletedID != "" && !strings.Contains(deletedID, "/") && rt.data != nil {
				_, _ = rt.data.PruneSelfHostedUserRefsFromProfiles(r.Context(), []string{deletedID})
			}
		}
		if len(batchDeleteUserIDs) > 0 && rt.data != nil {
			_, _ = rt.data.PruneSelfHostedUserRefsFromProfiles(r.Context(), batchDeleteUserIDs)
		}
		if isAgentNodeCacheInvalidatingRoute(r.Method, subPath) {
			invalidateNodeCaches(r.Context(), rt.cache, rt.data)
		}
		rt.recordAgentMutationAudit(r, subPath, nil)
	}
}

type agentProbeControlReq struct {
	Targets []struct {
		ID  string `json:"id"`
		URL string `json:"url"`
	} `json:"targets"`
	Mode         string `json:"mode"`
	RefreshEntry bool   `json:"refreshEntry"`
	IncludeEntry bool   `json:"includeEntry"`
	Persist      *bool  `json:"persist"`
}

func decodeAgentProbeControlRequest(r *http.Request, cloned *http.Request) (agentProbeControlReq, []string, map[string]string) {
	var reqBytes []byte
	if r.Body != nil {
		var readErr error
		reqBytes, readErr = io.ReadAll(io.LimitReader(r.Body, maxNormalBodyBytes+1))
		if readErr == nil {
			if int64(len(reqBytes)) <= maxNormalBodyBytes {
				cloned.Body = io.NopCloser(bytes.NewReader(reqBytes))
				cloned.ContentLength = int64(len(reqBytes))
			} else {
				cloned.Body = io.NopCloser(io.MultiReader(bytes.NewReader(reqBytes), r.Body))
			}
		}
	}

	var probeReq agentProbeControlReq
	if len(reqBytes) > 0 && int64(len(reqBytes)) <= maxNormalBodyBytes {
		_ = json.Unmarshal(reqBytes, &probeReq)
	}

	reqURLByID := make(map[string]string, len(probeReq.Targets))
	reqIDs := make([]string, 0, len(probeReq.Targets))
	seenReqIDs := make(map[string]struct{}, len(probeReq.Targets))
	for _, target := range probeReq.Targets {
		id := strings.TrimSpace(target.ID)
		if id == "" {
			continue
		}
		if rawURL := strings.TrimSpace(target.URL); rawURL != "" && reqURLByID[id] == "" {
			reqURLByID[id] = rawURL
		}
		if _, ok := seenReqIDs[id]; ok {
			continue
		}
		seenReqIDs[id] = struct{}{}
		reqIDs = append(reqIDs, id)
	}
	return probeReq, reqIDs, reqURLByID
}

func collectAgentProbeEntryInputs(probeReq agentProbeControlReq, existingNodes map[string]map[string]any, reqIDs []string, reqURLByID map[string]string) []inspectNodeInput {
	entryInputs := make([]inspectNodeInput, 0, len(reqIDs))
	wantEphemeralEntry := probeReq.IncludeEntry || probeReq.RefreshEntry || probeReq.Mode == "geo" || probeReq.Mode == "speed"
	for _, id := range reqIDs {
		nodeMap := existingNodes[id]
		if nodeMap == nil {
			if wantEphemeralEntry {
				if rawURL := reqURLByID[id]; rawURL != "" {
					entryInputs = append(entryInputs, inspectNodeInput{ID: id, URL: rawURL})
				}
			}
			continue
		}
		prevNet, _ := nodeMap["network"].(map[string]any)
		if !probeReq.RefreshEntry && mapStr(prevNet, "ip") != "" {
			continue
		}
		rawURL := trimmedStr(nodeMap, "url")
		if rawURL == "" {
			rawURL = reqURLByID[id]
		}
		if rawURL != "" {
			entryInputs = append(entryInputs, inspectNodeInput{ID: id, URL: rawURL})
		}
	}
	return entryInputs
}

func buildAgentProbeResultMaps(
	m map[string]any,
	nodeMap map[string]any,
	freshEntry map[string]any,
	fallbackCore, now string,
	refreshEntry bool,
) (probeMap map[string]any, storageNet map[string]any) {
	itemOK, _ := m["ok"].(bool)
	probeMode := trimmedStr(m, "probeMode")
	status := "error"
	if itemOK {
		status = "ok"
	} else if probeMode == "unsupported" {
		status = "unsupported"
	}

	latency := int64(-1)
	if itemOK {
		latency = 1
		if lat, hasLat := repo.ToInt64(m["latencyMs"]); hasLat && lat > 1 {
			latency = lat
		}
	}

	probeMap = map[string]any{
		"status":   status,
		"latency":  latency,
		"mode":     "agent",
		"testedAt": now,
	}
	if !itemOK {
		if errMsg := trimmedStr(m, "error"); errMsg != "" {
			probeMap["message"] = errMsg
		}
	}
	if probeMode != "" {
		probeMap["probeMode"] = probeMode
	}
	coreEngine := trimmedStr(m, "coreEngine")
	if coreEngine == "" {
		coreEngine = fallbackCore
	}
	if coreEngine != "" {
		probeMap["coreEngine"] = coreEngine
	}
	if spd, okSpd := m["speedMbps"].(float64); okSpd && spd > 0 {
		probeMap["speedMbps"] = spd
	}
	if spdErr := trimmedStr(m, "speedError"); spdErr != "" {
		probeMap["speedError"] = spdErr
	}
	if nodeMap != nil {
		applyProbeUptimeCounters(nodeMap, probeMap, itemOK)
	}

	var prevNet map[string]any
	if nodeMap != nil {
		prevNet, _ = nodeMap["network"].(map[string]any)
	}
	exitIP := trimmedStr(m, "exitIp")
	hasFreshExit := itemOK && probeMode == "core" && exitIP != ""

	var mergedNet map[string]any
	if freshEntry != nil && (refreshEntry || mapStr(prevNet, "ip") == "") {
		if hasFreshExit {
			mergedNet = mergeExitProbeIntoNetwork(freshEntry, exitIP, trimmedStr(m, "country"), trimmedStr(m, "asn"), trimmedStr(m, "org"), now)
		} else {
			mergedNet = mergeEntryNetworkWithExisting(freshEntry, prevNet, now)
		}
	} else if hasFreshExit {
		mergedNet = mergeExitProbeIntoNetwork(prevNet, exitIP, trimmedStr(m, "country"), trimmedStr(m, "asn"), trimmedStr(m, "org"), now)
	}
	if mergedNet != nil {
		storageNet = cloneNetworkForStorage(mergedNet)
	}
	return probeMap, storageNet
}

func (rt *Router) enrichAndPersistAgentProbeResponse(
	ctx context.Context,
	w http.ResponseWriter,
	status int,
	raw []byte,
	existingNodes map[string]map[string]any,
	entryResults map[string]map[string]any,
	refreshEntry, shouldPersist bool,
) {
	if status < 200 || status >= 300 {
		w.WriteHeader(status)
		_, _ = w.Write(raw)
		return
	}
	var payload map[string]any
	if json.Unmarshal(raw, &payload) != nil || payload == nil {
		w.WriteHeader(status)
		_, _ = w.Write(raw)
		return
	}
	rawResults, ok := payload["results"].([]any)
	if !ok || len(rawResults) == 0 {
		w.WriteHeader(status)
		_, _ = w.Write(raw)
		return
	}

	if rt.data != nil {
		missingIDs := make([]string, 0, len(rawResults))
		for _, item := range rawResults {
			if m, ok := item.(map[string]any); ok {
				if id := trimmedStr(m, "id"); id != "" && existingNodes[id] == nil {
					missingIDs = append(missingIDs, id)
				}
			}
		}
		if len(missingIDs) > 0 {
			extraNodes, _ := rt.data.GetNodesByIDs(ctx, missingIDs)
			if existingNodes == nil {
				existingNodes = extraNodes
			} else {
				for k, v := range extraNodes {
					existingNodes[k] = v
				}
			}
		}
	}

	now := nowISO()
	fallbackCore := trimmedStr(payload, "probeCore")
	patches := make([]repo.NodeRuntimePatch, 0, len(rawResults))
	persistedProbes := make(map[string]any, len(rawResults))
	persistedNetworks := make(map[string]any)

	for _, item := range rawResults {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		id := trimmedStr(m, "id")
		if id == "" {
			continue
		}
		nodeMap := existingNodes[id]
		probeMap, storageNet := buildAgentProbeResultMaps(m, nodeMap, entryResults[id], fallbackCore, now, refreshEntry)
		if storageNet != nil {
			persistedNetworks[id] = storageNet
		}
		persistedProbes[id] = probeMap
		if shouldPersist && nodeMap != nil {
			patches = append(patches, repo.NodeRuntimePatch{
				ID:      id,
				Probe:   probeMap,
				Network: storageNet,
			})
		}
	}

	if len(patches) > 0 && rt.data != nil {
		_ = rt.data.BatchUpdateNodeRuntime(ctx, patches)
	}
	if len(persistedProbes) > 0 || len(persistedNetworks) > 0 {
		payload["probes"] = persistedProbes
		if len(persistedNetworks) > 0 {
			payload["networks"] = persistedNetworks
		}
		payload["testedAt"] = now
		writeJSON(w, status, payload)
		return
	}
	w.WriteHeader(status)
	_, _ = w.Write(raw)
}

func (rt *Router) handleAgentProbeControlPlane(w http.ResponseWriter, r *http.Request, cloned *http.Request) {
	probeReq, reqIDs, reqURLByID := decodeAgentProbeControlRequest(r, cloned)
	shouldPersist := probeReq.Persist == nil || *probeReq.Persist

	var existingNodes map[string]map[string]any
	if rt.data != nil && len(reqIDs) > 0 {
		existingNodes, _ = rt.data.GetNodesByIDs(r.Context(), reqIDs)
	}

	entryInputs := collectAgentProbeEntryInputs(probeReq, existingNodes, reqIDs, reqURLByID)
	var entryResults map[string]map[string]any
	var entryWG sync.WaitGroup
	if len(entryInputs) > 0 && rt.probe != nil {
		entryWG.Add(1)
		go func() {
			defer entryWG.Done()
			entryResults = rt.probe.InspectNodes(r.Context(), entryInputs, probeReq.RefreshEntry)
		}()
	}

	capW := newCaptureResponseWriter()
	if rt.agentProbeTestHandler != nil {
		rt.agentProbeTestHandler.ServeHTTP(capW, cloned)
	} else {
		rt.master.ServeInProcessPanel(capW, cloned)
	}
	entryWG.Wait()

	for k, vals := range capW.header {
		for _, v := range vals {
			w.Header().Add(k, v)
		}
	}
	rt.enrichAndPersistAgentProbeResponse(
		r.Context(), w, capW.status, capW.body.Bytes(),
		existingNodes, entryResults, probeReq.RefreshEntry, shouldPersist,
	)
}

func applyProbeUptimeCounters(existingNode map[string]any, probeMap map[string]any, itemOK bool) {
	var okCount, totalCount int64
	if existingNode != nil {
		if prevProbe, ok := existingNode["probe"].(map[string]any); ok {
			if prevOK, ok1 := repo.ToInt64(prevProbe["okCount"]); ok1 && prevOK > 0 {
				okCount = prevOK
			}
			if prevTotal, ok2 := repo.ToInt64(prevProbe["totalCount"]); ok2 && prevTotal > 0 {
				totalCount = prevTotal
			}
		}
	}
	totalCount++
	if itemOK {
		okCount++
	}
	if okCount > totalCount {
		okCount = totalCount
	}
	probeMap["okCount"] = okCount
	probeMap["totalCount"] = totalCount
	probeMap["uptimePct"] = int(okCount * 100 / totalCount)
}

// RunScheduledNodeProbe performs a lightweight latency probe across up to 50 enabled nodes and persists uptime/latency stats.
func (rt *Router) RunScheduledNodeProbe(ctx context.Context) (map[string]any, error) {
	if rt == nil || rt.data == nil || rt.master == nil {
		return map[string]any{"probed": 0, "ok": 0}, nil
	}
	nodes, err := rt.data.ListManualNodes(ctx)
	if err != nil {
		return nil, err
	}
	targets := make([]map[string]any, 0, 50)
	existingNodes := make(map[string]map[string]any, 50)
	for _, n := range nodes {
		if len(targets) >= 50 {
			break
		}
		if en, exists := n["enabled"].(bool); exists && !en {
			continue
		}
		id := trimmedStr(n, "id")
		rawURL := trimmedStr(n, "url")
		if id == "" || rawURL == "" {
			continue
		}
		existingNodes[id] = n
		targets = append(targets, map[string]any{
			"id":  id,
			"url": rawURL,
		})
	}
	if len(targets) == 0 {
		return map[string]any{"probed": 0, "ok": 0}, nil
	}

	reqBody, err := json.Marshal(map[string]any{
		"targets":   targets,
		"mode":      "latency",
		"timeoutMs": 5000,
	})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://in-process/api/v1/probe", bytes.NewReader(reqBody))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")

	capW := newCaptureResponseWriter()
	rt.master.ServeInProcessPanel(capW, req)
	if capW.status < 200 || capW.status >= 300 {
		return map[string]any{"probed": 0, "ok": 0, "status": capW.status}, nil
	}

	var payload map[string]any
	if err := json.Unmarshal(capW.body.Bytes(), &payload); err != nil || payload == nil {
		return map[string]any{"probed": 0, "ok": 0}, nil
	}
	rawResults, _ := payload["results"].([]any)
	fallbackCore := trimmedStr(payload, "probeCore")
	now := nowISO()
	patches := make([]repo.NodeRuntimePatch, 0, len(rawResults))
	okCount := 0

	for _, item := range rawResults {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		id := trimmedStr(m, "id")
		if id == "" || existingNodes[id] == nil {
			continue
		}
		itemOK, _ := m["ok"].(bool)
		if itemOK {
			okCount++
		}
		probeMode := trimmedStr(m, "probeMode")
		status := "error"
		if itemOK {
			status = "ok"
		} else if probeMode == "unsupported" {
			status = "unsupported"
		}
		latency := int64(-1)
		if itemOK {
			if lat, hasLat := repo.ToInt64(m["latencyMs"]); hasLat {
				if lat < 1 {
					lat = 1
				}
				latency = lat
			} else {
				latency = 1
			}
		}
		probeMap := map[string]any{
			"status":   status,
			"latency":  latency,
			"mode":     "scheduled",
			"testedAt": now,
		}
		if !itemOK {
			if errMsg := trimmedStr(m, "error"); errMsg != "" {
				probeMap["message"] = errMsg
			}
		}
		if probeMode != "" {
			probeMap["probeMode"] = probeMode
		}
		coreEngine := trimmedStr(m, "coreEngine")
		if coreEngine == "" {
			coreEngine = fallbackCore
		}
		if coreEngine != "" {
			probeMap["coreEngine"] = coreEngine
		}
		applyProbeUptimeCounters(existingNodes[id], probeMap, itemOK)
		patches = append(patches, repo.NodeRuntimePatch{
			ID:    id,
			Probe: probeMap,
		})
	}
	if len(patches) > 0 {
		if err := rt.data.BatchUpdateNodeRuntime(ctx, patches); err != nil {
			return nil, err
		}
	}
	return map[string]any{
		"probed": len(patches),
		"ok":     okCount,
	}, nil
}

func (rt *Router) recordAgentMutationAudit(r *http.Request, subPath string, extra map[string]any) {
	action := ""
	target := subPath
	switch {
	case r.Method == http.MethodDelete && strings.HasPrefix(subPath, "/workers/"):
		action = "agent.worker_delete"
		target = strings.TrimPrefix(subPath, "/workers/")
	case r.Method == http.MethodPost && strings.HasPrefix(subPath, "/workers/") && strings.HasSuffix(subPath, "/command"):
		action = "agent.worker_command"
		target = strings.TrimSuffix(strings.TrimPrefix(subPath, "/workers/"), "/command")
	case r.Method == http.MethodPost && subPath == "/state/import":
		action = "agent.state_import"
	case r.Method == http.MethodDelete && strings.HasPrefix(subPath, "/users/"):
		action = "agent.user_delete"
		target = strings.TrimPrefix(subPath, "/users/")
	case strings.HasPrefix(subPath, "/users"):
		action = "agent.user_mutation"
	case strings.HasPrefix(subPath, "/inbounds"):
		action = "agent.inbound_mutation"
	case strings.HasPrefix(subPath, "/hosts"):
		action = "agent.host_mutation"
	default:
		return
	}
	detail := map[string]any{"method": r.Method, "path": subPath}
	for k, v := range extra {
		detail[k] = v
	}
	rt.recordAudit(r, "agent", action, target, "success", detail)
}
