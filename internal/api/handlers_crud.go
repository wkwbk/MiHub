package api

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/wkwbk/MiHub/internal/core"
	"github.com/wkwbk/MiHub/internal/httpx"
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
			"operators", "disabledNodes", "enableNodeCache",
			"excludeTraffic", "colorTag", "sortIndex",
		},
		runtimeFields: []string{"nodeCount", "lastGoodNodeCount", "userInfo", "detectedName", "lastError", "lastUpdate"},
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
		runtimeFields: []string{"probe", "network", "latency", "status", "latencyMode", "lastTestedAt"},
	}
	profileEditableFields = []string{
		"name", "description", "desc", "remark", "linkId", "shortLink",
		"enabled", "isPublic", "notifyOnAccess", "subscriptions", "manualNodes", "subProfiles",
		"tags", "transformMode", "smartPreset", "customVisualRules", "templateConfig",
		"externalBackend", "enableUdp", "skipCertVerify", "enableRelay", "target",
		"prefixSettings", "operators",
		"expiresAt", "fetchMinInterval", "fetchLimitMode", "portalMode",
		"portalRedirectUrl", "portalNotice", "multiSocks", "multiSocksEnabled", "multiSocksLite",
		"multiSocksStartPort", "multiSocksListen", "multiSocksUsername",
		"multiSocksPassword", "multiSocksMaxPorts", "interval", "profileUpdateInterval",
		"regionOverrides", "preferMrsRules", "exclude", "include",
		"dnsMode", "customDnsOverride", "sortIndex",
		"agentUserId", "agentAutoSync",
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
	item, svcErr := rt.createResource(r.Context(), cfg, body, adminResourceOpts(cfg))
	if svcErr != nil {
		rt.writeAdminServiceError(w, svcErr)
		return
	}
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
	saved, svcErr := rt.patchResource(r.Context(), cfg, id, body, adminResourceOpts(cfg))
	if svcErr != nil {
		rt.writeAdminServiceError(w, svcErr)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"data":    saved,
	})
}

func (rt *Router) handleResourceDelete(w http.ResponseWriter, r *http.Request, cfg resourceConfig, id string) {
	updatedProfiles, svcErr := rt.deleteResource(r.Context(), cfg, id, adminResourceOpts(cfg))
	if svcErr != nil {
		rt.writeAdminServiceError(w, svcErr)
		return
	}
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
			writeFailMessage(w, http.StatusBadRequest, "批量导入列表不能为空")
			return
		}
		peers, err := rt.listPeersByKind(r.Context(), cfg)
		if err != nil {
			rt.writeInternalFailMessage(w, "crud.internal", err, "操作失败，请稍后重试")
			return
		}
		baseSort := 0
		if len(peers) > 0 {
			baseSort = minPeerSortIndex(peers) - len(rawItems)
		}
		now := nowISO()
		opts := adminResourceOpts(cfg)
		created := make([]map[string]any, 0, len(rawItems))
		for i, rawEl := range rawItems {
			rawMap, ok := rawEl.(map[string]any)
			if !ok {
				writeFailMessage(w, http.StatusBadRequest, cfg.invalidURLMsg)
				return
			}
			item, svcErr := buildNewResourceItemWithOpts(cfg, rawMap, baseSort+i, now, opts)
			if svcErr != nil {
				rt.writeAdminServiceError(w, svcErr)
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

	action := strings.ToLower(trimmedStr(body, "action"))
	switch action {
	case "enable", "disable":
		enableVal := action == "enable"
		targetAll, _ := body["all"].(bool)
		idSet := toStringSet(body["ids"])
		if !targetAll && len(idSet) == 0 {
			writeFailMessage(w, http.StatusBadRequest, "请指定要操作的 ID 列表或传入 all: true")
			return
		}
		peers, err := rt.listPeersByKind(r.Context(), cfg)
		if err != nil {
			rt.writeInternalFailMessage(w, "crud.internal", err, "操作失败，请稍后重试")
			return
		}
		skippedManaged := 0
		eligible := peers
		if cfg.kind == kindNode {
			eligible = make([]map[string]any, 0, len(peers))
			for _, p := range peers {
				pid := trimmedStr(p, "id")
				if isAgentManagedNode(p) {
					if targetAll {
						skippedManaged++
					} else if _, ok := idSet[pid]; ok {
						skippedManaged++
					}
					continue
				}
				eligible = append(eligible, p)
			}
			if !targetAll && skippedManaged > 0 && len(eligible) == 0 {
				writeJSON(w, http.StatusForbidden, map[string]any{
					"success": false,
					"code":    "AGENT_MANAGED_NODE",
					"message": "Agent 托管节点不支持手动批量启用/停用，请前往 Agent Hub 操作",
					"error":   "Agent 托管节点不支持手动批量启用/停用，请前往 Agent Hub 操作",
				})
				return
			}
		}
		changed := toggleEnabledItems(eligible, targetAll, idSet, enableVal, nowISO())
		if !targetAll && cfg.kind == kindNode && skippedManaged > 0 {
			hasNonAgentTarget := false
			for _, p := range eligible {
				if _, ok := idSet[trimmedStr(p, "id")]; ok {
					hasNonAgentTarget = true
					break
				}
			}
			if !hasNonAgentTarget {
				writeJSON(w, http.StatusForbidden, map[string]any{
					"success": false,
					"code":    "AGENT_MANAGED_NODE",
					"message": "Agent 托管节点不支持手动批量启用/停用，请前往 Agent Hub 操作",
					"error":   "Agent 托管节点不支持手动批量启用/停用，请前往 Agent Hub 操作",
				})
				return
			}
		}
		if err := rt.data.PutManyResources(r.Context(), changed); err != nil {
			rt.writeInternalFailMessage(w, "crud.internal", err, "操作失败，请稍后重试")
			return
		}
		invalidateNodeCaches(r.Context(), rt.cache, rt.data)
		if cfg.kind == kindSubscription {
			changed = attachProtectiveCacheMeta(r.Context(), rt.cache, changed)
		}
		resp := map[string]any{
			"success": true,
			"data":    changed,
		}
		if skippedManaged > 0 {
			resp["skippedManagedCount"] = skippedManaged
		}
		writeJSON(w, http.StatusOK, resp)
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
	body, ok := parseOrReuseJSONBody(w, r, preParsed, maxNormalBodyBytes)
	if !ok {
		return
	}
	peers, err := rt.listPeersByKind(r.Context(), cfg)
	if err != nil {
		rt.writeInternalFailMessage(w, "crud.internal", err, "操作失败，请稍后重试")
		return
	}
	targetAll, _ := body["all"].(bool)
	idSet := toStringSet(body["ids"])
	if !targetAll && len(idSet) == 0 {
		writeFailMessage(w, http.StatusBadRequest, "请指定要删除的 ID 列表或传入 all: true")
		return
	}
	deletedIDs := make([]string, 0)
	skippedManaged := 0
	for _, p := range peers {
		pid := trimmedStr(p, "id")
		selected := targetAll
		if !selected {
			_, selected = idSet[pid]
		}
		if !selected {
			continue
		}
		if cfg.kind == kindNode && isAgentManagedNode(p) {
			skippedManaged++
			continue
		}
		deletedIDs = append(deletedIDs, pid)
	}
	if !targetAll && len(deletedIDs) == 0 && skippedManaged > 0 {
		writeJSON(w, http.StatusForbidden, map[string]any{
			"success": false,
			"code":    "AGENT_MANAGED_NODE",
			"message": "Agent 托管节点不支持在手动节点中直接删除，请在 Agent Hub 中管理",
			"error":   "Agent 托管节点不支持在手动节点中直接删除，请在 Agent Hub 中管理",
		})
		return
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
	dataOut := map[string]any{
		"deletedIds":      deletedIDs,
		"updatedProfiles": updatedProfiles,
	}
	if skippedManaged > 0 {
		dataOut["skippedManagedCount"] = skippedManaged
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"data":    dataOut,
	})
}

func (rt *Router) handleResourceBatchTags(w http.ResponseWriter, r *http.Request, cfg resourceConfig, preParsed map[string]any) {
	body, ok := parseOrReuseJSONBody(w, r, preParsed, maxLargeBodyBytes)
	if !ok {
		return
	}
	updatesRaw, ok := body["updates"].([]any)
	if !ok {
		writeFailMessage(w, http.StatusBadRequest, "updates 必须为数组")
		return
	}
	peers, err := rt.listPeersByKind(r.Context(), cfg)
	if err != nil {
		rt.writeInternalFailMessage(w, "crud.internal", err, "操作失败，请稍后重试")
		return
	}
	byID := indexByID(peers)
	skippedManaged := 0
	filteredUpdates := updatesRaw
	if cfg.kind == kindNode {
		filteredUpdates = make([]any, 0, len(updatesRaw))
		for _, uRaw := range updatesRaw {
			u, ok := uRaw.(map[string]any)
			if !ok {
				continue
			}
			item := byID[trimmedStr(u, "id")]
			if item != nil && isAgentManagedNode(item) {
				skippedManaged++
				continue
			}
			filteredUpdates = append(filteredUpdates, uRaw)
		}
		if len(filteredUpdates) == 0 && skippedManaged > 0 {
			writeJSON(w, http.StatusForbidden, map[string]any{
				"success": false,
				"code":    "AGENT_MANAGED_NODE",
				"message": "Agent 托管节点的标签由 Agent Hub 同步控制，请前往 Agent Hub 修改",
				"error":   "Agent 托管节点的标签由 Agent Hub 同步控制，请前往 Agent Hub 修改",
			})
			return
		}
	}
	updated := applyBatchTagUpdates(peers, filteredUpdates, nowISO())
	if err := rt.data.PutManyResources(r.Context(), updated); err != nil {
		rt.writeInternalFailMessage(w, "crud.internal", err, "操作失败，请稍后重试")
		return
	}
	invalidateNodeCaches(r.Context(), rt.cache, rt.data)
	if cfg.kind == kindSubscription {
		updated = attachProtectiveCacheMeta(r.Context(), rt.cache, updated)
	}
	resp := map[string]any{
		"success": true,
		"data":    updated,
	}
	if skippedManaged > 0 {
		resp["skippedManagedCount"] = skippedManaged
	}
	writeJSON(w, http.StatusOK, resp)
}

func (rt *Router) handleResourceBatchRename(w http.ResponseWriter, r *http.Request, cfg resourceConfig, preParsed map[string]any) {
	body, ok := parseOrReuseJSONBody(w, r, preParsed, maxLargeBodyBytes)
	if !ok {
		return
	}
	updatesRaw, ok := body["updates"].([]any)
	if !ok {
		writeFailMessage(w, http.StatusBadRequest, "updates 必须为数组")
		return
	}
	peers, err := rt.listPeersByKind(r.Context(), cfg)
	if err != nil {
		rt.writeInternalFailMessage(w, "crud.internal", err, "操作失败，请稍后重试")
		return
	}
	byID := indexByID(peers)
	now := nowISO()
	updated := make([]map[string]any, 0)
	skippedManaged := 0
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
		if cfg.kind == kindNode && isAgentManagedNode(item) {
			skippedManaged++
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
	if len(updated) == 0 && skippedManaged > 0 {
		writeJSON(w, http.StatusForbidden, map[string]any{
			"success": false,
			"code":    "AGENT_MANAGED_NODE",
			"message": "Agent 托管节点不支持在手动节点中重命名，请在 Agent Hub 中修改备注/用户",
			"error":   "Agent 托管节点不支持在手动节点中重命名，请在 Agent Hub 中修改备注/用户",
		})
		return
	}
	if err := rt.data.PutManyResources(r.Context(), updated); err != nil {
		rt.writeInternalFailMessage(w, "crud.internal", err, "操作失败，请稍后重试")
		return
	}
	invalidateNodeCaches(r.Context(), rt.cache, rt.data)
	if cfg.kind == kindSubscription {
		updated = attachProtectiveCacheMeta(r.Context(), rt.cache, updated)
	}
	resp := map[string]any{
		"success": true,
		"data":    updated,
	}
	if skippedManaged > 0 {
		resp["skippedManagedCount"] = skippedManaged
	}
	writeJSON(w, http.StatusOK, resp)
}

func (rt *Router) handleResourceReorder(w http.ResponseWriter, r *http.Request, cfg resourceConfig, preParsed map[string]any) {
	body, ok := parseOrReuseJSONBody(w, r, preParsed, maxNormalBodyBytes)
	if !ok {
		return
	}
	orderedIDs := toStringSlice(body["orderedIds"])
	if orderedIDs == nil {
		writeFailMessage(w, http.StatusBadRequest, "orderedIds 必须为数组")
		return
	}
	peers, err := rt.listPeersByKind(r.Context(), cfg)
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
	if trimmed := strings.TrimPrefix(subPath, "/"); trimmed != "" {
		if parts := strings.SplitN(trimmed, "/", 2); len(parts) == 2 && (parts[1] == "shares" || strings.HasPrefix(parts[1], "shares/")) {
			rt.handleProfileSharesRouter(w, r, parts[0], strings.TrimPrefix(parts[1], "shares"))
			return
		}
	}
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
	case "/from-agent-user":
		if r.Method == http.MethodPost {
			rt.handleProfileFromAgentUser(w, r)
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
	delete(out, "customId")
	out["linkId"] = strings.TrimSpace(strVal(out, "linkId"))
	if out["linkId"] == "" {
		if prevLink := strings.TrimSpace(strVal(base, "linkId")); prevLink != "" {
			out["linkId"] = prevLink
		}
	}
	for _, legacyKey := range []string{"transformConfigMode", "transformConfig", "ruleLevel", "builtinTransform", "subconverter", "clashRuleLevel"} {
		delete(out, legacyKey)
	}
	for _, trimKey := range []string{"portalNotice", "multiSocksUsername", "multiSocksPassword", "templateConfig"} {
		if _, exists := out[trimKey]; exists {
			out[trimKey] = strings.TrimSpace(strVal(out, trimKey))
		}
	}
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
	notifyOnAccess := true
	if b, ok := out["notifyOnAccess"].(bool); ok {
		notifyOnAccess = b
	}
	out["notifyOnAccess"] = notifyOnAccess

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
			delete(out, "transformMode")
		} else if s != "smart" && s != "template" && s != "external" {
			return nil, fmt.Errorf("transformMode 仅支持 smart、template 或 external")
		} else {
			out["transformMode"] = s
		}
	}
	if sp, exists := raw["smartPreset"]; exists {
		s := strings.ToLower(strings.TrimSpace(fmt.Sprint(sp)))
		if sp == nil || s == "" {
			delete(out, "smartPreset")
		} else if s != "minimal" && s != "balanced" && s != "full" {
			return nil, fmt.Errorf("smartPreset 仅支持 minimal、balanced 或 full")
		} else {
			out["smartPreset"] = s
		}
	}
	for _, boolKey := range []string{"enableUdp", "skipCertVerify", "enableRelay", "multiSocksEnabled", "multiSocksLite"} {
		if v, exists := raw[boolKey]; exists {
			if v == nil {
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
	uid := strings.TrimSpace(strVal(out, "agentUserId"))
	if uid == "" {
		delete(out, "agentUserId")
		delete(out, "agentAutoSync")
	} else {
		out["agentUserId"] = uid
		if v, exists := raw["agentAutoSync"]; exists && v != nil {
			b, ok := v.(bool)
			if !ok {
				return nil, fmt.Errorf("agentAutoSync 必须为布尔值")
			}
			out["agentAutoSync"] = b
		} else if _, hasExisting := out["agentAutoSync"].(bool); !hasExisting {
			out["agentAutoSync"] = true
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
	next, svcErr := rt.createProfile(r.Context(), body, adminProfileOpts())
	if svcErr != nil {
		rt.writeAdminServiceError(w, svcErr)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"success": true,
		"data":    next,
	})
}

func (rt *Router) handleProfileFromAgentUser(w http.ResponseWriter, r *http.Request) {
	if rt.master == nil {
		writeFailMessage(w, http.StatusServiceUnavailable, "Agent Hub 服务未初始化")
		return
	}
	body, err := readJSONWithLimit(w, r, maxSmallBodyBytes)
	if err != nil {
		writeBodyReadFail(w, err, "请求数据格式错误")
		return
	}
	userID := trimmedStr(body, "userId")
	if userID == "" {
		writeFailMessage(w, http.StatusBadRequest, "userId 不能为空")
		return
	}
	u, ok := rt.master.GetUserSnapshot(userID)
	if !ok {
		writeFailMessage(w, http.StatusNotFound, "Agent 用户不存在")
		return
	}

	profiles, err := rt.data.ListProfiles(r.Context())
	if err != nil {
		rt.writeInternalFailMessage(w, "crud.internal", err, "读取订阅组失败")
		return
	}
	for _, p := range profiles {
		if trimmedStr(p, "agentUserId") == u.ID {
			writeJSON(w, http.StatusOK, map[string]any{
				"success": true,
				"created": false,
				"data":    p,
			})
			return
		}
	}

	profName := trimmedStr(body, "name")
	if profName == "" {
		profName = strings.TrimSpace(u.Email)
	}
	if profName == "" {
		profName = u.ID
	}
	createBody := map[string]any{
		"name":           profName,
		"enabled":        true,
		"isPublic":       false,
		"notifyOnAccess": true,
		"agentUserId":    u.ID,
		"agentAutoSync":  true,
	}
	next, svcErr := rt.createProfile(r.Context(), createBody, adminProfileOpts())
	if svcErr != nil {
		rt.writeAdminServiceError(w, svcErr)
		return
	}
	invalidateNodeCaches(r.Context(), rt.cache, rt.data)
	writeJSON(w, http.StatusCreated, map[string]any{
		"success": true,
		"created": true,
		"data":    next,
	})
}

func (rt *Router) handleProfilePatch(w http.ResponseWriter, r *http.Request, id string) {
	body, err := readJSONWithLimit(w, r, maxNormalBodyBytes)
	if err != nil {
		writeBodyReadFail(w, err, "请求数据格式错误")
		return
	}
	saved, syncSummary, svcErr := rt.patchProfile(r.Context(), id, body, adminProfileOpts())
	if svcErr != nil {
		rt.writeAdminServiceError(w, svcErr)
		return
	}
	resp := map[string]any{
		"success": true,
		"data":    saved,
	}
	if syncSummary != nil {
		resp["shortLinkSync"] = syncSummary
	}
	writeJSON(w, http.StatusOK, resp)
}

func (rt *Router) handleProfileDelete(w http.ResponseWriter, r *http.Request, id string) {
	realID, updatedProfiles, syncSummary, svcErr := rt.deleteProfile(r.Context(), id, adminProfileOpts())
	if svcErr != nil {
		rt.writeAdminServiceError(w, svcErr)
		return
	}
	resp := map[string]any{
		"success": true,
		"data": map[string]any{
			"id":              realID,
			"updatedProfiles": updatedProfiles,
		},
	}
	if syncSummary != nil {
		resp["shortLinkSync"] = syncSummary
	}
	writeJSON(w, http.StatusOK, resp)
}

func (rt *Router) handleProfileBatch(w http.ResponseWriter, r *http.Request) {
	body, err := readJSONWithLimit(w, r, maxLargeBodyBytes)
	if err != nil {
		writeBodyReadFail(w, err, "请求数据格式错误")
		return
	}
	action := strings.ToLower(trimmedStr(body, "action"))
	switch action {
	case "enable", "disable":
		enableVal := action == "enable"
		targetAll, _ := body["all"].(bool)
		idSet := toStringSet(body["ids"])
		if !targetAll && len(idSet) == 0 {
			writeFailMessage(w, http.StatusBadRequest, "请指定要操作的 ID 列表或传入 all: true")
			return
		}
		all, err := rt.data.ListProfiles(r.Context())
		if err != nil {
			rt.writeInternalFailMessage(w, "crud.internal", err, "操作失败，请稍后重试")
			return
		}
		changed := toggleEnabledItems(all, targetAll, idSet, enableVal, nowISO())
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
	body, ok := parseOrReuseJSONBody(w, r, preParsed, maxNormalBodyBytes)
	if !ok {
		return
	}
	all, err := rt.data.ListProfiles(r.Context())
	if err != nil {
		rt.writeInternalFailMessage(w, "crud.internal", err, "操作失败，请稍后重试")
		return
	}
	targetAll, _ := body["all"].(bool)
	idSet := toStringSet(body["ids"])
	if !targetAll && len(idSet) == 0 {
		writeFailMessage(w, http.StatusBadRequest, "请指定要删除的 ID 列表或传入 all: true")
		return
	}
	toDelete := make([]map[string]any, 0)
	deletedIDs := make([]string, 0)
	pruneTokens := make([]string, 0)
	for _, p := range all {
		pid := trimmedStr(p, "id")
		if targetAll {
			toDelete = append(toDelete, p)
			deletedIDs = append(deletedIDs, pid)
			pruneTokens = append(pruneTokens, pid)
		} else if _, ok := idSet[pid]; ok {
			toDelete = append(toDelete, p)
			deletedIDs = append(deletedIDs, pid)
			pruneTokens = append(pruneTokens, pid)
		}
	}
	trackedLinks, _ := rt.data.ListProfileShortLinksByProfileIDs(r.Context(), deletedIDs)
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
	syncSummary := rt.syncSinkOnProfilesDeleted(r.Context(), toDelete, trackedLinks)
	resp := map[string]any{
		"success": true,
		"data": map[string]any{
			"deletedIds":      deletedIDs,
			"updatedProfiles": updatedProfiles,
		},
	}
	if syncSummary != nil {
		resp["shortLinkSync"] = syncSummary
	}
	writeJSON(w, http.StatusOK, resp)
}

func (rt *Router) handleProfileBatchTags(w http.ResponseWriter, r *http.Request, preParsed map[string]any) {
	body, ok := parseOrReuseJSONBody(w, r, preParsed, maxLargeBodyBytes)
	if !ok {
		return
	}
	updatesRaw, ok := body["updates"].([]any)
	if !ok {
		writeFailMessage(w, http.StatusBadRequest, "updates 必须为数组")
		return
	}
	all, err := rt.data.ListProfiles(r.Context())
	if err != nil {
		rt.writeInternalFailMessage(w, "crud.internal", err, "操作失败，请稍后重试")
		return
	}
	updated := applyBatchTagUpdates(all, updatesRaw, nowISO())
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
	updatesRaw, ok := body["updates"].([]any)
	if !ok {
		writeFailMessage(w, http.StatusBadRequest, "updates 必须为数组")
		return
	}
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
	body, ok := parseOrReuseJSONBody(w, r, preParsed, maxNormalBodyBytes)
	if !ok {
		return
	}
	orderedIDs := toStringSlice(body["orderedIds"])
	if orderedIDs == nil {
		writeFailMessage(w, http.StatusBadRequest, "orderedIds 必须为数组")
		return
	}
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
	return httpx.ToStringSlice(v)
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
