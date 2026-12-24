package telegram

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/auth"
	"github.com/wkwbk/MiHub/internal/httpx"
	"github.com/wkwbk/MiHub/internal/repo"
)

var tgWebhookSecretRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,256}$`)

func resolveInteractiveBotToken(settingsMain, tgCfg, body map[string]any) string {
	if body != nil {
		if tok := httpx.TrimmedStr(body, "botToken"); tok != "" {
			return tok
		}
	}
	useShared := true
	if body != nil && body["useSharedBot"] != nil {
		useShared = httpx.ToBoolFlag(body["useSharedBot"])
	} else if tgCfg != nil && tgCfg["useSharedBot"] != nil {
		useShared = httpx.ToBoolFlag(tgCfg["useSharedBot"])
	}
	if useShared {
		return ResolveNotificationSettings(settingsMain).Telegram.BotToken
	}
	return httpx.TrimmedStr(tgCfg, "botToken")
}

// HandleTelegramSetup registers Telegram Bot commands and configures the HTTPS webhook when valid.
func (s *Service) HandleTelegramSetup(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		httpx.WriteStandardError(w, http.StatusMethodNotAllowed, "Method Not Allowed", "METHOD_NOT_ALLOWED")
		return
	}
	body, err := httpx.ReadJSONWithLimit(w, r, httpx.MaxSmallBodyBytes)
	if err != nil {
		if strings.Contains(err.Error(), "too large") {
			httpx.WriteBodyReadFail(w, err, "")
			return
		}
		body = map[string]any{}
	}

	settingsMain, _, _ := s.settings.GetMap(r.Context(), repo.SettingsKeyMain)
	tgCfg, _ := settingsMain["telegramPushConfig"].(map[string]any)
	botToken := resolveInteractiveBotToken(settingsMain, tgCfg, body)
	if botToken == "" {
		httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{
			"success": false,
			"error":   "Push Bot Token is required",
		})
		return
	}

	webhookSecret := httpx.TrimmedStr(body, "webhookSecret")
	if webhookSecret == "" && tgCfg != nil {
		webhookSecret = httpx.TrimmedStr(tgCfg, "webhookSecret")
	}

	client := s.notifier.telegramHTTPClient(8 * time.Second)
	baseURL := s.notifier.telegramBaseURL()
	cmdRes := callTelegramBotAPI(r.Context(), client, baseURL, botToken, "setMyCommands", map[string]any{
		"commands": telegramBotCommands,
	})

	pollingEnabled := isTelegramPollingEnabled(tgCfg)
	if rawPolling, hasPolling := body["pollingMode"]; hasPolling && rawPolling != nil {
		pollingEnabled = httpx.ToBoolFlag(rawPolling)
	}
	origin := auth.ResolvePublicOrRequestOrigin(r, s.publicURL)
	isHTTPS := strings.HasPrefix(strings.ToLower(origin), "https://")
	validSecret := tgWebhookSecretRe.MatchString(webhookSecret)

	var whRes tgAPIResult
	if pollingEnabled {
		delRes := callTelegramBotAPI(r.Context(), client, baseURL, botToken, "deleteWebhook", map[string]any{
			"drop_pending_updates": false,
		})
		if !delRes.Ok {
			whRes = delRes
		} else {
			whRes = tgAPIResult{
				Ok:      true,
				Skipped: true,
				Error:   "Long Polling mode active (webhook disabled)",
			}
		}
	} else if isHTTPS && validSecret {
		whRes = callTelegramBotAPI(r.Context(), client, baseURL, botToken, "setWebhook", map[string]any{
			"url":          strings.TrimRight(origin, "/") + "/api/telegram/webhook",
			"secret_token": webhookSecret,
		})
	} else {
		reason := "Webhook requires HTTPS origin"
		if isHTTPS && !validSecret {
			reason = "Valid webhook secret is required"
		}
		whRes = tgAPIResult{
			Ok:      false,
			Skipped: true,
			Error:   reason,
		}
	}

	webhookOKOrSkipped := whRes.Ok || whRes.Skipped
	success := cmdRes.Ok && webhookOKOrSkipped
	var errs []string
	if !cmdRes.Ok {
		errs = append(errs, "setMyCommands: "+cmdRes.Error)
	}
	if !whRes.Skipped && !whRes.Ok {
		whAction := "setWebhook"
		if pollingEnabled {
			whAction = "deleteWebhook"
		}
		errs = append(errs, whAction+": "+whRes.Error)
	}

	mode := "webhook"
	if pollingEnabled {
		mode = "polling"
	}
	respBody := map[string]any{
		"success":  success,
		"mode":     mode,
		"commands": cmdRes,
		"webhook":  whRes,
	}
	if len(errs) > 0 {
		respBody["error"] = strings.Join(errs, "; ")
	}
	status := http.StatusOK
	if !success {
		status = http.StatusBadGateway
	}
	httpx.WriteJSON(w, status, respBody)
}

func checkTelegramUserAllowed(userID string, tgCfg map[string]any) (bool, string) {
	if !httpx.ToBoolFlag(tgCfg["enabled"]) {
		return false, "Bot 已被管理员禁用"
	}
	if httpx.ToBoolFlag(tgCfg["allowAllUsers"]) {
		return true, ""
	}
	allowedIDs := httpx.ToStringSlice(tgCfg["allowedUserIds"])
	if len(allowedIDs) > 0 {
		for _, id := range allowedIDs {
			if strings.TrimSpace(id) == userID {
				return true, ""
			}
		}
		return false, "无权限使用此 Bot，请联系管理员添加白名单"
	}
	return false, "未配置白名单，请先在设置中添加允许用户或开启公开访问"
}

func (s *Service) checkTelegramRateLimit(ctx context.Context, userID string, tgCfg map[string]any) (bool, string) {
	if s.cache == nil {
		return true, ""
	}
	maxPerMin := 10
	maxPerDay := 100
	if rl, ok := tgCfg["rateLimit"].(map[string]any); ok && rl != nil {
		if v, ok := repo.ToInt64(rl["maxPerMinute"]); ok && v > 0 {
			maxPerMin = int(v)
		}
		if v, ok := repo.ToInt64(rl["maxPerDay"]); ok && v > 0 {
			maxPerDay = int(v)
		}
	}

	nowMs := time.Now().UnixMilli()
	minKey := "tg_push_rate:" + userID + ":min"
	dayKey := "tg_push_rate:" + userID + ":day"

	bumpAtomic := func(key string, limit int, windowMs int64) (bool, error) {
		allowed := true
		err := s.cache.UpdateJSONAtomic(ctx, key, func(raw []byte, found bool) (any, *int64, bool, error) {
			var cnt int
			var exp int64
			if found && len(raw) > 0 {
				var m map[string]any
				if jsonErr := json.Unmarshal(raw, &m); jsonErr == nil && m != nil {
					if e, ok := repo.ToInt64(m["expiresAt"]); ok && e > nowMs {
						exp = e
						if c, ok := repo.ToInt64(m["count"]); ok && c > 0 {
							cnt = int(c)
						}
					}
				}
			}
			if cnt >= limit {
				allowed = false
				return nil, nil, false, nil
			}
			if exp <= nowMs {
				exp = nowMs + windowMs
			}
			return map[string]any{"count": cnt + 1, "expiresAt": exp}, &exp, true, nil
		})
		return allowed, err
	}

	if ok, _ := bumpAtomic(minKey, maxPerMin, 60_000); !ok {
		return false, fmt.Sprintf("操作过快，请1分钟后再试（%d/分钟）", maxPerMin)
	}
	if ok, _ := bumpAtomic(dayKey, maxPerDay, 86_400_000); !ok {
		return false, fmt.Sprintf("今日配额已用完（%d/天）", maxPerDay)
	}
	return true, ""
}

// HandleTelegramWebhook authenticates incoming Telegram webhook updates and dispatches commands or callbacks.
func (s *Service) HandleTelegramWebhook(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		httpx.WriteJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "Method Not Allowed"})
		return
	}

	settingsMain, _, err := s.settings.GetMap(r.Context(), repo.SettingsKeyMain)
	if err != nil {
		s.writeInternalError(w, r, "telegram.webhook.settings", err, "读取系统设置失败")
		return
	}
	tgCfg, _ := settingsMain["telegramPushConfig"].(map[string]any)
	if tgCfg == nil || !httpx.ToBoolFlag(tgCfg["enabled"]) {
		httpx.WriteJSON(w, http.StatusForbidden, map[string]any{"ok": false, "error": "Telegram Push is disabled"})
		return
	}
	expectedSecret := httpx.TrimmedStr(tgCfg, "webhookSecret")
	if expectedSecret == "" {
		httpx.WriteJSON(w, http.StatusServiceUnavailable, map[string]any{"ok": false, "error": "Webhook secret is not configured"})
		return
	}
	gotSecret := r.Header.Get("X-Telegram-Bot-Api-Secret-Token")
	if !auth.TimingSafeStringEqual(gotSecret, expectedSecret) {
		httpx.WriteJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": "Invalid webhook secret"})
		return
	}

	// Auth passed: from here on, parse payload and always return HTTP 200 {"ok": true}
	body, err := httpx.ReadJSONWithLimit(w, r, httpx.MaxSmallBodyBytes)
	if err != nil {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	}

	botToken := resolveInteractiveBotToken(settingsMain, tgCfg, nil)
	s.dispatchWebhookAsync(r, body, settingsMain, tgCfg, botToken)
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func detachTelegramRequest(r *http.Request, ctx context.Context) *http.Request {
	if r == nil {
		return (&http.Request{}).WithContext(ctx)
	}
	reqCopy := new(http.Request)
	*reqCopy = *r
	reqCopy.Header = r.Header.Clone()
	reqCopy.Body = http.NoBody
	return reqCopy.WithContext(ctx)
}

func (s *Service) dispatchWebhookAsync(r *http.Request, body, settingsMain, tgCfg map[string]any, botToken string) {
	if updateID, ok := repo.ToInt64(body["update_id"]); ok && updateID > 0 {
		if s.markWebhookUpdateSeen(updateID, time.Now()) {
			return
		}
	}
	if s.webhookSem == nil {
		s.processTelegramUpdate(r, body, settingsMain, tgCfg, botToken)
		return
	}

	s.webhookMu.Lock()
	if s.webhookClosed {
		s.webhookMu.Unlock()
		return
	}
	select {
	case s.webhookSem <- struct{}{}:
		s.webhookWG.Add(1)
	default:
		s.webhookMu.Unlock()
		s.tgLog(r.Context()).WarnContext(r.Context(), "telegram webhook worker pool full, dropping update", "op", "telegram.webhook.drop")
		return
	}
	s.webhookMu.Unlock()

	baseReq := detachTelegramRequest(r, context.Background())
	go func() {
		defer s.webhookWG.Done()
		defer func() { <-s.webhookSem }()
		ctx, cancel := context.WithTimeout(context.Background(), telegramWebhookTimeout)
		defer cancel()
		s.processTelegramUpdate(baseReq.WithContext(ctx), body, settingsMain, tgCfg, botToken)
	}()
}

func isTelegramPollingEnabled(tgCfg map[string]any) bool {
	return tgCfg != nil && httpx.ToBoolFlag(tgCfg["pollingMode"])
}

func (s *Service) processTelegramUpdate(r *http.Request, body, settingsMain, tgCfg map[string]any, botToken string) {
	ctx := context.Background()
	if r != nil {
		ctx = r.Context()
	} else {
		r = (&http.Request{}).WithContext(ctx)
	}

	if cb, ok := body["callback_query"].(map[string]any); ok && cb != nil {
		cbID := httpx.TrimmedStr(cb, "id")
		from, _ := cb["from"].(map[string]any)
		msg, _ := cb["message"].(map[string]any)
		chat, _ := msg["chat"].(map[string]any)
		userID := AnyIDToString(from["id"])
		chatID := AnyIDToString(chat["id"])
		msgID, _ := repo.ToInt64(msg["message_id"])
		if allowed, reason := checkTelegramUserAllowed(userID, tgCfg); !allowed {
			s.answerTelegramCallback(ctx, botToken, cbID, reason, true)
			return
		}
		dataCmd := httpx.TrimmedStr(cb, "data")
		if chatID != "" && dataCmd != "" {
			s.handleTelegramCallbackQuery(r, cbID, chatID, userID, msgID, dataCmd, botToken, settingsMain, tgCfg)
		} else {
			s.answerTelegramCallback(ctx, botToken, cbID, "", false)
		}
		return
	}

	msg, _ := body["message"].(map[string]any)
	if msg == nil {
		return
	}
	from, _ := msg["from"].(map[string]any)
	chat, _ := msg["chat"].(map[string]any)
	userID := AnyIDToString(from["id"])
	chatID := AnyIDToString(chat["id"])
	if userID == "" || chatID == "" {
		return
	}

	if allowed, reason := checkTelegramUserAllowed(userID, tgCfg); !allowed {
		if botToken != "" {
			_ = s.notifier.sendTelegramHTML(ctx, botToken, chatID, "⛔ "+html.EscapeString(reason))
		}
		return
	}

	if msg["document"] != nil {
		s.tgHandleDocumentMessage(ctx, botToken, chatID, userID, msg, tgCfg)
		return
	}

	text := strings.TrimSpace(httpx.StrVal(msg, "text"))
	if text == "" {
		text = strings.TrimSpace(httpx.StrVal(msg, "caption"))
	}
	if text == "" {
		return
	}

	s.dispatchTelegramText(r, chatID, userID, text, botToken, settingsMain, tgCfg)
}

// PollOnce performs a single Telegram getUpdates request and processes any received updates.
func (s *Service) PollOnce(ctx context.Context, offset int64, timeoutSec int) (int64, error) {
	if s == nil || s.settings == nil {
		return offset, nil
	}
	settingsMain, _, err := s.settings.GetMap(ctx, repo.SettingsKeyMain)
	if err != nil {
		return offset, err
	}
	tgCfg, _ := settingsMain["telegramPushConfig"].(map[string]any)
	if tgCfg == nil || !httpx.ToBoolFlag(tgCfg["enabled"]) || !isTelegramPollingEnabled(tgCfg) {
		return offset, nil
	}
	botToken := resolveInteractiveBotToken(settingsMain, tgCfg, nil)
	if botToken == "" {
		return offset, nil
	}

	if timeoutSec < 0 {
		timeoutSec = 0
	}
	client := s.notifier.telegramHTTPClient(time.Duration(timeoutSec+10) * time.Second)
	res := callTelegramBotAPI(ctx, client, s.notifier.telegramBaseURL(), botToken, "getUpdates", map[string]any{
		"offset":          offset,
		"timeout":         timeoutSec,
		"allowed_updates": []string{"message", "callback_query"},
	})
	if !res.Ok {
		return offset, fmt.Errorf("getUpdates failed: %s", res.Error)
	}
	rawMap, _ := res.Raw.(map[string]any)
	updates, _ := rawMap["result"].([]any)
	nextOffset := offset
	for _, rawUpd := range updates {
		upd, ok := rawUpd.(map[string]any)
		if !ok || upd == nil {
			continue
		}
		if uid, ok := repo.ToInt64(upd["update_id"]); ok && uid > 0 {
			if uid >= nextOffset {
				nextOffset = uid + 1
			}
			if s.markWebhookUpdateSeen(uid, time.Now()) {
				continue
			}
		}
		updCtx, cancel := context.WithTimeout(ctx, telegramWebhookTimeout)
		s.processTelegramUpdate((&http.Request{}).WithContext(updCtx), upd, settingsMain, tgCfg, botToken)
		cancel()
	}
	return nextOffset, nil
}

func pollingOffsetCacheKey(botToken string) string {
	sum := sha256.Sum256([]byte(botToken))
	return "tg_poll_offset:" + hex.EncodeToString(sum[:8])
}

func (s *Service) loadPollingOffset(ctx context.Context, botToken string) int64 {
	if s == nil || s.cache == nil || botToken == "" {
		return 0
	}
	var payload struct {
		Offset int64 `json:"offset"`
	}
	if ok, _ := s.cache.GetJSON(ctx, pollingOffsetCacheKey(botToken), &payload); ok && payload.Offset > 0 {
		return payload.Offset
	}
	return 0
}

func (s *Service) savePollingOffset(ctx context.Context, botToken string, offset int64) {
	if s == nil || s.cache == nil || botToken == "" || offset <= 0 {
		return
	}
	_ = s.cache.PutJSON(ctx, pollingOffsetCacheKey(botToken), map[string]int64{"offset": offset}, nil)
}

// StartPolling runs a background Telegram Long Polling loop when pollingMode is enabled in settings.
func (s *Service) StartPolling(ctx context.Context) {
	if s == nil || s.settings == nil {
		return
	}
	var offset int64
	deletedForToken := ""
	loadedForToken := ""
	for {
		if ctx.Err() != nil {
			return
		}
		settingsMain, _, err := s.settings.GetMap(ctx, repo.SettingsKeyMain)
		if err != nil {
			select {
			case <-time.After(5 * time.Second):
				continue
			case <-ctx.Done():
				return
			}
		}
		tgCfg, _ := settingsMain["telegramPushConfig"].(map[string]any)
		enabled := tgCfg != nil && httpx.ToBoolFlag(tgCfg["enabled"]) && isTelegramPollingEnabled(tgCfg)
		botToken := resolveInteractiveBotToken(settingsMain, tgCfg, nil)
		if !enabled || botToken == "" {
			deletedForToken = ""
			loadedForToken = ""
			offset = 0
			select {
			case <-time.After(5 * time.Second):
				continue
			case <-ctx.Done():
				return
			}
		}

		if loadedForToken != botToken {
			offset = s.loadPollingOffset(ctx, botToken)
			loadedForToken = botToken
		}

		if deletedForToken != botToken {
			delRes := callTelegramBotAPI(ctx, s.notifier.telegramHTTPClient(8*time.Second), s.notifier.telegramBaseURL(), botToken, "deleteWebhook", map[string]any{
				"drop_pending_updates": false,
			})
			if delRes.Ok {
				deletedForToken = botToken
			} else {
				s.tgLog(ctx).WarnContext(ctx, "telegram deleteWebhook failed before polling", "op", "telegram.polling.delete_webhook", "err", delRes.Error)
			}
		}

		nextOffset, pollErr := s.PollOnce(ctx, offset, 25)
		if pollErr != nil {
			s.tgLog(ctx).WarnContext(ctx, "telegram polling failed", "op", "telegram.polling", "err", pollErr.Error())
			select {
			case <-time.After(5 * time.Second):
			case <-ctx.Done():
				return
			}
			continue
		}
		if nextOffset > offset {
			offset = nextOffset
			s.savePollingOffset(ctx, botToken, offset)
		}
	}
}
