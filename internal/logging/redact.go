package logging

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

const redactedMask = "[REDACTED]"

var (
	bearerTokenPattern = regexp.MustCompile(`(?i)\bBearer\s+[A-Za-z0-9._~+/=-]+`)
	querySecretPattern = regexp.MustCompile(`(?i)\b(token|password|passwd|secret|apikey|api_key|access_token|refresh_token|callback_token)=([^&\s"']+)`)
	urlUserInfoPattern = regexp.MustCompile(`(://)([^/\s:@]+):([^/\s@]+)@`)
)

var allowedNonSecretKeys = map[string]struct{}{
	"has_token":       {},
	"token_count":     {},
	"token_type":      {},
	"csrf_reason":     {},
	"auth_mode":       {},
	"auth_method":     {},
	"has_cookie":      {},
	"has_auth_header": {},
}

var sensitiveKeyTokens = []string{
	"password",
	"passwd",
	"secret",
	"token",
	"cookie",
	"authorization",
	"api_key",
	"apikey",
	"private_key",
	"privatekey",
	"key_pem",
	"passphrase",
	"credential",
	"session",
}

// IsSensitiveKey reports whether an attribute key represents secret material that must be redacted.
func IsSensitiveKey(key string) bool {
	lower := strings.ToLower(strings.TrimSpace(key))
	if lower == "" {
		return false
	}
	if _, allowed := allowedNonSecretKeys[lower]; allowed {
		return false
	}
	for _, tok := range sensitiveKeyTokens {
		if strings.Contains(lower, tok) {
			return true
		}
	}
	return false
}

// ScrubText redacts inline Bearer tokens and secret query/key-value pairs, strips control newlines
// unless allowNewlines is true, and clamps length to maxRunes.
func ScrubText(s string, allowNewlines bool, maxRunes int) string {
	if s == "" {
		return ""
	}
	out := bearerTokenPattern.ReplaceAllString(s, "Bearer "+redactedMask)
	out = querySecretPattern.ReplaceAllString(out, "$1="+redactedMask)
	out = urlUserInfoPattern.ReplaceAllString(out, "${1}${2}:"+redactedMask+"@")
	if !allowNewlines {
		out = strings.ReplaceAll(out, "\r", " ")
		out = strings.ReplaceAll(out, "\n", " ")
	} else {
		out = strings.ReplaceAll(out, "\r\n", "\n")
		out = strings.ReplaceAll(out, "\r", "\n")
	}
	if maxRunes > 0 && len(out) > maxRunes {
		if utf8.RuneCountInString(out) > maxRunes {
			runes := []rune(out)
			out = string(runes[:maxRunes]) + "...[truncated]"
		}
	}
	return out
}

// SanitizeValue recursively redacts sensitive keys and sanitizes string values for safe logging.
func SanitizeValue(key string, val any) any {
	if IsSensitiveKey(key) {
		return redactedMask
	}
	if val == nil {
		return nil
	}
	switch v := val.(type) {
	case string:
		isStack := strings.EqualFold(strings.TrimSpace(key), "stack")
		maxRunes := 1000
		if isStack {
			maxRunes = 4000
		}
		return ScrubText(v, isStack, maxRunes)
	case []byte:
		return ScrubText(string(v), false, 1000)
	case error:
		return ScrubText(v.Error(), false, 1000)
	case map[string]any:
		cloned := make(map[string]any, len(v))
		for k, item := range v {
			cloned[k] = SanitizeValue(k, item)
		}
		return cloned
	case []any:
		cloned := make([]any, len(v))
		for i, item := range v {
			cloned[i] = SanitizeValue(key, item)
		}
		return cloned
	case []string:
		cloned := make([]string, len(v))
		for i, item := range v {
			cloned[i] = ScrubText(item, false, 1000)
		}
		return cloned
	case fmt.Stringer:
		return ScrubText(v.String(), false, 1000)
	default:
		return val
	}
}
