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

type serializeURLContext struct {
	ir        *NodeIR
	protocol  string
	name      string
	server    string
	uriServer string
	port      int
	auth      *NodeIRAuth
	tr        *NodeIRTransport
	tls       *NodeIRTls
	pp        map[string]any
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
	c := serializeURLContext{
		ir:        ir,
		protocol:  protocol,
		name:      name,
		server:    server,
		uriServer: FormatURIServer(server),
		port:      port,
		auth:      auth,
		tr:        tr,
		tls:       tls,
		pp:        pp,
	}

	switch protocol {
	case "http", "https":
		return serializeHTTPURL(c)
	case "socks5":
		return serializeSocks5URL(c)
	case "ss":
		return serializeSSURL(c)
	case "ssr":
		return serializeSSRURL(c)
	case "vmess":
		return serializeVMessURL(c)
	case "trojan":
		return serializeTrojanURL(c)
	case "vless":
		return serializeVLESSURL(c)
	case "hysteria2":
		return serializeHysteria2URL(c)
	case "hysteria":
		return serializeHysteriaURL(c)
	case "snell":
		return serializeSnellURL(c)
	case "naive+https", "naive+quic", "naive+http":
		return serializeNaiveURL(c)
	case "anytls":
		return serializeAnyTLSURL(c)
	case "tuic":
		return serializeTUICURL(c)
	case "wireguard":
		return serializeWireGuardURL(c)
	}
	return ""
}

func serializeHTTPURL(c serializeURLContext) string {
	useTLS := c.protocol == "https" || c.tls.Enabled
	scheme := "http"
	if useTLS {
		scheme = "https"
	}
	ui := ""
	if c.auth.Username != "" {
		ui = JSEncodeURIComponent(c.auth.Username)
		if c.auth.Password != "" {
			ui += ":" + JSEncodeURIComponent(c.auth.Password)
		}
		ui += "@"
	}
	qp := &QueryParams{}
	if useTLS {
		if c.tls.SNI != nil && *c.tls.SNI != "" {
			qp.Set("sni", *c.tls.SNI)
		}
		if c.tls.SkipCertVerify != nil {
			if *c.tls.SkipCertVerify {
				qp.Set("allowInsecure", "1")
			} else {
				qp.Set("allowInsecure", "0")
			}
		}
		fp := c.tls.ClientFingerprint
		if fp == "" {
			fp = c.tls.Fingerprint
		}
		if fp != "" {
			qp.Set("fp", fp)
		}
		if len(c.tls.ALPN) > 0 {
			qp.Set("alpn", strings.Join(c.tls.ALPN, ","))
		}
	}
	qs := qp.String()
	if qs != "" {
		qs = "?" + qs
	}
	return fmt.Sprintf("%s://%s%s:%d%s#%s", scheme, ui, c.uriServer, c.port, qs, JSEncodeURIComponent(c.name))
}

func serializeSocks5URL(c serializeURLContext) string {
	ui := ""
	if c.auth.Username != "" && c.auth.Password != "" {
		ui = JSEncodeURIComponent(c.auth.Username) + ":" + JSEncodeURIComponent(c.auth.Password) + "@"
	}
	socksTLS, _ := c.pp["socksTls"].(bool)
	useTLS := socksTLS || c.tls.Enabled
	if !useTLS {
		return fmt.Sprintf("socks5://%s%s:%d#%s", ui, c.uriServer, c.port, JSEncodeURIComponent(c.name))
	}
	qp := &QueryParams{}
	qp.Set("tls", "1")
	if c.tls.SNI != nil && *c.tls.SNI != "" {
		qp.Set("sni", *c.tls.SNI)
	}
	if c.tls.SkipCertVerify != nil && *c.tls.SkipCertVerify {
		qp.Set("allowInsecure", "1")
	}
	return fmt.Sprintf("socks5://%s%s:%d?%s#%s", ui, c.uriServer, c.port, qp.String(), JSEncodeURIComponent(c.name))
}

func serializeSSURL(c serializeURLContext) string {
	ui := UTF8ToBase64(c.auth.Cipher + ":" + c.auth.Password)
	u := fmt.Sprintf("ss://%s@%s:%d", ui, c.uriServer, c.port)
	if plugin, ok := c.pp["plugin"].(string); ok && plugin != "" {
		params := []string{"plugin=" + JSEncodeURIComponent(plugin)}
		if po, ok := c.pp["pluginOpts"].(map[string]any); ok && po != nil {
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
	return u + "#" + JSEncodeURIComponent(c.name)
}

func serializeSSRURL(c serializeURLContext) string {
	pwd := UTF8ToBase64URL(c.auth.Password)
	ssrProto := anyToString(c.pp["ssrProtocol"])
	if ssrProto == "" {
		ssrProto = "origin"
	}
	obfs := anyToString(c.pp["obfs"])
	if obfs == "" {
		obfs = "plain"
	}
	cipher := c.auth.Cipher
	if cipher == "" {
		cipher = "none"
	}
	params := "obfs=" + obfs +
		"&obfsparam=" + UTF8ToBase64URL(anyToString(c.pp["obfsParam"])) +
		"&protocol=" + ssrProto +
		"&protoparam=" + UTF8ToBase64URL(anyToString(c.pp["protocolParam"])) +
		"&remarks=" + UTF8ToBase64URL(c.name)
	ssrBody := fmt.Sprintf("%s:%d:%s:%s:%s:%s/?%s", c.server, c.port, ssrProto, cipher, obfs, pwd, params)
	return "ssr://" + UTF8ToBase64URL(ssrBody)
}

func serializeVMessURL(c serializeURLContext) string {
	net := c.tr.Type
	if net == "" {
		net = "tcp"
	}
	aid := 0
	if c.auth.AlterID != nil {
		aid = *c.auth.AlterID
	}
	vmessHost := ""
	vmessPath := ""
	vmessType := "none"
	switch net {
	case "ws":
		if c.tr.Path != "" {
			vmessPath = c.tr.Path
		}
		if hh := getHeaderHost(c.tr.Headers); hh != "" {
			vmessHost = hh
		} else if hs, ok := c.tr.Host.(string); ok {
			vmessHost = hs
		}
	case "grpc":
		if c.tr.ServiceName != "" {
			vmessPath = c.tr.ServiceName
		}
	case "h2", "http":
		if c.tr.Path != "" {
			vmessPath = c.tr.Path
		}
		if list := readStringList(c.tr.Host); len(list) > 0 {
			vmessHost = strings.Join(list, ",")
		} else if hs, ok := c.tr.Host.(string); ok {
			vmessHost = hs
		}
	case "quic":
		if c.tr.HeaderType != "" {
			vmessType = c.tr.HeaderType
		}
		if c.tr.QuicSecurity != "" {
			vmessHost = c.tr.QuicSecurity
		}
		if c.tr.QuicKey != "" {
			vmessPath = c.tr.QuicKey
		}
	}
	tlsVal := ""
	if c.tls.Enabled {
		tlsVal = "tls"
	}
	sniVal := ""
	if c.tls.SNI != nil {
		sniVal = *c.tls.SNI
	}
	obj := &OrderedObject{}
	obj.Set("v", "2")
	obj.Set("ps", c.name)
	obj.Set("add", c.server)
	obj.Set("port", strconv.Itoa(c.port))
	obj.Set("id", c.auth.UUID)
	obj.Set("aid", aid)
	obj.Set("net", net)
	obj.Set("type", vmessType)
	obj.Set("host", vmessHost)
	obj.Set("path", vmessPath)
	obj.Set("tls", tlsVal)
	obj.Set("sni", sniVal)
	obj.Set("fp", c.tls.ClientFingerprint)
	if len(c.tls.ALPN) > 0 {
		obj.Set("alpn", strings.Join(c.tls.ALPN, ","))
	}
	if echVal := formatEchQueryValue(c.ir); echVal != "" {
		obj.Set("ech", echVal)
	}
	js, err := MarshalOrderedJSON(obj)
	if err != nil {
		return ""
	}
	return "vmess://" + UTF8ToBase64(js)
}

func serializeTrojanURL(c serializeURLContext) string {
	var params []string
	net := c.tr.Type
	if net == "" {
		net = "tcp"
	}
	if net != "tcp" {
		params = append(params, "type="+JSEncodeURIComponent(net))
	}
	if net == "ws" {
		if c.tr.Path != "" {
			params = append(params, "path="+JSEncodeURIComponent(c.tr.Path))
		}
		wsHost := getHeaderHost(c.tr.Headers)
		if wsHost == "" {
			wsHost, _ = c.tr.Host.(string)
		}
		if wsHost != "" {
			params = append(params, "host="+JSEncodeURIComponent(wsHost))
		}
	} else if net == "grpc" {
		if c.tr.ServiceName != "" {
			params = append(params, "serviceName="+JSEncodeURIComponent(c.tr.ServiceName))
		}
		if c.tr.Mode != "" {
			params = append(params, "mode="+JSEncodeURIComponent(c.tr.Mode))
		}
	}
	if c.tls.SNI != nil {
		params = append(params, "sni="+JSEncodeURIComponent(*c.tls.SNI))
	}
	if c.tls.ClientFingerprint != "" {
		params = append(params, "fp="+JSEncodeURIComponent(c.tls.ClientFingerprint))
	}
	if len(c.tls.ALPN) > 0 {
		params = append(params, "alpn="+JSEncodeURIComponent(strings.Join(c.tls.ALPN, ",")))
	}
	if c.ir.DialerProxy != "" {
		params = append(params, "dp="+JSEncodeURIComponent(c.ir.DialerProxy))
	}
	if c.tls.SkipCertVerify != nil && *c.tls.SkipCertVerify {
		params = append(params, "allowInsecure=1")
	}
	params = appendRealityQueryParams(params, c.tls.Reality)
	if ech := formatEchQueryValue(c.ir); ech != "" {
		params = append(params, "ech="+JSEncodeURIComponent(ech))
	}
	qs := ""
	if len(params) > 0 {
		qs = "?" + strings.Join(params, "&")
	}
	return fmt.Sprintf("trojan://%s@%s:%d%s#%s", JSEncodeURIComponent(c.auth.Password), c.uriServer, c.port, qs, JSEncodeURIComponent(c.name))
}

func serializeVLESSURL(c serializeURLContext) string {
	if c.auth.UUID == "" {
		return ""
	}
	enc := strings.TrimSpace(c.auth.Encryption)
	encParam := "encryption=none"
	if enc != "" && !strings.EqualFold(enc, "none") {
		encParam = "encryption=" + JSEncodeURIComponent(enc)
	}
	params := []string{encParam}
	net := c.tr.Type
	if net != "" && net != "tcp" {
		params = append(params, "type="+net)
	}
	switch net {
	case "ws":
		if c.tr.Path != "" {
			params = append(params, "path="+JSEncodeURIComponent(c.tr.Path))
		}
		wsHost := getHeaderHost(c.tr.Headers)
		if wsHost == "" {
			wsHost, _ = c.tr.Host.(string)
		}
		if wsHost != "" {
			params = append(params, "host="+JSEncodeURIComponent(wsHost))
		}
	case "grpc":
		if c.tr.ServiceName != "" {
			params = append(params, "serviceName="+JSEncodeURIComponent(c.tr.ServiceName))
		}
		if c.tr.Mode != "" {
			params = append(params, "mode="+JSEncodeURIComponent(c.tr.Mode))
		}
		if c.tr.Authority != "" {
			params = append(params, "authority="+JSEncodeURIComponent(c.tr.Authority))
		}
	case "httpupgrade":
		if c.tr.Path != "" {
			params = append(params, "path="+JSEncodeURIComponent(c.tr.Path))
		}
		if hs, ok := c.tr.Host.(string); ok && hs != "" {
			params = append(params, "host="+JSEncodeURIComponent(hs))
		}
	case "xhttp":
		xhttpOpts := make(map[string]any)
		for k, v := range c.tr.XhttpOpts {
			xhttpOpts[k] = v
		}
		if c.tr.Path != "" && xhttpOpts["path"] == nil {
			xhttpOpts["path"] = c.tr.Path
		}
		if c.tr.Host != nil && xhttpOpts["host"] == nil {
			xhttpOpts["host"] = c.tr.Host
		}
		if c.tr.Mode != "" && xhttpOpts["mode"] == nil {
			xhttpOpts["mode"] = c.tr.Mode
		}
		if c.tr.Headers != nil && xhttpOpts["headers"] == nil {
			cp := make(map[string]any, len(c.tr.Headers))
			for k, v := range c.tr.Headers {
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
			"server":            c.ir.Server,
			"port":              c.ir.Port,
			"tls":               c.tls.Enabled,
			"clientFingerprint": c.tls.ClientFingerprint,
			"skipCertVerify":    c.tls.SkipCertVerify != nil && *c.tls.SkipCertVerify,
		}
		if c.tls.SNI != nil {
			upstream["servername"] = *c.tls.SNI
		}
		if c.tls.ALPN != nil {
			upstream["alpn"] = c.tls.ALPN
		}
		if ro := realityToUpstreamMap(c.tls.Reality); ro != nil {
			upstream["realityOpts"] = ro
		}
		if extraObj := SerializeXhttpExtra(xhttpOpts, upstream); extraObj != nil {
			if extraJSON, err := MarshalOrderedJSON(extraObj); err == nil {
				params = append(params, "extra="+JSEncodeURIComponent(extraJSON))
			}
		}
	case "xdrive":
		if c.tr.XdriveOpts != nil {
			if svc, ok := c.tr.XdriveOpts["service"].(string); ok && svc != "" {
				params = append(params, "service="+JSEncodeURIComponent(svc))
			}
			if p, ok := c.tr.XdriveOpts["path"].(string); ok && p != "" {
				params = append(params, "path="+JSEncodeURIComponent(p))
			} else if c.tr.Path != "" {
				params = append(params, "path="+JSEncodeURIComponent(c.tr.Path))
			}
			if sec, ok := c.tr.XdriveOpts["secrets"].(string); ok && sec != "" {
				params = append(params, "secrets="+JSEncodeURIComponent(sec))
			}
			if extra, ok := c.tr.XdriveOpts["extra"].(string); ok && extra != "" {
				params = append(params, "extra="+JSEncodeURIComponent(extra))
			}
		} else if c.tr.Path != "" {
			params = append(params, "path="+JSEncodeURIComponent(c.tr.Path))
		}
	}

	if c.tls.Reality != nil {
		params = appendRealityQueryParams(params, c.tls.Reality)
	} else if c.tls.Enabled {
		params = append(params, "security=tls")
	}
	if c.auth.Flow != "" {
		params = append(params, "flow="+c.auth.Flow)
	}
	if c.tls.SNI != nil {
		params = append(params, "sni="+JSEncodeURIComponent(*c.tls.SNI))
	}
	if c.tls.ClientFingerprint != "" {
		params = append(params, "fp="+JSEncodeURIComponent(c.tls.ClientFingerprint))
	}
	if c.tls.SkipCertVerify != nil && *c.tls.SkipCertVerify {
		params = append(params, "allowInsecure=1")
	}
	if len(c.tls.ALPN) > 0 {
		params = append(params, "alpn="+JSEncodeURIComponent(strings.Join(c.tls.ALPN, ",")))
	}
	if c.ir.DialerProxy != "" {
		params = append(params, "dp="+JSEncodeURIComponent(c.ir.DialerProxy))
	}
	if ech := formatEchQueryValue(c.ir); ech != "" {
		params = append(params, "ech="+JSEncodeURIComponent(ech))
	}
	return fmt.Sprintf("vless://%s@%s:%d?%s#%s", c.auth.UUID, c.uriServer, c.port, strings.Join(params, "&"), JSEncodeURIComponent(c.name))
}

func serializeHysteria2URL(c serializeURLContext) string {
	var params []string
	if obfs := anyToString(c.pp["obfs"]); obfs != "" {
		params = append(params, "obfs="+JSEncodeURIComponent(obfs))
	}
	if op := anyToString(c.pp["obfsPassword"]); op != "" {
		params = append(params, "obfs-password="+JSEncodeURIComponent(op))
	}
	if c.tls.SNI != nil {
		params = append(params, "sni="+JSEncodeURIComponent(*c.tls.SNI))
	}
	if c.tls.SkipCertVerify != nil && *c.tls.SkipCertVerify {
		params = append(params, "insecure=1")
	}
	if c.tls.Fingerprint != "" {
		params = append(params, "pinSHA256="+JSEncodeURIComponent(c.tls.Fingerprint))
	}
	if c.pp["ports"] != nil {
		params = append(params, "ports="+JSEncodeURIComponent(anyToString(c.pp["ports"])))
	}
	if c.pp["hopInterval"] != nil {
		params = append(params, "hop-interval="+JSEncodeURIComponent(anyToString(c.pp["hopInterval"])))
	}
	if c.pp["up"] != nil {
		params = append(params, "up="+JSEncodeURIComponent(anyToString(c.pp["up"])))
	}
	if c.pp["down"] != nil {
		params = append(params, "down="+JSEncodeURIComponent(anyToString(c.pp["down"])))
	}
	if c.pp["fastOpen"] != nil {
		if b, ok := c.pp["fastOpen"].(bool); ok && b {
			params = append(params, "fast_open=1")
		} else {
			params = append(params, "fast_open=0")
		}
	}
	if c.ir.DialerProxy != "" {
		params = append(params, "dp="+JSEncodeURIComponent(c.ir.DialerProxy))
	}
	params = appendHysteria2RealmParams(params, c.pp["realmOpts"])
	qs := ""
	if len(params) > 0 {
		qs = "?" + strings.Join(params, "&")
	}
	return fmt.Sprintf("hysteria2://%s@%s:%d%s#%s", JSEncodeURIComponent(c.auth.Password), c.uriServer, c.port, qs, JSEncodeURIComponent(c.name))
}

func serializeHysteriaURL(c serializeURLContext) string {
	var params []string
	if c.pp["hyProtocol"] == "udp" || c.tr.Type == "udp" {
		params = append(params, "protocol=udp")
	}
	if c.tls.SNI != nil {
		params = append(params, "sni="+JSEncodeURIComponent(*c.tls.SNI))
	}
	if c.tls.SkipCertVerify != nil && *c.tls.SkipCertVerify {
		params = append(params, "insecure=1")
	}
	if c.pp["up"] != nil {
		params = append(params, "up="+anyToString(c.pp["up"]))
	}
	if c.pp["down"] != nil {
		params = append(params, "down="+anyToString(c.pp["down"]))
	}
	qs := ""
	if len(params) > 0 {
		qs = "?" + strings.Join(params, "&")
	}
	return fmt.Sprintf("hysteria://%s@%s:%d%s#%s", JSEncodeURIComponent(c.auth.Password), c.uriServer, c.port, qs, JSEncodeURIComponent(c.name))
}

func serializeSnellURL(c serializeURLContext) string {
	var params []string
	if c.pp["version"] != nil {
		params = append(params, "version="+anyToString(c.pp["version"]))
	}
	if c.pp["reuse"] != nil {
		params = append(params, "reuse="+anyToString(c.pp["reuse"]))
	}
	if c.ir.TFO != nil {
		params = append(params, "tfo="+strconv.FormatBool(*c.ir.TFO))
	}
	if oo, ok := c.pp["obfsOpts"].(map[string]string); ok && oo != nil {
		if oo["mode"] != "" {
			params = append(params, "obfs="+oo["mode"])
		}
		if oo["host"] != "" {
			params = append(params, "obfs-host="+JSEncodeURIComponent(oo["host"]))
		}
	} else if oo, ok := c.pp["obfsOpts"].(map[string]any); ok && oo != nil {
		if m := anyToString(oo["mode"]); m != "" {
			params = append(params, "obfs="+m)
		}
		if h := anyToString(oo["host"]); h != "" {
			params = append(params, "obfs-host="+JSEncodeURIComponent(h))
		}
	}
	if b, ok := c.pp["ecn"].(bool); ok && b {
		params = append(params, "ecn=true")
	}
	psk := c.auth.PSK
	if psk == "" {
		psk = c.auth.Password
	}
	qs := ""
	if len(params) > 0 {
		qs = "?" + strings.Join(params, "&")
	}
	return fmt.Sprintf("snell://%s@%s:%d%s#%s", JSEncodeURIComponent(psk), c.uriServer, c.port, qs, JSEncodeURIComponent(c.name))
}

func serializeNaiveURL(c serializeURLContext) string {
	userPart := ""
	if c.auth.Username != "" && c.auth.Password != "" {
		userPart = JSEncodeURIComponent(c.auth.Username) + ":" + JSEncodeURIComponent(c.auth.Password) + "@"
	}
	var params []string
	if c.pp["padding"] != nil {
		params = append(params, "padding="+anyToString(c.pp["padding"]))
	}
	if c.pp["extraHeaders"] != nil {
		eh := ""
		if s, ok := c.pp["extraHeaders"].(string); ok {
			eh = s
		} else if obj, err := jsonStringNoEscape(c.pp["extraHeaders"]); err == nil {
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
	return fmt.Sprintf("%s://%s%s:%d%s#%s", c.protocol, userPart, c.uriServer, c.port, qs, JSEncodeURIComponent(c.name))
}

func serializeAnyTLSURL(c serializeURLContext) string {
	var params []string
	if c.tls.SNI != nil {
		params = append(params, "sni="+JSEncodeURIComponent(*c.tls.SNI))
	}
	if len(c.tls.ALPN) > 0 {
		params = append(params, "alpn="+JSEncodeURIComponent(strings.Join(c.tls.ALPN, ",")))
	}
	if c.tls.SkipCertVerify != nil && *c.tls.SkipCertVerify {
		params = append(params, "insecure=1")
	}
	if c.tls.PinnedPeerCertSha256 != "" {
		params = append(params, "pinnedPeerCertSha256="+JSEncodeURIComponent(c.tls.PinnedPeerCertSha256))
	}
	if c.pp["padding"] != nil {
		params = append(params, "padding="+anyToString(c.pp["padding"]))
	}
	qs := ""
	if len(params) > 0 {
		qs = "?" + strings.Join(params, "&")
	}
	return fmt.Sprintf("anytls://%s@%s:%d%s#%s", JSEncodeURIComponent(c.auth.Password), c.uriServer, c.port, qs, JSEncodeURIComponent(c.name))
}

func serializeTUICURL(c serializeURLContext) string {
	pwd := c.auth.Password
	if pwd == "" {
		pwd = c.auth.Token
	}
	authStr := JSEncodeURIComponent(c.auth.UUID)
	if pwd != "" {
		authStr += ":" + JSEncodeURIComponent(pwd)
	}
	var params []string
	if c.tls.SNI != nil {
		params = append(params, "sni="+JSEncodeURIComponent(*c.tls.SNI))
	}
	if len(c.tls.ALPN) > 0 {
		params = append(params, "alpn="+JSEncodeURIComponent(strings.Join(c.tls.ALPN, ",")))
	}
	if c.tls.SkipCertVerify != nil && *c.tls.SkipCertVerify {
		params = append(params, "allow_insecure=1")
	}
	if cc := anyToString(c.pp["congestionController"]); cc != "" {
		params = append(params, "congestion_control="+JSEncodeURIComponent(cc))
	}
	if urm := anyToString(c.pp["udpRelayMode"]); urm != "" {
		params = append(params, "udp_relay_mode="+JSEncodeURIComponent(urm))
	}
	if c.pp["udpOverStream"] != nil {
		if b, ok := c.pp["udpOverStream"].(bool); ok && b {
			params = append(params, "udp_over_stream=1")
		} else {
			params = append(params, "udp_over_stream=0")
		}
	}
	if c.pp["zeroRttHandshake"] != nil {
		if b, ok := c.pp["zeroRttHandshake"].(bool); ok && b {
			params = append(params, "zero_rtt_handshake=1")
		} else {
			params = append(params, "zero_rtt_handshake=0")
		}
	}
	if c.pp["heartbeat"] != nil {
		params = append(params, "heartbeat="+JSEncodeURIComponent(anyToString(c.pp["heartbeat"])))
	}
	if c.pp["heartbeatInterval"] != nil {
		params = append(params, "heartbeat_interval="+JSEncodeURIComponent(anyToString(c.pp["heartbeatInterval"])))
	}
	if c.pp["requestTimeout"] != nil {
		params = append(params, "request_timeout="+JSEncodeURIComponent(anyToString(c.pp["requestTimeout"])))
	}
	if c.pp["cwnd"] != nil {
		params = append(params, "cwnd="+JSEncodeURIComponent(anyToString(c.pp["cwnd"])))
	}
	if bp := anyToString(c.pp["bbrProfile"]); bp != "" {
		params = append(params, "bbr_profile="+JSEncodeURIComponent(bp))
	}
	if c.pp["maxUdpRelayPacketSize"] != nil {
		params = append(params, "max_udp_relay_packet_size="+JSEncodeURIComponent(anyToString(c.pp["maxUdpRelayPacketSize"])))
	}
	if c.pp["maxOpenStreams"] != nil {
		params = append(params, "max_open_streams="+JSEncodeURIComponent(anyToString(c.pp["maxOpenStreams"])))
	}
	if c.tls.DisableSNI != nil {
		if *c.tls.DisableSNI {
			params = append(params, "disable_sni=1")
		} else {
			params = append(params, "disable_sni=0")
		}
	}
	if c.pp["fastOpen"] != nil {
		if b, ok := c.pp["fastOpen"].(bool); ok && b {
			params = append(params, "fast_open=1")
		} else {
			params = append(params, "fast_open=0")
		}
	}
	if c.ir.DialerProxy != "" {
		params = append(params, "dp="+JSEncodeURIComponent(c.ir.DialerProxy))
	}
	qs := ""
	if len(params) > 0 {
		qs = "?" + strings.Join(params, "&")
	}
	return fmt.Sprintf("tuic://%s@%s:%d%s#%s", authStr, c.uriServer, c.port, qs, JSEncodeURIComponent(c.name))
}

func serializeWireGuardURL(c serializeURLContext) string {
	if c.auth.PrivateKey == "" {
		return ""
	}
	qp := &QueryParams{}
	if c.auth.PublicKey != "" {
		qp.Set("publickey", c.auth.PublicKey)
	}
	if addrs := ResolveNodeIRWireguardAddresses(c.pp); len(addrs) > 0 {
		qp.Set("address", strings.Join(addrs, ","))
	}
	if c.pp["allowedIps"] != nil {
		if list := readStringList(c.pp["allowedIps"]); len(list) > 0 {
			qp.Set("allowedips", strings.Join(list, ","))
		} else if s := anyToString(c.pp["allowedIps"]); s != "" {
			qp.Set("allowedips", s)
		}
	}
	if c.pp["reserved"] != nil {
		switch rv := c.pp["reserved"].(type) {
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
			qp.Set("reserved", anyToString(c.pp["reserved"]))
		}
	}
	if c.pp["mtu"] != nil {
		qp.Set("mtu", anyToString(c.pp["mtu"]))
	}
	if c.pp["dns"] != nil {
		if list := readStringList(c.pp["dns"]); len(list) > 0 {
			qp.Set("dns", strings.Join(list, ","))
		} else {
			qp.Set("dns", anyToString(c.pp["dns"]))
		}
	}
	if c.pp["persistentKeepalive"] != nil {
		qp.Set("keepalive", anyToString(c.pp["persistentKeepalive"]))
	}
	if c.auth.PresharedKey != "" {
		qp.Set("presharedkey", c.auth.PresharedKey)
	}
	return fmt.Sprintf("wireguard://%s@%s:%d?%s#%s", JSEncodeURIComponent(c.auth.PrivateKey), c.uriServer, c.port, qp.String(), JSEncodeURIComponent(c.name))
}

func jsonStringNoEscape(v any) (string, error) {
	b, err := marshalNoEscape(v)
	if err != nil {
		return "", err
	}
	return string(b), nil
}
