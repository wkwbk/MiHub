package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"log"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/notify"
	"github.com/wkwbk/MiHub/internal/auth"
	"github.com/wkwbk/MiHub/internal/backup"
	"github.com/wkwbk/MiHub/internal/cron"
	"github.com/wkwbk/MiHub/internal/httpx"
	"github.com/wkwbk/MiHub/internal/logging"
	"github.com/wkwbk/MiHub/internal/netutil"
	"github.com/wkwbk/MiHub/internal/repo"
)

const defaultTelegramAPIBaseURL = notify.DefaultTelegramAPIBaseURL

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
	{Command: "workers", Description: "查看代理主机状态"},
	{Command: "certs", Description: "查看 TLS 证书有效期"},
	{Command: "restart", Description: "重启主机代理内核"},
	{Command: "id", Description: "查看当前用户与聊天 ID"},
	{Command: "help", Description: "帮助说明"},
}

// AnyIDToString normalizes string or numeric Telegram chat/user IDs into a trimmed string.
func AnyIDToString(v any) string {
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

// CoreStatus summarizes installation and runtime state for one proxy core.
type CoreStatus struct {
	Installed bool
	Running   bool
}

// WorkerSummary describes an Agent Worker host for Telegram operational commands.
type WorkerSummary struct {
	ID         string
	Name       string
	Region     string
	PublicHost string
	Online     bool
	Cores      map[string]CoreStatus
	LastError  string
}

// CertSummary describes a Master-managed or Worker-local certificate for /certs.
type CertSummary struct {
	Domain     string
	Source     string // "master" | "worker"
	WorkerName string
	DaysLeft   int
	Method     string
}

// AgentOps exposes Agent Hub host/cert inspection and remote restart operations to the Telegram service.
type AgentOps interface {
	ListWorkerSummaries() []WorkerSummary
	ListCertSummaries() []CertSummary
	DispatchRestartCommand(workerQuery, core string) (workerName, action string, err error)
}

// Deps supplies repository, scheduler, backup, and callback dependencies to the Telegram service.
type Deps struct {
	Settings                *repo.SettingsRepo
	Data                    *repo.DataRepo
	Cache                   *repo.CacheRepo
	Backup                  *backup.Service
	Cron                    *cron.Scheduler
	Agent                   AgentOps
	PublicURL               string
	Logger                  *log.Logger
	LogManager              *logging.Manager
	OutboundPolicy          netutil.OutboundPolicy
	TestBaseURL             string
	RotateSubscriptionToken func(ctx context.Context, baseOrigin string, force bool, source string) (map[string]any, int)
}

// Service implements outbound panel notifications and interactive Telegram Bot webhook/command handling.
type Service struct {
	mu                      sync.RWMutex
	settings                *repo.SettingsRepo
	data                    *repo.DataRepo
	cache                   *repo.CacheRepo
	backup                  *backup.Service
	cron                    *cron.Scheduler
	agent                   AgentOps
	publicURL               string
	logger                  *log.Logger
	logMgr                  *logging.Manager
	outboundPolicy          netutil.OutboundPolicy
	testTelegramBaseURL     string
	rotateSubscriptionToken func(ctx context.Context, baseOrigin string, force bool, source string) (map[string]any, int)
}

// NewService constructs a Telegram notification and bot service.
func NewService(deps Deps) *Service {
	return &Service{
		settings:                deps.Settings,
		data:                    deps.Data,
		cache:                   deps.Cache,
		backup:                  deps.Backup,
		cron:                    deps.Cron,
		agent:                   deps.Agent,
		publicURL:               deps.PublicURL,
		logger:                  deps.Logger,
		logMgr:                  deps.LogManager,
		outboundPolicy:          deps.OutboundPolicy,
		testTelegramBaseURL:     strings.TrimRight(strings.TrimSpace(deps.TestBaseURL), "/"),
		rotateSubscriptionToken: deps.RotateSubscriptionToken,
	}
}

func (s *Service) tgLog(ctx context.Context) *slog.Logger {
	if s != nil && s.logMgr != nil {
		return s.logMgr.Module("system")
	}
	return logging.L(ctx, "system")
}

// SetBaseURL overrides the Telegram Bot API base URL for unit tests.
func (s *Service) SetBaseURL(baseURL string) {
	s.mu.Lock()
	s.testTelegramBaseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	s.mu.Unlock()
}

// SetOutboundPolicy updates the outbound HTTP policy (private-network allowance and custom transport).
func (s *Service) SetOutboundPolicy(policy netutil.OutboundPolicy) {
	s.mu.Lock()
	s.outboundPolicy = policy
	s.mu.Unlock()
}

func (s *Service) getOutboundPolicy() netutil.OutboundPolicy {
	s.mu.RLock()
	policy := s.outboundPolicy
	s.mu.RUnlock()
	return policy
}

func (s *Service) writeInternalError(w http.ResponseWriter, r *http.Request, op string, err error, clientMsg string) {
	ctx := context.Background()
	if r != nil {
		ctx = r.Context()
	}
	if err != nil {
		s.tgLog(ctx).ErrorContext(ctx, "telegram request failed", "op", op, "err", err.Error())
	}
	if strings.TrimSpace(clientMsg) == "" {
		clientMsg = "服务器内部错误，请稍后重试"
	}
	httpx.WriteJSON(w, http.StatusInternalServerError, map[string]any{"error": clientMsg})
}

// panelEventEnabled reports whether eventType is subscribed under panel events.
func panelEventEnabled(cfg NotificationSettings, eventType string) bool {
	if !cfg.PanelEvents.Enabled {
		return false
	}
	switch eventType {
	case "subscription_access":
		return cfg.PanelEvents.SubscriptionAccess
	case "subscription_sync":
		return cfg.PanelEvents.SubscriptionSync
	case "token_rotate":
		return cfg.PanelEvents.TokenRotate
	case "guestbook":
		return cfg.PanelEvents.Guestbook
	case "settings_update":
		return cfg.PanelEvents.SettingsUpdate
	}
	return true
}

// WillDispatchPanelNotification reports whether DispatchPanelNotification would attempt delivery
// (event subscribed and at least one channel configured), without sending anything.
func (s *Service) WillDispatchPanelNotification(settingsMain map[string]any, eventType string) bool {
	cfg := ResolveNotificationSettings(settingsMain)
	if !panelEventEnabled(cfg, eventType) {
		return false
	}
	hasTG := cfg.Telegram.Enabled && cfg.Telegram.BotToken != "" && cfg.Telegram.ChatID != ""
	hasWebhook := cfg.Webhook.Enabled && cfg.Webhook.URL != ""
	return hasTG || hasWebhook
}

// DispatchPanelNotification routes a panel event to enabled outbound channels (Telegram and/or Webhook).
func (s *Service) DispatchPanelNotification(ctx context.Context, settingsMain map[string]any, eventType, title, htmlBody, plainBody string) bool {
	cfg := ResolveNotificationSettings(settingsMain)
	if !panelEventEnabled(cfg, eventType) {
		return false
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
		if notify.SendWebhook(ctx, cfg.Webhook.URL, cfg.Webhook.Secret, "mihub-panel", eventType, title, body, s.getOutboundPolicy()) == nil {
			delivered = true
		}
	}
	return delivered
}

func (s *Service) telegramBaseURL() string {
	s.mu.RLock()
	baseURL := s.testTelegramBaseURL
	s.mu.RUnlock()
	if strings.TrimSpace(baseURL) != "" {
		return baseURL
	}
	return defaultTelegramAPIBaseURL
}

func (s *Service) telegramHTTPClient(timeout time.Duration) *http.Client {
	policy := s.getOutboundPolicy()
	c := netutil.NewPooledHTTPClient(timeout)
	if policy.Transport != nil {
		c.Transport = policy.Transport
	}
	return c
}

type tgAPIResult = notify.TelegramAPIResult

func callTelegramBotAPI(ctx context.Context, client *http.Client, baseURL, botToken, method string, payload any) tgAPIResult {
	return notify.CallTelegramBotAPI(ctx, client, baseURL, botToken, method, payload)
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
		httpx.WriteStandardError(w, http.StatusMethodNotAllowed, "Method Not Allowed", "INTERNAL_ERROR")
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
	saved := ResolveNotificationSettings(settingsMain)

	channel := strings.ToLower(httpx.TrimmedStr(body, "channel"))
	if channel == "" {
		channel = "telegram"
	}

	skipSaved := httpx.ToBoolFlag(body["skipSavedSecret"])
	botToken := httpx.TrimmedStr(body, "botToken")
	if botToken == "" && !skipSaved {
		botToken = saved.Telegram.BotToken
	}
	chatID := AnyIDToString(body["chatId"])
	if chatID == "" {
		chatID = saved.Telegram.ChatID
	}

	webhookURL := httpx.TrimmedStr(body, "webhookUrl")
	if webhookURL == "" {
		webhookURL = saved.Webhook.URL
	}
	webhookSecret := httpx.TrimmedStr(body, "webhookSecret")
	if webhookSecret == "" && !skipSaved {
		webhookSecret = saved.Webhook.Secret
	}

	nowUTC8 := time.Now().UTC().Add(8 * time.Hour).Format("2006-01-02 15:04:05")
	tgMsg := fmt.Sprintf("🔔 <b>通知测试</b> 🔔\n\n这是来自 MiHub 的测试消息，用于验证您的配置是否正确。\n🕒 时间: %s (UTC+8)", nowUTC8)
	whBody := fmt.Sprintf("这是来自 MiHub 的 Webhook 测试消息，用于验证您的配置是否正确。\n时间: %s (UTC+8)", nowUTC8)

	switch channel {
	case "telegram":
		if botToken == "" || chatID == "" {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{
				"success": false,
				"error":   "Bot Token 或 Chat ID 不能为空",
			})
			return
		}
		res := s.sendTelegramHTML(r.Context(), botToken, chatID, tgMsg)
		if res.Ok {
			httpx.WriteJSON(w, http.StatusOK, map[string]any{
				"success": true,
				"message": "Telegram 测试通知发送成功",
				"detail":  res.Raw,
			})
			return
		}
		httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{
			"success": false,
			"error":   res.Error,
			"detail":  res.Raw,
		})

	case "webhook":
		if webhookURL == "" {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{
				"success": false,
				"error":   "Webhook URL 不能为空",
			})
			return
		}
		if err := notify.SendWebhook(r.Context(), webhookURL, webhookSecret, "mihub-panel", "test", "MiHub 通知测试", whBody, s.getOutboundPolicy()); err != nil {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{
				"success": false,
				"error":   err.Error(),
			})
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{
			"success": true,
			"message": "Webhook 测试通知发送成功",
		})

	case "all":
		hasTG := botToken != "" && chatID != ""
		hasWH := webhookURL != ""
		if !hasTG && !hasWH {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{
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
			if err := notify.SendWebhook(r.Context(), webhookURL, webhookSecret, "mihub-panel", "test", "MiHub 通知测试", whBody, s.getOutboundPolicy()); err != nil {
				detail["webhook"] = err.Error()
				errs = append(errs, "Webhook: "+err.Error())
			} else {
				detail["webhook"] = map[string]any{"ok": true}
			}
		}
		if len(errs) > 0 {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{
				"success": false,
				"error":   strings.Join(errs, "; "),
				"detail":  detail,
			})
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{
			"success": true,
			"message": "测试通知发送成功",
			"detail":  detail,
		})

	default:
		httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{
			"success": false,
			"error":   "不支持的测试渠道",
		})
	}
}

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
		httpx.WriteStandardError(w, http.StatusMethodNotAllowed, "Method Not Allowed", "INTERNAL_ERROR")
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

	client := s.telegramHTTPClient(8 * time.Second)
	baseURL := s.telegramBaseURL()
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
		_ = callTelegramBotAPI(r.Context(), client, baseURL, botToken, "deleteWebhook", map[string]any{
			"drop_pending_updates": false,
		})
		whRes = tgAPIResult{
			Ok:      true,
			Skipped: true,
			Error:   "Long Polling mode active (webhook disabled)",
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
		errs = append(errs, "setWebhook: "+whRes.Error)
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
	s.processTelegramUpdate(r, body, settingsMain, tgCfg, botToken)
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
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
			_ = s.sendTelegramHTML(ctx, botToken, chatID, "⛔ "+html.EscapeString(reason))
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
	client := s.telegramHTTPClient(time.Duration(timeoutSec+10) * time.Second)
	res := callTelegramBotAPI(ctx, client, s.telegramBaseURL(), botToken, "getUpdates", map[string]any{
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
		if uid, ok := repo.ToInt64(upd["update_id"]); ok && uid >= nextOffset {
			nextOffset = uid + 1
		}
		s.processTelegramUpdate((&http.Request{}).WithContext(ctx), upd, settingsMain, tgCfg, botToken)
	}
	return nextOffset, nil
}

// StartPolling runs a background Telegram Long Polling loop when pollingMode is enabled in settings.
func (s *Service) StartPolling(ctx context.Context) {
	if s == nil || s.settings == nil {
		return
	}
	var offset int64
	deletedForToken := ""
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
			select {
			case <-time.After(5 * time.Second):
				continue
			case <-ctx.Done():
				return
			}
		}

		if deletedForToken != botToken {
			_ = callTelegramBotAPI(ctx, s.telegramHTTPClient(8*time.Second), s.telegramBaseURL(), botToken, "deleteWebhook", map[string]any{
				"drop_pending_updates": false,
			})
			deletedForToken = botToken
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
		offset = nextOffset
	}
}

func (s *Service) dispatchTelegramText(r *http.Request, chatID, userID, text, botToken string, settingsMain, tgCfg map[string]any) {
	ctx := r.Context()
	cmdCtx := tgCmdContext{
		s:            s,
		r:            r,
		ctx:          ctx,
		chatID:       chatID,
		userID:       userID,
		botToken:     botToken,
		settingsMain: settingsMain,
		tgCfg:        tgCfg,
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
			cmdCtx.reply(fmt.Sprintf("🆔 User ID: <code>%s</code>\nChat ID: <code>%s</code>", html.EscapeString(userID), html.EscapeString(chatID)))
		case "/test":
			cmdCtx.reply("✅ Telegram Webhook 连接正常")
		case "/status", "/stats":
			s.tgRenderStats(ctx, botToken, chatID, 0)
		case "/info", "/detail":
			cmdCtx.handleInfo(args)
		case "/subs":
			s.tgRenderList(ctx, botToken, chatID, userID, 0, "sub", 0, "", tgCfg)
		case "/nodes":
			s.tgRenderList(ctx, botToken, chatID, userID, 0, "node", 0, "", tgCfg)
		case "/list":
			cmdCtx.handleList(args)
		case "/tags", "/tag":
			itemType := "node"
			if len(args) > 0 && strings.ToLower(strings.TrimSpace(args[0])) == "sub" {
				itemType = "sub"
			}
			s.tgRenderTagManage(ctx, botToken, chatID, 0, itemType)
		case "/trename":
			cmdCtx.handleTagRename(args)
		case "/bind":
			cmdCtx.handleBind(args)
		case "/import":
			s.tgHandleImportCmd(ctx, botToken, chatID, userID, args, settingsMain, tgCfg)
		case "/export":
			s.tgHandleExportCmd(ctx, botToken, chatID, args)
		case "/sort":
			if !isTelegramAdminCommandAllowed(userID, chatID, settingsMain, tgCfg) {
				cmdCtx.reply("⛔ 仅管理员可执行此命令")
				return
			}
			s.tgHandleSortCmd(ctx, botToken, chatID, args)
		case "/dup", "/dedup":
			if !isTelegramAdminCommandAllowed(userID, chatID, settingsMain, tgCfg) {
				cmdCtx.reply("⛔ 仅管理员可执行此命令")
				return
			}
			s.tgHandleDupCmd(ctx, botToken, chatID, args)
		case "/unbind":
			cmdCtx.handleUnbind()
		case "/enable", "/on", "/disable", "/off":
			cmdCtx.handleToggle(cmd, args)
		case "/rename":
			cmdCtx.handleRename(args)
		case "/delete", "/del", "/rm":
			cmdCtx.handleDelete(args)
		case "/copy", "/cp":
			cmdCtx.handleCopy(args)
		case "/profiles":
			s.tgRenderProfiles(r, botToken, chatID, 0, settingsMain, 0)
		case "/sub", "/subscription":
			cmdCtx.handleSub(args)
		case "/search", "/find":
			cmdCtx.handleSearch(args)
		case "/refresh":
			cmdCtx.handleRefresh()
		case "/backup":
			cmdCtx.handleBackup(args)
		case "/rotate":
			cmdCtx.handleRotate()
		case "/workers":
			cmdCtx.handleWorkers()
		case "/certs":
			cmdCtx.handleCerts()
		case "/restart":
			cmdCtx.handleRestart(args)
		case "/cancel":
			cmdCtx.reply("已取消当前操作")
		default:
			cmdCtx.reply("❓ 未知命令，发送 /help 查看帮助")
		}
		return
	}

	// Non-command message: ingest proxy URIs or http(s):// subscription URLs with rate-limiting.
	allowed, rateReason := s.checkTelegramRateLimit(ctx, userID, tgCfg)
	if !allowed {
		cmdCtx.reply("⏳ " + html.EscapeString(rateReason))
		return
	}

	s.tgHandlePlainTextImport(ctx, botToken, chatID, userID, text, tgCfg)
}
