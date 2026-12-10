package httpx

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	MaxSmallBodyBytes  int64 = 128 * 1024
	MaxNormalBodyBytes int64 = 1024 * 1024
	MaxLargeBodyBytes  int64 = 5 * 1024 * 1024
)

// ErrBodyTooLarge indicates a request JSON payload exceeded the configured byte limit.
var ErrBodyTooLarge = errors.New("Request body too large")

// WriteJSON encodes payload as UTF-8 JSON with the given HTTP status code.
func WriteJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

// WriteError writes a minimal {"error": msg} JSON response.
func WriteError(w http.ResponseWriter, status int, msg string) {
	WriteJSON(w, status, map[string]any{"error": msg})
}

// WriteFailMessage writes a unified {"success": false, "message": msg, "error": msg} JSON response.
func WriteFailMessage(w http.ResponseWriter, status int, msg string) {
	WriteJSON(w, status, map[string]any{
		"success": false,
		"message": msg,
		"error":   msg,
	})
}

// WriteFailError writes a unified {"success": false, "error": msg, "message": msg} JSON response.
func WriteFailError(w http.ResponseWriter, status int, msg string) {
	WriteFailMessage(w, status, msg)
}

// WriteStandardError writes a standard {"success": false, "error": msg, "message": msg, "code": code, "details": nil} response.
func WriteStandardError(w http.ResponseWriter, status int, msg, code string) {
	if code == "" {
		code = "INTERNAL_ERROR"
	}
	WriteJSON(w, status, map[string]any{
		"success": false,
		"error":   msg,
		"message": msg,
		"code":    code,
		"details": nil,
	})
}

// WriteBodyReadFail maps JSON body read/decode failures to 413 (when ErrBodyTooLarge) or 400.
func WriteBodyReadFail(w http.ResponseWriter, err error, badMsg string) {
	if errors.Is(err, ErrBodyTooLarge) {
		WriteJSON(w, http.StatusRequestEntityTooLarge, map[string]any{
			"success": false,
			"message": err.Error(),
			"error":   err.Error(),
		})
		return
	}
	if badMsg == "" {
		badMsg = "请求数据格式错误"
	}
	WriteJSON(w, http.StatusBadRequest, map[string]any{
		"success": false,
		"message": badMsg,
		"error":   badMsg,
	})
}

// ReadJSONWithLimit reads and decodes a JSON object request body up to maxBytes, returning an empty map for empty/null bodies.
func ReadJSONWithLimit(w http.ResponseWriter, r *http.Request, maxBytes int64) (map[string]any, error) {
	reader := http.MaxBytesReader(w, r.Body, maxBytes)
	defer reader.Close()
	raw, err := io.ReadAll(reader)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return nil, ErrBodyTooLarge
		}
		return nil, err
	}
	if len(bytes.TrimSpace(raw)) == 0 {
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

// ReadJSONAnyWithLimit reads and decodes any JSON value up to maxBytes, returning an empty map for empty bodies.
func ReadJSONAnyWithLimit(w http.ResponseWriter, r *http.Request, maxBytes int64) (any, error) {
	reader := http.MaxBytesReader(w, r.Body, maxBytes)
	defer reader.Close()
	raw, err := io.ReadAll(reader)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return nil, fmt.Errorf("Request JSON body too large (max %d bytes): %w", maxBytes, ErrBodyTooLarge)
		}
		return nil, err
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return map[string]any{}, nil
	}
	var out any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// NowISO returns the current UTC timestamp in ISO-8601 millisecond format.
func NowISO() string {
	return time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
}

// RandomUUID generates a random RFC 4122 UUID v4 string.
func RandomUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// StrVal returns the string value for key in m, or "" if missing or not a string.
func StrVal(m map[string]any, key string) string {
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

// TrimmedStr returns the trimmed string value for key in m.
func TrimmedStr(m map[string]any, key string) string {
	return strings.TrimSpace(StrVal(m, key))
}

// CloneMap returns a shallow copy of src (or an empty map if src is nil).
func CloneMap(src map[string]any) map[string]any {
	if src == nil {
		return map[string]any{}
	}
	cp := make(map[string]any, len(src))
	for k, v := range src {
		cp[k] = v
	}
	return cp
}

// ParseOptionalBoolStr parses common boolean strings ("1/true/yes/on" vs "0/false/no/off").
func ParseOptionalBoolStr(s string) (bool, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "1", "true", "yes", "on":
		return true, true
	case "0", "false", "no", "off":
		return false, true
	default:
		return false, false
	}
}

// ToBoolFlag converts bool or boolean-like string values to bool (default false).
func ToBoolFlag(v any) bool {
	if b, ok := v.(bool); ok {
		return b
	}
	if s, ok := v.(string); ok {
		if b, ok := ParseOptionalBoolStr(s); ok {
			return b
		}
	}
	return false
}

// ParseBoolOrDefault resolves key in m as bool/boolean-string, falling back when absent or invalid.
func ParseBoolOrDefault(m map[string]any, key string, fallback bool) bool {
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
		if b, ok := ParseOptionalBoolStr(s); ok {
			return b
		}
	}
	return fallback
}

// ToStringSlice converts []string or []any string elements into a slice of trimmed non-empty strings.
func ToStringSlice(v any) []string {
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

// DedupStringSlice removes empty and duplicate strings while preserving order.
func DedupStringSlice(items []string, trim bool) []string {
	seen := make(map[string]struct{}, len(items))
	out := make([]string, 0, len(items))
	for _, item := range items {
		if trim {
			item = strings.TrimSpace(item)
		}
		if item == "" {
			continue
		}
		if _, dup := seen[item]; dup {
			continue
		}
		seen[item] = struct{}{}
		out = append(out, item)
	}
	return out
}

// MaskSecret redacts a secret string while optionally preserving head/tail rune counts.
func MaskSecret(secret string, head, tail int, mask string) string {
	trimmed := strings.TrimSpace(secret)
	if trimmed == "" {
		return ""
	}
	if mask == "" {
		mask = "****"
	}
	runes := []rune(trimmed)
	n := len(runes)
	if head < 0 {
		head = 0
	}
	if tail < 0 {
		tail = 0
	}
	if n < head+tail+2 {
		return mask
	}
	return string(runes[:head]) + mask + string(runes[n-tail:])
}
