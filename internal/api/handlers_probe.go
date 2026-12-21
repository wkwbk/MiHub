package api

import (
	"net/http"
	"strings"
	"sync"

	"github.com/wkwbk/MiHub/internal/core"
	"github.com/wkwbk/MiHub/internal/repo"
)

// =========================================================================
// Native Go Probes: POST /api/nodes/tcping & POST /api/nodes/inspect (admin)
// =========================================================================

// Handle POST /api/nodes/tcping: max 30 targets, concurrency 10, timeout 500..8000ms (def 3000).
func (rt *Router) handleNodesTcping(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeStandardError(w, http.StatusMethodNotAllowed, "Method Not Allowed", "INTERNAL_ERROR")
		return
	}
	body, err := readJSONWithLimit(w, r, maxNormalBodyBytes)
	if err != nil {
		writeBodyReadFail(w, err, "Invalid JSON format")
		return
	}
	rawTargets, _ := body["targets"].([]any)
	if len(rawTargets) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{"success": true, "results": map[string]any{}})
		return
	}
	if len(rawTargets) > 30 {
		rawTargets = rawTargets[:30]
	}

	timeoutMs := 3000
	if n, ok := repo.ToInt64(body["timeoutMs"]); ok && n > 0 {
		timeoutMs = int(n)
	}
	if timeoutMs < 500 {
		timeoutMs = 500
	} else if timeoutMs > 8000 {
		timeoutMs = 8000
	}

	tasks := make([]tcpingTarget, 0, len(rawTargets))
	taskURLs := make(map[string]string, len(rawTargets))
	for _, el := range rawTargets {
		m, ok := el.(map[string]any)
		if !ok {
			continue
		}
		id := trimmedStr(m, "id")
		host := trimmedStr(m, "host")
		rawURL := trimmedStr(m, "url")
		var port int
		if p, ok := repo.ToInt64(m["port"]); ok {
			port = int(p)
		}
		if (host == "" || port <= 0) && rawURL != "" {
			if ir := core.ParseURLToNodeIRRaw(rawURL); ir != nil {
				if host == "" {
					host = ir.Server
				}
				if port <= 0 {
					port = ir.Port
				}
			}
		}
		if id == "" {
			continue
		}
		if rawURL != "" && taskURLs[id] == "" {
			taskURLs[id] = rawURL
		}
		tasks = append(tasks, tcpingTarget{ID: id, Host: strings.Trim(host, "[]"), Port: port})
	}

	includeEntry := toBoolFlag(body["includeEntry"])
	refreshEntry := toBoolFlag(body["refreshEntry"])

	var existingNodes map[string]map[string]any
	var entryInputs []inspectNodeInput
	if (includeEntry || refreshEntry) && rt.probe != nil && len(tasks) > 0 {
		taskIDs := make([]string, 0, len(tasks))
		seenIDs := make(map[string]struct{}, len(tasks))
		for _, task := range tasks {
			if task.ID == "" {
				continue
			}
			if _, ok := seenIDs[task.ID]; ok {
				continue
			}
			seenIDs[task.ID] = struct{}{}
			taskIDs = append(taskIDs, task.ID)
		}
		if len(taskIDs) > 0 {
			if rt.data != nil {
				existingNodes, _ = rt.data.GetNodesByIDs(r.Context(), taskIDs)
			}
			for _, id := range taskIDs {
				if nodeMap := existingNodes[id]; nodeMap != nil {
					prevNet, _ := nodeMap["network"].(map[string]any)
					if !refreshEntry && mapStr(prevNet, "ip") != "" {
						continue
					}
					rawURL := trimmedStr(nodeMap, "url")
					if rawURL == "" {
						rawURL = taskURLs[id]
					}
					if rawURL != "" {
						entryInputs = append(entryInputs, inspectNodeInput{ID: id, URL: rawURL})
					}
					continue
				}
				if rawURL := taskURLs[id]; rawURL != "" {
					entryInputs = append(entryInputs, inspectNodeInput{ID: id, URL: rawURL})
				}
			}
		}
	}

	var results map[string]map[string]any
	var entryResults map[string]map[string]any
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		results = rt.probe.Tcping(r.Context(), tasks, timeoutMs)
	}()
	if len(entryInputs) > 0 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			entryResults = rt.probe.InspectNodes(r.Context(), entryInputs, refreshEntry)
		}()
	}
	wg.Wait()

	testedAt := nowISO()
	for _, res := range results {
		res["testedAt"] = testedAt
	}

	persistedNetworks := make(map[string]any)
	for id, freshEntry := range entryResults {
		var prevNet map[string]any
		if nodeMap := existingNodes[id]; nodeMap != nil {
			prevNet, _ = nodeMap["network"].(map[string]any)
		}
		merged := mergeEntryNetworkWithExisting(freshEntry, prevNet, testedAt)
		if storageNet := cloneNetworkForStorage(merged); storageNet != nil {
			persistedNetworks[id] = storageNet
		}
	}

	shouldPersist := true
	if rawPersist, exists := body["persist"]; exists {
		shouldPersist = toBoolFlag(rawPersist)
	}
	persistedCount := 0
	if shouldPersist && rt.data != nil {
		patches := make([]repo.NodeRuntimePatch, 0, len(results))
		for id, res := range results {
			probeMap := map[string]any{
				"status":   strVal(res, "status"),
				"latency":  res["latency"],
				"mode":     "tcping",
				"testedAt": testedAt,
			}
			if msg := strVal(res, "message"); msg != "" {
				probeMap["message"] = msg
			}
			storageNet, _ := persistedNetworks[id].(map[string]any)
			patches = append(patches, repo.NodeRuntimePatch{
				ID:      id,
				Probe:   probeMap,
				Network: storageNet,
			})
		}
		if rt.data.BatchUpdateNodeRuntime(r.Context(), patches) == nil {
			persistedCount = len(patches)
		}
	}

	respBody := map[string]any{
		"success":        true,
		"results":        results,
		"count":          len(results),
		"testedAt":       testedAt,
		"persistedCount": persistedCount,
	}
	if len(persistedNetworks) > 0 {
		respBody["networks"] = persistedNetworks
	}
	writeJSON(w, http.StatusOK, respBody)
}

// Handle POST /api/nodes/inspect: max 200 nodes, DoH DNS (6h cache) + ip-api batch (24h cache) + CDN/Relay/Direct classification + SQLite persistence.
func (rt *Router) handleNodesInspect(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeStandardError(w, http.StatusMethodNotAllowed, "Method Not Allowed", "INTERNAL_ERROR")
		return
	}
	body, err := readJSONWithLimit(w, r, maxNormalBodyBytes)
	if err != nil {
		writeBodyReadFail(w, err, "Invalid JSON format")
		return
	}
	rawNodes, _ := body["nodes"].([]any)
	if len(rawNodes) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{"success": true, "results": map[string]any{}})
		return
	}
	if len(rawNodes) > 200 {
		rawNodes = rawNodes[:200]
	}
	forceRefresh := toBoolFlag(body["forceRefresh"])
	shouldPersist := true
	if rawPersist, exists := body["persist"]; exists {
		shouldPersist = toBoolFlag(rawPersist)
	}

	inputs := make([]inspectNodeInput, 0, len(rawNodes))
	nodeIDs := make([]string, 0, len(rawNodes))
	for _, el := range rawNodes {
		m, ok := el.(map[string]any)
		if !ok {
			continue
		}
		id := trimmedStr(m, "id")
		rawURL := trimmedStr(m, "url")
		if id == "" || rawURL == "" {
			continue
		}
		inputs = append(inputs, inspectNodeInput{ID: id, URL: rawURL})
		nodeIDs = append(nodeIDs, id)
	}

	var existingNodes map[string]map[string]any
	if rt.data != nil && len(nodeIDs) > 0 {
		existingNodes, _ = rt.data.GetNodesByIDs(r.Context(), nodeIDs)
	}

	rawResults := rt.probe.InspectNodes(r.Context(), inputs, forceRefresh)
	now := nowISO()
	results := make(map[string]map[string]any, len(rawResults))
	patches := make([]repo.NodeRuntimePatch, 0, len(rawResults))
	for id, fresh := range rawResults {
		var prevNet map[string]any
		if nodeMap := existingNodes[id]; nodeMap != nil {
			prevNet, _ = nodeMap["network"].(map[string]any)
		}
		merged := mergeEntryNetworkWithExisting(fresh, prevNet, now)
		merged["id"] = id
		results[id] = merged
		if shouldPersist && existingNodes[id] != nil {
			patches = append(patches, repo.NodeRuntimePatch{
				ID:      id,
				Network: cloneNetworkForStorage(merged),
			})
		}
	}
	if shouldPersist && rt.data != nil && len(patches) > 0 {
		_ = rt.data.BatchUpdateNodeRuntime(r.Context(), patches)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"results": results,
		"count":   len(results),
	})
}
