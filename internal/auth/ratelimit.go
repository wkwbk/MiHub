package auth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"sync"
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

var defaultTrustedProxyPrefixes = []netip.Prefix{
	netip.MustParsePrefix("127.0.0.0/8"),
	netip.MustParsePrefix("::1/128"),
	netip.MustParsePrefix("10.0.0.0/8"),
	netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.168.0.0/16"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("fc00::/7"),
	netip.MustParsePrefix("fe80::/10"),
}

func parseRemoteAddr(remoteAddr string) (netip.Addr, bool) {
	raw := strings.TrimSpace(remoteAddr)
	if raw == "" {
		return netip.Addr{}, false
	}
	if host, _, err := net.SplitHostPort(raw); err == nil {
		raw = host
	}
	raw = strings.Trim(raw, "[]")
	addr, err := netip.ParseAddr(raw)
	if err != nil {
		return netip.Addr{}, false
	}
	return addr.Unmap(), true
}

type trustedProxyRules struct {
	raw        string
	useDefault bool
	allowAll   bool
	denyAll    bool
	prefixes   []netip.Prefix
	addrs      []netip.Addr
}

var (
	trustedProxyCacheMu sync.RWMutex
	trustedProxyCache   trustedProxyRules
	trustedProxyInit    bool
)

func parseTrustedProxyRules(envVal string) trustedProxyRules {
	rules := trustedProxyRules{raw: envVal}
	switch {
	case envVal == "*":
		rules.allowAll = true
		return rules
	case strings.EqualFold(envVal, "none") || strings.EqualFold(envVal, "off"):
		rules.denyAll = true
		return rules
	case envVal == "":
		rules.useDefault = true
		rules.prefixes = defaultTrustedProxyPrefixes
		return rules
	}
	for _, token := range strings.Split(envVal, ",") {
		item := strings.TrimSpace(token)
		if item == "" {
			continue
		}
		if pfx, err := netip.ParsePrefix(item); err == nil {
			rules.prefixes = append(rules.prefixes, pfx.Masked())
			continue
		}
		if ip, err := netip.ParseAddr(item); err == nil {
			rules.addrs = append(rules.addrs, ip.Unmap())
		}
	}
	return rules
}

func getTrustedProxyRules() trustedProxyRules {
	envVal := strings.TrimSpace(os.Getenv("MIHUB_TRUSTED_PROXIES"))
	trustedProxyCacheMu.RLock()
	if trustedProxyInit && trustedProxyCache.raw == envVal {
		cached := trustedProxyCache
		trustedProxyCacheMu.RUnlock()
		return cached
	}
	trustedProxyCacheMu.RUnlock()

	parsed := parseTrustedProxyRules(envVal)
	trustedProxyCacheMu.Lock()
	trustedProxyCache = parsed
	trustedProxyInit = true
	trustedProxyCacheMu.Unlock()
	return parsed
}

func isTrustedProxyPeer(remoteAddr string) bool {
	rules := getTrustedProxyRules()
	if rules.allowAll {
		return true
	}
	if rules.denyAll {
		return false
	}
	addr, ok := parseRemoteAddr(remoteAddr)
	if !ok {
		return false
	}
	for _, pfx := range rules.prefixes {
		if pfx.Contains(addr) {
			return true
		}
	}
	for _, ip := range rules.addrs {
		if ip == addr {
			return true
		}
	}
	return false
}

// IsTrustedProxyRequest reports whether the request peer is in the configured trusted proxy allowlist.
func IsTrustedProxyRequest(r *http.Request) bool {
	if r == nil {
		return false
	}
	return isTrustedProxyPeer(r.RemoteAddr)
}

// ClientIP extracts the client IP, trusting forwarding headers only when the peer is a trusted proxy.
func ClientIP(r *http.Request) string {
	if r == nil {
		return "unknown"
	}
	if isTrustedProxyPeer(r.RemoteAddr) {
		if cf := strings.TrimSpace(r.Header.Get("CF-Connecting-IP")); cf != "" {
			return cf
		}
		if realIP := strings.TrimSpace(r.Header.Get("X-Real-IP")); realIP != "" {
			return realIP
		}
		if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
			parts := strings.Split(xff, ",")
			var leftmost string
			for i := len(parts) - 1; i >= 0; i-- {
				hop := strings.TrimSpace(parts[i])
				if hop == "" {
					continue
				}
				leftmost = hop
				if !isTrustedProxyPeer(hop) {
					return hop
				}
			}
			if leftmost != "" {
				return leftmost
			}
		}
	}
	if addr, ok := parseRemoteAddr(r.RemoteAddr); ok {
		return addr.String()
	}
	if host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr)); err == nil && host != "" {
		return host
	}
	if addr := strings.TrimSpace(r.RemoteAddr); addr != "" {
		return addr
	}
	return "unknown"
}

// RequestScheme returns "https" when the connection uses TLS or a trusted proxy asserts X-Forwarded-Proto: https.
func RequestScheme(r *http.Request) string {
	if r != nil && (r.TLS != nil || (IsTrustedProxyRequest(r) && strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https"))) {
		return "https"
	}
	return "http"
}

// RequestOrigin derives scheme://host for r, honoring X-Forwarded-Host only from trusted proxy peers.
func RequestOrigin(r *http.Request) string {
	if r == nil {
		return ""
	}
	host := strings.TrimSpace(r.Host)
	if IsTrustedProxyRequest(r) {
		if xfHost := strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Host"), ",")[0]); xfHost != "" {
			host = xfHost
		}
	}
	if host == "" {
		return ""
	}
	if h, _, err := net.SplitHostPort(host); err == nil && h == "" {
		return ""
	}
	return RequestScheme(r) + "://" + host
}

// ResolvePublicOrRequestOrigin returns configured publicURL when set, falling back to RequestOrigin(r).
func ResolvePublicOrRequestOrigin(r *http.Request, publicURL string) string {
	if trimmed := strings.TrimRight(strings.TrimSpace(publicURL), "/"); trimmed != "" {
		return trimmed
	}
	return RequestOrigin(r)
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

// RecordLoginFailure increments failed login attempts atomically in SQLite cache and locks out after 5 failures.
func (s *Service) RecordLoginFailure(ctx context.Context, r *http.Request, now time.Time) {
	if s.cacheRepo == nil {
		return
	}
	key := buildLoginRateKey(r)
	nowMs := now.UnixMilli()
	windowMs := LoginRateLimitWindow.Milliseconds()

	_ = s.cacheRepo.UpdateJSONAtomic(ctx, key, func(raw []byte, found bool) (any, *int64, bool, error) {
		var existing loginRateRecord
		ok := false
		if found && len(raw) > 0 {
			if err := json.Unmarshal(raw, &existing); err == nil {
				ok = true
			}
		}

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
		} else if withinWindow && existing.LockedUntil > nowMs {
			lockedUntil = existing.LockedUntil
		}
		expiresAt := windowStart + windowMs
		if lockedUntil > expiresAt {
			expiresAt = lockedUntil
		}

		return loginRateRecord{
			Count:       nextCount,
			WindowStart: windowStart,
			LockedUntil: lockedUntil,
			ExpiresAt:   expiresAt,
		}, &expiresAt, true, nil
	})
}

// ClearLoginRateLimit removes the rate-limit record on successful login.
func (s *Service) ClearLoginRateLimit(ctx context.Context, r *http.Request) {
	if s.cacheRepo == nil {
		return
	}
	_ = s.cacheRepo.Delete(ctx, buildLoginRateKey(r))
}
