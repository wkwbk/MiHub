package protocol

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

// NetDiagTarget defines a single carrier probe endpoint for latency & return-route diagnostics.
type NetDiagTarget struct {
	Name    string `json:"name"`
	Carrier string `json:"carrier"`
	Addr    string `json:"addr"`
}

// NetDiagConfig stores global carrier diagnostic targets shared across Workers.
type NetDiagConfig struct {
	Targets []NetDiagTarget `json:"targets"`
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
	TestedAt      string        `json:"testedAt"`
	Mode          string        `json:"mode,omitempty"`          // "full" | "latency"
	RouteTestedAt string        `json:"routeTestedAt,omitempty"` // last full traceroute timestamp
	Results       []NetDiagItem `json:"results"`
}

// NetDiagHistoryPoint captures lightweight latency and packet-loss time-series points for charts.
type NetDiagHistoryPoint struct {
	TestedAt  string             `json:"testedAt"`
	Latencies map[string]int64   `json:"latencies"`
	Losses    map[string]float64 `json:"losses,omitempty"`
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
