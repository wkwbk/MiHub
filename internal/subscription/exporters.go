package subscription

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/wkwbk/MiSub-Go/internal/core"
)

func ppStringMap(pp map[string]any, key string) map[string]any {
	if pp == nil || pp[key] == nil {
		return nil
	}
	if m, ok := pp[key].(map[string]any); ok {
		return m
	}
	if ms, ok := pp[key].(map[string]string); ok {
		out := make(map[string]any, len(ms))
		for k, v := range ms {
			out[k] = v
		}
		return out
	}
	return nil
}

func ppString(pp map[string]any, key string) string {
	if pp == nil || pp[key] == nil {
		return ""
	}
	return fmt.Sprintf("%v", pp[key])
}

func ppBool(pp map[string]any, key string) (bool, bool) {
	if pp == nil || pp[key] == nil {
		return false, false
	}
	b, ok := pp[key].(bool)
	return b, ok
}

func headerHost(headers map[string]any) string {
	for k, v := range headers {
		if strings.ToLower(k) == "host" {
			if arr, ok := v.([]string); ok && len(arr) > 0 {
				return arr[0]
			}
			if arr, ok := v.([]any); ok && len(arr) > 0 {
				return fmt.Sprintf("%v", arr[0])
			}
			return fmt.Sprintf("%v", v)
		}
	}
	return ""
}

// GetSurgeWireGuardSectionName builds a WG_<name> section name matching JS UTF-16 regex semantics:
// every UTF-16 code unit not matching [a-zA-Z0-9_\u4e00-\u9fa5] (or hyphen when allowHyphen) becomes '_'.
func GetSurgeWireGuardSectionName(name string, allowHyphen bool) string {
	if name == "" {
		name = "WireGuard"
	}
	units := utf16.Encode([]rune(name))
	var b strings.Builder
	b.WriteString("WG_")
	for _, u := range units {
		ok := (u >= 'a' && u <= 'z') ||
			(u >= 'A' && u <= 'Z') ||
			(u >= '0' && u <= '9') ||
			u == '_' ||
			(u >= 0x4e00 && u <= 0x9fa5) ||
			(allowHyphen && u == '-')
		if ok {
			b.WriteRune(rune(u))
		} else {
			b.WriteByte('_')
		}
	}
	return b.String()
}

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

func buildSingboxTLSFromIR(ir *core.NodeIR, defaultSNI string, includeSNI, includeInsecureZero bool) *OrderedMap {
	tls := ir.TLS
	if tls == nil {
		return nil
	}
	om := NewOrderedMap(OrderedKV{"enabled", true})
	if includeSNI {
		sni := defaultSNI
		if tls.SNI != nil && *tls.SNI != "" {
			sni = *tls.SNI
		}
		om.Set("server_name", sni)
	}
	if includeInsecureZero {
		om.Set("insecure", tls.SkipCertVerify != nil && *tls.SkipCertVerify)
	} else if tls.SkipCertVerify != nil && *tls.SkipCertVerify {
		om.Set("insecure", true)
	}
	if len(tls.ALPN) > 0 {
		om.Set("alpn", append([]string(nil), tls.ALPN...))
	}
	return om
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

// BuildSingboxEndpointFromIR exports a WireGuard NodeIR to a Sing-Box 1.11+ top-level endpoint OrderedMap.
func BuildSingboxEndpointFromIR(ir *core.NodeIR) *OrderedMap {
	if ir == nil || ir.Server == "" || ir.Port < 1 || ir.Port > 65535 {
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
		if arr, ok := pp["allowedIps"].([]string); ok && len(arr) > 0 {
			allowedIps = arr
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

// BuildSingboxOutboundFromIR exports a NodeIR to a Sing-Box outbound OrderedMap.
func BuildSingboxOutboundFromIR(ir *core.NodeIR, allowSnell bool) *OrderedMap {
	if ir == nil || ir.Server == "" || ir.Port < 1 || ir.Port > 65535 {
		return nil
	}
	protocol := strings.ToLower(ir.Protocol)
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

	buildTransportWS := func(withEmptyHeaders bool) *OrderedMap {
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
		host := headerHost(tr.Headers)
		if host == "" {
			if h, ok := tr.Host.(string); ok {
				host = h
			}
		}
		if host != "" {
			tOM.Set("headers", NewOrderedMap(OrderedKV{"Host", host}))
		}
		return tOM
	}

	buildTransportGRPC := func() *OrderedMap {
		tOM := NewOrderedMap(OrderedKV{"type", "grpc"})
		if tr.ServiceName != "" {
			tOM.Set("service_name", tr.ServiceName)
		}
		return tOM
	}

	buildTransportHTTP := func() *OrderedMap {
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

	buildTransportHTTPUpgrade := func() *OrderedMap {
		tOM := NewOrderedMap(OrderedKV{"type", "httpupgrade"})
		if tr.Path != "" {
			tOM.Set("path", tr.Path)
		}
		if tr.Host != nil {
			tOM.Set("host", tr.Host)
		}
		return tOM
	}

	switch protocol {
	case "ss":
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
		plugin := ppString(pp, "plugin")
		opts, _ := pp["pluginOpts"].(map[string]any)
		if plugin == "v2ray-plugin" || (opts != nil && opts["mode"] == "websocket") {
			om.Set("plugin", "v2ray-plugin")
			pluginOpts := []string{"mode=websocket"}
			if opts != nil {
				if h, ok := opts["host"].(string); ok && h != "" {
					pluginOpts = append(pluginOpts, "host="+h)
				}
				if p, ok := opts["path"].(string); ok && p != "" {
					pluginOpts = append(pluginOpts, "path="+p)
				}
				if opts["tls"] == true || opts["mode"] == "websocket-tls" {
					pluginOpts = append(pluginOpts, "tls")
				}
			}
			om.Set("plugin_opts", strings.Join(pluginOpts, ";"))
		}

	case "vmess":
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
			om.Set("transport", buildTransportWS(false))
		case "grpc":
			om.Set("transport", buildTransportGRPC())
		case "h2", "http":
			om.Set("transport", buildTransportHTTP())
		case "httpupgrade":
			om.Set("transport", buildTransportHTTPUpgrade())
		}

	case "vless":
		om.Set("type", "vless")
		om.Set("server", server)
		om.Set("server_port", port)
		om.Set("uuid", auth.UUID)
		vlessNet := strings.ToLower(tr.Type)
		if vlessNet != "" && vlessNet != "tcp" && vlessNet != "raw" {
			switch vlessNet {
			case "ws":
				om.Set("transport", buildTransportWS(false))
			case "grpc":
				om.Set("transport", buildTransportGRPC())
			case "h2", "http":
				om.Set("transport", buildTransportHTTP())
			case "httpupgrade":
				om.Set("transport", buildTransportHTTPUpgrade())
			case "xhttp":
				return nil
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

	case "trojan":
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
			om.Set("transport", buildTransportWS(true))
		case "grpc":
			om.Set("transport", buildTransportGRPC())
		}

	case "hysteria2":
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

	case "tuic":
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

	case "anytls":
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

	case "snell":
		if !allowSnell {
			return nil
		}
		rawVer := 4
		if vStr := ppString(pp, "version"); vStr != "" {
			if n, err := strconv.Atoi(vStr); err == nil {
				rawVer = n
			}
		}
		if rawVer != 4 && rawVer != 5 && rawVer != 6 {
			return nil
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

	case "http", "https":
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

	case "socks5":
		if pp["socksTls"] == true || tls.Enabled {
			return nil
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

	default:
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
	return om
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

// --- Surge & WireGuard INI Exporter ---

// BuildIniWireGuardSectionFromIR builds a [WireGuard ...] INI block for Surge or Shadowrocket.
func BuildIniWireGuardSectionFromIR(ir *core.NodeIR, name, sectionName, defaultDns, defaultAllowedIps string, quoteSingleAllowedIp, includeClientId bool) string {
	auth := ir.Auth
	if auth == nil {
		auth = &core.NodeIRAuth{}
	}
	pp := ir.ProtocolParams
	if sectionName == "" {
		baseName := name
		if baseName == "" {
			baseName = ir.Name
		}
		if baseName == "" {
			baseName = "WireGuard"
		}
		sectionName = GetSurgeWireGuardSectionName(baseName, false)
	}
	lines := []string{"[WireGuard " + sectionName + "]"}
	if auth.PrivateKey != "" {
		lines = append(lines, "private-key = "+auth.PrivateKey)
	}
	addrs := core.ResolveNodeIRWireguardAddresses(pp)
	ipv4, ipv6 := core.ExtractWireguardBareIPPair(addrs)
	if ipv4 != "" {
		lines = append(lines, "self-ip = "+ipv4)
	}
	if ipv6 != "" {
		lines = append(lines, "self-ip-v6 = "+ipv6)
	}
	if pp != nil && pp["dns"] != nil {
		var dnsServers string
		switch dv := pp["dns"].(type) {
		case []string:
			dnsServers = strings.Join(dv, ", ")
		case []any:
			var parts []string
			for _, x := range dv {
				parts = append(parts, fmt.Sprintf("%v", x))
			}
			dnsServers = strings.Join(parts, ", ")
		default:
			dnsServers = fmt.Sprintf("%v", dv)
		}
		if dnsServers != "" {
			lines = append(lines, "dns-server = "+dnsServers)
		}
	} else if defaultDns != "" {
		lines = append(lines, "dns-server = "+defaultDns)
	}
	if pp != nil && pp["mtu"] != nil {
		lines = append(lines, fmt.Sprintf("mtu = %v", pp["mtu"]))
	}

	var peerParts []string
	if auth.PublicKey != "" {
		peerParts = append(peerParts, "public-key = "+auth.PublicKey)
	}
	allowedIps := ""
	if pp != nil && pp["allowedIps"] != nil {
		switch av := pp["allowedIps"].(type) {
		case []string:
			allowedIps = strings.Join(av, ", ")
		case []any:
			var parts []string
			for _, x := range av {
				parts = append(parts, fmt.Sprintf("%v", x))
			}
			allowedIps = strings.Join(parts, ", ")
		default:
			allowedIps = fmt.Sprintf("%v", av)
		}
	} else if defaultAllowedIps != "" {
		allowedIps = defaultAllowedIps
	} else if ipv6 == "" {
		allowedIps = "0.0.0.0/0"
	} else {
		allowedIps = "0.0.0.0/0, ::/0"
	}
	if quoteSingleAllowedIp || strings.Contains(allowedIps, ",") {
		peerParts = append(peerParts, fmt.Sprintf(`allowed-ips = "%s"`, allowedIps))
	} else {
		peerParts = append(peerParts, "allowed-ips = "+allowedIps)
	}
	endpointHost := ir.Server
	if strings.Contains(endpointHost, ":") && !strings.HasPrefix(endpointHost, "[") {
		endpointHost = "[" + endpointHost + "]"
	}
	peerParts = append(peerParts, fmt.Sprintf("endpoint = %s:%d", endpointHost, ir.Port))
	if auth.PresharedKey != "" {
		peerParts = append(peerParts, "preshared-key = "+auth.PresharedKey)
	}
	if pp != nil && pp["persistentKeepalive"] != nil {
		peerParts = append(peerParts, fmt.Sprintf("keepalive = %v", pp["persistentKeepalive"]))
	}
	if includeClientId && pp != nil && pp["reserved"] != nil {
		res := ""
		switch rv := pp["reserved"].(type) {
		case []string:
			res = strings.Join(rv, "/")
		case []int:
			var parts []string
			for _, x := range rv {
				parts = append(parts, strconv.Itoa(x))
			}
			res = strings.Join(parts, "/")
		case []any:
			var parts []string
			for _, x := range rv {
				parts = append(parts, fmt.Sprintf("%v", x))
			}
			res = strings.Join(parts, "/")
		default:
			res = fmt.Sprintf("%v", rv)
		}
		peerParts = append(peerParts, "client-id = "+res)
	}
	if len(peerParts) > 0 {
		lines = append(lines, "peer = ("+strings.Join(peerParts, ", ")+")")
	}
	return strings.Join(lines, "\n")
}

// SurgeProxyExportResult represents an exported Surge [Proxy] line and optional [WireGuard] section.
type SurgeProxyExportResult struct {
	ProxyLine        string
	WireguardSection string
}

func appendSurgeTlsParams(parts *[]string, ir *core.NodeIR) {
	tls := ir.TLS
	if tls == nil {
		return
	}
	if tls.SNI != nil && *tls.SNI != "" {
		*parts = append(*parts, "sni="+*tls.SNI)
	}
	if tls.SkipCertVerify != nil && *tls.SkipCertVerify {
		*parts = append(*parts, "skip-cert-verify=true")
	}
	if tls.ServerCertFingerprintSha256 != "" {
		*parts = append(*parts, "server-cert-fingerprint-sha256="+tls.ServerCertFingerprintSha256)
	}
}

// BuildSurgeProxyFromIR exports a NodeIR to a Surge [Proxy] line + optional [WireGuard] block.
func BuildSurgeProxyFromIR(ir *core.NodeIR, mode string) *SurgeProxyExportResult {
	if ir == nil || ir.Server == "" || ir.Port < 1 {
		return nil
	}
	protocol := strings.ToLower(ir.Protocol)
	isBuiltin := mode != "template"
	name := ir.Name
	if isBuiltin {
		name = SanitizeIniNodeName(ir.Name, false)
	} else if name == "" {
		name = "Untitled"
	}
	server := ir.Server
	port := strconv.Itoa(ir.Port)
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
	q := func(v any) string {
		if isBuiltin {
			return QuoteIniValue(v, true)
		}
		if v == nil {
			return ""
		}
		return fmt.Sprintf("%v", v)
	}

	if protocol == "wireguard" {
		addrs := core.ResolveNodeIRWireguardAddresses(pp)
		ipv4, ipv6 := core.ExtractWireguardBareIPPair(addrs)
		if !isBuiltin && (auth.PrivateKey == "" || auth.PublicKey == "" || (ipv4 == "" && ipv6 == "")) {
			return nil
		}
		sectionName := GetSurgeWireGuardSectionName(name, !isBuiltin)
		proxyLine := name + " = wireguard, section-name=" + sectionName
		if isBuiltin {
			proxyLine = name + " = wireguard, section-name = " + sectionName
		}
		defDNS := ""
		if isBuiltin {
			defDNS = "8.8.8.8, 1.1.1.1"
		}
		defAllowed := ""
		if !isBuiltin {
			if ipv6 != "" {
				defAllowed = "0.0.0.0/0, ::/0"
			} else {
				defAllowed = "0.0.0.0/0"
			}
		}
		return &SurgeProxyExportResult{
			ProxyLine:        proxyLine,
			WireguardSection: BuildIniWireGuardSectionFromIR(ir, name, sectionName, defDNS, defAllowed, isBuiltin, true),
		}
	}

	var parts []string
	switch protocol {
	case "ss":
		method := auth.Cipher
		if method == "" {
			method = "aes-128-gcm"
		}
		parts = append(parts, name+" = ss", server, port, "encrypt-method="+method, "password="+q(auth.Password))
		plugin := ppString(pp, "plugin")
		opts, _ := pp["pluginOpts"].(map[string]any)
		optsMode := ""
		if opts != nil && opts["mode"] != nil {
			optsMode = fmt.Sprintf("%v", opts["mode"])
		}
		if plugin == "obfs-local" || optsMode == "http" || optsMode == "tls" || ppString(pp, "obfs") != "" {
			obfsMode := optsMode
			if obfsMode == "" {
				obfsMode = ppString(pp, "obfs")
			}
			if obfsMode != "" {
				parts = append(parts, "obfs="+obfsMode)
			}
			obfsHost := ""
			if opts != nil && opts["host"] != nil {
				obfsHost = fmt.Sprintf("%v", opts["host"])
			} else {
				obfsHost = ppString(pp, "obfsHost")
			}
			if obfsHost != "" {
				parts = append(parts, "obfs-host="+obfsHost)
			}
			obfsUri := ""
			if opts != nil && opts["uri"] != nil {
				obfsUri = fmt.Sprintf("%v", opts["uri"])
			} else {
				obfsUri = ppString(pp, "obfsUri")
			}
			if obfsUri != "" {
				parts = append(parts, "obfs-uri="+obfsUri)
			}
		} else if plugin == "v2ray-plugin" || optsMode == "websocket" {
			if !isBuiltin || optsMode == "websocket" || optsMode == "websocket-tls" {
				parts = append(parts, "ws=true")
				if opts != nil && opts["path"] != nil && fmt.Sprintf("%v", opts["path"]) != "" {
					if isBuiltin {
						parts = append(parts, "ws-path="+q(opts["path"]))
					} else {
						parts = append(parts, "ws-path="+fmt.Sprintf("%v", opts["path"]))
					}
				}
				if opts != nil && opts["host"] != nil && fmt.Sprintf("%v", opts["host"]) != "" {
					parts = append(parts, "ws-headers=Host:"+fmt.Sprintf("%v", opts["host"]))
				}
				if opts != nil && (opts["tls"] == true || optsMode == "websocket-tls") {
					parts = append(parts, "tls=true")
				}
			}
		}
		if isBuiltin && ppString(pp, "udpPort") != "" {
			parts = append(parts, "udp-port="+ppString(pp, "udpPort"))
		}
		if ir.UDP != nil && *ir.UDP {
			parts = append(parts, "udp-relay=true")
		}

	case "vmess":
		parts = append(parts, name+" = vmess", server, port, "username="+auth.UUID)
		if isBuiltin && auth.Cipher != "" && auth.Cipher != "auto" {
			parts = append(parts, "encrypt-method="+auth.Cipher)
		}
		if isBuiltin && tls.Enabled {
			parts = append(parts, "tls=true")
		}
		if tr.Type == "ws" {
			parts = append(parts, "ws=true")
			if tr.Path != "" {
				parts = append(parts, "ws-path="+tr.Path)
			}
			host := headerHost(tr.Headers)
			if host == "" {
				if h, ok := tr.Host.(string); ok {
					host = h
				}
			}
			if host != "" {
				parts = append(parts, "ws-headers=Host:"+host)
			}
		} else if !isBuiltin && tr.Type == "grpc" {
			parts = append(parts, "transport=grpc")
			if tr.ServiceName != "" {
				parts = append(parts, "grpc-service-name="+tr.ServiceName)
			}
		} else if !isBuiltin && tr.Type == "h2" {
			parts = append(parts, "transport=h2")
			if tr.Path != "" {
				parts = append(parts, "h2-path="+tr.Path)
			}
			if tr.Host != nil {
				h := ""
				switch hv := tr.Host.(type) {
				case []string:
					if len(hv) > 0 {
						h = hv[0]
					}
				case string:
					h = hv
				}
				if h != "" {
					parts = append(parts, "h2-host="+h)
				}
			}
		}
		if auth.AlterID == nil || *auth.AlterID == 0 {
			parts = append(parts, "vmess-aead=true")
		}
		if !isBuiltin && (tls.Enabled || tls.SNI != nil) {
			parts = append(parts, "tls=true")
		}
		appendSurgeTlsParams(&parts, ir)

	case "trojan":
		parts = append(parts, name+" = trojan", server, port, "password="+q(auth.Password))
		if !isBuiltin && tls.SNI != nil {
			parts = append(parts, "sni="+*tls.SNI)
		}
		if tr.Type == "ws" {
			parts = append(parts, "ws=true")
			if tr.Path != "" {
				parts = append(parts, "ws-path="+tr.Path)
			}
			host := headerHost(tr.Headers)
			if host == "" {
				if h, ok := tr.Host.(string); ok {
					host = h
				}
			}
			if host != "" {
				parts = append(parts, "ws-headers=Host:"+host)
			}
		}
		if isBuiltin {
			appendSurgeTlsParams(&parts, ir)
		} else if tls.SkipCertVerify != nil && *tls.SkipCertVerify {
			parts = append(parts, "skip-cert-verify=true")
		}

	case "hysteria2":
		parts = append(parts, name+" = hysteria2", server, port, "password="+q(auth.Password))
		if !isBuiltin && tls.SNI != nil {
			parts = append(parts, "sni="+*tls.SNI)
		}
		if !isBuiltin && tls.SkipCertVerify != nil && *tls.SkipCertVerify {
			parts = append(parts, "skip-cert-verify=true")
		}
		if down := ppString(pp, "down"); down != "" {
			parts = append(parts, "download-bandwidth="+down)
		}
		if ports := ppString(pp, "ports"); ports != "" {
			parts = append(parts, "port-hopping="+ports)
		}
		if phi := ppString(pp, "portHoppingInterval"); phi != "" {
			parts = append(parts, "port-hopping-interval="+phi)
		}
		if strings.ToLower(ppString(pp, "obfs")) == "salamander" && ppString(pp, "obfsPassword") != "" {
			parts = append(parts, "salamander-password="+q(ppString(pp, "obfsPassword")))
		}
		if isBuiltin {
			appendSurgeTlsParams(&parts, ir)
		}

	case "tuic":
		if isBuiltin {
			isTuicV5 := auth.Token == "" && auth.UUID != "" && auth.Password != ""
			kw := "tuic"
			if isTuicV5 {
				kw = "tuic-v5"
			}
			parts = append(parts, name+" = "+kw, server, port)
			if isTuicV5 {
				parts = append(parts, "password="+q(auth.Password), "uuid="+q(auth.UUID))
			} else {
				tok := auth.Token
				if tok == "" {
					tok = auth.UUID
				}
				if tok == "" {
					tok = auth.Password
				}
				parts = append(parts, "token="+q(tok))
			}
			if len(tls.ALPN) > 0 {
				parts = append(parts, "alpn="+tls.ALPN[0])
			}
			if ports := ppString(pp, "ports"); ports != "" {
				parts = append(parts, "port-hopping="+ports)
			}
			if phi := ppString(pp, "portHoppingInterval"); phi != "" {
				parts = append(parts, "port-hopping-interval="+phi)
			}
			appendSurgeTlsParams(&parts, ir)
		} else {
			parts = append(parts, name+" = tuic", server, port)
			if auth.UUID != "" {
				tok := auth.UUID
				if auth.Password != "" {
					tok = auth.UUID + ":" + auth.Password
				}
				parts = append(parts, "token="+tok)
			} else if auth.Password != "" {
				parts = append(parts, "token="+auth.Password)
			}
			if tls.SNI != nil {
				parts = append(parts, "sni="+*tls.SNI)
			}
			if cc := ppString(pp, "congestionController"); cc != "" {
				parts = append(parts, "congestion-control="+cc)
			}
			if ppString(pp, "udpRelayMode") == "native" {
				parts = append(parts, "udp-relay=true")
			}
			if len(tls.ALPN) > 0 {
				parts = append(parts, "alpn="+strings.Join(tls.ALPN, ","))
			}
			if tls.SkipCertVerify != nil && *tls.SkipCertVerify {
				parts = append(parts, "skip-cert-verify=true")
			}
		}

	case "snell":
		if !isBuiltin {
			return nil
		}
		psk := auth.PSK
		if psk == "" {
			psk = auth.Password
		}
		parts = append(parts, name+" = snell", server, port, "psk="+q(psk))
		if v := ppString(pp, "version"); v != "" {
			parts = append(parts, "version="+v)
		}
		if r := ppString(pp, "reuse"); r != "" {
			parts = append(parts, "reuse="+r)
		}
		if ir.TFO != nil {
			if *ir.TFO {
				parts = append(parts, "tfo=true")
			} else {
				parts = append(parts, "tfo=false")
			}
		}
		if obfsOpts := ppStringMap(pp, "obfsOpts"); obfsOpts != nil {
			if m := obfsOpts["mode"]; m != nil && fmt.Sprintf("%v", m) != "" && fmt.Sprintf("%v", m) != "none" {
				parts = append(parts, fmt.Sprintf("obfs=%v", m))
			}
			if h := obfsOpts["host"]; h != nil && fmt.Sprintf("%v", h) != "" {
				parts = append(parts, fmt.Sprintf("obfs-host=%v", h))
			}
			if u := obfsOpts["uri"]; u != nil && fmt.Sprintf("%v", u) != "" {
				parts = append(parts, fmt.Sprintf("obfs-uri=%v", u))
			}
		}

	case "anytls":
		parts = append(parts, name+" = anytls", server, port, "password="+q(auth.Password))
		if isBuiltin {
			if r := ppString(pp, "reuse"); r != "" {
				parts = append(parts, "reuse="+r)
			}
			appendSurgeTlsParams(&parts, ir)
		} else {
			if tls.SNI != nil {
				parts = append(parts, "sni="+*tls.SNI)
			}
			if len(tls.ALPN) > 0 {
				parts = append(parts, "alpn="+strings.Join(tls.ALPN, ","))
			}
			if tls.SkipCertVerify != nil && *tls.SkipCertVerify {
				parts = append(parts, "skip-cert-verify=true")
			}
		}

	case "http", "https":
		parts = append(parts, name+" = "+protocol, server, port)
		if isBuiltin {
			parts = append(parts, auth.Username, auth.Password)
			if protocol == "https" {
				appendSurgeTlsParams(&parts, ir)
			}
		} else {
			if auth.Username != "" {
				parts = append(parts, "username="+auth.Username)
			}
			if auth.Password != "" {
				parts = append(parts, "password="+auth.Password)
			}
			if protocol == "https" {
				parts = append(parts, "tls=true")
			}
		}

	case "socks5":
		typeStr := "socks5"
		if isBuiltin && pp["socksTls"] == true {
			typeStr = "socks5-tls"
		}
		parts = append(parts, name+" = "+typeStr, server, port)
		if isBuiltin {
			if auth.Username != "" || auth.Password != "" {
				parts = append(parts, auth.Username, auth.Password)
			}
			if ir.UDP != nil && *ir.UDP {
				parts = append(parts, "udp-relay=true")
			}
			if typeStr == "socks5-tls" {
				appendSurgeTlsParams(&parts, ir)
			}
		} else {
			if auth.Username != "" {
				parts = append(parts, "username="+auth.Username)
			}
			if auth.Password != "" {
				parts = append(parts, "password="+auth.Password)
			}
		}

	case "vless":
		uuid := strings.TrimSpace(auth.UUID)
		if uuid == "" {
			uuid = strings.TrimSpace(auth.Password)
		}
		if uuid == "" {
			return nil
		}
		rawNet := strings.ToLower(strings.TrimSpace(tr.Type))
		normNet := rawNet
		switch rawNet {
		case "", "tcp", "raw", "none":
			normNet = "tcp"
		case "splithttp":
			normNet = "xhttp"
		}
		if normNet != "tcp" && normNet != "ws" && normNet != "httpupgrade" && normNet != "grpc" && normNet != "xhttp" {
			return nil
		}
		isReality := tls.Security == "reality" || (tls.Reality != nil && tls.Reality.PublicKey != "")
		isTls := !isReality && tls.Enabled
		if isReality && (tls.Reality == nil || tls.Reality.PublicKey == "") {
			return nil
		}
		if normNet == "grpc" && !isReality && !isTls {
			return nil
		}
		enc := strings.TrimSpace(auth.Encryption)
		hasEnc := enc != "" && strings.ToLower(enc) != "none"

		parts = append(parts, name+" = vless", server, port, "username="+uuid)
		flow := strings.TrimSpace(auth.Flow)
		if flow != "" && normNet != "grpc" && (hasEnc || (normNet == "tcp" && (isReality || isTls))) {
			parts = append(parts, "flow="+flow)
		}
		if hasEnc {
			parts = append(parts, "encryption="+enc)
		}
		switch normNet {
		case "ws":
			parts = append(parts, "ws=true")
			if tr.Path != "" {
				parts = append(parts, "ws-path="+tr.Path)
			}
			host := headerHost(tr.Headers)
			if host == "" {
				if h, ok := tr.Host.(string); ok {
					host = h
				}
			}
			if host != "" {
				parts = append(parts, "ws-headers=Host:"+host)
			}
		case "httpupgrade":
			parts = append(parts, "ws=true", "ws-http-upgrade=true")
			if tr.Path != "" {
				parts = append(parts, "ws-path="+tr.Path)
			}
			host := headerHost(tr.Headers)
			if host == "" {
				if h, ok := tr.Host.(string); ok {
					host = h
				}
			}
			if host != "" {
				parts = append(parts, "ws-headers=Host:"+host)
			}
		case "grpc":
			parts = append(parts, "grpc=true")
			if tr.ServiceName != "" {
				parts = append(parts, "grpc-service-name="+tr.ServiceName)
			}
			gm := strings.ToLower(tr.Mode)
			if gm == "gun" || gm == "multi" {
				parts = append(parts, "grpc-mode="+gm)
			}
		case "xhttp":
			parts = append(parts, "xhttp=true")
			xOpts := tr.XhttpOpts
			xPath := tr.Path
			if xPath == "" && xOpts != nil {
				if p, ok := xOpts["path"].(string); ok {
					xPath = p
				}
			}
			if xPath != "" {
				parts = append(parts, "xhttp-path="+xPath)
			}
			var xHdrs map[string]any
			if xOpts != nil {
				xHdrs, _ = xOpts["headers"].(map[string]any)
			}
			xHost := ""
			if h, ok := tr.Host.(string); ok && h != "" {
				xHost = h
			} else if xOpts != nil {
				if h, ok := xOpts["host"].(string); ok && h != "" {
					xHost = h
				}
			}
			if xHost == "" {
				xHost = headerHost(tr.Headers)
			}
			if xHost == "" {
				xHost = headerHost(xHdrs)
			}
			if xHost != "" {
				parts = append(parts, "xhttp-host="+xHost)
			}
			xm := strings.ToLower(tr.Mode)
			if xm == "" && xOpts != nil {
				xm = strings.ToLower(fmt.Sprintf("%v", xOpts["mode"]))
			}
			if xm == "auto" || xm == "packet-up" || xm == "stream-up" || xm == "stream-one" {
				parts = append(parts, "xhttp-mode="+xm)
			}
			var extraHdrs []string
			combined := make(map[string]any)
			for k, v := range xHdrs {
				combined[k] = v
			}
			for k, v := range tr.Headers {
				combined[k] = v
			}
			for k, rawVal := range combined {
				if strings.ToLower(k) == "host" {
					continue
				}
				val := fmt.Sprintf("%v", rawVal)
				if arr, ok := rawVal.([]string); ok && len(arr) > 0 {
					val = arr[0]
				}
				if strings.TrimSpace(val) != "" {
					extraHdrs = append(extraHdrs, k+":"+strings.TrimSpace(val))
				}
			}
			if len(extraHdrs) > 0 {
				parts = append(parts, "xhttp-headers="+strings.Join(extraHdrs, "|"))
			}
		}

		if isReality {
			if tls.SNI != nil && *tls.SNI != "" {
				parts = append(parts, "sni="+*tls.SNI)
			}
			parts = append(parts, "reality-public-key="+tls.Reality.PublicKey)
			if tls.Reality.ShortID != "" {
				parts = append(parts, "reality-short-id="+tls.Reality.ShortID)
			}
			if tls.ClientFingerprint != "" && strings.ToLower(tls.ClientFingerprint) != "none" {
				parts = append(parts, "client-fingerprint="+tls.ClientFingerprint)
			}
		} else if isTls {
			parts = append(parts, "tls=true")
			if len(tls.ALPN) > 0 {
				parts = append(parts, "alpn="+strings.Join(tls.ALPN, ","))
			}
			appendSurgeTlsParams(&parts, ir)
		}
		if ir.UDP != nil && *ir.UDP {
			parts = append(parts, "udp-relay=true")
		}

	default:
		return nil
	}

	if isBuiltin {
		if ir.DialerProxy != "" {
			parts = append(parts, "underlying-proxy="+ir.DialerProxy)
		}
		if stp := ppString(pp, "shadowTlsPassword"); stp != "" {
			parts = append(parts, "shadow-tls-password="+stp)
			if sts := ppString(pp, "shadowTlsSni"); sts != "" {
				parts = append(parts, "shadow-tls-sni="+sts)
			}
			if stv := ppString(pp, "shadowTlsVersion"); stv != "" {
				parts = append(parts, "shadow-tls-version="+stv)
			}
		}
		if ir.TFO != nil && *ir.TFO && protocol != "snell" {
			hasTfo := false
			for _, p := range parts {
				if strings.HasPrefix(p, "tfo=") {
					hasTfo = true
					break
				}
			}
			if !hasTfo {
				parts = append(parts, "tfo=true")
			}
		}
	}

	return &SurgeProxyExportResult{ProxyLine: strings.Join(parts, ", ")}
}

// --- Loon Exporter ---

var (
	loonHKRe = regexp.MustCompile(`(?i)港|HK|Hong Kong`)
	loonTWRe = regexp.MustCompile(`(?i)台|TW|Taiwan`)
	loonJPRe = regexp.MustCompile(`(?i)日|JP|Japan`)
	loonSGRe = regexp.MustCompile(`(?i)新|SG|Singapore|狮城`)
	loonUSRe = regexp.MustCompile(`(?i)美|US|America`)
	loonKRRe = regexp.MustCompile(`(?i)韩|KR|Korea`)
	loonUKRe = regexp.MustCompile(`(?i)英|UK|Great Britain`)
	loonDERe = regexp.MustCompile(`(?i)德|DE|Germany`)
	loonFRRe = regexp.MustCompile(`(?i)法|FR|France`)
	loonRURe = regexp.MustCompile(`(?i)俄|RU|Russia`)
)

func getLoonIconByNodeName(name string) string {
	switch {
	case loonHKRe.MatchString(name):
		return QureIconRepo + "/Hong_Kong.png"
	case loonTWRe.MatchString(name):
		return QureIconRepo + "/Taiwan.png"
	case loonJPRe.MatchString(name):
		return QureIconRepo + "/Japan.png"
	case loonSGRe.MatchString(name):
		return QureIconRepo + "/Singapore.png"
	case loonUSRe.MatchString(name):
		return QureIconRepo + "/United_States.png"
	case loonKRRe.MatchString(name):
		return QureIconRepo + "/South_Korea.png"
	case loonUKRe.MatchString(name):
		return QureIconRepo + "/United_Kingdom.png"
	case loonDERe.MatchString(name):
		return QureIconRepo + "/Germany.png"
	case loonFRRe.MatchString(name):
		return QureIconRepo + "/France.png"
	case loonRURe.MatchString(name):
		return QureIconRepo + "/Russia.png"
	default:
		return ""
	}
}

func appendBuiltinLoonTlsParams(parts *[]string, ir *core.NodeIR) {
	tls := ir.TLS
	if tls == nil {
		return
	}
	if tls.SNI != nil && *tls.SNI != "" {
		*parts = append(*parts, "sni="+QuoteIniValue(*tls.SNI, false))
	}
	if tls.SkipCertVerify != nil && *tls.SkipCertVerify {
		*parts = append(*parts, "skip-cert-verify=true")
	}
	if len(tls.ALPN) > 0 {
		*parts = append(*parts, "alpn="+QuoteIniValue(tls.ALPN[0], false))
	}
	if core.IsValidMihomoClientFingerprint(tls.ClientFingerprint) {
		*parts = append(*parts, "client-fingerprint="+QuoteIniValue(tls.ClientFingerprint, false))
	}
}

// BuildLoonProxyLineFromIR exports a NodeIR to a Loon [Proxy] line.
func BuildLoonProxyLineFromIR(ir *core.NodeIR, mode string) string {
	if ir == nil || ir.Server == "" || ir.Port < 1 {
		return ""
	}
	isBuiltin := mode != "template"
	name := ir.Name
	if isBuiltin {
		name = SanitizeIniNodeName(ir.Name, false)
	} else if name == "" {
		name = "Untitled"
	}
	protocol := strings.ToLower(ir.Protocol)
	server := ir.Server
	port := strconv.Itoa(ir.Port)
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

	var parts []string
	switch protocol {
	case "ss":
		cipher := auth.Cipher
		if cipher == "" {
			cipher = "aes-128-gcm"
		}
		plugin := ppString(pp, "plugin")
		opts, _ := pp["pluginOpts"].(map[string]any)
		optsMode := ""
		if opts != nil && opts["mode"] != nil {
			optsMode = fmt.Sprintf("%v", opts["mode"])
		}
		if isBuiltin {
			parts = append(parts, name+" = Shadowsocks", server, port, cipher, QuoteIniValue(auth.Password, false))
			if ir.UDP != nil && *ir.UDP {
				parts = append(parts, "udp-relay=true")
			}
			if plugin == "obfs-local" || ppString(pp, "obfs") != "" {
				ob := ppString(pp, "obfs")
				if ob == "" {
					ob = optsMode
				}
				parts = append(parts, "obfs-name="+ob)
				if h := ppString(pp, "obfsHost"); h != "" {
					parts = append(parts, "obfs-host="+QuoteIniValue(h, false))
				} else if opts != nil && opts["host"] != nil && fmt.Sprintf("%v", opts["host"]) != "" {
					parts = append(parts, "obfs-host="+QuoteIniValue(opts["host"], false))
				}
				if u := ppString(pp, "obfsUri"); u != "" {
					parts = append(parts, "obfs-uri="+QuoteIniValue(u, false))
				} else if opts != nil && opts["uri"] != nil && fmt.Sprintf("%v", opts["uri"]) != "" {
					parts = append(parts, "obfs-uri="+QuoteIniValue(opts["uri"], false))
				}
			} else if plugin == "v2ray-plugin" || optsMode == "websocket" {
				parts = append(parts, "transport=ws")
				if opts != nil && opts["path"] != nil && fmt.Sprintf("%v", opts["path"]) != "" {
					parts = append(parts, "path="+QuoteIniValue(opts["path"], false))
				}
				if opts != nil && opts["host"] != nil && fmt.Sprintf("%v", opts["host"]) != "" {
					parts = append(parts, "host="+QuoteIniValue(opts["host"], false))
				}
				if opts != nil && (opts["tls"] == true || optsMode == "websocket-tls") {
					parts = append(parts, "over-tls=true")
				}
			}
		} else {
			var extras []string
			if plugin == "obfs-local" || ppString(pp, "obfs") != "" {
				ob := ppString(pp, "obfs")
				if ob == "" {
					ob = optsMode
				}
				extras = append(extras, "obfs-name="+ob)
				if h := ppString(pp, "obfsHost"); h != "" {
					extras = append(extras, "obfs-host="+h)
				} else if opts != nil && opts["host"] != nil && fmt.Sprintf("%v", opts["host"]) != "" {
					extras = append(extras, "obfs-host="+fmt.Sprintf("%v", opts["host"]))
				}
				if u := ppString(pp, "obfsUri"); u != "" {
					extras = append(extras, "obfs-uri="+u)
				} else if opts != nil && opts["uri"] != nil && fmt.Sprintf("%v", opts["uri"]) != "" {
					extras = append(extras, "obfs-uri="+fmt.Sprintf("%v", opts["uri"]))
				}
			} else if plugin == "v2ray-plugin" || optsMode == "websocket" {
				extras = append(extras, "transport=ws")
				if opts != nil && opts["path"] != nil && fmt.Sprintf("%v", opts["path"]) != "" {
					extras = append(extras, "path="+fmt.Sprintf("%v", opts["path"]))
				}
				if opts != nil && opts["host"] != nil && fmt.Sprintf("%v", opts["host"]) != "" {
					extras = append(extras, "host="+fmt.Sprintf("%v", opts["host"]))
				}
				if opts != nil && (opts["tls"] == true || optsMode == "websocket-tls") {
					extras = append(extras, "over-tls=true")
				}
			}
			if ir.UDP != nil && *ir.UDP {
				extras = append(extras, "udp-relay=true")
			}
			suffix := ""
			if len(extras) > 0 {
				suffix = ", " + strings.Join(extras, ", ")
			}
			return fmt.Sprintf("%s = Shadowsocks, %s, %s, %s, %s%s", name, server, port, cipher, auth.Password, suffix)
		}

	case "vmess":
		cipher := auth.Cipher
		if cipher == "" {
			cipher = "auto"
		}
		if isBuiltin {
			parts = append(parts, name+" = vmess", server, port, cipher, `"`+auth.UUID+`"`, "alterId=0")
			if tls.Enabled {
				parts = append(parts, "over-tls=true")
			}
			if tr.Type == "ws" {
				parts = append(parts, "transport=ws")
				if tr.Path != "" {
					parts = append(parts, "path="+QuoteIniValue(tr.Path, false))
				}
				host := headerHost(tr.Headers)
				if host == "" {
					if h, ok := tr.Host.(string); ok {
						host = h
					}
				}
				if host != "" {
					parts = append(parts, "host="+QuoteIniValue(host, false))
				}
			}
			appendBuiltinLoonTlsParams(&parts, ir)
		} else {
			aid := 0
			if auth.AlterID != nil {
				aid = *auth.AlterID
			}
			var extras []string
			if tls.Enabled || tls.SNI != nil {
				extras = append(extras, "over-tls=true")
			}
			if tr.Type == "ws" {
				extras = append(extras, "transport=ws")
				if tr.Path != "" {
					extras = append(extras, "path="+tr.Path)
				}
				host := headerHost(tr.Headers)
				if host == "" {
					if h, ok := tr.Host.(string); ok {
						host = h
					}
				}
				if host != "" {
					extras = append(extras, "host="+host)
				}
			}
			if tls.SNI != nil {
				extras = append(extras, "sni="+*tls.SNI)
			}
			if tls.SkipCertVerify != nil && *tls.SkipCertVerify {
				extras = append(extras, "skip-cert-verify=true")
			}
			extraStr := ""
			if len(extras) > 0 {
				extraStr = ", " + strings.Join(extras, ", ")
			}
			return fmt.Sprintf(`%s = vmess, %s, %s, %s, "%s", %d%s`, name, server, port, cipher, auth.UUID, aid, extraStr)
		}

	case "vless":
		net := tr.Type
		if net == "tcp" {
			net = ""
		}
		if isBuiltin {
			parts = append(parts, name+" = vless", server, port, `"`+auth.UUID+`"`)
			if auth.Flow != "" {
				parts = append(parts, "flow="+QuoteIniValue(auth.Flow, false))
			}
			if net != "" {
				parts = append(parts, "transport="+net)
				switch net {
				case "ws":
					if tr.Path != "" {
						parts = append(parts, "path="+QuoteIniValue(tr.Path, false))
					}
					host := headerHost(tr.Headers)
					if host == "" {
						if h, ok := tr.Host.(string); ok {
							host = h
						}
					}
					if host != "" {
						parts = append(parts, "host="+QuoteIniValue(host, false))
					}
				case "grpc":
					if tr.ServiceName != "" {
						parts = append(parts, "grpc-service-name="+QuoteIniValue(tr.ServiceName, false))
					}
				case "xhttp":
					if tr.Path != "" {
						parts = append(parts, "path="+QuoteIniValue(tr.Path, false))
					}
					host := ""
					if h, ok := tr.Host.(string); ok && h != "" {
						host = h
					} else {
						host = headerHost(tr.Headers)
					}
					if host != "" {
						parts = append(parts, "host="+QuoteIniValue(host, false))
					}
					if tr.Mode != "" {
						parts = append(parts, "mode="+QuoteIniValue(tr.Mode, false))
					}
				}
			} else {
				parts = append(parts, "transport=tcp")
			}
			if tls.Enabled || tls.Security == "reality" {
				parts = append(parts, "over-tls=true")
				if tls.Reality != nil {
					parts = append(parts, "reality=true")
					if tls.Reality.PublicKey != "" {
						parts = append(parts, "public-key="+QuoteIniValue(tls.Reality.PublicKey, false))
					}
					if tls.Reality.ShortID != "" {
						parts = append(parts, "short-id="+QuoteIniValue(tls.Reality.ShortID, false))
					}
				}
			}
			appendBuiltinLoonTlsParams(&parts, ir)
		} else {
			extras := []string{auth.UUID}
			if net != "" {
				extras = append(extras, "transport="+net)
				switch net {
				case "ws":
					if tr.Path != "" {
						extras = append(extras, "path="+tr.Path)
					}
					host := headerHost(tr.Headers)
					if host == "" {
						if h, ok := tr.Host.(string); ok {
							host = h
						}
					}
					if host != "" {
						extras = append(extras, "host="+host)
					}
				case "grpc":
					if tr.ServiceName != "" {
						extras = append(extras, "grpc-service-name="+tr.ServiceName)
					}
				case "xhttp":
					if tr.Path != "" {
						extras = append(extras, "path="+tr.Path)
					}
					host := ""
					if h, ok := tr.Host.(string); ok && h != "" {
						host = h
					} else {
						host = headerHost(tr.Headers)
					}
					if host != "" {
						extras = append(extras, "host="+host)
					}
					if tr.Mode != "" {
						extras = append(extras, "mode="+tr.Mode)
					}
				}
			}
			if auth.Flow != "" {
				extras = append(extras, "flow="+auth.Flow)
			}
			if tls.Enabled || tls.SNI != nil {
				extras = append(extras, "over-tls=true")
			}
			if tls.Reality != nil {
				extras = append(extras, "reality=true")
				if tls.Reality.PublicKey != "" {
					extras = append(extras, "public-key="+tls.Reality.PublicKey)
				}
				if tls.Reality.ShortID != "" {
					extras = append(extras, "short-id="+tls.Reality.ShortID)
				}
			}
			if tls.SNI != nil {
				extras = append(extras, "sni="+*tls.SNI)
			}
			if tls.SkipCertVerify != nil && *tls.SkipCertVerify {
				extras = append(extras, "skip-cert-verify=true")
			}
			return fmt.Sprintf("%s = vless, %s, %s, %s", name, server, port, strings.Join(extras, ", "))
		}

	case "trojan":
		if isBuiltin {
			parts = append(parts, name+" = trojan", server, port, QuoteIniValue(auth.Password, false))
			if tr.Type == "ws" {
				parts = append(parts, "transport=ws")
				if tr.Path != "" {
					parts = append(parts, "path="+QuoteIniValue(tr.Path, false))
				}
				host := headerHost(tr.Headers)
				if host == "" {
					if h, ok := tr.Host.(string); ok {
						host = h
					}
				}
				if host != "" {
					parts = append(parts, "host="+QuoteIniValue(host, false))
				}
			}
			appendBuiltinLoonTlsParams(&parts, ir)
		} else {
			extras := []string{auth.Password}
			if tr.Type == "ws" {
				extras = append(extras, "transport=ws")
				if tr.Path != "" {
					extras = append(extras, "path="+tr.Path)
				}
				host := headerHost(tr.Headers)
				if host == "" {
					if h, ok := tr.Host.(string); ok {
						host = h
					}
				}
				if host != "" {
					extras = append(extras, "host="+host)
				}
			}
			if tls.SNI != nil {
				extras = append(extras, "sni="+*tls.SNI)
			}
			if tls.SkipCertVerify != nil && *tls.SkipCertVerify {
				extras = append(extras, "skip-cert-verify=true")
			}
			return fmt.Sprintf("%s = trojan, %s, %s, %s", name, server, port, strings.Join(extras, ", "))
		}

	case "hysteria2":
		if isBuiltin {
			parts = append(parts, name+" = hysteria2", server, port, QuoteIniValue(auth.Password, false))
			if strings.ToLower(ppString(pp, "obfs")) == "salamander" && ppString(pp, "obfsPassword") != "" {
				parts = append(parts, "salamander-password="+QuoteIniValue(ppString(pp, "obfsPassword"), false))
			}
			if downVal, err := strconv.Atoi(ppString(pp, "down")); err == nil && downVal > 0 {
				parts = append(parts, fmt.Sprintf("download-bandwidth=%d", downVal))
			}
			appendBuiltinLoonTlsParams(&parts, ir)
		} else {
			extras := []string{auth.Password}
			if tls.SNI != nil {
				extras = append(extras, "sni="+*tls.SNI)
			}
			if tls.SkipCertVerify != nil && *tls.SkipCertVerify {
				extras = append(extras, "skip-cert-verify=true")
			}
			if len(tls.ALPN) > 0 {
				extras = append(extras, "alpn="+strings.Join(tls.ALPN, ","))
			}
			return fmt.Sprintf("%s = hysteria2, %s, %s, %s", name, server, port, strings.Join(extras, ", "))
		}

	case "tuic":
		if isBuiltin {
			tok := auth.Token
			if tok == "" {
				tok = auth.UUID
			}
			parts = append(parts, name+" = tuic", server, port, QuoteIniValue(tok, false))
			if auth.Password != "" {
				parts = append(parts, "password="+QuoteIniValue(auth.Password, false))
			}
			appendBuiltinLoonTlsParams(&parts, ir)
		} else {
			extras := []string{"version=5"}
			if tls.SNI != nil {
				extras = append(extras, "sni="+*tls.SNI)
			}
			if tls.SkipCertVerify != nil && *tls.SkipCertVerify {
				extras = append(extras, "skip-cert-verify=true")
			}
			if len(tls.ALPN) > 0 {
				extras = append(extras, "alpn="+strings.Join(tls.ALPN, ","))
			}
			cc := ppString(pp, "congestionController")
			if cc == "" {
				cc = "bbr"
			}
			extras = append(extras, "congestion-control="+cc)
			if urm := ppString(pp, "udpRelayMode"); urm != "" {
				extras = append(extras, "udp-relay-mode="+urm)
			}
			extras = append(extras, "reduce-rtt=true")
			if fo, ok := ppBool(pp, "fastOpen"); ok && fo {
				extras = append(extras, "fast-open=true")
			}
			return fmt.Sprintf("%s = tuic, %s, %s, %s, %s, %s", name, server, port, auth.Password, auth.UUID, strings.Join(extras, ", "))
		}

	case "wireguard":
		addrs := core.ResolveNodeIRWireguardAddresses(pp)
		ipv4, ipv6 := core.ExtractWireguardBareIPPair(addrs)
		if isBuiltin {
			parts = append(parts, name+" = wireguard", server, port, auth.PrivateKey)
			if ipv4 != "" {
				parts = append(parts, "self-ip="+ipv4)
			}
			if auth.PublicKey != "" {
				parts = append(parts, "public-key="+auth.PublicKey)
			}
			if mtu := ppString(pp, "mtu"); mtu != "" {
				parts = append(parts, "mtu="+mtu)
			}
			if pp != nil && pp["reserved"] != nil {
				res := ""
				switch rv := pp["reserved"].(type) {
				case []int:
					var ps []string
					for _, x := range rv {
						ps = append(ps, strconv.Itoa(x))
					}
					res = strings.Join(ps, "/")
				default:
					res = fmt.Sprintf("%v", rv)
				}
				parts = append(parts, "client-id="+res)
			}
		} else {
			if auth.PrivateKey == "" || auth.PublicKey == "" {
				return ""
			}
			var extras []string
			if ipv4 != "" {
				extras = append(extras, "interface-ip="+ipv4)
			}
			if ipv6 != "" {
				extras = append(extras, "interface-ipV6="+ipv6)
			}
			extras = append(extras, fmt.Sprintf(`private-key="%s"`, auth.PrivateKey))
			if mtu := ppString(pp, "mtu"); mtu != "" {
				extras = append(extras, "mtu="+mtu)
			}
			if pp != nil && pp["dns"] != nil {
				var dnsList []string
				switch dv := pp["dns"].(type) {
				case []string:
					dnsList = dv
				default:
					dnsList = []string{fmt.Sprintf("%v", dv)}
				}
				dns4, dns6 := "", ""
				for _, d := range dnsList {
					if d == "" {
						continue
					}
					if strings.Contains(d, ":") && dns6 == "" {
						dns6 = d
					} else if !strings.Contains(d, ":") && dns4 == "" {
						dns4 = d
					}
				}
				if dns4 != "" {
					extras = append(extras, "dns="+dns4)
				}
				if dns6 != "" {
					extras = append(extras, "dnsV6="+dns6)
				}
			}
			peer := []string{fmt.Sprintf(`public-key="%s"`, auth.PublicKey)}
			if auth.PresharedKey != "" {
				peer = append(peer, fmt.Sprintf(`preshared-key="%s"`, auth.PresharedKey))
			}
			if res := core.ParseWireguardReserved(pp["reserved"]); len(res) > 0 {
				var ps []string
				for _, b := range res {
					ps = append(ps, strconv.Itoa(b))
				}
				peer = append(peer, "reserved=["+strings.Join(ps, ",")+"]")
			}
			if pp != nil && pp["allowedIps"] != nil {
				ai := fmt.Sprintf("%v", pp["allowedIps"])
				if arr, ok := pp["allowedIps"].([]string); ok {
					ai = strings.Join(arr, ", ")
				}
				peer = append(peer, fmt.Sprintf(`allowed-ips="%s"`, ai))
			} else if ipv6 != "" {
				peer = append(peer, `allowed-ips="0.0.0.0/0, ::/0"`)
			} else {
				peer = append(peer, `allowed-ips="0.0.0.0/0"`)
			}
			epHost := server
			if strings.Contains(epHost, ":") && !strings.HasPrefix(epHost, "[") {
				epHost = "[" + epHost + "]"
			}
			peer = append(peer, "endpoint="+epHost+":"+port)
			extras = append(extras, "peers=[{"+strings.Join(peer, ",")+"}]")
			return name + " = wireguard," + strings.Join(extras, ",")
		}

	case "anytls":
		if isBuiltin {
			parts = append(parts, name+" = anytls", server, port, QuoteIniValue(auth.Password, false))
			appendBuiltinLoonTlsParams(&parts, ir)
		} else {
			extras := []string{auth.Password}
			if tls.SNI != nil {
				extras = append(extras, "sni="+*tls.SNI)
			}
			if len(tls.ALPN) > 0 {
				extras = append(extras, "alpn="+strings.Join(tls.ALPN, ","))
			}
			if tls.SkipCertVerify != nil && *tls.SkipCertVerify {
				extras = append(extras, "skip-cert-verify=true")
			}
			return fmt.Sprintf("%s = anytls, %s, %s, %s", name, server, port, strings.Join(extras, ", "))
		}

	case "snell":
		if !isBuiltin {
			return ""
		}
		parts = append(parts, name+" = snell", server, port)
		psk := auth.PSK
		if psk == "" {
			psk = auth.Password
		}
		if psk != "" {
			parts = append(parts, "psk="+QuoteIniValue(psk, false))
		}
		if v := ppString(pp, "version"); v != "" {
			parts = append(parts, "version="+v)
		}
		if r := ppString(pp, "reuse"); r != "" {
			parts = append(parts, "reuse="+r)
		}
		if ir.TFO != nil {
			if *ir.TFO {
				parts = append(parts, "tfo=true")
			} else {
				parts = append(parts, "tfo=false")
			}
		}
		if obfsOpts := ppStringMap(pp, "obfsOpts"); obfsOpts != nil {
			if m := obfsOpts["mode"]; m != nil && fmt.Sprintf("%v", m) != "" && fmt.Sprintf("%v", m) != "none" {
				parts = append(parts, "obfs="+QuoteIniValue(m, false))
			}
			if h := obfsOpts["host"]; h != nil && fmt.Sprintf("%v", h) != "" {
				parts = append(parts, "obfs-host="+QuoteIniValue(h, false))
			}
		}

	default:
		return ""
	}

	if ir.TFO != nil && *ir.TFO && protocol != "snell" {
		hasTfo := false
		for _, p := range parts {
			if strings.HasPrefix(p, "fast-open=") || strings.HasPrefix(p, "tfo=") {
				hasTfo = true
				break
			}
		}
		if !hasTfo {
			parts = append(parts, "fast-open=true")
		}
	}
	if icon := getLoonIconByNodeName(ir.Name); icon != "" {
		parts = append(parts, "icon="+icon)
	}
	return strings.Join(parts, ", ")
}

// --- Quantumult X Exporter ---

// BuildQuanxProxyLineFromIR exports a NodeIR to a Quantumult X [server_local] line.
func BuildQuanxProxyLineFromIR(ir *core.NodeIR, sanitizeTag, includeFastOpen bool) string {
	if ir == nil || ir.Server == "" || ir.Port < 1 {
		return ""
	}
	name := ir.Name
	if sanitizeTag {
		name = SanitizeIniNodeName(ir.Name, true)
	} else if name == "" {
		name = "Untitled"
	}
	protocol := strings.ToLower(ir.Protocol)
	server := ir.Server
	port := strconv.Itoa(ir.Port)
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
	skipCert := tls.SkipCertVerify != nil && *tls.SkipCertVerify

	formatExtras := func(extras []string) string {
		if len(extras) == 0 {
			return ""
		}
		return ", " + strings.Join(extras, ", ")
	}

	switch protocol {
	case "ss":
		var extras []string
		plugin := ppString(pp, "plugin")
		opts, _ := pp["pluginOpts"].(map[string]any)
		optsMode := ""
		if opts != nil && opts["mode"] != nil {
			optsMode = fmt.Sprintf("%v", opts["mode"])
		}
		if plugin == "obfs-local" || ppString(pp, "obfs") != "" {
			ob := ppString(pp, "obfs")
			if ob == "" {
				ob = optsMode
			}
			extras = append(extras, "obfs="+ob)
			oh := ppString(pp, "obfsHost")
			if oh == "" && opts != nil && opts["host"] != nil {
				oh = fmt.Sprintf("%v", opts["host"])
			}
			if oh != "" {
				extras = append(extras, "obfs-host="+oh)
			}
		} else if plugin == "v2ray-plugin" || optsMode == "websocket" {
			if opts != nil && (opts["tls"] == true || optsMode == "websocket-tls") {
				extras = append(extras, "obfs=wss")
			} else {
				extras = append(extras, "obfs=ws")
			}
			if opts != nil && opts["path"] != nil && fmt.Sprintf("%v", opts["path"]) != "" {
				extras = append(extras, "obfs-uri="+fmt.Sprintf("%v", opts["path"]))
			}
			if opts != nil && opts["host"] != nil && fmt.Sprintf("%v", opts["host"]) != "" {
				extras = append(extras, "obfs-host="+fmt.Sprintf("%v", opts["host"]))
			}
		}
		if ir.UDP != nil && *ir.UDP {
			extras = append(extras, "udp-relay=true")
		}
		if includeFastOpen && ir.TFO != nil && *ir.TFO {
			extras = append(extras, "fast-open=true")
		}
		cipher := auth.Cipher
		if cipher == "" {
			cipher = "aes-128-gcm"
		}
		return fmt.Sprintf("shadowsocks=%s:%s, method=%s, password=%s%s, tag=%s", server, port, cipher, auth.Password, formatExtras(extras), name)

	case "vmess":
		var extras []string
		hasTls := tls.Enabled || (sanitizeTag && tls.SNI != nil && *tls.SNI != "") || (!sanitizeTag && tls.SNI != nil)
		if tr.Type == "ws" {
			if hasTls {
				extras = append(extras, "obfs=wss")
			} else {
				extras = append(extras, "obfs=ws")
			}
			if tr.Path != "" {
				extras = append(extras, "obfs-uri="+tr.Path)
			}
			host := headerHost(tr.Headers)
			if host == "" {
				if h, ok := tr.Host.(string); ok {
					host = h
				}
			}
			if host != "" {
				extras = append(extras, "obfs-host="+host)
			} else if tls.SNI != nil && (!sanitizeTag || *tls.SNI != "") {
				extras = append(extras, "obfs-host="+*tls.SNI)
			}
		} else {
			if hasTls {
				extras = append(extras, "over-tls=true")
			}
			if tls.SNI != nil && (!sanitizeTag || *tls.SNI != "") {
				extras = append(extras, "tls-host="+*tls.SNI)
			}
		}
		if includeFastOpen && ir.TFO != nil && *ir.TFO {
			extras = append(extras, "fast-open=true")
		}
		if skipCert {
			extras = append(extras, "tls-verification=false")
		}
		method := strings.ToLower(strings.TrimSpace(auth.Cipher))
		if method == "" || method == "auto" {
			method = "none"
		}
		return fmt.Sprintf("vmess=%s:%s, method=%s, password=%s%s, tag=%s", server, port, method, auth.UUID, formatExtras(extras), name)

	case "trojan":
		var extras []string
		if tr.Type == "ws" {
			extras = append(extras, "obfs=ws")
			if tr.Path != "" {
				extras = append(extras, "obfs-uri="+tr.Path)
			}
			host := headerHost(tr.Headers)
			if host == "" {
				if h, ok := tr.Host.(string); ok {
					host = h
				}
			}
			if host != "" {
				extras = append(extras, "obfs-host="+host)
			}
		} else {
			extras = append(extras, "over-tls=true")
		}
		if tls.SNI != nil && (!sanitizeTag || *tls.SNI != "") {
			extras = append(extras, "tls-host="+*tls.SNI)
		}
		if includeFastOpen && ppString(pp, "obfs") != "" {
			extras = append(extras, fmt.Sprintf("obfs=%s, obfs-host=%s", ppString(pp, "obfs"), ppString(pp, "obfsHost")))
		}
		if includeFastOpen && ir.TFO != nil && *ir.TFO {
			extras = append(extras, "fast-open=true")
		}
		if skipCert {
			extras = append(extras, "tls-verification=false")
		}
		return fmt.Sprintf("trojan=%s:%s, password=%s%s, tag=%s", server, port, auth.Password, formatExtras(extras), name)

	case "vless":
		extras := []string{"method=none"}
		net := tr.Type
		if net == "" {
			net = "tcp"
		}
		isReality := tls.Security == "reality" || tls.Reality != nil
		hasTls := tls.Enabled || isReality
		switch net {
		case "ws":
			if hasTls {
				extras = append(extras, "obfs=wss")
			} else {
				extras = append(extras, "obfs=ws")
			}
			host := headerHost(tr.Headers)
			if host == "" {
				if h, ok := tr.Host.(string); ok {
					host = h
				}
			}
			if host != "" {
				extras = append(extras, "obfs-host="+host)
			} else if tls.SNI != nil && (!sanitizeTag || *tls.SNI != "") {
				extras = append(extras, "obfs-host="+*tls.SNI)
			}
			if tr.Path != "" {
				extras = append(extras, "obfs-uri="+tr.Path)
			}
		case "grpc":
			if hasTls {
				extras = append(extras, "obfs=over-tls")
			} else {
				extras = append(extras, "obfs=grpc")
			}
			if tls.SNI != nil && (!sanitizeTag || *tls.SNI != "") {
				extras = append(extras, "obfs-host="+*tls.SNI)
			}
			if !hasTls && tr.ServiceName != "" {
				extras = append(extras, "obfs-uri="+tr.ServiceName)
			}
		case "xhttp":
			if hasTls {
				extras = append(extras, "obfs=over-tls")
			} else {
				extras = append(extras, "obfs=http")
			}
			xHost := headerHost(tr.Headers)
			if h, ok := tr.Host.(string); ok && h != "" {
				xHost = h
			}
			if xHost != "" {
				extras = append(extras, "obfs-host="+xHost)
			} else if tls.SNI != nil && (!sanitizeTag || *tls.SNI != "") {
				extras = append(extras, "obfs-host="+*tls.SNI)
			}
			if !hasTls && tr.Path != "" {
				extras = append(extras, "obfs-uri="+tr.Path)
			}
		default:
			if hasTls {
				extras = append(extras, "obfs=over-tls")
				if tls.SNI != nil && (!sanitizeTag || *tls.SNI != "") {
					extras = append(extras, "obfs-host="+*tls.SNI)
				}
			}
		}
		if isReality && tls.Reality != nil {
			if tls.Reality.PublicKey != "" {
				extras = append(extras, "reality-base64-pubkey="+tls.Reality.PublicKey)
			}
			if tls.Reality.ShortID != "" {
				extras = append(extras, "reality-hex-shortid="+tls.Reality.ShortID)
			}
		}
		if auth.Flow != "" {
			extras = append(extras, "vless-flow="+auth.Flow)
		}
		if skipCert {
			extras = append(extras, "tls-verification=false")
		}
		return fmt.Sprintf("vless=%s:%s, password=%s%s, tag=%s", server, port, auth.UUID, formatExtras(extras), name)

	case "http", "https":
		var extras []string
		if protocol == "https" {
			extras = append(extras, "over-tls=true")
		}
		if tls.SNI != nil && (!sanitizeTag || *tls.SNI != "") {
			extras = append(extras, "tls-host="+*tls.SNI)
		}
		if includeFastOpen && skipCert {
			extras = append(extras, "tls-verification=false")
		}
		return fmt.Sprintf("http=%s:%s, username=%s, password=%s%s, tag=%s", server, port, auth.Username, auth.Password, formatExtras(extras), name)

	case "tuic":
		var p []string
		if auth.UUID != "" {
			p = append(p, auth.UUID)
		}
		if auth.Password != "" {
			p = append(p, auth.Password)
		}
		if tls.SNI != nil && (!sanitizeTag || *tls.SNI != "") {
			p = append(p, "sni="+*tls.SNI)
		}
		if cc := ppString(pp, "congestionController"); cc != "" {
			p = append(p, "congestion-controller="+cc)
		}
		if urm := ppString(pp, "udpRelayMode"); urm != "" {
			p = append(p, "udp-relay="+urm)
		}
		if len(tls.ALPN) > 0 {
			p = append(p, "alpn="+strings.Join(tls.ALPN, ","))
		}
		if skipCert {
			p = append(p, "tls-verification=false")
		}
		return fmt.Sprintf("tuic=%s:%s, %s, tag=%s", server, port, strings.Join(p, ", "), name)

	case "anytls":
		extras := []string{"password=" + auth.Password, "over-tls=true"}
		if skipCert {
			extras = append(extras, "tls-verification=false")
		} else {
			extras = append(extras, "tls-verification=true")
		}
		if tls.SNI != nil && (!sanitizeTag || *tls.SNI != "") {
			extras = append(extras, "tls-host="+*tls.SNI)
		}
		if tls.Reality != nil {
			if tls.Reality.PublicKey != "" {
				extras = append(extras, "reality-base64-pubkey="+tls.Reality.PublicKey)
			}
			if tls.Reality.ShortID != "" {
				extras = append(extras, "reality-hex-shortid="+tls.Reality.ShortID)
			}
		}
		tfoStr := "false"
		if ir.TFO != nil && *ir.TFO {
			tfoStr = "true"
		}
		udpStr := "false"
		if ir.UDP != nil && *ir.UDP {
			udpStr = "true"
		}
		extras = append(extras, "fast-open="+tfoStr, "udp-relay="+udpStr)
		return fmt.Sprintf("anytls=%s:%s, %s, tag=%s", server, port, strings.Join(extras, ", "), name)

	default:
		return ""
	}
}

// --- Shadowrocket Exporter ---

var srScalarReplaceRe = regexp.MustCompile(`[,="\\]`)

func srScalar(val any) string {
	if val == nil {
		return ""
	}
	s := fmt.Sprintf("%v", val)
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r", " "), "\n", " ")
	return strings.TrimSpace(srScalarReplaceRe.ReplaceAllString(s, " "))
}

func srPolicyName(val any) string {
	s := srScalar(val)
	if s == "" {
		return "Untitled"
	}
	return s
}

func appendShadowrocketCommonTLS(parts *[]string, ir *core.NodeIR, defaultTls bool) {
	tls := ir.TLS
	hasTls := defaultTls || (tls != nil && tls.Enabled)
	if hasTls {
		*parts = append(*parts, "tls=true")
	}
	if tls != nil {
		if tls.SNI != nil && *tls.SNI != "" {
			*parts = append(*parts, "peer="+srScalar(*tls.SNI))
		}
		if tls.SkipCertVerify != nil && *tls.SkipCertVerify {
			*parts = append(*parts, "allowInsecure=1")
		}
		if len(tls.ALPN) > 0 {
			*parts = append(*parts, "alpn="+srScalar(tls.ALPN[0]))
		}
		if core.IsValidMihomoClientFingerprint(tls.ClientFingerprint) {
			*parts = append(*parts, "fp="+srScalar(tls.ClientFingerprint))
		}
	}
}

// BuildShadowrocketProxyFromIR exports a NodeIR to a Shadowrocket [Proxy] line + optional [WireGuard] block.
func BuildShadowrocketProxyFromIR(ir *core.NodeIR, displayName string) *SurgeProxyExportResult {
	if ir == nil || ir.Server == "" || ir.Port < 1 || ir.Port > 65535 {
		return nil
	}
	if displayName == "" {
		displayName = ir.Name
	}
	name := srPolicyName(displayName)
	protocol := strings.ToLower(ir.Protocol)
	server := srScalar(ir.Server)
	if server == "" {
		return nil
	}
	port := strconv.Itoa(ir.Port)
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

	var parts []string
	switch protocol {
	case "ss":
		if auth.Cipher == "" || auth.Password == "" {
			return nil
		}
		parts = append(parts, "ss", server, port, "method="+srScalar(auth.Cipher), "password="+auth.Password)
		plugin := ppString(pp, "plugin")
		opts, _ := pp["pluginOpts"].(map[string]any)
		optsMode := ""
		if opts != nil && opts["mode"] != nil {
			optsMode = fmt.Sprintf("%v", opts["mode"])
		}
		if plugin == "obfs-local" || optsMode == "http" || optsMode == "tls" || ppString(pp, "obfs") != "" {
			m := optsMode
			if m == "" {
				m = ppString(pp, "obfs")
			}
			if m != "" {
				parts = append(parts, "obfs="+srScalar(m))
			}
			h := ""
			if opts != nil && opts["host"] != nil {
				h = fmt.Sprintf("%v", opts["host"])
			} else {
				h = ppString(pp, "obfsHost")
			}
			if h != "" {
				parts = append(parts, "obfs-host="+srScalar(h))
			}
			u := ""
			if opts != nil && opts["uri"] != nil {
				u = fmt.Sprintf("%v", opts["uri"])
			} else {
				u = ppString(pp, "obfsUri")
			}
			if u != "" {
				parts = append(parts, "obfs-uri="+srScalar(u))
			}
		} else if plugin == "v2ray-plugin" || optsMode == "websocket" {
			parts = append(parts, "obfs=websocket")
			if opts != nil && opts["path"] != nil && fmt.Sprintf("%v", opts["path"]) != "" {
				parts = append(parts, "obfs-uri="+srScalar(opts["path"]))
			}
			if opts != nil && opts["host"] != nil && fmt.Sprintf("%v", opts["host"]) != "" {
				parts = append(parts, "obfs-host="+srScalar(opts["host"]))
			}
			if opts != nil && (opts["tls"] == true || optsMode == "websocket-tls") {
				parts = append(parts, "tls=true")
			}
		}

	case "ssr":
		ssrProto := ppString(pp, "ssrProtocol")
		if ssrProto == "" {
			ssrProto = "origin"
		}
		method := auth.Cipher
		if method == "" {
			method = "aes-256-cfb"
		}
		obfs := ppString(pp, "obfs")
		if obfs == "" {
			obfs = "plain"
		}
		parts = append(parts, "ssr", server, port, "protocol="+srScalar(ssrProto), "method="+srScalar(method), "obfs="+srScalar(obfs), "password="+auth.Password)
		if p := ppString(pp, "protocolParam"); p != "" {
			parts = append(parts, "protocol-param="+srScalar(p))
		}
		if o := ppString(pp, "obfsParam"); o != "" {
			parts = append(parts, "obfs-param="+srScalar(o))
		}

	case "vmess":
		if auth.UUID == "" {
			return nil
		}
		method := auth.Cipher
		if method == "" {
			method = "auto"
		}
		aid := 0
		if auth.AlterID != nil {
			aid = *auth.AlterID
		}
		parts = append(parts, "vmess", server, port, "method="+srScalar(method), "password="+auth.UUID, fmt.Sprintf("alterId=%d", aid))
		appendShadowrocketCommonTLS(&parts, ir, false)
		switch tr.Type {
		case "ws":
			p := tr.Path
			if p == "" {
				p = "/"
			}
			parts = append(parts, "obfs=websocket", "obfs-uri="+srScalar(p))
			host := headerHost(tr.Headers)
			if host == "" {
				if h, ok := tr.Host.(string); ok {
					host = h
				}
			}
			if host != "" {
				parts = append(parts, "obfs-host="+srScalar(host))
			}
		case "grpc":
			parts = append(parts, "obfs=grpc", "obfs-uri="+srScalar(tr.ServiceName))
		}

	case "vless":
		if auth.UUID == "" {
			return nil
		}
		parts = append(parts, "vless", server, port, "password="+auth.UUID)
		appendShadowrocketCommonTLS(&parts, ir, false)
		if auth.Flow == "xtls-rprx-vision" {
			parts = append(parts, "xtls=2")
		}
		if tls.Reality != nil && tls.Reality.PublicKey != "" {
			parts = append(parts, "pbk="+srScalar(tls.Reality.PublicKey))
			if tls.Reality.ShortID != "" {
				parts = append(parts, "sid="+srScalar(tls.Reality.ShortID))
			}
			if tls.Reality.SpiderX != "" {
				parts = append(parts, "spx="+srScalar(tls.Reality.SpiderX))
			}
		}
		switch tr.Type {
		case "ws":
			p := tr.Path
			if p == "" {
				p = "/"
			}
			parts = append(parts, "obfs=websocket", "obfs-uri="+srScalar(p))
			host := headerHost(tr.Headers)
			if host == "" {
				if h, ok := tr.Host.(string); ok {
					host = h
				}
			}
			if host != "" {
				parts = append(parts, "obfs-host="+srScalar(host))
			}
		case "grpc":
			parts = append(parts, "obfs=grpc", "obfs-uri="+srScalar(tr.ServiceName))
		}

	case "trojan":
		if auth.Password == "" {
			return nil
		}
		parts = append(parts, "trojan", server, port, "password="+auth.Password)
		appendShadowrocketCommonTLS(&parts, ir, true)
		switch tr.Type {
		case "ws":
			p := tr.Path
			if p == "" {
				p = "/"
			}
			parts = append(parts, "obfs=websocket", "obfs-uri="+srScalar(p))
			host := headerHost(tr.Headers)
			if host == "" {
				if h, ok := tr.Host.(string); ok {
					host = h
				}
			}
			if host != "" {
				parts = append(parts, "obfs-host="+srScalar(host))
			}
		case "grpc":
			parts = append(parts, "obfs=grpc", "obfs-uri="+srScalar(tr.ServiceName))
		}

	case "hysteria2":
		parts = append(parts, "hysteria2", server, port, "password="+auth.Password)
		appendShadowrocketCommonTLS(&parts, ir, true)
		if strings.ToLower(ppString(pp, "obfs")) == "salamander" && ppString(pp, "obfsPassword") != "" {
			parts = append(parts, "obfs=salamander", "obfs-password="+ppString(pp, "obfsPassword"))
		}
		if ports := ppString(pp, "ports"); ports != "" {
			parts = append(parts, "mport="+srScalar(ports))
		}
		if down := ppString(pp, "down"); down != "" {
			parts = append(parts, "download-bandwidth="+srScalar(down))
		}

	case "tuic":
		parts = append(parts, "tuic", server, port)
		if auth.UUID != "" {
			parts = append(parts, "uuid="+auth.UUID)
			if auth.Password != "" {
				parts = append(parts, "password="+auth.Password)
			}
		} else if auth.Token != "" {
			parts = append(parts, "token="+auth.Token)
		} else if auth.Password != "" {
			parts = append(parts, "password="+auth.Password)
		}
		appendShadowrocketCommonTLS(&parts, ir, true)
		if cc := ppString(pp, "congestionController"); cc != "" {
			parts = append(parts, "congestion-controller="+srScalar(cc))
		}

	case "anytls":
		parts = append(parts, "anytls", server, port, "password="+auth.Password)
		appendShadowrocketCommonTLS(&parts, ir, true)

	case "http", "https", "socks5":
		scheme := protocol
		if protocol == "http" && tls.Enabled {
			scheme = "https"
		} else if protocol == "socks5" && (pp["socksTls"] == true || tls.Enabled) {
			scheme = "socks5-tls"
		}
		parts = append(parts, scheme, server, port)
		if auth.Username != "" || auth.Password != "" {
			parts = append(parts, srScalar(auth.Username), auth.Password)
		}
		if (scheme == "https" || scheme == "socks5-tls") && tls.SkipCertVerify != nil && *tls.SkipCertVerify {
			parts = append(parts, "skip-common-name-verify=true")
		}

	case "wireguard":
		sectionName := GetSurgeWireGuardSectionName(name, false)
		return &SurgeProxyExportResult{
			ProxyLine:        fmt.Sprintf("%s = wireguard, section-name=%s", name, sectionName),
			WireguardSection: BuildIniWireGuardSectionFromIR(ir, name, sectionName, "8.8.8.8, 1.1.1.1", "0.0.0.0/0, ::/0", true, false),
		}

	default:
		return nil
	}

	if ir.TFO != nil {
		if *ir.TFO {
			parts = append(parts, "tfo=1")
		} else {
			parts = append(parts, "tfo=0")
		}
	}
	if protocol != "http" && protocol != "https" && protocol != "socks5" && ir.UDP != nil {
		if *ir.UDP {
			parts = append(parts, "udp=1")
		} else {
			parts = append(parts, "udp=0")
		}
	}
	return &SurgeProxyExportResult{ProxyLine: name + " = " + strings.Join(parts, ", ")}
}

// --- Egern Exporter ---

func egernS(val any) string {
	if val == nil {
		return ""
	}
	s := fmt.Sprintf("%v", val)
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r", ""), "\n", "")
	return strings.TrimSpace(s)
}

func mapEgernTransportFromIR(ir *core.NodeIR) *OrderedMap {
	tr := ir.Transport
	if tr == nil {
		tr = &core.NodeIRTransport{Type: "tcp"}
	}
	network := strings.ToLower(tr.Type)
	if network == "" {
		network = "tcp"
	}
	tlsSpec := ir.TLS
	reality := (*core.NodeIRReality)(nil)
	var baseTls *OrderedMap
	if tlsSpec != nil {
		reality = tlsSpec.Reality
		if tlsSpec.Enabled || reality != nil {
			sni := ir.Server
			if tlsSpec.SNI != nil {
				sni = *tlsSpec.SNI
			}
			baseTls = NewOrderedMap(
				OrderedKV{"skip_tls_verify", tlsSpec.SkipCertVerify != nil && *tlsSpec.SkipCertVerify},
				OrderedKV{"sni", egernS(sni)},
			)
		}
	}

	transport := NewOrderedMap()
	switch network {
	case "ws":
		path := tr.Path
		if path == "" {
			path = "/"
		}
		hdrs := tr.Headers
		if hdrs == nil {
			hdrs = map[string]any{}
		}
		if baseTls != nil {
			sniV, _ := baseTls.Get("sni")
			skipV, _ := baseTls.Get("skip_tls_verify")
			transport.Set("wss", NewOrderedMap(
				OrderedKV{"path", egernS(path)},
				OrderedKV{"headers", hdrs},
				OrderedKV{"skip_tls_verify", skipV},
				OrderedKV{"sni", sniV},
			))
		} else {
			transport.Set("ws", NewOrderedMap(
				OrderedKV{"path", egernS(path)},
				OrderedKV{"headers", hdrs},
			))
		}
	case "grpc":
		sn := tr.ServiceName
		if sn == "" {
			sn = "grpc"
		}
		transport.Set("grpc", NewOrderedMap(OrderedKV{"service_name", egernS(sn)}))
		if baseTls != nil {
			transport.Set("tls", baseTls)
		}
	case "h2":
		path := tr.Path
		if path == "" {
			path = "/"
		}
		var hosts []string
		if arr, ok := tr.Host.([]string); ok {
			for _, h := range arr {
				hosts = append(hosts, egernS(h))
			}
		} else if s, ok := tr.Host.(string); ok && s != "" {
			hosts = []string{egernS(s)}
		} else {
			hosts = []string{egernS(ir.Server)}
		}
		transport.Set("h2", NewOrderedMap(OrderedKV{"path", egernS(path)}, OrderedKV{"host", hosts}))
		if baseTls != nil {
			transport.Set("tls", baseTls)
		}
	default:
		if baseTls != nil {
			transport.Set("tls", baseTls)
		}
	}

	if tlsAny, ok := transport.Get("tls"); ok {
		if tlsOM, ok := tlsAny.(*OrderedMap); ok && reality != nil {
			tlsOM.Set("reality", NewOrderedMap(
				OrderedKV{"public_key", egernS(reality.PublicKey)},
				OrderedKV{"short_id", egernS(reality.ShortID)},
			))
		}
	}
	if len(transport.Entries) == 0 {
		return nil
	}
	return transport
}

// BuildEgernProxyFromIR exports a NodeIR to an Egern single-key proxy OrderedMap (e.g. {"vless": {...}}).
func BuildEgernProxyFromIR(ir *core.NodeIR) *OrderedMap {
	if ir == nil || ir.Server == "" || ir.Port < 1 {
		return nil
	}
	protocol := strings.ToLower(egernS(ir.Protocol))
	name := egernS(ir.Name)
	server := egernS(ir.Server)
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
	password := egernS(auth.Password)
	uuid := egernS(auth.UUID)

	switch protocol {
	case "trojan":
		obj := NewOrderedMap(
			OrderedKV{"name", name},
			OrderedKV{"server", server},
			OrderedKV{"port", ir.Port},
			OrderedKV{"password", password},
			OrderedKV{"skip_tls_verify", tls.SkipCertVerify != nil && *tls.SkipCertVerify},
		)
		sni := server
		if tls.SNI != nil {
			sni = egernS(*tls.SNI)
		}
		if sni != "" {
			obj.Set("sni", sni)
		}
		if tr.Type == "ws" {
			p := tr.Path
			if p == "" {
				p = "/"
			}
			ws := NewOrderedMap(OrderedKV{"enabled", true}, OrderedKV{"path", egernS(p)})
			host := egernS(headerHost(tr.Headers))
			if host == "" {
				if h, ok := tr.Host.(string); ok {
					host = egernS(h)
				}
			}
			if host != "" {
				ws.Set("host", host)
			}
			obj.Set("websocket", ws)
		} else if t := mapEgernTransportFromIR(ir); t != nil {
			obj.Set("transport", t)
		}
		return NewOrderedMap(OrderedKV{"trojan", obj})

	case "vless":
		obj := NewOrderedMap(
			OrderedKV{"name", name},
			OrderedKV{"server", server},
			OrderedKV{"port", ir.Port},
			OrderedKV{"user_id", uuid},
		)
		if auth.Flow != "" {
			if strings.Contains(auth.Flow, "vision") {
				obj.Set("flow", "xtls-rprx-vision")
			} else {
				obj.Set("flow", egernS(auth.Flow))
			}
		}
		if t := mapEgernTransportFromIR(ir); t != nil {
			obj.Set("transport", t)
		}
		return NewOrderedMap(OrderedKV{"vless", obj})

	case "vmess":
		sec := egernS(auth.Cipher)
		if sec == "" {
			sec = "auto"
		}
		obj := NewOrderedMap(
			OrderedKV{"name", name},
			OrderedKV{"server", server},
			OrderedKV{"port", ir.Port},
			OrderedKV{"user_id", uuid},
			OrderedKV{"security", sec},
		)
		if t := mapEgernTransportFromIR(ir); t != nil {
			obj.Set("transport", t)
		}
		return NewOrderedMap(OrderedKV{"vmess", obj})

	case "ss":
		obj := NewOrderedMap(
			OrderedKV{"name", name},
			OrderedKV{"server", server},
			OrderedKV{"port", ir.Port},
			OrderedKV{"method", egernS(auth.Cipher)},
			OrderedKV{"password", password},
		)
		plugin := ppString(pp, "plugin")
		opts, _ := pp["pluginOpts"].(map[string]any)
		optsMode := ""
		if opts != nil && opts["mode"] != nil {
			optsMode = fmt.Sprintf("%v", opts["mode"])
		}
		if plugin == "obfs" {
			m := optsMode
			if m == "" {
				m = "http"
			}
			h := server
			if opts != nil && opts["host"] != nil {
				h = egernS(opts["host"])
			}
			obj.Set("obfs", egernS(m))
			obj.Set("obfs_host", h)
		} else if plugin == "v2ray-plugin" || optsMode == "websocket" {
			isTls := opts != nil && (opts["tls"] == true || optsMode == "websocket-tls")
			p := "/"
			if opts != nil && opts["path"] != nil && fmt.Sprintf("%v", opts["path"]) != "" {
				p = egernS(opts["path"])
			}
			hdrs := NewOrderedMap()
			optHost := ""
			if opts != nil && opts["host"] != nil && fmt.Sprintf("%v", opts["host"]) != "" {
				optHost = egernS(opts["host"])
				hdrs.Set("Host", optHost)
			}
			if isTls {
				sni := server
				if tls.SNI != nil {
					sni = egernS(*tls.SNI)
				} else if optHost != "" {
					sni = optHost
				}
				obj.Set("transport", NewOrderedMap(OrderedKV{"wss", NewOrderedMap(
					OrderedKV{"path", p},
					OrderedKV{"headers", hdrs},
					OrderedKV{"sni", sni},
					OrderedKV{"skip_tls_verify", tls.SkipCertVerify != nil && *tls.SkipCertVerify},
				)}))
			} else {
				obj.Set("transport", NewOrderedMap(OrderedKV{"ws", NewOrderedMap(
					OrderedKV{"path", p},
					OrderedKV{"headers", hdrs},
				)}))
			}
		}
		return NewOrderedMap(OrderedKV{"shadowsocks", obj})

	case "hysteria2":
		obj := NewOrderedMap(
			OrderedKV{"name", name},
			OrderedKV{"server", server},
			OrderedKV{"port", ir.Port},
			OrderedKV{"auth", password},
			OrderedKV{"skip_tls_verify", tls.SkipCertVerify != nil && *tls.SkipCertVerify},
		)
		sni := server
		if tls.SNI != nil {
			sni = egernS(*tls.SNI)
		}
		if sni != "" {
			obj.Set("sni", sni)
		}
		if strings.ToLower(ppString(pp, "obfs")) == "salamander" && ppString(pp, "obfsPassword") != "" {
			obj.Set("obfs", "salamander")
			obj.Set("obfs_password", egernS(ppString(pp, "obfsPassword")))
		}
		if upVal, err := strconv.Atoi(ppString(pp, "up")); err == nil && upVal > 0 {
			obj.Set("up", upVal)
		}
		if downVal, err := strconv.Atoi(ppString(pp, "down")); err == nil && downVal > 0 {
			obj.Set("down", downVal)
		}
		return NewOrderedMap(OrderedKV{"hysteria2", obj})

	case "tuic":
		cc := egernS(ppString(pp, "congestionController"))
		if cc == "" {
			cc = "bbr"
		}
		obj := NewOrderedMap(
			OrderedKV{"name", name},
			OrderedKV{"server", server},
			OrderedKV{"port", ir.Port},
			OrderedKV{"uuid", uuid},
			OrderedKV{"password", password},
			OrderedKV{"version", 5},
			OrderedKV{"congestion_control", cc},
			OrderedKV{"skip_tls_verify", tls.SkipCertVerify != nil && *tls.SkipCertVerify},
		)
		sni := server
		if tls.SNI != nil {
			sni = egernS(*tls.SNI)
		}
		if sni != "" {
			obj.Set("sni", sni)
		}
		if len(tls.ALPN) > 0 {
			obj.Set("alpn", append([]string(nil), tls.ALPN...))
		}
		if urm := ppString(pp, "udpRelayMode"); urm != "" {
			obj.Set("udp_relay_mode", egernS(urm))
		}
		return NewOrderedMap(OrderedKV{"tuic", obj})

	case "anytls":
		obj := NewOrderedMap(
			OrderedKV{"name", name},
			OrderedKV{"server", server},
			OrderedKV{"port", ir.Port},
			OrderedKV{"password", password},
			OrderedKV{"udp_relay", ir.UDP != nil && *ir.UDP},
		)
		sni := server
		if tls.SNI != nil {
			sni = egernS(*tls.SNI)
		}
		if sni != "" {
			obj.Set("sni", sni)
		}
		return NewOrderedMap(OrderedKV{"anytls", obj})

	case "wireguard":
		addrs := core.ResolveNodeIRWireguardAddresses(pp)
		ipv4, ipv6 := core.ExtractWireguardBareIPPair(addrs)
		obj := NewOrderedMap(
			OrderedKV{"name", name},
			OrderedKV{"server", server},
			OrderedKV{"port", ir.Port},
			OrderedKV{"private_key", egernS(auth.PrivateKey)},
			OrderedKV{"public_key", egernS(auth.PublicKey)},
		)
		if ipv4 != "" {
			obj.Set("ip", ipv4)
		}
		if ipv6 != "" {
			obj.Set("ipv6", ipv6)
		}
		if auth.PresharedKey != "" {
			obj.Set("preshared_key", egernS(auth.PresharedKey))
		}
		if pp != nil && pp["mtu"] != nil {
			if mtu, err := strconv.Atoi(fmt.Sprintf("%v", pp["mtu"])); err == nil {
				obj.Set("mtu", mtu)
			}
		}
		return NewOrderedMap(OrderedKV{"wireguard", obj})

	default:
		obj := NewOrderedMap(
			OrderedKV{"name", name},
			OrderedKV{"server", server},
			OrderedKV{"port", ir.Port},
		)
		if ir.TFO != nil && *ir.TFO {
			obj.Set("tcp_fast_open", true)
		}
		return NewOrderedMap(OrderedKV{protocol, obj})
	}
}
