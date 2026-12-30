package protocol

import "strings"

// ClientSpec represents a single user inside a multi-client inbound.
type ClientSpec struct {
	ID            string           `json:"id"`
	TelemetryKey  string           `json:"telemetryKey,omitempty"`
	Email         string           `json:"email"`
	UUID          string           `json:"uuid,omitempty"`
	Password      string           `json:"password,omitempty"`
	Flow          string           `json:"flow,omitempty"`
	Enable        bool             `json:"enable"`
	ExpiryTime    int64            `json:"expiryTime"` // Unix milliseconds, 0 = never expires
	TotalGB       int64            `json:"totalGB"`    // Traffic limit in bytes, 0 = unlimited
	ResetDay      int              `json:"resetDay,omitempty"`
	LastResetAt   int64            `json:"lastResetAt,omitempty"`
	QuotaDisabled bool             `json:"quotaDisabled,omitempty"`
	MaxOnlineIPs  int              `json:"maxOnlineIps,omitempty"`
	Online        bool             `json:"online,omitempty"`
	Up            int64            `json:"up"`   // Accumulated uplink bytes
	Down          int64            `json:"down"` // Accumulated downlink bytes
	ShareLink     string           `json:"shareLink,omitempty"`
	HostLinks     []ClientHostLink `json:"hostLinks,omitempty"`
}

// ClientHostLink describes an external host-overridden share link generated for a client.
type ClientHostLink struct {
	HostID    string   `json:"hostId"`
	Remark    string   `json:"remark"`
	Address   string   `json:"address"`
	Port      int      `json:"port"`
	Tags      []string `json:"tags,omitempty"`
	ShareLink string   `json:"shareLink"`
}

// UserInboundLink describes one authorized inbound endpoint and generated share link for a global user.
type UserInboundLink struct {
	InboundID      string   `json:"inboundId"`
	WorkerID       string   `json:"workerId"`
	WorkerName     string   `json:"workerName"`
	Remark         string   `json:"remark"`
	Core           string   `json:"core,omitempty"`
	Protocol       string   `json:"protocol"`
	Port           int      `json:"port"`
	Enabled        bool     `json:"enabled"`
	HostOverrideID string   `json:"hostOverrideId,omitempty"`
	HostRemark     string   `json:"hostRemark,omitempty"`
	Tags           []string `json:"tags,omitempty"`
	ShareLink      string   `json:"shareLink,omitempty"`
}

const (
	UserKindStandard  = "standard"
	UserKindTemporary = "temporary"
	UserKindPublic    = "public"
)

// NormalizeUserKind canonicalizes user kind into standard, temporary, or public (defaulting to standard).
func NormalizeUserKind(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case UserKindTemporary:
		return UserKindTemporary
	case UserKindPublic:
		return UserKindPublic
	default:
		return UserKindStandard
	}
}

// UserSpec represents a global user decoupled from specific inbounds across multiple hosts.
type UserSpec struct {
	ID            string            `json:"id"`
	TelemetryKey  string            `json:"telemetryKey,omitempty"`
	Kind          string            `json:"kind,omitempty"`
	Email         string            `json:"email"`
	Note          string            `json:"note,omitempty"`
	UUID          string            `json:"uuid,omitempty"`
	Password      string            `json:"password,omitempty"`
	Flow          string            `json:"flow,omitempty"`
	Enable        bool              `json:"enable"`
	ExpiryTime    int64             `json:"expiryTime"` // Unix milliseconds, 0 = never expires
	TotalGB       int64             `json:"totalGB"`    // Shared traffic limit in bytes, 0 = unlimited
	ResetDay      int               `json:"resetDay,omitempty"`
	LastResetAt   int64             `json:"lastResetAt,omitempty"`
	QuotaDisabled bool              `json:"quotaDisabled,omitempty"`
	MaxOnlineIPs  int               `json:"maxOnlineIps,omitempty"`
	MaxIPAction   string            `json:"maxIpAction,omitempty"` // alert (default) | disable
	Online        bool              `json:"online,omitempty"`
	OnlineWorkers []string          `json:"onlineWorkers,omitempty"`
	OnlineIPs     []string          `json:"onlineIps,omitempty"`
	Up            int64             `json:"up"`
	Down          int64             `json:"down"`
	Links         []UserInboundLink `json:"links,omitempty"`
	CreatedAt     string            `json:"createdAt"`
	UpdatedAt     string            `json:"updatedAt,omitempty"`
}

// UpsertUserRequest is sent by MiHub Panel to Master Agent to create or update a global user.
type UpsertUserRequest struct {
	Kind         string `json:"kind,omitempty"`
	Email        string `json:"email"`
	Note         string `json:"note,omitempty"`
	UUID         string `json:"uuid,omitempty"`
	Password     string `json:"password,omitempty"`
	Flow         string `json:"flow,omitempty"`
	Enable       *bool  `json:"enable,omitempty"`
	ExpiryTime   int64  `json:"expiryTime,omitempty"`
	TotalGB      int64  `json:"totalGB,omitempty"`
	ResetDay     int    `json:"resetDay,omitempty"`
	MaxOnlineIPs int    `json:"maxOnlineIps,omitempty"`
	MaxIPAction  string `json:"maxIpAction,omitempty"`
}

// TCPSettings configures TCP (Raw) transport options.
type TCPSettings struct {
	AcceptProxyProtocol bool     `json:"acceptProxyProtocol,omitempty"`
	HeaderType          string   `json:"headerType,omitempty"` // "" | "none" | "http"
	HTTPPath            []string `json:"httpPath,omitempty"`
	HTTPHost            []string `json:"httpHost,omitempty"`
}

// KCPSettings configures mKCP transport options.
type KCPSettings struct {
	MTU              int    `json:"mtu,omitempty"`
	TTI              int    `json:"tti,omitempty"`
	UplinkCapacity   int    `json:"uplinkCapacity,omitempty"`
	DownlinkCapacity int    `json:"downlinkCapacity,omitempty"`
	Congestion       bool   `json:"congestion,omitempty"`
	ReadBufferSize   int    `json:"readBufferSize,omitempty"`
	WriteBufferSize  int    `json:"writeBufferSize,omitempty"`
	HeaderType       string `json:"headerType,omitempty"` // none | srtp | utp | wechat-video | dtls | wireguard | dns
	Seed             string `json:"seed,omitempty"`
}

// WSSettings configures WebSocket transport.
type WSSettings struct {
	Path                string            `json:"path,omitempty"`
	Host                string            `json:"host,omitempty"`
	AcceptProxyProtocol bool              `json:"acceptProxyProtocol,omitempty"`
	HeartbeatPeriod     int               `json:"heartbeatPeriod,omitempty"`
	Headers             map[string]string `json:"headers,omitempty"`
}

// GRPCSettings configures gRPC transport.
type GRPCSettings struct {
	ServiceName        string `json:"serviceName,omitempty"`
	Authority          string `json:"authority,omitempty"`
	MultiMode          bool   `json:"multiMode,omitempty"`
	IdleTimeout        int    `json:"idleTimeout,omitempty"`
	HealthCheckTimeout int    `json:"healthCheckTimeout,omitempty"`
}

// XHTTPSettings configures XHTTP transport.
type XHTTPSettings struct {
	Path                 string            `json:"path,omitempty"`
	Host                 string            `json:"host,omitempty"`
	Mode                 string            `json:"mode,omitempty"` // auto | packet-up | stream-up | stream-one
	ScMaxEachPostBytes   string            `json:"scMaxEachPostBytes,omitempty"`
	ScMaxBufferedPosts   int               `json:"scMaxBufferedPosts,omitempty"`
	ScMinPostsIntervalMs string            `json:"scMinPostsIntervalMs,omitempty"`
	XPaddingBytes        string            `json:"xPaddingBytes,omitempty"`
	NoGRPCHeader         bool              `json:"noGRPCHeader,omitempty"`
	Headers              map[string]string `json:"headers,omitempty"`
}

// HTTPUpgradeSettings configures HTTPUpgrade transport.
type HTTPUpgradeSettings struct {
	Path                string            `json:"path,omitempty"`
	Host                string            `json:"host,omitempty"`
	AcceptProxyProtocol bool              `json:"acceptProxyProtocol,omitempty"`
	Headers             map[string]string `json:"headers,omitempty"`
}

// XDriveS3Settings configures S3-compatible object storage parameters for Xray XDRIVE transport.
type XDriveS3Settings struct {
	Endpoint  string `json:"endpoint,omitempty"`
	Region    string `json:"region,omitempty"`
	Bucket    string `json:"bucket,omitempty"`
	PathStyle *bool  `json:"pathStyle,omitempty"`
}

// XDriveSettings configures Xray-core XDRIVE cloud-storage transport (Xray >= v26.10).
type XDriveSettings struct {
	Service      string            `json:"service,omitempty"`      // google-drive | s3 | template | local
	RemoteFolder string            `json:"remoteFolder,omitempty"` // Folder ID / S3 prefix / local dir
	Secrets      []string          `json:"secrets,omitempty"`      // Google Drive: [ClientID, ClientSecret, RefreshToken]; S3: [AccessKey, SecretKey[, SessionToken]]
	S3           *XDriveS3Settings `json:"s3,omitempty"`
	Extra        string            `json:"extra,omitempty"` // Raw JSON object merged into xdriveSettings (template, xmux, timings...)
}

// SockoptSettings configures transport-level socket options and real client IP extraction.
type SockoptSettings struct {
	Enabled              bool     `json:"enabled,omitempty"`
	Mark                 int      `json:"mark,omitempty"`
	TCPFastOpen          bool     `json:"tcpFastOpen,omitempty"`
	TProxy               string   `json:"tproxy,omitempty"` // off | redirect | tproxy
	AcceptProxyProtocol  bool     `json:"acceptProxyProtocol,omitempty"`
	TCPKeepAliveInterval int      `json:"tcpKeepAliveInterval,omitempty"`
	TCPKeepAliveIdle     int      `json:"tcpKeepAliveIdle,omitempty"`
	TCPUserTimeout       int      `json:"tcpUserTimeout,omitempty"`
	TCPMaxSeg            int      `json:"tcpMaxSeg,omitempty"`
	TCPCongestion        string   `json:"tcpcongestion,omitempty"`
	V6Only               bool     `json:"v6Only,omitempty"`
	Penetrate            bool     `json:"penetrate,omitempty"`
	TrustedXForwardedFor []string `json:"trustedXForwardedFor,omitempty"`
}

// TLSSettings configures TLS security layer.
type TLSSettings struct {
	ServerName       string   `json:"serverName,omitempty"`
	ALPN             []string `json:"alpn,omitempty"`
	CertFile         string   `json:"certFile,omitempty"`
	KeyFile          string   `json:"keyFile,omitempty"`
	CertPEM          string   `json:"certPem,omitempty"`
	KeyPEM           string   `json:"keyPem,omitempty"`
	Fingerprint      string   `json:"fingerprint,omitempty"`
	AllowInsecure    bool     `json:"allowInsecure,omitempty"`
	MinVersion       string   `json:"minVersion,omitempty"` // "" | "1.2" | "1.3"
	MaxVersion       string   `json:"maxVersion,omitempty"` // "" | "1.2" | "1.3"
	CipherSuites     string   `json:"cipherSuites,omitempty"`
	RejectUnknownSNI bool     `json:"rejectUnknownSni,omitempty"`
	OCSPStapling     int      `json:"ocspStapling,omitempty"`
	ECHServerKeys    string   `json:"echServerKeys,omitempty"`
	ECHConfigList    string   `json:"echConfigList,omitempty"`
}

// Hysteria2Settings configures sing-box Hysteria2 protocol options.
type Hysteria2Settings struct {
	UpMbps                int    `json:"upMbps,omitempty"`
	DownMbps              int    `json:"downMbps,omitempty"`
	ObfsType              string `json:"obfsType,omitempty"` // "" | "salamander"
	ObfsPassword          string `json:"obfsPassword,omitempty"`
	IgnoreClientBandwidth bool   `json:"ignoreClientBandwidth,omitempty"`
	PortHopping           string `json:"portHopping,omitempty"` // e.g. "20000-30000"
}

// TuicSettings configures sing-box TUIC v5 protocol options.
type TuicSettings struct {
	CongestionControl string `json:"congestionControl,omitempty"` // "bbr" | "cubic" | "new_reno"
	ZeroRttHandshake  bool   `json:"zeroRttHandshake,omitempty"`
}

// RealitySettings configures Xray REALITY security layer.
type RealitySettings struct {
	Show          bool     `json:"show,omitempty"`
	Dest          string   `json:"dest,omitempty"`
	Xver          int      `json:"xver,omitempty"`
	ServerNames   []string `json:"serverNames,omitempty"`
	PrivateKey    string   `json:"privateKey,omitempty"`
	PublicKey     string   `json:"publicKey,omitempty"`
	ShortIds      []string `json:"shortIds,omitempty"`
	Fingerprint   string   `json:"fingerprint,omitempty"`
	SpiderX       string   `json:"spiderX,omitempty"`
	MaxTimeDiff   int64    `json:"maxTimediff,omitempty"`
	MinClientVer  string   `json:"minClientVer,omitempty"`
	MaxClientVer  string   `json:"maxClientVer,omitempty"`
	MLDSA65Seed   string   `json:"mldsa65Seed,omitempty"`
	MLDSA65Verify string   `json:"mldsa65Verify,omitempty"`
}

// StreamSettings configures transport network and security layer.
type StreamSettings struct {
	Network             string               `json:"network"`  // tcp | kcp | ws | grpc | xhttp | httpupgrade | xdrive | udp
	Security            string               `json:"security"` // none | tls | reality
	TCPSettings         *TCPSettings         `json:"tcpSettings,omitempty"`
	KCPSettings         *KCPSettings         `json:"kcpSettings,omitempty"`
	WSSettings          *WSSettings          `json:"wsSettings,omitempty"`
	GRPCSettings        *GRPCSettings        `json:"grpcSettings,omitempty"`
	XHTTPSettings       *XHTTPSettings       `json:"xhttpSettings,omitempty"`
	HTTPUpgradeSettings *HTTPUpgradeSettings `json:"httpupgradeSettings,omitempty"`
	XDriveSettings      *XDriveSettings      `json:"xdriveSettings,omitempty"`
	TLSSettings         *TLSSettings         `json:"tlsSettings,omitempty"`
	RealitySettings     *RealitySettings     `json:"realitySettings,omitempty"`
	Sockopt             *SockoptSettings     `json:"sockopt,omitempty"`
	RawStreamPatch      map[string]any       `json:"rawStreamPatch,omitempty"` // Optional raw JSON escape hatch merged into core stream/transport settings (e.g. finalmask)
}

// SniffingSettings configures Xray sniffing.
type SniffingSettings struct {
	Enabled         bool     `json:"enabled"`
	DestOverride    []string `json:"destOverride,omitempty"`
	MetadataOnly    bool     `json:"metadataOnly,omitempty"`
	RouteOnly       bool     `json:"routeOnly,omitempty"`
	DomainsExcluded []string `json:"domainsExcluded,omitempty"`
}

// FallbackSpec configures an Xray fallback target for VLESS/Trojan TCP inbounds.
type FallbackSpec struct {
	Name string `json:"name,omitempty"`
	ALPN string `json:"alpn,omitempty"`
	Path string `json:"path,omitempty"`
	Dest string `json:"dest"`
	Xver int    `json:"xver,omitempty"`
}

// ProxyAccount stores username/password credentials for mixed or http inbounds.
type ProxyAccount struct {
	User string `json:"user"`
	Pass string `json:"pass"`
}

// WireguardPeerSpec represents an authorized WireGuard client peer on an inbound.
type WireguardPeerSpec struct {
	PublicKey    string   `json:"publicKey"`
	PrivateKey   string   `json:"privateKey,omitempty"`
	PreSharedKey string   `json:"preSharedKey,omitempty"`
	AllowedIPs   []string `json:"allowedIPs,omitempty"`
	KeepAlive    int      `json:"keepAlive,omitempty"`
}

// WireguardInboundSettings configures Xray-native WireGuard inbound listeners.
type WireguardInboundSettings struct {
	SecretKey   string              `json:"secretKey"`
	PublicKey   string              `json:"publicKey,omitempty"`
	MTU         int                 `json:"mtu,omitempty"`
	SubnetIP    string              `json:"subnetIp,omitempty"`
	SubnetCIDR  int                 `json:"subnetCidr,omitempty"`
	DNS         string              `json:"dns,omitempty"`
	NoKernelTun bool                `json:"noKernelTun,omitempty"`
	Peers       []WireguardPeerSpec `json:"peers,omitempty"`
}

// MixedInboundSettings configures combined SOCKS+HTTP ("mixed") inbound listeners.
type MixedInboundSettings struct {
	Auth     string         `json:"auth,omitempty"` // noauth | password
	UDP      bool           `json:"udp,omitempty"`
	IP       string         `json:"ip,omitempty"`
	Accounts []ProxyAccount `json:"accounts,omitempty"`
}

// HTTPInboundSettings configures Xray HTTP proxy inbound listeners.
type HTTPInboundSettings struct {
	AllowTransparent bool           `json:"allowTransparent,omitempty"`
	Accounts         []ProxyAccount `json:"accounts,omitempty"`
}

// TunnelInboundSettings configures Xray dokodemo-door tunnel inbound listeners.
type TunnelInboundSettings struct {
	Address        string `json:"address,omitempty"`
	Port           int    `json:"port,omitempty"`
	Network        string `json:"network,omitempty"` // tcp,udp | tcp | udp
	FollowRedirect bool   `json:"followRedirect,omitempty"`
}

// InboundSpec is the declarative 3x-ui-aligned inbound configuration managed by Master Agent.
type InboundSpec struct {
	ID                    string                    `json:"id"`
	WorkerID              string                    `json:"workerId"`
	Core                  string                    `json:"core,omitempty"` // xray | sing-box | ...
	Tag                   string                    `json:"tag"`
	Remark                string                    `json:"remark"`
	Tags                  []string                  `json:"tags,omitempty"`
	Protocol              string                    `json:"protocol"` // vless | vmess | trojan | shadowsocks | hysteria2 | tuic | anytls | wireguard | mixed | http | dokodemo-door
	Listen                string                    `json:"listen"`
	Port                  int                       `json:"port"`
	ShareHost             string                    `json:"shareHost,omitempty"`
	SharePort             int                       `json:"sharePort,omitempty"`
	Enabled               bool                      `json:"enabled"`
	SniMux                bool                      `json:"sniMux,omitempty"`
	Method                string                    `json:"method,omitempty"`       // Shadowsocks cipher method
	Password              string                    `json:"password,omitempty"`     // Shadowsocks server password (required for SS2022 multi-user)
	SSNetwork             string                    `json:"ssNetwork,omitempty"`    // tcp,udp | tcp | udp
	IVCheck               bool                      `json:"ivCheck,omitempty"`      // Shadowsocks ivCheck
	Decryption            string                    `json:"decryption,omitempty"`   // VLESS decryption
	Encryption            string                    `json:"encryption,omitempty"`   // VLESS client share encryption
	Testseed              []int                     `json:"testseed,omitempty"`     // VLESS xtls-rprx-vision testseed [u,p,d,c]
	Fallbacks             []FallbackSpec            `json:"fallbacks,omitempty"`    // VLESS / Trojan fallbacks
	TotalGB               int64                     `json:"totalGB,omitempty"`      // Inbound-level quota in bytes (0 = unlimited)
	ExpiryTime            int64                     `json:"expiryTime,omitempty"`   // Inbound-level expiry Unix ms (0 = never)
	TrafficReset          string                    `json:"trafficReset,omitempty"` // never | daily | weekly | monthly
	LastTrafficResetAt    int64                     `json:"lastTrafficResetAt,omitempty"`
	StreamSettings        StreamSettings            `json:"streamSettings"`
	Sniffing              SniffingSettings          `json:"sniffing"`
	Hysteria2Settings     *Hysteria2Settings        `json:"hysteria2Settings,omitempty"`
	TuicSettings          *TuicSettings             `json:"tuicSettings,omitempty"`
	WireguardSettings     *WireguardInboundSettings `json:"wireguardSettings,omitempty"`
	MixedSettings         *MixedInboundSettings     `json:"mixedSettings,omitempty"`
	HTTPSettings          *HTTPInboundSettings      `json:"httpSettings,omitempty"`
	TunnelSettings        *TunnelInboundSettings    `json:"tunnelSettings,omitempty"`
	ProtocolSettings      map[string]any            `json:"protocolSettings,omitempty"` // Generic schema-driven settings (masque, naive, shadowtls, direct, snell, tailscale, ...)
	Clients               []ClientSpec              `json:"clients"`
	Up                    int64                     `json:"up"`   // Accumulated inbound uplink bytes
	Down                  int64                     `json:"down"` // Accumulated inbound downlink bytes
	OnlineCount           int                       `json:"onlineCount,omitempty"`
	ShareLink             string                    `json:"shareLink,omitempty"`             // Primary (first enabled) client's shareLink for quick display
	RelayTargetWorkerID   string                    `json:"relayTargetWorkerId,omitempty"`   // Optional multi-machine relay landing worker
	RelayLandingInboundID string                    `json:"relayLandingInboundId,omitempty"` // Referenced landing inbound ID on target worker
	ReferencedProfiles    []InboundProfileRef       `json:"referencedProfiles,omitempty"`    // Read-only computed reverse references from active Profiles
	CreatedAt             string                    `json:"createdAt"`
	UpdatedAt             string                    `json:"updatedAt,omitempty"`
}

// DeployInboundTemplateRequest deploys one or more preset inbounds onto selected workers.
type DeployInboundTemplateRequest struct {
	WorkerIDs     []string `json:"workerIds"`
	Presets       []string `json:"presets"`
	TlsServerName string   `json:"tlsServerName,omitempty"`
	ShareHost     string   `json:"shareHost,omitempty"`
}

// UpsertInboundRequest is sent by MiHub Panel to Master Agent for create/update.
type UpsertInboundRequest struct {
	WorkerID            string                    `json:"workerId"`
	Core                string                    `json:"core,omitempty"` // xray | sing-box | ...
	Tag                 string                    `json:"tag,omitempty"`
	Remark              string                    `json:"remark"`
	Tags                []string                  `json:"tags,omitempty"`
	Protocol            string                    `json:"protocol"` // vless | vmess | trojan | shadowsocks | hysteria2 | tuic | anytls | wireguard | mixed | http | dokodemo-door
	Port                int                       `json:"port"`
	Listen              string                    `json:"listen,omitempty"`
	ShareHost           string                    `json:"shareHost,omitempty"`
	SharePort           int                       `json:"sharePort,omitempty"`
	Enabled             *bool                     `json:"enabled,omitempty"`
	SniMux              bool                      `json:"sniMux,omitempty"`
	Method              string                    `json:"method,omitempty"`
	Password            string                    `json:"password,omitempty"`
	SSNetwork           string                    `json:"ssNetwork,omitempty"`
	IVCheck             bool                      `json:"ivCheck,omitempty"`
	Decryption          string                    `json:"decryption,omitempty"`
	Encryption          string                    `json:"encryption,omitempty"`
	Testseed            []int                     `json:"testseed,omitempty"`
	Fallbacks           []FallbackSpec            `json:"fallbacks,omitempty"`
	TotalGB             int64                     `json:"totalGB,omitempty"`
	ExpiryTime          int64                     `json:"expiryTime,omitempty"`
	TrafficReset        string                    `json:"trafficReset,omitempty"`
	StreamSettings      *StreamSettings           `json:"streamSettings,omitempty"`
	Sniffing            *SniffingSettings         `json:"sniffing,omitempty"`
	Hysteria2Settings   *Hysteria2Settings        `json:"hysteria2Settings,omitempty"`
	TuicSettings        *TuicSettings             `json:"tuicSettings,omitempty"`
	WireguardSettings   *WireguardInboundSettings `json:"wireguardSettings,omitempty"`
	MixedSettings       *MixedInboundSettings     `json:"mixedSettings,omitempty"`
	HTTPSettings        *HTTPInboundSettings      `json:"httpSettings,omitempty"`
	TunnelSettings      *TunnelInboundSettings    `json:"tunnelSettings,omitempty"`
	ProtocolSettings    map[string]any            `json:"protocolSettings,omitempty"`
	Clients             []ClientSpec              `json:"clients,omitempty"`
	RelayTargetWorkerID string                    `json:"relayTargetWorkerId,omitempty"`
	ManagedCertDomain   string                    `json:"managedCertDomain,omitempty"`
}

// ProfileSelfHostedSource defines declarative self-hosted worker/inbound matching rules for a Profile.
type ProfileSelfHostedSource struct {
	Enabled            bool     `json:"enabled"`
	Mode               string   `json:"mode"` // "all" | "selector" | "manual"
	WorkerIDs          []string `json:"workerIds,omitempty"`
	Regions            []string `json:"regions,omitempty"`
	WorkerTags         []string `json:"workerTags,omitempty"`
	TagMatchMode       string   `json:"tagMatchMode,omitempty"` // "any" (default) | "all"
	Protocols          []string `json:"protocols,omitempty"`
	Cores              []string `json:"cores,omitempty"`
	InboundTags        []string `json:"inboundTags,omitempty"`
	InboundIDs         []string `json:"inboundIds,omitempty"`
	ExcludeInboundIDs  []string `json:"excludeInboundIds,omitempty"`
	SkipOfflineWorkers bool     `json:"skipOfflineWorkers"`
	HostOverrideMode   string   `json:"hostOverrideMode,omitempty"` // "both" (default) | "override_only" | "direct_only"
	IncludeClientless  *bool    `json:"includeClientless,omitempty"`
	NameTemplate       string   `json:"nameTemplate,omitempty"`
}

// InboundProfileRef summarizes a Profile that references an inbound via selfHostedSource (directly or via subProfiles).
type InboundProfileRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// ProfileAuthBinding is the lightweight projection passed into MasterServer for dynamic inbound authorization.
type ProfileAuthBinding struct {
	ProfileID        string                  `json:"profileId"`
	ProfileName      string                  `json:"profileName,omitempty"`
	Enabled          bool                    `json:"enabled"`
	SelfHostedSource ProfileSelfHostedSource `json:"selfHostedSource"`
	MemberIDs        []string                `json:"memberIds,omitempty"`
	SubProfileIDs    []string                `json:"subProfileIds,omitempty"`
}
