package cores

import (
	"strings"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/agent/singboxcfg"
	"github.com/wkwbk/MiHub/internal/agent/xraycfg"
)

type singboxDriver struct {
	desc    CoreDescriptor
	protoBy map[string]ProtocolCapability
	presets []InboundPresetDescriptor
}

func newSingboxDriver() *singboxDriver {
	protos := []ProtocolCapability{
		{
			ID:                    "hysteria2",
			Label:                 "Hysteria2",
			Category:              "quic",
			ProtocolSection:       "hysteria2",
			CanTransport:          false,
			AllowedNetworks:       []string{"udp"},
			DefaultNetwork:        "udp",
			CanSecurity:           true,
			AllowedSecurities:     []string{"tls"},
			DefaultSecurity:       "tls",
			CanSniffing:           false,
			SupportsSelfSignedTls: true,
			SupportsPortHopping:   true,
			UsesPassword:          true,
			DefaultPort:           8443,
			DefaultAlpn:           []string{"h3"},
		},
		{
			ID:                    "tuic",
			Label:                 "TUIC v5",
			Category:              "quic",
			ProtocolSection:       "tuic",
			CanTransport:          false,
			AllowedNetworks:       []string{"udp"},
			DefaultNetwork:        "udp",
			CanSecurity:           true,
			AllowedSecurities:     []string{"tls"},
			DefaultSecurity:       "tls",
			CanSniffing:           false,
			SupportsSelfSignedTls: true,
			UsesUUID:              true,
			UsesPassword:          true,
			DefaultPort:           9443,
			DefaultAlpn:           []string{"h3"},
		},
		{
			ID:                    "anytls",
			Label:                 "AnyTLS",
			Category:              "proxy",
			CanTransport:          false,
			AllowedNetworks:       []string{"tcp"},
			DefaultNetwork:        "tcp",
			CanSecurity:           true,
			AllowedSecurities:     []string{"tls"},
			DefaultSecurity:       "tls",
			CanSniffing:           false,
			SupportsSniMux:        true,
			SupportsSelfSignedTls: true,
			UsesPassword:          true,
			DefaultPort:           10443,
			DefaultAlpn:           []string{"h2", "http/1.1"},
		},
		{
			ID:                    "naive",
			Label:                 "NaiveProxy",
			Category:              "proxy",
			CanTransport:          false,
			AllowedNetworks:       []string{"tcp"},
			DefaultNetwork:        "tcp",
			CanSecurity:           true,
			AllowedSecurities:     []string{"tls"},
			DefaultSecurity:       "tls",
			CanSniffing:           false,
			SupportsSniMux:        true,
			SupportsSelfSignedTls: true,
			UsesPassword:          true,
			DefaultPort:           443,
			DefaultAlpn:           []string{"h2", "http/1.1"},
			Fields: []FieldSchema{
				{
					Key:     "network",
					Label:   "监听传输 (network)",
					Type:    "select",
					Default: "tcp",
					Options: []FieldOption{
						{Value: "tcp", Label: "仅 TCP（HTTP/2，最稳）"},
						{Value: "", Label: "TCP + UDP（HTTP/2 + QUIC HTTP/3）"},
						{Value: "udp", Label: "仅 UDP（QUIC HTTP/3）"},
					},
				},
				{
					Key:     "quicCongestionControl",
					Label:   "QUIC 拥塞控制",
					Type:    "select",
					Default: "bbr",
					Options: []FieldOption{
						{Value: "bbr", Label: "BBR（推荐）"},
						{Value: "cubic", Label: "CUBIC"},
						{Value: "reno", Label: "Reno"},
					},
					VisibleWhen: &FieldCondition{Key: "network", Values: []string{"", "udp"}},
				},
			},
		},
		{
			ID:                "shadowtls",
			Label:             "ShadowTLS v3",
			Category:          "proxy",
			CanTransport:      false,
			AllowedNetworks:   []string{"tcp"},
			DefaultNetwork:    "tcp",
			CanSecurity:       false,
			AllowedSecurities: []string{"none"},
			DefaultSecurity:   "none",
			CanSniffing:       false,
			UsesPassword:      true,
			DefaultPort:       443,
			Fields: []FieldSchema{
				{
					Key:      "version",
					Label:    "协议版本 (version)",
					Type:     "select",
					Required: true,
					Default:  "3",
					Options: []FieldOption{
						{Value: "3", Label: "v3（推荐，支持多用户与严格模式）"},
						{Value: "2", Label: "v2"},
						{Value: "1", Label: "v1"},
					},
				},
				{
					Key:         "handshakeServer",
					Label:       "伪装握手域名 (handshake)",
					Type:        "text",
					Required:    true,
					Monospace:   true,
					Default:     "www.microsoft.com",
					Placeholder: "www.microsoft.com",
				},
				{
					Key:         "handshakePort",
					Label:       "伪装握手端口",
					Type:        "number",
					Default:     443,
					Placeholder: "443",
				},
				{
					Key:         "strictMode",
					Label:       "严格模式 (strict_mode)",
					Type:        "switch",
					Default:     true,
					Help:        "要求伪装目标必须支持 TLS 1.3，防止降级探测（仅 v3）",
					VisibleWhen: &FieldCondition{Key: "version", Values: []string{"3"}},
				},
				{
					Key:     "wildcardSni",
					Label:   "通配 SNI (wildcard_sni)",
					Type:    "select",
					Default: "off",
					Options: []FieldOption{
						{Value: "off", Label: "关闭 (off)"},
						{Value: "authed", Label: "仅认证连接 (authed)"},
						{Value: "all", Label: "全部允许 (all)"},
					},
					VisibleWhen: &FieldCondition{Key: "version", Values: []string{"2", "3"}},
				},
				{
					Key:         "detour",
					Label:       "下游入站 Tag (detour)",
					Type:        "text",
					Monospace:   true,
					Placeholder: "可选，如 shadowsocks-24447（串联本地 SS 入站）",
				},
			},
		},
		{
			ID:                "snell",
			Label:             "Snell (v5/v6)",
			Category:          "proxy",
			CanTransport:      false,
			AllowedNetworks:   []string{"tcp"},
			DefaultNetwork:    "tcp",
			CanSecurity:       false,
			AllowedSecurities: []string{"none"},
			DefaultSecurity:   "none",
			CanSniffing:       false,
			UsesPassword:      true,
			DefaultPort:       24455,
			Fields: []FieldSchema{
				{
					Key:      "version",
					Label:    "Snell 版本",
					Type:     "select",
					Required: true,
					Default:  "5",
					Options: []FieldOption{
						{Value: "5", Label: "Snell v5"},
						{Value: "6", Label: "Snell v6"},
					},
				},
				{
					Key:         "psk",
					Label:       "预共享密钥 (PSK)",
					Type:        "text",
					Monospace:   true,
					Placeholder: "留空自动生成随机 PSK",
				},
				{
					Key:     "obfsMode",
					Label:   "混淆模式 (obfs_mode)",
					Type:    "select",
					Default: "none",
					Options: []FieldOption{
						{Value: "none", Label: "无混淆 (none)"},
						{Value: "http", Label: "HTTP 混淆 (http)"},
						{Value: "tls", Label: "TLS 混淆 (tls)"},
					},
					VisibleWhen: &FieldCondition{Key: "version", Values: []string{"5"}},
				},
				{
					Key:     "v6Mode",
					Label:   "Snell v6 模式 (mode)",
					Type:    "select",
					Default: "default",
					Options: []FieldOption{
						{Value: "default", Label: "默认 (default)"},
						{Value: "unshaped", Label: "无整形 (unshaped)"},
						{Value: "unsafe-raw", Label: "原始模式 (unsafe-raw)"},
					},
					VisibleWhen: &FieldCondition{Key: "version", Values: []string{"6"}},
				},
			},
		},
		{
			ID:                    "vless",
			Label:                 "VLESS",
			Category:              "proxy",
			CanTransport:          true,
			AllowedNetworks:       []string{"tcp", "ws", "grpc", "httpupgrade"},
			DefaultNetwork:        "tcp",
			CanSecurity:           true,
			AllowedSecurities:     []string{"none", "tls", "reality"},
			DefaultSecurity:       "reality",
			CanSniffing:           false,
			SupportsFlow:          true,
			SupportsSniMux:        true,
			SupportsSelfSignedTls: true,
			UsesUUID:              true,
			DefaultPort:           24443,
			DefaultAlpn:           []string{"h2", "http/1.1"},
		},
		{
			ID:                    "vmess",
			Label:                 "VMess",
			Category:              "proxy",
			CanTransport:          true,
			AllowedNetworks:       []string{"tcp", "ws", "grpc", "httpupgrade"},
			DefaultNetwork:        "tcp",
			CanSecurity:           true,
			AllowedSecurities:     []string{"none", "tls"},
			DefaultSecurity:       "none",
			CanSniffing:           false,
			SupportsSniMux:        true,
			SupportsSelfSignedTls: true,
			UsesUUID:              true,
			DefaultPort:           24445,
			DefaultAlpn:           []string{"h2", "http/1.1"},
		},
		{
			ID:                    "trojan",
			Label:                 "Trojan",
			Category:              "proxy",
			CanTransport:          true,
			AllowedNetworks:       []string{"tcp", "ws", "grpc", "httpupgrade"},
			DefaultNetwork:        "tcp",
			CanSecurity:           true,
			AllowedSecurities:     []string{"none", "tls", "reality"},
			DefaultSecurity:       "tls",
			CanSniffing:           false,
			SupportsSniMux:        true,
			SupportsSelfSignedTls: true,
			UsesPassword:          true,
			DefaultPort:           24446,
			DefaultAlpn:           []string{"h2", "http/1.1"},
		},
		{
			ID:                "shadowsocks",
			Label:             "Shadowsocks / SS2022",
			Category:          "proxy",
			ProtocolSection:   "shadowsocks",
			CanTransport:      false,
			AllowedNetworks:   []string{"tcp"},
			DefaultNetwork:    "tcp",
			CanSecurity:       false,
			AllowedSecurities: []string{"none"},
			DefaultSecurity:   "none",
			CanSniffing:       false,
			UsesPassword:      true,
			DefaultPort:       24447,
		},
		{
			ID:                "mixed",
			Label:             "Mixed (SOCKS + HTTP)",
			Category:          "local",
			ProtocolSection:   "mixed",
			CanTransport:      false,
			AllowedNetworks:   []string{"tcp"},
			DefaultNetwork:    "tcp",
			CanSecurity:       false,
			AllowedSecurities: []string{"none"},
			DefaultSecurity:   "none",
			CanSniffing:       false,
			Clientless:        true,
			DefaultPort:       1080,
		},
		{
			ID:                "http",
			Label:             "HTTP Proxy",
			Category:          "local",
			ProtocolSection:   "http",
			CanTransport:      false,
			AllowedNetworks:   []string{"tcp"},
			DefaultNetwork:    "tcp",
			CanSecurity:       false,
			AllowedSecurities: []string{"none"},
			DefaultSecurity:   "none",
			CanSniffing:       false,
			Clientless:        true,
			DefaultPort:       8080,
		},
		{
			ID:                "wireguard",
			Label:             "WireGuard",
			Category:          "tunnel",
			ProtocolSection:   "wireguard",
			CanTransport:      false,
			AllowedNetworks:   []string{"udp"},
			DefaultNetwork:    "udp",
			CanSecurity:       false,
			AllowedSecurities: []string{"none"},
			DefaultSecurity:   "none",
			CanSniffing:       false,
			Clientless:        true,
			DefaultPort:       51820,
		},
		{
			ID:                "direct",
			Label:             "Direct 端口转发",
			Category:          "tunnel",
			CanTransport:      false,
			AllowedNetworks:   []string{"tcp"},
			DefaultNetwork:    "tcp",
			CanSecurity:       false,
			AllowedSecurities: []string{"none"},
			DefaultSecurity:   "none",
			CanSniffing:       false,
			Clientless:        true,
			DefaultPort:       12345,
			Fields: []FieldSchema{
				{
					Key:         "overrideAddress",
					Label:       "目标地址 (override_address)",
					Type:        "text",
					Required:    true,
					Monospace:   true,
					Placeholder: "如 1.2.3.4 或 target.example.com",
				},
				{
					Key:         "overridePort",
					Label:       "目标端口 (override_port)",
					Type:        "number",
					Required:    true,
					Default:     443,
					Placeholder: "443",
				},
				{
					Key:     "network",
					Label:   "转发协议 (network)",
					Type:    "select",
					Default: "",
					Options: []FieldOption{
						{Value: "", Label: "TCP + UDP（默认）"},
						{Value: "tcp", Label: "仅 TCP"},
						{Value: "udp", Label: "仅 UDP"},
					},
				},
			},
		},
		{
			ID:                "tailscale",
			Label:             "Tailscale",
			Category:          "tunnel",
			CanTransport:      false,
			AllowedNetworks:   []string{"udp"},
			DefaultNetwork:    "udp",
			CanSecurity:       false,
			AllowedSecurities: []string{"none"},
			DefaultSecurity:   "none",
			CanSniffing:       false,
			Clientless:        true,
			DefaultPort:       41641,
			Fields: []FieldSchema{
				{
					Key:         "authKey",
					Label:       "Auth Key",
					Type:        "password",
					Monospace:   true,
					Placeholder: "tskey-auth-...",
					Help:        "Tailscale / Headscale 预认证密钥，用于无人值守自动加入组网",
				},
				{
					Key:         "hostname",
					Label:       "节点主机名 (hostname)",
					Type:        "text",
					Monospace:   true,
					Placeholder: "mihub-exit-01（留空使用 Tag）",
				},
				{
					Key:         "controlUrl",
					Label:       "控制面地址 (control_url)",
					Type:        "text",
					Monospace:   true,
					Placeholder: "留空使用官方 Tailscale；自建 Headscale 填 https://hs.example.com",
				},
				{
					Key:         "stateDirectory",
					Label:       "状态存储目录",
					Type:        "text",
					Monospace:   true,
					Placeholder: "留空默认 ./tailscale/<tag>",
				},
				{
					Key:     "advertiseExitNode",
					Label:   "广播为 Exit Node",
					Type:    "switch",
					Default: true,
					Help:    "允许 Tailnet 内其他设备把本节点作为全局出口",
				},
				{
					Key:         "advertiseRoutes",
					Label:       "广播子网路由 (CIDR)",
					Type:        "text",
					Monospace:   true,
					Placeholder: "可选，逗号分隔如 10.0.0.0/24,192.168.1.0/24",
				},
				{
					Key:     "acceptRoutes",
					Label:   "接受对端子网路由",
					Type:    "switch",
					Default: false,
				},
				{
					Key:     "ephemeral",
					Label:   "临时节点 (ephemeral)",
					Type:    "switch",
					Default: false,
					Help:    "节点离线后自动从 Tailnet 设备列表移除",
				},
			},
		},
		{
			ID:                    "masque",
			Label:                 "MASQUE",
			Category:              "tunnel",
			CanTransport:          false,
			AllowedNetworks:       []string{"udp"},
			DefaultNetwork:        "udp",
			CanSecurity:           true,
			AllowedSecurities:     []string{"tls"},
			DefaultSecurity:       "tls",
			CanSniffing:           false,
			SupportsSelfSignedTls: true,
			UsesPassword:          true,
			DefaultPort:           443,
			DefaultAlpn:           []string{"h3", "h2"},
			Fields: []FieldSchema{
				{
					Key:         "address",
					Label:       "虚拟隧道网段 (CIDR)",
					Type:        "text",
					Required:    true,
					Monospace:   true,
					Default:     "10.0.0.1/24",
					Placeholder: "10.0.0.1/24（多段逗号分隔）",
				},
				{
					Key:         "path",
					Label:       "MASQUE Path",
					Type:        "text",
					Monospace:   true,
					Default:     "/.well-known/masque/ip/{target}/{ipproto}/",
					Placeholder: "/.well-known/masque/ip/{target}/{ipproto}/",
				},
				{
					Key:         "versions",
					Label:       "HTTP 版本 (version)",
					Type:        "text",
					Monospace:   true,
					Default:     "1,2,3",
					Placeholder: "1,2,3（可选 1, 2, 3 逗号分隔）",
				},
				{
					Key:         "advertiseRoutes",
					Label:       "广播路由 (CIDR)",
					Type:        "text",
					Monospace:   true,
					Placeholder: "可选，逗号分隔如 0.0.0.0/0,::/0",
				},
			},
		},
	}

	protoBy := make(map[string]ProtocolCapability, len(protos))
	for _, p := range protos {
		protoBy[p.ID] = p
	}

	return &singboxDriver{
		desc: CoreDescriptor{
			ID:            CoreSingbox,
			Name:          "sing-box",
			Description:   "Hysteria2 / TUIC / AnyTLS / Naive / ShadowTLS / Snell / WireGuard / Tailscale / MASQUE",
			OnDemand:      true,
			ReservedPorts: []int{10086},
			Protocols:     protos,
		},
		protoBy: protoBy,
		presets: []InboundPresetDescriptor{
			{
				ID:          "hysteria2",
				Label:       "Hysteria2",
				Core:        CoreSingbox,
				Protocol:    "hysteria2",
				Network:     "udp",
				Security:    "tls",
				DefaultPort: 8443,
				CertMode:    "selfsigned",
				Defaults: map[string]any{
					"tlsServerName":    "bing.com",
					"tlsAlpn":          "h3",
					"tlsAllowInsecure": true,
				},
			},
			{
				ID:          "tuic",
				Label:       "TUIC v5",
				Core:        CoreSingbox,
				Protocol:    "tuic",
				Network:     "udp",
				Security:    "tls",
				DefaultPort: 9443,
				CertMode:    "selfsigned",
				Defaults: map[string]any{
					"tlsServerName":         "bing.com",
					"tlsAlpn":               "h3",
					"tlsAllowInsecure":      true,
					"tuicCongestionControl": "bbr",
					"tuicZeroRttHandshake":  false,
				},
			},
			{
				ID:          "anytls",
				Label:       "AnyTLS",
				Core:        CoreSingbox,
				Protocol:    "anytls",
				Network:     "tcp",
				Security:    "tls",
				DefaultPort: 10443,
				CertMode:    "selfsigned",
				Defaults: map[string]any{
					"tlsServerName":    "bing.com",
					"tlsAlpn":          "h2,http/1.1",
					"tlsAllowInsecure": true,
				},
			},
			{
				ID:          "singbox-vless-reality",
				Label:       "VLESS + REALITY (sing-box)",
				Core:        CoreSingbox,
				Protocol:    "vless",
				Network:     "tcp",
				Security:    "reality",
				DefaultPort: 24453,
				CertMode:    "none",
				Defaults: map[string]any{
					"realityDest":        "www.microsoft.com:443",
					"realityServerNames": "www.microsoft.com",
					"realityFingerprint": "chrome",
					"realitySpiderX":     "/",
				},
			},
		},
	}
}

func (d *singboxDriver) ID() string                         { return CoreSingbox }
func (d *singboxDriver) Order() int                         { return 20 }
func (d *singboxDriver) Descriptor() CoreDescriptor         { return d.desc }
func (d *singboxDriver) Presets() []InboundPresetDescriptor { return d.presets }
func (d *singboxDriver) Transports() []TransportDescriptor  { return nil }

func (d *singboxDriver) SupportsProtocol(proto string) (ProtocolCapability, bool) {
	c, ok := d.protoBy[strings.ToLower(strings.TrimSpace(proto))]
	return c, ok
}

func (d *singboxDriver) RenderConfig(ctx RenderContext) (string, error) {
	return singboxcfg.RenderSingboxConfigFullAt(ctx.Inbounds, ctx.Outbounds, ctx.Rules, ctx.Balancers, ctx.Observatory, ctx.NowMs)
}

func (d *singboxDriver) BuildClientShareLink(ib protocol.InboundSpec, client protocol.ClientSpec, publicHost string) string {
	switch strings.ToLower(strings.TrimSpace(ib.Protocol)) {
	case "hysteria2", "tuic", "anytls", "naive", "snell", "shadowtls":
		return singboxcfg.BuildClientShareLink(ib, client, publicHost)
	default:
		// Standard URI protocols (vless://, vmess://, trojan://, ss://) share the exact same client URI format.
		return xraycfg.BuildClientShareLink(ib, client, publicHost)
	}
}

func (d *singboxDriver) BuildStandaloneShareLink(ib protocol.InboundSpec, publicHost string) string {
	return xraycfg.BuildStandaloneShareLink(ib, publicHost)
}

func init() {
	Register(newSingboxDriver())
}
