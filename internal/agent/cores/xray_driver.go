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
			ID:                  "hysteria",
			Label:               "Hysteria2 (原生)",
			Category:            "quic",
			Summary:             "Xray-core 原生内置的 Hysteria2 协议（基于 QUIC + Brutal 拥塞控制），单跑 Xray 节点即可提供高速 UDP 代理，无需额外部署 sing-box。",
			Guide:               "1. 确认节点 Xray-core 版本支持原生 hysteria（v25.10+）；2. 在「传输与安全」页填写真实 TLS 证书路径或选已有托管证书；3. 如需抗封锁混淆，下方开启 Salamander 并填写混淆密码（底层自动生成 Xray finalmask）；4. 保存后直接复制 hysteria2:// 链接导入任意 Hysteria2 客户端即可。",
			ClientsSupported:    []string{"v2rayNG", "v2rayN", "Shadowrocket", "Mihomo", "sing-box"},
			ProtocolSection:     "hysteria2",
			CanTransport:        false,
			AllowedNetworks:     []string{"hysteria"},
			DefaultNetwork:      "hysteria",
			CanSecurity:         true,
			AllowedSecurities:   []string{"tls"},
			DefaultSecurity:     "tls",
			CanSniffing:         true,
			CanSockopt:          true,
			SupportsPortHopping: true,
			UsesPassword:        true,
			DefaultPort:         8443,
			DefaultAlpn:         []string{"h3"},
			Fields: []FieldSchema{
				{
					Key:         "udpIdleTimeout",
					Label:       "UDP 空闲超时 (秒)",
					Type:        "number",
					Default:     60,
					Placeholder: "60（范围 2~600）",
					Help:        "Xray 原生 hysteriaSettings.udpIdleTimeout，默认 60 秒",
				},
			},
		},
		{
			ID:                "masque",
			Label:             "MASQUE",
			Category:          "tunnel",
			Summary:           "Xray-core 原生 HTTP/3 MASQUE (RFC 9484) IP 隧道入站，将 IP 报文封装在标准 HTTP/3 CONNECT-IP 流中传输。",
			Guide:             "1. 确认节点 Xray-core 支持 MASQUE 入站；2. 填写虚拟隧道网段（如 10.0.0.1/24）并在「传输与安全」配置有效 TLS 证书；3. 保存后使用支持 Xray MASQUE 的客户端连接。",
			ClientsSupported:  []string{"Xray-core (MASQUE)", "v2rayN (新版)"},
			CanTransport:      false,
			AllowedNetworks:   []string{"masque"},
			DefaultNetwork:    "masque",
			CanSecurity:       true,
			AllowedSecurities: []string{"tls"},
			DefaultSecurity:   "tls",
			CanSniffing:       true,
			CanSockopt:        true,
			UsesPassword:      true,
			DefaultPort:       443,
			DefaultAlpn:       []string{"h3"},
			Fields: []FieldSchema{
				{
					Key:         "address",
					Label:       "虚拟隧道网段 (CIDR)",
					Type:        "text",
					Required:    true,
					Monospace:   true,
					Default:     "10.0.0.1/24",
					Placeholder: "10.0.0.1/24（多段逗号分隔，如 10.0.0.1/24,fd00::1/64）",
				},
				{
					Key:         "mtu",
					Label:       "MTU",
					Type:        "number",
					Default:     1280,
					Placeholder: "1280",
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
					Key:         "host",
					Label:       "HTTP Host（可选）",
					Type:        "text",
					Monospace:   true,
					Placeholder: "留空默认跟随证书/SNI",
				},
			},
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
			Description:   "XTLS / REALITY / XHTTP / XDrive / Hysteria2 / MASQUE / WireGuard",
			ReservedPorts: []int{10085},
			Protocols:     protos,
		},
		protoBy: protoBy,
		transports: []TransportDescriptor{
			{
				ID:                "xdrive",
				Label:             "XDrive (云存储应急通道)",
				Summary:           "通过云存储 API（Google Drive / S3 / 自定义 HTTP 模板）读写分片文件传输流量，客户端与服务端不直连，适合 IP 被彻底封锁时的应急救援。",
				Guide:             "1. 确认节点 Xray-core ≥ v26.10；2. 选择存储服务（推荐 S3/R2 或 Google Drive）并填入对应远程目录与凭证；3. Xray 要求 XDrive 启用 VLESS 加密（可直接点击下方或「高级」页的一键生成按钮配置 Decryption/Encryption，无需手动执行 xray vlessenc，且不要使用 REALITY）；4. 保存后直接复制分享链接导入新版 v2rayNG / v2rayN 即可。",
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

func (d *xrayDriver) ID() string                         { return CoreXray }
func (d *xrayDriver) Order() int                         { return 10 }
func (d *xrayDriver) Descriptor() CoreDescriptor         { return d.desc }
func (d *xrayDriver) Presets() []InboundPresetDescriptor { return d.presets }
func (d *xrayDriver) Transports() []TransportDescriptor  { return d.transports }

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
