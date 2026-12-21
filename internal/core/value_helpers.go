package core

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

var (
	trailingSlash = regexp.MustCompile(`/\d+$`)
	wgCidrRe      = regexp.MustCompile(`^\[?([^\]]+)\]?(/\d+)$`)
)

// CollectRawWireguardAddresses extracts unique non-empty CIDR or bare addresses from strings/slices.
func CollectRawWireguardAddresses(inputs ...any) []string {
	var result []string
	seen := make(map[string]bool)
	push := func(raw string) {
		tok := strings.TrimSpace(raw)
		if tok == "" || seen[tok] {
			return
		}
		seen[tok] = true
		result = append(result, tok)
	}
	var walk func(any)
	walk = func(v any) {
		switch tv := v.(type) {
		case []string:
			for _, item := range tv {
				walk(item)
			}
		case []any:
			for _, item := range tv {
				walk(item)
			}
		case string:
			for _, part := range strings.Split(tv, ",") {
				push(part)
			}
		}
	}
	for _, in := range inputs {
		walk(in)
	}
	return result
}

// ResolveNodeIRWireguardAddresses resolves WireGuard addresses from protocolParams.
func ResolveNodeIRWireguardAddresses(pp map[string]any) []string {
	if pp == nil {
		return nil
	}
	if addrs := CollectRawWireguardAddresses(pp["addresses"]); len(addrs) > 0 {
		return addrs
	}
	return CollectRawWireguardAddresses(pp["ip"], pp["ipv6"])
}

// StripAddressCidrAndBrackets removes trailing /prefix and enclosing brackets.
func StripAddressCidrAndBrackets(addr string) string {
	s := strings.TrimSpace(addr)
	s = trailingSlash.ReplaceAllString(s, "")
	s = strings.TrimPrefix(s, "[")
	s = strings.TrimSuffix(s, "]")
	return s
}

// ExtractWireguardBareIPPair returns the first IPv4 and first IPv6 bare addresses.
func ExtractWireguardBareIPPair(addresses []string) (ipv4, ipv6 string) {
	for _, raw := range addresses {
		bare := StripAddressCidrAndBrackets(raw)
		if bare == "" {
			continue
		}
		if strings.ContainsRune(bare, ':') {
			if ipv6 == "" {
				ipv6 = bare
			}
		} else if ipv4 == "" {
			ipv4 = bare
		}
	}
	return ipv4, ipv6
}

// ExtractWireguardCIDRAddresses returns unique CIDR addresses for Sing-Box local_address.
func ExtractWireguardCIDRAddresses(addresses []string) []string {
	var res []string
	seen := make(map[string]bool)
	for _, raw := range addresses {
		t := strings.TrimSpace(raw)
		if t == "" {
			continue
		}
		var norm string
		if m := wgCidrRe.FindStringSubmatch(t); m != nil {
			norm = strings.TrimSpace(m[1]) + m[2]
		} else {
			bare := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(t, "["), "]"))
			if bare == "" {
				continue
			}
			if strings.ContainsRune(bare, ':') {
				norm = bare + "/128"
			} else {
				norm = bare + "/32"
			}
		}
		if !seen[norm] {
			seen[norm] = true
			res = append(res, norm)
		}
	}
	return res
}

// ParseWireguardReserved normalizes WireGuard reserved bytes from slice or comma/slash string.
func ParseWireguardReserved(raw any) []int {
	var out []int
	switch v := raw.(type) {
	case []int:
		if len(v) > 0 {
			return append([]int(nil), v...)
		}
	case []any:
		for _, item := range v {
			if n, ok := anyToFiniteFloat(item); ok {
				out = append(out, int(n))
			}
		}
	case string:
		t := strings.TrimSpace(v)
		if t == "" {
			return nil
		}
		parts := strings.FieldsFunc(t, func(r rune) bool { return r == '/' || r == ',' })
		for _, p := range parts {
			if n, err := strconv.ParseFloat(strings.TrimSpace(p), 64); err == nil && !math.IsNaN(n) && !math.IsInf(n, 0) {
				out = append(out, int(n))
			}
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func anyToString(v any) string {
	switch tv := v.(type) {
	case nil:
		return ""
	case string:
		return tv
	case json.Number:
		return tv.String()
	case float64:
		return strconv.FormatFloat(tv, 'f', -1, 64)
	case int:
		return strconv.Itoa(tv)
	case int64:
		return strconv.FormatInt(tv, 10)
	case bool:
		return strconv.FormatBool(tv)
	default:
		return fmt.Sprint(tv)
	}
}

func anyToInt(v any) int {
	switch tv := v.(type) {
	case int:
		return tv
	case int64:
		return int(tv)
	case float64:
		return int(math.Trunc(tv))
	case json.Number:
		if i, err := tv.Int64(); err == nil {
			return int(i)
		}
		if f, err := tv.Float64(); err == nil {
			return int(math.Trunc(f))
		}
	case string:
		if i, err := parseLeadingInt(tv); err == nil {
			return i
		}
	}
	return 0
}

func anyToFiniteFloat(v any) (float64, bool) {
	switch tv := v.(type) {
	case int:
		return float64(tv), true
	case int64:
		return float64(tv), true
	case float64:
		if math.IsNaN(tv) || math.IsInf(tv, 0) {
			return 0, false
		}
		return tv, true
	case json.Number:
		f, err := tv.Float64()
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, false
		}
		return f, true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(tv), 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, false
		}
		return f, true
	}
	return 0, false
}

func firstNonNil(vals ...any) any {
	for _, v := range vals {
		if v != nil {
			return v
		}
	}
	return nil
}
