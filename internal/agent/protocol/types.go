package protocol

import (
	"maps"
	"time"
)

// CoreRuntimeStatus reports installation and runtime status for a single proxy core on a Worker.
type CoreRuntimeStatus struct {
	Installed bool   `json:"installed"`
	Running   bool   `json:"running"`
	Version   string `json:"version,omitempty"`
}

// ConfigSyncState represents the worker's config reconciliation state machine.
type ConfigSyncState string

const (
	ConfigSyncStateSynced   ConfigSyncState = "synced"
	ConfigSyncStateSyncing  ConfigSyncState = "syncing"
	ConfigSyncStateRetrying ConfigSyncState = "retrying"
	ConfigSyncStateFailed   ConfigSyncState = "failed"
)

// ConfigSyncStatus captures orthogonal config synchronization state independently of core runtime errors.
type ConfigSyncStatus struct {
	State         ConfigSyncState `json:"state"`
	TargetVersion int64           `json:"targetVersion,omitempty"`
	Error         string          `json:"error,omitempty"`
	Attempt       int             `json:"attempt,omitempty"`
	NextRetryAt   *time.Time      `json:"nextRetryAt,omitempty"`
	UpdatedAt     *time.Time      `json:"updatedAt,omitempty"`
}

// CloneConfigSyncStatus returns a deep copy of src.
func CloneConfigSyncStatus(src *ConfigSyncStatus) *ConfigSyncStatus {
	if src == nil {
		return nil
	}
	cp := *src
	if src.NextRetryAt != nil {
		t := *src.NextRetryAt
		cp.NextRetryAt = &t
	}
	if src.UpdatedAt != nil {
		t := *src.UpdatedAt
		cp.UpdatedAt = &t
	}
	return &cp
}

func timePtrEqual(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Equal(*b)
}

// ConfigSyncStatusEqual compares two ConfigSyncStatus values for semantic equality.
func ConfigSyncStatusEqual(a, b *ConfigSyncStatus) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.State == b.State &&
		a.TargetVersion == b.TargetVersion &&
		a.Error == b.Error &&
		a.Attempt == b.Attempt &&
		timePtrEqual(a.NextRetryAt, b.NextRetryAt) &&
		timePtrEqual(a.UpdatedAt, b.UpdatedAt)
}

// CloneCores returns a shallow copy of a worker's core status map.
func CloneCores(src map[string]CoreRuntimeStatus) map[string]CoreRuntimeStatus {
	if len(src) == 0 {
		return nil
	}
	return maps.Clone(src)
}

// WorkerDDNSConfig configures automatic public IP DDNS synchronization for a Worker host.
type WorkerDDNSConfig struct {
	Enabled        bool   `json:"enabled"`
	ProviderID     string `json:"providerId,omitempty"`
	ZoneID         string `json:"zoneId,omitempty"`
	RecordName     string `json:"recordName,omitempty"`
	Proxied        bool   `json:"proxied,omitempty"`
	TTL            int    `json:"ttl,omitempty"`
	LastSyncedIP   string `json:"lastSyncedIp,omitempty"`
	LastSyncedIPv6 string `json:"lastSyncedIpv6,omitempty"`
	LastSyncedAt   string `json:"lastSyncedAt,omitempty"`
	LastError      string `json:"lastError,omitempty"`
}

// WorkerInfo describes a connected headless worker agent.
type WorkerInfo struct {
	ID                 string                       `json:"id"`
	Name               string                       `json:"name"`
	Region             string                       `json:"region,omitempty"`
	Tags               []string                     `json:"tags,omitempty"`
	PublicHost         string                       `json:"publicHost"`
	ReportedPublicHost string                       `json:"reportedPublicHost,omitempty"`
	ReportedPublicIPv4 string                       `json:"reportedPublicIpv4,omitempty"`
	ReportedPublicIPv6 string                       `json:"reportedPublicIpv6,omitempty"`
	PublicHostOverride bool                         `json:"publicHostOverride,omitempty"`
	DDNS               *WorkerDDNSConfig            `json:"ddns,omitempty"`
	OS                 string                       `json:"os"`
	OSDistro           string                       `json:"osDistro,omitempty"`
	Arch               string                       `json:"arch"`
	Version            string                       `json:"version"`
	Cores              map[string]CoreRuntimeStatus `json:"cores,omitempty"`
	DryRun             bool                         `json:"dryRun"`
	ConfigVersion      int64                        `json:"configVersion"`
	AppliedVersion     int64                        `json:"appliedVersion"`
	ConfigSync         *ConfigSyncStatus            `json:"configSync,omitempty"`
	InboundsCount      int                          `json:"inboundsCount"`
	Online             bool                         `json:"online"`
	OnlineUsersCount   int                          `json:"onlineUsersCount,omitempty"`
	LastSeen           time.Time                    `json:"lastSeen"`
	LastError          string                       `json:"lastError,omitempty"`
	Metrics            *HostMetrics                 `json:"metrics,omitempty"`
	LastCommandResult  *CommandResult               `json:"lastCommandResult,omitempty"`
	Certs              []CertInfo                   `json:"certs,omitempty"`
	NetDiag            *NetDiagReport               `json:"netDiag,omitempty"`
	Token              string                       `json:"token,omitempty"`
	HasToken           bool                         `json:"hasToken,omitempty"`
	ConnectionMode     string                       `json:"connectionMode,omitempty"` // "pull" | "dial"
	DialEndpoint       string                       `json:"dialEndpoint,omitempty"`
	DialProxy          string                       `json:"dialProxy,omitempty"`
	DialInsecureTLS    bool                         `json:"dialInsecureTls,omitempty"`
	WSConnected        bool                         `json:"wsConnected,omitempty"`
	DialLastError      string                       `json:"dialLastError,omitempty"`
}

// CoreStatus returns the runtime status for the named core ("xray" or "sing-box").
func (w WorkerInfo) CoreStatus(name string) CoreRuntimeStatus {
	return w.Cores[name]
}

// UpsertDialWorkerRequest creates or updates a Master-dialed Worker host.
type UpsertDialWorkerRequest struct {
	ID              string   `json:"id,omitempty"`
	Name            string   `json:"name"`
	Region          string   `json:"region,omitempty"`
	Tags            []string `json:"tags,omitempty"`
	PublicHost      string   `json:"publicHost"`
	DialEndpoint    string   `json:"dialEndpoint"`
	Token           string   `json:"token,omitempty"`
	DialProxy       string   `json:"dialProxy,omitempty"`
	DialInsecureTLS bool     `json:"dialInsecureTls,omitempty"`
}

// CertInfo describes a TLS certificate managed locally on a Worker node.
type CertInfo struct {
	Domain    string   `json:"domain"`
	DNSNames  []string `json:"dnsNames,omitempty"`
	CertFile  string   `json:"certFile"`
	KeyFile   string   `json:"keyFile"`
	KeyType   string   `json:"keyType,omitempty"`
	Issuer    string   `json:"issuer,omitempty"`
	NotAfter  string   `json:"notAfter,omitempty"`
	DaysLeft  int      `json:"daysLeft"`
	UpdatedAt string   `json:"updatedAt,omitempty"`
}

// DNSProviderInfo describes a configured DNS credential (secret tokens redacted).
type DNSProviderInfo struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Type          string `json:"type"`
	IsDefault     bool   `json:"isDefault"`
	HasToken      bool   `json:"hasToken"`
	TokenHint     string `json:"tokenHint,omitempty"`
	AccessKeyHint string `json:"accessKeyHint,omitempty"`
	CreatedAt     string `json:"createdAt,omitempty"`
	UpdatedAt     string `json:"updatedAt,omitempty"`
}

// ManagedCertInfo describes a certificate centrally issued/managed on Master Agent.
type ManagedCertInfo struct {
	Domain             string   `json:"domain"`
	Domains            []string `json:"domains,omitempty"`
	Email              string   `json:"email,omitempty"`
	KeyType            string   `json:"keyType,omitempty"`
	Issuer             string   `json:"issuer,omitempty"`
	NotAfter           string   `json:"notAfter,omitempty"`
	DaysLeft           int      `json:"daysLeft"`
	UpdatedAt          string   `json:"updatedAt,omitempty"`
	Method             string   `json:"method,omitempty"`
	DNSProviderID      string   `json:"dnsProviderId,omitempty"`
	DNSProviderName    string   `json:"dnsProviderName,omitempty"`
	AutoRenew          bool     `json:"autoRenew"`
	AutoSyncNewWorkers bool     `json:"autoSyncNewWorkers,omitempty"`
	UsedByPanelTLS     bool     `json:"usedByPanelTls,omitempty"`
	LastError          string   `json:"lastError,omitempty"`
	TargetWorkerIDs    []string `json:"targetWorkerIds,omitempty"`
}

// HostMetrics carries real-time host resource and network throughput stats.
type HostMetrics struct {
	CPUPercent       float64  `json:"cpuPercent"`
	CPUCores         int      `json:"cpuCores,omitempty"`
	CPUFreqMHz       float64  `json:"cpuFreqMHz,omitempty"`
	Load1            float64  `json:"load1,omitempty"`
	MemUsedBytes     uint64   `json:"memUsedBytes"`
	MemTotalBytes    uint64   `json:"memTotalBytes"`
	SwapUsedBytes    uint64   `json:"swapUsedBytes"`
	SwapTotalBytes   uint64   `json:"swapTotalBytes"`
	DiskUsedBytes    uint64   `json:"diskUsedBytes"`
	DiskTotalBytes   uint64   `json:"diskTotalBytes"`
	TCPConnections   int      `json:"tcpConnections"`
	UDPConnections   int      `json:"udpConnections"`
	UptimeSec        uint64   `json:"uptimeSec"`
	AgentUptimeSec   uint64   `json:"agentUptimeSec,omitempty"`
	AgentCPUPercent  *float64 `json:"agentCpuPercent,omitempty"`
	AgentMemBytes    uint64   `json:"agentMemBytes,omitempty"`
	AgentGoroutines  int      `json:"agentGoroutines,omitempty"`
	XrayUptimeSec    uint64   `json:"xrayUptimeSec,omitempty"`
	SingboxUptimeSec uint64   `json:"singboxUptimeSec,omitempty"`
	RxBytesPerSec    uint64   `json:"rxBytesPerSec"`
	TxBytesPerSec    uint64   `json:"txBytesPerSec"`
	RxTotalBytes     uint64   `json:"rxTotalBytes,omitempty"`
	TxTotalBytes     uint64   `json:"txTotalBytes,omitempty"`
}

// MetricsSample represents a single point in a worker's real-time telemetry ring buffer.
type MetricsSample struct {
	Timestamp      int64   `json:"ts"`
	CPUPercent     float64 `json:"cpu"`
	MemPercent     float64 `json:"mem"`
	SwapPercent    float64 `json:"swap"`
	DiskPercent    float64 `json:"disk"`
	RxBytesPerSec  uint64  `json:"rx"`
	TxBytesPerSec  uint64  `json:"tx"`
	TCPConnections int     `json:"tcp"`
	UDPConnections int     `json:"udp"`
}

// PanelRuntimeStats carries lightweight Master panel process metrics for the telemetry footer.
type PanelRuntimeStats struct {
	MemAllocBytes uint64 `json:"memAllocBytes"`
	MemSysBytes   uint64 `json:"memSysBytes"`
	Goroutines    int    `json:"goroutines"`
	UptimeSec     uint64 `json:"uptimeSec"`
}

// WorkerCommand represents a queued control action sent from Master to Worker.
type WorkerCommand struct {
	ID             string    `json:"id"`
	Action         string    `json:"action"` // restart_xray | upgrade_xray | restart_singbox | upgrade_singbox | upgrade_worker | update_geodata | issue_cert | sync_cert | run_netdiag | reality_scan | kick_user
	ProxyPrefix    string    `json:"proxyPrefix,omitempty"`
	UseMasterProxy bool      `json:"useMasterProxy,omitempty"`
	Domain         string    `json:"domain,omitempty"`
	Email          string    `json:"email,omitempty"`
	KeyType        string    `json:"keyType,omitempty"`
	Payload        string    `json:"payload,omitempty"`
	CertPEM        string    `json:"certPem,omitempty"`
	KeyPEM         string    `json:"keyPem,omitempty"`
	CreatedAt      time.Time `json:"createdAt"`
}

// CommandResult records the execution outcome of a WorkerCommand.
type CommandResult struct {
	ID         string    `json:"id"`
	Action     string    `json:"action"`
	OK         bool      `json:"ok"`
	Message    string    `json:"message,omitempty"`
	Data       string    `json:"data,omitempty"`
	FinishedAt time.Time `json:"finishedAt"`
}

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

// UserSpec represents a global user decoupled from specific inbounds across multiple hosts.
type UserSpec struct {
	ID            string            `json:"id"`
	TelemetryKey  string            `json:"telemetryKey,omitempty"`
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

// OutboundTestResult records latency and exit country/IP probing results for an outbound.
type OutboundTestResult struct {
	ID         string `json:"id,omitempty"`
	Tag        string `json:"tag"`
	Protocol   string `json:"protocol"`
	OK         bool   `json:"ok"`
	LatencyMs  int64  `json:"latencyMs"`
	ProbeMode  string `json:"probeMode,omitempty"` // core | direct | tcp-fallback | skipped
	CoreEngine string `json:"coreEngine,omitempty"`
	ExitIP     string `json:"exitIp,omitempty"`
	Country    string `json:"country,omitempty"`
	ASN        string `json:"asn,omitempty"`
	Org        string `json:"org,omitempty"`
	Error      string `json:"error,omitempty"`
	TestedAt   string `json:"testedAt"`
}

// OutboundSpec represents a full 3x-ui-aligned Xray outbound (direct/blackhole/chain proxy/wireguard).
type OutboundSpec struct {
	ID             string              `json:"id"`
	Tag            string              `json:"tag"`
	Remark         string              `json:"remark,omitempty"`
	Protocol       string              `json:"protocol"` // freedom | blackhole | vless | vmess | trojan | socks | wireguard
	IsDefault      bool                `json:"isDefault,omitempty"`
	DomainStrategy string              `json:"domainStrategy,omitempty"` // "" | auto | ipv4_only | ipv6_only | prefer_ipv4 | prefer_ipv6
	SourceURI      string              `json:"sourceUri,omitempty"`
	Settings       map[string]any      `json:"settings,omitempty"`
	StreamSettings *StreamSettings     `json:"streamSettings,omitempty"`
	LastTest       *OutboundTestResult `json:"lastTest,omitempty"`
	CreatedAt      string              `json:"createdAt,omitempty"`
}

// RoutingRuleSpec represents a single Xray routing rule.
type RoutingRuleSpec struct {
	ID          string   `json:"id"`
	Remark      string   `json:"remark,omitempty"`
	Enabled     bool     `json:"enabled"`
	Type        string   `json:"type"` // field
	Domain      []string `json:"domain,omitempty"`
	IP          []string `json:"ip,omitempty"`
	Port        string   `json:"port,omitempty"`
	Network     string   `json:"network,omitempty"` // "" | tcp | udp | tcp,udp
	InboundTag  []string `json:"inboundTag,omitempty"`
	Protocol    []string `json:"protocol,omitempty"` // e.g. ["bittorrent"]
	OutboundTag string   `json:"outboundTag"`
	BalancerTag string   `json:"balancerTag,omitempty"`
}

// GlobalOutboundSpec represents a reusable global outbound that can be mounted across workers.
type GlobalOutboundSpec struct {
	ID              string              `json:"id"`
	Tag             string              `json:"tag"`
	Remark          string              `json:"remark,omitempty"`
	Protocol        string              `json:"protocol"`
	DomainStrategy  string              `json:"domainStrategy,omitempty"`
	SourceURI       string              `json:"sourceUri,omitempty"`
	Settings        map[string]any      `json:"settings,omitempty"`
	StreamSettings  *StreamSettings     `json:"streamSettings,omitempty"`
	Enabled         bool                `json:"enabled"`
	ApplyAllWorkers bool                `json:"applyAllWorkers"`
	WorkerIDs       []string            `json:"workerIds,omitempty"`
	LastTest        *OutboundTestResult `json:"lastTest,omitempty"`
	CreatedAt       string              `json:"createdAt"`
	UpdatedAt       string              `json:"updatedAt,omitempty"`
}

// HostOverrideSpec configures external access endpoints (e.g. Cloudflare preferred IPs or relay entries)
// bound to one or more inbounds without altering server-side Xray/sing-box listen settings.
type HostOverrideSpec struct {
	ID            string   `json:"id"`
	Remark        string   `json:"remark"`
	Enabled       bool     `json:"enabled"`
	InboundIDs    []string `json:"inboundIds"`
	Address       string   `json:"address"`
	Port          int      `json:"port,omitempty"`
	Security      string   `json:"security,omitempty"` // "" | same | tls | reality | none
	SNI           string   `json:"sni,omitempty"`
	Host          string   `json:"host,omitempty"`
	Path          string   `json:"path,omitempty"`
	ALPN          []string `json:"alpn,omitempty"`
	Fingerprint   string   `json:"fingerprint,omitempty"`
	AllowInsecure *bool    `json:"allowInsecure,omitempty"`
	Tags          []string `json:"tags,omitempty"`
	SortOrder     int      `json:"sortOrder,omitempty"`
	CreatedAt     string   `json:"createdAt"`
	UpdatedAt     string   `json:"updatedAt,omitempty"`
}

// UpsertHostOverrideRequest creates or updates an external host override rule.
type UpsertHostOverrideRequest struct {
	Remark        string   `json:"remark"`
	Enabled       *bool    `json:"enabled,omitempty"`
	InboundIDs    []string `json:"inboundIds"`
	Address       string   `json:"address"`
	Port          int      `json:"port,omitempty"`
	Security      string   `json:"security,omitempty"`
	SNI           string   `json:"sni,omitempty"`
	Host          string   `json:"host,omitempty"`
	Path          string   `json:"path,omitempty"`
	ALPN          []string `json:"alpn,omitempty"`
	Fingerprint   string   `json:"fingerprint,omitempty"`
	AllowInsecure *bool    `json:"allowInsecure,omitempty"`
	Tags          []string `json:"tags,omitempty"`
	SortOrder     int      `json:"sortOrder,omitempty"`
}

// BalancerSpec defines an Xray routing load balancer across outbound tags matching selector prefixes.
type BalancerSpec struct {
	ID              string   `json:"id"`
	Tag             string   `json:"tag"`
	Remark          string   `json:"remark,omitempty"`
	Selector        []string `json:"selector"`
	Strategy        string   `json:"strategy"` // random | leastPing | roundRobin | leastLoad
	FallbackTag     string   `json:"fallbackTag,omitempty"`
	Enabled         bool     `json:"enabled"`
	ApplyAllWorkers bool     `json:"applyAllWorkers"`
	WorkerIDs       []string `json:"workerIds,omitempty"`
	CreatedAt       string   `json:"createdAt"`
	UpdatedAt       string   `json:"updatedAt,omitempty"`
}

// UpsertBalancerRequest creates or updates a routing balancer.
type UpsertBalancerRequest struct {
	Tag             string   `json:"tag"`
	Remark          string   `json:"remark,omitempty"`
	Selector        []string `json:"selector"`
	Strategy        string   `json:"strategy,omitempty"`
	FallbackTag     string   `json:"fallbackTag,omitempty"`
	Enabled         *bool    `json:"enabled,omitempty"`
	ApplyAllWorkers bool     `json:"applyAllWorkers"`
	WorkerIDs       []string `json:"workerIds,omitempty"`
}

// ObservatoryConfig configures Xray Observatory / BurstObservatory probing for balancers.
type ObservatoryConfig struct {
	Enabled           bool     `json:"enabled"`
	SubjectSelector   []string `json:"subjectSelector,omitempty"`
	ProbeURL          string   `json:"probeUrl,omitempty"`
	ProbeInterval     string   `json:"probeInterval,omitempty"`
	EnableConcurrency bool     `json:"enableConcurrency,omitempty"`
}

// RouteTestRequest describes a simulated connection evaluated against a worker's compiled routing rules.
type RouteTestRequest struct {
	WorkerID   string `json:"workerId"`
	Core       string `json:"core,omitempty"` // "" | "auto" | "xray" | "sing-box"
	Domain     string `json:"domain,omitempty"`
	IP         string `json:"ip,omitempty"`
	Port       int    `json:"port,omitempty"`
	Protocol   string `json:"protocol,omitempty"`
	Network    string `json:"network,omitempty"`
	InboundTag string `json:"inboundTag,omitempty"`
}

// RouteTestTraceItem records the evaluation result of a single rule during route testing.
type RouteTestTraceItem struct {
	Index             int      `json:"index"`
	RuleID            string   `json:"ruleId,omitempty"`
	Remark            string   `json:"remark,omitempty"`
	Source            string   `json:"source,omitempty"`
	Target            string   `json:"target"`
	Matched           bool     `json:"matched"`
	MatchedConditions []string `json:"matchedConditions,omitempty"`
	Reason            string   `json:"reason,omitempty"`
}

// RouteTestResponse returns the simulated routing decision and rule evaluation trace.
type RouteTestResponse struct {
	WorkerID           string               `json:"workerId"`
	Core               string               `json:"core,omitempty"` // xray | sing-box
	Matched            bool                 `json:"matched"`
	MatchedRuleID      string               `json:"matchedRuleId,omitempty"`
	MatchedRuleRemark  string               `json:"matchedRuleRemark,omitempty"`
	MatchedSource      string               `json:"matchedSource,omitempty"`
	MatchedConditions  []string             `json:"matchedConditions,omitempty"`
	ActionType         string               `json:"actionType"` // outbound | balancer | default
	FinalOutboundTag   string               `json:"finalOutboundTag,omitempty"`
	FinalBalancerTag   string               `json:"finalBalancerTag,omitempty"`
	BalancerStrategy   string               `json:"balancerStrategy,omitempty"`
	BalancerCandidates []string             `json:"balancerCandidates,omitempty"`
	DefaultOutboundTag string               `json:"defaultOutboundTag"`
	Notes              []string             `json:"notes,omitempty"`
	EvaluatedCount     int                  `json:"evaluatedCount"`
	Trace              []RouteTestTraceItem `json:"trace,omitempty"`
}

// UpsertGlobalOutboundRequest creates or updates a global outbound entry.
type UpsertGlobalOutboundRequest struct {
	Tag             string          `json:"tag"`
	Remark          string          `json:"remark,omitempty"`
	Protocol        string          `json:"protocol,omitempty"`
	DomainStrategy  string          `json:"domainStrategy,omitempty"`
	SourceURI       string          `json:"sourceUri,omitempty"`
	Settings        map[string]any  `json:"settings,omitempty"`
	StreamSettings  *StreamSettings `json:"streamSettings,omitempty"`
	SecretKey       string          `json:"secretKey,omitempty"`
	LocalAddress    string          `json:"localAddress,omitempty"`
	PeerPublicKey   string          `json:"peerPublicKey,omitempty"`
	Endpoint        string          `json:"endpoint,omitempty"`
	Reserved        []int           `json:"reserved,omitempty"`
	MTU             int             `json:"mtu,omitempty"`
	Enabled         *bool           `json:"enabled,omitempty"`
	ApplyAllWorkers bool            `json:"applyAllWorkers"`
	WorkerIDs       []string        `json:"workerIds,omitempty"`
}

// RoutingProfileSpec represents a reusable set of routing rules mounted across workers.
type RoutingProfileSpec struct {
	ID              string            `json:"id"`
	Name            string            `json:"name"`
	Description     string            `json:"description,omitempty"`
	Enabled         bool              `json:"enabled"`
	Priority        int               `json:"priority"`
	ApplyAllWorkers bool              `json:"applyAllWorkers"`
	WorkerIDs       []string          `json:"workerIds,omitempty"`
	Rules           []RoutingRuleSpec `json:"rules"`
	CreatedAt       string            `json:"createdAt"`
	UpdatedAt       string            `json:"updatedAt,omitempty"`
}

// UpsertRoutingProfileRequest creates or updates a global routing profile.
type UpsertRoutingProfileRequest struct {
	Name            string            `json:"name"`
	Description     string            `json:"description,omitempty"`
	Enabled         *bool             `json:"enabled,omitempty"`
	Priority        int               `json:"priority"`
	ApplyAllWorkers bool              `json:"applyAllWorkers"`
	WorkerIDs       []string          `json:"workerIds,omitempty"`
	Rules           []RoutingRuleSpec `json:"rules"`
	Preset          string            `json:"preset,omitempty"` // basic-guard | ai-streaming | block-cn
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

// RealityScanRequest triggers a single REALITY target probe or batch candidate discovery.
type RealityScanRequest struct {
	Mode     string   `json:"mode,omitempty"` // single | discover
	Target   string   `json:"target,omitempty"`
	Targets  []string `json:"targets,omitempty"`
	SNI      string   `json:"sni,omitempty"`
	Xver     int      `json:"xver,omitempty"`
	WorkerID string   `json:"workerId,omitempty"`
}

// RealityScanResult describes TLS 1.3 / ALPN H2 / X25519 / certificate suitability for Xray REALITY.
type RealityScanResult struct {
	Target         string   `json:"target"`
	Host           string   `json:"host"`
	IP             string   `json:"ip,omitempty"`
	Port           int      `json:"port"`
	Feasible       bool     `json:"feasible"`
	PrivateTarget  bool     `json:"privateTarget,omitempty"`
	Cloudflare     bool     `json:"cloudflare,omitempty"`
	TLS13          bool     `json:"tls13"`
	TLSVersion     string   `json:"tlsVersion,omitempty"`
	H2             bool     `json:"h2"`
	ALPN           string   `json:"alpn,omitempty"`
	X25519         bool     `json:"x25519"`
	CurveID        string   `json:"curveID,omitempty"`
	CertValid      bool     `json:"certValid"`
	CertChainValid bool     `json:"certChainValid"`
	CertChainBytes int      `json:"certChainBytes"`
	CertSubject    string   `json:"certSubject,omitempty"`
	CertIssuer     string   `json:"certIssuer,omitempty"`
	NotAfter       string   `json:"notAfter,omitempty"`
	ServerNames    []string `json:"serverNames,omitempty"`
	LatencyMs      int64    `json:"latencyMs"`
	Reason         string   `json:"reason,omitempty"`
}

// WorkerRegisterRequest is sent by a Worker Agent when starting up.
type WorkerRegisterRequest struct {
	ID             string                       `json:"id"`
	Name           string                       `json:"name"`
	Region         string                       `json:"region,omitempty"`
	PublicHost     string                       `json:"publicHost"`
	OS             string                       `json:"os"`
	OSDistro       string                       `json:"osDistro,omitempty"`
	Arch           string                       `json:"arch"`
	Version        string                       `json:"version"`
	AppliedVersion int64                        `json:"appliedVersion,omitempty"`
	ConfigSync     *ConfigSyncStatus            `json:"configSync,omitempty"`
	Cores          map[string]CoreRuntimeStatus `json:"cores,omitempty"`
	DryRun         bool                         `json:"dryRun"`
}

// TrafficCounter stores uplink and downlink byte counts.
type TrafficCounter struct {
	Up   int64 `json:"up"`
	Down int64 `json:"down"`
}

// TrafficReport carries incremental traffic deltas collected from proxy cores.
type TrafficReport struct {
	Users        map[string]TrafficCounter `json:"users,omitempty"`
	Inbounds     map[string]TrafficCounter `json:"inbounds,omitempty"`
	UserInbounds map[string]TrafficCounter `json:"userInbounds,omitempty"` // key: "{telemetryKey}|{inboundTag}"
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
	ExpiresAtMs      int64                   `json:"expiresAtMs,omitempty"`
	SelfHostedSource ProfileSelfHostedSource `json:"selfHostedSource"`
	MemberIDs        []string                `json:"memberIds,omitempty"`
	SubProfileIDs    []string                `json:"subProfileIds,omitempty"`
}

// WorkerHeartbeatRequest is sent periodically by a Worker Agent.
type WorkerHeartbeatRequest struct {
	ID                 string                       `json:"id"`
	AppliedVersion     int64                        `json:"appliedVersion"`
	ConfigSync         *ConfigSyncStatus            `json:"configSync,omitempty"`
	Cores              map[string]CoreRuntimeStatus `json:"cores,omitempty"`
	DryRun             bool                         `json:"dryRun"`
	LastError          string                       `json:"lastError,omitempty"`
	Traffic            *TrafficReport               `json:"traffic,omitempty"`
	OnlineUsers        map[string]int               `json:"onlineUsers,omitempty"`
	OnlineUserIPs      map[string][]string          `json:"onlineUserIps,omitempty"`
	Metrics            *HostMetrics                 `json:"metrics,omitempty"`
	Certs              []CertInfo                   `json:"certs,omitempty"`
	ReportedPublicIPv4 string                       `json:"reportedPublicIpv4,omitempty"`
	ReportedPublicIPv6 string                       `json:"reportedPublicIpv6,omitempty"`
}

// WorkerLogsUploadRequest pushes buffered logs from Worker to Master on demand.
type WorkerLogsUploadRequest struct {
	ID    string   `json:"id"`
	Lines []string `json:"lines"`
}

// PortHopRule maps a UDP range expression (e.g. "20000-30000") to a Hysteria2 listen port.
type PortHopRule struct {
	Port   int    `json:"port"`
	Ranges string `json:"ranges"`
}

// SniMuxRoute maps a lowercased TLS/REALITY ServerName to a loopback inbound target address.
type SniMuxRoute struct {
	ServerName string `json:"serverName"`
	TargetAddr string `json:"targetAddr"`
}

// SniMuxConfig configures an Agent-native TCP SNI multiplexer listening on ListenAddr:ListenPort.
type SniMuxConfig struct {
	ListenAddr   string        `json:"listenAddr"`
	ListenPort   int           `json:"listenPort"`
	Routes       []SniMuxRoute `json:"routes"`
	FallbackAddr string        `json:"fallbackAddr,omitempty"`
}

// NetDiagItem records latency, packet loss, and detected backbone route to one carrier test point.
type NetDiagItem struct {
	Name    string   `json:"name"`
	Carrier string   `json:"carrier"`
	Target  string   `json:"target"`
	AvgMs   int64    `json:"avgMs"`
	LossPct float64  `json:"lossPct"`
	Route   string   `json:"route,omitempty"`
	Hops    []string `json:"hops,omitempty"`
	Error   string   `json:"error,omitempty"`
}

// NetDiagReport captures one round of carrier latency & return-route diagnostics on a Worker.
type NetDiagReport struct {
	TestedAt string        `json:"testedAt"`
	Results  []NetDiagItem `json:"results"`
}

// NetDiagHistoryPoint captures lightweight latency time-series points for sparkline charts.
type NetDiagHistoryPoint struct {
	TestedAt  string           `json:"testedAt"`
	Latencies map[string]int64 `json:"latencies"`
}

// TrafficBucket stores hourly aggregate uplink/downlink bytes for a Worker node.
type TrafficBucket struct {
	Hour string `json:"hour"`
	Up   int64  `json:"up"`
	Down int64  `json:"down"`
}

// ProbeTarget describes a single node or endpoint to probe from Master Agent.
type ProbeTarget struct {
	ID        string         `json:"id,omitempty"`
	Name      string         `json:"name,omitempty"`
	URL       string         `json:"url"`
	RawFormat string         `json:"rawFormat,omitempty"`
	RawConfig map[string]any `json:"rawConfig,omitempty"`
}

// ProbeRequest is sent by MiHub Panel to Master Agent.
type ProbeRequest struct {
	Targets        []ProbeTarget `json:"targets"`
	TimeoutMs      int           `json:"timeoutMs,omitempty"`
	SpeedTimeoutMs int           `json:"speedTimeoutMs,omitempty"`
	Concurrency    int           `json:"concurrency,omitempty"`
	Mode           string        `json:"mode,omitempty"`        // latency | geo | speed
	Engine         string        `json:"engine,omitempty"`      // "" | auto | sing-box | xray | mihomo
	TestURL        string        `json:"testUrl,omitempty"`     // default: https://www.gstatic.com/generate_204
	DownloadURL    string        `json:"downloadUrl,omitempty"` // default: https://speed.cloudflare.com/__down?bytes=25000000
}

// ProbeResult is returned for each probed target.
type ProbeResult struct {
	ID         string  `json:"id,omitempty"`
	Name       string  `json:"name,omitempty"`
	URL        string  `json:"url"`
	Host       string  `json:"host,omitempty"`
	Port       int     `json:"port,omitempty"`
	OK         bool    `json:"ok"`
	LatencyMs  int64   `json:"latencyMs"`
	Mode       string  `json:"mode"`                 // tcp | http | proxy-http
	ProbeMode  string  `json:"probeMode"`            // core | tcp-fallback
	CoreEngine string  `json:"coreEngine,omitempty"` // sing-box | xray | mihomo
	ExitIP     string  `json:"exitIp,omitempty"`
	Country    string  `json:"country,omitempty"`
	ASN        string  `json:"asn,omitempty"`
	Org        string  `json:"org,omitempty"`
	SpeedMbps  float64 `json:"speedMbps,omitempty"`
	SpeedError string  `json:"speedError,omitempty"`
	Error      string  `json:"error,omitempty"`
}
