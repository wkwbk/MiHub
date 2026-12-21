package core

import (
	"encoding/json"
	"regexp"
	"strings"
)

const virtualInfoNodePassword = "00000000-0000-0000-0000-000000000000"

var (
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
	loopbackV4Re  = regexp.MustCompile(`^127(?:\.\d{1,3}){3}$`)
	loopbackV6Re  = regexp.MustCompile(`^::ffff:127(?:\.\d{1,3}){3}$`)
	virtualInfoRe = regexp.MustCompile(`(?:流量剩余|到期时间|您的订阅已到期)`)
	hasAnyFlagRe  = regexp.MustCompile(`[\x{1F1E6}-\x{1F1FF}]{2}|\x{1F3F4}[\x{E0061}-\x{E007A}]{2,}\x{E007F}|[\x{1F30D}-\x{1F30F}]`)
	colonEncRe    = regexp.MustCompile(`(?i)%3a`)
)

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

// IsLocalProxyEndpoint checks whether a NodeIR targets localhost/0.0.0.0/loopback.
func IsLocalProxyEndpoint(ir *NodeIR) bool {
	if ir == nil {
		return false
	}
	return isLocalHost(ir.Server)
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
	trimmed = FixNodeUrlEncoding(trimmed)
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

// FixSSEncoding repairs double-encoded Shadowsocks userinfo while preserving valid Base64 or plain method:password.
func FixSSEncoding(link string) string {
	trimmed := strings.TrimSpace(link)
	if !strings.HasPrefix(strings.ToLower(trimmed), "ss://") {
		return link
	}
	rest := trimmed[len("ss://"):]
	atIdx := strings.LastIndexByte(rest, '@')
	if atIdx == -1 {
		return link
	}
	userInfo := rest[:atIdx]
	suffix := rest[atIdx:]
	if strings.Contains(userInfo, "%25") {
		if dec, err := DecodeURIComponentStrict(userInfo); err == nil {
			userInfo = dec
		}
	}
	if strings.Contains(strings.ToLower(userInfo), "%3a") {
		userInfo = colonEncRe.ReplaceAllString(userInfo, ":")
	}
	return "ss://" + userInfo + suffix
}

// FixNodeUrlEncoding repairs double-encoded userinfo and stale Snell parameters on proxy share URLs.
func FixNodeUrlEncoding(link string) string {
	trimmed := strings.TrimSpace(link)
	if trimmed == "" {
		return link
	}
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "vmess://") || strings.HasPrefix(lower, "ssr://") {
		return trimmed
	}
	if strings.HasPrefix(lower, "ss://") {
		return FixSSEncoding(trimmed)
	}
	protoEnd := strings.Index(trimmed, "://")
	if protoEnd == -1 {
		return trimmed
	}
	proto := lower[:protoEnd]
	rest := trimmed[protoEnd+3:]
	authEnd := strings.IndexAny(rest, "/?#")
	auth := rest
	tail := ""
	if authEnd != -1 {
		auth = rest[:authEnd]
		tail = rest[authEnd:]
	}
	if atIdx := strings.LastIndexByte(auth, '@'); atIdx != -1 {
		ui := auth[:atIdx]
		hostPort := auth[atIdx:]
		if strings.Contains(ui, "%25") {
			if dec, err := DecodeURIComponentStrict(ui); err == nil {
				ui = dec
			}
		}
		if proto == "trojan" || proto == "vless" || proto == "hysteria2" || proto == "hy2" || proto == "tuic" || proto == "socks5" || proto == "anytls" || strings.HasPrefix(proto, "naive+") {
			if strings.Contains(strings.ToLower(ui), "%3a") {
				ui = colonEncRe.ReplaceAllString(ui, ":")
			}
		}
		trimmed = trimmed[:protoEnd+3] + ui + hostPort + tail
	}
	if proto == "snell" && strings.Contains(trimmed, "ecn=") {
		if qIdx := strings.IndexByte(trimmed, '?'); qIdx != -1 {
			hIdx := strings.IndexByte(trimmed[qIdx:], '#')
			qs := trimmed[qIdx+1:]
			frag := ""
			if hIdx != -1 {
				qs = trimmed[qIdx+1 : qIdx+hIdx]
				frag = trimmed[qIdx+hIdx:]
			}
			qp := ParseQueryString(qs)
			qp.Delete("ecn")
			newQS := qp.String()
			if newQS != "" {
				trimmed = trimmed[:qIdx+1] + newQS + frag
			} else {
				trimmed = trimmed[:qIdx] + frag
			}
		}
	}
	return trimmed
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

// rewriteVMessPS updates the "ps" property while preserving exact JSON key insertion order.
func rewriteVMessPS(link string, fn func(ps string) (string, bool)) (string, bool) {
	b64Part := link[len("vmess://"):]
	if hIdx := strings.IndexByte(b64Part, '#'); hIdx != -1 {
		b64Part = b64Part[:hIdx]
	}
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

// SetNodeName sets a new name on a node URI (modifying JSON ps for vmess://, remarks for ssr://, or #fragment for others).
func SetNodeName(nodeURL, newName string) string {
	trimmed := strings.TrimSpace(nodeURL)
	cleanName := strings.TrimSpace(strings.NewReplacer("\r", "", "\n", "").Replace(newName))
	if trimmed == "" || cleanName == "" {
		return nodeURL
	}
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "vmess://") {
		if next, ok := rewriteVMessPS(trimmed, func(_ string) (string, bool) {
			return cleanName, true
		}); ok {
			return next
		}
		base := trimmed
		if hIdx := strings.LastIndexByte(trimmed, '#'); hIdx != -1 {
			base = trimmed[:hIdx]
		}
		return base + "#" + JSEncodeURIComponent(cleanName)
	}
	if strings.HasPrefix(lower, "ssr://") {
		return updateSSRRemarks(trimmed, func(_ string) string {
			return cleanName
		})
	}
	base := trimmed
	if hIdx := strings.LastIndexByte(trimmed, '#'); hIdx != -1 {
		base = trimmed[:hIdx]
	}
	return base + "#" + JSEncodeURIComponent(cleanName)
}

// IsValidMihomoClientFingerprint reports whether fp is a valid Mihomo uTLS client fingerprint.
func IsValidMihomoClientFingerprint(fp string) bool {
	return validMihomoClientFingerprints[strings.ToLower(strings.TrimSpace(fp))]
}
