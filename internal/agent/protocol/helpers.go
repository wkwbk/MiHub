package protocol

import (
	"fmt"
	"strconv"
	"strings"
)

// IsSingboxProtocol reports whether an inbound protocol is handled by sing-box by default.
func IsSingboxProtocol(proto string) bool {
	switch strings.ToLower(strings.TrimSpace(proto)) {
	case "hysteria2", "tuic", "anytls", "naive", "shadowtls", "snell", "direct", "tailscale":
		return true
	default:
		return false
	}
}

// InboundActive reports whether an inbound itself is enabled, unexpired, and within quota.
func InboundActive(ib InboundSpec, nowMs int64) bool {
	if !ib.Enabled {
		return false
	}
	if ib.ExpiryTime > 0 && ib.ExpiryTime <= nowMs {
		return false
	}
	if ib.TotalGB > 0 && (ib.Up+ib.Down) >= ib.TotalGB {
		return false
	}
	return true
}

// ValidatePortHopping normalizes comma-separated UDP port ranges such as "20000-30000,40000-45000".
func ValidatePortHopping(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	parts := strings.Split(trimmed, ",")
	if len(parts) > 8 {
		return "", fmt.Errorf("端口跳跃最多支持 8 个范围段")
	}
	normalized := make([]string, 0, len(parts))
	for _, part := range parts {
		item := strings.TrimSpace(part)
		if item == "" {
			continue
		}
		bounds := strings.Split(item, "-")
		if len(bounds) != 2 {
			return "", fmt.Errorf("端口跳跃格式无效 %q（应为 start-end，如 20000-30000）", item)
		}
		start, err1 := strconv.Atoi(strings.TrimSpace(bounds[0]))
		end, err2 := strconv.Atoi(strings.TrimSpace(bounds[1]))
		if err1 != nil || err2 != nil || start < 1 || end > 65535 || start >= end {
			return "", fmt.Errorf("端口跳跃范围无效 %q（需满足 1 <= start < end <= 65535）", item)
		}
		normalized = append(normalized, fmt.Sprintf("%d-%d", start, end))
	}
	return strings.Join(normalized, ","), nil
}

// DeepMergeMap recursively merges keys from src into dst, overriding non-map values.
func DeepMergeMap(dst, src map[string]any) {
	if dst == nil || len(src) == 0 {
		return
	}
	for k, v := range src {
		if srcChild, ok := v.(map[string]any); ok {
			if dstChild, ok := dst[k].(map[string]any); ok {
				DeepMergeMap(dstChild, srcChild)
				continue
			}
		}
		dst[k] = v
	}
}

// MapStr returns a trimmed string value from m[key], or "" if missing or non-string.
func MapStr(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	if s, ok := m[key].(string); ok {
		return strings.TrimSpace(s)
	}
	return ""
}

// MapInt extracts an integer value from int, int64, float64, or numeric string fields in m[key].
func MapInt(m map[string]any, key string) int {
	if m == nil {
		return 0
	}
	switch v := m[key].(type) {
	case int:
		return v
	case int64:
		return int(v)
	case float64:
		return int(v)
	case string:
		n, _ := strconv.Atoi(strings.TrimSpace(v))
		return n
	default:
		return 0
	}
}

// MapStrSlice extracts a slice of non-empty trimmed strings from []string or []any fields.
func MapStrSlice(m map[string]any, key string) []string {
	if m == nil {
		return nil
	}
	switch list := m[key].(type) {
	case []string:
		return list
	case []any:
		out := make([]string, 0, len(list))
		for _, v := range list {
			if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
				out = append(out, strings.TrimSpace(s))
			}
		}
		return out
	default:
		return nil
	}
}

// MapIntSlice extracts a slice of integers from []int or []any (int, int64, float64) fields.
func MapIntSlice(m map[string]any, key string) []int {
	if m == nil {
		return nil
	}
	switch list := m[key].(type) {
	case []int:
		return list
	case []any:
		out := make([]int, 0, len(list))
		for _, v := range list {
			switch n := v.(type) {
			case float64:
				out = append(out, int(n))
			case int:
				out = append(out, n)
			case int64:
				out = append(out, int(n))
			}
		}
		return out
	default:
		return nil
	}
}

// MapSliceFirst returns the first map[string]any item from a []map[string]any or []any field.
func MapSliceFirst(m map[string]any, key string) map[string]any {
	if m == nil {
		return nil
	}
	raw, ok := m[key]
	if !ok || raw == nil {
		return nil
	}
	switch list := raw.(type) {
	case []map[string]any:
		if len(list) > 0 {
			return list[0]
		}
	case []any:
		if len(list) > 0 {
			if item, ok := list[0].(map[string]any); ok {
				return item
			}
		}
	}
	return nil
}
