package subscription

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/wkwbk/MiHub/internal/core"
)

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

func buildLoonSS(ir *core.NodeIR, name, server, port string, isBuiltin bool, auth *core.NodeIRAuth, pp map[string]any) ([]string, string, bool) {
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
		parts := []string{name + " = Shadowsocks", server, port, cipher, QuoteIniValue(auth.Password, false)}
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
		return parts, "", false
	}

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
	return nil, fmt.Sprintf("%s = Shadowsocks, %s, %s, %s, %s%s", name, server, port, cipher, auth.Password, suffix), true
}

func buildLoonVMess(ir *core.NodeIR, name, server, port string, isBuiltin bool, auth *core.NodeIRAuth, tr *core.NodeIRTransport, tls *core.NodeIRTls) ([]string, string, bool) {
	cipher := auth.Cipher
	if cipher == "" {
		cipher = "auto"
	}
	if isBuiltin {
		parts := []string{name + " = vmess", server, port, cipher, `"` + auth.UUID + `"`, "alterId=0"}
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
		return parts, "", false
	}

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
	return nil, fmt.Sprintf(`%s = vmess, %s, %s, %s, "%s", %d%s`, name, server, port, cipher, auth.UUID, aid, extraStr), true
}

func buildLoonVLESS(ir *core.NodeIR, name, server, port string, isBuiltin bool, auth *core.NodeIRAuth, tr *core.NodeIRTransport, tls *core.NodeIRTls) ([]string, string, bool) {
	net := tr.Type
	if net == "tcp" {
		net = ""
	}
	if isBuiltin {
		parts := []string{name + " = vless", server, port, `"` + auth.UUID + `"`}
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
		return parts, "", false
	}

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
	return nil, fmt.Sprintf("%s = vless, %s, %s, %s", name, server, port, strings.Join(extras, ", ")), true
}

func buildLoonTrojan(ir *core.NodeIR, name, server, port string, isBuiltin bool, auth *core.NodeIRAuth, tr *core.NodeIRTransport, tls *core.NodeIRTls) ([]string, string, bool) {
	if isBuiltin {
		parts := []string{name + " = trojan", server, port, QuoteIniValue(auth.Password, false)}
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
		return parts, "", false
	}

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
	return nil, fmt.Sprintf("%s = trojan, %s, %s, %s", name, server, port, strings.Join(extras, ", ")), true
}

func buildLoonHysteria2(ir *core.NodeIR, name, server, port string, isBuiltin bool, auth *core.NodeIRAuth, tls *core.NodeIRTls, pp map[string]any) ([]string, string, bool) {
	if isBuiltin {
		parts := []string{name + " = hysteria2", server, port, QuoteIniValue(auth.Password, false)}
		if strings.ToLower(ppString(pp, "obfs")) == "salamander" && ppString(pp, "obfsPassword") != "" {
			parts = append(parts, "salamander-password="+QuoteIniValue(ppString(pp, "obfsPassword"), false))
		}
		if downVal, err := strconv.Atoi(ppString(pp, "down")); err == nil && downVal > 0 {
			parts = append(parts, fmt.Sprintf("download-bandwidth=%d", downVal))
		}
		appendBuiltinLoonTlsParams(&parts, ir)
		return parts, "", false
	}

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
	return nil, fmt.Sprintf("%s = hysteria2, %s, %s, %s", name, server, port, strings.Join(extras, ", ")), true
}

func buildLoonTUIC(ir *core.NodeIR, name, server, port string, isBuiltin bool, auth *core.NodeIRAuth, tls *core.NodeIRTls, pp map[string]any) ([]string, string, bool) {
	if isBuiltin {
		tok := auth.Token
		if tok == "" {
			tok = auth.UUID
		}
		parts := []string{name + " = tuic", server, port, QuoteIniValue(tok, false)}
		if auth.Password != "" {
			parts = append(parts, "password="+QuoteIniValue(auth.Password, false))
		}
		appendBuiltinLoonTlsParams(&parts, ir)
		return parts, "", false
	}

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
	return nil, fmt.Sprintf("%s = tuic, %s, %s, %s, %s, %s", name, server, port, auth.Password, auth.UUID, strings.Join(extras, ", ")), true
}

func buildLoonWireGuard(name, server, port string, isBuiltin bool, auth *core.NodeIRAuth, pp map[string]any) ([]string, string, bool) {
	addrs := core.ResolveNodeIRWireguardAddresses(pp)
	ipv4, ipv6 := core.ExtractWireguardBareIPPair(addrs)
	if isBuiltin {
		parts := []string{name + " = wireguard", server, port, auth.PrivateKey}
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
			case []any:
				var ps []string
				for _, x := range rv {
					ps = append(ps, fmt.Sprintf("%v", x))
				}
				res = strings.Join(ps, "/")
			default:
				res = fmt.Sprintf("%v", rv)
			}
			parts = append(parts, "client-id="+res)
		}
		return parts, "", false
	}

	if auth.PrivateKey == "" || auth.PublicKey == "" {
		return nil, "", true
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
		case []any:
			for _, el := range dv {
				if s := strings.TrimSpace(fmt.Sprintf("%v", el)); s != "" {
					dnsList = append(dnsList, s)
				}
			}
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
		switch av := pp["allowedIps"].(type) {
		case []string:
			ai = strings.Join(av, ", ")
		case []any:
			var ps []string
			for _, el := range av {
				if s := strings.TrimSpace(fmt.Sprintf("%v", el)); s != "" {
					ps = append(ps, s)
				}
			}
			ai = strings.Join(ps, ", ")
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
	return nil, name + " = wireguard," + strings.Join(extras, ","), true
}

func buildLoonAnyTLS(ir *core.NodeIR, name, server, port string, isBuiltin bool, auth *core.NodeIRAuth, tls *core.NodeIRTls) ([]string, string, bool) {
	if isBuiltin {
		parts := []string{name + " = anytls", server, port, QuoteIniValue(auth.Password, false)}
		appendBuiltinLoonTlsParams(&parts, ir)
		return parts, "", false
	}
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
	return nil, fmt.Sprintf("%s = anytls, %s, %s, %s", name, server, port, strings.Join(extras, ", ")), true
}

func buildLoonSnell(ir *core.NodeIR, name, server, port string, isBuiltin bool, auth *core.NodeIRAuth, pp map[string]any) ([]string, bool) {
	if !isBuiltin {
		return nil, true
	}
	parts := []string{name + " = snell", server, port}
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
	return parts, false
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
	var direct string
	var done bool
	switch protocol {
	case "ss":
		parts, direct, done = buildLoonSS(ir, name, server, port, isBuiltin, auth, pp)
	case "vmess":
		parts, direct, done = buildLoonVMess(ir, name, server, port, isBuiltin, auth, tr, tls)
	case "vless":
		parts, direct, done = buildLoonVLESS(ir, name, server, port, isBuiltin, auth, tr, tls)
	case "trojan":
		parts, direct, done = buildLoonTrojan(ir, name, server, port, isBuiltin, auth, tr, tls)
	case "hysteria2":
		parts, direct, done = buildLoonHysteria2(ir, name, server, port, isBuiltin, auth, tls, pp)
	case "tuic":
		parts, direct, done = buildLoonTUIC(ir, name, server, port, isBuiltin, auth, tls, pp)
	case "wireguard":
		parts, direct, done = buildLoonWireGuard(name, server, port, isBuiltin, auth, pp)
	case "anytls":
		parts, direct, done = buildLoonAnyTLS(ir, name, server, port, isBuiltin, auth, tls)
	case "snell":
		parts, done = buildLoonSnell(ir, name, server, port, isBuiltin, auth, pp)
	default:
		return ""
	}
	if done {
		return direct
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
