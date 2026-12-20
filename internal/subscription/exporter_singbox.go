package subscription

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/wkwbk/MiHub/internal/core"
)

// --- Sing-Box Exporter ---

var singboxTunInbound = func() *OrderedMap {
	return NewOrderedMap(
		OrderedKV{"type", "tun"},
		OrderedKV{"tag", "tun-in"},
		OrderedKV{"address", []string{"172.19.0.1/30"}},
		OrderedKV{"auto_route", true},
		OrderedKV{"strict_route", true},
		OrderedKV{"stack", "mixed"},
	)
}()

var tlsCapableSingboxTypes = map[string]bool{
	"vmess": true, "vless": true, "trojan": true, "hysteria2": true, "tuic": true, "anytls": true, "http": true,
}

func sanitizeSingboxTag(name string) string {
	if name == "" {
		return "Untitled"
	}
	safe := strings.ReplaceAll(strings.ReplaceAll(strings.ReplaceAll(CleanControlChars(name), "\r", " "), "\n", " "), "\t", " ")
	safe = strings.TrimSpace(srSpaceRe.ReplaceAllString(safe, " "))
	if safe == "" {
		return "Untitled"
	}
	return safe
}

func appendSingboxCommonTLSFields(tlsMap *OrderedMap, ir *core.NodeIR) {
	if tlsMap == nil || ir.TLS == nil {
		return
	}
	if ir.TLS.SkipCertVerify != nil && *ir.TLS.SkipCertVerify {
		tlsMap.Set("insecure", true)
	}
	if ir.TLS.SNI != nil && *ir.TLS.SNI != "" {
		tlsMap.Set("server_name", *ir.TLS.SNI)
	}
	if core.IsValidMihomoClientFingerprint(ir.TLS.ClientFingerprint) {
		tlsMap.Set("utls", NewOrderedMap(
			OrderedKV{"enabled", true},
			OrderedKV{"fingerprint", ir.TLS.ClientFingerprint},
		))
	}
	if ir.TLS.ECH != nil && ir.TLS.ECH.Enabled != nil && *ir.TLS.ECH.Enabled {
		ech := NewOrderedMap(OrderedKV{"enabled", true})
		if ir.TLS.ECH.QueryServerName != "" {
			ech.Set("query_server_name", ir.TLS.ECH.QueryServerName)
		} else if ir.TLS.ECH.Config != "" {
			ech.Set("config", []string{"-----BEGIN ECH CONFIGS-----\n" + ir.TLS.ECH.Config + "\n-----END ECH CONFIGS-----"})
		}
		tlsMap.Set("ech", ech)
	}
}

func mapValueToOrdered(v any) any {
	switch tv := v.(type) {
	case map[string]any:
		return mapToOrderedMap(tv)
	case []any:
		out := make([]any, len(tv))
		for i, el := range tv {
			out[i] = mapValueToOrdered(el)
		}
		return out
	default:
		return v
	}
}

func mapToOrderedMap(m map[string]any) *OrderedMap {
	om := NewOrderedMap()
	if m == nil {
		return om
	}
	seen := make(map[string]bool, len(m))
	for _, pk := range []string{"type", "tag", "server", "server_port", "detour"} {
		if val, ok := m[pk]; ok {
			om.Set(pk, mapValueToOrdered(val))
			seen[pk] = true
		}
	}
	rest := make([]string, 0, len(m))
	for k := range m {
		if !seen[k] {
			rest = append(rest, k)
		}
	}
	slices.Sort(rest)
	for _, k := range rest {
		om.Set(k, mapValueToOrdered(m[k]))
	}
	return om
}

func singboxDomainStrategyFromIPVersion(ipVersion string) string {
	switch strings.ToLower(strings.TrimSpace(ipVersion)) {
	case "ipv4":
		return "ipv4_only"
	case "ipv6":
		return "ipv6_only"
	case "ipv4-prefer":
		return "prefer_ipv4"
	case "ipv6-prefer":
		return "prefer_ipv6"
	default:
		return ""
	}
}

// BuildSingboxEndpointFromIR exports a WireGuard (or lossless sing-box raw endpoint) NodeIR to a Sing-Box 1.11+ top-level endpoint OrderedMap.
func BuildSingboxEndpointFromIR(ir *core.NodeIR) *OrderedMap {
	if ir == nil {
		return nil
	}
	if ir.RawFormat == "singbox-endpoint" && len(ir.RawConfig) > 0 {
		cloned := core.CloneRawMap(ir.RawConfig)
		cloned["tag"] = sanitizeSingboxTag(ir.Name)
		if ir.DialerProxy != "" {
			cloned["detour"] = ir.DialerProxy
		} else {
			delete(cloned, "detour")
		}
		if ir.InterfaceName != "" {
			cloned["bind_interface"] = ir.InterfaceName
		}
		if ds := singboxDomainStrategyFromIPVersion(ir.IPVersion); ds != "" {
			cloned["domain_strategy"] = ds
		}
		return mapToOrderedMap(cloned)
	}
	if ir.Server == "" || ir.Port < 1 || ir.Port > 65535 {
		return nil
	}
	if strings.ToLower(ir.Protocol) != "wireguard" {
		return nil
	}
	tag := sanitizeSingboxTag(ir.Name)
	auth := ir.Auth
	if auth == nil {
		auth = &core.NodeIRAuth{}
	}
	pp := ir.ProtocolParams
	rawAddrs := core.ExtractWireguardCIDRAddresses(core.ResolveNodeIRWireguardAddresses(pp))
	if len(rawAddrs) == 0 {
		rawAddrs = []string{"10.0.0.2/32"}
	}
	allowedIps := []string{"0.0.0.0/0", "::/0"}
	if pp != nil && pp["allowedIps"] != nil {
		switch av := pp["allowedIps"].(type) {
		case []string:
			if len(av) > 0 {
				allowedIps = av
			}
		case []any:
			var tmp []string
			for _, el := range av {
				if s := strings.TrimSpace(fmt.Sprintf("%v", el)); s != "" {
					tmp = append(tmp, s)
				}
			}
			if len(tmp) > 0 {
				allowedIps = tmp
			}
		}
	}
	peer := NewOrderedMap(
		OrderedKV{"address", ir.Server},
		OrderedKV{"port", ir.Port},
		OrderedKV{"public_key", auth.PublicKey},
		OrderedKV{"allowed_ips", allowedIps},
	)
	if auth.PresharedKey != "" {
		peer.Set("pre_shared_key", auth.PresharedKey)
	}
	if pp != nil && pp["reserved"] != nil {
		if res := core.ParseWireguardReserved(pp["reserved"]); len(res) == 3 {
			validBytes := true
			for _, b := range res {
				if b < 0 || b > 255 {
					validBytes = false
					break
				}
			}
			if validBytes {
				peer.Set("reserved", res)
			}
		}
	}
	ep := NewOrderedMap(
		OrderedKV{"type", "wireguard"},
		OrderedKV{"tag", tag},
		OrderedKV{"system", false},
		OrderedKV{"address", rawAddrs},
		OrderedKV{"private_key", auth.PrivateKey},
		OrderedKV{"peers", []*OrderedMap{peer}},
	)
	if pp != nil && pp["mtu"] != nil {
		if mtu, err := strconv.Atoi(fmt.Sprintf("%v", pp["mtu"])); err == nil && mtu >= 576 && mtu <= 65535 {
			ep.Set("mtu", mtu)
		}
	}
	return ep
}

func buildSingboxTransportWS(tr *core.NodeIRTransport, withEmptyHeaders bool) *OrderedMap {
	tOM := NewOrderedMap(OrderedKV{"type", "ws"})
	if withEmptyHeaders {
		p := tr.Path
		if p == "" {
			p = "/"
		}
		tOM.Set("path", p)
		hdrs := tr.Headers
		if hdrs == nil {
			hdrs = map[string]any{}
		}
		tOM.Set("headers", hdrs)
		return tOM
	}
	if tr.Path != "" {
		tOM.Set("path", tr.Path)
	}
	if host := resolveTransportHost(tr, false); host != "" {
		tOM.Set("headers", NewOrderedMap(OrderedKV{"Host", host}))
	}
	return tOM
}

func buildSingboxTransportGRPC(tr *core.NodeIRTransport) *OrderedMap {
	tOM := NewOrderedMap(OrderedKV{"type", "grpc"})
	if tr.ServiceName != "" {
		tOM.Set("service_name", tr.ServiceName)
	}
	return tOM
}

func buildSingboxTransportHTTP(tr *core.NodeIRTransport) *OrderedMap {
	tOM := NewOrderedMap(OrderedKV{"type", "http"})
	if tr.Host != nil {
		switch hv := tr.Host.(type) {
		case []string:
			tOM.Set("host", hv)
		case []any:
			tOM.Set("host", hv)
		case string:
			if hv != "" {
				tOM.Set("host", []string{hv})
			}
		}
	}
	if tr.Path != "" {
		tOM.Set("path", tr.Path)
	}
	return tOM
}

func buildSingboxTransportHTTPUpgrade(tr *core.NodeIRTransport) *OrderedMap {
	tOM := NewOrderedMap(OrderedKV{"type", "httpupgrade"})
	if tr.Path != "" {
		tOM.Set("path", tr.Path)
	}
	if tr.Host != nil {
		tOM.Set("host", tr.Host)
	}
	return tOM
}

func applySingboxSS(om *OrderedMap, ir *core.NodeIR, server string, port int, auth *core.NodeIRAuth, pp map[string]any) bool {
	om.Set("type", "shadowsocks")
	om.Set("server", server)
	om.Set("server_port", port)
	method := auth.Cipher
	if method == "" {
		method = "aes-128-gcm"
	}
	om.Set("method", method)
	om.Set("password", auth.Password)
	if ir.UDP != nil && *ir.UDP {
		om.Set("udp_over_tcp", false)
	}
	plugin, opts, optsMode, wsTLS := parseSSPluginInfo(pp)
	if plugin == "v2ray-plugin" || optsMode == "websocket" {
		om.Set("plugin", "v2ray-plugin")
		pluginOpts := []string{"mode=websocket"}
		if opts != nil {
			if h, ok := opts["host"].(string); ok && h != "" {
				pluginOpts = append(pluginOpts, "host="+h)
			}
			if p, ok := opts["path"].(string); ok && p != "" {
				pluginOpts = append(pluginOpts, "path="+p)
			}
			if wsTLS {
				pluginOpts = append(pluginOpts, "tls")
			}
		}
		om.Set("plugin_opts", strings.Join(pluginOpts, ";"))
	}
	return true
}

func applySingboxVMess(om *OrderedMap, server string, port int, auth *core.NodeIRAuth, tr *core.NodeIRTransport, tls *core.NodeIRTls) bool {
	om.Set("type", "vmess")
	om.Set("server", server)
	om.Set("server_port", port)
	om.Set("uuid", auth.UUID)
	sec := auth.Cipher
	if sec == "" {
		sec = "auto"
	}
	om.Set("security", sec)
	aid := 0
	if auth.AlterID != nil {
		aid = *auth.AlterID
	}
	om.Set("alter_id", aid)
	if tls.Enabled || (tls.SNI != nil && *tls.SNI != "") {
		sni := server
		if tls.SNI != nil && *tls.SNI != "" {
			sni = *tls.SNI
		}
		tOM := NewOrderedMap(OrderedKV{"enabled", true}, OrderedKV{"server_name", sni})
		if len(tls.ALPN) > 0 {
			tOM.Set("alpn", append([]string(nil), tls.ALPN...))
		}
		om.Set("tls", tOM)
	}
	switch tr.Type {
	case "ws":
		om.Set("transport", buildSingboxTransportWS(tr, false))
	case "grpc":
		om.Set("transport", buildSingboxTransportGRPC(tr))
	case "h2", "http":
		om.Set("transport", buildSingboxTransportHTTP(tr))
	case "httpupgrade":
		om.Set("transport", buildSingboxTransportHTTPUpgrade(tr))
	}
	return true
}

func applySingboxVLESS(om *OrderedMap, server string, port int, auth *core.NodeIRAuth, tr *core.NodeIRTransport, tls *core.NodeIRTls) bool {
	om.Set("type", "vless")
	om.Set("server", server)
	om.Set("server_port", port)
	om.Set("uuid", auth.UUID)
	vlessNet := strings.ToLower(tr.Type)
	if vlessNet != "" && vlessNet != "tcp" && vlessNet != "raw" {
		switch vlessNet {
		case "ws":
			om.Set("transport", buildSingboxTransportWS(tr, false))
		case "grpc":
			om.Set("transport", buildSingboxTransportGRPC(tr))
		case "h2", "http":
			om.Set("transport", buildSingboxTransportHTTP(tr))
		case "httpupgrade":
			om.Set("transport", buildSingboxTransportHTTPUpgrade(tr))
		case "xhttp", "xdrive":
			return false
		}
	}
	if auth.Flow != "" {
		om.Set("flow", auth.Flow)
	}
	if tls.Reality != nil {
		fp := "chrome"
		if core.IsValidMihomoClientFingerprint(tls.ClientFingerprint) {
			fp = tls.ClientFingerprint
		}
		sni := server
		if tls.SNI != nil && *tls.SNI != "" {
			sni = *tls.SNI
		}
		om.Set("tls", NewOrderedMap(
			OrderedKV{"enabled", true},
			OrderedKV{"server_name", sni},
			OrderedKV{"utls", NewOrderedMap(OrderedKV{"enabled", true}, OrderedKV{"fingerprint", fp})},
			OrderedKV{"reality", NewOrderedMap(
				OrderedKV{"enabled", true},
				OrderedKV{"public_key", tls.Reality.PublicKey},
				OrderedKV{"short_id", tls.Reality.ShortID},
			)},
		))
	} else if tls.Enabled || (tls.SNI != nil && *tls.SNI != "") {
		sni := server
		if tls.SNI != nil && *tls.SNI != "" {
			sni = *tls.SNI
		}
		tOM := NewOrderedMap(OrderedKV{"enabled", true}, OrderedKV{"server_name", sni})
		if len(tls.ALPN) > 0 {
			tOM.Set("alpn", append([]string(nil), tls.ALPN...))
		}
		om.Set("tls", tOM)
	}
	return true
}

func applySingboxTrojan(om *OrderedMap, server string, port int, auth *core.NodeIRAuth, tr *core.NodeIRTransport, tls *core.NodeIRTls) bool {
	om.Set("type", "trojan")
	om.Set("server", server)
	om.Set("server_port", port)
	om.Set("password", auth.Password)
	sni := server
	if tls.SNI != nil && *tls.SNI != "" {
		sni = *tls.SNI
	}
	om.Set("tls", NewOrderedMap(OrderedKV{"enabled", true}, OrderedKV{"server_name", sni}))
	switch tr.Type {
	case "ws":
		om.Set("transport", buildSingboxTransportWS(tr, true))
	case "grpc":
		om.Set("transport", buildSingboxTransportGRPC(tr))
	}
	return true
}

func applySingboxHysteria2(om *OrderedMap, server string, port int, auth *core.NodeIRAuth, tls *core.NodeIRTls, pp map[string]any) bool {
	om.Set("type", "hysteria2")
	om.Set("server", server)
	om.Set("server_port", port)
	om.Set("password", auth.Password)
	if strings.ToLower(ppString(pp, "obfs")) == "salamander" && ppString(pp, "obfsPassword") != "" {
		om.Set("obfs", NewOrderedMap(
			OrderedKV{"type", "salamander"},
			OrderedKV{"password", ppString(pp, "obfsPassword")},
		))
	}
	if portsRaw := ppString(pp, "ports"); portsRaw != "" {
		var ranges []string
		for _, r := range strings.Split(portsRaw, ",") {
			if c := strings.Replace(strings.TrimSpace(r), "-", ":", 1); c != "" {
				ranges = append(ranges, c)
			}
		}
		if len(ranges) > 0 {
			om.Set("server_ports", ranges)
		}
	}
	if upVal, err := strconv.Atoi(ppString(pp, "up")); err == nil && upVal > 0 {
		om.Set("up_mbps", upVal)
	}
	if downVal, err := strconv.Atoi(ppString(pp, "down")); err == nil && downVal > 0 {
		om.Set("down_mbps", downVal)
	}
	sni := server
	if tls.SNI != nil && *tls.SNI != "" {
		sni = *tls.SNI
	}
	om.Set("tls", NewOrderedMap(OrderedKV{"enabled", true}, OrderedKV{"server_name", sni}))
	return true
}

func applySingboxTUIC(om *OrderedMap, server string, port int, auth *core.NodeIRAuth, tls *core.NodeIRTls, pp map[string]any) bool {
	om.Set("type", "tuic")
	om.Set("server", server)
	om.Set("server_port", port)
	om.Set("uuid", auth.UUID)
	om.Set("password", auth.Password)
	if cc := ppString(pp, "congestionController"); cc != "" {
		om.Set("congestion_control", cc)
	}
	if uos, ok := ppBool(pp, "udpOverStream"); ok {
		om.Set("udp_over_stream", uos)
	}
	if zrt, ok := ppBool(pp, "zeroRttHandshake"); ok {
		om.Set("zero_rtt_handshake", zrt)
	}
	hb := ppString(pp, "heartbeat")
	if hb == "" {
		hb = ppString(pp, "heartbeatInterval")
	}
	if hb = strings.TrimSpace(hb); hb != "" {
		if digitsOnlyRe.MatchString(hb) {
			om.Set("heartbeat", hb+"ms")
		} else {
			om.Set("heartbeat", hb)
		}
	}
	if net := ppString(pp, "network"); net != "" {
		om.Set("network", net)
	}
	sni := server
	if tls.SNI != nil && *tls.SNI != "" {
		sni = *tls.SNI
	}
	tOM := NewOrderedMap(OrderedKV{"enabled", true}, OrderedKV{"server_name", sni})
	if len(tls.ALPN) > 0 {
		tOM.Set("alpn", append([]string(nil), tls.ALPN...))
	}
	om.Set("tls", tOM)
	return true
}

func applySingboxAnyTLS(om *OrderedMap, server string, port int, auth *core.NodeIRAuth, tls *core.NodeIRTls) bool {
	om.Set("type", "anytls")
	om.Set("server", server)
	om.Set("server_port", port)
	om.Set("password", auth.Password)
	sni := server
	if tls.SNI != nil && *tls.SNI != "" {
		sni = *tls.SNI
	}
	tOM := NewOrderedMap(OrderedKV{"enabled", true}, OrderedKV{"server_name", sni})
	if len(tls.ALPN) > 0 {
		tOM.Set("alpn", append([]string(nil), tls.ALPN...))
	}
	om.Set("tls", tOM)
	return true
}

func applySingboxSnell(om *OrderedMap, server string, port int, auth *core.NodeIRAuth, pp map[string]any, allowSnell bool) bool {
	if !allowSnell {
		return false
	}
	rawVer := 4
	if vStr := ppString(pp, "version"); vStr != "" {
		if n, err := strconv.Atoi(vStr); err == nil {
			rawVer = n
		}
	}
	if rawVer != 4 && rawVer != 5 && rawVer != 6 {
		return false
	}
	om.Set("type", "snell")
	om.Set("server", server)
	om.Set("server_port", port)
	psk := auth.PSK
	if psk == "" {
		psk = auth.Password
	}
	om.Set("psk", psk)
	om.Set("version", rawVer)
	obfsOpts := ppStringMap(pp, "obfsOpts")
	obfsMode := ""
	if obfsOpts != nil && obfsOpts["mode"] != nil {
		obfsMode = fmt.Sprintf("%v", obfsOpts["mode"])
	} else {
		obfsMode = ppString(pp, "obfs")
	}
	if strings.ToLower(strings.TrimSpace(obfsMode)) == "http" && (rawVer == 4 || rawVer == 5) {
		om.Set("obfs_mode", "http")
		obfsHost := ""
		if obfsOpts != nil && obfsOpts["host"] != nil {
			obfsHost = fmt.Sprintf("%v", obfsOpts["host"])
		} else {
			obfsHost = ppString(pp, "obfsHost")
		}
		if obfsHost != "" {
			om.Set("obfs_host", obfsHost)
		}
	}
	return true
}

func applySingboxHTTP(om *OrderedMap, protocol, server string, port int, auth *core.NodeIRAuth, tls *core.NodeIRTls) bool {
	om.Set("type", "http")
	om.Set("server", server)
	om.Set("server_port", port)
	if auth.Username != "" {
		om.Set("username", auth.Username)
	}
	if auth.Password != "" {
		om.Set("password", auth.Password)
	}
	if protocol == "https" || tls.Enabled || (tls.SNI != nil && *tls.SNI != "") {
		sni := server
		if tls.SNI != nil && *tls.SNI != "" {
			sni = *tls.SNI
		}
		om.Set("tls", NewOrderedMap(
			OrderedKV{"enabled", true},
			OrderedKV{"server_name", sni},
			OrderedKV{"insecure", tls.SkipCertVerify != nil && *tls.SkipCertVerify},
		))
	}
	return true
}

func applySingboxSOCKS5(om *OrderedMap, server string, port int, auth *core.NodeIRAuth, tls *core.NodeIRTls, pp map[string]any) bool {
	if pp["socksTls"] == true || tls.Enabled {
		return false
	}
	om.Set("type", "socks")
	om.Set("server", server)
	om.Set("server_port", port)
	if auth.Username != "" {
		om.Set("username", auth.Username)
	}
	if auth.Password != "" {
		om.Set("password", auth.Password)
	}
	return true
}

// BuildSingboxOutboundFromIR exports a NodeIR to a Sing-Box outbound OrderedMap.
func BuildSingboxOutboundFromIR(ir *core.NodeIR, allowSnell bool) *OrderedMap {
	if ir == nil {
		return nil
	}
	if ir.RawFormat == "singbox-outbound" && len(ir.RawConfig) > 0 {
		cloned := core.CloneRawMap(ir.RawConfig)
		cloned["tag"] = sanitizeSingboxTag(ir.Name)
		if ir.DialerProxy != "" {
			cloned["detour"] = ir.DialerProxy
		} else {
			delete(cloned, "detour")
		}
		if ir.InterfaceName != "" {
			cloned["bind_interface"] = ir.InterfaceName
		}
		if ds := singboxDomainStrategyFromIPVersion(ir.IPVersion); ds != "" {
			cloned["domain_strategy"] = ds
		}
		return mapToOrderedMap(cloned)
	}
	if ir.RawFormat == "singbox-endpoint" {
		return nil
	}
	if ir.Server == "" || ir.Port < 1 || ir.Port > 65535 {
		return nil
	}
	protocol := strings.ToLower(ir.Protocol)
	if ir.RawFormat == "clash" {
		switch protocol {
		case "openvpn", "masque", "ssr", "mierus":
			return nil
		}
	}
	tag := sanitizeSingboxTag(ir.Name)
	server := ir.Server
	port := ir.Port
	auth := ir.Auth
	if auth == nil {
		auth = &core.NodeIRAuth{}
	}
	tr := ir.Transport
	if tr == nil {
		tr = &core.NodeIRTransport{Type: "tcp"}
	}
	tls := ir.TLS
	if tls == nil {
		tls = &core.NodeIRTls{Security: "none"}
	}
	pp := ir.ProtocolParams

	om := NewOrderedMap(OrderedKV{"tag", tag}, OrderedKV{"type", "direct"})

	var ok bool
	switch protocol {
	case "ss":
		ok = applySingboxSS(om, ir, server, port, auth, pp)
	case "vmess":
		ok = applySingboxVMess(om, server, port, auth, tr, tls)
	case "vless":
		ok = applySingboxVLESS(om, server, port, auth, tr, tls)
	case "trojan":
		ok = applySingboxTrojan(om, server, port, auth, tr, tls)
	case "hysteria2":
		ok = applySingboxHysteria2(om, server, port, auth, tls, pp)
	case "tuic":
		ok = applySingboxTUIC(om, server, port, auth, tls, pp)
	case "anytls":
		ok = applySingboxAnyTLS(om, server, port, auth, tls)
	case "snell":
		ok = applySingboxSnell(om, server, port, auth, pp, allowSnell)
	case "http", "https":
		ok = applySingboxHTTP(om, protocol, server, port, auth, tls)
	case "socks5":
		ok = applySingboxSOCKS5(om, server, port, auth, tls, pp)
	default:
		return nil
	}
	if !ok {
		return nil
	}

	outType, _ := om.Get("type")
	if tlsCapableSingboxTypes[fmt.Sprintf("%v", outType)] {
		if tlsAny, ok := om.Get("tls"); ok {
			if tlsMap, ok := tlsAny.(*OrderedMap); ok && tlsMap != nil {
				appendSingboxCommonTLSFields(tlsMap, ir)
			}
		}
	}
	if ir.TFO != nil && *ir.TFO {
		om.Set("tcp_fast_open", true)
	}
	if dp := strings.TrimSpace(ir.DialerProxy); dp != "" && dp != tag {
		om.Set("detour", dp)
	}
	if ir.InterfaceName != "" {
		om.Set("bind_interface", ir.InterfaceName)
	}
	if ds := singboxDomainStrategyFromIPVersion(ir.IPVersion); ds != "" {
		om.Set("domain_strategy", ds)
	}
	return om
}

func collectSingboxDetourRefs(dnsConfig *OrderedMap, ruleSets []SingboxRuleSetDef, proxyOutbounds, endpoints []*OrderedMap) map[string]bool {
	detourRefs := make(map[string]bool)
	if dnsConfig != nil {
		if srvs, ok := dnsConfig.Get("servers"); ok {
			if srvSlice, ok := srvs.([]*OrderedMap); ok {
				for _, srv := range srvSlice {
					if d, ok := srv.Get("detour"); ok && fmt.Sprintf("%v", d) != "" {
						detourRefs[fmt.Sprintf("%v", d)] = true
					}
				}
			}
		}
	}
	for _, rs := range ruleSets {
		if rs.DownloadDetour != "" {
			detourRefs[rs.DownloadDetour] = true
		}
	}
	for _, p := range proxyOutbounds {
		if d, ok := p.Get("detour"); ok && fmt.Sprintf("%v", d) != "" {
			detourRefs[fmt.Sprintf("%v", d)] = true
		}
	}
	for _, ep := range endpoints {
		if d, ok := ep.Get("detour"); ok && fmt.Sprintf("%v", d) != "" {
			detourRefs[fmt.Sprintf("%v", d)] = true
		}
	}
	return detourRefs
}

func findSingboxRejectDefaultGroups(groupOutbounds []*OrderedMap, detourRefs map[string]bool) map[string]string {
	rejectDefaultGroups := make(map[string]string) // tag -> "default" | "drop"
	for _, grp := range groupOutbounds {
		tagV, _ := grp.Get("tag")
		typeV, _ := grp.Get("type")
		tag := fmt.Sprintf("%v", tagV)
		if tag == "" || fmt.Sprintf("%v", typeV) != "selector" || detourRefs[tag] {
			continue
		}
		defV, hasDef := grp.Get("default")
		primary := ""
		if hasDef && defV != nil {
			primary = fmt.Sprintf("%v", defV)
		} else if obs, ok := grp.Get("outbounds"); ok {
			if sSlice, ok := obs.([]string); ok && len(sSlice) > 0 {
				primary = sSlice[0]
			}
		}
		upper := strings.ToUpper(primary)
		if upper == "REJECT" {
			rejectDefaultGroups[tag] = "default"
		} else if upper == "REJECT-DROP" {
			rejectDefaultGroups[tag] = "drop"
		}
	}
	return rejectDefaultGroups
}

func sanitizeSingboxRouteRules(routeRules []*OrderedMap, rejectDefaultGroups map[string]string) []*OrderedMap {
	sanitizedRouteRules := make([]*OrderedMap, 0, len(routeRules))
	for _, rule := range routeRules {
		outV, _ := rule.Get("outbound")
		outTag := fmt.Sprintf("%v", outV)
		upperOut := strings.ToUpper(outTag)
		method := ""
		if upperOut == "REJECT" {
			method = "default"
		} else if upperOut == "REJECT-DROP" {
			method = "drop"
		} else if outTag != "" {
			method = rejectDefaultGroups[outTag]
		}
		if method == "" {
			sanitizedRouteRules = append(sanitizedRouteRules, rule)
			continue
		}
		cp := rule.Clone()
		cp.Delete("outbound")
		cp.Set("action", "reject")
		if method == "drop" {
			cp.Set("method", "drop")
		}
		sanitizedRouteRules = append(sanitizedRouteRules, cp)
	}
	return sanitizedRouteRules
}

func sanitizeSingboxGroupOutbounds(groupOutbounds []*OrderedMap, rejectDefaultGroups map[string]string) []*OrderedMap {
	workingGroups := make([]*OrderedMap, 0, len(groupOutbounds))
	for _, grp := range groupOutbounds {
		tagV, _ := grp.Get("tag")
		tag := fmt.Sprintf("%v", tagV)
		if rejectDefaultGroups[tag] != "" {
			continue
		}
		obsV, _ := grp.Get("outbounds")
		obs, _ := obsV.([]string)
		var filtered []string
		for _, m := range obs {
			up := strings.ToUpper(m)
			if up == "REJECT" || up == "REJECT-DROP" || rejectDefaultGroups[m] != "" {
				continue
			}
			filtered = append(filtered, m)
		}
		cp := grp.Clone()
		cp.Set("outbounds", filtered)
		workingGroups = append(workingGroups, cp)
	}

	droppedUrltests := make(map[string]bool)
	changed := true
	for changed {
		changed = false
		for _, grp := range workingGroups {
			tagV, _ := grp.Get("tag")
			tag := fmt.Sprintf("%v", tagV)
			if droppedUrltests[tag] {
				continue
			}
			typeV, _ := grp.Get("type")
			obsV, _ := grp.Get("outbounds")
			obs, _ := obsV.([]string)
			var next []string
			for _, m := range obs {
				if !droppedUrltests[m] {
					next = append(next, m)
				}
			}
			grp.Set("outbounds", next)
			if fmt.Sprintf("%v", typeV) == "urltest" && len(next) == 0 {
				droppedUrltests[tag] = true
				changed = true
			}
		}
	}

	sanitizedGroups := make([]*OrderedMap, 0, len(workingGroups))
	for _, grp := range workingGroups {
		tagV, _ := grp.Get("tag")
		tag := fmt.Sprintf("%v", tagV)
		if droppedUrltests[tag] {
			continue
		}
		typeV, _ := grp.Get("type")
		gType := fmt.Sprintf("%v", typeV)
		obsV, _ := grp.Get("outbounds")
		obs, _ := obsV.([]string)
		if gType == "selector" && len(obs) == 0 {
			obs = []string{"DIRECT"}
		}
		cp := grp.Clone()
		cp.Set("outbounds", obs)
		if gType == "selector" {
			curDefV, _ := cp.Get("default")
			curDef := fmt.Sprintf("%v", curDefV)
			found := false
			for _, m := range obs {
				if m == curDef && curDef != "" {
					found = true
					break
				}
			}
			if !found && len(obs) > 0 {
				cp.Set("default", obs[0])
			}
		} else {
			cp.Delete("default")
		}
		sanitizedGroups = append(sanitizedGroups, cp)
	}
	return sanitizedGroups
}

// BuildSingboxConfigEnvelope builds the top-level Sing-Box 1.12/1.14+ JSON config OrderedMap.
func BuildSingboxConfigEnvelope(
	dnsConfig *OrderedMap,
	proxyOutbounds []*OrderedMap,
	endpoints []*OrderedMap,
	groupOutbounds []*OrderedMap,
	finalOutbound string,
	ruleSets []SingboxRuleSetDef,
	routeRules []*OrderedMap,
	clashApi *OrderedMap,
	useHttpClients bool,
) *OrderedMap {
	detourRefs := collectSingboxDetourRefs(dnsConfig, ruleSets, proxyOutbounds, endpoints)
	rejectDefaultGroups := findSingboxRejectDefaultGroups(groupOutbounds, detourRefs)
	sanitizedRouteRules := sanitizeSingboxRouteRules(routeRules, rejectDefaultGroups)
	sanitizedGroups := sanitizeSingboxGroupOutbounds(groupOutbounds, rejectDefaultGroups)

	finalOutbounds := []*OrderedMap{
		NewOrderedMap(OrderedKV{"tag", "DIRECT"}, OrderedKV{"type", "direct"}),
	}
	for _, p := range proxyOutbounds {
		t, _ := p.Get("tag")
		ty, _ := p.Get("type")
		if fmt.Sprintf("%v", t) == "DIRECT" && fmt.Sprintf("%v", ty) == "direct" {
			continue
		}
		finalOutbounds = append(finalOutbounds, p)
	}
	finalOutbounds = append(finalOutbounds, sanitizedGroups...)

	finalOutboundTags := make(map[string]bool)
	for _, o := range finalOutbounds {
		if t, ok := o.Get("tag"); ok && fmt.Sprintf("%v", t) != "" {
			finalOutboundTags[fmt.Sprintf("%v", t)] = true
		}
	}
	for _, ep := range endpoints {
		if t, ok := ep.Get("tag"); ok && fmt.Sprintf("%v", t) != "" {
			finalOutboundTags[fmt.Sprintf("%v", t)] = true
		}
	}

	resolvedFinal := finalOutbound
	if !finalOutboundTags[resolvedFinal] {
		resolvedFinal = "DIRECT"
		for _, g := range sanitizedGroups {
			t, _ := g.Get("tag")
			if ts := fmt.Sprintf("%v", t); ts != "" && ts != DNSProxyGroup {
				resolvedFinal = ts
				break
			}
		}
	}

	sanitizedDNS := dnsConfig.Clone()
	if srvsV, ok := sanitizedDNS.Get("servers"); ok {
		if srvs, ok := srvsV.([]*OrderedMap); ok {
			nextSrvs := make([]*OrderedMap, 0, len(srvs))
			for _, srv := range srvs {
				cp := srv.Clone()
				dV, hasD := cp.Get("detour")
				detour := ""
				if hasD && dV != nil {
					detour = strings.TrimSpace(fmt.Sprintf("%v", dV))
				}
				if detour == "" || strings.ToUpper(detour) == "DIRECT" || !finalOutboundTags[detour] {
					cp.Delete("detour")
				} else {
					cp.Set("detour", detour)
				}
				nextSrvs = append(nextSrvs, cp)
			}
			sanitizedDNS.Set("servers", nextSrvs)
		}
	}

	preferredDetour := ""
	for _, rs := range ruleSets {
		d := strings.TrimSpace(rs.DownloadDetour)
		if d != "" && strings.ToUpper(d) != "DIRECT" && finalOutboundTags[d] {
			preferredDetour = d
			break
		}
	}

	sanitizedRuleSets := make([]*OrderedMap, 0, len(ruleSets))
	var httpClients []*OrderedMap
	defaultHttpClient := ""

	if useHttpClients {
		for _, rs := range ruleSets {
			cp := rs
			cp.DownloadDetour = ""
			sanitizedRuleSets = append(sanitizedRuleSets, cp.ToOrderedMap())
		}
		if len(sanitizedRuleSets) > 0 {
			client := NewOrderedMap(OrderedKV{"tag", "rule-set-http"})
			if preferredDetour != "" {
				client.Set("detour", preferredDetour)
			}
			httpClients = []*OrderedMap{client}
			defaultHttpClient = "rule-set-http"
		}
	} else {
		for _, rs := range ruleSets {
			cp := rs
			if strings.ToLower(cp.Type) != "remote" {
				cp.DownloadDetour = ""
			} else {
				d := strings.TrimSpace(cp.DownloadDetour)
				if d == "" || strings.ToUpper(d) == "DIRECT" || !finalOutboundTags[d] {
					cp.DownloadDetour = "DIRECT"
				} else {
					cp.DownloadDetour = d
				}
			}
			sanitizedRuleSets = append(sanitizedRuleSets, cp.ToOrderedMap())
		}
	}

	defaultDomainResolver := "dns-cn-1"
	if srvsV, ok := sanitizedDNS.Get("servers"); ok {
		if srvs, ok := srvsV.([]*OrderedMap); ok && len(srvs) > 0 {
			if firstTag, ok := srvs[0].Get("tag"); ok && fmt.Sprintf("%v", firstTag) != "" {
				defaultDomainResolver = fmt.Sprintf("%v", firstTag)
			}
			for _, srv := range srvs {
				_, hasDetour := srv.Get("detour")
				sv, _ := srv.Get("server")
				if !hasDetour && isIPDNSServer(fmt.Sprintf("%v", sv)) {
					if t, ok := srv.Get("tag"); ok {
						defaultDomainResolver = fmt.Sprintf("%v", t)
					}
					break
				}
			}
		}
	}

	exp := NewOrderedMap(OrderedKV{"cache_file", NewOrderedMap(OrderedKV{"enabled", true})})
	if clashApi != nil {
		exp.Set("clash_api", clashApi)
	}

	route := NewOrderedMap(
		OrderedKV{"auto_detect_interface", true},
		OrderedKV{"default_domain_resolver", defaultDomainResolver},
	)
	if defaultHttpClient != "" {
		route.Set("default_http_client", defaultHttpClient)
	}
	route.Set("final", resolvedFinal)
	route.Set("rule_set", sanitizedRuleSets)
	route.Set("rules", sanitizedRouteRules)

	env := NewOrderedMap(
		OrderedKV{"log", NewOrderedMap(OrderedKV{"level", "info"})},
		OrderedKV{"dns", sanitizedDNS},
	)
	if len(endpoints) > 0 {
		env.Set("endpoints", endpoints)
	}
	if len(httpClients) > 0 {
		env.Set("http_clients", httpClients)
	}
	env.Set("inbounds", []*OrderedMap{singboxTunInbound})
	env.Set("outbounds", finalOutbounds)
	env.Set("route", route)
	env.Set("experimental", exp)
	return env
}
