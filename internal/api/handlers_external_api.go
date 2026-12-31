package api

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/wkwbk/MiHub/internal/auth"
	"github.com/wkwbk/MiHub/internal/core"
	"github.com/wkwbk/MiHub/internal/httpx"
	"github.com/wkwbk/MiHub/internal/repo"
	"github.com/wkwbk/MiHub/internal/subscription"
)

const (
	extAPIFailWindow      = 15 * time.Minute
	extAPIFailMaxAttempts = 20
)

type extAPIFailBucket struct {
	count       int
	windowStart time.Time
	lockedUntil time.Time
}

type extAPIFailRateLimiter struct {
	mu      sync.Mutex
	buckets map[string]*extAPIFailBucket
}

func newExtAPIFailRateLimiter() *extAPIFailRateLimiter {
	return &extAPIFailRateLimiter{
		buckets: make(map[string]*extAPIFailBucket),
	}
}

func (l *extAPIFailRateLimiter) Check(ip string, now time.Time) (bool, int) {
	if l == nil || ip == "" {
		return false, 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	b, ok := l.buckets[ip]
	if !ok {
		return false, 0
	}
	if now.Before(b.lockedUntil) {
		sec := int(b.lockedUntil.Sub(now).Seconds()) + 1
		if sec < 1 {
			sec = 1
		}
		return true, sec
	}
	return false, 0
}

func (l *extAPIFailRateLimiter) RecordFailure(ip string, now time.Time) {
	if l == nil || ip == "" {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.buckets) > 500 {
		for k, b := range l.buckets {
			if now.Sub(b.windowStart) >= extAPIFailWindow && !now.Before(b.lockedUntil) {
				delete(l.buckets, k)
			}
		}
	}
	b, ok := l.buckets[ip]
	if !ok || now.Sub(b.windowStart) >= extAPIFailWindow {
		if !ok && len(l.buckets) >= 4096 {
			// Sweep all expired buckets first, then evict the oldest bucket (preferring unlocked ones)
			// so attackers cannot exhaust the map to disable rate limiting for subsequent IPs.
			for k, existing := range l.buckets {
				if now.Sub(existing.windowStart) >= extAPIFailWindow && !now.Before(existing.lockedUntil) {
					delete(l.buckets, k)
				}
			}
			if len(l.buckets) >= 4096 {
				var evictKey string
				var evictUnlocked bool
				var oldestStart time.Time
				for k, existing := range l.buckets {
					unlocked := !now.Before(existing.lockedUntil)
					if evictKey == "" || (unlocked && !evictUnlocked) || (unlocked == evictUnlocked && existing.windowStart.Before(oldestStart)) {
						evictKey = k
						evictUnlocked = unlocked
						oldestStart = existing.windowStart
					}
				}
				if evictKey != "" {
					delete(l.buckets, evictKey)
				}
			}
		}
		b = &extAPIFailBucket{windowStart: now}
		l.buckets[ip] = b
	}
	b.count++
	if b.count >= extAPIFailMaxAttempts {
		b.lockedUntil = now.Add(extAPIFailWindow)
	}
}

func (l *extAPIFailRateLimiter) Reset(ip string) {
	if l == nil || ip == "" {
		return
	}
	l.mu.Lock()
	delete(l.buckets, ip)
	l.mu.Unlock()
}

type extSettingsCtxKey struct{}

func extSettingsFromContext(ctx context.Context) map[string]any {
	if ctx == nil {
		return nil
	}
	m, _ := ctx.Value(extSettingsCtxKey{}).(map[string]any)
	return m
}

func allowExtMethod(method string, h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != method {
			writeExtError(w, http.StatusMethodNotAllowed, "method_not_allowed", "Method Not Allowed", nil)
			return
		}
		h(w, r)
	}
}

func (rt *Router) buildExternalAPIMux() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/ext/v1/openapi.json", allowExtMethod(http.MethodGet, rt.extOpenAPISpec))
	mux.HandleFunc("/api/ext/v1/subscriptions", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			rt.extListSubscriptions(w, r)
		case http.MethodPost:
			rt.extCreateSubscription(w, r)
		default:
			writeExtError(w, http.StatusMethodNotAllowed, "method_not_allowed", "Method Not Allowed", nil)
		}
	})
	mux.HandleFunc("/api/ext/v1/subscriptions/validate", allowExtMethod(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
		rt.extValidateSubscription(w, r, extSettingsFromContext(r.Context()))
	}))
	mux.HandleFunc("/api/ext/v1/subscriptions/batch-refresh", allowExtMethod(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
		rt.extBatchRefreshSubscriptions(w, r, extSettingsFromContext(r.Context()))
	}))
	mux.HandleFunc("/api/ext/v1/subscriptions/{id}/refresh", allowExtMethod(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
		rt.extRefreshOneSubscription(w, r, r.PathValue("id"), extSettingsFromContext(r.Context()))
	}))
	mux.HandleFunc("/api/ext/v1/subscriptions/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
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
	})

	mux.HandleFunc("/api/ext/v1/manual-nodes", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			rt.extListManualNodes(w, r)
		case http.MethodPost:
			rt.extCreateManualNode(w, r)
		default:
			writeExtError(w, http.StatusMethodNotAllowed, "method_not_allowed", "Method Not Allowed", nil)
		}
	})
	mux.HandleFunc("/api/ext/v1/manual-nodes/validate", allowExtMethod(http.MethodPost, rt.extValidateManualNode))
	mux.HandleFunc("/api/ext/v1/manual-nodes/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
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
	})

	mux.HandleFunc("/api/ext/v1/profiles", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			rt.extListProfiles(w, r)
		case http.MethodPost:
			rt.extCreateProfile(w, r)
		default:
			writeExtError(w, http.StatusMethodNotAllowed, "method_not_allowed", "Method Not Allowed", nil)
		}
	})
	mux.HandleFunc("/api/ext/v1/profiles/{id}/preview", allowExtMethod(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
		rt.extPreviewProfile(w, r, r.PathValue("id"))
	}))
	mux.HandleFunc("/api/ext/v1/profiles/{id}/refresh", allowExtMethod(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
		rt.extRefreshProfile(w, r, r.PathValue("id"), extSettingsFromContext(r.Context()))
	}))
	mux.HandleFunc("/api/ext/v1/profiles/{id}/subscriptions", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		switch r.Method {
		case http.MethodPost:
			rt.extProfileModifyRefs(w, r, id, "subscriptions", "subscriptionIds", true)
		case http.MethodDelete:
			rt.extProfileModifyRefs(w, r, id, "subscriptions", "subscriptionIds", false)
		default:
			writeExtError(w, http.StatusMethodNotAllowed, "method_not_allowed", "Method Not Allowed", nil)
		}
	})
	mux.HandleFunc("/api/ext/v1/profiles/{id}/manual-nodes", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		switch r.Method {
		case http.MethodPost:
			rt.extProfileModifyRefs(w, r, id, "manualNodes", "manualNodeIds", true)
		case http.MethodDelete:
			rt.extProfileModifyRefs(w, r, id, "manualNodes", "manualNodeIds", false)
		default:
			writeExtError(w, http.StatusMethodNotAllowed, "method_not_allowed", "Method Not Allowed", nil)
		}
	})
	mux.HandleFunc("/api/ext/v1/profiles/{id}/self-hosted-users", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		switch r.Method {
		case http.MethodPost:
			rt.extProfileModifyRefs(w, r, id, "selfHostedUsers", "selfHostedUserIds", true)
		case http.MethodDelete:
			rt.extProfileModifyRefs(w, r, id, "selfHostedUsers", "selfHostedUserIds", false)
		default:
			writeExtError(w, http.StatusMethodNotAllowed, "method_not_allowed", "Method Not Allowed", nil)
		}
	})
	mux.HandleFunc("/api/ext/v1/profiles/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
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
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		writeExtError(w, http.StatusNotFound, "not_found", "Not Found", nil)
	})
	return mux
}

func (rt *Router) handleExternalAPI(w http.ResponseWriter, r *http.Request) {
	settingsMain, _, err := rt.settings.GetMap(r.Context(), repo.SettingsKeyMain)
	if err != nil {
		rt.writeInternalExtError(w, r, "external_api.internal", err, "Internal server error")
		return
	}
	extCfg, _ := settingsMain["externalApi"].(map[string]any)
	if extCfg == nil || !toBoolFlag(extCfg["enabled"]) {
		writeExtError(w, http.StatusForbidden, "forbidden", "External API is disabled", nil)
		return
	}

	clientIP := auth.ClientIP(r)
	now := time.Now()
	if locked, retryAfter := rt.limiters.extAPIFail.Check(clientIP, now); locked {
		w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
		writeExtError(w, http.StatusTooManyRequests, "rate_limited", "Too many failed authentication attempts", map[string]any{"retryAfter": retryAfter})
		return
	}

	candidate := auth.ExtractBearer(r)
	matched, tokID, tokName := verifyExternalBearerToken(extCfg["tokens"], candidate, now)
	if candidate == "" || !matched {
		rt.limiters.extAPIFail.RecordFailure(clientIP, now)
		writeExtError(w, http.StatusUnauthorized, "unauthorized", "Invalid or missing bearer token", nil)
		return
	}
	rt.limiters.extAPIFail.Reset(clientIP)

	ctxWithExt := context.WithValue(r.Context(), extSettingsCtxKey{}, settingsMain)
	ctxWithExt = context.WithValue(ctxWithExt, extTokenCtxKey{}, extTokenIdentity{ID: tokID, Name: tokName})
	r2 := r.Clone(ctxWithExt)
	if trimmed := strings.TrimRight(r2.URL.Path, "/"); len(trimmed) >= len("/api/ext/v1") {
		r2.URL.Path = trimmed
		if r2.URL.RawPath != "" {
			r2.URL.RawPath = strings.TrimRight(r2.URL.RawPath, "/")
		}
	}
	extMux := rt.extMux
	if extMux == nil {
		extMux = rt.buildExternalAPIMux()
	}
	switch r2.Method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		rec := &extStatusRecorder{ResponseWriter: w, status: http.StatusOK}
		extMux.ServeHTTP(rec, r2)
		statusStr := "success"
		if rec.status >= 400 {
			statusStr = "failure"
		}
		rt.recordAudit(r2, "external_api", strings.ToLower(r2.Method)+" "+r2.URL.Path, r2.URL.Path, statusStr, map[string]any{
			"principalId":   tokID,
			"principalName": tokName,
			"method":        r2.Method,
			"statusCode":    rec.status,
		})
	default:
		extMux.ServeHTTP(w, r2)
	}
}

type extTokenIdentity struct {
	ID   string
	Name string
}

type extTokenCtxKey struct{}

type extStatusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *extStatusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func (r *extStatusRecorder) Flush() {
	if fl, ok := r.ResponseWriter.(http.Flusher); ok {
		fl.Flush()
	}
}

func parseExternalTokenExpiry(raw any) (expTime time.Time, hasExpiry bool, valid bool) {
	if raw == nil {
		return time.Time{}, false, true
	}
	switch v := raw.(type) {
	case string:
		s := strings.TrimSpace(v)
		if s == "" {
			return time.Time{}, false, true
		}
		for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02"} {
			if t, err := time.Parse(layout, s); err == nil {
				if layout == "2006-01-02" {
					t = t.Add(24*time.Hour - time.Nanosecond)
				}
				return t, true, true
			}
		}
		if n, err := strconv.ParseInt(s, 10, 64); err == nil && n > 0 {
			if n >= 1e12 {
				return time.UnixMilli(n), true, true
			}
			return time.Unix(n, 0), true, true
		}
		return time.Time{}, true, false
	case int64:
		if v <= 0 {
			return time.Time{}, false, true
		}
		if v >= 1e12 {
			return time.UnixMilli(v), true, true
		}
		return time.Unix(v, 0), true, true
	case int:
		return parseExternalTokenExpiry(int64(v))
	case float64:
		if v <= 0 {
			return time.Time{}, false, true
		}
		n := int64(v)
		if n >= 1e12 {
			return time.UnixMilli(n), true, true
		}
		return time.Unix(n, 0), true, true
	case json.Number:
		if n, err := v.Int64(); err == nil {
			return parseExternalTokenExpiry(n)
		}
		return time.Time{}, true, false
	default:
		return time.Time{}, true, false
	}
}

func verifyExternalBearerToken(tokensRaw any, candidate string, now time.Time) (bool, string, string) {
	tokens, ok := tokensRaw.([]any)
	if !ok || len(tokens) == 0 || candidate == "" {
		return false, "", ""
	}
	candSum := sha256.Sum256([]byte(candidate))
	var (
		matched     bool
		matchedID   string
		matchedName string
	)
	for _, entry := range tokens {
		m, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		expTime, hasExp, expValid := parseExternalTokenExpiry(m["expiresAt"])
		entryNotExpired := !hasExp || (expValid && now.Before(expTime))

		entryMatch := false
		if hashHex := strings.TrimSpace(strVal(m, "tokenHash")); hashHex != "" {
			if storedSum, decErr := hex.DecodeString(hashHex); decErr == nil && len(storedSum) == len(candSum) {
				if subtle.ConstantTimeCompare(candSum[:], storedSum) == 1 {
					entryMatch = true
				}
			}
		} else if tok := strings.TrimSpace(strVal(m, "token")); tok != "" {
			tokSum := sha256.Sum256([]byte(tok))
			if subtle.ConstantTimeCompare(candSum[:], tokSum[:]) == 1 {
				entryMatch = true
			}
		}

		if entryMatch && entryNotExpired && !matched {
			matched = true
			matchedID = strings.TrimSpace(strVal(m, "id"))
			matchedName = strings.TrimSpace(strVal(m, "name"))
		}
	}
	return matched, matchedID, matchedName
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
	out, err := httpx.ReadJSONWithLimit(w, r, maxNormalBodyBytes)
	if err != nil {
		if errors.Is(err, httpx.ErrBodyTooLarge) {
			writeExtError(w, http.StatusRequestEntityTooLarge, "REQUEST_BODY_TOO_LARGE", fmt.Sprintf("Request JSON body too large (max %d bytes)", maxNormalBodyBytes), nil)
			return nil, false
		}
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
	ua := strVal(item, "customUserAgent")
	proxy := strVal(item, "fetchProxy")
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

func (rt *Router) toExtProfileDTO(ctx context.Context, item map[string]any, userCounts map[string]int) map[string]any {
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
	subIDs := extractProfileSubIDs(item["subscriptions"])
	mnIDs := toStringSlice(item["manualNodes"])
	if mnIDs == nil {
		mnIDs = []string{}
	}
	pid := strVal(item, "id")
	userCount := 0
	if userCounts != nil {
		userCount = userCounts[pid]
	} else if pid != "" && rt != nil && rt.data != nil {
		if counts, err := rt.data.CountSubUsersByPlan(ctx); err == nil {
			userCount = counts[pid]
		}
	}
	shUserIDs := dedupStringSlice(toStringSlice(item["selfHostedUsers"]), true)
	if shUserIDs == nil {
		shUserIDs = []string{}
	}
	selfHostedNodeCount := 0
	if len(shUserIDs) > 0 {
		selfHostedNodeCount = rt.countSelfHostedNodesForProfile(ctx, item)
	}
	return map[string]any{
		"id":                  pid,
		"name":                strVal(item, "name"),
		"description":         desc,
		"tags":                repo.NormalizeTagArray(item["tags"]),
		"enabled":             enabled,
		"subscriptionIds":     subIDs,
		"manualNodeIds":       mnIDs,
		"selfHostedUserIds":   shUserIDs,
		"userCount":           userCount,
		"selfHostedNodeCount": selfHostedNodeCount,
		"target":              target,
		"sortIndex":           si,
		"createdAt":           item["createdAt"],
		"updatedAt":           item["updatedAt"],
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
		rt.writeInternalExtError(w, r, "external_api.internal", err, "Internal server error")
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
	item, svcErr := rt.resources.createResource(r.Context(), subscriptionCfg, body, extResourceOpts(subscriptionCfg))
	if svcErr != nil {
		rt.writeExtServiceError(w, r, svcErr)
		return
	}
	writeExtSuccess(w, http.StatusCreated, toExtSubscriptionDTO(item), nil)
}

func (rt *Router) extGetSubscription(w http.ResponseWriter, r *http.Request, id string) {
	item, found, err := rt.data.GetSubscriptionByID(r.Context(), id)
	if err != nil {
		rt.writeInternalExtError(w, r, "external_api.internal", err, "Internal server error")
		return
	}
	if !found || item == nil || !repo.IsRemoteSubscriptionRecord(item) {
		writeExtError(w, http.StatusNotFound, "subscription_not_found", "Subscription not found", nil)
		return
	}
	writeExtSuccess(w, http.StatusOK, toExtSubscriptionDTO(item), nil)
}

func (rt *Router) extPatchSubscription(w http.ResponseWriter, r *http.Request, id string) {
	body, ok := readExtJSONBody(w, r)
	if !ok {
		return
	}
	saved, svcErr := rt.resources.patchResource(r.Context(), subscriptionCfg, id, body, extResourceOpts(subscriptionCfg))
	if svcErr != nil {
		rt.writeExtServiceError(w, r, svcErr)
		return
	}
	writeExtSuccess(w, http.StatusOK, toExtSubscriptionDTO(saved), nil)
}

func (rt *Router) extDeleteSubscription(w http.ResponseWriter, r *http.Request, id string) {
	updatedProfs, svcErr := rt.resources.deleteResource(r.Context(), subscriptionCfg, id, extResourceOpts(subscriptionCfg))
	if svcErr != nil {
		rt.writeExtServiceError(w, r, svcErr)
		return
	}
	removedIDs := make([]string, 0, len(updatedProfs))
	for _, p := range updatedProfs {
		removedIDs = append(removedIDs, strVal(p, "id"))
	}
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
		ua = subscription.GetProcessedUserAgent("MiHub-External-Validate/1.0")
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
	policy := rt.getOutboundPolicy()
	res := subscription.FetchSubscription(r.Context(), sub, subscription.FetchSubscriptionOptions{
		UserAgent:          ua,
		InsecureSkipVerify: toBoolFlag(settingsMain["skipCertVerify"]),
		AllowPrivate:       policy.AllowPrivate,
		Transport:          policy.Transport,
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
		"fetchProxyUsed":     proxy,
		"plusAsSpace":        toBoolFlag(body["plusAsSpace"]),
		"nodeCount":          res.RealNodeCount,
		"userInfo":           res.UserInfo,
		"checkedAt":          nowISO(),
	}, nil)
}

func (rt *Router) extRefreshSubscriptionItem(ctx context.Context, sub map[string]any, settingsMain map[string]any, useProtectiveFallback bool) map[string]any {
	id := strVal(sub, "id")
	name := strVal(sub, "name")
	policy := rt.getOutboundPolicy()
	res := rt.subSvc.resolveSubscriptionWithCache(ctx, sub, subscription.FetchSubscriptionOptions{
		InsecureSkipVerify: toBoolFlag(settingsMain["skipCertVerify"]),
		ForceRefresh:       true,
		PersistRuntime:     true,
		AllowPrivate:       policy.AllowPrivate,
		Transport:          policy.Transport,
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
			"total":      len(results),
			"succeeded":  succeeded,
			"failed":     failed,
			"skipped":    skipped,
			"totalNodes": totalNodes,
		},
	}, nil)
}

func (rt *Router) extRefreshOneSubscription(w http.ResponseWriter, r *http.Request, id string, settingsMain map[string]any) {
	sub, found, err := rt.data.GetSubscriptionByID(r.Context(), id)
	if err != nil {
		rt.writeInternalExtError(w, r, "external_api.internal", err, "Internal server error")
		return
	}
	if !found || sub == nil || !repo.IsRemoteSubscriptionRecord(sub) {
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
	nodes, err := rt.data.ListManualNodes(r.Context())
	if err != nil {
		rt.writeInternalExtError(w, r, "external_api.internal", err, "Internal server error")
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
	item, svcErr := rt.resources.createResource(r.Context(), nodeCfg, body, extResourceOpts(nodeCfg))
	if svcErr != nil {
		rt.writeExtServiceError(w, r, svcErr)
		return
	}
	writeExtSuccess(w, http.StatusCreated, toExtManualNodeDTO(item), nil)
}

func (rt *Router) extGetManualNode(w http.ResponseWriter, r *http.Request, id string) {
	item, found, err := rt.data.GetManualNodeByID(r.Context(), id)
	if err != nil {
		rt.writeInternalExtError(w, r, "external_api.internal", err, "Internal server error")
		return
	}
	if !found || item == nil || !repo.IsManualNodeRecord(item) {
		writeExtError(w, http.StatusNotFound, "manual_node_not_found", "Manual node not found", nil)
		return
	}
	writeExtSuccess(w, http.StatusOK, toExtManualNodeDTO(item), nil)
}

func (rt *Router) extPatchManualNode(w http.ResponseWriter, r *http.Request, id string) {
	body, ok := readExtJSONBody(w, r)
	if !ok {
		return
	}
	saved, svcErr := rt.resources.patchResource(r.Context(), nodeCfg, id, body, extResourceOpts(nodeCfg))
	if svcErr != nil {
		rt.writeExtServiceError(w, r, svcErr)
		return
	}
	writeExtSuccess(w, http.StatusOK, toExtManualNodeDTO(saved), nil)
}

func (rt *Router) extDeleteManualNode(w http.ResponseWriter, r *http.Request, id string) {
	updatedProfs, svcErr := rt.resources.deleteResource(r.Context(), nodeCfg, id, extResourceOpts(nodeCfg))
	if svcErr != nil {
		rt.writeExtServiceError(w, r, svcErr)
		return
	}
	removedIDs := make([]string, 0, len(updatedProfs))
	for _, p := range updatedProfs {
		removedIDs = append(removedIDs, strVal(p, "id"))
	}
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
	parsed := buildPreviewNodesListFromIRs(core.ExtractNodeIRs(reqURL))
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

func (rt *Router) extListProfiles(w http.ResponseWriter, r *http.Request) {
	page, pageSize, ok := parseExtPagination(r)
	if !ok {
		writeExtError(w, http.StatusBadRequest, "invalid_query", "Invalid pagination query", nil)
		return
	}
	profiles, err := rt.data.ListProfiles(r.Context())
	if err != nil {
		rt.writeInternalExtError(w, r, "external_api.internal", err, "Internal server error")
		return
	}
	q := r.URL.Query()
	enabledQ := strings.ToLower(strings.TrimSpace(q.Get("enabled")))
	tagQ := strings.TrimSpace(q.Get("tag"))
	kwQ := strings.TrimSpace(q.Get("keyword"))

	userCounts, _ := rt.data.CountSubUsersByPlan(r.Context())
	filtered := make([]map[string]any, 0, len(profiles))
	for _, p := range profiles {
		if matchesQueryFilters(p, enabledQ, tagQ, kwQ, []string{"name", "description"}) {
			filtered = append(filtered, rt.toExtProfileDTO(r.Context(), p, userCounts))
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
	item, svcErr := rt.resources.createProfile(r.Context(), body, extProfileOpts())
	if svcErr != nil {
		rt.writeExtServiceError(w, r, svcErr)
		return
	}
	writeExtSuccess(w, http.StatusCreated, rt.toExtProfileDTO(r.Context(), item, nil), nil)
}

func (rt *Router) extGetProfile(w http.ResponseWriter, r *http.Request, id string) {
	p, found, err := rt.data.GetProfileByID(r.Context(), id)
	if err != nil {
		rt.writeInternalExtError(w, r, "external_api.internal", err, "Internal server error")
		return
	}
	if !found || p == nil {
		writeExtError(w, http.StatusNotFound, "profile_not_found", "Profile not found", nil)
		return
	}
	writeExtSuccess(w, http.StatusOK, rt.toExtProfileDTO(r.Context(), p, nil), nil)
}

func (rt *Router) extPatchProfile(w http.ResponseWriter, r *http.Request, id string) {
	body, ok := readExtJSONBody(w, r)
	if !ok {
		return
	}
	saved, svcErr := rt.resources.patchProfile(r.Context(), id, body, extProfileOpts())
	if svcErr != nil {
		rt.writeExtServiceError(w, r, svcErr)
		return
	}
	writeExtSuccess(w, http.StatusOK, rt.toExtProfileDTO(r.Context(), saved, nil), nil)
}

func (rt *Router) extDeleteProfile(w http.ResponseWriter, r *http.Request, id string) {
	realID, _, svcErr := rt.resources.deleteProfile(r.Context(), id, extProfileOpts())
	if svcErr != nil {
		rt.writeExtServiceError(w, r, svcErr)
		return
	}
	writeExtSuccess(w, http.StatusOK, map[string]any{"deleted": true, "id": realID}, nil)
}

func (rt *Router) extPreviewProfile(w http.ResponseWriter, r *http.Request, id string) {
	p, found, err := rt.data.GetProfileByID(r.Context(), id)
	if err != nil {
		rt.writeInternalExtError(w, r, "external_api.internal", err, "Internal server error")
		return
	}
	if !found || p == nil {
		writeExtError(w, http.StatusNotFound, "profile_not_found", "Profile not found", nil)
		return
	}
	allResources, _ := rt.data.ListResources(r.Context())
	byID := indexByID(allResources)
	dto := rt.toExtProfileDTO(r.Context(), p, nil)
	subIDs := dto["subscriptionIds"].([]string)
	mnIDs := dto["manualNodeIds"].([]string)
	shCount, _ := dto["selfHostedNodeCount"].(int)

	sources := make([]map[string]any, 0, len(subIDs)+len(mnIDs))
	byProto := make(map[string]int)
	subCount, mnCount := 0, 0
	for _, sid := range subIDs {
		if s := byID[sid]; s != nil && repo.IsRemoteSubscriptionRecord(s) {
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
		if n := byID[nid]; n != nil && repo.IsManualNodeRecord(n) {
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
			"subscriptions":   subCount,
			"manualNodes":     mnCount,
			"selfHostedNodes": shCount,
			"totalNodes":      mnCount + shCount,
		},
		"byProtocol": byProto,
		"sources":    sources,
	}, nil)
}

func (rt *Router) extRefreshProfile(w http.ResponseWriter, r *http.Request, id string, settingsMain map[string]any) {
	p, found, err := rt.data.GetProfileByID(r.Context(), id)
	if err != nil {
		rt.writeInternalExtError(w, r, "external_api.internal", err, "Internal server error")
		return
	}
	if !found || p == nil {
		writeExtError(w, http.StatusNotFound, "profile_not_found", "Profile not found", nil)
		return
	}
	allResources, _ := rt.data.ListResources(r.Context())
	byID := indexByID(allResources)
	dto := rt.toExtProfileDTO(r.Context(), p, nil)
	subIDs := dto["subscriptionIds"].([]string)
	mnIDs := dto["manualNodeIds"].([]string)
	shCount, _ := dto["selfHostedNodeCount"].(int)

	results := make([]map[string]any, 0, len(subIDs))
	refreshed, failed, skipped, totalNodes := 0, 0, 0, 0
	remoteCount := 0
	for _, sid := range subIDs {
		sub := byID[sid]
		if sub == nil || !repo.IsRemoteSubscriptionRecord(sub) {
			continue
		}
		remoteCount++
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
	manualCount := 0
	for _, nid := range mnIDs {
		if n := byID[nid]; n != nil && repo.IsManualNodeRecord(n) {
			manualCount++
		}
	}
	totalNodes += manualCount + shCount

	writeExtSuccess(w, http.StatusOK, map[string]any{
		"profile": dto,
		"results": results,
		"summary": map[string]any{
			"totalSubscriptions":     remoteCount,
			"refreshedSubscriptions": refreshed,
			"failedSubscriptions":    failed,
			"skippedSubscriptions":   skipped,
			"manualNodes":            manualCount,
			"selfHostedNodes":        shCount,
			"totalNodes":             totalNodes,
		},
	}, nil)
}

func (rt *Router) extProfileModifyRefs(w http.ResponseWriter, r *http.Request, id, field, bodyKey string, add bool) {
	p, found, err := rt.data.GetProfileByID(r.Context(), id)
	if err != nil {
		rt.writeInternalExtError(w, r, "external_api.internal", err, "Internal server error")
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
	targetIDs := dedupStringSlice(toStringSlice(body[bodyKey]), true)
	var svcErr *serviceError
	switch field {
	case "subscriptions":
		svcErr = rt.resources.validateExtProfileRefs(r.Context(), targetIDs, nil, nil)
	case "selfHostedUsers":
		svcErr = rt.resources.validateExtProfileRefs(r.Context(), nil, nil, targetIDs)
	default:
		svcErr = rt.resources.validateExtProfileRefs(r.Context(), nil, targetIDs, nil)
	}
	if svcErr != nil {
		rt.writeExtServiceError(w, r, svcErr)
		return
	}

	next := cloneMap(p)
	if field == "subscriptions" {
		rawArr, _ := p["subscriptions"].([]any)
		if add {
			existingSet := make(map[string]struct{}, len(rawArr))
			nextArr := make([]any, 0, len(rawArr)+len(targetIDs))
			for _, el := range rawArr {
				var eid string
				switch v := el.(type) {
				case string:
					eid = strings.TrimSpace(v)
				case map[string]any:
					eid = trimmedStr(v, "id")
				}
				if eid != "" {
					existingSet[eid] = struct{}{}
					nextArr = append(nextArr, el)
				}
			}
			for _, tid := range targetIDs {
				if _, exists := existingSet[tid]; !exists {
					existingSet[tid] = struct{}{}
					nextArr = append(nextArr, tid)
				}
			}
			next["subscriptions"] = nextArr
		} else {
			remSet := make(map[string]struct{}, len(targetIDs))
			for _, t := range targetIDs {
				remSet[t] = struct{}{}
			}
			kept := make([]any, 0, len(rawArr))
			for _, el := range rawArr {
				var eid string
				switch v := el.(type) {
				case string:
					eid = strings.TrimSpace(v)
				case map[string]any:
					eid = trimmedStr(v, "id")
				}
				if eid != "" {
					if _, drop := remSet[eid]; drop {
						continue
					}
					kept = append(kept, el)
				}
			}
			next["subscriptions"] = kept
		}
	} else {
		existing := toStringSlice(p[field])
		if add {
			existing = dedupStringSlice(append(existing, targetIDs...), true)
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
		next[field] = existing
	}
	next["configVersion"] = repo.NormalizeConfigVersion(p["configVersion"]) + 1
	next["updatedAt"] = nowISO()
	if err := rt.data.PutProfile(r.Context(), next); err != nil {
		rt.writeInternalExtError(w, r, "external_api.internal", err, "Internal server error")
		return
	}
	invalidateNodeCaches(r.Context(), rt.cache, rt.data)
	writeExtSuccess(w, http.StatusOK, rt.toExtProfileDTO(r.Context(), next, nil), nil)
}
