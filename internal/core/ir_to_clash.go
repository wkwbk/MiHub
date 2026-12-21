package core

import "strings"

func clashPassthroughRawProxy(ir *NodeIR, opts ClashProxyOptions) map[string]any {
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

func applyClashAuthToProxy(proxy map[string]any, protocol string, auth *NodeIRAuth) {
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
}

func applyClashTransportToProxy(proxy map[string]any, tr *NodeIRTransport, validateFP bool) bool {
	net := tr.Type
	if net == "xdrive" {
		return false
	}
	if net == "" || net == "tcp" || net == "udp" {
		return true
	}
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
	return true
}

func applyClashTLSToProxy(proxy map[string]any, protocol string, tls *NodeIRTls, stripEchFP, validateFP bool) {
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
}

func applyClashProtocolParamsToProxy(proxy map[string]any, protocol string, pp map[string]any) {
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
	}
}

// NodeIRToClashProxy converts NodeIR into a Mihomo/Clash proxy map.
func NodeIRToClashProxy(ir *NodeIR, opts ClashProxyOptions) map[string]any {
	if ir == nil {
		return nil
	}
	// Lossless passthrough for Clash-origin raw configs (WireGuard peers/AmneziaWG, MASQUE, OpenVPN, dialer-proxy, future types).
	if ir.RawFormat == "clash" && len(ir.RawConfig) > 0 {
		return clashPassthroughRawProxy(ir, opts)
	}

	// Cross-format guard for Sing-Box-origin raw configs.
	if ir.RawFormat == "singbox-endpoint" || ir.RawFormat == "singbox-outbound" {
		lowProto := strings.ToLower(strings.TrimSpace(ir.Protocol))
		if _, ok := clashTypeToIRProtocol[lowProto]; !ok {
			return nil
		}
		if lowProto == "masque" || lowProto == "openvpn" {
			return nil
		}
	}
	stripEchFP := opts.StripEchFingerprintConflict == nil || *opts.StripEchFingerprintConflict
	validateFP := opts.ValidateClientFingerprint == nil || *opts.ValidateClientFingerprint

	protocol := strings.ToLower(ir.Protocol)
	clashType := protocol
	switch {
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

	applyClashAuthToProxy(proxy, protocol, auth)
	if !applyClashTransportToProxy(proxy, tr, validateFP) {
		return nil
	}
	applyClashTLSToProxy(proxy, protocol, tls, stripEchFP, validateFP)
	applyClashProtocolParamsToProxy(proxy, protocol, pp)

	if !opts.StripMetadata && ir.Metadata != nil {
		proxy["metadata"] = ir.Metadata
	}
	return proxy
}
