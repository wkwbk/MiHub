package api

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/netutil"
	"github.com/wkwbk/MiHub/internal/repo"
)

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
	policy := rt.getOutboundPolicy()
	resp, err := netutil.SafeFetch(r.Context(), req, policy.ApplyToFetch(netutil.FetchOptions{
		Timeout: time.Duration(timeoutMs) * time.Millisecond,
	}))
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
	status, _, err := rt.sinkDoJSON(r.Context(), sinkConfig{APIURL: apiURL, APIToken: apiToken}, http.MethodGet, apiURL+"/api/link/list?limit=1", nil)
	if err != nil {
		writeFailMessage(w, http.StatusBadRequest, "连接 Sink 服务失败: "+err.Error())
		return
	}
	if status == 401 || status == 403 {
		writeFailMessage(w, http.StatusBadRequest, "Sink Token 验证失败，请检查 NUXT_SITE_TOKEN 是否正确")
		return
	}
	if status < 200 || status >= 300 {
		writeFailMessage(w, http.StatusBadGateway, fmt.Sprintf("Sink 服务返回异常: HTTP %d", status))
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

	profileID := trimmedStr(body, "profileId")
	resolvedProfileID := profileID
	if profileID != "" {
		if p, found, pErr := rt.data.GetProfileByID(r.Context(), profileID); pErr == nil && found && p != nil {
			if realID := trimmedStr(p, "id"); realID != "" {
				resolvedProfileID = realID
			}
		}
	}

	shareID := trimmedStr(body, "shareId")
	payloadMap := map[string]string{"url": targetURL}
	if slug != "" {
		payloadMap["slug"] = slug
	}
	if comment := profileShortLinkComment(resolvedProfileID); comment != "" {
		if shareID != "" {
			comment += ":share:" + shareID
		}
		payloadMap["comment"] = comment
	} else if shareID != "" {
		payloadMap["comment"] = "mihub:share:" + shareID
	}
	status, respData, err := rt.sinkDoJSON(r.Context(), sinkConfig{APIURL: apiURL, APIToken: apiToken}, http.MethodPost, apiURL+"/api/link/create", payloadMap)
	if err != nil {
		writeFailMessage(w, http.StatusBadRequest, "连接 Sink 服务失败: "+err.Error())
		return
	}
	if status == 401 || status == 403 {
		writeFailMessage(w, http.StatusBadRequest, "Sink Token 无效或已过期")
		return
	}
	if status == 409 {
		writeFailMessage(w, http.StatusConflict, fmt.Sprintf("自定义后缀 %q 已被占用", slug))
		return
	}
	if status < 200 || status >= 300 {
		detail := trimmedStr(respData, "message")
		if detail == "" {
			detail = trimmedStr(respData, "error")
		}
		lowerDetail := strings.ToLower(detail)
		if strings.Contains(lowerDetail, "exist") ||
			strings.Contains(lowerDetail, "conflict") ||
			strings.Contains(lowerDetail, "duplicate") ||
			strings.Contains(lowerDetail, "already") {
			writeFailMessage(w, http.StatusConflict, fmt.Sprintf("自定义后缀 %q 已被占用", slug))
			return
		}
		msg := fmt.Sprintf("Sink 服务返回错误 (HTTP %d)", status)
		if detail != "" {
			msg += ": " + detail
		}
		writeFailMessage(w, http.StatusBadGateway, msg)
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
	var updatedProfile map[string]any
	if resolvedProfileID != "" {
		_ = rt.data.UpsertProfileShortLink(r.Context(), repo.ProfileShortLinkRecord{
			ProfileID: resolvedProfileID,
			Slug:      resolvedSlug,
			ShortURL:  shortURL,
			TargetURL: targetURL,
			APIURL:    apiURL,
		})
	}
	if toBoolFlag(body["saveToProfile"]) && profileID != "" {
		if ok, err := rt.data.UpdateProfileShortLink(r.Context(), profileID, shortURL); err == nil && ok {
			savedToProfile = true
			if p, found, pErr := rt.data.GetProfileByID(r.Context(), profileID); pErr == nil && found {
				updatedProfile = p
			}
		}
	}
	out := map[string]any{
		"success":        true,
		"shortUrl":       shortURL,
		"slug":           resolvedSlug,
		"url":            targetURL,
		"savedToProfile": savedToProfile,
	}
	if updatedProfile != nil {
		out["profile"] = rt.enrichProfilePayload(r.Context(), updatedProfile)
	}
	writeJSON(w, http.StatusOK, out)
}
