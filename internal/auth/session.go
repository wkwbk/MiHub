package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/repo"
)

const (
	CookieName                = "auth_session"
	SessionDuration           = 30 * 24 * time.Hour
	SessionRenewThreshold     = 7 * 24 * time.Hour
	PreAuthTTL                = 5 * time.Minute
	PreAuthPrefix             = "totp-pending:"
	DesktopBootstrapNonceTTL  = 30 * time.Second
	maxDesktopBootstrapNonces = 64
)

// AuthResult describes the outcome of authenticating an incoming request.
type AuthResult struct {
	Authenticated bool
	Method        string // "cookie" | "bearer" | ""
	ShouldRenew   bool
	SessionID     string
	Reason        string
}

// EnsureCookieSecret returns env COOKIE_SECRET if configured, or loads/generates & persists one in settings['auth'].
func (s *Service) EnsureCookieSecret(ctx context.Context) (string, error) {
	if envSecret := NormalizeSecret(s.envCookieSecret); envSecret != "" {
		return envSecret, nil
	}
	cfg, err := s.loadStoredAuth(ctx)
	if err != nil {
		return "", err
	}
	if existing := NormalizeSecret(cfg.CookieSecret); existing != "" {
		return existing, nil
	}
	updated, err := s.updateStoredAuthAtomic(ctx, func(cur *StoredAuthConfig) (bool, error) {
		if existing := NormalizeSecret(cur.CookieSecret); existing != "" {
			return false, nil
		}
		buf := make([]byte, 32)
		if _, err := rand.Read(buf); err != nil {
			return false, fmt.Errorf("generate cookie secret: %w", err)
		}
		cur.CookieSecret = hex.EncodeToString(buf)
		return true, nil
	})
	if err != nil {
		return "", err
	}
	return NormalizeSecret(updated.CookieSecret), nil
}

// SessionSigningKey derives the HMAC-SHA256 hex signing key used for auth_session and preAuth tokens.
func (s *Service) SessionSigningKey(ctx context.Context) (string, error) {
	s.authCacheMu.RLock()
	if s.signingKeyCacheValid {
		cached := s.signingKeyCache
		s.authCacheMu.RUnlock()
		return cached, nil
	}
	s.authCacheMu.RUnlock()

	cookieSecret, err := s.EnsureCookieSecret(ctx)
	if err != nil {
		return "", err
	}
	cfg, err := s.loadStoredAuth(ctx)
	if err != nil {
		return "", err
	}
	adminMaterial := NormalizeSecret(s.envAdminPassword)
	if strings.TrimSpace(cfg.PasswordHash) != "" {
		adminMaterial = cfg.PasswordHash
	}

	hmacKey := cookieSecret
	if hmacKey == "" {
		hmacKey = adminMaterial
	}
	if hmacKey == "" {
		return "", ErrAdminPasswordMissing
	}

	derivationMsg := "mihub-session-v2:derived-from-admin-password"
	if cookieSecret != "" {
		derivationMsg = "mihub-session-v2:" + adminMaterial
	}
	mac := hmac.New(sha256.New, []byte(hmacKey))
	mac.Write([]byte(derivationMsg))
	derived := hex.EncodeToString(mac.Sum(nil))

	s.authCacheMu.Lock()
	s.signingKeyCache = derived
	s.signingKeyCacheValid = true
	s.authCacheMu.Unlock()
	return derived, nil
}

// CreateSignedToken formats `<data>.<hmacHex>`.
func CreateSignedToken(key, data string) (string, error) {
	if key == "" || data == "" {
		return "", fmt.Errorf("key and data are required for signing")
	}
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte(data))
	return data + "." + hex.EncodeToString(mac.Sum(nil)), nil
}

// VerifySignedToken validates `<data>.<hmacHex>` and returns the signed payload.
func VerifySignedToken(key, token string) (string, bool) {
	if key == "" || token == "" {
		return "", false
	}
	parts := strings.Split(token, ".")
	if len(parts) != 2 {
		return "", false
	}
	data, sigHex := parts[0], parts[1]
	sigBytes, err := hex.DecodeString(sigHex)
	if err != nil || len(sigBytes) != sha256.Size {
		return "", false
	}
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte(data))
	expected := mac.Sum(nil)
	if !hmac.Equal(sigBytes, expected) {
		return "", false
	}
	return data, true
}

// ExtractBearer extracts the token from `Authorization: Bearer <token>`.
func ExtractBearer(r *http.Request) string {
	if r == nil {
		return ""
	}
	h := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(h) > 7 && strings.EqualFold(h[:7], "Bearer ") {
		return strings.TrimSpace(h[7:])
	}
	return ""
}

// IsSecureRequest determines whether Cookie Secure attribute should be emitted.
func IsSecureRequest(r *http.Request) bool {
	if r == nil {
		return false
	}
	if r.TLS != nil {
		return true
	}
	if IsTrustedProxyRequest(r) && strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https") {
		return true
	}
	return strings.EqualFold(r.URL.Scheme, "https")
}

// BuildSessionCookie builds the HttpOnly auth_session cookie matching MiHub's 30-day contract.
func BuildSessionCookie(token string, isSecure bool) *http.Cookie {
	return &http.Cookie{
		Name:     CookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   isSecure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(SessionDuration.Seconds()),
	}
}

// BuildClearSessionCookie builds an expired Set-Cookie header to clear auth_session.
func BuildClearSessionCookie(isSecure bool) *http.Cookie {
	return &http.Cookie{
		Name:     CookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   isSecure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	}
}

// IsLoopbackRemoteAddr reports whether remoteAddr belongs to a loopback interface (127.0.0.0/8 or ::1).
func IsLoopbackRemoteAddr(remoteAddr string) bool {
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

// HasDesktopToken reports whether a non-empty desktop bootstrap/bearer token is configured.
func (s *Service) HasDesktopToken() bool {
	return s != nil && s.desktopToken != ""
}

// VerifyDesktopToken compares candidate against the configured desktop token in constant time.
func (s *Service) VerifyDesktopToken(candidate string) bool {
	if s == nil || s.desktopToken == "" || candidate == "" {
		return false
	}
	return len(candidate) == len(s.desktopToken) &&
		subtle.ConstantTimeCompare([]byte(candidate), []byte(s.desktopToken)) == 1
}

// IssueDesktopBootstrapNonce issues a short-lived (30s) single-use nonce for /_desktop/bootstrap.
func (s *Service) IssueDesktopBootstrapNonce() (string, error) {
	return s.IssueDesktopBootstrapNonceAt(time.Now())
}

// IssueDesktopBootstrapNonceAt issues a single-use bootstrap nonce relative to now.
func (s *Service) IssueDesktopBootstrapNonceAt(now time.Time) (string, error) {
	if !s.HasDesktopToken() {
		return "", fmt.Errorf("desktop token not configured")
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate desktop bootstrap nonce: %w", err)
	}
	nonce := hex.EncodeToString(buf)

	s.bootstrapMu.Lock()
	defer s.bootstrapMu.Unlock()
	if s.bootstrapNonces == nil {
		s.bootstrapNonces = make(map[string]time.Time)
	}
	for k, exp := range s.bootstrapNonces {
		if now.After(exp) {
			delete(s.bootstrapNonces, k)
		}
	}
	for len(s.bootstrapNonces) >= maxDesktopBootstrapNonces {
		var oldestKey string
		var oldestExp time.Time
		for k, exp := range s.bootstrapNonces {
			if oldestKey == "" || exp.Before(oldestExp) {
				oldestKey = k
				oldestExp = exp
			}
		}
		if oldestKey == "" {
			break
		}
		delete(s.bootstrapNonces, oldestKey)
	}
	s.bootstrapNonces[nonce] = now.Add(DesktopBootstrapNonceTTL)
	return nonce, nil
}

// ConsumeDesktopBootstrapNonce verifies and consumes a one-time desktop bootstrap nonce.
func (s *Service) ConsumeDesktopBootstrapNonce(candidate string) bool {
	return s.ConsumeDesktopBootstrapNonceAt(candidate, time.Now())
}

// ConsumeDesktopBootstrapNonceAt verifies and consumes a one-time bootstrap nonce at now.
func (s *Service) ConsumeDesktopBootstrapNonceAt(candidate string, now time.Time) bool {
	if !s.HasDesktopToken() || candidate == "" {
		return false
	}
	s.bootstrapMu.Lock()
	defer s.bootstrapMu.Unlock()
	if len(s.bootstrapNonces) == 0 {
		return false
	}
	var matchedKey string
	for k, exp := range s.bootstrapNonces {
		if now.After(exp) {
			delete(s.bootstrapNonces, k)
			continue
		}
		if len(candidate) == len(k) && subtle.ConstantTimeCompare([]byte(candidate), []byte(k)) == 1 {
			matchedKey = k
		}
	}
	if matchedKey == "" {
		return false
	}
	delete(s.bootstrapNonces, matchedKey)
	return true
}

// ExtractSessionCookie extracts and normalizes the raw auth_session cookie value.
func ExtractSessionCookie(r *http.Request) string {
	if r == nil {
		return ""
	}
	var rawToken string
	for _, c := range r.Cookies() {
		if c.Name == CookieName {
			rawToken = c.Value
		}
	}
	if rawToken == "" {
		return ""
	}
	token := rawToken
	if unescaped, err := url.QueryUnescape(rawToken); err == nil {
		token = unescaped
	}
	return strings.Trim(token, `"`)
}

func hashSessionToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// IssueSessionToken creates and persists a new revocable admin session cookie token.
func (s *Service) IssueSessionToken(ctx context.Context, ip, userAgent string) (string, error) {
	return s.IssueSessionTokenAt(ctx, ip, userAgent, time.Now())
}

// IssueSessionTokenAt is the deterministic clock variant of IssueSessionToken.
func (s *Service) IssueSessionTokenAt(ctx context.Context, ip, userAgent string, now time.Time) (string, error) {
	if s == nil {
		return "", fmt.Errorf("auth service not initialized")
	}
	signingKey, err := s.SessionSigningKey(ctx)
	if err != nil {
		return "", err
	}
	nowMs := now.UnixMilli()
	if s.sessions == nil {
		return CreateSignedToken(signingKey, strconv.FormatInt(nowMs, 10))
	}
	sid, err := GenerateRandomHex(16)
	if err != nil {
		return "", fmt.Errorf("generate session id: %w", err)
	}
	payload := "v2:" + sid + ":" + strconv.FormatInt(nowMs, 10)
	tok, err := CreateSignedToken(signingKey, payload)
	if err != nil {
		return "", err
	}
	rec := repo.AuthSessionRecord{
		ID:         sid,
		TokenHash:  hashSessionToken(tok),
		CreatedAt:  nowMs,
		LastSeenAt: nowMs,
		ExpiresAt:  now.Add(SessionDuration).UnixMilli(),
		IP:         ip,
		UserAgent:  userAgent,
	}
	if err := s.sessions.Create(ctx, rec); err != nil {
		return "", fmt.Errorf("persist auth session: %w", err)
	}
	return tok, nil
}

// RenewSessionToken rotates the server-tracked token hash so the previous cookie becomes invalid immediately.
func (s *Service) RenewSessionToken(ctx context.Context, oldToken, sessionID string, now time.Time) (string, error) {
	if s == nil {
		return "", fmt.Errorf("auth service not initialized")
	}
	signingKey, err := s.SessionSigningKey(ctx)
	if err != nil {
		return "", err
	}
	nowMs := now.UnixMilli()
	if s.sessions == nil || strings.TrimSpace(sessionID) == "" {
		return CreateSignedToken(signingKey, strconv.FormatInt(nowMs, 10))
	}
	payload := "v2:" + strings.TrimSpace(sessionID) + ":" + strconv.FormatInt(nowMs, 10)
	newTok, err := CreateSignedToken(signingKey, payload)
	if err != nil {
		return "", err
	}
	ok, err := s.sessions.RotateToken(ctx, sessionID, hashSessionToken(oldToken), hashSessionToken(newTok), nowMs, now.Add(SessionDuration).UnixMilli())
	if err != nil {
		return "", err
	}
	if !ok {
		return "", fmt.Errorf("session revoked or already rotated")
	}
	return newTok, nil
}

// RevokeSessionByID marks a specific tracked session ID revoked.
func (s *Service) RevokeSessionByID(ctx context.Context, sessionID string) error {
	if s == nil || s.sessions == nil || strings.TrimSpace(sessionID) == "" {
		return nil
	}
	return s.sessions.RevokeByID(ctx, sessionID, time.Now().UnixMilli())
}

// RevokeSessionFromRequest revokes the server-tracked session identified by the request's auth_session cookie.
func (s *Service) RevokeSessionFromRequest(ctx context.Context, r *http.Request) error {
	if s == nil || s.sessions == nil || r == nil {
		return nil
	}
	token := ExtractSessionCookie(r)
	if token == "" {
		return nil
	}
	key, err := s.SessionSigningKey(ctx)
	if err != nil {
		return nil
	}
	data, ok := VerifySignedToken(key, token)
	if !ok || !strings.HasPrefix(data, "v2:") {
		return nil
	}
	parts := strings.Split(data, ":")
	if len(parts) != 3 || strings.TrimSpace(parts[1]) == "" {
		return nil
	}
	return s.sessions.RevokeByID(ctx, parts[1], time.Now().UnixMilli())
}

// RevokeAllSessions marks all active server-tracked sessions as revoked.
func (s *Service) RevokeAllSessions(ctx context.Context) error {
	if s == nil || s.sessions == nil {
		return nil
	}
	return s.sessions.RevokeAll(ctx, time.Now().UnixMilli())
}

// PruneExpiredSessions removes expired and stale revoked sessions from SQLite.
func (s *Service) PruneExpiredSessions(ctx context.Context, now time.Time) (int64, error) {
	if s == nil || s.sessions == nil {
		return 0, nil
	}
	return s.sessions.PruneExpired(ctx, now.UnixMilli())
}

// AuthenticateRequest evaluates Bearer (in bearer/dual mode) and Cookie (in cookie/dual mode).
func (s *Service) AuthenticateRequest(ctx context.Context, r *http.Request) AuthResult {
	return s.AuthenticateRequestAt(ctx, r, time.Now())
}

// AuthenticateRequestAt is the deterministic clock variant of AuthenticateRequest.
func (s *Service) AuthenticateRequestAt(ctx context.Context, r *http.Request, now time.Time) AuthResult {
	if r == nil {
		return AuthResult{Reason: "nil_request"}
	}

	if s.authMode == "bearer" || s.authMode == "dual" {
		if bearer := ExtractBearer(r); bearer != "" && s.HasDesktopToken() {
			if !IsLoopbackRemoteAddr(r.RemoteAddr) {
				if s.authMode == "bearer" {
					return AuthResult{Reason: "non_loopback_bearer"}
				}
			} else if s.VerifyDesktopToken(bearer) {
				return AuthResult{
					Authenticated: true,
					Method:        "bearer",
					Reason:        "desktop_bearer_ok",
				}
			} else if s.authMode == "bearer" {
				return AuthResult{Reason: "invalid_bearer"}
			}
		}
		if s.authMode == "bearer" {
			return AuthResult{Reason: "no_bearer"}
		}
	}

	// Cookie mode (and fallback in dual mode).
	token := ExtractSessionCookie(r)
	if token == "" {
		return AuthResult{Reason: "no_cookie"}
	}

	key, err := s.SessionSigningKey(ctx)
	if err != nil {
		return AuthResult{Reason: "no_secret"}
	}

	data, ok := VerifySignedToken(key, token)
	if !ok {
		return AuthResult{Reason: "invalid_signature_or_secret"}
	}

	if strings.HasPrefix(data, "v2:") {
		parts := strings.Split(data, ":")
		if len(parts) != 3 || strings.TrimSpace(parts[1]) == "" {
			return AuthResult{Reason: "invalid_session_payload"}
		}
		sid := parts[1]
		issuedMs, err := strconv.ParseInt(parts[2], 10, 64)
		if err != nil {
			return AuthResult{Reason: "invalid_timestamp"}
		}
		age := now.Sub(time.UnixMilli(issuedMs))
		if age >= SessionDuration || age < -5*time.Minute {
			return AuthResult{Reason: "expired"}
		}
		if s.sessions != nil {
			rec, found, dbErr := s.sessions.GetByID(ctx, sid)
			if dbErr != nil || !found || rec == nil {
				return AuthResult{Reason: "session_not_found"}
			}
			if rec.RevokedAt != nil {
				return AuthResult{Reason: "session_revoked"}
			}
			if now.UnixMilli() > rec.ExpiresAt {
				return AuthResult{Reason: "session_expired"}
			}
			tokHash := hashSessionToken(token)
			if len(rec.TokenHash) != len(tokHash) || subtle.ConstantTimeCompare([]byte(rec.TokenHash), []byte(tokHash)) != 1 {
				return AuthResult{Reason: "session_token_mismatch"}
			}
		}
		return AuthResult{
			Authenticated: true,
			Method:        "cookie",
			ShouldRenew:   age >= SessionRenewThreshold,
			SessionID:     sid,
			Reason:        "ok",
		}
	}

	if s.sessions != nil {
		return AuthResult{Reason: "legacy_session_disallowed"}
	}

	issuedMs, err := strconv.ParseInt(data, 10, 64)
	if err != nil {
		return AuthResult{Reason: "invalid_timestamp"}
	}

	age := now.Sub(time.UnixMilli(issuedMs))
	if age >= SessionDuration || age < -5*time.Minute {
		return AuthResult{Reason: "expired"}
	}

	return AuthResult{
		Authenticated: true,
		Method:        "cookie",
		ShouldRenew:   age >= SessionRenewThreshold,
		Reason:        "ok",
	}
}
