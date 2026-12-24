package protocol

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
