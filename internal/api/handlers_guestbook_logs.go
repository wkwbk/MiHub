package api

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/wkwbk/MiHub/internal/auth"
	"github.com/wkwbk/MiHub/internal/repo"
)

func (rt *Router) checkPublicAPIAccess(w http.ResponseWriter, r *http.Request) (map[string]any, bool) {
	settingsMain, _, err := rt.settings.GetMap(r.Context(), repo.SettingsKeyMain)
	if err != nil {
		settingsMain = map[string]any{}
	}
	if parseBoolOrDefault(settingsMain, "enablePublicPage", true) {
		return settingsMain, true
	}
	if rt.auth.AuthenticateRequest(r.Context(), r).Authenticated {
		return settingsMain, true
	}
	writeJSON(w, http.StatusNotFound, map[string]any{"success": false, "error": "Not Found"})
	return nil, false
}

// =========================================================================
// Guestbook: /api/public/guestbook (public) & /api/guestbook/manage (admin)
// =========================================================================

func (rt *Router) handlePublicGuestbook(w http.ResponseWriter, r *http.Request) {
	settingsMain, allowed := rt.checkPublicAPIAccess(w, r)
	if !allowed {
		return
	}
	gbCfg, _ := settingsMain["guestbook"].(map[string]any)
	gbEnabled := gbCfg != nil && toBoolFlag(gbCfg["enabled"])

	switch r.Method {
	case http.MethodGet:
		if !gbEnabled {
			writeJSON(w, http.StatusOK, map[string]any{
				"success":  false,
				"message":  "留言板功能未启用",
				"data":     []any{},
				"disabled": true,
			})
			return
		}
		msgs, err := rt.guestbook.ListRecent(r.Context(), 500)
		if err != nil {
			rt.writeInternalFailMessage(w, r, "guestbook.public_list", err, "加载留言失败")
			return
		}
		visible := make([]map[string]any, 0, len(msgs))
		for _, m := range msgs {
			if !toBoolFlag(m["isVisible"]) {
				continue
			}
			visible = append(visible, map[string]any{
				"id":        m["id"],
				"nickname":  m["nickname"],
				"content":   m["content"],
				"type":      m["type"],
				"status":    m["status"],
				"createdAt": m["createdAt"],
				"reply":     m["reply"],
				"replyAt":   m["replyAt"],
			})
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"success": true,
			"data":    visible,
			"config":  map[string]any{"enabled": true},
		})

	case http.MethodPost:
		if !gbEnabled {
			writeFailMessage(w, http.StatusForbidden, "留言板功能未启用")
			return
		}
		body, err := readJSONWithLimit(w, r, maxSmallBodyBytes)
		if err != nil {
			writeBodyReadFail(w, err, "请求格式错误")
			return
		}
		resolvedTS := auth.ResolveTurnstileConfig(settingsMain, rt.auth.TurnstileEnv())
		if resolvedTS.EnableForGuestbook {
			token := trimmedStr(body, "turnstileToken")
			res := rt.auth.VerifyTurnstileToken(r.Context(), token, clientIPSimple(r), resolvedTS.SecretKey)
			if !res.Success {
				errMsg := res.Error
				if errMsg == "" {
					errMsg = "人机验证失败"
				}
				writeFailMessage(w, http.StatusBadRequest, errMsg)
				return
			}
		}

		content := trimmedStr(body, "content")
		if content == "" {
			writeFailMessage(w, http.StatusBadRequest, "留言内容不能为空")
			return
		}
		if len([]rune(content)) > 500 {
			writeFailMessage(w, http.StatusBadRequest, "留言内容不能超过 500 个字符")
			return
		}
		allowAnon := true
		if gbCfg != nil && gbCfg["allowAnonymous"] != nil {
			allowAnon = toBoolFlag(gbCfg["allowAnonymous"])
		}
		nickname := trimmedStr(body, "nickname")
		if !allowAnon && nickname == "" {
			writeFailMessage(w, http.StatusBadRequest, "请填写昵称")
			return
		}
		if nickname == "" {
			nickname = "匿名用户"
		}
		if runes := []rune(nickname); len(runes) > 20 {
			nickname = string(runes[:20])
		}
		msgType := trimmedStr(body, "type")
		if msgType == "" {
			msgType = "general"
		}
		requireAudit := gbCfg != nil && toBoolFlag(gbCfg["requireAudit"])
		isVisible := !requireAudit

		newMsg := map[string]any{
			"id":        randomUUID(),
			"nickname":  nickname,
			"content":   content,
			"type":      msgType,
			"createdAt": nowISO(),
			"status":    "pending",
			"isVisible": isVisible,
			"reply":     nil,
			"replyAt":   nil,
		}
		if err := rt.guestbook.Upsert(r.Context(), newMsg); err != nil {
			rt.writeInternalFailMessage(w, r, "guestbook.public_submit", err, "提交留言失败")
			return
		}
		settingsCopy := cloneMap(settingsMain)
		rt.submitAsyncTask(func(ctx context.Context) {
			visLabel := "🟢 已显示"
			if !isVisible {
				visLabel = "🔴 待审核"
			}
			htmlMsg := fmt.Sprintf(
				"<b>💬 收到新的留言板消息</b>\n昵称: <code>%s</code>\n类型: <code>%s</code>\n状态: %s\n内容: %s",
				html.EscapeString(nickname), html.EscapeString(msgType), visLabel, html.EscapeString(content),
			)
			plainMsg := fmt.Sprintf("昵称: %s\n类型: %s\n状态: %s\n内容: %s", nickname, msgType, visLabel, content)
			_ = rt.DispatchPanelNotification(ctx, settingsCopy, "guestbook", "收到新的留言板消息", htmlMsg, plainMsg)
		})
		msg := "留言提交成功"
		if !isVisible {
			msg = "留言提交成功，等待管理员审核"
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"success": true,
			"message": msg,
			"data":    newMsg,
		})

	default:
		writeFailMessage(w, http.StatusMethodNotAllowed, "Method Not Allowed")
	}
}

func (rt *Router) handleGuestbookManage(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		msgs, err := rt.guestbook.ListRecent(r.Context(), 500)
		if err != nil {
			rt.writeInternalFailMessage(w, r, "guestbook.manage_list", err, "加载留言失败")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"success": true,
			"data":    msgs,
		})

	case http.MethodPost:
		body, err := readJSONWithLimit(w, r, maxSmallBodyBytes)
		if err != nil {
			writeBodyReadFail(w, err, "请求格式错误")
			return
		}
		id := trimmedStr(body, "id")
		action := trimmedStr(body, "action")
		msg, found, err := rt.guestbook.GetByID(r.Context(), id)
		if err != nil {
			rt.writeInternalFailMessage(w, r, "guestbook.manage_get", err, "读取留言失败")
			return
		}
		if !found || msg == nil {
			writeFailMessage(w, http.StatusNotFound, "留言不存在")
			return
		}
		switch action {
		case "delete":
			if err := rt.guestbook.Delete(r.Context(), id); err != nil {
				rt.writeInternalFailMessage(w, r, "guestbook.manage_delete", err, "删除留言失败")
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"success": true,
				"message": "操作成功",
				"data":    msg,
			})
		case "reply":
			msg["reply"] = strVal(body, "replyContent")
			msg["replyAt"] = nowISO()
			msg["status"] = "replied"
			msg["isVisible"] = true
			if err := rt.guestbook.Upsert(r.Context(), msg); err != nil {
				rt.writeInternalFailMessage(w, r, "guestbook.manage_reply", err, "回复留言失败")
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"success": true, "message": "操作成功", "data": msg})
		case "toggle":
			nextVisible := !toBoolFlag(msg["isVisible"])
			msg["isVisible"] = nextVisible
			if nextVisible && strVal(msg, "status") == "pending" {
				msg["status"] = "approved"
			}
			if err := rt.guestbook.Upsert(r.Context(), msg); err != nil {
				rt.writeInternalFailMessage(w, r, "guestbook.manage_toggle", err, "更新留言状态失败")
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"success": true, "message": "操作成功", "data": msg})
		case "status":
			if st := trimmedStr(body, "status"); st != "" {
				msg["status"] = st
			}
			if err := rt.guestbook.Upsert(r.Context(), msg); err != nil {
				rt.writeInternalFailMessage(w, r, "guestbook.manage_status", err, "更新留言状态失败")
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"success": true, "message": "操作成功", "data": msg})
		default:
			writeFailMessage(w, http.StatusBadRequest, "未知操作")
		}

	default:
		writeFailMessage(w, http.StatusMethodNotAllowed, "Method Not Allowed")
	}
}

// =========================================================================
// Access Logs: GET/DELETE /api/logs (admin auth)
// =========================================================================

func (rt *Router) handleLogs(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		var settingsMain map[string]any
		if rt.settings != nil {
			settingsMain, _, _ = rt.settings.GetMap(r.Context(), repo.SettingsKeyMain)
		}
		maxRows, maxAge := repo.ResolveAccessLogRetention(settingsMain)
		q := r.URL.Query()
		limit := maxRows
		if rawLimit := strings.TrimSpace(q.Get("limit")); rawLimit != "" {
			if n, convErr := strconv.Atoi(rawLimit); convErr == nil && n > 0 && n < limit {
				limit = n
			}
		}
		logs, err := rt.accessLogs.ListRecent(r.Context(), limit, maxAge)
		if err != nil {
			rt.writeInternalStandardError(w, r, http.StatusInternalServerError, "logs.list", err, "Failed to load access logs", "INTERNAL_ERROR")
			return
		}
		filterShareID := strings.TrimSpace(q.Get("shareId"))
		filterShareRemark := strings.ToLower(strings.TrimSpace(q.Get("shareRemark")))
		filterStatus := strings.ToLower(strings.TrimSpace(q.Get("status")))
		if filterShareID != "" || filterShareRemark != "" || filterStatus != "" {
			filtered := make([]map[string]any, 0, len(logs))
			for _, item := range logs {
				if filterShareID != "" && trimmedStr(item, "shareId") != filterShareID {
					continue
				}
				if filterShareRemark != "" && !strings.Contains(strings.ToLower(trimmedStr(item, "shareRemark")), filterShareRemark) {
					continue
				}
				if filterStatus != "" && !strings.EqualFold(trimmedStr(item, "status"), filterStatus) {
					continue
				}
				filtered = append(filtered, item)
			}
			logs = filtered
		}
		w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate, proxy-revalidate")
		writeJSON(w, http.StatusOK, map[string]any{
			"success": true,
			"data":    logs,
		})

	case http.MethodDelete:
		q := r.URL.Query()
		profileID := strings.TrimSpace(q.Get("profileId"))
		profileName := strings.TrimSpace(q.Get("profileName"))
		if err := rt.accessLogs.Clear(r.Context(), profileID, profileName); err != nil {
			rt.writeInternalStandardError(w, r, http.StatusInternalServerError, "logs.clear", err, "Failed to clear access logs", "INTERNAL_ERROR")
			return
		}
		if err := rt.data.ResetProfileDownloadCounts(r.Context(), profileID); err != nil {
			rt.writeInternalStandardError(w, r, http.StatusInternalServerError, "logs.reset_counts", err, "Failed to reset download counts", "INTERNAL_ERROR")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"success": true})

	default:
		writeStandardError(w, http.StatusMethodNotAllowed, "Method Not Allowed", "INTERNAL_ERROR")
	}
}

// =========================================================================
// Error Reports: POST /api/system/error-report (public, rate-limited + deduped)
// =========================================================================

type errorReportLimiter struct {
	mu           sync.Mutex
	fingerprints map[string]time.Time
	windowHits   []time.Time
}

func newErrorReportLimiter() *errorReportLimiter {
	return &errorReportLimiter{
		fingerprints: make(map[string]time.Time),
	}
}

func (l *errorReportLimiter) Allow(fp string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	for k, exp := range l.fingerprints {
		if now.After(exp) {
			delete(l.fingerprints, k)
		}
	}
	if exp, exists := l.fingerprints[fp]; exists && now.Before(exp) {
		return false
	}
	cutoff := now.Add(-60 * time.Second)
	kept := l.windowHits[:0]
	for _, ts := range l.windowHits {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	l.windowHits = kept
	if len(l.windowHits) >= 6 {
		return false
	}
	l.fingerprints[fp] = now.Add(10 * time.Minute)
	l.windowHits = append(l.windowHits, now)
	return true
}

func clampStr(s string, maxRunes int) string {
	r := []rune(s)
	if len(r) > maxRunes {
		return string(r[:maxRunes])
	}
	return s
}

func clientIPSimple(r *http.Request) string {
	return clampStr(auth.ClientIP(r), 100)
}

func (rt *Router) handleSystemErrorReport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeStandardError(w, http.StatusMethodNotAllowed, "Method Not Allowed", "INTERNAL_ERROR")
		return
	}
	body, err := readJSONWithLimit(w, r, maxSmallBodyBytes)
	if err != nil {
		writeBodyReadFail(w, err, "Invalid JSON")
		return
	}
	msg := clampStr(trimmedStr(body, "message"), 500)
	if msg == "" {
		msg = "Unknown error"
	}
	ctxStr := clampStr(trimmedStr(body, "context"), 200)
	errURL := clampStr(trimmedStr(body, "url"), 500)
	origin := clampStr(strings.TrimSpace(r.Header.Get("Origin")), 200)
	fp := strings.Join([]string{clampStr(ctxStr, 120), clampStr(msg, 160), clampStr(errURL, 200), clampStr(origin, 120)}, "|")

	if rt.errLimiter != nil && !rt.errLimiter.Allow(fp, time.Now()) {
		writeJSON(w, http.StatusOK, map[string]any{"success": true, "skipped": true})
		return
	}

	var additionalData any = nil
	if body["additionalData"] != nil {
		if enc, err := json.Marshal(body["additionalData"]); err == nil && len(enc) <= 2000 {
			additionalData = body["additionalData"]
		}
	}

	entry := map[string]any{
		"id":             randomUUID(),
		"receivedAt":     nowISO(),
		"timestamp":      time.Now().UnixMilli(),
		"message":        msg,
		"context":        ctxStr,
		"stack":          clampStr(strVal(body, "stack"), 2000),
		"url":            errURL,
		"userAgent":      clampStr(strVal(body, "userAgent"), 300),
		"additionalData": additionalData,
		"origin":         origin,
		"ip":             clientIPSimple(r),
	}
	if err := rt.errorReports.Append(r.Context(), entry); err != nil {
		rt.writeInternalStandardError(w, r, http.StatusInternalServerError, "system.error_report", err, "Failed to save error report", "INTERNAL_ERROR")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true})
}
