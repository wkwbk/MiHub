package subscription

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/wkwbk/MiHub/internal/core"
)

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

func appendShadowrocketTransport(parts *[]string, tr *core.NodeIRTransport) {
	switch tr.Type {
	case "ws":
		p := tr.Path
		if p == "" {
			p = "/"
		}
		*parts = append(*parts, "obfs=websocket", "obfs-uri="+srScalar(p))
		host := headerHost(tr.Headers)
		if host == "" {
			if h, ok := tr.Host.(string); ok {
				host = h
			}
		}
		if host != "" {
			*parts = append(*parts, "obfs-host="+srScalar(host))
		}
	case "grpc":
		*parts = append(*parts, "obfs=grpc", "obfs-uri="+srScalar(tr.ServiceName))
	}
}

func buildShadowrocketSS(server, port string, auth *core.NodeIRAuth, pp map[string]any) ([]string, bool) {
	if auth.Cipher == "" || auth.Password == "" {
		return nil, false
	}
	parts := []string{"ss", server, port, "method=" + srScalar(auth.Cipher), "password=" + auth.Password}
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
	return parts, true
}

func buildShadowrocketSSR(server, port string, auth *core.NodeIRAuth, pp map[string]any) ([]string, bool) {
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
	parts := []string{"ssr", server, port, "protocol=" + srScalar(ssrProto), "method=" + srScalar(method), "obfs=" + srScalar(obfs), "password=" + auth.Password}
	if p := ppString(pp, "protocolParam"); p != "" {
		parts = append(parts, "protocol-param="+srScalar(p))
	}
	if o := ppString(pp, "obfsParam"); o != "" {
		parts = append(parts, "obfs-param="+srScalar(o))
	}
	return parts, true
}

func buildShadowrocketVMess(ir *core.NodeIR, server, port string, auth *core.NodeIRAuth, tr *core.NodeIRTransport) ([]string, bool) {
	if auth.UUID == "" {
		return nil, false
	}
	method := auth.Cipher
	if method == "" {
		method = "auto"
	}
	aid := 0
	if auth.AlterID != nil {
		aid = *auth.AlterID
	}
	parts := []string{"vmess", server, port, "method=" + srScalar(method), "password=" + auth.UUID, fmt.Sprintf("alterId=%d", aid)}
	appendShadowrocketCommonTLS(&parts, ir, false)
	appendShadowrocketTransport(&parts, tr)
	return parts, true
}

func buildShadowrocketVLESS(ir *core.NodeIR, server, port string, auth *core.NodeIRAuth, tr *core.NodeIRTransport, tls *core.NodeIRTls) ([]string, bool) {
	if auth.UUID == "" {
		return nil, false
	}
	parts := []string{"vless", server, port, "password=" + auth.UUID}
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
	appendShadowrocketTransport(&parts, tr)
	return parts, true
}

func buildShadowrocketTrojan(ir *core.NodeIR, server, port string, auth *core.NodeIRAuth, tr *core.NodeIRTransport) ([]string, bool) {
	if auth.Password == "" {
		return nil, false
	}
	parts := []string{"trojan", server, port, "password=" + auth.Password}
	appendShadowrocketCommonTLS(&parts, ir, true)
	appendShadowrocketTransport(&parts, tr)
	return parts, true
}

func buildShadowrocketHysteria2(ir *core.NodeIR, server, port string, auth *core.NodeIRAuth, pp map[string]any) ([]string, bool) {
	parts := []string{"hysteria2", server, port, "password=" + auth.Password}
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
	return parts, true
}

func buildShadowrocketTUIC(ir *core.NodeIR, server, port string, auth *core.NodeIRAuth, pp map[string]any) ([]string, bool) {
	parts := []string{"tuic", server, port}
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
	return parts, true
}

func buildShadowrocketAnyTLS(ir *core.NodeIR, server, port string, auth *core.NodeIRAuth) ([]string, bool) {
	parts := []string{"anytls", server, port, "password=" + auth.Password}
	appendShadowrocketCommonTLS(&parts, ir, true)
	return parts, true
}

func buildShadowrocketHTTPOrSOCKS5(protocol, server, port string, auth *core.NodeIRAuth, tls *core.NodeIRTls, pp map[string]any) ([]string, bool) {
	scheme := protocol
	if protocol == "http" && tls.Enabled {
		scheme = "https"
	} else if protocol == "socks5" && (pp["socksTls"] == true || tls.Enabled) {
		scheme = "socks5-tls"
	}
	parts := []string{scheme, server, port}
	if auth.Username != "" || auth.Password != "" {
		parts = append(parts, srScalar(auth.Username), auth.Password)
	}
	if (scheme == "https" || scheme == "socks5-tls") && tls.SkipCertVerify != nil && *tls.SkipCertVerify {
		parts = append(parts, "skip-common-name-verify=true")
	}
	return parts, true
}

func buildShadowrocketWireGuard(ir *core.NodeIR, name string) *SurgeProxyExportResult {
	sectionName := GetSurgeWireGuardSectionName(name, false)
	return &SurgeProxyExportResult{
		ProxyLine:        fmt.Sprintf("%s = wireguard, section-name=%s", name, sectionName),
		WireguardSection: BuildIniWireGuardSectionFromIR(ir, name, sectionName, "8.8.8.8, 1.1.1.1", "0.0.0.0/0, ::/0", true, false),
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
	var ok bool
	switch protocol {
	case "ss":
		parts, ok = buildShadowrocketSS(server, port, auth, pp)
	case "ssr":
		parts, ok = buildShadowrocketSSR(server, port, auth, pp)
	case "vmess":
		parts, ok = buildShadowrocketVMess(ir, server, port, auth, tr)
	case "vless":
		parts, ok = buildShadowrocketVLESS(ir, server, port, auth, tr, tls)
	case "trojan":
		parts, ok = buildShadowrocketTrojan(ir, server, port, auth, tr)
	case "hysteria2":
		parts, ok = buildShadowrocketHysteria2(ir, server, port, auth, pp)
	case "tuic":
		parts, ok = buildShadowrocketTUIC(ir, server, port, auth, pp)
	case "anytls":
		parts, ok = buildShadowrocketAnyTLS(ir, server, port, auth)
	case "http", "https", "socks5":
		parts, ok = buildShadowrocketHTTPOrSOCKS5(protocol, server, port, auth, tls, pp)
	case "wireguard":
		return buildShadowrocketWireGuard(ir, name)
	default:
		return nil
	}
	if !ok {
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
