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
	State       ConfigSyncState `json:"state"`
	TargetHash  string          `json:"targetHash,omitempty"`
	Error       string          `json:"error,omitempty"`
	Attempt     int             `json:"attempt,omitempty"`
	NextRetryAt *time.Time      `json:"nextRetryAt,omitempty"`
	UpdatedAt   *time.Time      `json:"updatedAt,omitempty"`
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
		a.TargetHash == b.TargetHash &&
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
	ConfigHash         string                       `json:"configHash,omitempty"`
	AppliedHash        string                       `json:"appliedHash,omitempty"`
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

// WorkerRegisterRequest is sent by a Worker Agent when starting up.
type WorkerRegisterRequest struct {
	ID          string                       `json:"id"`
	Name        string                       `json:"name"`
	Region      string                       `json:"region,omitempty"`
	PublicHost  string                       `json:"publicHost"`
	OS          string                       `json:"os"`
	OSDistro    string                       `json:"osDistro,omitempty"`
	Arch        string                       `json:"arch"`
	Version     string                       `json:"version"`
	AppliedHash string                       `json:"appliedHash,omitempty"`
	ConfigSync  *ConfigSyncStatus            `json:"configSync,omitempty"`
	Cores       map[string]CoreRuntimeStatus `json:"cores,omitempty"`
	DryRun      bool                         `json:"dryRun"`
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

// WorkerHeartbeatRequest is sent periodically by a Worker Agent.
type WorkerHeartbeatRequest struct {
	ID                 string                       `json:"id"`
	AppliedHash        string                       `json:"appliedHash,omitempty"`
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
	ListenAddr    string        `json:"listenAddr"`
	ListenPort    int           `json:"listenPort"`
	Routes        []SniMuxRoute `json:"routes"`
	FallbackAddr  string        `json:"fallbackAddr,omitempty"`
	ProxyProtocol bool          `json:"proxyProtocol,omitempty"`
}

// TrafficBucket stores hourly aggregate uplink/downlink bytes for a Worker node.
type TrafficBucket struct {
	Hour string `json:"hour"`
	Up   int64  `json:"up"`
	Down int64  `json:"down"`
}
