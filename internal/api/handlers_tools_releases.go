package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/wkwbk/MiHub/internal/netutil"
	"github.com/wkwbk/MiHub/internal/repo"
	"github.com/wkwbk/MiHub/internal/subscription"
)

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
	releaseCacheTTL         = 6 * time.Hour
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

func (rt *Router) fetchGithubReleaseMeta(ctx context.Context, repoSlug string, forceRefresh bool) (data map[string]any, cacheStatus string, cacheControl string, statusCode int, errMsg string) {
	cacheKey := "github_release_" + repoSlug
	var cached releaseCacheWrap
	if rt.cache != nil {
		if found, err := rt.cache.GetJSON(ctx, cacheKey, &cached); err == nil && found && cached.Timestamp > 0 {
			if !forceRefresh && time.Since(time.UnixMilli(cached.Timestamp)) < releaseCacheTTL && cached.Data != nil {
				return cached.Data, "HIT", "no-cache", http.StatusOK, ""
			}
		}
	}

	if forceRefresh {
		res := rt.fetchGithubReleaseMetaUpstream(ctx, repoSlug, true, cacheKey, cached)
		return res.data, res.cacheStatus, res.cacheControl, res.statusCode, res.errMsg
	}

	res, _, flightErr := rt.releaseFlights.Do(ctx, "gh:"+repoSlug, 15*time.Second, func(leaderCtx context.Context) (releaseFetchResult, error) {
		return rt.fetchGithubReleaseMetaUpstream(leaderCtx, repoSlug, false, cacheKey, cached), nil
	})
	if flightErr != nil {
		return nil, "", "", http.StatusGatewayTimeout, "Request canceled"
	}
	return res.data, res.cacheStatus, res.cacheControl, res.statusCode, res.errMsg
}

func (rt *Router) fetchGithubReleaseMetaUpstream(ctx context.Context, repoSlug string, forceRefresh bool, cacheKey string, cached releaseCacheWrap) releaseFetchResult {
	apiURL := fmt.Sprintf("https://api.github.com/repos/%s/releases/latest", repoSlug)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return releaseFetchResult{statusCode: http.StatusBadRequest, errMsg: "Invalid GitHub release URL"}
	}
	req.Header.Set("User-Agent", "MiHub-Proxy/1.0")
	req.Header.Set("Accept", "application/vnd.github.v3+json")
	if tok := rt.resolveGitHubToken(ctx); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	policy := rt.getOutboundPolicy()
	resp, err := netutil.SafeFetch(ctx, req, policy.ApplyToFetch(netutil.FetchOptions{
		Timeout: 10 * time.Second,
	}))
	if err != nil {
		if cached.Data != nil {
			return releaseFetchResult{data: cached.Data, cacheStatus: "STALE", statusCode: http.StatusOK}
		}
		return releaseFetchResult{statusCode: http.StatusBadGateway, errMsg: "Upstream GitHub request failed"}
	}
	defer resp.Body.Close()

	if resp.StatusCode == 403 || resp.StatusCode == 429 {
		if cached.Data != nil {
			return releaseFetchResult{data: cached.Data, cacheStatus: "STALE", cacheControl: "public, max-age=60", statusCode: http.StatusOK}
		}
		return releaseFetchResult{data: map[string]any{"tag_name": nil, "rate_limited": true}, cacheStatus: "RATE_LIMITED", cacheControl: "public, max-age=300", statusCode: http.StatusOK}
	}
	if resp.StatusCode == 404 {
		return releaseFetchResult{data: map[string]any{"tag_name": nil, "not_found": true}, cacheStatus: "NOT_FOUND", cacheControl: "public, max-age=3600", statusCode: http.StatusOK}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return releaseFetchResult{statusCode: resp.StatusCode, errMsg: "GitHub API Error: " + resp.Status}
	}
	var raw map[string]any
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&raw); err != nil {
		return releaseFetchResult{statusCode: http.StatusBadGateway, errMsg: "Invalid GitHub API response"}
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
	cc := "no-cache"
	if forceRefresh {
		cc = "no-store"
	}
	return releaseFetchResult{data: simplified, cacheStatus: "MISS", cacheControl: cc, statusCode: http.StatusOK}
}

func (rt *Router) fetchAppStoreReleaseMeta(ctx context.Context, id, country string) (data map[string]any, cacheStatus string, cacheControl string, statusCode int, errMsg string) {
	cacheKey := fmt.Sprintf("appstore_release_%s_%s", country, id)
	var cached releaseCacheWrap
	if rt.cache != nil {
		if found, err := rt.cache.GetJSON(ctx, cacheKey, &cached); err == nil && found && cached.Timestamp > 0 {
			if time.Since(time.UnixMilli(cached.Timestamp)) < releaseCacheTTL && cached.Data != nil {
				return cached.Data, "HIT", "no-cache", http.StatusOK, ""
			}
		}
	}

	res, _, flightErr := rt.releaseFlights.Do(ctx, "appstore:"+country+":"+id, 15*time.Second, func(leaderCtx context.Context) (releaseFetchResult, error) {
		return rt.fetchAppStoreReleaseMetaUpstream(leaderCtx, id, country, cacheKey, cached), nil
	})
	if flightErr != nil {
		return nil, "", "", http.StatusGatewayTimeout, "Request canceled"
	}
	return res.data, res.cacheStatus, res.cacheControl, res.statusCode, res.errMsg
}

func (rt *Router) fetchAppStoreReleaseMetaUpstream(ctx context.Context, id, country, cacheKey string, cached releaseCacheWrap) releaseFetchResult {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("https://itunes.apple.com/lookup?id=%s&country=%s", id, country), nil)
	if err != nil {
		return releaseFetchResult{statusCode: http.StatusBadRequest, errMsg: "Invalid App Store lookup URL"}
	}
	req.Header.Set("User-Agent", "MiHub-Proxy/1.0")
	policy := rt.getOutboundPolicy()
	resp, err := netutil.SafeFetch(ctx, req, policy.ApplyToFetch(netutil.FetchOptions{
		Timeout: 10 * time.Second,
	}))
	if err != nil {
		if cached.Data != nil {
			return releaseFetchResult{data: cached.Data, cacheStatus: "STALE", statusCode: http.StatusOK}
		}
		return releaseFetchResult{statusCode: http.StatusBadGateway, errMsg: "Upstream App Store request failed"}
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return releaseFetchResult{statusCode: resp.StatusCode, errMsg: "App Store API Error"}
	}
	var parsed struct {
		Results []map[string]any `json:"results"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&parsed); err != nil {
		return releaseFetchResult{statusCode: http.StatusBadGateway, errMsg: "Invalid App Store API response"}
	}
	if len(parsed.Results) == 0 {
		return releaseFetchResult{data: map[string]any{"tag_name": nil, "not_found": true}, cacheStatus: "NOT_FOUND", statusCode: http.StatusOK}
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
	return releaseFetchResult{data: simplified, cacheStatus: "MISS", cacheControl: "no-cache", statusCode: http.StatusOK}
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
	refreshRaw := strings.TrimSpace(strings.ToLower(r.URL.Query().Get("refresh")))
	forceRefresh := (refreshRaw == "1" || refreshRaw == "true") &&
		rt.auth != nil && rt.auth.AuthenticateRequest(r.Context(), r).Authenticated
	data, cacheStatus, cacheControl, statusCode, errMsg := rt.fetchGithubReleaseMeta(r.Context(), repoSlug, forceRefresh)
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

// 3. POST /api/releases/batch (public)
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

			data, _, _, _, errMsg := rt.fetchGithubReleaseMeta(r.Context(), repoSlug, false)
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
