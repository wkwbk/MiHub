package xraycfg

import (
	"fmt"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/core"
)

// ImportOutboundFromURI converts a proxy URI (vless://, vmess://, trojan://, ss://, socks://, socks5://, http://, https://)
// into a declarative Xray OutboundSpec for chain proxying (中转 -> 落地).
func ImportOutboundFromURI(rawURI, customTag, customRemark string) (*protocol.OutboundSpec, error) {
	trimmed := strings.TrimSpace(rawURI)
	if trimmed == "" {
		return nil, fmt.Errorf("sourceUri is required")
	}
	sepIdx := strings.Index(trimmed, "://")
	if sepIdx <= 0 {
		return nil, fmt.Errorf("invalid URI: missing scheme")
	}
	rawScheme := strings.ToLower(strings.TrimSpace(trimmed[:sepIdx]))
	switch rawScheme {
	case "vless", "vmess", "trojan", "ss", "socks", "socks5", "socks5-tls", "http", "https":
	default:
		return nil, fmt.Errorf("unsupported outbound URI scheme %q (use vless, vmess, trojan, ss, socks5, http)", rawScheme)
	}

	ir := core.ParseURLToNodeIRRaw(trimmed)
	if ir == nil || ir.Server == "" || ir.Port <= 0 {
		return nil, fmt.Errorf("URI missing valid host or port")
	}

	rawID, err := GenerateUUIDv4()
	if err != nil {
		return nil, err
	}
	id := "ob-" + rawID[:8]
	tag := strings.TrimSpace(customTag)
	if tag == "" {
		tag = fmt.Sprintf("chain-%s-%s", rawScheme, rawID[:4])
	}

	remark := strings.TrimSpace(customRemark)
	if remark == "" {
		if strings.EqualFold(ir.Protocol, "vmess") {
			remark = strings.TrimSpace(ir.Name)
		} else {
			remark = strings.TrimSpace(core.ExtractName(trimmed))
		}
	}
	if remark == "" {
		remark = tag
	}

	auth := ir.Auth
	if auth == nil {
		auth = &core.NodeIRAuth{}
	}
	stream := nodeIRToOutboundStreamSettings(ir, trimmed)
	netType := "tcp"
	if stream != nil && stream.Network != "" {
		netType = stream.Network
	}

	var settings map[string]any
	var proto string

	switch strings.ToLower(strings.TrimSpace(ir.Protocol)) {
	case "vless":
		proto = "vless"
		userObj := map[string]any{
			"id":         auth.UUID,
			"encryption": defaultIfEmpty(auth.Encryption, "none"),
		}
		if flow := strings.TrimSpace(auth.Flow); flow != "" && netType == "tcp" {
			userObj["flow"] = flow
		}
		settings = map[string]any{
			"vnext": []map[string]any{
				{
					"address": ir.Server,
					"port":    ir.Port,
					"users":   []map[string]any{userObj},
				},
			},
		}

	case "vmess":
		proto = "vmess"
		settings = map[string]any{
			"vnext": []map[string]any{
				{
					"address": ir.Server,
					"port":    ir.Port,
					"users": []map[string]any{
						{"id": auth.UUID, "security": defaultIfEmpty(auth.Cipher, "auto")},
					},
				},
			},
		}

	case "trojan":
		proto = "trojan"
		settings = map[string]any{
			"servers": []map[string]any{
				{
					"address":  ir.Server,
					"port":     ir.Port,
					"password": auth.Password,
				},
			},
		}

	case "ss":
		proto = "shadowsocks"
		stream = nil
		if strings.TrimSpace(auth.Cipher) == "" {
			return nil, fmt.Errorf("shadowsocks URI missing cipher method")
		}
		settings = map[string]any{
			"servers": []map[string]any{
				{
					"address":  ir.Server,
					"port":     ir.Port,
					"method":   auth.Cipher,
					"password": auth.Password,
				},
			},
		}

	case "socks5":
		proto = "socks"
		if ir.TLS == nil || !ir.TLS.Enabled {
			stream = nil
		}
		srv := map[string]any{
			"address": ir.Server,
			"port":    ir.Port,
		}
		if auth.Username != "" || auth.Password != "" {
			srv["users"] = []map[string]any{
				{"user": auth.Username, "pass": auth.Password},
			}
		}
		settings = map[string]any{
			"servers": []map[string]any{srv},
		}

	case "http", "https":
		proto = "http"
		if strings.ToLower(strings.TrimSpace(ir.Protocol)) != "https" && (ir.TLS == nil || !ir.TLS.Enabled) {
			stream = nil
		}
		srv := map[string]any{
			"address": ir.Server,
			"port":    ir.Port,
		}
		if auth.Username != "" || auth.Password != "" {
			srv["users"] = []map[string]any{
				{"user": auth.Username, "pass": auth.Password},
			}
		}
		settings = map[string]any{
			"servers": []map[string]any{srv},
		}

	default:
		return nil, fmt.Errorf("unsupported outbound URI scheme %q (use vless, vmess, trojan, ss, socks5, http)", ir.Protocol)
	}

	return &protocol.OutboundSpec{
		ID:             id,
		Tag:            tag,
		Remark:         remark,
		Protocol:       proto,
		SourceURI:      trimmed,
		Settings:       settings,
		StreamSettings: stream,
		CreatedAt:      time.Now().UTC().Format(time.RFC3339),
	}, nil
}

func nodeIRToOutboundStreamSettings(ir *core.NodeIR, rawURI string) *protocol.StreamSettings {
	if ir == nil {
		return nil
	}
	netType := "tcp"
	if ir.Transport != nil {
		netType = strings.ToLower(defaultIfEmpty(ir.Transport.Type, "tcp"))
	}
	if netType == "splithttp" {
		netType = "xhttp"
	}

	sec := "none"
	if ir.TLS != nil {
		if s := strings.ToLower(strings.TrimSpace(ir.TLS.Security)); s != "" {
			sec = s
		} else if ir.TLS.Enabled {
			sec = "tls"
		}
	}

	stream := &protocol.StreamSettings{
		Network:  netType,
		Security: sec,
	}

	trHost := extractNodeIRTransportHost(ir.Transport)
	trPath := ""
	if ir.Transport != nil {
		trPath = ir.Transport.Path
	}

	switch netType {
	case "ws":
		stream.WSSettings = &protocol.WSSettings{
			Path: defaultIfEmpty(trPath, "/"),
			Host: trHost,
		}
	case "grpc":
		if ir.Transport != nil {
			stream.GRPCSettings = &protocol.GRPCSettings{
				ServiceName: ir.Transport.ServiceName,
				Authority:   ir.Transport.Authority,
				MultiMode:   strings.EqualFold(ir.Transport.Mode, "multi"),
			}
		}
	case "xhttp":
		mode := "auto"
		if ir.Transport != nil {
			mode = defaultIfEmpty(ir.Transport.Mode, "auto")
		}
		stream.XHTTPSettings = &protocol.XHTTPSettings{
			Path: defaultIfEmpty(trPath, "/"),
			Host: trHost,
			Mode: mode,
		}
	case "httpupgrade":
		stream.HTTPUpgradeSettings = &protocol.HTTPUpgradeSettings{
			Path: defaultIfEmpty(trPath, "/"),
			Host: trHost,
		}
	}

	switch sec {
	case "tls":
		var sni string
		var alpn []string
		var fp, ech string
		var allowInsecure bool
		if ir.TLS != nil {
			if ir.TLS.SNI != nil {
				sni = strings.TrimSpace(*ir.TLS.SNI)
			}
			if len(ir.TLS.ALPN) > 0 {
				alpn = append([]string(nil), ir.TLS.ALPN...)
			}
			fp = strings.TrimSpace(ir.TLS.ClientFingerprint)
			allowInsecure = ir.TLS.SkipCertVerify != nil && *ir.TLS.SkipCertVerify
			if ir.TLS.ECH != nil {
				ech = firstNonEmptyStr(ir.TLS.ECH.QueryServerName, ir.TLS.ECH.Config)
			}
		}
		if sni == "" && strings.EqualFold(ir.Protocol, "vmess") {
			sni = trHost
		}
		if len(alpn) == 0 && !strings.EqualFold(ir.Protocol, "vmess") {
			if rawAlpn := strings.TrimSpace(core.ParseQueryParams(rawURI).GetOr("alpn")); rawAlpn != "" {
				for _, a := range strings.Split(rawAlpn, ",") {
					if t := strings.TrimSpace(a); t != "" {
						alpn = append(alpn, t)
					}
				}
			}
		}
		stream.TLSSettings = &protocol.TLSSettings{
			ServerName:    sni,
			ALPN:          alpn,
			Fingerprint:   fp,
			AllowInsecure: allowInsecure,
			ECHConfigList: ech,
		}
	case "reality":
		var serverNames []string
		var shortIds []string
		var pbk, fp, spx, pqv string
		if ir.TLS != nil {
			if ir.TLS.SNI != nil && strings.TrimSpace(*ir.TLS.SNI) != "" {
				serverNames = []string{strings.TrimSpace(*ir.TLS.SNI)}
			}
			fp = strings.TrimSpace(ir.TLS.ClientFingerprint)
			if r := ir.TLS.Reality; r != nil {
				pbk = r.PublicKey
				if sid := strings.TrimSpace(r.ShortID); sid != "" {
					shortIds = []string{sid}
				}
				spx = r.SpiderX
				pqv = r.Mldsa65Verify
			}
		}
		stream.RealitySettings = &protocol.RealitySettings{
			ServerNames:   serverNames,
			PublicKey:     pbk,
			ShortIds:      shortIds,
			Fingerprint:   defaultIfEmpty(fp, "chrome"),
			SpiderX:       spx,
			MLDSA65Verify: pqv,
		}
	}

	return stream
}

func extractNodeIRTransportHost(tr *core.NodeIRTransport) string {
	if tr == nil {
		return ""
	}
	switch hv := tr.Host.(type) {
	case string:
		if strings.TrimSpace(hv) != "" {
			return strings.TrimSpace(hv)
		}
	case []string:
		if len(hv) > 0 && strings.TrimSpace(hv[0]) != "" {
			return strings.TrimSpace(hv[0])
		}
	case []any:
		if len(hv) > 0 {
			if s, ok := hv[0].(string); ok && strings.TrimSpace(s) != "" {
				return strings.TrimSpace(s)
			}
		}
	}
	for k, v := range tr.Headers {
		if strings.EqualFold(k, "host") {
			if s, ok := v.(string); ok {
				return strings.TrimSpace(s)
			}
		}
	}
	return ""
}

// BuildWireGuardOutbound creates an Xray WireGuard outbound (for WARP / WireGuard exit).
func BuildWireGuardOutbound(
	tag, remark, secretKey, localAddress, peerPublicKey, endpoint string,
	reserved []int,
	mtu int,
) protocol.OutboundSpec {
	if tag == "" {
		tag = "warp"
	}
	if remark == "" {
		remark = "Cloudflare WARP"
	}
	if endpoint == "" {
		endpoint = "engage.cloudflareclient.com:2408"
	}
	if mtu <= 0 {
		mtu = 1280
	}
	addrs := []string{"172.16.0.2/32"}
	if strings.TrimSpace(localAddress) != "" {
		addrs = nil
		for _, a := range strings.Split(localAddress, ",") {
			if t := strings.TrimSpace(a); t != "" {
				addrs = append(addrs, t)
			}
		}
	}
	peer := map[string]any{
		"publicKey": peerPublicKey,
		"endpoint":  endpoint,
	}
	settings := map[string]any{
		"secretKey": secretKey,
		"address":   addrs,
		"peers":     []map[string]any{peer},
		"mtu":       mtu,
	}
	if len(reserved) == 3 {
		settings["reserved"] = reserved
	}
	rawID, _ := GenerateUUIDv4()
	id := "ob-" + tag
	if len(rawID) >= 8 {
		id = "ob-" + rawID[:8]
	}
	return protocol.OutboundSpec{
		ID:        id,
		Tag:       tag,
		Remark:    remark,
		Protocol:  "wireguard",
		Settings:  settings,
		CreatedAt: time.Now().UTC().Format(time.RFC3339),
	}
}

// BuildOutboundStreamSettings renders client-side Xray outbound streamSettings.
// Unlike inbound realitySettings (privateKey/dest/serverNames/shortIds), outbound
// realitySettings expects serverName, fingerprint, publicKey, shortId, and spiderX.
func BuildOutboundStreamSettings(stream *protocol.StreamSettings) map[string]any {
	if stream == nil {
		return nil
	}
	netType := strings.ToLower(strings.TrimSpace(stream.Network))
	if netType == "" {
		netType = "tcp"
	}
	sec := strings.ToLower(strings.TrimSpace(stream.Security))
	if sec == "" {
		sec = "none"
	}

	out := map[string]any{
		"network":  netType,
		"security": sec,
	}

	switch netType {
	case "ws":
		ws := map[string]any{"path": "/"}
		if stream.WSSettings != nil {
			if stream.WSSettings.Path != "" {
				ws["path"] = stream.WSSettings.Path
			}
			if stream.WSSettings.Host != "" {
				ws["host"] = stream.WSSettings.Host
				ws["headers"] = map[string]any{"Host": stream.WSSettings.Host}
			}
		}
		out["wsSettings"] = ws

	case "grpc":
		grpc := map[string]any{"serviceName": ""}
		if stream.GRPCSettings != nil {
			grpc["serviceName"] = stream.GRPCSettings.ServiceName
			grpc["multiMode"] = stream.GRPCSettings.MultiMode
		}
		out["grpcSettings"] = grpc

	case "xhttp":
		xhttp := map[string]any{"path": "/", "mode": "auto"}
		if stream.XHTTPSettings != nil {
			if stream.XHTTPSettings.Path != "" {
				xhttp["path"] = stream.XHTTPSettings.Path
			}
			if stream.XHTTPSettings.Host != "" {
				xhttp["host"] = stream.XHTTPSettings.Host
			}
			if stream.XHTTPSettings.Mode != "" {
				xhttp["mode"] = stream.XHTTPSettings.Mode
			}
		}
		out["xhttpSettings"] = xhttp

	case "httpupgrade":
		hu := map[string]any{"path": "/"}
		if stream.HTTPUpgradeSettings != nil {
			if stream.HTTPUpgradeSettings.Path != "" {
				hu["path"] = stream.HTTPUpgradeSettings.Path
			}
			if stream.HTTPUpgradeSettings.Host != "" {
				hu["host"] = stream.HTTPUpgradeSettings.Host
			}
		}
		out["httpupgradeSettings"] = hu
	}

	switch sec {
	case "tls":
		tlsCfg := map[string]any{}
		if stream.TLSSettings != nil {
			if stream.TLSSettings.ServerName != "" {
				tlsCfg["serverName"] = stream.TLSSettings.ServerName
			}
			if len(stream.TLSSettings.ALPN) > 0 {
				tlsCfg["alpn"] = stream.TLSSettings.ALPN
			}
			if strings.TrimSpace(stream.TLSSettings.Fingerprint) != "" {
				tlsCfg["fingerprint"] = strings.TrimSpace(stream.TLSSettings.Fingerprint)
			}
			if stream.TLSSettings.AllowInsecure {
				tlsCfg["allowInsecure"] = true
			}
			if strings.TrimSpace(stream.TLSSettings.ECHConfigList) != "" {
				tlsCfg["echConfigList"] = strings.TrimSpace(stream.TLSSettings.ECHConfigList)
			}
		}
		out["tlsSettings"] = tlsCfg

	case "reality":
		r := stream.RealitySettings
		realityCfg := map[string]any{
			"fingerprint": "chrome",
		}
		if r != nil {
			if len(r.ServerNames) > 0 && r.ServerNames[0] != "" {
				realityCfg["serverName"] = r.ServerNames[0]
			}
			if r.Fingerprint != "" {
				realityCfg["fingerprint"] = r.Fingerprint
			}
			if r.PublicKey != "" {
				realityCfg["publicKey"] = r.PublicKey
			}
			if len(r.ShortIds) > 0 && r.ShortIds[0] != "" {
				realityCfg["shortId"] = r.ShortIds[0]
			}
			if r.SpiderX != "" {
				realityCfg["spiderX"] = r.SpiderX
			}
		}
		out["realitySettings"] = realityCfg
	}

	return out
}

func defaultIfEmpty(val, fallback string) string {
	if t := strings.TrimSpace(val); t != "" {
		return t
	}
	return fallback
}

func firstNonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}
