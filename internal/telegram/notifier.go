package telegram

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/notify"
	"github.com/wkwbk/MiHub/internal/httpx"
	"github.com/wkwbk/MiHub/internal/netutil"
	"github.com/wkwbk/MiHub/internal/repo"
)

const defaultTelegramAPIBaseURL = notify.DefaultTelegramAPIBaseURL

type tgAPIResult = notify.TelegramAPIResult

func callTelegramBotAPI(ctx context.Context, client *http.Client, baseURL, botToken, method string, payload any) tgAPIResult {
	return notify.CallTelegramBotAPI(ctx, client, baseURL, botToken, method, payload)
}

// NotificationDispatcher handles outbound panel event notifications (Telegram & Webhook) and delivery tests.
type NotificationDispatcher struct {
	mu                  sync.RWMutex
	settings            *repo.SettingsRepo
	outboundPolicy      netutil.OutboundPolicy
	testTelegramBaseURL string
}

// NewNotificationDispatcher constructs an outbound notification dispatcher.
func NewNotificationDispatcher(settings *repo.SettingsRepo, policy netutil.OutboundPolicy, testBaseURL string) *NotificationDispatcher {
	return &NotificationDispatcher{
		settings:            settings,
		outboundPolicy:      policy,
		testTelegramBaseURL: strings.TrimRight(strings.TrimSpace(testBaseURL), "/"),
	}
}

// SetBaseURL overrides the Telegram Bot API base URL for unit tests.
func (d *NotificationDispatcher) SetBaseURL(baseURL string) {
	d.mu.Lock()
	d.testTelegramBaseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	d.mu.Unlock()
}

// SetOutboundPolicy updates the outbound HTTP policy (private-network allowance and custom transport).
func (d *NotificationDispatcher) SetOutboundPolicy(policy netutil.OutboundPolicy) {
	d.mu.Lock()
	d.outboundPolicy = policy
	d.mu.Unlock()
}

func (d *NotificationDispatcher) getOutboundPolicy() netutil.OutboundPolicy {
	d.mu.RLock()
	policy := d.outboundPolicy
	d.mu.RUnlock()
	return policy
}

func (d *NotificationDispatcher) telegramBaseURL() string {
	d.mu.RLock()
	baseURL := d.testTelegramBaseURL
	d.mu.RUnlock()
	if strings.TrimSpace(baseURL) != "" {
		return baseURL
	}
	return defaultTelegramAPIBaseURL
}

func (d *NotificationDispatcher) telegramHTTPClient(timeout time.Duration) *http.Client {
	policy := d.getOutboundPolicy()
	c := netutil.NewPooledHTTPClient(timeout)
	if policy.Transport != nil {
		c.Transport = policy.Transport
	}
	return c
}

func (d *NotificationDispatcher) sendTelegramHTML(ctx context.Context, botToken, chatID, htmlText string) tgAPIResult {
	return callTelegramBotAPI(ctx, d.telegramHTTPClient(10*time.Second), d.telegramBaseURL(), botToken, "sendMessage", map[string]any{
		"chat_id":                  chatID,
		"text":                     htmlText,
		"parse_mode":               "HTML",
		"disable_web_page_preview": true,
	})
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
func (d *NotificationDispatcher) WillDispatchPanelNotification(settingsMain map[string]any, eventType string) bool {
	cfg := ResolveNotificationSettings(settingsMain)
	if !panelEventEnabled(cfg, eventType) {
		return false
	}
	hasTG := cfg.Telegram.Enabled && cfg.Telegram.BotToken != "" && cfg.Telegram.ChatID != ""
	hasWebhook := cfg.Webhook.Enabled && cfg.Webhook.URL != ""
	return hasTG || hasWebhook
}

// DispatchPanelNotification routes a panel event to enabled outbound channels (Telegram and/or Webhook).
func (d *NotificationDispatcher) DispatchPanelNotification(ctx context.Context, settingsMain map[string]any, eventType, title, htmlBody, plainBody string) bool {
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
		if d.sendTelegramHTML(ctx, cfg.Telegram.BotToken, cfg.Telegram.ChatID, tgHTML).Ok {
			delivered = true
		}
	}
	if cfg.Webhook.Enabled && cfg.Webhook.URL != "" {
		body := strings.TrimSpace(plainBody)
		if body == "" {
			body = title
		}
		if notify.SendWebhook(ctx, cfg.Webhook.URL, cfg.Webhook.Secret, "mihub-panel", eventType, title, body, d.getOutboundPolicy()) == nil {
			delivered = true
		}
	}
	return delivered
}

// HandleTestNotification tests Telegram and/or Webhook notification delivery.
func (d *NotificationDispatcher) HandleTestNotification(w http.ResponseWriter, r *http.Request) {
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

	settingsMain, _, _ := d.settings.GetMap(r.Context(), repo.SettingsKeyMain)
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
		res := d.sendTelegramHTML(r.Context(), botToken, chatID, tgMsg)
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
		if err := notify.SendWebhook(r.Context(), webhookURL, webhookSecret, "mihub-panel", "test", "MiHub 通知测试", whBody, d.getOutboundPolicy()); err != nil {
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
			res := d.sendTelegramHTML(r.Context(), botToken, chatID, tgMsg)
			detail["telegram"] = res.Raw
			if !res.Ok {
				errs = append(errs, "Telegram: "+res.Error)
			}
		}
		if hasWH {
			if err := notify.SendWebhook(r.Context(), webhookURL, webhookSecret, "mihub-panel", "test", "MiHub 通知测试", whBody, d.getOutboundPolicy()); err != nil {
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
