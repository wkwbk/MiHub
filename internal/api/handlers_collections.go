package api

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/wkwbk/MiHub/internal/repo"
	"github.com/wkwbk/MiHub/internal/subscription"
)

const (
	maxRuleTemplateCount = 50
	maxRuleTemplateBytes = 128 * 1024
	maxIconDataURLBytes  = 200 * 1024
)

var (
	ruleTemplateSectionPattern = regexp.MustCompile(`(?i)\[(custom|proxy\s*group|rule|ruleset|proxy)\]`)
	ruleTemplateIDSanitizer    = regexp.MustCompile(`[^a-zA-Z0-9_-]`)
)

// =========================================================================
// Rule Templates: GET/POST /api/rule-templates (admin auth)
// =========================================================================

func (rt *Router) handleRuleTemplates(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		var items []map[string]any
		found, err := rt.settings.GetJSON(r.Context(), repo.SettingsKeyRuleTemplates, &items)
		if err != nil {
			rt.writeInternalFailMessage(w, "rule_templates.get", err, "读取规则模板失败")
			return
		}
		if !found || items == nil {
			items = []map[string]any{}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"success": true,
			"data":    normalizeRuleTemplateItems(items, nowISO()),
		})

	case http.MethodPost:
		body, err := readJSONWithLimit(w, r, maxNormalBodyBytes)
		if err != nil {
			writeBodyReadFail(w, err, "请求数据格式错误")
			return
		}
		var rawList []any
		if arr, ok := body["templates"].([]any); ok {
			rawList = arr
		} else if arr, ok := body["data"].([]any); ok {
			rawList = arr
		} else if body["templates"] == nil && body["data"] == nil {
			rawList = []any{}
		} else {
			writeFailMessage(w, http.StatusBadRequest, "请求数据格式错误")
			return
		}

		rawMaps := make([]map[string]any, 0, len(rawList))
		for idx, el := range rawList {
			item, ok := el.(map[string]any)
			if !ok || item == nil {
				writeFailMessage(w, http.StatusBadRequest, fmt.Sprintf("第 %d 个规则模板格式无效", idx+1))
				return
			}
			rawMaps = append(rawMaps, item)
		}
		if err := validateRuleTemplateItems(rawMaps); err != nil {
			writeFailMessage(w, http.StatusBadRequest, err.Error())
			return
		}
		normalized := normalizeRuleTemplateItems(rawMaps, nowISO())

		if err := rt.settings.PutJSON(r.Context(), repo.SettingsKeyRuleTemplates, normalized); err != nil {
			rt.writeInternalFailMessage(w, "rule_templates.save", err, "保存规则模板失败")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"success": true,
			"message": "自定义规则模板已保存",
			"data":    normalized,
		})

	default:
		writeFailMessage(w, http.StatusMethodNotAllowed, "Method Not Allowed")
	}
}

func resolveRuleTemplateType(item map[string]any, content string) (string, bool) {
	declared := strings.ToLower(trimmedStr(item, "type"))
	isIni := ruleTemplateSectionPattern.MatchString(content)
	isYaml := subscription.IsClashYamlProfileTemplate(content)

	switch declared {
	case "yaml", "clash-yaml":
		return "yaml", isYaml
	case "ini":
		if isIni {
			return "ini", true
		}
		if isYaml {
			return "yaml", true
		}
		return "ini", false
	default:
		if isIni {
			return "ini", true
		}
		if isYaml {
			return "yaml", true
		}
		return "ini", false
	}
}

func validateRuleTemplateItems(rawItems []map[string]any) error {
	if len(rawItems) > maxRuleTemplateCount {
		return fmt.Errorf("规则模板数量不能超过 %d 个", maxRuleTemplateCount)
	}
	for idx, item := range rawItems {
		if item == nil {
			return fmt.Errorf("第 %d 个规则模板格式无效", idx+1)
		}
		label := trimmedStr(item, "name")
		if label == "" {
			label = fmt.Sprintf("第 %d 个模板", idx+1)
		}
		content := strings.TrimSpace(strVal(item, "content"))
		if content == "" {
			return fmt.Errorf("规则模板「%s」内容不能为空", label)
		}
		if len(content) > maxRuleTemplateBytes {
			return fmt.Errorf("规则模板「%s」内容超过 %d KB 限制", label, maxRuleTemplateBytes/1024)
		}
		declaredType, valid := resolveRuleTemplateType(item, content)
		if !valid {
			if declaredType == "yaml" {
				return fmt.Errorf("规则模板「%s」不是有效的 Clash YAML 模板（需包含 proxy-groups 与 rules 数组）", label)
			}
			return fmt.Errorf("规则模板「%s」缺少有效的 INI 分段头（如 [custom]、[Proxy Group]、[Rule]）或 Clash YAML 结构（proxy-groups 与 rules）", label)
		}
	}
	return nil
}

func normalizeRuleTemplateItems(rawItems []map[string]any, now string) []map[string]any {
	seenIDs := make(map[string]struct{})
	normalized := make([]map[string]any, 0, len(rawItems))
	for _, item := range rawItems {
		if len(normalized) >= maxRuleTemplateCount {
			break
		}
		if item == nil {
			continue
		}
		content := strings.TrimSpace(strVal(item, "content"))
		if content == "" || len(content) > maxRuleTemplateBytes {
			continue
		}
		resolvedType, valid := resolveRuleTemplateType(item, content)
		if !valid {
			continue
		}
		rawID := ruleTemplateIDSanitizer.ReplaceAllString(trimmedStr(item, "id"), "-")
		for strings.Contains(rawID, "--") {
			rawID = strings.ReplaceAll(rawID, "--", "-")
		}
		rawID = strings.Trim(rawID, "-")
		if len(rawID) > 80 {
			rawID = strings.TrimRight(rawID[:80], "-")
		}
		if rawID == "" {
			rawID = "rule-template-" + randomHex(4)
		}
		for {
			if _, dup := seenIDs[rawID]; !dup {
				break
			}
			suffix := "-" + randomHex(2)
			base := rawID
			if len(base)+len(suffix) > 80 {
				base = strings.TrimRight(base[:80-len(suffix)], "-")
			}
			rawID = base + suffix
		}
		seenIDs[rawID] = struct{}{}

		name := trimmedStr(item, "name")
		if name == "" {
			name = "未命名规则模板"
		}
		if runes := []rune(name); len(runes) > 80 {
			name = string(runes[:80])
		}
		desc := trimmedStr(item, "description")
		if runes := []rune(desc); len(runes) > 300 {
			desc = string(runes[:300])
		}
		enabled := true
		if b, ok := item["enabled"].(bool); ok {
			enabled = b
		}
		createdAt := trimmedStr(item, "createdAt")
		if createdAt == "" {
			createdAt = now
		}
		updatedAt := trimmedStr(item, "updatedAt")
		if updatedAt == "" {
			updatedAt = now
		}
		normalized = append(normalized, map[string]any{
			"id":          rawID,
			"name":        name,
			"description": desc,
			"type":        resolvedType,
			"content":     content,
			"enabled":     enabled,
			"createdAt":   createdAt,
			"updatedAt":   updatedAt,
		})
	}
	return normalized
}

// =========================================================================
// Public Collections: /api/clients, /api/public/cores, /api/public/links
// (GET is public; POST, POST */init, DELETE require admin auth)
// =========================================================================

type publicCollectionSpec struct {
	storageKey    string
	entityLabel   string
	initMessage   string
	defaults      func() map[string]any
	normalizeItem func(item map[string]any, idx int) map[string]any
}

var (
	clientsCollectionSpec = publicCollectionSpec{
		storageKey:    repo.SettingsKeyClients,
		entityLabel:   "Client",
		initMessage:   "Clients initialized",
		defaults:      defaultPublicClientsConfig,
		normalizeItem: normalizePublicClientItem,
	}
	publicCoresCollectionSpec = publicCollectionSpec{
		storageKey:    repo.SettingsKeyPublicCores,
		entityLabel:   "Core",
		initMessage:   "Public cores initialized",
		defaults:      defaultPublicCoresConfig,
		normalizeItem: normalizePublicCoreItem,
	}
	publicLinksCollectionSpec = publicCollectionSpec{
		storageKey:    repo.SettingsKeyPublicLinks,
		entityLabel:   "Link",
		initMessage:   "Public links initialized",
		defaults:      defaultPublicLinksConfig,
		normalizeItem: normalizePublicLinkItem,
	}
)

func (rt *Router) handleClients(w http.ResponseWriter, r *http.Request) {
	rt.dispatchPublicCollection(w, r, clientsCollectionSpec)
}

func (rt *Router) handlePublicCores(w http.ResponseWriter, r *http.Request) {
	rt.dispatchPublicCollection(w, r, publicCoresCollectionSpec)
}

func (rt *Router) handlePublicLinks(w http.ResponseWriter, r *http.Request) {
	rt.dispatchPublicCollection(w, r, publicLinksCollectionSpec)
}

func (rt *Router) dispatchPublicCollection(w http.ResponseWriter, r *http.Request, spec publicCollectionSpec) {
	if r.Method == http.MethodGet {
		stored, found, err := rt.readCollectionStored(r, spec)
		if err != nil {
			writeJSON(w, http.StatusOK, map[string]any{
				"success": true,
				"data":    spec.defaults(),
			})
			return
		}
		data := spec.defaults()
		if found {
			data = normalizeCollectionValue(spec, stored)
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"success": true,
			"data":    data,
		})
		return
	}

	// Write methods require admin auth.
	authRes := authenticateRequestCached(rt.auth, r)
	if !authRes.Authenticated {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "Unauthorized"})
		return
	}

	switch r.Method {
	case http.MethodPost:
		stored, found, readErr := rt.readCollectionStored(r, spec)
		if readErr != nil {
			rt.writeInternalStandardError(w, http.StatusInternalServerError, "collections.read", readErr, "Failed to read collection", "INTERNAL_ERROR")
			return
		}
		current := spec.defaults()
		if found {
			current = normalizeCollectionValue(spec, stored)
		}
		currEnabled := true
		if b, ok := current["enabled"].(bool); ok {
			currEnabled = b
		}
		if strings.HasSuffix(strings.TrimRight(r.URL.Path, "/"), "/init") {
			def := spec.defaults()
			reset := normalizeCollectionValue(spec, map[string]any{
				"enabled": currEnabled,
				"items":   def["items"],
			})
			if err := rt.settings.PutJSON(r.Context(), spec.storageKey, reset); err != nil {
				rt.writeInternalStandardError(w, http.StatusInternalServerError, "collections.init", err, "Failed to initialize collection", "INTERNAL_ERROR")
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"success": true,
				"message": spec.initMessage,
				"data":    reset,
			})
			return
		}

		body, err := readJSONAnyWithLimit(w, r, maxLargeBodyBytes)
		if err != nil {
			writeBodyReadFail(w, err, "Invalid JSON body")
			return
		}

		currItems, _ := current["items"].([]map[string]any)
		var nextEnabled bool
		var nextRawItems []any

		switch v := body.(type) {
		case []any:
			nextEnabled = currEnabled
			nextRawItems = v
		case map[string]any:
			_, hasItems := v["items"]
			_, hasEnabled := v["enabled"]
			_, hasName := v["name"]
			if (hasItems || hasEnabled) && !hasName {
				nextEnabled = currEnabled
				if hasEnabled {
					nextEnabled = v["enabled"] != false
				}
				if arr, ok := v["items"].([]any); ok {
					nextRawItems = arr
				} else {
					nextRawItems = toAnySlice(currItems)
				}
			} else {
				if trimmedStr(v, "name") == "" {
					writeStandardError(w, http.StatusBadRequest, spec.entityLabel+" name is required", "INTERNAL_ERROR")
					return
				}
				nextEnabled = currEnabled
				copied := make([]any, 0, len(currItems)+1)
				reqID := trimmedStr(v, "id")
				matched := false
				for _, item := range currItems {
					if reqID != "" && trimmedStr(item, "id") == reqID {
						merged := cloneMap(item)
						for k, val := range v {
							merged[k] = val
						}
						copied = append(copied, merged)
						matched = true
					} else {
						copied = append(copied, item)
					}
				}
				if !matched {
					newItem := cloneMap(v)
					if reqID == "" {
						newItem["id"] = randomHex(6)
					}
					copied = append(copied, newItem)
				}
				nextRawItems = copied
			}
		default:
			writeStandardError(w, http.StatusBadRequest, "Invalid request payload", "INTERNAL_ERROR")
			return
		}

		for _, el := range nextRawItems {
			if m, ok := el.(map[string]any); ok {
				if icon := strVal(m, "icon"); strings.HasPrefix(icon, "data:") && len(icon) > maxIconDataURLBytes {
					writeStandardError(w, http.StatusBadRequest, "Icon data URL is too large (max 200KB)", "INTERNAL_ERROR")
					return
				}
			}
		}

		normalized := normalizeCollectionValue(spec, map[string]any{
			"enabled": nextEnabled,
			"items":   nextRawItems,
		})
		if err := rt.settings.PutJSON(r.Context(), spec.storageKey, normalized); err != nil {
			rt.writeInternalStandardError(w, http.StatusInternalServerError, "collections.save", err, "Failed to save collection", "INTERNAL_ERROR")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"success": true,
			"data":    normalized,
		})

	case http.MethodDelete:
		id := strings.TrimSpace(r.URL.Query().Get("id"))
		if id == "" {
			writeStandardError(w, http.StatusBadRequest, spec.entityLabel+" ID is required", "INTERNAL_ERROR")
			return
		}
		stored, found, readErr := rt.readCollectionStored(r, spec)
		if readErr != nil {
			rt.writeInternalStandardError(w, http.StatusInternalServerError, "collections.read", readErr, "Failed to read collection", "INTERNAL_ERROR")
			return
		}
		current := spec.defaults()
		if found {
			current = normalizeCollectionValue(spec, stored)
		}
		currItems, _ := current["items"].([]map[string]any)
		kept := make([]any, 0, len(currItems))
		removed := false
		for _, item := range currItems {
			if trimmedStr(item, "id") == id {
				removed = true
				continue
			}
			kept = append(kept, item)
		}
		if !removed {
			writeStandardError(w, http.StatusNotFound, spec.entityLabel+" not found", "INTERNAL_ERROR")
			return
		}
		normalized := normalizeCollectionValue(spec, map[string]any{
			"enabled": current["enabled"],
			"items":   kept,
		})
		if err := rt.settings.PutJSON(r.Context(), spec.storageKey, normalized); err != nil {
			rt.writeInternalStandardError(w, http.StatusInternalServerError, "collections.delete", err, "Failed to save collection", "INTERNAL_ERROR")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"success": true,
			"data":    normalized,
		})

	default:
		writeStandardError(w, http.StatusMethodNotAllowed, "Method Not Allowed", "INTERNAL_ERROR")
	}
}

func (rt *Router) readCollectionStored(r *http.Request, spec publicCollectionSpec) (any, bool, error) {
	var raw any
	found, err := rt.settings.GetJSON(r.Context(), spec.storageKey, &raw)
	if err != nil || !found {
		return nil, found, err
	}
	if _, ok := raw.(map[string]any); ok {
		return raw, true, nil
	}
	if arr, ok := raw.([]any); ok && spec.storageKey == repo.SettingsKeyClients {
		return map[string]any{
			"enabled": true,
			"items":   arr,
		}, true, nil
	}
	return nil, false, nil
}

func toAnySlice(items []map[string]any) []any {
	out := make([]any, 0, len(items))
	for _, it := range items {
		out = append(out, it)
	}
	return out
}

func normalizeCollectionValue(spec publicCollectionSpec, raw any) map[string]any {
	m, ok := raw.(map[string]any)
	if !ok {
		return spec.defaults()
	}
	enabled := true
	if b, ok := m["enabled"].(bool); ok {
		enabled = b
	}
	rawItems, hasArray := m["items"].([]any)
	if !hasArray {
		if typed, ok := m["items"].([]map[string]any); ok {
			out := make([]map[string]any, 0, len(typed))
			for idx, el := range typed {
				if trimmedStr(el, "name") == "" {
					continue
				}
				out = append(out, spec.normalizeItem(el, idx))
			}
			return map[string]any{"enabled": enabled, "items": out}
		}
		def := spec.defaults()
		def["enabled"] = enabled
		return def
	}
	items := make([]map[string]any, 0, len(rawItems))
	for idx, el := range rawItems {
		elMap, ok := el.(map[string]any)
		if !ok || trimmedStr(elMap, "name") == "" {
			continue
		}
		items = append(items, spec.normalizeItem(elMap, idx))
	}
	return map[string]any{
		"enabled": enabled,
		"items":   items,
	}
}

func normalizePublicClientItem(item map[string]any, idx int) map[string]any {
	id := trimmedStr(item, "id")
	if id == "" {
		id = fmt.Sprintf("client-%d", idx+1)
	}
	var repoVal any = nil
	if s := trimmedStr(item, "repo"); s != "" {
		repoVal = s
	}
	var verVal any = nil
	if s, ok := item["version"].(string); ok && s != "" {
		verVal = s
	}
	platforms := make([]string, 0)
	switch p := item["platforms"].(type) {
	case []string:
		platforms = append(platforms, p...)
	case []any:
		for _, el := range p {
			if s := strings.TrimSpace(fmt.Sprint(el)); el != nil && s != "" {
				platforms = append(platforms, s)
			}
		}
	}
	enabled := true
	if b, ok := item["enabled"].(bool); ok {
		enabled = b
	}
	return map[string]any{
		"id":          id,
		"name":        trimmedStr(item, "name"),
		"icon":        trimmedStr(item, "icon"),
		"description": trimmedStr(item, "description"),
		"platforms":   platforms,
		"url":         trimmedStr(item, "url"),
		"repo":        repoVal,
		"version":     verVal,
		"enabled":     enabled,
	}
}

func normalizePublicCoreItem(item map[string]any, idx int) map[string]any {
	id := trimmedStr(item, "id")
	if id == "" {
		id = fmt.Sprintf("core-%d", idx+1)
	}
	cat := trimmedStr(item, "category")
	if cat == "" {
		cat = "other"
	}
	enabled := true
	if b, ok := item["enabled"].(bool); ok {
		enabled = b
	}
	return map[string]any{
		"id":          id,
		"name":        trimmedStr(item, "name"),
		"category":    cat,
		"tags":        repo.NormalizeTagArray(item["tags"]),
		"description": trimmedStr(item, "description"),
		"url":         trimmedStr(item, "url"),
		"icon":        trimmedStr(item, "icon"),
		"enabled":     enabled,
	}
}

func normalizePublicLinkItem(item map[string]any, idx int) map[string]any {
	id := trimmedStr(item, "id")
	if id == "" {
		id = fmt.Sprintf("link-%d", idx+1)
	}
	cat := trimmedStr(item, "category")
	if cat == "" {
		cat = "other"
	}
	enabled := true
	if b, ok := item["enabled"].(bool); ok {
		enabled = b
	}
	return map[string]any{
		"id":          id,
		"name":        trimmedStr(item, "name"),
		"category":    cat,
		"description": trimmedStr(item, "description"),
		"url":         trimmedStr(item, "url"),
		"icon":        trimmedStr(item, "icon"),
		"enabled":     enabled,
	}
}

func defaultPublicClientsConfig() map[string]any {
	return map[string]any{
		"enabled": true,
		"items": []map[string]any{
			{"id": "clash-verge-rev", "name": "Clash Verge Rev", "icon": "/icons/clients/clash-verge-rev.webp", "description": "现代化的 Clash 客户端，界面美观，功能强大，支持多平台。", "platforms": []string{"windows", "macos", "linux"}, "url": "https://github.com/clash-verge-rev/clash-verge-rev/releases", "repo": "clash-verge-rev/clash-verge-rev", "version": nil, "enabled": true},
			{"id": "clash-party", "name": "Clash-Party", "icon": "/icons/clients/clash-party.webp", "description": "基于 Electron 的 Mihomo 图形客户端，专注于简单易用的体验。", "platforms": []string{"windows", "macos", "linux"}, "url": "https://github.com/mihomo-party-org/clash-party/releases", "repo": "mihomo-party-org/clash-party", "version": nil, "enabled": true},
			{"id": "v2rayn", "name": "v2rayN", "icon": "/icons/clients/v2rayn.webp", "description": "Windows 平台最流行的 V2Ray/Xray 客户端，功能强大且易于使用。", "platforms": []string{"windows", "linux"}, "url": "https://github.com/2dust/v2rayN/releases", "repo": "2dust/v2rayN", "version": nil, "enabled": true},
			{"id": "v2rayng", "name": "v2rayNG", "icon": "/icons/clients/v2rayng.webp", "description": "Android 平台上最流行的通用代理工具，支持多种协议。", "platforms": []string{"android"}, "url": "https://github.com/2dust/v2rayNG/releases", "repo": "2dust/v2rayNG", "version": nil, "enabled": true},
			{"id": "shadowrocket", "name": "Shadowrocket", "icon": "/icons/clients/shadowrocket.webp", "description": "iOS 平台功能强大的网络工具，需使用非中国区 Apple ID 下载。", "platforms": []string{"ios"}, "url": "https://apps.apple.com/us/app/shadowrocket/id932747118", "repo": nil, "version": nil, "enabled": true},
			{"id": "hiddify", "name": "Hiddify", "icon": "/icons/clients/hiddify.webp", "description": "新一代通用客户端，支持 Sing-box 核心，全平台兼容。", "platforms": []string{"windows", "macos", "linux", "android", "ios"}, "url": "https://github.com/hiddify/hiddify-next/releases", "repo": "hiddify/hiddify-next", "version": nil, "enabled": true},
			{"id": "sing-box", "name": "sing-box", "icon": "/icons/clients/singbox.webp", "description": "sing-box 官方全平台图形客户端（SFA / SFI / SFM / SFL），与内核同仓发布。", "platforms": []string{"windows", "macos", "linux", "android", "ios"}, "url": "https://github.com/SagerNet/sing-box/releases", "repo": "SagerNet/sing-box", "version": nil, "enabled": true},
			{"id": "nekobox", "name": "NekoBox", "icon": "/icons/clients/nekobox.webp", "description": "功能丰富的全能代理客户端，支持 Sing-box 和 Xray 核心。", "platforms": []string{"android", "windows"}, "url": "https://github.com/MatsuriDayo/NekoBoxForAndroid/releases", "repo": "MatsuriDayo/NekoBoxForAndroid", "version": nil, "enabled": true},
			{"id": "stash", "name": "Stash", "icon": "/icons/clients/stash.webp", "description": "iOS 平台上强大的基于规则的代理实用工具，支持多种协议。", "platforms": []string{"ios", "macos"}, "url": "https://apps.apple.com/us/app/stash-rule-based-proxy/id1596063349", "repo": nil, "version": nil, "enabled": true},
			{"id": "loon", "name": "Loon", "icon": "/icons/clients/loon.webp", "description": "iOS 平台功能强大的网络工具，界面简洁优雅，支持插件扩展。", "platforms": []string{"ios", "macos"}, "url": "https://apps.apple.com/us/app/loon/id1373567447", "repo": nil, "version": nil, "enabled": true},
			{"id": "egern", "name": "Egern", "icon": "/icons/clients/egern.webp", "description": "iOS 平台的规则代理客户端，支持通过订阅链接快速导入配置。", "platforms": []string{"ios"}, "url": "https://apps.apple.com/us/app/egern/id1616105820", "repo": nil, "version": nil, "enabled": true},
			{"id": "surge", "name": "Surge", "icon": "/icons/clients/surge.webp", "description": "iOS/macOS 平台的高级网络工具，拥有强大的性能和丰富的功能。", "platforms": []string{"ios", "macos"}, "url": "https://apps.apple.com/us/app/surge-6/id1442620678", "repo": nil, "version": nil, "enabled": true},
			{"id": "flclash", "name": "FlClash", "icon": "/icons/clients/flclash.webp", "description": "基于 Flutter 开发的多平台 Clash 客户端，界面美观流畅。", "platforms": []string{"windows", "linux", "android"}, "url": "https://github.com/chen08209/FlClash/releases", "repo": "chen08209/FlClash", "version": nil, "enabled": true},
			{"id": "clashmi", "name": "ClashMI", "icon": "/icons/clients/clashmi.webp", "description": "基于 Mihomo 内核的多平台客户端，简单易用，支持全平台。", "platforms": []string{"windows", "macos", "linux", "android", "ios"}, "url": "https://github.com/KaringX/clashmi/releases", "repo": "KaringX/clashmi", "version": nil, "enabled": true},
			{"id": "flyclash", "name": "FlyClash", "icon": "/icons/clients/flyclash.webp", "description": "基于 ClashMeta 内核的轻量级客户端，专注于速度和稳定性。", "platforms": []string{"windows", "android"}, "url": "https://github.com/GtxFury/FlyClash/releases", "repo": "GtxFury/FlyClash", "version": nil, "enabled": true},
			{"id": "karing", "name": "Karing", "icon": "/icons/clients/karing.webp", "description": "简单的兼容 Clash/V2ray/Sing-box 的全平台客户端。", "platforms": []string{"windows", "macos", "linux", "android", "ios"}, "url": "https://github.com/KaringX/karing/releases", "repo": "KaringX/karing", "version": nil, "enabled": true},
			{"id": "quantumultx", "name": "Quantumult X", "icon": "/icons/clients/quantumultx.webp", "description": "iOS 平台功能强大的网络工具，界面精美，支持脚本。", "platforms": []string{"ios"}, "url": "https://apps.apple.com/us/app/quantumult-x/id1443988620", "repo": nil, "version": nil, "enabled": true},
			{"id": "clashbox", "name": "ClashBox", "icon": "/icons/clients/clashbox.webp", "description": "HarmonyOS NEXT 平台的原生 Clash 客户端，界面美观，性能强大。", "platforms": []string{"HarmonyOS"}, "url": "https://github.com/xiaobaigroup/ClashBox/releases", "repo": "xiaobaigroup/ClashBox", "version": nil, "enabled": true},
		},
	}
}

func defaultPublicCoresConfig() map[string]any {
	return map[string]any{
		"enabled": true,
		"items": []map[string]any{
			{"id": "xray-core", "name": "Xray-core", "category": "multipurpose", "tags": []string{"VLESS", "REALITY", "XTLS Vision", "VMess"}, "description": "XTLS 官方开源的超强网络代理内核，原生支持 VLESS、REALITY、XTLS Vision 与多种传输协议。", "url": "https://github.com/XTLS/Xray-core/releases", "icon": "/icons/cores/xray-core.webp", "enabled": true},
			{"id": "sing-box", "name": "sing-box", "category": "multipurpose", "tags": []string{"通用平台", "TUN", "Hysteria2", "VLESS"}, "description": "新一代通用代理内核平台，性能卓越、架构现代，支持全主流协议与透明代理/TUN 模式。", "url": "https://github.com/SagerNet/sing-box/releases", "icon": "/icons/cores/sing-box.svg", "enabled": true},
			{"id": "mihomo", "name": "Mihomo (Clash.Meta)", "category": "rule", "tags": []string{"Clash.Meta", "规则分流", "TUN", "GeoSite"}, "description": "开源活跃的 Clash.Meta 核心（现名 Mihomo），提供强大的规则分流引擎与丰富的现代协议支持。", "url": "https://github.com/MetaCubeX/mihomo/releases", "icon": "/icons/cores/mihomo.webp", "enabled": true},
			{"id": "hysteria-2", "name": "Hysteria 2", "category": "transport", "tags": []string{"QUIC", "UDP 加速", "Brutal 拥塞控制"}, "description": "基于 QUIC 协议的高性能抗丢包代理内核，在弱网与高丢包环境下仍能保持极佳吞吐表现。", "url": "https://github.com/apernet/hysteria/releases", "icon": "/icons/cores/hysteria.svg", "enabled": true},
			{"id": "v2ray-core", "name": "V2Ray-core (v2fly)", "category": "multipurpose", "tags": []string{"VMess", "VLESS", "Trojan", "Shadowsocks"}, "description": "V2Fly 社区维护的经典模块化代理内核，生态成熟稳定，支持多种入站与出站传输协议。", "url": "https://github.com/v2fly/v2ray-core/releases", "icon": "/icons/cores/v2ray-core.webp", "enabled": true},
			{"id": "naiveproxy", "name": "NaiveProxy", "category": "transport", "tags": []string{"Chrome 网络栈", "HTTP/2", "QUIC", "抗审查"}, "description": "基于 Chromium 网络栈构建的高隐蔽性代理内核，具备与真实浏览器一致的 TLS 指纹与流量特征。", "url": "https://github.com/klzgrad/naiveproxy/releases", "icon": "/icons/cores/naiveproxy.webp", "enabled": true},
			{"id": "tuic", "name": "TUIC", "category": "transport", "tags": []string{"QUIC", "0-RTT", "UDP 中继"}, "description": "基于 QUIC 的轻量级低延迟代理内核，支持 0-RTT 握手与原生 UDP 无状态转发。", "url": "https://github.com/EAimTY/tuic/releases", "icon": "/icons/cores/tuic.webp", "enabled": true},
			{"id": "shadowtls", "name": "ShadowTLS", "category": "transport", "tags": []string{"TLS 握手伪装", "Shadowsocks", "无特征"}, "description": "通过借用真实可信域名完成 TLS 握手的轻量级传输包装内核，有效提升基础代理协议的隐蔽性。", "url": "https://github.com/ihciah/shadow-tls/releases", "icon": "/icons/cores/shadowtls.webp", "enabled": true},
		},
	}
}

func defaultPublicLinksConfig() map[string]any {
	return map[string]any{
		"enabled": true,
		"items": []map[string]any{
			{"id": "fast-com", "name": "FAST", "category": "speedtest", "description": "Netflix 提供的极简在线宽带测速服务，快速检测当前网络下载与上传带宽。", "url": "https://fast.com/", "icon": "/icons/links/fast-com.webp", "enabled": true},
			{"id": "speedtest-cn", "name": "测速网", "category": "speedtest", "description": "专业网络测速站点，提供宽带测速、Wi-Fi 测速、5G 测速与网络质量评估。", "url": "https://www.speedtest.cn/", "icon": "/icons/links/speedtest-cn.webp", "enabled": true},
			{"id": "cloudflare-speed", "name": "CF测速", "category": "speedtest", "description": "Cloudflare 官方网络测速面板，提供详尽的下载/上传速率、延迟与抖动分析。", "url": "https://speed.cloudflare.com/", "icon": "/icons/links/cloudflare-speed.webp", "enabled": true},
			{"id": "speedtest-net", "name": "Speedtest", "category": "speedtest", "description": "Ookla 全球知名网络带宽、延迟与抖动测试工具，支持全球海量测速节点。", "url": "https://www.speedtest.net/", "icon": "/icons/links/speedtest-net.webp", "enabled": true},
			{"id": "google-fiber-speedtest", "name": "Google Fiber", "category": "speedtest", "description": "Google Fiber 官方光纤宽带测速工具，界面清爽，适合测试国际带宽吞吐。", "url": "https://gfiber.com/speedtest/", "icon": "/icons/links/google-fiber-speedtest.webp", "enabled": true},
			{"id": "ustc-speedtest", "name": "中科大测速网站", "category": "speedtest", "description": "中国科学技术大学网络测速站点，支持 IPv4 / IPv6 国内与教育网带宽测速。", "url": "https://test.ustc.edu.cn/", "icon": "/icons/links/ustc-speedtest.webp", "enabled": true},
			{"id": "openspeedtest-com", "name": "OpenSpeedTest", "category": "speedtest", "description": "基于纯 HTML5 的跨平台开源网络测速工具，无需额外插件即可精确测量带宽。", "url": "https://openspeedtest.com/", "icon": "/icons/links/openspeedtest-com.webp", "enabled": true},
			{"id": "ip-sb", "name": "IP.SB", "category": "ip", "description": "简洁快速的公网 IPv4 / IPv6 地址、ASN 自治系统号与地理位置查询工具。", "url": "https://ip.sb/", "icon": "/icons/links/ip-sb.webp", "enabled": true},
			{"id": "ping0-cc", "name": "PING0", "category": "ip", "description": "专业的 IP 纯净度、风控风险值、原生/广播属性与家宽/机房类型检测工具。", "url": "https://ping0.cc/", "icon": "/icons/links/ping0-cc.webp", "enabled": true},
			{"id": "itdog-cn", "name": "ITDOG", "category": "ip", "description": "全国及海外多节点 Ping、Tcping、网站测速、路由追踪与 DNS 解析检测平台。", "url": "https://www.itdog.cn/", "icon": "/icons/links/itdog-cn.webp", "enabled": true},
			{"id": "sukka-ip", "name": "Sukka", "category": "ip", "description": "多源国内外分流出口 IP 查询面板，直观检验代理规则分流与各大站点连通性。", "url": "https://ip.skk.moe/", "icon": "/icons/links/sukka-ip.webp", "enabled": true},
			{"id": "ipcheck-ing", "name": "IPCheck.ing", "category": "ip", "description": "开源全能的 IP 信息、WebRTC 泄漏、DNS 泄漏与全球站点连通性检测工具。", "url": "https://ipcheck.ing/#/", "icon": "/icons/links/ipcheck-ing.webp", "enabled": true},
			{"id": "net-coffee", "name": "Net.Coffee", "category": "ip", "description": "多维度 IP 归属地、ASN 路由信息与网络环境检测工具。", "url": "https://ip.net.coffee/", "icon": "/icons/links/net-coffee.svg", "enabled": true},
			{"id": "who-1ms-dog", "name": "你是谁", "category": "ip", "description": "全方位检测当前 IP 伪装度、DNS 泄漏、WebRTC 状态与浏览器指纹特征。", "url": "https://who.1ms.dog/zh-cn/", "icon": "/icons/links/who-1ms-dog.webp", "enabled": true},
			{"id": "dmit-io", "name": "DMIT", "category": "provider", "description": "提供香港、东京、洛杉矶等机房高品质 CN2 GIA 与大带宽线路云服务器。", "url": "https://www.dmit.io/", "icon": "/icons/links/dmit-io.webp", "enabled": true},
			{"id": "bandwagonhost", "name": "Bandwagon", "category": "provider", "description": "搬瓦工 VPS，老牌稳定云服务器厂商，提供多机房切换与优质国际精品线路。", "url": "https://bandwagonhost.com/", "icon": "/icons/links/bandwagonhost.webp", "enabled": true},
			{"id": "racknerd-com", "name": "RackNerd", "category": "provider", "description": "高性价比美国多机房 KVM VPS、独立服务器与托管服务提供商。", "url": "https://www.racknerd.com/", "icon": "/icons/links/racknerd-com.webp", "enabled": true},
			{"id": "v-ps", "name": "V.PS", "category": "provider", "description": "xTom 旗下云服务器品牌，覆盖东京、大阪、香港、法兰克福等多地区优化线路。", "url": "https://v.ps/", "icon": "/icons/links/v-ps.webp", "enabled": true},
			{"id": "evoxt-com", "name": "Evoxt", "category": "provider", "description": "提供高频 CPU 与多机房优质线路的云服务器提供商，支持按月灵活部署。", "url": "https://evoxt.com/", "icon": "/icons/links/evoxt-com.webp", "enabled": true},
			{"id": "cloudcone-com", "name": "CloudCone", "category": "provider", "description": "提供美国洛杉矶机房按小时计费云服务器、VPS 与独立服务器。", "url": "https://cloudcone.com/", "icon": "/icons/links/cloudcone-com.webp", "enabled": true},
			{"id": "vultr-com", "name": "Vultr", "category": "provider", "description": "全球数十个数据中心按小时计费云服务器提供商，支持快速部署与弹性扩展。", "url": "https://my.vultr.com/", "icon": "/icons/links/vultr-com.webp", "enabled": true},
			{"id": "aws-cloud", "name": "AWS", "category": "provider", "description": "Amazon Web Services 亚马逊云科技，提供 EC2 与 Lightsail 全球云计算服务。", "url": "https://aws.amazon.com/", "icon": "/icons/links/aws-cloud.webp", "enabled": true},
			{"id": "google-cloud", "name": "谷歌云", "category": "provider", "description": "Google Cloud Platform (GCP) 全球云计算平台，提供高品质全球骨干网实例。", "url": "https://console.cloud.google.com/", "icon": "/icons/links/google-cloud.webp", "enabled": true},
			{"id": "oracle-cloud", "name": "甲骨文云", "category": "provider", "description": "Oracle Cloud Infrastructure (OCI)，提供全球多区域云主机与免费套餐实例。", "url": "https://cloud.oracle.com/", "icon": "/icons/links/oracle-cloud.webp", "enabled": true},
			{"id": "azure-cloud", "name": "微软云", "category": "provider", "description": "Microsoft Azure 全球云计算与虚拟机服务平台，覆盖亚太、欧美等丰富区域。", "url": "https://portal.azure.com/", "icon": "/icons/links/azure-cloud.webp", "enabled": true},
		},
	}
}
