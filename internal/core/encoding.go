package core

import (
	"encoding/base64"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

var (
	NodeProtocolRegex = regexp.MustCompile(`(?i)^(?:ss|ssr|ssd|vmess|vless|trojan|hysteria|hysteria2|hy|hy2|tuic|anytls|socks5|socks5-tls|socks|snell|naive\+https|naive\+quic|naive\+http|http|https|wireguard|wg)://`)

	digitsOnlyRe  = regexp.MustCompile(`^\d+$`)
	hasEmojiRe    = regexp.MustCompile(`([\x{1F1E6}-\x{1F1FF}]{2}|[\x{1F30D}-\x{1F30F}])`)
	multiSpaceRe  = regexp.MustCompile(`\s{2,}`)
	vlessIpv6Re   = regexp.MustCompile(`(?i)^[0-9a-f:]+$`)
	schemeMatchRe = regexp.MustCompile(`(?i)^([a-z0-9+.-]+)://`)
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

// DecodeAtobNormalized decodes standard/URL-safe base64 into a Latin-1 byte string.
func DecodeAtobNormalized(s string) (string, error) {
	normalized := NormalizeBase64String(strings.TrimSpace(s))
	b, err := base64.StdEncoding.DecodeString(normalized)
	if err != nil {
		return "", err
	}
	// Preserve each raw byte 1:1 as a rune (Latin-1 codepoint mapping).
	runes := make([]rune, len(b))
	for i, byt := range b {
		runes[i] = rune(byt)
	}
	return string(runes), nil
}

// Base64DecodeString decodes UTF-8 base64 payloads, falling back to Latin-1 byte decoding or the input.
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
	if !utf8.Valid(out) {
		return s, fmt.Errorf("URI malformed")
	}
	return string(out), nil
}

// JSDecodeURIComponent decodes percent sequences, returning original string if malformed.
func JSDecodeURIComponent(s string) string {
	dec, err := DecodeURIComponentStrict(s)
	if err != nil {
		return s
	}
	return dec
}

// QueryParams models ordered query parameters preserving insertion order.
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

// ParseHostPort parses host:port supporting [IPv6]:port and bare IPv6:port (defaults to port 443 when omitted).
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
