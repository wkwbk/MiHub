package subscription

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/wkwbk/MiHub/internal/core"
)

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

func surgeQuoteVal(isBuiltin bool, v any) string {
	if isBuiltin {
		return QuoteIniValue(v, true)
	}
	if v == nil {
		return ""
	}
	return fmt.Sprintf("%v", v)
}

func buildSurgeWireGuard(ir *core.NodeIR, name string, isBuiltin bool, auth *core.NodeIRAuth, pp map[string]any) *SurgeProxyExportResult {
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

func buildSurgeSS(ir *core.NodeIR, name, server, port string, isBuiltin bool, auth *core.NodeIRAuth, pp map[string]any) ([]string, bool) {
	method := auth.Cipher
	if method == "" {
		method = "aes-128-gcm"
	}
	parts := []string{name + " = ss", server, port, "encrypt-method=" + method, "password=" + surgeQuoteVal(isBuiltin, auth.Password)}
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
					parts = append(parts, "ws-path="+surgeQuoteVal(isBuiltin, opts["path"]))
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
	return parts, true
}

func buildSurgeVMess(ir *core.NodeIR, name, server, port string, isBuiltin bool, auth *core.NodeIRAuth, tr *core.NodeIRTransport, tls *core.NodeIRTls) ([]string, bool) {
	parts := []string{name + " = vmess", server, port, "username=" + auth.UUID}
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
	return parts, true
}

func buildSurgeTrojan(ir *core.NodeIR, name, server, port string, isBuiltin bool, auth *core.NodeIRAuth, tr *core.NodeIRTransport, tls *core.NodeIRTls) ([]string, bool) {
	parts := []string{name + " = trojan", server, port, "password=" + surgeQuoteVal(isBuiltin, auth.Password)}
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
	return parts, true
}

func buildSurgeHysteria2(ir *core.NodeIR, name, server, port string, isBuiltin bool, auth *core.NodeIRAuth, tls *core.NodeIRTls, pp map[string]any) ([]string, bool) {
	parts := []string{name + " = hysteria2", server, port, "password=" + surgeQuoteVal(isBuiltin, auth.Password)}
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
		parts = append(parts, "salamander-password="+surgeQuoteVal(isBuiltin, ppString(pp, "obfsPassword")))
	}
	if isBuiltin {
		appendSurgeTlsParams(&parts, ir)
	}
	return parts, true
}

func buildSurgeTUIC(ir *core.NodeIR, name, server, port string, isBuiltin bool, auth *core.NodeIRAuth, tls *core.NodeIRTls, pp map[string]any) ([]string, bool) {
	var parts []string
	if isBuiltin {
		isTuicV5 := auth.Token == "" && auth.UUID != "" && auth.Password != ""
		kw := "tuic"
		if isTuicV5 {
			kw = "tuic-v5"
		}
		parts = append(parts, name+" = "+kw, server, port)
		if isTuicV5 {
			parts = append(parts, "password="+surgeQuoteVal(isBuiltin, auth.Password), "uuid="+surgeQuoteVal(isBuiltin, auth.UUID))
		} else {
			tok := auth.Token
			if tok == "" {
				tok = auth.UUID
			}
			if tok == "" {
				tok = auth.Password
			}
			parts = append(parts, "token="+surgeQuoteVal(isBuiltin, tok))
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
	return parts, true
}

func buildSurgeSnell(ir *core.NodeIR, name, server, port string, isBuiltin bool, auth *core.NodeIRAuth, pp map[string]any) ([]string, bool) {
	if !isBuiltin {
		return nil, false
	}
	psk := auth.PSK
	if psk == "" {
		psk = auth.Password
	}
	parts := []string{name + " = snell", server, port, "psk=" + surgeQuoteVal(isBuiltin, psk)}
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
	return parts, true
}

func buildSurgeAnyTLS(ir *core.NodeIR, name, server, port string, isBuiltin bool, auth *core.NodeIRAuth, tls *core.NodeIRTls, pp map[string]any) ([]string, bool) {
	parts := []string{name + " = anytls", server, port, "password=" + surgeQuoteVal(isBuiltin, auth.Password)}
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
	return parts, true
}

func buildSurgeHTTP(ir *core.NodeIR, protocol, name, server, port string, isBuiltin bool, auth *core.NodeIRAuth) ([]string, bool) {
	parts := []string{name + " = " + protocol, server, port}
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
	return parts, true
}

func buildSurgeSOCKS5(ir *core.NodeIR, name, server, port string, isBuiltin bool, auth *core.NodeIRAuth, pp map[string]any) ([]string, bool) {
	typeStr := "socks5"
	if isBuiltin && pp["socksTls"] == true {
		typeStr = "socks5-tls"
	}
	parts := []string{name + " = " + typeStr, server, port}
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
	return parts, true
}

func buildSurgeVLESS(ir *core.NodeIR, name, server, port string, auth *core.NodeIRAuth, tr *core.NodeIRTransport, tls *core.NodeIRTls) ([]string, bool) {
	uuid := strings.TrimSpace(auth.UUID)
	if uuid == "" {
		uuid = strings.TrimSpace(auth.Password)
	}
	if uuid == "" {
		return nil, false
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
		return nil, false
	}
	isReality := tls.Security == "reality" || (tls.Reality != nil && tls.Reality.PublicKey != "")
	isTls := !isReality && tls.Enabled
	if isReality && (tls.Reality == nil || tls.Reality.PublicKey == "") {
		return nil, false
	}
	if normNet == "grpc" && !isReality && !isTls {
		return nil, false
	}
	enc := strings.TrimSpace(auth.Encryption)
	hasEnc := enc != "" && strings.ToLower(enc) != "none"

	parts := []string{name + " = vless", server, port, "username=" + uuid}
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
			switch av := rawVal.(type) {
			case []string:
				if len(av) > 0 {
					val = av[0]
				}
			case []any:
				if len(av) > 0 {
					val = fmt.Sprintf("%v", av[0])
				}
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
	return parts, true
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

	if protocol == "wireguard" {
		return buildSurgeWireGuard(ir, name, isBuiltin, auth, pp)
	}

	var parts []string
	var ok bool
	switch protocol {
	case "ss":
		parts, ok = buildSurgeSS(ir, name, server, port, isBuiltin, auth, pp)
	case "vmess":
		parts, ok = buildSurgeVMess(ir, name, server, port, isBuiltin, auth, tr, tls)
	case "trojan":
		parts, ok = buildSurgeTrojan(ir, name, server, port, isBuiltin, auth, tr, tls)
	case "hysteria2":
		parts, ok = buildSurgeHysteria2(ir, name, server, port, isBuiltin, auth, tls, pp)
	case "tuic":
		parts, ok = buildSurgeTUIC(ir, name, server, port, isBuiltin, auth, tls, pp)
	case "snell":
		parts, ok = buildSurgeSnell(ir, name, server, port, isBuiltin, auth, pp)
	case "anytls":
		parts, ok = buildSurgeAnyTLS(ir, name, server, port, isBuiltin, auth, tls, pp)
	case "http", "https":
		parts, ok = buildSurgeHTTP(ir, protocol, name, server, port, isBuiltin, auth)
	case "socks5":
		parts, ok = buildSurgeSOCKS5(ir, name, server, port, isBuiltin, auth, pp)
	case "vless":
		parts, ok = buildSurgeVLESS(ir, name, server, port, auth, tr, tls)
	default:
		return nil
	}
	if !ok {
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
