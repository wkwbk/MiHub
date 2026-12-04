package telegram

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/auth"
	"github.com/wkwbk/MiHub/internal/core"
	"github.com/wkwbk/MiHub/internal/repo"
)

const maxSmallBodyBytes = 128 * 1024

type bodyTooLargeError struct{}

func (bodyTooLargeError) Error() string { return "Request body too large" }

func nowISO() string {
	return time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
}

func randomUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func strVal(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	v, ok := m[key]
	if !ok || v == nil {
		return ""
	}
	s, ok := v.(string)
	if !ok {
		return ""
	}
	return s
}

func trimmedStr(m map[string]any, key string) string {
	return strings.TrimSpace(strVal(m, key))
}

func parseOptionalBoolStr(s string) (bool, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "1", "true", "yes", "on":
		return true, true
	case "0", "false", "no", "off":
		return false, true
	default:
		return false, false
	}
}

func toBoolFlag(v any) bool {
	if b, ok := v.(bool); ok {
		return b
	}
	if s, ok := v.(string); ok {
		if b, ok := parseOptionalBoolStr(s); ok {
			return b
		}
	}
	return false
}

func parseBoolOrDefault(m map[string]any, key string, fallback bool) bool {
	if m == nil {
		return fallback
	}
	v, exists := m[key]
	if !exists || v == nil {
		return fallback
	}
	if b, ok := v.(bool); ok {
		return b
	}
	if s, ok := v.(string); ok {
		if b, ok := parseOptionalBoolStr(s); ok {
			return b
		}
	}
	return fallback
}

func toStringSlice(v any) []string {
	switch arr := v.(type) {
	case []string:
		out := make([]string, 0, len(arr))
		for _, s := range arr {
			if t := strings.TrimSpace(s); t != "" {
				out = append(out, t)
			}
		}
		return out
	case []any:
		out := make([]string, 0, len(arr))
		for _, el := range arr {
			if s, ok := el.(string); ok {
				if t := strings.TrimSpace(s); t != "" {
					out = append(out, t)
				}
			}
		}
		return out
	default:
		return nil
	}
}

// AnyIDToString normalizes string or numeric Telegram chat/user IDs into a trimmed string.
func AnyIDToString(v any) string {
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case float64:
		return fmt.Sprintf("%.0f", x)
	case int64:
		return fmt.Sprintf("%d", x)
	case int:
		return fmt.Sprintf("%d", x)
	case json.Number:
		return strings.TrimSpace(x.String())
	default:
		return ""
	}
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeStandardError(w http.ResponseWriter, status int, msg string, code string) {
	if code == "" {
		code = "INTERNAL_ERROR"
	}
	writeJSON(w, status, map[string]any{
		"success": false,
		"error":   msg,
		"code":    code,
		"details": nil,
	})
}

func writeBodyReadFail(w http.ResponseWriter, err error, badMsg string) {
	if errors.Is(err, bodyTooLargeError{}) {
		writeJSON(w, http.StatusRequestEntityTooLarge, map[string]any{
			"success": false,
			"message": err.Error(),
			"error":   err.Error(),
		})
		return
	}
	if badMsg == "" {
		badMsg = "请求数据格式错误"
	}
	writeJSON(w, http.StatusBadRequest, map[string]any{
		"success": false,
		"message": badMsg,
		"error":   badMsg,
	})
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
	if h, _, err := net.SplitHostPort(host); err == nil && h == "" {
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

func invalidateNodeCaches(ctx context.Context, cache *repo.CacheRepo, data *repo.DataRepo, excludeSubIDs ...string) {
	if cache == nil {
		return
	}
	excluded := make(map[string]struct{}, len(excludeSubIDs))
	for _, id := range excludeSubIDs {
		if t := strings.TrimSpace(id); t != "" {
			excluded[t] = struct{}{}
		}
	}
	preserve := make(map[string]struct{})
	if data != nil {
		if subs, err := data.ListRemoteSubscriptions(ctx); err == nil {
			for _, sub := range subs {
				enc, _ := sub["enableNodeCache"].(bool)
				if !enc {
					continue
				}
				id := trimmedStr(sub, "id")
				if id == "" {
					continue
				}
				if _, skip := excluded[id]; skip {
					continue
				}
				preserve[repo.BuildSubscriptionNodeCacheKey(id)] = struct{}{}
			}
		}
	}
	_, _ = cache.DeleteNodeCaches(ctx, preserve)
	_, _ = cache.DeleteByPrefix(ctx, "sub_fetch_guard:")
	_, _ = cache.DeleteByPrefix(ctx, "sub_resp_cache:")
	_, _ = cache.DeleteByPrefix(ctx, "public_preview_")
}

func tgMaxSortIndex(items []map[string]any) float64 {
	var maxVal float64
	for _, it := range items {
		if v, ok := repo.ToFloat64(it["sortIndex"]); ok && v > maxVal {
			maxVal = v
		}
	}
	return maxVal
}

func tgNodeDisplayName(nodeURI string) string {
	info := core.ParseNodeInfo(nodeURI)
	if strings.TrimSpace(info.Name) != "" {
		return strings.TrimSpace(info.Name)
	}
	if idx := strings.LastIndex(nodeURI, "#"); idx >= 0 && idx+1 < len(nodeURI) {
		return strings.TrimSpace(nodeURI[idx+1:])
	}
	return ""
}
