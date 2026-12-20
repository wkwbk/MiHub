package core

import (
	"fmt"
	"math"
	"strings"
)

var clashTypeToIRProtocol = map[string]string{
	"ss":           "ss",
	"shadowsocks":  "ss",
	"ssr":          "ssr",
	"shadowsocksr": "ssr",
	"vmess":        "vmess",
	"vless":        "vless",
	"trojan":       "trojan",
	"hysteria":     "hysteria",
	"hysteria2":    "hysteria2",
	"hy2":          "hysteria2",
	"hy":           "hysteria2",
	"tuic":         "tuic",
	"anytls":       "anytls",
	"snell":        "snell",
	"socks5":       "socks5",
	"socks5-tls":   "socks5",
	"http":         "http",
	"https":        "https",
	"wireguard":    "wireguard",
	"naive":        "naive+https",
	"naive+https":  "naive+https",
	"naive+quic":   "naive+quic",
	"naive+http":   "naive+http",
	"mieru":        "mierus",
	"mierus":       "mierus",
	"masque":       "masque",
	"openvpn":      "openvpn",
}

var clashNonProxyGroupTypes = map[string]bool{
	"select":       true,
	"url-test":     true,
	"fallback":     true,
	"load-balance": true,
	"relay":        true,
	"direct":       true,
	"reject":       true,
	"reject-drop":  true,
	"compatible":   true,
	"pass":         true,
	"dns":          true,
}

func isRawOnlyClashProtocol(protocol string, isUnknownRaw bool) bool {
	return isUnknownRaw || protocol == "masque" || protocol == "openvpn"
}

func isClashTLSCapableProtocol(protocol string) bool {
	switch strings.ToLower(protocol) {
	case "vmess", "vless", "trojan", "ss", "hysteria", "hysteria2", "tuic", "anytls", "http", "https", "socks5", "naive+https", "naive+quic":
		return true
	}
	return false
}

// ConvertClashProxyToURL converts a parsed Clash proxy map into a standard proxy URI.
// Non-URI protocols (masque, openvpn, unknown raw types) return "".
func ConvertClashProxyToURL(rawProxy map[string]any) string {
	if rawProxy == nil {
		return ""
	}
	rawType := strings.ToLower(strings.TrimSpace(anyToString(rawProxy["type"])))
	if rawType == "" || clashNonProxyGroupTypes[rawType] {
		return ""
	}
	protocol := resolveProtocolFromClashProxy(rawProxy)
	if protocol == "" || isRawOnlyClashProtocol(protocol, false) {
		return ""
	}
	validateFalse := false
	ir := ClashProxyToNodeIR(rawProxy, ParseNodeIROptions{Validate: &validateFalse})
	if ir == nil || isRawOnlyClashProtocol(ir.Protocol, false) {
		return ""
	}
	return SerializeNodeIRToURL(ir)
}

func resolveProtocolFromClashProxy(proxy map[string]any) string {
	rawType := strings.ToLower(strings.TrimSpace(anyToString(proxy["type"])))
	if rawType == "" {
		return ""
	}
	if rawType == "http" {
		if b, ok := proxy["tls"].(bool); ok && b {
			return "https"
		}
		return "http"
	}
	if rawType == "naive" || strings.EqualFold(anyToString(proxy["protocol"]), "naive") {
		if b, ok := proxy["quic"].(bool); ok && b {
			return "naive+quic"
		}
		if anyToString(proxy["scheme"]) == "naive+http" {
			return "naive+http"
		}
		return "naive+https"
	}
	return clashTypeToIRProtocol[rawType]
}

func extractTransportFromClashProxy(proxy map[string]any, protocol string) *NodeIRTransport {
	if protocol == "wireguard" {
		return &NodeIRTransport{Type: "udp"}
	}
	if protocol == "hysteria" && anyToString(proxy["protocol"]) == "udp" {
		return &NodeIRTransport{Type: "udp"}
	}
	if protocol == "naive+quic" {
		return &NodeIRTransport{Type: "quic"}
	}
	net := strings.ToLower(strings.TrimSpace(anyToString(proxy["network"])))
	if net == "" {
		net = "tcp"
	}
	tr := &NodeIRTransport{Type: net}
	switch net {
	case "ws":
		if wsOpts, ok := firstNonNil(proxy["ws-opts"], proxy["wsOpts"]).(map[string]any); ok {
			if p := anyToString(wsOpts["path"]); p != "" {
				tr.Path = p
			}
			if hdrs, ok := wsOpts["headers"].(map[string]any); ok && len(hdrs) > 0 {
				cp := make(map[string]any, len(hdrs))
				for k, v := range hdrs {
					cp[k] = v
				}
				tr.Headers = cp
				if h := getHeaderHost(cp); h != "" {
					tr.Host = h
				}
			}
		}
	case "grpc":
		if goOpts, ok := firstNonNil(proxy["grpc-opts"], proxy["grpcOpts"]).(map[string]any); ok {
			if sn := anyToString(firstNonNil(goOpts["grpc-service-name"], goOpts["serviceName"])); sn != "" {
				tr.ServiceName = sn
			}
			if m := anyToString(firstNonNil(goOpts["grpc-mode"], goOpts["mode"])); m != "" {
				tr.Mode = m
			}
		}
	case "h2", "http":
		camelKey := net + "Opts"
		if opts, ok := firstNonNil(proxy[net+"-opts"], proxy[camelKey]).(map[string]any); ok {
			if pv := opts["path"]; pv != nil {
				switch pt := pv.(type) {
				case []any:
					if len(pt) > 0 {
						tr.Path = anyToString(pt[0])
					}
				case []string:
					if len(pt) > 0 {
						tr.Path = pt[0]
					}
				default:
					tr.Path = anyToString(pv)
				}
			}
			if opts["host"] != nil {
				tr.Host = opts["host"]
			}
			if hdrs, ok := opts["headers"].(map[string]any); ok && len(hdrs) > 0 {
				tr.Headers = hdrs
				if tr.Host == nil {
					if h := getHeaderHost(hdrs); h != "" {
						tr.Host = h
					}
				}
			}
		}
	case "quic":
		if qo, ok := firstNonNil(proxy["quic-opts"], proxy["quicOpts"]).(map[string]any); ok {
			if hdr, ok := qo["header"].(map[string]any); ok && hdr["type"] != nil {
				tr.HeaderType = anyToString(hdr["type"])
			}
			if qo["security"] != nil {
				tr.QuicSecurity = anyToString(qo["security"])
			}
			if qo["key"] != nil {
				tr.QuicKey = anyToString(qo["key"])
			}
		}
	case "httpupgrade":
		if huo, ok := firstNonNil(proxy["httpupgrade-opts"], proxy["httpupgradeOpts"]).(map[string]any); ok {
			if huo["path"] != nil {
				tr.Path = anyToString(huo["path"])
			}
			if huo["host"] != nil {
				tr.Host = huo["host"]
			}
		}
	case "xhttp":
		if xo, ok := firstNonNil(proxy["xhttp-opts"], proxy["xhttpOpts"]).(map[string]any); ok {
			if xo["path"] != nil {
				tr.Path = anyToString(xo["path"])
			}
			if xo["host"] != nil {
				tr.Host = xo["host"]
			}
			if xo["mode"] != nil {
				tr.Mode = anyToString(xo["mode"])
			}
			if hdrs, ok := xo["headers"].(map[string]any); ok {
				tr.Headers = hdrs
			}
			cp := make(map[string]any, len(xo))
			for k, v := range xo {
				cp[k] = v
			}
			tr.XhttpOpts = cp
		}
	}
	return tr
}

func extractTLSFromClashProxy(proxy map[string]any, protocol, rawType string) *NodeIRTls {
	alwaysTLS := protocol == "trojan" || protocol == "hysteria" || protocol == "hysteria2" ||
		protocol == "tuic" || protocol == "anytls" || protocol == "https" ||
		protocol == "naive+https" || protocol == "naive+quic" || rawType == "socks5-tls"

	realityOpts, hasRealityOpts := firstNonNil(proxy["reality-opts"], proxy["realityOpts"]).(map[string]any)
	echOpts, hasEchOpts := firstNonNil(proxy["ech-opts"], proxy["echOpts"]).(map[string]any)
	tlsBool, _ := proxy["tls"].(bool)
	isReality := hasRealityOpts && len(realityOpts) > 0
	echEnable := true
	if b, ok := echOpts["enable"].(bool); ok {
		echEnable = b
	}
	enabled := alwaysTLS || tlsBool || isReality || (hasEchOpts && echEnable)

	sec := "none"
	if isReality {
		sec = "reality"
	} else if enabled {
		sec = "tls"
	}

	tls := &NodeIRTls{
		Enabled:  enabled,
		Security: sec,
	}

	if sv, has := proxy["servername"]; has {
		s := anyToString(sv)
		tls.SNI = &s
	} else if sv, has := proxy["sni"]; has {
		s := anyToString(sv)
		tls.SNI = &s
	}

	if alpn := readStringList(proxy["alpn"]); len(alpn) > 0 {
		tls.ALPN = alpn
	}
	if scv, ok := firstNonNil(proxy["skip-cert-verify"], proxy["skipCertVerify"]).(bool); ok {
		tls.SkipCertVerify = &scv
	}
	if fp := anyToString(firstNonNil(proxy["client-fingerprint"], proxy["clientFingerprint"], proxy["fp"])); fp != "" {
		tls.ClientFingerprint = fp
	}
	if fp := anyToString(proxy["fingerprint"]); fp != "" {
		if protocol == "hysteria2" {
			tls.Fingerprint = fp
		} else if tls.ClientFingerprint == "" {
			tls.ClientFingerprint = fp
		}
	}
	if p := anyToString(firstNonNil(proxy["pinnedPeerCertSha256"], proxy["pinned-peer-cert-sha256"], proxy["peer-cert-sha256"], proxy["certSha256"])); p != "" {
		tls.PinnedPeerCertSha256 = p
	}
	if p := anyToString(proxy["server-cert-fingerprint-sha256"]); p != "" {
		tls.ServerCertFingerprintSha256 = p
	}
	if dsni, ok := proxy["disable-sni"].(bool); ok {
		tls.DisableSNI = &dsni
	}

	if isReality {
		r := &NodeIRReality{}
		hasR := false
		if v := anyToString(firstNonNil(realityOpts["public-key"], realityOpts["publicKey"], realityOpts["public_key"])); v != "" {
			r.PublicKey = v
			hasR = true
		}
		if v := anyToString(firstNonNil(realityOpts["short-id"], realityOpts["shortId"], realityOpts["short_id"])); v != "" {
			r.ShortID = v
			hasR = true
		}
		if v := anyToString(firstNonNil(realityOpts["spider-x"], realityOpts["spiderX"])); v != "" {
			r.SpiderX = v
			hasR = true
		}
		if sxmRaw := firstNonNil(realityOpts["support-x25519mlkem768"], realityOpts["support_x25519mlkem768"]); sxmRaw != nil {
			switch bv := sxmRaw.(type) {
			case bool:
				r.SupportX25519mlkem768 = &bv
				hasR = true
			case string:
				lowerS := strings.ToLower(strings.TrimSpace(bv))
				if lowerS == "true" || lowerS == "1" {
					t := true
					r.SupportX25519mlkem768 = &t
					hasR = true
				} else if lowerS == "false" || lowerS == "0" {
					f := false
					r.SupportX25519mlkem768 = &f
					hasR = true
				}
			case int, int64, float64:
				if f, ok := anyToFiniteFloat(bv); ok {
					b := f == 1
					r.SupportX25519mlkem768 = &b
					hasR = true
				}
			}
		}
		if v := anyToString(firstNonNil(realityOpts["mldsa65-verify"], realityOpts["mldsa65Verify"])); v != "" {
			r.Mldsa65Verify = v
			hasR = true
		}
		if hasR {
			tls.Reality = r
		}
	}

	if hasEchOpts && len(echOpts) > 0 {
		e := &NodeIREch{}
		hasE := false
		if b, ok := echOpts["enable"].(bool); ok {
			e.Enabled = &b
			hasE = true
		}
		if v := anyToString(echOpts["config"]); v != "" {
			e.Config = v
			hasE = true
		}
		if v := anyToString(echOpts["query-server-name"]); v != "" {
			e.QueryServerName = v
			hasE = true
		}
		if hasE {
			tls.ECH = e
		}
	}

	return tls
}

func extractClashProtocolParams(proxy map[string]any, protocol, rawType string) map[string]any {
	pp := make(map[string]any)
	switch protocol {
	case "ss":
		if proxy["plugin"] != nil && anyToString(proxy["plugin"]) != "" {
			pp["plugin"] = anyToString(proxy["plugin"])
		}
		if po, ok := firstNonNil(proxy["plugin-opts"], proxy["pluginOpts"]).(map[string]any); ok && len(po) > 0 {
			cp := make(map[string]any, len(po))
			for k, v := range po {
				cp[k] = v
			}
			pp["pluginOpts"] = cp
		}
		for _, pair := range [][2]string{
			{"obfs", "obfs"},
			{"obfs-host", "obfsHost"},
			{"obfs-uri", "obfsUri"},
			{"udp-port", "udpPort"},
		} {
			if proxy[pair[0]] != nil {
				pp[pair[1]] = proxy[pair[0]]
			}
		}
	case "trojan":
		if proxy["obfs"] != nil {
			pp["obfs"] = proxy["obfs"]
		}
		if proxy["obfs-host"] != nil {
			pp["obfsHost"] = proxy["obfs-host"]
		}
	case "ssr":
		if proxy["protocol"] != nil {
			pp["ssrProtocol"] = anyToString(proxy["protocol"])
		}
		if proxy["obfs"] != nil {
			pp["obfs"] = anyToString(proxy["obfs"])
		}
		if proxy["obfs-param"] != nil {
			pp["obfsParam"] = anyToString(proxy["obfs-param"])
		}
		if proxy["protocol-param"] != nil {
			pp["protocolParam"] = anyToString(proxy["protocol-param"])
		}
		if proxy["group"] != nil {
			pp["group"] = anyToString(proxy["group"])
		}
		if proxy["udpport"] != nil {
			pp["udpport"] = proxy["udpport"]
		}
	case "hysteria2", "hysteria":
		for _, pair := range [][2]string{
			{"obfs", "obfs"},
			{"obfs-password", "obfsPassword"},
			{"ports", "ports"},
			{"hop-interval", "hopInterval"},
			{"up", "up"},
			{"down", "down"},
			{"fast-open", "fastOpen"},
			{"handshake-timeout", "handshakeTimeout"},
			{"realm-opts", "realmOpts"},
		} {
			if proxy[pair[0]] != nil {
				pp[pair[1]] = proxy[pair[0]]
			}
		}
		if pp["ports"] == nil && proxy["port-hopping"] != nil {
			pp["ports"] = proxy["port-hopping"]
		}
		if proxy["port-hopping-interval"] != nil {
			pp["portHoppingInterval"] = proxy["port-hopping-interval"]
		}
		if pp["up"] == nil && proxy["up-mbps"] != nil {
			pp["up"] = proxy["up-mbps"]
		}
		if pp["down"] == nil {
			if d := firstNonNil(proxy["down-mbps"], proxy["download-bandwidth"]); d != nil {
				pp["down"] = d
			}
		}
		if protocol == "hysteria" && proxy["protocol"] != nil {
			pp["hyProtocol"] = proxy["protocol"]
		}
	case "tuic":
		for _, pair := range [][2]string{
			{"congestion-controller", "congestionController"},
			{"udp-relay-mode", "udpRelayMode"},
			{"udp-over-stream", "udpOverStream"},
			{"heartbeat", "heartbeat"},
			{"heartbeat-interval", "heartbeatInterval"},
			{"request-timeout", "requestTimeout"},
			{"cwnd", "cwnd"},
			{"bbr-profile", "bbrProfile"},
			{"max-udp-relay-packet-size", "maxUdpRelayPacketSize"},
			{"max-open-streams", "maxOpenStreams"},
			{"fast-open", "fastOpen"},
			{"network", "network"},
		} {
			if proxy[pair[0]] != nil {
				pp[pair[1]] = proxy[pair[0]]
			}
		}
		if pp["congestionController"] == nil && proxy["congestion"] != nil {
			pp["congestionController"] = proxy["congestion"]
		}
		if proxy["port-hopping"] != nil {
			pp["ports"] = proxy["port-hopping"]
		}
		if proxy["port-hopping-interval"] != nil {
			pp["portHoppingInterval"] = proxy["port-hopping-interval"]
		}
		if z := firstNonNil(proxy["zero-rtt-handshake"], proxy["reduce-rtt"]); z != nil {
			pp["zeroRttHandshake"] = z
		}
	case "snell":
		if proxy["version"] != nil {
			pp["version"] = proxy["version"]
		}
		if proxy["reuse"] != nil {
			pp["reuse"] = proxy["reuse"]
		}
		if oo := firstNonNil(proxy["obfs-opts"], proxy["pluginOpts"]); oo != nil {
			pp["obfsOpts"] = oo
		}
		if proxy["ecn"] != nil {
			pp["ecn"] = proxy["ecn"]
		}
	case "anytls":
		if proxy["padding"] != nil {
			pp["padding"] = proxy["padding"]
		}
		if proxy["reuse"] != nil {
			pp["reuse"] = proxy["reuse"]
		}
	case "socks5":
		if rawType == "socks5-tls" || proxy["tls"] == true {
			pp["socksTls"] = true
		}
	case "naive+https", "naive+quic", "naive+http":
		if proxy["padding"] != nil {
			pp["padding"] = proxy["padding"]
		}
		if proxy["extra-headers"] != nil {
			pp["extraHeaders"] = proxy["extra-headers"]
		}
		if protocol == "naive+quic" || proxy["quic"] == true {
			pp["quic"] = true
		}
	case "wireguard":
		addrs := CollectRawWireguardAddresses(proxy["addresses"], proxy["ip"], proxy["ipv6"], proxy["local-address"])
		if len(addrs) > 0 {
			pp["addresses"] = addrs
		}
		ipv4, ipv6 := ExtractWireguardBareIPPair(addrs)
		if ipv4 != "" {
			pp["ip"] = ipv4
		}
		if ipv6 != "" {
			pp["ipv6"] = ipv6
		}
		var peer0 map[string]any
		if peers, ok := proxy["peers"].([]any); ok && len(peers) > 0 {
			pp["peers"] = cloneRawValue(peers)
			if p0, ok := peers[0].(map[string]any); ok {
				peer0 = p0
			}
		}
		if awg, ok := proxy["amnezia-wg-option"].(map[string]any); ok && len(awg) > 0 {
			pp["amneziaWgOption"] = CloneRawMap(awg)
		}
		if aips := firstNonNil(proxy["allowed-ips"], proxy["allowedIPs"], peer0["allowed-ips"], peer0["allowedIPs"]); aips != nil {
			pp["allowedIps"] = aips
		}
		if res := ParseWireguardReserved(firstNonNil(proxy["reserved"], peer0["reserved"])); res != nil {
			pp["reserved"] = res
		}
		if proxy["mtu"] != nil {
			pp["mtu"] = proxy["mtu"]
		}
		if proxy["dns"] != nil {
			pp["dns"] = proxy["dns"]
		}
		if ka := firstNonNil(proxy["persistent-keepalive"], peer0["persistent-keepalive"]); ka != nil {
			pp["persistentKeepalive"] = ka
		}
		if proxy["remote-dns-resolve"] != nil {
			pp["remoteDnsResolve"] = proxy["remote-dns-resolve"]
		}
	case "masque":
		for _, pair := range [][2]string{
			{"uri", "uri"},
			{"network", "network"},
			{"ip", "ip"},
			{"congestion-controller", "congestionController"},
			{"ip-stack", "ipStack"},
			{"handshake-timeout", "handshakeTimeout"},
			{"mtu", "mtu"},
			{"dns", "dns"},
			{"remote-dns-resolve", "remoteDnsResolve"},
		} {
			if proxy[pair[0]] != nil {
				pp[pair[1]] = cloneRawValue(proxy[pair[0]])
			}
		}
	case "openvpn":
		for _, pair := range [][2]string{
			{"proto", "proto"},
			{"dev", "dev"},
			{"cipher", "cipher"},
			{"data-ciphers", "dataCiphers"},
			{"auth", "auth"},
			{"ping", "ping"},
			{"ping-restart", "pingRestart"},
			{"handshake-timeout", "handshakeTimeout"},
		} {
			if proxy[pair[0]] != nil {
				pp[pair[1]] = cloneRawValue(proxy[pair[0]])
			}
		}
	case "mierus":
		for _, pair := range [][2]string{
			{"transport", "transport"},
			{"multiplexing", "multiplexing"},
			{"handshake-mode", "handshakeMode"},
			{"mtu", "mtu"},
			{"profile", "profile"},
		} {
			if proxy[pair[0]] != nil {
				pp[pair[1]] = proxy[pair[0]]
			}
		}
	}
	if proxy["shadow-tls-password"] != nil {
		pp["shadowTlsPassword"] = anyToString(proxy["shadow-tls-password"])
	}
	if proxy["shadow-tls-sni"] != nil {
		pp["shadowTlsSni"] = anyToString(proxy["shadow-tls-sni"])
	}
	if proxy["shadow-tls-version"] != nil {
		pp["shadowTlsVersion"] = proxy["shadow-tls-version"]
	}
	return pp
}

// ClashProxyToNodeIR converts a Clash/Mihomo proxy map into NodeIR.
// Supports WireGuard peers[], amnezia-wg-option, masque, openvpn, and unknown future Clash types via RawFormat/RawConfig.
func ClashProxyToNodeIR(proxy map[string]any, opts ParseNodeIROptions) *NodeIR {
	if proxy == nil {
		return nil
	}
	rawType := strings.ToLower(strings.TrimSpace(anyToString(proxy["type"])))
	if rawType == "" || clashNonProxyGroupTypes[rawType] {
		return nil
	}
	protocol := resolveProtocolFromClashProxy(proxy)
	isUnknownRaw := false
	if protocol == "" {
		protocol = rawType
		isUnknownRaw = true
	}
	isRawOnly := isRawOnlyClashProtocol(protocol, isUnknownRaw)

	server := strings.TrimSpace(anyToString(proxy["server"]))
	portFloat, portOK := anyToFiniteFloat(proxy["port"])
	port := int(portFloat)
	validPort := portOK && float64(port) == portFloat && port >= 1 && port <= 65535

	var peer0 map[string]any
	var hasPeers bool
	if peers, ok := proxy["peers"].([]any); ok && len(peers) > 0 {
		hasPeers = true
		if p0, ok := peers[0].(map[string]any); ok {
			peer0 = p0
		}
	}
	if (protocol == "wireguard" || isUnknownRaw) && peer0 != nil {
		if server == "" {
			server = strings.TrimSpace(anyToString(peer0["server"]))
		}
		if !validPort {
			pf, ok := anyToFiniteFloat(peer0["port"])
			p := int(pf)
			if ok && float64(p) == pf && p >= 1 && p <= 65535 {
				port = p
				validPort = true
			}
		}
	}

	if !isRawOnly {
		if server == "" || !validPort {
			return nil
		}
	} else {
		if !validPort {
			port = 0
		}
		if server == "" && !hasPeers && strings.TrimSpace(anyToString(proxy["name"])) == "" {
			return nil
		}
	}

	auth := &NodeIRAuth{}
	hasAuth := false
	if u := anyToString(firstNonNil(proxy["uuid"], proxy["UUID"])); u != "" {
		auth.UUID = u
		hasAuth = true
	}
	if pv := firstNonNil(proxy["password"], proxy["auth"]); pv != nil {
		auth.Password = anyToString(pv)
		hasAuth = true
	}
	if proxy["username"] != nil {
		auth.Username = anyToString(proxy["username"])
		hasAuth = true
	}
	if c := anyToString(proxy["cipher"]); c != "" {
		auth.Cipher = c
		hasAuth = true
	}
	if aidVal, ok := anyToFiniteFloat(proxy["alterId"]); ok {
		a := int(math.Trunc(aidVal))
		if a < 0 {
			a = 0
		}
		auth.AlterID = &a
		hasAuth = true
	}
	if proxy["psk"] != nil {
		auth.PSK = anyToString(proxy["psk"])
		hasAuth = true
	}
	if proxy["token"] != nil {
		auth.Token = anyToString(proxy["token"])
		hasAuth = true
	}
	if pk := anyToString(proxy["private-key"]); pk != "" {
		auth.PrivateKey = pk
		hasAuth = true
	}
	if pk := anyToString(firstNonNil(proxy["public-key"], proxy["publicKey"], peer0["public-key"], peer0["publicKey"])); pk != "" {
		auth.PublicKey = pk
		hasAuth = true
	}
	if psk := anyToString(firstNonNil(proxy["pre-shared-key"], proxy["preshared-key"], proxy["presharedKey"], peer0["pre-shared-key"], peer0["preshared-key"], peer0["presharedKey"])); psk != "" {
		auth.PresharedKey = psk
		hasAuth = true
	}
	if f := anyToString(proxy["flow"]); f != "" {
		auth.Flow = f
		hasAuth = true
	}
	if e := anyToString(proxy["encryption"]); e != "" {
		auth.Encryption = e
		hasAuth = true
	}

	name := strings.TrimSpace(anyToString(proxy["name"]))
	if name == "" {
		if server != "" {
			name = fmt.Sprintf("%s-%s", protocol, server)
		} else {
			name = protocol
		}
	}

	ir := &NodeIR{
		ID:            anyToString(proxy["id"]),
		Name:          name,
		Protocol:      protocol,
		Server:        server,
		Port:          port,
		DialerProxy:   anyToString(proxy["dialer-proxy"]),
		InterfaceName: anyToString(proxy["interface-name"]),
		IPVersion:     anyToString(proxy["ip-version"]),
		Transport:     extractTransportFromClashProxy(proxy, protocol),
		TLS:           extractTLSFromClashProxy(proxy, protocol, rawType),
		SourceURL:     opts.SourceURL,
	}
	if u, ok := proxy["udp"].(bool); ok {
		ir.UDP = &u
	}
	if t, ok := proxy["tfo"].(bool); ok {
		ir.TFO = &t
	}
	if hasAuth {
		ir.Auth = auth
	}
	if metaMap, ok := proxy["metadata"].(map[string]any); ok && len(metaMap) > 0 {
		m := &NodeIRMetadata{
			Region:       anyToString(metaMap["region"]),
			Flag:         anyToString(metaMap["flag"]),
			CleanName:    anyToString(metaMap["cleanName"]),
			Tags:         readStringList(metaMap["tags"]),
			OriginalName: anyToString(metaMap["originalName"]),
		}
		if mv, ok := anyToFiniteFloat(metaMap["multiplier"]); ok {
			m.Multiplier = mv
		}
		ir.Metadata = m
	}
	if pp := extractClashProtocolParams(proxy, protocol, rawType); len(pp) > 0 {
		ir.ProtocolParams = pp
	}

	shouldKeepRaw := isRawOnly ||
		(protocol == "wireguard" && (proxy["peers"] != nil || proxy["amnezia-wg-option"] != nil)) ||
		strings.TrimSpace(anyToString(proxy["dialer-proxy"])) != ""
	if shouldKeepRaw {
		ir.RawFormat = "clash"
		ir.RawConfig = CloneRawMap(proxy)
	}

	if opts.Validate != nil && !*opts.Validate {
		return ir
	}
	if !ValidateNodeIR(ir) {
		return nil
	}
	return ir
}

// NodeIRToClashProxy converts NodeIR into a Mihomo/Clash proxy map.
func NodeIRToClashProxy(ir *NodeIR, opts ClashProxyOptions) map[string]any {
	if ir == nil {
		return nil
	}
	// Lossless passthrough for Clash-origin raw configs (WireGuard peers/AmneziaWG, MASQUE, OpenVPN, dialer-proxy, future types).
	if ir.RawFormat == "clash" && len(ir.RawConfig) > 0 {
		out := CloneRawMap(ir.RawConfig)
		out["name"] = ir.Name
		if ir.DialerProxy != "" {
			out["dialer-proxy"] = ir.DialerProxy
		} else {
			delete(out, "dialer-proxy")
		}
		if ir.InterfaceName != "" {
			out["interface-name"] = ir.InterfaceName
		}
		if ir.IPVersion != "" {
			out["ip-version"] = ir.IPVersion
		}
		if ir.UDP != nil && out["udp"] == nil {
			out["udp"] = *ir.UDP
		}
		if ir.TFO != nil && out["tfo"] == nil {
			out["tfo"] = *ir.TFO
		}
		if ir.TLS != nil && ir.TLS.SkipCertVerify != nil && *ir.TLS.SkipCertVerify && isClashTLSCapableProtocol(ir.Protocol) {
			out["skip-cert-verify"] = true
		}
		if opts.StripMetadata {
			delete(out, "metadata")
		}
		return out
	}

	// Cross-format guard for Sing-Box-origin raw configs.
	if ir.RawFormat == "singbox-endpoint" || ir.RawFormat == "singbox-outbound" {
		lowProto := strings.ToLower(strings.TrimSpace(ir.Protocol))
		if lowProto == "masque" {
			return singboxMasqueIRToClashProxy(ir, opts)
		}
		if _, ok := clashTypeToIRProtocol[lowProto]; !ok {
			return nil
		}
		if lowProto == "openvpn" {
			return nil
		}
	}
	stripEchFP := opts.StripEchFingerprintConflict == nil || *opts.StripEchFingerprintConflict
	validateFP := opts.ValidateClientFingerprint == nil || *opts.ValidateClientFingerprint

	protocol := strings.ToLower(ir.Protocol)
	clashType := protocol
	switch {
	case protocol == "mierus":
		clashType = "mieru"
	case protocol == "https":
		clashType = "http"
	case strings.HasPrefix(protocol, "naive+"):
		clashType = "naive"
	}

	auth := ir.Auth
	if auth == nil {
		auth = &NodeIRAuth{}
	}
	tr := ir.Transport
	if tr == nil {
		tr = &NodeIRTransport{}
	}
	tls := ir.TLS
	if tls == nil {
		tls = &NodeIRTls{}
	}
	pp := ir.ProtocolParams
	if pp == nil {
		pp = map[string]any{}
	}

	proxy := map[string]any{
		"name":   ir.Name,
		"type":   clashType,
		"server": ir.Server,
		"port":   ir.Port,
	}

	if protocol == "socks5" && (pp["socksTls"] == true || tls.Enabled) {
		proxy["type"] = "socks5-tls"
	}
	if ir.UDP != nil {
		proxy["udp"] = *ir.UDP
	}
	if ir.TFO != nil {
		proxy["tfo"] = *ir.TFO
	}
	if ir.DialerProxy != "" {
		proxy["dialer-proxy"] = ir.DialerProxy
	}
	if ir.InterfaceName != "" {
		proxy["interface-name"] = ir.InterfaceName
	}
	if ir.IPVersion != "" {
		proxy["ip-version"] = ir.IPVersion
	}

	// Protocol-specific authentication fields
	if auth.UUID != "" {
		proxy["uuid"] = auth.UUID
	}
	if auth.Password != "" {
		proxy["password"] = auth.Password
	}
	if protocol == "hysteria2" && auth.Password != "" {
		proxy["auth"] = auth.Password
	}
	if auth.Username != "" {
		proxy["username"] = auth.Username
	}
	if auth.Cipher != "" {
		proxy["cipher"] = auth.Cipher
	}
	if auth.AlterID != nil {
		proxy["alterId"] = *auth.AlterID
	}
	if auth.PSK != "" {
		proxy["psk"] = auth.PSK
	}
	if auth.Token != "" {
		proxy["token"] = auth.Token
	}
	if auth.PrivateKey != "" {
		proxy["private-key"] = auth.PrivateKey
	}
	if auth.PublicKey != "" {
		proxy["public-key"] = auth.PublicKey
	}
	if protocol == "wireguard" {
		if auth.PresharedKey != "" {
			proxy["pre-shared-key"] = auth.PresharedKey
		}
	} else if auth.PresharedKey != "" {
		proxy["preshared-key"] = auth.PresharedKey
	}
	if auth.Flow != "" {
		proxy["flow"] = auth.Flow
	}
	if auth.Encryption != "" {
		proxy["encryption"] = auth.Encryption
	}

	// Transport fields
	net := tr.Type
	if net == "xdrive" {
		return nil
	}
	if net != "" && net != "tcp" && net != "udp" {
		proxy["network"] = net
		switch net {
		case "ws":
			wsOpts := make(map[string]any)
			if tr.Path != "" {
				wsOpts["path"] = tr.Path
			}
			hdrs := make(map[string]any)
			for k, v := range tr.Headers {
				hdrs[k] = v
			}
			if tr.Host != nil && hdrs["Host"] == nil {
				hdrs["Host"] = anyToString(tr.Host)
			}
			if len(hdrs) > 0 {
				wsOpts["headers"] = hdrs
			}
			if len(wsOpts) > 0 {
				proxy["ws-opts"] = wsOpts
			}
		case "grpc":
			goOpts := make(map[string]any)
			if tr.ServiceName != "" {
				goOpts["grpc-service-name"] = tr.ServiceName
			}
			if tr.Mode != "" {
				goOpts["grpc-mode"] = tr.Mode
			}
			if len(goOpts) > 0 {
				proxy["grpc-opts"] = goOpts
			}
		case "h2", "http":
			optsMap := make(map[string]any)
			if tr.Path != "" {
				optsMap["path"] = tr.Path
			}
			if tr.Host != nil {
				optsMap["host"] = tr.Host
			}
			if tr.Headers != nil {
				cp := make(map[string]any, len(tr.Headers))
				for k, v := range tr.Headers {
					cp[k] = v
				}
				optsMap["headers"] = cp
			}
			proxy[net+"-opts"] = optsMap
		case "quic":
			qo := make(map[string]any)
			if tr.HeaderType != "" {
				qo["header"] = map[string]any{"type": tr.HeaderType}
			}
			if tr.QuicSecurity != "" {
				qo["security"] = tr.QuicSecurity
			}
			if tr.QuicKey != "" {
				qo["key"] = tr.QuicKey
			}
			if len(qo) > 0 {
				proxy["quic-opts"] = qo
			}
		case "httpupgrade":
			huo := make(map[string]any)
			if tr.Path != "" {
				huo["path"] = tr.Path
			}
			if tr.Host != nil {
				huo["host"] = tr.Host
			}
			if len(huo) > 0 {
				proxy["httpupgrade-opts"] = huo
			}
		case "xhttp":
			xo := make(map[string]any)
			for k, v := range tr.XhttpOpts {
				xo[k] = v
			}
			if tr.Path != "" && xo["path"] == nil {
				xo["path"] = tr.Path
			}
			if tr.Host != nil && xo["host"] == nil {
				xo["host"] = tr.Host
			}
			if tr.Mode != "" && xo["mode"] == nil {
				xo["mode"] = tr.Mode
			}
			if tr.Headers != nil && xo["headers"] == nil {
				cp := make(map[string]any, len(tr.Headers))
				for k, v := range tr.Headers {
					cp[k] = v
				}
				xo["headers"] = cp
			}
			if validateFP {
				if ds, ok := xo["download-settings"].(map[string]any); ok {
					if fpRaw, has := ds["client-fingerprint"]; has && !IsValidMihomoClientFingerprint(anyToString(fpRaw)) {
						nextDS := make(map[string]any, len(ds))
						for k, v := range ds {
							if k != "client-fingerprint" {
								nextDS[k] = v
							}
						}
						xo["download-settings"] = nextDS
					}
				}
			}
			if len(xo) > 0 {
				proxy["xhttp-opts"] = xo
			}
		}
	}

	// TLS / Reality / ECH fields
	setExplicitTLS := protocol == "vmess" || protocol == "vless" || protocol == "ss" || protocol == "https" || protocol == "socks5" || tls.Security == "reality"
	if tls.Enabled && setExplicitTLS {
		proxy["tls"] = true
	}
	if tls.SNI != nil {
		proxy["servername"] = *tls.SNI
		proxy["sni"] = *tls.SNI
	}
	if len(tls.ALPN) > 0 {
		proxy["alpn"] = append([]string(nil), tls.ALPN...)
	}
	if tls.SkipCertVerify != nil {
		proxy["skip-cert-verify"] = *tls.SkipCertVerify
	}
	hasEchConflict := stripEchFP && tls.ECH != nil && tls.ECH.Enabled != nil && *tls.ECH.Enabled
	if !hasEchConflict && tls.ClientFingerprint != "" && (!validateFP || IsValidMihomoClientFingerprint(tls.ClientFingerprint)) {
		proxy["client-fingerprint"] = tls.ClientFingerprint
	}
	if tls.Fingerprint != "" && protocol == "hysteria2" {
		proxy["fingerprint"] = tls.Fingerprint
	}
	if tls.PinnedPeerCertSha256 != "" {
		proxy["pinnedPeerCertSha256"] = tls.PinnedPeerCertSha256
	}
	if tls.DisableSNI != nil {
		proxy["disable-sni"] = *tls.DisableSNI
	}
	if tls.Reality != nil {
		ro := make(map[string]any)
		if tls.Reality.PublicKey != "" {
			ro["public-key"] = tls.Reality.PublicKey
		}
		if tls.Reality.ShortID != "" {
			ro["short-id"] = tls.Reality.ShortID
		}
		if tls.Reality.SpiderX != "" {
			ro["spider-x"] = tls.Reality.SpiderX
		}
		if tls.Reality.SupportX25519mlkem768 != nil {
			ro["support-x25519mlkem768"] = *tls.Reality.SupportX25519mlkem768
		}
		if tls.Reality.Mldsa65Verify != "" {
			ro["mldsa65-verify"] = tls.Reality.Mldsa65Verify
		}
		if len(ro) > 0 {
			proxy["reality-opts"] = ro
		}
	}
	if tls.ECH != nil {
		eo := make(map[string]any)
		if tls.ECH.Enabled != nil {
			eo["enable"] = *tls.ECH.Enabled
		}
		if tls.ECH.Config != "" {
			eo["config"] = tls.ECH.Config
		}
		if tls.ECH.QueryServerName != "" {
			eo["query-server-name"] = tls.ECH.QueryServerName
		}
		if len(eo) > 0 {
			proxy["ech-opts"] = eo
		}
	}

	// Protocol-specific fields
	switch protocol {
	case "ss":
		if p, ok := pp["plugin"].(string); ok && p != "" {
			proxy["plugin"] = p
		}
		if po, ok := pp["pluginOpts"].(map[string]any); ok {
			cp := make(map[string]any, len(po))
			for k, v := range po {
				cp[k] = v
			}
			proxy["plugin-opts"] = cp
		}
	case "ssr":
		if v := anyToString(pp["ssrProtocol"]); v != "" {
			proxy["protocol"] = v
		}
		if v := anyToString(pp["obfs"]); v != "" {
			proxy["obfs"] = v
		}
		if pp["obfsParam"] != nil {
			proxy["obfs-param"] = pp["obfsParam"]
		}
		if pp["protocolParam"] != nil {
			proxy["protocol-param"] = pp["protocolParam"]
		}
		if pp["group"] != nil {
			proxy["group"] = pp["group"]
		}
		if pp["udpport"] != nil {
			proxy["udpport"] = pp["udpport"]
		}
	case "hysteria2", "hysteria":
		if pp["obfs"] != nil {
			proxy["obfs"] = pp["obfs"]
		}
		if pp["obfsPassword"] != nil {
			proxy["obfs-password"] = pp["obfsPassword"]
		}
		if pp["ports"] != nil {
			proxy["ports"] = pp["ports"]
		}
		if pp["hopInterval"] != nil {
			proxy["hop-interval"] = pp["hopInterval"]
		}
		if pp["up"] != nil {
			proxy["up"] = pp["up"]
		}
		if pp["down"] != nil {
			proxy["down"] = pp["down"]
		}
		if pp["fastOpen"] != nil {
			proxy["fast-open"] = pp["fastOpen"]
		}
		if pp["handshakeTimeout"] != nil {
			proxy["handshake-timeout"] = pp["handshakeTimeout"]
		}
		if ro, ok := pp["realmOpts"].(map[string]any); ok {
			cp := make(map[string]any, len(ro))
			for k, v := range ro {
				cp[k] = v
			}
			proxy["realm-opts"] = cp
		}
		if protocol == "hysteria" && pp["hyProtocol"] != nil {
			proxy["protocol"] = pp["hyProtocol"]
		}
	case "tuic":
		if pp["congestionController"] != nil {
			proxy["congestion-controller"] = pp["congestionController"]
		}
		if pp["udpRelayMode"] != nil {
			proxy["udp-relay-mode"] = pp["udpRelayMode"]
		}
		if pp["udpOverStream"] != nil {
			proxy["udp-over-stream"] = pp["udpOverStream"]
		}
		if pp["zeroRttHandshake"] != nil {
			proxy["zero-rtt-handshake"] = pp["zeroRttHandshake"]
			proxy["reduce-rtt"] = pp["zeroRttHandshake"]
		}
		if pp["heartbeat"] != nil {
			proxy["heartbeat"] = pp["heartbeat"]
		}
		if pp["heartbeatInterval"] != nil {
			proxy["heartbeat-interval"] = pp["heartbeatInterval"]
		}
		if pp["requestTimeout"] != nil {
			proxy["request-timeout"] = pp["requestTimeout"]
		}
		if pp["cwnd"] != nil {
			proxy["cwnd"] = pp["cwnd"]
		}
		if pp["bbrProfile"] != nil {
			proxy["bbr-profile"] = pp["bbrProfile"]
		}
		if pp["maxUdpRelayPacketSize"] != nil {
			proxy["max-udp-relay-packet-size"] = pp["maxUdpRelayPacketSize"]
		}
		if pp["maxOpenStreams"] != nil {
			proxy["max-open-streams"] = pp["maxOpenStreams"]
		}
		if pp["fastOpen"] != nil {
			proxy["fast-open"] = pp["fastOpen"]
		}
	case "snell":
		if pp["version"] != nil {
			proxy["version"] = pp["version"]
		}
		if pp["reuse"] != nil {
			proxy["reuse"] = pp["reuse"]
		}
		if oo, ok := pp["obfsOpts"].(map[string]string); ok {
			cp := make(map[string]any, len(oo))
			for k, v := range oo {
				cp[k] = v
			}
			proxy["obfs-opts"] = cp
		} else if oo, ok := pp["obfsOpts"].(map[string]any); ok {
			cp := make(map[string]any, len(oo))
			for k, v := range oo {
				cp[k] = v
			}
			proxy["obfs-opts"] = cp
		}
		if pp["ecn"] != nil {
			proxy["ecn"] = pp["ecn"]
		}
	case "anytls":
		if pp["padding"] != nil {
			proxy["padding"] = pp["padding"]
		}
	case "naive+https", "naive+quic", "naive+http":
		if pp["padding"] != nil {
			proxy["padding"] = pp["padding"]
		}
		if pp["extraHeaders"] != nil {
			proxy["extra-headers"] = pp["extraHeaders"]
		}
		if protocol == "naive+quic" || pp["quic"] == true {
			proxy["quic"] = true
		}
		if protocol == "naive+http" {
			proxy["scheme"] = "naive+http"
		}
	case "wireguard":
		addrs := ResolveNodeIRWireguardAddresses(pp)
		ipv4, ipv6 := ExtractWireguardBareIPPair(addrs)
		if ipv4 != "" {
			proxy["ip"] = ipv4
		}
		if ipv6 != "" {
			proxy["ipv6"] = ipv6
		}
		if pp["allowedIps"] != nil {
			proxy["allowed-ips"] = pp["allowedIps"]
		}
		if pp["reserved"] != nil {
			proxy["reserved"] = pp["reserved"]
		}
		if pp["mtu"] != nil {
			proxy["mtu"] = pp["mtu"]
		}
		if pp["dns"] != nil {
			proxy["dns"] = pp["dns"]
		}
		if pp["persistentKeepalive"] != nil {
			proxy["persistent-keepalive"] = pp["persistentKeepalive"]
		}
		if pp["remoteDnsResolve"] != nil {
			proxy["remote-dns-resolve"] = pp["remoteDnsResolve"]
		}
		if pp["amneziaWgOption"] != nil {
			proxy["amnezia-wg-option"] = cloneRawValue(pp["amneziaWgOption"])
		}
	case "mierus":
		if pp["transport"] != nil {
			proxy["transport"] = pp["transport"]
		}
		if pp["multiplexing"] != nil {
			proxy["multiplexing"] = pp["multiplexing"]
		}
		if pp["handshakeMode"] != nil {
			proxy["handshake-mode"] = pp["handshakeMode"]
		}
		if pp["mtu"] != nil {
			proxy["mtu"] = pp["mtu"]
		}
		if pp["profile"] != nil {
			proxy["profile"] = pp["profile"]
		}
	}

	if !opts.StripMetadata && ir.Metadata != nil {
		proxy["metadata"] = ir.Metadata
	}
	return proxy
}

func singboxMasqueIRToClashProxy(ir *NodeIR, opts ClashProxyOptions) map[string]any {
	if ir == nil || ir.Auth == nil || ir.Auth.PrivateKey == "" || ir.Auth.PublicKey == "" {
		return nil
	}
	if ir.Server == "" || ir.Port < 1 || ir.Port > 65535 {
		return nil
	}
	proxy := map[string]any{
		"name":        ir.Name,
		"type":        "masque",
		"server":      ir.Server,
		"port":        ir.Port,
		"private-key": ir.Auth.PrivateKey,
		"public-key":  ir.Auth.PublicKey,
		"udp":         true,
	}
	if ir.DialerProxy != "" {
		proxy["dialer-proxy"] = ir.DialerProxy
	}
	if ir.InterfaceName != "" {
		proxy["interface-name"] = ir.InterfaceName
	}
	if ir.IPVersion != "" {
		proxy["ip-version"] = ir.IPVersion
	}
	if ir.ProtocolParams != nil {
		if ip := anyToString(ir.ProtocolParams["ip"]); ip != "" {
			proxy["ip"] = ip
		}
		if mtu := ir.ProtocolParams["mtu"]; mtu != nil {
			proxy["mtu"] = mtu
		}
		if uri := anyToString(ir.ProtocolParams["uri"]); uri != "" {
			proxy["uri"] = uri
		}
		if net := anyToString(ir.ProtocolParams["network"]); net != "" {
			proxy["network"] = net
		}
	}
	if ir.TLS != nil && ir.TLS.SNI != nil && *ir.TLS.SNI != "" {
		proxy["sni"] = *ir.TLS.SNI
	}
	if !opts.StripMetadata && ir.Metadata != nil {
		proxy["metadata"] = ir.Metadata
	}
	return proxy
}
