package core

import "strings"

// ParseURLToNodeIR parses a proxy URI into validated NodeIR.
func ParseURLToNodeIR(rawURL string, opts ParseNodeIROptions) *NodeIR {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return nil
	}
	ir := ParseURLToNodeIRRaw(trimmed)
	if ir == nil {
		return nil
	}
	if opts.ExtractMetadata && ir.Metadata == nil {
		meta := ExtractNodeMetadata(ir.Name)
		ir.Metadata = &meta
	}
	if opts.SourceURL != "" {
		ir.SourceURL = opts.SourceURL
	} else {
		ir.SourceURL = trimmed
	}
	if opts.Validate != nil && !*opts.Validate {
		return ir
	}
	if !ValidateNodeIR(ir) {
		return nil
	}
	return ir
}

// ParseURLsToNodeIRs batch-parses URLs into enhanced NodeIR slice.
func ParseURLsToNodeIRs(urls []string, opts BatchParseOptions) []*NodeIR {
	if len(urls) == 0 {
		return []*NodeIR{}
	}
	res := make([]*NodeIR, 0, len(urls))
	addEmoji := opts.AddFlagEmoji == nil || *opts.AddFlagEmoji
	for _, u := range urls {
		ir := ParseURLToNodeIR(u, ParseNodeIROptions{ExtractMetadata: true})
		if ir == nil {
			continue
		}
		if !IsVirtualInfoNode(ir) && IsLocalProxyEndpoint(ir) {
			continue
		}
		if opts.EnableTFO != nil {
			ir.TFO = BoolPtr(*opts.EnableTFO)
		}
		if opts.EnableUDP != nil {
			isNativeUDP := ir.Protocol == "hysteria2" || ir.Protocol == "tuic" || ir.Protocol == "hysteria" || ir.Protocol == "wireguard"
			if isNativeUDP {
				ir.UDP = BoolPtr(true)
			} else {
				ir.UDP = BoolPtr(*opts.EnableUDP)
			}
		}
		if opts.SkipCertVerify {
			if ir.TLS == nil {
				ir.TLS = &NodeIRTls{Enabled: false, Security: "none"}
			}
			ir.TLS.SkipCertVerify = BoolPtr(true)
		}
		if opts.SupportX25519mlkem768 != nil && ir.TLS != nil && ir.TLS.Reality != nil {
			if *opts.SupportX25519mlkem768 {
				ir.TLS.Reality.SupportX25519mlkem768 = BoolPtr(true)
			} else {
				ir.TLS.Reality.SupportX25519mlkem768 = nil
			}
		}
		if addEmoji && ir.Metadata != nil && ir.Metadata.Flag != "" && !hasEmojiRe.MatchString(ir.Name) {
			ir.Name = ir.Metadata.Flag + " " + ir.Name
		}
		res = append(res, ir)
	}
	return res
}

// ParseURLToNodeIRRaw dispatches URI parsing without schema validation or metadata extraction.
func ParseURLToNodeIRRaw(rawURL string) *NodeIR {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return nil
	}
	lower := strings.ToLower(trimmed)
	switch {
	case strings.HasPrefix(lower, "vless://"):
		return ParseVLESSURLToNodeIR(trimmed)
	case strings.HasPrefix(lower, "trojan://"):
		return ParseTrojanURLToNodeIR(trimmed)
	case strings.HasPrefix(lower, "vmess://"):
		return ParseVMessURLToNodeIR(trimmed)
	case strings.HasPrefix(lower, "ssr://"):
		return ParseSSRURLToNodeIR(trimmed)
	case strings.HasPrefix(lower, "ssd://"):
		return ParseSSDURLToNodeIR(trimmed)
	case strings.HasPrefix(lower, "ss://"):
		return ParseSSURLToNodeIR(trimmed)
	case strings.HasPrefix(lower, "hysteria2://") || strings.HasPrefix(lower, "hy2://"):
		return ParseHysteria2URLToNodeIR(trimmed)
	case strings.HasPrefix(lower, "hysteria://") || strings.HasPrefix(lower, "hy://"):
		return ParseHysteriaV1URLToNodeIR(trimmed)
	case strings.HasPrefix(lower, "tuic://"):
		return ParseTUICURLToNodeIR(trimmed)
	case strings.HasPrefix(lower, "snell://"):
		return ParseSnellURLToNodeIR(trimmed)
	case strings.HasPrefix(lower, "wireguard://") || strings.HasPrefix(lower, "wg://"):
		return ParseWireGuardURLToNodeIR(trimmed)
	case strings.HasPrefix(lower, "anytls://"):
		return ParseAnyTLSURLToNodeIR(trimmed)
	case strings.HasPrefix(lower, "https://"):
		return ParseHTTPSURLToNodeIR(trimmed, true)
	case strings.HasPrefix(lower, "http://"):
		return ParseHTTPSURLToNodeIR(trimmed, false)
	case strings.HasPrefix(lower, "socks5://") || strings.HasPrefix(lower, "socks://") || strings.HasPrefix(lower, "socks5-tls://"):
		return ParseSOCKS5URLToNodeIR(trimmed)
	case strings.HasPrefix(lower, "naive+https://"):
		return ParseNaiveURLToNodeIR(trimmed, "naive+https")
	case strings.HasPrefix(lower, "naive+quic://"):
		return ParseNaiveURLToNodeIR(trimmed, "naive+quic")
	case strings.HasPrefix(lower, "naive+http://"):
		return ParseNaiveURLToNodeIR(trimmed, "naive+http")
	}
	return nil
}

func parseAuthorityAndHost(rawURL string, schemeLen int) (userInfo, server string, port int) {
	body := rawURL[schemeLen:]
	if h := strings.IndexByte(body, '#'); h != -1 {
		body = body[:h]
	}
	if q := strings.IndexByte(body, '?'); q != -1 {
		body = body[:q]
	}
	atIdx := strings.LastIndexByte(body, '@')
	serverPart := body
	if atIdx != -1 {
		userInfo = body[:atIdx]
		serverPart = body[atIdx+1:]
	}
	server, port = ParseHostPort(serverPart)
	return userInfo, server, port
}

func splitUserPass(userInfo string) (string, string) {
	if userInfo == "" {
		return "", ""
	}
	colonIdx := strings.IndexByte(userInfo, ':')
	if colonIdx != -1 {
		return JSDecodeURIComponent(userInfo[:colonIdx]), JSDecodeURIComponent(userInfo[colonIdx+1:])
	}
	return JSDecodeURIComponent(userInfo), ""
}

func parseRealityOpts(params *QueryParams) *NodeIRReality {
	r := &NodeIRReality{}
	hasAny := false
	if pbk := params.GetOr("pbk"); pbk != "" {
		r.PublicKey = pbk
		hasAny = true
	}
	if sid := params.GetOr("sid"); sid != "" {
		r.ShortID = sid
		hasAny = true
	}
	if spx := params.GetOr("spx"); spx != "" {
		r.SpiderX = spx
		hasAny = true
	}
	sxm := firstNonEmptyQuery(params, "support-x25519mlkem768", "support_x25519mlkem768", "sxm")
	if sxm == "1" || sxm == "true" {
		r.SupportX25519mlkem768 = BoolPtr(true)
		hasAny = true
	}
	if !hasAny {
		return nil
	}
	return r
}

func firstNonEmptyQuery(params *QueryParams, keys ...string) string {
	for _, k := range keys {
		if v := params.GetOr(k); v != "" {
			return v
		}
	}
	return ""
}

func isTruthyQuery(params *QueryParams, keys ...string) bool {
	if params == nil {
		return false
	}
	for _, k := range keys {
		v := strings.TrimSpace(params.GetOr(k))
		if v == "1" || strings.EqualFold(v, "true") {
			return true
		}
	}
	return false
}
