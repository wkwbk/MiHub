package subscription

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// --- Safe DNS Config & Sniffer ---

var defaultDomesticDNS = []string{"https://223.5.5.5/dns-query", "https://120.53.53.53/dns-query"}
var defaultForeignDNS = []string{"https://8.8.8.8/dns-query", "https://1.1.1.1/dns-query"}

// DefaultSnifferConfig returns the ordered Clash/Mihomo sniffer configuration mapping.
func DefaultSnifferConfig() *OrderedMap {
	return NewOrderedMap(
		OrderedKV{"enable", true},
		OrderedKV{"force-dns-mapping", true},
		OrderedKV{"parse-pure-ip", true},
		OrderedKV{"override-destination", true},
		OrderedKV{"sniff", NewOrderedMap(
			OrderedKV{"TLS", NewOrderedMap(OrderedKV{"ports", []any{443, 8443}})},
			OrderedKV{"HTTP", NewOrderedMap(OrderedKV{"ports", []any{80, "8080-8880"}}, OrderedKV{"override-destination", true})},
			OrderedKV{"QUIC", NewOrderedMap(OrderedKV{"ports", []any{443}})},
		)},
		OrderedKV{"skip-domain", []string{"Mijia Cloud", "+.push.apple.com"}},
	)
}

func withDNSProxy(val, group string) string {
	t := strings.TrimSpace(val)
	if t == "" || t == "system" {
		return t
	}
	return t + "#" + group
}

func resolveBootstrapDNS(domestic []string) []string {
	if len(domestic) == len(defaultDomesticDNS) && domestic[0] == defaultDomesticDNS[0] && domestic[1] == defaultDomesticDNS[1] {
		return append([]string(nil), DefaultBootstrapDNS...)
	}
	var ips []string
	seen := make(map[string]bool)
	for _, item := range domestic {
		raw := strings.TrimSpace(item)
		if raw == "" || raw == "system" {
			continue
		}
		cand := raw
		if !dnsSchemeRe.MatchString(raw) {
			cand = "udp://" + raw
		}
		u, err := url.Parse(cand)
		if err != nil {
			continue
		}
		host := u.Hostname()
		if !ipv4LiteralRe.MatchString(host) && !ipv6BracketRe.MatchString(u.Host) {
			continue
		}
		clean := strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
		if clean == "::1" || strings.HasPrefix(clean, "127.") || strings.HasPrefix(clean, "0.") {
			continue
		}
		if !seen[clean] {
			seen[clean] = true
			ips = append(ips, clean)
		}
	}
	if len(ips) > 0 {
		return ips
	}
	return append([]string(nil), DefaultBootstrapDNS...)
}

func parseDNSOverride(raw string) map[string]any {
	t := strings.TrimSpace(raw)
	if t == "" {
		return nil
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(t), &parsed); err != nil || parsed == nil {
		if err := yaml.Unmarshal([]byte(t), &parsed); err != nil || parsed == nil {
			return nil
		}
	}
	if innerDNS, ok := parsed["dns"].(map[string]any); ok && innerDNS != nil {
		return innerDNS
	}
	return parsed
}

func isValidSafeDNSResolver(r string) string {
	trimmed := strings.TrimSpace(r)
	if trimmed == "" || strings.Contains(trimmed, "#") {
		return ""
	}
	if trimmed == "system" {
		return trimmed
	}
	cand := trimmed
	if !dnsSchemeRe.MatchString(cand) {
		cand = "udp://" + cand
	}
	u, err := url.Parse(cand)
	if err != nil {
		return ""
	}
	host := strings.Trim(strings.TrimSpace(u.Hostname()), "[]")
	if host == "" {
		return ""
	}
	lowerHost := strings.ToLower(host)
	if lowerHost == "localhost" || lowerHost == "::1" || strings.HasPrefix(lowerHost, "127.") || strings.HasPrefix(lowerHost, "0.") {
		return ""
	}
	if dnsSchemeRe.MatchString(trimmed) || ipv4LiteralRe.MatchString(host) || strings.Contains(host, ":") || strings.Contains(host, ".") {
		return trimmed
	}
	return ""
}

// ResolveDnsPolicy resolves clean/polluted mode and domestic/foreign resolvers from an optional override.
func ResolveDnsPolicy(raw string, modeOverride string) (mode string, domestic, foreign, polluted []string) {
	mode = strings.ToLower(strings.TrimSpace(modeOverride))
	override := parseDNSOverride(raw)
	input := override
	if p, ok := override["policy"].(map[string]any); ok {
		input = make(map[string]any, len(override)+len(p))
		for k, v := range override {
			input[k] = v
		}
		for k, v := range p {
			input[k] = v
		}
	}
	if mode == "" && input != nil {
		if m, ok := input["mode"].(string); ok && m != "" {
			mode = strings.ToLower(strings.TrimSpace(m))
		} else if m, ok := input["dns-mode"].(string); ok && m != "" {
			mode = strings.ToLower(strings.TrimSpace(m))
		}
	}
	if mode != "polluted" {
		mode = "clean"
	}

	pickList := func(keys []string, fallback []string) []string {
		if input == nil {
			return append([]string(nil), fallback...)
		}
		for _, k := range keys {
			v, ok := input[k]
			if !ok || v == nil {
				continue
			}
			var rawVals []string
			switch tv := v.(type) {
			case []any:
				for _, item := range tv {
					rawVals = append(rawVals, fmt.Sprintf("%v", item))
				}
			case []string:
				rawVals = tv
			case string:
				rawVals = []string{tv}
			}
			var cleaned []string
			for _, rv := range rawVals {
				if valid := isValidSafeDNSResolver(rv); valid != "" {
					cleaned = append(cleaned, valid)
				}
			}
			if len(cleaned) > 0 {
				return cleaned
			}
		}
		return append([]string(nil), fallback...)
	}

	domestic = pickList([]string{"domestic", "domesticNameservers", "domestic-nameserver", "default-nameserver"}, defaultDomesticDNS)
	foreign = pickList([]string{"foreign", "foreignNameservers", "foreign-nameserver", "nameserver"}, defaultForeignDNS)
	polluted = pickList([]string{"polluted", "pollutedNameservers", "polluted-nameserver", "fallback"}, defaultForeignDNS)
	return
}

var clashDNSOverrideKeyOrder = []string{
	"enable", "ipv6", "cache-algorithm", "enhanced-mode", "fake-ip-range",
	"fake-ip-filter-mode", "fake-ip-filter", "fake-ip-ttl", "use-hosts", "use-system-hosts",
	"respect-rules", "default-nameserver", "nameserver", "nameserver-policy",
	"proxy-server-nameserver", "direct-nameserver", "direct-nameserver-follow-policy",
}

func sanitizeDNSResolverValues(v any) any {
	switch arr := v.(type) {
	case []any:
		clean := make([]any, 0, len(arr))
		for _, el := range arr {
			if s, ok := el.(string); ok {
				if valid := isValidSafeDNSResolver(s); valid != "" {
					clean = append(clean, valid)
				}
			}
		}
		return clean
	case []string:
		clean := make([]string, 0, len(arr))
		for _, s := range arr {
			if valid := isValidSafeDNSResolver(s); valid != "" {
				clean = append(clean, valid)
			}
		}
		return clean
	default:
		return v
	}
}

func sanitizeOverrideDNSMap(parsed map[string]any) *OrderedMap {
	sanitized := make(map[string]any, len(parsed))
	for k, v := range parsed {
		switch k {
		case "default-nameserver", "nameserver", "proxy-server-nameserver", "direct-nameserver", "fallback":
			sanitized[k] = sanitizeDNSResolverValues(v)
		case "nameserver-policy":
			if policyMap, ok := v.(map[string]any); ok {
				cleanedPolicy := make(map[string]any, len(policyMap))
				for pk, pv := range policyMap {
					cleanedPolicy[pk] = sanitizeDNSResolverValues(pv)
				}
				sanitized[k] = cleanedPolicy
			} else {
				sanitized[k] = v
			}
		default:
			sanitized[k] = v
		}
	}
	return projectMapByKeyOrder(sanitized, clashDNSOverrideKeyOrder)
}

// ResolveSafeDnsConfig constructs the ordered Clash DNS OrderedMap.
func ResolveSafeDnsConfig(rawOverride, mode, proxyGroup string) *OrderedMap {
	if proxyGroup == "" {
		proxyGroup = DNSProxyGroup
	}
	parsed := parseDNSOverride(rawOverride)
	if parsed != nil {
		_, hasNSArr := parsed["nameserver"].([]any)
		if !hasNSArr {
			_, hasNSArr = parsed["nameserver"].([]string)
		}
		_, hasNSPolicy := parsed["nameserver-policy"].(map[string]any)
		if parsed["enable"] != nil || parsed["enhanced-mode"] != nil || parsed["proxy-server-nameserver"] != nil || (hasNSArr && hasNSPolicy) {
			return sanitizeOverrideDNSMap(parsed)
		}
	}

	resolvedMode, domestic, foreign, polluted := ResolveDnsPolicy(rawOverride, mode)
	activeForeign := foreign
	if resolvedMode == "polluted" {
		activeForeign = polluted
	}
	foreignProxied := make([]string, len(activeForeign))
	for i, f := range activeForeign {
		foreignProxied[i] = withDNSProxy(f, proxyGroup)
	}

	nsPolicy := NewOrderedMap(
		OrderedKV{"geosite:private", append([]string(nil), domestic...)},
		OrderedKV{"geosite:cn", append([]string(nil), domestic...)},
	)
	nsPolicy.Set("geosite:geolocation-!cn", append([]string(nil), foreignProxied...))

	dns := NewOrderedMap(
		OrderedKV{"enable", true},
		OrderedKV{"ipv6", false},
		OrderedKV{"cache-algorithm", "arc"},
		OrderedKV{"enhanced-mode", "fake-ip"},
		OrderedKV{"fake-ip-range", "198.18.0.1/16"},
		OrderedKV{"fake-ip-filter-mode", "blacklist"},
		OrderedKV{"fake-ip-filter", []string{
			"geosite:private",
			"geosite:category-ntp",
			"geosite:connectivity-check",
			"*.lan",
			"*.local",
			"localhost",
			"*.arpa",
			"+.msftconnecttest.com",
			"+.msftncsi.com",
			"localhost.ptlogin2.qq.com",
		}},
		OrderedKV{"use-hosts", true},
		OrderedKV{"use-system-hosts", true},
		OrderedKV{"respect-rules", true},
		OrderedKV{"default-nameserver", resolveBootstrapDNS(domestic)},
		OrderedKV{"nameserver", foreignProxied},
		OrderedKV{"nameserver-policy", nsPolicy},
		OrderedKV{"proxy-server-nameserver", append([]string(nil), domestic...)},
		OrderedKV{"direct-nameserver", append([]string(nil), domestic...)},
		OrderedKV{"direct-nameserver-follow-policy", true},
	)

	overrideInput := parsed
	if p, ok := parsed["policy"].(map[string]any); ok {
		overrideInput = make(map[string]any, len(parsed)+len(p))
		for k, v := range parsed {
			overrideInput[k] = v
		}
		for k, v := range p {
			overrideInput[k] = v
		}
	}
	if overrideInput != nil {
		for _, safeKey := range []string{"cache-algorithm", "fake-ip-range", "fake-ip-filter-mode", "fake-ip-ttl", "use-hosts", "use-system-hosts"} {
			v, exists := overrideInput[safeKey]
			if !exists || v == nil {
				continue
			}
			switch safeKey {
			case "fake-ip-filter-mode":
				s := strings.TrimSpace(fmt.Sprintf("%v", v))
				if s == "blacklist" || s == "whitelist" || s == "rule" {
					dns.Set(safeKey, s)
				}
			case "use-hosts", "use-system-hosts":
				if b, ok := v.(bool); ok {
					dns.Set(safeKey, b)
				}
			default:
				switch tv := v.(type) {
				case string, int, int64, float64:
					dns.Set(safeKey, tv)
				}
			}
		}
	}
	dns.Set("enable", true)
	dns.Set("ipv6", false)
	dns.Set("enhanced-mode", "fake-ip")
	dns.Set("respect-rules", true)

	if resolvedMode == "polluted" {
		dns.Set("fallback", append([]string(nil), foreignProxied...))
		dns.Set("fallback-filter", NewOrderedMap(
			OrderedKV{"geoip", true},
			OrderedKV{"geoip-code", "CN"},
			OrderedKV{"ipcidr", []string{"240.0.0.0/4", "0.0.0.0/32", "127.0.0.0/8", "100.64.0.0/10"}},
		))
	}
	return dns
}

func parseSingboxResolver(rawVal, tag, detour string) *OrderedMap {
	raw := strings.TrimSpace(rawVal)
	cand := raw
	if !dnsSchemeRe.MatchString(raw) {
		cand = "udp://" + raw
	}
	u, err := url.Parse(cand)
	if err != nil {
		return NewOrderedMap(OrderedKV{"tag", tag}, OrderedKV{"type", "udp"}, OrderedKV{"server", "223.5.5.5"}, OrderedKV{"server_port", 53})
	}
	sType := strings.TrimSuffix(u.Scheme, ":")
	server := strings.TrimSuffix(strings.TrimPrefix(u.Hostname(), "["), "]")
	port := 53
	if u.Port() != "" {
		if p, err := strconv.Atoi(u.Port()); err == nil && p > 0 {
			port = p
		}
	} else if sType == "https" {
		port = 443
	} else if sType == "tls" {
		port = 853
	}
	om := NewOrderedMap(
		OrderedKV{"tag", tag},
		OrderedKV{"type", sType},
		OrderedKV{"server", server},
		OrderedKV{"server_port", port},
	)
	if detour != "" && strings.ToUpper(detour) != "DIRECT" {
		om.Set("detour", detour)
	}
	if sType == "https" {
		p := u.Path
		if p == "" {
			p = "/dns-query"
		}
		om.Set("path", p)
	}
	if sType == "tls" {
		om.Set("tls", NewOrderedMap(OrderedKV{"enabled", true}, OrderedKV{"server_name", server}))
	}
	return om
}

func isIPDNSServer(server string) bool {
	c := strings.TrimSpace(server)
	return ipv4LiteralRe.MatchString(c) || strings.Contains(c, ":")
}

// BuildSingboxDnsConfig constructs the ordered Sing-Box DNS configuration object.
func BuildSingboxDnsConfig(rawOverride, mode, proxyGroup string) *OrderedMap {
	if proxyGroup == "" {
		proxyGroup = DNSProxyGroup
	}
	resolvedMode, domestic, foreign, polluted := ResolveDnsPolicy(rawOverride, mode)
	activeForeign := foreign
	if resolvedMode == "polluted" {
		activeForeign = polluted
	}
	var domesticServers, foreignServers []*OrderedMap
	for i, v := range domestic {
		domesticServers = append(domesticServers, parseSingboxResolver(v, fmt.Sprintf("dns-cn-%d", i+1), ""))
	}
	for i, v := range activeForeign {
		foreignServers = append(foreignServers, parseSingboxResolver(v, fmt.Sprintf("dns-foreign-%d", i+1), proxyGroup))
	}
	domesticTag := "dns-cn-1"
	if len(domesticServers) > 0 {
		if t, ok := domesticServers[0].Get("tag"); ok {
			domesticTag = fmt.Sprintf("%v", t)
		}
	}
	foreignTag := "dns-foreign-1"
	if len(foreignServers) > 0 {
		if t, ok := foreignServers[0].Get("tag"); ok {
			foreignTag = fmt.Sprintf("%v", t)
		}
	}
	servers := append(append([]*OrderedMap(nil), domesticServers...), foreignServers...)
	needsBootstrap := false
	for _, srv := range servers {
		sv, _ := srv.Get("server")
		if !isIPDNSServer(fmt.Sprintf("%v", sv)) {
			needsBootstrap = true
			break
		}
	}
	if needsBootstrap {
		bootstrapTag := ""
		for _, srv := range domesticServers {
			sv, _ := srv.Get("server")
			if isIPDNSServer(fmt.Sprintf("%v", sv)) {
				t, _ := srv.Get("tag")
				bootstrapTag = fmt.Sprintf("%v", t)
				break
			}
		}
		if bootstrapTag == "" {
			bootstrapTag = "dns-bootstrap"
			servers = append(servers, NewOrderedMap(
				OrderedKV{"tag", bootstrapTag},
				OrderedKV{"type", "udp"},
				OrderedKV{"server", DefaultBootstrapDNS[0]},
				OrderedKV{"server_port", 53},
			))
		}
		for _, srv := range servers {
			sv, _ := srv.Get("server")
			if !isIPDNSServer(fmt.Sprintf("%v", sv)) {
				srv.Set("domain_resolver", bootstrapTag)
			}
		}
	}

	return NewOrderedMap(
		OrderedKV{"strategy", "prefer_ipv4"},
		OrderedKV{"servers", servers},
		OrderedKV{"rules", []*OrderedMap{
			NewOrderedMap(OrderedKV{"rule_set", []string{SingboxCNRuleSet}}, OrderedKV{"action", "route"}, OrderedKV{"server", domesticTag}),
			NewOrderedMap(OrderedKV{"domain_suffix", []string{".cn", ".lan", ".local"}}, OrderedKV{"action", "route"}, OrderedKV{"server", domesticTag}),
		}},
		OrderedKV{"final", foreignTag},
	)
}
