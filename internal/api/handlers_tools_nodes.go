package api

import (
	"encoding/base64"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/wkwbk/MiHub/internal/core"
	"github.com/wkwbk/MiHub/internal/netutil"
	"github.com/wkwbk/MiHub/internal/repo"
	"github.com/wkwbk/MiHub/internal/subscription"
)

// 4. POST /api/node-count (admin)
func (rt *Router) handleNodeCount(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeStandardError(w, http.StatusMethodNotAllowed, "Method Not Allowed", "INTERNAL_ERROR")
		return
	}
	body, err := readJSONWithLimit(w, r, maxNormalBodyBytes)
	if err != nil {
		writeBodyReadFail(w, err, "Invalid or missing subscription URL")
		return
	}
	rawURL := trimmedStr(body, "url")
	if !repo.IsValidRemoteSubscriptionURL(rawURL) {
		writeStandardError(w, http.StatusBadRequest, "Invalid or missing subscription URL", "INTERNAL_ERROR")
		return
	}
	shouldPersist := true
	if rawPersist, exists := body["persist"]; exists {
		shouldPersist = toBoolFlag(rawPersist)
	}
	subID := trimmedStr(body, "subscriptionId")
	settingsMain, _, _ := rt.settings.GetMap(r.Context(), repo.SettingsKeyMain)

	var existingSub map[string]any
	if subID != "" && shouldPersist && rt.data != nil {
		if existing, table, getErr := rt.data.GetResourceByID(r.Context(), subID); getErr == nil && existing != nil && table == "subscriptions" {
			existingSub = existing
		}
	}

	subItem := map[string]any{}
	if existingSub != nil {
		subItem = cloneMap(existingSub)
	}
	subItem["id"] = subID
	subItem["url"] = rawURL
	for _, field := range []string{"customUserAgent", "customHeaders", "fetchProxy", "plusAsSpace"} {
		if v, ok := body[field]; ok {
			subItem[field] = v
		}
	}
	if ua := trimmedStr(body, "userAgent"); ua != "" && trimmedStr(subItem, "customUserAgent") == "" {
		subItem["customUserAgent"] = ua
	}

	fetchOpts := subscription.FetchSubscriptionOptions{
		InsecureSkipVerify:  toBoolFlag(settingsMain["skipCertVerify"]),
		AllowPrivateForTest: rt.allowPrivateFetchForTest,
		Transport:           rt.testHTTPTransport,
	}
	var res subscription.FetchSubscriptionResult
	if existingSub != nil {
		fetchOpts.ForceRefresh = true
		fetchOpts.PersistRuntime = true
		res = subscription.ResolveSubscriptionWithCache(r.Context(), rt.cache, rt.data, subItem, fetchOpts)
	} else {
		res = subscription.FetchSubscription(r.Context(), subItem, fetchOpts)
	}

	lastUpdate := res.AttemptedAt
	if lastUpdate == "" {
		lastUpdate = res.UpdatedAt
	}

	if !res.Success || res.ProtectiveCache {
		failOut := map[string]any{
			"success":   false,
			"error":     res.Error,
			"errorType": "processing_error",
		}
		if existingSub != nil {
			failOut["protectiveCache"] = res.ProtectiveCache
			failOut["lastUpdate"] = lastUpdate
			if res.HTTPStatus > 0 {
				failOut["status"] = res.HTTPStatus
			}
			if res.ProtectiveCache {
				failOut["nodeCacheUpdatedAt"] = res.UpdatedAt
				failOut["nodeCacheCount"] = len(res.Nodes)
			}
		}
		writeJSON(w, http.StatusOK, failOut)
		return
	}

	dataOut := map[string]any{
		"count":        res.RealNodeCount,
		"nodeCount":    res.RealNodeCount,
		"userInfo":     res.UserInfo,
		"detectedName": res.DetectedName,
		"lastUpdate":   lastUpdate,
	}
	if existingSub != nil && toBoolFlag(subItem["enableNodeCache"]) {
		dataOut["nodeCacheUpdatedAt"] = res.UpdatedAt
		dataOut["nodeCacheCount"] = len(res.Nodes)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"data":    dataOut,
	})
}

func inferAirportRootDomain(host string) string {
	parts := strings.Split(strings.ToLower(strings.TrimSpace(host)), ".")
	if len(parts) < 3 {
		return host
	}
	switch parts[0] {
	case "sub", "subs", "api", "dl", "download", "link", "links", "node", "nodes", "feed", "cdn", "www":
		return strings.Join(parts[1:], ".")
	default:
		return host
	}
}

func isNoisyAirportTitle(title string) bool {
	if title == "" || utf8.RuneCountInString(title) > 60 {
		return true
	}
	lower := strings.ToLower(title)
	for _, noisy := range []string{
		"just a moment", "attention required", "access denied",
		"403 forbidden", "404 not found", "502 bad gateway", "503 service",
		"cloudflare", "nginx", "apache2", "welcome to nginx", "error", "loading...",
	} {
		if strings.Contains(lower, noisy) {
			return true
		}
	}
	return false
}

// 5. POST /api/detect-airport-name (admin)
func (rt *Router) handleDetectAirportName(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeStandardError(w, http.StatusMethodNotAllowed, "Method Not Allowed", "INTERNAL_ERROR")
		return
	}
	body, err := readJSONWithLimit(w, r, maxNormalBodyBytes)
	if err != nil {
		writeBodyReadFail(w, err, "请求格式无效")
		return
	}
	rawURL := trimmedStr(body, "url")
	var u *url.URL
	if rt.allowPrivateFetchForTest {
		u, err = url.Parse(rawURL)
	} else {
		u, err = netutil.ValidatePublicNetworkURL(rawURL)
	}
	if err != nil || u == nil || u.Hostname() == "" {
		writeJSON(w, http.StatusOK, map[string]any{"success": true, "name": "", "rootDomain": ""})
		return
	}
	host := u.Hostname()
	rootDomain := inferAirportRootDomain(host)
	candidates := []string{u.Scheme + "://" + host}
	if u.Port() != "" {
		candidates[0] = u.Scheme + "://" + host + ":" + u.Port()
	}
	if rootDomain != host {
		candidates = append(candidates, u.Scheme+"://"+rootDomain)
	}
	name := ""
	for _, target := range candidates {
		if req, reqErr := http.NewRequestWithContext(r.Context(), http.MethodGet, target, nil); reqErr == nil {
			req.Header.Set("User-Agent", "Mozilla/5.0")
			if resp, fetchErr := netutil.SafeFetch(r.Context(), req, netutil.FetchOptions{
				Timeout:             5 * time.Second,
				AllowPrivateForTest: rt.allowPrivateFetchForTest,
				Transport:           rt.testHTTPTransport,
			}); fetchErr == nil {
				b, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
				_ = resp.Body.Close()
				if m := htmlTitleRe.FindStringSubmatch(string(b)); len(m) == 2 {
					cand := strings.Join(strings.Fields(html.UnescapeString(strings.TrimSpace(m[1]))), " ")
					if !isNoisyAirportTitle(cand) {
						name = cand
						break
					}
				}
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "name": name, "rootDomain": rootDomain})
}

// 6. POST /api/fetch-external-url (admin, GitHub allowlist + SSRF + max 10MB)
func (rt *Router) handleFetchExternalURL(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeStandardError(w, http.StatusMethodNotAllowed, "Method Not Allowed", "INTERNAL_ERROR")
		return
	}
	body, err := readJSONWithLimit(w, r, maxNormalBodyBytes)
	if err != nil {
		writeBodyReadFail(w, err, "Invalid JSON format")
		return
	}
	externalURL := trimmedStr(body, "url")
	if externalURL == "" {
		writeStandardError(w, http.StatusBadRequest, "Invalid or missing URL parameter. Must be a valid HTTP/HTTPS URL.", "INTERNAL_ERROR")
		return
	}
	if len(externalURL) > 2048 {
		writeStandardError(w, http.StatusBadRequest, "URL too long (max 2048 characters)", "INTERNAL_ERROR")
		return
	}
	validator := netutil.ValidatePublicFetchURL
	if !rt.allowPrivateFetchForTest {
		if _, err := validator(externalURL); err != nil {
			writeStandardError(w, http.StatusBadRequest, err.Error(), "INTERNAL_ERROR")
			return
		}
	}
	timeoutMs := 15000
	if n, ok := repo.ToInt64(body["timeout"]); ok {
		timeoutMs = int(n)
	}
	if timeoutMs < 1000 {
		timeoutMs = 1000
	} else if timeoutMs > 30000 {
		timeoutMs = 30000
	}

	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, externalURL, nil)
	if err != nil {
		writeStandardError(w, http.StatusBadRequest, "Invalid URL", "INTERNAL_ERROR")
		return
	}
	req.Header.Set("User-Agent", "v2rayN/7.23")
	req.Header.Set("Accept", "*/*")
	req.Header.Set("Cache-Control", "no-cache")
	resp, err := netutil.SafeFetch(r.Context(), req, netutil.FetchOptions{
		Validator:           validator,
		MaxRedirects:        3,
		Timeout:             time.Duration(timeoutMs) * time.Millisecond,
		AllowPrivateForTest: rt.allowPrivateFetchForTest,
		Transport:           rt.testHTTPTransport,
	})
	if err != nil {
		rt.writeInternalStandardError(w, http.StatusBadGateway, "tools.fetch_external_url", err, "Failed to fetch external URL", "INTERNAL_ERROR")
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		writeJSON(w, resp.StatusCode, map[string]any{
			"error":      fmt.Sprintf("Failed to fetch external URL: HTTP %d %s", resp.StatusCode, resp.Status),
			"status":     resp.StatusCode,
			"statusText": resp.Status,
		})
		return
	}
	const maxExtBytes = 10 * 1024 * 1024
	buf, err := io.ReadAll(io.LimitReader(resp.Body, maxExtBytes+1))
	if err != nil {
		rt.writeInternalStandardError(w, http.StatusInternalServerError, "tools.fetch_external_url.read", err, "Failed to read external response", "INTERNAL_ERROR")
		return
	}
	if len(buf) > maxExtBytes {
		writeStandardError(w, http.StatusRequestEntityTooLarge, "Response content too large (max 10MB limit)", "INTERNAL_ERROR")
		return
	}
	w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
	writeJSON(w, http.StatusOK, map[string]any{
		"success":       true,
		"content":       string(buf),
		"contentBase64": base64.StdEncoding.EncodeToString(buf),
		"contentType":   resp.Header.Get("Content-Type"),
		"size":          len(buf),
		"url":           externalURL,
	})
}

// 7. POST /api/batch-update-nodes (admin, concurrency 4, no config_version bump)
func (rt *Router) handleBatchUpdateNodes(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, "Method Not Allowed")
		return
	}
	body, err := readJSONWithLimit(w, r, maxNormalBodyBytes)
	if err != nil {
		writeBodyReadFail(w, err, "请求格式错误")
		return
	}
	ids := toStringSlice(body["subscriptionIds"])
	if len(ids) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请提供要更新的订阅ID列表"})
		return
	}
	ua := trimmedStr(body, "userAgent")
	if ua == "" {
		ua = "MiHub-Batch-Update/1.0"
	}
	settingsMain, _, _ := rt.settings.GetMap(r.Context(), repo.SettingsKeyMain)
	allResources, _ := rt.data.ListResources(r.Context())
	subMap := indexByID(allResources)
	if provided, ok := body["subscriptions"].([]any); ok {
		for _, raw := range provided {
			if m, ok := raw.(map[string]any); ok {
				if id := trimmedStr(m, "id"); id != "" {
					base := cloneMap(subMap[id])
					for k, v := range m {
						base[k] = v
					}
					subMap[id] = base
				}
			}
		}
	}

	candidates := make([]map[string]any, 0)
	for _, id := range ids {
		sub := subMap[id]
		if sub != nil && toBoolFlag(sub["enabled"]) && repo.IsRemoteSubscriptionRecord(sub) {
			candidates = append(candidates, sub)
		}
	}
	if len(candidates) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "没有找到需要更新的有效订阅"})
		return
	}

	targets := make([]map[string]any, 0, len(candidates))
	skipped := 0
	for _, sub := range candidates {
		if au, has := sub["autoUpdate"].(bool); has && !au {
			skipped++
			continue
		}
		targets = append(targets, sub)
	}
	if len(targets) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{
			"success": true,
			"results": []any{},
			"summary": map[string]any{
				"totalSubscriptions":   0,
				"successfulUpdates":    0,
				"failedUpdates":        0,
				"skippedSubscriptions": skipped,
				"totalNodes":           0,
			},
		})
		return
	}

	fetchRes := subscription.FetchSubscriptionsConcurrent(r.Context(), rt.cache, rt.data, targets, subscription.FetchSubscriptionOptions{
		UserAgent:           ua,
		Concurrency:         4,
		ForceRefresh:        true,
		PersistRuntime:      true,
		InsecureSkipVerify:  toBoolFlag(settingsMain["skipCertVerify"]),
		AllowPrivateForTest: rt.allowPrivateFetchForTest,
		Transport:           rt.testHTTPTransport,
	})

	targetByID := indexByID(targets)
	outResults := make([]map[string]any, 0, len(fetchRes))
	okCount := 0
	totalNodes := 0
	for _, fr := range fetchRes {
		itemSuccess := fr.Success && !fr.ProtectiveCache
		attemptAt := fr.AttemptedAt
		if attemptAt == "" {
			attemptAt = fr.UpdatedAt
		}
		enableNodeCache := toBoolFlag(targetByID[fr.ID]["enableNodeCache"])
		if itemSuccess {
			okCount++
			totalNodes += fr.RealNodeCount
		}
		var errField any = nil
		if !itemSuccess {
			errField = fr.Error
		}
		itemOut := map[string]any{
			"subscriptionId":   fr.ID,
			"subscriptionName": fr.Name,
			"success":          itemSuccess,
			"protectiveCache":  fr.ProtectiveCache,
			"nodeCount":        fr.RealNodeCount,
			"userInfo":         fr.UserInfo,
			"error":            errField,
			"lastUpdated":      attemptAt,
		}
		if enableNodeCache && (itemSuccess || fr.ProtectiveCache) {
			itemOut["nodeCacheUpdatedAt"] = fr.UpdatedAt
			itemOut["nodeCacheCount"] = len(fr.Nodes)
		}
		outResults = append(outResults, itemOut)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"results": outResults,
		"summary": map[string]any{
			"totalSubscriptions":   len(targets),
			"successfulUpdates":    okCount,
			"failedUpdates":        len(targets) - okCount,
			"skippedSubscriptions": skipped,
			"totalNodes":           totalNodes,
		},
	})
}

// 8. POST /api/subscription-nodes (admin)
func (rt *Router) handleSubscriptionNodes(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, "Method Not Allowed")
		return
	}
	body, err := readJSONWithLimit(w, r, maxNormalBodyBytes)
	if err != nil {
		writeBodyReadFail(w, err, "请求格式错误")
		return
	}
	subURL := trimmedStr(body, "url")
	subID := trimmedStr(body, "subscriptionId")
	profileID := trimmedStr(body, "profileId")
	if subURL == "" && subID == "" && profileID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请提供订阅URL、订阅ID或订阅组ID"})
		return
	}
	settingsMain, _, _ := rt.settings.GetMap(r.Context(), repo.SettingsKeyMain)
	ua := trimmedStr(body, "userAgent")
	if ua == "" {
		ua = "MiHub-Node-Preview/1.0"
	}

	if profileID != "" {
		profile, found, _ := rt.data.GetProfileByID(r.Context(), profileID)
		if !found || profile == nil {
			writeJSON(w, http.StatusNotFound, map[string]any{"error": "订阅组不存在"})
			return
		}
		if enabled, ok := profile["enabled"].(bool); ok && !enabled {
			writeJSON(w, http.StatusNotFound, map[string]any{"error": "订阅组已禁用"})
			return
		}
		searchParams := map[string]string{}
		if rawApply, exists := body["applyTransform"]; exists && !toBoolFlag(rawApply) {
			searchParams["__skipTransform"] = "1"
		}
		pipeline := rt.collectAndBuildSubscription(r.Context(), profile, settingsMain, searchParams, false)
		realURLs := make([]string, 0, len(pipeline.Nodes))
		for _, n := range pipeline.Nodes {
			if subscription.IsRealProxyURL(n) {
				realURLs = append(realURLs, n)
			}
		}
		nodes := buildPreviewNodesList(realURLs)
		writeJSON(w, http.StatusOK, map[string]any{
			"success":       true,
			"nodes":         nodes,
			"totalCount":    len(nodes),
			"stats":         buildPreviewStats(nodes),
			"userInfo":      pipeline.AggregatedUserInfo,
			"subscriptions": buildPreviewSubBreakdown(pipeline.SourceResults),
		})
		return
	}

	var sub map[string]any
	if subID != "" {
		item, _, _ := rt.data.GetResourceByID(r.Context(), subID)
		if item == nil {
			writeJSON(w, http.StatusNotFound, map[string]any{"error": "订阅不存在"})
			return
		}
		if repo.IsManualNodeRecord(item) {
			rawURL := trimmedStr(item, "url")
			if nm := trimmedStr(item, "name"); nm != "" {
				rawURL = core.SetNodeName(rawURL, nm)
			}
			nodes := buildPreviewNodesList([]string{rawURL})
			if len(nodes) > 0 {
				nodes[0]["enabled"] = item["enabled"] != false
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"success":       true,
				"nodes":         nodes,
				"totalCount":    len(nodes),
				"disabledCount": 0,
				"stats":         buildPreviewStats(nodes),
				"userInfo":      nil,
			})
			return
		}
		sub = item
	} else {
		sub = map[string]any{
			"url":             subURL,
			"plusAsSpace":     toBoolFlag(body["plusAsSpace"]),
			"fetchProxy":      body["fetchProxy"],
			"customHeaders":   body["customHeaders"],
			"customUserAgent": body["customUserAgent"],
			"exclude":         body["exclude"],
			"include":         body["include"],
		}
	}

	res := subscription.ResolveSubscriptionWithCache(r.Context(), rt.cache, rt.data, sub, subscription.FetchSubscriptionOptions{
		UserAgent:           ua,
		InsecureSkipVerify:  toBoolFlag(settingsMain["skipCertVerify"]) || toBoolFlag(body["skipCertVerify"]),
		PersistRuntime:      subID != "",
		AllowPrivateForTest: rt.allowPrivateFetchForTest,
		Transport:           rt.testHTTPTransport,
	})
	if !res.Success {
		writeJSON(w, http.StatusOK, map[string]any{
			"success": false,
			"error":   res.Error,
			"nodes":   []any{},
		})
		return
	}
	previewURLs := append([]string(nil), res.Nodes...)
	applyTransform := true
	if rawApply, exists := body["applyTransform"]; exists {
		applyTransform = toBoolFlag(rawApply)
	}
	if applyTransform {
		previewURLs = applyOperators(previewURLs, sub["operators"], &core.OperatorContext{
			SubName: trimmedStr(sub, "name"),
		})
	}
	if excl := trimmedStr(sub, "exclude"); excl != "" {
		previewURLs = core.ApplyFilterRules(previewURLs, excl)
	}
	if incl := trimmedStr(sub, "include"); incl != "" {
		rs := core.BuildRuleSet(strings.Split(incl, "\n"), false)
		previewURLs = core.FilterNodes(previewURLs, rs, true)
	}
	disabledSet := toStringSet(sub["disabledNodes"])
	nodes := buildPreviewNodesList(previewURLs)
	disabledCount := 0
	for i, u := range previewURLs {
		isDisabled := false
		if len(disabledSet) > 0 {
			if _, ok := disabledSet[u]; ok {
				isDisabled = true
			} else {
				for _, nm := range extractNodeMatchNames(u) {
					if _, ok := disabledSet[nm]; ok {
						isDisabled = true
						break
					}
				}
			}
		}
		if isDisabled {
			disabledCount++
		}
		if i < len(nodes) {
			nodes[i]["enabled"] = !isDisabled
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success":       true,
		"nodes":         nodes,
		"totalCount":    len(nodes),
		"disabledCount": disabledCount,
		"stats":         buildPreviewStats(nodes),
		"userInfo":      res.UserInfo,
	})
}

// 9. POST /api/parse-subscription (admin, 5MB limit)
func (rt *Router) handleParseSubscription(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeStandardError(w, http.StatusMethodNotAllowed, "Method Not Allowed", "INTERNAL_ERROR")
		return
	}
	body, err := readJSONWithLimit(w, r, maxLargeBodyBytes)
	if err != nil {
		writeBodyReadFail(w, err, "请提供有效的订阅内容")
		return
	}
	content := strVal(body, "content")
	if strings.TrimSpace(content) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "请提供有效的订阅内容"})
		return
	}
	urls := core.ExtractValidNodes(content)
	nodes := buildPreviewNodesList(urls)
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"data": map[string]any{
			"nodes":      nodes,
			"totalCount": len(nodes),
		},
	})
}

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
		rawTargets, _ = body["nodes"].([]any)
	}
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
	for _, el := range rawTargets {
		m, ok := el.(map[string]any)
		if !ok {
			continue
		}
		id := trimmedStr(m, "id")
		host := trimmedStr(m, "host")
		var port int
		if p, ok := repo.ToInt64(m["port"]); ok {
			port = int(p)
		}
		if (host == "" || port <= 0) && trimmedStr(m, "url") != "" {
			if ir := core.ParseURLToNodeIRRaw(trimmedStr(m, "url")); ir != nil {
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
		tasks = append(tasks, tcpingTarget{ID: id, Host: strings.Trim(host, "[]"), Port: port})
	}

	results := rt.probe.Tcping(r.Context(), tasks, timeoutMs)
	testedAt := nowISO()
	for _, res := range results {
		res["testedAt"] = testedAt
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
			patches = append(patches, repo.NodeRuntimePatch{
				ID:    id,
				Probe: probeMap,
			})
		}
		if rt.data.BatchUpdateNodeRuntime(r.Context(), patches) == nil {
			persistedCount = len(patches)
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"success":        true,
		"results":        results,
		"count":          len(results),
		"testedAt":       testedAt,
		"persistedCount": persistedCount,
	})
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
