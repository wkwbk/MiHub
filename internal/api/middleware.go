package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/auth"
	"github.com/wkwbk/MiHub/internal/webui"
)

const (
	maxAuthBodyBytes = 16 * 1024
)

type bodyTooLargeError struct{}

func (bodyTooLargeError) Error() string { return "Request body too large" }

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{"error": msg})
}

func readJSONWithLimit(w http.ResponseWriter, r *http.Request, maxBytes int64) (map[string]any, error) {
	reader := http.MaxBytesReader(w, r.Body, maxBytes)
	defer reader.Close()
	raw, err := io.ReadAll(reader)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return nil, bodyTooLargeError{}
		}
		return nil, err
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return map[string]any{}, nil
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	if out == nil {
		out = map[string]any{}
	}
	return out, nil
}

func requestScheme(r *http.Request) string {
	if r.TLS != nil || (auth.IsTrustedProxyRequest(r) && strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https")) {
		return "https"
	}
	return "http"
}

func requestOrigin(r *http.Request) string {
	host := strings.TrimSpace(r.Host)
	if auth.IsTrustedProxyRequest(r) {
		if xfHost := strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Host"), ",")[0]); xfHost != "" {
			host = xfHost
		}
	}
	if host == "" {
		return ""
	}
	return requestScheme(r) + "://" + host
}

func resolvePublicOrRequestOrigin(r *http.Request, publicURL string) string {
	if trimmed := strings.TrimRight(strings.TrimSpace(publicURL), "/"); trimmed != "" {
		return trimmed
	}
	if r == nil {
		return ""
	}
	return requestOrigin(r)
}

func isLoopbackHostname(hostport string) bool {
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	}
	return strings.EqualFold(host, "localhost") || host == "127.0.0.1"
}

func allowedOriginsForRequest(r *http.Request, configured []string, allowDevOrigins bool) []string {
	if len(configured) > 0 {
		out := append([]string(nil), configured...)
		if allowDevOrigins && isLoopbackHostname(r.Host) {
			out = append(out, "http://localhost:5173", "http://127.0.0.1:5173")
		}
		return out
	}
	orig := requestOrigin(r)
	out := make([]string, 0, 3)
	if orig != "" {
		out = append(out, orig)
	}
	if allowDevOrigins && isLoopbackHostname(r.Host) {
		out = append(out, "http://localhost:5173", "http://127.0.0.1:5173")
	}
	return out
}

type statusResponseWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusResponseWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusResponseWriter) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(p)
}

func (w *statusResponseWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

// RequestLogMiddleware logs failed (>=400) or slow (>=2s) HTTP requests without leaking query params or tokens.
func RequestLogMiddleware(logger *log.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if logger == nil {
			next.ServeHTTP(w, r)
			return
		}
		start := time.Now()
		srw := &statusResponseWriter{ResponseWriter: w}
		next.ServeHTTP(srw, r)
		status := srw.status
		if status == 0 {
			status = http.StatusOK
		}
		dur := time.Since(start)
		if status >= 400 || dur >= 2*time.Second {
			logger.Printf("[http] method=%s path=%s status=%d duration_ms=%d", r.Method, r.URL.Path, status, dur.Milliseconds())
		}
	})
}

// RecoverMiddleware catches panics and returns a 500 JSON error.
func RecoverMiddleware(logger *log.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				if logger != nil {
					logger.Printf("[panic] %v\n%s", rec, debug.Stack())
				}
				writeJSON(w, http.StatusInternalServerError, map[string]any{
					"error":   "Internal Server Error",
					"message": "unexpected server panic",
				})
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// SecurityHeadersMiddleware applies MiHub's standard security headers on every response.
func SecurityHeadersMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("X-XSS-Protection", "1; mode=block")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		h.Set(
			"Content-Security-Policy",
			"default-src 'self'; base-uri 'self'; form-action 'self'; frame-ancestors 'none'; frame-src 'self' https: http:; img-src 'self' data: blob: https: http:; script-src 'self' 'unsafe-inline' https://challenges.cloudflare.com; style-src 'self' 'unsafe-inline' https://fonts.googleapis.com; font-src 'self' https://fonts.gstatic.com; connect-src 'self' https: http:; worker-src 'self' blob:;",
		)
		next.ServeHTTP(w, r)
	})
}

var corsAllowedHeaders = "Content-Type, Authorization, X-Requested-With, X-MiHub-Path, X-MiHub-Save-Scope"
var corsAllowedMethods = "GET, POST, PUT, PATCH, DELETE, OPTIONS"

// CORSMiddlewareWithDev enforces origin checks, permitting :5173 loopback origins only when allowDevOrigins is true.
func CORSMiddlewareWithDev(configuredOrigins []string, allowDevOrigins bool, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origins := allowedOriginsForRequest(r, configuredOrigins, allowDevOrigins)
		origin := r.Header.Get("Origin")
		allowAll := slices.Contains(origins, "*")
		exactAllowed := origin != "" && slices.Contains(origins, origin)
		isAllowed := allowAll || exactAllowed

		if allowAll {
			w.Header().Set("Access-Control-Allow-Origin", "*")
		} else if exactAllowed {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Add("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Credentials", "true")
		}

		if r.Method == http.MethodOptions {
			if origin != "" && !isAllowed {
				http.Error(w, "Origin Not Allowed", http.StatusForbidden)
				return
			}
			w.Header().Set("Access-Control-Allow-Methods", corsAllowedMethods)
			w.Header().Set("Access-Control-Allow-Headers", corsAllowedHeaders)
			w.Header().Set("Access-Control-Max-Age", "86400")
			w.WriteHeader(http.StatusNoContent)
			return
		}

		w.Header().Set("Access-Control-Expose-Headers", corsAllowedHeaders)
		next.ServeHTTP(w, r)
	})
}

// CSRFMiddlewareWithDev enforces same-origin checks on state-mutating requests using Cookie auth.
func CSRFMiddlewareWithDev(configuredOrigins []string, allowDevOrigins bool, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		default:
			next.ServeHTTP(w, r)
			return
		}

		// Token-authenticated APIs and webhooks bypass browser CSRF origin checks.
		p := r.URL.Path
		if strings.HasPrefix(p, "/api/ext/v1") ||
			strings.HasPrefix(p, "/api/v1/") ||
			p == "/api/telegram/webhook" ||
			strings.HasPrefix(p, "/cron/") {
			next.ServeHTTP(w, r)
			return
		}

		origin := strings.TrimSpace(r.Header.Get("Origin"))
		referer := strings.TrimSpace(r.Header.Get("Referer"))
		authorization := strings.TrimSpace(r.Header.Get("Authorization"))
		cookie := strings.TrimSpace(r.Header.Get("Cookie"))

		if origin == "" && referer == "" {
			if authorization != "" || cookie == "" {
				next.ServeHTTP(w, r)
				return
			}
			http.Error(w, "Origin Required", http.StatusForbidden)
			return
		}

		reqOrigin := requestOrigin(r)
		allowed := allowedOriginsForRequest(r, configuredOrigins, allowDevOrigins)

		sourceOrigin := origin
		if sourceOrigin == "" && referer != "" {
			parsed, err := url.Parse(referer)
			if err != nil || parsed.Scheme == "" || parsed.Host == "" {
				http.Error(w, "Origin Not Allowed", http.StatusForbidden)
				return
			}
			sourceOrigin = parsed.Scheme + "://" + parsed.Host
		}

		sameHostHTTPS := r.TLS == nil && strings.TrimSpace(r.Host) != "" && sourceOrigin == "https://"+strings.TrimSpace(r.Host)
		if (reqOrigin != "" && sourceOrigin == reqOrigin) || sameHostHTTPS || slices.Contains(allowed, sourceOrigin) {
			next.ServeHTTP(w, r)
			return
		}
		http.Error(w, "Origin Not Allowed", http.StatusForbidden)
	})
}

// SessionRenewalMiddleware transparently refreshes auth_session cookies older than 7 days.
func SessionRenewalMiddleware(authSvc *auth.Service, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodOptions ||
			r.URL.Path == "/_desktop/bootstrap" ||
			r.URL.Path == "/api/login" ||
			r.URL.Path == "/api/logout" ||
			r.URL.Path == "/api/auth/password" ||
			strings.HasPrefix(r.URL.Path, "/api/v1/") ||
			webui.IsPublicStaticAssetRequest(r.Method, r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}

		res := authSvc.AuthenticateRequest(r.Context(), r)
		if res.Authenticated && res.Method == "cookie" && res.ShouldRenew {
			if key, err := authSvc.SessionSigningKey(r.Context()); err == nil {
				if tok, signErr := auth.CreateSignedToken(key, strconv.FormatInt(time.Now().UnixMilli(), 10)); signErr == nil {
					http.SetCookie(w, auth.BuildSessionCookie(tok, auth.IsSecureRequest(r)))
				}
			}
		}
		ctx := context.WithValue(r.Context(), authContextKey{}, res)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

type authContextKey struct{}

func authenticateRequestCached(authSvc *auth.Service, r *http.Request) auth.AuthResult {
	if res, ok := r.Context().Value(authContextKey{}).(auth.AuthResult); ok {
		return res
	}
	return authSvc.AuthenticateRequest(r.Context(), r)
}

// RequireAdmin verifies admin authentication (Cookie or Desktop Bearer token) before invoking next.
func RequireAdmin(authSvc *auth.Service, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		res := authenticateRequestCached(authSvc, r)
		if !res.Authenticated {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "Unauthorized"})
			return
		}
		ctx := context.WithValue(r.Context(), authContextKey{}, res)
		next(w, r.WithContext(ctx))
	}
}
