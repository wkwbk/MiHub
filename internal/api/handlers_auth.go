package api

import (
	"errors"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/auth"
	"github.com/wkwbk/MiHub/internal/repo"
)

func (rt *Router) handleLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "Method Not Allowed")
		return
	}

	body, err := readJSONWithLimit(w, r, maxAuthBodyBytes)
	if err != nil {
		if _, ok := err.(bodyTooLargeError); ok {
			writeJSON(w, http.StatusRequestEntityTooLarge, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请求体解析失败"})
		return
	}

	now := time.Now()
	if locked, retryAfter := rt.auth.CheckLoginRateLimit(r.Context(), r, now); locked {
		w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
		writeJSON(w, http.StatusTooManyRequests, map[string]any{
			"error":             "登录尝试过于频繁，请稍后再试",
			"code":              "LOGIN_RATE_LIMITED",
			"retryAfterSeconds": retryAfter,
		})
		return
	}

	settingsMain, _, err := rt.settings.GetMap(r.Context(), repo.SettingsKeyMain)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "登录处理失败"})
		return
	}

	signingKey, err := rt.auth.SessionSigningKey(r.Context())
	if err != nil {
		if errors.Is(err, auth.ErrAdminPasswordMissing) {
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{
				"error": err.Error(),
				"code":  "ADMIN_PASSWORD_MISSING",
			})
			return
		}
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "登录处理失败"})
		return
	}

	password, _ := body["password"].(string)
	turnstileToken, _ := body["turnstileToken"].(string)
	totpCode, _ := body["totpCode"].(string)
	totpCode = strings.TrimSpace(totpCode)
	preAuthToken, _ := body["preAuthToken"].(string)
	preAuthToken = strings.TrimSpace(preAuthToken)

	primaryVerified := false
	if preAuthToken != "" {
		if payload, ok := auth.VerifySignedToken(signingKey, preAuthToken); ok && strings.HasPrefix(payload, auth.PreAuthPrefix) {
			if issuedMs, parseErr := strconv.ParseInt(strings.TrimPrefix(payload, auth.PreAuthPrefix), 10, 64); parseErr == nil {
				age := now.Sub(time.UnixMilli(issuedMs))
				if age >= 0 && age <= auth.PreAuthTTL {
					primaryVerified = true
				}
			}
		}
		if !primaryVerified {
			writeJSON(w, http.StatusUnauthorized, map[string]any{
				"success": false,
				"error":   "两步验证会话已过期，请重新输入密码登录",
				"code":    "TOTP_SESSION_EXPIRED",
			})
			return
		}
	} else {
		tsCfg := auth.ResolveTurnstileConfig(settingsMain, rt.auth.TurnstileEnv())
		if tsCfg.EnableForLogin {
			res := rt.auth.VerifyTurnstileToken(r.Context(), turnstileToken, auth.ClientIP(r), tsCfg.SecretKey)
			if !res.Success {
				code := res.Code
				if code == "" {
					code = "turnstile_failed"
				}
				writeJSON(w, http.StatusBadRequest, map[string]any{
					"error": res.Error,
					"code":  code,
				})
				return
			}
		}

		matched, verifyErr := rt.auth.VerifyAdminPassword(r.Context(), password)
		if verifyErr != nil {
			if errors.Is(verifyErr, auth.ErrAdminPasswordMissing) {
				writeJSON(w, http.StatusServiceUnavailable, map[string]any{
					"error": verifyErr.Error(),
					"code":  "ADMIN_PASSWORD_MISSING",
				})
				return
			}
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "登录处理失败"})
			return
		}
		primaryVerified = matched
	}

	if !primaryVerified {
		rt.auth.RecordLoginFailure(r.Context(), r, now)
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "密码错误"})
		return
	}

	twoFactor := auth.ExtractTwoFactorConfig(settingsMain)
	if twoFactor.Enabled && twoFactor.Secret != "" && !rt.auth.IsTwoFactorDisabledByEnv() {
		if totpCode == "" {
			nextPreAuth, signErr := auth.CreateSignedToken(signingKey, auth.PreAuthPrefix+strconv.FormatInt(now.UnixMilli(), 10))
			if signErr != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "登录处理失败"})
				return
			}
			writeJSON(w, http.StatusUnauthorized, map[string]any{
				"success":      false,
				"requires2FA":  true,
				"code":         "TOTP_REQUIRED",
				"preAuthToken": nextPreAuth,
				"error":        "请输入两步验证码 (2FA)",
			})
			return
		}

		totpOK := auth.VerifyTotpCodeAt(twoFactor.Secret, totpCode, now.UnixMilli(), auth.DefaultTotpWindow, auth.DefaultTotpStepSec, auth.DefaultTotpDigits)
		recoveryMatched := false
		remainingHashes := twoFactor.RecoveryCodeHashes
		if !totpOK {
			recoveryMatched, remainingHashes = auth.VerifyAndConsumeRecoveryCode(twoFactor.RecoveryCodeHashes, totpCode)
		}
		if !totpOK && !recoveryMatched {
			rt.auth.RecordLoginFailure(r.Context(), r, now)
			writeJSON(w, http.StatusUnauthorized, map[string]any{
				"success":     false,
				"requires2FA": true,
				"code":        "TOTP_INVALID",
				"error":       "两步验证码或恢复码无效，请重试",
			})
			return
		}

		if recoveryMatched {
			twoFactor.RecoveryCodeHashes = remainingHashes
			settingsMain["twoFactor"] = twoFactor
			_ = rt.settings.PutJSON(r.Context(), repo.SettingsKeyMain, settingsMain)
		}
	}

	rt.auth.ClearLoginRateLimit(r.Context(), r)
	token, err := auth.CreateSignedToken(signingKey, strconv.FormatInt(now.UnixMilli(), 10))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "登录处理失败"})
		return
	}
	http.SetCookie(w, auth.BuildSessionCookie(token, auth.IsSecureRequest(r)))
	writeJSON(w, http.StatusOK, map[string]any{"success": true})
}

func (rt *Router) handleLogout(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, auth.BuildClearSessionCookie(auth.IsSecureRequest(r)))
	writeJSON(w, http.StatusOK, map[string]any{"success": true})
}

func isLoopbackRemoteAddr(remoteAddr string) bool {
	host := strings.TrimSpace(remoteAddr)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.TrimPrefix(strings.TrimSuffix(host, "]"), "[")
	if zoneIdx := strings.IndexByte(host, '%'); zoneIdx >= 0 {
		host = host[:zoneIdx]
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	return addr.Unmap().IsLoopback()
}

func (rt *Router) handleDesktopBootstrap(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")

	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeError(w, http.StatusMethodNotAllowed, "Method Not Allowed")
		return
	}
	if !isLoopbackRemoteAddr(r.RemoteAddr) {
		writeError(w, http.StatusForbidden, "Forbidden")
		return
	}

	token := r.URL.Query().Get("token")
	if !rt.auth.VerifyDesktopToken(token) {
		writeError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	signingKey, err := rt.auth.SessionSigningKey(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "登录处理失败"})
		return
	}
	sessionToken, err := auth.CreateSignedToken(signingKey, strconv.FormatInt(time.Now().UnixMilli(), 10))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "登录处理失败"})
		return
	}

	http.SetCookie(w, auth.BuildSessionCookie(sessionToken, auth.IsSecureRequest(r)))
	http.Redirect(w, r, "/", http.StatusFound)
}

func (rt *Router) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "Method Not Allowed")
		return
	}

	body, err := readJSONWithLimit(w, r, maxAuthBodyBytes)
	if err != nil {
		if _, ok := err.(bodyTooLargeError); ok {
			writeJSON(w, http.StatusRequestEntityTooLarge, map[string]any{"success": false, "error": err.Error()})
			return
		}
		writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "请求格式无效"})
		return
	}

	currentPassword, _ := body["currentPassword"].(string)
	newPassword, _ := body["newPassword"].(string)
	if strings.TrimSpace(currentPassword) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "请输入当前管理员密码"})
		return
	}
	normalizedNew := auth.NormalizeSecret(newPassword)
	if len(normalizedNew) < 8 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "新密码长度至少为 8 位"})
		return
	}
	if len(normalizedNew) > 128 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "新密码长度不能超过 128 位"})
		return
	}

	matched, verifyErr := rt.auth.VerifyAdminPassword(r.Context(), currentPassword)
	if verifyErr != nil {
		if errors.Is(verifyErr, auth.ErrAdminPasswordMissing) {
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{
				"success": false,
				"error":   verifyErr.Error(),
				"code":    "ADMIN_PASSWORD_MISSING",
			})
			return
		}
		writeJSON(w, http.StatusInternalServerError, map[string]any{"success": false, "error": "密码校验失败"})
		return
	}
	if !matched {
		writeJSON(w, http.StatusForbidden, map[string]any{
			"success": false,
			"error":   "当前管理员密码错误",
			"code":    "INVALID_CURRENT_PASSWORD",
		})
		return
	}

	if err := rt.auth.UpdatePasswordAndRotateCookieSecret(r.Context(), normalizedNew); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"success": false, "error": "更新密码失败"})
		return
	}

	signingKey, err := rt.auth.SessionSigningKey(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"success": false, "error": "刷新会话签名失败"})
		return
	}
	sessionToken, err := auth.CreateSignedToken(signingKey, strconv.FormatInt(time.Now().UnixMilli(), 10))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"success": false, "error": "签发新会话失败"})
		return
	}

	http.SetCookie(w, auth.BuildSessionCookie(sessionToken, auth.IsSecureRequest(r)))
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"message": "管理员密码已更新，其他设备会话已失效",
	})
}

func (rt *Router) handleTwoFactorStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "Method Not Allowed")
		return
	}
	settingsMain, _, err := rt.settings.GetMap(r.Context(), repo.SettingsKeyMain)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	cfg := auth.ExtractTwoFactorConfig(settingsMain)
	writeJSON(w, http.StatusOK, map[string]any{
		"success":                true,
		"enabled":                cfg.Enabled,
		"enabledAt":              cfg.EnabledAt,
		"recoveryCodesRemaining": len(cfg.RecoveryCodeHashes),
		"disabledByEnv":          rt.auth.IsTwoFactorDisabledByEnv(),
	})
}

func (rt *Router) handleTwoFactorSetup(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "Method Not Allowed")
		return
	}
	settingsMain, _, err := rt.settings.GetMap(r.Context(), repo.SettingsKeyMain)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	current := auth.ExtractTwoFactorConfig(settingsMain)
	pendingSecret, err := auth.GenerateTotpSecret(20)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	current.PendingSecret = pendingSecret
	settingsMain["twoFactor"] = current
	if err := rt.settings.PutJSON(r.Context(), repo.SettingsKeyMain, settingsMain); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	const issuer = "MiHub"
	const account = "admin"
	writeJSON(w, http.StatusOK, map[string]any{
		"success":    true,
		"secret":     pendingSecret,
		"otpauthUri": auth.BuildOtpAuthURI(pendingSecret, issuer, account),
		"issuer":     issuer,
		"account":    account,
	})
}

func (rt *Router) handleTwoFactorEnable(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "Method Not Allowed")
		return
	}
	body, err := readJSONWithLimit(w, r, maxAuthBodyBytes)
	if err != nil {
		writeError(w, http.StatusBadRequest, "请求格式无效")
		return
	}
	code, _ := body["code"].(string)
	code = strings.TrimSpace(code)
	if code == "" {
		writeError(w, http.StatusBadRequest, "请输入 6 位动态验证码")
		return
	}

	settingsMain, _, err := rt.settings.GetMap(r.Context(), repo.SettingsKeyMain)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	current := auth.ExtractTwoFactorConfig(settingsMain)
	if current.PendingSecret == "" {
		writeError(w, http.StatusBadRequest, "请先点击开启两步验证生成密钥后再验证")
		return
	}
	if !auth.VerifyTotpCode(current.PendingSecret, code) {
		writeError(w, http.StatusBadRequest, "动态验证码无效或已过期，请核对手机时间后重试")
		return
	}

	recoveryCodes, err := auth.GenerateRecoveryCodes(8)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	hashes := make([]string, 0, len(recoveryCodes))
	for _, rc := range recoveryCodes {
		hashes = append(hashes, auth.HashRecoveryCode(rc))
	}
	enabledAt := time.Now().UTC().Format(time.RFC3339Nano)

	settingsMain["twoFactor"] = auth.TwoFactorStoredConfig{
		Enabled:            true,
		Secret:             current.PendingSecret,
		PendingSecret:      "",
		RecoveryCodeHashes: hashes,
		EnabledAt:          &enabledAt,
	}
	if err := rt.settings.PutJSON(r.Context(), repo.SettingsKeyMain, settingsMain); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"success":                true,
		"enabled":                true,
		"enabledAt":              enabledAt,
		"recoveryCodes":          recoveryCodes,
		"recoveryCodesRemaining": len(recoveryCodes),
	})
}

func (rt *Router) handleTwoFactorDisable(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "Method Not Allowed")
		return
	}
	body, err := readJSONWithLimit(w, r, maxAuthBodyBytes)
	if err != nil {
		writeError(w, http.StatusBadRequest, "请求格式无效")
		return
	}
	password, _ := body["password"].(string)
	password = strings.TrimSpace(password)
	code, _ := body["code"].(string)
	code = strings.TrimSpace(code)
	if password == "" {
		writeError(w, http.StatusBadRequest, "请输入管理员密码以确认关闭两步验证")
		return
	}
	if code == "" {
		writeError(w, http.StatusBadRequest, "请输入当前 6 位动态验证码或备用恢复码")
		return
	}

	matched, err := rt.auth.VerifyAdminPassword(r.Context(), password)
	if err != nil {
		if errors.Is(err, auth.ErrAdminPasswordMissing) {
			writeError(w, http.StatusServiceUnavailable, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !matched {
		writeError(w, http.StatusUnauthorized, "管理员密码错误")
		return
	}

	settingsMain, _, err := rt.settings.GetMap(r.Context(), repo.SettingsKeyMain)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	current := auth.ExtractTwoFactorConfig(settingsMain)
	if !current.Enabled || current.Secret == "" {
		writeJSON(w, http.StatusOK, map[string]any{
			"success":                true,
			"enabled":                false,
			"enabledAt":              nil,
			"recoveryCodesRemaining": 0,
		})
		return
	}

	totpOK := auth.VerifyTotpCode(current.Secret, code)
	recoveryOK := false
	if !totpOK {
		recoveryOK, _ = auth.VerifyAndConsumeRecoveryCode(current.RecoveryCodeHashes, code)
	}
	if !totpOK && !recoveryOK {
		writeError(w, http.StatusBadRequest, "两步验证码或恢复码无效")
		return
	}

	settingsMain["twoFactor"] = auth.TwoFactorStoredConfig{
		Enabled:            false,
		Secret:             "",
		PendingSecret:      "",
		RecoveryCodeHashes: []string{},
		EnabledAt:          nil,
	}
	if err := rt.settings.PutJSON(r.Context(), repo.SettingsKeyMain, settingsMain); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"success":                true,
		"enabled":                false,
		"enabledAt":              nil,
		"recoveryCodesRemaining": 0,
	})
}
