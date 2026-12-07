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
	}

	protoBy := make(map[string]ProtocolCapability, len(protos))
	for _, p := range protos {
		protoBy[p.ID] = p
	}

	return &singboxDriver{
		desc: CoreDescriptor{
			ID:            CoreSingbox,
			Name:          "sing-box",
			Description:   "Hysteria2 / TUIC v5 / AnyTLS / VLESS / Trojan / SS2022",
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
	case "hysteria2", "tuic", "anytls":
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
