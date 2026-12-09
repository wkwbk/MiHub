package api

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"strings"

	"github.com/wkwbk/MiHub/internal/repo"
)

type sortInsertMode uint8

const (
	sortInsertPrepend sortInsertMode = iota
	sortInsertAppend
)

type serviceError struct {
	status  int
	code    string
	message string
	details any
	err     error
}

func internalServiceError(err error) *serviceError {
	return &serviceError{status: http.StatusInternalServerError, err: err}
}

func (rt *Router) writeAdminServiceError(w http.ResponseWriter, se *serviceError) {
	if se == nil {
		return
	}
	if se.err != nil {
		rt.writeInternalFailMessage(w, "crud.internal", se.err, "操作失败，请稍后重试")
		return
	}
	if se.status == http.StatusConflict && se.code == "VERSION_CONFLICT" {
		writeJSON(w, http.StatusConflict, map[string]any{
			"success": false,
			"code":    se.code,
			"message": se.message,
			"current": se.details,
		})
		return
	}
	if se.code != "" {
		writeJSON(w, se.status, map[string]any{
			"success": false,
			"message": se.message,
			"code":    se.code,
		})
		return
	}
	writeFailMessage(w, se.status, se.message)
}

func (rt *Router) writeExtServiceError(w http.ResponseWriter, se *serviceError) {
	if se == nil {
		return
	}
	if se.err != nil {
		rt.writeInternalExtError(w, "external_api.internal", se.err, "Internal server error")
		return
	}
	writeExtError(w, se.status, se.code, se.message, se.details)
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

func computeNewSortIndex(items []map[string]any, body map[string]any, mode sortInsertMode) any {
	if si, ok := repo.ToFloat64(body["sortIndex"]); ok && !math.IsNaN(si) && !math.IsInf(si, 0) {
		return si
	}
	if mode == sortInsertAppend {
		if len(items) == 0 {
			return float64(1)
		}
		return repo.MaxSortIndex(items) + 1
	}
	if len(items) > 0 {
		return minPeerSortIndex(items) - 1
	}
	return 0
}

type resourceMutationOpts struct {
	requireName               bool
	nameRequiredCode          string
	nameRequiredMsg           string
	urlRequiredCode           string
	urlRequiredMsg            string
	invalidURLCode            string
	invalidURLMsg             string
	notFoundCode              string
	notFoundMsg               string
	allowCallerID             bool
	sortMode                  sortInsertMode
	strictBools               bool
	enableOCC                 bool
	fullEditableFields        bool
	canonicalProxyUA          bool
	invalidateIDOnAnySubPatch bool
	ignorePruneErr            bool
	attachCacheMeta           bool
}

func adminResourceOpts(cfg resourceConfig) resourceMutationOpts {
	return resourceMutationOpts{
		invalidURLMsg:      cfg.invalidURLMsg,
		notFoundMsg:        cfg.notFoundMsg,
		allowCallerID:      true,
		sortMode:           sortInsertPrepend,
		enableOCC:          true,
		fullEditableFields: true,
		attachCacheMeta:    true,
	}
}

func extResourceOpts(cfg resourceConfig) resourceMutationOpts {
	if cfg.kind == kindNode {
		return resourceMutationOpts{
			requireName:      true,
			nameRequiredCode: "manual_node_name_required",
			nameRequiredMsg:  "Manual node name is required",
			urlRequiredCode:  "manual_node_url_required",
			urlRequiredMsg:   "Manual node URL is required",
			invalidURLCode:   "invalid_manual_node_url",
			invalidURLMsg:    "Invalid manual node URL",
			notFoundCode:     "manual_node_not_found",
			notFoundMsg:      "Manual node not found",
			sortMode:         sortInsertAppend,
			strictBools:      true,
			ignorePruneErr:   true,
		}
	}
	return resourceMutationOpts{
		requireName:               true,
		nameRequiredCode:          "subscription_name_required",
		nameRequiredMsg:           "Subscription name is required",
		urlRequiredCode:           "subscription_url_required",
		urlRequiredMsg:            "Subscription URL is required",
		invalidURLCode:            "invalid_subscription_url",
		invalidURLMsg:             "Invalid remote subscription URL",
		notFoundCode:              "subscription_not_found",
		notFoundMsg:               "Subscription not found",
		sortMode:                  sortInsertAppend,
		strictBools:               true,
		canonicalProxyUA:          true,
		invalidateIDOnAnySubPatch: true,
		ignorePruneErr:            true,
	}
}

func (rt *Router) listPeersByKind(ctx context.Context, cfg resourceConfig) ([]map[string]any, error) {
	if cfg.kind == kindNode {
		return rt.data.ListRemoteManualNodes(ctx)
	}
	return rt.data.ListRemoteSubscriptions(ctx)
}

func resolveBoolField(raw any, defaultVal bool, strict bool) bool {
	if raw == nil {
		return defaultVal
	}
	if strict {
		if b, ok := raw.(bool); ok {
			return b
		}
		return defaultVal
	}
	return toBoolFlag(raw)
}

func applyResourceSubscriptionProxyAndUA(dst map[string]any, raw map[string]any, canonical bool) {
	if canonical {
		if ua, has := raw["customUserAgent"]; has {
			dst["customUserAgent"] = repo.SanitizeCustomUserAgent(ua)
		} else if ua, has := raw["userAgent"]; has {
			dst["customUserAgent"] = repo.SanitizeCustomUserAgent(ua)
		} else if strVal(dst, "customUserAgent") == "" && strVal(dst, "userAgent") != "" {
			dst["customUserAgent"] = repo.SanitizeCustomUserAgent(dst["userAgent"])
		}
		delete(dst, "userAgent")
		if p, has := raw["fetchProxy"]; has {
			if s, ok := p.(string); ok {
				dst["fetchProxy"] = strings.TrimSpace(s)
			} else {
				dst["fetchProxy"] = trimmedStr(raw, "fetchProxy")
			}
		} else if _, has := raw["proxy"]; has {
			dst["fetchProxy"] = trimmedStr(raw, "proxy")
		} else if strVal(dst, "fetchProxy") == "" && strVal(dst, "proxy") != "" {
			dst["fetchProxy"] = trimmedStr(dst, "proxy")
		}
		delete(dst, "proxy")
		return
	}
	if ua, has := raw["customUserAgent"]; has {
		dst["customUserAgent"] = repo.SanitizeCustomUserAgent(ua)
	}
}

func buildNewResourceItemWithOpts(cfg resourceConfig, raw map[string]any, sortIdx any, now string, opts resourceMutationOpts) (map[string]any, *serviceError) {
	name := trimmedStr(raw, "name")
	if opts.requireName && name == "" {
		return nil, &serviceError{status: http.StatusBadRequest, code: opts.nameRequiredCode, message: opts.nameRequiredMsg}
	}
	rawURL := trimmedStr(raw, "url")
	if rawURL == "" && opts.urlRequiredCode != "" {
		return nil, &serviceError{status: http.StatusBadRequest, code: opts.urlRequiredCode, message: opts.urlRequiredMsg}
	}
	if !validateKindURL(cfg, rawURL) {
		msg := opts.invalidURLMsg
		if msg == "" {
			msg = cfg.invalidURLMsg
		}
		return nil, &serviceError{status: http.StatusBadRequest, code: opts.invalidURLCode, message: msg}
	}

	if cfg.kind == kindNode {
		if opts.allowCallerID && strings.HasPrefix(trimmedStr(raw, "id"), "agent:") {
			return nil, &serviceError{status: http.StatusForbidden, code: "AGENT_MANAGED_NODE", message: "不允许手动创建以 agent: 开头的托管节点"}
		}
	}

	item := make(map[string]any)
	if opts.fullEditableFields {
		for _, field := range cfg.editableFields {
			if val, exists := raw[field]; exists {
				item[field] = val
			}
		}
	} else if cfg.kind == kindNode {
		if _, has := raw["remarks"]; has {
			item["remarks"] = strVal(raw, "remarks")
		} else {
			item["remarks"] = ""
		}
	}
	if cfg.kind == kindNode {
		if strings.EqualFold(trimmedStr(item, "source"), "agent") {
			delete(item, "source")
		}
		for _, agentKey := range []string{"agentUserId", "agentInboundId", "agentWorkerId", "agentHostId"} {
			delete(item, agentKey)
		}
	}

	id := ""
	if opts.allowCallerID {
		id = trimmedStr(raw, "id")
	}
	if id == "" {
		id = randomUUID()
	}
	item["id"] = id
	item["url"] = rawURL
	item["name"] = name
	item["enabled"] = resolveBoolField(raw["enabled"], true, opts.strictBools)
	item["tags"] = repo.NormalizeTagArray(raw["tags"])
	item["sortIndex"] = sortIdx
	item["configVersion"] = int64(1)
	item["createdAt"] = now
	item["updatedAt"] = now

	if cfg.kind == kindSubscription {
		item["autoUpdate"] = resolveBoolField(raw["autoUpdate"], true, opts.strictBools)
		applyResourceSubscriptionProxyAndUA(item, raw, opts.canonicalProxyUA)
		if hdrs, has := raw["customHeaders"]; has || !opts.fullEditableFields {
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

func (rt *Router) createResource(ctx context.Context, cfg resourceConfig, body map[string]any, opts resourceMutationOpts) (map[string]any, *serviceError) {
	if opts.requireName && trimmedStr(body, "name") == "" {
		return nil, &serviceError{status: http.StatusBadRequest, code: opts.nameRequiredCode, message: opts.nameRequiredMsg}
	}
	rawURL := trimmedStr(body, "url")
	if rawURL == "" && opts.urlRequiredCode != "" {
		return nil, &serviceError{status: http.StatusBadRequest, code: opts.urlRequiredCode, message: opts.urlRequiredMsg}
	}
	if !validateKindURL(cfg, rawURL) {
		msg := opts.invalidURLMsg
		if msg == "" {
			msg = cfg.invalidURLMsg
		}
		return nil, &serviceError{status: http.StatusBadRequest, code: opts.invalidURLCode, message: msg}
	}

	peers, err := rt.listPeersByKind(ctx, cfg)
	if err != nil {
		return nil, internalServiceError(err)
	}
	sortIdx := computeNewSortIndex(peers, body, opts.sortMode)
	item, svcErr := buildNewResourceItemWithOpts(cfg, body, sortIdx, nowISO(), opts)
	if svcErr != nil {
		return nil, svcErr
	}
	if err := rt.data.PutResource(ctx, item); err != nil {
		return nil, internalServiceError(err)
	}
	invalidateNodeCaches(ctx, rt.cache, rt.data)
	return item, nil
}

func isAgentManagedNode(item map[string]any) bool {
	if item == nil {
		return false
	}
	if strings.EqualFold(trimmedStr(item, "source"), "agent") {
		return true
	}
	return strings.HasPrefix(trimmedStr(item, "id"), "agent:")
}

func hasDisallowedAgentNodePatchField(body map[string]any) bool {
	for _, field := range []string{
		"name", "url", "enabled", "tags", "notes", "remarks", "remark", "note", "protocol", "source",
	} {
		if _, exists := body[field]; exists {
			return true
		}
	}
	return false
}

func (rt *Router) patchResource(ctx context.Context, cfg resourceConfig, id string, body map[string]any, opts resourceMutationOpts) (map[string]any, *serviceError) {
	current, _, err := rt.data.GetResourceByID(ctx, id)
	if err != nil {
		return nil, internalServiceError(err)
	}
	if current == nil || !matchesResourceKind(cfg, current) {
		return nil, &serviceError{status: http.StatusNotFound, code: opts.notFoundCode, message: opts.notFoundMsg}
	}
	if cfg.kind == kindNode && isAgentManagedNode(current) && hasDisallowedAgentNodePatchField(body) {
		return nil, &serviceError{
			status:  http.StatusForbidden,
			code:    "AGENT_MANAGED_NODE",
			message: "Agent 托管节点由 Agent Hub 自动同步维护，仅支持调整排序与颜色标签，请前往 Agent Hub 修改",
		}
	}

	var hasExpected, force bool
	var expectedVer int64
	if opts.enableOCC {
		var verValid bool
		hasExpected, expectedVer, force, verValid = parseExpectedConfigVersion(body)
		if !verValid {
			return nil, &serviceError{status: http.StatusBadRequest, message: "configVersion 格式无效"}
		}
	}

	next := cloneMap(current)
	if opts.fullEditableFields {
		for _, field := range cfg.editableFields {
			if val, exists := body[field]; exists {
				next[field] = val
			}
		}
		if _, hasName := body["name"]; hasName {
			next["name"] = trimmedStr(next, "name")
		}
		if _, hasEnabled := body["enabled"]; hasEnabled {
			next["enabled"] = toBoolFlag(next["enabled"])
		}
		if cfg.kind == kindSubscription {
			if _, hasAuto := body["autoUpdate"]; hasAuto {
				next["autoUpdate"] = toBoolFlag(next["autoUpdate"])
			}
		}
	} else {
		if _, has := body["name"]; has {
			next["name"] = trimmedStr(body, "name")
		}
		if _, has := body["url"]; has {
			next["url"] = trimmedStr(body, "url")
		}
		if b, ok := body["enabled"].(bool); ok {
			next["enabled"] = b
		}
		if cfg.kind == kindSubscription {
			if b, ok := body["autoUpdate"].(bool); ok {
				next["autoUpdate"] = b
			}
		} else if _, has := body["remarks"]; has {
			next["remarks"] = strVal(body, "remarks")
		}
		if si, ok := repo.ToFloat64(body["sortIndex"]); ok && !math.IsNaN(si) && !math.IsInf(si, 0) {
			next["sortIndex"] = si
		}
	}

	if opts.requireName && trimmedStr(next, "name") == "" {
		return nil, &serviceError{status: http.StatusBadRequest, code: opts.nameRequiredCode, message: opts.nameRequiredMsg}
	}

	rawURL := trimmedStr(next, "url")
	if rawURL == "" && opts.urlRequiredCode != "" {
		return nil, &serviceError{status: http.StatusBadRequest, code: opts.urlRequiredCode, message: opts.urlRequiredMsg}
	}
	if !validateKindURL(cfg, rawURL) {
		msg := opts.invalidURLMsg
		if msg == "" {
			msg = cfg.invalidURLMsg
		}
		return nil, &serviceError{status: http.StatusBadRequest, code: opts.invalidURLCode, message: msg}
	}
	next["url"] = rawURL

	if _, hasTags := body["tags"]; hasTags {
		next["tags"] = repo.NormalizeTagArray(body["tags"])
	}
	if cfg.kind == kindSubscription {
		applyResourceSubscriptionProxyAndUA(next, body, opts.canonicalProxyUA)
		if hdrs, has := body["customHeaders"]; has {
			next["customHeaders"] = repo.SanitizeCustomHeaders(hdrs)
		}
	} else {
		lower := strings.ToLower(rawURL)
		if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
			next["isManualNode"] = true
		}
	}

	urlChanged := trimmedStr(current, "url") != rawURL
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
	if opts.enableOCC && hasExpected && !force {
		updated, latest, err := rt.data.CompareAndSwapResource(ctx, id, expectedVer, next)
		if err != nil {
			return nil, internalServiceError(err)
		}
		if !updated {
			if latest == nil {
				return nil, &serviceError{status: http.StatusNotFound, code: opts.notFoundCode, message: opts.notFoundMsg}
			}
			return nil, &serviceError{
				status:  http.StatusConflict,
				code:    "VERSION_CONFLICT",
				message: "该记录已在其他终端或标签页更新，请选择加载最新内容或强制覆盖保存",
				details: latest,
			}
		}
		saved = latest
	} else {
		next["configVersion"] = repo.NormalizeConfigVersion(current["configVersion"]) + 1
		if err := rt.data.PutResource(ctx, next); err != nil {
			return nil, internalServiceError(err)
		}
		saved = next
	}

	if cfg.kind == kindSubscription && (urlChanged || opts.invalidateIDOnAnySubPatch) {
		invalidateNodeCaches(ctx, rt.cache, rt.data, id)
	} else {
		invalidateNodeCaches(ctx, rt.cache, rt.data)
	}

	if opts.attachCacheMeta && cfg.kind == kindSubscription {
		saved = attachProtectiveCacheMeta(ctx, rt.cache, []map[string]any{saved})[0]
	}
	return saved, nil
}

func (rt *Router) deleteResource(ctx context.Context, cfg resourceConfig, id string, opts resourceMutationOpts) ([]map[string]any, *serviceError) {
	current, _, err := rt.data.GetResourceByID(ctx, id)
	if err != nil {
		return nil, internalServiceError(err)
	}
	if current == nil || !matchesResourceKind(cfg, current) {
		return nil, &serviceError{status: http.StatusNotFound, code: opts.notFoundCode, message: opts.notFoundMsg}
	}
	if cfg.kind == kindNode && isAgentManagedNode(current) {
		return nil, &serviceError{
			status:  http.StatusForbidden,
			code:    "AGENT_MANAGED_NODE",
			message: "Agent 托管节点不支持在手动节点中直接删除，请在 Agent Hub 中停用或修改对应入站/用户",
		}
	}
	if err := rt.data.DeleteResourcesByIDs(ctx, []string{id}); err != nil {
		return nil, internalServiceError(err)
	}
	var updatedProfiles []map[string]any
	if cfg.kind == kindSubscription {
		updatedProfiles, err = rt.data.PruneSubscriptionRefsFromProfiles(ctx, []string{id})
	} else {
		updatedProfiles, err = rt.data.PruneManualNodeRefsFromProfiles(ctx, []string{id})
	}
	if err != nil && !opts.ignorePruneErr {
		return nil, internalServiceError(err)
	}
	invalidateNodeCaches(ctx, rt.cache, rt.data)
	return updatedProfiles, nil
}

type profileMutationOpts struct {
	nameRequiredCode    string
	nameRequiredMsg     string
	notFoundCode        string
	notFoundMsg         string
	invalidCustomIDCode string
	allowCallerID       bool
	sortMode            sortInsertMode
	enableOCC           bool
	extDTOInputs        bool
	validateRefs        bool
	ignorePruneErr      bool
}

func adminProfileOpts() profileMutationOpts {
	return profileMutationOpts{
		nameRequiredMsg: "订阅组名称不能为空",
		notFoundMsg:     "订阅组不存在",
		allowCallerID:   true,
		sortMode:        sortInsertPrepend,
		enableOCC:       true,
	}
}

func extProfileOpts() profileMutationOpts {
	return profileMutationOpts{
		nameRequiredCode:    "profile_name_required",
		nameRequiredMsg:     "Profile name is required",
		notFoundCode:        "profile_not_found",
		notFoundMsg:         "Profile not found",
		invalidCustomIDCode: "invalid_custom_id",
		sortMode:            sortInsertAppend,
		extDTOInputs:        true,
		validateRefs:        true,
		ignorePruneErr:      true,
	}
}

func rotateProfileLinkID(next, current map[string]any) {
	prevLink := strings.ToLower(trimmedStr(current, "linkId"))
	internalID := strings.ToLower(trimmedStr(current, "id"))
	newLink := repo.GenerateProfileLinkID()
	for strings.ToLower(newLink) == prevLink || strings.ToLower(newLink) == internalID {
		newLink = repo.GenerateProfileLinkID()
	}
	next["linkId"] = newLink
}

func (rt *Router) validateExtProfileRefs(ctx context.Context, subIDs, nodeIDs []string) *serviceError {
	if len(subIDs) == 0 && len(nodeIDs) == 0 {
		return nil
	}
	allResources, err := rt.data.ListResources(ctx)
	if err != nil {
		return internalServiceError(err)
	}
	byID := indexByID(allResources)
	for _, sid := range subIDs {
		item := byID[sid]
		if item == nil {
			return &serviceError{status: http.StatusBadRequest, code: "subscription_id_not_found", message: fmt.Sprintf("Subscription %s not found", sid)}
		}
		if !repo.IsRemoteSubscriptionRecord(item) {
			return &serviceError{status: http.StatusBadRequest, code: "invalid_profile_reference", message: fmt.Sprintf("ID %s is not a remote subscription", sid)}
		}
	}
	for _, nid := range nodeIDs {
		item := byID[nid]
		if item == nil {
			return &serviceError{status: http.StatusBadRequest, code: "manual_node_id_not_found", message: fmt.Sprintf("Manual node %s not found", nid)}
		}
		if !repo.IsManualNodeRecord(item) {
			return &serviceError{status: http.StatusBadRequest, code: "invalid_profile_reference", message: fmt.Sprintf("ID %s is not a manual node", nid)}
		}
	}
	return nil
}

func (rt *Router) createProfile(ctx context.Context, body map[string]any, opts profileMutationOpts) (map[string]any, *serviceError) {
	if trimmedStr(body, "name") == "" {
		return nil, &serviceError{status: http.StatusBadRequest, code: opts.nameRequiredCode, message: opts.nameRequiredMsg}
	}

	var subIDs, mnIDs []string
	if opts.extDTOInputs {
		subIDs = dedupStringSlice(toStringSlice(body["subscriptionIds"]), true)
		mnIDs = dedupStringSlice(toStringSlice(body["manualNodeIds"]), true)
		if opts.validateRefs {
			if svcErr := rt.validateExtProfileRefs(ctx, subIDs, mnIDs); svcErr != nil {
				return nil, svcErr
			}
		}
	}

	allProfiles, err := rt.data.ListProfiles(ctx)
	if err != nil {
		return nil, internalServiceError(err)
	}
	now := nowISO()
	id := ""
	if opts.allowCallerID {
		id = trimmedStr(body, "id")
	}
	if id == "" {
		id = randomUUID()
	}

	var next map[string]any
	if opts.extDTOInputs {
		enabled := true
		if b, ok := body["enabled"].(bool); ok {
			enabled = b
		}
		notifyOnAccess := true
		if b, ok := body["notifyOnAccess"].(bool); ok {
			notifyOnAccess = b
		}
		target := trimmedStr(body, "target")
		if target == "" {
			target = "clash"
		}
		next = map[string]any{
			"id":             id,
			"name":           trimmedStr(body, "name"),
			"description":    strVal(body, "description"),
			"tags":           repo.NormalizeTagArray(body["tags"]),
			"enabled":        enabled,
			"isPublic":       toBoolFlag(body["isPublic"]),
			"notifyOnAccess": notifyOnAccess,
			"linkId":         trimmedStr(body, "linkId"),
			"subscriptions":  subIDs,
			"manualNodes":    mnIDs,
			"subProfiles":    []any{},
			"target":         target,
			"sortIndex":      computeNewSortIndex(allProfiles, body, opts.sortMode),
			"downloadCount":  int64(0),
			"configVersion":  int64(1),
			"createdAt":      now,
			"updatedAt":      now,
		}
	} else {
		base := map[string]any{
			"id":            id,
			"downloadCount": int64(0),
			"configVersion": int64(1),
			"createdAt":     now,
			"updatedAt":     now,
			"sortIndex":     computeNewSortIndex(allProfiles, body, opts.sortMode),
		}
		next, err = sanitizeProfileFields(body, base)
		if err != nil {
			return nil, &serviceError{status: http.StatusBadRequest, message: err.Error()}
		}
		next["id"] = id
	}

	next, _ = repo.EnsureProfileLinkID(next)
	if code, msg := repo.ValidateProfileLinkID(strVal(next, "linkId"), id, allProfiles); code != "" {
		errCode := code
		if opts.invalidCustomIDCode != "" {
			errCode = opts.invalidCustomIDCode
		}
		return nil, &serviceError{status: http.StatusBadRequest, code: errCode, message: msg}
	}
	if linkID := strings.TrimSpace(strVal(next, "linkId")); linkID != "" {
		if exists, sErr := rt.data.ShareTokenExists(ctx, linkID, ""); sErr != nil {
			return nil, internalServiceError(sErr)
		} else if exists {
			errCode := "duplicate"
			if opts.invalidCustomIDCode != "" {
				errCode = opts.invalidCustomIDCode
			}
			return nil, &serviceError{status: http.StatusBadRequest, code: errCode, message: "该订阅链接标识已被分享链接占用"}
		}
	}
	if err := rt.data.PutProfile(ctx, next); err != nil {
		return nil, internalServiceError(err)
	}
	return next, nil
}

func (rt *Router) patchProfile(ctx context.Context, id string, body map[string]any, opts profileMutationOpts) (map[string]any, *shortLinkSyncSummary, *serviceError) {
	current, found, err := rt.data.GetProfileByID(ctx, id)
	if err != nil {
		return nil, nil, internalServiceError(err)
	}
	if !found || current == nil {
		return nil, nil, &serviceError{status: http.StatusNotFound, code: opts.notFoundCode, message: opts.notFoundMsg}
	}

	var hasExpected, force bool
	var expectedVer int64
	if opts.enableOCC {
		var verValid bool
		hasExpected, expectedVer, force, verValid = parseExpectedConfigVersion(body)
		if !verValid {
			return nil, nil, &serviceError{status: http.StatusBadRequest, message: "configVersion 格式无效"}
		}
	}

	var next map[string]any
	if opts.extDTOInputs {
		next = cloneMap(current)
		if _, has := body["name"]; has {
			next["name"] = trimmedStr(body, "name")
		}
		if _, has := body["description"]; has {
			next["description"] = strVal(body, "description")
		}
		if _, has := body["tags"]; has {
			next["tags"] = repo.NormalizeTagArray(body["tags"])
		}
		if b, ok := body["enabled"].(bool); ok {
			next["enabled"] = b
		}
		if b, ok := body["isPublic"].(bool); ok {
			next["isPublic"] = b
		}
		if b, ok := body["notifyOnAccess"].(bool); ok {
			next["notifyOnAccess"] = b
		}
		if _, has := body["target"]; has {
			if t := trimmedStr(body, "target"); t != "" {
				next["target"] = t
			}
		}
		if si, ok := repo.ToFloat64(body["sortIndex"]); ok && !math.IsNaN(si) && !math.IsInf(si, 0) {
			next["sortIndex"] = si
		}
		var checkSubs, checkNodes []string
		hasSubUpdate := false
		hasNodeUpdate := false
		if _, has := body["subscriptionIds"]; has {
			checkSubs = dedupStringSlice(toStringSlice(body["subscriptionIds"]), true)
			next["subscriptions"] = checkSubs
			hasSubUpdate = true
		}
		if _, has := body["manualNodeIds"]; has {
			checkNodes = dedupStringSlice(toStringSlice(body["manualNodeIds"]), true)
			next["manualNodes"] = checkNodes
			hasNodeUpdate = true
		}
		if opts.validateRefs && (hasSubUpdate || hasNodeUpdate) {
			if svcErr := rt.validateExtProfileRefs(ctx, checkSubs, checkNodes); svcErr != nil {
				return nil, nil, svcErr
			}
		}
	} else {
		next, err = sanitizeProfileFields(body, current)
		if err != nil {
			return nil, nil, &serviceError{status: http.StatusBadRequest, message: err.Error()}
		}
	}

	realID := trimmedStr(current, "id")
	next["id"] = realID

	shouldRotate := false
	if opts.extDTOInputs {
		shouldRotate = toBoolFlag(body["rotateLinkId"])
	} else if rotate, ok := body["rotateLinkId"].(bool); ok && rotate {
		shouldRotate = true
	}
	if shouldRotate {
		rotateProfileLinkID(next, current)
	} else if opts.extDTOInputs {
		if lid := trimmedStr(body, "linkId"); lid != "" {
			next["linkId"] = lid
		}
	}
	next, _ = repo.EnsureProfileLinkID(next)

	if trimmedStr(next, "name") == "" {
		return nil, nil, &serviceError{status: http.StatusBadRequest, code: opts.nameRequiredCode, message: opts.nameRequiredMsg}
	}

	allProfiles, err := rt.data.ListProfiles(ctx)
	if err != nil {
		return nil, nil, internalServiceError(err)
	}
	if code, msg := repo.ValidateProfileLinkID(strVal(next, "linkId"), realID, allProfiles); code != "" {
		errCode := code
		if opts.invalidCustomIDCode != "" {
			errCode = opts.invalidCustomIDCode
		}
		return nil, nil, &serviceError{status: http.StatusBadRequest, code: errCode, message: msg}
	}
	if linkID := strings.TrimSpace(strVal(next, "linkId")); linkID != "" {
		if exists, sErr := rt.data.ShareTokenExists(ctx, linkID, ""); sErr != nil {
			return nil, nil, internalServiceError(sErr)
		} else if exists {
			errCode := "duplicate"
			if opts.invalidCustomIDCode != "" {
				errCode = opts.invalidCustomIDCode
			}
			return nil, nil, &serviceError{status: http.StatusBadRequest, code: errCode, message: "该订阅链接标识已被分享链接占用"}
		}
	}

	next["updatedAt"] = nowISO()

	var saved map[string]any
	if opts.enableOCC && hasExpected && !force {
		updated, latest, err := rt.data.CompareAndSwapProfile(ctx, realID, expectedVer, next)
		if err != nil {
			return nil, nil, internalServiceError(err)
		}
		if !updated {
			if latest == nil {
				return nil, nil, &serviceError{status: http.StatusNotFound, code: opts.notFoundCode, message: opts.notFoundMsg}
			}
			return nil, nil, &serviceError{
				status:  http.StatusConflict,
				code:    "VERSION_CONFLICT",
				message: "该记录已在其他终端或标签页更新，请选择加载最新内容或强制覆盖保存",
				details: latest,
			}
		}
		saved = latest
	} else {
		next["configVersion"] = repo.NormalizeConfigVersion(current["configVersion"]) + 1
		if err := rt.data.PutProfile(ctx, next); err != nil {
			return nil, nil, internalServiceError(err)
		}
		saved = next
	}

	invalidateNodeCaches(ctx, rt.cache, rt.data)
	syncSummary := rt.syncSinkOnProfileUpdated(ctx, current, saved)
	return saved, syncSummary, nil
}

func (rt *Router) deleteProfile(ctx context.Context, id string, opts profileMutationOpts) (string, []map[string]any, *shortLinkSyncSummary, *serviceError) {
	current, found, err := rt.data.GetProfileByID(ctx, id)
	if err != nil {
		return "", nil, nil, internalServiceError(err)
	}
	if !found || current == nil {
		return "", nil, nil, &serviceError{status: http.StatusNotFound, code: opts.notFoundCode, message: opts.notFoundMsg}
	}
	realID := strVal(current, "id")
	trackedLinks, _ := rt.data.ListProfileShortLinksByProfileIDs(ctx, []string{realID})
	if err := rt.data.DeleteProfilesByIDs(ctx, []map[string]any{current}); err != nil {
		return "", nil, nil, internalServiceError(err)
	}
	tokens := []string{realID}
	updatedProfiles, err := rt.data.PruneSubProfileRefsFromProfiles(ctx, tokens)
	if err != nil && !opts.ignorePruneErr {
		return "", nil, nil, internalServiceError(err)
	}
	invalidateNodeCaches(ctx, rt.cache, rt.data)
	syncSummary := rt.syncSinkOnProfilesDeleted(ctx, []map[string]any{current}, trackedLinks)
	return realID, updatedProfiles, syncSummary, nil
}

// =========================================================================
// Shared batch helpers
// =========================================================================

func parseOrReuseJSONBody(w http.ResponseWriter, r *http.Request, preParsed map[string]any, maxBytes int64) (map[string]any, bool) {
	if preParsed != nil {
		return preParsed, true
	}
	body, err := readJSONWithLimit(w, r, maxBytes)
	if err != nil {
		writeBodyReadFail(w, err, "请求数据格式错误")
		return nil, false
	}
	return body, true
}

func toggleEnabledItems(items []map[string]any, targetAll bool, idSet map[string]struct{}, enableVal bool, now string) []map[string]any {
	changed := make([]map[string]any, 0)
	for _, item := range items {
		pid := trimmedStr(item, "id")
		if !targetAll {
			if _, ok := idSet[pid]; !ok {
				continue
			}
		}
		currEnabled := true
		if b, ok := item["enabled"].(bool); ok {
			currEnabled = b
		}
		if currEnabled == enableVal {
			continue
		}
		item["enabled"] = enableVal
		item["configVersion"] = repo.NormalizeConfigVersion(item["configVersion"]) + 1
		item["updatedAt"] = now
		changed = append(changed, item)
	}
	return changed
}

func applyBatchTagUpdates(items []map[string]any, updatesRaw []any, now string) []map[string]any {
	byID := indexByID(items)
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
	return updated
}
