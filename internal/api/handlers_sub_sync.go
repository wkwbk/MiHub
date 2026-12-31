package api

import (
	"net/http"
	"strings"

	"github.com/wkwbk/MiHub/internal/core"
	"github.com/wkwbk/MiHub/internal/repo"
	"github.com/wkwbk/MiHub/internal/subscription"
)

func parseRawConfigNodeIR(rawFmt string, rawCfg map[string]any, clashOpts core.ParseNodeIROptions) *core.NodeIR {
	if len(rawCfg) == 0 {
		return nil
	}
	switch strings.ToLower(strings.TrimSpace(rawFmt)) {
	case "clash":
		return core.ClashProxyToNodeIR(rawCfg, clashOpts)
	case "singbox-endpoint":
		return core.SingboxObjectToNodeIR(rawCfg, true)
	case "singbox-outbound":
		return core.SingboxObjectToNodeIR(rawCfg, false)
	default:
		return nil
	}
}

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
	subID := trimmedStr(body, "subscriptionId")
	rawURL := trimmedStr(body, "url")
	shouldPersist := true
	if rawPersist, exists := body["persist"]; exists {
		shouldPersist = toBoolFlag(rawPersist)
	}
	settingsMain, _, _ := rt.settings.GetMap(r.Context(), repo.SettingsKeyMain)

	var existingSub map[string]any
	if subID != "" && rt.data != nil {
		if existing, found, getErr := rt.data.GetSubscriptionByID(r.Context(), subID); getErr == nil && found && existing != nil {
			existingSub = existing
		}
	}

	isLocalReq := (existingSub != nil && repo.IsLocalSubscriptionRecord(existingSub)) ||
		strings.EqualFold(trimmedStr(body, "sourceType"), "local")
	if !isLocalReq && !repo.IsValidRemoteSubscriptionURL(rawURL) {
		writeStandardError(w, http.StatusBadRequest, "Invalid or missing subscription URL", "INTERNAL_ERROR")
		return
	}

	subItem := map[string]any{}
	if existingSub != nil {
		subItem = cloneMap(existingSub)
	}
	subItem["id"] = subID
	if isLocalReq {
		subItem["sourceType"] = "local"
		if rawContent, has := body["content"]; has {
			subItem["content"] = rawContent
		}
	} else {
		subItem["url"] = rawURL
	}
	for _, field := range []string{"customUserAgent", "customHeaders", "fetchProxy", "plusAsSpace"} {
		if v, ok := body[field]; ok {
			subItem[field] = v
		}
	}

	policy := rt.getOutboundPolicy()
	fetchOpts := subscription.FetchSubscriptionOptions{
		InsecureSkipVerify: toBoolFlag(settingsMain["skipCertVerify"]),
		AllowPrivate:       policy.AllowPrivate,
		Transport:          policy.Transport,
	}
	var res subscription.FetchSubscriptionResult
	if existingSub != nil && shouldPersist {
		fetchOpts.ForceRefresh = true
		fetchOpts.PersistRuntime = true
		res = rt.subSvc.resolveSubscriptionWithCache(r.Context(), subItem, fetchOpts)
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

// 7. POST /api/batch-update-nodes (admin, concurrency 4, no config_version bump)
func (rt *Router) handleBatchUpdateNodes(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeStandardError(w, http.StatusMethodNotAllowed, "Method Not Allowed", "INTERNAL_ERROR")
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

	policy := rt.getOutboundPolicy()
	fetchRes := subscription.FetchSubscriptionsConcurrent(r.Context(), rt.cache, rt.data, targets, subscription.FetchSubscriptionOptions{
		UserAgent:          ua,
		Concurrency:        4,
		ForceRefresh:       true,
		PersistRuntime:     true,
		InsecureSkipVerify: toBoolFlag(settingsMain["skipCertVerify"]),
		AllowPrivate:       policy.AllowPrivate,
		Transport:          policy.Transport,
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
		writeStandardError(w, http.StatusMethodNotAllowed, "Method Not Allowed", "INTERNAL_ERROR")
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
		pipeline := rt.subSvc.collectAndBuildForPlan(
			r.Context(),
			profile,
			false,
			settingsMain,
			searchParams,
			false,
			subscriptionRequestIdentity{PreviewPlaceholderSelfHosted: true},
		)
		realIRs := make([]*core.NodeIR, 0, len(pipeline.NodeIRs))
		for _, ir := range pipeline.NodeIRs {
			if subscription.IsRealProxyNodeIR(ir) {
				realIRs = append(realIRs, ir)
			}
		}
		nodes := buildPreviewNodesListFromIRs(realIRs)
		writeJSON(w, http.StatusOK, map[string]any{
			"success":                      true,
			"nodes":                        nodes,
			"totalCount":                   len(nodes),
			"stats":                        buildPreviewStats(nodes),
			"userInfo":                     pipeline.AggregatedUserInfo,
			"subscriptions":                buildPreviewSubBreakdown(pipeline.SourceResults),
			"selfHostedPreviewPlaceholder": pipeline.UsedPreviewPlaceholder,
		})
		return
	}

	var sub map[string]any
	if subID != "" {
		item, found, _ := rt.data.GetSubscriptionByID(r.Context(), subID)
		if !found || item == nil {
			item, _, _ = rt.data.GetManualNodeByID(r.Context(), subID)
		}
		if item == nil {
			writeJSON(w, http.StatusNotFound, map[string]any{"error": "订阅不存在"})
			return
		}
		if repo.IsManualNodeRecord(item) {
			var irs []*core.NodeIR
			if repo.IsRawConfigManualNode(item) {
				rawFmt := trimmedStr(item, "rawFormat")
				rawCfg, _ := item["rawConfig"].(map[string]any)
				ir := parseRawConfigNodeIR(rawFmt, rawCfg, core.ParseNodeIROptions{ExtractMetadata: true})
				if ir != nil {
					if nm := trimmedStr(item, "name"); nm != "" {
						ir = core.SetNodeIRName(ir, nm)
					}
					irs = []*core.NodeIR{ir}
				}
			} else {
				rawURL := trimmedStr(item, "url")
				if nm := trimmedStr(item, "name"); nm != "" {
					rawURL = core.SetNodeName(rawURL, nm)
				}
				if ir := core.ParseURLToNodeIRRaw(rawURL); ir != nil {
					ir.SourceURL = rawURL
					irs = []*core.NodeIR{ir}
				}
			}
			nodes := buildPreviewNodesListFromIRs(irs)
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

	policy := rt.getOutboundPolicy()
	res := rt.subSvc.resolveSubscriptionWithCache(r.Context(), sub, subscription.FetchSubscriptionOptions{
		UserAgent:          ua,
		InsecureSkipVerify: toBoolFlag(settingsMain["skipCertVerify"]) || toBoolFlag(body["skipCertVerify"]),
		PersistRuntime:     subID != "",
		AllowPrivate:       policy.AllowPrivate,
		Transport:          policy.Transport,
	})
	if !res.Success {
		writeJSON(w, http.StatusOK, map[string]any{
			"success": false,
			"error":   res.Error,
			"nodes":   []any{},
		})
		return
	}
	previewIRs := make([]*core.NodeIR, 0, len(res.NodeIRs))
	for _, ir := range res.NodeIRs {
		if ir != nil {
			previewIRs = append(previewIRs, core.CloneNodeIR(ir))
		}
	}
	applyTransform := true
	if rawApply, exists := body["applyTransform"]; exists {
		applyTransform = toBoolFlag(rawApply)
	}
	if applyTransform {
		previewIRs = applyOperatorsIR(previewIRs, sub["operators"], rt.newOperatorContext(r.Context(), trimmedStr(sub, "name")))
	}
	if excl := trimmedStr(sub, "exclude"); excl != "" {
		previewIRs = core.ApplyFilterRulesIR(previewIRs, excl)
	}
	if incl := trimmedStr(sub, "include"); incl != "" {
		rs := core.BuildRuleSet(strings.Split(incl, "\n"), false)
		previewIRs = core.FilterNodesIR(previewIRs, rs, true)
	}
	disabledSet := toStringSet(sub["disabledNodes"])
	nodes := buildPreviewNodesListFromIRs(previewIRs)
	disabledCount := 0
	for i, ir := range previewIRs {
		isDisabled := false
		if len(disabledSet) > 0 && ir != nil {
			if ir.SourceURL != "" {
				if _, ok := disabledSet[ir.SourceURL]; ok {
					isDisabled = true
				}
			}
			if !isDisabled && ir.Name != "" {
				if _, ok := disabledSet[ir.Name]; ok {
					isDisabled = true
				}
			}
			if !isDisabled && ir.SourceURL != "" {
				for _, nm := range extractNodeMatchNames(ir.SourceURL) {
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
