package agent

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/certmgr/acmedns"
	certstore "github.com/wkwbk/MiHub/internal/agent/certmgr/store"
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
	dnsProviderTypeCloudflare = "cloudflare"
	dnsProviderTypeAliyun     = "aliyun"
	dnsProviderTypeDNSPod     = "dnspod"
)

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
	dirtyTables             uint32                        // protected by s.mu; bitmask of dirty DB tables
	persistedDigests        map[string]map[string]string // protected by persistMu
	persistedTrafficBuckets map[string]map[string]protocol.TrafficCounter
	watcherCancel           context.CancelFunc
	watcherWG               sync.WaitGroup
	bgWG                    sync.WaitGroup
	closed                  bool
	closeOnce               sync.Once
	inProcessOnce           sync.Once
	inProcessMux            *http.ServeMux
	certStore               *certstore.Store
	dnsIssuer               *acmedns.Issuer
	notifier                *notify.Notifier
	outboundPolicy          netutil.OutboundPolicy
	state                   persistedState
	profileBindings         map[string]protocol.ProfileAuthBinding
	dirtyMemberTraffic      map[memberTrafficBucketKey]protocol.TrafficCounter
	hub                     *wsHub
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
	panel                   *panelBroker
	probeCoresMu            sync.Mutex
	probeCoresCache         map[string]probe.CoreInfo
	probeCoresExpiry        time.Time
}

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
	initCertStore := certstore.New(filepath.Join(dataDir, "certs"))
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
		certStore:               initCertStore,
		dnsIssuer:               acmedns.NewIssuer(initCertStore),
		notifier:                notify.NewNotifier(),
		profileBindings:         make(map[string]protocol.ProfileAuthBinding),
		dirtyMemberTraffic:      make(map[memberTrafficBucketKey]protocol.TrafficCounter),
		hub:                     newWSHub(context.Background()),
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
		panel:                   newPanelBroker(),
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
	if err := certstore.ValidateCertDomain(dom); err != nil {
		return "", "", false
	}
	s.mu.RLock()
	cm := s.certStore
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
	cm := s.certStore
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
	slices.SortFunc(list, func(a, b protocol.UserSpec) int {
		if c := cmp.Compare(b.CreatedAt, a.CreatedAt); c != 0 {
			return c
		}
		return cmp.Compare(strings.ToLower(a.Email), strings.ToLower(b.Email))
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
		TelemetryKey:  u.EffectiveTelemetryKey(),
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
	nowMs := time.Now().UnixMilli()
	for _, ib := range s.state.Inbounds {
		if ib != nil && ib.WorkerID == workerID && ib.Enabled && s.userAuthorizedForInboundLocked(u, ib, nowMs) {
			return true
		}
	}
	return false
}

func (s *MasterServer) userAuthorizedInboundIDsLocked(u *protocol.UserSpec) []string {
	if u == nil {
		return nil
	}
	nowMs := time.Now().UnixMilli()
	out := make([]string, 0)
	for _, ib := range s.state.Inbounds {
		if s.userAuthorizedForInboundLocked(u, ib, nowMs) {
			out = append(out, ib.ID)
		}
	}
	slices.Sort(out)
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
		authIDs := s.authorizedUserIDsForInboundLocked(ib, now.UnixMilli())
		matched := make([]*protocol.UserSpec, 0, len(authIDs))
		for uid := range authIDs {
			if u := s.state.Users[uid]; u != nil {
				matched = append(matched, u)
			}
		}
		slices.SortFunc(matched, func(a, b *protocol.UserSpec) int {
			if c := cmp.Compare(strings.ToLower(a.Email), strings.ToLower(b.Email)); c != 0 {
				return c
			}
			return cmp.Compare(a.ID, b.ID)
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

func (s *MasterServer) markDirtyTablesLocked(mask uint32) {
	s.dirtyTables |= mask
}

func (s *MasterServer) isWorkerOnlineLocked(workerID string, _ *protocol.WorkerInfo, _ time.Time) bool {
	return s.hub != nil && s.hub.hasSession(workerID)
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

	if u.EffectiveTelemetryKey() != "" || strings.TrimSpace(u.Email) != "" {
		workerSeen := make(map[string]bool)
		var onlineWorkers []string
		ipSet := make(map[string]struct{})
		for wkID, wk := range s.state.Workers {
			if !s.isWorkerOnlineLocked(wkID, wk, now) {
				continue
			}
			ips := lookupOnlineIPsByUser(s.workerOnlineUserIPs[wkID], u)
			hasCount := lookupOnlineCountByUser(s.workerOnlineUsers[wkID], u) > 0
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
		slices.Sort(onlineWorkers)
		if len(onlineWorkers) > 0 {
			cp.OnlineWorkers = onlineWorkers
		}
		if len(ipSet) > 0 {
			onlineIPs := make([]string, 0, len(ipSet))
			for ip := range ipSet {
				onlineIPs = append(onlineIPs, ip)
			}
			slices.Sort(onlineIPs)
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
	slices.SortFunc(links, func(a, b protocol.UserInboundLink) int {
		if c := cmp.Compare(a.WorkerName, b.WorkerName); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Port, b.Port); c != 0 {
			return c
		}
		return cmp.Compare(a.InboundID, b.InboundID)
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
	base := s.workerBaseOutboundsLocked(workerID)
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
	slices.SortFunc(globals, func(a, b *protocol.GlobalOutboundSpec) int {
		if c := cmp.Compare(a.Tag, b.Tag); c != 0 {
			return c
		}
		return cmp.Compare(a.ID, b.ID)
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
			if out[i].Tag == defTag {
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
	slices.SortFunc(profiles, func(a, b *protocol.RoutingProfileSpec) int {
		if c := cmp.Compare(a.Priority, b.Priority); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Name, b.Name); c != 0 {
			return c
		}
		return cmp.Compare(a.ID, b.ID)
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

// EnsureOwnerUserLocked guarantees that the built-in system owner identity (usr_owner) exists in memory.
// Returns the owner UserSpec and true if a new owner record was created or normalized.
func (s *MasterServer) EnsureOwnerUserLocked() (*protocol.UserSpec, bool, error) {
	if s.state.Users == nil {
		s.state.Users = make(map[string]*protocol.UserSpec)
	}
	if existing, ok := s.state.Users[protocol.OwnerUserID]; ok && existing != nil {
		changed := false
		if !existing.IsOwner {
			existing.IsOwner = true
			changed = true
		}
		if strings.TrimSpace(existing.TelemetryKey) == "" {
			existing.TelemetryKey = protocol.OwnerUserID
			changed = true
		}
		if existing.AuthMode != protocol.UserAuthModeProfile {
			existing.AuthMode = protocol.UserAuthModeProfile
			changed = true
		}
		return existing, changed, nil
	}
	for _, u := range s.state.Users {
		if u != nil && u.IsOwner {
			return u, false, nil
		}
	}
	uuidVal, err := xraycfg.GenerateUUIDv4()
	if err != nil {
		return nil, false, err
	}
	passVal, err := xraycfg.GenerateUUIDv4()
	if err != nil {
		return nil, false, err
	}
	email := protocol.OwnerDefaultEmail
	for _, other := range s.state.Users {
		if other != nil && strings.EqualFold(strings.TrimSpace(other.Email), email) {
			email = protocol.OwnerUserID + "@local"
			break
		}
	}
	nowISO := time.Now().UTC().Format(time.RFC3339)
	owner := &protocol.UserSpec{
		ID:           protocol.OwnerUserID,
		IsOwner:      true,
		TelemetryKey: protocol.OwnerUserID,
		Email:        email,
		UUID:         uuidVal,
		Password:     passVal,
		Flow:         "xtls-rprx-vision",
		Enable:       true,
		AuthMode:     protocol.UserAuthModeProfile,
		InboundScope: "manual",
		InboundIDs:   []string{},
		CreatedAt:    nowISO,
		UpdatedAt:    nowISO,
	}
	s.state.Users[owner.ID] = owner
	return owner, true, nil
}

// EnsureOwnerUser ensures the built-in system owner identity exists and persists it if created or normalized.
func (s *MasterServer) EnsureOwnerUser(ctx context.Context) (protocol.UserSpec, bool, error) {
	s.mu.Lock()
	owner, changed, err := s.EnsureOwnerUserLocked()
	if err != nil {
		s.mu.Unlock()
		return protocol.UserSpec{}, false, err
	}
	if changed {
		s.markDirtyTablesLocked(tableUsers)
		if saveErr := s.saveStateWithContextLocked(ctx); saveErr != nil {
			s.mu.Unlock()
			return protocol.UserSpec{}, false, saveErr
		}
	}
	cp := *owner
	s.mu.Unlock()
	return cp, changed, nil
}

// DualModeUserMigrationResult summarizes changes applied to MasterServer users during dual-mode migration.
type DualModeUserMigrationResult struct {
	OwnerCreated        bool
	TelemetryBackfilled int
	ProfileBoundCount   int
	DirectPreserved     int
}

// ApplyDualModeUserMigration ensures usr_owner exists, backfills immutable TelemetryKey for legacy users,
// sets AuthMode="profile" for profileBoundUserIDs and AuthMode="direct" for unbound legacy users, and persists state.
func (s *MasterServer) ApplyDualModeUserMigration(ctx context.Context, profileBoundUserIDs map[string]struct{}) (DualModeUserMigrationResult, error) {
	var res DualModeUserMigrationResult
	s.mu.Lock()
	owner, ownerChanged, err := s.EnsureOwnerUserLocked()
	if err != nil {
		s.mu.Unlock()
		return res, err
	}
	res.OwnerCreated = ownerChanged
	dirty := ownerChanged
	nowISO := time.Now().UTC().Format(time.RFC3339)

	for _, u := range s.state.Users {
		if u == nil {
			continue
		}
		userChanged := false
		if u.ID == owner.ID || u.IsSystemOwner() {
			if !u.IsOwner {
				u.IsOwner = true
				userChanged = true
			}
			if strings.TrimSpace(u.TelemetryKey) == "" {
				u.TelemetryKey = protocol.OwnerUserID
				res.TelemetryBackfilled++
				userChanged = true
			}
			if u.AuthMode != protocol.UserAuthModeProfile {
				u.AuthMode = protocol.UserAuthModeProfile
				userChanged = true
			}
		} else {
			if strings.TrimSpace(u.TelemetryKey) == "" {
				key := strings.TrimSpace(u.Email)
				if key == "" {
					key = u.ID
				}
				u.TelemetryKey = key
				res.TelemetryBackfilled++
				userChanged = true
			}
			if _, bound := profileBoundUserIDs[u.ID]; bound {
				if u.AuthMode != protocol.UserAuthModeProfile {
					u.AuthMode = protocol.UserAuthModeProfile
					userChanged = true
				}
				res.ProfileBoundCount++
			} else {
				if u.AuthMode != protocol.UserAuthModeDirect {
					u.AuthMode = protocol.UserAuthModeDirect
					userChanged = true
				}
				res.DirectPreserved++
			}
		}
		if userChanged {
			u.UpdatedAt = nowISO
			dirty = true
		}
	}

	if dirty {
		s.markDirtyTablesLocked(tableUsers)
		if err := s.saveStateWithContextLocked(ctx); err != nil {
			s.mu.Unlock()
			return res, err
		}
	}
	s.mu.Unlock()
	return res, nil
}
