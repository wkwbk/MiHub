package core

import (
	"fmt"
	"strconv"
	"strings"
)

func appendRealityQueryParams(params []string, reality *NodeIRReality) []string {
	if reality == nil {
		return params
	}
	params = append(params, "security=reality")
	if reality.PublicKey != "" {
		params = append(params, "pbk="+JSEncodeURIComponent(reality.PublicKey))
	}
	if reality.ShortID != "" {
		params = append(params, "sid="+JSEncodeURIComponent(reality.ShortID))
	}
	if reality.SpiderX != "" {
		params = append(params, "spx="+JSEncodeURIComponent(reality.SpiderX))
	}
	if reality.SupportX25519mlkem768 != nil {
		if *reality.SupportX25519mlkem768 {
			params = append(params, "support-x25519mlkem768=true")
		} else {
			params = append(params, "support-x25519mlkem768=false")
		}
	}
	return params
}

func formatEchQueryValue(ir *NodeIR) string {
	if ir == nil || ir.TLS == nil || ir.TLS.ECH == nil {
		return ""
	}
	ech := ir.TLS.ECH
	if ech.QueryServerName != "" {
		return ech.QueryServerName
	}
	if ech.Config != "" {
		return ech.Config
	}
	if ech.Enabled != nil && *ech.Enabled {
		return "1"
	}
	return ""
}

func appendHysteria2RealmParams(params []string, realmOpts any) []string {
	opts, ok := realmOpts.(map[string]any)
	if !ok || opts == nil {
		return params
	}
	if v := anyToString(opts["realm-id"]); v != "" {
		params = append(params, "realm-id="+JSEncodeURIComponent(v))
	}
	if v := anyToString(opts["token"]); v != "" {
		params = append(params, "realm-token="+JSEncodeURIComponent(v))
	}
	if v := anyToString(opts["server-url"]); v != "" {
		params = append(params, "realm-server="+JSEncodeURIComponent(v))
	}
	if stuns := readStringList(opts["stun-servers"]); len(stuns) > 0 {
		params = append(params, "stun-servers="+JSEncodeURIComponent(strings.Join(stuns, ",")))
	}
	return params
}

func getHeaderHost(headers map[string]any) string {
	for k, v := range headers {
		if strings.EqualFold(k, "host") {
			switch tv := v.(type) {
			case string:
				return tv
			case []string:
				if len(tv) > 0 {
					return tv[0]
				}
			case []any:
				if len(tv) > 0 {
					return anyToString(tv[0])
				}
			}
		}
	}
	return ""
}

func realityToUpstreamMap(r *NodeIRReality) map[string]any {
	if r == nil {
		return nil
	}
	out := make(map[string]any)
	if r.PublicKey != "" {
		out["public-key"] = r.PublicKey
	}
	if r.ShortID != "" {
		out["short-id"] = r.ShortID
	}
	if r.SpiderX != "" {
		out["spider-x"] = r.SpiderX
	}
	if r.SupportX25519mlkem768 != nil {
		out["support-x25519mlkem768"] = *r.SupportX25519mlkem768
	}
	if r.Mldsa65Verify != "" {
		out["mldsa65-verify"] = r.Mldsa65Verify
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// SerializeNodeIRToURL serializes NodeIR directly into a canonical share URI.
func SerializeNodeIRToURL(ir *NodeIR) string {
	if ir == nil {
		return ""
	}
	protocol := strings.ToLower(ir.Protocol)
	name := ir.Name
	if name == "" {
		name = "Untitled"
	}
	server := strings.TrimSpace(ir.Server)
	port := ir.Port
	if protocol == "" || server == "" || port == 0 {
		return ""
	}
	uriServer := FormatURIServer(server)
	auth := ir.Auth
	if auth == nil {
		auth = &NodeIRAuth{}
	}
	tr := ir.Transport
	if tr == nil {
		tr = &NodeIRTransport{Type: "tcp"}
	}
	tls := ir.TLS
	if tls == nil {
		tls = &NodeIRTls{Enabled: false, Security: "none"}
	}
	pp := ir.ProtocolParams
	if pp == nil {
		pp = map[string]any{}
	}

	switch protocol {
	case "mierus":
		qp := &QueryParams{}
		if auth.Username != "" {
			qp.Set("username", auth.Username)
		}
		if auth.Password != "" {
			qp.Set("password", auth.Password)
		}
		if pp["transport"] != nil {
			qp.Set("transport", anyToString(pp["transport"]))
		}
		if ir.UDP != nil {
			qp.Set("udp", strconv.FormatBool(*ir.UDP))
		}
		if pp["multiplexing"] != nil {
			qp.Set("multiplexing", anyToString(pp["multiplexing"]))
		}
		if pp["handshakeMode"] != nil {
			qp.Set("handshake-mode", anyToString(pp["handshakeMode"]))
		}
		if pp["mtu"] != nil {
			qp.Set("mtu", anyToString(pp["mtu"]))
		}
		if pp["profile"] != nil {
			qp.Set("profile", anyToString(pp["profile"]))
		}
		return fmt.Sprintf("mierus://%s:%d?%s#%s", uriServer, port, qp.String(), JSEncodeURIComponent(name))

	case "http", "https":
		useTLS := protocol == "https" || tls.Enabled
		scheme := "http"
		if useTLS {
			scheme = "https"
		}
		ui := ""
		if auth.Username != "" {
			ui = JSEncodeURIComponent(auth.Username)
			if auth.Password != "" {
				ui += ":" + JSEncodeURIComponent(auth.Password)
			}
			ui += "@"
		}
		qp := &QueryParams{}
		if useTLS {
			if tls.SNI != nil && *tls.SNI != "" {
				qp.Set("sni", *tls.SNI)
			}
			if tls.SkipCertVerify != nil {
				if *tls.SkipCertVerify {
					qp.Set("allowInsecure", "1")
				} else {
					qp.Set("allowInsecure", "0")
				}
			}
			fp := tls.ClientFingerprint
			if fp == "" {
				fp = tls.Fingerprint
			}
			if fp != "" {
				qp.Set("fp", fp)
			}
			if len(tls.ALPN) > 0 {
				qp.Set("alpn", strings.Join(tls.ALPN, ","))
			}
		}
		qs := qp.String()
		if qs != "" {
			qs = "?" + qs
		}
		return fmt.Sprintf("%s://%s%s:%d%s#%s", scheme, ui, uriServer, port, qs, JSEncodeURIComponent(name))

	case "socks5":
		ui := ""
		if auth.Username != "" && auth.Password != "" {
			ui = JSEncodeURIComponent(auth.Username) + ":" + JSEncodeURIComponent(auth.Password) + "@"
		}
		socksTLS, _ := pp["socksTls"].(bool)
		useTLS := socksTLS || tls.Enabled
		if !useTLS {
			return fmt.Sprintf("socks5://%s%s:%d#%s", ui, uriServer, port, JSEncodeURIComponent(name))
		}
		qp := &QueryParams{}
		qp.Set("tls", "1")
		if tls.SNI != nil && *tls.SNI != "" {
			qp.Set("sni", *tls.SNI)
		}
		if tls.SkipCertVerify != nil && *tls.SkipCertVerify {
			qp.Set("allowInsecure", "1")
		}
		return fmt.Sprintf("socks5://%s%s:%d?%s#%s", ui, uriServer, port, qp.String(), JSEncodeURIComponent(name))

	case "ss":
		ui := UTF8ToBase64(auth.Cipher + ":" + auth.Password)
		u := fmt.Sprintf("ss://%s@%s:%d", ui, uriServer, port)
		if plugin, ok := pp["plugin"].(string); ok && plugin != "" {
			params := []string{"plugin=" + JSEncodeURIComponent(plugin)}
			if po, ok := pp["pluginOpts"].(map[string]any); ok && po != nil {
				if po["enabled"] != nil {
					params = append(params, "enabled="+anyToString(po["enabled"]))
				}
				if po["padding"] != nil {
					params = append(params, "padding="+anyToString(po["padding"]))
				}
				if mode := anyToString(po["mode"]); mode != "" {
					params = append(params, "obfs="+JSEncodeURIComponent(mode))
				}
				if host := anyToString(po["host"]); host != "" {
					params = append(params, "obfs-host="+JSEncodeURIComponent(host))
				}
			}
			u += "?" + strings.Join(params, "&")
		}
		return u + "#" + JSEncodeURIComponent(name)

	case "ssr":
		pwd := UTF8ToBase64URL(auth.Password)
		ssrProto := anyToString(pp["ssrProtocol"])
		if ssrProto == "" {
			ssrProto = "origin"
		}
		obfs := anyToString(pp["obfs"])
		if obfs == "" {
			obfs = "plain"
		}
		cipher := auth.Cipher
		if cipher == "" {
			cipher = "none"
		}
		params := "obfs=" + obfs +
			"&obfsparam=" + UTF8ToBase64URL(anyToString(pp["obfsParam"])) +
			"&protocol=" + ssrProto +
			"&protoparam=" + UTF8ToBase64URL(anyToString(pp["protocolParam"])) +
			"&remarks=" + UTF8ToBase64URL(name)
		ssrBody := fmt.Sprintf("%s:%d:%s:%s:%s:%s/?%s", server, port, ssrProto, cipher, obfs, pwd, params)
		return "ssr://" + UTF8ToBase64URL(ssrBody)

	case "vmess":
		net := tr.Type
		if net == "" {
			net = "tcp"
		}
		aid := 0
		if auth.AlterID != nil {
			aid = *auth.AlterID
		}
		vmessHost := ""
		vmessPath := ""
		vmessType := "none"
		switch net {
		case "ws":
			if tr.Path != "" {
				vmessPath = tr.Path
			}
			if hh := getHeaderHost(tr.Headers); hh != "" {
				vmessHost = hh
			} else if hs, ok := tr.Host.(string); ok {
				vmessHost = hs
			}
		case "grpc":
			if tr.ServiceName != "" {
				vmessPath = tr.ServiceName
			}
		case "h2", "http":
			if tr.Path != "" {
				vmessPath = tr.Path
			}
			if list := readStringList(tr.Host); len(list) > 0 {
				vmessHost = strings.Join(list, ",")
			} else if hs, ok := tr.Host.(string); ok {
				vmessHost = hs
			}
		case "quic":
			if tr.HeaderType != "" {
				vmessType = tr.HeaderType
			}
			if tr.QuicSecurity != "" {
				vmessHost = tr.QuicSecurity
			}
			if tr.QuicKey != "" {
				vmessPath = tr.QuicKey
			}
		}
		tlsVal := ""
		if tls.Enabled {
			tlsVal = "tls"
		}
		sniVal := ""
		if tls.SNI != nil {
			sniVal = *tls.SNI
		}
		obj := &OrderedObject{}
		obj.Set("v", "2")
		obj.Set("ps", name)
		obj.Set("add", server)
		obj.Set("port", strconv.Itoa(port))
		obj.Set("id", auth.UUID)
		obj.Set("aid", aid)
		obj.Set("net", net)
		obj.Set("type", vmessType)
		obj.Set("host", vmessHost)
		obj.Set("path", vmessPath)
		obj.Set("tls", tlsVal)
		obj.Set("sni", sniVal)
		obj.Set("fp", tls.ClientFingerprint)
		if len(tls.ALPN) > 0 {
			obj.Set("alpn", strings.Join(tls.ALPN, ","))
		}
		if echVal := formatEchQueryValue(ir); echVal != "" {
			obj.Set("ech", echVal)
		}
		js, err := MarshalOrderedJSON(obj)
		if err != nil {
			return ""
		}
		return "vmess://" + UTF8ToBase64(js)

	case "trojan":
		var params []string
		net := tr.Type
		if net == "" {
			net = "tcp"
		}
		if net != "tcp" {
			params = append(params, "type="+JSEncodeURIComponent(net))
		}
		if net == "ws" {
			if tr.Path != "" {
				params = append(params, "path="+JSEncodeURIComponent(tr.Path))
			}
			wsHost := getHeaderHost(tr.Headers)
			if wsHost == "" {
				wsHost, _ = tr.Host.(string)
			}
			if wsHost != "" {
				params = append(params, "host="+JSEncodeURIComponent(wsHost))
			}
		} else if net == "grpc" {
			if tr.ServiceName != "" {
				params = append(params, "serviceName="+JSEncodeURIComponent(tr.ServiceName))
			}
			if tr.Mode != "" {
				params = append(params, "mode="+JSEncodeURIComponent(tr.Mode))
			}
		}
		if tls.SNI != nil {
			params = append(params, "sni="+JSEncodeURIComponent(*tls.SNI))
		}
		if tls.ClientFingerprint != "" {
			params = append(params, "fp="+JSEncodeURIComponent(tls.ClientFingerprint))
		}
		if len(tls.ALPN) > 0 {
			params = append(params, "alpn="+JSEncodeURIComponent(strings.Join(tls.ALPN, ",")))
		}
		if ir.DialerProxy != "" {
			params = append(params, "dp="+JSEncodeURIComponent(ir.DialerProxy))
		}
		if tls.SkipCertVerify != nil && *tls.SkipCertVerify {
			params = append(params, "allowInsecure=1")
		}
		params = appendRealityQueryParams(params, tls.Reality)
		if ech := formatEchQueryValue(ir); ech != "" {
			params = append(params, "ech="+JSEncodeURIComponent(ech))
		}
		qs := ""
		if len(params) > 0 {
			qs = "?" + strings.Join(params, "&")
		}
		return fmt.Sprintf("trojan://%s@%s:%d%s#%s", JSEncodeURIComponent(auth.Password), uriServer, port, qs, JSEncodeURIComponent(name))

	case "vless":
		if auth.UUID == "" {
			return ""
		}
		enc := strings.TrimSpace(auth.Encryption)
		encParam := "encryption=none"
		if enc != "" && !strings.EqualFold(enc, "none") {
			encParam = "encryption=" + JSEncodeURIComponent(enc)
		}
		params := []string{encParam}
		net := tr.Type
		if net != "" && net != "tcp" {
			params = append(params, "type="+net)
		}
		switch net {
		case "ws":
			if tr.Path != "" {
				params = append(params, "path="+JSEncodeURIComponent(tr.Path))
			}
			wsHost := getHeaderHost(tr.Headers)
			if wsHost == "" {
				wsHost, _ = tr.Host.(string)
			}
			if wsHost != "" {
				params = append(params, "host="+JSEncodeURIComponent(wsHost))
			}
		case "grpc":
			if tr.ServiceName != "" {
				params = append(params, "serviceName="+JSEncodeURIComponent(tr.ServiceName))
			}
			if tr.Mode != "" {
				params = append(params, "mode="+JSEncodeURIComponent(tr.Mode))
			}
			if tr.Authority != "" {
				params = append(params, "authority="+JSEncodeURIComponent(tr.Authority))
			}
		case "httpupgrade":
			if tr.Path != "" {
				params = append(params, "path="+JSEncodeURIComponent(tr.Path))
			}
			if hs, ok := tr.Host.(string); ok && hs != "" {
				params = append(params, "host="+JSEncodeURIComponent(hs))
			}
		case "xhttp":
			xhttpOpts := make(map[string]any)
			for k, v := range tr.XhttpOpts {
				xhttpOpts[k] = v
			}
			if tr.Path != "" && xhttpOpts["path"] == nil {
				xhttpOpts["path"] = tr.Path
			}
			if tr.Host != nil && xhttpOpts["host"] == nil {
				xhttpOpts["host"] = tr.Host
			}
			if tr.Mode != "" && xhttpOpts["mode"] == nil {
				xhttpOpts["mode"] = tr.Mode
			}
			if tr.Headers != nil && xhttpOpts["headers"] == nil {
				cp := make(map[string]any, len(tr.Headers))
				for k, v := range tr.Headers {
					cp[k] = v
				}
				xhttpOpts["headers"] = cp
			}
			if p, ok := xhttpOpts["path"].(string); ok && p != "" {
				params = append(params, "path="+JSEncodeURIComponent(p))
			}
			headerHost := ""
			if hdrs, ok := xhttpOpts["headers"].(map[string]any); ok {
				headerHost = getHeaderHost(hdrs)
			}
			xhttpHost, _ := xhttpOpts["host"].(string)
			if xhttpHost == "" {
				xhttpHost = headerHost
			}
			if xhttpHost != "" {
				params = append(params, "host="+JSEncodeURIComponent(xhttpHost))
			}
			if mode, ok := xhttpOpts["mode"].(string); ok && mode != "" {
				params = append(params, "mode="+JSEncodeURIComponent(mode))
			}
			upstream := map[string]any{
				"server":            ir.Server,
				"port":              ir.Port,
				"tls":               tls.Enabled,
				"clientFingerprint": tls.ClientFingerprint,
				"skipCertVerify":    tls.SkipCertVerify != nil && *tls.SkipCertVerify,
			}
			if tls.SNI != nil {
				upstream["servername"] = *tls.SNI
			}
			if tls.ALPN != nil {
				upstream["alpn"] = tls.ALPN
			}
			if ro := realityToUpstreamMap(tls.Reality); ro != nil {
				upstream["realityOpts"] = ro
			}
			if extraObj := SerializeXhttpExtra(xhttpOpts, upstream); extraObj != nil {
				if extraJSON, err := MarshalOrderedJSON(extraObj); err == nil {
					params = append(params, "extra="+JSEncodeURIComponent(extraJSON))
				}
			}
		case "xdrive":
			if tr.XdriveOpts != nil {
				if svc, ok := tr.XdriveOpts["service"].(string); ok && svc != "" {
					params = append(params, "service="+JSEncodeURIComponent(svc))
				}
				if p, ok := tr.XdriveOpts["path"].(string); ok && p != "" {
					params = append(params, "path="+JSEncodeURIComponent(p))
				} else if tr.Path != "" {
					params = append(params, "path="+JSEncodeURIComponent(tr.Path))
				}
				if sec, ok := tr.XdriveOpts["secrets"].(string); ok && sec != "" {
					params = append(params, "secrets="+JSEncodeURIComponent(sec))
				}
				if extra, ok := tr.XdriveOpts["extra"].(string); ok && extra != "" {
					params = append(params, "extra="+JSEncodeURIComponent(extra))
				}
			} else if tr.Path != "" {
				params = append(params, "path="+JSEncodeURIComponent(tr.Path))
			}
		}

		if tls.Reality != nil {
			params = appendRealityQueryParams(params, tls.Reality)
		} else if tls.Enabled {
			params = append(params, "security=tls")
		}
		if auth.Flow != "" {
			params = append(params, "flow="+auth.Flow)
		}
		if tls.SNI != nil {
			params = append(params, "sni="+JSEncodeURIComponent(*tls.SNI))
		}
		if tls.ClientFingerprint != "" {
			params = append(params, "fp="+JSEncodeURIComponent(tls.ClientFingerprint))
		}
		if tls.SkipCertVerify != nil && *tls.SkipCertVerify {
			params = append(params, "allowInsecure=1")
		}
		if len(tls.ALPN) > 0 {
			params = append(params, "alpn="+JSEncodeURIComponent(strings.Join(tls.ALPN, ",")))
		}
		if ir.DialerProxy != "" {
			params = append(params, "dp="+JSEncodeURIComponent(ir.DialerProxy))
		}
		if ech := formatEchQueryValue(ir); ech != "" {
			params = append(params, "ech="+JSEncodeURIComponent(ech))
		}
		return fmt.Sprintf("vless://%s@%s:%d?%s#%s", auth.UUID, uriServer, port, strings.Join(params, "&"), JSEncodeURIComponent(name))

	case "hysteria2":
		var params []string
		if obfs := anyToString(pp["obfs"]); obfs != "" {
			params = append(params, "obfs="+JSEncodeURIComponent(obfs))
		}
		if op := anyToString(pp["obfsPassword"]); op != "" {
			params = append(params, "obfs-password="+JSEncodeURIComponent(op))
		}
		if tls.SNI != nil {
			params = append(params, "sni="+JSEncodeURIComponent(*tls.SNI))
		}
		if tls.SkipCertVerify != nil && *tls.SkipCertVerify {
			params = append(params, "insecure=1")
		}
		if tls.Fingerprint != "" {
			params = append(params, "pinSHA256="+JSEncodeURIComponent(tls.Fingerprint))
		}
		if pp["ports"] != nil {
			params = append(params, "ports="+JSEncodeURIComponent(anyToString(pp["ports"])))
		}
		if pp["hopInterval"] != nil {
			params = append(params, "hop-interval="+JSEncodeURIComponent(anyToString(pp["hopInterval"])))
		}
		if pp["up"] != nil {
			params = append(params, "up="+JSEncodeURIComponent(anyToString(pp["up"])))
		}
		if pp["down"] != nil {
			params = append(params, "down="+JSEncodeURIComponent(anyToString(pp["down"])))
		}
		if pp["fastOpen"] != nil {
			if b, ok := pp["fastOpen"].(bool); ok && b {
				params = append(params, "fast_open=1")
			} else {
				params = append(params, "fast_open=0")
			}
		}
		if ir.DialerProxy != "" {
			params = append(params, "dp="+JSEncodeURIComponent(ir.DialerProxy))
		}
		params = appendHysteria2RealmParams(params, pp["realmOpts"])
		qs := ""
		if len(params) > 0 {
			qs = "?" + strings.Join(params, "&")
		}
		return fmt.Sprintf("hysteria2://%s@%s:%d%s#%s", JSEncodeURIComponent(auth.Password), uriServer, port, qs, JSEncodeURIComponent(name))

	case "hysteria":
		var params []string
		if pp["hyProtocol"] == "udp" || tr.Type == "udp" {
			params = append(params, "protocol=udp")
		}
		if tls.SNI != nil {
			params = append(params, "sni="+JSEncodeURIComponent(*tls.SNI))
		}
		if tls.SkipCertVerify != nil && *tls.SkipCertVerify {
			params = append(params, "insecure=1")
		}
		if pp["up"] != nil {
			params = append(params, "up="+anyToString(pp["up"]))
		}
		if pp["down"] != nil {
			params = append(params, "down="+anyToString(pp["down"]))
		}
		qs := ""
		if len(params) > 0 {
			qs = "?" + strings.Join(params, "&")
		}
		return fmt.Sprintf("hysteria://%s@%s:%d%s#%s", JSEncodeURIComponent(auth.Password), uriServer, port, qs, JSEncodeURIComponent(name))

	case "snell":
		var params []string
		if pp["version"] != nil {
			params = append(params, "version="+anyToString(pp["version"]))
		}
		if pp["reuse"] != nil {
			params = append(params, "reuse="+anyToString(pp["reuse"]))
		}
		if ir.TFO != nil {
			params = append(params, "tfo="+strconv.FormatBool(*ir.TFO))
		}
		if oo, ok := pp["obfsOpts"].(map[string]string); ok && oo != nil {
			if oo["mode"] != "" {
				params = append(params, "obfs="+oo["mode"])
			}
			if oo["host"] != "" {
				params = append(params, "obfs-host="+JSEncodeURIComponent(oo["host"]))
			}
		} else if oo, ok := pp["obfsOpts"].(map[string]any); ok && oo != nil {
			if m := anyToString(oo["mode"]); m != "" {
				params = append(params, "obfs="+m)
			}
			if h := anyToString(oo["host"]); h != "" {
				params = append(params, "obfs-host="+JSEncodeURIComponent(h))
			}
		}
		if b, ok := pp["ecn"].(bool); ok && b {
			params = append(params, "ecn=true")
		}
		psk := auth.PSK
		if psk == "" {
			psk = auth.Password
		}
		qs := ""
		if len(params) > 0 {
			qs = "?" + strings.Join(params, "&")
		}
		return fmt.Sprintf("snell://%s@%s:%d%s#%s", JSEncodeURIComponent(psk), uriServer, port, qs, JSEncodeURIComponent(name))

	case "naive+https", "naive+quic", "naive+http":
		userPart := ""
		if auth.Username != "" && auth.Password != "" {
			userPart = JSEncodeURIComponent(auth.Username) + ":" + JSEncodeURIComponent(auth.Password) + "@"
		}
		var params []string
		if pp["padding"] != nil {
			params = append(params, "padding="+anyToString(pp["padding"]))
		}
		if pp["extraHeaders"] != nil {
			eh := ""
			if s, ok := pp["extraHeaders"].(string); ok {
				eh = s
			} else if obj, err := jsonStringNoEscape(pp["extraHeaders"]); err == nil {
				eh = obj
			}
			if eh != "" {
				params = append(params, "extra-headers="+JSEncodeURIComponent(eh))
			}
		}
		qs := ""
		if len(params) > 0 {
			qs = "?" + strings.Join(params, "&")
		}
		return fmt.Sprintf("%s://%s%s:%d%s#%s", protocol, userPart, uriServer, port, qs, JSEncodeURIComponent(name))

	case "anytls":
		var params []string
		if tls.SNI != nil {
			params = append(params, "sni="+JSEncodeURIComponent(*tls.SNI))
		}
		if len(tls.ALPN) > 0 {
			params = append(params, "alpn="+JSEncodeURIComponent(strings.Join(tls.ALPN, ",")))
		}
		if tls.SkipCertVerify != nil && *tls.SkipCertVerify {
			params = append(params, "insecure=1")
		}
		if tls.PinnedPeerCertSha256 != "" {
			params = append(params, "pinnedPeerCertSha256="+JSEncodeURIComponent(tls.PinnedPeerCertSha256))
		}
		if pp["padding"] != nil {
			params = append(params, "padding="+anyToString(pp["padding"]))
		}
		qs := ""
		if len(params) > 0 {
			qs = "?" + strings.Join(params, "&")
		}
		return fmt.Sprintf("anytls://%s@%s:%d%s#%s", JSEncodeURIComponent(auth.Password), uriServer, port, qs, JSEncodeURIComponent(name))

	case "tuic":
		pwd := auth.Password
		if pwd == "" {
			pwd = auth.Token
		}
		authStr := JSEncodeURIComponent(auth.UUID)
		if pwd != "" {
			authStr += ":" + JSEncodeURIComponent(pwd)
		}
		var params []string
		if tls.SNI != nil {
			params = append(params, "sni="+JSEncodeURIComponent(*tls.SNI))
		}
		if len(tls.ALPN) > 0 {
			params = append(params, "alpn="+JSEncodeURIComponent(strings.Join(tls.ALPN, ",")))
		}
		if tls.SkipCertVerify != nil && *tls.SkipCertVerify {
			params = append(params, "allow_insecure=1")
		}
		if cc := anyToString(pp["congestionController"]); cc != "" {
			params = append(params, "congestion_control="+JSEncodeURIComponent(cc))
		}
		if urm := anyToString(pp["udpRelayMode"]); urm != "" {
			params = append(params, "udp_relay_mode="+JSEncodeURIComponent(urm))
		}
		if pp["udpOverStream"] != nil {
			if b, ok := pp["udpOverStream"].(bool); ok && b {
				params = append(params, "udp_over_stream=1")
			} else {
				params = append(params, "udp_over_stream=0")
			}
		}
		if pp["zeroRttHandshake"] != nil {
			if b, ok := pp["zeroRttHandshake"].(bool); ok && b {
				params = append(params, "zero_rtt_handshake=1")
			} else {
				params = append(params, "zero_rtt_handshake=0")
			}
		}
		if pp["heartbeat"] != nil {
			params = append(params, "heartbeat="+JSEncodeURIComponent(anyToString(pp["heartbeat"])))
		}
		if pp["heartbeatInterval"] != nil {
			params = append(params, "heartbeat_interval="+JSEncodeURIComponent(anyToString(pp["heartbeatInterval"])))
		}
		if pp["requestTimeout"] != nil {
			params = append(params, "request_timeout="+JSEncodeURIComponent(anyToString(pp["requestTimeout"])))
		}
		if pp["cwnd"] != nil {
			params = append(params, "cwnd="+JSEncodeURIComponent(anyToString(pp["cwnd"])))
		}
		if bp := anyToString(pp["bbrProfile"]); bp != "" {
			params = append(params, "bbr_profile="+JSEncodeURIComponent(bp))
		}
		if pp["maxUdpRelayPacketSize"] != nil {
			params = append(params, "max_udp_relay_packet_size="+JSEncodeURIComponent(anyToString(pp["maxUdpRelayPacketSize"])))
		}
		if pp["maxOpenStreams"] != nil {
			params = append(params, "max_open_streams="+JSEncodeURIComponent(anyToString(pp["maxOpenStreams"])))
		}
		if tls.DisableSNI != nil {
			if *tls.DisableSNI {
				params = append(params, "disable_sni=1")
			} else {
				params = append(params, "disable_sni=0")
			}
		}
		if pp["fastOpen"] != nil {
			if b, ok := pp["fastOpen"].(bool); ok && b {
				params = append(params, "fast_open=1")
			} else {
				params = append(params, "fast_open=0")
			}
		}
		if ir.DialerProxy != "" {
			params = append(params, "dp="+JSEncodeURIComponent(ir.DialerProxy))
		}
		qs := ""
		if len(params) > 0 {
			qs = "?" + strings.Join(params, "&")
		}
		return fmt.Sprintf("tuic://%s@%s:%d%s#%s", authStr, uriServer, port, qs, JSEncodeURIComponent(name))

	case "wireguard":
		if auth.PrivateKey == "" {
			return ""
		}
		qp := &QueryParams{}
		if auth.PublicKey != "" {
			qp.Set("publickey", auth.PublicKey)
		}
		if addrs := ResolveNodeIRWireguardAddresses(pp); len(addrs) > 0 {
			qp.Set("address", strings.Join(addrs, ","))
		}
		if pp["allowedIps"] != nil {
			if list := readStringList(pp["allowedIps"]); len(list) > 0 {
				qp.Set("allowedips", strings.Join(list, ","))
			} else if s := anyToString(pp["allowedIps"]); s != "" {
				qp.Set("allowedips", s)
			}
		}
		if pp["reserved"] != nil {
			switch rv := pp["reserved"].(type) {
			case []int:
				strs := make([]string, len(rv))
				for i, n := range rv {
					strs[i] = strconv.Itoa(n)
				}
				qp.Set("reserved", strings.Join(strs, ","))
			case []any:
				strs := make([]string, len(rv))
				for i, n := range rv {
					strs[i] = anyToString(n)
				}
				qp.Set("reserved", strings.Join(strs, ","))
			default:
				qp.Set("reserved", anyToString(pp["reserved"]))
			}
		}
		if pp["mtu"] != nil {
			qp.Set("mtu", anyToString(pp["mtu"]))
		}
		if pp["dns"] != nil {
			if list := readStringList(pp["dns"]); len(list) > 0 {
				qp.Set("dns", strings.Join(list, ","))
			} else {
				qp.Set("dns", anyToString(pp["dns"]))
			}
		}
		if pp["persistentKeepalive"] != nil {
			qp.Set("keepalive", anyToString(pp["persistentKeepalive"]))
		}
		if auth.PresharedKey != "" {
			qp.Set("presharedkey", auth.PresharedKey)
		}
		return fmt.Sprintf("wireguard://%s@%s:%d?%s#%s", JSEncodeURIComponent(auth.PrivateKey), uriServer, port, qp.String(), JSEncodeURIComponent(name))
	}
	return ""
}

func jsonStringNoEscape(v any) (string, error) {
	b, err := marshalNoEscape(v)
	if err != nil {
		return "", err
	}
	return string(b), nil
}
