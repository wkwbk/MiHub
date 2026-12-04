package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/notify"
	"github.com/wkwbk/MiHub/internal/auth"
	"github.com/wkwbk/MiHub/internal/backup"
	"github.com/wkwbk/MiHub/internal/cron"
	"github.com/wkwbk/MiHub/internal/repo"
)

const defaultTelegramAPIBaseURL = "https://api.telegram.org"

var tgWebhookSecretRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,256}$`)

type telegramBotCommand struct {
	Command     string `json:"command"`
	Description string `json:"description"`
}

var telegramBotCommands = []telegramBotCommand{
	{Command: "menu", Description: "快捷菜单"},
	{Command: "status", Description: "查看系统状态"},
	{Command: "subs", Description: "远程订阅列表"},
	{Command: "nodes", Description: "手动节点列表"},
	{Command: "list", Description: "分类列表选择"},
	{Command: "profiles", Description: "订阅组列表"},
	{Command: "sub", Description: "获取订阅链接"},
	{Command: "bind", Description: "绑定默认订阅组"},
	{Command: "unbind", Description: "解绑默认订阅组"},
	{Command: "info", Description: "查看节点详情"},
	{Command: "tags", Description: "标签管理"},
	{Command: "search", Description: "搜索节点或订阅"},
	{Command: "import", Description: "导入订阅或节点"},
	{Command: "export", Description: "导出手动节点"},
	{Command: "sort", Description: "排序手动节点"},
	{Command: "dup", Description: "检测或清理重复节点"},
	{Command: "refresh", Description: "刷新订阅缓存"},
	{Command: "backup", Description: "触发云端备份"},
	{Command: "rotate", Description: "轮换订阅 Token"},
	{Command: "id", Description: "查看当前用户与聊天 ID"},
	{Command: "help", Description: "帮助说明"},
}

// Deps supplies repository, scheduler, backup, and callback dependencies to the Telegram service.
type Deps struct {
	Settings                 *repo.SettingsRepo
	Data                     *repo.DataRepo
	Cache                    *repo.CacheRepo
	Backup                   *backup.Service
	Cron                     *cron.Scheduler
	PublicURL                string
	Logger                   *log.Logger
	AllowPrivateFetchForTest bool
	TestHTTPTransport        http.RoundTripper
	TestBaseURL              string
	RotateSubscriptionToken  func(ctx context.Context, baseOrigin string, force bool, source string) (map[string]any, int)
}

// Service implements outbound panel notifications and interactive Telegram Bot webhook/command handling.
type Service struct {
	settings                 *repo.SettingsRepo
	data                     *repo.DataRepo
	cache                    *repo.CacheRepo
	backup                   *backup.Service
	cron                     *cron.Scheduler
	publicURL                string
	logger                   *log.Logger
	allowPrivateFetchForTest bool
	testHTTPTransport        http.RoundTripper
	testTelegramBaseURL      string
	rotateSubscriptionToken  func(ctx context.Context, baseOrigin string, force bool, source string) (map[string]any, int)
}

// NewService constructs a Telegram notification and bot service.
func NewService(deps Deps) *Service {
	return &Service{
		settings:                 deps.Settings,
		data:                     deps.Data,
		cache:                    deps.Cache,
		backup:                   deps.Backup,
		cron:                     deps.Cron,
		publicURL:                deps.PublicURL,
		logger:                   deps.Logger,
		allowPrivateFetchForTest: deps.AllowPrivateFetchForTest,
		testHTTPTransport:        deps.TestHTTPTransport,
		testTelegramBaseURL:      strings.TrimRight(strings.TrimSpace(deps.TestBaseURL), "/"),
		rotateSubscriptionToken:  deps.RotateSubscriptionToken,
	}
}

// SetBaseURL overrides the Telegram Bot API base URL for unit tests.
func (s *Service) SetBaseURL(baseURL string) {
	s.testTelegramBaseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
}

// ConfigureNetworkTestHooks configures private network allowance and custom HTTP transport for unit tests.
func (s *Service) ConfigureNetworkTestHooks(allowPrivateFetch bool, tr http.RoundTripper) {
	s.allowPrivateFetchForTest = allowPrivateFetch
	s.testHTTPTransport = tr
}

func (s *Service) writeInternalError(w http.ResponseWriter, op string, err error, clientMsg string) {
	if err != nil {
		if s.logger != nil {
			s.logger.Printf("[telegram] %s failed: %v", op, err)
		} else {
			log.Printf("[telegram] %s failed: %v", op, err)
		}
	}
	if strings.TrimSpace(clientMsg) == "" {
		clientMsg = "服务器内部错误，请稍后重试"
	}
	writeJSON(w, http.StatusInternalServerError, map[string]any{"error": clientMsg})
}

// DispatchPanelNotification routes a panel event to enabled outbound channels (Telegram and/or Webhook).
func (s *Service) DispatchPanelNotification(ctx context.Context, settingsMain map[string]any, eventType, title, htmlBody, plainBody string) bool {
	cfg := ResolveNotificationSettings(settingsMain)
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
		tgHTML := htmlBody
		if !strings.Contains(tgHTML, "UTC+8") {
			cst := time.FixedZone("UTC+8", 8*3600)
			tgHTML += fmt.Sprintf("\n\n<b>时间:</b> <code>%s (UTC+8)</code>", time.Now().In(cst).Format("2006-01-02 15:04:05"))
		}
		if s.sendTelegramHTML(ctx, cfg.Telegram.BotToken, cfg.Telegram.ChatID, tgHTML).Ok {
			delivered = true
		}
	}
	if cfg.Webhook.Enabled && cfg.Webhook.URL != "" {
		body := strings.TrimSpace(plainBody)
		if body == "" {
			body = title
		}
		if notify.SendWebhook(ctx, cfg.Webhook.URL, cfg.Webhook.Secret, "mihub-panel", eventType, title, body, s.allowPrivateFetchForTest) == nil {
			delivered = true
		}
	}
	return delivered
}

func (s *Service) telegramBaseURL() string {
	if strings.TrimSpace(s.testTelegramBaseURL) != "" {
		return s.testTelegramBaseURL
	}
	return defaultTelegramAPIBaseURL
}

func (s *Service) telegramHTTPClient(timeout time.Duration) *http.Client {
	c := &http.Client{Timeout: timeout}
	if s.testHTTPTransport != nil {
		c.Transport = s.testHTTPTransport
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
		return tgAPIResult{Ok: false, Error: notify.SanitizeTelegramError(err)}
	}
	req.Header.Set("Content-Type", "application/json")

	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return tgAPIResult{Ok: false, Error: notify.SanitizeTelegramError(err)}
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

func (s *Service) sendTelegramHTML(ctx context.Context, botToken, chatID, htmlText string) tgAPIResult {
	return callTelegramBotAPI(ctx, s.telegramHTTPClient(10*time.Second), s.telegramBaseURL(), botToken, "sendMessage", map[string]any{
		"chat_id":                  chatID,
		"text":                     htmlText,
		"parse_mode":               "HTML",
		"disable_web_page_preview": true,
	})
}

// HandleTestNotification tests Telegram and/or Webhook notification delivery.
func (s *Service) HandleTestNotification(w http.ResponseWriter, r *http.Request) {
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

	settingsMain, _, _ := s.settings.GetMap(r.Context(), repo.SettingsKeyMain)
	saved := ResolveNotificationSettings(settingsMain)

	channel := strings.ToLower(trimmedStr(body, "channel"))
	if channel == "" {
		channel = "telegram"
	}

	skipSaved := toBoolFlag(body["skipSavedSecret"])
	botToken := trimmedStr(body, "botToken")
	if botToken == "" && !skipSaved {
		botToken = saved.Telegram.BotToken
	}
	chatID := AnyIDToString(body["chatId"])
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
		res := s.sendTelegramHTML(r.Context(), botToken, chatID, tgMsg)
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
		if err := notify.SendWebhook(r.Context(), webhookURL, webhookSecret, "mihub-panel", "test", "MiHub 通知测试", whBody, s.allowPrivateFetchForTest); err != nil {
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
			res := s.sendTelegramHTML(r.Context(), botToken, chatID, tgMsg)
			detail["telegram"] = res.Raw
			if !res.Ok {
				errs = append(errs, "Telegram: "+res.Error)
			}
		}
		if hasWH {
			if err := notify.SendWebhook(r.Context(), webhookURL, webhookSecret, "mihub-panel", "test", "MiHub 通知测试", whBody, s.allowPrivateFetchForTest); err != nil {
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
		return ResolveNotificationSettings(settingsMain).Telegram.BotToken
	}
	return trimmedStr(tgCfg, "botToken")
}

// HandleTelegramSetup registers Telegram Bot commands and configures the HTTPS webhook when valid.
func (s *Service) HandleTelegramSetup(w http.ResponseWriter, r *http.Request) {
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

	settingsMain, _, _ := s.settings.GetMap(r.Context(), repo.SettingsKeyMain)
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

	client := s.telegramHTTPClient(8 * time.Second)
	baseURL := s.telegramBaseURL()
	cmdRes := callTelegramBotAPI(r.Context(), client, baseURL, botToken, "setMyCommands", map[string]any{
		"commands": telegramBotCommands,
	})

	origin := resolvePublicOrRequestOrigin(r, s.publicURL)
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
	readCounter := func(key string) (int, int64) {
		entry, found, err := s.cache.GetEntry(ctx, key)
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
	_ = s.cache.PutJSON(ctx, minKey, map[string]any{"count": minCnt + 1, "expiresAt": minExp}, &minExp)
	_ = s.cache.PutJSON(ctx, dayKey, map[string]any{"count": dayCnt + 1, "expiresAt": dayExp}, &dayExp)
	return true, ""
}

// HandleTelegramWebhook authenticates incoming Telegram webhook updates and dispatches commands or callbacks.
func (s *Service) HandleTelegramWebhook(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "Method Not Allowed"})
		return
	}

	settingsMain, _, err := s.settings.GetMap(r.Context(), repo.SettingsKeyMain)
	if err != nil {
		s.writeInternalError(w, "telegram.webhook.settings", err, "读取系统设置失败")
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
		userID := AnyIDToString(from["id"])
		chatID := AnyIDToString(chat["id"])
		msgID, _ := repo.ToInt64(msg["message_id"])
		if allowed, reason := checkTelegramUserAllowed(userID, tgCfg); !allowed {
			s.answerTelegramCallback(r.Context(), botToken, cbID, reason, true)
			writeJSON(w, http.StatusOK, map[string]any{"ok": true})
			return
		}
		dataCmd := trimmedStr(cb, "data")
		if chatID != "" && dataCmd != "" {
			s.handleTelegramCallbackQuery(r, cbID, chatID, userID, msgID, dataCmd, botToken, settingsMain, tgCfg)
		} else {
			s.answerTelegramCallback(r.Context(), botToken, cbID, "", false)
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
	userID := AnyIDToString(from["id"])
	chatID := AnyIDToString(chat["id"])
	if userID == "" || chatID == "" {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	}

	if allowed, reason := checkTelegramUserAllowed(userID, tgCfg); !allowed {
		if botToken != "" {
			_ = s.sendTelegramHTML(r.Context(), botToken, chatID, "⛔ "+html.EscapeString(reason))
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	}

	if msg["document"] != nil {
		s.tgHandleDocumentMessage(r.Context(), botToken, chatID, userID, msg, tgCfg)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	}

	text := strings.TrimSpace(strVal(msg, "text"))
	if text == "" {
		text = strings.TrimSpace(strVal(msg, "caption"))
	}
	if text == "" {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	}

	s.dispatchTelegramText(r, chatID, userID, text, botToken, settingsMain, tgCfg)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Service) dispatchTelegramText(r *http.Request, chatID, userID, text, botToken string, settingsMain, tgCfg map[string]any) {
	ctx := r.Context()
	reply := func(htmlMsg string) {
		if botToken != "" {
			_ = s.sendTelegramHTML(ctx, botToken, chatID, htmlMsg)
		}
	}

	if strings.HasPrefix(text, "/") {
		fields := strings.Fields(text)
		cmd := strings.ToLower(strings.Split(fields[0], "@")[0])
		args := fields[1:]

		switch cmd {
		case "/start":
			s.tgRenderStart(ctx, botToken, chatID)
		case "/menu":
			s.tgRenderMenu(ctx, botToken, chatID, 0)
		case "/help":
			s.tgRenderHelp(ctx, botToken, chatID, 0)
		case "/id":
			reply(fmt.Sprintf("🆔 User ID: <code>%s</code>\nChat ID: <code>%s</code>", html.EscapeString(userID), html.EscapeString(chatID)))
		case "/test":
			reply("✅ Telegram Webhook 连接正常")
		case "/status", "/stats":
			s.tgRenderStats(ctx, botToken, chatID, 0)
		case "/info", "/detail":
			if len(args) > 0 {
				if idx, err := parsePositiveIndex(args[0]); err == nil {
					s.tgRenderItemActions(ctx, botToken, chatID, userID, 0, "node", idx-1, tgCfg)
					return
				}
			}
			s.tgRenderStats(ctx, botToken, chatID, 0)
		case "/subs":
			s.tgRenderList(ctx, botToken, chatID, userID, 0, "sub", 0, "", tgCfg)
		case "/nodes":
			s.tgRenderList(ctx, botToken, chatID, userID, 0, "node", 0, "", tgCfg)
		case "/list":
			if len(args) > 0 {
				arg := strings.ToLower(strings.TrimSpace(args[0]))
				if arg == "node" || arg == "节点" {
					s.tgRenderList(ctx, botToken, chatID, userID, 0, "node", 0, "", tgCfg)
					return
				}
				if arg == "sub" || arg == "airport" || arg == "subscription" || arg == "订阅" || arg == "机场" {
					s.tgRenderList(ctx, botToken, chatID, userID, 0, "sub", 0, "", tgCfg)
					return
				}
			}
			s.tgRenderListTypeSelector(ctx, botToken, chatID, 0)
		case "/tags", "/tag":
			itemType := "node"
			if len(args) > 0 && strings.ToLower(strings.TrimSpace(args[0])) == "sub" {
				itemType = "sub"
			}
			s.tgRenderTagManage(ctx, botToken, chatID, 0, itemType)
		case "/trename":
			if len(args) < 2 {
				reply("✏️ <b>重命名标签</b>\n\n用法：<code>/trename 旧标签名 新标签名</code>\n例：<code>/trename 导入 香港节点</code>")
				return
			}
			oldName := args[0]
			newName := strings.TrimSpace(strings.Join(args[1:], " "))
			n := s.tgApplyTagOperation(ctx, "node", oldName, "rename", newName)
			n += s.tgApplyTagOperation(ctx, "sub", oldName, "rename", newName)
			if n > 0 {
				reply(fmt.Sprintf("✅ 已将标签 <b>%s</b> 重命名为 <b>%s</b>（%d 项）", html.EscapeString(oldName), html.EscapeString(newName), n))
			} else {
				reply(fmt.Sprintf("⚠️ 未找到标签 <b>%s</b>", html.EscapeString(oldName)))
			}
		case "/bind":
			if len(args) > 0 {
				profs, _ := s.data.ListProfiles(ctx)
				var matched map[string]any
				if idx, err := parsePositiveIndex(args[0]); err == nil && idx-1 < len(profs) {
					matched = profs[idx-1]
				} else {
					for _, p := range profs {
						if strings.EqualFold(trimmedStr(p, "id"), args[0]) || strings.EqualFold(trimmedStr(p, "customId"), args[0]) {
							matched = p
							break
						}
					}
				}
				if matched == nil {
					reply("⚠️ 未找到指定的订阅组")
					return
				}
				tgSetBoundProfileID(settingsMain, tgCfg, userID, trimmedStr(matched, "id"))
				_ = s.settings.PutJSON(ctx, repo.SettingsKeyMain, settingsMain)
				reply(fmt.Sprintf("✅ 已绑定默认订阅组：<b>%s</b>", html.EscapeString(trimmedStr(matched, "name"))))
				return
			}
			s.tgRenderBindPanel(ctx, botToken, chatID, userID, 0, tgCfg)
		case "/import":
			s.tgHandleImportCmd(ctx, botToken, chatID, userID, args, settingsMain, tgCfg)
		case "/export":
			s.tgHandleExportCmd(ctx, botToken, chatID, args)
		case "/sort":
			if !isTelegramAdminCommandAllowed(userID, chatID, settingsMain, tgCfg) {
				reply("⛔ 仅管理员可执行此命令")
				return
			}
			s.tgHandleSortCmd(ctx, botToken, chatID, args)
		case "/dup", "/dedup":
			if !isTelegramAdminCommandAllowed(userID, chatID, settingsMain, tgCfg) {
				reply("⛔ 仅管理员可执行此命令")
				return
			}
			s.tgHandleDupCmd(ctx, botToken, chatID, args)
		case "/unbind":
			tgSetBoundProfileID(settingsMain, tgCfg, userID, "")
			_ = s.settings.PutJSON(ctx, repo.SettingsKeyMain, settingsMain)
			reply("✅ 已解除绑定")
		case "/enable", "/on", "/disable", "/off":
			wantEnabled := cmd == "/enable" || cmd == "/on"
			if len(args) == 0 {
				reply(fmt.Sprintf("用法: <code>%s &lt;序号[,序号2]|all|全部|ID&gt;</code>", cmd))
				return
			}
			if strings.EqualFold(args[0], "all") || args[0] == "全部" {
				n := s.tgSetAllEnabled(ctx, wantEnabled)
				if wantEnabled {
					reply(fmt.Sprintf("✅ 已全部启用（变更 %d 项）", n))
				} else {
					reply(fmt.Sprintf("⛔ 已全部禁用（变更 %d 项）", n))
				}
				return
			}
			all, _ := s.data.ListResources(ctx)
			nodes := tgFilterByType(all, "node")
			targets, _ := tgParseTargetItems(args, nodes)
			if len(targets) == 0 {
				reply("⚠️ 未匹配到有效节点，请输入序号（如 1,3）、ID 或 all")
				return
			}
			for _, it := range targets {
				it["enabled"] = wantEnabled
			}
			_ = s.data.PutManyResources(ctx, targets)
			invalidateNodeCaches(ctx, s.cache, s.data)
			if wantEnabled {
				reply(fmt.Sprintf("✅ 已启用 <b>%d</b> 个节点", len(targets)))
			} else {
				reply(fmt.Sprintf("⛔ 已禁用 <b>%d</b> 个节点", len(targets)))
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
			all, _ := s.data.ListResources(ctx)
			items := tgFilterByType(all, itemType)
			if idx-1 >= len(items) {
				reply("⚠️ 序号超出范围")
				return
			}
			items[idx-1]["name"] = newName
			_ = s.data.PutResource(ctx, items[idx-1])
			invalidateNodeCaches(ctx, s.cache, s.data)
			reply(fmt.Sprintf("✅ 已重命名为 <b>%s</b>", html.EscapeString(newName)))
		case "/delete", "/del", "/rm":
			if !isTelegramAdminCommandAllowed(userID, chatID, settingsMain, tgCfg) {
				reply("⛔ 仅管理员可执行此命令")
				return
			}
			if len(args) == 0 {
				reply("用法: <code>/delete &lt;序号[,序号2]|all|全部|ID&gt;</code>")
				return
			}
			all, _ := s.data.ListResources(ctx)
			nodes := tgFilterByType(all, "node")
			targets, _ := tgParseTargetItems(args, nodes)
			if len(targets) == 0 {
				reply("⚠️ 未匹配到有效节点，请输入序号（如 1,3）、ID 或 all")
				return
			}
			var ids []string
			for _, it := range targets {
				if id := trimmedStr(it, "id"); id != "" {
					ids = append(ids, id)
				}
			}
			_ = s.data.DeleteResourcesByIDs(ctx, ids)
			_, _ = s.data.PruneManualNodeRefsFromProfiles(ctx, ids)
			invalidateNodeCaches(ctx, s.cache, s.data)
			reply(fmt.Sprintf("🗑️ 已删除 <b>%d</b> 个节点", len(ids)))
		case "/copy", "/cp":
			if len(args) == 0 {
				reply("用法: <code>/copy &lt;序号[,序号2]|all|全部|ID&gt;</code>")
				return
			}
			all, _ := s.data.ListResources(ctx)
			nodes := tgFilterByType(all, "node")
			targets, _ := tgParseTargetItems(args, nodes)
			if len(targets) == 0 {
				reply("⚠️ 未匹配到有效节点，请输入序号（如 1,3）、ID 或 all")
				return
			}
			var links []string
			for _, it := range targets {
				if u := trimmedStr(it, "url"); u != "" {
					links = append(links, u)
				}
			}
			reply(fmt.Sprintf("📋 <b>节点链接 (%d)</b>\n\n<code>%s</code>", len(links), html.EscapeString(strings.Join(links, "\n"))))
		case "/profiles":
			profs, _ := s.data.ListProfiles(ctx)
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
		case "/sub", "/subscription":
			origin := resolvePublicOrRequestOrigin(r, s.publicURL)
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
		case "/search", "/find":
			if len(args) == 0 {
				reply("用法: /search &lt;关键词&gt;")
				return
			}
			kw := strings.ToLower(strings.Join(args, " "))
			resources, _ := s.data.ListResources(ctx)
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
			if s.cron != nil {
				summary, err := s.cron.RunSubscriptions(ctx, true)
				if err != nil {
					reply("❌ 刷新失败: " + html.EscapeString(err.Error()))
					return
				}
				reply(fmt.Sprintf("🔄 <b>订阅刷新完成</b>\n成功 %v / 共 %v", summary["refreshed"], summary["total"]))
				return
			}
			invalidateNodeCaches(ctx, s.cache, s.data)
			reply("🔄 已清理节点缓存")
		case "/backup":
			if !isTelegramAdminCommandAllowed(userID, chatID, settingsMain, tgCfg) {
				reply("⛔ 仅管理员可执行此命令")
				return
			}
			if s.backup == nil {
				reply("❌ 备份服务未初始化")
				return
			}
			target := ""
			if len(args) > 0 {
				target = strings.ToLower(strings.TrimSpace(args[0]))
			}
			switch target {
			case "r2":
				res, err := s.backup.RunR2Backup(ctx, "telegram", "")
				if err != nil {
					reply("❌ R2 备份失败: " + html.EscapeString(err.Error()))
					return
				}
				reply(fmt.Sprintf("💾 <b>R2 备份完成</b>\n文件: <code>%s</code>", html.EscapeString(fmt.Sprint(res["file"]))))
			case "webdav":
				res, err := s.backup.RunWebdavBackup(ctx, "telegram", "")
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
					res, err := s.backup.RunWebdavBackup(ctx, "telegram", "")
					if err != nil {
						reply("❌ 备份失败: " + html.EscapeString(err.Error()))
						return
					}
					reply(fmt.Sprintf("💾 <b>备份完成</b>\n文件: <code>%s</code>", html.EscapeString(fmt.Sprint(res["file"]))))
					return
				}
				var lines []string
				if wdEnabled {
					if res, err := s.backup.RunWebdavBackup(ctx, "telegram", ""); err != nil {
						lines = append(lines, "❌ WebDAV 备份失败: "+html.EscapeString(err.Error()))
					} else {
						lines = append(lines, fmt.Sprintf("✅ WebDAV: <code>%s</code>", html.EscapeString(fmt.Sprint(res["file"]))))
					}
				}
				if r2Enabled {
					if res, err := s.backup.RunR2Backup(ctx, "telegram", ""); err != nil {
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
			if !isTelegramAdminCommandAllowed(userID, chatID, settingsMain, tgCfg) {
				reply("⛔ 仅管理员可执行此命令")
				return
			}
			if s.rotateSubscriptionToken == nil {
				reply("❌ 轮换服务未初始化")
				return
			}
			origin := resolvePublicOrRequestOrigin(r, s.publicURL)
			res, status := s.rotateSubscriptionToken(ctx, origin, true, "telegram")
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
	allowed, rateReason := s.checkTelegramRateLimit(ctx, userID, tgCfg)
	if !allowed {
		reply("⏳ " + html.EscapeString(rateReason))
		return
	}

	s.tgHandlePlainTextImport(ctx, botToken, chatID, userID, text, tgCfg)
}
