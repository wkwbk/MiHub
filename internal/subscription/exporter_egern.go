package subscription

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/wkwbk/MiHub/internal/core"
)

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

func buildEgernTrojan(ir *core.NodeIR, name, server, password string, tr *core.NodeIRTransport, tls *core.NodeIRTls) *OrderedMap {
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
}

func buildEgernVLESS(ir *core.NodeIR, name, server, uuid string, auth *core.NodeIRAuth) *OrderedMap {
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
}

func buildEgernVMess(ir *core.NodeIR, name, server, uuid string, auth *core.NodeIRAuth) *OrderedMap {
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
}

func buildEgernSS(ir *core.NodeIR, name, server, password string, auth *core.NodeIRAuth, tls *core.NodeIRTls, pp map[string]any) *OrderedMap {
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
}

func buildEgernHysteria2(ir *core.NodeIR, name, server, password string, tls *core.NodeIRTls, pp map[string]any) *OrderedMap {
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
}

func buildEgernTUIC(ir *core.NodeIR, name, server, uuid, password string, tls *core.NodeIRTls, pp map[string]any) *OrderedMap {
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
}

func buildEgernAnyTLS(ir *core.NodeIR, name, server, password string, tls *core.NodeIRTls) *OrderedMap {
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
}

func buildEgernWireGuard(ir *core.NodeIR, name, server string, auth *core.NodeIRAuth, pp map[string]any) *OrderedMap {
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
		return buildEgernTrojan(ir, name, server, password, tr, tls)
	case "vless":
		return buildEgernVLESS(ir, name, server, uuid, auth)
	case "vmess":
		return buildEgernVMess(ir, name, server, uuid, auth)
	case "ss":
		return buildEgernSS(ir, name, server, password, auth, tls, pp)
	case "hysteria2":
		return buildEgernHysteria2(ir, name, server, password, tls, pp)
	case "tuic":
		return buildEgernTUIC(ir, name, server, uuid, password, tls, pp)
	case "anytls":
		return buildEgernAnyTLS(ir, name, server, password, tls)
	case "wireguard":
		return buildEgernWireGuard(ir, name, server, auth, pp)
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
