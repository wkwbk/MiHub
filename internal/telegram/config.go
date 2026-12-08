package telegram

import (
	"strings"

	"github.com/wkwbk/MiHub/internal/agent/notify"
	"github.com/wkwbk/MiHub/internal/httpx"
)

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

// DefaultNotificationsMap returns the default notifications block serialized as a JSON map.
func DefaultNotificationsMap() map[string]any {
	return DefaultNotificationSettings().ToMap(false)
}

// ToMap serializes NotificationSettings into a map, optionally redacting secrets.
func (cfg NotificationSettings) ToMap(redacted bool) map[string]any {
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

// ToAgentNotifyConfig converts NotificationSettings into the Master Agent notify.Config.
func (cfg NotificationSettings) ToAgentNotifyConfig() notify.Config {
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

// ResolveNotificationSettings extracts NotificationSettings from a settings map with defaults.
func ResolveNotificationSettings(settingsMain map[string]any) NotificationSettings {
	cfg := DefaultNotificationSettings()
	rawNotif, hasNotif := settingsMain["notifications"].(map[string]any)
	if hasNotif && rawNotif != nil {
		if rawTG, ok := rawNotif["telegram"].(map[string]any); ok && rawTG != nil {
			cfg.Telegram.Enabled = httpx.ToBoolFlag(rawTG["enabled"])
			cfg.Telegram.BotToken = httpx.TrimmedStr(rawTG, "botToken")
			cfg.Telegram.ChatID = AnyIDToString(rawTG["chatId"])
		}
		if rawWH, ok := rawNotif["webhook"].(map[string]any); ok && rawWH != nil {
			cfg.Webhook.Enabled = httpx.ToBoolFlag(rawWH["enabled"])
			cfg.Webhook.URL = httpx.TrimmedStr(rawWH, "url")
			cfg.Webhook.Secret = httpx.TrimmedStr(rawWH, "secret")
		}
		if rawPE, ok := rawNotif["panelEvents"].(map[string]any); ok && rawPE != nil {
			cfg.PanelEvents.Enabled = httpx.ParseBoolOrDefault(rawPE, "enabled", cfg.PanelEvents.Enabled)
			cfg.PanelEvents.SubscriptionAccess = httpx.ParseBoolOrDefault(rawPE, "subscriptionAccess", cfg.PanelEvents.SubscriptionAccess)
			cfg.PanelEvents.SubscriptionSync = httpx.ParseBoolOrDefault(rawPE, "subscriptionSync", cfg.PanelEvents.SubscriptionSync)
			cfg.PanelEvents.TokenRotate = httpx.ParseBoolOrDefault(rawPE, "tokenRotate", cfg.PanelEvents.TokenRotate)
			cfg.PanelEvents.Guestbook = httpx.ParseBoolOrDefault(rawPE, "guestbook", cfg.PanelEvents.Guestbook)
			cfg.PanelEvents.SettingsUpdate = httpx.ParseBoolOrDefault(rawPE, "settingsUpdate", cfg.PanelEvents.SettingsUpdate)
		}
		if rawAA, ok := rawNotif["agentAlerts"].(map[string]any); ok && rawAA != nil {
			cfg.AgentAlerts.Enabled = httpx.ParseBoolOrDefault(rawAA, "enabled", cfg.AgentAlerts.Enabled)
			cfg.AgentAlerts.TelegramChatIDOverride = AnyIDToString(rawAA["telegramChatIdOverride"])
			if rawEv, ok := rawAA["events"].(map[string]any); ok && rawEv != nil {
				cfg.AgentAlerts.Events.WorkerOffline = httpx.ParseBoolOrDefault(rawEv, "workerOffline", cfg.AgentAlerts.Events.WorkerOffline)
				cfg.AgentAlerts.Events.CoreError = httpx.ParseBoolOrDefault(rawEv, "coreError", cfg.AgentAlerts.Events.CoreError)
				cfg.AgentAlerts.Events.CertExpiring = httpx.ParseBoolOrDefault(rawEv, "certExpiring", cfg.AgentAlerts.Events.CertExpiring)
				cfg.AgentAlerts.Events.QuotaWarning = httpx.ParseBoolOrDefault(rawEv, "quotaWarning", cfg.AgentAlerts.Events.QuotaWarning)
				cfg.AgentAlerts.Events.MaxIPAlert = httpx.ParseBoolOrDefault(rawEv, "maxIpAlert", cfg.AgentAlerts.Events.MaxIPAlert)
			}
		}
	}
	return cfg
}
