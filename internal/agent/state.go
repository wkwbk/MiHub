package agent

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/certmgr"
	"github.com/wkwbk/MiHub/internal/agent/cores"
	"github.com/wkwbk/MiHub/internal/agent/notify"
	"github.com/wkwbk/MiHub/internal/agent/probe"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/agent/xraycfg"
	"github.com/wkwbk/MiHub/internal/db"
	"github.com/wkwbk/MiHub/internal/netutil"
	"github.com/wkwbk/MiHub/internal/releaseutil"
	"github.com/wkwbk/MiHub/internal/repo"
)

const (
	dnsProviderTypeCloudflare  = "cloudflare"
	dnsProviderTypeAliyun      = "aliyun"
	dnsProviderTypeDNSPod      = "dnspod"
	legacyCloudflareProviderID = "cf-default"
)

type cloudflareState struct {
	APIToken string `json:"apiToken,omitempty"`
}

type dnsProviderConfig struct {
	APIToken        string `json:"apiToken,omitempty"`
	AccessKeyID     string `json:"accessKeyId,omitempty"`
	AccessKeySecret string `json:"accessKeySecret,omitempty"`
}

type dnsProviderRecord struct {
	ID        string            `json:"id"`
	Name      string            `json:"name"`
	Type      string            `json:"type"`
	Config    dnsProviderConfig `json:"config"`
	IsDefault bool              `json:"isDefault,omitempty"`
	CreatedAt string            `json:"createdAt,omitempty"`
	UpdatedAt string            `json:"updatedAt,omitempty"`
}

type managedCertRecord struct {
	Domain             string   `json:"domain"`
	Domains            []string `json:"domains,omitempty"`
	Email              string   `json:"email,omitempty"`
	KeyType            string   `json:"keyType,omitempty"`
	Method             string   `json:"method,omitempty"`
	DNSProviderID      string   `json:"dnsProviderId,omitempty"`
	AutoRenew          *bool    `json:"autoRenew,omitempty"`
	AutoSyncNewWorkers bool     `json:"autoSyncNewWorkers,omitempty"`
	LastError          string   `json:"lastError,omitempty"`
	UpdatedAt          string   `json:"updatedAt,omitempty"`
	TargetWorkerIDs    []string `json:"targetWorkerIds,omitempty"`
}

func (r *managedCertRecord) autoRenewEnabled() bool {
	if r == nil {
		return false
	}
	if r.AutoRenew != nil {
		return *r.AutoRenew
	}
	return r.Method != "custom"
}

type persistedState struct {
	Workers               map[string]*protocol.WorkerInfo           `json:"workers"`
	Inbounds              map[string]*protocol.InboundSpec          `json:"inbounds"`
	Users                 map[string]*protocol.UserSpec             `json:"users,omitempty"`
	Hosts                 map[string]*protocol.HostOverrideSpec     `json:"hosts,omitempty"`
	GlobalOutbounds       map[string]*protocol.GlobalOutboundSpec   `json:"globalOutbounds,omitempty"`
	RoutingProfiles       map[string]*protocol.RoutingProfileSpec   `json:"routingProfiles,omitempty"`
	Balancers             map[string]*protocol.BalancerSpec         `json:"balancers,omitempty"`
	Observatory           *protocol.ObservatoryConfig               `json:"observatory,omitempty"`
	WorkerDefaultOutbound map[string]string                         `json:"workerDefaultOutbound,omitempty"`
	Versions              map[string]int64                          `json:"versions"`
	Outbounds             map[string][]protocol.OutboundSpec        `json:"outbounds,omitempty"`
	Rules                 map[string][]protocol.RoutingRuleSpec     `json:"rules,omitempty"`
	Cloudflare            *cloudflareState                          `json:"cloudflare,omitempty"`
	DNSProviders          map[string]*dnsProviderRecord             `json:"dnsProviders,omitempty"`
	ManagedCerts          map[string]*managedCertRecord             `json:"managedCerts,omitempty"`
	Notify                *notify.Config                            `json:"notify,omitempty"`
	TrafficHistory        map[string][]protocol.TrafficBucket       `json:"trafficHistory,omitempty"`
	NetDiagHistory        map[string][]protocol.NetDiagHistoryPoint `json:"netDiagHistory,omitempty"`
	RevokedWorkers        map[string]int64                          `json:"revokedWorkers,omitempty"`
	WorkerGroups          []string                                  `json:"workerGroups,omitempty"`
}

// MasterServer holds the single source of truth for Workers, Inbounds, Users, Outbounds, Routing, and telemetry.
type MasterServer struct {
	mu                      sync.RWMutex
	persistMu               sync.Mutex
	startedAt               time.Time
	workerToken             string
	probeCoreBin            string
	probeXrayBin            string
	dataDir                 string
	coreMgr                 *probe.CoreManager
	githubConfigProvider    func() (token, proxy string)
	envGitHubToken          string
	panelTLSUsageChecker    func(certFile, keyFile string) (bool, string)
	cfBaseURL               string
	aliyunDNSBaseURL        string
	dnspodBaseURL           string
	ddnsLastAttempt         map[string]time.Time
	repoSlug                string
	ghCacheDir              string
	ghCacheMaxAssetBytes    int64
	ghMutableTTL            time.Duration
	ghProxyFlights          netutil.Singleflight[ghProxyCacheFill]
	store                   *db.DB
	dataRepo                *repo.DataRepo
	ownsDB                  bool
	dirtyWorkers            map[string]bool
	dirtyInbounds           map[string]bool
	dirtyUsers              map[string]bool
	dirtyTrafficWorkers     map[string]bool
	dirtyNetDiagWorkers     map[string]bool
	persistedDigests        map[string]map[string]string // protected by persistMu
	persistedTrafficBuckets map[string]map[string]protocol.TrafficCounter
	agentNodesSynced        bool // protected by persistMu
	watcherCancel           context.CancelFunc
	watcherWG               sync.WaitGroup
	bgWG                    sync.WaitGroup
	closed                  bool
	closeOnce               sync.Once
	inProcessOnce           sync.Once
	inProcessMux            *http.ServeMux
	certMgr                 *certmgr.Manager
	notifier                *notify.Notifier
	outboundPolicy          netutil.OutboundPolicy
	state                   persistedState
	sessionCtx              context.Context
	sessionCancel           context.CancelFunc
	sessionWG               sync.WaitGroup
	sessions                map[string]*workerSession           // workerID -> active WS session
	workerEverWS            map[string]bool                     // workerID -> ever connected via WS
	dialCancels             map[string]context.CancelFunc       // workerID -> active Dial loop cancel
	dialWake                map[string]chan struct{}            // workerID -> Dial immediate reconnect trigger
	activeSnapshot          map[string]string                   // workerID -> active client signature for expiry detection
	workerLogs              map[string][]string                 // workerID -> latest up to 500 log lines
	workerLogsUpdatedAt     map[string]time.Time                // workerID -> timestamp of last log upload
	workerLogsWantedUntil   map[string]time.Time                // workerID -> deadline until which on-demand WS log pushes remain active
	workerLogsWaiters       map[string][]chan struct{}          // workerID -> active panel requests awaiting fresh logs
	pendingCommands         map[string][]protocol.WorkerCommand // workerID -> queued remote commands
	pendingCertSyncDomains  map[string][]string                 // workerID -> sorted unique domains awaiting sync_cert (persisted in agent_kv_config)
	cmdWaiters              map[string]chan protocol.CommandResult
	workerOnlineUsers       map[string]map[string]int      // workerID -> user email -> active conn count
	workerOnlineUserIPs     map[string]map[string][]string // workerID -> user email -> active source IPs
	workerWasOnline         map[string]bool
	metricsHistory          map[string]*metricsRingBuffer // workerID -> in-memory 1h real-time metrics ring buffer
	ipLimitStrikes          map[string]int
	outboundTests           map[string]protocol.OutboundTestResult // "global:<id>" or "worker:<wid>:<tag>"
	onNodesSynced           func(ctx context.Context)
	panelEventsMu           sync.Mutex
	panelEventSeq           atomic.Uint64
	panelSubs               map[*panelEventSub]struct{}
	panelCacheSeq           uint64
	panelCachePayload       [2][]byte
	panelTelemetryInterval  time.Duration
	panelStopOnce           sync.Once
	panelStopCh             chan struct{}
	probeCoresMu            sync.Mutex
	probeCoresCache         map[string]probe.CoreInfo
	probeCoresExpiry        time.Time
}

// NodeSyncResult records the number of synced and removed panel nodes produced during a request.
type NodeSyncResult struct {
	Synced  int
	Removed int
}

type nodeSyncResultCtxKey struct{}

func NewMasterServer(workerToken, probeCoreBin, dataDir string) (*MasterServer, error) {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, err
	}
	database, err := db.Open(context.Background(), db.ResolvePath(dataDir))
	if err != nil {
		return nil, err
	}
	srv, err := NewMasterServerWithDB(database, workerToken, probeCoreBin, dataDir)
	if err != nil {
		_ = database.Close()
		return nil, err
	}
	srv.ownsDB = true
	return srv, nil
}

// NewMasterServerWithDB constructs a MasterServer backed by a shared SQLite DB instance.
func NewMasterServerWithDB(database *db.DB, workerToken, probeCoreBin, dataDir string) (*MasterServer, error) {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, err
	}
	defNotify := notify.DefaultConfig()
	sessCtx, sessCancel := context.WithCancel(context.Background())
	s := &MasterServer{
		startedAt:               time.Now(),
		workerToken:             workerToken,
		probeCoreBin:            strings.TrimSpace(probeCoreBin),
		dataDir:                 strings.TrimSpace(dataDir),
		coreMgr:                 probe.NewCoreManager(strings.TrimSpace(dataDir), strings.TrimSpace(probeCoreBin), ""),
		repoSlug:                releaseutil.RepoMiHub,
		ghCacheDir:              filepath.Join(dataDir, "gh-cache"),
		store:                   database,
		dataRepo:                repo.NewDataRepo(database),
		dirtyWorkers:            make(map[string]bool),
		dirtyInbounds:           make(map[string]bool),
		dirtyUsers:              make(map[string]bool),
		dirtyTrafficWorkers:     make(map[string]bool),
		dirtyNetDiagWorkers:     make(map[string]bool),
		persistedDigests:        make(map[string]map[string]string),
		persistedTrafficBuckets: make(map[string]map[string]protocol.TrafficCounter),
		certMgr:                 certmgr.NewManager(filepath.Join(dataDir, "certs"), ""),
		notifier:                notify.NewNotifier(),
		sessionCtx:              sessCtx,
		sessionCancel:           sessCancel,
		sessions:                make(map[string]*workerSession),
		workerEverWS:            make(map[string]bool),
		dialCancels:             make(map[string]context.CancelFunc),
		dialWake:                make(map[string]chan struct{}),
		activeSnapshot:          make(map[string]string),
		workerLogs:              make(map[string][]string),
		workerLogsUpdatedAt:     make(map[string]time.Time),
		workerLogsWantedUntil:   make(map[string]time.Time),
		workerLogsWaiters:       make(map[string][]chan struct{}),
		pendingCommands:         make(map[string][]protocol.WorkerCommand),
		pendingCertSyncDomains:  make(map[string][]string),
		cmdWaiters:              make(map[string]chan protocol.CommandResult),
		workerOnlineUsers:       make(map[string]map[string]int),
		workerOnlineUserIPs:     make(map[string]map[string][]string),
		workerWasOnline:         make(map[string]bool),
		ipLimitStrikes:          make(map[string]int),
		outboundTests:           make(map[string]protocol.OutboundTestResult),
		panelStopCh:             make(chan struct{}),
		state: persistedState{
			Workers:               make(map[string]*protocol.WorkerInfo),
			Inbounds:              make(map[string]*protocol.InboundSpec),
			Users:                 make(map[string]*protocol.UserSpec),
			Hosts:                 make(map[string]*protocol.HostOverrideSpec),
			GlobalOutbounds:       make(map[string]*protocol.GlobalOutboundSpec),
			RoutingProfiles:       make(map[string]*protocol.RoutingProfileSpec),
			Balancers:             make(map[string]*protocol.BalancerSpec),
			WorkerDefaultOutbound: make(map[string]string),
			Versions:              make(map[string]int64),
			Outbounds:             make(map[string][]protocol.OutboundSpec),
			Rules:                 make(map[string][]protocol.RoutingRuleSpec),
			DNSProviders:          make(map[string]*dnsProviderRecord),
			ManagedCerts:          make(map[string]*managedCertRecord),
			Notify:                &defNotify,
			TrafficHistory:        make(map[string][]protocol.TrafficBucket),
			NetDiagHistory:        make(map[string][]protocol.NetDiagHistoryPoint),
			RevokedWorkers:        make(map[string]int64),
		},
	}
	s.loadState()
	s.refreshAllSnapshotsLocked(time.Now().UnixMilli())
	return s, nil
}

// WorkerToken returns the active Worker authentication Bearer token.
func (s *MasterServer) WorkerToken() string {
	if s == nil {
		return ""
	}
	return s.workerToken
}

// SetOutboundPolicy configures outbound HTTP policy on MasterServer and its alert notifier.
func (s *MasterServer) SetOutboundPolicy(policy netutil.OutboundPolicy) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.outboundPolicy = policy
	notifier := s.notifier
	s.mu.Unlock()
	if notifier != nil {
		notifier.SetOutboundPolicy(policy)
	}
}

func (s *MasterServer) getOutboundPolicy() netutil.OutboundPolicy {
	if s == nil {
		return netutil.OutboundPolicy{}
	}
	s.mu.RLock()
	policy := s.outboundPolicy
	s.mu.RUnlock()
	return policy
}

// SetGitHubConfigProvider registers the global GitHub token and proxy resolver for MasterServer and CoreManager.
func (s *MasterServer) SetGitHubConfigProvider(fn func() (token, proxy string)) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.githubConfigProvider = fn
	mgr := s.coreMgr
	s.mu.Unlock()
	if mgr != nil {
		mgr.SetGitHubConfigProvider(fn)
	}
}

// SetEnvGitHubToken registers the process-level GitHub token fallback injected from startup config.
func (s *MasterServer) SetEnvGitHubToken(token string) {
	if s == nil {
		return
	}
	trimmed := strings.TrimSpace(token)
	s.mu.Lock()
	s.envGitHubToken = trimmed
	mgr := s.coreMgr
	s.mu.Unlock()
	if mgr != nil {
		mgr.SetEnvGitHubToken(trimmed)
	}
}

// SetOnNodesSynced registers a callback invoked after Agent Hub node synchronization inserts/removes rows in SQLite.
func (s *MasterServer) SetOnNodesSynced(fn func(ctx context.Context)) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.onNodesSynced = fn
	s.mu.Unlock()
}

// SetPanelTLSUsageChecker registers a predicate invoked before deleting a Master cert to prevent breaking Panel HTTPS.
func (s *MasterServer) SetPanelTLSUsageChecker(fn func(certFile, keyFile string) (bool, string)) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.panelTLSUsageChecker = fn
	s.mu.Unlock()
}

// ResolveManagedCertPaths resolves the on-disk fullchain.pem and privkey.pem paths for a Master-managed cert domain.
func (s *MasterServer) ResolveManagedCertPaths(domain string) (certFile, keyFile string, ok bool) {
	if s == nil {
		return "", "", false
	}
	dom := strings.ToLower(strings.TrimSpace(domain))
	if err := certmgr.ValidateCertDomain(dom); err != nil {
		return "", "", false
	}
	s.mu.RLock()
	cm := s.certMgr
	s.mu.RUnlock()
	if cm == nil {
		return "", "", false
	}
	if _, err := cm.ReadCertInfo(dom); err != nil {
		return "", "", false
	}
	cPath, kPath := cm.CertPaths(dom)
	return cPath, kPath, true
}

// ManagedCertPanelTLSEntry describes a Master-managed cert along with resolved filesystem paths for Panel TLS reuse.
type ManagedCertPanelTLSEntry struct {
	Domain         string   `json:"domain"`
	Domains        []string `json:"domains,omitempty"`
	NotAfter       string   `json:"notAfter,omitempty"`
	DaysLeft       int      `json:"daysLeft"`
	Method         string   `json:"method,omitempty"`
	CertFile       string   `json:"certFile"`
	KeyFile        string   `json:"keyFile"`
	UsedByPanelTLS bool     `json:"usedByPanelTls,omitempty"`
}

// ListManagedCertsForPanelTLS lists Master-managed certificates with resolved disk paths and Panel TLS usage state.
func (s *MasterServer) ListManagedCertsForPanelTLS() []ManagedCertPanelTLSEntry {
	if s == nil {
		return []ManagedCertPanelTLSEntry{}
	}
	certs := s.listManagedCerts()
	s.mu.RLock()
	cm := s.certMgr
	s.mu.RUnlock()
	if cm == nil {
		return []ManagedCertPanelTLSEntry{}
	}
	out := make([]ManagedCertPanelTLSEntry, 0, len(certs))
	for _, c := range certs {
		cFile, kFile := cm.CertPaths(c.Domain)
		out = append(out, ManagedCertPanelTLSEntry{
			Domain:         c.Domain,
			Domains:        append([]string(nil), c.Domains...),
			NotAfter:       c.NotAfter,
			DaysLeft:       c.DaysLeft,
			Method:         c.Method,
			CertFile:       cFile,
			KeyFile:        kFile,
			UsedByPanelTLS: c.UsedByPanelTLS,
		})
	}
	return out
}

func cloneUserSpecSnapshot(u *protocol.UserSpec) protocol.UserSpec {
	cp := *u
	cp.InboundIDs = append([]string(nil), u.InboundIDs...)
	cp.AllowedWorkerIDs = append([]string(nil), u.AllowedWorkerIDs...)
	cp.AllowedProtocols = append([]string(nil), u.AllowedProtocols...)
	if strings.TrimSpace(cp.InboundScope) == "" {
		cp.InboundScope = "manual"
	}
	return cp
}

// GetUserSnapshot returns a thread-safe copy of the live in-memory Agent UserSpec (including live traffic counters).
func (s *MasterServer) GetUserSnapshot(userID string) (protocol.UserSpec, bool) {
	if s == nil {
		return protocol.UserSpec{}, false
	}
	uid := strings.TrimSpace(userID)
	if uid == "" {
		return protocol.UserSpec{}, false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	u := s.state.Users[uid]
	if u == nil {
		return protocol.UserSpec{}, false
	}
	return cloneUserSpecSnapshot(u), true
}

// GetHydratedUserSnapshot returns a live copy of the Agent UserSpec with active-inbound Links populated.
func (s *MasterServer) GetHydratedUserSnapshot(userID string) (protocol.UserSpec, bool) {
	if s == nil {
		return protocol.UserSpec{}, false
	}
	uid := strings.TrimSpace(userID)
	if uid == "" {
		return protocol.UserSpec{}, false
	}
	now := time.Now()
	nowMs := now.UnixMilli()
	s.mu.RLock()
	defer s.mu.RUnlock()
	u := s.state.Users[uid]
	if u == nil {
		return protocol.UserSpec{}, false
	}
	cp := s.hydrateUserLocked(u, now)
	if len(cp.Links) > 0 {
		activeLinks := make([]protocol.UserInboundLink, 0, len(cp.Links))
		for _, link := range cp.Links {
			ib := s.state.Inbounds[link.InboundID]
			if ib == nil || !protocol.InboundActive(*ib, nowMs) {
				continue
			}
			activeLinks = append(activeLinks, link)
		}
		cp.Links = activeLinks
	}
	return cp, true
}

// ListUserSnapshots returns a sorted slice of live Agent UserSpec copies for UI display and subscription enrichment.
func (s *MasterServer) ListUserSnapshots() []protocol.UserSpec {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	list := make([]protocol.UserSpec, 0, len(s.state.Users))
	for _, u := range s.state.Users {
		if u != nil {
			list = append(list, cloneUserSpecSnapshot(u))
		}
	}
	s.mu.RUnlock()
	sort.Slice(list, func(i, j int) bool {
		if list[i].CreatedAt != list[j].CreatedAt {
			return list[i].CreatedAt > list[j].CreatedAt
		}
		return strings.ToLower(list[i].Email) < strings.ToLower(list[j].Email)
	})
	return list
}

func (s *MasterServer) resolveGitHubToken() string {
	if s != nil {
		s.mu.RLock()
		provider := s.githubConfigProvider
		envTok := strings.TrimSpace(s.envGitHubToken)
		s.mu.RUnlock()
		if provider != nil {
			if tok, _ := provider(); strings.TrimSpace(tok) != "" {
				return strings.TrimSpace(tok)
			}
		}
		if envTok != "" {
			return envTok
		}
	}
	return strings.TrimSpace(os.Getenv("GITHUB_TOKEN"))
}

func isInternalRelayInbound(ib *protocol.InboundSpec) bool {
	return ib != nil && strings.HasPrefix(ib.Tag, "relay-in-")
}

func deriveSS2022UserKey(userID, password, method string) string {
	if !xraycfg.IsSS2022Method(method) {
		return password
	}
	requiredLen := 16
	if strings.Contains(strings.ToLower(method), "256") || strings.Contains(strings.ToLower(method), "chacha20") {
		requiredLen = 32
	}
	trimmed := strings.TrimSpace(password)
	if trimmed != "" {
		if raw, err := base64.StdEncoding.DecodeString(trimmed); err == nil && len(raw) == requiredLen {
			return trimmed
		}
	}
	sum := sha256.Sum256([]byte(userID + ":" + trimmed))
	return base64.StdEncoding.EncodeToString(sum[:requiredLen])
}

func userToClientSpec(u *protocol.UserSpec, ib *protocol.InboundSpec) protocol.ClientSpec {
	password := u.Password
	if strings.EqualFold(ib.Protocol, "shadowsocks") {
		password = deriveSS2022UserKey(u.ID, u.Password, ib.Method)
	}
	flow := ""
	if strings.EqualFold(ib.Protocol, "vless") &&
		strings.EqualFold(ib.StreamSettings.Network, "tcp") &&
		strings.EqualFold(ib.StreamSettings.Security, "reality") {
		flow = strings.TrimSpace(u.Flow)
		if flow == "" {
			flow = "xtls-rprx-vision"
		}
	}
	return protocol.ClientSpec{
		ID:            u.ID,
		Email:         u.Email,
		UUID:          u.UUID,
		Password:      password,
		Flow:          flow,
		Enable:        u.Enable,
		ExpiryTime:    u.ExpiryTime,
		TotalGB:       u.TotalGB,
		ResetDay:      u.ResetDay,
		LastResetAt:   u.LastResetAt,
		QuotaDisabled: u.QuotaDisabled,
		MaxOnlineIPs:  u.MaxOnlineIPs,
		Up:            u.Up,
		Down:          u.Down,
		SubSync:       u.SubSync,
	}
}

func userMatchesInbound(u *protocol.UserSpec, ib *protocol.InboundSpec) bool {
	if u == nil || ib == nil || isInternalRelayInbound(ib) || xraycfg.IsClientlessProtocol(ib.Protocol) {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(u.InboundScope)) {
	case "all":
		return true
	case "workers":
		for _, wkID := range u.AllowedWorkerIDs {
			if wkID == ib.WorkerID {
				return true
			}
		}
		return false
	case "protocols":
		for _, p := range u.AllowedProtocols {
			if strings.EqualFold(strings.TrimSpace(p), ib.Protocol) {
				return true
			}
		}
		return false
	default:
		for _, id := range u.InboundIDs {
			if id == ib.ID {
				return true
			}
		}
		return false
	}
}

func (s *MasterServer) userHasActiveInboundOnWorkerLocked(u *protocol.UserSpec, workerID string) bool {
	if u == nil || workerID == "" {
		return false
	}
	for _, ib := range s.state.Inbounds {
		if ib != nil && ib.WorkerID == workerID && ib.Enabled && userMatchesInbound(u, ib) {
			return true
		}
	}
	return false
}

func (s *MasterServer) userAuthorizedInboundIDsLocked(u *protocol.UserSpec) []string {
	if u == nil {
		return nil
	}
	out := make([]string, 0)
	for _, ib := range s.state.Inbounds {
		if userMatchesInbound(u, ib) {
			out = append(out, ib.ID)
		}
	}
	sort.Strings(out)
	return out
}

func (s *MasterServer) materializeInboundLocked(ib *protocol.InboundSpec, now time.Time) protocol.InboundSpec {
	if ib == nil {
		return protocol.InboundSpec{}
	}
	cp := *ib
	cp.Core = cores.EffectiveCore(cp)
	if isInternalRelayInbound(ib) {
		cp.Clients = append([]protocol.ClientSpec(nil), ib.Clients...)
	} else {
		matched := make([]*protocol.UserSpec, 0)
		for _, u := range s.state.Users {
			if userMatchesInbound(u, ib) {
				matched = append(matched, u)
			}
		}
		sort.Slice(matched, func(i, j int) bool {
			li, lj := strings.ToLower(matched[i].Email), strings.ToLower(matched[j].Email)
			if li != lj {
				return li < lj
			}
			return matched[i].ID < matched[j].ID
		})
		clients := make([]protocol.ClientSpec, 0, len(matched))
		for _, u := range matched {
			clients = append(clients, userToClientSpec(u, ib))
		}
		cp.Clients = clients
	}
	s.hydrateShareLinksLocked(&cp)
	s.hydrateOnlineStateLocked(&cp, now)
	return cp
}

func (s *MasterServer) isWorkerOnlineLocked(workerID string, wk *protocol.WorkerInfo, now time.Time) bool {
	if s.sessions != nil && s.sessions[workerID] != nil {
		return true
	}
	if wk != nil && strings.EqualFold(strings.TrimSpace(wk.ConnectionMode), "dial") {
		return false
	}
	if s.workerEverWS != nil && s.workerEverWS[workerID] {
		return false
	}
	return wk != nil && !wk.LastSeen.IsZero() && now.Sub(wk.LastSeen) <= 30*time.Second
}

func (s *MasterServer) hydrateUserLocked(u *protocol.UserSpec, now time.Time) protocol.UserSpec {
	cp := *u
	cp.InboundIDs = append([]string(nil), u.InboundIDs...)
	cp.AllowedWorkerIDs = append([]string(nil), u.AllowedWorkerIDs...)
	cp.AllowedProtocols = append([]string(nil), u.AllowedProtocols...)
	if strings.TrimSpace(cp.InboundScope) == "" {
		cp.InboundScope = "manual"
	}
	cp.Online = false
	cp.OnlineWorkers = nil
	cp.OnlineIPs = nil
	if strings.TrimSpace(cp.MaxIPAction) == "" {
		cp.MaxIPAction = "alert"
	}

	email := strings.TrimSpace(u.Email)
	if email != "" {
		workerSeen := make(map[string]bool)
		var onlineWorkers []string
		ipSet := make(map[string]struct{})
		for wkID, wk := range s.state.Workers {
			if !s.isWorkerOnlineLocked(wkID, wk, now) {
				continue
			}
			ips := s.workerOnlineUserIPs[wkID][email]
			hasCount := s.workerOnlineUsers[wkID][email] > 0
			if hasCount || len(ips) > 0 {
				cp.Online = true
				name := strings.TrimSpace(wk.Name)
				if name == "" {
					name = wkID
				}
				if !workerSeen[name] {
					workerSeen[name] = true
					onlineWorkers = append(onlineWorkers, name)
				}
			}
			for _, rawIP := range ips {
				if cleanIP := strings.TrimSpace(rawIP); cleanIP != "" {
					ipSet[cleanIP] = struct{}{}
				}
			}
		}
		sort.Strings(onlineWorkers)
		if len(onlineWorkers) > 0 {
			cp.OnlineWorkers = onlineWorkers
		}
		if len(ipSet) > 0 {
			onlineIPs := make([]string, 0, len(ipSet))
			for ip := range ipSet {
				onlineIPs = append(onlineIPs, ip)
			}
			sort.Strings(onlineIPs)
			cp.OnlineIPs = onlineIPs
		}
	}

	effectiveIDs := s.userAuthorizedInboundIDsLocked(u)
	links := make([]protocol.UserInboundLink, 0, len(effectiveIDs))
	for _, ibID := range effectiveIDs {
		ib := s.state.Inbounds[ibID]
		if ib == nil || isInternalRelayInbound(ib) {
			continue
		}
		wk := s.state.Workers[ib.WorkerID]
		workerName := ib.WorkerID
		publicHost := "127.0.0.1"
		if wk != nil {
			if strings.TrimSpace(wk.Name) != "" {
				workerName = wk.Name
			}
			if strings.TrimSpace(wk.PublicHost) != "" {
				publicHost = wk.PublicHost
			}
		}
		cs := userToClientSpec(u, ib)
		effCore := cores.EffectiveCore(*ib)
		link := cores.BuildClientShareLink(*ib, cs, publicHost)
		links = append(links, protocol.UserInboundLink{
			InboundID:  ib.ID,
			WorkerID:   ib.WorkerID,
			WorkerName: workerName,
			Remark:     ib.Remark,
			Core:       effCore,
			Protocol:   ib.Protocol,
			Port:       ib.Port,
			Enabled:    ib.Enabled,
			ShareLink:  link,
		})
		for _, h := range s.matchingHostsForInboundLocked(ib.ID) {
			addrs := expandHostAddresses(h.Address)
			for idx, addr := range addrs {
				hLink, hRemark, effPort := buildOverriddenClientShareLink(*ib, cs, publicHost, h, addr, idx, len(addrs))
				if strings.TrimSpace(hLink) == "" {
					continue
				}
				links = append(links, protocol.UserInboundLink{
					InboundID:      ib.ID,
					WorkerID:       ib.WorkerID,
					WorkerName:     workerName,
					Remark:         ib.Remark,
					Core:           effCore,
					Protocol:       ib.Protocol,
					Port:           effPort,
					Enabled:        ib.Enabled,
					HostOverrideID: h.ID,
					HostRemark:     hRemark,
					Tags:           append([]string(nil), h.Tags...),
					ShareLink:      hLink,
				})
			}
		}
	}
	sort.Slice(links, func(i, j int) bool {
		if links[i].WorkerName != links[j].WorkerName {
			return links[i].WorkerName < links[j].WorkerName
		}
		if links[i].Port != links[j].Port {
			return links[i].Port < links[j].Port
		}
		return links[i].InboundID < links[j].InboundID
	})
	cp.Links = links
	return cp
}

func globalOutboundMatchesWorker(gob *protocol.GlobalOutboundSpec, workerID string) bool {
	if gob == nil || !gob.Enabled {
		return false
	}
	return gob.ApplyAllWorkers || slices.Contains(gob.WorkerIDs, workerID)
}

func routingProfileMatchesWorker(rp *protocol.RoutingProfileSpec, workerID string) bool {
	if rp == nil || !rp.Enabled {
		return false
	}
	return rp.ApplyAllWorkers || slices.Contains(rp.WorkerIDs, workerID)
}

func (s *MasterServer) compileWorkerOutboundsLocked(workerID string) []protocol.OutboundSpec {
	base := s.ensureDefaultOutboundsLocked(workerID)
	out := make([]protocol.OutboundSpec, 0, len(base)+len(s.state.GlobalOutbounds))
	seenTags := make(map[string]bool, len(base))
	for _, ob := range base {
		seenTags[ob.Tag] = true
		out = append(out, ob)
	}

	globals := make([]*protocol.GlobalOutboundSpec, 0)
	for _, gob := range s.state.GlobalOutbounds {
		if globalOutboundMatchesWorker(gob, workerID) {
			globals = append(globals, gob)
		}
	}
	sort.Slice(globals, func(i, j int) bool {
		if globals[i].Tag != globals[j].Tag {
			return globals[i].Tag < globals[j].Tag
		}
		return globals[i].ID < globals[j].ID
	})

	for _, gob := range globals {
		if seenTags[gob.Tag] {
			continue
		}
		seenTags[gob.Tag] = true
		out = append(out, protocol.OutboundSpec{
			ID:             gob.ID,
			Tag:            gob.Tag,
			Remark:         gob.Remark,
			Protocol:       gob.Protocol,
			DomainStrategy: gob.DomainStrategy,
			SourceURI:      gob.SourceURI,
			Settings:       gob.Settings,
			StreamSettings: gob.StreamSettings,
			CreatedAt:      gob.CreatedAt,
		})
	}

	defTag := strings.TrimSpace(s.state.WorkerDefaultOutbound[workerID])
	matchedDefault := false
	if defTag != "" {
		for i := range out {
			if out[i].Tag == defTag || out[i].ID == defTag {
				out[i].IsDefault = true
				matchedDefault = true
			} else {
				out[i].IsDefault = false
			}
		}
	}
	if !matchedDefault {
		hasDefault := false
		for i := range out {
			if out[i].IsDefault {
				hasDefault = true
				break
			}
		}
		if !hasDefault && len(out) > 0 {
			out[0].IsDefault = true
		}
	}
	return out
}

func (s *MasterServer) compileWorkerRoutingRulesLocked(
	workerID string,
	compiledOutbounds []protocol.OutboundSpec,
	compiledBalancers []protocol.BalancerSpec,
) []protocol.RoutingRuleSpec {
	sourced := s.compileWorkerRoutingRulesWithSourceLocked(workerID, compiledOutbounds, compiledBalancers)
	out := make([]protocol.RoutingRuleSpec, 0, len(sourced))
	for _, item := range sourced {
		out = append(out, item.Rule)
	}
	return out
}

func (s *MasterServer) compileWorkerRoutingRulesWithSourceLocked(
	workerID string,
	compiledOutbounds []protocol.OutboundSpec,
	compiledBalancers []protocol.BalancerSpec,
) []xraycfg.RouteRuleWithSource {
	validTags := make(map[string]bool, len(compiledOutbounds))
	for _, ob := range compiledOutbounds {
		if strings.TrimSpace(ob.Tag) != "" {
			validTags[ob.Tag] = true
		}
	}
	validBalancers := make(map[string]bool, len(compiledBalancers))
	for _, b := range compiledBalancers {
		if b.Enabled && strings.TrimSpace(b.Tag) != "" {
			validBalancers[b.Tag] = true
		}
	}

	localRules := s.state.Rules[workerID]
	out := make([]xraycfg.RouteRuleWithSource, 0, len(localRules))
	for _, r := range localRules {
		out = append(out, xraycfg.RouteRuleWithSource{
			Rule:   r,
			Source: "本机规则",
		})
	}

	profiles := make([]*protocol.RoutingProfileSpec, 0)
	for _, rp := range s.state.RoutingProfiles {
		if routingProfileMatchesWorker(rp, workerID) {
			profiles = append(profiles, rp)
		}
	}
	sort.Slice(profiles, func(i, j int) bool {
		if profiles[i].Priority != profiles[j].Priority {
			return profiles[i].Priority < profiles[j].Priority
		}
		if profiles[i].Name != profiles[j].Name {
			return profiles[i].Name < profiles[j].Name
		}
		return profiles[i].ID < profiles[j].ID
	})

	for _, rp := range profiles {
		for _, r := range rp.Rules {
			if !r.Enabled {
				continue
			}
			if bTag := strings.TrimSpace(r.BalancerTag); bTag != "" {
				if !validBalancers[bTag] {
					continue
				}
			} else if strings.TrimSpace(r.OutboundTag) != "" && !validTags[r.OutboundTag] {
				continue
			}
			cp := r
			cp.Domain = append([]string(nil), r.Domain...)
			cp.IP = append([]string(nil), r.IP...)
			cp.InboundTag = append([]string(nil), r.InboundTag...)
			cp.Protocol = append([]string(nil), r.Protocol...)
			out = append(out, xraycfg.RouteRuleWithSource{
				Rule:   cp,
				Source: rp.Name,
			})
		}
	}
	return out
}
