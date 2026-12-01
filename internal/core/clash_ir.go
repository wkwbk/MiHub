package core

import (
	"fmt"
	"math"
	"strings"
)

var clashTypeToIRProtocol = map[string]string{
	"ss":          "ss",
	"ssr":         "ssr",
	"vmess":       "vmess",
	"vless":       "vless",
	"trojan":      "trojan",
	"hysteria":    "hysteria",
	"hysteria2":   "hysteria2",
	"hy2":         "hysteria2",
	"tuic":        "tuic",
	"anytls":      "anytls",
	"snell":       "snell",
	"socks5":      "socks5",
	"socks5-tls":  "socks5",
	"http":        "http",
	"https":       "https",
	"wireguard":   "wireguard",
	"naive":       "naive+https",
	"naive+https": "naive+https",
	"naive+quic":  "naive+quic",
	"naive+http":  "naive+http",
	"mieru":       "mierus",
	"mierus":      "mierus",
}

var clashUnsupportedURLPrefixes = []string{
	"naive+https://",
	"naive+quic://",
	"naive+http://",
	"hysteria://",
}

func isSupportedClashURL(rawURL string) bool {
	lower := strings.ToLower(strings.TrimSpace(rawURL))
	for _, p := range clashUnsupportedURLPrefixes {
		if strings.HasPrefix(lower, p) {
			return false
		}
	}
	return true
}

// URLToClashProxy converts a single proxy URI into a strict Mihomo/Clash proxy map.
func URLToClashProxy(rawURL string) map[string]any {
	if rawURL == "" || !isSupportedClashURL(rawURL) {
		return nil
	}
	validateFalse := false
	ir := ParseURLToNodeIR(rawURL, ParseNodeIROptions{Validate: &validateFalse})
	return NodeIRToClashProxy(ir, ClashProxyOptions{})
}

// URLsToClashProxies batch-converts URLs into Mihomo/Clash proxy maps.
func URLsToClashProxies(urls []string, opts BatchParseOptions) []map[string]any {
	if len(urls) == 0 {
		return []map[string]any{}
	}
	supported := make([]string, 0, len(urls))
	for _, u := range urls {
		if u != "" && isSupportedClashURL(u) {
			supported = append(supported, u)
		}
	}
	irs := ParseURLsToNodeIRs(supported, opts)
	out := make([]map[string]any, 0, len(irs))
	for _, ir := range irs {
		if p := NodeIRToClashProxy(ir, ClashProxyOptions{}); p != nil {
			out = append(out, p)
		}
	}
	return out
}

// ConvertClashProxyToURL converts a parsed Clash proxy map into a standard proxy URI.
func ConvertClashProxyToURL(rawProxy map[string]any) string {
	validateFalse := false
	ir := ClashProxyToNodeIR(rawProxy, ParseNodeIROptions{Validate: &validateFalse})
	if ir == nil {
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
	if rawType == "naive" {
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
		if wsOpts, ok := proxy["ws-opts"].(map[string]any); ok {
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
		if goOpts, ok := proxy["grpc-opts"].(map[string]any); ok {
			if sn := anyToString(goOpts["grpc-service-name"]); sn != "" {
				tr.ServiceName = sn
			}
			if m := anyToString(goOpts["grpc-mode"]); m != "" {
				tr.Mode = m
			}
		}
	case "h2", "http":
		key := net + "-opts"
		if opts, ok := proxy[key].(map[string]any); ok {
			if opts["path"] != nil {
				tr.Path = anyToString(opts["path"])
			}
			if opts["host"] != nil {
				tr.Host = opts["host"]
			}
			if hdrs, ok := opts["headers"].(map[string]any); ok && len(hdrs) > 0 {
				tr.Headers = hdrs
			}
		}
	case "quic":
		if qo, ok := proxy["quic-opts"].(map[string]any); ok {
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
		if huo, ok := proxy["httpupgrade-opts"].(map[string]any); ok {
			if huo["path"] != nil {
				tr.Path = anyToString(huo["path"])
			}
			if huo["host"] != nil {
				tr.Host = huo["host"]
			}
		}
	case "xhttp":
		if xo, ok := proxy["xhttp-opts"].(map[string]any); ok {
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

	realityOpts, hasRealityOpts := proxy["reality-opts"].(map[string]any)
	echOpts, hasEchOpts := proxy["ech-opts"].(map[string]any)
	tlsBool, _ := proxy["tls"].(bool)
	isReality := hasRealityOpts && len(realityOpts) > 0
	echEnable, _ := echOpts["enable"].(bool)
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
	if scv, ok := proxy["skip-cert-verify"].(bool); ok {
		tls.SkipCertVerify = &scv
	}
	if fp := anyToString(proxy["client-fingerprint"]); fp != "" {
		tls.ClientFingerprint = fp
	}
	if fp := anyToString(proxy["fingerprint"]); fp != "" {
		tls.Fingerprint = fp
	}
	if p := anyToString(firstNonNil(proxy["pinnedPeerCertSha256"], proxy["pinned-peer-cert-sha256"])); p != "" {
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
		if v := anyToString(realityOpts["public-key"]); v != "" {
			r.PublicKey = v
			hasR = true
		}
		if v := anyToString(realityOpts["short-id"]); v != "" {
			r.ShortID = v
			hasR = true
		}
		if v := anyToString(realityOpts["spider-x"]); v != "" {
			r.SpiderX = v
			hasR = true
		}
		if b, ok := realityOpts["support-x25519mlkem768"].(bool); ok {
			r.SupportX25519mlkem768 = &b
			hasR = true
		}
		if v := anyToString(realityOpts["mldsa65-verify"]); v != "" {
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
		if po, ok := proxy["plugin-opts"].(map[string]any); ok && len(po) > 0 {
			cp := make(map[string]any, len(po))
			for k, v := range po {
				cp[k] = v
			}
			pp["pluginOpts"] = cp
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
		} {
			if proxy[pair[0]] != nil {
				pp[pair[1]] = proxy[pair[0]]
			}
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
		if proxy["obfs-opts"] != nil {
			pp["obfsOpts"] = proxy["obfs-opts"]
		}
		if proxy["ecn"] != nil {
			pp["ecn"] = proxy["ecn"]
		}
	case "anytls":
		if proxy["padding"] != nil {
			pp["padding"] = proxy["padding"]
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
		addrs := CollectRawWireguardAddresses(proxy["addresses"], proxy["ip"], proxy["ipv6"])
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
		if proxy["allowed-ips"] != nil {
			pp["allowedIps"] = proxy["allowed-ips"]
		}
		if res := ParseWireguardReserved(proxy["reserved"]); res != nil {
			pp["reserved"] = res
		}
		if proxy["mtu"] != nil {
			pp["mtu"] = proxy["mtu"]
		}
		if proxy["dns"] != nil {
			pp["dns"] = proxy["dns"]
		}
		if proxy["persistent-keepalive"] != nil {
			pp["persistentKeepalive"] = proxy["persistent-keepalive"]
		}
		if proxy["remote-dns-resolve"] != nil {
			pp["remoteDnsResolve"] = proxy["remote-dns-resolve"]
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
	return pp
}

// ClashProxyToNodeIR converts a Clash/Mihomo proxy map into NodeIR.
func ClashProxyToNodeIR(proxy map[string]any, opts ParseNodeIROptions) *NodeIR {
	if proxy == nil {
		return nil
	}
	protocol := resolveProtocolFromClashProxy(proxy)
	server := strings.TrimSpace(anyToString(proxy["server"]))
	portFloat, ok := anyToFiniteFloat(proxy["port"])
	port := int(portFloat)
	if protocol == "" || server == "" || !ok || float64(port) != portFloat || port < 1 || port > 65535 {
		return nil
	}

	rawType := strings.ToLower(anyToString(proxy["type"]))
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
	if pk := anyToString(firstNonNil(proxy["public-key"], proxy["publicKey"])); pk != "" {
		auth.PublicKey = pk
		hasAuth = true
	}
	if psk := anyToString(firstNonNil(proxy["pre-shared-key"], proxy["preshared-key"], proxy["presharedKey"])); psk != "" {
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
		name = fmt.Sprintf("%s-%s", protocol, server)
	}

	ir := &NodeIR{
		ID:          anyToString(proxy["id"]),
		Name:        name,
		Protocol:    protocol,
		Server:      server,
		Port:        port,
		DialerProxy: anyToString(proxy["dialer-proxy"]),
		Transport:   extractTransportFromClashProxy(proxy, protocol),
		TLS:         extractTLSFromClashProxy(proxy, protocol, rawType),
		SourceURL:   opts.SourceURL,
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
	if pp := extractClashProtocolParams(proxy, protocol, rawType); len(pp) > 0 {
		ir.ProtocolParams = pp
	}

	if opts.Validate != nil && !*opts.Validate {
		return ir
	}
	if !ValidateNodeIR(ir) {
		return nil
	}
	return ir
}

// NodeIRToClashProxy converts NodeIR to a Mihomo/Clash proxy map matching ir-to-clash in clash-ir.ts.
func NodeIRToClashProxy(ir *NodeIR, opts ClashProxyOptions) map[string]any {
	if ir == nil {
		return nil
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

	// Auth fields matching exact presence rules of clash-ir.ts L507-525
	if auth.UUID != "" {
		proxy["uuid"] = auth.UUID
	}
	if protocol == "socks5" || protocol == "http" || protocol == "https" || protocol == "naive+https" || protocol == "naive+quic" || protocol == "naive+http" ||
		protocol == "ss" || protocol == "ssr" || protocol == "trojan" || protocol == "hysteria2" || protocol == "hysteria" || protocol == "tuic" || protocol == "anytls" || protocol == "mierus" {
		if auth.Password != "" || protocol == "socks5" || protocol == "http" || protocol == "https" || protocol == "naive+https" || protocol == "naive+quic" || protocol == "naive+http" || protocol == "tuic" || protocol == "hysteria2" {
			// TS emits proxy.password whenever auth.password !== undefined (empty string for socks5/http/etc if set on auth)
			proxy["password"] = auth.Password
		}
	} else if auth.Password != "" {
		proxy["password"] = auth.Password
	}
	if protocol == "hysteria2" {
		proxy["auth"] = auth.Password
	}
	if protocol == "socks5" || protocol == "http" || protocol == "https" || protocol == "naive+https" || protocol == "naive+quic" || protocol == "naive+http" || auth.Username != "" {
		if auth.Username != "" || protocol == "socks5" || protocol == "http" || protocol == "https" || protocol == "naive+https" || protocol == "naive+quic" || protocol == "naive+http" {
			proxy["username"] = auth.Username
		}
	}
	if auth.Cipher != "" {
		proxy["cipher"] = auth.Cipher
	}
	if auth.AlterID != nil {
		proxy["alterId"] = *auth.AlterID
	}
	if auth.PSK != "" || protocol == "snell" {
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
