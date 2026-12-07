package cores

import (
	"strings"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/agent/xraycfg"
)

type xrayDriver struct {
	desc       CoreDescriptor
	protoBy    map[string]ProtocolCapability
	presets    []InboundPresetDescriptor
	transports []TransportDescriptor
}

func newXrayDriver() *xrayDriver {
	protos := []ProtocolCapability{
		{
			ID:                "vless",
			Label:             "VLESS",
			Category:          "proxy",
			ProtocolSection:   "vless",
			CanTransport:      true,
			AllowedNetworks:   []string{"tcp", "ws", "grpc", "xhttp", "httpupgrade", "kcp", "xdrive"},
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

	pathStyleDefault := true
	return &xrayDriver{
		desc: CoreDescriptor{
			ID:            CoreXray,
			Name:          "Xray-core",
			Description:   "XTLS / REALITY / XHTTP / XDrive / gRPC / mKCP / WireGuard",
			ReservedPorts: []int{10085},
			Protocols:     protos,
		},
		protoBy: protoBy,
		transports: []TransportDescriptor{
			{
				ID:                "xdrive",
				Label:             "XDrive (云存储应急通道)",
				Summary:           "通过云存储 API（Google Drive / S3 / 自定义 HTTP 模板）读写分片文件传输流量，客户端与服务端不直连，适合 IP 被彻底封锁时的应急救援。",
				Guide:             "1. 确认节点 Xray-core ≥ v26.10；2. 选择存储服务（推荐 S3/R2 或 Google Drive）并填入对应远程目录与凭证；3. Xray 要求 XDrive 启用 VLESS 加密（请于「高级」页配置 VLESS Decryption/Encryption，且不要使用 Flow 或 REALITY）；4. 保存后直接复制分享链接导入新版 v2rayNG / v2rayN 即可。",
				ClientsSupported:  []string{"Xray-core ≥ v26.10", "v2rayNG ≥ 1.10", "v2rayN ≥ 7.x"},
				AllowedSecurities: []string{"none", "tls"},
				Fields: []FieldSchema{
					{
						Key:      "service",
						Label:    "存储服务 (service)",
						Type:     "select",
						Required: true,
						Default:  "s3",
						Options: []FieldOption{
							{Value: "s3", Label: "S3 / Cloudflare R2 对象存储 (s3)"},
							{Value: "google-drive", Label: "Google Drive (google-drive)"},
							{Value: "template", Label: "自定义 HTTP 模板 (template)"},
							{Value: "local", Label: "本地共享目录 (local，调试用)"},
						},
					},
					{
						Key:         "remoteFolder",
						Label:       "远程目录 / Folder ID",
						Type:        "text",
						Monospace:   true,
						Placeholder: "Google Drive 填 Folder ID；S3 填前缀路径如 xdrive/；local 填本地目录",
					},
					{
						Key:         "secrets",
						Label:       "访问密钥 (secrets，逗号分隔)",
						Type:        "password",
						Monospace:   true,
						Placeholder: "S3: AccessKey,SecretKey[,SessionToken]；Google Drive: ClientID,ClientSecret,RefreshToken",
						Help:        "S3 需 2~3 项（AccessKey,SecretKey[,SessionToken]）；Google Drive 需 3 项（ClientID,ClientSecret,RefreshToken）",
						VisibleWhen: &FieldCondition{Key: "service", Values: []string{"s3", "google-drive", "template"}},
					},
					{
						Key:         "s3Endpoint",
						Label:       "S3 Endpoint",
						Type:        "text",
						Required:    true,
						Monospace:   true,
						Placeholder: "https://<account-id>.r2.cloudflarestorage.com",
						VisibleWhen: &FieldCondition{Key: "service", Values: []string{"s3"}},
					},
					{
						Key:         "s3Bucket",
						Label:       "S3 Bucket",
						Type:        "text",
						Required:    true,
						Monospace:   true,
						Placeholder: "my-xdrive-bucket",
						VisibleWhen: &FieldCondition{Key: "service", Values: []string{"s3"}},
					},
					{
						Key:         "s3Region",
						Label:       "S3 Region",
						Type:        "text",
						Monospace:   true,
						Default:     "auto",
						Placeholder: "auto / us-east-1",
						VisibleWhen: &FieldCondition{Key: "service", Values: []string{"s3"}},
					},
					{
						Key:         "s3PathStyle",
						Label:       "S3 PathStyle",
						Type:        "switch",
						Default:     pathStyleDefault,
						Help:        "多数兼容 S3/R2/MinIO 服务端需要开启 PathStyle（默认开启）",
						VisibleWhen: &FieldCondition{Key: "service", Values: []string{"s3"}},
					},
					{
						Key:         "extra",
						Label:       "XDrive Extra JSON",
						Type:        "json",
						Monospace:   true,
						Advanced:    true,
						Placeholder: `{"template":{...},"xmux":{...},"pollIntervalMs":500,"sessionTtlSeconds":30}`,
						Help:        "可选原始 XDriveConfig JSON（当 service=template 时必填 template 对象；也可配置 xmux、segmentBytes、pollIntervalMs 等）",
					},
				},
			},
		},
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
			{
				ID:          "xdrive-s3",
				Label:       "VLESS + XDrive (S3/R2 云存储)",
				Core:        CoreXray,
				Protocol:    "vless",
				Network:     "xdrive",
				Security:    "none",
				DefaultPort: 24448,
				CertMode:    "none",
				Defaults: map[string]any{
					"xdriveService":      "s3",
					"xdriveRemoteFolder": "xdrive/",
					"xdriveS3Region":     "auto",
					"xdriveS3PathStyle":  true,
				},
			},
		},
	}
}

func (d *xrayDriver) ID() string                          { return CoreXray }
func (d *xrayDriver) Order() int                          { return 10 }
func (d *xrayDriver) Descriptor() CoreDescriptor          { return d.desc }
func (d *xrayDriver) Presets() []InboundPresetDescriptor  { return d.presets }
func (d *xrayDriver) Transports() []TransportDescriptor   { return d.transports }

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
