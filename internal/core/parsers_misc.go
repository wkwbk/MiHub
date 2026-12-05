package core

import (
	"encoding/base64"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

var (
	explicitPortBRe = regexp.MustCompile(`\]:\d+$`)
	explicitPortHRe = regexp.MustCompile(`:\d+$`)
)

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
	username, password := splitProxyUserPass(userInfo)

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
	username, password := splitProxyUserPass(userInfo)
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

func splitProxyUserPass(userInfo string) (string, string) {
	username, password := splitUserPass(userInfo)
	if password == "" && username != "" && !strings.Contains(userInfo, ":") {
		if decUser, decPass, ok := decodeSocksBase64UserPass(username); ok {
			return decUser, decPass
		}
	}
	return username, password
}

func decodeSocksBase64UserPass(raw string) (string, string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.Contains(trimmed, ":") {
		return "", "", false
	}
	var dec []byte
	var err error
	for _, enc := range []*base64.Encoding{
		base64.StdEncoding,
		base64.RawStdEncoding,
		base64.RawURLEncoding,
		base64.URLEncoding,
	} {
		if dec, err = enc.DecodeString(trimmed); err == nil {
			break
		}
	}
	if err != nil || len(dec) == 0 || !utf8.Valid(dec) {
		return "", "", false
	}
	s := string(dec)
	colon := strings.IndexByte(s, ':')
	if colon <= 0 {
		return "", "", false
	}
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return "", "", false
		}
	}
	return s[:colon], s[colon+1:], true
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
	if server != "" && port == 0 && !strings.HasSuffix(hostPortStr, ":0") {
		port = 443
	}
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
	username, password := splitProxyUserPass(userInfo)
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
