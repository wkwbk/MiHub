package api

import (
	"encoding/base64"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/wkwbk/MiHub/internal/core"
	"github.com/wkwbk/MiHub/internal/netutil"
	"github.com/wkwbk/MiHub/internal/repo"
	"github.com/wkwbk/MiHub/internal/subscription"
	"golang.org/x/net/publicsuffix"
)

// 4. POST /api/node-count (admin)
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
	subID := trimmedStr(body, "subscriptionId")
	rawURL := trimmedStr(body, "url")
	shouldPersist := true
	if rawPersist, exists := body["persist"]; exists {
		shouldPersist = toBoolFlag(rawPersist)
	}
	settingsMain, _, _ := rt.settings.GetMap(r.Context(), repo.SettingsKeyMain)

	var existingSub map[string]any
	if subID != "" && rt.data != nil {
		if existing, table, getErr := rt.data.GetResourceByID(r.Context(), subID); getErr == nil && existing != nil && table == "subscriptions" {
			existingSub = existing
		}
	}

	isLocalReq := (existingSub != nil && repo.IsLocalSubscriptionRecord(existingSub)) ||
		strings.EqualFold(trimmedStr(body, "sourceType"), "local")
	if !isLocalReq && !repo.IsValidRemoteSubscriptionURL(rawURL) {
		writeStandardError(w, http.StatusBadRequest, "Invalid or missing subscription URL", "INTERNAL_ERROR")
		return
	}

	subItem := map[string]any{}
	if existingSub != nil && shouldPersist {
		subItem = cloneMap(existingSub)
	} else if existingSub != nil {
		subItem = cloneMap(existingSub)
	}
	subItem["id"] = subID
	if isLocalReq {
		subItem["sourceType"] = "local"
		if rawContent, has := body["content"]; has {
			subItem["content"] = rawContent
		}
	} else {
		subItem["url"] = rawURL
	}
	for _, field := range []string{"customUserAgent", "customHeaders", "fetchProxy", "plusAsSpace"} {
		if v, ok := body[field]; ok {
			subItem[field] = v
		}
	}

	policy := rt.getOutboundPolicy()
	fetchOpts := subscription.FetchSubscriptionOptions{
		InsecureSkipVerify: toBoolFlag(settingsMain["skipCertVerify"]),
		AllowPrivate:       policy.AllowPrivate,
		Transport:          policy.Transport,
	}
	var res subscription.FetchSubscriptionResult
	if existingSub != nil && shouldPersist {
		fetchOpts.ForceRefresh = true
		fetchOpts.PersistRuntime = true
		res = subscription.ResolveSubscriptionWithCache(r.Context(), rt.cache, rt.data, subItem, fetchOpts)
	} else {
		res = subscription.FetchSubscription(r.Context(), subItem, fetchOpts)
	}

	lastUpdate := res.AttemptedAt
	if lastUpdate == "" {
		lastUpdate = res.UpdatedAt
	}

	if !res.Success || res.ProtectiveCache {
		failOut := map[string]any{
			"success":   false,
			"error":     res.Error,
			"errorType": "processing_error",
		}
		if existingSub != nil {
			failOut["protectiveCache"] = res.ProtectiveCache
			failOut["lastUpdate"] = lastUpdate
			if res.HTTPStatus > 0 {
				failOut["status"] = res.HTTPStatus
			}
			if res.ProtectiveCache {
				failOut["nodeCacheUpdatedAt"] = res.UpdatedAt
				failOut["nodeCacheCount"] = len(res.Nodes)
			}
		}
		writeJSON(w, http.StatusOK, failOut)
		return
	}

	dataOut := map[string]any{
		"nodeCount":    res.RealNodeCount,
		"userInfo":     res.UserInfo,
		"detectedName": res.DetectedName,
		"lastUpdate":   lastUpdate,
	}
	if existingSub != nil && toBoolFlag(subItem["enableNodeCache"]) {
		dataOut["nodeCacheUpdatedAt"] = res.UpdatedAt
		dataOut["nodeCacheCount"] = len(res.Nodes)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"data":    dataOut,
	})
}

var (
	htmlMetaTagRe = regexp.MustCompile(`(?is)<meta\b[^>]*>`)
	htmlAttrRe    = regexp.MustCompile(`(?is)([a-zA-Z_:][-a-zA-Z0-9_:.]*)\s*=\s*(?:"([^"]*)"|'([^']*)')`)
)

var nonAirportHostSuffixes = []string{
	"pages.dev",
	"workers.dev",
	"vercel.app",
	"netlify.app",
	"githubusercontent.com",
	"github.io",
	"gitlab.io",
	"r2.dev",
	"trafficmanager.net",
	"cloudfront.net",
	"herokuapp.com",
	"onrender.com",
	"trycloudflare.com",
	"cfargotunnel.com",
	"hf.space",
	"deno.dev",
	"fly.dev",
	"zeabur.app",
	"koyeb.app",
	"railway.app",
	"web.app",
	"firebaseapp.com",
	"azurewebsites.net",
}

var extraMultiLabelPublicSuffixes = map[string]bool{
	"eu.org":      true,
	"us.kg":       true,
	"dpdns.org":   true,
	"pp.ua":       true,
	"js.org":      true,
	"ddns.net":    true,
	"dynv6.net":   true,
	"cloudns.org": true,
	"cloudns.cc":  true,
	"cloudns.ch":  true,
	"cloudns.cl":  true,
	"cloudns.eu":  true,
	"cloudns.nz":  true,
	"cloudns.pro": true,
}

var noisyAirportExactTitles = map[string]bool{
	// SPA / framework boilerplate
	"react app":          true,
	"react-app":          true,
	"create react app":   true,
	"vite":               true,
	"vite app":           true,
	"vite-app":           true,
	"vite + react":       true,
	"vite + react + ts":  true,
	"vite + vue":         true,
	"vite + vue + ts":    true,
	"vite + svelte":      true,
	"vite + svelte + ts": true,
	"vite + ts":          true,
	"vite + preact":      true,
	"vite + lit":         true,
	"vite + solid":       true,
	"vue app":            true,
	"vue-app":            true,
	"vuejs":              true,
	"vue.js":             true,
	"next.js":            true,
	"nextjs":             true,
	"create next app":    true,
	"nuxt":               true,
	"nuxt.js":            true,
	"nuxtjs":             true,
	"nuxt app":           true,
	"svelte app":         true,
	"sveltekit":          true,
	"angular":            true,
	"angular app":        true,
	"webpack app":        true,
	"umi":                true,
	"umijs":              true,
	"ant design pro":     true,
	"astro":              true,
	"remix":              true,
	"solid app":          true,
	// Generic / placeholder titles
	"document":              true,
	"untitled":              true,
	"untitled document":     true,
	"untitled page":         true,
	"new page":              true,
	"blank":                 true,
	"about:blank":           true,
	"index":                 true,
	"home":                  true,
	"homepage":              true,
	"home page":             true,
	"main":                  true,
	"default":               true,
	"default page":          true,
	"test":                  true,
	"test page":             true,
	"welcome":               true,
	"hello world":           true,
	"coming soon":           true,
	"under construction":    true,
	"maintenance":           true,
	"login":                 true,
	"log in":                true,
	"sign in":               true,
	"signin":                true,
	"register":              true,
	"sign up":               true,
	"dashboard":             true,
	"admin":                 true,
	"panel":                 true,
	"console":               true,
	"portal":                true,
	"loading":               true,
	"please wait":           true,
	"redirecting":           true,
	"redirect":              true,
	"error":                 true,
	"forbidden":             true,
	"not found":             true,
	"unauthorized":          true,
	"bad gateway":           true,
	"service unavailable":   true,
	"gateway timeout":       true,
	"internal server error": true,
	"400":                   true,
	"401":                   true,
	"403":                   true,
	"404":                   true,
	"500":                   true,
	"502":                   true,
	"503":                   true,
	"504":                   true,
	"首页":                    true,
	"主页":                    true,
	"登录":                    true,
	"注册":                    true,
	"加载中":                   true,
	"正在加载":                  true,
	"跳转中":                   true,
	"正在跳转":                  true,
	"请稍候":                   true,
	"请稍等":                   true,
	"系统维护":                  true,
	"维护中":                   true,
	"错误":                    true,
	"页面不存在":                 true,
	"未找到页面":                 true,
	"访问被拒绝":                 true,
	"禁止访问":                  true,
	"无标题":                   true,
	"默认页":                   true,
	"测试页":                   true,
}

var noisyAirportSubstrings = []string{
	"just a moment",
	"attention required",
	"checking your browser",
	"one moment, please",
	"verify you are human",
	"ddos-guard",
	"cloudflare",
	"security check",
	"access denied",
	"request blocked",
	"captcha",
	"400 bad request",
	"401 unauthorized",
	"403 forbidden",
	"404 not found",
	"404 page not found",
	"page not found",
	"site not found",
	"500 internal server error",
	"502 bad gateway",
	"503 service",
	"504 gateway",
	"bad gateway",
	"service unavailable",
	"gateway time-out",
	"gateway timeout",
	"welcome to nginx",
	"nginx",
	"apache2",
	"apache http server",
	"openresty",
	"welcome to openresty",
	"iis windows server",
	"caddy",
	"traefik",
	"plesk",
	"cpanel",
	"bt-panel",
	"宝塔",
	"站点创建成功",
	"default web site page",
	"loading...",
	"redirecting...",
	"error",
}

func inferAirportRootDomain(host string) string {
	h := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	if h == "" || !strings.Contains(h, ".") || strings.Contains(h, ":") || net.ParseIP(h) != nil {
		return ""
	}
	for _, s := range nonAirportHostSuffixes {
		if h == s || strings.HasSuffix(h, "."+s) {
			return ""
		}
	}
	if extraMultiLabelPublicSuffixes[h] {
		return ""
	}
	parts := strings.Split(h, ".")
	if len(parts) >= 2 && extraMultiLabelPublicSuffixes[parts[len(parts)-2]+"."+parts[len(parts)-1]] {
		if len(parts) >= 3 {
			return strings.Join(parts[len(parts)-3:], ".")
		}
		return ""
	}
	if root, err := publicsuffix.EffectiveTLDPlusOne(h); err == nil && root != "" {
		return root
	}
	return ""
}

func isNoisyAirportTitle(title string) bool {
	t := strings.TrimSpace(title)
	if t == "" || utf8.RuneCountInString(t) > 60 {
		return true
	}
	lower := strings.ToLower(t)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "vite + ") {
		return true
	}
	exact := strings.TrimSpace(strings.TrimRight(lower, ".…!"))
	if exact == "" || noisyAirportExactTitles[exact] {
		return true
	}
	for _, noisy := range noisyAirportSubstrings {
		if strings.Contains(lower, noisy) {
			return true
		}
	}
	return false
}

func cleanHTMLText(raw string) string {
	return strings.Join(strings.Fields(html.UnescapeString(strings.TrimSpace(raw))), " ")
}

func extractAirportNameFromHTML(body string) string {
	if m := htmlTitleRe.FindStringSubmatch(body); len(m) == 2 {
		cand := cleanHTMLText(m[1])
		if !isNoisyAirportTitle(cand) {
			return cand
		}
	}

	head := body
	if len(head) > 64*1024 {
		head = head[:64*1024]
	}

	metaCandidates := make(map[string]string, 3)
	for _, tag := range htmlMetaTagRe.FindAllString(head, -1) {
		var propKey, nameKey, content string
		for _, match := range htmlAttrRe.FindAllStringSubmatch(tag, -1) {
			attrName := strings.ToLower(match[1])
			attrVal := match[2]
			if attrVal == "" {
				attrVal = match[3]
			}
			switch attrName {
			case "property":
				if propKey == "" {
					propKey = strings.ToLower(strings.TrimSpace(attrVal))
				}
			case "name":
				if nameKey == "" {
					nameKey = strings.ToLower(strings.TrimSpace(attrVal))
				}
			case "content":
				if content == "" {
					content = attrVal
				}
			}
		}
		cleaned := cleanHTMLText(content)
		if cleaned == "" {
			continue
		}
		for _, key := range []string{propKey, nameKey} {
			switch key {
			case "og:site_name", "application-name", "og:title":
				if _, exists := metaCandidates[key]; !exists {
					metaCandidates[key] = cleaned
				}
			}
		}
	}

	for _, key := range []string{"og:site_name", "application-name", "og:title"} {
		if cand := metaCandidates[key]; cand != "" && !isNoisyAirportTitle(cand) {
			return cand
		}
	}
	return ""
}

// 5. POST /api/detect-airport-name (admin)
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
	policy := rt.getOutboundPolicy()
	var u *url.URL
	if policy.AllowPrivate {
		u, err = url.Parse(rawURL)
	} else {
		u, err = netutil.ValidatePublicNetworkURL(rawURL)
	}
	if err != nil || u == nil || u.Hostname() == "" {
		writeJSON(w, http.StatusOK, map[string]any{"success": true, "name": "", "rootDomain": ""})
		return
	}
	host := u.Hostname()
	rootDomain := inferAirportRootDomain(host)
	candidates := []string{u.Scheme + "://" + host}
	if u.Port() != "" {
		candidates[0] = u.Scheme + "://" + host + ":" + u.Port()
	}
	if rootDomain != "" && rootDomain != strings.ToLower(host) {
		candidates = append(candidates, u.Scheme+"://"+rootDomain)
	}
	name := ""
	for _, target := range candidates {
		if req, reqErr := http.NewRequestWithContext(r.Context(), http.MethodGet, target, nil); reqErr == nil {
			req.Header.Set("User-Agent", "Mozilla/5.0")
			req.Header.Set("Accept", "text/html,application/xhtml+xml;q=0.9,*/*;q=0.8")
			if resp, fetchErr := netutil.SafeFetch(r.Context(), req, policy.ApplyToFetch(netutil.FetchOptions{
				Timeout: 5 * time.Second,
			})); fetchErr == nil {
				if resp.StatusCode < 200 || resp.StatusCode >= 400 {
					_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
					_ = resp.Body.Close()
					continue
				}
				ct := strings.ToLower(strings.TrimSpace(resp.Header.Get("Content-Type")))
				if ct != "" && !strings.Contains(ct, "text/html") && !strings.Contains(ct, "application/xhtml") {
					_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
					_ = resp.Body.Close()
					continue
				}
				b, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
				_ = resp.Body.Close()
				if cand := extractAirportNameFromHTML(string(b)); cand != "" {
					name = cand
					break
				}
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "name": name, "rootDomain": rootDomain})
}

// 6. POST /api/fetch-external-url (admin, GitHub allowlist + SSRF + max 10MB)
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
	policy := rt.getOutboundPolicy()
	if !policy.AllowPrivate {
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
	resp, err := netutil.SafeFetch(r.Context(), req, policy.ApplyToFetch(netutil.FetchOptions{
		Validator:    validator,
		MaxRedirects: 3,
		Timeout:      time.Duration(timeoutMs) * time.Millisecond,
	}))
	if err != nil {
		rt.writeInternalStandardError(w, r, http.StatusBadGateway, "tools.fetch_external_url", err, "Failed to fetch external URL", "INTERNAL_ERROR")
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
		rt.writeInternalStandardError(w, r, http.StatusInternalServerError, "tools.fetch_external_url.read", err, "Failed to read external response", "INTERNAL_ERROR")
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

// 7. POST /api/batch-update-nodes (admin, concurrency 4, no config_version bump)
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

	policy := rt.getOutboundPolicy()
	fetchRes := subscription.FetchSubscriptionsConcurrent(r.Context(), rt.cache, rt.data, targets, subscription.FetchSubscriptionOptions{
		UserAgent:          ua,
		Concurrency:        4,
		ForceRefresh:       true,
		PersistRuntime:     true,
		InsecureSkipVerify: toBoolFlag(settingsMain["skipCertVerify"]),
		AllowPrivate:       policy.AllowPrivate,
		Transport:          policy.Transport,
	})

	targetByID := indexByID(targets)
	outResults := make([]map[string]any, 0, len(fetchRes))
	okCount := 0
	totalNodes := 0
	for _, fr := range fetchRes {
		itemSuccess := fr.Success && !fr.ProtectiveCache
		attemptAt := fr.AttemptedAt
		if attemptAt == "" {
			attemptAt = fr.UpdatedAt
		}
		enableNodeCache := toBoolFlag(targetByID[fr.ID]["enableNodeCache"])
		if itemSuccess {
			okCount++
			totalNodes += fr.RealNodeCount
		}
		var errField any = nil
		if !itemSuccess {
			errField = fr.Error
		}
		itemOut := map[string]any{
			"subscriptionId":   fr.ID,
			"subscriptionName": fr.Name,
			"success":          itemSuccess,
			"protectiveCache":  fr.ProtectiveCache,
			"nodeCount":        fr.RealNodeCount,
			"userInfo":         fr.UserInfo,
			"error":            errField,
			"lastUpdated":      attemptAt,
		}
		if enableNodeCache && (itemSuccess || fr.ProtectiveCache) {
			itemOut["nodeCacheUpdatedAt"] = fr.UpdatedAt
			itemOut["nodeCacheCount"] = len(fr.Nodes)
		}
		outResults = append(outResults, itemOut)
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

// 8. POST /api/subscription-nodes (admin)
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
		if enabled, ok := profile["enabled"].(bool); ok && !enabled {
			writeJSON(w, http.StatusNotFound, map[string]any{"error": "订阅组已禁用"})
			return
		}
		searchParams := map[string]string{}
		if rawApply, exists := body["applyTransform"]; exists && !toBoolFlag(rawApply) {
			searchParams["__skipTransform"] = "1"
		}
		pipeline := rt.collectAndBuildSubscription(r.Context(), profile, settingsMain, searchParams, false)
		realIRs := make([]*core.NodeIR, 0, len(pipeline.NodeIRs))
		for _, ir := range pipeline.NodeIRs {
			if subscription.IsRealProxyNodeIR(ir) {
				realIRs = append(realIRs, ir)
			}
		}
		nodes := buildPreviewNodesListFromIRs(realIRs)
		writeJSON(w, http.StatusOK, map[string]any{
			"success":       true,
			"nodes":         nodes,
			"totalCount":    len(nodes),
			"stats":         buildPreviewStats(nodes),
			"userInfo":      pipeline.AggregatedUserInfo,
			"subscriptions": buildPreviewSubBreakdown(pipeline.SourceResults),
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
		if repo.IsManualNodeRecord(item) {
			var irs []*core.NodeIR
			if repo.IsRawConfigManualNode(item) {
				rawFmt := strings.ToLower(trimmedStr(item, "rawFormat"))
				rawCfg, _ := item["rawConfig"].(map[string]any)
				var ir *core.NodeIR
				switch rawFmt {
				case "clash":
					ir = core.ClashProxyToNodeIR(rawCfg, core.ParseNodeIROptions{ExtractMetadata: true})
				case "singbox-endpoint":
					ir = core.SingboxObjectToNodeIR(rawCfg, true)
				case "singbox-outbound":
					ir = core.SingboxObjectToNodeIR(rawCfg, false)
				}
				if ir != nil {
					if nm := trimmedStr(item, "name"); nm != "" {
						ir = core.SetNodeIRName(ir, nm)
					}
					irs = []*core.NodeIR{ir}
				}
			} else {
				rawURL := trimmedStr(item, "url")
				if nm := trimmedStr(item, "name"); nm != "" {
					rawURL = core.SetNodeName(rawURL, nm)
				}
				if ir := core.ParseURLToNodeIRRaw(rawURL); ir != nil {
					ir.SourceURL = rawURL
					irs = []*core.NodeIR{ir}
				}
			}
			nodes := buildPreviewNodesListFromIRs(irs)
			if len(nodes) > 0 {
				nodes[0]["enabled"] = item["enabled"] != false
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"success":       true,
				"nodes":         nodes,
				"totalCount":    len(nodes),
				"disabledCount": 0,
				"stats":         buildPreviewStats(nodes),
				"userInfo":      nil,
			})
			return
		}
		sub = item
	} else {
		sub = map[string]any{
			"url":             subURL,
			"plusAsSpace":     toBoolFlag(body["plusAsSpace"]),
			"fetchProxy":      body["fetchProxy"],
			"customHeaders":   body["customHeaders"],
			"customUserAgent": body["customUserAgent"],
			"exclude":         body["exclude"],
			"include":         body["include"],
		}
	}

	policy := rt.getOutboundPolicy()
	res := subscription.ResolveSubscriptionWithCache(r.Context(), rt.cache, rt.data, sub, subscription.FetchSubscriptionOptions{
		UserAgent:          ua,
		InsecureSkipVerify: toBoolFlag(settingsMain["skipCertVerify"]) || toBoolFlag(body["skipCertVerify"]),
		PersistRuntime:     subID != "",
		AllowPrivate:       policy.AllowPrivate,
		Transport:          policy.Transport,
	})
	if !res.Success {
		writeJSON(w, http.StatusOK, map[string]any{
			"success": false,
			"error":   res.Error,
			"nodes":   []any{},
		})
		return
	}
	previewIRs := make([]*core.NodeIR, 0, len(res.NodeIRs))
	for _, ir := range res.NodeIRs {
		if ir != nil {
			previewIRs = append(previewIRs, core.CloneNodeIR(ir))
		}
	}
	applyTransform := true
	if rawApply, exists := body["applyTransform"]; exists {
		applyTransform = toBoolFlag(rawApply)
	}
	if applyTransform {
		previewIRs = applyOperatorsIR(previewIRs, sub["operators"], &core.OperatorContext{
			SubName: trimmedStr(sub, "name"),
		})
	}
	if excl := trimmedStr(sub, "exclude"); excl != "" {
		previewIRs = core.ApplyFilterRulesIR(previewIRs, excl)
	}
	if incl := trimmedStr(sub, "include"); incl != "" {
		rs := core.BuildRuleSet(strings.Split(incl, "\n"), false)
		previewIRs = core.FilterNodesIR(previewIRs, rs, true)
	}
	disabledSet := toStringSet(sub["disabledNodes"])
	nodes := buildPreviewNodesListFromIRs(previewIRs)
	disabledCount := 0
	for i, ir := range previewIRs {
		isDisabled := false
		if len(disabledSet) > 0 && ir != nil {
			if ir.SourceURL != "" {
				if _, ok := disabledSet[ir.SourceURL]; ok {
					isDisabled = true
				}
			}
			if !isDisabled && ir.Name != "" {
				if _, ok := disabledSet[ir.Name]; ok {
					isDisabled = true
				}
			}
			if !isDisabled && ir.SourceURL != "" {
				for _, nm := range extractNodeMatchNames(ir.SourceURL) {
					if _, ok := disabledSet[nm]; ok {
						isDisabled = true
						break
					}
				}
			}
		}
		if isDisabled {
			disabledCount++
		}
		if i < len(nodes) {
			nodes[i]["enabled"] = !isDisabled
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success":       true,
		"nodes":         nodes,
		"totalCount":    len(nodes),
		"disabledCount": disabledCount,
		"stats":         buildPreviewStats(nodes),
		"userInfo":      res.UserInfo,
	})
}

// 9. POST /api/parse-subscription (admin, 5MB limit)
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
	irs, detectedFormat := core.ExtractNodesWithFormat(content)
	nodes := buildPreviewNodesListFromIRs(irs)
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"data": map[string]any{
			"nodes":          nodes,
			"totalCount":     len(nodes),
			"detectedFormat": detectedFormat,
			"stats":          buildPreviewStats(nodes),
		},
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

	tasks := make([]tcpingTarget, 0, len(rawTargets))
	taskURLs := make(map[string]string, len(rawTargets))
	for _, el := range rawTargets {
		m, ok := el.(map[string]any)
		if !ok {
			continue
		}
		id := trimmedStr(m, "id")
		host := trimmedStr(m, "host")
		rawURL := trimmedStr(m, "url")
		var port int
		if p, ok := repo.ToInt64(m["port"]); ok {
			port = int(p)
		}
		if (host == "" || port <= 0) && rawURL != "" {
			if ir := core.ParseURLToNodeIRRaw(rawURL); ir != nil {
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
		if rawURL != "" && taskURLs[id] == "" {
			taskURLs[id] = rawURL
		}
		tasks = append(tasks, tcpingTarget{ID: id, Host: strings.Trim(host, "[]"), Port: port})
	}

	includeEntry := toBoolFlag(body["includeEntry"])
	refreshEntry := toBoolFlag(body["refreshEntry"])

	var existingNodes map[string]map[string]any
	var entryInputs []inspectNodeInput
	if (includeEntry || refreshEntry) && rt.probe != nil && len(tasks) > 0 {
		taskIDs := make([]string, 0, len(tasks))
		seenIDs := make(map[string]struct{}, len(tasks))
		for _, task := range tasks {
			if task.ID == "" {
				continue
			}
			if _, ok := seenIDs[task.ID]; ok {
				continue
			}
			seenIDs[task.ID] = struct{}{}
			taskIDs = append(taskIDs, task.ID)
		}
		if len(taskIDs) > 0 {
			if rt.data != nil {
				existingNodes, _ = rt.data.GetNodesByIDs(r.Context(), taskIDs)
			}
			for _, id := range taskIDs {
				if nodeMap := existingNodes[id]; nodeMap != nil {
					prevNet, _ := nodeMap["network"].(map[string]any)
					if !refreshEntry && mapStr(prevNet, "ip") != "" {
						continue
					}
					rawURL := trimmedStr(nodeMap, "url")
					if rawURL == "" {
						rawURL = taskURLs[id]
					}
					if rawURL != "" {
						entryInputs = append(entryInputs, inspectNodeInput{ID: id, URL: rawURL})
					}
					continue
				}
				if rawURL := taskURLs[id]; rawURL != "" {
					entryInputs = append(entryInputs, inspectNodeInput{ID: id, URL: rawURL})
				}
			}
		}
	}

	var results map[string]map[string]any
	var entryResults map[string]map[string]any
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		results = rt.probe.Tcping(r.Context(), tasks, timeoutMs)
	}()
	if len(entryInputs) > 0 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			entryResults = rt.probe.InspectNodes(r.Context(), entryInputs, refreshEntry)
		}()
	}
	wg.Wait()

	testedAt := nowISO()
	for _, res := range results {
		res["testedAt"] = testedAt
	}

	persistedNetworks := make(map[string]any)
	for id, freshEntry := range entryResults {
		var prevNet map[string]any
		if nodeMap := existingNodes[id]; nodeMap != nil {
			prevNet, _ = nodeMap["network"].(map[string]any)
		}
		merged := mergeEntryNetworkWithExisting(freshEntry, prevNet, testedAt)
		if storageNet := cloneNetworkForStorage(merged); storageNet != nil {
			persistedNetworks[id] = storageNet
		}
	}

	shouldPersist := true
	if rawPersist, exists := body["persist"]; exists {
		shouldPersist = toBoolFlag(rawPersist)
	}
	persistedCount := 0
	if shouldPersist && rt.data != nil {
		patches := make([]repo.NodeRuntimePatch, 0, len(results))
		for id, res := range results {
			probeMap := map[string]any{
				"status":   strVal(res, "status"),
				"latency":  res["latency"],
				"mode":     "tcping",
				"testedAt": testedAt,
			}
			if msg := strVal(res, "message"); msg != "" {
				probeMap["message"] = msg
			}
			storageNet, _ := persistedNetworks[id].(map[string]any)
			patches = append(patches, repo.NodeRuntimePatch{
				ID:      id,
				Probe:   probeMap,
				Network: storageNet,
			})
		}
		if rt.data.BatchUpdateNodeRuntime(r.Context(), patches) == nil {
			persistedCount = len(patches)
		}
	}

	respBody := map[string]any{
		"success":        true,
		"results":        results,
		"count":          len(results),
		"testedAt":       testedAt,
		"persistedCount": persistedCount,
	}
	if len(persistedNetworks) > 0 {
		respBody["networks"] = persistedNetworks
	}
	writeJSON(w, http.StatusOK, respBody)
}

// Handle POST /api/nodes/inspect: max 200 nodes, DoH DNS (6h cache) + ip-api batch (24h cache) + CDN/Relay/Direct classification + SQLite persistence.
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
	shouldPersist := true
	if rawPersist, exists := body["persist"]; exists {
		shouldPersist = toBoolFlag(rawPersist)
	}

	inputs := make([]inspectNodeInput, 0, len(rawNodes))
	nodeIDs := make([]string, 0, len(rawNodes))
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
		inputs = append(inputs, inspectNodeInput{ID: id, URL: rawURL})
		nodeIDs = append(nodeIDs, id)
	}

	var existingNodes map[string]map[string]any
	if rt.data != nil && len(nodeIDs) > 0 {
		existingNodes, _ = rt.data.GetNodesByIDs(r.Context(), nodeIDs)
	}

	rawResults := rt.probe.InspectNodes(r.Context(), inputs, forceRefresh)
	now := nowISO()
	results := make(map[string]map[string]any, len(rawResults))
	patches := make([]repo.NodeRuntimePatch, 0, len(rawResults))
	for id, fresh := range rawResults {
		var prevNet map[string]any
		if nodeMap := existingNodes[id]; nodeMap != nil {
			prevNet, _ = nodeMap["network"].(map[string]any)
		}
		merged := mergeEntryNetworkWithExisting(fresh, prevNet, now)
		merged["id"] = id
		results[id] = merged
		if shouldPersist && existingNodes[id] != nil {
			patches = append(patches, repo.NodeRuntimePatch{
				ID:      id,
				Network: cloneNetworkForStorage(merged),
			})
		}
	}
	if shouldPersist && rt.data != nil && len(patches) > 0 {
		_ = rt.data.BatchUpdateNodeRuntime(r.Context(), patches)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"results": results,
		"count":   len(results),
	})
}

func ensureUniqueExportProxyName(baseName string, used map[string]struct{}) string {
	trimmed := strings.TrimSpace(baseName)
	if trimmed == "" {
		trimmed = "Node"
	}
	if _, exists := used[trimmed]; !exists {
		used[trimmed] = struct{}{}
		return trimmed
	}
	for suffix := 2; ; suffix++ {
		candidate := fmt.Sprintf("%s %d", trimmed, suffix)
		if _, exists := used[candidate]; !exists {
			used[candidate] = struct{}{}
			return candidate
		}
	}
}

// POST /api/tools/parse-node (admin session or public when public page is enabled)
func (rt *Router) handleToolsParseNode(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeStandardError(w, http.StatusMethodNotAllowed, "Method Not Allowed", "INTERNAL_ERROR")
		return
	}
	isAdmin := rt.auth != nil && rt.auth.AuthenticateRequest(r.Context(), r).Authenticated
	if !isAdmin {
		if _, allowed := rt.checkPublicAPIAccess(w, r); !allowed {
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
	}

	body, err := readJSONWithLimit(w, r, maxNormalBodyBytes)
	if err != nil {
		writeBodyReadFail(w, err, "Invalid JSON format")
		return
	}
	rawURL := trimmedStr(body, "url")
	rawFormat := strings.ToLower(trimmedStr(body, "rawFormat"))
	rawCfg, _ := body["rawConfig"].(map[string]any)
	fallbackName := trimmedStr(body, "name")

	var ir *core.NodeIR
	if rawFormat != "" && len(rawCfg) > 0 {
		switch rawFormat {
		case "clash":
			ir = core.ClashProxyToNodeIR(rawCfg, core.ParseNodeIROptions{Validate: core.BoolPtr(false)})
		case "singbox-endpoint":
			ir = core.SingboxObjectToNodeIR(rawCfg, true)
		case "singbox-outbound":
			ir = core.SingboxObjectToNodeIR(rawCfg, false)
		}
		if ir == nil {
			writeJSON(w, http.StatusOK, map[string]any{"success": true, "data": map[string]any{"parsed": false}})
			return
		}
		if fallbackName != "" {
			ir = core.SetNodeIRName(ir, fallbackName)
		}
	} else {
		if rawURL == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "URL or rawConfig is required"})
			return
		}
		if subscription.IsClashUnsupportedURL(rawURL) {
			writeJSON(w, http.StatusOK, map[string]any{"success": true, "data": map[string]any{"parsed": false}})
			return
		}
		ir = core.ParseURLToNodeIR(rawURL, core.ParseNodeIROptions{Validate: core.BoolPtr(false)})
		if ir == nil {
			writeJSON(w, http.StatusOK, map[string]any{"success": true, "data": map[string]any{"parsed": false}})
			return
		}
	}

	proxyMap := core.NodeIRToClashProxy(ir, core.ClashProxyOptions{StripMetadata: true})
	if proxyMap == nil && len(ir.RawConfig) > 0 {
		// Fall back to displaying the native rawConfig (e.g., sing-box-only endpoint like tailscale).
		rawMap := core.CloneRawMap(ir.RawConfig)
		if fallbackName != "" {
			if strings.HasPrefix(ir.RawFormat, "singbox-") {
				rawMap["tag"] = fallbackName
			} else {
				rawMap["name"] = fallbackName
			}
		}
		om := subscription.ClashProxyToOrderedMap(rawMap)
		yamlStr, _ := subscription.MarshalYAML(om, subscription.YAMLMarshalOpts{})
		writeJSON(w, http.StatusOK, map[string]any{
			"success": true,
			"data": map[string]any{
				"parsed":    true,
				"name":      ir.Name,
				"protocol":  strings.ToUpper(ir.Protocol),
				"server":    ir.Server,
				"port":      ir.Port,
				"rawFormat": ir.RawFormat,
				"proxy":     om,
				"yaml":      strings.TrimSpace(subscription.CleanControlChars(yamlStr)),
			},
		})
		return
	}
	if proxyMap == nil {
		writeJSON(w, http.StatusOK, map[string]any{"success": true, "data": map[string]any{"parsed": false}})
		return
	}
	if fallbackName != "" {
		proxyMap["name"] = fallbackName
	}
	om := subscription.ClashProxyToOrderedMap(proxyMap)
	yamlStr, _ := subscription.MarshalYAML(om, subscription.YAMLMarshalOpts{})

	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"data": map[string]any{
			"parsed":    true,
			"name":      strVal(proxyMap, "name"),
			"protocol":  strings.ToUpper(strVal(proxyMap, "type")),
			"server":    strVal(proxyMap, "server"),
			"port":      proxyMap["port"],
			"rawFormat": ir.RawFormat,
			"proxy":     om,
			"yaml":      strings.TrimSpace(subscription.CleanControlChars(yamlStr)),
		},
	})
}

// POST /api/tools/export-clash (admin, 5MB limit)
func (rt *Router) handleToolsExportClash(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeStandardError(w, http.StatusMethodNotAllowed, "Method Not Allowed", "INTERNAL_ERROR")
		return
	}
	body, err := readJSONWithLimit(w, r, maxLargeBodyBytes)
	if err != nil {
		writeBodyReadFail(w, err, "Invalid JSON format")
		return
	}

	syncNodeName := true
	if rawSync, exists := body["syncNodeName"]; exists {
		syncNodeName = toBoolFlag(rawSync)
	}
	rawNodes, _ := body["nodes"].([]any)

	proxies := make([]*subscription.OrderedMap, 0, len(rawNodes))
	usedNames := make(map[string]struct{}, len(rawNodes))
	skippedNames := make([]string, 0)

	for _, el := range rawNodes {
		item, ok := el.(map[string]any)
		if !ok {
			continue
		}
		rawURL := trimmedStr(item, "url")
		rawFmt := strings.ToLower(trimmedStr(item, "rawFormat"))
		rawCfg, _ := item["rawConfig"].(map[string]any)
		nodeName := trimmedStr(item, "name")
		skipLabel := nodeName
		if skipLabel == "" {
			if len(rawURL) > 32 {
				skipLabel = rawURL[:32]
			} else if rawURL != "" {
				skipLabel = rawURL
			} else {
				skipLabel = rawFmt
			}
		}

		var ir *core.NodeIR
		if rawFmt != "" && len(rawCfg) > 0 {
			switch rawFmt {
			case "clash":
				ir = core.ClashProxyToNodeIR(rawCfg, core.ParseNodeIROptions{Validate: core.BoolPtr(false)})
			case "singbox-endpoint":
				ir = core.SingboxObjectToNodeIR(rawCfg, true)
			case "singbox-outbound":
				ir = core.SingboxObjectToNodeIR(rawCfg, false)
			}
		} else {
			if rawURL == "" {
				continue
			}
			if subscription.IsClashUnsupportedURL(rawURL) {
				skippedNames = append(skippedNames, skipLabel)
				continue
			}
			ir = core.ParseURLToNodeIR(rawURL, core.ParseNodeIROptions{Validate: core.BoolPtr(false)})
		}
		if ir == nil {
			skippedNames = append(skippedNames, skipLabel)
			continue
		}
		proxyMap := core.NodeIRToClashProxy(ir, core.ClashProxyOptions{StripMetadata: true})
		if proxyMap == nil {
			skippedNames = append(skippedNames, skipLabel)
			continue
		}
		desiredName := strVal(proxyMap, "name")
		if syncNodeName && nodeName != "" {
			desiredName = nodeName
		}
		proxyMap["name"] = ensureUniqueExportProxyName(desiredName, usedNames)
		proxies = append(proxies, subscription.ClashProxyToOrderedMap(proxyMap))
	}

	yamlStr := ""
	if len(proxies) > 0 {
		cfg := subscription.NewOrderedMap(subscription.OrderedKV{Key: "proxies", Value: proxies})
		rendered, _ := subscription.MarshalYAML(cfg, subscription.YAMLMarshalOpts{})
		yamlStr = strings.TrimSpace(subscription.CleanControlChars(rendered))
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"data": map[string]any{
			"yaml":          yamlStr,
			"exportedCount": len(proxies),
			"skippedCount":  len(skippedNames),
			"skippedNames":  skippedNames,
		},
	})
}
