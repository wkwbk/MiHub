package api

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"strings"

	"github.com/wkwbk/MiHub/internal/agent"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/core"
	"github.com/wkwbk/MiHub/internal/httpx"
	"github.com/wkwbk/MiHub/internal/repo"
	"github.com/wkwbk/MiHub/internal/subscription"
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

func (rt *Router) writeAdminServiceError(w http.ResponseWriter, r *http.Request, se *serviceError) {
	if se == nil {
		return
	}
	if se.err != nil {
		rt.writeInternalFailMessage(w, r, "crud.internal", se.err, "操作失败，请稍后重试")
		return
	}
	if se.status == http.StatusConflict && se.code == "VERSION_CONFLICT" {
		writeJSON(w, http.StatusConflict, map[string]any{
			"success": false,
			"code":    se.code,
			"error":   se.message,
			"current": se.details,
		})
		return
	}
	if se.code != "" {
		httpx.WriteStandardError(w, se.status, se.message, se.code)
		return
	}
	writeFailMessage(w, se.status, se.message)
}

func (rt *Router) writeExtServiceError(w http.ResponseWriter, r *http.Request, se *serviceError) {
	if se == nil {
		return
	}
	if se.err != nil {
		rt.writeInternalExtError(w, r, "external_api.internal", se.err, "Internal server error")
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

type resourceServiceDeps struct {
	data             *repo.DataRepo
	cache            *repo.CacheRepo
	settings         *repo.SettingsRepo
	master           *agent.MasterServer
	syncProfileUpd   func(ctx context.Context, oldProfile, newProfile map[string]any) *shortLinkSyncSummary
	syncProfilesDel  func(ctx context.Context, deletedProfiles []map[string]any, trackedLinks []repo.ProfileShortLinkRecord) *shortLinkSyncSummary
	syncAuthBindings func(ctx context.Context) ([]string, error)
}

type resourceService struct {
	deps resourceServiceDeps
}

func newResourceService(deps resourceServiceDeps) *resourceService {
	return &resourceService{deps: deps}
}

func (s *resourceService) syncBindings(ctx context.Context) {
	if s != nil && s.deps.syncAuthBindings != nil {
		_, _ = s.deps.syncAuthBindings(ctx)
	}
}

func (s *resourceService) syncProfileUpdated(ctx context.Context, oldProfile, newProfile map[string]any) *shortLinkSyncSummary {
	if s != nil && s.deps.syncProfileUpd != nil {
		return s.deps.syncProfileUpd(ctx, oldProfile, newProfile)
	}
	return nil
}

func (s *resourceService) syncProfilesDeleted(ctx context.Context, deletedProfiles []map[string]any, trackedLinks []repo.ProfileShortLinkRecord) *shortLinkSyncSummary {
	if s != nil && s.deps.syncProfilesDel != nil {
		return s.deps.syncProfilesDel(ctx, deletedProfiles, trackedLinks)
	}
	return nil
}

func (s *resourceService) listPeersByKind(ctx context.Context, cfg resourceConfig) ([]map[string]any, error) {
	if cfg.kind == kindNode {
		return s.deps.data.ListRemoteManualNodes(ctx)
	}
	return s.deps.data.ListSubscriptions(ctx)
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
		}
		if p, has := raw["fetchProxy"]; has {
			if s, ok := p.(string); ok {
				dst["fetchProxy"] = strings.TrimSpace(s)
			} else {
				dst["fetchProxy"] = trimmedStr(raw, "fetchProxy")
			}
		} else if _, has := raw["proxy"]; has {
			dst["fetchProxy"] = trimmedStr(raw, "proxy")
		}
		return
	}
	if ua, has := raw["customUserAgent"]; has {
		dst["customUserAgent"] = repo.SanitizeCustomUserAgent(ua)
	}
}

func normalizeRawConfigManualNodeFields(item map[string]any) *serviceError {
	rawFmt := strings.ToLower(trimmedStr(item, "rawFormat"))
	rawCfg, _ := item["rawConfig"].(map[string]any)
	switch rawFmt {
	case "clash", "singbox-endpoint", "singbox-outbound":
	default:
		return &serviceError{status: http.StatusBadRequest, message: "不支持的原生节点配置格式"}
	}
	ir := parseRawConfigNodeIR(rawFmt, rawCfg, core.ParseNodeIROptions{ExtractMetadata: true})
	if ir == nil {
		return &serviceError{status: http.StatusBadRequest, message: "原生节点配置无效或缺少必填字段"}
	}
	name := trimmedStr(item, "name")
	if name == "" {
		name = ir.Name
	}
	clonedCfg := core.CloneRawMap(rawCfg)
	if rawFmt == "clash" {
		clonedCfg["name"] = name
	} else {
		clonedCfg["tag"] = name
	}
	item["rawFormat"] = rawFmt
	item["rawConfig"] = clonedCfg
	item["name"] = name
	item["protocol"] = strings.ToLower(strings.TrimSpace(ir.Protocol))
	item["server"] = ir.Server
	item["port"] = ir.Port
	if ir.DialerProxy != "" {
		item["dialerProxy"] = ir.DialerProxy
	} else {
		delete(item, "dialerProxy")
	}
	item["isManualNode"] = true
	return nil
}

func validateAndPopulateLocalSubscription(item map[string]any, now string) *serviceError {
	content := strVal(item, "content")
	if strings.TrimSpace(content) == "" {
		return &serviceError{status: http.StatusBadRequest, message: "本地订阅内容不能为空"}
	}
	irs := core.ExtractNodeIRs(content)
	if len(irs) == 0 {
		return &serviceError{status: http.StatusBadRequest, message: "未能从本地配置中识别出有效节点"}
	}
	realCount := 0
	for _, ir := range irs {
		if subscription.IsRealProxyNodeIR(ir) {
			realCount++
		}
	}
	item["sourceType"] = "local"
	item["url"] = ""
	item["autoUpdate"] = false
	delete(item, "clashProxyProvider")
	item["nodeCount"] = realCount
	item["lastUpdate"] = now
	item["lastError"] = nil
	if info := subscription.ExtractUserInfoFromNodeIRs(irs); info != nil {
		item["userInfo"] = info
	}
	return nil
}

func buildNewResourceItemWithOpts(cfg resourceConfig, raw map[string]any, sortIdx any, now string, opts resourceMutationOpts) (map[string]any, *serviceError) {
	name := trimmedStr(raw, "name")
	if opts.requireName && name == "" {
		return nil, &serviceError{status: http.StatusBadRequest, code: opts.nameRequiredCode, message: opts.nameRequiredMsg}
	}
	rawURL := trimmedStr(raw, "url")
	isLocalSub := cfg.kind == kindSubscription && strings.EqualFold(trimmedStr(raw, "sourceType"), "local")
	isRawNode := cfg.kind == kindNode && repo.IsRawConfigManualNode(raw)

	if !isLocalSub && !isRawNode {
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

	for _, rf := range cfg.runtimeFields {
		delete(item, rf)
	}

	if cfg.kind == kindSubscription {
		if isLocalSub {
			if svcErr := validateAndPopulateLocalSubscription(item, now); svcErr != nil {
				return nil, svcErr
			}
		} else {
			item["sourceType"] = "remote"
			delete(item, "content")
			item["autoUpdate"] = resolveBoolField(raw["autoUpdate"], true, opts.strictBools)
			item["clashProxyProvider"] = resolveBoolField(raw["clashProxyProvider"], false, opts.strictBools)
			applyResourceSubscriptionProxyAndUA(item, raw, opts.canonicalProxyUA)
			if hdrs, has := raw["customHeaders"]; has || !opts.fullEditableFields {
				item["customHeaders"] = repo.SanitizeCustomHeaders(hdrs)
			}
		}
	} else {
		if isRawNode {
			if svcErr := normalizeRawConfigManualNodeFields(item); svcErr != nil {
				return nil, svcErr
			}
		} else {
			lower := strings.ToLower(rawURL)
			if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
				item["isManualNode"] = true
			}
		}
	}
	return item, nil
}

func (s *resourceService) createResource(ctx context.Context, cfg resourceConfig, body map[string]any, opts resourceMutationOpts) (map[string]any, *serviceError) {
	if opts.requireName && trimmedStr(body, "name") == "" {
		return nil, &serviceError{status: http.StatusBadRequest, code: opts.nameRequiredCode, message: opts.nameRequiredMsg}
	}
	isLocalSub := cfg.kind == kindSubscription && strings.EqualFold(trimmedStr(body, "sourceType"), "local")
	isRawNode := cfg.kind == kindNode && repo.IsRawConfigManualNode(body)
	rawURL := trimmedStr(body, "url")
	if !isLocalSub && !isRawNode {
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
	}

	peers, err := s.listPeersByKind(ctx, cfg)
	if err != nil {
		return nil, internalServiceError(err)
	}
	sortIdx := computeNewSortIndex(peers, body, opts.sortMode)
	item, svcErr := buildNewResourceItemWithOpts(cfg, body, sortIdx, nowISO(), opts)
	if svcErr != nil {
		return nil, svcErr
	}
	if err := s.deps.data.PutResource(ctx, item); err != nil {
		return nil, internalServiceError(err)
	}
	invalidateNodeCaches(ctx, s.deps.cache, s.deps.data)
	return item, nil
}

func (s *resourceService) patchResource(ctx context.Context, cfg resourceConfig, id string, body map[string]any, opts resourceMutationOpts) (map[string]any, *serviceError) {
	current, _, err := s.deps.data.GetResourceByID(ctx, id)
	if err != nil {
		return nil, internalServiceError(err)
	}
	if current == nil || !matchesResourceKind(cfg, current) {
		return nil, &serviceError{status: http.StatusNotFound, code: opts.notFoundCode, message: opts.notFoundMsg}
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
			if _, hasProvider := body["clashProxyProvider"]; hasProvider {
				next["clashProxyProvider"] = toBoolFlag(next["clashProxyProvider"])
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
			if b, ok := body["clashProxyProvider"].(bool); ok {
				next["clashProxyProvider"] = b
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

	isLocalSub := cfg.kind == kindSubscription && repo.IsLocalSubscriptionRecord(next)
	isRawNode := cfg.kind == kindNode && repo.IsRawConfigManualNode(next)
	rawURL := trimmedStr(next, "url")
	now := nowISO()
	contentChanged := cfg.kind == kindSubscription && strVal(current, "content") != strVal(next, "content")

	if !isLocalSub && !isRawNode {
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
	} else {
		next["url"] = rawURL
	}

	if _, hasTags := body["tags"]; hasTags {
		next["tags"] = repo.NormalizeTagArray(body["tags"])
	}
	urlChanged := trimmedStr(current, "url") != rawURL
	if cfg.kind == kindSubscription {
		if isLocalSub {
			if svcErr := validateAndPopulateLocalSubscription(next, now); svcErr != nil {
				return nil, svcErr
			}
		} else {
			next["sourceType"] = "remote"
			delete(next, "content")
			applyResourceSubscriptionProxyAndUA(next, body, opts.canonicalProxyUA)
			if hdrs, has := body["customHeaders"]; has {
				next["customHeaders"] = repo.SanitizeCustomHeaders(hdrs)
			}
			if urlChanged {
				next["nodeCount"] = 0
				next["userInfo"] = nil
				next["lastError"] = nil
				next["lastUpdate"] = nil
				delete(next, "lastGoodNodeCount")
				delete(next, "detectedName")
			}
		}
	} else {
		if isRawNode {
			if svcErr := normalizeRawConfigManualNodeFields(next); svcErr != nil {
				return nil, svcErr
			}
		} else {
			lower := strings.ToLower(rawURL)
			if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
				next["isManualNode"] = true
			}
		}
		if urlChanged {
			for _, rf := range cfg.runtimeFields {
				delete(next, rf)
			}
		}
	}
	next["id"] = trimmedStr(current, "id")
	next["updatedAt"] = now

	var saved map[string]any
	if opts.enableOCC && hasExpected && !force {
		updated, latest, err := s.deps.data.CompareAndSwapResource(ctx, id, expectedVer, next)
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
		if err := s.deps.data.PutResource(ctx, next); err != nil {
			return nil, internalServiceError(err)
		}
		saved = next
	}

	if cfg.kind == kindSubscription && (urlChanged || contentChanged || opts.invalidateIDOnAnySubPatch) {
		invalidateNodeCaches(ctx, s.deps.cache, s.deps.data, id)
	} else {
		invalidateNodeCaches(ctx, s.deps.cache, s.deps.data)
	}

	if opts.attachCacheMeta && cfg.kind == kindSubscription {
		saved = attachProtectiveCacheMeta(ctx, s.deps.cache, []map[string]any{saved})[0]
	}
	return saved, nil
}

func (s *resourceService) deleteResource(ctx context.Context, cfg resourceConfig, id string, opts resourceMutationOpts) ([]map[string]any, *serviceError) {
	current, _, err := s.deps.data.GetResourceByID(ctx, id)
	if err != nil {
		return nil, internalServiceError(err)
	}
	if current == nil || !matchesResourceKind(cfg, current) {
		return nil, &serviceError{status: http.StatusNotFound, code: opts.notFoundCode, message: opts.notFoundMsg}
	}
	updatedProfiles, err := s.deps.data.DeleteResourcesAndPruneProfiles(ctx, []string{id}, cfg.kind == kindSubscription)
	if err != nil && !opts.ignorePruneErr {
		return nil, internalServiceError(err)
	}
	s.syncBindings(ctx)
	invalidateNodeCaches(ctx, s.deps.cache, s.deps.data)
	return updatedProfiles, nil
}

func (s *resourceService) batchImportResources(ctx context.Context, cfg resourceConfig, rawItems []any, opts resourceMutationOpts) ([]map[string]any, *serviceError) {
	if len(rawItems) == 0 {
		return nil, &serviceError{status: http.StatusBadRequest, message: "批量导入列表不能为空"}
	}
	peers, err := s.listPeersByKind(ctx, cfg)
	if err != nil {
		return nil, internalServiceError(err)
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
			return nil, &serviceError{status: http.StatusBadRequest, message: cfg.invalidURLMsg}
		}
		item, svcErr := buildNewResourceItemWithOpts(cfg, rawMap, baseSort+i, now, opts)
		if svcErr != nil {
			return nil, svcErr
		}
		created = append(created, item)
	}
	if err := s.deps.data.PutManyResources(ctx, created); err != nil {
		return nil, internalServiceError(err)
	}
	invalidateNodeCaches(ctx, s.deps.cache, s.deps.data)
	return created, nil
}

func (s *resourceService) batchToggleResources(ctx context.Context, cfg resourceConfig, targetAll bool, idSet map[string]struct{}, enableVal bool) ([]map[string]any, *serviceError) {
	peers, err := s.listPeersByKind(ctx, cfg)
	if err != nil {
		return nil, internalServiceError(err)
	}
	changed := toggleEnabledItems(peers, targetAll, idSet, enableVal, nowISO())
	if err := s.deps.data.PutManyResources(ctx, changed); err != nil {
		return nil, internalServiceError(err)
	}
	invalidateNodeCaches(ctx, s.deps.cache, s.deps.data)
	return changed, nil
}

func (s *resourceService) batchDeleteResources(ctx context.Context, cfg resourceConfig, targetAll bool, idSet map[string]struct{}) ([]string, []map[string]any, *serviceError) {
	peers, err := s.listPeersByKind(ctx, cfg)
	if err != nil {
		return nil, nil, internalServiceError(err)
	}
	deletedIDs := make([]string, 0)
	for _, p := range peers {
		pid := trimmedStr(p, "id")
		selected := targetAll
		if !selected {
			_, selected = idSet[pid]
		}
		if selected {
			deletedIDs = append(deletedIDs, pid)
		}
	}
	updatedProfiles, err := s.deps.data.DeleteResourcesAndPruneProfiles(ctx, deletedIDs, cfg.kind == kindSubscription)
	if err != nil {
		return nil, nil, internalServiceError(err)
	}
	s.syncBindings(ctx)
	invalidateNodeCaches(ctx, s.deps.cache, s.deps.data)
	return deletedIDs, updatedProfiles, nil
}

func (s *resourceService) batchUpdateResourceTags(ctx context.Context, cfg resourceConfig, updatesRaw []any) ([]map[string]any, *serviceError) {
	peers, err := s.listPeersByKind(ctx, cfg)
	if err != nil {
		return nil, internalServiceError(err)
	}
	updated := applyBatchTagUpdates(peers, updatesRaw, nowISO())
	if err := s.deps.data.PutManyResources(ctx, updated); err != nil {
		return nil, internalServiceError(err)
	}
	invalidateNodeCaches(ctx, s.deps.cache, s.deps.data)
	return updated, nil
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

func (s *resourceService) validateExtProfileRefs(ctx context.Context, subIDs, nodeIDs []string) *serviceError {
	if len(subIDs) == 0 && len(nodeIDs) == 0 {
		return nil
	}
	allResources, err := s.deps.data.ListResources(ctx)
	if err != nil {
		return internalServiceError(err)
	}
	byID := indexByID(allResources)
	for _, sid := range subIDs {
		item := byID[sid]
		if item == nil {
			return &serviceError{status: http.StatusBadRequest, code: "subscription_id_not_found", message: fmt.Sprintf("Subscription %s not found", sid)}
		}
		if !repo.IsSubscriptionRecord(item) {
			return &serviceError{status: http.StatusBadRequest, code: "invalid_profile_reference", message: fmt.Sprintf("ID %s is not a subscription", sid)}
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

func (s *resourceService) createProfile(ctx context.Context, body map[string]any, opts profileMutationOpts) (map[string]any, *serviceError) {
	if trimmedStr(body, "name") == "" {
		return nil, &serviceError{status: http.StatusBadRequest, code: opts.nameRequiredCode, message: opts.nameRequiredMsg}
	}

	var subIDs, mnIDs []string
	if opts.extDTOInputs {
		subIDs = dedupStringSlice(toStringSlice(body["subscriptionIds"]), true)
		mnIDs = dedupStringSlice(toStringSlice(body["manualNodeIds"]), true)
		if opts.validateRefs {
			if svcErr := s.validateExtProfileRefs(ctx, subIDs, mnIDs); svcErr != nil {
				return nil, svcErr
			}
		}
	}

	allProfiles, err := s.deps.data.ListProfiles(ctx)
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
		if rawSH, has := body["selfHostedSource"]; has && rawSH != nil {
			sh, present, parseErr := protocol.ParseProfileSelfHostedSource(rawSH)
			if parseErr != nil {
				return nil, &serviceError{status: http.StatusBadRequest, code: "invalid_self_hosted_source", message: parseErr.Error()}
			}
			if present {
				next["selfHostedSource"] = sh.ToMap()
			}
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
		if exists, sErr := s.deps.data.ShareTokenExists(ctx, linkID, ""); sErr != nil {
			return nil, internalServiceError(sErr)
		} else if exists {
			errCode := "duplicate"
			if opts.invalidCustomIDCode != "" {
				errCode = opts.invalidCustomIDCode
			}
			return nil, &serviceError{status: http.StatusBadRequest, code: errCode, message: "该订阅链接标识已被分享链接占用"}
		}
	}
	if err := s.deps.data.PutProfile(ctx, next); err != nil {
		return nil, internalServiceError(err)
	}
	s.syncBindings(ctx)
	return next, nil
}

func (s *resourceService) patchProfile(ctx context.Context, id string, body map[string]any, opts profileMutationOpts) (map[string]any, *shortLinkSyncSummary, *serviceError) {
	current, found, err := s.deps.data.GetProfileByID(ctx, id)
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
			if svcErr := s.validateExtProfileRefs(ctx, checkSubs, checkNodes); svcErr != nil {
				return nil, nil, svcErr
			}
		}
		if rawSH, has := body["selfHostedSource"]; has {
			if rawSH == nil {
				delete(next, "selfHostedSource")
			} else {
				sh, present, parseErr := protocol.ParseProfileSelfHostedSource(rawSH)
				if parseErr != nil {
					return nil, nil, &serviceError{status: http.StatusBadRequest, code: "invalid_self_hosted_source", message: parseErr.Error()}
				}
				if present {
					next["selfHostedSource"] = sh.ToMap()
				} else {
					delete(next, "selfHostedSource")
				}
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

	allProfiles, err := s.deps.data.ListProfiles(ctx)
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
		if exists, sErr := s.deps.data.ShareTokenExists(ctx, linkID, ""); sErr != nil {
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
		updated, latest, err := s.deps.data.CompareAndSwapProfile(ctx, realID, expectedVer, next)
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
		if err := s.deps.data.PutProfile(ctx, next); err != nil {
			return nil, nil, internalServiceError(err)
		}
		saved = next
	}

	s.syncBindings(ctx)
	invalidateNodeCaches(ctx, s.deps.cache, s.deps.data)
	syncSummary := s.syncProfileUpdated(ctx, current, saved)
	return saved, syncSummary, nil
}

func appendProfileDeleteTokens(tokens []string, p map[string]any) []string {
	if p == nil {
		return tokens
	}
	if pid := trimmedStr(p, "id"); pid != "" {
		tokens = append(tokens, pid)
	}
	if lid := trimmedStr(p, "linkId"); lid != "" {
		tokens = append(tokens, lid)
	}
	return tokens
}

func (s *resourceService) deleteProfile(ctx context.Context, id string, opts profileMutationOpts) (string, []map[string]any, *shortLinkSyncSummary, *serviceError) {
	current, found, err := s.deps.data.GetProfileByID(ctx, id)
	if err != nil {
		return "", nil, nil, internalServiceError(err)
	}
	if !found || current == nil {
		return "", nil, nil, &serviceError{status: http.StatusNotFound, code: opts.notFoundCode, message: opts.notFoundMsg}
	}
	realID := strVal(current, "id")
	trackedLinks, _ := s.deps.data.ListProfileShortLinksByProfileIDs(ctx, []string{realID})
	tokens := appendProfileDeleteTokens(nil, current)
	updatedProfiles, err := s.deps.data.DeleteProfilesAndPruneSubRefs(ctx, []map[string]any{current}, tokens)
	if err != nil && !opts.ignorePruneErr {
		return "", nil, nil, internalServiceError(err)
	}
	s.syncBindings(ctx)
	invalidateNodeCaches(ctx, s.deps.cache, s.deps.data)
	syncSummary := s.syncProfilesDeleted(ctx, []map[string]any{current}, trackedLinks)
	return realID, updatedProfiles, syncSummary, nil
}

func (s *resourceService) batchDeleteProfiles(ctx context.Context, targetAll bool, idSet map[string]struct{}) ([]string, []map[string]any, *shortLinkSyncSummary, *serviceError) {
	all, err := s.deps.data.ListProfiles(ctx)
	if err != nil {
		return nil, nil, nil, internalServiceError(err)
	}
	toDelete := make([]map[string]any, 0)
	deletedIDs := make([]string, 0)
	pruneTokens := make([]string, 0)
	for _, p := range all {
		pid := trimmedStr(p, "id")
		_, selected := idSet[pid]
		if targetAll || selected {
			toDelete = append(toDelete, p)
			deletedIDs = append(deletedIDs, pid)
			pruneTokens = appendProfileDeleteTokens(pruneTokens, p)
		}
	}
	trackedLinks, _ := s.deps.data.ListProfileShortLinksByProfileIDs(ctx, deletedIDs)
	updatedProfiles, err := s.deps.data.DeleteProfilesAndPruneSubRefs(ctx, toDelete, pruneTokens)
	if err != nil {
		return nil, nil, nil, internalServiceError(err)
	}
	s.syncBindings(ctx)
	invalidateNodeCaches(ctx, s.deps.cache, s.deps.data)
	syncSummary := s.syncProfilesDeleted(ctx, toDelete, trackedLinks)
	return deletedIDs, updatedProfiles, syncSummary, nil
}

// =========================================================================
// Shared batch helpers
// =========================================================================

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
