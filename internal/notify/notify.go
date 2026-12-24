package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/wkwbk/MiHub/internal/netutil"
)

var tgBotTokenURLRe = regexp.MustCompile(`(?i)bot[0-9]+:[A-Za-z0-9_-]+|bot[^/\s]+`)

// SanitizeTelegramError redacts bot token patterns from Telegram transport errors.
func SanitizeTelegramError(err error) string {
	if err == nil {
		return ""
	}
	if ue, ok := err.(*url.Error); ok && ue.Err != nil {
		return tgBotTokenURLRe.ReplaceAllString(ue.Err.Error(), "bot[REDACTED]")
	}
	return tgBotTokenURLRe.ReplaceAllString(err.Error(), "bot[REDACTED]")
}

// EventFlags toggles each alert category.
type EventFlags struct {
	WorkerOffline bool `json:"workerOffline"`
	CoreError     bool `json:"coreError"`
	CertExpiring  bool `json:"certExpiring"`
	QuotaWarning  bool `json:"quotaWarning"`
	MaxIPAlert    bool `json:"maxIpAlert"`
}

// Config stores notification channel settings in Master Agent state.
type Config struct {
	Enabled          bool       `json:"enabled"`
	TelegramBotToken string     `json:"telegramBotToken,omitempty"`
	TelegramChatID   string     `json:"telegramChatId,omitempty"`
	WebhookURL       string     `json:"webhookUrl,omitempty"`
	WebhookSecret    string     `json:"webhookSecret,omitempty"`
	Events           EventFlags `json:"events"`
}

// DefaultConfig returns sensible default event toggles (notification disabled until configured).
func DefaultConfig() Config {
	return Config{
		Enabled: false,
		Events: EventFlags{
			WorkerOffline: true,
			CoreError:     true,
			CertExpiring:  true,
			QuotaWarning:  true,
			MaxIPAlert:    true,
		},
	}
}

// Notifier dispatches rate-limited operational alerts to Telegram and Webhook endpoints.
type Notifier struct {
	mu              sync.Mutex
	cooldown        time.Duration
	lastSent        map[string]time.Time
	client          *http.Client
	telegramBaseURL string
	policy          netutil.OutboundPolicy
}

// NewNotifier creates a Notifier with 30-minute per-event cooldown deduplication.
func NewNotifier() *Notifier {
	return &Notifier{
		cooldown:        30 * time.Minute,
		lastSent:        make(map[string]time.Time),
		client:          netutil.NewPooledHTTPClient(10 * time.Second),
		telegramBaseURL: DefaultTelegramAPIBaseURL,
	}
}

// SetOutboundPolicy updates the outbound HTTP policy (private-network allowance and custom transport).
func (n *Notifier) SetOutboundPolicy(policy netutil.OutboundPolicy) {
	if n == nil {
		return
	}
	n.mu.Lock()
	n.policy = policy
	n.mu.Unlock()
}

// SetTelegramBaseURL overrides the Telegram Bot API base URL for unit tests.
func (n *Notifier) SetTelegramBaseURL(baseURL string) {
	if n == nil {
		return
	}
	n.mu.Lock()
	n.telegramBaseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	n.mu.Unlock()
}

func (n *Notifier) snapshotOutbound() (string, netutil.OutboundPolicy) {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.telegramBaseURL, n.policy
}

func (n *Notifier) shouldDeliverEvent(cfg *Config, eventType string) bool {
	if cfg == nil || !cfg.Enabled {
		return false
	}
	switch eventType {
	case "worker_offline":
		return cfg.Events.WorkerOffline
	case "core_error":
		return cfg.Events.CoreError
	case "cert_expiring":
		return cfg.Events.CertExpiring
	case "quota_warning":
		return cfg.Events.QuotaWarning
	case "max_ip_alert":
		return cfg.Events.MaxIPAlert
	case "test":
		return true
	default:
		return true
	}
}

// CanSend reports whether an alert would currently be delivered (enabled, subscribed, and outside cooldown)
// without updating cooldown state.
func (n *Notifier) CanSend(cfg *Config, eventKey, eventType string) bool {
	if !n.shouldDeliverEvent(cfg, eventType) {
		return false
	}
	if eventKey == "" {
		return true
	}
	now := time.Now()
	n.mu.Lock()
	prev, ok := n.lastSent[eventKey]
	n.mu.Unlock()
	return !ok || now.Sub(prev) >= n.cooldown
}

// Send dispatches an alert if enabled, subscribed, and outside the cooldown window for eventKey.
func (n *Notifier) Send(ctx context.Context, cfg *Config, eventKey, eventType, title, body string) error {
	if !n.shouldDeliverEvent(cfg, eventType) {
		return nil
	}
	if eventKey != "" {
		now := time.Now()
		n.mu.Lock()
		prev, ok := n.lastSent[eventKey]
		if ok && now.Sub(prev) < n.cooldown {
			n.mu.Unlock()
			return nil
		}
		if len(n.lastSent) > 64 {
			for k, ts := range n.lastSent {
				if now.Sub(ts) >= n.cooldown {
					delete(n.lastSent, k)
				}
			}
		}
		n.lastSent[eventKey] = now
		n.mu.Unlock()
	}
	return n.deliver(ctx, cfg, eventType, title, body)
}

func (n *Notifier) deliver(ctx context.Context, cfg *Config, eventType, title, body string) error {
	hasTG := strings.TrimSpace(cfg.TelegramBotToken) != "" && strings.TrimSpace(cfg.TelegramChatID) != ""
	hasWebhook := strings.TrimSpace(cfg.WebhookURL) != ""
	if !hasTG && !hasWebhook {
		return fmt.Errorf("请至少填写 Telegram Bot Token/Chat ID 或 Webhook URL")
	}

	var errs []string
	if hasTG {
		if err := n.sendTelegram(ctx, cfg.TelegramBotToken, cfg.TelegramChatID, title, body); err != nil {
			errs = append(errs, "Telegram: "+err.Error())
		}
	}
	if hasWebhook {
		if err := n.sendWebhook(ctx, cfg.WebhookURL, cfg.WebhookSecret, eventType, title, body); err != nil {
			errs = append(errs, "Webhook: "+err.Error())
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("%s", strings.Join(errs, "; "))
	}
	return nil
}

// DefaultTelegramAPIBaseURL is the default Telegram Bot API origin.
const DefaultTelegramAPIBaseURL = "https://api.telegram.org"

// TelegramAPIResult represents a parsed Telegram Bot API response.
type TelegramAPIResult struct {
	Ok          bool   `json:"ok"`
	Status      int    `json:"status,omitempty"`
	Error       string `json:"error,omitempty"`
	Skipped     bool   `json:"skipped,omitempty"`
	Description string `json:"-"`
	Raw         any    `json:"-"`
}

// CallTelegramBotAPI executes a Telegram Bot API JSON POST request with token redaction and response validation.
func CallTelegramBotAPI(
	ctx context.Context,
	client *http.Client,
	baseURL, botToken, method string,
	payload any,
) TelegramAPIResult {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		base = DefaultTelegramAPIBaseURL
	}
	token := strings.TrimSpace(botToken)
	if token == "" {
		return TelegramAPIResult{Ok: false, Error: "Bot token is required"}
	}
	rawBody, err := json.Marshal(payload)
	if err != nil {
		return TelegramAPIResult{Ok: false, Error: err.Error()}
	}
	if client == nil {
		client = netutil.NewPooledHTTPClient(10 * time.Second)
	}
	reqTimeout := client.Timeout
	if reqTimeout <= 0 {
		reqTimeout = 10 * time.Second
	}
	reqCtx, cancel := context.WithTimeout(ctx, reqTimeout)
	defer cancel()

	endpoint := fmt.Sprintf("%s/bot%s/%s", base, url.PathEscape(token), method)
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, endpoint, bytes.NewReader(rawBody))
	if err != nil {
		return TelegramAPIResult{Ok: false, Error: SanitizeTelegramError(err)}
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return TelegramAPIResult{Ok: false, Error: SanitizeTelegramError(err)}
	}
	defer func() {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
	}()

	bodyBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var parsed map[string]any
	hasJSON := json.Unmarshal(bodyBytes, &parsed) == nil && parsed != nil
	okFlag := true
	desc := ""
	if hasJSON {
		if v, exists := parsed["ok"]; exists {
			okFlag, _ = v.(bool)
		}
		desc, _ = parsed["description"].(string)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || !okFlag {
		errMsg := desc
		if errMsg == "" {
			errMsg = fmt.Sprintf("HTTP %d", resp.StatusCode)
		}
		return TelegramAPIResult{
			Ok:          false,
			Status:      resp.StatusCode,
			Error:       errMsg,
			Description: desc,
			Raw:         parsed,
		}
	}
	return TelegramAPIResult{
		Ok:     true,
		Status: resp.StatusCode,
		Raw:    parsed,
	}
}

func (n *Notifier) sendTelegram(ctx context.Context, token, chatID, title, body string) error {
	base, policy := n.snapshotOutbound()
	client := n.client
	if policy.Transport != nil {
		client = &http.Client{Timeout: n.client.Timeout, Transport: policy.Transport}
	}
	res := CallTelegramBotAPI(ctx, client, base, token, "sendMessage", map[string]any{
		"chat_id":                  strings.TrimSpace(chatID),
		"text":                     fmt.Sprintf("【%s】\n%s", title, body),
		"disable_web_page_preview": true,
	})
	if !res.Ok {
		return fmt.Errorf("%s", res.Error)
	}
	return nil
}

func (n *Notifier) sendWebhook(ctx context.Context, rawURL, secret, eventType, title, body string) error {
	_, policy := n.snapshotOutbound()
	return SendWebhook(ctx, rawURL, secret, "mihub-master-agent", eventType, title, body, policy)
}

// SendWebhook dispatches a signed JSON webhook POST with SSRF protection.
func SendWebhook(ctx context.Context, rawURL, secret, source, eventType, title, body string, policy netutil.OutboundPolicy) error {
	trimmedSource := strings.TrimSpace(source)
	if trimmedSource == "" {
		trimmedSource = "mihub-master-agent"
	}
	payload, _ := json.Marshal(map[string]any{
		"source":    trimmedSource,
		"event":     eventType,
		"title":     title,
		"message":   body,
		"timestamp": time.Now().UTC().Format(time.RFC3339),
	})
	trimmedURL := strings.TrimSpace(rawURL)
	if !policy.AllowPrivate {
		if _, err := netutil.ValidatePublicNetworkURL(trimmedURL); err != nil {
			return fmt.Errorf("webhook URL rejected: %w", err)
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, trimmedURL, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if strings.TrimSpace(secret) != "" {
		req.Header.Set("X-MiHub-Secret", strings.TrimSpace(secret))
	}
	resp, err := netutil.SafeFetch(ctx, req, policy.ApplyToFetch(netutil.FetchOptions{
		Timeout: 10 * time.Second,
	}))
	if err != nil {
		return err
	}
	defer func() {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
	}()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return nil
}
