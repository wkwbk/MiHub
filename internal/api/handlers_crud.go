package api

import (
	"fmt"
	"math"
	"net/http"
	"strings"

	"github.com/wkwbk/MiHub/internal/core"
	"github.com/wkwbk/MiHub/internal/repo"
)

type resourceKind string

const (
	kindSubscription resourceKind = "subscription"
	kindNode         resourceKind = "node"
)

type resourceConfig struct {
	kind           resourceKind
	basePath       string
	notFoundMsg    string
	invalidURLMsg  string
	editableFields []string
	runtimeFields  []string
	urlChangeReset []string
}

var (
	subscriptionCfg = resourceConfig{
		kind:          kindSubscription,
		basePath:      "/api/subscriptions",
		notFoundMsg:   "订阅不存在",
		invalidURLMsg: "请输入有效的 http:// 或 https:// 订阅链接",
		editableFields: []string{
			"name", "url", "enabled", "autoUpdate", "exclude", "include",
			"customUserAgent", "customHeaders", "fetchProxy", "plusAsSpace",
			"tags", "notes", "remarks", "remark", "note", "description", "website",
			"operators", "nodeTransform", "disabledNodes", "enableNodeCache",
			"excludeTraffic", "colorTag", "customId", "sortIndex",
		},
		runtimeFields:  []string{"nodeCount", "lastGoodNodeCount", "userInfo", "detectedName", "lastError", "lastUpdate"},
		urlChangeReset: []string{"nodeCount", "userInfo", "lastError", "lastUpdate"},
	}
	nodeCfg = resourceConfig{
		kind:          kindNode,
		basePath:      "/api/nodes",
		notFoundMsg:   "手动节点不存在",
		invalidURLMsg: "请输入有效的代理节点链接",
		editableFields: []string{
			"name", "url", "enabled", "tags", "notes", "remarks", "remark", "note",
			"colorTag", "protocol", "source", "sortIndex",
		},
		runtimeFields:  []string{"latency", "status", "latencyMode", "lastTestedAt"},
		urlChangeReset: nil,
	}
	profileEditableFields = []string{
		"name", "description", "desc", "remark", "customId", "linkId", "shortLink",
		"enabled", "isPublic", "subscriptions", "manualNodes", "subProfiles",
		"tags", "transformMode", "smartPreset", "customVisualRules", "templateConfig",
		"externalBackend", "enableUdp", "skipCertVerify", "enableRelay", "target",
		"prefixSettings", "operators", "nodeTransform", "nodeTransformPresetId",
		"expiresAt", "fetchMinInterval", "fetchLimitMode", "portalMode",
		"portalRedirectUrl", "portalNotice", "multiSocksEnabled", "multiSocksLite",
		"multiSocksStartPort", "multiSocksListen", "multiSocksUsername",
		"multiSocksPassword", "multiSocksMaxPorts", "sortIndex",
	}
	legacyProfileFields = []string{
		"transformConfigMode", "transformConfig", "ruleLevel",
		"builtinTransform", "subconverter", "clashRuleLevel",
	}
)

func (rt *Router) handleSubscriptionsRouter(w http.ResponseWriter, r *http.Request) {
	rt.dispatchResourceCRUD(w, r, subscriptionCfg)
}

func (rt *Router) handleNodesRouter(w http.ResponseWriter, r *http.Request) {
	// NOTE: /api/nodes/tcping and /api/nodes/inspect are matched on separate exact patterns in mux.
	rt.dispatchResourceCRUD(w, r, nodeCfg)
}

func (rt *Router) dispatchResourceCRUD(w http.ResponseWriter, r *http.Request, cfg resourceConfig) {
	subPath := strings.TrimPrefix(r.URL.Path, cfg.basePath)
	subPath = strings.TrimRight(subPath, "/")
	if r.Method != http.MethodPost && r.Method != http.MethodPatch && r.Method != http.MethodDelete {
		writeFailMessage(w, http.StatusMethodNotAllowed, "Method Not Allowed")
		return
	}

	switch subPath {
	case "":
		if r.Method == http.MethodPost {
			rt.handleResourceCreate(w, r, cfg)
			return
		}
		writeFailMessage(w, http.StatusMethodNotAllowed, "Method Not Allowed")
	case "/batch":
		if r.Method == http.MethodPost {
			rt.handleResourceBatch(w, r, cfg)
			return
		}
		writeFailMessage(w, http.StatusMethodNotAllowed, "Method Not Allowed")
	case "/batch-delete":
		if r.Method == http.MethodPost {
			rt.handleResourceBatchDelete(w, r, cfg, nil)
			return
		}
		writeFailMessage(w, http.StatusMethodNotAllowed, "Method Not Allowed")
	case "/batch-tags":
		if r.Method == http.MethodPost {
			rt.handleResourceBatchTags(w, r, cfg, nil)
			return
		}
		writeFailMessage(w, http.StatusMethodNotAllowed, "Method Not Allowed")
	case "/batch-rename":
		if r.Method == http.MethodPost {
			rt.handleResourceBatchRename(w, r, cfg, nil)
			return
		}
		writeFailMessage(w, http.StatusMethodNotAllowed, "Method Not Allowed")
	case "/reorder":
		if r.Method == http.MethodPost {
			rt.handleResourceReorder(w, r, cfg, nil)
			return
		}
		writeFailMessage(w, http.StatusMethodNotAllowed, "Method Not Allowed")
	default:
		id := strings.TrimPrefix(subPath, "/")
		if id == "" || strings.Contains(id, "/") {
			writeFailMessage(w, http.StatusNotFound, cfg.notFoundMsg)
			return
		}
		switch r.Method {
		case http.MethodPatch:
			rt.handleResourcePatch(w, r, cfg, id)
		case http.MethodDelete:
			rt.handleResourceDelete(w, r, cfg, id)
		default:
			writeFailMessage(w, http.StatusMethodNotAllowed, "Method Not Allowed")
		}
	}
}

func matchesResourceKind(cfg resourceConfig, item map[string]any) bool {
	if cfg.kind == kindNode {
		return repo.IsManualNodeRecord(item)
	}
	return repo.IsRemoteSubscriptionRecord(item)
}

func validateKindURL(cfg resourceConfig, rawURL string) bool {
	if cfg.kind == kindNode {
		return repo.IsValidManualNodeURL(rawURL)
	}
	return repo.IsValidRemoteSubscriptionURL(rawURL)
}

func (rt *Router) listPeersByKind(r *http.Request, cfg resourceConfig) ([]map[string]any, error) {
	if cfg.kind == kindNode {
		return rt.data.ListRemoteManualNodes(r.Context())
	}
	return rt.data.ListRemoteSubscriptions(r.Context())
}

func buildNewResourceItem(cfg resourceConfig, raw map[string]any, sortIdx int, now string) (map[string]any, error) {
	rawURL := trimmedStr(raw, "url")
	if !validateKindURL(cfg, rawURL) {
		return nil, fmt.Errorf("%s", cfg.invalidURLMsg)
	}
	item := make(map[string]any)
	for _, field := range cfg.editableFields {
		if val, exists := raw[field]; exists {
			item[field] = val
		}
	}
	id := trimmedStr(raw, "id")
	if id == "" {
		id = randomUUID()
	}
	item["id"] = id
	item["url"] = rawURL
	if rawName := trimmedStr(raw, "name"); rawName != "" {
		item["name"] = rawName
	} else {
		item["name"] = strVal(raw, "name")
	}
	enabled := true
	if b, ok := raw["enabled"].(bool); ok {
		enabled = b
	}
	item["enabled"] = enabled
	item["tags"] = repo.NormalizeTagArray(raw["tags"])
	item["configVersion"] = int64(1)
	item["createdAt"] = now
	item["updatedAt"] = now

	if si, ok := repo.ToFloat64(raw["sortIndex"]); ok && !math.IsNaN(si) && !math.IsInf(si, 0) {
		item["sortIndex"] = si
	} else {
		item["sortIndex"] = sortIdx
	}

	if cfg.kind == kindSubscription {
		autoUpdate := true
		if b, ok := raw["autoUpdate"].(bool); ok {
			autoUpdate = b
		}
		item["autoUpdate"] = autoUpdate
		if ua, has := raw["customUserAgent"]; has {
			item["customUserAgent"] = repo.SanitizeCustomUserAgent(ua)
		}
		if hdrs, has := raw["customHeaders"]; has {
			item["customHeaders"] = repo.SanitizeCustomHeaders(hdrs)
		}
	} else {
		lower := strings.ToLower(rawURL)
		if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
			item["isManualNode"] = true
		}
	}

	for _, rf := range cfg.runtimeFields {
		delete(item, rf)
	}
	return item, nil
}

func minPeerSortIndex(peers []map[string]any) int {
	if len(peers) == 0 {
		return 0
	}
	first := true
	minVal := 0
	for _, p := range peers {
		f, ok := repo.ToFloat64(p["sortIndex"])
		val := int(f)
		if !ok {
			val = 0
		}
		if first || val < minVal {
			minVal = val
			first = false
		}
	}
	return minVal
}

func parseExpectedConfigVersion(body map[string]any) (hasExpected bool, expected int64, force bool, valid bool) {
	if f, ok := body["force"].(bool); ok && f {
		force = true
	}
	var raw any
	var present bool
	for _, k := range []string{"configVersion", "expectedConfigVersion", "expectedVersion"} {
		if v, exists := body[k]; exists && v != nil {
			raw = v
			present = true
			break
		}
	}
	if !present {
		return false, 0, force, true
	}
	n, ok := repo.ToInt64(raw)
	if !ok || n < 1 {
		return true, 0, force, false
	}
	return true, n, force, true
}

func (rt *Router) handleResourceCreate(w http.ResponseWriter, r *http.Request, cfg resourceConfig) {
	body, err := readJSONWithLimit(w, r, maxNormalBodyBytes)
	if err != nil {
		writeBodyReadFail(w, err, "请求数据格式错误")
		return
	}
	peers, err := rt.listPeersByKind(r, cfg)
	if err != nil {
		rt.writeInternalFailMessage(w, "crud.internal", err, "操作失败，请稍后重试")
		return
	}
	sortIdx := 0
	if len(peers) > 0 {
		sortIdx = minPeerSortIndex(peers) - 1
	}
	item, err := buildNewResourceItem(cfg, body, sortIdx, nowISO())
	if err != nil {
		writeFailMessage(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := rt.data.PutResource(r.Context(), item); err != nil {
		rt.writeInternalFailMessage(w, "crud.internal", err, "操作失败，请稍后重试")
		return
	}
	invalidateNodeCaches(r.Context(), rt.cache, rt.data)
	writeJSON(w, http.StatusCreated, map[string]any{
		"success": true,
		"data":    item,
	})
}

func (rt *Router) handleResourcePatch(w http.ResponseWriter, r *http.Request, cfg resourceConfig, id string) {
	body, err := readJSONWithLimit(w, r, maxNormalBodyBytes)
	if err != nil {
		writeBodyReadFail(w, err, "请求数据格式错误")
		return
	}
	current, _, err := rt.data.GetResourceByID(r.Context(), id)
	if err != nil {
		rt.writeInternalFailMessage(w, "crud.internal", err, "操作失败，请稍后重试")
		return
	}
	if current == nil || !matchesResourceKind(cfg, current) {
		writeFailMessage(w, http.StatusNotFound, cfg.notFoundMsg)
		return
	}

	hasExpected, expectedVer, force, verValid := parseExpectedConfigVersion(body)
	if !verValid {
		writeFailMessage(w, http.StatusBadRequest, "configVersion 格式无效")
		return
	}

	next := cloneMap(current)
	for _, field := range cfg.editableFields {
		if val, exists := body[field]; exists {
			next[field] = val
		}
	}
	if rawURL := trimmedStr(next, "url"); !validateKindURL(cfg, rawURL) {
		writeFailMessage(w, http.StatusBadRequest, cfg.invalidURLMsg)
		return
	} else {
		next["url"] = rawURL
	}
	if _, hasTags := body["tags"]; hasTags {
		next["tags"] = repo.NormalizeTagArray(body["tags"])
	}
	if cfg.kind == kindSubscription {
		if ua, has := body["customUserAgent"]; has {
			next["customUserAgent"] = repo.SanitizeCustomUserAgent(ua)
		}
		if hdrs, has := body["customHeaders"]; has {
			next["customHeaders"] = repo.SanitizeCustomHeaders(hdrs)
		}
	} else {
		lower := strings.ToLower(strVal(next, "url"))
		if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
			next["isManualNode"] = true
		}
	}

	urlChanged := trimmedStr(current, "url") != trimmedStr(next, "url")
	if urlChanged {
		if cfg.kind == kindSubscription {
			next["nodeCount"] = 0
			next["userInfo"] = nil
			next["lastError"] = nil
			next["lastUpdate"] = nil
			delete(next, "lastGoodNodeCount")
			delete(next, "detectedName")
		} else {
			for _, rf := range cfg.runtimeFields {
				delete(next, rf)
			}
		}
	}
	next["id"] = trimmedStr(current, "id")
	next["updatedAt"] = nowISO()

	var saved map[string]any
	if hasExpected && !force {
		updated, latest, err := rt.data.CompareAndSwapResource(r.Context(), id, expectedVer, next)
		if err != nil {
			rt.writeInternalFailMessage(w, "crud.internal", err, "操作失败，请稍后重试")
			return
		}
		if !updated {
			if latest == nil {
				writeFailMessage(w, http.StatusNotFound, cfg.notFoundMsg)
				return
			}
			writeJSON(w, http.StatusConflict, map[string]any{
				"success": false,
				"code":    "VERSION_CONFLICT",
				"message": "该记录已在其他终端或标签页更新，请选择加载最新内容或强制覆盖保存",
				"current": latest,
			})
			return
		}
		saved = latest
	} else {
		next["configVersion"] = repo.NormalizeConfigVersion(current["configVersion"]) + 1
		if err := rt.data.PutResource(r.Context(), next); err != nil {
			rt.writeInternalFailMessage(w, "crud.internal", err, "操作失败，请稍后重试")
			return
		}
		saved = next
	}

	if cfg.kind == kindSubscription && urlChanged {
		invalidateNodeCaches(r.Context(), rt.cache, rt.data, id)
	} else {
		invalidateNodeCaches(r.Context(), rt.cache, rt.data)
	}

	if cfg.kind == kindSubscription {
		saved = attachProtectiveCacheMeta(r.Context(), rt.cache, []map[string]any{saved})[0]
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"data":    saved,
	})
}

func (rt *Router) handleResourceDelete(w http.ResponseWriter, r *http.Request, cfg resourceConfig, id string) {
	current, _, err := rt.data.GetResourceByID(r.Context(), id)
	if err != nil {
		rt.writeInternalFailMessage(w, "crud.internal", err, "操作失败，请稍后重试")
		return
	}
	if current == nil || !matchesResourceKind(cfg, current) {
		writeFailMessage(w, http.StatusNotFound, cfg.notFoundMsg)
		return
	}
	if err := rt.data.DeleteResourcesByIDs(r.Context(), []string{id}); err != nil {
		rt.writeInternalFailMessage(w, "crud.internal", err, "操作失败，请稍后重试")
		return
	}
	var updatedProfiles []map[string]any
	if cfg.kind == kindSubscription {
		updatedProfiles, err = rt.data.PruneSubscriptionRefsFromProfiles(r.Context(), []string{id})
	} else {
		updatedProfiles, err = rt.data.PruneManualNodeRefsFromProfiles(r.Context(), []string{id})
	}
	if err != nil {
		rt.writeInternalFailMessage(w, "crud.internal", err, "操作失败，请稍后重试")
		return
	}
	invalidateNodeCaches(r.Context(), rt.cache, rt.data)
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"data": map[string]any{
			"id":              id,
			"updatedProfiles": updatedProfiles,
		},
	})
}

func (rt *Router) handleResourceBatch(w http.ResponseWriter, r *http.Request, cfg resourceConfig) {
	body, err := readJSONWithLimit(w, r, maxLargeBodyBytes)
	if err != nil {
		writeBodyReadFail(w, err, "请求数据格式错误")
		return
	}
	if rawItems, hasItems := body["items"].([]any); hasItems {
		if len(rawItems) == 0 {
			writeJSON(w, http.StatusCreated, map[string]any{"success": true, "data": []any{}})
			return
		}
		peers, err := rt.listPeersByKind(r, cfg)
		if err != nil {
			rt.writeInternalFailMessage(w, "crud.internal", err, "操作失败，请稍后重试")
			return
		}
		baseSort := 0
		if len(peers) > 0 {
			baseSort = minPeerSortIndex(peers) - len(rawItems)
		}
		now := nowISO()
		created := make([]map[string]any, 0, len(rawItems))
		for i, rawEl := range rawItems {
			rawMap, ok := rawEl.(map[string]any)
			if !ok {
				writeFailMessage(w, http.StatusBadRequest, cfg.invalidURLMsg)
				return
			}
			item, err := buildNewResourceItem(cfg, rawMap, baseSort+i, now)
			if err != nil {
				writeFailMessage(w, http.StatusBadRequest, err.Error())
				return
			}
			created = append(created, item)
		}
		if err := rt.data.PutManyResources(r.Context(), created); err != nil {
			rt.writeInternalFailMessage(w, "crud.internal", err, "操作失败，请稍后重试")
			return
		}
		invalidateNodeCaches(r.Context(), rt.cache, rt.data)
		writeJSON(w, http.StatusCreated, map[string]any{
			"success": true,
			"data":    created,
		})
		return
	}

	action := trimmedStr(body, "action")
	switch action {
	case "enable", "disable":
		enableVal := action == "enable"
		targetAll, _ := body["all"].(bool)
		idSet := toStringSet(body["ids"])
		peers, err := rt.listPeersByKind(r, cfg)
		if err != nil {
			rt.writeInternalFailMessage(w, "crud.internal", err, "操作失败，请稍后重试")
			return
		}
		now := nowISO()
		changed := make([]map[string]any, 0)
		for _, p := range peers {
			pid := trimmedStr(p, "id")
			if !targetAll {
				if _, ok := idSet[pid]; !ok {
					continue
				}
			}
			currEnabled := true
			if b, ok := p["enabled"].(bool); ok {
				currEnabled = b
			}
			if currEnabled == enableVal {
				continue
			}
			p["enabled"] = enableVal
			p["configVersion"] = repo.NormalizeConfigVersion(p["configVersion"]) + 1
			p["updatedAt"] = now
			changed = append(changed, p)
		}
		if err := rt.data.PutManyResources(r.Context(), changed); err != nil {
			rt.writeInternalFailMessage(w, "crud.internal", err, "操作失败，请稍后重试")
			return
		}
		invalidateNodeCaches(r.Context(), rt.cache, rt.data)
		if cfg.kind == kindSubscription {
			changed = attachProtectiveCacheMeta(r.Context(), rt.cache, changed)
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"success": true,
			"data":    changed,
		})
	case "delete":
		rt.handleResourceBatchDelete(w, r, cfg, body)
	case "tags":
		rt.handleResourceBatchTags(w, r, cfg, body)
	case "rename":
		rt.handleResourceBatchRename(w, r, cfg, body)
	case "reorder":
		rt.handleResourceReorder(w, r, cfg, body)
	default:
		writeFailMessage(w, http.StatusBadRequest, "不支持的批量操作")
	}
}

func (rt *Router) handleResourceBatchDelete(w http.ResponseWriter, r *http.Request, cfg resourceConfig, preParsed map[string]any) {
	body := preParsed
	if body == nil {
		var err error
		body, err = readJSONWithLimit(w, r, maxNormalBodyBytes)
		if err != nil {
			writeBodyReadFail(w, err, "请求数据格式错误")
			return
		}
	}
	peers, err := rt.listPeersByKind(r, cfg)
	if err != nil {
		rt.writeInternalFailMessage(w, "crud.internal", err, "操作失败，请稍后重试")
		return
	}
	targetAll, _ := body["all"].(bool)
	idSet := toStringSet(body["ids"])
	deletedIDs := make([]string, 0)
	for _, p := range peers {
		pid := trimmedStr(p, "id")
		if targetAll {
			deletedIDs = append(deletedIDs, pid)
		} else if _, ok := idSet[pid]; ok {
			deletedIDs = append(deletedIDs, pid)
		}
	}
	if err := rt.data.DeleteResourcesByIDs(r.Context(), deletedIDs); err != nil {
		rt.writeInternalFailMessage(w, "crud.internal", err, "操作失败，请稍后重试")
		return
	}
	var updatedProfiles []map[string]any
	if cfg.kind == kindSubscription {
		updatedProfiles, err = rt.data.PruneSubscriptionRefsFromProfiles(r.Context(), deletedIDs)
	} else {
		updatedProfiles, err = rt.data.PruneManualNodeRefsFromProfiles(r.Context(), deletedIDs)
	}
	if err != nil {
		rt.writeInternalFailMessage(w, "crud.internal", err, "操作失败，请稍后重试")
		return
	}
	invalidateNodeCaches(r.Context(), rt.cache, rt.data)
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"data": map[string]any{
			"deletedIds":      deletedIDs,
			"updatedProfiles": updatedProfiles,
		},
	})
}

func (rt *Router) handleResourceBatchTags(w http.ResponseWriter, r *http.Request, cfg resourceConfig, preParsed map[string]any) {
	body := preParsed
	if body == nil {
		var err error
		body, err = readJSONWithLimit(w, r, maxLargeBodyBytes)
		if err != nil {
			writeBodyReadFail(w, err, "请求数据格式错误")
			return
		}
	}
	updatesRaw, _ := body["updates"].([]any)
	peers, err := rt.listPeersByKind(r, cfg)
	if err != nil {
		rt.writeInternalFailMessage(w, "crud.internal", err, "操作失败，请稍后重试")
		return
	}
	byID := indexByID(peers)
	now := nowISO()
	updated := make([]map[string]any, 0)
	for _, uRaw := range updatesRaw {
		u, ok := uRaw.(map[string]any)
		if !ok {
			continue
		}
		id := trimmedStr(u, "id")
		item := byID[id]
		if item == nil {
			continue
		}
		item["tags"] = repo.NormalizeTagArray(u["tags"])
		item["configVersion"] = repo.NormalizeConfigVersion(item["configVersion"]) + 1
		item["updatedAt"] = now
		updated = append(updated, item)
	}
	if err := rt.data.PutManyResources(r.Context(), updated); err != nil {
		rt.writeInternalFailMessage(w, "crud.internal", err, "操作失败，请稍后重试")
		return
	}
	invalidateNodeCaches(r.Context(), rt.cache, rt.data)
	if cfg.kind == kindSubscription {
		updated = attachProtectiveCacheMeta(r.Context(), rt.cache, updated)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"data":    updated,
	})
}

func (rt *Router) handleResourceBatchRename(w http.ResponseWriter, r *http.Request, cfg resourceConfig, preParsed map[string]any) {
	body := preParsed
	if body == nil {
		var err error
		body, err = readJSONWithLimit(w, r, maxLargeBodyBytes)
		if err != nil {
			writeBodyReadFail(w, err, "请求数据格式错误")
			return
		}
	}
	updatesRaw, _ := body["updates"].([]any)
	peers, err := rt.listPeersByKind(r, cfg)
	if err != nil {
		rt.writeInternalFailMessage(w, "crud.internal", err, "操作失败，请稍后重试")
		return
	}
	byID := indexByID(peers)
	now := nowISO()
	updated := make([]map[string]any, 0)
	for _, uRaw := range updatesRaw {
		u, ok := uRaw.(map[string]any)
		if !ok {
			continue
		}
		id := trimmedStr(u, "id")
		nextName := trimmedStr(u, "name")
		if nextName == "" {
			continue
		}
		item := byID[id]
		if item == nil {
			continue
		}
		nextURL := trimmedStr(u, "url")
		if nextURL == "" {
			nextURL = strVal(item, "url")
			if cfg.kind == kindNode {
				nextURL = core.SetNodeName(nextURL, nextName)
			}
		} else if !validateKindURL(cfg, nextURL) {
			writeFailMessage(w, http.StatusBadRequest, cfg.invalidURLMsg)
			return
		}
		if strVal(item, "name") == nextName && strVal(item, "url") == nextURL {
			continue
		}
		item["name"] = nextName
		item["url"] = nextURL
		item["configVersion"] = repo.NormalizeConfigVersion(item["configVersion"]) + 1
		item["updatedAt"] = now
		updated = append(updated, item)
	}
	if err := rt.data.PutManyResources(r.Context(), updated); err != nil {
		rt.writeInternalFailMessage(w, "crud.internal", err, "操作失败，请稍后重试")
		return
	}
	invalidateNodeCaches(r.Context(), rt.cache, rt.data)
	if cfg.kind == kindSubscription {
		updated = attachProtectiveCacheMeta(r.Context(), rt.cache, updated)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"data":    updated,
	})
}

func (rt *Router) handleResourceReorder(w http.ResponseWriter, r *http.Request, cfg resourceConfig, preParsed map[string]any) {
	body := preParsed
	if body == nil {
		var err error
		body, err = readJSONWithLimit(w, r, maxNormalBodyBytes)
		if err != nil {
			writeBodyReadFail(w, err, "请求数据格式错误")
			return
		}
	}
	orderedIDs := toStringSlice(body["orderedIds"])
	peers, err := rt.listPeersByKind(r, cfg)
	if err != nil {
		rt.writeInternalFailMessage(w, "crud.internal", err, "操作失败，请稍后重试")
		return
	}
	reordered, changed := applyReorder(peers, orderedIDs, nowISO())
	if err := rt.data.PutManyResources(r.Context(), changed); err != nil {
		rt.writeInternalFailMessage(w, "crud.internal", err, "操作失败，请稍后重试")
		return
	}
	invalidateNodeCaches(r.Context(), rt.cache, rt.data)
	if cfg.kind == kindSubscription {
		reordered = attachProtectiveCacheMeta(r.Context(), rt.cache, reordered)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"data":    reordered,
	})
}

// =========================================================================
// Profiles CRUD (8 endpoints)
// =========================================================================

func (rt *Router) handleProfilesRouter(w http.ResponseWriter, r *http.Request) {
	subPath := strings.TrimPrefix(r.URL.Path, "/api/profiles")
	subPath = strings.TrimRight(subPath, "/")
	if r.Method != http.MethodPost && r.Method != http.MethodPatch && r.Method != http.MethodDelete {
		writeFailMessage(w, http.StatusMethodNotAllowed, "Method Not Allowed")
		return
	}
	switch subPath {
	case "":
		if r.Method == http.MethodPost {
			rt.handleProfileCreate(w, r)
			return
		}
		writeFailMessage(w, http.StatusMethodNotAllowed, "Method Not Allowed")
	case "/batch":
		if r.Method == http.MethodPost {
			rt.handleProfileBatch(w, r)
			return
		}
		writeFailMessage(w, http.StatusMethodNotAllowed, "Method Not Allowed")
	case "/batch-delete":
		if r.Method == http.MethodPost {
			rt.handleProfileBatchDelete(w, r, nil)
			return
		}
		writeFailMessage(w, http.StatusMethodNotAllowed, "Method Not Allowed")
	case "/batch-tags":
		if r.Method == http.MethodPost {
			rt.handleProfileBatchTags(w, r, nil)
			return
		}
		writeFailMessage(w, http.StatusMethodNotAllowed, "Method Not Allowed")
	case "/batch-rename":
		if r.Method == http.MethodPost {
			rt.handleProfileBatchRename(w, r)
			return
		}
		writeFailMessage(w, http.StatusMethodNotAllowed, "Method Not Allowed")
	case "/reorder":
		if r.Method == http.MethodPost {
			rt.handleProfileReorder(w, r, nil)
			return
		}
		writeFailMessage(w, http.StatusMethodNotAllowed, "Method Not Allowed")
	default:
		id := strings.TrimPrefix(subPath, "/")
		if id == "" || strings.Contains(id, "/") {
			writeFailMessage(w, http.StatusNotFound, "订阅组不存在")
			return
		}
		switch r.Method {
		case http.MethodPatch:
			rt.handleProfilePatch(w, r, id)
		case http.MethodDelete:
			rt.handleProfileDelete(w, r, id)
		default:
			writeFailMessage(w, http.StatusMethodNotAllowed, "Method Not Allowed")
		}
	}
}

func sanitizeProfileFields(raw map[string]any, base map[string]any) (map[string]any, error) {
	out := cloneMap(base)
	for _, field := range profileEditableFields {
		if val, exists := raw[field]; exists {
			out[field] = val
		}
	}
	for _, legacy := range legacyProfileFields {
		delete(out, legacy)
	}
	if v, has := out["subscriptions"]; !has || !isArray(v) {
		out["subscriptions"] = []any{}
	}
	if v, has := out["manualNodes"]; !has || !isArray(v) {
		out["manualNodes"] = []any{}
	}
	if v, has := out["subProfiles"]; !has || !isArray(v) {
		out["subProfiles"] = []any{}
	}
	if _, has := raw["tags"]; has || out["tags"] != nil {
		out["tags"] = repo.NormalizeTagArray(out["tags"])
	}
	out["customId"] = strings.TrimSpace(strVal(out, "customId"))
	out["linkId"] = strings.TrimSpace(strVal(out, "linkId"))
	enabled := true
	if b, ok := out["enabled"].(bool); ok {
		enabled = b
	}
	out["enabled"] = enabled
	isPub := false
	if b, ok := out["isPublic"].(bool); ok {
		isPub = b
	}
	out["isPublic"] = isPub

	if dc, ok := repo.ToInt64(base["downloadCount"]); ok {
		out["downloadCount"] = dc
	} else {
		out["downloadCount"] = int64(0)
	}

	rawSL := strings.TrimSpace(strVal(out, "shortLink"))
	if strings.HasPrefix(strings.ToLower(rawSL), "http://") || strings.HasPrefix(strings.ToLower(rawSL), "https://") {
		out["shortLink"] = rawSL
	} else {
		out["shortLink"] = ""
	}

	if tm, exists := raw["transformMode"]; exists {
		s := strings.ToLower(strings.TrimSpace(fmt.Sprint(tm)))
		if tm == nil || s == "" {
			out["transformMode"] = ""
		} else if s != "smart" && s != "template" && s != "external" {
			return nil, fmt.Errorf("transformMode 仅支持 smart、template 或 external")
		} else {
			out["transformMode"] = s
		}
	}
	if sp, exists := raw["smartPreset"]; exists {
		s := strings.ToLower(strings.TrimSpace(fmt.Sprint(sp)))
		if sp == nil || s == "" {
			out["smartPreset"] = ""
		} else if s != "minimal" && s != "balanced" && s != "full" {
			return nil, fmt.Errorf("smartPreset 仅支持 minimal、balanced 或 full")
		} else {
			out["smartPreset"] = s
		}
	}
	for _, boolKey := range []string{"enableUdp", "skipCertVerify", "enableRelay", "multiSocksEnabled", "multiSocksLite"} {
		if v, exists := raw[boolKey]; exists {
			if v == nil || v == "" {
				out[boolKey] = nil
			} else if b, ok := v.(bool); ok {
				out[boolKey] = b
			} else {
				return nil, fmt.Errorf("%s 必须为布尔值或 null", boolKey)
			}
		}
	}
	if pm, exists := raw["portalMode"]; exists {
		s := strings.ToLower(strings.TrimSpace(fmt.Sprint(pm)))
		if pm == nil || s == "" {
			out["portalMode"] = "inherit"
		} else if s != "inherit" && s != "portal" && s != "redirect" && s != "raw" {
			return nil, fmt.Errorf("portalMode 仅支持 inherit、portal、redirect 或 raw")
		} else {
			out["portalMode"] = s
		}
	}
	if pru, exists := raw["portalRedirectUrl"]; exists {
		s := strings.TrimSpace(fmt.Sprint(pru))
		if pru == nil || s == "" {
			out["portalRedirectUrl"] = ""
		} else if !repo.IsValidHTTPURL(s) {
			return nil, fmt.Errorf("门户跳转链接必须是有效的 http:// 或 https:// 地址")
		} else {
			out["portalRedirectUrl"] = s
		}
	}
	if sp, exists := raw["multiSocksStartPort"]; exists {
		if sp == nil || sp == "" {
			out["multiSocksStartPort"] = nil
		} else if n, ok := repo.ToInt64(sp); !ok || n < 1024 || n > 60000 {
			return nil, fmt.Errorf("multiSocksStartPort 必须为 1024 到 60000 之间的整数")
		} else {
			out["multiSocksStartPort"] = n
		}
	}
	if ml, exists := raw["multiSocksListen"]; exists {
		s := strings.TrimSpace(fmt.Sprint(ml))
		if ml == nil || s == "" {
			out["multiSocksListen"] = ""
		} else if s != "127.0.0.1" && s != "0.0.0.0" {
			return nil, fmt.Errorf("multiSocksListen 仅支持 127.0.0.1 或 0.0.0.0")
		} else {
			out["multiSocksListen"] = s
		}
	}
	if mp, exists := raw["multiSocksMaxPorts"]; exists {
		if mp == nil || mp == "" {
			out["multiSocksMaxPorts"] = nil
		} else if n, ok := repo.ToInt64(mp); !ok || n < 1 || n > 65535 {
			return nil, fmt.Errorf("multiSocksMaxPorts 必须为 1 到 65535 之间的整数")
		} else {
			out["multiSocksMaxPorts"] = n
		}
	}
	return out, nil
}

func isArray(v any) bool {
	switch v.(type) {
	case []any, []string:
		return true
	default:
		return false
	}
}

func (rt *Router) handleProfileCreate(w http.ResponseWriter, r *http.Request) {
	body, err := readJSONWithLimit(w, r, maxNormalBodyBytes)
	if err != nil {
		writeBodyReadFail(w, err, "请求数据格式错误")
		return
	}
	if trimmedStr(body, "name") == "" {
		writeFailMessage(w, http.StatusBadRequest, "订阅组名称不能为空")
		return
	}
	allProfiles, err := rt.data.ListProfiles(r.Context())
	if err != nil {
		rt.writeInternalFailMessage(w, "crud.internal", err, "操作失败，请稍后重试")
		return
	}
	now := nowISO()
	id := trimmedStr(body, "id")
	if id == "" {
		id = randomUUID()
	}
	base := map[string]any{
		"id":            id,
		"downloadCount": int64(0),
		"configVersion": int64(1),
		"createdAt":     now,
		"updatedAt":     now,
	}
	if si, ok := repo.ToFloat64(body["sortIndex"]); ok {
		base["sortIndex"] = si
	} else if len(allProfiles) > 0 {
		base["sortIndex"] = minPeerSortIndex(allProfiles) - 1
	} else {
		base["sortIndex"] = 0
	}

	next, err := sanitizeProfileFields(body, base)
	if err != nil {
		writeFailMessage(w, http.StatusBadRequest, err.Error())
		return
	}
	next["id"] = id
	next, _ = repo.EnsureProfileLinkID(next)

	if code, msg := repo.ValidateProfileCustomID(strVal(next, "customId"), id, allProfiles, false); code != "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"success": false,
			"message": msg,
			"code":    code,
		})
		return
	}
	if err := rt.data.PutProfile(r.Context(), next); err != nil {
		rt.writeInternalFailMessage(w, "crud.internal", err, "操作失败，请稍后重试")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"success": true,
		"data":    next,
	})
}

func (rt *Router) handleProfilePatch(w http.ResponseWriter, r *http.Request, id string) {
	body, err := readJSONWithLimit(w, r, maxNormalBodyBytes)
	if err != nil {
		writeBodyReadFail(w, err, "请求数据格式错误")
		return
	}
	current, found, err := rt.data.GetProfileByID(r.Context(), id)
	if err != nil {
		rt.writeInternalFailMessage(w, "crud.internal", err, "操作失败，请稍后重试")
		return
	}
	if !found || current == nil {
		writeFailMessage(w, http.StatusNotFound, "订阅组不存在")
		return
	}
	hasExpected, expectedVer, force, verValid := parseExpectedConfigVersion(body)
	if !verValid {
		writeFailMessage(w, http.StatusBadRequest, "configVersion 格式无效")
		return
	}

	next, err := sanitizeProfileFields(body, current)
	if err != nil {
		writeFailMessage(w, http.StatusBadRequest, err.Error())
		return
	}
	next["id"] = trimmedStr(current, "id")
	next, _ = repo.EnsureProfileLinkID(next)
	if rotate, ok := body["rotateLinkId"].(bool); ok && rotate {
		prevLink := strings.ToLower(trimmedStr(current, "linkId"))
		internalID := strings.ToLower(trimmedStr(current, "id"))
		newLink := repo.GenerateProfileLinkID()
		for strings.ToLower(newLink) == prevLink || strings.ToLower(newLink) == internalID {
			newLink = repo.GenerateProfileLinkID()
		}
		next["linkId"] = newLink
		next["customId"] = ""
	}
	if trimmedStr(next, "name") == "" {
		writeFailMessage(w, http.StatusBadRequest, "订阅组名称不能为空")
		return
	}

	allProfiles, err := rt.data.ListProfiles(r.Context())
	if err != nil {
		rt.writeInternalFailMessage(w, "crud.internal", err, "操作失败，请稍后重试")
		return
	}
	legacyExempt := strings.TrimSpace(strVal(current, "customId")) == strings.TrimSpace(strVal(next, "customId"))
	if code, msg := repo.ValidateProfileCustomID(strVal(next, "customId"), strVal(current, "id"), allProfiles, legacyExempt); code != "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"success": false,
			"message": msg,
			"code":    code,
		})
		return
	}
	next["updatedAt"] = nowISO()

	realID := strVal(current, "id")
	var saved map[string]any
	if hasExpected && !force {
		updated, latest, err := rt.data.CompareAndSwapProfile(r.Context(), realID, expectedVer, next)
		if err != nil {
			rt.writeInternalFailMessage(w, "crud.internal", err, "操作失败，请稍后重试")
			return
		}
		if !updated {
			if latest == nil {
				writeFailMessage(w, http.StatusNotFound, "订阅组不存在")
				return
			}
			writeJSON(w, http.StatusConflict, map[string]any{
				"success": false,
				"code":    "VERSION_CONFLICT",
				"message": "该记录已在其他终端或标签页更新，请选择加载最新内容或强制覆盖保存",
				"current": latest,
			})
			return
		}
		saved = latest
	} else {
		next["configVersion"] = repo.NormalizeConfigVersion(current["configVersion"]) + 1
		if err := rt.data.PutProfile(r.Context(), next); err != nil {
			rt.writeInternalFailMessage(w, "crud.internal", err, "操作失败，请稍后重试")
			return
		}
		saved = next
	}

	invalidateNodeCaches(r.Context(), rt.cache, rt.data)
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"data":    saved,
	})
}

func (rt *Router) handleProfileDelete(w http.ResponseWriter, r *http.Request, id string) {
	current, found, err := rt.data.GetProfileByID(r.Context(), id)
	if err != nil {
		rt.writeInternalFailMessage(w, "crud.internal", err, "操作失败，请稍后重试")
		return
	}
	if !found || current == nil {
		writeFailMessage(w, http.StatusNotFound, "订阅组不存在")
		return
	}
	if err := rt.data.DeleteProfilesByIDs(r.Context(), []map[string]any{current}); err != nil {
		rt.writeInternalFailMessage(w, "crud.internal", err, "操作失败，请稍后重试")
		return
	}
	tokens := []string{strVal(current, "id"), strVal(current, "customId")}
	updatedProfiles, err := rt.data.PruneSubProfileRefsFromProfiles(r.Context(), tokens)
	if err != nil {
		rt.writeInternalFailMessage(w, "crud.internal", err, "操作失败，请稍后重试")
		return
	}
	invalidateNodeCaches(r.Context(), rt.cache, rt.data)
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"data": map[string]any{
			"id":              strVal(current, "id"),
			"updatedProfiles": updatedProfiles,
		},
	})
}

func (rt *Router) handleProfileBatch(w http.ResponseWriter, r *http.Request) {
	body, err := readJSONWithLimit(w, r, maxLargeBodyBytes)
	if err != nil {
		writeBodyReadFail(w, err, "请求数据格式错误")
		return
	}
	action := trimmedStr(body, "action")
	switch action {
	case "enable", "disable":
		enableVal := action == "enable"
		targetAll, _ := body["all"].(bool)
		idSet := toStringSet(body["ids"])
		all, err := rt.data.ListProfiles(r.Context())
		if err != nil {
			rt.writeInternalFailMessage(w, "crud.internal", err, "操作失败，请稍后重试")
			return
		}
		now := nowISO()
		changed := make([]map[string]any, 0)
		for _, p := range all {
			pid := trimmedStr(p, "id")
			if !targetAll {
				if _, ok := idSet[pid]; !ok {
					continue
				}
			}
			currEnabled := true
			if b, ok := p["enabled"].(bool); ok {
				currEnabled = b
			}
			if currEnabled == enableVal {
				continue
			}
			p["enabled"] = enableVal
			p["configVersion"] = repo.NormalizeConfigVersion(p["configVersion"]) + 1
			p["updatedAt"] = now
			changed = append(changed, p)
		}
		if err := rt.data.PutManyProfiles(r.Context(), changed); err != nil {
			rt.writeInternalFailMessage(w, "crud.internal", err, "操作失败，请稍后重试")
			return
		}
		invalidateNodeCaches(r.Context(), rt.cache, rt.data)
		writeJSON(w, http.StatusOK, map[string]any{
			"success": true,
			"data":    changed,
		})
	case "delete":
		rt.handleProfileBatchDelete(w, r, body)
	case "tags":
		rt.handleProfileBatchTags(w, r, body)
	case "reorder":
		rt.handleProfileReorder(w, r, body)
	default:
		writeFailMessage(w, http.StatusBadRequest, "不支持的批量操作")
	}
}

func (rt *Router) handleProfileBatchDelete(w http.ResponseWriter, r *http.Request, preParsed map[string]any) {
	body := preParsed
	if body == nil {
		var err error
		body, err = readJSONWithLimit(w, r, maxNormalBodyBytes)
		if err != nil {
			writeBodyReadFail(w, err, "请求数据格式错误")
			return
		}
	}
	all, err := rt.data.ListProfiles(r.Context())
	if err != nil {
		rt.writeInternalFailMessage(w, "crud.internal", err, "操作失败，请稍后重试")
		return
	}
	targetAll, _ := body["all"].(bool)
	idSet := toStringSet(body["ids"])
	toDelete := make([]map[string]any, 0)
	deletedIDs := make([]string, 0)
	pruneTokens := make([]string, 0)
	for _, p := range all {
		pid := trimmedStr(p, "id")
		if targetAll {
			toDelete = append(toDelete, p)
			deletedIDs = append(deletedIDs, pid)
			pruneTokens = append(pruneTokens, pid, strVal(p, "customId"))
		} else if _, ok := idSet[pid]; ok {
			toDelete = append(toDelete, p)
			deletedIDs = append(deletedIDs, pid)
			pruneTokens = append(pruneTokens, pid, strVal(p, "customId"))
		}
	}
	if err := rt.data.DeleteProfilesByIDs(r.Context(), toDelete); err != nil {
		rt.writeInternalFailMessage(w, "crud.internal", err, "操作失败，请稍后重试")
		return
	}
	updatedProfiles, err := rt.data.PruneSubProfileRefsFromProfiles(r.Context(), pruneTokens)
	if err != nil {
		rt.writeInternalFailMessage(w, "crud.internal", err, "操作失败，请稍后重试")
		return
	}
	invalidateNodeCaches(r.Context(), rt.cache, rt.data)
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"data": map[string]any{
			"deletedIds":      deletedIDs,
			"updatedProfiles": updatedProfiles,
		},
	})
}

func (rt *Router) handleProfileBatchTags(w http.ResponseWriter, r *http.Request, preParsed map[string]any) {
	body := preParsed
	if body == nil {
		var err error
		body, err = readJSONWithLimit(w, r, maxLargeBodyBytes)
		if err != nil {
			writeBodyReadFail(w, err, "请求数据格式错误")
			return
		}
	}
	updatesRaw, _ := body["updates"].([]any)
	all, err := rt.data.ListProfiles(r.Context())
	if err != nil {
		rt.writeInternalFailMessage(w, "crud.internal", err, "操作失败，请稍后重试")
		return
	}
	byID := indexByID(all)
	now := nowISO()
	updated := make([]map[string]any, 0)
	for _, uRaw := range updatesRaw {
		u, ok := uRaw.(map[string]any)
		if !ok {
			continue
		}
		id := trimmedStr(u, "id")
		p := byID[id]
		if p == nil {
			continue
		}
		p["tags"] = repo.NormalizeTagArray(u["tags"])
		p["configVersion"] = repo.NormalizeConfigVersion(p["configVersion"]) + 1
		p["updatedAt"] = now
		updated = append(updated, p)
	}
	if err := rt.data.PutManyProfiles(r.Context(), updated); err != nil {
		rt.writeInternalFailMessage(w, "crud.internal", err, "操作失败，请稍后重试")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"data":    updated,
	})
}

func (rt *Router) handleProfileBatchRename(w http.ResponseWriter, r *http.Request) {
	body, err := readJSONWithLimit(w, r, maxLargeBodyBytes)
	if err != nil {
		writeBodyReadFail(w, err, "请求数据格式错误")
		return
	}
	updatesRaw, _ := body["updates"].([]any)
	all, err := rt.data.ListProfiles(r.Context())
	if err != nil {
		rt.writeInternalFailMessage(w, "crud.internal", err, "操作失败，请稍后重试")
		return
	}
	byID := indexByID(all)
	now := nowISO()
	updated := make([]map[string]any, 0)
	for _, uRaw := range updatesRaw {
		u, ok := uRaw.(map[string]any)
		if !ok {
			continue
		}
		id := trimmedStr(u, "id")
		nextName := trimmedStr(u, "name")
		if nextName == "" {
			continue
		}
		p := byID[id]
		if p == nil || strVal(p, "name") == nextName {
			continue
		}
		p["name"] = nextName
		p["configVersion"] = repo.NormalizeConfigVersion(p["configVersion"]) + 1
		p["updatedAt"] = now
		updated = append(updated, p)
	}
	if err := rt.data.PutManyProfiles(r.Context(), updated); err != nil {
		rt.writeInternalFailMessage(w, "crud.internal", err, "操作失败，请稍后重试")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"data":    updated,
	})
}

func (rt *Router) handleProfileReorder(w http.ResponseWriter, r *http.Request, preParsed map[string]any) {
	body := preParsed
	if body == nil {
		var err error
		body, err = readJSONWithLimit(w, r, maxNormalBodyBytes)
		if err != nil {
			writeBodyReadFail(w, err, "请求数据格式错误")
			return
		}
	}
	orderedIDs := toStringSlice(body["orderedIds"])
	all, err := rt.data.ListProfiles(r.Context())
	if err != nil {
		rt.writeInternalFailMessage(w, "crud.internal", err, "操作失败，请稍后重试")
		return
	}
	reordered, changed := applyReorder(all, orderedIDs, nowISO())
	if err := rt.data.PutManyProfiles(r.Context(), changed); err != nil {
		rt.writeInternalFailMessage(w, "crud.internal", err, "操作失败，请稍后重试")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"data":    reordered,
	})
}

// =========================================================================
// Shared batch utility helpers
// =========================================================================

func toStringSlice(v any) []string {
	switch arr := v.(type) {
	case []string:
		out := make([]string, 0, len(arr))
		for _, s := range arr {
			if t := strings.TrimSpace(s); t != "" {
				out = append(out, t)
			}
		}
		return out
	case []any:
		out := make([]string, 0, len(arr))
		for _, el := range arr {
			if s, ok := el.(string); ok {
				if t := strings.TrimSpace(s); t != "" {
					out = append(out, t)
				}
			}
		}
		return out
	default:
		return nil
	}
}

func toStringSet(v any) map[string]struct{} {
	list := toStringSlice(v)
	set := make(map[string]struct{}, len(list))
	for _, s := range list {
		set[s] = struct{}{}
	}
	return set
}

func indexByID(items []map[string]any) map[string]map[string]any {
	out := make(map[string]map[string]any, len(items))
	for _, item := range items {
		if id := trimmedStr(item, "id"); id != "" {
			out[id] = item
		}
	}
	return out
}

func applyReorder(peers []map[string]any, orderedIDs []string, now string) (reordered []map[string]any, changed []map[string]any) {
	byID := indexByID(peers)
	seen := make(map[string]struct{}, len(peers))
	reordered = make([]map[string]any, 0, len(peers))
	for _, id := range orderedIDs {
		if _, dup := seen[id]; dup {
			continue
		}
		if item := byID[id]; item != nil {
			seen[id] = struct{}{}
			reordered = append(reordered, item)
		}
	}
	for _, item := range peers {
		id := trimmedStr(item, "id")
		if _, dup := seen[id]; !dup {
			seen[id] = struct{}{}
			reordered = append(reordered, item)
		}
	}
	for idx, item := range reordered {
		prevIdx, hasIdx := repo.ToInt64(item["sortIndex"])
		if !hasIdx || prevIdx != int64(idx) {
			item["sortIndex"] = idx
			item["configVersion"] = repo.NormalizeConfigVersion(item["configVersion"]) + 1
			item["updatedAt"] = now
			changed = append(changed, item)
		}
	}
	return reordered, changed
}
