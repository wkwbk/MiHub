package core

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

const virtualInfoNodePassword = "00000000-0000-0000-0000-000000000000"

var (
	// CommonNodeProtocols lists all recognized node URI schemes (in TS priority order).
	CommonNodeProtocols = []string{
		"ss",
		"ssr",
		"vmess",
		"vless",
		"trojan",
		"hysteria",
		"hysteria2",
		"hy",
		"hy2",
		"tuic",
		"anytls",
		"socks5",
		"socks",
		"snell",
		"naive+https",
		"naive+quic",
		"naive+http",
		"http",
		"https",
		"wireguard",
		"wg",
		"mierus",
		"mieru",
		"v2rayn",
	}

	NodeProtocolRegex = regexp.MustCompile(`(?i)^(?:ss|ssr|vmess|vless|trojan|hysteria|hysteria2|hy|hy2|tuic|anytls|socks5|socks|snell|naive\+https|naive\+quic|naive\+http|http|https|wireguard|wg|mierus|mieru|v2rayn)://`)

	validMihomoClientFingerprints = map[string]bool{
		"chrome":     true,
		"firefox":    true,
		"safari":     true,
		"ios":        true,
		"android":    true,
		"edge":       true,
		"360":        true,
		"qq":         true,
		"random":     true,
		"randomized": true,
		"none":       true,
	}

	domainDohRe   = regexp.MustCompile(`(?i)^([a-zA-Z0-9.-]+\.[a-zA-Z]{2,})[+\s]+((?:https?|udp|tcp|tls|quic)://.+)$`)
	domainOnlyRe  = regexp.MustCompile(`^[a-zA-Z0-9.-]+\.[a-zA-Z]{2,}$`)
	digitsOnlyRe  = regexp.MustCompile(`^\d+$`)
	loopbackV4Re  = regexp.MustCompile(`^127(?:\.\d{1,3}){3}$`)
	loopbackV6Re  = regexp.MustCompile(`^::ffff:127(?:\.\d{1,3}){3}$`)
	virtualInfoRe = regexp.MustCompile(`(?:流量剩余|到期时间|您的订阅已到期)`)
	hasEmojiRe    = regexp.MustCompile(`([\x{1F1E6}-\x{1F1FF}]{2}|[\x{1F30D}-\x{1F30F}])`)
	hasAnyFlagRe  = regexp.MustCompile(`[\x{1F1E6}-\x{1F1FF}]{2}|\x{1F3F4}[\x{E0061}-\x{E007A}]{2,}\x{E007F}|[\x{1F30D}-\x{1F30F}]`)
	flagStripRe1  = regexp.MustCompile(`[\x{1F1E6}-\x{1F1FF}]{2}`)
	flagStripRe2  = regexp.MustCompile(`\x{1F3F4}[\x{E0061}-\x{E007A}]{2,}\x{E007F}`)
	flagStripRe3  = regexp.MustCompile(`\x{1F3F3}\x{FE0F}?\x{200D}\x{1F308}`)
	flagStripRe4  = regexp.MustCompile(`[\x{1F30D}-\x{1F30F}]`)
	multiSpaceRe  = regexp.MustCompile(`\s{2,}`)
	cleanSepRe    = regexp.MustCompile(`\s*-\s*-\s*`)
	leadDashRe    = regexp.MustCompile(`^[\s-]+`)
	trailDashRe   = regexp.MustCompile(`[\s-]+$`)
	vlessIpv6Re   = regexp.MustCompile(`(?i)^[0-9a-f:]+$`)
	schemeMatchRe = regexp.MustCompile(`(?i)^([a-z0-9+.-]+)://`)
	colonEncRe    = regexp.MustCompile(`(?i)%3a`)
	hy2AuthRe     = regexp.MustCompile(`(?i)^(hysteria2|hy2)://([^@]+)@`)
	hy2ParamRe    = regexp.MustCompile(`(?i)([?&](?:obfs-password|auth|password)=)([^&]+)`)
	authPrefixRe  = regexp.MustCompile(`(?i)^(tuic|socks5?|anytls|naive\+https?|naive\+quic)://`)
	vlessSchemeRe = regexp.MustCompile(`(?i)^vless://`)
	trojanSchRe   = regexp.MustCompile(`(?i)^trojan://`)
	trailingSlash = regexp.MustCompile(`/\d+$`)
)

// NormalizeBase64String converts URL-safe base64 to standard padded base64.
func NormalizeBase64String(s string) string {
	s = strings.ReplaceAll(s, "-", "+")
	s = strings.ReplaceAll(s, "_", "/")
	if rem := len(s) % 4; rem != 0 {
		s += strings.Repeat("=", 4-rem)
	}
	return s
}

// UTF8ToBase64 encodes a UTF-8 string using standard padded base64.
func UTF8ToBase64(s string) string {
	return base64.StdEncoding.EncodeToString([]byte(s))
}

// UTF8ToBase64URL encodes a UTF-8 string using unpadded URL-safe base64.
func UTF8ToBase64URL(s string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(s))
}

// Base64ToBytes decodes standard or URL-safe base64 (with optional missing padding or whitespace stripped).
func Base64ToBytes(s string) ([]byte, error) {
	cleaned := strings.Map(func(r rune) rune {
		if r == ' ' || r == '\t' || r == '\r' || r == '\n' {
			return -1
		}
		return r
	}, s)
	normalized := NormalizeBase64String(cleaned)
	return base64.StdEncoding.DecodeString(normalized)
}

// Base64ToUTF8 decodes base64 (URL-safe or std) to UTF-8 string.
func Base64ToUTF8(s string) (string, error) {
	b, err := Base64ToBytes(s)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// DecodeBase64StrictAtob emulates JS atob semantics (returns ISO-8859-1 / byte string, strict on invalid chars).
func DecodeBase64StrictAtob(s string) ([]byte, error) {
	cleaned := strings.Map(func(r rune) rune {
		if r == ' ' || r == '\t' || r == '\r' || r == '\n' {
			return -1
		}
		return r
	}, s)
	if rem := len(cleaned) % 4; rem == 1 {
		return nil, fmt.Errorf("Invalid character")
	} else if rem != 0 {
		cleaned += strings.Repeat("=", 4-rem)
	}
	b, err := base64.StdEncoding.DecodeString(cleaned)
	if err != nil {
		return nil, fmt.Errorf("Invalid character")
	}
	return b, nil
}

// DecodeAtobNormalized emulates TS `atob(str.replace(/-/g,'+').replace(/_/g,'/') + padding)` turning bytes into Latin-1 string.
func DecodeAtobNormalized(s string) (string, error) {
	normalized := NormalizeBase64String(strings.TrimSpace(s))
	b, err := base64.StdEncoding.DecodeString(normalized)
	if err != nil {
		return "", err
	}
	// Convert each byte directly to rune (Latin-1 codepoint, matching JS atob string behavior).
	runes := make([]rune, len(b))
	for i, byt := range b {
		runes[i] = rune(byt)
	}
	return string(runes), nil
}

// Base64DecodeString emulates TS url-parsers `base64Decode`.
func Base64DecodeString(s string) string {
	if out, err := Base64ToUTF8(s); err == nil {
		return out
	}
	if out, err := DecodeAtobNormalized(s); err == nil {
		return out
	}
	return s
}

func isEncodeURIComponentUnescaped(b byte) bool {
	if (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z') || (b >= '0' && b <= '9') {
		return true
	}
	switch b {
	case '-', '_', '.', '!', '~', '*', '\'', '(', ')':
		return true
	}
	return false
}

// JSEncodeURIComponent replicates JavaScript encodeURIComponent exactly (%20 for space, keeps !~*'()).
func JSEncodeURIComponent(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	const hex = "0123456789ABCDEF"
	for i := 0; i < len(s); i++ {
		c := s[i]
		if isEncodeURIComponentUnescaped(c) {
			b.WriteByte(c)
		} else {
			b.WriteByte('%')
			b.WriteByte(hex[c>>4])
			b.WriteByte(hex[c&0x0F])
		}
	}
	return b.String()
}

func unhex(c byte) (byte, bool) {
	switch {
	case '0' <= c && c <= '9':
		return c - '0', true
	case 'a' <= c && c <= 'f':
		return c - 'a' + 10, true
	case 'A' <= c && c <= 'F':
		return c - 'A' + 10, true
	}
	return 0, false
}

// DecodeURIComponentStrict mirrors JS decodeURIComponent, returning an error on invalid percent or UTF-8 sequences.
func DecodeURIComponentStrict(s string) (string, error) {
	if !strings.ContainsRune(s, '%') {
		return s, nil
	}
	var out []byte
	out = make([]byte, 0, len(s))
	for i := 0; i < len(s); {
		if s[i] == '%' {
			if i+2 >= len(s) {
				return s, fmt.Errorf("URI malformed")
			}
			hi, ok1 := unhex(s[i+1])
			lo, ok2 := unhex(s[i+2])
			if !ok1 || !ok2 {
				return s, fmt.Errorf("URI malformed")
			}
			out = append(out, (hi<<4)|lo)
			i += 3
		} else {
			out = append(out, s[i])
			i++
		}
	}
	// JS decodeURIComponent rejects invalid UTF-8 sequences.
	if !isValidUTF8Bytes(out) {
		return s, fmt.Errorf("URI malformed")
	}
	return string(out), nil
}

func isValidUTF8Bytes(b []byte) bool {
	// utf8.Valid returns true for valid UTF-8 sequences.
	for i := 0; i < len(b); {
		if b[i] < 0x80 {
			i++
			continue
		}
		var n int
		switch {
		case b[i]&0xE0 == 0xC0:
			if b[i] < 0xC2 {
				return false
			}
			n = 2
		case b[i]&0xF0 == 0xE0:
			n = 3
		case b[i]&0xF8 == 0xF0:
			if b[i] > 0xF4 {
				return false
			}
			n = 4
		default:
			return false
		}
		if i+n > len(b) {
			return false
		}
		for j := 1; j < n; j++ {
			if b[i+j]&0xC0 != 0x80 {
				return false
			}
		}
		switch n {
		case 3:
			cp := uint32(b[i]&0x0F)<<12 | uint32(b[i+1]&0x3F)<<6 | uint32(b[i+2]&0x3F)
			if cp < 0x800 || (cp >= 0xD800 && cp <= 0xDFFF) {
				return false
			}
		case 4:
			cp := uint32(b[i]&0x07)<<18 | uint32(b[i+1]&0x3F)<<12 | uint32(b[i+2]&0x3F)<<6 | uint32(b[i+3]&0x3F)
			if cp < 0x10000 || cp > 0x10FFFF {
				return false
			}
		}
		i += n
	}
	return true
}

// JSDecodeURIComponent decodes percent sequences, returning original string if malformed.
func JSDecodeURIComponent(s string) string {
	dec, err := DecodeURIComponentStrict(s)
	if err != nil {
		return s
	}
	return dec
}

// DecodeRepeatedly decodes URL percent-encoding up to maxRounds times.
func DecodeRepeatedly(val string, maxRounds int) string {
	cur := val
	for i := 0; i < maxRounds; i++ {
		next := JSDecodeURIComponent(cur)
		if next == cur {
			break
		}
		cur = next
	}
	return cur
}

// QueryParams models JavaScript URLSearchParams preserving key insertion order.
type QueryParams struct {
	entries []queryEntry
}

type queryEntry struct {
	key   string
	value string
}

// ParseQueryParams extracts query params from a full URL string.
func ParseQueryParams(rawURL string) *QueryParams {
	qIdx := strings.IndexByte(rawURL, '?')
	if qIdx == -1 {
		return &QueryParams{}
	}
	hIdx := strings.IndexByte(rawURL, '#')
	var qs string
	if hIdx > qIdx {
		qs = rawURL[qIdx+1 : hIdx]
	} else {
		qs = rawURL[qIdx+1:]
	}
	return ParseQueryString(qs)
}

// ParseQueryString parses raw query string matching WHATWG URLSearchParams.
func ParseQueryString(qs string) *QueryParams {
	qp := &QueryParams{}
	qs = strings.TrimPrefix(qs, "?")
	if qs == "" {
		return qp
	}
	for _, part := range strings.Split(qs, "&") {
		if part == "" {
			continue
		}
		eq := strings.IndexByte(part, '=')
		var rawK, rawV string
		if eq == -1 {
			rawK = part
			rawV = ""
		} else {
			rawK = part[:eq]
			rawV = part[eq+1:]
		}
		k := decodeURLSearchParamPart(rawK)
		v := decodeURLSearchParamPart(rawV)
		qp.entries = append(qp.entries, queryEntry{key: k, value: v})
	}
	return qp
}

func decodeURLSearchParamPart(s string) string {
	s = strings.ReplaceAll(s, "+", " ")
	// WHATWG URLSearchParams replaces invalid % sequences with U+FFFD rather than throwing.
	if !strings.ContainsRune(s, '%') {
		return s
	}
	var out []byte
	for i := 0; i < len(s); {
		if s[i] == '%' && i+2 < len(s) {
			if hi, ok1 := unhex(s[i+1]); ok1 {
				if lo, ok2 := unhex(s[i+2]); ok2 {
					out = append(out, (hi<<4)|lo)
					i += 3
					continue
				}
			}
		}
		out = append(out, s[i])
		i++
	}
	return strings.ToValidUTF8(string(out), "\uFFFD")
}

func urlSearchParamEscape(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	const hex = "0123456789ABCDEF"
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '*' || c == '-' || c == '.' || c == '_':
			b.WriteByte(c)
		case c == ' ':
			b.WriteByte('+')
		default:
			b.WriteByte('%')
			b.WriteByte(hex[c>>4])
			b.WriteByte(hex[c&0x0F])
		}
	}
	return b.String()
}

// Get returns the first value for key, matching URLSearchParams.get().
func (q *QueryParams) Get(key string) (string, bool) {
	if q == nil {
		return "", false
	}
	for _, e := range q.entries {
		if e.key == key {
			return e.value, true
		}
	}
	return "", false
}

// GetOr returns the value or empty string.
func (q *QueryParams) GetOr(key string) string {
	v, _ := q.Get(key)
	return v
}

// Has reports whether key is present.
func (q *QueryParams) Has(key string) bool {
	_, ok := q.Get(key)
	return ok
}

// Set replaces all occurrences of key or appends at end.
func (q *QueryParams) Set(key, val string) {
	kept := make([]queryEntry, 0, len(q.entries)+1)
	replaced := false
	for _, e := range q.entries {
		if e.key == key {
			if !replaced {
				kept = append(kept, queryEntry{key: key, value: val})
				replaced = true
			}
			continue
		}
		kept = append(kept, e)
	}
	if !replaced {
		kept = append(kept, queryEntry{key: key, value: val})
	}
	q.entries = kept
}

// Delete removes all occurrences of key.
func (q *QueryParams) Delete(key string) {
	kept := make([]queryEntry, 0, len(q.entries))
	for _, e := range q.entries {
		if e.key != key {
			kept = append(kept, e)
		}
	}
	q.entries = kept
}

// String encodes parameters preserving insertion order and JS URLSearchParams encoding rules.
func (q *QueryParams) String() string {
	if q == nil || len(q.entries) == 0 {
		return ""
	}
	parts := make([]string, len(q.entries))
	for i, e := range q.entries {
		parts[i] = urlSearchParamEscape(e.key) + "=" + urlSearchParamEscape(e.value)
	}
	return strings.Join(parts, "&")
}

// ExtractName decodes the URL fragment following the last '#'.
func ExtractName(rawURL string) string {
	idx := strings.LastIndexByte(rawURL, '#')
	if idx == -1 {
		return ""
	}
	return JSDecodeURIComponent(rawURL[idx+1:])
}

// ParseHostPort parses host:port supporting [IPv6]:port and bare IPv6:port.
// Returns port=443 fallback when missing/invalid just like TS parseHostPort.
func ParseHostPort(hostPort string) (string, int) {
	if strings.HasPrefix(hostPort, "[") {
		closeBracket := strings.IndexByte(hostPort, ']')
		if closeBracket != -1 {
			server := hostPort[1:closeBracket]
			after := hostPort[closeBracket+1:]
			port := 443
			if strings.HasPrefix(after, ":") {
				if p, err := parseLeadingInt(after[1:]); err == nil {
					port = p
				} else {
					port = 0
				}
			}
			return server, port
		}
	}
	parts := strings.Split(hostPort, ":")
	if len(parts) > 2 && parts[0] == "" {
		port := 443
		if p, err := parseLeadingInt(parts[len(parts)-1]); err == nil && p != 0 {
			port = p
		}
		return strings.Join(parts[:len(parts)-1], ":"), port
	}
	port := 443
	if len(parts) > 1 {
		if p, err := parseLeadingInt(parts[1]); err == nil && p != 0 {
			port = p
		}
	}
	return parts[0], port
}

// parseLeadingInt mimics JS parseInt(str, 10) for port numbers.
func parseLeadingInt(s string) (int, error) {
	s = strings.TrimLeft(s, " \t\r\n")
	if s == "" {
		return 0, fmt.Errorf("empty")
	}
	end := 0
	if s[0] == '-' || s[0] == '+' {
		end = 1
	}
	for end < len(s) && s[end] >= '0' && s[end] <= '9' {
		end++
	}
	if end == 0 || (end == 1 && (s[0] == '-' || s[0] == '+')) {
		return 0, fmt.Errorf("NaN")
	}
	return strconv.Atoi(s[:end])
}

// FormatURIServer brackets bare IPv6 addresses for URI rendering.
func FormatURIServer(server string) string {
	if strings.ContainsRune(server, ':') && !strings.HasPrefix(server, "[") {
		return "[" + server + "]"
	}
	return server
}

// BuildECHConfig parses ech query/JSON values into NodeIREch.
func BuildECHConfig(echRaw string) *NodeIREch {
	raw := strings.TrimSpace(echRaw)
	if raw == "" || raw == "0" || strings.EqualFold(raw, "false") {
		return nil
	}
	if raw == "1" || strings.EqualFold(raw, "true") {
		return &NodeIREch{Enabled: BoolPtr(true)}
	}
	if m := domainDohRe.FindStringSubmatch(raw); m != nil {
		return &NodeIREch{
			Enabled:         BoolPtr(true),
			QueryServerName: m[1],
		}
	}
	if domainOnlyRe.MatchString(raw) {
		return &NodeIREch{
			Enabled:         BoolPtr(true),
			QueryServerName: raw,
		}
	}
	return &NodeIREch{
		Enabled: BoolPtr(true),
		Config:  raw,
	}
}

// IsVirtualInfoNode checks if a NodeIR is a subscription info virtual node.
func IsVirtualInfoNode(ir *NodeIR) bool {
	if ir == nil {
		return false
	}
	if !strings.EqualFold(ir.Protocol, "trojan") {
		return false
	}
	if strings.ToLower(strings.TrimSpace(ir.Server)) != "127.0.0.1" || ir.Port != 443 {
		return false
	}
	pwd := ""
	if ir.Auth != nil {
		pwd = strings.TrimSpace(ir.Auth.Password)
	}
	if pwd != virtualInfoNodePassword {
		return false
	}
	return virtualInfoRe.MatchString(strings.TrimSpace(ir.Name))
}

// IsVirtualInfoMap checks a raw proxy map (e.g. ClashProxy or Record) for virtual info node.
func IsVirtualInfoMap(m map[string]any) bool {
	if m == nil {
		return false
	}
	proto := strings.ToLower(anyToString(firstNonNil(m["protocol"], m["type"])))
	server := strings.ToLower(strings.TrimSpace(anyToString(m["server"])))
	port := anyToInt(m["port"])
	var pwd string
	if auth, ok := m["auth"].(map[string]any); ok && auth["password"] != nil {
		pwd = strings.TrimSpace(anyToString(auth["password"]))
	} else {
		pwd = strings.TrimSpace(anyToString(m["password"]))
	}
	name := strings.TrimSpace(anyToString(m["name"]))
	return proto == "trojan" && server == "127.0.0.1" && port == 443 && pwd == virtualInfoNodePassword && virtualInfoRe.MatchString(name)
}

// IsLocalProxyEndpoint checks whether a NodeIR or URI targets localhost/0.0.0.0/loopback.
func IsLocalProxyEndpoint(ir *NodeIR) bool {
	if ir == nil {
		return false
	}
	return isLocalHost(ir.Server)
}

// IsLocalProxyURL checks whether a raw URL string targets localhost/loopback.
func IsLocalProxyURL(rawURL string) bool {
	if IsV2raynURL(rawURL) {
		if dec := DecodeV2raynNodeURL(rawURL); dec != nil {
			return isLocalHost(anyToString(dec.Config["Address"]))
		}
		return isLocalHost("")
	}
	if ir := ParseURLToNodeIRRaw(rawURL); ir != nil {
		return isLocalHost(ir.Server)
	}
	at := strings.LastIndexByte(rawURL, '@')
	if at != -1 {
		rest := rawURL[at+1:]
		if strings.HasPrefix(rest, "[") {
			if end := strings.IndexByte(rest, ']'); end != -1 {
				return isLocalHost(rest[1:end])
			}
		}
		if end := strings.IndexAny(rest, ":?#/"); end != -1 {
			return isLocalHost(rest[:end])
		}
		return isLocalHost(rest)
	}
	return false
}

func isLocalHost(host string) bool {
	host = strings.TrimSpace(host)
	host = strings.ToLower(host)
	host = strings.TrimPrefix(host, "[")
	host = strings.TrimSuffix(host, "]")
	host = strings.TrimSuffix(host, ".")
	return host == "localhost" ||
		host == "::1" ||
		host == "::" ||
		host == "0.0.0.0" ||
		loopbackV4Re.MatchString(host) ||
		loopbackV6Re.MatchString(host)
}

// CleanNodeURL normalizes encoded colons in userinfo for non-vmess/ssr links.
func CleanNodeURL(rawURL string) string {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return ""
	}
	protoEnd := strings.Index(trimmed, "://")
	if protoEnd == -1 {
		return trimmed
	}
	proto := strings.ToLower(trimmed[:protoEnd])
	if proto == "vmess" || proto == "ssr" {
		return trimmed
	}
	rest := trimmed[protoEnd+3:]
	authEnd := strings.IndexAny(rest, "/?#")
	auth := rest
	if authEnd != -1 {
		auth = rest[:authEnd]
	}
	atIdx := strings.LastIndexByte(auth, '@')
	if atIdx == -1 {
		return trimmed
	}
	userInfo := auth[:atIdx]
	cleaned := colonEncRe.ReplaceAllString(userInfo, ":")
	if cleaned == userInfo {
		return trimmed
	}
	return trimmed[:protoEnd+3] + cleaned + rest[atIdx:]
}

// CleanNodeURLsText cleans every line of a multi-line node list.
func CleanNodeURLsText(text string) string {
	if text == "" {
		return ""
	}
	normalized := strings.ReplaceAll(text, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")
	for i, line := range lines {
		t := strings.TrimSpace(line)
		if t != "" {
			lines[i] = CleanNodeURL(t)
		} else {
			lines[i] = ""
		}
	}
	return strings.Join(lines, "\n")
}

func normalizeFragment(rawURL string, plusAsSpace bool) string {
	hashIdx := strings.LastIndexByte(rawURL, '#')
	if hashIdx == -1 {
		return rawURL
	}
	base := rawURL[:hashIdx+1]
	rawFrag := rawURL[hashIdx+1:]
	if rawFrag == "" {
		return rawURL
	}
	fragToDecode := rawFrag
	if plusAsSpace {
		fragToDecode = strings.ReplaceAll(fragToDecode, "+", " ")
	}
	decoded := DecodeRepeatedly(fragToDecode, 2)
	return base + JSEncodeURIComponent(decoded)
}

// FixSSEncoding fixes userInfo and fragment encoding for ss:// links.
func FixSSEncoding(nodeURL string, plusAsSpace bool) string {
	if !strings.HasPrefix(nodeURL, "ss://") {
		return nodeURL
	}
	payload := nodeURL[len("ss://"):]
	hashIdx := strings.IndexByte(payload, '#')
	beforeHash := payload
	rawHash := ""
	if hashIdx != -1 {
		beforeHash = payload[:hashIdx]
		rawHash = payload[hashIdx+1:]
	}
	atIdx := strings.IndexByte(beforeHash, '@')
	var normalizedBefore string
	if atIdx != -1 {
		normalizedBefore = DecodeRepeatedly(beforeHash[:atIdx], 2) + beforeHash[atIdx:]
	} else if qIdx := strings.IndexByte(beforeHash, '?'); qIdx != -1 {
		normalizedBefore = DecodeRepeatedly(beforeHash[:qIdx], 2) + beforeHash[qIdx:]
	} else {
		normalizedBefore = DecodeRepeatedly(beforeHash, 2)
	}
	if rawHash == "" {
		return "ss://" + normalizedBefore
	}
	frag := rawHash
	if plusAsSpace {
		frag = strings.ReplaceAll(frag, "+", " ")
	}
	return "ss://" + normalizedBefore + "#" + JSEncodeURIComponent(DecodeRepeatedly(frag, 2))
}

// FixNodeURLEncoding fixes encoding quirks across protocols.
func FixNodeURLEncoding(nodeURL string, plusAsSpace bool) string {
	if nodeURL == "" {
		return nodeURL
	}
	if strings.HasPrefix(nodeURL, "vmess://") {
		return nodeURL
	}
	if strings.HasPrefix(nodeURL, "ss://") {
		return FixSSEncoding(nodeURL, plusAsSpace)
	}
	if strings.HasPrefix(nodeURL, "hysteria2://") || strings.HasPrefix(nodeURL, "hy2://") {
		fixed := hy2AuthRe.ReplaceAllStringFunc(nodeURL, func(match string) string {
			sub := hy2AuthRe.FindStringSubmatch(match)
			if len(sub) < 3 {
				return match
			}
			decoded := JSDecodeURIComponent(sub[2])
			if decoded == sub[2] || strings.ContainsAny(decoded, "@/?#") {
				return match
			}
			return sub[1] + "://" + decoded + "@"
		})
		fixed = hy2ParamRe.ReplaceAllStringFunc(fixed, func(match string) string {
			sub := hy2ParamRe.FindStringSubmatch(match)
			if len(sub) < 3 {
				return match
			}
			decoded := JSDecodeURIComponent(sub[2])
			if strings.ContainsAny(decoded, "&=") {
				return match
			}
			return sub[1] + decoded
		})
		return normalizeFragment(fixed, plusAsSpace)
	}
	if strings.HasPrefix(nodeURL, "snell://") {
		if qIdx := strings.IndexByte(nodeURL, '?'); qIdx != -1 {
			hIdx := strings.IndexByte(nodeURL, '#')
			end := len(nodeURL)
			suffix := ""
			if hIdx > qIdx {
				end = hIdx
				suffix = nodeURL[hIdx:]
			}
			qp := ParseQueryString(nodeURL[qIdx+1 : end])
			if qp.Has("ecn") {
				qp.Delete("ecn")
				qs := qp.String()
				qPart := ""
				if qs != "" {
					qPart = "?" + qs
				}
				return normalizeFragment(nodeURL[:qIdx]+qPart+suffix, plusAsSpace)
			}
		}
		return normalizeFragment(nodeURL, plusAsSpace)
	}
	if authPrefixRe.MatchString(nodeURL) {
		protoEnd := strings.Index(nodeURL, "://")
		rest := nodeURL[protoEnd+3:]
		authEnd := strings.IndexAny(rest, "/?#")
		auth := rest
		if authEnd != -1 {
			auth = rest[:authEnd]
		}
		atIdx := strings.LastIndexByte(auth, '@')
		fixed := nodeURL
		if atIdx != -1 {
			ui := auth[:atIdx]
			cleaned := colonEncRe.ReplaceAllString(ui, ":")
			if cleaned != ui {
				fixed = nodeURL[:protoEnd+3] + cleaned + rest[atIdx:]
			}
		}
		return normalizeFragment(fixed, plusAsSpace)
	}
	if strings.HasPrefix(nodeURL, "vless://") || strings.HasPrefix(nodeURL, "trojan://") {
		hIdx := strings.IndexByte(nodeURL, '#')
		baseLink := nodeURL
		frag := ""
		if hIdx != -1 {
			baseLink = nodeURL[:hIdx]
			frag = nodeURL[hIdx:]
		}
		protoEnd := strings.Index(baseLink, "://")
		atIdx := strings.IndexByte(baseLink, '@')
		if protoEnd != -1 && atIdx != -1 {
			ui := baseLink[protoEnd+3 : atIdx]
			if strings.ContainsRune(ui, '%') {
				dec := JSDecodeURIComponent(ui)
				if !strings.ContainsAny(dec, "@/?#") {
					baseLink = baseLink[:protoEnd] + "://" + dec + baseLink[atIdx:]
				}
			}
		}
		return normalizeFragment(baseLink+frag, plusAsSpace)
	}
	return nodeURL
}

func updateSSRRemarks(link string, updater func(string) string) string {
	if !strings.HasPrefix(strings.ToLower(link), "ssr://") {
		return link
	}
	rawPayload := strings.SplitN(link[len("ssr://"):], "#", 2)[0]
	decoded, err := Base64ToUTF8(rawPayload)
	if err != nil {
		return link
	}
	qMarker := "/?"
	qIdx := strings.Index(decoded, qMarker)
	if qIdx == -1 {
		newRem := updater("")
		if newRem == "" {
			return link
		}
		base := strings.TrimSuffix(decoded, "/")
		qp := &QueryParams{}
		qp.Set("remarks", UTF8ToBase64URL(newRem))
		return "ssr://" + UTF8ToBase64URL(base+qMarker+qp.String())
	}
	mainPart := decoded[:qIdx+len(qMarker)]
	qp := ParseQueryString(decoded[qIdx+len(qMarker):])
	oldRem := ""
	if r, ok := qp.Get("remarks"); ok && r != "" {
		if dec, err := Base64ToUTF8(r); err == nil {
			oldRem = dec
		}
	}
	newRem := updater(oldRem)
	if newRem == "" || newRem == oldRem {
		return "ssr://" + UTF8ToBase64URL(decoded)
	}
	qp.Set("remarks", UTF8ToBase64URL(newRem))
	return "ssr://" + UTF8ToBase64URL(mainPart+qp.String())
}

// PrependNodeName prepends a prefix ("prefix - originalName") across all link types.
func PrependNodeName(link, prefix string) string {
	if prefix == "" || link == "" {
		return link
	}
	lower := strings.ToLower(link)
	if strings.HasPrefix(lower, "ssr://") {
		return updateSSRRemarks(link, func(orig string) string {
			if strings.HasPrefix(orig, prefix) {
				return orig
			}
			if orig != "" {
				return prefix + " - " + orig
			}
			return prefix
		})
	}
	if IsV2raynURL(link) {
		orig := GetV2raynRemarks(link)
		if strings.HasPrefix(orig, prefix) {
			return link
		}
		newName := prefix
		if orig != "" {
			newName = prefix + " - " + orig
		}
		return RenameV2raynNodeURL(link, newName)
	}
	appendToFrag := func(baseLink, namePrefix string) string {
		hIdx := strings.LastIndexByte(baseLink, '#')
		orig := ""
		base := baseLink
		if hIdx != -1 {
			base = baseLink[:hIdx]
			orig = JSDecodeURIComponent(baseLink[hIdx+1:])
		}
		if strings.HasPrefix(orig, namePrefix) {
			return baseLink
		}
		newName := namePrefix
		if orig != "" {
			newName = namePrefix + " - " + orig
		}
		return base + "#" + JSEncodeURIComponent(newName)
	}
	if strings.HasPrefix(link, "vmess://") {
		if next, ok := rewriteVMessPS(link, func(ps string) (string, bool) {
			if strings.HasPrefix(ps, prefix) {
				return ps, false
			}
			if ps != "" {
				return prefix + " - " + ps, true
			}
			return prefix, true
		}); ok {
			return next
		}
		return appendToFrag(link, prefix)
	}
	return appendToFrag(link, prefix)
}

// AddFlagEmoji adds the detected regional flag emoji if missing.
func AddFlagEmoji(link string) string {
	if link == "" {
		return link
	}
	appendEmoji := func(name string) string {
		if name == "" {
			return name
		}
		if hasAnyFlagRe.MatchString(name) {
			return name
		}
		meta := ExtractNodeMetadata(name)
		if meta.Flag == "" {
			return name
		}
		return meta.Flag + " " + name
	}
	lower := strings.ToLower(link)
	if strings.HasPrefix(lower, "ssr://") {
		return updateSSRRemarks(link, appendEmoji)
	}
	if IsV2raynURL(link) {
		orig := GetV2raynRemarks(link)
		if orig == "" {
			return link
		}
		upd := appendEmoji(orig)
		if upd == orig {
			return link
		}
		return RenameV2raynNodeURL(link, upd)
	}
	if strings.HasPrefix(link, "vmess://") {
		next, ok := rewriteVMessPS(link, func(ps string) (string, bool) {
			if ps == "" {
				return ps, false
			}
			upd := appendEmoji(ps)
			return upd, upd != ps
		})
		if ok {
			return next
		}
		return link
	}
	hIdx := strings.LastIndexByte(link, '#')
	orig := ""
	base := link
	if hIdx != -1 {
		base = link[:hIdx]
		raw := link[hIdx+1:]
		orig = JSDecodeURIComponent(raw)
		if strings.ContainsRune(orig, '%') {
			orig = JSDecodeURIComponent(orig)
		}
	} else if m := schemeMatchRe.FindStringSubmatch(link); m != nil {
		rest := link[len(m[1])+3:]
		atIdx := strings.LastIndexByte(rest, '@')
		hp := rest
		if atIdx != -1 {
			hp = rest[atIdx+1:]
		}
		if end := strings.IndexAny(hp, "?#"); end != -1 {
			hp = hp[:end]
		}
		host := strings.SplitN(hp, ":", 2)[0]
		if host != "" {
			orig = host
		} else {
			orig = "Node"
		}
	}
	if orig == "" {
		return link
	}
	newName := appendEmoji(orig)
	if newName == orig && hIdx == -1 {
		return link
	}
	return base + "#" + JSEncodeURIComponent(newName)
}

// RemoveFlagEmoji strips leading/embedded flag emojis from a link's node name.
func RemoveFlagEmoji(link string) string {
	if link == "" {
		return link
	}
	stripFlag := func(name string) string {
		if name == "" {
			return name
		}
		c := flagStripRe1.ReplaceAllString(name, "")
		c = flagStripRe2.ReplaceAllString(c, "")
		c = flagStripRe3.ReplaceAllString(c, "")
		c = flagStripRe4.ReplaceAllString(c, "")
		c = multiSpaceRe.ReplaceAllString(c, " ")
		c = strings.TrimSpace(c)
		c = cleanSepRe.ReplaceAllString(c, " - ")
		c = leadDashRe.ReplaceAllString(c, "")
		c = trailDashRe.ReplaceAllString(c, "")
		c = strings.TrimSpace(c)
		if c == "" {
			return name
		}
		return c
	}
	lower := strings.ToLower(link)
	if strings.HasPrefix(lower, "ssr://") {
		return updateSSRRemarks(link, stripFlag)
	}
	if IsV2raynURL(link) {
		orig := GetV2raynRemarks(link)
		if orig == "" {
			return link
		}
		upd := stripFlag(orig)
		if upd == orig {
			return link
		}
		return RenameV2raynNodeURL(link, upd)
	}
	if strings.HasPrefix(link, "vmess://") {
		next, ok := rewriteVMessPS(link, func(ps string) (string, bool) {
			if ps == "" {
				return ps, false
			}
			upd := stripFlag(ps)
			return upd, upd != ps
		})
		if ok {
			return next
		}
		return link
	}
	hIdx := strings.LastIndexByte(link, '#')
	if hIdx == -1 {
		return link
	}
	base := link[:hIdx]
	orig := JSDecodeURIComponent(link[hIdx+1:])
	if orig == "" {
		return link
	}
	cleaned := stripFlag(orig)
	if cleaned == orig {
		return link
	}
	return base + "#" + JSEncodeURIComponent(cleaned)
}

// rewriteVMessPS updates the "ps" property while preserving exact JSON key insertion order.
func rewriteVMessPS(link string, fn func(ps string) (string, bool)) (string, bool) {
	b64Part := link[len("vmess://"):]
	raw, err := Base64ToUTF8(b64Part)
	if err != nil {
		return link, false
	}
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()
	tok, err := dec.Token()
	if err != nil {
		return link, false
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return link, false
	}
	obj := OrderedObject{}
	psVal := ""
	hasPS := false
	for dec.More() {
		kTok, err := dec.Token()
		if err != nil {
			return link, false
		}
		kStr, _ := kTok.(string)
		var val any
		if err := dec.Decode(&val); err != nil {
			return link, false
		}
		if kStr == "ps" {
			hasPS = true
			psVal = anyToString(val)
		}
		obj.Set(kStr, val)
	}
	newPS, changed := fn(psVal)
	if !changed {
		return link, false
	}
	if hasPS || newPS != "" {
		obj.Set("ps", newPS)
	}
	outBytes, err := obj.MarshalJSON()
	if err != nil {
		return link, false
	}
	return "vmess://" + UTF8ToBase64(string(outBytes)), true
}

// SetNodeName sets a new name on a node URI (modifying JSON ps for vmess://, remarks for ssr://, Remarks for v2rayn://, or #fragment for others).
func SetNodeName(nodeURL, newName string) string {
	trimmed := strings.TrimSpace(nodeURL)
	if trimmed == "" || strings.TrimSpace(newName) == "" {
		return nodeURL
	}
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "vmess://") {
		if next, ok := rewriteVMessPS(trimmed, func(_ string) (string, bool) {
			return newName, true
		}); ok {
			return next
		}
		return nodeURL
	}
	if strings.HasPrefix(lower, "ssr://") {
		return updateSSRRemarks(trimmed, func(_ string) string {
			return newName
		})
	}
	if IsV2raynURL(trimmed) {
		return RenameV2raynNodeURL(trimmed, newName)
	}
	base := trimmed
	if hIdx := strings.LastIndexByte(trimmed, '#'); hIdx != -1 {
		base = trimmed[:hIdx]
	}
	return base + "#" + JSEncodeURIComponent(newName)
}

// IsValidMihomoClientFingerprint reports whether fp is a valid Mihomo uTLS client fingerprint.
func IsValidMihomoClientFingerprint(fp string) bool {
	return validMihomoClientFingerprints[strings.ToLower(strings.TrimSpace(fp))]
}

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

var wgCidrRe = regexp.MustCompile(`^\[?([^\]]+)\]?(/\d+)$`)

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

// BytesToHexSHA256 converts bytes to lowercase SHA-256 hex digest.
func bytesToBuffer(b []byte) *bytes.Buffer {
	return bytes.NewBuffer(b)
}
