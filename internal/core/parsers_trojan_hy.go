package core

import (
	"strconv"
	"strings"
)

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
		if sn := firstNonEmptyQuery(params, "serviceName", "servicename"); sn != "" {
			tr.ServiceName = sn
		}
		if mode := params.GetOr("mode"); mode != "" {
			tr.Mode = mode
		}
	case "xhttp":
		if p := params.GetOr("path"); p != "" {
			tr.Path = p
		}
		if h := params.GetOr("host"); h != "" {
			tr.Host = h
		}
		if m := params.GetOr("mode"); m != "" {
			tr.Mode = m
		}
	case "httpupgrade":
		if p := params.GetOr("path"); p != "" {
			tr.Path = p
		}
		if h := params.GetOr("host"); h != "" {
			tr.Host = h
		}
	}

	sec := strings.ToLower(strings.TrimSpace(params.GetOr("security")))
	isReality := sec == "reality"
	var reality *NodeIRReality
	if isReality {
		reality = parseRealityOpts(params)
	}
	ech := BuildECHConfig(params.GetOr("ech"))
	enabled := true
	secOut := "tls"
	if isReality {
		secOut = "reality"
	} else if sec == "none" {
		enabled = false
		secOut = "none"
	}
	tls := &NodeIRTls{
		Enabled:           enabled,
		Security:          secOut,
		ClientFingerprint: params.GetOr("fp"),
		Reality:           reality,
		ECH:               ech,
	}
	if sni := firstNonEmptyQuery(params, "sni", "peer"); sni != "" {
		tls.SNI = StrPtr(sni)
	}
	if isTruthyQuery(params, "allowInsecure", "insecure") {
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
