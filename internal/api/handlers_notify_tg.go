package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/notify"
	"github.com/wkwbk/MiHub/internal/auth"
	"github.com/wkwbk/MiHub/internal/core"
	"github.com/wkwbk/MiHub/internal/repo"
)

const defaultTelegramAPIBaseURL = "https://api.telegram.org"

var tgWebhookSecretRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,256}$`)
var tgBotTokenURLRe = regexp.MustCompile(`(?i)bot[0-9]+:[A-Za-z0-9_-]+|bot[^/\s]+`)

func sanitizeTelegramError(err error) string {
	if err == nil {
		return ""
	}
	if ue, ok := err.(*url.Error); ok && ue.Err != nil {
		return tgBotTokenURLRe.ReplaceAllString(ue.Err.Error(), "bot[REDACTED]")
	}
	return tgBotTokenURLRe.ReplaceAllString(err.Error(), "bot[REDACTED]")
}

type telegramBotCommand struct {
	Command     string `json:"command"`
	Description string `json:"description"`
}

var telegramBotCommands = []telegramBotCommand{
	{Command: "menu", Description: "快捷菜单"},
	{Command: "status", Description: "查看系统状态"},
	{Command: "subs", Description: "远程订阅列表"},
	{Command: "nodes", Description: "手动节点列表"},
	{Command: "profiles", Description: "订阅组列表"},
	{Command: "sub", Description: "获取订阅链接"},
	{Command: "search", Description: "搜索节点或订阅"},
	{Command: "refresh", Description: "刷新订阅缓存"},
	{Command: "backup", Description: "触发云端备份"},
	{Command: "rotate", Description: "轮换订阅 Token"},
	{Command: "id", Description: "查看当前用户与聊天 ID"},
	{Command: "help", Description: "帮助说明"},
}

// TelegramChannelConfig configures the outbound Telegram bot channel.
type TelegramChannelConfig struct {
	Enabled  bool   `json:"enabled"`
	BotToken string `json:"botToken"`
	ChatID   string `json:"chatId"`
}

// WebhookChannelConfig configures the outbound JSON webhook channel.
type WebhookChannelConfig struct {
	Enabled bool   `json:"enabled"`
	URL     string `json:"url"`
	Secret  string `json:"secret"`
}

// PanelNotifyEvents controls which panel lifecycle events trigger outbound notifications.
type PanelNotifyEvents struct {
	Enabled            bool `json:"enabled"`
	SubscriptionAccess bool `json:"subscriptionAccess"`
	SubscriptionSync   bool `json:"subscriptionSync"`
	TokenRotate        bool `json:"tokenRotate"`
	Guestbook          bool `json:"guestbook"`
	SettingsUpdate     bool `json:"settingsUpdate"`
}

// AgentAlertSettings configures Master Agent alert routing and subscribed event flags.
type AgentAlertSettings struct {
	Enabled                bool              `json:"enabled"`
	TelegramChatIDOverride string            `json:"telegramChatIdOverride"`
	Events                 notify.EventFlags `json:"events"`
}

// NotificationSettings represents the unified outbound channels and event subscriptions.
type NotificationSettings struct {
	Telegram    TelegramChannelConfig `json:"telegram"`
	Webhook     WebhookChannelConfig  `json:"webhook"`
	PanelEvents PanelNotifyEvents     `json:"panelEvents"`
	AgentAlerts AgentAlertSettings    `json:"agentAlerts"`
}

// DefaultNotificationSettings returns safe defaults for unified notification settings.
func DefaultNotificationSettings() NotificationSettings {
	return NotificationSettings{
		Telegram: TelegramChannelConfig{
			Enabled: false,
		},
		Webhook: WebhookChannelConfig{
			Enabled: false,
		},
		PanelEvents: PanelNotifyEvents{
			Enabled:            true,
			SubscriptionAccess: true,
			SubscriptionSync:   true,
			TokenRotate:        true,
			Guestbook:          true,
			SettingsUpdate:     false,
		},
		AgentAlerts: AgentAlertSettings{
			Enabled:                false,
			TelegramChatIDOverride: "",
			Events:                 notify.DefaultConfig().Events,
		},
	}
}

func defaultNotificationsMap() map[string]any {
	return DefaultNotificationSettings().toMap(false)
}

func (cfg NotificationSettings) toMap(redacted bool) map[string]any {
	tgToken := strings.TrimSpace(cfg.Telegram.BotToken)
	whSecret := strings.TrimSpace(cfg.Webhook.Secret)
	tgMap := map[string]any{
		"enabled":  cfg.Telegram.Enabled,
		"botToken": tgToken,
		"chatId":   strings.TrimSpace(cfg.Telegram.ChatID),
	}
	whMap := map[string]any{
		"enabled": cfg.Webhook.Enabled,
		"url":     strings.TrimSpace(cfg.Webhook.URL),
		"secret":  whSecret,
	}
	if redacted {
		tgMap["botToken"] = ""
		tgMap["hasBotToken"] = tgToken != ""
		whMap["secret"] = ""
		whMap["hasSecret"] = whSecret != ""
	}
	return map[string]any{
		"telegram": tgMap,
		"webhook":  whMap,
		"panelEvents": map[string]any{
			"enabled":            cfg.PanelEvents.Enabled,
			"subscriptionAccess": cfg.PanelEvents.SubscriptionAccess,
			"subscriptionSync":   cfg.PanelEvents.SubscriptionSync,
			"tokenRotate":        cfg.PanelEvents.TokenRotate,
			"guestbook":          cfg.PanelEvents.Guestbook,
			"settingsUpdate":     cfg.PanelEvents.SettingsUpdate,
		},
		"agentAlerts": map[string]any{
			"enabled":                cfg.AgentAlerts.Enabled,
			"telegramChatIdOverride": strings.TrimSpace(cfg.AgentAlerts.TelegramChatIDOverride),
			"events": map[string]any{
				"workerOffline": cfg.AgentAlerts.Events.WorkerOffline,
				"coreError":     cfg.AgentAlerts.Events.CoreError,
				"certExpiring":  cfg.AgentAlerts.Events.CertExpiring,
				"quotaWarning":  cfg.AgentAlerts.Events.QuotaWarning,
				"maxIpAlert":    cfg.AgentAlerts.Events.MaxIPAlert,
			},
		},
	}
}

func (cfg NotificationSettings) toAgentNotifyConfig() notify.Config {
	out := notify.Config{
		Enabled: cfg.AgentAlerts.Enabled,
		Events:  cfg.AgentAlerts.Events,
	}
	if cfg.Telegram.Enabled {
		out.TelegramBotToken = strings.TrimSpace(cfg.Telegram.BotToken)
		chatID := strings.TrimSpace(cfg.AgentAlerts.TelegramChatIDOverride)
		if chatID == "" {
			chatID = strings.TrimSpace(cfg.Telegram.ChatID)
		}
		out.TelegramChatID = chatID
	}
	if cfg.Webhook.Enabled {
		out.WebhookURL = strings.TrimSpace(cfg.Webhook.URL)
		out.WebhookSecret = strings.TrimSpace(cfg.Webhook.Secret)
	}
	return out
}

func parseBoolOrDefault(m map[string]any, key string, fallback bool) bool {
	if m == nil || m[key] == nil {
		return fallback
	}
	return toBoolFlag(m[key])
}

func resolveNotificationSettings(settingsMain map[string]any) NotificationSettings {
	cfg := DefaultNotificationSettings()
	rawNotif, hasNotif := settingsMain["notifications"].(map[string]any)
	if !hasNotif || rawNotif == nil {
		return cfg
	}

	if rawTG, ok := rawNotif["telegram"].(map[string]any); ok && rawTG != nil {
		cfg.Telegram.Enabled = toBoolFlag(rawTG["enabled"])
		cfg.Telegram.BotToken = trimmedStr(rawTG, "botToken")
		cfg.Telegram.ChatID = anyIDToString(rawTG["chatId"])
	}
	if rawWH, ok := rawNotif["webhook"].(map[string]any); ok && rawWH != nil {
		cfg.Webhook.Enabled = toBoolFlag(rawWH["enabled"])
		cfg.Webhook.URL = trimmedStr(rawWH, "url")
		cfg.Webhook.Secret = trimmedStr(rawWH, "secret")
	}
	if rawPE, ok := rawNotif["panelEvents"].(map[string]any); ok && rawPE != nil {
		cfg.PanelEvents.Enabled = parseBoolOrDefault(rawPE, "enabled", cfg.PanelEvents.Enabled)
		cfg.PanelEvents.SubscriptionAccess = parseBoolOrDefault(rawPE, "subscriptionAccess", cfg.PanelEvents.SubscriptionAccess)
		cfg.PanelEvents.SubscriptionSync = parseBoolOrDefault(rawPE, "subscriptionSync", cfg.PanelEvents.SubscriptionSync)
		cfg.PanelEvents.TokenRotate = parseBoolOrDefault(rawPE, "tokenRotate", cfg.PanelEvents.TokenRotate)
		cfg.PanelEvents.Guestbook = parseBoolOrDefault(rawPE, "guestbook", cfg.PanelEvents.Guestbook)
		cfg.PanelEvents.SettingsUpdate = parseBoolOrDefault(rawPE, "settingsUpdate", cfg.PanelEvents.SettingsUpdate)
	}
	if rawAA, ok := rawNotif["agentAlerts"].(map[string]any); ok && rawAA != nil {
		cfg.AgentAlerts.Enabled = parseBoolOrDefault(rawAA, "enabled", cfg.AgentAlerts.Enabled)
		cfg.AgentAlerts.TelegramChatIDOverride = anyIDToString(rawAA["telegramChatIdOverride"])
		if rawEv, ok := rawAA["events"].(map[string]any); ok && rawEv != nil {
			cfg.AgentAlerts.Events.WorkerOffline = parseBoolOrDefault(rawEv, "workerOffline", cfg.AgentAlerts.Events.WorkerOffline)
			cfg.AgentAlerts.Events.CoreError = parseBoolOrDefault(rawEv, "coreError", cfg.AgentAlerts.Events.CoreError)
			cfg.AgentAlerts.Events.CertExpiring = parseBoolOrDefault(rawEv, "certExpiring", cfg.AgentAlerts.Events.CertExpiring)
			cfg.AgentAlerts.Events.QuotaWarning = parseBoolOrDefault(rawEv, "quotaWarning", cfg.AgentAlerts.Events.QuotaWarning)
			cfg.AgentAlerts.Events.MaxIPAlert = parseBoolOrDefault(rawEv, "maxIpAlert", cfg.AgentAlerts.Events.MaxIPAlert)
		}
	}
	return cfg
}

// DispatchPanelNotification routes a panel event to enabled outbound channels (Telegram and/or Webhook).
func (rt *Router) DispatchPanelNotification(ctx context.Context, settingsMain map[string]any, eventType, title, htmlBody, plainBody string) bool {
	cfg := resolveNotificationSettings(settingsMain)
	if !cfg.PanelEvents.Enabled {
		return false
	}
	switch eventType {
	case "subscription_access":
		if !cfg.PanelEvents.SubscriptionAccess {
			return false
		}
	case "subscription_sync":
		if !cfg.PanelEvents.SubscriptionSync {
			return false
		}
	case "token_rotate":
		if !cfg.PanelEvents.TokenRotate {
			return false
		}
	case "guestbook":
		if !cfg.PanelEvents.Guestbook {
			return false
		}
	case "settings_update":
		if !cfg.PanelEvents.SettingsUpdate {
			return false
		}
	}

	delivered := false
	if cfg.Telegram.Enabled && cfg.Telegram.BotToken != "" && cfg.Telegram.ChatID != "" {
		if rt.sendTelegramHTML(ctx, cfg.Telegram.BotToken, cfg.Telegram.ChatID, htmlBody).Ok {
			delivered = true
		}
	}
	if cfg.Webhook.Enabled && cfg.Webhook.URL != "" {
		body := strings.TrimSpace(plainBody)
		if body == "" {
			body = title
		}
		if notify.SendWebhook(ctx, cfg.Webhook.URL, cfg.Webhook.Secret, "mihub-panel", eventType, title, body, rt.allowPrivateFetchForTest) == nil {
			delivered = true
		}
	}
	return delivered
}

// ConfigureTelegramTestBaseURL overrides the Telegram Bot API base URL for unit tests.
func (rt *Router) ConfigureTelegramTestBaseURL(baseURL string) {
	rt.testTelegramBaseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
}

func (rt *Router) telegramBaseURL() string {
	if strings.TrimSpace(rt.testTelegramBaseURL) != "" {
		return rt.testTelegramBaseURL
	}
	return defaultTelegramAPIBaseURL
}

func (rt *Router) telegramHTTPClient(timeout time.Duration) *http.Client {
	c := &http.Client{Timeout: timeout}
	if rt.testHTTPTransport != nil {
		c.Transport = rt.testHTTPTransport
	}
	return c
}

type tgAPIResult struct {
	Ok          bool   `json:"ok"`
	Status      int    `json:"status,omitempty"`
	Error       string `json:"error,omitempty"`
	Skipped     bool   `json:"skipped,omitempty"`
	Description string `json:"-"`
	Raw         any    `json:"-"`
}

func callTelegramBotAPI(ctx context.Context, client *http.Client, baseURL, botToken, method string, payload any) tgAPIResult {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		base = defaultTelegramAPIBaseURL
	}
	token := strings.TrimSpace(botToken)
	if token == "" {
		return tgAPIResult{Ok: false, Error: "Bot token is required"}
	}
	rawBody, err := json.Marshal(payload)
	if err != nil {
		return tgAPIResult{Ok: false, Error: err.Error()}
	}
	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	endpoint := fmt.Sprintf("%s/bot%s/%s", base, url.PathEscape(token), method)
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, endpoint, bytes.NewReader(rawBody))
	if err != nil {
		return tgAPIResult{Ok: false, Error: sanitizeTelegramError(err)}
	}
	req.Header.Set("Content-Type", "application/json")

	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return tgAPIResult{Ok: false, Error: sanitizeTelegramError(err)}
	}
	defer func() {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
	}()

	bodyBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var parsed map[string]any
	_ = json.Unmarshal(bodyBytes, &parsed)
	okFlag, _ := parsed["ok"].(bool)
	desc, _ := parsed["description"].(string)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || !okFlag {
		errMsg := desc
		if errMsg == "" {
			errMsg = fmt.Sprintf("HTTP %d", resp.StatusCode)
		}
		return tgAPIResult{
			Ok:          false,
			Status:      resp.StatusCode,
			Error:       errMsg,
			Description: desc,
			Raw:         parsed,
		}
	}
	return tgAPIResult{
		Ok:     true,
		Status: resp.StatusCode,
		Raw:    parsed,
	}
}

func (rt *Router) sendTelegramHTML(ctx context.Context, botToken, chatID, htmlText string) tgAPIResult {
	return callTelegramBotAPI(ctx, rt.telegramHTTPClient(10*time.Second), rt.telegramBaseURL(), botToken, "sendMessage", map[string]any{
		"chat_id":                  chatID,
		"text":                     htmlText,
		"parse_mode":               "HTML",
		"disable_web_page_preview": true,
	})
}

func (rt *Router) handleTestNotification(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeStandardError(w, http.StatusMethodNotAllowed, "Method Not Allowed", "INTERNAL_ERROR")
		return
	}
	body, err := readJSONWithLimit(w, r, maxSmallBodyBytes)
	if err != nil {
		if strings.Contains(err.Error(), "too large") {
			writeBodyReadFail(w, err, "")
			return
		}
		body = map[string]any{}
	}

	settingsMain, _, _ := rt.settings.GetMap(r.Context(), repo.SettingsKeyMain)
	saved := resolveNotificationSettings(settingsMain)

	channel := strings.ToLower(trimmedStr(body, "channel"))
	if channel == "" {
		channel = "telegram"
	}

	skipSaved := toBoolFlag(body["skipSavedSecret"])
	botToken := trimmedStr(body, "botToken")
	if botToken == "" && !skipSaved {
		botToken = saved.Telegram.BotToken
	}
	chatID := anyIDToString(body["chatId"])
	if chatID == "" {
		chatID = saved.Telegram.ChatID
	}

	webhookURL := trimmedStr(body, "webhookUrl")
	if webhookURL == "" {
		webhookURL = saved.Webhook.URL
	}
	webhookSecret := trimmedStr(body, "webhookSecret")
	if webhookSecret == "" && !skipSaved {
		webhookSecret = saved.Webhook.Secret
	}

	nowUTC8 := time.Now().UTC().Add(8 * time.Hour).Format("2006-01-02 15:04:05")
	tgMsg := fmt.Sprintf("🔔 <b>通知测试</b> 🔔\n\n这是来自 MiHub 的测试消息，用于验证您的配置是否正确。\n🕒 时间: %s (UTC+8)", nowUTC8)
	whBody := fmt.Sprintf("这是来自 MiHub 的 Webhook 测试消息，用于验证您的配置是否正确。\n时间: %s (UTC+8)", nowUTC8)

	switch channel {
	case "telegram":
		if botToken == "" || chatID == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{
				"success": false,
				"error":   "Bot Token 或 Chat ID 不能为空",
			})
			return
		}
		res := rt.sendTelegramHTML(r.Context(), botToken, chatID, tgMsg)
		if res.Ok {
			writeJSON(w, http.StatusOK, map[string]any{
				"success": true,
				"message": "Telegram 测试通知发送成功",
				"detail":  res.Raw,
			})
			return
		}
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"success": false,
			"error":   res.Error,
			"detail":  res.Raw,
		})

	case "webhook":
		if webhookURL == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{
				"success": false,
				"error":   "Webhook URL 不能为空",
			})
			return
		}
		if err := notify.SendWebhook(r.Context(), webhookURL, webhookSecret, "mihub-panel", "test", "MiHub 通知测试", whBody, rt.allowPrivateFetchForTest); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{
				"success": false,
				"error":   err.Error(),
			})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"success": true,
			"message": "Webhook 测试通知发送成功",
		})

	case "all":
		hasTG := botToken != "" && chatID != ""
		hasWH := webhookURL != ""
		if !hasTG && !hasWH {
			writeJSON(w, http.StatusBadRequest, map[string]any{
				"success": false,
				"error":   "请至少配置 Telegram 或 Webhook 渠道",
			})
			return
		}
		var errs []string
		detail := map[string]any{}
		if hasTG {
			res := rt.sendTelegramHTML(r.Context(), botToken, chatID, tgMsg)
			detail["telegram"] = res.Raw
			if !res.Ok {
				errs = append(errs, "Telegram: "+res.Error)
			}
		}
		if hasWH {
			if err := notify.SendWebhook(r.Context(), webhookURL, webhookSecret, "mihub-panel", "test", "MiHub 通知测试", whBody, rt.allowPrivateFetchForTest); err != nil {
				detail["webhook"] = err.Error()
				errs = append(errs, "Webhook: "+err.Error())
			} else {
				detail["webhook"] = map[string]any{"ok": true}
			}
		}
		if len(errs) > 0 {
			writeJSON(w, http.StatusBadRequest, map[string]any{
				"success": false,
				"error":   strings.Join(errs, "; "),
				"detail":  detail,
			})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"success": true,
			"message": "测试通知发送成功",
			"detail":  detail,
		})

	default:
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"success": false,
			"error":   "不支持的测试渠道",
		})
	}
}

func resolveEffectiveOrigin(r *http.Request, publicURL string) string {
	if trimmed := strings.TrimRight(strings.TrimSpace(publicURL), "/"); trimmed != "" {
		return trimmed
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	if xfProto := strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Proto"), ",")[0]); xfProto != "" {
		scheme = strings.ToLower(xfProto)
	}
	host := strings.TrimSpace(r.Host)
	if xfHost := strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Host"), ",")[0]); xfHost != "" {
		host = xfHost
	}
	if host == "" {
		return ""
	}
	return scheme + "://" + host
}

func resolveInteractiveBotToken(settingsMain, tgCfg, body map[string]any) string {
	if body != nil {
		if tok := trimmedStr(body, "botToken"); tok != "" {
			return tok
		}
	}
	useShared := true
	if body != nil && body["useSharedBot"] != nil {
		useShared = toBoolFlag(body["useSharedBot"])
	} else if tgCfg != nil && tgCfg["useSharedBot"] != nil {
		useShared = toBoolFlag(tgCfg["useSharedBot"])
	}
	if useShared {
		return resolveNotificationSettings(settingsMain).Telegram.BotToken
	}
	return trimmedStr(tgCfg, "botToken")
}

func (rt *Router) handleTelegramSetup(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeStandardError(w, http.StatusMethodNotAllowed, "Method Not Allowed", "INTERNAL_ERROR")
		return
	}
	body, err := readJSONWithLimit(w, r, maxSmallBodyBytes)
	if err != nil {
		if strings.Contains(err.Error(), "too large") {
			writeBodyReadFail(w, err, "")
			return
		}
		body = map[string]any{}
	}

	settingsMain, _, _ := rt.settings.GetMap(r.Context(), repo.SettingsKeyMain)
	tgCfg, _ := settingsMain["telegramPushConfig"].(map[string]any)
	botToken := resolveInteractiveBotToken(settingsMain, tgCfg, body)
	if botToken == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"success": false,
			"error":   "Push Bot Token is required",
		})
		return
	}

	webhookSecret := trimmedStr(body, "webhookSecret")
	if webhookSecret == "" && tgCfg != nil {
		webhookSecret = trimmedStr(tgCfg, "webhookSecret")
	}

	client := rt.telegramHTTPClient(8 * time.Second)
	baseURL := rt.telegramBaseURL()
	cmdRes := callTelegramBotAPI(r.Context(), client, baseURL, botToken, "setMyCommands", map[string]any{
		"commands": telegramBotCommands,
	})

	origin := resolveEffectiveOrigin(r, rt.publicURL)
	isHTTPS := strings.HasPrefix(strings.ToLower(origin), "https://")
	validSecret := tgWebhookSecretRe.MatchString(webhookSecret)

	var whRes tgAPIResult
	if isHTTPS && validSecret {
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
		errs = append(errs, "setWebhook: "+whRes.Error)
	}

	respBody := map[string]any{
		"success":  success,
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
	writeJSON(w, status, respBody)
}

func anyIDToString(v any) string {
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case float64:
		return fmt.Sprintf("%.0f", x)
	case int64:
		return fmt.Sprintf("%d", x)
	case int:
		return fmt.Sprintf("%d", x)
	case json.Number:
		return strings.TrimSpace(x.String())
	default:
		return ""
	}
}

func checkTelegramUserAllowed(userID string, tgCfg map[string]any) (bool, string) {
	if !toBoolFlag(tgCfg["enabled"]) {
		return false, "Bot 已被管理员禁用"
	}
	if toBoolFlag(tgCfg["allowAllUsers"]) {
		return true, ""
	}
	allowedIDs := toStringSlice(tgCfg["allowedUserIds"])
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

func (rt *Router) checkTelegramRateLimit(ctx context.Context, userID string, tgCfg map[string]any) (bool, string) {
	if rt.cache == nil {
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
	readCounter := func(key string) (int, int64) {
		entry, found, err := rt.cache.GetEntry(ctx, key)
		if err != nil || !found || entry == nil {
			return 0, 0
		}
		var m map[string]any
		if jsonErr := json.Unmarshal([]byte(entry.RawValue), &m); jsonErr != nil {
			return 0, 0
		}
		exp, _ := repo.ToInt64(m["expiresAt"])
		if exp <= nowMs {
			return 0, 0
		}
		cnt, _ := repo.ToInt64(m["count"])
		return int(cnt), exp
	}

	minKey := "tg_push_rate:" + userID + ":min"
	dayKey := "tg_push_rate:" + userID + ":day"
	minCnt, minExp := readCounter(minKey)
	dayCnt, dayExp := readCounter(dayKey)

	if minCnt >= maxPerMin {
		return false, fmt.Sprintf("操作过快，请1分钟后再试（%d/分钟）", maxPerMin)
	}
	if dayCnt >= maxPerDay {
		return false, fmt.Sprintf("今日配额已用完（%d/天）", maxPerDay)
	}

	if minExp <= nowMs {
		minExp = nowMs + 60_000
	}
	if dayExp <= nowMs {
		dayExp = nowMs + 86_400_000
	}
	_ = rt.cache.PutJSON(ctx, minKey, map[string]any{"count": minCnt + 1, "expiresAt": minExp}, &minExp)
	_ = rt.cache.PutJSON(ctx, dayKey, map[string]any{"count": dayCnt + 1, "expiresAt": dayExp}, &dayExp)
	return true, ""
}

func (rt *Router) handleTelegramWebhook(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "Method Not Allowed"})
		return
	}

	settingsMain, _, err := rt.settings.GetMap(r.Context(), repo.SettingsKeyMain)
	if err != nil {
		rt.writeInternalError(w, "telegram.webhook.settings", err, "读取系统设置失败")
		return
	}
	tgCfg, _ := settingsMain["telegramPushConfig"].(map[string]any)
	if tgCfg == nil || !toBoolFlag(tgCfg["enabled"]) {
		writeJSON(w, http.StatusForbidden, map[string]any{"ok": false, "error": "Telegram Push is disabled"})
		return
	}
	expectedSecret := trimmedStr(tgCfg, "webhookSecret")
	if expectedSecret == "" {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"ok": false, "error": "Webhook secret is not configured"})
		return
	}
	gotSecret := r.Header.Get("X-Telegram-Bot-Api-Secret-Token")
	if !auth.TimingSafeStringEqual(gotSecret, expectedSecret) {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": "Invalid webhook secret"})
		return
	}

	// Auth passed: from here on, parse payload and always return HTTP 200 {"ok": true}
	body, err := readJSONWithLimit(w, r, maxSmallBodyBytes)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	}

	botToken := resolveInteractiveBotToken(settingsMain, tgCfg, nil)

	if cb, ok := body["callback_query"].(map[string]any); ok && cb != nil {
		cbID := trimmedStr(cb, "id")
		from, _ := cb["from"].(map[string]any)
		msg, _ := cb["message"].(map[string]any)
		chat, _ := msg["chat"].(map[string]any)
		userID := anyIDToString(from["id"])
		chatID := anyIDToString(chat["id"])
		msgID, _ := repo.ToInt64(msg["message_id"])
		if allowed, reason := checkTelegramUserAllowed(userID, tgCfg); !allowed {
			rt.answerTelegramCallback(r.Context(), botToken, cbID, reason, true)
			writeJSON(w, http.StatusOK, map[string]any{"ok": true})
			return
		}
		dataCmd := trimmedStr(cb, "data")
		if chatID != "" && dataCmd != "" {
			rt.handleTelegramCallbackQuery(r, cbID, chatID, userID, msgID, dataCmd, botToken, settingsMain, tgCfg)
		} else {
			rt.answerTelegramCallback(r.Context(), botToken, cbID, "", false)
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	}

	msg, _ := body["message"].(map[string]any)
	if msg == nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	}
	from, _ := msg["from"].(map[string]any)
	chat, _ := msg["chat"].(map[string]any)
	userID := anyIDToString(from["id"])
	chatID := anyIDToString(chat["id"])
	if userID == "" || chatID == "" {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	}

	if allowed, reason := checkTelegramUserAllowed(userID, tgCfg); !allowed {
		if botToken != "" {
			_ = rt.sendTelegramHTML(r.Context(), botToken, chatID, "⛔ "+html.EscapeString(reason))
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	}

	text := strings.TrimSpace(strVal(msg, "text"))
	if text == "" {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	}

	rt.dispatchTelegramText(r, chatID, userID, text, botToken, settingsMain, tgCfg)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (rt *Router) dispatchTelegramText(r *http.Request, chatID, userID, text, botToken string, settingsMain, tgCfg map[string]any) {
	ctx := r.Context()
	reply := func(htmlMsg string) {
		if botToken != "" {
			_ = rt.sendTelegramHTML(ctx, botToken, chatID, htmlMsg)
		}
	}

	if strings.HasPrefix(text, "/") {
		fields := strings.Fields(text)
		cmd := strings.ToLower(strings.Split(fields[0], "@")[0])
		args := fields[1:]

		switch cmd {
		case "/start":
			rt.tgRenderStart(ctx, botToken, chatID)
		case "/menu":
			rt.tgRenderMenu(ctx, botToken, chatID, 0)
		case "/help":
			rt.tgRenderHelp(ctx, botToken, chatID, 0)
		case "/id":
			reply(fmt.Sprintf("🆔 User ID: <code>%s</code>\nChat ID: <code>%s</code>", html.EscapeString(userID), html.EscapeString(chatID)))
		case "/test":
			reply("✅ Telegram Webhook 连接正常")
		case "/status", "/stats":
			rt.tgRenderStats(ctx, botToken, chatID, 0)
		case "/info", "/detail":
			if len(args) > 0 {
				if idx, err := parsePositiveIndex(args[0]); err == nil {
					rt.tgRenderItemActions(ctx, botToken, chatID, userID, 0, "node", idx-1, tgCfg)
					return
				}
			}
			rt.tgRenderStats(ctx, botToken, chatID, 0)
		case "/subs":
			rt.tgRenderList(ctx, botToken, chatID, userID, 0, "sub", 0, "", tgCfg)
		case "/nodes":
			rt.tgRenderList(ctx, botToken, chatID, userID, 0, "node", 0, "", tgCfg)
		case "/list":
			if len(args) > 0 {
				arg := strings.ToLower(strings.TrimSpace(args[0]))
				if arg == "node" || arg == "节点" {
					rt.tgRenderList(ctx, botToken, chatID, userID, 0, "node", 0, "", tgCfg)
					return
				}
				if arg == "sub" || arg == "airport" || arg == "subscription" || arg == "订阅" || arg == "机场" {
					rt.tgRenderList(ctx, botToken, chatID, userID, 0, "sub", 0, "", tgCfg)
					return
				}
			}
			rt.tgRenderListTypeSelector(ctx, botToken, chatID, 0)
		case "/tags", "/tag":
			itemType := "node"
			if len(args) > 0 && strings.ToLower(strings.TrimSpace(args[0])) == "sub" {
				itemType = "sub"
			}
			rt.tgRenderTagManage(ctx, botToken, chatID, 0, itemType)
		case "/trename":
			if len(args) < 2 {
				reply("✏️ <b>重命名标签</b>\n\n用法：<code>/trename 旧标签名 新标签名</code>\n例：<code>/trename 导入 香港节点</code>")
				return
			}
			oldName := args[0]
			newName := strings.TrimSpace(strings.Join(args[1:], " "))
			n := rt.tgApplyTagOperation(ctx, "node", oldName, "rename", newName)
			n += rt.tgApplyTagOperation(ctx, "sub", oldName, "rename", newName)
			if n > 0 {
				reply(fmt.Sprintf("✅ 已将标签 <b>%s</b> 重命名为 <b>%s</b>（%d 项）", html.EscapeString(oldName), html.EscapeString(newName), n))
			} else {
				reply(fmt.Sprintf("⚠️ 未找到标签 <b>%s</b>", html.EscapeString(oldName)))
			}
		case "/bind":
			rt.tgRenderBindPanel(ctx, botToken, chatID, userID, 0, tgCfg)
		case "/unbind":
			tgSetBoundProfileID(settingsMain, tgCfg, userID, "")
			_ = rt.settings.PutJSON(ctx, repo.SettingsKeyMain, settingsMain)
			reply("✅ 已解除绑定")
		case "/enable", "/on", "/disable", "/off":
			wantEnabled := cmd == "/enable" || cmd == "/on"
			if len(args) == 0 {
				reply(fmt.Sprintf("用法: <code>%s &lt;序号|all&gt;</code>", cmd))
				return
			}
			if strings.EqualFold(args[0], "all") {
				n := rt.tgSetAllEnabled(ctx, wantEnabled)
				if wantEnabled {
					reply(fmt.Sprintf("✅ 已全部启用（变更 %d 项）", n))
				} else {
					reply(fmt.Sprintf("⛔ 已全部禁用（变更 %d 项）", n))
				}
				return
			}
			idx, err := parsePositiveIndex(args[0])
			if err != nil {
				reply("⚠️ 请输入有效的节点序号或 all")
				return
			}
			all, _ := rt.data.ListResources(ctx)
			nodes := tgFilterByType(all, "node")
			if idx-1 >= len(nodes) {
				reply("⚠️ 节点序号超出范围")
				return
			}
			nodes[idx-1]["enabled"] = wantEnabled
			_ = rt.data.PutResource(ctx, nodes[idx-1])
			if rt.cache != nil {
				_, _ = rt.cache.DeleteNodeCaches(ctx, nil)
			}
			if wantEnabled {
				reply(fmt.Sprintf("✅ 已启用节点 #%d: <b>%s</b>", idx, html.EscapeString(strVal(nodes[idx-1], "name"))))
			} else {
				reply(fmt.Sprintf("⛔ 已禁用节点 #%d: <b>%s</b>", idx, html.EscapeString(strVal(nodes[idx-1], "name"))))
			}
		case "/rename":
			itemType := "node"
			renameArgs := args
			if len(renameArgs) >= 3 && strings.EqualFold(renameArgs[0], "sub") {
				itemType = "sub"
				renameArgs = renameArgs[1:]
			}
			if len(renameArgs) < 2 {
				reply("✏️ 用法：<code>/rename 序号 新名称</code> 或 <code>/rename sub 序号 新名称</code>")
				return
			}
			idx, err := parsePositiveIndex(renameArgs[0])
			newName := strings.TrimSpace(strings.Join(renameArgs[1:], " "))
			if err != nil || newName == "" {
				reply("⚠️ 请输入有效序号和新名称")
				return
			}
			all, _ := rt.data.ListResources(ctx)
			items := tgFilterByType(all, itemType)
			if idx-1 >= len(items) {
				reply("⚠️ 序号超出范围")
				return
			}
			items[idx-1]["name"] = newName
			_ = rt.data.PutResource(ctx, items[idx-1])
			if rt.cache != nil {
				_, _ = rt.cache.DeleteNodeCaches(ctx, nil)
			}
			reply(fmt.Sprintf("✅ 已重命名为 <b>%s</b>", html.EscapeString(newName)))
		case "/delete", "/del", "/rm":
			if len(args) == 0 {
				reply("用法: <code>/delete 序号</code>")
				return
			}
			idx, err := parsePositiveIndex(args[0])
			if err != nil {
				reply("⚠️ 请输入有效的节点序号")
				return
			}
			all, _ := rt.data.ListResources(ctx)
			nodes := tgFilterByType(all, "node")
			if idx-1 >= len(nodes) {
				reply("⚠️ 节点序号超出范围")
				return
			}
			target := nodes[idx-1]
			id := strVal(target, "id")
			_ = rt.data.DeleteResourcesByIDs(ctx, []string{id})
			_, _ = rt.data.PruneManualNodeRefsFromProfiles(ctx, []string{id})
			if rt.cache != nil {
				_, _ = rt.cache.DeleteNodeCaches(ctx, nil)
			}
			reply(fmt.Sprintf("🗑️ 已删除节点 #%d: <b>%s</b>", idx, html.EscapeString(strVal(target, "name"))))
		case "/copy", "/cp":
			if len(args) == 0 {
				reply("用法: <code>/copy 序号</code>")
				return
			}
			idx, err := parsePositiveIndex(args[0])
			if err != nil {
				reply("⚠️ 请输入有效的节点序号")
				return
			}
			all, _ := rt.data.ListResources(ctx)
			nodes := tgFilterByType(all, "node")
			if idx-1 >= len(nodes) {
				reply("⚠️ 节点序号超出范围")
				return
			}
			reply(fmt.Sprintf("📋 <b>节点链接</b>\n\n<code>%s</code>", html.EscapeString(strVal(nodes[idx-1], "url"))))
		case "/profiles":
			profs, _ := rt.data.ListProfiles(ctx)
			if len(profs) == 0 {
				reply("📁 暂无订阅组")
				return
			}
			var lines []string
			for _, p := range profs {
				name := strVal(p, "name")
				id := strVal(p, "customId")
				if id == "" {
					id = strVal(p, "id")
				}
				lines = append(lines, fmt.Sprintf("• %s (<code>%s</code>)", html.EscapeString(name), html.EscapeString(id)))
			}
			reply("📁 <b>订阅组列表</b>\n\n" + strings.Join(lines, "\n"))
		case "/sub":
			origin := resolveEffectiveOrigin(r, rt.publicURL)
			tok := trimmedStr(settingsMain, "myToken")
			if len(args) == 0 && tok != "" {
				reply(fmt.Sprintf("🔗 主订阅链接:\n<code>%s/%s</code>", html.EscapeString(origin), html.EscapeString(tok)))
				return
			}
			subPath := trimmedStr(settingsMain, "profileToken")
			if subPath == "" {
				subPath = "sub"
			}
			target := ""
			if len(args) > 0 {
				target = args[0]
			}
			if target != "" {
				reply(fmt.Sprintf("🔗 订阅组链接:\n<code>%s/%s/%s</code>", html.EscapeString(origin), html.EscapeString(subPath), html.EscapeString(target)))
			} else {
				reply("⚠️ 请在设置中配置订阅 Token，或传入订阅组 ID")
			}
		case "/search":
			if len(args) == 0 {
				reply("用法: /search &lt;关键词&gt;")
				return
			}
			kw := strings.ToLower(strings.Join(args, " "))
			resources, _ := rt.data.ListResources(ctx)
			var hits []string
			for _, it := range resources {
				name := strVal(it, "name")
				urlVal := strVal(it, "url")
				if strings.Contains(strings.ToLower(name), kw) || strings.Contains(strings.ToLower(urlVal), kw) {
					hits = append(hits, "• "+html.EscapeString(name))
				}
			}
			if len(hits) == 0 {
				reply("🔍 未找到匹配条目")
				return
			}
			if len(hits) > 20 {
				hits = hits[:20]
			}
			reply("🔍 <b>搜索结果</b>\n\n" + strings.Join(hits, "\n"))
		case "/refresh":
			if rt.cron != nil {
				summary, err := rt.cron.RunSubscriptions(ctx, true)
				if err != nil {
					reply("❌ 刷新失败: " + html.EscapeString(err.Error()))
					return
				}
				reply(fmt.Sprintf("🔄 <b>订阅刷新完成</b>\n成功 %v / 共 %v", summary["refreshed"], summary["total"]))
				return
			}
			if rt.cache != nil {
				_, _ = rt.cache.DeleteNodeCaches(ctx, nil)
			}
			reply("🔄 已清理节点缓存")
		case "/backup":
			if rt.backup == nil {
				reply("❌ 备份服务未初始化")
				return
			}
			target := ""
			if len(args) > 0 {
				target = strings.ToLower(strings.TrimSpace(args[0]))
			}
			switch target {
			case "r2":
				res, err := rt.backup.RunR2Backup(ctx, "telegram", "")
				if err != nil {
					reply("❌ R2 备份失败: " + html.EscapeString(err.Error()))
					return
				}
				reply(fmt.Sprintf("💾 <b>R2 备份完成</b>\n文件: <code>%s</code>", html.EscapeString(fmt.Sprint(res["file"]))))
			case "webdav":
				res, err := rt.backup.RunWebdavBackup(ctx, "telegram", "")
				if err != nil {
					reply("❌ WebDAV 备份失败: " + html.EscapeString(err.Error()))
					return
				}
				reply(fmt.Sprintf("💾 <b>WebDAV 备份完成</b>\n文件: <code>%s</code>", html.EscapeString(fmt.Sprint(res["file"]))))
			case "":
				wdCfg, _ := settingsMain["webdavBackup"].(map[string]any)
				r2Cfg, _ := settingsMain["r2Backup"].(map[string]any)
				wdEnabled, _ := wdCfg["enabled"].(bool)
				r2Enabled, _ := r2Cfg["enabled"].(bool)
				if !wdEnabled && !r2Enabled {
					res, err := rt.backup.RunWebdavBackup(ctx, "telegram", "")
					if err != nil {
						reply("❌ 备份失败: " + html.EscapeString(err.Error()))
						return
					}
					reply(fmt.Sprintf("💾 <b>备份完成</b>\n文件: <code>%s</code>", html.EscapeString(fmt.Sprint(res["file"]))))
					return
				}
				var lines []string
				if wdEnabled {
					if res, err := rt.backup.RunWebdavBackup(ctx, "telegram", ""); err != nil {
						lines = append(lines, "❌ WebDAV 备份失败: "+html.EscapeString(err.Error()))
					} else {
						lines = append(lines, fmt.Sprintf("✅ WebDAV: <code>%s</code>", html.EscapeString(fmt.Sprint(res["file"]))))
					}
				}
				if r2Enabled {
					if res, err := rt.backup.RunR2Backup(ctx, "telegram", ""); err != nil {
						lines = append(lines, "❌ R2 备份失败: "+html.EscapeString(err.Error()))
					} else {
						lines = append(lines, fmt.Sprintf("✅ Cloudflare R2: <code>%s</code>", html.EscapeString(fmt.Sprint(res["file"]))))
					}
				}
				reply("💾 <b>备份结果</b>\n" + strings.Join(lines, "\n"))
			default:
				reply("❓ 用法: /backup [webdav|r2]")
			}
		case "/rotate":
			origin := resolveEffectiveOrigin(r, rt.publicURL)
			res, status := rt.RotateSubscriptionToken(ctx, origin, true, "telegram")
			if status >= 400 {
				reply("❌ 轮换 Token 失败: " + html.EscapeString(fmt.Sprint(res["error"])))
				return
			}
			reply("✅ <b>订阅 Token 已轮换</b>")
		case "/cancel":
			reply("已取消当前操作")
		default:
			reply("❓ 未知命令，发送 /help 查看帮助")
		}
		return
	}

	// Non-command message: ingest proxy URIs or http(s):// subscription URLs with rate-limiting.
	allowed, rateReason := rt.checkTelegramRateLimit(ctx, userID, tgCfg)
	if !allowed {
		reply("⏳ " + html.EscapeString(rateReason))
		return
	}

	extracted := core.ExtractValidNodes(text)
	if len(extracted) > 0 {
		existing, _ := rt.data.ListResources(ctx)
		maxSort := tgMaxSortIndex(existing)
		added := 0
		var addedIDs []string
		for _, nodeURI := range extracted {
			name := tgNodeDisplayName(nodeURI)
			if name == "" {
				name = fmt.Sprintf("TG-%d", added+1)
			}
			id := randomUUID()
			item := map[string]any{
				"id":        id,
				"name":      name,
				"url":       nodeURI,
				"enabled":   true,
				"sortIndex": maxSort + float64(added+1),
			}
			if err := rt.data.PutResource(ctx, item); err == nil {
				added++
				addedIDs = append(addedIDs, id)
			}
		}
		if added > 0 {
			rt.tgAutoLinkToBoundProfile(ctx, userID, tgCfg, "manualNodes", addedIDs)
			if rt.cache != nil {
				_, _ = rt.cache.DeleteNodeCaches(ctx, nil)
			}
		}
		reply(fmt.Sprintf("✅ 已推送 <b>%d</b> 个手动节点到面板", added))
		return
	}

	// Check raw http(s):// lines as remote subscription URLs
	lines := strings.Split(text, "\n")
	addedSubs := 0
	var addedSubIDs []string
	existing, _ := rt.data.ListResources(ctx)
	maxSort := tgMaxSortIndex(existing)
	for _, rawLine := range lines {
		u := strings.TrimSpace(rawLine)
		if u == "" {
			continue
		}
		if repo.IsValidHTTPURL(u) {
			name := fmt.Sprintf("TG订阅-%s", time.Now().UTC().Add(8*time.Hour).Format("0102-1504"))
			id := randomUUID()
			item := map[string]any{
				"id":        id,
				"name":      name,
				"url":       u,
				"enabled":   true,
				"sortIndex": maxSort + float64(addedSubs+1),
			}
			if err := rt.data.PutResource(ctx, item); err == nil {
				addedSubs++
				addedSubIDs = append(addedSubIDs, id)
			}
		}
	}
	if addedSubs > 0 {
		rt.tgAutoLinkToBoundProfile(ctx, userID, tgCfg, "subscriptions", addedSubIDs)
		if rt.cache != nil {
			_, _ = rt.cache.DeleteNodeCaches(ctx, nil)
		}
		reply(fmt.Sprintf("✅ 已添加 <b>%d</b> 条远程订阅到面板", addedSubs))
		return
	}

	reply("ℹ️ 未识别到有效代理节点链接或订阅地址，发送 /help 查看可用命令。")
}

func tgMaxSortIndex(items []map[string]any) float64 {
	var maxVal float64
	for _, it := range items {
		if v, ok := repo.ToFloat64(it["sortIndex"]); ok && v > maxVal {
			maxVal = v
		}
	}
	return maxVal
}

func tgNodeDisplayName(nodeURI string) string {
	info := core.ParseNodeInfo(nodeURI)
	if strings.TrimSpace(info.Name) != "" {
		return strings.TrimSpace(info.Name)
	}
	if idx := strings.LastIndex(nodeURI, "#"); idx >= 0 && idx+1 < len(nodeURI) {
		return strings.TrimSpace(nodeURI[idx+1:])
	}
	return ""
}
