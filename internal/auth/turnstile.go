package auth

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const defaultTurnstileSiteverifyURL = "https://challenges.cloudflare.com/turnstile/v0/siteverify"

// TurnstileEnv captures environment-level Turnstile fallback keys and emergency bypass.
type TurnstileEnv struct {
	SiteKey               string
	SecretKey             string
	DisableLoginTurnstile bool
}

// TurnstileConfig holds resolved Turnstile settings.
type TurnstileConfig struct {
	Enabled            bool
	SiteKey            string
	SecretKey          string
	HasKeys            bool
	HasEnvKeys         bool
	LoginDisabledByEnv bool
	EnableForGuestbook bool
	EnableForLogin     bool
}

// PublicTurnstileConfig is the redacted object exposed via /api/public_config.
type PublicTurnstileConfig struct {
	SiteKey            string `json:"siteKey"`
	EnableForGuestbook bool   `json:"enableForGuestbook"`
	EnableForLogin     bool   `json:"enableForLogin"`
}

// TurnstileVerifyResult holds verification outcome.
type TurnstileVerifyResult struct {
	Success    bool
	Error      string
	Code       string
	ErrorCodes []string
}

// ResolveTurnstileConfig resolves effective Turnstile site/secret keys with environment overrides.
func ResolveTurnstileConfig(settingsMain map[string]any, env TurnstileEnv) TurnstileConfig {
	raw, _ := settingsMain["turnstile"].(map[string]any)
	var settingsSiteKey, settingsSecretKey string
	var rawEnabled, rawGuestbook, rawLogin bool
	hasGuestbookField := false

	if raw != nil {
		if v, ok := raw["siteKey"].(string); ok {
			settingsSiteKey = strings.TrimSpace(v)
		}
		if v, ok := raw["secretKey"].(string); ok {
			settingsSecretKey = strings.TrimSpace(v)
		}
		if v, ok := raw["enabled"].(bool); ok {
			rawEnabled = v
		}
		if v, exists := raw["enableForGuestbook"]; exists {
			hasGuestbookField = true
			switch val := v.(type) {
			case bool:
				rawGuestbook = val
			case string:
				lower := strings.ToLower(strings.TrimSpace(val))
				if lower == "false" || lower == "0" || lower == "no" || lower == "off" {
					rawGuestbook = false
				} else if lower == "" {
					hasGuestbookField = false
				} else {
					rawGuestbook = true
				}
			default:
				if v != nil {
					rawGuestbook = true
				}
			}
		}
		if v, ok := raw["enableForLogin"].(bool); ok {
			rawLogin = v
		}
	}

	envSite := strings.TrimSpace(env.SiteKey)
	envSecret := strings.TrimSpace(env.SecretKey)
	siteKey := settingsSiteKey
	if siteKey == "" {
		siteKey = envSite
	}
	secretKey := settingsSecretKey
	if secretKey == "" {
		secretKey = envSecret
	}

	hasKeys := siteKey != "" && secretKey != ""
	hasEnvKeys := envSite != "" && envSecret != ""
	enabled := rawEnabled && hasKeys
	enableForGuestbook := enabled && (!hasGuestbookField || rawGuestbook)
	enableForLogin := enabled && rawLogin && !env.DisableLoginTurnstile

	return TurnstileConfig{
		Enabled:            enabled,
		SiteKey:            siteKey,
		SecretKey:          secretKey,
		HasKeys:            hasKeys,
		HasEnvKeys:         hasEnvKeys,
		LoginDisabledByEnv: env.DisableLoginTurnstile,
		EnableForGuestbook: enableForGuestbook,
		EnableForLogin:     enableForLogin,
	}
}

// PublicTurnstile returns the redacted Turnstile config for /api/public_config.
func PublicTurnstile(settingsMain map[string]any, env TurnstileEnv) PublicTurnstileConfig {
	resolved := ResolveTurnstileConfig(settingsMain, env)
	siteKey := ""
	if resolved.Enabled {
		siteKey = resolved.SiteKey
	}
	return PublicTurnstileConfig{
		SiteKey:            siteKey,
		EnableForGuestbook: resolved.EnableForGuestbook,
		EnableForLogin:     resolved.EnableForLogin,
	}
}

// VerifyTurnstileToken validates a Turnstile response token against Cloudflare siteverify.
func (s *Service) VerifyTurnstileToken(ctx context.Context, token, remoteIP, secretKey string) TurnstileVerifyResult {
	normalizedToken := strings.TrimSpace(token)
	normalizedSecret := strings.TrimSpace(secretKey)
	if normalizedSecret == "" {
		return TurnstileVerifyResult{
			Success: false,
			Error:   "人机验证服务未正确配置",
			Code:    "turnstile_not_configured",
		}
	}
	if normalizedToken == "" {
		return TurnstileVerifyResult{
			Success: false,
			Error:   "请先完成人机验证",
			Code:    "turnstile_missing",
		}
	}

	form := url.Values{}
	form.Set("secret", normalizedSecret)
	form.Set("response", normalizedToken)
	if strings.TrimSpace(remoteIP) != "" {
		form.Set("remoteip", strings.TrimSpace(remoteIP))
	}

	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, s.turnstileVerifyURL, strings.NewReader(form.Encode()))
	if err != nil {
		return TurnstileVerifyResult{
			Success: false,
			Error:   "人机验证请求失败，请稍后重试",
			Code:    "turnstile_network_error",
		}
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return TurnstileVerifyResult{
			Success: false,
			Error:   "人机验证请求失败，请稍后重试",
			Code:    "turnstile_network_error",
		}
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return TurnstileVerifyResult{
			Success: false,
			Error:   "人机验证服务暂时不可用，请稍后重试",
			Code:    "turnstile_upstream_error",
		}
	}

	var parsed struct {
		Success    bool     `json:"success"`
		ErrorCodes []string `json:"error-codes"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&parsed); err != nil {
		return TurnstileVerifyResult{
			Success: false,
			Error:   "人机验证请求失败，请稍后重试",
			Code:    "turnstile_network_error",
		}
	}
	if parsed.Success {
		return TurnstileVerifyResult{Success: true}
	}

	isExpired := false
	for _, code := range parsed.ErrorCodes {
		if code == "timeout-or-duplicate" {
			isExpired = true
			break
		}
	}
	if isExpired {
		return TurnstileVerifyResult{
			Success:    false,
			Error:      "人机验证已过期，请重新验证",
			Code:       "turnstile_expired",
			ErrorCodes: parsed.ErrorCodes,
		}
	}
	return TurnstileVerifyResult{
		Success:    false,
		Error:      "人机验证失败，请重试",
		Code:       "turnstile_invalid",
		ErrorCodes: parsed.ErrorCodes,
	}
}
