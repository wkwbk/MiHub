package api

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/auth"
	"github.com/wkwbk/MiHub/internal/httpx"
	"github.com/wkwbk/MiHub/internal/repo"
)

const maxPreAuthAttempts = 5

func preAuthTokenHash(tok string) string {
	sum := sha256.Sum256([]byte("preauth:" + tok))
	return hex.EncodeToString(sum[:])[:32]
}

func totpLastStepCacheKey(secret string) string {
	sum := sha256.Sum256([]byte("totp-step:" + secret))
	return "auth_totp_last_step:" + hex.EncodeToString(sum[:])[:16]
}

func generatePreAuthNonce() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 16)
	}
	return hex.EncodeToString(b[:])
}

func (rt *Router) handleLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "Method Not Allowed")
		return
	}

	body, err := readJSONWithLimit(w, r, maxAuthBodyBytes)
	if err != nil {
		if errors.Is(err, httpx.ErrBodyTooLarge) {
			writeJSON(w, http.StatusRequestEntityTooLarge, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请求体解析失败"})
		return
	}

	now := time.Now()
	if locked, retryAfter := rt.auth.CheckLoginRateLimit(r.Context(), r, now); locked {
		rt.recordAudit(r, "auth", "auth.login_failed", "admin", "failure", map[string]any{"reason": "rate_limited", "retryAfterSeconds": retryAfter})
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
	var preAuthKeySuffix string
	if preAuthToken != "" {
		if payload, ok := auth.VerifySignedToken(signingKey, preAuthToken); ok && strings.HasPrefix(payload, auth.PreAuthPrefix) {
			rawPayload := strings.TrimPrefix(payload, auth.PreAuthPrefix)
			issuedStr := strings.SplitN(rawPayload, ":", 2)[0]
			if issuedMs, parseErr := strconv.ParseInt(issuedStr, 10, 64); parseErr == nil {
				age := now.Sub(time.UnixMilli(issuedMs))
				if age >= 0 && age <= auth.PreAuthTTL {
					preAuthKeySuffix = preAuthTokenHash(preAuthToken)
					primaryVerified = true
				}
			}
		}
		if primaryVerified && rt.cache != nil {
			if used, err := rt.cache.GetJSON(r.Context(), "auth_preauth_used:"+preAuthKeySuffix, nil); err == nil && used {
				primaryVerified = false
			} else {
				var failRec struct {
					Count int `json:"count"`
				}
				if found, err := rt.cache.GetJSON(r.Context(), "auth_preauth_fail:"+preAuthKeySuffix, &failRec); err == nil && found && failRec.Count >= maxPreAuthAttempts {
					primaryVerified = false
				}
			}
		}
		if !primaryVerified {
			rt.recordAudit(r, "auth", "auth.login_failed", "admin", "failure", map[string]any{"reason": "totp_session_expired"})
			writeJSON(w, http.StatusUnauthorized, map[string]any{
				"success": false,
				"error":   "两步验证会话已过期或已失效，请重新输入密码登录",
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
				rt.recordAudit(r, "auth", "auth.login_failed", "admin", "failure", map[string]any{"reason": code})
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
		rt.recordAudit(r, "auth", "auth.login_failed", "admin", "failure", map[string]any{"reason": "invalid_password"})
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "密码错误"})
		return
	}

	twoFactor := auth.ExtractTwoFactorConfig(settingsMain)
	if twoFactor.Enabled && twoFactor.Secret != "" && !rt.auth.IsTwoFactorDisabledByEnv() {
		if totpCode == "" {
			nextPreAuth, signErr := auth.CreateSignedToken(signingKey, auth.PreAuthPrefix+strconv.FormatInt(now.UnixMilli(), 10)+":"+generatePreAuthNonce())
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

		totpOK, matchedStep := auth.VerifyTotpCodeWithStepAt(twoFactor.Secret, totpCode, now.UnixMilli(), auth.DefaultTotpWindow, auth.DefaultTotpStepSec, auth.DefaultTotpDigits)
		replayedTotp := false
		if totpOK && rt.cache != nil {
			stepKey := totpLastStepCacheKey(twoFactor.Secret)
			err := rt.cache.UpdateJSONAtomic(r.Context(), stepKey, func(raw []byte, found bool) (any, *int64, bool, error) {
				if found && len(raw) > 0 {
					var rec struct {
						Step int64 `json:"step"`
					}
					if json.Unmarshal(raw, &rec) == nil && matchedStep <= rec.Step {
						replayedTotp = true
						return nil, nil, false, nil
					}
				}
				exp := now.Add(3 * time.Minute).UnixMilli()
				return map[string]any{"step": matchedStep}, &exp, true, nil
			})
			if err == nil && replayedTotp {
				totpOK = false
			}
		}

		recoveryMatched := false
		if !totpOK && !replayedTotp {
			_ = rt.settings.UpdateMapAtomic(r.Context(), repo.SettingsKeyMain, func(cur map[string]any) (bool, error) {
				tf := auth.ExtractTwoFactorConfig(cur)
				matched, remaining := auth.VerifyAndConsumeRecoveryCode(tf.RecoveryCodeHashes, totpCode)
				if !matched {
					return false, nil
				}
				recoveryMatched = true
				tf.RecoveryCodeHashes = remaining
				cur["twoFactor"] = tf
				return true, nil
			})
		}
		if !totpOK && !recoveryMatched {
			rt.auth.RecordLoginFailure(r.Context(), r, now)
			preAuthRevoked := false
			if preAuthKeySuffix != "" && rt.cache != nil {
				exp := now.Add(auth.PreAuthTTL).UnixMilli()
				_ = rt.cache.UpdateJSONAtomic(r.Context(), "auth_preauth_fail:"+preAuthKeySuffix, func(raw []byte, found bool) (any, *int64, bool, error) {
					count := 1
					if found && len(raw) > 0 {
						var rec struct {
							Count int `json:"count"`
						}
						if json.Unmarshal(raw, &rec) == nil && rec.Count > 0 {
							count = rec.Count + 1
						}
					}
					if count >= maxPreAuthAttempts {
						preAuthRevoked = true
					}
					return map[string]any{"count": count}, &exp, true, nil
				})
			}
			if preAuthRevoked {
				rt.recordAudit(r, "auth", "auth.login_failed", "admin", "failure", map[string]any{"reason": "totp_attempts_exceeded"})
				writeJSON(w, http.StatusUnauthorized, map[string]any{
					"success": false,
					"error":   "两步验证错误次数过多，请重新输入密码登录",
					"code":    "TOTP_SESSION_EXPIRED",
				})
				return
			}
			rt.recordAudit(r, "auth", "auth.login_failed", "admin", "failure", map[string]any{"reason": "invalid_totp"})
			writeJSON(w, http.StatusUnauthorized, map[string]any{
				"success":     false,
				"requires2FA": true,
				"code":        "TOTP_INVALID",
				"error":       "两步验证码或恢复码无效，请重试",
			})
			return
		}

		if preAuthKeySuffix != "" && rt.cache != nil {
			exp := now.Add(auth.PreAuthTTL).UnixMilli()
			_ = rt.cache.PutJSON(r.Context(), "auth_preauth_used:"+preAuthKeySuffix, map[string]any{"used": true}, &exp)
		}
	}

	rt.auth.ClearLoginRateLimit(r.Context(), r)
	token, err := auth.CreateSignedToken(signingKey, strconv.FormatInt(now.UnixMilli(), 10))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "登录处理失败"})
		return
	}
	http.SetCookie(w, auth.BuildSessionCookie(token, auth.IsSecureRequest(r)))
	rt.recordAudit(r, "auth", "auth.login", "admin", "success", map[string]any{"twoFactor": twoFactor.Enabled && !rt.auth.IsTwoFactorDisabledByEnv()})
	writeJSON(w, http.StatusOK, map[string]any{"success": true})
}

func (rt *Router) handleLogout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeError(w, http.StatusMethodNotAllowed, "Method Not Allowed")
		return
	}
	rt.recordAudit(r, "auth", "auth.logout", "admin", "success", nil)
	http.SetCookie(w, auth.BuildClearSessionCookie(auth.IsSecureRequest(r)))
	writeJSON(w, http.StatusOK, map[string]any{"success": true})
}

func isLoopbackRemoteAddr(remoteAddr string) bool {
	return auth.IsLoopbackRemoteAddr(remoteAddr)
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

	nonce := strings.TrimSpace(r.URL.Query().Get("nonce"))
	if !rt.auth.ConsumeDesktopBootstrapNonce(nonce) {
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

	settingsMain, _, _ := rt.settings.GetMap(r.Context(), repo.SettingsKeyMain)
	panelBase := auth.ResolvePanelBasePath(settingsMain)

	http.SetCookie(w, auth.BuildSessionCookie(sessionToken, auth.IsSecureRequest(r)))
	http.Redirect(w, r, auth.PanelDashboardPath(panelBase), http.StatusFound)
}

func (rt *Router) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "Method Not Allowed")
		return
	}
	now := time.Now()
	if locked, retryAfter := rt.auth.CheckLoginRateLimit(r.Context(), r, now); locked {
		rt.recordAudit(r, "auth", "auth.password_change", "admin", "failure", map[string]any{"reason": "rate_limited", "retryAfterSeconds": retryAfter})
		w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
		writeJSON(w, http.StatusTooManyRequests, map[string]any{
			"success":           false,
			"error":             "尝试过于频繁，请稍后再试",
			"code":              "LOGIN_RATE_LIMITED",
			"retryAfterSeconds": retryAfter,
		})
		return
	}

	body, err := readJSONWithLimit(w, r, maxAuthBodyBytes)
	if err != nil {
		if errors.Is(err, httpx.ErrBodyTooLarge) {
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
		rt.auth.RecordLoginFailure(r.Context(), r, now)
		rt.recordAudit(r, "auth", "auth.password_change", "admin", "failure", map[string]any{"reason": "invalid_current_password"})
		writeJSON(w, http.StatusForbidden, map[string]any{
			"success": false,
			"error":   "当前管理员密码错误",
			"code":    "INVALID_CURRENT_PASSWORD",
		})
		return
	}
	rt.auth.ClearLoginRateLimit(r.Context(), r)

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
	rt.recordAudit(r, "auth", "auth.password_change", "admin", "success", nil)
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
		rt.writeInternalError(w, r, "auth.2fa_status.settings", err, "读取系统设置失败")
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
	pendingSecret, err := auth.GenerateTotpSecret(20)
	if err != nil {
		rt.writeInternalError(w, r, "auth.2fa_setup.secret", err, "生成两步验证密钥失败")
		return
	}
	cfgVer, err := rt.settings.UpdateMapAtomicWithVersion(r.Context(), repo.SettingsKeyMain, func(settingsMain map[string]any) (bool, error) {
		current := auth.ExtractTwoFactorConfig(settingsMain)
		current.PendingSecret = pendingSecret
		settingsMain["twoFactor"] = current
		return true, nil
	})
	if err != nil {
		rt.writeInternalError(w, r, "auth.2fa_setup.save", err, "保存两步验证配置失败")
		return
	}

	const issuer = "MiHub"
	const account = "admin"
	writeJSON(w, http.StatusOK, map[string]any{
		"success":       true,
		"secret":        pendingSecret,
		"otpauthUri":    auth.BuildOtpAuthURI(pendingSecret, issuer, account),
		"issuer":        issuer,
		"account":       account,
		"configVersion": cfgVer,
	})
}

func (rt *Router) handleTwoFactorEnable(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "Method Not Allowed")
		return
	}
	body, err := readJSONWithLimit(w, r, maxAuthBodyBytes)
	if err != nil {
		if errors.Is(err, httpx.ErrBodyTooLarge) {
			writeJSON(w, http.StatusRequestEntityTooLarge, map[string]any{"error": err.Error()})
			return
		}
		writeError(w, http.StatusBadRequest, "请求格式无效")
		return
	}
	code, _ := body["code"].(string)
	code = strings.TrimSpace(code)
	if code == "" {
		writeError(w, http.StatusBadRequest, "请输入 6 位动态验证码")
		return
	}

	recoveryCodes, err := auth.GenerateRecoveryCodes(8)
	if err != nil {
		rt.writeInternalError(w, r, "auth.2fa_enable.recovery_codes", err, "生成恢复码失败")
		return
	}
	hashes := make([]string, 0, len(recoveryCodes))
	for _, rc := range recoveryCodes {
		hashes = append(hashes, auth.HashRecoveryCode(rc))
	}
	enabledAt := time.Now().UTC().Format(time.RFC3339Nano)

	var badReqMsg string
	cfgVer, err := rt.settings.UpdateMapAtomicWithVersion(r.Context(), repo.SettingsKeyMain, func(settingsMain map[string]any) (bool, error) {
		current := auth.ExtractTwoFactorConfig(settingsMain)
		if current.PendingSecret == "" {
			badReqMsg = "请先点击开启两步验证生成密钥后再验证"
			return false, nil
		}
		if !auth.VerifyTotpCode(current.PendingSecret, code) {
			badReqMsg = "动态验证码无效或已过期，请核对手机时间后重试"
			return false, nil
		}
		settingsMain["twoFactor"] = auth.TwoFactorStoredConfig{
			Enabled:            true,
			Secret:             current.PendingSecret,
			PendingSecret:      "",
			RecoveryCodeHashes: hashes,
			EnabledAt:          &enabledAt,
		}
		return true, nil
	})
	if err != nil {
		rt.writeInternalError(w, r, "auth.2fa_enable.save", err, "保存两步验证配置失败")
		return
	}
	if badReqMsg != "" {
		writeError(w, http.StatusBadRequest, badReqMsg)
		return
	}

	rt.recordAudit(r, "auth", "auth.2fa_enable", "admin", "success", nil)
	writeJSON(w, http.StatusOK, map[string]any{
		"success":                true,
		"enabled":                true,
		"enabledAt":              enabledAt,
		"recoveryCodes":          recoveryCodes,
		"recoveryCodesRemaining": len(recoveryCodes),
		"configVersion":          cfgVer,
	})
}

func (rt *Router) handleTwoFactorDisable(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "Method Not Allowed")
		return
	}
	now := time.Now()
	if locked, retryAfter := rt.auth.CheckLoginRateLimit(r.Context(), r, now); locked {
		rt.recordAudit(r, "auth", "auth.login_failed", "admin", "failure", map[string]any{"reason": "rate_limited", "retryAfterSeconds": retryAfter})
		w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
		writeJSON(w, http.StatusTooManyRequests, map[string]any{
			"error":             "尝试过于频繁，请稍后再试",
			"code":              "LOGIN_RATE_LIMITED",
			"retryAfterSeconds": retryAfter,
		})
		return
	}
	body, err := readJSONWithLimit(w, r, maxAuthBodyBytes)
	if err != nil {
		if errors.Is(err, httpx.ErrBodyTooLarge) {
			writeJSON(w, http.StatusRequestEntityTooLarge, map[string]any{"error": err.Error()})
			return
		}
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
			writeError(w, http.StatusServiceUnavailable, "管理员密码尚未初始化")
			return
		}
		rt.writeInternalError(w, r, "auth.2fa_disable.verify_password", err, "密码校验失败")
		return
	}
	if !matched {
		rt.auth.RecordLoginFailure(r.Context(), r, now)
		writeError(w, http.StatusUnauthorized, "管理员密码错误")
		return
	}

	settingsMain, currentVer, _, err := rt.settings.GetMapWithVersion(r.Context(), repo.SettingsKeyMain)
	if err != nil {
		rt.writeInternalError(w, r, "auth.2fa_disable.settings", err, "读取系统设置失败")
		return
	}
	current := auth.ExtractTwoFactorConfig(settingsMain)
	if !current.Enabled || current.Secret == "" {
		writeJSON(w, http.StatusOK, map[string]any{
			"success":                true,
			"enabled":                false,
			"enabledAt":              nil,
			"recoveryCodesRemaining": 0,
			"configVersion":          currentVer,
		})
		return
	}

	totpOK, matchedStep := auth.VerifyTotpCodeWithStepAt(current.Secret, code, now.UnixMilli(), auth.DefaultTotpWindow, auth.DefaultTotpStepSec, auth.DefaultTotpDigits)
	replayedTotp := false
	if totpOK && rt.cache != nil {
		stepKey := totpLastStepCacheKey(current.Secret)
		err := rt.cache.UpdateJSONAtomic(r.Context(), stepKey, func(raw []byte, found bool) (any, *int64, bool, error) {
			if found && len(raw) > 0 {
				var rec struct {
					Step int64 `json:"step"`
				}
				if json.Unmarshal(raw, &rec) == nil && matchedStep <= rec.Step {
					replayedTotp = true
					return nil, nil, false, nil
				}
			}
			exp := now.Add(3 * time.Minute).UnixMilli()
			return map[string]any{"step": matchedStep}, &exp, true, nil
		})
		if err == nil && replayedTotp {
			totpOK = false
		}
	}
	recoveryOK := false
	if !totpOK && !replayedTotp {
		recoveryOK, _ = auth.VerifyAndConsumeRecoveryCode(current.RecoveryCodeHashes, code)
	}
	if !totpOK && !recoveryOK {
		rt.auth.RecordLoginFailure(r.Context(), r, now)
		writeError(w, http.StatusBadRequest, "两步验证码或恢复码无效")
		return
	}
	rt.auth.ClearLoginRateLimit(r.Context(), r)

	cfgVer, err := rt.settings.UpdateMapAtomicWithVersion(r.Context(), repo.SettingsKeyMain, func(latest map[string]any) (bool, error) {
		latest["twoFactor"] = auth.TwoFactorStoredConfig{
			Enabled:            false,
			Secret:             "",
			PendingSecret:      "",
			RecoveryCodeHashes: []string{},
			EnabledAt:          nil,
		}
		return true, nil
	})
	if err != nil {
		rt.writeInternalError(w, r, "auth.2fa_disable.save", err, "保存两步验证配置失败")
		return
	}

	rt.recordAudit(r, "auth", "auth.2fa_disable", "admin", "success", nil)
	writeJSON(w, http.StatusOK, map[string]any{
		"success":                true,
		"enabled":                false,
		"enabledAt":              nil,
		"recoveryCodesRemaining": 0,
		"configVersion":          cfgVer,
	})
}
