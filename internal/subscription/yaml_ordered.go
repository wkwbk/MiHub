package subscription

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// OrderedKV is a single key-value entry in an OrderedMap.
type OrderedKV struct {
	Key   string
	Value any
}

// OrderedMap preserves exact YAML/JSON key insertion order (matching JS Object property order).
type OrderedMap struct {
	Entries []OrderedKV
	index   map[string]int
}

func (m *OrderedMap) rebuildIndex() {
	if m == nil {
		return
	}
	idx := make(map[string]int, len(m.Entries))
	for i, e := range m.Entries {
		idx[e.Key] = i
	}
	m.index = idx
}

func (m *OrderedMap) lookupIndex(key string) (int, bool) {
	if m == nil || len(m.Entries) == 0 {
		return -1, false
	}
	if m.index == nil {
		m.rebuildIndex()
	}
	if i, ok := m.index[key]; ok && i >= 0 && i < len(m.Entries) && m.Entries[i].Key == key {
		return i, true
	}
	// Fallback rebuild in case callers mutated Entries directly
	m.rebuildIndex()
	if i, ok := m.index[key]; ok && i >= 0 && i < len(m.Entries) && m.Entries[i].Key == key {
		return i, true
	}
	return -1, false
}

// NewOrderedMap creates an OrderedMap initialized with optional key-value entries.
func NewOrderedMap(entries ...OrderedKV) *OrderedMap {
	cp := make([]OrderedKV, len(entries))
	copy(cp, entries)
	m := &OrderedMap{Entries: cp}
	if len(cp) > 0 {
		m.rebuildIndex()
	}
	return m
}

// Set appends a key or updates its value in place.
func (m *OrderedMap) Set(key string, val any) {
	if i, ok := m.lookupIndex(key); ok {
		m.Entries[i].Value = val
		return
	}
	if m.index == nil {
		m.index = make(map[string]int, len(m.Entries)+1)
	}
	m.index[key] = len(m.Entries)
	m.Entries = append(m.Entries, OrderedKV{Key: key, Value: val})
}

// Get retrieves the value for a key.
func (m *OrderedMap) Get(key string) (any, bool) {
	if i, ok := m.lookupIndex(key); ok {
		return m.Entries[i].Value, true
	}
	return nil, false
}

// Delete removes a key from the OrderedMap.
func (m *OrderedMap) Delete(key string) {
	i, ok := m.lookupIndex(key)
	if !ok {
		return
	}
	m.Entries = append(m.Entries[:i], m.Entries[i+1:]...)
	delete(m.index, key)
	for j := i; j < len(m.Entries); j++ {
		m.index[m.Entries[j].Key] = j
	}
}

// Clone shallow-copies the OrderedMap entries.
func (m *OrderedMap) Clone() *OrderedMap {
	if m == nil {
		return NewOrderedMap()
	}
	cp := make([]OrderedKV, len(m.Entries))
	copy(cp, m.Entries)
	out := &OrderedMap{Entries: cp}
	if m.index != nil {
		out.index = maps.Clone(m.index)
	} else if len(cp) > 0 {
		out.rebuildIndex()
	}
	return out
}

// MarshalJSON serializes OrderedMap preserving exact insertion order with HTML escaping disabled.
func (m *OrderedMap) MarshalJSON() ([]byte, error) {
	if m == nil {
		return []byte("null"), nil
	}
	var buf bytes.Buffer
	if err := writeOrderedJSONMap(&buf, m); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func writeOrderedJSONMap(buf *bytes.Buffer, m *OrderedMap) error {
	if m == nil {
		buf.WriteString("null")
		return nil
	}
	buf.WriteByte('{')
	for i, kv := range m.Entries {
		if i > 0 {
			buf.WriteByte(',')
		}
		writeJSONStringNoEscape(buf, kv.Key)
		buf.WriteByte(':')
		if err := writeOrderedJSONValue(buf, kv.Value); err != nil {
			return err
		}
	}
	buf.WriteByte('}')
	return nil
}

func writeOrderedJSONValue(buf *bytes.Buffer, v any) error {
	if v == nil {
		buf.WriteString("null")
		return nil
	}
	switch x := v.(type) {
	case *OrderedMap:
		return writeOrderedJSONMap(buf, x)
	case OrderedMap:
		return writeOrderedJSONMap(buf, &x)
	case []*OrderedMap:
		if x == nil {
			buf.WriteString("null")
			return nil
		}
		buf.WriteByte('[')
		for i, item := range x {
			if i > 0 {
				buf.WriteByte(',')
			}
			if err := writeOrderedJSONMap(buf, item); err != nil {
				return err
			}
		}
		buf.WriteByte(']')
		return nil
	case []string:
		if x == nil {
			buf.WriteString("null")
			return nil
		}
		buf.WriteByte('[')
		for i, s := range x {
			if i > 0 {
				buf.WriteByte(',')
			}
			writeJSONStringNoEscape(buf, s)
		}
		buf.WriteByte(']')
		return nil
	case []any:
		if x == nil {
			buf.WriteString("null")
			return nil
		}
		buf.WriteByte('[')
		for i, item := range x {
			if i > 0 {
				buf.WriteByte(',')
			}
			if err := writeOrderedJSONValue(buf, item); err != nil {
				return err
			}
		}
		buf.WriteByte(']')
		return nil
	case string:
		writeJSONStringNoEscape(buf, x)
		return nil
	case bool:
		if x {
			buf.WriteString("true")
		} else {
			buf.WriteString("false")
		}
		return nil
	case int:
		buf.WriteString(strconv.Itoa(x))
		return nil
	case int64:
		buf.WriteString(strconv.FormatInt(x, 10))
		return nil
	default:
		return encodeJSONNoEscapeTo(buf, v)
	}
}

const jsonHex = "0123456789abcdef"

func writeJSONStringNoEscape(buf *bytes.Buffer, s string) {
	buf.WriteByte('"')
	start := 0
	for i := 0; i < len(s); {
		if b := s[i]; b < utf8.RuneSelf {
			if b >= 0x20 && b != '\\' && b != '"' {
				i++
				continue
			}
			if start < i {
				buf.WriteString(s[start:i])
			}
			switch b {
			case '\\', '"':
				buf.WriteByte('\\')
				buf.WriteByte(b)
			case '\n':
				buf.WriteString(`\n`)
			case '\r':
				buf.WriteString(`\r`)
			case '\t':
				buf.WriteString(`\t`)
			default:
				buf.WriteString(`\u00`)
				buf.WriteByte(jsonHex[b>>4])
				buf.WriteByte(jsonHex[b&0x0f])
			}
			i++
			start = i
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 1 {
			if start < i {
				buf.WriteString(s[start:i])
			}
			buf.WriteString(`\ufffd`)
			i += size
			start = i
			continue
		}
		if r == '\u2028' || r == '\u2029' {
			if start < i {
				buf.WriteString(s[start:i])
			}
			buf.WriteString(`\u202`)
			buf.WriteByte(jsonHex[r&0x0f])
			i += size
			start = i
			continue
		}
		i += size
	}
	if start < len(s) {
		buf.WriteString(s[start:])
	}
	buf.WriteByte('"')
}

func encodeJSONNoEscapeTo(buf *bytes.Buffer, v any) error {
	var tmp bytes.Buffer
	enc := json.NewEncoder(&tmp)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return err
	}
	b := tmp.Bytes()
	if len(b) > 0 && b[len(b)-1] == '\n' {
		b = b[:len(b)-1]
	}
	buf.Write(b)
	return nil
}

// MarshalJSONOrdered serializes v to indented JSON (2 spaces) without HTML escaping and preserves OrderedMap key order.
func MarshalJSONOrdered(v any) (string, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return "", err
	}
	return buf.String(), nil
}

// YAMLMarshalOpts configures ordered YAML rendering matching js-yaml formatting.
type YAMLMarshalOpts struct {
	ForceQuotes bool
}

var (
	yamlIntRe   = regexp.MustCompile(`^[-+]?(?:0|[1-9][0-9]*)$`)
	yamlFloatRe = regexp.MustCompile(`^[-+]?(?:\.[0-9]+|[0-9]+(?:\.[0-9]*)?)(?:[eE][-+]?[0-9]+)?$`)
	yamlHexOct  = regexp.MustCompile(`^0[xXoObB][0-9a-fA-F_]+$`)
	yamlBoolRe  = regexp.MustCompile(`^(?:y|Y|yes|Yes|YES|n|N|no|No|NO|true|True|TRUE|false|False|FALSE|on|On|ON|off|Off|OFF|null|Null|NULL|~)$`)
)

func needsYAMLQuotes(s string, isKey bool, forceQuotes bool) bool {
	if s == "" {
		return true
	}
	if forceQuotes && !isKey {
		return true
	}
	// Leading/trailing whitespace or control characters
	if s[0] == ' ' || s[len(s)-1] == ' ' || s[0] == '\t' || s[len(s)-1] == '\t' {
		return true
	}
	for _, r := range s {
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f) {
			return true
		}
	}
	// Indicator characters at start
	switch s[0] {
	case '-', '?', ':':
		if len(s) == 1 || s[1] == ' ' {
			return true
		}
		if s[0] == ':' {
			return true
		}
	case ',', '[', ']', '{', '}', '#', '&', '*', '!', '|', '>', '\'', '"', '%', '@', '`':
		return true
	}
	// Plain scalar forbidden substrings: `: `, ` #`, trailing `:` (in keys or flow), `#` inside keys
	if strings.Contains(s, ": ") || strings.Contains(s, ":\t") || strings.HasSuffix(s, ":") {
		return true
	}
	if strings.Contains(s, " #") || strings.Contains(s, "\t#") {
		return true
	}
	if isKey && strings.ContainsAny(s, "?[]{},#|>%@`\"'") {
		return true
	}
	// Reserved YAML keywords or numbers that would parse as non-string if unquoted
	if yamlBoolRe.MatchString(s) || yamlIntRe.MatchString(s) || yamlFloatRe.MatchString(s) || yamlHexOct.MatchString(s) {
		return true
	}
	return false
}

func needsYAMLDoubleQuotes(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f) || r == '\u2028' || r == '\u2029' {
			return true
		}
	}
	return false
}

func formatYAMLDoubleQuoted(s string) string {
	var buf strings.Builder
	buf.Grow(len(s) + 8)
	buf.WriteByte('"')
	for _, r := range s {
		switch r {
		case '\\':
			buf.WriteString(`\\`)
		case '"':
			buf.WriteString(`\"`)
		case '\x00':
			buf.WriteString(`\0`)
		case '\a':
			buf.WriteString(`\a`)
		case '\b':
			buf.WriteString(`\b`)
		case '\t':
			buf.WriteString(`\t`)
		case '\n':
			buf.WriteString(`\n`)
		case '\v':
			buf.WriteString(`\v`)
		case '\f':
			buf.WriteString(`\f`)
		case '\r':
			buf.WriteString(`\r`)
		case '\x1b':
			buf.WriteString(`\e`)
		case '\u2028':
			buf.WriteString(`\u2028`)
		case '\u2029':
			buf.WriteString(`\u2029`)
		default:
			if r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f) {
				fmt.Fprintf(&buf, `\x%02x`, r)
			} else {
				buf.WriteRune(r)
			}
		}
	}
	buf.WriteByte('"')
	return buf.String()
}

func formatYAMLScalarString(s string, isKey bool, opts YAMLMarshalOpts) string {
	if needsYAMLDoubleQuotes(s) {
		return formatYAMLDoubleQuoted(s)
	}
	if !needsYAMLQuotes(s, isKey, opts.ForceQuotes) {
		return s
	}
	// Note: js-yaml 4 emits single quotes '...' even when quotingType:'"' is set
	// for forceQuotes:true / minimal quotes in BOTH Clash and Egern golden fixtures.
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

func isYAMLCollection(v any) (isMap bool, isSlice bool, length int) {
	if v == nil {
		return false, false, 0
	}
	switch x := v.(type) {
	case string, bool, int, int64, float64:
		return false, false, 0
	case *OrderedMap:
		if x == nil {
			return false, false, 0
		}
		return true, false, len(x.Entries)
	case OrderedMap:
		return true, false, len(x.Entries)
	case map[string]any:
		return true, false, len(x)
	case map[string]string:
		return true, false, len(x)
	case map[string]int:
		return true, false, len(x)
	case []string:
		return false, true, len(x)
	case []int:
		return false, true, len(x)
	case []int64:
		return false, true, len(x)
	case []float64:
		return false, true, len(x)
	case []bool:
		return false, true, len(x)
	case []*OrderedMap:
		return false, true, len(x)
	case []OrderedMap:
		return false, true, len(x)
	case []map[string]any:
		return false, true, len(x)
	case []any:
		return false, true, len(x)
	}
	return false, false, 0
}

func writeYAMLStringKeyMap[V any](buf *bytes.Buffer, m map[string]V, indent int, fromSeq bool, opts YAMLMarshalOpts) {
	if len(m) == 0 {
		buf.WriteString("{}")
		return
	}
	keys := slices.Sorted(maps.Keys(m))
	entries := make([]OrderedKV, len(keys))
	for i, k := range keys {
		entries[i] = OrderedKV{Key: k, Value: m[k]}
	}
	writeYAMLMapping(buf, entries, indent, fromSeq, opts)
}

func writeYAMLSequenceSlice[T any](buf *bytes.Buffer, items []T, indent int, opts YAMLMarshalOpts) {
	if len(items) == 0 {
		buf.WriteString("[]")
		return
	}
	for i, elem := range items {
		if i > 0 {
			buf.WriteByte('\n')
			writeSpaces(buf, indent)
		}
		writeYAMLSequenceElem(buf, elem, indent, opts)
	}
}

func writeYAMLValue(buf *bytes.Buffer, v any, indent int, fromSeq bool, opts YAMLMarshalOpts) {
	if v == nil {
		buf.WriteString("null")
		return
	}
	switch x := v.(type) {
	case *OrderedMap:
		if x == nil || len(x.Entries) == 0 {
			buf.WriteString("{}")
			return
		}
		writeYAMLMapping(buf, x.Entries, indent, fromSeq, opts)
		return
	case OrderedMap:
		if len(x.Entries) == 0 {
			buf.WriteString("{}")
			return
		}
		writeYAMLMapping(buf, x.Entries, indent, fromSeq, opts)
		return
	case map[string]any:
		writeYAMLStringKeyMap(buf, x, indent, fromSeq, opts)
		return
	case map[string]string:
		writeYAMLStringKeyMap(buf, x, indent, fromSeq, opts)
		return
	case map[string]int:
		writeYAMLStringKeyMap(buf, x, indent, fromSeq, opts)
		return
	case string:
		buf.WriteString(formatYAMLScalarString(x, false, opts))
		return
	case bool:
		if x {
			buf.WriteString("true")
		} else {
			buf.WriteString("false")
		}
		return
	case int:
		buf.WriteString(strconv.Itoa(x))
		return
	case int64:
		buf.WriteString(strconv.FormatInt(x, 10))
		return
	case float64:
		if math.IsNaN(x) {
			buf.WriteString(".nan")
		} else if math.IsInf(x, 1) {
			buf.WriteString(".inf")
		} else if math.IsInf(x, -1) {
			buf.WriteString("-.inf")
		} else if x == float64(int64(x)) {
			buf.WriteString(strconv.FormatInt(int64(x), 10))
		} else {
			buf.WriteString(strconv.FormatFloat(x, 'g', -1, 64))
		}
		return
	case []string:
		if len(x) == 0 {
			buf.WriteString("[]")
			return
		}
		for i, elem := range x {
			if i > 0 {
				buf.WriteByte('\n')
				writeSpaces(buf, indent)
			}
			buf.WriteString("- ")
			buf.WriteString(formatYAMLScalarString(elem, false, opts))
		}
		return
	case []*OrderedMap:
		if len(x) == 0 {
			buf.WriteString("[]")
			return
		}
		for i, elem := range x {
			if i > 0 {
				buf.WriteByte('\n')
				writeSpaces(buf, indent)
			}
			if elem != nil && len(elem.Entries) > 0 {
				buf.WriteString("- ")
				writeYAMLMapping(buf, elem.Entries, indent+2, true, opts)
			} else {
				buf.WriteString("- {}")
			}
		}
		return
	case []int:
		writeYAMLSequenceSlice(buf, x, indent, opts)
		return
	case []int64:
		writeYAMLSequenceSlice(buf, x, indent, opts)
		return
	case []float64:
		writeYAMLSequenceSlice(buf, x, indent, opts)
		return
	case []bool:
		writeYAMLSequenceSlice(buf, x, indent, opts)
		return
	case []OrderedMap:
		writeYAMLSequenceSlice(buf, x, indent, opts)
		return
	case []map[string]any:
		writeYAMLSequenceSlice(buf, x, indent, opts)
		return
	case []any:
		writeYAMLSequenceSlice(buf, x, indent, opts)
		return
	}

	buf.WriteString(formatYAMLScalarString(fmt.Sprintf("%v", v), false, opts))
}

func writeYAMLSequenceElem(buf *bytes.Buffer, elem any, indent int, opts YAMLMarshalOpts) {
	isM, isS, ln := isYAMLCollection(elem)
	if isS && ln > 0 {
		buf.WriteString("-\n")
		writeSpaces(buf, indent+2)
		writeYAMLValue(buf, elem, indent+2, true, opts)
	} else if isM && ln > 0 {
		buf.WriteString("- ")
		writeYAMLValue(buf, elem, indent+2, true, opts)
	} else {
		buf.WriteString("- ")
		writeYAMLValue(buf, elem, indent+2, false, opts)
	}
}

func writeSpaces(buf *bytes.Buffer, n int) {
	for i := 0; i < n; i++ {
		buf.WriteByte(' ')
	}
}

func writeYAMLMapping(buf *bytes.Buffer, entries []OrderedKV, indent int, firstLineInline bool, opts YAMLMarshalOpts) {
	for i, kv := range entries {
		if i > 0 {
			buf.WriteByte('\n')
			writeSpaces(buf, indent)
		} else if !firstLineInline && indent > 0 {
			// Caller already positioned cursor at indent 0 or after newline+indent
		}
		buf.WriteString(formatYAMLScalarString(kv.Key, true, opts))
		isM, isS, ln := isYAMLCollection(kv.Value)
		if (isM || isS) && ln > 0 {
			buf.WriteString(":\n")
			writeSpaces(buf, indent+2)
			writeYAMLValue(buf, kv.Value, indent+2, false, opts)
		} else {
			buf.WriteString(": ")
			writeYAMLValue(buf, kv.Value, indent+2, false, opts)
		}
	}
}

// MarshalYAML renders any value (OrderedMap, slices, scalars, maps) with 2-space indent,
// infinite line width (no 80-col wrapping), raw UTF-8 emojis, and js-yaml scalar quoting.
func MarshalYAML(v any, opts YAMLMarshalOpts) (string, error) {
	var buf bytes.Buffer
	writeYAMLValue(&buf, v, 0, false, opts)
	buf.WriteByte('\n')
	return buf.String(), nil
}

// projectMapByKeyOrder converts an unordered map[string]any into an OrderedMap following exact JS insertion order,
// appending any trailing unknown keys alphabetically at the end.
func projectMapByKeyOrder(src map[string]any, preferredOrder []string) *OrderedMap {
	om := NewOrderedMap()
	if src == nil {
		return om
	}
	seen := make(map[string]bool, len(src))
	for _, k := range preferredOrder {
		if v, ok := src[k]; ok {
			om.Set(k, v)
			seen[k] = true
		}
	}
	var extras []string
	for k := range src {
		if !seen[k] {
			extras = append(extras, k)
		}
	}
	slices.Sort(extras)
	for _, k := range extras {
		om.Set(k, src[k])
	}
	return om
}

var clashProxyTopKeyOrder = []string{
	"name", "type", "server", "port",
	"udp", "tfo", "dialer-proxy", "interface-name", "ip-version",
	"uuid", "password", "auth", "username", "cipher", "alterId",
	"psk", "token", "private-key", "public-key", "pre-shared-key", "preshared-key",
	"flow", "encryption",
	"network", "ws-opts", "grpc-opts", "h2-opts", "http-opts", "quic-opts", "httpupgrade-opts", "xhttp-opts",
	"tls", "servername", "sni", "alpn", "skip-cert-verify",
	"client-fingerprint", "fingerprint", "pinnedPeerCertSha256", "disable-sni",
	"reality-opts", "ech-opts",
	// ss
	"plugin", "plugin-opts",
	// ssr
	"protocol", "obfs", "obfs-param", "protocol-param", "group", "udpport",
	// hy2 / hy
	"obfs-password", "ports", "hop-interval", "up", "down", "fast-open", "handshake-timeout", "realm-opts",
	// tuic
	"congestion-controller", "udp-relay-mode", "udp-over-stream", "zero-rtt-handshake", "reduce-rtt",
	"heartbeat", "heartbeat-interval", "request-timeout", "cwnd", "bbr-profile",
	"max-udp-relay-packet-size", "max-open-streams",
	// snell
	"version", "reuse", "obfs-opts", "ecn",
	// anytls / naive
	"padding", "extra-headers", "quic", "scheme",
	// wireguard
	"ip", "ipv6", "allowed-ips", "reserved", "mtu", "dns", "persistent-keepalive", "remote-dns-resolve",
	// mieru
	"transport", "multiplexing", "handshake-mode", "profile",
}

// ClashProxyToOrderedMap converts a Clash proxy map[string]any into an OrderedMap
// preserving deterministic key insertion order for nested transport/reality/xhttp sub-maps.
func ClashProxyToOrderedMap(p map[string]any) *OrderedMap {
	om := projectMapByKeyOrder(p, clashProxyTopKeyOrder)
	if ws, ok := om.Get("ws-opts"); ok {
		if m, ok := ws.(map[string]any); ok {
			om.Set("ws-opts", projectMapByKeyOrder(m, []string{"path", "headers"}))
		}
	}
	if xh, ok := om.Get("xhttp-opts"); ok {
		if m, ok := xh.(map[string]any); ok {
			xom := projectMapByKeyOrder(m, []string{
				"mode", "path", "host", "headers",
				"x-padding-bytes", "no-grpchdr", "no-grpc-header", "no-sse-header",
				"sc-max-each-post-bytes", "sc-min-posts-interval-ms", "sc-max-buffered-posts",
				"reuse-settings", "download-settings",
			})
			if rs, ok := xom.Get("reuse-settings"); ok {
				if rsm, ok := rs.(map[string]any); ok {
					xom.Set("reuse-settings", projectMapByKeyOrder(rsm, []string{
						"max-concurrency", "max-connections", "c-max-reuse-times",
						"h-max-request-times", "h-max-reusable-secs", "h-keep-alive-period",
					}))
				}
			}
			if ds, ok := xom.Get("download-settings"); ok {
				if dsm, ok := ds.(map[string]any); ok {
					dom := projectMapByKeyOrder(dsm, []string{
						"server", "port", "tls", "servername", "reality-opts",
						"client-fingerprint", "alpn", "skip-cert-verify",
						"path", "host", "headers", "mode",
					})
					if dro, ok := dom.Get("reality-opts"); ok {
						if drom, ok := dro.(map[string]any); ok {
							dom.Set("reality-opts", projectMapByKeyOrder(drom, []string{"public-key", "short-id"}))
						}
					}
					xom.Set("download-settings", dom)
				}
			}
			om.Set("xhttp-opts", xom)
		}
	}
	if ro, ok := om.Get("reality-opts"); ok {
		if m, ok := ro.(map[string]any); ok {
			om.Set("reality-opts", projectMapByKeyOrder(m, []string{
				"public-key", "short-id", "spider-x", "support-x25519mlkem768", "mldsa65-verify",
			}))
		}
	}
	if po, ok := om.Get("plugin-opts"); ok {
		if m, ok := po.(map[string]any); ok {
			om.Set("plugin-opts", projectMapByKeyOrder(m, []string{
				"mode", "tls", "mux", "host", "path", "skip-cert-verify", "headers",
			}))
		}
	}
	if oo, ok := om.Get("obfs-opts"); ok {
		if m, ok := oo.(map[string]any); ok {
			om.Set("obfs-opts", projectMapByKeyOrder(m, []string{"mode", "host"}))
		}
	}
	if eo, ok := om.Get("ech-opts"); ok {
		if m, ok := eo.(map[string]any); ok {
			om.Set("ech-opts", projectMapByKeyOrder(m, []string{"enable", "config", "query-server-name"}))
		}
	}
	return om
}
