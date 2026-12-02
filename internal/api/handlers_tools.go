package api

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/wkwbk/MiHub/internal/core"
	"github.com/wkwbk/MiHub/internal/netutil"
	"github.com/wkwbk/MiHub/internal/repo"
	"github.com/wkwbk/MiHub/internal/subscription"
)

var (
	ghRepoPattern   = regexp.MustCompile(`^[\w\-.]+\/[\w\-.]+$`)
	htmlTitleRe     = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
	appIDPattern    = regexp.MustCompile(`^\d+$`)
	countryPattern  = regexp.MustCompile(`^[A-Za-z]{2}$`)
	shortSlugRe     = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)
	cdnASNs         = map[string]string{
		"AS13335": "Cloudflare", "AS209242": "Cloudflare", "AS132892": "Cloudflare",
		"AS54113": "Fastly", "AS20940": "Akamai", "AS16625": "Akamai",
		"AS32787": "Akamai", "AS19551": "Imperva", "AS199524": "Gcore",
		"AS60068": "CDN77", "AS200019": "CDN77", "AS15133": "Edgio",
		"AS393560": "BunnyCDN", "AS20446": "Highwinds", "AS33438": "StackPath",
	}
	cdnOrgRegexes = []struct {
		re       *regexp.Regexp
		provider string
	}{
		{regexp.MustCompile(`(?i)cloudflare`), "Cloudflare"},
		{regexp.MustCompile(`(?i)fastly`), "Fastly"},
		{regexp.MustCompile(`(?i)cloudfront`), "CloudFront"},
		{regexp.MustCompile(`(?i)akamai`), "Akamai"},
		{regexp.MustCompile(`(?i)imperva|incapsula`), "Imperva"},
		{regexp.MustCompile(`(?i)g-?core`), "Gcore"},
		{regexp.MustCompile(`(?i)bunny\s?cdn|bunnyway`), "BunnyCDN"},
		{regexp.MustCompile(`(?i)cdn77|datacamp.*cdn`), "CDN77"},
	}
	cdnCIDRs = []struct {
		pfx      netip.Prefix
		provider string
	}{
		{netip.MustParsePrefix("173.245.48.0/20"), "Cloudflare"},
		{netip.MustParsePrefix("103.21.244.0/22"), "Cloudflare"},
		{netip.MustParsePrefix("103.22.200.0/22"), "Cloudflare"},
		{netip.MustParsePrefix("103.31.4.0/22"), "Cloudflare"},
		{netip.MustParsePrefix("141.101.64.0/18"), "Cloudflare"},
		{netip.MustParsePrefix("108.162.192.0/18"), "Cloudflare"},
		{netip.MustParsePrefix("190.93.240.0/20"), "Cloudflare"},
		{netip.MustParsePrefix("188.114.96.0/20"), "Cloudflare"},
		{netip.MustParsePrefix("197.234.240.0/22"), "Cloudflare"},
		{netip.MustParsePrefix("198.41.128.0/17"), "Cloudflare"},
		{netip.MustParsePrefix("162.158.0.0/15"), "Cloudflare"},
		{netip.MustParsePrefix("104.16.0.0/13"), "Cloudflare"},
		{netip.MustParsePrefix("104.24.0.0/14"), "Cloudflare"},
		{netip.MustParsePrefix("172.64.0.0/13"), "Cloudflare"},
		{netip.MustParsePrefix("131.0.72.0/22"), "Cloudflare"},
		{netip.MustParsePrefix("151.101.0.0/16"), "Fastly"},
		{netip.MustParsePrefix("199.232.0.0/16"), "Fastly"},
	}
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

func (rt *Router) handlePublicPreview(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, "Method Not Allowed")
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

	if ok, retry := rt.previewLimiter.Allow(clientIPSimple(r), time.Now()); !ok {
		w.Header().Set("Cache-Control", "no-store, no-cache")
		w.Header().Set("Retry-After", strconv.Itoa(retry))
		w.Header().Set("X-MiHub-Rate-Limit", "public-preview")
		writeJSON(w, http.StatusTooManyRequests, map[string]any{
			"error":      "Too many preview requests. Please try again later.",
			"retryAfter": retry,
		})
		return
	}

	profile, found, _ := rt.data.GetPublicProfileByIdentifier(r.Context(), profileID)
	if !found || profile == nil {
		profile, found, _ = rt.data.GetProfileByID(r.Context(), profileID)
	}
	if !found || profile == nil || !toBoolFlag(profile["enabled"]) || !toBoolFlag(profile["isPublic"]) {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "Profile not found or not public"})
		return
	}

	realID := trimmedStr(profile, "id")
	updAt := strVal(profile, "updatedAt")
	cacheKey := "public_preview_" + realID + "_" + updAt
	if rt.cache != nil {
		var cached map[string]any
		if foundCache, err := rt.cache.GetJSON(r.Context(), cacheKey, &cached); err == nil && foundCache && cached != nil {
			writeJSON(w, http.StatusOK, cached)
			return
		}
	}

	pipeline := rt.collectAndBuildSubscription(r.Context(), profile, settingsMain, map[string]string{}, false)
	parsedNodes := buildPreviewNodesList(pipeline.Nodes)
	respPayload := map[string]any{
		"success":    true,
		"nodes":      parsedNodes,
		"totalCount": len(parsedNodes),
		"userInfo":   pipeline.AggregatedUserInfo,
	}
	if rt.cache != nil {
		expMs := time.Now().Add(60 * time.Second).UnixMilli()
		_ = rt.cache.PutJSON(r.Context(), cacheKey, respPayload, &expMs)
	}
	writeJSON(w, http.StatusOK, respPayload)
}

func buildPreviewNodesList(nodeURLs []string) []map[string]any {
	out := make([]map[string]any, 0, len(nodeURLs))
	for _, u := range nodeURLs {
		ir := core.ParseURLToNodeIRRaw(u)
		proto := "unknown"
		name := core.ExtractName(u)
		server := ""
		port := 0
		if ir != nil {
			if ir.Protocol != "" {
				proto = ir.Protocol
			}
			if ir.Name != "" {
				name = ir.Name
			}
			server = ir.Server
			port = ir.Port
		}
		meta := core.ExtractNodeMetadata(name)
		out = append(out, map[string]any{
			"url":      u,
			"name":     name,
			"protocol": proto,
			"server":   server,
			"port":     port,
			"region":   meta.Region,
		})
	}
	return out
}

// =========================================================================
// 12 Auxiliary Tool Endpoints
// =========================================================================

// 1. GET /api/subconverter-config (public)
func (rt *Router) handleSubconverterConfig(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeStandardError(w, http.StatusMethodNotAllowed, "Method Not Allowed", "INTERNAL_ERROR")
		return
	}
	q := r.URL.Query()
	hasOverrides := q.Has("selectedRules") || q.Has("customRules") || q.Has("group_by_country") || q.Has("include_auto_select")

	var opts subscription.CustomVisualRulesConfig
	if !hasOverrides {
		settingsMain, _, _ := rt.settings.GetMap(r.Context(), repo.SettingsKeyMain)
		if b, err := json.Marshal(settingsMain["customVisualRules"]); err == nil {
			_ = json.Unmarshal(b, &opts)
		}
	} else {
		rawSel := q.Get("selectedRules")
		if rawSel == "minimal" || rawSel == "balanced" || rawSel == "full" {
			opts.SelectedRules = subscription.GetSmartPresetRuleIds(rawSel)
		} else if rawSel != "" {
			var parsed []string
			if json.Unmarshal([]byte(rawSel), &parsed) == nil {
				opts.SelectedRules = parsed
			} else {
				for _, s := range strings.Split(rawSel, ",") {
					if t := strings.TrimSpace(s); t != "" {
						opts.SelectedRules = append(opts.SelectedRules, t)
					}
				}
			}
		} else {
			opts.SelectedRules = subscription.GetSmartPresetRuleIds("balanced")
		}
		if rawCust := q.Get("customRules"); rawCust != "" {
			var rules []subscription.CustomVisualRule
			if err := json.Unmarshal([]byte(rawCust), &rules); err != nil {
				http.Error(w, "Invalid customRules JSON parameter", http.StatusBadRequest)
				return
			}
			opts.CustomRules = rules
		}
		gb := q.Get("group_by_country") != "false"
		ia := q.Get("include_auto_select") != "false"
		opts.GroupByCountry = &gb
		opts.IncludeAutoSelect = &ia
	}

	ini := subscription.GenerateSubconverterIniConfig(subscription.NormalizeCustomVisualRules(&opts, "balanced"))
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(ini))
}

const (
	maxBatchReleaseRepos    = 40
	maxBatchReleaseApps     = 30
	batchReleaseConcurrency = 8
	releaseCacheTTL         = 24 * time.Hour
)

type releaseCacheWrap struct {
	Data      map[string]any `json:"data"`
	Timestamp int64          `json:"timestamp"`
}

func isValidGithubRepoSlug(slug string) bool {
	return ghRepoPattern.MatchString(slug) && !strings.Contains(slug, "..")
}

func extractGithubRepoFromString(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if isValidGithubRepoSlug(s) {
		return strings.ToLower(s)
	}
	u, err := url.Parse(s)
	if err != nil || !strings.EqualFold(u.Hostname(), "github.com") {
		return ""
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) < 2 {
		return ""
	}
	candidate := strings.TrimSuffix(parts[0]+"/"+parts[1], ".git")
	if !isValidGithubRepoSlug(candidate) {
		return ""
	}
	return strings.ToLower(candidate)
}

func (rt *Router) allowedPublicGithubRepos(r *http.Request) map[string]struct{} {
	allowed := map[string]struct{}{
		"wkwbk/mihub": {},
	}
	if envRepo := extractGithubRepoFromString(os.Getenv("MIHUB_REPO")); envRepo != "" {
		allowed[envRepo] = struct{}{}
	}
	collect := func(spec publicCollectionSpec) {
		data := spec.defaults()
		if stored, found, err := rt.readCollectionStored(r, spec); err == nil && found {
			data = normalizeCollectionValue(spec, stored)
		}
		switch items := data["items"].(type) {
		case []any:
			for _, raw := range items {
				m, ok := raw.(map[string]any)
				if !ok || m == nil {
					continue
				}
				if repo := extractGithubRepoFromString(strVal(m, "repo")); repo != "" {
					allowed[repo] = struct{}{}
				}
				if repo := extractGithubRepoFromString(strVal(m, "url")); repo != "" {
					allowed[repo] = struct{}{}
				}
			}
		case []map[string]any:
			for _, m := range items {
				if m == nil {
					continue
				}
				if repo := extractGithubRepoFromString(strVal(m, "repo")); repo != "" {
					allowed[repo] = struct{}{}
				}
				if repo := extractGithubRepoFromString(strVal(m, "url")); repo != "" {
					allowed[repo] = struct{}{}
				}
			}
		}
	}
	collect(clientsCollectionSpec)
	collect(publicCoresCollectionSpec)
	return allowed
}

func (rt *Router) fetchGithubReleaseMeta(ctx context.Context, repoSlug string) (data map[string]any, cacheStatus string, cacheControl string, statusCode int, errMsg string) {
	cacheKey := "github_release_" + repoSlug
	var cached releaseCacheWrap
	if rt.cache != nil {
		if found, err := rt.cache.GetJSON(ctx, cacheKey, &cached); err == nil && found && cached.Timestamp > 0 {
			if time.Since(time.UnixMilli(cached.Timestamp)) < releaseCacheTTL && cached.Data != nil {
				return cached.Data, "HIT", "public, max-age=86400", http.StatusOK, ""
			}
		}
	}

	apiURL := fmt.Sprintf("https://api.github.com/repos/%s/releases/latest", repoSlug)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return nil, "", "", http.StatusBadRequest, "Invalid GitHub release URL"
	}
	req.Header.Set("User-Agent", "MiHub-Proxy/1.0")
	req.Header.Set("Accept", "application/vnd.github.v3+json")
	if tok := strings.TrimSpace(os.Getenv("GITHUB_TOKEN")); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	resp, err := netutil.SafeFetch(ctx, req, netutil.FetchOptions{
		Timeout:             10 * time.Second,
		AllowPrivateForTest: rt.allowPrivateFetchForTest,
		Transport:           rt.testHTTPTransport,
	})
	if err != nil {
		if cached.Data != nil {
			return cached.Data, "STALE", "", http.StatusOK, ""
		}
		return nil, "", "", http.StatusBadGateway, "Upstream GitHub request failed"
	}
	defer resp.Body.Close()

	if resp.StatusCode == 403 || resp.StatusCode == 429 {
		if cached.Data != nil {
			return cached.Data, "STALE", "public, max-age=60", http.StatusOK, ""
		}
		return map[string]any{"tag_name": nil, "rate_limited": true}, "RATE_LIMITED", "public, max-age=300", http.StatusOK, ""
	}
	if resp.StatusCode == 404 {
		return map[string]any{"tag_name": nil, "not_found": true}, "NOT_FOUND", "public, max-age=3600", http.StatusOK, ""
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", "", resp.StatusCode, "GitHub API Error: " + resp.Status
	}
	var raw map[string]any
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&raw); err != nil {
		return nil, "", "", http.StatusBadGateway, "Invalid GitHub API response"
	}
	simplified := map[string]any{
		"tag_name":     raw["tag_name"],
		"html_url":     strVal(raw, "html_url"),
		"published_at": raw["published_at"],
		"name":         strVal(raw, "name"),
		"body":         strVal(raw, "body"),
	}
	if rt.cache != nil {
		nowMs := time.Now().UnixMilli()
		expMs := nowMs + releaseCacheTTL.Milliseconds()
		_ = rt.cache.PutJSON(ctx, cacheKey, releaseCacheWrap{Data: simplified, Timestamp: nowMs}, &expMs)
	}
	return simplified, "MISS", "public, max-age=86400", http.StatusOK, ""
}

func (rt *Router) fetchAppStoreReleaseMeta(ctx context.Context, id, country string) (data map[string]any, cacheStatus string, cacheControl string, statusCode int, errMsg string) {
	cacheKey := fmt.Sprintf("appstore_release_%s_%s", country, id)
	var cached releaseCacheWrap
	if rt.cache != nil {
		if found, err := rt.cache.GetJSON(ctx, cacheKey, &cached); err == nil && found && cached.Timestamp > 0 {
			if time.Since(time.UnixMilli(cached.Timestamp)) < releaseCacheTTL && cached.Data != nil {
				return cached.Data, "HIT", "public, max-age=86400", http.StatusOK, ""
			}
		}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("https://itunes.apple.com/lookup?id=%s&country=%s", id, country), nil)
	if err != nil {
		return nil, "", "", http.StatusBadRequest, "Invalid App Store lookup URL"
	}
	req.Header.Set("User-Agent", "MiHub-Proxy/1.0")
	resp, err := netutil.SafeFetch(ctx, req, netutil.FetchOptions{
		Timeout:             10 * time.Second,
		AllowPrivateForTest: rt.allowPrivateFetchForTest,
		Transport:           rt.testHTTPTransport,
	})
	if err != nil {
		if cached.Data != nil {
			return cached.Data, "STALE", "", http.StatusOK, ""
		}
		return nil, "", "", http.StatusBadGateway, "Upstream App Store request failed"
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", "", resp.StatusCode, "App Store API Error"
	}
	var parsed struct {
		Results []map[string]any `json:"results"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&parsed); err != nil {
		return nil, "", "", http.StatusBadGateway, "Invalid App Store API response"
	}
	if len(parsed.Results) == 0 {
		return map[string]any{"tag_name": nil, "not_found": true}, "NOT_FOUND", "", http.StatusOK, ""
	}
	appItem := parsed.Results[0]
	simplified := map[string]any{
		"tag_name":     appItem["version"],
		"html_url":     strVal(appItem, "trackViewUrl"),
		"published_at": appItem["currentVersionReleaseDate"],
		"name":         strVal(appItem, "trackName"),
	}
	if rt.cache != nil {
		nowMs := time.Now().UnixMilli()
		expMs := nowMs + releaseCacheTTL.Milliseconds()
		_ = rt.cache.PutJSON(ctx, cacheKey, releaseCacheWrap{Data: simplified, Timestamp: nowMs}, &expMs)
	}
	return simplified, "MISS", "public, max-age=86400", http.StatusOK, ""
}

func slimReleaseMeta(raw map[string]any) map[string]any {
	out := map[string]any{
		"tag_name": raw["tag_name"],
	}
	if publishedAt, exists := raw["published_at"]; exists && publishedAt != nil && publishedAt != "" {
		out["published_at"] = publishedAt
	}
	if htmlURL := strVal(raw, "html_url"); htmlURL != "" {
		out["html_url"] = htmlURL
	}
	if name := strVal(raw, "name"); name != "" {
		out["name"] = name
	}
	if rl, ok := raw["rate_limited"].(bool); ok && rl {
		out["rate_limited"] = true
	}
	if nf, ok := raw["not_found"].(bool); ok && nf {
		out["not_found"] = true
	}
	return out
}

func (rt *Router) checkReleaseRateLimit(w http.ResponseWriter, r *http.Request) bool {
	if rt.releaseLimiter == nil {
		return true
	}
	if ok, retry := rt.releaseLimiter.Allow(clientIPSimple(r), time.Now()); !ok {
		w.Header().Set("Cache-Control", "no-store, no-cache")
		w.Header().Set("Retry-After", strconv.Itoa(retry))
		writeStandardError(w, http.StatusTooManyRequests, "Too many release check requests. Please try again later.", "RATE_LIMITED")
		return false
	}
	return true
}

// 2. ALL /api/github/release (public)
func (rt *Router) handleGithubRelease(w http.ResponseWriter, r *http.Request) {
	if !rt.checkReleaseRateLimit(w, r) {
		return
	}
	repoSlug := strings.TrimSpace(r.URL.Query().Get("repo"))
	if !isValidGithubRepoSlug(repoSlug) {
		writeStandardError(w, http.StatusBadRequest, "Invalid repo parameter. Format: owner/repo", "INTERNAL_ERROR")
		return
	}
	allowed := rt.allowedPublicGithubRepos(r)
	if _, ok := allowed[strings.ToLower(repoSlug)]; !ok {
		writeStandardError(w, http.StatusForbidden, "Repository is not in allowed public release list", "FORBIDDEN")
		return
	}
	data, cacheStatus, cacheControl, statusCode, errMsg := rt.fetchGithubReleaseMeta(r.Context(), repoSlug)
	if errMsg != "" {
		writeStandardError(w, statusCode, errMsg, "INTERNAL_ERROR")
		return
	}
	if cacheStatus != "" {
		w.Header().Set("X-Cache-Status", cacheStatus)
	}
	if cacheControl != "" {
		w.Header().Set("Cache-Control", cacheControl)
	}
	writeJSON(w, statusCode, data)
}

// 3. ALL /api/appstore/release (public)
func (rt *Router) handleAppStoreRelease(w http.ResponseWriter, r *http.Request) {
	if !rt.checkReleaseRateLimit(w, r) {
		return
	}
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	rawCountry := strings.TrimSpace(r.URL.Query().Get("country"))
	if rawCountry == "" {
		rawCountry = "us"
	}
	if !appIDPattern.MatchString(id) {
		writeStandardError(w, http.StatusBadRequest, "Invalid id parameter. Expected numeric App Store ID", "INTERNAL_ERROR")
		return
	}
	if !countryPattern.MatchString(rawCountry) {
		writeStandardError(w, http.StatusBadRequest, "Invalid country parameter. Expected 2-letter country code", "INTERNAL_ERROR")
		return
	}
	country := strings.ToLower(rawCountry)
	data, cacheStatus, cacheControl, statusCode, errMsg := rt.fetchAppStoreReleaseMeta(r.Context(), id, country)
	if errMsg != "" {
		writeStandardError(w, statusCode, errMsg, "INTERNAL_ERROR")
		return
	}
	if cacheStatus != "" {
		w.Header().Set("X-Cache-Status", cacheStatus)
	}
	if cacheControl != "" {
		w.Header().Set("Cache-Control", cacheControl)
	}
	writeJSON(w, statusCode, data)
}

// 3b. POST /api/releases/batch (public)
func (rt *Router) handleReleasesBatch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeStandardError(w, http.StatusMethodNotAllowed, "Method Not Allowed", "INTERNAL_ERROR")
		return
	}
	if !rt.checkReleaseRateLimit(w, r) {
		return
	}
	body, err := readJSONWithLimit(w, r, maxNormalBodyBytes)
	if err != nil {
		writeBodyReadFail(w, err, "Invalid JSON payload")
		return
	}

	allowedRepos := rt.allowedPublicGithubRepos(r)
	var repos []string
	seenRepos := make(map[string]struct{})
	if rawRepos, ok := body["repos"].([]any); ok {
		for _, item := range rawRepos {
			if len(repos) >= maxBatchReleaseRepos {
				break
			}
			s, ok := item.(string)
			if !ok {
				continue
			}
			slug := strings.TrimSpace(s)
			if !isValidGithubRepoSlug(slug) {
				continue
			}
			if _, ok := allowedRepos[strings.ToLower(slug)]; !ok {
				continue
			}
			if _, dup := seenRepos[slug]; dup {
				continue
			}
			seenRepos[slug] = struct{}{}
			repos = append(repos, slug)
		}
	}

	type appStoreQuery struct {
		id      string
		country string
		key     string
	}
	var appQueries []appStoreQuery
	seenApps := make(map[string]struct{})
	if rawApps, ok := body["appStoreIds"].([]any); ok {
		for _, item := range rawApps {
			if len(appQueries) >= maxBatchReleaseApps {
				break
			}
			var id, rawCountry string
			switch v := item.(type) {
			case string:
				id = strings.TrimSpace(v)
				rawCountry = "us"
			case map[string]any:
				id = trimmedStr(v, "id")
				rawCountry = trimmedStr(v, "country")
				if rawCountry == "" {
					rawCountry = "us"
				}
			default:
				continue
			}
			if !appIDPattern.MatchString(id) || !countryPattern.MatchString(rawCountry) {
				continue
			}
			country := strings.ToLower(rawCountry)
			key := country + ":" + id
			if _, dup := seenApps[key]; dup {
				continue
			}
			seenApps[key] = struct{}{}
			appQueries = append(appQueries, appStoreQuery{id: id, country: country, key: key})
		}
	}

	githubRes := make(map[string]any, len(repos))
	appstoreRes := make(map[string]any, len(appQueries))

	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, batchReleaseConcurrency)

	for _, repoSlug := range repos {
		repoSlug := repoSlug
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			data, _, _, _, errMsg := rt.fetchGithubReleaseMeta(r.Context(), repoSlug)
			if errMsg == "" && data != nil {
				mu.Lock()
				githubRes[repoSlug] = slimReleaseMeta(data)
				mu.Unlock()
			}
		}()
	}

	for _, aq := range appQueries {
		aq := aq
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			data, _, _, _, errMsg := rt.fetchAppStoreReleaseMeta(r.Context(), aq.id, aq.country)
			if errMsg == "" && data != nil {
				mu.Lock()
				appstoreRes[aq.key] = slimReleaseMeta(data)
				mu.Unlock()
			}
		}()
	}

	wg.Wait()

	w.Header().Set("Cache-Control", "public, max-age=300")
	writeJSON(w, http.StatusOK, map[string]any{
		"github":   githubRes,
		"appstore": appstoreRes,
	})
}

// 4. POST /api/node_count (admin)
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
	settingsMain, _, _ := rt.settings.GetMap(r.Context(), repo.SettingsKeyMain)
	subItem := map[string]any{
		"id":              trimmedStr(body, "subscriptionId"),
		"url":             rawURL,
		"customUserAgent": body["customUserAgent"],
		"customHeaders":   body["customHeaders"],
		"fetchProxy":      body["fetchProxy"],
		"plusAsSpace":     body["plusAsSpace"],
	}
	if ua := trimmedStr(body, "userAgent"); ua != "" && trimmedStr(body, "customUserAgent") == "" {
		subItem["customUserAgent"] = ua
	}
	res := subscription.FetchSubscription(r.Context(), subItem, subscription.FetchSubscriptionOptions{
		InsecureSkipVerify:  toBoolFlag(settingsMain["skipCertVerify"]),
		AllowPrivateForTest: rt.allowPrivateFetchForTest,
		Transport:           rt.testHTTPTransport,
	})
	if !res.Success {
		writeJSON(w, http.StatusOK, map[string]any{
			"success":   false,
			"error":     res.Error,
			"errorType": "processing_error",
		})
		return
	}
	if subID := trimmedStr(body, "subscriptionId"); subID != "" {
		patch := map[string]any{
			"nodeCount":  res.RealNodeCount,
			"userInfo":   res.UserInfo,
			"lastError":  nil,
			"lastUpdate": res.UpdatedAt,
		}
		if res.RealNodeCount >= 10 {
			patch["lastGoodNodeCount"] = res.RealNodeCount
		}
		_ = rt.data.UpdateResourceRuntimeFields(r.Context(), subID, patch)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"data": map[string]any{
			"count":        res.RealNodeCount,
			"nodeCount":    res.RealNodeCount,
			"userInfo":     res.UserInfo,
			"detectedName": res.DetectedName,
		},
	})
}

// 5. POST /api/detect_airport_name (admin)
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
	u, err := netutil.ValidatePublicNetworkURL(rawURL)
	if err != nil || u.Hostname() == "" {
		writeJSON(w, http.StatusOK, map[string]any{"success": true, "name": "", "rootDomain": ""})
		return
	}
	host := u.Hostname()
	rootURL := u.Scheme + "://" + host
	name := ""
	if req, reqErr := http.NewRequestWithContext(r.Context(), http.MethodGet, rootURL, nil); reqErr == nil {
		req.Header.Set("User-Agent", "Mozilla/5.0")
		if resp, fetchErr := netutil.SafeFetch(r.Context(), req, netutil.FetchOptions{
			Timeout:             5 * time.Second,
			AllowPrivateForTest: rt.allowPrivateFetchForTest,
			Transport:           rt.testHTTPTransport,
		}); fetchErr == nil {
			defer resp.Body.Close()
			b, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
			if m := htmlTitleRe.FindStringSubmatch(string(b)); len(m) == 2 {
				name = strings.TrimSpace(m[1])
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "name": name, "rootDomain": host})
}

// 6. POST /api/fetch_external_url (admin, GitHub allowlist + SSRF + max 10MB)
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
		writeStandardError(w, http.StatusBadGateway, err.Error(), "INTERNAL_ERROR")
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
		writeStandardError(w, http.StatusInternalServerError, err.Error(), "INTERNAL_ERROR")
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

// 7. POST /api/batch_update_nodes (admin, concurrency 4, no config_version bump)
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

	outResults := make([]map[string]any, 0, len(fetchRes))
	okCount := 0
	totalNodes := 0
	for _, fr := range fetchRes {
		if fr.Success {
			okCount++
			totalNodes += fr.RealNodeCount
		}
		var errField any = nil
		if !fr.Success {
			errField = fr.Error
		}
		outResults = append(outResults, map[string]any{
			"subscriptionId":   fr.ID,
			"subscriptionName": fr.Name,
			"success":          fr.Success,
			"nodeCount":        fr.RealNodeCount,
			"userInfo":         fr.UserInfo,
			"error":            errField,
			"lastUpdated":      fr.UpdatedAt,
		})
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

// 8. POST /api/subscription_nodes (admin)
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
		pipeline := rt.collectAndBuildSubscription(r.Context(), profile, settingsMain, map[string]string{}, false)
		nodes := buildPreviewNodesList(pipeline.Nodes)
		writeJSON(w, http.StatusOK, map[string]any{
			"success":    true,
			"nodes":      nodes,
			"totalCount": len(nodes),
			"userInfo":   pipeline.AggregatedUserInfo,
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
		sub = item
	} else {
		sub = map[string]any{
			"url":         subURL,
			"plusAsSpace": toBoolFlag(body["plusAsSpace"]),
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
	if excl := trimmedStr(sub, "exclude"); excl != "" {
		previewURLs = core.ApplyFilterRules(previewURLs, excl)
	}
	if incl := trimmedStr(sub, "include"); incl != "" {
		rs := core.BuildRuleSet(strings.Split(incl, "\n"), false)
		previewURLs = core.FilterNodes(previewURLs, rs, true)
	}
	nodes := buildPreviewNodesList(previewURLs)
	writeJSON(w, http.StatusOK, map[string]any{
		"success":    true,
		"nodes":      nodes,
		"totalCount": len(nodes),
		"userInfo":   res.UserInfo,
	})
}

// 9. POST /api/parse_subscription (admin, 5MB limit)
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

// 10. POST /api/subconverter/test (admin)
func (rt *Router) handleSubconverterTest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeStandardError(w, http.StatusMethodNotAllowed, "Method Not Allowed", "INTERNAL_ERROR")
		return
	}
	body, err := readJSONWithLimit(w, r, maxNormalBodyBytes)
	if err != nil {
		writeBodyReadFail(w, err, "Invalid JSON format")
		return
	}
	rawBackend := trimmedStr(body, "backend")
	if rawBackend == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "转换后端地址无效，请填写域名或 http(s) URL。"})
		return
	}
	if !strings.Contains(rawBackend, "://") {
		rawBackend = "https://" + rawBackend
	}
	if !strings.Contains(strings.TrimPrefix(rawBackend, "https://"), "/") && !strings.Contains(strings.TrimPrefix(rawBackend, "http://"), "/") {
		rawBackend += "/sub"
	}
	endpoint, err := url.Parse(rawBackend)
	if err != nil || endpoint.Hostname() == "" || (endpoint.Scheme != "http" && endpoint.Scheme != "https") {
		writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "转换后端地址无效，请填写域名或 http(s) URL。"})
		return
	}
	target := trimmedStr(body, "target")
	if target == "" {
		target = "clash"
	}
	q := endpoint.Query()
	q.Set("target", strings.ToLower(target))
	q.Set("url", "trojan://password@example.com:443?allowInsecure=1&sni=example.com#MiHub-Test-Node")
	q.Set("insert", "false")
	endpoint.RawQuery = q.Encode()

	timeoutMs := 15000
	if n, ok := repo.ToInt64(body["timeout"]); ok {
		timeoutMs = int(n)
	}
	if timeoutMs < 3000 {
		timeoutMs = 3000
	} else if timeoutMs > 30000 {
		timeoutMs = 30000
	}

	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, endpoint.String(), nil)
	if err != nil {
		writeStandardError(w, http.StatusBadRequest, "Invalid subconverter URL", "INTERNAL_ERROR")
		return
	}
	req.Header.Set("User-Agent", "MiHub/Backend-Test")
	started := time.Now()
	resp, err := netutil.SafeFetch(r.Context(), req, netutil.FetchOptions{
		Timeout:             time.Duration(timeoutMs) * time.Millisecond,
		AllowPrivateForTest: rt.allowPrivateFetchForTest,
		Transport:           rt.testHTTPTransport,
	})
	elapsed := time.Since(started).Milliseconds()
	baseEp := endpoint.Scheme + "://" + endpoint.Host + endpoint.Path
	if err != nil {
		status := http.StatusBadGateway
		errType := "network"
		if strings.Contains(err.Error(), "blocked") {
			status = http.StatusBadRequest
			errType = "blocked"
		}
		writeJSON(w, status, map[string]any{
			"success": false, "available": false, "endpoint": baseEp, "error": err.Error(), "errorType": errType,
		})
		return
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	text := string(b)
	sample := text
	if len(sample) > 200 {
		sample = sample[:200]
	}
	usable := resp.StatusCode >= 200 && resp.StatusCode < 300 &&
		(strings.Contains(text, "MiHub-Test-Node") || strings.Contains(text, "proxies:") || strings.Contains(text, "trojan"))
	statusOut := http.StatusOK
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		statusOut = http.StatusBadGateway
	}
	writeJSON(w, statusOut, map[string]any{
		"success":    usable,
		"available":  usable,
		"status":     resp.StatusCode,
		"statusText": resp.Status,
		"endpoint":   baseEp,
		"elapsedMs":  elapsed,
		"sample":     sample,
		"message":    fmt.Sprintf("HTTP %d (%dms)", resp.StatusCode, elapsed),
	})
}

func normalizeSinkAPIURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("请填写 Sink 服务地址")
	}
	if !strings.Contains(trimmed, "://") {
		trimmed = "https://" + trimmed
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", fmt.Errorf("Sink 服务地址格式无效，请填写合法的域名或 URL")
	}
	return u.Scheme + "://" + u.Host + strings.TrimRight(u.Path, "/"), nil
}

// 11. POST /api/shortlink/test (admin)
func (rt *Router) handleShortlinkTest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeStandardError(w, http.StatusMethodNotAllowed, "Method Not Allowed", "INTERNAL_ERROR")
		return
	}
	body, err := readJSONWithLimit(w, r, maxNormalBodyBytes)
	if err != nil {
		writeBodyReadFail(w, err, "请求格式错误")
		return
	}
	settingsMain, _, _ := rt.settings.GetMap(r.Context(), repo.SettingsKeyMain)
	savedSL, _ := settingsMain["shortLink"].(map[string]any)
	incoming := body
	if sub, ok := body["shortLink"].(map[string]any); ok {
		incoming = sub
	}
	rawAPI := trimmedStr(incoming, "apiUrl")
	if rawAPI == "" {
		rawAPI = trimmedStr(savedSL, "apiUrl")
	}
	apiURL, err := normalizeSinkAPIURL(rawAPI)
	if err != nil {
		writeFailMessage(w, http.StatusBadRequest, err.Error())
		return
	}
	apiToken := trimmedStr(incoming, "apiToken")
	if apiToken == "" {
		apiToken = trimmedStr(savedSL, "apiToken")
	}
	if apiToken == "" {
		writeFailMessage(w, http.StatusBadRequest, "请填写 Sink API Token")
		return
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, apiURL+"/api/link/list?limit=1", nil)
	if err != nil {
		writeFailMessage(w, http.StatusBadRequest, "Sink 服务地址无效")
		return
	}
	req.Header.Set("Authorization", "Bearer "+apiToken)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "MiHub/ShortLink")
	resp, err := netutil.SafeFetch(r.Context(), req, netutil.FetchOptions{
		Timeout:             10 * time.Second,
		AllowPrivateForTest: rt.allowPrivateFetchForTest,
		Transport:           rt.testHTTPTransport,
	})
	if err != nil {
		writeFailMessage(w, http.StatusBadRequest, "连接 Sink 服务失败: "+err.Error())
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode == 401 || resp.StatusCode == 403 {
		writeFailMessage(w, http.StatusBadRequest, "Sink Token 验证失败，请检查 NUXT_SITE_TOKEN 是否正确")
		return
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		writeFailMessage(w, http.StatusBadGateway, fmt.Sprintf("Sink 服务返回异常: HTTP %d", resp.StatusCode))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "message": fmt.Sprintf("连接成功 (%s)", apiURL), "apiUrl": apiURL})
}

// 12. POST /api/shortlink/create (admin, persists shortLink without bumping config_version)
func (rt *Router) handleShortlinkCreate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeStandardError(w, http.StatusMethodNotAllowed, "Method Not Allowed", "INTERNAL_ERROR")
		return
	}
	body, err := readJSONWithLimit(w, r, maxNormalBodyBytes)
	if err != nil {
		writeBodyReadFail(w, err, "请求格式错误")
		return
	}
	targetURL := trimmedStr(body, "url")
	if !repo.IsValidHTTPURL(targetURL) {
		writeFailMessage(w, http.StatusBadRequest, "目标链接格式无效")
		return
	}
	slug := trimmedStr(body, "slug")
	if slug != "" && !shortSlugRe.MatchString(slug) {
		writeFailMessage(w, http.StatusBadRequest, "自定义后缀仅支持 1-64 位字母、数字、连字符(-)和下划线(_)")
		return
	}

	settingsMain, _, _ := rt.settings.GetMap(r.Context(), repo.SettingsKeyMain)
	slCfg, _ := settingsMain["shortLink"].(map[string]any)
	if !toBoolFlag(slCfg["enabled"]) {
		writeFailMessage(w, http.StatusBadRequest, "短链服务未启用，请先在「服务设置」中开启")
		return
	}
	apiURL, err := normalizeSinkAPIURL(strVal(slCfg, "apiUrl"))
	if err != nil {
		writeFailMessage(w, http.StatusBadRequest, err.Error())
		return
	}
	apiToken := trimmedStr(slCfg, "apiToken")
	if apiToken == "" {
		writeFailMessage(w, http.StatusBadRequest, "未配置 Sink API Token，请先在「服务设置」中保存")
		return
	}

	payloadMap := map[string]string{"url": targetURL}
	if slug != "" {
		payloadMap["slug"] = slug
	}
	payloadBytes, _ := json.Marshal(payloadMap)
	req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, apiURL+"/api/link/create", bytes.NewReader(payloadBytes))
	if err != nil {
		writeFailMessage(w, http.StatusBadRequest, "Sink 服务地址无效")
		return
	}
	req.Header.Set("Authorization", "Bearer "+apiToken)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := netutil.SafeFetch(r.Context(), req, netutil.FetchOptions{
		Timeout:             10 * time.Second,
		AllowPrivateForTest: rt.allowPrivateFetchForTest,
		Transport:           rt.testHTTPTransport,
	})
	if err != nil {
		writeFailMessage(w, http.StatusBadRequest, "连接 Sink 服务失败: "+err.Error())
		return
	}
	defer resp.Body.Close()

	var respData map[string]any
	_ = json.NewDecoder(io.LimitReader(resp.Body, 256<<10)).Decode(&respData)
	if resp.StatusCode == 401 || resp.StatusCode == 403 {
		writeFailMessage(w, http.StatusBadRequest, "Sink Token 无效或已过期")
		return
	}
	if resp.StatusCode == 409 {
		writeFailMessage(w, http.StatusConflict, fmt.Sprintf("自定义后缀 %q 已被占用", slug))
		return
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		writeFailMessage(w, http.StatusBadGateway, fmt.Sprintf("Sink 服务返回错误 (HTTP %d)", resp.StatusCode))
		return
	}
	resolvedSlug := slug
	if linkObj, ok := respData["link"].(map[string]any); ok && trimmedStr(linkObj, "slug") != "" {
		resolvedSlug = trimmedStr(linkObj, "slug")
	} else if s := trimmedStr(respData, "slug"); s != "" {
		resolvedSlug = s
	}
	if resolvedSlug == "" {
		writeFailMessage(w, http.StatusBadGateway, "Sink 未返回有效的短链后缀")
		return
	}
	shortURL := apiURL + "/" + resolvedSlug

	savedToProfile := false
	profileID := trimmedStr(body, "profileId")
	if toBoolFlag(body["saveToProfile"]) && profileID != "" {
		if rt.data.UpdateProfileShortLink(r.Context(), profileID, shortURL) == nil {
			savedToProfile = true
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success":        true,
		"shortUrl":       shortURL,
		"slug":           resolvedSlug,
		"url":            targetURL,
		"savedToProfile": savedToProfile,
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
	timeout := time.Duration(timeoutMs) * time.Millisecond

	type probeTask struct {
		id   string
		host string
		port int
	}
	tasks := make([]probeTask, 0, len(rawTargets))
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
		tasks = append(tasks, probeTask{id: id, host: strings.Trim(host, "[]"), port: port})
	}

	results := make(map[string]map[string]any, len(tasks))
	var resMu sync.Mutex
	sem := make(chan struct{}, 10)
	var wg sync.WaitGroup

	for _, t := range tasks {
		wg.Add(1)
		go func(task probeTask) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			var entry map[string]any
			if task.host == "" || task.port < 1 || task.port > 65535 {
				entry = map[string]any{"status": "error", "latency": -1, "mode": "tcping", "message": "Invalid host or port"}
			} else if !rt.allowPrivateTcpingForTest && isUnsafeProbeHost(task.host) {
				entry = map[string]any{"status": "error", "latency": -1, "mode": "tcping", "message": "Private or restricted address"}
			} else {
				targetAddr := net.JoinHostPort(task.host, strconv.Itoa(task.port))
				if !rt.allowPrivateTcpingForTest && net.ParseIP(task.host) == nil {
					if ips, dnsErr := net.DefaultResolver.LookupIP(r.Context(), "ip", task.host); dnsErr != nil || len(ips) == 0 {
						entry = map[string]any{"status": "error", "latency": -1, "mode": "tcping", "message": "DNS resolution failed"}
					} else {
						var safeIP net.IP
						for _, ip := range ips {
							if netutil.IsPrivateOrReservedIP(ip) {
								safeIP = nil
								entry = map[string]any{"status": "error", "latency": -1, "mode": "tcping", "message": "Private or restricted address"}
								break
							}
							if safeIP == nil {
								safeIP = ip
							}
						}
						if safeIP != nil {
							targetAddr = net.JoinHostPort(safeIP.String(), strconv.Itoa(task.port))
						}
					}
				}
				if entry == nil {
					started := time.Now()
					conn, dialErr := net.DialTimeout("tcp", targetAddr, timeout)
					if dialErr != nil {
						if ne, ok := dialErr.(net.Error); ok && ne.Timeout() {
							entry = map[string]any{"status": "timeout", "latency": timeoutMs, "mode": "tcping"}
						} else {
							entry = map[string]any{"status": "error", "latency": -1, "mode": "tcping", "message": dialErr.Error()}
						}
					} else {
						_ = conn.Close()
						lat := int(time.Since(started).Milliseconds())
						if lat < 1 {
							lat = 1
						}
						entry = map[string]any{"status": "ok", "latency": lat, "mode": "tcping"}
					}
				}
			}

			resMu.Lock()
			results[task.id] = entry
			resMu.Unlock()
		}(t)
	}
	wg.Wait()

	persistedCount := 0
	if toBoolFlag(body["persist"]) && rt.data != nil {
		now := nowISO()
		updates := make([]repo.NodeLatencyUpdate, 0, len(results))
		for id, res := range results {
			updates = append(updates, repo.NodeLatencyUpdate{
				ID:           id,
				Latency:      res["latency"],
				Status:       strVal(res, "status"),
				LatencyMode:  "tcping",
				LastTestedAt: now,
			})
		}
		if rt.data.BatchUpdateNodeLatency(r.Context(), updates) == nil {
			persistedCount = len(updates)
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"success":        true,
		"results":        results,
		"count":          len(results),
		"persistedCount": persistedCount,
	})
}

func isUnsafeProbeHost(host string) bool {
	if netutil.IsUnsafeHostname(host) {
		return true
	}
	if ip := net.ParseIP(host); ip != nil && netutil.IsPrivateOrReservedIP(ip) {
		return true
	}
	return false
}

// Handle POST /api/nodes/inspect: max 200 nodes, DoH DNS (6h cache) + ip-api batch (24h cache) + CDN/Relay/Direct classification.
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

	type parsedNode struct {
		id     string
		server string
		port   string
		proto  string
		net    string
		sni    string
		wsHost string
		tls    bool
		isIP   bool
		isUDP  bool
	}
	items := make([]parsedNode, 0, len(rawNodes))
	domains := make(map[string]struct{})
	ipsSet := make(map[string]struct{})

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
		ir := core.ParseURLToNodeIRRaw(rawURL)
		if ir == nil || ir.Server == "" {
			continue
		}
		srv := strings.Trim(strings.TrimSpace(ir.Server), "[]")
		isIP := net.ParseIP(srv) != nil
		if isIP {
			ipsSet[srv] = struct{}{}
		} else {
			domains[strings.ToLower(srv)] = struct{}{}
		}
		netType := "tcp"
		wsHost := ""
		if ir.Transport != nil {
			if ir.Transport.Type != "" {
				netType = strings.ToLower(ir.Transport.Type)
			}
			if hStr, ok := ir.Transport.Host.(string); ok {
				wsHost = hStr
			}
		}
		sni := ""
		tlsEnabled := false
		if ir.TLS != nil {
			tlsEnabled = ir.TLS.Enabled
			if ir.TLS.SNI != nil {
				sni = *ir.TLS.SNI
			}
		}
		proto := strings.ToLower(ir.Protocol)
		isUDP := proto == "hysteria" || proto == "hysteria2" || proto == "hy2" || proto == "tuic" || proto == "wireguard" || proto == "wg"
		items = append(items, parsedNode{
			id:     id,
			server: srv,
			port:   strconv.Itoa(ir.Port),
			proto:  proto,
			net:    netType,
			sni:    sni,
			wsHost: wsHost,
			tls:    tlsEnabled,
			isIP:   isIP,
			isUDP:  isUDP,
		})
	}

	// Resolve domains via DoH (6h cache node_inspect_dns:{domain})
	domainToIP := make(map[string]string, len(domains))
	for dom := range domains {
		cacheKey := "node_inspect_dns:" + dom
		resolvedIP := ""
		if !forceRefresh && rt.cache != nil {
			var cached struct {
				IP string `json:"ip"`
			}
			if found, _ := rt.cache.GetJSON(r.Context(), cacheKey, &cached); found && cached.IP != "" {
				resolvedIP = cached.IP
			}
		}
		if resolvedIP == "" {
			resolvedIP = rt.queryCloudflareDoH(r.Context(), dom)
			if resolvedIP != "" && rt.cache != nil {
				expMs := time.Now().Add(6 * time.Hour).UnixMilli()
				_ = rt.cache.PutJSON(r.Context(), cacheKey, map[string]any{"ip": resolvedIP}, &expMs)
			}
		}
		if resolvedIP != "" {
			domainToIP[dom] = resolvedIP
			ipsSet[resolvedIP] = struct{}{}
		}
	}

	// Query IP geo via ip-api.com/batch chunks of 100 (24h cache node_inspect_ip:{ip})
	type ipGeo struct {
		CountryCode string `json:"countryCode"`
		Country     string `json:"country"`
		ASN         string `json:"asn"`
		Org         string `json:"org"`
		ISP         string `json:"isp"`
	}
	geoByIP := make(map[string]ipGeo, len(ipsSet))
	missingIPs := make([]string, 0)
	for ip := range ipsSet {
		if parsed := net.ParseIP(ip); parsed != nil && netutil.IsPrivateOrReservedIP(parsed) {
			continue
		}
		cacheKey := "node_inspect_ip:" + ip
		if !forceRefresh && rt.cache != nil {
			var cached ipGeo
			if found, _ := rt.cache.GetJSON(r.Context(), cacheKey, &cached); found && (cached.CountryCode != "" || cached.ASN != "") {
				geoByIP[ip] = cached
				continue
			}
		}
		missingIPs = append(missingIPs, ip)
	}
	for i := 0; i < len(missingIPs); i += 100 {
		end := i + 100
		if end > len(missingIPs) {
			end = len(missingIPs)
		}
		chunk := missingIPs[i:end]
		batchReqBytes, _ := json.Marshal(chunk)
		ipAPIEndpoint := "http://ip-api.com/batch?fields=status,message,query,countryCode,country,as,org,isp"
		if rt.testIPAPIEndpoint != "" {
			ipAPIEndpoint = rt.testIPAPIEndpoint
		}
		req, reqErr := http.NewRequestWithContext(r.Context(), http.MethodPost, ipAPIEndpoint, bytes.NewReader(batchReqBytes))
		if reqErr != nil {
			continue
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := netutil.SafeFetch(r.Context(), req, netutil.FetchOptions{
			Timeout:             8 * time.Second,
			AllowPrivateForTest: rt.allowPrivateFetchForTest,
			Transport:           rt.testHTTPTransport,
		})
		if err == nil {
			var rows []struct {
				Status      string `json:"status"`
				Query       string `json:"query"`
				CountryCode string `json:"countryCode"`
				Country     string `json:"country"`
				As          string `json:"as"`
				Org         string `json:"org"`
				ISP         string `json:"isp"`
			}
			if json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&rows) == nil {
				expMs := time.Now().Add(24 * time.Hour).UnixMilli()
				for _, row := range rows {
					if row.Status != "success" || row.Query == "" {
						continue
					}
					asn := row.As
					if fields := strings.Fields(row.As); len(fields) > 0 {
						asn = fields[0]
					}
					org := row.Org
					if org == "" {
						org = row.ISP
					}
					g := ipGeo{
						CountryCode: row.CountryCode,
						Country:     row.Country,
						ASN:         strings.ToUpper(asn),
						Org:         org,
						ISP:         row.ISP,
					}
					geoByIP[row.Query] = g
					if rt.cache != nil {
						_ = rt.cache.PutJSON(r.Context(), "node_inspect_ip:"+row.Query, g, &expMs)
					}
				}
			}
			resp.Body.Close()
		}
	}

	results := make(map[string]map[string]any, len(items))
	for _, it := range items {
		ip := it.server
		if !it.isIP {
			ip = domainToIP[strings.ToLower(it.server)]
		}
		geo := geoByIP[ip]
		cdnProvider := detectCDNProvider(ip, geo.ASN, geo.Org, geo.ISP)
		netType := "unknown"
		isRelay := false
		if cdnProvider != "" {
			netType = "cdn"
		} else if ip != "" {
			netType = "direct"
			if isDomesticCountry(geo.CountryCode) {
				netType = "relay"
				isRelay = true
			}
		}
		results[it.id] = map[string]any{
			"id":          it.id,
			"server":      it.server,
			"port":        it.port,
			"ip":          ip,
			"isDomain":    !it.isIP,
			"protocol":    it.proto,
			"network":     it.net,
			"isUdpOnly":   it.isUDP,
			"countryCode": geo.CountryCode,
			"country":     geo.Country,
			"asn":         geo.ASN,
			"org":         geo.Org,
			"networkType": netType,
			"cdnProvider": cdnProvider,
			"isRelay":     isRelay,
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"results": results,
		"count":   len(results),
	})
}

func (rt *Router) queryCloudflareDoH(ctx context.Context, domain string) string {
	base := "https://cloudflare-dns.com/dns-query"
	if rt.testDoHEndpoint != "" {
		base = rt.testDoHEndpoint
	}
	u := base + "?name=" + url.QueryEscape(domain) + "&type=A"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("Accept", "application/dns-json")
	resp, err := netutil.SafeFetch(ctx, req, netutil.FetchOptions{
		Timeout:             5 * time.Second,
		AllowPrivateForTest: rt.allowPrivateFetchForTest,
		Transport:           rt.testHTTPTransport,
	})
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	var parsed struct {
		Answer []struct {
			Type int    `json:"type"`
			Data string `json:"data"`
		} `json:"Answer"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 256<<10)).Decode(&parsed) != nil {
		return ""
	}
	for _, ans := range parsed.Answer {
		if ans.Type == 1 && net.ParseIP(ans.Data) != nil {
			return ans.Data
		}
	}
	return ""
}

func detectCDNProvider(ip, asn, org, isp string) string {
	if addr, err := netip.ParseAddr(ip); err == nil {
		for _, c := range cdnCIDRs {
			if c.pfx.Contains(addr) {
				return c.provider
			}
		}
	}
	if prov, ok := cdnASNs[strings.ToUpper(strings.TrimSpace(asn))]; ok {
		return prov
	}
	combined := org + " " + isp
	for _, pat := range cdnOrgRegexes {
		if pat.re.MatchString(combined) {
			return pat.provider
		}
	}
	return ""
}

func isDomesticCountry(cc string) bool {
	return strings.EqualFold(strings.TrimSpace(cc), "CN")
}
