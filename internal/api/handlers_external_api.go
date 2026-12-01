package api

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/wkwbk/MiHub/internal/core"
	"github.com/wkwbk/MiHub/internal/repo"
	"github.com/wkwbk/MiHub/internal/subscription"
)

func (rt *Router) handleExternalAPI(w http.ResponseWriter, r *http.Request) {
	settingsMain, _, err := rt.settings.GetMap(r.Context(), repo.SettingsKeyMain)
	if err != nil {
		writeExtError(w, http.StatusInternalServerError, "internal_error", err.Error(), nil)
		return
	}
	extCfg, _ := settingsMain["externalApi"].(map[string]any)
	if extCfg == nil || !toBoolFlag(extCfg["enabled"]) {
		writeExtError(w, http.StatusForbidden, "forbidden", "External API is disabled", nil)
		return
	}

	authHdr := strings.TrimSpace(r.Header.Get("Authorization"))
	candidate := ""
	if len(authHdr) > 7 && strings.EqualFold(authHdr[:7], "Bearer ") {
		candidate = strings.TrimSpace(authHdr[7:])
	}
	if candidate == "" || !verifyExternalBearerToken(extCfg["tokens"], candidate) {
		writeExtError(w, http.StatusUnauthorized, "unauthorized", "Invalid or missing bearer token", nil)
		return
	}

	subPath := strings.TrimPrefix(r.URL.Path, "/api/ext/v1")
	subPath = strings.TrimRight(subPath, "/")
	if subPath == "" {
		subPath = "/"
	}
	segs := splitDecodedSegments(subPath)

	switch {
	case len(segs) == 1 && segs[0] == "subscriptions":
		switch r.Method {
		case http.MethodGet:
			rt.extListSubscriptions(w, r)
		case http.MethodPost:
			rt.extCreateSubscription(w, r)
		default:
			writeExtError(w, http.StatusMethodNotAllowed, "method_not_allowed", "Method Not Allowed", nil)
		}
	case len(segs) == 2 && segs[0] == "subscriptions" && segs[1] == "validate":
		if r.Method != http.MethodPost {
			writeExtError(w, http.StatusMethodNotAllowed, "method_not_allowed", "Method Not Allowed", nil)
			return
		}
		rt.extValidateSubscription(w, r, settingsMain)
	case len(segs) == 2 && segs[0] == "subscriptions" && segs[1] == "batch-refresh":
		if r.Method != http.MethodPost {
			writeExtError(w, http.StatusMethodNotAllowed, "method_not_allowed", "Method Not Allowed", nil)
			return
		}
		rt.extBatchRefreshSubscriptions(w, r, settingsMain)
	case len(segs) == 3 && segs[0] == "subscriptions" && segs[2] == "refresh":
		if r.Method != http.MethodPost {
			writeExtError(w, http.StatusMethodNotAllowed, "method_not_allowed", "Method Not Allowed", nil)
			return
		}
		rt.extRefreshOneSubscription(w, r, segs[1], settingsMain)
	case len(segs) == 2 && segs[0] == "subscriptions":
		id := segs[1]
		switch r.Method {
		case http.MethodGet:
			rt.extGetSubscription(w, r, id)
		case http.MethodPatch:
			rt.extPatchSubscription(w, r, id)
		case http.MethodDelete:
			rt.extDeleteSubscription(w, r, id)
		default:
			writeExtError(w, http.StatusMethodNotAllowed, "method_not_allowed", "Method Not Allowed", nil)
		}

	case len(segs) == 1 && segs[0] == "manual-nodes":
		switch r.Method {
		case http.MethodGet:
			rt.extListManualNodes(w, r)
		case http.MethodPost:
			rt.extCreateManualNode(w, r)
		default:
			writeExtError(w, http.StatusMethodNotAllowed, "method_not_allowed", "Method Not Allowed", nil)
		}
	case len(segs) == 2 && segs[0] == "manual-nodes" && segs[1] == "validate":
		if r.Method != http.MethodPost {
			writeExtError(w, http.StatusMethodNotAllowed, "method_not_allowed", "Method Not Allowed", nil)
			return
		}
		rt.extValidateManualNode(w, r)
	case len(segs) == 2 && segs[0] == "manual-nodes":
		id := segs[1]
		switch r.Method {
		case http.MethodGet:
			rt.extGetManualNode(w, r, id)
		case http.MethodPatch:
			rt.extPatchManualNode(w, r, id)
		case http.MethodDelete:
			rt.extDeleteManualNode(w, r, id)
		default:
			writeExtError(w, http.StatusMethodNotAllowed, "method_not_allowed", "Method Not Allowed", nil)
		}

	case len(segs) == 1 && segs[0] == "profiles":
		switch r.Method {
		case http.MethodGet:
			rt.extListProfiles(w, r)
		case http.MethodPost:
			rt.extCreateProfile(w, r)
		default:
			writeExtError(w, http.StatusMethodNotAllowed, "method_not_allowed", "Method Not Allowed", nil)
		}
	case len(segs) == 3 && segs[0] == "profiles" && segs[2] == "preview":
		if r.Method != http.MethodPost {
			writeExtError(w, http.StatusMethodNotAllowed, "method_not_allowed", "Method Not Allowed", nil)
			return
		}
		rt.extPreviewProfile(w, r, segs[1])
	case len(segs) == 3 && segs[0] == "profiles" && segs[2] == "refresh":
		if r.Method != http.MethodPost {
			writeExtError(w, http.StatusMethodNotAllowed, "method_not_allowed", "Method Not Allowed", nil)
			return
		}
		rt.extRefreshProfile(w, r, segs[1], settingsMain)
	case len(segs) == 3 && segs[0] == "profiles" && segs[2] == "subscriptions":
		switch r.Method {
		case http.MethodPost:
			rt.extProfileModifyRefs(w, r, segs[1], "subscriptions", "subscriptionIds", true)
		case http.MethodDelete:
			rt.extProfileModifyRefs(w, r, segs[1], "subscriptions", "subscriptionIds", false)
		default:
			writeExtError(w, http.StatusMethodNotAllowed, "method_not_allowed", "Method Not Allowed", nil)
		}
	case len(segs) == 3 && segs[0] == "profiles" && segs[2] == "manual-nodes":
		switch r.Method {
		case http.MethodPost:
			rt.extProfileModifyRefs(w, r, segs[1], "manualNodes", "manualNodeIds", true)
		case http.MethodDelete:
			rt.extProfileModifyRefs(w, r, segs[1], "manualNodes", "manualNodeIds", false)
		default:
			writeExtError(w, http.StatusMethodNotAllowed, "method_not_allowed", "Method Not Allowed", nil)
		}
	case len(segs) == 2 && segs[0] == "profiles":
		id := segs[1]
		switch r.Method {
		case http.MethodGet:
			rt.extGetProfile(w, r, id)
		case http.MethodPatch:
			rt.extPatchProfile(w, r, id)
		case http.MethodDelete:
			rt.extDeleteProfile(w, r, id)
		default:
			writeExtError(w, http.StatusMethodNotAllowed, "method_not_allowed", "Method Not Allowed", nil)
		}

	default:
		writeExtError(w, http.StatusNotFound, "not_found", "Not Found", nil)
	}
}

func verifyExternalBearerToken(tokensRaw any, candidate string) bool {
	tokens, ok := tokensRaw.([]any)
	if !ok || len(tokens) == 0 {
		return false
	}
	candSum := sha256.Sum256([]byte(candidate))
	matched := false
	for _, entry := range tokens {
		m, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		tok := strings.TrimSpace(strVal(m, "token"))
		if tok == "" {
			continue
		}
		tokSum := sha256.Sum256([]byte(tok))
		if subtle.ConstantTimeCompare(candSum[:], tokSum[:]) == 1 {
			matched = true
		}
	}
	return matched
}

func splitDecodedSegments(p string) []string {
	trimmed := strings.Trim(p, "/")
	if trimmed == "" {
		return nil
	}
	parts := strings.Split(trimmed, "/")
	out := make([]string, 0, len(parts))
	for _, seg := range parts {
		if dec, err := url.PathUnescape(seg); err == nil {
			out = append(out, dec)
		} else {
			out = append(out, seg)
		}
	}
	return out
}

func writeExtSuccess(w http.ResponseWriter, status int, data any, meta map[string]any) {
	payload := map[string]any{
		"success": true,
		"data":    data,
	}
	if meta != nil {
		payload["meta"] = meta
	}
	writeJSON(w, status, payload)
}

func writeExtError(w http.ResponseWriter, status int, code, msg string, details any) {
	errObj := map[string]any{
		"code":    code,
		"message": msg,
	}
	if details != nil {
		errObj["details"] = details
	}
	writeJSON(w, status, map[string]any{
		"success": false,
		"error":   errObj,
	})
}

func readExtJSONBody(w http.ResponseWriter, r *http.Request) (map[string]any, bool) {
	reader := http.MaxBytesReader(w, r.Body, maxNormalBodyBytes)
	defer reader.Close()
	raw, err := io.ReadAll(reader)
	if err != nil {
		if strings.Contains(err.Error(), "too large") {
			writeExtError(w, http.StatusRequestEntityTooLarge, "REQUEST_BODY_TOO_LARGE", fmt.Sprintf("Request JSON body too large (max %d bytes)", maxNormalBodyBytes), nil)
			return nil, false
		}
		writeExtError(w, http.StatusBadRequest, "invalid_json", err.Error(), nil)
		return nil, false
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return map[string]any{}, true
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil || out == nil {
		writeExtError(w, http.StatusBadRequest, "invalid_json", "Invalid JSON body", nil)
		return nil, false
	}
	return out, true
}

func parseExtPagination(r *http.Request) (page, pageSize int, ok bool) {
	q := r.URL.Query()
	page = 1
	pageSize = 50
	if raw := strings.TrimSpace(q.Get("page")); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 1 {
			return 0, 0, false
		}
		page = v
	}
	if raw := strings.TrimSpace(q.Get("pageSize")); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 1 || v > 200 {
			return 0, 0, false
		}
		pageSize = v
	}
	return page, pageSize, true
}

func paginateSlice[T any](items []T, page, pageSize int) ([]T, map[string]any) {
	total := len(items)
	start := (page - 1) * pageSize
	if start >= total {
		return []T{}, map[string]any{
			"page":      page,
			"pageSize":  pageSize,
			"total":     total,
			"requestId": "req_" + randomHex(6),
		}
	}
	end := start + pageSize
	if end > total {
		end = total
	}
	return items[start:end], map[string]any{
		"page":      page,
		"pageSize":  pageSize,
		"total":     total,
		"requestId": "req_" + randomHex(6),
	}
}

func toExtSubscriptionDTO(item map[string]any) map[string]any {
	ua := strVal(item, "userAgent")
	if ua == "" {
		ua = strVal(item, "customUserAgent")
	}
	proxy := strVal(item, "proxy")
	if proxy == "" {
		proxy = strVal(item, "fetchProxy")
	}
	nc, _ := repo.ToInt64(item["nodeCount"])
	si, _ := repo.ToFloat64(item["sortIndex"])
	enabled := true
	if b, ok := item["enabled"].(bool); ok {
		enabled = b
	}
	autoUpd := true
	if b, ok := item["autoUpdate"].(bool); ok {
		autoUpd = b
	}
	return map[string]any{
		"id":            strVal(item, "id"),
		"type":          "subscription",
		"name":          strVal(item, "name"),
		"url":           strVal(item, "url"),
		"enabled":       enabled,
		"autoUpdate":    autoUpd,
		"tags":          repo.NormalizeTagArray(item["tags"]),
		"userAgent":     ua,
		"customHeaders": repo.SanitizeCustomHeaders(item["customHeaders"]),
		"proxy":         proxy,
		"nodeCount":     nc,
		"userInfo":      item["userInfo"],
		"lastError":     strVal(item, "lastError"),
		"lastUpdate":    item["lastUpdate"],
		"sortIndex":     si,
		"createdAt":     item["createdAt"],
		"updatedAt":     item["updatedAt"],
	}
}

func detectExtNodeProtocol(rawURL string) string {
	ir := core.ParseURLToNodeIRRaw(rawURL)
	if ir == nil || ir.Protocol == "" || ir.Protocol == "unknown" {
		return ""
	}
	return strings.ToLower(ir.Protocol)
}

func toExtManualNodeDTO(item map[string]any) map[string]any {
	rawURL := strVal(item, "url")
	si, _ := repo.ToFloat64(item["sortIndex"])
	enabled := true
	if b, ok := item["enabled"].(bool); ok {
		enabled = b
	}
	remarks := strVal(item, "remarks")
	if remarks == "" {
		remarks = strVal(item, "remark")
	}
	return map[string]any{
		"id":        strVal(item, "id"),
		"type":      "manual_node",
		"name":      strVal(item, "name"),
		"url":       rawURL,
		"protocol":  detectExtNodeProtocol(rawURL),
		"enabled":   enabled,
		"tags":      repo.NormalizeTagArray(item["tags"]),
		"remarks":   remarks,
		"sortIndex": si,
		"createdAt": item["createdAt"],
		"updatedAt": item["updatedAt"],
	}
}

func toExtProfileDTO(item map[string]any) map[string]any {
	si, _ := repo.ToFloat64(item["sortIndex"])
	enabled := true
	if b, ok := item["enabled"].(bool); ok {
		enabled = b
	}
	target := strVal(item, "target")
	if target == "" {
		target = "clash"
	}
	desc := strVal(item, "description")
	if desc == "" {
		desc = strVal(item, "desc")
	}
	subIDs := extractProfileSubIDs(item["subscriptions"])
	mnIDs := toStringSlice(item["manualNodes"])
	if mnIDs == nil {
		mnIDs = []string{}
	}
	return map[string]any{
		"id":              strVal(item, "id"),
		"name":            strVal(item, "name"),
		"description":     desc,
		"tags":            repo.NormalizeTagArray(item["tags"]),
		"enabled":         enabled,
		"isPublic":        toBoolFlag(item["isPublic"]),
		"customId":        strVal(item, "customId"),
		"linkId":          strVal(item, "linkId"),
		"shareId":         repo.ProfilePublicIdentifier(item),
		"subscriptionIds": subIDs,
		"manualNodeIds":   mnIDs,
		"target":          target,
		"sortIndex":       si,
		"createdAt":       item["createdAt"],
		"updatedAt":       item["updatedAt"],
	}
}

func extractProfileSubIDs(raw any) []string {
	arr, ok := raw.([]any)
	if !ok {
		return []string{}
	}
	out := make([]string, 0, len(arr))
	for _, el := range arr {
		switch v := el.(type) {
		case string:
			if t := strings.TrimSpace(v); t != "" {
				out = append(out, t)
			}
		case map[string]any:
			if id := trimmedStr(v, "id"); id != "" {
				out = append(out, id)
			}
		}
	}
	return out
}

func matchesQueryFilters(item map[string]any, enabledQ, tagQ, kwQ string, searchFields []string) bool {
	if enabledQ == "true" || enabledQ == "false" {
		want := enabledQ == "true"
		curr := true
		if b, ok := item["enabled"].(bool); ok {
			curr = b
		}
		if curr != want {
			return false
		}
	}
	if tagQ != "" {
		matchedTag := false
		for _, t := range repo.NormalizeTagArray(item["tags"]) {
			if t == tagQ {
				matchedTag = true
				break
			}
		}
		if !matchedTag {
			return false
		}
	}
	if kwQ != "" {
		kwLower := strings.ToLower(kwQ)
		hit := false
		for _, f := range searchFields {
			if strings.Contains(strings.ToLower(strVal(item, f)), kwLower) {
				hit = true
				break
			}
		}
		if !hit {
			for _, t := range repo.NormalizeTagArray(item["tags"]) {
				if strings.Contains(strings.ToLower(t), kwLower) {
					hit = true
					break
				}
			}
		}
		if !hit {
			return false
		}
	}
	return true
}

// =========================================================================
// External API Subscriptions (8 endpoints)
// =========================================================================

func (rt *Router) extListSubscriptions(w http.ResponseWriter, r *http.Request) {
	page, pageSize, ok := parseExtPagination(r)
	if !ok {
		writeExtError(w, http.StatusBadRequest, "invalid_query", "Invalid pagination query", nil)
		return
	}
	subs, err := rt.data.ListRemoteSubscriptions(r.Context())
	if err != nil {
		writeExtError(w, http.StatusInternalServerError, "internal_error", err.Error(), nil)
		return
	}
	q := r.URL.Query()
	enabledQ := strings.ToLower(strings.TrimSpace(q.Get("enabled")))
	tagQ := strings.TrimSpace(q.Get("tag"))
	kwQ := strings.TrimSpace(q.Get("keyword"))

	filtered := make([]map[string]any, 0, len(subs))
	for _, s := range subs {
		if matchesQueryFilters(s, enabledQ, tagQ, kwQ, []string{"name", "url"}) {
			filtered = append(filtered, toExtSubscriptionDTO(s))
		}
	}
	paged, meta := paginateSlice(filtered, page, pageSize)
	writeExtSuccess(w, http.StatusOK, paged, meta)
}

func (rt *Router) extCreateSubscription(w http.ResponseWriter, r *http.Request) {
	body, ok := readExtJSONBody(w, r)
	if !ok {
		return
	}
	name := trimmedStr(body, "name")
	if name == "" {
		writeExtError(w, http.StatusBadRequest, "subscription_name_required", "Subscription name is required", nil)
		return
	}
	rawURL := trimmedStr(body, "url")
	if rawURL == "" {
		writeExtError(w, http.StatusBadRequest, "subscription_url_required", "Subscription URL is required", nil)
		return
	}
	if !repo.IsValidRemoteSubscriptionURL(rawURL) {
		writeExtError(w, http.StatusBadRequest, "invalid_subscription_url", "Invalid remote subscription URL", nil)
		return
	}
	peers, _ := rt.data.ListRemoteSubscriptions(r.Context())
	maxSort := 0.0
	for _, p := range peers {
		if si, ok := repo.ToFloat64(p["sortIndex"]); ok && si > maxSort {
			maxSort = si
		}
	}
	sortIdx := maxSort + 1
	if len(peers) == 0 {
		sortIdx = 1
	}
	if si, ok := repo.ToFloat64(body["sortIndex"]); ok {
		sortIdx = si
	}

	ua := trimmedStr(body, "customUserAgent")
	if ua == "" {
		ua = trimmedStr(body, "userAgent")
	}
	ua = repo.SanitizeCustomUserAgent(ua)
	proxy := trimmedStr(body, "proxy")
	now := nowISO()
	enabled := true
	if b, ok := body["enabled"].(bool); ok {
		enabled = b
	}
	autoUpdate := true
	if b, ok := body["autoUpdate"].(bool); ok {
		autoUpdate = b
	}

	item := map[string]any{
		"id":              randomUUID(),
		"name":            name,
		"url":             rawURL,
		"enabled":         enabled,
		"autoUpdate":      autoUpdate,
		"tags":            repo.NormalizeTagArray(body["tags"]),
		"userAgent":       ua,
		"customUserAgent": ua,
		"customHeaders":   repo.SanitizeCustomHeaders(body["customHeaders"]),
		"proxy":           proxy,
		"fetchProxy":      proxy,
		"sortIndex":       sortIdx,
		"configVersion":   int64(1),
		"createdAt":       now,
		"updatedAt":       now,
	}
	if err := rt.data.PutResource(r.Context(), item); err != nil {
		writeExtError(w, http.StatusInternalServerError, "internal_error", err.Error(), nil)
		return
	}
	invalidateNodeCaches(r.Context(), rt.cache, rt.data)
	writeExtSuccess(w, http.StatusCreated, toExtSubscriptionDTO(item), nil)
}

func (rt *Router) extGetSubscription(w http.ResponseWriter, r *http.Request, id string) {
	item, _, err := rt.data.GetResourceByID(r.Context(), id)
	if err != nil {
		writeExtError(w, http.StatusInternalServerError, "internal_error", err.Error(), nil)
		return
	}
	if item == nil || !repo.IsRemoteSubscriptionRecord(item) {
		writeExtError(w, http.StatusNotFound, "subscription_not_found", "Subscription not found", nil)
		return
	}
	writeExtSuccess(w, http.StatusOK, toExtSubscriptionDTO(item), nil)
}

func (rt *Router) extPatchSubscription(w http.ResponseWriter, r *http.Request, id string) {
	item, _, err := rt.data.GetResourceByID(r.Context(), id)
	if err != nil {
		writeExtError(w, http.StatusInternalServerError, "internal_error", err.Error(), nil)
		return
	}
	if item == nil || !repo.IsRemoteSubscriptionRecord(item) {
		writeExtError(w, http.StatusNotFound, "subscription_not_found", "Subscription not found", nil)
		return
	}
	body, ok := readExtJSONBody(w, r)
	if !ok {
		return
	}
	next := cloneMap(item)
	if _, has := body["name"]; has {
		next["name"] = trimmedStr(body, "name")
	}
	if _, has := body["url"]; has {
		next["url"] = trimmedStr(body, "url")
	}
	if trimmedStr(next, "name") == "" {
		writeExtError(w, http.StatusBadRequest, "subscription_name_required", "Subscription name is required", nil)
		return
	}
	if trimmedStr(next, "url") == "" {
		writeExtError(w, http.StatusBadRequest, "subscription_url_required", "Subscription URL is required", nil)
		return
	}
	if !repo.IsValidRemoteSubscriptionURL(strVal(next, "url")) {
		writeExtError(w, http.StatusBadRequest, "invalid_subscription_url", "Invalid remote subscription URL", nil)
		return
	}
	if b, ok := body["enabled"].(bool); ok {
		next["enabled"] = b
	}
	if b, ok := body["autoUpdate"].(bool); ok {
		next["autoUpdate"] = b
	}
	if _, has := body["tags"]; has {
		next["tags"] = repo.NormalizeTagArray(body["tags"])
	}
	if _, has := body["customUserAgent"]; has {
		ua := repo.SanitizeCustomUserAgent(body["customUserAgent"])
		next["customUserAgent"] = ua
		next["userAgent"] = ua
	} else if _, has := body["userAgent"]; has {
		ua := repo.SanitizeCustomUserAgent(body["userAgent"])
		next["customUserAgent"] = ua
		next["userAgent"] = ua
	}
	if _, has := body["customHeaders"]; has {
		next["customHeaders"] = repo.SanitizeCustomHeaders(body["customHeaders"])
	}
	if _, has := body["proxy"]; has {
		p := trimmedStr(body, "proxy")
		next["proxy"] = p
		next["fetchProxy"] = p
	}
	if si, ok := repo.ToFloat64(body["sortIndex"]); ok {
		next["sortIndex"] = si
	}
	next["configVersion"] = repo.NormalizeConfigVersion(item["configVersion"]) + 1
	next["updatedAt"] = nowISO()

	if err := rt.data.PutResource(r.Context(), next); err != nil {
		writeExtError(w, http.StatusInternalServerError, "internal_error", err.Error(), nil)
		return
	}
	invalidateNodeCaches(r.Context(), rt.cache, rt.data, id)
	writeExtSuccess(w, http.StatusOK, toExtSubscriptionDTO(next), nil)
}

func (rt *Router) extDeleteSubscription(w http.ResponseWriter, r *http.Request, id string) {
	item, _, err := rt.data.GetResourceByID(r.Context(), id)
	if err != nil {
		writeExtError(w, http.StatusInternalServerError, "internal_error", err.Error(), nil)
		return
	}
	if item == nil || !repo.IsRemoteSubscriptionRecord(item) {
		writeExtError(w, http.StatusNotFound, "subscription_not_found", "Subscription not found", nil)
		return
	}
	if err := rt.data.DeleteResourcesByIDs(r.Context(), []string{id}); err != nil {
		writeExtError(w, http.StatusInternalServerError, "internal_error", err.Error(), nil)
		return
	}
	updatedProfs, _ := rt.data.PruneSubscriptionRefsFromProfiles(r.Context(), []string{id})
	removedIDs := make([]string, 0, len(updatedProfs))
	for _, p := range updatedProfs {
		removedIDs = append(removedIDs, strVal(p, "id"))
	}
	invalidateNodeCaches(r.Context(), rt.cache, rt.data)
	writeExtSuccess(w, http.StatusOK, map[string]any{
		"deleted":             true,
		"id":                  id,
		"removedFromProfiles": removedIDs,
	}, nil)
}

func (rt *Router) extValidateSubscription(w http.ResponseWriter, r *http.Request, settingsMain map[string]any) {
	body, ok := readExtJSONBody(w, r)
	if !ok {
		return
	}
	rawURL := trimmedStr(body, "url")
	if rawURL == "" {
		writeExtError(w, http.StatusBadRequest, "subscription_url_required", "Subscription URL is required", nil)
		return
	}
	if !repo.IsValidRemoteSubscriptionURL(rawURL) {
		writeExtError(w, http.StatusBadRequest, "invalid_subscription_url", "Invalid remote subscription URL", nil)
		return
	}
	ua := trimmedStr(body, "customUserAgent")
	if ua == "" {
		ua = trimmedStr(body, "userAgent")
	}
	ua = repo.SanitizeCustomUserAgent(ua)
	if ua == "" {
		ua = subscription.GetProcessedUserAgent("MiHub-External-Validate/1.0", rawURL)
	}
	proxy := trimmedStr(body, "fetchProxy")
	if proxy == "" {
		proxy = trimmedStr(body, "proxy")
	}
	sub := map[string]any{
		"url":             rawURL,
		"customUserAgent": ua,
		"customHeaders":   body["customHeaders"],
		"fetchProxy":      proxy,
		"plusAsSpace":     toBoolFlag(body["plusAsSpace"]),
	}
	res := subscription.FetchSubscription(r.Context(), sub, subscription.FetchSubscriptionOptions{
		UserAgent:           ua,
		InsecureSkipVerify:  toBoolFlag(settingsMain["skipCertVerify"]),
		AllowPrivateForTest: rt.allowPrivateFetchForTest,
		Transport:           rt.testHTTPTransport,
	})
	if !res.Success {
		status := http.StatusBadGateway
		if res.HTTPStatus >= 400 && res.HTTPStatus < 600 {
			status = res.HTTPStatus
		}
		writeExtError(w, status, "subscription_refresh_failed", res.Error, map[string]any{
			"requestedUrl":       rawURL,
			"effectiveUserAgent": ua,
			"nodeCount":          res.RealNodeCount,
			"userInfo":           res.UserInfo,
		})
		return
	}
	writeExtSuccess(w, http.StatusOK, map[string]any{
		"valid":              true,
		"requestedUrl":       rawURL,
		"effectiveUserAgent": ua,
		"fetchProxyUsed":     proxy != "",
		"plusAsSpace":        toBoolFlag(body["plusAsSpace"]),
		"nodeCount":          res.RealNodeCount,
		"userInfo":           res.UserInfo,
		"checkedAt":          nowISO(),
	}, nil)
}

func (rt *Router) extRefreshSubscriptionItem(ctx context.Context, sub map[string]any, settingsMain map[string]any, useProtectiveFallback bool) map[string]any {
	id := strVal(sub, "id")
	name := strVal(sub, "name")
	res := subscription.ResolveSubscriptionWithCache(ctx, rt.cache, rt.data, sub, subscription.FetchSubscriptionOptions{
		InsecureSkipVerify:  toBoolFlag(settingsMain["skipCertVerify"]),
		ForceRefresh:        true,
		PersistRuntime:      true,
		AllowPrivateForTest: rt.allowPrivateFetchForTest,
		Transport:           rt.testHTTPTransport,
	})
	if !res.Success && useProtectiveFallback && toBoolFlag(sub["enableNodeCache"]) {
		if prevCount, ok := repo.ToInt64(sub["nodeCount"]); ok && prevCount > 0 {
			return map[string]any{
				"id":          id,
				"name":        name,
				"success":     true,
				"nodeCount":   prevCount,
				"userInfo":    sub["userInfo"],
				"lastError":   res.Error,
				"lastUpdated": res.UpdatedAt,
			}
		}
	}
	return map[string]any{
		"id":          id,
		"name":        name,
		"success":     res.Success,
		"nodeCount":   res.RealNodeCount,
		"userInfo":    res.UserInfo,
		"lastError":   res.Error,
		"lastUpdated": res.UpdatedAt,
	}
}

func (rt *Router) extBatchRefreshSubscriptions(w http.ResponseWriter, r *http.Request, settingsMain map[string]any) {
	body, ok := readExtJSONBody(w, r)
	if !ok {
		return
	}
	ids := toStringSlice(body["subscriptionIds"])
	if len(ids) == 0 {
		writeExtError(w, http.StatusBadRequest, "subscription_ids_required", "subscriptionIds is required", nil)
		return
	}
	all, _ := rt.data.ListRemoteSubscriptions(r.Context())
	byID := indexByID(all)
	matched := make([]map[string]any, 0)
	for _, id := range ids {
		if s := byID[id]; s != nil {
			matched = append(matched, s)
		}
	}
	if len(matched) == 0 {
		writeExtError(w, http.StatusNotFound, "subscription_not_found", "No matching subscriptions found", nil)
		return
	}
	results := make([]map[string]any, 0, len(matched))
	succeeded, failed, skipped, totalNodes := 0, 0, 0, 0
	for _, sub := range matched {
		if b, has := sub["autoUpdate"].(bool); has && !b {
			skipped++
			continue
		}
		item := rt.extRefreshSubscriptionItem(r.Context(), sub, settingsMain, true)
		results = append(results, item)
		if toBoolFlag(item["success"]) {
			succeeded++
			if n, ok := repo.ToInt64(item["nodeCount"]); ok {
				totalNodes += int(n)
			}
		} else {
			failed++
		}
	}
	writeExtSuccess(w, http.StatusOK, map[string]any{
		"results": results,
		"summary": map[string]any{
			"total":      len(matched),
			"succeeded":  succeeded,
			"failed":     failed,
			"skipped":    skipped,
			"totalNodes": totalNodes,
		},
	}, nil)
}

func (rt *Router) extRefreshOneSubscription(w http.ResponseWriter, r *http.Request, id string, settingsMain map[string]any) {
	sub, _, err := rt.data.GetResourceByID(r.Context(), id)
	if err != nil {
		writeExtError(w, http.StatusInternalServerError, "internal_error", err.Error(), nil)
		return
	}
	if sub == nil || !repo.IsRemoteSubscriptionRecord(sub) {
		writeExtError(w, http.StatusNotFound, "subscription_not_found", "Subscription not found", nil)
		return
	}
	item := rt.extRefreshSubscriptionItem(r.Context(), sub, settingsMain, true)
	writeExtSuccess(w, http.StatusOK, item, nil)
}

// =========================================================================
// External API Manual Nodes (6 endpoints)
// =========================================================================

func (rt *Router) extListManualNodes(w http.ResponseWriter, r *http.Request) {
	page, pageSize, ok := parseExtPagination(r)
	if !ok {
		writeExtError(w, http.StatusBadRequest, "invalid_query", "Invalid pagination query", nil)
		return
	}
	nodes, err := rt.data.ListRemoteManualNodes(r.Context())
	if err != nil {
		writeExtError(w, http.StatusInternalServerError, "internal_error", err.Error(), nil)
		return
	}
	q := r.URL.Query()
	enabledQ := strings.ToLower(strings.TrimSpace(q.Get("enabled")))
	tagQ := strings.TrimSpace(q.Get("tag"))
	protoQ := strings.ToLower(strings.TrimSpace(q.Get("protocol")))
	kwQ := strings.TrimSpace(q.Get("keyword"))

	filtered := make([]map[string]any, 0, len(nodes))
	for _, n := range nodes {
		if !matchesQueryFilters(n, enabledQ, tagQ, kwQ, []string{"name", "url"}) {
			continue
		}
		if protoQ != "" && detectExtNodeProtocol(strVal(n, "url")) != protoQ {
			continue
		}
		filtered = append(filtered, toExtManualNodeDTO(n))
	}
	paged, meta := paginateSlice(filtered, page, pageSize)
	writeExtSuccess(w, http.StatusOK, paged, meta)
}

func (rt *Router) extCreateManualNode(w http.ResponseWriter, r *http.Request) {
	body, ok := readExtJSONBody(w, r)
	if !ok {
		return
	}
	name := trimmedStr(body, "name")
	if name == "" {
		writeExtError(w, http.StatusBadRequest, "manual_node_name_required", "Manual node name is required", nil)
		return
	}
	rawURL := trimmedStr(body, "url")
	if rawURL == "" {
		writeExtError(w, http.StatusBadRequest, "manual_node_url_required", "Manual node URL is required", nil)
		return
	}
	if !repo.IsValidManualNodeURL(rawURL) {
		writeExtError(w, http.StatusBadRequest, "invalid_manual_node_url", "Invalid manual node URL", nil)
		return
	}
	peers, _ := rt.data.ListRemoteManualNodes(r.Context())
	maxSort := 0.0
	for _, p := range peers {
		if si, ok := repo.ToFloat64(p["sortIndex"]); ok && si > maxSort {
			maxSort = si
		}
	}
	sortIdx := maxSort + 1
	if len(peers) == 0 {
		sortIdx = 1
	}
	if si, ok := repo.ToFloat64(body["sortIndex"]); ok {
		sortIdx = si
	}
	enabled := true
	if b, ok := body["enabled"].(bool); ok {
		enabled = b
	}
	now := nowISO()
	item := map[string]any{
		"id":            randomUUID(),
		"name":          name,
		"url":           rawURL,
		"enabled":       enabled,
		"tags":          repo.NormalizeTagArray(body["tags"]),
		"remarks":       strVal(body, "remarks"),
		"sortIndex":     sortIdx,
		"configVersion": int64(1),
		"createdAt":     now,
		"updatedAt":     now,
	}
	lower := strings.ToLower(rawURL)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		item["isManualNode"] = true
	}
	if err := rt.data.PutResource(r.Context(), item); err != nil {
		writeExtError(w, http.StatusInternalServerError, "internal_error", err.Error(), nil)
		return
	}
	invalidateNodeCaches(r.Context(), rt.cache, rt.data)
	writeExtSuccess(w, http.StatusCreated, toExtManualNodeDTO(item), nil)
}

func (rt *Router) extGetManualNode(w http.ResponseWriter, r *http.Request, id string) {
	item, _, err := rt.data.GetResourceByID(r.Context(), id)
	if err != nil {
		writeExtError(w, http.StatusInternalServerError, "internal_error", err.Error(), nil)
		return
	}
	if item == nil || !repo.IsManualNodeRecord(item) {
		writeExtError(w, http.StatusNotFound, "manual_node_not_found", "Manual node not found", nil)
		return
	}
	writeExtSuccess(w, http.StatusOK, toExtManualNodeDTO(item), nil)
}

func (rt *Router) extPatchManualNode(w http.ResponseWriter, r *http.Request, id string) {
	item, _, err := rt.data.GetResourceByID(r.Context(), id)
	if err != nil {
		writeExtError(w, http.StatusInternalServerError, "internal_error", err.Error(), nil)
		return
	}
	if item == nil || !repo.IsManualNodeRecord(item) {
		writeExtError(w, http.StatusNotFound, "manual_node_not_found", "Manual node not found", nil)
		return
	}
	body, ok := readExtJSONBody(w, r)
	if !ok {
		return
	}
	next := cloneMap(item)
	if _, has := body["name"]; has {
		next["name"] = trimmedStr(body, "name")
	}
	if _, has := body["url"]; has {
		next["url"] = trimmedStr(body, "url")
	}
	if trimmedStr(next, "name") == "" {
		writeExtError(w, http.StatusBadRequest, "manual_node_name_required", "Manual node name is required", nil)
		return
	}
	if trimmedStr(next, "url") == "" {
		writeExtError(w, http.StatusBadRequest, "manual_node_url_required", "Manual node URL is required", nil)
		return
	}
	if !repo.IsValidManualNodeURL(strVal(next, "url")) {
		writeExtError(w, http.StatusBadRequest, "invalid_manual_node_url", "Invalid manual node URL", nil)
		return
	}
	lower := strings.ToLower(strVal(next, "url"))
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		next["isManualNode"] = true
	}
	if b, ok := body["enabled"].(bool); ok {
		next["enabled"] = b
	}
	if _, has := body["tags"]; has {
		next["tags"] = repo.NormalizeTagArray(body["tags"])
	}
	if _, has := body["remarks"]; has {
		next["remarks"] = strVal(body, "remarks")
	}
	if si, ok := repo.ToFloat64(body["sortIndex"]); ok {
		next["sortIndex"] = si
	}
	next["configVersion"] = repo.NormalizeConfigVersion(item["configVersion"]) + 1
	next["updatedAt"] = nowISO()

	if err := rt.data.PutResource(r.Context(), next); err != nil {
		writeExtError(w, http.StatusInternalServerError, "internal_error", err.Error(), nil)
		return
	}
	invalidateNodeCaches(r.Context(), rt.cache, rt.data)
	writeExtSuccess(w, http.StatusOK, toExtManualNodeDTO(next), nil)
}

func (rt *Router) extDeleteManualNode(w http.ResponseWriter, r *http.Request, id string) {
	item, _, err := rt.data.GetResourceByID(r.Context(), id)
	if err != nil {
		writeExtError(w, http.StatusInternalServerError, "internal_error", err.Error(), nil)
		return
	}
	if item == nil || !repo.IsManualNodeRecord(item) {
		writeExtError(w, http.StatusNotFound, "manual_node_not_found", "Manual node not found", nil)
		return
	}
	if err := rt.data.DeleteResourcesByIDs(r.Context(), []string{id}); err != nil {
		writeExtError(w, http.StatusInternalServerError, "internal_error", err.Error(), nil)
		return
	}
	updatedProfs, _ := rt.data.PruneManualNodeRefsFromProfiles(r.Context(), []string{id})
	removedIDs := make([]string, 0, len(updatedProfs))
	for _, p := range updatedProfs {
		removedIDs = append(removedIDs, strVal(p, "id"))
	}
	invalidateNodeCaches(r.Context(), rt.cache, rt.data)
	writeExtSuccess(w, http.StatusOK, map[string]any{
		"deleted":             true,
		"id":                  id,
		"removedFromProfiles": removedIDs,
	}, nil)
}

func (rt *Router) extValidateManualNode(w http.ResponseWriter, r *http.Request) {
	body, ok := readExtJSONBody(w, r)
	if !ok {
		return
	}
	reqName := trimmedStr(body, "name")
	reqURL := trimmedStr(body, "url")
	if reqURL == "" {
		writeExtError(w, http.StatusBadRequest, "manual_node_url_required", "Manual node URL is required", nil)
		return
	}
	if !repo.IsValidManualNodeURL(reqURL) {
		writeExtError(w, http.StatusBadRequest, "invalid_manual_node_url", "Invalid manual node URL", nil)
		return
	}
	parsed := buildPreviewNodesList(core.ExtractValidNodes(reqURL))
	if len(parsed) == 0 {
		writeExtError(w, http.StatusBadRequest, "invalid_manual_node_url", "Failed to parse manual node URL", nil)
		return
	}
	writeExtSuccess(w, http.StatusOK, map[string]any{
		"valid":         true,
		"requestedName": reqName,
		"requestedUrl":  reqURL,
		"protocol":      detectExtNodeProtocol(reqURL),
		"nodeCount":     len(parsed),
		"parsedNode":    parsed[0],
		"checkedAt":     nowISO(),
	}, nil)
}

// =========================================================================
// External API Profiles (11 endpoints)
// =========================================================================

func (rt *Router) validateExtProfileRefs(w http.ResponseWriter, r *http.Request, subIDs, nodeIDs []string) bool {
	if len(subIDs) == 0 && len(nodeIDs) == 0 {
		return true
	}
	allResources, _ := rt.data.ListResources(r.Context())
	byID := indexByID(allResources)
	for _, sid := range subIDs {
		item := byID[sid]
		if item == nil {
			writeExtError(w, http.StatusBadRequest, "subscription_id_not_found", fmt.Sprintf("Subscription %s not found", sid), nil)
			return false
		}
		if !repo.IsRemoteSubscriptionRecord(item) {
			writeExtError(w, http.StatusBadRequest, "invalid_profile_reference", fmt.Sprintf("ID %s is not a remote subscription", sid), nil)
			return false
		}
	}
	for _, nid := range nodeIDs {
		item := byID[nid]
		if item == nil {
			writeExtError(w, http.StatusBadRequest, "manual_node_id_not_found", fmt.Sprintf("Manual node %s not found", nid), nil)
			return false
		}
		if !repo.IsManualNodeRecord(item) {
			writeExtError(w, http.StatusBadRequest, "invalid_profile_reference", fmt.Sprintf("ID %s is not a manual node", nid), nil)
			return false
		}
	}
	return true
}

func dedupStrings(in []string) []string {
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		if t := strings.TrimSpace(s); t != "" {
			if _, ok := seen[t]; !ok {
				seen[t] = struct{}{}
				out = append(out, t)
			}
		}
	}
	return out
}

func (rt *Router) extListProfiles(w http.ResponseWriter, r *http.Request) {
	page, pageSize, ok := parseExtPagination(r)
	if !ok {
		writeExtError(w, http.StatusBadRequest, "invalid_query", "Invalid pagination query", nil)
		return
	}
	profiles, err := rt.data.ListProfiles(r.Context())
	if err != nil {
		writeExtError(w, http.StatusInternalServerError, "internal_error", err.Error(), nil)
		return
	}
	q := r.URL.Query()
	enabledQ := strings.ToLower(strings.TrimSpace(q.Get("enabled")))
	tagQ := strings.TrimSpace(q.Get("tag"))
	kwQ := strings.TrimSpace(q.Get("keyword"))

	filtered := make([]map[string]any, 0, len(profiles))
	for _, p := range profiles {
		if matchesQueryFilters(p, enabledQ, tagQ, kwQ, []string{"name", "description", "customId"}) {
			filtered = append(filtered, toExtProfileDTO(p))
		}
	}
	paged, meta := paginateSlice(filtered, page, pageSize)
	writeExtSuccess(w, http.StatusOK, paged, meta)
}

func (rt *Router) extCreateProfile(w http.ResponseWriter, r *http.Request) {
	body, ok := readExtJSONBody(w, r)
	if !ok {
		return
	}
	name := trimmedStr(body, "name")
	if name == "" {
		writeExtError(w, http.StatusBadRequest, "profile_name_required", "Profile name is required", nil)
		return
	}
	subIDs := dedupStrings(toStringSlice(body["subscriptionIds"]))
	mnIDs := dedupStrings(toStringSlice(body["manualNodeIds"]))
	if !rt.validateExtProfileRefs(w, r, subIDs, mnIDs) {
		return
	}
	allProfiles, _ := rt.data.ListProfiles(r.Context())
	customID := trimmedStr(body, "customId")
	if code, msg := repo.ValidateProfileCustomID(customID, "", allProfiles, false); code != "" {
		writeExtError(w, http.StatusBadRequest, "invalid_custom_id", msg, nil)
		return
	}

	maxSort := 0.0
	for _, p := range allProfiles {
		if si, ok := repo.ToFloat64(p["sortIndex"]); ok && si > maxSort {
			maxSort = si
		}
	}
	sortIdx := maxSort + 1
	if len(allProfiles) == 0 {
		sortIdx = 1
	}
	if si, ok := repo.ToFloat64(body["sortIndex"]); ok {
		sortIdx = si
	}
	enabled := true
	if b, ok := body["enabled"].(bool); ok {
		enabled = b
	}
	target := trimmedStr(body, "target")
	if target == "" {
		target = "clash"
	}
	now := nowISO()
	id := randomUUID()
	item := map[string]any{
		"id":            id,
		"name":          name,
		"description":   strVal(body, "description"),
		"tags":          repo.NormalizeTagArray(body["tags"]),
		"enabled":       enabled,
		"isPublic":      toBoolFlag(body["isPublic"]),
		"customId":      customID,
		"subscriptions": subIDs,
		"manualNodes":   mnIDs,
		"subProfiles":   []any{},
		"target":        target,
		"sortIndex":     sortIdx,
		"downloadCount": int64(0),
		"configVersion": int64(1),
		"createdAt":     now,
		"updatedAt":     now,
	}
	item, _ = repo.EnsureProfileLinkID(item)
	if err := rt.data.PutProfile(r.Context(), item); err != nil {
		writeExtError(w, http.StatusInternalServerError, "internal_error", err.Error(), nil)
		return
	}
	writeExtSuccess(w, http.StatusCreated, toExtProfileDTO(item), nil)
}

func (rt *Router) extGetProfile(w http.ResponseWriter, r *http.Request, id string) {
	p, found, err := rt.data.GetProfileByID(r.Context(), id)
	if err != nil {
		writeExtError(w, http.StatusInternalServerError, "internal_error", err.Error(), nil)
		return
	}
	if !found || p == nil {
		writeExtError(w, http.StatusNotFound, "profile_not_found", "Profile not found", nil)
		return
	}
	writeExtSuccess(w, http.StatusOK, toExtProfileDTO(p), nil)
}

func (rt *Router) extPatchProfile(w http.ResponseWriter, r *http.Request, id string) {
	p, found, err := rt.data.GetProfileByID(r.Context(), id)
	if err != nil {
		writeExtError(w, http.StatusInternalServerError, "internal_error", err.Error(), nil)
		return
	}
	if !found || p == nil {
		writeExtError(w, http.StatusNotFound, "profile_not_found", "Profile not found", nil)
		return
	}
	body, ok := readExtJSONBody(w, r)
	if !ok {
		return
	}
	next := cloneMap(p)
	if _, has := body["name"]; has {
		next["name"] = trimmedStr(body, "name")
	}
	if trimmedStr(next, "name") == "" {
		writeExtError(w, http.StatusBadRequest, "profile_name_required", "Profile name is required", nil)
		return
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
	if _, has := body["target"]; has {
		if t := trimmedStr(body, "target"); t != "" {
			next["target"] = t
		}
	}
	if si, ok := repo.ToFloat64(body["sortIndex"]); ok {
		next["sortIndex"] = si
	}
	subIDs := extractProfileSubIDs(next["subscriptions"])
	mnIDs := toStringSlice(next["manualNodes"])
	hasSubUpdate := false
	hasNodeUpdate := false
	if _, has := body["subscriptionIds"]; has {
		subIDs = dedupStrings(toStringSlice(body["subscriptionIds"]))
		next["subscriptions"] = subIDs
		hasSubUpdate = true
	}
	if _, has := body["manualNodeIds"]; has {
		mnIDs = dedupStrings(toStringSlice(body["manualNodeIds"]))
		next["manualNodes"] = mnIDs
		hasNodeUpdate = true
	}
	if hasSubUpdate || hasNodeUpdate {
		var checkSubs, checkNodes []string
		if hasSubUpdate {
			checkSubs = subIDs
		}
		if hasNodeUpdate {
			checkNodes = mnIDs
		}
		if !rt.validateExtProfileRefs(w, r, checkSubs, checkNodes) {
			return
		}
	}

	next, _ = repo.EnsureProfileLinkID(next)
	if toBoolFlag(body["rotateLinkId"]) {
		next["linkId"] = repo.GenerateProfileLinkID()
		next["customId"] = ""
	} else if _, has := body["customId"]; has {
		next["customId"] = trimmedStr(body, "customId")
	}
	allProfiles, _ := rt.data.ListProfiles(r.Context())
	legacyExempt := strings.TrimSpace(strVal(p, "customId")) == strings.TrimSpace(strVal(next, "customId"))
	if code, msg := repo.ValidateProfileCustomID(strVal(next, "customId"), strVal(p, "id"), allProfiles, legacyExempt); code != "" {
		writeExtError(w, http.StatusBadRequest, "invalid_custom_id", msg, nil)
		return
	}
	next["configVersion"] = repo.NormalizeConfigVersion(p["configVersion"]) + 1
	next["updatedAt"] = nowISO()

	if err := rt.data.PutProfile(r.Context(), next); err != nil {
		writeExtError(w, http.StatusInternalServerError, "internal_error", err.Error(), nil)
		return
	}
	invalidateNodeCaches(r.Context(), rt.cache, rt.data)
	writeExtSuccess(w, http.StatusOK, toExtProfileDTO(next), nil)
}

func (rt *Router) extDeleteProfile(w http.ResponseWriter, r *http.Request, id string) {
	p, found, err := rt.data.GetProfileByID(r.Context(), id)
	if err != nil {
		writeExtError(w, http.StatusInternalServerError, "internal_error", err.Error(), nil)
		return
	}
	if !found || p == nil {
		writeExtError(w, http.StatusNotFound, "profile_not_found", "Profile not found", nil)
		return
	}
	realID := strVal(p, "id")
	if err := rt.data.DeleteProfilesByIDs(r.Context(), []map[string]any{p}); err != nil {
		writeExtError(w, http.StatusInternalServerError, "internal_error", err.Error(), nil)
		return
	}
	_, _ = rt.data.PruneSubProfileRefsFromProfiles(r.Context(), []string{realID, strVal(p, "customId")})
	invalidateNodeCaches(r.Context(), rt.cache, rt.data)
	writeExtSuccess(w, http.StatusOK, map[string]any{"deleted": true, "id": realID}, nil)
}

func (rt *Router) extPreviewProfile(w http.ResponseWriter, r *http.Request, id string) {
	p, found, err := rt.data.GetProfileByID(r.Context(), id)
	if err != nil {
		writeExtError(w, http.StatusInternalServerError, "internal_error", err.Error(), nil)
		return
	}
	if !found || p == nil {
		writeExtError(w, http.StatusNotFound, "profile_not_found", "Profile not found", nil)
		return
	}
	allResources, _ := rt.data.ListResources(r.Context())
	byID := indexByID(allResources)
	dto := toExtProfileDTO(p)
	subIDs := dto["subscriptionIds"].([]string)
	mnIDs := dto["manualNodeIds"].([]string)

	sources := make([]map[string]any, 0, len(subIDs)+len(mnIDs))
	byProto := make(map[string]int)
	subCount, mnCount := 0, 0
	for _, sid := range subIDs {
		if s := byID[sid]; s != nil {
			subCount++
			sources = append(sources, map[string]any{
				"id":   sid,
				"type": "subscription",
				"name": strVal(s, "name"),
				"url":  strVal(s, "url"),
			})
		}
	}
	for _, nid := range mnIDs {
		if n := byID[nid]; n != nil {
			mnCount++
			proto := detectExtNodeProtocol(strVal(n, "url"))
			if proto != "" {
				byProto[proto]++
			}
			sources = append(sources, map[string]any{
				"id":        nid,
				"type":      "manual_node",
				"name":      strVal(n, "name"),
				"protocol":  proto,
				"nodeCount": 1,
				"url":       strVal(n, "url"),
			})
		}
	}
	writeExtSuccess(w, http.StatusOK, map[string]any{
		"profile": dto,
		"counts": map[string]any{
			"subscriptions": subCount,
			"manualNodes":   mnCount,
			"totalNodes":    mnCount,
		},
		"byProtocol": byProto,
		"sources":    sources,
	}, nil)
}

func (rt *Router) extRefreshProfile(w http.ResponseWriter, r *http.Request, id string, settingsMain map[string]any) {
	p, found, err := rt.data.GetProfileByID(r.Context(), id)
	if err != nil {
		writeExtError(w, http.StatusInternalServerError, "internal_error", err.Error(), nil)
		return
	}
	if !found || p == nil {
		writeExtError(w, http.StatusNotFound, "profile_not_found", "Profile not found", nil)
		return
	}
	allResources, _ := rt.data.ListResources(r.Context())
	byID := indexByID(allResources)
	dto := toExtProfileDTO(p)
	subIDs := dto["subscriptionIds"].([]string)
	mnIDs := dto["manualNodeIds"].([]string)

	results := make([]map[string]any, 0, len(subIDs))
	refreshed, failed, skipped, totalNodes := 0, 0, 0, 0
	for _, sid := range subIDs {
		sub := byID[sid]
		if sub == nil || !repo.IsRemoteSubscriptionRecord(sub) {
			continue
		}
		if b, has := sub["autoUpdate"].(bool); has && !b {
			skipped++
			continue
		}
		resItem := rt.extRefreshSubscriptionItem(r.Context(), sub, settingsMain, false)
		results = append(results, resItem)
		if toBoolFlag(resItem["success"]) {
			refreshed++
			if n, ok := repo.ToInt64(resItem["nodeCount"]); ok {
				totalNodes += int(n)
			}
		} else {
			failed++
		}
	}
	totalNodes += len(mnIDs)

	writeExtSuccess(w, http.StatusOK, map[string]any{
		"profile": dto,
		"results": results,
		"summary": map[string]any{
			"totalSubscriptions":     len(subIDs),
			"refreshedSubscriptions": refreshed,
			"failedSubscriptions":    failed,
			"skippedSubscriptions":   skipped,
			"manualNodes":            len(mnIDs),
			"totalNodes":             totalNodes,
		},
	}, nil)
}

func (rt *Router) extProfileModifyRefs(w http.ResponseWriter, r *http.Request, id, field, bodyKey string, add bool) {
	p, found, err := rt.data.GetProfileByID(r.Context(), id)
	if err != nil {
		writeExtError(w, http.StatusInternalServerError, "internal_error", err.Error(), nil)
		return
	}
	if !found || p == nil {
		writeExtError(w, http.StatusNotFound, "profile_not_found", "Profile not found", nil)
		return
	}
	body, ok := readExtJSONBody(w, r)
	if !ok {
		return
	}
	targetIDs := dedupStrings(toStringSlice(body[bodyKey]))
	if field == "subscriptions" {
		if !rt.validateExtProfileRefs(w, r, targetIDs, nil) {
			return
		}
	} else {
		if !rt.validateExtProfileRefs(w, r, nil, targetIDs) {
			return
		}
	}

	var existing []string
	if field == "subscriptions" {
		existing = extractProfileSubIDs(p["subscriptions"])
	} else {
		existing = toStringSlice(p["manualNodes"])
	}

	if add {
		existing = dedupStrings(append(existing, targetIDs...))
	} else {
		remSet := make(map[string]struct{}, len(targetIDs))
		for _, t := range targetIDs {
			remSet[t] = struct{}{}
		}
		kept := make([]string, 0, len(existing))
		for _, e := range existing {
			if _, drop := remSet[e]; !drop {
				kept = append(kept, e)
			}
		}
		existing = kept
	}

	next := cloneMap(p)
	next[field] = existing
	next["configVersion"] = repo.NormalizeConfigVersion(p["configVersion"]) + 1
	next["updatedAt"] = nowISO()
	if err := rt.data.PutProfile(r.Context(), next); err != nil {
		writeExtError(w, http.StatusInternalServerError, "internal_error", err.Error(), nil)
		return
	}
	invalidateNodeCaches(r.Context(), rt.cache, rt.data)
	writeExtSuccess(w, http.StatusOK, toExtProfileDTO(next), nil)
}
