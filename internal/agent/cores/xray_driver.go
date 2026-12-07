package cores

import (
	"strings"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/agent/xraycfg"
)

type xrayDriver struct {
	desc    CoreDescriptor
	protoBy map[string]ProtocolCapability
	presets []InboundPresetDescriptor
}

func newXrayDriver() *xrayDriver {
	protos := []ProtocolCapability{
		{
			ID:                "vless",
			Label:             "VLESS",
			Category:          "proxy",
			ProtocolSection:   "vless",
			CanTransport:      true,
			AllowedNetworks:   []string{"tcp", "ws", "grpc", "xhttp", "httpupgrade", "kcp"},
			DefaultNetwork:    "tcp",
			CanSecurity:       true,
			AllowedSecurities: []string{"none", "tls", "reality"},
			DefaultSecurity:   "reality",
			CanSniffing:       true,
			CanSockopt:        true,
			SupportsFallbacks: true,
			SupportsFlow:      true,
			SupportsTestseed:  true,
			SupportsSniMux:    true,
			UsesUUID:          true,
			DefaultPort:       24443,
			DefaultAlpn:       []string{"h2", "http/1.1"},
		},
		{
			ID:                "vmess",
			Label:             "VMess",
			Category:          "proxy",
			CanTransport:      true,
			AllowedNetworks:   []string{"tcp", "ws", "grpc", "httpupgrade", "kcp"},
			DefaultNetwork:    "tcp",
			CanSecurity:       true,
			AllowedSecurities: []string{"none", "tls"},
			DefaultSecurity:   "none",
			CanSniffing:       true,
			CanSockopt:        true,
			SupportsSniMux:    true,
			UsesUUID:          true,
			DefaultPort:       24445,
			DefaultAlpn:       []string{"h2", "http/1.1"},
		},
		{
			ID:                "trojan",
			Label:             "Trojan",
			Category:          "proxy",
			ProtocolSection:   "trojan",
			CanTransport:      true,
			AllowedNetworks:   []string{"tcp", "ws", "grpc", "httpupgrade", "kcp"},
			DefaultNetwork:    "tcp",
			CanSecurity:       true,
			AllowedSecurities: []string{"none", "tls", "reality"},
			DefaultSecurity:   "tls",
			CanSniffing:       true,
			CanSockopt:        true,
			SupportsFallbacks: true,
			SupportsSniMux:    true,
			UsesPassword:      true,
			DefaultPort:       24446,
			DefaultAlpn:       []string{"h2", "http/1.1"},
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
			CanSniffing:       true,
			CanSockopt:        true,
			UsesPassword:      true,
			DefaultPort:       24447,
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
			CanSockopt:        true,
			Clientless:        true,
			DefaultPort:       51820,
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
			CanSniffing:       true,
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
			CanSniffing:       true,
			Clientless:        true,
			DefaultPort:       8080,
		},
		{
			ID:                "dokodemo-door",
			Label:             "Dokodemo-door",
			Category:          "tunnel",
			ProtocolSection:   "dokodemo-door",
			CanTransport:      false,
			AllowedNetworks:   []string{"tcp"},
			DefaultNetwork:    "tcp",
			CanSecurity:       false,
			AllowedSecurities: []string{"none"},
			DefaultSecurity:   "none",
			CanSniffing:       true,
			CanSockopt:        true,
			Clientless:        true,
			DefaultPort:       12345,
		},
	}

	protoBy := make(map[string]ProtocolCapability, len(protos))
	for _, p := range protos {
		protoBy[p.ID] = p
	}

	return &xrayDriver{
		desc: CoreDescriptor{
			ID:            CoreXray,
			Name:          "Xray-core",
			Description:   "XTLS / REALITY / XHTTP / gRPC / mKCP / WireGuard",
			ReservedPorts: []int{10085},
			Protocols:     protos,
		},
		protoBy: protoBy,
		presets: []InboundPresetDescriptor{
			{
				ID:          "reality-vision",
				Label:       "VLESS + REALITY",
				Core:        CoreXray,
				Protocol:    "vless",
				Network:     "tcp",
				Security:    "reality",
				DefaultPort: 24443,
				CertMode:    "none",
				Defaults: map[string]any{
					"realityDest":        "www.microsoft.com:443",
					"realityServerNames": "www.microsoft.com",
					"realityFingerprint": "chrome",
					"realitySpiderX":     "/",
				},
			},
			{
				ID:          "xhttp-reality",
				Label:       "VLESS + XHTTP + REALITY",
				Core:        CoreXray,
				Protocol:    "vless",
				Network:     "xhttp",
				Security:    "reality",
				DefaultPort: 24444,
				CertMode:    "none",
				Defaults: map[string]any{
					"xhttpPath":          "/xhttp",
					"xhttpMode":          "auto",
					"realityDest":        "www.microsoft.com:443",
					"realityServerNames": "www.microsoft.com",
					"realityFingerprint": "chrome",
					"realitySpiderX":     "/",
				},
			},
			{
				ID:          "ws-tls-cf",
				Label:       "VLESS + WS + TLS (CDN)",
				Core:        CoreXray,
				Protocol:    "vless",
				Network:     "ws",
				Security:    "tls",
				DefaultPort: 443,
				CertMode:    "required",
				Defaults: map[string]any{
					"wsPath":           "/ws",
					"tlsAlpn":          "http/1.1",
					"tlsAllowInsecure": false,
				},
			},
			{
				ID:          "httpupgrade-tls-cf",
				Label:       "VLESS + HTTPUpgrade + TLS",
				Core:        CoreXray,
				Protocol:    "vless",
				Network:     "httpupgrade",
				Security:    "tls",
				DefaultPort: 443,
				CertMode:    "required",
				Defaults: map[string]any{
					"httpupgradePath":  "/hu",
					"tlsAlpn":          "http/1.1",
					"tlsAllowInsecure": false,
				},
			},
		},
	}
}

func (d *xrayDriver) ID() string                         { return CoreXray }
func (d *xrayDriver) Order() int                         { return 10 }
func (d *xrayDriver) Descriptor() CoreDescriptor         { return d.desc }
func (d *xrayDriver) Presets() []InboundPresetDescriptor { return d.presets }

func (d *xrayDriver) SupportsProtocol(proto string) (ProtocolCapability, bool) {
	c, ok := d.protoBy[strings.ToLower(strings.TrimSpace(proto))]
	return c, ok
}

func (d *xrayDriver) RenderConfig(ctx RenderContext) (string, error) {
	return xraycfg.RenderXrayConfigFull(ctx.Inbounds, ctx.Outbounds, ctx.Rules, ctx.Balancers, ctx.Observatory, ctx.NowMs)
}

func (d *xrayDriver) BuildClientShareLink(ib protocol.InboundSpec, client protocol.ClientSpec, publicHost string) string {
	return xraycfg.BuildClientShareLink(ib, client, publicHost)
}

func (d *xrayDriver) BuildStandaloneShareLink(ib protocol.InboundSpec, publicHost string) string {
	return xraycfg.BuildStandaloneShareLink(ib, publicHost)
}

func init() {
	Register(newXrayDriver())
}
