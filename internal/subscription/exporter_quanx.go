package subscription

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/wkwbk/MiHub/internal/core"
)

// --- Quantumult X Exporter ---

func formatQuanxExtras(extras []string) string {
	if len(extras) == 0 {
		return ""
	}
	return ", " + strings.Join(extras, ", ")
}

func buildQuanxSS(ir *core.NodeIR, name, server, port string, includeFastOpen bool, auth *core.NodeIRAuth, pp map[string]any) string {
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
	return fmt.Sprintf("shadowsocks=%s:%s, method=%s, password=%s%s, tag=%s", server, port, cipher, auth.Password, formatQuanxExtras(extras), name)
}

func buildQuanxVMess(ir *core.NodeIR, name, server, port string, sanitizeTag, includeFastOpen, skipCert bool, auth *core.NodeIRAuth, tr *core.NodeIRTransport, tls *core.NodeIRTls) string {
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
	return fmt.Sprintf("vmess=%s:%s, method=%s, password=%s%s, tag=%s", server, port, method, auth.UUID, formatQuanxExtras(extras), name)
}

func buildQuanxTrojan(ir *core.NodeIR, name, server, port string, sanitizeTag, includeFastOpen, skipCert bool, auth *core.NodeIRAuth, tr *core.NodeIRTransport, tls *core.NodeIRTls, pp map[string]any) string {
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
	return fmt.Sprintf("trojan=%s:%s, password=%s%s, tag=%s", server, port, auth.Password, formatQuanxExtras(extras), name)
}

func buildQuanxVLESS(name, server, port string, sanitizeTag, skipCert bool, auth *core.NodeIRAuth, tr *core.NodeIRTransport, tls *core.NodeIRTls) string {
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
	return fmt.Sprintf("vless=%s:%s, password=%s%s, tag=%s", server, port, auth.UUID, formatQuanxExtras(extras), name)
}

func buildQuanxHTTP(protocol, name, server, port string, sanitizeTag, includeFastOpen, skipCert bool, auth *core.NodeIRAuth, tls *core.NodeIRTls) string {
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
	return fmt.Sprintf("http=%s:%s, username=%s, password=%s%s, tag=%s", server, port, auth.Username, auth.Password, formatQuanxExtras(extras), name)
}

func buildQuanxTUIC(name, server, port string, sanitizeTag, skipCert bool, auth *core.NodeIRAuth, tls *core.NodeIRTls, pp map[string]any) string {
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
}

func buildQuanxAnyTLS(ir *core.NodeIR, name, server, port string, sanitizeTag, skipCert bool, auth *core.NodeIRAuth, tls *core.NodeIRTls) string {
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
}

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

	switch protocol {
	case "ss":
		return buildQuanxSS(ir, name, server, port, includeFastOpen, auth, pp)
	case "vmess":
		return buildQuanxVMess(ir, name, server, port, sanitizeTag, includeFastOpen, skipCert, auth, tr, tls)
	case "trojan":
		return buildQuanxTrojan(ir, name, server, port, sanitizeTag, includeFastOpen, skipCert, auth, tr, tls, pp)
	case "vless":
		return buildQuanxVLESS(name, server, port, sanitizeTag, skipCert, auth, tr, tls)
	case "http", "https":
		return buildQuanxHTTP(protocol, name, server, port, sanitizeTag, includeFastOpen, skipCert, auth, tls)
	case "tuic":
		return buildQuanxTUIC(name, server, port, sanitizeTag, skipCert, auth, tls, pp)
	case "anytls":
		return buildQuanxAnyTLS(ir, name, server, port, sanitizeTag, skipCert, auth, tls)
	default:
		return ""
	}
}
