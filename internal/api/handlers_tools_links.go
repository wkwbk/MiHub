package api

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/wkwbk/MiHub/internal/repo"
)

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
	incoming, _ := body["shortLink"].(map[string]any)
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
		writeFailMessage(w, http.StatusBadRequest, "Sink Token 验证失败，请检查 SINK_SITE_TOKEN 是否正确")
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

	userID := trimmedStr(body, "userId")

	resolvedUserID := userID
	if resolvedUserID != "" {
		if sub, found, sErr := rt.data.GetUserSubscriptionByUserID(r.Context(), resolvedUserID); sErr == nil && found && sub != nil {
			resolvedUserID = sub.UserID
		}
	}

	payloadMap := map[string]any{
		"url":  targetURL,
		"tags": []string{sinkManagedTag},
	}
	if slug != "" {
		payloadMap["slug"] = slug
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
	}
	if resolvedSlug == "" {
		writeFailMessage(w, http.StatusBadGateway, "Sink 未返回有效的短链后缀")
		return
	}
	shortURL := apiURL + "/" + resolvedSlug

	savedToUser := false
	if resolvedUserID != "" {
		_ = rt.data.UpsertUserShortLink(r.Context(), repo.UserShortLinkRecord{
			UserID:    resolvedUserID,
			Slug:      resolvedSlug,
			ShortURL:  shortURL,
			TargetURL: targetURL,
			APIURL:    apiURL,
		})
	}
	if toBoolFlag(body["saveToUser"]) && resolvedUserID != "" {
		if ok, err := rt.data.UpdateUserSubscriptionShortLink(r.Context(), resolvedUserID, shortURL); err == nil && ok {
			savedToUser = true
		}
	}
	out := map[string]any{
		"success":     true,
		"shortUrl":    shortURL,
		"slug":        resolvedSlug,
		"url":         targetURL,
		"userId":      resolvedUserID,
		"savedToUser": savedToUser,
	}
	writeJSON(w, http.StatusOK, out)
}

// 13. POST /api/shortlink/delete (admin, deletes Sink short link and local user tracking record)
func (rt *Router) handleShortlinkDelete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeStandardError(w, http.StatusMethodNotAllowed, "Method Not Allowed", "INTERNAL_ERROR")
		return
	}
	body, err := readJSONWithLimit(w, r, maxNormalBodyBytes)
	if err != nil {
		writeBodyReadFail(w, err, "请求格式错误")
		return
	}
	slug := trimmedStr(body, "slug")
	if slug == "" || !shortSlugRe.MatchString(slug) {
		writeFailMessage(w, http.StatusBadRequest, "短链后缀无效")
		return
	}

	cfg, _, sinkEnabled := rt.resolveActiveSinkConfig(r.Context())
	reqAPIURL := ""
	if rawAPI := trimmedStr(body, "apiUrl"); rawAPI != "" {
		if norm, normErr := normalizeSinkAPIURL(rawAPI); normErr == nil {
			reqAPIURL = norm
		} else {
			reqAPIURL = strings.TrimRight(rawAPI, "/")
		}
	}
	effectiveAPIURL := reqAPIURL
	if effectiveAPIURL == "" && sinkEnabled {
		effectiveAPIURL = cfg.APIURL
	}

	if sinkEnabled && (reqAPIURL == "" || strings.EqualFold(reqAPIURL, cfg.APIURL)) {
		if err := rt.sinkDeleteLink(r.Context(), cfg, slug); err != nil {
			writeFailMessage(w, http.StatusBadGateway, "删除 Sink 短链失败: "+err.Error())
			return
		}
	}

	if effectiveAPIURL != "" {
		_ = rt.data.DeleteUserShortLinkBySlug(r.Context(), effectiveAPIURL, slug)
	}

	userID := trimmedStr(body, "userId")
	primaryShortURL := ""
	if userID != "" {
		if sub, found, sErr := rt.data.GetUserSubscriptionByUserID(r.Context(), userID); sErr == nil && found && sub != nil {
			primaryShortURL = sub.ShortLink
			trimmedPrimary := strings.TrimSpace(sub.ShortLink)
			matchesPrimary := (effectiveAPIURL != "" && strings.EqualFold(extractSlugFromShortURL(trimmedPrimary, effectiveAPIURL), slug)) ||
				strings.HasSuffix(strings.ToLower(trimmedPrimary), "/"+strings.ToLower(slug))
			if matchesPrimary {
				nextPrimary := ""
				if rem, rErr := rt.data.ListUserShortLinksByUserIDs(r.Context(), []string{userID}); rErr == nil {
					for _, rec := range rem {
						if strings.TrimSpace(rec.ShortURL) != "" {
							nextPrimary = strings.TrimSpace(rec.ShortURL)
							break
						}
					}
				}
				_, _ = rt.data.UpdateUserSubscriptionShortLink(r.Context(), userID, nextPrimary)
				primaryShortURL = nextPrimary
			}
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"success":   true,
		"slug":      slug,
		"shortLink": primaryShortURL,
	})
}
