package api

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/core"
	"github.com/wkwbk/MiHub/internal/repo"
	"github.com/wkwbk/MiHub/internal/subscription"
)

var (
	ghRepoPattern  = regexp.MustCompile(`^[\w\-.]+\/[\w\-.]+$`)
	appIDPattern   = regexp.MustCompile(`^\d+$`)
	countryPattern = regexp.MustCompile(`^[A-Za-z]{2}$`)
	shortSlugRe    = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)
)

// =========================================================================
// Public Preview: POST /api/public/preview (20/min IP rate limit, 60s cache)
// =========================================================================

type publicPreviewRateLimiter struct {
	mu      sync.Mutex
	limit   int
	buckets map[string]*previewBucket
}

type previewBucket struct {
	count   int
	resetAt time.Time
}

func newPublicPreviewRateLimiter() *publicPreviewRateLimiter {
	return newPublicPreviewRateLimiterWithLimit(20)
}

func newPublicPreviewRateLimiterWithLimit(limit int) *publicPreviewRateLimiter {
	if limit <= 0 {
		limit = 20
	}
	return &publicPreviewRateLimiter{
		limit:   limit,
		buckets: make(map[string]*previewBucket),
	}
}

func (l *publicPreviewRateLimiter) Allow(ip string, now time.Time) (bool, int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if b, ok := l.buckets[ip]; ok && now.Before(b.resetAt) {
		if b.count >= l.limit {
			retry := int(b.resetAt.Sub(now).Seconds()) + 1
			if retry < 1 {
				retry = 1
			}
			return false, retry
		}
		b.count++
		return true, 0
	}
	if len(l.buckets) > 500 {
		for k, b := range l.buckets {
			if !now.Before(b.resetAt) {
				delete(l.buckets, k)
			}
		}
	}
	if len(l.buckets) >= 4096 {
		return false, 60
	}
	l.buckets[ip] = &previewBucket{count: 1, resetAt: now.Add(60 * time.Second)}
	return true, 0
}

func buildPreviewSubBreakdown(results []subscription.FetchSubscriptionResult) []map[string]any {
	out := make([]map[string]any, 0, len(results))
	for _, r := range results {
		status := "error"
		if r.Success {
			status = "success"
		}
		out = append(out, map[string]any{
			"id":        r.ID,
			"name":      r.Name,
			"nodeCount": r.RealNodeCount,
			"status":    status,
		})
	}
	return out
}

func (rt *Router) handlePublicPreview(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "Method Not Allowed")
		return
	}
	body, err := readJSONWithLimit(w, r, maxNormalBodyBytes)
	if err != nil {
		writeBodyReadFail(w, err, "Invalid JSON body")
		return
	}
	profileID := trimmedStr(body, "profileId")
	if profileID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "Missing profile ID"})
		return
	}
	settingsMain, allowed := rt.checkPublicAPIAccess(w, r)
	if !allowed {
		return
	}

	if ok, retry := rt.limiters.preview.Allow(clientIPSimple(r), time.Now()); !ok {
		w.Header().Set("Cache-Control", "no-store, no-cache")
		w.Header().Set("Retry-After", strconv.Itoa(retry))
		w.Header().Set("X-MiHub-Rate-Limit", "public-preview")
		writeJSON(w, http.StatusTooManyRequests, map[string]any{
			"error":      "Too many preview requests. Please try again later.",
			"retryAfter": retry,
		})
		return
	}

	sub, found, _ := rt.data.GetUserSubscriptionByToken(r.Context(), profileID)
	if !found || sub == nil || rt.master == nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "Public subscription not found"})
		return
	}
	user, uFound := rt.master.GetUserSnapshot(sub.UserID)
	if !uFound || !user.Enable || user.Kind != "public" {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "Public subscription not found"})
		return
	}
	var boundPlan map[string]any
	if pid := strings.TrimSpace(sub.PlanID); pid != "" {
		if p, pFound, _ := rt.data.GetProfileByID(r.Context(), pid); pFound && p != nil && recordEnabledDefaultTrue(p) {
			boundPlan = p
		}
	}

	realID := user.ID
	updAt := user.UpdatedAt
	cacheKey := repo.CachePrefixPublicPreview + realID + "_" + updAt
	if rt.cache != nil {
		var cached map[string]any
		if foundCache, err := rt.cache.GetJSON(r.Context(), cacheKey, &cached); err == nil && foundCache && cached != nil {
			w.Header().Set("X-MiHub-Cache", "HIT")
			writeJSON(w, http.StatusOK, cached)
			return
		}
	}

	respPayload, shared, flightErr := rt.flights.preview.Do(r.Context(), cacheKey, 35*time.Second, func(leaderCtx context.Context) (map[string]any, error) {
		pipeline := rt.subSvc.collectAndBuildForPlan(leaderCtx, boundPlan, false, settingsMain, map[string]string{}, false, resolveRequestIdentity(&user))
		realIRs := make([]*core.NodeIR, 0, len(pipeline.NodeIRs))
		for _, ir := range pipeline.NodeIRs {
			if subscription.IsRealProxyNodeIR(ir) {
				realIRs = append(realIRs, ir)
			}
		}
		parsedNodes := buildPreviewNodesListFromIRs(realIRs)
		payload := map[string]any{
			"success":       true,
			"nodes":         parsedNodes,
			"totalCount":    len(parsedNodes),
			"stats":         buildPreviewStats(parsedNodes),
			"userInfo":      pipeline.AggregatedUserInfo,
			"subscriptions": buildPreviewSubBreakdown(pipeline.SourceResults),
		}
		if rt.cache != nil {
			expMs := time.Now().Add(60 * time.Second).UnixMilli()
			_ = rt.cache.PutJSON(leaderCtx, cacheKey, payload, &expMs)
		}
		return payload, nil
	})
	if flightErr != nil {
		if errors.Is(flightErr, context.Canceled) || errors.Is(flightErr, context.DeadlineExceeded) {
			writeJSON(w, http.StatusGatewayTimeout, map[string]any{"error": "Preview request canceled"})
			return
		}
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": flightErr.Error()})
		return
	}
	if shared {
		w.Header().Set("X-MiHub-Cache", "HIT")
	} else {
		w.Header().Set("X-MiHub-Cache", "MISS")
	}
	writeJSON(w, http.StatusOK, respPayload)
}

func buildPreviewNodesListFromIRs(irs []*core.NodeIR) []map[string]any {
	out := make([]map[string]any, 0, len(irs))
	for _, ir := range irs {
		if ir == nil {
			continue
		}
		proto := strings.ToLower(strings.TrimSpace(ir.Protocol))
		if proto == "" {
			proto = "unknown"
		}
		name := strings.TrimSpace(ir.Name)
		meta := core.ExtractNodeMetadata(name)
		if ir.Metadata != nil && ir.Metadata.Region != "" {
			meta = *ir.Metadata
		}
		item := map[string]any{
			"url":      strings.TrimSpace(ir.SourceURL),
			"name":     name,
			"protocol": proto,
			"server":   ir.Server,
			"port":     ir.Port,
			"region":   meta.Region,
		}
		if ir.RawFormat != "" {
			item["rawFormat"] = ir.RawFormat
		}
		if len(ir.RawConfig) > 0 {
			item["rawConfig"] = core.CloneRawMap(ir.RawConfig)
		}
		if ir.DialerProxy != "" {
			item["dialerProxy"] = ir.DialerProxy
		}
		if compat := subscription.EvaluateNodeClientBadges(ir); len(compat) > 0 {
			item["clientCompat"] = compat
		}
		out = append(out, item)
	}
	return out
}

func buildManualNodeIR(item map[string]any) *core.NodeIR {
	if item == nil {
		return nil
	}
	if repo.IsRawConfigManualNode(item) {
		rawFmt := trimmedStr(item, "rawFormat")
		rawCfg, _ := item["rawConfig"].(map[string]any)
		ir := parseRawConfigNodeIR(rawFmt, rawCfg, core.ParseNodeIROptions{Validate: core.BoolPtr(false)})
		if ir != nil {
			if nm := trimmedStr(item, "name"); nm != "" {
				ir = core.SetNodeIRName(ir, nm)
			}
		}
		return ir
	}
	rawURL := trimmedStr(item, "url")
	if rawURL == "" {
		return nil
	}
	if nm := trimmedStr(item, "name"); nm != "" {
		rawURL = core.SetNodeName(rawURL, nm)
	}
	ir := core.ParseURLToNodeIR(rawURL, core.ParseNodeIROptions{Validate: core.BoolPtr(false)})
	if ir != nil && ir.SourceURL == "" {
		ir.SourceURL = rawURL
	}
	return ir
}

func attachManualNodeClientCompat(item map[string]any) map[string]any {
	if item == nil || !repo.IsManualNodeRecord(item) {
		return item
	}
	compat := subscription.EvaluateNodeClientBadges(buildManualNodeIR(item))
	if len(compat) == 0 {
		return item
	}
	cp := cloneMap(item)
	cp["clientCompat"] = compat
	return cp
}

func attachManualNodesClientCompat(items []map[string]any) []map[string]any {
	if len(items) == 0 {
		return items
	}
	out := make([]map[string]any, len(items))
	for i, item := range items {
		if item != nil && repo.IsManualNodeRecord(item) {
			out[i] = attachManualNodeClientCompat(item)
		} else {
			out[i] = item
		}
	}
	return out
}

func buildPreviewStats(nodes []map[string]any) map[string]any {
	protocols := make(map[string]int)
	regions := make(map[string]int)
	for _, node := range nodes {
		proto := strings.TrimSpace(strVal(node, "protocol"))
		if proto == "" {
			proto = "unknown"
		}
		protocols[proto]++
		region := strings.TrimSpace(strVal(node, "region"))
		if region == "" {
			region = "其他"
		}
		regions[region]++
	}
	return map[string]any{
		"protocols": protocols,
		"regions":   regions,
	}
}

// handleProfilePreviewSelfHostedSource evaluates a draft ProfileSelfHostedSource against live Agent state.
// Endpoint: POST /api/profiles/preview-self-hosted-source
func (rt *Router) handleProfilePreviewSelfHostedSource(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeFailMessage(w, http.StatusMethodNotAllowed, "Method Not Allowed")
		return
	}
	if rt.master == nil {
		writeFailMessage(w, http.StatusServiceUnavailable, "Agent Hub 服务未初始化")
		return
	}
	body, err := readJSONWithLimit(w, r, maxSmallBodyBytes)
	if err != nil {
		writeBodyReadFail(w, err, "请求数据格式错误")
		return
	}

	src, ok, parseErr := protocol.ParseProfileSelfHostedSource(body["selfHostedSource"])
	if parseErr != nil {
		writeFailMessage(w, http.StatusBadRequest, parseErr.Error())
		return
	}
	if !ok {
		writeFailMessage(w, http.StatusBadRequest, "selfHostedSource 不能为空")
		return
	}

	preview, err := rt.master.PreviewSelfHostedSource(src)
	if err != nil {
		writeFailMessage(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success":          true,
		"selfHostedSource": src,
		"matchedWorkers":   preview.MatchedWorkers,
		"matchedInbounds":  preview.MatchedInbounds,
		"summary":          preview.Summary,
	})
}
