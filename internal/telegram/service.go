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
	"sync"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/notify"
	"github.com/wkwbk/MiHub/internal/auth"
	"github.com/wkwbk/MiHub/internal/backup"
	"github.com/wkwbk/MiHub/internal/cron"
	"github.com/wkwbk/MiHub/internal/httpx"
	"github.com/wkwbk/MiHub/internal/netutil"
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
	{Command: "workers", Description: "查看代理主机状态"},
	{Command: "certs", Description: "查看 TLS 证书有效期"},
	{Command: "restart", Description: "重启主机代理内核"},
	{Command: "id", Description: "查看当前用户与聊天 ID"},
	{Command: "help", Description: "帮助说明"},
}

// WorkerSummary describes an Agent Worker host for Telegram operational commands.
type WorkerSummary struct {
	ID               string
	Name             string
	Region           string
	PublicHost       string
	Online           bool
	XrayInstalled    bool
	XrayRunning      bool
	SingboxInstalled bool
	SingboxRunning   bool
	LastError        string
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
		outboundPolicy:          deps.OutboundPolicy,
		testTelegramBaseURL:     strings.TrimRight(strings.TrimSpace(deps.TestBaseURL), "/"),
		rotateSubscriptionToken: deps.RotateSubscriptionToken,
	}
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
	httpx.WriteJSON(w, http.StatusInternalServerError, map[string]any{"error": clientMsg})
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
	c := &http.Client{Timeout: timeout}
	if policy.Transport != nil {
		c.Transport = policy.Transport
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

	pollingEnabled := isTelegramPollingEnabled(settingsMain, tgCfg) || httpx.ToBoolFlag(body["pollingMode"])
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
		httpx.WriteJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "Method Not Allowed"})
		return
	}

	settingsMain, _, err := s.settings.GetMap(r.Context(), repo.SettingsKeyMain)
	if err != nil {
		s.writeInternalError(w, "telegram.webhook.settings", err, "读取系统设置失败")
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

func isTelegramPollingEnabled(settingsMain, tgCfg map[string]any) bool {
	if tgCfg != nil && httpx.ToBoolFlag(tgCfg["pollingMode"]) {
		return true
	}
	if settingsMain != nil && httpx.ToBoolFlag(settingsMain["telegramBotPolling"]) {
		return true
	}
	return false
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
	if tgCfg == nil || !httpx.ToBoolFlag(tgCfg["enabled"]) || !isTelegramPollingEnabled(settingsMain, tgCfg) {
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
		enabled := tgCfg != nil && httpx.ToBoolFlag(tgCfg["enabled"]) && isTelegramPollingEnabled(settingsMain, tgCfg)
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
			if s.logger != nil {
				s.logger.Printf("[telegram] polling warn: %v", pollErr)
			}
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
				itemType := "node"
				infoArgs := args
				if len(infoArgs) >= 2 && strings.EqualFold(infoArgs[0], "sub") {
					itemType = "sub"
					infoArgs = infoArgs[1:]
				}
				if idx, err := parsePositiveIndex(infoArgs[0]); err == nil {
					s.tgRenderItemActions(ctx, botToken, chatID, userID, 0, itemType, idx-1, tgCfg)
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
				matched := tgProfileMatchQuery(profs, strings.Join(args, " "))
				if matched == nil {
					reply("⚠️ 未找到指定的订阅组")
					return
				}
				tgSetBoundProfileID(settingsMain, tgCfg, userID, httpx.TrimmedStr(matched, "id"))
				_ = s.settings.PutJSON(ctx, repo.SettingsKeyMain, settingsMain)
				reply(fmt.Sprintf("✅ 已绑定默认订阅组：<b>%s</b>", html.EscapeString(httpx.TrimmedStr(matched, "name"))))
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
				reply(fmt.Sprintf("用法: <code>%s [sub] &lt;序号[,序号2]|all|全部|ID&gt;</code>", cmd))
				return
			}
			if strings.EqualFold(args[0], "all") || args[0] == "全部" {
				if !isTelegramAdminCommandAllowed(userID, chatID, settingsMain, tgCfg) {
					reply("⛔ 仅管理员可执行全量启停操作")
					return
				}
				n := s.tgSetAllEnabled(ctx, wantEnabled)
				if wantEnabled {
					reply(fmt.Sprintf("✅ 已全部启用（变更 %d 项）", n))
				} else {
					reply(fmt.Sprintf("⛔ 已全部禁用（变更 %d 项）", n))
				}
				return
			}
			itemType := "node"
			targetArgs := args
			typeLabel := "节点"
			if len(targetArgs) >= 2 && strings.EqualFold(targetArgs[0], "sub") {
				itemType = "sub"
				typeLabel = "订阅"
				targetArgs = targetArgs[1:]
			}
			all, _ := s.data.ListResources(ctx)
			items := tgFilterByType(all, itemType)
			targets, isAll := tgParseTargetItems(targetArgs, items)
			if isAll && !isTelegramAdminCommandAllowed(userID, chatID, settingsMain, tgCfg) {
				reply("⛔ 仅管理员可执行全量启停操作")
				return
			}
			if len(targets) == 0 {
				reply(fmt.Sprintf("⚠️ 未匹配到有效%s，请输入序号（如 1,3）、ID 或 all", typeLabel))
				return
			}
			for _, it := range targets {
				it["enabled"] = wantEnabled
			}
			_ = s.data.PutManyResources(ctx, targets)
			repo.InvalidateNodeCaches(ctx, s.cache, s.data)
			if wantEnabled {
				reply(fmt.Sprintf("✅ 已启用 <b>%d</b> 个%s", len(targets), typeLabel))
			} else {
				reply(fmt.Sprintf("⛔ 已禁用 <b>%d</b> 个%s", len(targets), typeLabel))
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
			repo.InvalidateNodeCaches(ctx, s.cache, s.data)
			reply(fmt.Sprintf("✅ 已重命名为 <b>%s</b>", html.EscapeString(newName)))
		case "/delete", "/del", "/rm":
			if !isTelegramAdminCommandAllowed(userID, chatID, settingsMain, tgCfg) {
				reply("⛔ 仅管理员可执行此命令")
				return
			}
			if len(args) == 0 {
				reply("用法: <code>/delete [sub] &lt;序号[,序号2]|all|全部|ID&gt;</code>")
				return
			}
			itemType := "node"
			targetArgs := args
			typeLabel := "节点"
			if len(targetArgs) >= 2 && strings.EqualFold(targetArgs[0], "sub") {
				itemType = "sub"
				typeLabel = "订阅"
				targetArgs = targetArgs[1:]
			}
			all, _ := s.data.ListResources(ctx)
			items := tgFilterByType(all, itemType)
			targets, _ := tgParseTargetItems(targetArgs, items)
			if len(targets) == 0 {
				reply(fmt.Sprintf("⚠️ 未匹配到有效%s，请输入序号（如 1,3）、ID 或 all", typeLabel))
				return
			}
			var ids []string
			for _, it := range targets {
				if id := httpx.TrimmedStr(it, "id"); id != "" {
					ids = append(ids, id)
				}
			}
			_ = s.data.DeleteResourcesByIDs(ctx, ids)
			if itemType == "sub" {
				_, _ = s.data.PruneSubscriptionRefsFromProfiles(ctx, ids)
			} else {
				_, _ = s.data.PruneManualNodeRefsFromProfiles(ctx, ids)
			}
			repo.InvalidateNodeCaches(ctx, s.cache, s.data)
			reply(fmt.Sprintf("🗑️ 已删除 <b>%d</b> 个%s", len(ids), typeLabel))
		case "/copy", "/cp":
			if len(args) == 0 {
				reply("用法: <code>/copy [sub] &lt;序号[,序号2]|all|全部|ID&gt;</code>")
				return
			}
			itemType := "node"
			targetArgs := args
			typeLabel := "节点"
			if len(targetArgs) >= 2 && strings.EqualFold(targetArgs[0], "sub") {
				itemType = "sub"
				typeLabel = "订阅"
				targetArgs = targetArgs[1:]
			}
			all, _ := s.data.ListResources(ctx)
			items := tgFilterByType(all, itemType)
			targets, _ := tgParseTargetItems(targetArgs, items)
			if len(targets) == 0 {
				reply(fmt.Sprintf("⚠️ 未匹配到有效%s，请输入序号（如 1,3）、ID 或 all", typeLabel))
				return
			}
			var links []string
			for _, it := range targets {
				if u := httpx.TrimmedStr(it, "url"); u != "" {
					links = append(links, u)
				}
			}
			if len(links) == 0 {
				reply(fmt.Sprintf("⚠️ 匹配的%s没有可复制的链接", typeLabel))
				return
			}
			joined := strings.Join(links, "\n")
			runes := []rune(joined)
			const chunkSize = 3000
			if len(runes) <= chunkSize {
				reply(fmt.Sprintf("📋 <b>%s链接 (%d)</b>\n\n<code>%s</code>", typeLabel, len(links), html.EscapeString(joined)))
				return
			}
			totalChunks := (len(runes) + chunkSize - 1) / chunkSize
			for ci := 0; ci < totalChunks; ci++ {
				start := ci * chunkSize
				end := start + chunkSize
				if end > len(runes) {
					end = len(runes)
				}
				reply(fmt.Sprintf("📋 <b>%s链接 (%d) [%d/%d]</b>\n\n<code>%s</code>",
					typeLabel, len(links), ci+1, totalChunks, html.EscapeString(string(runes[start:end]))))
			}
		case "/profiles":
			s.tgRenderProfiles(r, botToken, chatID, 0, settingsMain, 0)
		case "/sub", "/subscription":
			if len(args) == 0 {
				s.tgRenderSubLinks(r, botToken, chatID, 0, settingsMain)
				return
			}
			origin := strings.TrimRight(auth.ResolvePublicOrRequestOrigin(r, s.publicURL), "/")
			subPath := httpx.TrimmedStr(settingsMain, "profileToken")
			if subPath == "" {
				subPath = "sub"
			}
			query := strings.TrimSpace(strings.Join(args, " "))
			profs, _ := s.data.ListProfiles(ctx)
			if matched := tgProfileMatchQuery(profs, query); matched != nil {
				name := httpx.TrimmedStr(matched, "name")
				if name == "" {
					name = tgProfilePublicID(matched)
				}
				subURL := tgProfileSubURL(origin, subPath, matched)
				shortLink := httpx.TrimmedStr(matched, "shortLink")
				var b strings.Builder
				fmt.Fprintf(&b, "🔗 <b>%s</b>\n", html.EscapeString(name))
				if subURL != "" {
					fmt.Fprintf(&b, "<code>%s</code>", html.EscapeString(subURL))
				}
				if shortLink != "" {
					fmt.Fprintf(&b, "\n📎 短链:\n<code>%s</code>", html.EscapeString(shortLink))
				}
				reply(b.String())
				return
			}
			reply(fmt.Sprintf("🔗 订阅组链接:\n<code>%s/%s/%s</code>", html.EscapeString(origin), html.EscapeString(subPath), html.EscapeString(query)))
		case "/search", "/find":
			if len(args) == 0 {
				reply("用法: <code>/search &lt;关键词&gt;</code>")
				return
			}
			kw := strings.ToLower(strings.Join(args, " "))
			resources, _ := s.data.ListResources(ctx)
			nodeIdx, subIdx := 0, 0
			var hits []string
			for _, it := range resources {
				isSub := repo.IsRemoteSubscriptionRecord(it)
				var idx int
				typeIcon := "🚀"
				if isSub {
					subIdx++
					idx = subIdx
					typeIcon = "📡"
				} else {
					nodeIdx++
					idx = nodeIdx
				}
				name := httpx.StrVal(it, "name")
				urlVal := httpx.StrVal(it, "url")
				if strings.Contains(strings.ToLower(name), kw) || strings.Contains(strings.ToLower(urlVal), kw) {
					statusIcon := "✅"
					if !tgItemEnabled(it) {
						statusIcon = "⛔"
					}
					if name == "" {
						name = "未命名"
					}
					hits = append(hits, fmt.Sprintf("• %s %s <b>#%d</b> %s <code>%s</code>",
						statusIcon, typeIcon, idx, html.EscapeString(name), html.EscapeString(tgItemProtocol(it))))
				}
			}
			if len(hits) == 0 {
				reply("🔍 未找到匹配条目")
				return
			}
			totalHits := len(hits)
			suffix := ""
			if totalHits > 20 {
				hits = hits[:20]
				suffix = fmt.Sprintf("\n\n… 仅展示前 20 条（共 %d 条匹配）", totalHits)
			}
			reply(fmt.Sprintf("🔍 <b>搜索结果 (%d)</b>\n\n%s%s", totalHits, strings.Join(hits, "\n"), suffix))
		case "/refresh":
			if s.cron != nil {
				summary, err := s.cron.RunSubscriptionsSilent(ctx, true)
				if err != nil {
					reply("❌ 刷新失败: " + html.EscapeString(err.Error()))
					return
				}
				reply(fmt.Sprintf("🔄 <b>订阅刷新完成</b>\n成功: <b>%v</b> / 失败: <b>%v</b> / 跳过: <b>%v</b>（共 %v）",
					summary["refreshed"], summary["failed"], summary["skipped"], summary["total"]))
				return
			}
			repo.InvalidateNodeCaches(ctx, s.cache, s.data)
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
					reply("⚠️ 未启用任何云端备份（WebDAV / Cloudflare R2），请先在 Web 面板开启，或使用 <code>/backup webdav</code> / <code>/backup r2</code> 手动指定。")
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
			origin := auth.ResolvePublicOrRequestOrigin(r, s.publicURL)
			res, status := s.rotateSubscriptionToken(ctx, origin, true, "telegram")
			if status >= 400 {
				reply("❌ 轮换 Token 失败: " + html.EscapeString(fmt.Sprint(res["error"])))
				return
			}
			msg := "✅ <b>订阅 Token 已轮换</b>"
			if dataMap, ok := res["data"].(map[string]any); ok {
				if subURL := httpx.TrimmedStr(dataMap, "subUrl"); subURL != "" {
					msg += "\n新主订阅:\n<code>" + html.EscapeString(subURL) + "</code>"
				}
			}
			reply(msg)
		case "/workers":
			if s.agent == nil {
				reply("⚠️ Agent Hub 未启用")
				return
			}
			workers := s.agent.ListWorkerSummaries()
			if len(workers) == 0 {
				reply("🖥️ 当前暂无接入的代理主机")
				return
			}
			var lines []string
			onlineCnt := 0
			for _, wk := range workers {
				if wk.Online {
					onlineCnt++
				}
				icon := "🟢"
				if !wk.Online {
					icon = "🔴"
				}
				name := strings.TrimSpace(wk.Name)
				if name == "" {
					name = wk.ID
				}
				meta := []string{}
				if wk.Region != "" {
					meta = append(meta, wk.Region)
				}
				if wk.XrayInstalled {
					if wk.XrayRunning {
						meta = append(meta, "Xray✓")
					} else {
						meta = append(meta, "Xray✗")
					}
				}
				if wk.SingboxInstalled {
					if wk.SingboxRunning {
						meta = append(meta, "sing-box✓")
					} else {
						meta = append(meta, "sing-box✗")
					}
				}
				line := fmt.Sprintf("%s <b>%s</b> (<code>%s</code>)", icon, html.EscapeString(name), html.EscapeString(wk.ID))
				if len(meta) > 0 {
					line += " · " + html.EscapeString(strings.Join(meta, " "))
				}
				if wk.LastError != "" {
					errSnip := wk.LastError
					if len([]rune(errSnip)) > 80 {
						errSnip = tgTruncateRunes(errSnip, 80)
					}
					line += "\n   ⚠️ " + html.EscapeString(errSnip)
				}
				lines = append(lines, line)
			}
			reply(fmt.Sprintf("🖥️ <b>主机状态（在线 %d / 总计 %d）</b>\n\n%s", onlineCnt, len(workers), strings.Join(lines, "\n")))
		case "/certs":
			if s.agent == nil {
				reply("⚠️ Agent Hub 未启用")
				return
			}
			certs := s.agent.ListCertSummaries()
			if len(certs) == 0 {
				reply("🔐 当前暂无托管或主机 TLS 证书记录")
				return
			}
			var lines []string
			limit := len(certs)
			if limit > 25 {
				limit = 25
			}
			for _, c := range certs[:limit] {
				icon := "🟢"
				if c.DaysLeft < 0 {
					icon = "🔴"
				} else if c.DaysLeft <= 7 {
					icon = "🟡"
				}
				src := "Master"
				if c.Source == "worker" && c.WorkerName != "" {
					src = "Worker:" + c.WorkerName
				}
				lines = append(lines, fmt.Sprintf("%s <code>%s</code> · <b>%d 天</b> (%s)", icon, html.EscapeString(c.Domain), c.DaysLeft, html.EscapeString(src)))
			}
			reply("🔐 <b>TLS 证书状态</b>\n\n" + strings.Join(lines, "\n"))
		case "/restart":
			if !isTelegramAdminCommandAllowed(userID, chatID, settingsMain, tgCfg) {
				reply("⛔ 仅管理员可执行此命令")
				return
			}
			if s.agent == nil {
				reply("⚠️ Agent Hub 未启用")
				return
			}
			if len(args) == 0 {
				reply("❓ 用法: <code>/restart &lt;主机名称或ID&gt; [xray|singbox]</code>")
				return
			}
			workerQuery := args[0]
			coreArg := ""
			if len(args) > 1 {
				coreArg = args[1]
			}
			wName, action, err := s.agent.DispatchRestartCommand(workerQuery, coreArg)
			if err != nil {
				reply("❌ 重启指令下发失败: " + html.EscapeString(err.Error()))
				return
			}
			reply(fmt.Sprintf("🔄 已向主机 <b>%s</b> 下发 <code>%s</code> 指令", html.EscapeString(wName), html.EscapeString(action)))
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
