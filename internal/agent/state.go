package agent

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log"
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
	panelTLSUsageChecker    func(certFile, keyFile string) (bool, string)
	cfBaseURL               string
	aliyunDNSBaseURL        string
	dnspodBaseURL           string
	ddnsLastAttempt         map[string]time.Time
	repoSlug                string
	ghCacheDir              string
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
	workerOnlineUsers       map[string]map[string]int           // workerID -> user email -> active conn count
	workerOnlineUserIPs     map[string]map[string][]string      // workerID -> user email -> active source IPs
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
		s.mu.RUnlock()
		if provider != nil {
			if tok, _ := provider(); strings.TrimSpace(tok) != "" {
				return strings.TrimSpace(tok)
			}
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

func (s *MasterServer) workerActiveSignatureLocked(workerID string, nowMs int64) string {
	parts := make([]string, 0)
	for _, ib := range s.state.Inbounds {
		if ib == nil || ib.WorkerID != workerID || !protocol.InboundActive(*ib, nowMs) {
			continue
		}
		if xraycfg.IsClientlessProtocol(ib.Protocol) {
			parts = append(parts, ib.ID+":standalone")
			continue
		}
		if isInternalRelayInbound(ib) {
			for _, c := range ib.Clients {
				if xraycfg.IsClientActive(c, nowMs) {
					parts = append(parts, ib.ID+":"+c.ID)
				}
			}
			continue
		}
		for _, u := range s.state.Users {
			if u == nil || !u.Enable || (u.ExpiryTime > 0 && u.ExpiryTime <= nowMs) {
				continue
			}
			if userMatchesInbound(u, ib) {
				parts = append(parts, ib.ID+":"+u.ID)
			}
		}
	}
	sort.Strings(parts)
	return strings.Join(parts, ",")
}

func (s *MasterServer) refreshAllSnapshotsLocked(nowMs int64) {
	for id := range s.state.Workers {
		s.activeSnapshot[id] = s.workerActiveSignatureLocked(id, nowMs)
	}
}

func shouldAutoResetAt(resetDay int, lastResetAt int64, now time.Time) bool {
	if resetDay < 1 || resetDay > 28 {
		return false
	}
	boundary := time.Date(now.Year(), now.Month(), resetDay, 0, 0, 0, 0, now.Location())
	if now.Before(boundary) {
		return false
	}
	if lastResetAt > 0 && !boundary.After(time.UnixMilli(lastResetAt)) {
		return false
	}
	return true
}

// ShouldAutoResetUser reports whether a global user with a configured monthly ResetDay (1..28)
// has crossed the current month's reset boundary without having been reset yet.
func ShouldAutoResetUser(u protocol.UserSpec, now time.Time) bool {
	return shouldAutoResetAt(u.ResetDay, u.LastResetAt, now)
}

func shouldAutoResetInbound(ib *protocol.InboundSpec, now time.Time) bool {
	if ib == nil {
		return false
	}
	mode := strings.ToLower(strings.TrimSpace(ib.TrafficReset))
	if mode == "" || mode == "never" {
		return false
	}
	var boundary time.Time
	switch mode {
	case "daily":
		boundary = time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	case "weekly":
		offset := (int(now.Weekday()) + 6) % 7 // Monday = 0
		dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
		boundary = dayStart.AddDate(0, 0, -offset)
	case "monthly":
		boundary = time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	default:
		return false
	}
	if ib.LastTrafficResetAt > 0 && !boundary.After(time.UnixMilli(ib.LastTrafficResetAt)) {
		return false
	}
	return true
}

func (s *MasterServer) runLifecycleTickLocked(now time.Time) bool {
	nowMs := now.UnixMilli()
	changed := false
	type pendingAlert struct {
		key, eventType, title, body string
	}
	var alerts []pendingAlert
	bumpedWorkers := make(map[string]bool)

	for _, ib := range s.state.Inbounds {
		if shouldAutoResetInbound(ib, now) {
			wasQuotaExhausted := ib.TotalGB > 0 && (ib.Up+ib.Down) >= ib.TotalGB
			ib.Up = 0
			ib.Down = 0
			ib.LastTrafficResetAt = nowMs
			changed = true
			if wasQuotaExhausted && ib.WorkerID != "" {
				bumpedWorkers[ib.WorkerID] = true
			}
			log.Printf("[master] auto-reset inbound %s traffic (%s)", ib.ID, ib.TrafficReset)
		}
		if ib != nil && ib.Enabled && ib.ExpiryTime > 0 && ib.ExpiryTime <= nowMs {
			ib.Enabled = false
			changed = true
			if ib.WorkerID != "" {
				bumpedWorkers[ib.WorkerID] = true
			}
			log.Printf("[master] auto-disabled expired inbound %s", ib.ID)
		}
	}

	for workerID, wk := range s.state.Workers {
		isOnline := s.isWorkerOnlineLocked(workerID, wk, now)
		if wasOnline, seen := s.workerWasOnline[workerID]; seen && wasOnline && !isOnline {
			if wk.LastSeen.IsZero() || now.Sub(wk.LastSeen) > 30*time.Second {
				alerts = append(alerts, pendingAlert{
					key:       "offline:" + workerID,
					eventType: "worker_offline",
					title:     fmt.Sprintf("主机离线告警 · %s", wk.Name),
					body:      fmt.Sprintf("Worker %s (%s) 连接已断开且超过 30 秒未恢复。", wk.Name, wk.PublicHost),
				})
			}
		}
		if isOnline || wk.LastSeen.IsZero() || now.Sub(wk.LastSeen) > 30*time.Second {
			s.workerWasOnline[workerID] = isOnline
		}
		for _, cert := range wk.Certs {
			if cert.DaysLeft >= 0 && cert.DaysLeft <= 7 {
				alerts = append(alerts, pendingAlert{
					key:       fmt.Sprintf("cert:%s:%s", workerID, cert.Domain),
					eventType: "cert_expiring",
					title:     fmt.Sprintf("TLS 证书临期 · %s", cert.Domain),
					body:      fmt.Sprintf("主机 %s 上的证书 %s 剩余有效期 %d 天，请检查自动续签。", wk.Name, cert.Domain, cert.DaysLeft),
				})
			}
		}
	}

	for _, u := range s.state.Users {
		if u == nil {
			continue
		}
		userBumped := false
		if ShouldAutoResetUser(*u, now) {
			u.Up = 0
			u.Down = 0
			u.LastResetAt = nowMs
			changed = true
			log.Printf("[master] monthly auto-reset user %s traffic (day=%d)", u.Email, u.ResetDay)
			if !u.Enable && u.QuotaDisabled && (u.ExpiryTime == 0 || u.ExpiryTime > nowMs) {
				u.Enable = true
				u.QuotaDisabled = false
				userBumped = true
				log.Printf("[master] auto-reenabled quota-depleted user %s after monthly reset", u.Email)
			}
		}
		if u.Enable && u.ExpiryTime > 0 && u.ExpiryTime <= nowMs {
			u.Enable = false
			userBumped = true
			log.Printf("[master] auto-disabled expired user %s", u.Email)
		}
		if userBumped {
			for _, ibID := range s.userAuthorizedInboundIDsLocked(u) {
				if ib := s.state.Inbounds[ibID]; ib != nil && ib.WorkerID != "" {
					bumpedWorkers[ib.WorkerID] = true
				}
			}
		}
	}

	for workerID := range s.state.Workers {
		sig := s.workerActiveSignatureLocked(workerID, nowMs)
		prev, existed := s.activeSnapshot[workerID]
		if bumpedWorkers[workerID] || (existed && prev != sig) {
			s.state.Versions[workerID]++
			s.agentNodesSynced = false
			changed = true
			log.Printf("[master] client state changed on worker %s -> configVersion=%d", workerID, s.state.Versions[workerID])
		}
		s.activeSnapshot[workerID] = sig
	}
	if changed {
		if err := s.saveStateLocked(); err != nil {
			log.Printf("[master] warn: lifecycle save state failed: %v", err)
		}
	}
	if len(alerts) > 0 && s.state.Notify != nil && s.state.Notify.Enabled {
		cfgCopy := *s.state.Notify
		for _, al := range alerts {
			a := al
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
				defer cancel()
				_ = s.notifier.Send(ctx, &cfgCopy, a.key, a.eventType, a.title, a.body)
			}()
		}
	}
	return changed
}

// StartWatchers launches background lifecycle, certificate renewal, and throttled worker telemetry flush loops.
func (s *MasterServer) StartWatchers(ctx context.Context) {
	watchCtx, cancel := context.WithCancel(ctx)
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		cancel()
		return
	}
	if s.watcherCancel != nil {
		s.watcherCancel()
	}
	s.watcherCancel = cancel
	s.watcherWG.Add(3)
	s.mu.Unlock()
	go func() {
		defer s.watcherWG.Done()
		ticker := time.NewTicker(1 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-watchCtx.Done():
				return
			case <-ticker.C:
				s.mu.Lock()
				s.runLifecycleTickLocked(time.Now())
				s.mu.Unlock()
			}
		}
	}()

	go func() {
		defer s.watcherWG.Done()
		ticker := time.NewTicker(12 * time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-watchCtx.Done():
				return
			case <-ticker.C:
				s.renewDueMasterCerts(watchCtx)
			}
		}
	}()

	go func() {
		defer s.watcherWG.Done()
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-watchCtx.Done():
				return
			case <-ticker.C:
				if err := s.flushDirtyWorkers(); err != nil {
					log.Printf("[master] warn: flush dirty workers failed: %v", err)
				}
			}
		}
	}()

	s.reconcileDialWorkers()
}

// Close stops active WebSocket sessions, Dial loops, background watchers, flushes pending telemetry, and closes owned DB resources.
func (s *MasterServer) Close() error {
	var closeErr error
	s.closeOnce.Do(func() {
		s.mu.Lock()
		s.closed = true
		sessCancel := s.sessionCancel
		s.sessionCancel = nil
		watcherCancel := s.watcherCancel
		s.watcherCancel = nil
		activeSessions := make([]*workerSession, 0, len(s.sessions))
		for _, sess := range s.sessions {
			if sess != nil {
				activeSessions = append(activeSessions, sess)
			}
		}
		for id, dc := range s.dialCancels {
			if dc != nil {
				dc()
			}
			delete(s.dialCancels, id)
		}
		clear(s.dialWake)
		s.mu.Unlock()

		if sessCancel != nil {
			sessCancel()
		}
		for _, sess := range activeSessions {
			sess.closeNow()
		}
		s.sessionWG.Wait()

		if watcherCancel != nil {
			watcherCancel()
		}
		s.watcherWG.Wait()
		if err := s.flushDirtyWorkers(); err != nil {
			closeErr = err
		}
		if s.ownsDB && s.store != nil {
			if err := s.store.Close(); err != nil && closeErr == nil {
				closeErr = err
			}
		}
	})
	return closeErr
}

func (s *MasterServer) hydrateOnlineStateLocked(ib *protocol.InboundSpec, now time.Time) {
	if ib == nil {
		return
	}
	ib.OnlineCount = 0
	wk, exists := s.state.Workers[ib.WorkerID]
	workerOnline := exists && s.isWorkerOnlineLocked(ib.WorkerID, wk, now)
	onlineMap := s.workerOnlineUsers[ib.WorkerID]
	for i := range ib.Clients {
		email := strings.TrimSpace(ib.Clients[i].Email)
		isOnline := workerOnline && email != "" && onlineMap[email] > 0
		ib.Clients[i].Online = isOnline
		if isOnline {
			ib.OnlineCount++
		}
	}
}

func (s *MasterServer) hydrateShareLinksLocked(ib *protocol.InboundSpec) {
	publicHost := "127.0.0.1"
	if wk, ok := s.state.Workers[ib.WorkerID]; ok && strings.TrimSpace(wk.PublicHost) != "" {
		publicHost = wk.PublicHost
	}
	hosts := s.matchingHostsForInboundLocked(ib.ID)
	firstLink := ""
	for i := range ib.Clients {
		ib.Clients[i].ShareLink = cores.BuildClientShareLink(*ib, ib.Clients[i], publicHost)
		if len(hosts) > 0 {
			hostLinks := make([]protocol.ClientHostLink, 0, len(hosts))
			for _, h := range hosts {
				addrs := expandHostAddresses(h.Address)
				for idx, addr := range addrs {
					hLink, hRemark, effPort := buildOverriddenClientShareLink(*ib, ib.Clients[i], publicHost, h, addr, idx, len(addrs))
					if strings.TrimSpace(hLink) == "" {
						continue
					}
					hostLinks = append(hostLinks, protocol.ClientHostLink{
						HostID:    h.ID,
						Remark:    hRemark,
						Address:   addr,
						Port:      effPort,
						Tags:      append([]string(nil), h.Tags...),
						ShareLink: hLink,
					})
				}
			}
			ib.Clients[i].HostLinks = hostLinks
		} else {
			ib.Clients[i].HostLinks = nil
		}
		if firstLink == "" && ib.Clients[i].Enable && ib.Clients[i].ShareLink != "" {
			firstLink = ib.Clients[i].ShareLink
		}
	}
	if firstLink == "" && len(ib.Clients) > 0 {
		firstLink = ib.Clients[0].ShareLink
	}
	if firstLink == "" && cores.IsClientless(ib.Core, ib.Protocol) {
		firstLink = cores.BuildStandaloneShareLink(*ib, publicHost)
	}
	ib.ShareLink = firstLink
}

func (s *MasterServer) ensureDefaultOutboundsLocked(workerID string) []protocol.OutboundSpec {
	list := s.state.Outbounds[workerID]
	if len(list) == 0 {
		list = []protocol.OutboundSpec{
			{ID: "ob-direct", Tag: "direct", Remark: "直连 (Freedom)", Protocol: "freedom", IsDefault: true},
			{ID: "ob-blocked", Tag: "blocked", Remark: "黑洞拦截 (Blackhole)", Protocol: "blackhole"},
		}
		s.state.Outbounds[workerID] = list
	}
	return list
}

func (s *MasterServer) buildRedactedExportSnapshotLocked() persistedState {
	snapshot := s.state
	if snapshot.Inbounds == nil {
		snapshot.Inbounds = make(map[string]*protocol.InboundSpec)
	}
	if snapshot.Users == nil {
		snapshot.Users = make(map[string]*protocol.UserSpec)
	}
	if snapshot.Hosts == nil {
		snapshot.Hosts = make(map[string]*protocol.HostOverrideSpec)
	}
	if snapshot.GlobalOutbounds == nil {
		snapshot.GlobalOutbounds = make(map[string]*protocol.GlobalOutboundSpec)
	}
	if snapshot.RoutingProfiles == nil {
		snapshot.RoutingProfiles = make(map[string]*protocol.RoutingProfileSpec)
	}
	if snapshot.Balancers == nil {
		snapshot.Balancers = make(map[string]*protocol.BalancerSpec)
	}
	if snapshot.WorkerDefaultOutbound == nil {
		snapshot.WorkerDefaultOutbound = make(map[string]string)
	}
	if snapshot.Versions == nil {
		snapshot.Versions = make(map[string]int64)
	}
	if snapshot.Outbounds == nil {
		snapshot.Outbounds = make(map[string][]protocol.OutboundSpec)
	}
	if snapshot.Rules == nil {
		snapshot.Rules = make(map[string][]protocol.RoutingRuleSpec)
	}
	if snapshot.DNSProviders == nil {
		snapshot.DNSProviders = make(map[string]*dnsProviderRecord)
	}
	if snapshot.ManagedCerts == nil {
		snapshot.ManagedCerts = make(map[string]*managedCertRecord)
	}

	// Clone and redact workers without mutating live in-memory state.
	redactedWorkers := make(map[string]*protocol.WorkerInfo, len(s.state.Workers))
	for id, wk := range s.state.Workers {
		if wk == nil {
			continue
		}
		cp := *wk
		cp.Token = ""
		cp.HasToken = false
		cp.WSConnected = false
		cp.DialLastError = ""
		cp.DialProxy = protocol.RedactProxyURL(wk.DialProxy)
		redactedWorkers[id] = &cp
	}
	snapshot.Workers = redactedWorkers

	// Never export plaintext Cloudflare API, DNS provider, notification, per-worker tokens, or proxy passwords outside Master local state.
	snapshot.Cloudflare = nil
	snapshot.DNSProviders = nil
	if snapshot.Notify != nil {
		redactedNotify := *snapshot.Notify
		redactedNotify.TelegramBotToken = ""
		redactedNotify.WebhookSecret = ""
		snapshot.Notify = &redactedNotify
	}
	return snapshot
}

func (s *MasterServer) exportStateSnapshotBytes() ([]byte, error) {
	s.mu.RLock()
	snapshot := s.buildRedactedExportSnapshotLocked()
	out := map[string]any{
		"success":    true,
		"version":    GetMasterVersion(),
		"exportedAt": time.Now().UTC().Format(time.RFC3339),
		"state":      snapshot,
	}
	raw, err := json.Marshal(out)
	s.mu.RUnlock()
	return raw, err
}

// ExportStateSnapshot returns the full redacted Master Agent state snapshot for backup export.
func (s *MasterServer) ExportStateSnapshot() (map[string]any, error) {
	rawOut, err := s.exportStateSnapshotBytes()
	if err != nil {
		return nil, err
	}
	var generic map[string]any
	if err := json.Unmarshal(rawOut, &generic); err != nil {
		return nil, err
	}
	return generic, nil
}

// ImportStateSnapshot restores Master Agent state from a backup snapshot (and atomically syncs agent nodes in SQLite).
func (s *MasterServer) ImportStateSnapshot(raw any) (map[string]int, error) {
	encoded, err := json.Marshal(raw)
	if err != nil {
		return nil, err
	}
	return s.importStateSnapshotBytes(encoded)
}

func (s *MasterServer) importStateSnapshotBytes(raw []byte) (map[string]int, error) {
	var payload struct {
		State *persistedState `json:"state"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, err
	}
	if payload.State == nil {
		return nil, fmt.Errorf("invalid backup JSON: missing state object")
	}
	imported := *payload.State

	if imported.Workers == nil && imported.Inbounds == nil && imported.Users == nil &&
		imported.Hosts == nil && imported.GlobalOutbounds == nil && imported.RoutingProfiles == nil &&
		imported.Balancers == nil && imported.Outbounds == nil && imported.Rules == nil {
		return nil, fmt.Errorf("invalid backup JSON: missing state fields")
	}

	if imported.Workers == nil {
		imported.Workers = make(map[string]*protocol.WorkerInfo)
	}
	if imported.Inbounds == nil {
		imported.Inbounds = make(map[string]*protocol.InboundSpec)
	}
	if imported.Users == nil {
		imported.Users = make(map[string]*protocol.UserSpec)
	}
	if imported.Hosts == nil {
		imported.Hosts = make(map[string]*protocol.HostOverrideSpec)
	}
	if imported.GlobalOutbounds == nil {
		imported.GlobalOutbounds = make(map[string]*protocol.GlobalOutboundSpec)
	}
	if imported.RoutingProfiles == nil {
		imported.RoutingProfiles = make(map[string]*protocol.RoutingProfileSpec)
	}
	if imported.Balancers == nil {
		imported.Balancers = make(map[string]*protocol.BalancerSpec)
	}
	if imported.WorkerDefaultOutbound == nil {
		imported.WorkerDefaultOutbound = make(map[string]string)
	}
	if imported.Versions == nil {
		imported.Versions = make(map[string]int64)
	}
	if imported.Outbounds == nil {
		imported.Outbounds = make(map[string][]protocol.OutboundSpec)
	}
	if imported.Rules == nil {
		imported.Rules = make(map[string][]protocol.RoutingRuleSpec)
	}
	if imported.DNSProviders == nil {
		imported.DNSProviders = make(map[string]*dnsProviderRecord)
	}
	if imported.ManagedCerts == nil {
		imported.ManagedCerts = make(map[string]*managedCertRecord)
	}

	s.mu.Lock()
	for id, wk := range imported.Workers {
		if wk == nil {
			continue
		}
		wk.HasToken = false
		wk.WSConnected = false
		prev := s.state.Workers[id]
		if strings.TrimSpace(wk.Token) == "" {
			if prev != nil && strings.TrimSpace(prev.Token) != "" {
				wk.Token = prev.Token
			}
		}
		if prev != nil && strings.TrimSpace(prev.DialProxy) != "" &&
			(prev.DialEndpoint == wk.DialEndpoint || prev.PublicHost == wk.PublicHost) {
			if strings.TrimSpace(wk.DialProxy) == "" || wk.DialProxy == protocol.RedactProxyURL(prev.DialProxy) {
				wk.DialProxy = prev.DialProxy
			}
		}
	}
	for _, ib := range imported.Inbounds {
		if ib == nil || ib.Hysteria2Settings == nil || strings.TrimSpace(ib.Hysteria2Settings.PortHopping) == "" {
			continue
		}
		if hop, err := protocol.ValidatePortHopping(ib.Hysteria2Settings.PortHopping); err == nil {
			ib.Hysteria2Settings.PortHopping = hop
		} else {
			ib.Hysteria2Settings.PortHopping = ""
		}
	}
	if imported.Cloudflare == nil {
		imported.Cloudflare = s.state.Cloudflare
	}
	if len(imported.DNSProviders) == 0 {
		imported.DNSProviders = s.state.DNSProviders
	} else {
		for id, p := range imported.DNSProviders {
			if p == nil {
				continue
			}
			prev := s.state.DNSProviders[id]
			if prev == nil {
				continue
			}
			if strings.TrimSpace(p.Config.APIToken) == "" && strings.TrimSpace(prev.Config.APIToken) != "" {
				p.Config.APIToken = prev.Config.APIToken
			}
			if strings.TrimSpace(p.Config.AccessKeyID) == "" && strings.TrimSpace(prev.Config.AccessKeyID) != "" {
				p.Config.AccessKeyID = prev.Config.AccessKeyID
			}
			if strings.TrimSpace(p.Config.AccessKeySecret) == "" && strings.TrimSpace(prev.Config.AccessKeySecret) != "" {
				p.Config.AccessKeySecret = prev.Config.AccessKeySecret
			}
		}
	}
	if imported.Notify == nil {
		imported.Notify = s.state.Notify
	} else if s.state.Notify != nil {
		if imported.Notify.TelegramBotToken == "" {
			imported.Notify.TelegramBotToken = s.state.Notify.TelegramBotToken
		}
		if imported.Notify.WebhookSecret == "" {
			imported.Notify.WebhookSecret = s.state.Notify.WebhookSecret
		}
	}
	if imported.TrafficHistory == nil {
		imported.TrafficHistory = make(map[string][]protocol.TrafficBucket)
	}
	if imported.NetDiagHistory == nil {
		imported.NetDiagHistory = make(map[string][]protocol.NetDiagHistoryPoint)
	}
	if imported.RevokedWorkers == nil {
		imported.RevokedWorkers = make(map[string]int64)
	}
	imported.WorkerGroups = normalizeWorkerGroups(imported.WorkerGroups)
	s.state = imported
	s.migrateLegacyCloudflareProviderLocked()
	for _, ib := range s.state.Inbounds {
		if ib != nil && isInternalRelayInbound(ib) {
			s.hydrateShareLinksLocked(ib)
		}
	}
	bumpedWorkers := make(map[string]struct{})
	for id := range s.state.Workers {
		bumpedWorkers[id] = struct{}{}
	}
	for _, ib := range s.state.Inbounds {
		if ib != nil && strings.TrimSpace(ib.WorkerID) != "" {
			bumpedWorkers[ib.WorkerID] = struct{}{}
		}
	}
	for id := range bumpedWorkers {
		s.state.Versions[id]++
	}
	s.refreshAllSnapshotsLocked(time.Now().UnixMilli())
	var staleDialCancels []context.CancelFunc
	var staleSessions []*workerSession
	for wid := range s.activeSnapshot {
		if _, exists := s.state.Workers[wid]; !exists {
			delete(s.activeSnapshot, wid)
		}
	}
	for wid := range s.workerEverWS {
		if _, exists := s.state.Workers[wid]; !exists {
			delete(s.workerEverWS, wid)
		}
	}
	for wid := range s.workerLogs {
		if _, exists := s.state.Workers[wid]; !exists {
			delete(s.workerLogs, wid)
		}
	}
	for wid := range s.workerLogsUpdatedAt {
		if _, exists := s.state.Workers[wid]; !exists {
			delete(s.workerLogsUpdatedAt, wid)
		}
	}
	for wid := range s.workerLogsWantedUntil {
		if _, exists := s.state.Workers[wid]; !exists {
			delete(s.workerLogsWantedUntil, wid)
		}
	}
	for wid := range s.workerLogsWaiters {
		if _, exists := s.state.Workers[wid]; !exists {
			delete(s.workerLogsWaiters, wid)
		}
	}
	for wid := range s.pendingCommands {
		if _, exists := s.state.Workers[wid]; !exists {
			delete(s.pendingCommands, wid)
		}
	}
	for wid := range s.pendingCertSyncDomains {
		if _, exists := s.state.Workers[wid]; !exists {
			delete(s.pendingCertSyncDomains, wid)
		}
	}
	for wid := range s.workerOnlineUsers {
		if _, exists := s.state.Workers[wid]; !exists {
			delete(s.workerOnlineUsers, wid)
		}
	}
	for wid := range s.workerOnlineUserIPs {
		if _, exists := s.state.Workers[wid]; !exists {
			delete(s.workerOnlineUserIPs, wid)
		}
	}
	for wid := range s.workerWasOnline {
		if _, exists := s.state.Workers[wid]; !exists {
			delete(s.workerWasOnline, wid)
		}
	}
	for wid := range s.metricsHistory {
		if _, exists := s.state.Workers[wid]; !exists {
			delete(s.metricsHistory, wid)
		}
	}
	for wid, cancel := range s.dialCancels {
		if _, exists := s.state.Workers[wid]; !exists {
			if cancel != nil {
				staleDialCancels = append(staleDialCancels, cancel)
			}
			delete(s.dialCancels, wid)
			delete(s.dialWake, wid)
		}
	}
	for wid := range s.sessions {
		if _, exists := s.state.Workers[wid]; !exists {
			if sess := s.closeWorkerSessionLocked(wid); sess != nil {
				staleSessions = append(staleSessions, sess)
			}
		}
	}
	for k := range s.outboundTests {
		if rest, ok := strings.CutPrefix(k, "worker:"); ok {
			wid, _, hasColon := strings.Cut(rest, ":")
			if hasColon {
				if _, exists := s.state.Workers[wid]; !exists {
					delete(s.outboundTests, k)
				}
			}
		}
	}
	for uid := range s.ipLimitStrikes {
		if _, exists := s.state.Users[uid]; !exists {
			delete(s.ipLimitStrikes, uid)
		}
	}
	if err := s.saveStateLocked(); err != nil {
		s.mu.Unlock()
		return nil, err
	}
	workersCount := len(s.state.Workers)
	inboundsCount := len(s.state.Inbounds)
	usersCount := len(s.state.Users)
	s.mu.Unlock()

	for _, cancel := range staleDialCancels {
		cancel()
	}
	for _, sess := range staleSessions {
		sess.closeNow()
	}

	s.reconcileDialWorkers()

	log.Printf("[master] imported state snapshot (workers=%d, inbounds=%d, users=%d)", workersCount, inboundsCount, usersCount)
	return map[string]int{
		"workersCount":  workersCount,
		"inboundsCount": inboundsCount,
		"usersCount":    usersCount,
	}, nil
}

func (s *MasterServer) handleStateExport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	raw, err := s.exportStateSnapshotBytes()
	if err != nil {
		writeInternalError(w, http.StatusInternalServerError, "state.export", err, "failed to export state")
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(raw)
}

func (s *MasterServer) handleStateImport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var rawBody json.RawMessage
	if !decodeJSONWithLimit(w, r, &rawBody, maxAgentImportBodyBytes) {
		return
	}
	counts, err := s.importStateSnapshotBytes(rawBody)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success":       true,
		"workersCount":  counts["workersCount"],
		"inboundsCount": counts["inboundsCount"],
		"usersCount":    counts["usersCount"],
	})
}

func (s *MasterServer) addPendingCertSyncDomainLocked(workerID, domain string) {
	dom := strings.ToLower(strings.TrimSpace(domain))
	if workerID == "" || dom == "" {
		return
	}
	if s.pendingCertSyncDomains == nil {
		s.pendingCertSyncDomains = make(map[string][]string)
	}
	existing := s.pendingCertSyncDomains[workerID]
	for _, item := range existing {
		if strings.EqualFold(strings.TrimSpace(item), dom) {
			return
		}
	}
	next := append(existing, dom)
	sort.Strings(next)
	s.pendingCertSyncDomains[workerID] = next
}

// WorkerSummarySnapshot is a lightweight status summary of an Agent Worker for Telegram/API diagnostics.
type WorkerSummarySnapshot struct {
	ID               string
	Name             string
	Region           string
	PublicHost       string
	Online           bool
	XrayInstalled    bool
	XrayRunning      bool
	SingboxInstalled bool
	SingboxRunning   bool
	LastError        string
}

// CertSummarySnapshot summarizes a Master-managed or Worker-local TLS certificate.
type CertSummarySnapshot struct {
	Domain     string
	Source     string // "master" | "worker"
	WorkerName string
	DaysLeft   int
	Method     string
}

// ListWorkerSummaries returns a sorted list of worker status snapshots.
func (s *MasterServer) ListWorkerSummaries() []WorkerSummarySnapshot {
	if s == nil {
		return nil
	}
	now := time.Now()
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]WorkerSummarySnapshot, 0, len(s.state.Workers))
	for wid, wk := range s.state.Workers {
		if wk == nil {
			continue
		}
		out = append(out, WorkerSummarySnapshot{
			ID:               wid,
			Name:             wk.Name,
			Region:           wk.Region,
			PublicHost:       wk.PublicHost,
			Online:           s.isWorkerOnlineLocked(wid, wk, now),
			XrayInstalled:    wk.XrayInstalled,
			XrayRunning:      wk.XrayRunning,
			SingboxInstalled: wk.SingboxInstalled,
			SingboxRunning:   wk.SingboxRunning,
			LastError:        strings.TrimSpace(wk.LastError),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Online != out[j].Online {
			return out[i].Online
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out
}

// ListCertSummaries returns Master-managed and Worker-local certificates sorted by DaysLeft ascending.
func (s *MasterServer) ListCertSummaries() []CertSummarySnapshot {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	certMgr, metaSnap, providerNames, usageChecker := s.snapshotManagedCertMetaLocked()
	var out []CertSummarySnapshot
	for wid, wk := range s.state.Workers {
		if wk == nil {
			continue
		}
		wName := strings.TrimSpace(wk.Name)
		if wName == "" {
			wName = wid
		}
		for _, c := range wk.Certs {
			out = append(out, CertSummarySnapshot{
				Domain:     c.Domain,
				Source:     "worker",
				WorkerName: wName,
				DaysLeft:   c.DaysLeft,
				Method:     "worker",
			})
		}
	}
	s.mu.RUnlock()

	for _, mc := range buildManagedCertInfos(certMgr, metaSnap, providerNames, usageChecker) {
		out = append(out, CertSummarySnapshot{
			Domain:   mc.Domain,
			Source:   "master",
			DaysLeft: mc.DaysLeft,
			Method:   mc.Method,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].DaysLeft != out[j].DaysLeft {
			return out[i].DaysLeft < out[j].DaysLeft
		}
		return strings.ToLower(out[i].Domain) < strings.ToLower(out[j].Domain)
	})
	return out
}

// DispatchRestartCommand finds a matching worker by ID/name and enqueues restart_xray or restart_singbox.
func (s *MasterServer) DispatchRestartCommand(workerQuery, core string) (string, string, error) {
	if s == nil {
		return "", "", fmt.Errorf("agent hub is disabled")
	}
	q := strings.ToLower(strings.TrimSpace(workerQuery))
	if q == "" {
		return "", "", fmt.Errorf("请指定主机名称或 ID")
	}
	now := time.Now()
	s.mu.Lock()
	var matchedID string
	var matchedWk *protocol.WorkerInfo
	var partialMatches []string
	for wid, wk := range s.state.Workers {
		if wk == nil {
			continue
		}
		if strings.EqualFold(wid, q) || strings.EqualFold(strings.TrimSpace(wk.Name), q) {
			matchedID = wid
			matchedWk = wk
			break
		}
		if strings.Contains(strings.ToLower(wid), q) || strings.Contains(strings.ToLower(wk.Name), q) {
			partialMatches = append(partialMatches, wid)
		}
	}
	if matchedWk == nil {
		if len(partialMatches) == 1 {
			matchedID = partialMatches[0]
			matchedWk = s.state.Workers[matchedID]
		} else if len(partialMatches) > 1 {
			s.mu.Unlock()
			return "", "", fmt.Errorf("匹配到多台主机 (%s)，请使用更精确的名称或 ID", strings.Join(partialMatches, ", "))
		} else {
			s.mu.Unlock()
			return "", "", fmt.Errorf("未找到匹配主机 %q", workerQuery)
		}
	}
	wName := strings.TrimSpace(matchedWk.Name)
	if wName == "" {
		wName = matchedID
	}
	if !s.isWorkerOnlineLocked(matchedID, matchedWk, now) {
		s.mu.Unlock()
		return wName, "", fmt.Errorf("主机 %s 当前离线，无法下发重启命令", wName)
	}
	normCore := strings.ToLower(strings.TrimSpace(core))
	action := "restart_xray"
	switch normCore {
	case "singbox", "sing-box", "sb":
		action = "restart_singbox"
	case "xray", "":
		if normCore == "" && !matchedWk.XrayInstalled && !matchedWk.XrayRunning && (matchedWk.SingboxInstalled || matchedWk.SingboxRunning) {
			action = "restart_singbox"
		}
	default:
		s.mu.Unlock()
		return wName, "", fmt.Errorf("不支持的内核参数 %q（可选 xray / sing-box）", core)
	}
	s.enqueuePendingCommandLocked(matchedID, protocol.WorkerCommand{
		ID:        fmt.Sprintf("tg-%d", time.Now().UnixNano()),
		Action:    action,
		CreatedAt: time.Now().UTC(),
	})
	s.signalWorkerSessionLocked(matchedID)
	s.mu.Unlock()
	return wName, action, nil
}

// ExecuteWorkerCommandSync dispatches a command to an online WS worker session and awaits its CommandResult.
func (s *MasterServer) ExecuteWorkerCommandSync(ctx context.Context, workerID string, cmd protocol.WorkerCommand) (protocol.CommandResult, error) {
	if s == nil {
		return protocol.CommandResult{}, fmt.Errorf("agent master not initialized")
	}
	if strings.TrimSpace(cmd.ID) == "" {
		cmd.ID = fmt.Sprintf("sync-%d", time.Now().UnixNano())
	}
	if cmd.CreatedAt.IsZero() {
		cmd.CreatedAt = time.Now().UTC()
	}
	ch := make(chan protocol.CommandResult, 1)

	s.mu.Lock()
	wk := s.state.Workers[workerID]
	sess := s.sessions[workerID]
	if wk == nil || sess == nil {
		s.mu.Unlock()
		return protocol.CommandResult{}, fmt.Errorf("worker %s is not connected via WebSocket", workerID)
	}
	if s.cmdWaiters == nil {
		s.cmdWaiters = make(map[string]chan protocol.CommandResult)
	}
	s.cmdWaiters[cmd.ID] = ch
	s.enqueuePendingCommandLocked(workerID, cmd)
	sess.signalPush()
	s.mu.Unlock()

	defer func() {
		s.mu.Lock()
		delete(s.cmdWaiters, cmd.ID)
		s.mu.Unlock()
	}()

	select {
	case res := <-ch:
		return res, nil
	case <-ctx.Done():
		return protocol.CommandResult{}, ctx.Err()
	}
}

func (s *MasterServer) enqueuePendingCommandLocked(workerID string, cmd protocol.WorkerCommand) int {
	if s.pendingCommands == nil {
		s.pendingCommands = make(map[string][]protocol.WorkerCommand)
	}
	if s.pendingCertSyncDomains == nil {
		s.pendingCertSyncDomains = make(map[string][]string)
	}
	queue := s.pendingCommands[workerID]
	if cmd.Action == "sync_cert" {
		dom := strings.ToLower(strings.TrimSpace(cmd.Domain))
		cmd.Domain = dom
		replaced := false
		for i := range queue {
			if queue[i].Action == "sync_cert" && strings.EqualFold(strings.TrimSpace(queue[i].Domain), dom) {
				queue[i] = cmd
				replaced = true
				break
			}
		}
		if !replaced {
			queue = append(queue, cmd)
		}
		if dom != "" {
			s.addPendingCertSyncDomainLocked(workerID, dom)
		}
	} else {
		queue = append(queue, cmd)
	}
	if len(queue) > maxPendingWorkerCommands {
		over := len(queue) - maxPendingWorkerCommands
		compacted := make([]protocol.WorkerCommand, 0, len(queue))
		for _, item := range queue {
			if over > 0 && item.Action != "sync_cert" {
				over--
				continue
			}
			compacted = append(compacted, item)
		}
		if len(compacted) > maxPendingWorkerCommands {
			compacted = append([]protocol.WorkerCommand(nil), compacted[len(compacted)-maxPendingWorkerCommands:]...)
		}
		queue = compacted
	}
	s.pendingCommands[workerID] = queue
	return len(queue)
}

func (s *MasterServer) drainWorkerCommandsLocked(workerID string) ([]protocol.WorkerCommand, bool) {
	cmds := append([]protocol.WorkerCommand(nil), s.pendingCommands[workerID]...)
	delete(s.pendingCommands, workerID)
	persistedDomains := append([]string(nil), s.pendingCertSyncDomains[workerID]...)
	delete(s.pendingCertSyncDomains, workerID)

	seenSync := make(map[string]struct{}, len(cmds))
	hadSyncCert := len(persistedDomains) > 0
	for _, c := range cmds {
		if c.Action == "sync_cert" {
			hadSyncCert = true
			if d := strings.ToLower(strings.TrimSpace(c.Domain)); d != "" {
				seenSync[d] = struct{}{}
			}
		}
	}
	if s.certMgr != nil && len(persistedDomains) > 0 {
		for _, rawDom := range persistedDomains {
			dom := strings.ToLower(strings.TrimSpace(rawDom))
			if dom == "" {
				continue
			}
			if _, ok := seenSync[dom]; ok {
				continue
			}
			certPEM, keyPEM, err := s.certMgr.ReadCertPEM(dom)
			if err != nil {
				continue
			}
			seenSync[dom] = struct{}{}
			cmds = append(cmds, protocol.WorkerCommand{
				ID:        fmt.Sprintf("cmd-%d-%s", time.Now().UnixNano(), workerID),
				Action:    "sync_cert",
				Domain:    dom,
				CertPEM:   string(certPEM),
				KeyPEM:    string(keyPEM),
				CreatedAt: time.Now().UTC(),
			})
		}
	}
	return cmds, hadSyncCert
}

func (s *MasterServer) buildPendingCertSyncSnapshotLocked() map[string][]string {
	out := make(map[string][]string)
	addWorkerDom := func(wid, rawDom string) {
		if _, exists := s.state.Workers[wid]; !exists {
			return
		}
		dom := strings.ToLower(strings.TrimSpace(rawDom))
		if dom == "" {
			return
		}
		for _, existing := range out[wid] {
			if existing == dom {
				return
			}
		}
		out[wid] = append(out[wid], dom)
	}
	for wid, domains := range s.pendingCertSyncDomains {
		for _, dom := range domains {
			addWorkerDom(wid, dom)
		}
	}
	for wid, cmds := range s.pendingCommands {
		for _, cmd := range cmds {
			if cmd.Action == "sync_cert" {
				addWorkerDom(wid, cmd.Domain)
			}
		}
	}
	for wid := range out {
		sort.Strings(out[wid])
	}
	return out
}
