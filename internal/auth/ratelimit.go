package auth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net"
	"net/http"
	"strings"
	"time"
)

const (
	LoginRateLimitMaxAttempts = 5
	LoginRateLimitWindow      = 15 * time.Minute
	LoginRateLimitLockout     = 15 * time.Minute
)

type loginRateRecord struct {
	Count       int   `json:"count"`
	WindowStart int64 `json:"windowStart"`
	LockedUntil int64 `json:"lockedUntil"`
	ExpiresAt   int64 `json:"expiresAt"`
}

// ClientIP extracts the client IP matching MiSub's header precedence.
func ClientIP(r *http.Request) string {
	if r == nil {
		return "unknown"
	}
	if cf := strings.TrimSpace(r.Header.Get("CF-Connecting-IP")); cf != "" {
		return cf
	}
	if realIP := strings.TrimSpace(r.Header.Get("X-Real-IP")); realIP != "" {
		return realIP
	}
	if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
		first := strings.TrimSpace(strings.Split(xff, ",")[0])
		if first != "" {
			return first
		}
	}
	if host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr)); err == nil && host != "" {
		return host
	}
	if addr := strings.TrimSpace(r.RemoteAddr); addr != "" {
		return addr
	}
	return "unknown"
}

func buildLoginRateKey(r *http.Request) string {
	ip := ClientIP(r)
	sum := sha256.Sum256([]byte("login-ip:" + ip))
	return "auth_login_rate:" + hex.EncodeToString(sum[:])[:32]
}

// CheckLoginRateLimit returns (locked, retryAfterSeconds).
func (s *Service) CheckLoginRateLimit(ctx context.Context, r *http.Request, now time.Time) (bool, int) {
	if s.cacheRepo == nil {
		return false, 0
	}
	key := buildLoginRateKey(r)
	var rec loginRateRecord
	ok, err := s.cacheRepo.GetJSON(ctx, key, &rec)
	if err != nil || !ok {
		return false, 0
	}
	nowMs := now.UnixMilli()
	if rec.LockedUntil > nowMs {
		sec := int((rec.LockedUntil - nowMs + 999) / 1000)
		if sec < 1 {
			sec = 1
		}
		return true, sec
	}
	return false, 0
}

// RecordLoginFailure increments failed login attempts in SQLite cache and locks out after 5 failures.
func (s *Service) RecordLoginFailure(ctx context.Context, r *http.Request, now time.Time) {
	if s.cacheRepo == nil {
		return
	}
	key := buildLoginRateKey(r)
	nowMs := now.UnixMilli()

	var existing loginRateRecord
	ok, _ := s.cacheRepo.GetJSON(ctx, key, &existing)

	windowMs := LoginRateLimitWindow.Milliseconds()
	withinWindow := ok && existing.WindowStart > 0 && (nowMs-existing.WindowStart) < windowMs
	windowStart := nowMs
	nextCount := 1
	if withinWindow {
		windowStart = existing.WindowStart
		nextCount = existing.Count + 1
	}

	var lockedUntil int64
	if nextCount >= LoginRateLimitMaxAttempts {
		lockedUntil = nowMs + LoginRateLimitLockout.Milliseconds()
	}
	expiresAt := windowStart + windowMs
	if lockedUntil > expiresAt {
		expiresAt = lockedUntil
	}

	_ = s.cacheRepo.PutJSON(ctx, key, loginRateRecord{
		Count:       nextCount,
		WindowStart: windowStart,
		LockedUntil: lockedUntil,
		ExpiresAt:   expiresAt,
	}, &expiresAt)
}

// ClearLoginRateLimit removes the rate-limit record on successful login.
func (s *Service) ClearLoginRateLimit(ctx context.Context, r *http.Request) {
	if s.cacheRepo == nil {
		return
	}
	_ = s.cacheRepo.Delete(ctx, buildLoginRateKey(r))
}
