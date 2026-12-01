package core

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var (
	v2raynSchemeRe  = regexp.MustCompile(`(?i)^v2rayn://([a-z0-9+.-]+)/(.+)$`)
	explicitPortBRe = regexp.MustCompile(`\]:\d+$`)
	explicitPortHRe = regexp.MustCompile(`:\d+$`)
	pemHeaderRe     = regexp.MustCompile(`-----[^-]+-----`)
	nonB64CharRe    = regexp.MustCompile(`[^A-Za-z0-9+/=_-]`)
	nonStdB64CharRe = regexp.MustCompile(`[^A-Za-z0-9+/=]`)
)

// ParseURLToNodeIR parses a proxy URI into validated NodeIR matching TS parseUrlToNodeIR.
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

// ParseTextToNodeIRs extracts valid node URLs from arbitrary text and converts to NodeIR slice.
func ParseTextToNodeIRs(text string, opts BatchParseOptions) []*NodeIR {
	return ParseURLsToNodeIRs(ExtractValidNodes(text), opts)
}

// ParseURLToNodeIRRaw dispatches URI parsing without Zod validation or metadata extraction.
func ParseURLToNodeIRRaw(rawURL string) *NodeIR {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return nil
	}
	lower := strings.ToLower(trimmed)
	switch {
	case strings.HasPrefix(lower, "v2rayn://"):
		return ParseV2raynURLToNodeIR(trimmed)
	case strings.HasPrefix(lower, "mierus://") || strings.HasPrefix(lower, "mieru://"):
		return ParseMierusURLToNodeIR(trimmed)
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

// ParseHTTPSURLToNodeIR parses http:// or https:// proxy URLs.
func ParseHTTPSURLToNodeIR(rawURL string, isTLS bool) *NodeIR {
	prefixLen := 7
	if isTLS {
		prefixLen = 8
	}
	if len(rawURL) < prefixLen {
		return nil
	}
	body := rawURL[prefixLen:]
	if h := strings.IndexByte(body, '#'); h != -1 {
		body = body[:h]
	}
	if q := strings.IndexByte(body, '?'); q != -1 {
		body = body[:q]
	}
	atIdx := strings.LastIndexByte(body, '@')
	userInfo := ""
	serverPart := body
	if atIdx != -1 {
		userInfo = body[:atIdx]
		serverPart = body[atIdx+1:]
	}
	defaultPort := 80
	if isTLS {
		defaultPort = 443
	}
	authority := serverPart
	if sl := strings.IndexByte(serverPart, '/'); sl != -1 {
		authority = serverPart[:sl]
	}
	hasExplicitPort := explicitPortHRe.MatchString(authority)
	if strings.HasPrefix(authority, "[") {
		hasExplicitPort = explicitPortBRe.MatchString(authority)
	}
	server, parsedPort := ParseHostPort(serverPart)
	port := defaultPort
	if hasExplicitPort {
		port = parsedPort
	}
	if server == "" || port < 1 || port > 65535 {
		return nil
	}

	params := ParseQueryParams(rawURL)
	name := ExtractName(rawURL)
	if name == "" {
		name = "HTTPS-" + server
	}
	username, password := splitUserPass(userInfo)

	sec := "none"
	if isTLS {
		sec = "tls"
	}
	tls := &NodeIRTls{Enabled: isTLS, Security: sec}
	if sni := firstNonEmptyQuery(params, "sni", "peer"); sni != "" {
		tls.SNI = StrPtr(sni)
	}
	if params.GetOr("allowInsecure") == "1" || params.GetOr("insecure") == "1" {
		tls.SkipCertVerify = BoolPtr(true)
	}
	proto := "http"
	if isTLS {
		proto = "https"
	}
	return &NodeIR{
		Name:      name,
		Protocol:  proto,
		Server:    server,
		Port:      port,
		UDP:       BoolPtr(false),
		Auth:      &NodeIRAuth{Username: username, Password: password},
		Transport: &NodeIRTransport{Type: "tcp"},
		TLS:       tls,
	}
}

// ParseSOCKS5URLToNodeIR parses socks5://, socks://, or socks5-tls:// URIs.
func ParseSOCKS5URLToNodeIR(rawURL string) *NodeIR {
	idx := strings.Index(rawURL, "://")
	if idx == -1 {
		return nil
	}
	scheme := strings.ToLower(rawURL[:idx])
	userInfo, server, port := parseAuthorityAndHost(rawURL, idx+3)
	if server == "" || port < 1 || port > 65535 {
		return nil
	}
	params := ParseQueryParams(rawURL)
	name := ExtractName(rawURL)
	if name == "" {
		name = "SOCKS5-" + server
	}
	username, password := splitUserPass(userInfo)
	useTLS := scheme == "socks5-tls" || params.GetOr("tls") == "1" || params.GetOr("tls") == "true" || params.GetOr("secure") == "1"
	sec := "none"
	if useTLS {
		sec = "tls"
	}
	tls := &NodeIRTls{Enabled: useTLS, Security: sec}
	if sni := firstNonEmptyQuery(params, "sni", "peer"); sni != "" {
		tls.SNI = StrPtr(sni)
	}
	if params.GetOr("allowInsecure") == "1" || params.GetOr("insecure") == "1" {
		tls.SkipCertVerify = BoolPtr(true)
	}
	var pp map[string]any
	if useTLS {
		pp = map[string]any{"socksTls": true}
	}
	return &NodeIR{
		Name:           name,
		Protocol:       "socks5",
		Server:         server,
		Port:           port,
		UDP:            BoolPtr(false),
		Auth:           &NodeIRAuth{Username: username, Password: password},
		Transport:      &NodeIRTransport{Type: "tcp"},
		TLS:            tls,
		ProtocolParams: pp,
	}
}

func parseSSPlugin(pluginStr string) (string, map[string]any) {
	if pluginStr == "" {
		return "", nil
	}
	parts := strings.Split(pluginStr, ";")
	name := parts[0]
	opts := make(map[string]any)
	for i := 1; i < len(parts); i++ {
		item := parts[i]
		if item == "" {
			continue
		}
		eq := strings.IndexByte(item, '=')
		if eq == -1 {
			opts[item] = true
			continue
		}
		k := item[:eq]
		v := item[eq+1:]
		v = strings.ReplaceAll(v, `\=`, "=")
		v = strings.ReplaceAll(v, `\;`, ";")
		v = strings.ReplaceAll(v, `\?`, "?")
		v = strings.ReplaceAll(v, `\:`, ":")
		switch {
		case v == "true" || (k == "mux" && v == "1"):
			opts[k] = true
		case v == "false" || (k == "mux" && v == "0"):
			opts[k] = false
		default:
			opts[k] = v
		}
	}
	return name, opts
}

// ParseSSURLToNodeIR parses SIP002 or legacy ss:// URIs.
func ParseSSURLToNodeIR(rawURL string) *NodeIR {
	if len(rawURL) < 5 {
		return nil
	}
	body := rawURL[5:]
	name := ExtractName(rawURL)
	params := ParseQueryParams(rawURL)
	if h := strings.IndexByte(body, '#'); h != -1 {
		body = body[:h]
	}
	if q := strings.IndexByte(body, '?'); q != -1 {
		body = body[:q]
	}

	var method, password, server string
	var port int
	if at := strings.LastIndexByte(body, '@'); at != -1 {
		userInfo := body[:at]
		serverPart := body[at+1:]
		dec, err := DecodeAtobNormalized(userInfo)
		if err != nil {
			dec = userInfo
		}
		if col := strings.IndexByte(dec, ':'); col != -1 {
			method = dec[:col]
			password = dec[col+1:]
		}
		server, port = ParseHostPort(serverPart)
	} else {
		dec, err := DecodeAtobNormalized(body)
		if err != nil {
			return nil
		}
		if atIdx := strings.LastIndexByte(dec, '@'); atIdx != -1 {
			up := dec[:atIdx]
			sp := dec[atIdx+1:]
			if col := strings.IndexByte(up, ':'); col != -1 {
				method = up[:col]
				password = up[col+1:]
			}
			server, port = ParseHostPort(sp)
		}
	}
	if method == "" || password == "" || server == "" || port < 1 || port > 65535 {
		return nil
	}

	tls := &NodeIRTls{Enabled: false, Security: "none"}
	pp := make(map[string]any)
	if pluginStr, ok := params.Get("plugin"); ok && pluginStr != "" {
		pName, pOpts := parseSSPlugin(pluginStr)
		if pName != "" || pOpts != nil {
			pp["plugin"] = pName
			pp["pluginOpts"] = pOpts
			if obfsMode, ok := params.Get("obfs"); ok && obfsMode != "" {
				pOpts["mode"] = obfsMode
			}
			if obfsHost, ok := params.Get("obfs-host"); ok && obfsHost != "" {
				pOpts["host"] = obfsHost
			}
			modeStr, _ := pOpts["mode"].(string)
			secStr, _ := pOpts["security"].(string)
			tlsBool, _ := pOpts["tls"].(bool)
			if tlsBool || strings.Contains(modeStr, "tls") || secStr == "tls" {
				tls.Enabled = true
				tls.Security = "tls"
			}
			if hostStr, ok := pOpts["host"].(string); ok && hostStr != "" {
				tls.SNI = StrPtr(hostStr)
			}
		}
	}

	if name == "" {
		name = "SS-" + server
	}
	ir := &NodeIR{
		Name:      name,
		Protocol:  "ss",
		Server:    server,
		Port:      port,
		Auth:      &NodeIRAuth{Cipher: method, Password: password},
		Transport: &NodeIRTransport{Type: "tcp"},
		TLS:       tls,
	}
	if len(pp) > 0 {
		ir.ProtocolParams = pp
	}
	return ir
}

// ParseSSRURLToNodeIR parses ssr:// URIs.
func ParseSSRURLToNodeIR(rawURL string) *NodeIR {
	if len(rawURL) < 6 {
		return nil
	}
	decoded := Base64DecodeString(rawURL[6:])
	mainParts := strings.Split(decoded, ":")
	if len(mainParts) < 6 {
		return nil
	}
	server := mainParts[0]
	port, err := parseLeadingInt(mainParts[1])
	if err != nil || server == "" || port < 1 || port > 65535 {
		return nil
	}
	ssrProtocol := mainParts[2]
	cipher := mainParts[3]
	obfs := mainParts[4]
	passwordPart := strings.Join(mainParts[5:], ":")
	pwEnd := strings.IndexByte(passwordPart, '/')
	pwB64 := passwordPart
	if pwEnd != -1 {
		pwB64 = passwordPart[:pwEnd]
	}
	password := Base64DecodeString(pwB64)
	name := "SSR-" + server
	pp := map[string]any{
		"ssrProtocol": ssrProtocol,
		"obfs":        obfs,
	}
	if pwEnd != -1 && pwEnd+2 <= len(passwordPart) {
		params := ParseQueryString(passwordPart[pwEnd+2:])
		if v := params.GetOr("obfsparam"); v != "" {
			pp["obfsParam"] = Base64DecodeString(v)
		}
		if v := params.GetOr("protoparam"); v != "" {
			pp["protocolParam"] = Base64DecodeString(v)
		}
		if v := params.GetOr("remarks"); v != "" {
			if dec := Base64DecodeString(v); dec != "" {
				name = dec
			}
		}
		if v := params.GetOr("group"); v != "" {
			pp["group"] = Base64DecodeString(v)
		}
		if v := params.GetOr("udpport"); v != "" {
			pp["udpport"] = v
		}
	}
	return &NodeIR{
		Name:           name,
		Protocol:       "ssr",
		Server:         server,
		Port:           port,
		UDP:            BoolPtr(true),
		Auth:           &NodeIRAuth{Cipher: cipher, Password: password},
		Transport:      &NodeIRTransport{Type: "tcp"},
		TLS:            &NodeIRTls{Enabled: false, Security: "none"},
		ProtocolParams: pp,
	}
}

// ParseSSDURLToNodeIR parses ssd:// subscription links (extracts first server as NodeIR matching TS).
func ParseSSDURLToNodeIR(rawURL string) *NodeIR {
	if len(rawURL) < 6 {
		return nil
	}
	decoded := Base64DecodeString(rawURL[6:])
	var cfg map[string]any
	if err := json.Unmarshal([]byte(decoded), &cfg); err != nil || cfg == nil {
		return nil
	}
	serversRaw, ok := cfg["servers"].([]any)
	if !ok || len(serversRaw) == 0 {
		return nil
	}
	first, ok := serversRaw[0].(map[string]any)
	if !ok {
		return nil
	}
	server, _ := first["server"].(string)
	port := anyToInt(first["port"])
	if server == "" || port < 1 || port > 65535 {
		return nil
	}
	pp := make(map[string]any)
	if p, ok := first["plugin"].(string); ok && p != "" {
		pp["plugin"] = p
	}
	if po := first["plugin_options"]; po != nil && po != "" {
		pp["pluginOpts"] = map[string]any{"host": po}
	}
	cipher, _ := cfg["encryption"].(string)
	if cipher == "" {
		cipher, _ = first["encryption"].(string)
	}
	if cipher == "" {
		cipher = "aes-256-gcm"
	}
	pwd, _ := cfg["password"].(string)
	if pwd == "" {
		pwd, _ = first["password"].(string)
	}
	name, _ := first["remarks"].(string)
	if name == "" {
		name = "SSD-" + server
	}
	ir := &NodeIR{
		Name:      name,
		Protocol:  "ss",
		Server:    server,
		Port:      port,
		Auth:      &NodeIRAuth{Cipher: cipher, Password: pwd},
		Transport: &NodeIRTransport{Type: "tcp"},
		TLS:       &NodeIRTls{Enabled: false, Security: "none"},
	}
	if len(pp) > 0 {
		ir.ProtocolParams = pp
	}
	return ir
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

// ParseVLESSURLToNodeIR parses vless:// URIs including XHTTP extra & download-settings inheritance guard.
func ParseVLESSURLToNodeIR(rawURL string) *NodeIR {
	if len(rawURL) < 8 {
		return nil
	}
	body := rawURL[8:]
	atIdx := strings.IndexByte(body, '@')
	if atIdx == -1 {
		return nil
	}
	uuid := body[:atIdx]
	serverPart := body[atIdx+1:]
	if q := strings.IndexByte(serverPart, '?'); q != -1 {
		serverPart = serverPart[:q]
	} else if h := strings.IndexByte(serverPart, '#'); h != -1 {
		serverPart = serverPart[:h]
	}
	if vlessIpv6Re.MatchString(serverPart) && strings.Count(serverPart, ":") > 2 {
		lastCol := strings.LastIndexByte(serverPart, ':')
		serverPart = "[" + serverPart[:lastCol] + "]:" + serverPart[lastCol+1:]
	}
	server, port := ParseHostPort(serverPart)
	if server == "" || port < 1 || port > 65535 {
		return nil
	}

	params := ParseQueryParams(rawURL)
	name := ExtractName(rawURL)
	if name == "" {
		name = "VLESS-" + server
	}
	rawType := strings.ToLower(params.GetOr("type"))
	if rawType == "" {
		rawType = "tcp"
	}
	rawNet := rawType
	if rawNet == "splithttp" {
		rawNet = "xhttp"
	}
	tr := &NodeIRTransport{Type: rawNet}

	switch rawNet {
	case "ws":
		if p := params.GetOr("path"); p != "" {
			tr.Path = p
		}
		if h := params.GetOr("host"); h != "" {
			tr.Host = h
			tr.Headers = map[string]any{"Host": h}
		}
	case "xhttp":
		xhttpOpts := make(map[string]any)
		if p := firstNonEmptyQuery(params, "xhttp-path", "path"); p != "" {
			xhttpOpts["path"] = p
			tr.Path = p
		}
		hostHeaders := make(map[string]any)
		if h := firstNonEmptyQuery(params, "xhttp-host", "host", "sni"); h != "" {
			xhttpOpts["host"] = h
			tr.Host = h
			hostHeaders["Host"] = h
			xhttpOpts["headers"] = hostHeaders
		}
		if mode := params.GetOr("mode"); mode != "" {
			xhttpOpts["mode"] = mode
			tr.Mode = mode
		}
		if extraStr := params.GetOr("extra"); extraStr != "" {
			var extraObj any
			if err := json.Unmarshal([]byte(extraStr), &extraObj); err == nil {
				extraFields := ParseXhttpExtra(extraObj)
				extraHeaders, hasExtraHeaders := extraFields["headers"].(map[string]any)
				delete(extraFields, "headers")
				for k, v := range extraFields {
					xhttpOpts[k] = v
				}
				if hasExtraHeaders && len(extraHeaders) > 0 {
					merged := make(map[string]any, len(extraHeaders))
					for k, v := range extraHeaders {
						if hostHeaders["Host"] != nil && strings.EqualFold(k, "host") {
							continue
						}
						merged[k] = v
					}
					if existing, ok := xhttpOpts["headers"].(map[string]any); ok {
						for k, v := range existing {
							merged[k] = v
						}
					}
					xhttpOpts["headers"] = merged
				}
			}
		}
		if len(xhttpOpts) > 0 {
			upstreamReality := params.GetOr("security") == "reality" && params.GetOr("pbk") != ""
			ApplyDownloadInheritanceGuard(xhttpOpts, upstreamReality)
			if hdrs, ok := xhttpOpts["headers"].(map[string]any); ok {
				cp := make(map[string]any, len(hdrs))
				for k, v := range hdrs {
					cp[k] = v
				}
				tr.Headers = cp
			}
			tr.XhttpOpts = xhttpOpts
		}
	case "grpc":
		if sn := params.GetOr("serviceName"); sn != "" {
			tr.ServiceName = sn
		}
		if mode := params.GetOr("mode"); mode != "" {
			tr.Mode = mode
		}
		if auth := params.GetOr("authority"); auth != "" {
			tr.Authority = auth
		}
	case "httpupgrade":
		if p := params.GetOr("path"); p != "" {
			tr.Path = p
		}
		if h := params.GetOr("host"); h != "" {
			tr.Host = h
		}
	}

	secParam := params.GetOr("security")
	if secParam == "" {
		secParam = "none"
	}
	ech := BuildECHConfig(params.GetOr("ech"))
	isReality := secParam == "reality"
	var reality *NodeIRReality
	if isReality {
		reality = parseRealityOpts(params)
	}
	enabled := isReality || secParam == "tls" || ech != nil
	secOut := "none"
	if isReality {
		secOut = "reality"
	} else if enabled {
		secOut = "tls"
	}
	tls := &NodeIRTls{Enabled: enabled, Security: secOut, Reality: reality, ECH: ech}
	if params.GetOr("allowInsecure") == "1" || params.GetOr("insecure") == "1" {
		tls.SkipCertVerify = BoolPtr(true)
	}
	if sni := firstNonEmptyQuery(params, "sni", "peer"); sni != "" {
		tls.SNI = StrPtr(sni)
	}
	if fp := params.GetOr("fp"); fp != "" {
		tls.ClientFingerprint = fp
	}
	if alpn := params.GetOr("alpn"); alpn != "" {
		tls.ALPN = strings.Split(alpn, ",")
	}

	encParam := strings.TrimSpace(params.GetOr("encryption"))
	enc := ""
	if encParam != "" && !strings.EqualFold(encParam, "none") {
		enc = encParam
	}

	return &NodeIR{
		Name:        name,
		Protocol:    "vless",
		Server:      server,
		Port:        port,
		DialerProxy: params.GetOr("dp"),
		Auth: &NodeIRAuth{
			UUID:       uuid,
			Flow:       params.GetOr("flow"),
			Encryption: enc,
		},
		Transport: tr,
		TLS:       tls,
	}
}

// ParseTrojanURLToNodeIR parses trojan:// URIs.
func ParseTrojanURLToNodeIR(rawURL string) *NodeIR {
	if len(rawURL) < 9 {
		return nil
	}
	body := rawURL[9:]
	atIdx := strings.IndexByte(body, '@')
	if atIdx == -1 {
		return nil
	}
	password := JSDecodeURIComponent(body[:atIdx])
	serverPart := body[atIdx+1:]
	if q := strings.IndexByte(serverPart, '?'); q != -1 {
		serverPart = serverPart[:q]
	} else if h := strings.IndexByte(serverPart, '#'); h != -1 {
		serverPart = serverPart[:h]
	}
	server, port := ParseHostPort(serverPart)
	if server == "" || port < 1 || port > 65535 {
		return nil
	}
	params := ParseQueryParams(rawURL)
	name := ExtractName(rawURL)
	if name == "" {
		name = "Trojan-" + server
	}
	rawType := strings.ToLower(params.GetOr("type"))
	if rawType == "" {
		rawType = "tcp"
	}
	rawNet := rawType
	if rawNet == "splithttp" {
		rawNet = "xhttp"
	}
	tr := &NodeIRTransport{Type: rawNet}
	switch rawNet {
	case "ws":
		if p := params.GetOr("path"); p != "" {
			tr.Path = p
		}
		if h := params.GetOr("host"); h != "" {
			tr.Host = h
			tr.Headers = map[string]any{"Host": h}
		}
	case "grpc":
		if sn := params.GetOr("serviceName"); sn != "" {
			tr.ServiceName = sn
		}
		if mode := params.GetOr("mode"); mode != "" {
			tr.Mode = mode
		}
	}

	sec := params.GetOr("security")
	isReality := sec == "reality"
	var reality *NodeIRReality
	if isReality {
		reality = parseRealityOpts(params)
	}
	ech := BuildECHConfig(params.GetOr("ech"))
	secOut := "tls"
	if isReality {
		secOut = "reality"
	}
	tls := &NodeIRTls{
		Enabled:           true,
		Security:          secOut,
		ClientFingerprint: params.GetOr("fp"),
		Reality:           reality,
		ECH:               ech,
	}
	if sni := firstNonEmptyQuery(params, "sni", "peer"); sni != "" {
		tls.SNI = StrPtr(sni)
	}
	if params.GetOr("allowInsecure") == "1" || params.GetOr("insecure") == "1" {
		tls.SkipCertVerify = BoolPtr(true)
	}
	return &NodeIR{
		Name:        name,
		Protocol:    "trojan",
		Server:      server,
		Port:        port,
		DialerProxy: params.GetOr("dp"),
		Auth:        &NodeIRAuth{Password: password},
		Transport:   tr,
		TLS:         tls,
	}
}

// ParseVMessURLToNodeIR parses vmess:// base64 JSON URIs.
func ParseVMessURLToNodeIR(rawURL string) *NodeIR {
	if len(rawURL) < 8 {
		return nil
	}
	jsonBytes, err := DecodeBase64StrictAtob(NormalizeBase64String(rawURL[8:]))
	if err != nil {
		return nil
	}
	var cfg map[string]any
	if err := json.Unmarshal(jsonBytes, &cfg); err != nil || cfg == nil {
		return nil
	}
	server := strings.TrimSpace(anyToString(firstNonNil(cfg["add"], cfg["host"], cfg["sni"])))
	port := anyToInt(cfg["port"])
	if server == "" || port < 1 || port > 65535 {
		return nil
	}
	rawNet := strings.ToLower(anyToString(cfg["net"]))
	if rawNet == "" {
		rawNet = "tcp"
	}
	tr := &NodeIRTransport{Type: rawNet}
	switch rawNet {
	case "ws":
		if p := anyToString(cfg["path"]); p != "" {
			tr.Path = p
		}
		if h := anyToString(cfg["host"]); h != "" {
			tr.Host = h
			tr.Headers = map[string]any{"Host": h}
		}
	case "grpc":
		if p := anyToString(cfg["path"]); p != "" {
			tr.ServiceName = p
		} else if h := anyToString(cfg["host"]); h != "" {
			tr.ServiceName = h
		}
	case "h2":
		if p := anyToString(cfg["path"]); p != "" {
			tr.Path = p
		}
		if h := anyToString(cfg["host"]); h != "" {
			parts := strings.Split(h, ",")
			for i := range parts {
				parts[i] = strings.TrimSpace(parts[i])
			}
			tr.Host = parts
		}
	case "http":
		p := anyToString(cfg["path"])
		if p == "" {
			p = "/"
		}
		tr.Path = p
		hosts := []string{}
		if h := anyToString(cfg["host"]); h != "" {
			for _, part := range strings.Split(h, ",") {
				hosts = append(hosts, strings.TrimSpace(part))
			}
		}
		tr.Host = hosts
		tr.Headers = map[string]any{"Host": hosts}
	case "quic":
		if t := anyToString(cfg["type"]); t != "" {
			tr.HeaderType = t
		}
		if h := anyToString(cfg["host"]); h != "" {
			tr.QuicSecurity = h
		}
		if p := anyToString(cfg["path"]); p != "" {
			tr.QuicKey = p
		}
	}

	tlsStr := anyToString(cfg["tls"])
	tlsFlag := tlsStr == "tls" || tlsStr == "reality"
	secOut := "none"
	if tlsStr == "reality" {
		secOut = "reality"
	} else if tlsFlag {
		secOut = "tls"
	}
	tls := &NodeIRTls{Enabled: tlsFlag, Security: secOut}
	if tlsFlag {
		if sni := anyToString(cfg["sni"]); sni != "" {
			tls.SNI = StrPtr(sni)
		}
		if fp := anyToString(cfg["fp"]); fp != "" {
			tls.ClientFingerprint = fp
		}
		if alpn := anyToString(cfg["alpn"]); alpn != "" {
			var list []string
			for _, s := range strings.Split(alpn, ",") {
				if t := strings.TrimSpace(s); t != "" {
					list = append(list, t)
				}
			}
			if len(list) > 0 {
				tls.ALPN = list
			}
		}
		if ech := BuildECHConfig(anyToString(cfg["ech"])); ech != nil {
			tls.ECH = ech
		}
	}

	name := strings.TrimSpace(anyToString(cfg["ps"]))
	if name == "" {
		name = "VMess-" + server
	}
	aid := anyToInt(cfg["aid"])
	if aid < 0 {
		aid = 0
	}
	cipher := anyToString(cfg["scy"])
	if cipher == "" {
		cipher = "auto"
	}
	auth := &NodeIRAuth{
		AlterID: IntPtr(aid),
		Cipher:  cipher,
	}
	if cfg["id"] != nil {
		auth.UUID = anyToString(cfg["id"])
	}
	return &NodeIR{
		Name:      name,
		Protocol:  "vmess",
		Server:    server,
		Port:      port,
		Auth:      auth,
		Transport: tr,
		TLS:       tls,
	}
}

// ParseHysteria2URLToNodeIR parses hysteria2:// and hy2:// URIs.
func ParseHysteria2URLToNodeIR(rawURL string) *NodeIR {
	lower := strings.ToLower(rawURL)
	prefixLen := 6
	if strings.HasPrefix(lower, "hysteria2://") {
		prefixLen = 12
	}
	if len(rawURL) < prefixLen {
		return nil
	}
	body := rawURL[prefixLen:]
	atIdx := strings.IndexByte(body, '@')
	if atIdx == -1 {
		return nil
	}
	password := JSDecodeURIComponent(body[:atIdx])
	serverPart := body[atIdx+1:]
	if q := strings.IndexByte(serverPart, '?'); q != -1 {
		serverPart = serverPart[:q]
	} else if h := strings.IndexByte(serverPart, '#'); h != -1 {
		serverPart = serverPart[:h]
	}
	server, port := ParseHostPort(serverPart)
	if server == "" || port < 1 || port > 65535 {
		return nil
	}
	params := ParseQueryParams(rawURL)
	name := ExtractName(rawURL)
	if name == "" {
		name = "Hysteria2-" + server
	}
	tls := &NodeIRTls{
		Enabled:     true,
		Security:    "tls",
		Fingerprint: firstNonEmptyQuery(params, "pinSHA256", "hpkp", "fingerprint"),
	}
	if sni := firstNonEmptyQuery(params, "sni", "peer"); sni != "" {
		tls.SNI = StrPtr(sni)
	}
	if params.GetOr("insecure") == "1" || params.GetOr("allowInsecure") == "1" {
		tls.SkipCertVerify = BoolPtr(true)
	}
	pp := make(map[string]any)
	if ht := params.GetOr("handshake-timeout"); ht != "" {
		if n, err := parseLeadingInt(ht); err == nil {
			pp["handshakeTimeout"] = n
		}
	}
	if obfs := params.GetOr("obfs"); obfs != "" {
		pp["obfs"] = obfs
		if op := params.GetOr("obfs-password"); op != "" {
			pp["obfsPassword"] = op
		}
	}
	if ports := firstNonEmptyQuery(params, "ports", "mport"); ports != "" {
		pp["ports"] = ports
	}
	if hi := params.GetOr("hop-interval"); hi != "" {
		pp["hopInterval"] = hi
	}
	if up := params.GetOr("up"); up != "" {
		pp["up"] = up
	} else if um := params.GetOr("upmbps"); um != "" {
		pp["up"] = um + " Mbps"
	}
	if dn := params.GetOr("down"); dn != "" {
		pp["down"] = dn
	} else if dm := params.GetOr("downmbps"); dm != "" {
		pp["down"] = dm + " Mbps"
	}
	if fo := firstNonEmptyQuery(params, "fast_open", "fast-open"); fo == "1" || fo == "true" {
		pp["fastOpen"] = true
	} else if fo == "0" || fo == "false" {
		pp["fastOpen"] = false
	}

	realmID := params.GetOr("realm-id")
	realmToken := firstNonEmptyQuery(params, "realm-token", "token")
	realmServer := firstNonEmptyQuery(params, "realm-server", "server-url")
	stun := params.GetOr("stun-servers")
	if realmID != "" || realmToken != "" || realmServer != "" || stun != "" {
		ro := map[string]any{"enable": true}
		if realmID != "" {
			ro["realm-id"] = realmID
		}
		if realmToken != "" {
			ro["token"] = realmToken
		}
		if realmServer != "" {
			ro["server-url"] = realmServer
		}
		if stun != "" {
			var list []string
			for _, item := range strings.Split(stun, ",") {
				if t := strings.TrimSpace(item); t != "" {
					list = append(list, t)
				}
			}
			if len(list) > 0 {
				ro["stun-servers"] = list
			}
		}
		pp["realmOpts"] = ro
	}

	ir := &NodeIR{
		Name:        name,
		Protocol:    "hysteria2",
		Server:      server,
		Port:        port,
		DialerProxy: params.GetOr("dp"),
		Auth:        &NodeIRAuth{Password: password},
		Transport:   &NodeIRTransport{Type: "tcp"},
		TLS:         tls,
	}
	if len(pp) > 0 {
		ir.ProtocolParams = pp
	}
	return ir
}

// ParseHysteriaV1URLToNodeIR parses hysteria:// and hy:// URIs.
func ParseHysteriaV1URLToNodeIR(rawURL string) *NodeIR {
	idx := strings.Index(rawURL, "://")
	if idx == -1 {
		return nil
	}
	userInfo, server, port := parseAuthorityAndHost(rawURL, idx+3)
	if server == "" || port < 1 || port > 65535 {
		return nil
	}
	params := ParseQueryParams(rawURL)
	password := JSDecodeURIComponent(userInfo)
	if password == "" {
		password = params.GetOr("auth")
	}
	name := ExtractName(rawURL)
	if name == "" {
		name = "Hysteria-" + server
	}
	tls := &NodeIRTls{Enabled: true, Security: "tls"}
	if sni := firstNonEmptyQuery(params, "sni", "peer"); sni != "" {
		tls.SNI = StrPtr(sni)
	}
	if params.GetOr("insecure") == "1" || params.GetOr("allowInsecure") == "1" {
		tls.SkipCertVerify = BoolPtr(true)
	}
	if alpn := params.GetOr("alpn"); alpn != "" {
		tls.ALPN = strings.Split(alpn, ",")
	}
	pp := make(map[string]any)
	hyProto := params.GetOr("protocol")
	if hyProto != "" {
		pp["hyProtocol"] = hyProto
	}
	up := params.GetOr("up")
	if up == "" && params.GetOr("upmbps") != "" {
		up = params.GetOr("upmbps") + " Mbps"
	}
	down := params.GetOr("down")
	if down == "" && params.GetOr("downmbps") != "" {
		down = params.GetOr("downmbps") + " Mbps"
	}
	if up != "" {
		pp["up"] = up
	}
	if down != "" {
		pp["down"] = down
	}
	if obfs := params.GetOr("obfs"); obfs != "" {
		pp["obfs"] = obfs
	}
	trType := "tcp"
	if hyProto == "udp" {
		trType = "udp"
	}
	ir := &NodeIR{
		Name:      name,
		Protocol:  "hysteria",
		Server:    server,
		Port:      port,
		UDP:       BoolPtr(true),
		Auth:      &NodeIRAuth{Password: password},
		Transport: &NodeIRTransport{Type: trType},
		TLS:       tls,
	}
	if len(pp) > 0 {
		ir.ProtocolParams = pp
	}
	return ir
}

// ParseTUICURLToNodeIR parses tuic:// URIs.
func ParseTUICURLToNodeIR(rawURL string) *NodeIR {
	if len(rawURL) < 7 {
		return nil
	}
	body := rawURL[7:]
	atIdx := strings.LastIndexByte(body, '@')
	if atIdx == -1 {
		return nil
	}
	rawToken := body[:atIdx]
	token := rawToken
	if !strings.ContainsRune(rawToken, ':') {
		token = colonEncRe.ReplaceAllString(rawToken, ":")
	}
	sep := strings.IndexByte(token, ':')
	uuid := JSDecodeURIComponent(token)
	password := ""
	if sep != -1 {
		uuid = JSDecodeURIComponent(token[:sep])
		password = JSDecodeURIComponent(token[sep+1:])
	}

	serverPart := body[atIdx+1:]
	if q := strings.IndexByte(serverPart, '?'); q != -1 {
		serverPart = serverPart[:q]
	} else if h := strings.IndexByte(serverPart, '#'); h != -1 {
		serverPart = serverPart[:h]
	}
	server, port := ParseHostPort(serverPart)
	if server == "" || port < 1 || port > 65535 {
		return nil
	}
	params := ParseQueryParams(rawURL)
	name := ExtractName(rawURL)
	if name == "" {
		name = "TUIC-" + server
	}
	tls := &NodeIRTls{Enabled: true, Security: "tls"}
	if sni := params.GetOr("sni"); sni != "" {
		tls.SNI = StrPtr(sni)
	}
	if alpn := params.GetOr("alpn"); alpn != "" {
		tls.ALPN = strings.Split(alpn, ",")
	}
	if params.GetOr("allowInsecure") == "1" || params.GetOr("insecure") == "1" || params.GetOr("allow_insecure") == "1" {
		tls.SkipCertVerify = BoolPtr(true)
	}
	if ds := firstNonEmptyQuery(params, "disable_sni", "disable-sni"); ds == "1" || ds == "true" {
		tls.DisableSNI = BoolPtr(true)
	} else if ds == "0" || ds == "false" {
		tls.DisableSNI = BoolPtr(false)
	}

	pp := make(map[string]any)
	if cc := firstNonEmptyQuery(params, "congestion_control", "congestion-control", "congestion-controller"); cc != "" {
		pp["congestionController"] = cc
	}
	if urm := firstNonEmptyQuery(params, "udp_relay_mode", "udp-relay-mode"); urm != "" {
		pp["udpRelayMode"] = urm
	}
	if uos := firstNonEmptyQuery(params, "udp_over_stream", "udp-over-stream"); uos == "1" || uos == "true" {
		pp["udpOverStream"] = true
	} else if uos == "0" || uos == "false" {
		pp["udpOverStream"] = false
	}
	if zr := firstNonEmptyQuery(params, "zero_rtt_handshake", "zero-rtt-handshake", "reduce_rtt", "reduce-rtt"); zr == "1" || zr == "true" {
		pp["zeroRttHandshake"] = true
	} else if zr == "0" || zr == "false" {
		pp["zeroRttHandshake"] = false
	}
	if hb := params.GetOr("heartbeat"); hb != "" {
		pp["heartbeat"] = hb
	}
	if hbi := firstNonEmptyQuery(params, "heartbeat_interval", "heartbeat-interval"); hbi != "" {
		pp["heartbeatInterval"] = hbi
	}
	if rt := firstNonEmptyQuery(params, "request_timeout", "request-timeout"); rt != "" {
		if f, err := strconv.ParseFloat(rt, 64); err == nil {
			pp["requestTimeout"] = f
		}
	}
	if cwnd := params.GetOr("cwnd"); cwnd != "" {
		if f, err := strconv.ParseFloat(cwnd, 64); err == nil {
			pp["cwnd"] = f
		}
	}
	if bp := firstNonEmptyQuery(params, "bbr_profile", "bbr-profile"); bp != "" {
		pp["bbrProfile"] = bp
	}
	if murps := firstNonEmptyQuery(params, "max_udp_relay_packet_size", "max-udp-relay-packet-size"); murps != "" {
		if f, err := strconv.ParseFloat(murps, 64); err == nil {
			pp["maxUdpRelayPacketSize"] = f
		}
	}
	if mos := firstNonEmptyQuery(params, "max_open_streams", "max-open-streams"); mos != "" {
		if f, err := strconv.ParseFloat(mos, 64); err == nil {
			pp["maxOpenStreams"] = f
		}
	}
	if fo := firstNonEmptyQuery(params, "fast_open", "fast-open"); fo == "1" || fo == "true" {
		pp["fastOpen"] = true
	} else if fo == "0" || fo == "false" {
		pp["fastOpen"] = false
	}

	ir := &NodeIR{
		Name:        name,
		Protocol:    "tuic",
		Server:      server,
		Port:        port,
		UDP:         BoolPtr(true),
		DialerProxy: params.GetOr("dp"),
		Auth:        &NodeIRAuth{UUID: uuid, Password: password},
		Transport:   &NodeIRTransport{Type: "tcp"},
		TLS:         tls,
	}
	if len(pp) > 0 {
		ir.ProtocolParams = pp
	}
	return ir
}

// ParseWireGuardURLToNodeIR parses wireguard:// and wg:// URIs.
func ParseWireGuardURLToNodeIR(rawURL string) *NodeIR {
	idx := strings.Index(rawURL, "://")
	if idx == -1 {
		return nil
	}
	body := rawURL[idx+3:]
	atIdx := strings.IndexByte(body, '@')
	if atIdx == -1 {
		return nil
	}
	privateKey := JSDecodeURIComponent(body[:atIdx])
	serverPart := body[atIdx+1:]
	if q := strings.IndexByte(serverPart, '?'); q != -1 {
		serverPart = serverPart[:q]
	} else if h := strings.IndexByte(serverPart, '#'); h != -1 {
		serverPart = serverPart[:h]
	}
	server, port := ParseHostPort(serverPart)
	if server == "" || port < 1 || port > 65535 {
		return nil
	}
	params := ParseQueryParams(rawURL)
	name := ExtractName(rawURL)
	if name == "" {
		name = "WireGuard-" + server
	}
	pubKey := firstNonEmptyQuery(params, "publickey", "public-key")
	psk := firstNonEmptyQuery(params, "presharedkey", "preshared-key", "pre-shared-key")
	pp := map[string]any{"remoteDnsResolve": true}
	if rawAddr := params.GetOr("address"); rawAddr != "" {
		addrs := CollectRawWireguardAddresses(rawAddr)
		if len(addrs) > 0 {
			pp["addresses"] = addrs
			ipv4, ipv6 := ExtractWireguardBareIPPair(addrs)
			if ipv4 != "" {
				pp["ip"] = ipv4
			}
			if ipv6 != "" {
				pp["ipv6"] = ipv6
			}
		}
	}
	if allowed := firstNonEmptyQuery(params, "allowedips", "allowed-ips"); allowed != "" {
		parts := strings.Split(allowed, ",")
		for i := range parts {
			parts[i] = strings.TrimSpace(parts[i])
		}
		pp["allowedIps"] = parts
	}
	if res := params.GetOr("reserved"); res != "" {
		parsed := ParseWireguardReserved(res)
		if parsed != nil && (len(parsed) == len(strings.Split(res, ",")) || !strings.ContainsRune(res, ',')) {
			pp["reserved"] = parsed
		}
	}
	if mtu := params.GetOr("mtu"); mtu != "" {
		if n, err := parseLeadingInt(mtu); err == nil {
			pp["mtu"] = n
		}
	}
	if dns := params.GetOr("dns"); dns != "" {
		parts := strings.Split(dns, ",")
		for i := range parts {
			parts[i] = strings.TrimSpace(parts[i])
		}
		pp["dns"] = parts
	}
	if ka := params.GetOr("keepalive"); ka != "" {
		if n, err := parseLeadingInt(ka); err == nil {
			pp["persistentKeepalive"] = n
		}
	}
	return &NodeIR{
		Name:     name,
		Protocol: "wireguard",
		Server:   server,
		Port:     port,
		UDP:      BoolPtr(true),
		Auth: &NodeIRAuth{
			PrivateKey:   privateKey,
			PublicKey:    pubKey,
			PresharedKey: psk,
		},
		Transport:      &NodeIRTransport{Type: "udp"},
		TLS:            &NodeIRTls{Enabled: false, Security: "none"},
		ProtocolParams: pp,
	}
}

// ParseSnellURLToNodeIR parses snell:// URIs.
func ParseSnellURLToNodeIR(rawURL string) *NodeIR {
	if len(rawURL) < len("snell://") {
		return nil
	}
	body := rawURL[len("snell://"):]
	psk := ""
	serverPart := body
	if at := strings.IndexByte(body, '@'); at != -1 {
		psk = JSDecodeURIComponent(body[:at])
		serverPart = body[at+1:]
	}
	hostPortStr := serverPart
	if q := strings.IndexByte(serverPart, '?'); q != -1 {
		hostPortStr = serverPart[:q]
	} else if h := strings.IndexByte(serverPart, '#'); h != -1 {
		hostPortStr = serverPart[:h]
	}
	server, port := ParseHostPort(hostPortStr)
	if server == "" || port < 1 || port > 65535 {
		return nil
	}
	params := ParseQueryParams(rawURL)
	name := ExtractName(rawURL)
	if name == "" {
		name = "Snell-" + server
	}
	if psk == "" {
		psk = firstNonEmptyQuery(params, "psk", "password")
	}
	var tfo *bool
	if v, ok := params.Get("tfo"); ok {
		b := v == "true"
		tfo = &b
	}
	var udp *bool
	if params.GetOr("udp-relay") == "true" {
		b := true
		udp = &b
	}
	pp := make(map[string]any)
	if ver := params.GetOr("version"); ver != "" {
		if n, err := parseLeadingInt(ver); err == nil {
			pp["version"] = n
		}
	}
	if r, ok := params.Get("reuse"); ok {
		pp["reuse"] = r == "true"
	}
	obfs := params.GetOr("obfs")
	obfsHost := params.GetOr("obfs-host")
	if obfs != "" || obfsHost != "" {
		oo := make(map[string]string)
		if obfs != "" {
			oo["mode"] = obfs
		}
		if obfsHost != "" {
			oo["host"] = obfsHost
		}
		pp["obfsOpts"] = oo
	}
	if ecn := params.GetOr("ecn"); ecn == "true" || ecn == "1" {
		pp["ecn"] = true
	}
	ir := &NodeIR{
		Name:      name,
		Protocol:  "snell",
		Server:    server,
		Port:      port,
		UDP:       udp,
		TFO:       tfo,
		Auth:      &NodeIRAuth{PSK: psk},
		Transport: &NodeIRTransport{Type: "tcp"},
		TLS:       &NodeIRTls{Enabled: false, Security: "none"},
	}
	if len(pp) > 0 {
		ir.ProtocolParams = pp
	}
	return ir
}

// ParseAnyTLSURLToNodeIR parses anytls:// URIs.
func ParseAnyTLSURLToNodeIR(rawURL string) *NodeIR {
	if len(rawURL) < 9 {
		return nil
	}
	body := rawURL[9:]
	password := ""
	serverPart := body
	if at := strings.IndexByte(body, '@'); at != -1 {
		password = JSDecodeURIComponent(body[:at])
		serverPart = body[at+1:]
	}
	hostPortStr := serverPart
	if q := strings.IndexByte(serverPart, '?'); q != -1 {
		hostPortStr = serverPart[:q]
	} else if h := strings.IndexByte(serverPart, '#'); h != -1 {
		hostPortStr = serverPart[:h]
	}
	server, port := ParseHostPort(hostPortStr)
	if server == "" || port < 1 || port > 65535 {
		return nil
	}
	params := ParseQueryParams(rawURL)
	name := ExtractName(rawURL)
	if name == "" {
		name = "AnyTLS-" + server
	}
	tls := &NodeIRTls{
		Enabled:              true,
		Security:             "tls",
		ClientFingerprint:    firstNonEmptyQuery(params, "fp", "client-fingerprint"),
		PinnedPeerCertSha256: firstNonEmptyQuery(params, "pinnedPeerCertSha256", "pinned-peer-cert-sha256", "peer-cert-sha256", "certSha256"),
	}
	if sni := firstNonEmptyQuery(params, "sni", "peer"); sni != "" {
		tls.SNI = StrPtr(sni)
	}
	if alpn := params.GetOr("alpn"); alpn != "" {
		tls.ALPN = strings.Split(alpn, ",")
	}
	if params.GetOr("insecure") == "1" || params.GetOr("allowInsecure") == "1" {
		tls.SkipCertVerify = BoolPtr(true)
	}
	return &NodeIR{
		Name:      name,
		Protocol:  "anytls",
		Server:    server,
		Port:      port,
		UDP:       BoolPtr(true),
		Auth:      &NodeIRAuth{Password: password},
		Transport: &NodeIRTransport{Type: "tcp"},
		TLS:       tls,
	}
}

// ParseMierusURLToNodeIR parses mierus:// and mieru:// URIs.
func ParseMierusURLToNodeIR(rawURL string) *NodeIR {
	slashIdx := strings.Index(rawURL, "//")
	if slashIdx == -1 {
		return nil
	}
	body := rawURL[slashIdx+2:]
	if h := strings.IndexByte(body, '#'); h != -1 {
		body = body[:h]
	}
	qIdx := strings.IndexByte(body, '?')
	authority := body
	queryStr := ""
	if qIdx != -1 {
		authority = body[:qIdx]
		queryStr = body[qIdx+1:]
	}
	query := ParseQueryString(queryStr)

	auth := &NodeIRAuth{}
	hasAuth := false
	hostPortRaw := authority
	if at := strings.LastIndexByte(authority, '@'); at >= 0 {
		userInfo := authority[:at]
		hostPortRaw = authority[at+1:]
		if col := strings.IndexByte(userInfo, ':'); col >= 0 {
			if ru := userInfo[:col]; ru != "" {
				auth.Username = JSDecodeURIComponent(ru)
				hasAuth = true
			}
			if rp := userInfo[col+1:]; rp != "" {
				auth.Password = JSDecodeURIComponent(rp)
				hasAuth = true
			}
		} else if userInfo != "" {
			auth.Username = JSDecodeURIComponent(userInfo)
			hasAuth = true
		}
	}
	if auth.Username == "" {
		if u, ok := query.Get("username"); ok {
			auth.Username = u
			hasAuth = true
		}
	}
	if auth.Password == "" {
		if p, ok := query.Get("password"); ok {
			auth.Password = p
			hasAuth = true
		}
	}

	hostPortPart := hostPortRaw
	if sl := strings.IndexByte(hostPortRaw, '/'); sl >= 0 {
		hostPortPart = hostPortRaw[:sl]
	}
	var server, portStr string
	if strings.HasPrefix(hostPortPart, "[") {
		cb := strings.IndexByte(hostPortPart, ']')
		if cb < 0 {
			return nil
		}
		server = strings.TrimSpace(hostPortPart[1:cb])
		after := strings.TrimSpace(hostPortPart[cb+1:])
		if strings.HasPrefix(after, ":") {
			portStr = strings.TrimSpace(after[1:])
		} else if after != "" {
			return nil
		}
	} else {
		if col := strings.LastIndexByte(hostPortPart, ':'); col >= 0 {
			server = strings.TrimSpace(hostPortPart[:col])
			portStr = strings.TrimSpace(hostPortPart[col+1:])
		} else {
			server = strings.TrimSpace(hostPortPart)
		}
	}
	if portStr == "" {
		portStr = strings.TrimSpace(query.GetOr("port"))
	}
	if server == "" || !digitsOnlyRe.MatchString(portStr) {
		return nil
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return nil
	}

	pp := make(map[string]any)
	if rt := strings.TrimSpace(firstNonEmptyQuery(query, "transport", "protocol")); rt != "" {
		pp["transport"] = rt
	}
	if hm, ok := query.Get("handshake-mode"); ok {
		pp["handshakeMode"] = hm
	}
	if prof, ok := query.Get("profile"); ok {
		pp["profile"] = prof
	}
	if rawMux, ok := query.Get("multiplexing"); ok {
		trimmedMux := strings.TrimSpace(rawMux)
		switch trimmedMux {
		case "true":
			pp["multiplexing"] = true
		case "false":
			pp["multiplexing"] = false
		default:
			if trimmedMux != "" {
				pp["multiplexing"] = trimmedMux
			}
		}
	}
	if mtuStr, ok := query.Get("mtu"); ok {
		if mtuVal, err := strconv.Atoi(strings.TrimSpace(mtuStr)); err == nil {
			pp["mtu"] = mtuVal
		}
	}

	var udp *bool
	if u, ok := query.Get("udp"); ok {
		b := u == "true"
		udp = &b
	}
	name := ExtractName(rawURL)
	if name == "" {
		name = "Mieru-" + server
	}
	ir := &NodeIR{
		Name:      name,
		Protocol:  "mierus",
		Server:    server,
		Port:      port,
		UDP:       udp,
		Transport: &NodeIRTransport{Type: "tcp"},
		TLS:       &NodeIRTls{Enabled: false, Security: "none"},
	}
	if hasAuth {
		ir.Auth = auth
	}
	if len(pp) > 0 {
		ir.ProtocolParams = pp
	}
	return ir
}

// ParseNaiveURLToNodeIR parses naive+https://, naive+quic://, and naive+http:// URIs.
func ParseNaiveURLToNodeIR(rawURL, scheme string) *NodeIR {
	userInfo, server, port := parseAuthorityAndHost(rawURL, len(scheme)+3)
	if server == "" || port < 1 || port > 65535 {
		return nil
	}
	username, password := splitUserPass(userInfo)
	params := ParseQueryParams(rawURL)
	name := ExtractName(rawURL)
	if name == "" {
		name = "Naive-" + server
	}
	isTLS := scheme != "naive+http"
	sec := "none"
	if isTLS {
		sec = "tls"
	}
	tls := &NodeIRTls{Enabled: isTLS, Security: sec}
	if sni := firstNonEmptyQuery(params, "sni", "peer"); sni != "" {
		tls.SNI = StrPtr(sni)
	}
	if params.GetOr("allowInsecure") == "1" || params.GetOr("insecure") == "1" {
		tls.SkipCertVerify = BoolPtr(true)
	}
	pp := make(map[string]any)
	if scheme == "naive+quic" {
		pp["quic"] = true
	}
	if rawPad, ok := params.Get("padding"); ok {
		switch rawPad {
		case "true":
			pp["padding"] = true
		case "false":
			pp["padding"] = false
		default:
			pp["padding"] = rawPad
		}
	}
	if eh := params.GetOr("extra-headers"); eh != "" {
		pp["extraHeaders"] = eh
	}
	trType := "tcp"
	if scheme == "naive+quic" {
		trType = "quic"
	}
	ir := &NodeIR{
		Name:      name,
		Protocol:  scheme,
		Server:    server,
		Port:      port,
		Auth:      &NodeIRAuth{Username: username, Password: password},
		Transport: &NodeIRTransport{Type: trType},
		TLS:       tls,
	}
	if len(pp) > 0 {
		ir.ProtocolParams = pp
	}
	return ir
}

// --- v2rayn:// support ---

var v2raynProtoAlias = map[string]string{
	"hy2":         "hysteria2",
	"hy":          "hysteria2",
	"hysteria":    "hysteria2",
	"hysteria2":   "hysteria2",
	"tuic":        "tuic",
	"trojan":      "trojan",
	"vless":       "vless",
	"vmess":       "vmess",
	"anytls":      "anytls",
	"ss":          "ss",
	"shadowsocks": "ss",
}

// DecodedV2raynNode represents decoded v2rayn://<proto>/<b64> payload.
type DecodedV2raynNode struct {
	Protocol string
	Config   map[string]any
}

// IsV2raynURL reports whether a link has scheme v2rayn://.
func IsV2raynURL(rawURL string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(rawURL)), "v2rayn://")
}

// DecodeV2raynNodeURL decodes a v2rayn:// URL JSON object.
func DecodeV2raynNodeURL(rawURL string) *DecodedV2raynNode {
	if !IsV2raynURL(rawURL) {
		return nil
	}
	body := strings.TrimSpace(rawURL)[len("v2rayn://"):]
	if h := strings.IndexByte(body, '#'); h != -1 {
		body = body[:h]
	}
	if q := strings.IndexByte(body, '?'); q != -1 {
		body = body[:q]
	}
	sl := strings.IndexByte(body, '/')
	if sl <= 0 {
		return nil
	}
	proto := body[:sl]
	payload := body[sl+1:]
	if proto == "" || payload == "" {
		return nil
	}
	text, err := Base64ToUTF8(payload)
	if err != nil {
		return nil
	}
	var cfg map[string]any
	if err := json.Unmarshal([]byte(text), &cfg); err != nil || cfg == nil {
		return nil
	}
	return &DecodedV2raynNode{Protocol: proto, Config: cfg}
}

// GetV2raynRemarks returns the Remarks field from a v2rayn:// URL.
func GetV2raynRemarks(rawURL string) string {
	dec := DecodeV2raynNodeURL(rawURL)
	if dec == nil {
		return ""
	}
	return anyToString(dec.Config["Remarks"])
}

// RenameV2raynNodeURL rewrites the Remarks field of a v2rayn:// URL preserving key order.
func RenameV2raynNodeURL(rawURL, newName string) string {
	if !IsV2raynURL(rawURL) || newName == "" {
		return rawURL
	}
	body := strings.TrimSpace(rawURL)[len("v2rayn://"):]
	if h := strings.IndexByte(body, '#'); h != -1 {
		body = body[:h]
	}
	if q := strings.IndexByte(body, '?'); q != -1 {
		body = body[:q]
	}
	sl := strings.IndexByte(body, '/')
	if sl <= 0 {
		return rawURL
	}
	proto := body[:sl]
	payload := body[sl+1:]
	text, err := Base64ToUTF8(payload)
	if err != nil {
		return rawURL
	}
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber()
	tok, err := dec.Token()
	if err != nil {
		return rawURL
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return rawURL
	}
	obj := OrderedObject{}
	for dec.More() {
		kTok, err := dec.Token()
		if err != nil {
			return rawURL
		}
		kStr, _ := kTok.(string)
		var val any
		if err := dec.Decode(&val); err != nil {
			return rawURL
		}
		obj.Set(kStr, val)
	}
	obj.Set("Remarks", newName)
	b, err := json.Marshal(obj)
	if err != nil {
		return rawURL
	}
	return "v2rayn://" + proto + "/" + UTF8ToBase64(string(b))
}

func v2rayNFlag(v any) bool {
	if b, ok := v.(bool); ok {
		return b
	}
	if f, ok := anyToFiniteFloat(v); ok && f == 1 {
		return true
	}
	s := strings.ToLower(strings.TrimSpace(anyToString(v)))
	return s == "true" || s == "1" || s == "yes"
}

func certPemToPinSha256(pem any) string {
	s, ok := pem.(string)
	if !ok || s == "" {
		return ""
	}
	body := nonStdB64CharRe.ReplaceAllString(pemHeaderRe.ReplaceAllString(s, ""), "")
	if len(body) < 64 {
		return ""
	}
	b, err := Base64ToBytes(body)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(b)
	parts := make([]string, len(sum))
	for i, byt := range sum {
		parts[i] = fmt.Sprintf("%02X", byt)
	}
	return strings.Join(parts, ":")
}

// ParseV2rayNLink converts v2rayn:// links to standard share URIs matching v2rayn-parser.ts.
func ParseV2rayNLink(link string) string {
	m := v2raynSchemeRe.FindStringSubmatch(strings.TrimSpace(link))
	if m == nil {
		return ""
	}
	payload := strings.SplitN(strings.SplitN(m[2], "#", 2)[0], "?", 2)[0]
	clean := nonB64CharRe.ReplaceAllString(payload, "")
	b, err := Base64ToBytes(clean)
	if err != nil {
		return ""
	}
	var cfg map[string]any
	if err := json.Unmarshal(b, &cfg); err != nil || cfg == nil {
		return ""
	}
	tag := anyToString(firstNonNil(cfg["Protocol"], cfg["protocol"], m[1]))
	proto := v2raynProtoAlias[strings.ToLower(tag)]
	if proto == "" {
		return ""
	}
	server := anyToString(firstNonNil(cfg["Address"], cfg["address"], cfg["Server"], cfg["server"]))
	port := anyToString(firstNonNil(cfg["Port"], cfg["port"]))
	if server == "" || port == "" {
		return ""
	}
	host := FormatURIServer(server)
	name := anyToString(firstNonNil(cfg["Remarks"], cfg["remarks"], cfg["Name"]))
	if name == "" {
		name = proto + "-" + server
	}
	sni := anyToString(firstNonNil(cfg["Sni"], cfg["sni"], cfg["ServerName"], cfg["Host"]))
	pin := certPemToPinSha256(firstNonNil(cfg["Cert"], cfg["cert"], cfg["Certificate"]))
	insecure := v2rayNFlag(firstNonNil(cfg["AllowInsecure"], cfg["allowInsecure"], cfg["Insecure"])) ||
		(pin == "" && firstNonNil(cfg["Cert"], cfg["cert"]) != nil && anyToString(firstNonNil(cfg["Cert"], cfg["cert"])) != "")
	extra, _ := cfg["ProtoExtraObj"].(map[string]any)
	up := firstNonNil(cfg["UpMbps"], extra["UpMbps"], cfg["upMbps"])
	down := firstNonNil(cfg["DownMbps"], extra["DownMbps"], cfg["downMbps"])
	password := anyToString(firstNonNil(cfg["Password"], cfg["password"], cfg["Auth"], cfg["auth"]))

	switch proto {
	case "hysteria2":
		if password == "" {
			return ""
		}
		qp := &QueryParams{}
		if sni != "" {
			qp.Set("sni", sni)
		}
		if insecure {
			qp.Set("insecure", "1")
		} else {
			qp.Set("insecure", "0")
		}
		if pin != "" {
			qp.Set("pinSHA256", pin)
		}
		if up != nil && anyToString(up) != "" {
			qp.Set("up", anyToString(up)+" Mbps")
		}
		if down != nil && anyToString(down) != "" {
			qp.Set("down", anyToString(down)+" Mbps")
		}
		obfs := anyToString(firstNonNil(cfg["Obfs"], cfg["obfs"]))
		if obfs != "" && obfs != "none" {
			qp.Set("obfs", obfs)
			if op := anyToString(firstNonNil(cfg["ObfsPassword"], cfg["obfs-password"])); op != "" {
				qp.Set("obfs-password", op)
			}
		}
		return fmt.Sprintf("hysteria2://%s@%s:%s?%s#%s", JSEncodeURIComponent(password), host, port, qp.String(), JSEncodeURIComponent(name))
	case "trojan":
		qp := &QueryParams{}
		if sni != "" {
			qp.Set("sni", sni)
		}
		if insecure {
			qp.Set("allowInsecure", "1")
		}
		if pin != "" {
			qp.Set("pinSHA256", pin)
		}
		return fmt.Sprintf("trojan://%s@%s:%s?%s#%s", JSEncodeURIComponent(password), host, port, qp.String(), JSEncodeURIComponent(name))
	case "anytls":
		qp := &QueryParams{}
		if sni != "" {
			qp.Set("sni", sni)
		}
		if insecure {
			qp.Set("insecure", "1")
		}
		if fp := anyToString(firstNonNil(cfg["Fingerprint"], cfg["fingerprint"])); fp != "" {
			qp.Set("fp", fp)
		}
		return fmt.Sprintf("anytls://%s@%s:%s?%s#%s", JSEncodeURIComponent(password), host, port, qp.String(), JSEncodeURIComponent(name))
	case "tuic":
		uuid := anyToString(firstNonNil(cfg["Username"], cfg["Id"], cfg["id"], cfg["UUID"]))
		qp := &QueryParams{}
		if sni != "" {
			qp.Set("sni", sni)
		}
		if insecure {
			qp.Set("allow_insecure", "1")
		}
		if cfg["Alpn"] != nil && anyToString(cfg["Alpn"]) != "" {
			qp.Set("alpn", anyToString(cfg["Alpn"]))
		}
		if cc := anyToString(firstNonNil(extra["CongestionControl"], cfg["CongestionControl"], cfg["congestionControl"])); cc != "" {
			qp.Set("congestion_control", cc)
		}
		return fmt.Sprintf("tuic://%s:%s@%s:%s?%s#%s", JSEncodeURIComponent(uuid), JSEncodeURIComponent(password), host, port, qp.String(), JSEncodeURIComponent(name))
	case "vless":
		uuid := anyToString(firstNonNil(cfg["Id"], cfg["id"], cfg["UUID"], cfg["Password"]))
		if uuid == "" {
			return ""
		}
		qp := &QueryParams{}
		qp.Set("encryption", "none")
		sec := strings.ToLower(anyToString(firstNonNil(cfg["StreamSecurity"], cfg["streamSecurity"], "tls")))
		qp.Set("security", sec)
		if sni != "" {
			qp.Set("sni", sni)
		}
		if flow := anyToString(firstNonNil(cfg["Flow"], cfg["flow"])); flow != "" {
			qp.Set("flow", flow)
		}
		net := strings.ToLower(anyToString(firstNonNil(cfg["Network"], cfg["network"], "tcp")))
		if net != "" && net != "tcp" && net != "raw" {
			qp.Set("type", net)
		}
		if net == "ws" {
			if p := anyToString(firstNonNil(cfg["Path"], cfg["path"])); p != "" {
				qp.Set("path", p)
			}
			if hh := anyToString(firstNonNil(cfg["RequestHost"], cfg["Host"], cfg["host"])); hh != "" {
				qp.Set("host", hh)
			}
		} else if net == "grpc" {
			if svc := anyToString(firstNonNil(cfg["Path"], cfg["path"])); svc != "" {
				qp.Set("serviceName", svc)
			}
		}
		if insecure {
			qp.Set("allowInsecure", "1")
		}
		if pin != "" {
			qp.Set("pinSHA256", pin)
		}
		if sec == "reality" {
			if cfg["PublicKey"] != nil && anyToString(cfg["PublicKey"]) != "" {
				qp.Set("pbk", anyToString(cfg["PublicKey"]))
			}
			if cfg["ShortId"] != nil && anyToString(cfg["ShortId"]) != "" {
				qp.Set("sid", anyToString(cfg["ShortId"]))
			}
			if cfg["SpiderX"] != nil && anyToString(cfg["SpiderX"]) != "" {
				qp.Set("spx", anyToString(cfg["SpiderX"]))
			}
		}
		if fp := anyToString(firstNonNil(cfg["Fingerprint"], cfg["fingerprint"])); fp != "" {
			qp.Set("fp", fp)
		}
		return fmt.Sprintf("vless://%s@%s:%s?%s#%s", uuid, host, port, qp.String(), JSEncodeURIComponent(name))
	case "vmess":
		uuid := anyToString(firstNonNil(cfg["Id"], cfg["id"], cfg["UUID"]))
		if uuid == "" {
			return ""
		}
		aidStr := anyToString(firstNonNil(cfg["AlterId"], cfg["aid"], "0"))
		scyStr := anyToString(firstNonNil(cfg["Security"], cfg["security"], "auto"))
		netStr := strings.ToLower(anyToString(firstNonNil(cfg["Network"], cfg["network"], "tcp")))
		hostStr := anyToString(firstNonNil(cfg["Host"], cfg["host"], sni))
		pathStr := anyToString(firstNonNil(cfg["Path"], cfg["path"], "/"))
		tlsVal := ""
		if strings.ToLower(anyToString(firstNonNil(cfg["StreamSecurity"], cfg["streamSecurity"]))) == "tls" {
			tlsVal = "tls"
		}
		obj := OrderedObject{}
		obj.Set("v", "2")
		obj.Set("ps", name)
		obj.Set("add", server)
		obj.Set("port", port)
		obj.Set("id", uuid)
		obj.Set("aid", aidStr)
		obj.Set("scy", scyStr)
		obj.Set("net", netStr)
		obj.Set("type", "none")
		obj.Set("host", hostStr)
		obj.Set("path", pathStr)
		obj.Set("tls", tlsVal)
		obj.Set("sni", sni)
		js, _ := json.Marshal(obj)
		return "vmess://" + UTF8ToBase64(string(js))
	case "ss":
		method := anyToString(firstNonNil(cfg["Method"], cfg["method"]))
		if method == "" || password == "" {
			return ""
		}
		ui := UTF8ToBase64(method + ":" + password)
		return fmt.Sprintf("ss://%s@%s:%s#%s", ui, host, port, JSEncodeURIComponent(name))
	}
	return ""
}

// ParseV2raynURLToNodeIR directly parses v2rayn:// into NodeIR matching packages/core/src/ir/url-parsers/v2rayn.ts.
func ParseV2raynURLToNodeIR(rawURL string) *NodeIR {
	decoded := DecodeV2raynNodeURL(rawURL)
	if decoded == nil {
		return nil
	}
	cfg := decoded.Config
	tag := anyToString(firstNonNil(cfg["Protocol"], cfg["protocol"], decoded.Protocol))
	proto := v2raynProtoAlias[strings.ToLower(tag)]
	// url-parsers/v2rayn.ts does NOT include vmess in V2RAYN_PROTOCOL_ALIAS.
	if proto == "" || proto == "vmess" {
		return nil
	}
	server := strings.TrimSpace(anyToString(firstNonNil(cfg["Address"], cfg["address"], cfg["Server"], cfg["server"])))
	portFloat, ok := anyToFiniteFloat(firstNonNil(cfg["Port"], cfg["port"]))
	port := int(portFloat)
	if server == "" || !ok || float64(port) != portFloat || port < 1 || port > 65535 {
		return nil
	}
	name := strings.TrimSpace(anyToString(firstNonNil(cfg["Remarks"], cfg["remarks"], cfg["Name"])))
	if name == "" {
		name = proto + "-" + server
	}
	skipCert := v2rayNFlag(firstNonNil(cfg["AllowInsecure"], cfg["allowInsecure"], cfg["Insecure"])) ||
		anyToString(firstNonNil(cfg["Cert"], cfg["cert"])) != ""
	rawNet := strings.ToLower(anyToString(firstNonNil(cfg["Network"], cfg["network"])))
	net := rawNet
	if net == "raw" {
		net = "tcp"
	}
	streamSec := strings.ToLower(anyToString(firstNonNil(cfg["StreamSecurity"], cfg["streamSecurity"])))
	tlsEnabled := streamSec == "tls" || streamSec == "reality"

	auth := &NodeIRAuth{}
	tr := &NodeIRTransport{Type: "tcp"}
	tls := &NodeIRTls{Enabled: false, Security: "none"}
	pp := make(map[string]any)
	var udp *bool

	switch proto {
	case "hysteria2":
		pwd := anyToString(firstNonNil(cfg["Password"], cfg["password"], cfg["Auth"], cfg["auth"]))
		if pwd == "" {
			return nil
		}
		auth.Password = pwd
		tls.Enabled = true
		tls.Security = "tls"
		extra, _ := cfg["ProtoExtraObj"].(map[string]any)
		if up := firstNonNil(cfg["UpMbps"], extra["UpMbps"], cfg["upMbps"]); up != nil && anyToString(up) != "" && up != false && up != float64(0) {
			pp["up"] = anyToString(up) + " Mbps"
		}
		if dn := firstNonNil(cfg["DownMbps"], extra["DownMbps"], cfg["downMbps"]); dn != nil && anyToString(dn) != "" && dn != false && dn != float64(0) {
			pp["down"] = anyToString(dn) + " Mbps"
		}
	case "tuic":
		auth.UUID = anyToString(firstNonNil(cfg["Username"], cfg["Id"], cfg["id"], cfg["UUID"]))
		auth.Password = anyToString(firstNonNil(cfg["Password"], cfg["password"]))
		udp = BoolPtr(true)
		tls.Enabled = true
		tls.Security = "tls"
		if cfg["Alpn"] != nil && anyToString(cfg["Alpn"]) != "" {
			var list []string
			for _, item := range strings.Split(anyToString(cfg["Alpn"]), ",") {
				if t := strings.TrimSpace(item); t != "" {
					list = append(list, t)
				}
			}
			tls.ALPN = list
		}
		extra, _ := cfg["ProtoExtraObj"].(map[string]any)
		if cc := firstNonNil(extra["CongestionControl"], cfg["CongestionControl"], cfg["congestionControl"]); cc != nil && anyToString(cc) != "" {
			pp["congestionController"] = anyToString(cc)
		}
	case "trojan":
		auth.Password = anyToString(firstNonNil(cfg["Password"], cfg["password"], cfg["Id"]))
		tls.Enabled = true
		tls.Security = "tls"
	case "vless":
		uuid := anyToString(firstNonNil(cfg["Id"], cfg["id"], cfg["UUID"], cfg["Password"]))
		if uuid == "" {
			return nil
		}
		auth.UUID = uuid
		if flow := anyToString(firstNonNil(cfg["Flow"], cfg["flow"])); flow != "" {
			auth.Flow = flow
		}
		if net != "" && net != "tcp" {
			tr.Type = net
			if net == "ws" {
				if p := anyToString(firstNonNil(cfg["Path"], cfg["path"])); p != "" {
					tr.Path = p
				}
				if h := anyToString(firstNonNil(cfg["RequestHost"], cfg["Host"], cfg["host"])); h != "" {
					tr.Host = h
					tr.Headers = map[string]any{"Host": h}
				}
			} else if net == "grpc" {
				if p := anyToString(firstNonNil(cfg["Path"], cfg["path"])); p != "" {
					tr.ServiceName = p
				}
			}
		}
		if streamSec == "reality" {
			tls.Enabled = true
			tls.Security = "reality"
			r := &NodeIRReality{}
			hasR := false
			if cfg["PublicKey"] != nil && anyToString(cfg["PublicKey"]) != "" {
				r.PublicKey = anyToString(cfg["PublicKey"])
				hasR = true
			}
			if cfg["ShortId"] != nil && anyToString(cfg["ShortId"]) != "" {
				r.ShortID = anyToString(cfg["ShortId"])
				hasR = true
			}
			if hasR {
				tls.Reality = r
			}
		} else if tlsEnabled {
			tls.Enabled = true
			tls.Security = "tls"
		}
	case "anytls":
		auth.Password = anyToString(firstNonNil(cfg["Password"], cfg["password"]))
		udp = BoolPtr(true)
		tls.Enabled = true
		tls.Security = "tls"
	case "ss":
		cipher := anyToString(firstNonNil(cfg["Method"], cfg["method"]))
		pwd := anyToString(firstNonNil(cfg["Password"], cfg["password"]))
		if cipher == "" || pwd == "" {
			return nil
		}
		auth.Cipher = cipher
		auth.Password = pwd
		udp = BoolPtr(true)
	default:
		return nil
	}

	if sni := firstNonNil(cfg["Sni"], cfg["sni"], cfg["ServerName"]); sni != nil && anyToString(sni) != "" {
		tls.SNI = StrPtr(anyToString(sni))
	}
	if fp := firstNonNil(cfg["Fingerprint"], cfg["fingerprint"]); fp != nil && anyToString(fp) != "" {
		tls.ClientFingerprint = anyToString(fp)
	}
	if skipCert {
		tls.SkipCertVerify = BoolPtr(true)
	}

	ir := &NodeIR{
		Name:      name,
		Protocol:  proto,
		Server:    server,
		Port:      port,
		UDP:       udp,
		Auth:      auth,
		Transport: tr,
		TLS:       tls,
	}
	if len(pp) > 0 {
		ir.ProtocolParams = pp
	}
	return ir
}

func firstNonEmptyQuery(params *QueryParams, keys ...string) string {
	for _, k := range keys {
		if v := params.GetOr(k); v != "" {
			return v
		}
	}
	return ""
}
