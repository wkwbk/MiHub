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
