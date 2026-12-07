package api

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
	"github.com/wkwbk/MiHub/internal/logging"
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

const maxCapturedErrBodyBytes = 512

type statusResponseWriter struct {
	http.ResponseWriter
	status  int
	errBody bytes.Buffer
}

func (w *statusResponseWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusResponseWriter) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	if w.status >= http.StatusBadRequest && len(p) > 0 && w.errBody.Len() < maxCapturedErrBodyBytes {
		remain := maxCapturedErrBodyBytes - w.errBody.Len()
		if len(p) <= remain {
			w.errBody.Write(p)
		} else {
			w.errBody.Write(p[:remain])
		}
	}
	return w.ResponseWriter.Write(p)
}

func (w *statusResponseWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (w *statusResponseWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

func (w *statusResponseWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return http.NewResponseController(w.ResponseWriter).Hijack()
}

func resolveOrGenerateReqID(r *http.Request) string {
	raw := strings.TrimSpace(r.Header.Get("X-Request-Id"))
	if len(raw) > 0 && len(raw) <= 64 {
		valid := true
		for i := 0; i < len(raw); i++ {
			c := raw[i]
			if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' || c == '.') {
				valid = false
				break
			}
		}
		if valid {
			return raw
		}
	}
	return logging.NewReqID()
}

func extractErrorReason(contentType string, body []byte) string {
	trimmed := strings.TrimSpace(string(body))
	if trimmed == "" {
		return ""
	}
	lowerCT := strings.ToLower(contentType)
	if strings.Contains(lowerCT, "text/html") || strings.HasPrefix(strings.ToLower(trimmed), "<!doctype") || strings.HasPrefix(strings.ToLower(trimmed), "<html") {
		return ""
	}
	var obj map[string]any
	if json.Unmarshal([]byte(trimmed), &obj) == nil && obj != nil {
		for _, key := range []string{"error", "message", "code"} {
			if s, ok := obj[key].(string); ok && strings.TrimSpace(s) != "" {
				return logging.ScrubText(strings.TrimSpace(s), false, 240)
			}
		}
	}
	firstLine := strings.SplitN(trimmed, "\n", 2)[0]
	return logging.ScrubText(strings.TrimSpace(firstLine), false, 240)
}

// RequestLogMiddleware logs failed (>=400) or slow (>=2s) HTTP requests without leaking query params or tokens.
func RequestLogMiddleware(logger *log.Logger, next http.Handler) http.Handler {
	return requestLogMiddlewareWithManager(nil, logger, next)
}

func requestLogMiddlewareWithManager(logMgr *logging.Manager, logger *log.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reqID := resolveOrGenerateReqID(r)
		w.Header().Set("X-Request-Id", reqID)
		ctx := logging.WithReqID(r.Context(), reqID)
		if logMgr != nil {
			ctx = logging.WithManager(ctx, logMgr)
		}
		reqWithCtx := r.WithContext(ctx)

		if logMgr == nil && logger == nil {
			next.ServeHTTP(w, reqWithCtx)
			return
		}

		start := time.Now()
		srw := &statusResponseWriter{ResponseWriter: w}
		next.ServeHTTP(srw, reqWithCtx)
		status := srw.status
		if status == 0 {
			status = http.StatusOK
		}
		dur := time.Since(start)
		isLongLived := r.URL.Path == "/api/system/logs/stream" ||
			r.URL.Path == "/api/agent/events" ||
			r.URL.Path == "/api/v1/worker/ws" ||
			strings.EqualFold(strings.TrimSpace(r.Header.Get("Upgrade")), "websocket")

		if logMgr != nil {
			httpLog := logMgr.Module("http")
			ip := auth.ClientIP(reqWithCtx)
			reason := ""
			if status >= http.StatusBadRequest {
				reason = extractErrorReason(srw.Header().Get("Content-Type"), srw.errBody.Bytes())
			}

			switch {
			case status >= http.StatusInternalServerError:
				attrs := []any{"method", r.Method, "path", r.URL.Path, "status", status, "duration_ms", dur.Milliseconds(), "ip", ip}
				if reason != "" {
					attrs = append(attrs, "reason", reason)
				}
				httpLog.ErrorContext(ctx, "http request failed", attrs...)
			case status >= http.StatusBadRequest:
				attrs := []any{"method", r.Method, "path", r.URL.Path, "status", status, "duration_ms", dur.Milliseconds(), "ip", ip}
				if reason != "" {
					attrs = append(attrs, "reason", reason)
				}
				if status == http.StatusForbidden {
					if orig := strings.TrimSpace(r.Header.Get("Origin")); orig != "" {
						attrs = append(attrs, "origin", orig)
					}
					if r.Host != "" {
						attrs = append(attrs, "host", r.Host)
					}
				}
				httpLog.WarnContext(ctx, "http request rejected", attrs...)
			case !isLongLived && dur >= 2*time.Second:
				httpLog.WarnContext(ctx, "slow http request", "method", r.Method, "path", r.URL.Path, "status", status, "duration_ms", dur.Milliseconds(), "ip", ip, "slow", true)
			case logMgr.LogHTTPAll():
				httpLog.InfoContext(ctx, "http request", "method", r.Method, "path", r.URL.Path, "status", status, "duration_ms", dur.Milliseconds(), "ip", ip)
			case logMgr.DebugEnabled():
				httpLog.DebugContext(ctx, "http request", "method", r.Method, "path", r.URL.Path, "status", status, "duration_ms", dur.Milliseconds(), "ip", ip)
			}
			return
		}

		if status >= 400 || (!isLongLived && dur >= 2*time.Second) {
			logger.Printf("[http] method=%s path=%s status=%d duration_ms=%d req_id=%s", r.Method, r.URL.Path, status, dur.Milliseconds(), reqID)
		}
	})
}

// RecoverMiddleware catches panics and returns a 500 JSON error.
func RecoverMiddleware(logger *log.Logger, next http.Handler) http.Handler {
	return recoverMiddlewareWithManager(nil, logger, next)
}

func recoverMiddlewareWithManager(logMgr *logging.Manager, logger *log.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				stack := string(debug.Stack())
				if logMgr != nil {
					logMgr.Module("panic").ErrorContext(r.Context(), "panic recovered", "method", r.Method, "path", r.URL.Path, "panic", fmt.Sprint(rec), "stack", stack)
				} else if logger != nil {
					logger.Printf("[panic] %v\n%s", rec, stack)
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
			"default-src 'self'; base-uri 'self'; form-action 'self'; frame-ancestors 'none'; frame-src 'self' https: http:; img-src 'self' data: blob: https: http:; script-src 'self' 'unsafe-inline' https://challenges.cloudflare.com https://static.cloudflareinsights.com; style-src 'self' 'unsafe-inline' https://fonts.googleapis.com; font-src 'self' https://fonts.gstatic.com; connect-src 'self' https: http:; worker-src 'self' blob:;",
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
				if mgr := logging.ManagerFromContext(r.Context()); mgr != nil {
					mgr.Module("cors").WarnContext(
						r.Context(),
						"cors preflight rejected",
						"reason", "origin_not_allowed",
						"method", r.Method,
						"path", r.URL.Path,
						"ip", auth.ClientIP(r),
						"host", r.Host,
						"origin", origin,
						"allowed_origins", strings.Join(origins, ","),
					)
				}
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
			if mgr := logging.ManagerFromContext(r.Context()); mgr != nil {
				mgr.Module("csrf").WarnContext(
					r.Context(),
					"csrf check rejected",
					"reason", "origin_required",
					"method", r.Method,
					"path", p,
					"ip", auth.ClientIP(r),
					"host", r.Host,
					"has_cookie", cookie != "",
					"has_auth_header", authorization != "",
				)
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
				if mgr := logging.ManagerFromContext(r.Context()); mgr != nil {
					mgr.Module("csrf").WarnContext(
						r.Context(),
						"csrf check rejected",
						"reason", "invalid_referer",
						"method", r.Method,
						"path", p,
						"ip", auth.ClientIP(r),
						"host", r.Host,
						"referer", referer,
					)
				}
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
		if mgr := logging.ManagerFromContext(r.Context()); mgr != nil {
			mgr.Module("csrf").WarnContext(
				r.Context(),
				"csrf check rejected",
				"reason", "origin_not_allowed",
				"method", r.Method,
				"path", p,
				"ip", auth.ClientIP(r),
				"host", r.Host,
				"origin", origin,
				"referer", referer,
				"source_origin", sourceOrigin,
				"req_origin", reqOrigin,
				"allowed_origins", strings.Join(allowed, ","),
				"trusted_proxy", auth.IsTrustedProxyRequest(r),
				"has_xf_proto", strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")) != "",
			)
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
			if mgr := logging.ManagerFromContext(r.Context()); mgr != nil {
				mgr.Module("auth").WarnContext(
					r.Context(),
					"admin authentication required",
					"reason", "unauthorized",
					"method", r.Method,
					"path", r.URL.Path,
					"ip", auth.ClientIP(r),
				)
			}
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "Unauthorized"})
			return
		}
		ctx := context.WithValue(r.Context(), authContextKey{}, res)
		next(w, r.WithContext(ctx))
	}
}
