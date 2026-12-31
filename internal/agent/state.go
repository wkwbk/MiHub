package agent

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/certmgr/acmedns"
	"github.com/wkwbk/MiHub/internal/agent/cores"
	"github.com/wkwbk/MiHub/internal/agent/netdiag"
	"github.com/wkwbk/MiHub/internal/agent/probe"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/agent/xraycfg"
	"github.com/wkwbk/MiHub/internal/certstore"
	"github.com/wkwbk/MiHub/internal/db"
	"github.com/wkwbk/MiHub/internal/events"
	"github.com/wkwbk/MiHub/internal/netutil"
	"github.com/wkwbk/MiHub/internal/notify"
	"github.com/wkwbk/MiHub/internal/releaseutil"
	"github.com/wkwbk/MiHub/internal/secrets"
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
	Method             string   `json:"method,omitempty"`
	DNSProviderID      string   `json:"dnsProviderId,omitempty"`
	AutoRenew          bool     `json:"autoRenew"`
	AutoSyncNewWorkers bool     `json:"autoSyncNewWorkers,omitempty"`
	LastError          string   `json:"lastError,omitempty"`
	UpdatedAt          string   `json:"updatedAt,omitempty"`
	TargetWorkerIDs    []string `json:"targetWorkerIds,omitempty"`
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
	Outbounds             map[string][]protocol.OutboundSpec        `json:"outbounds,omitempty"`
	Rules                 map[string][]protocol.RoutingRuleSpec     `json:"rules,omitempty"`
	DNSProviders          map[string]*dnsProviderRecord             `json:"dnsProviders,omitempty"`
	ManagedCerts          map[string]*managedCertRecord             `json:"managedCerts,omitempty"`
	Notify                *notify.Config                            `json:"notify,omitempty"`
	TrafficHistory        map[string][]protocol.TrafficBucket       `json:"trafficHistory,omitempty"`
	NetDiagHistory        map[string][]protocol.NetDiagHistoryPoint `json:"netDiagHistory,omitempty"`
	NetDiagConfig         *protocol.NetDiagConfig                   `json:"netDiagConfig,omitempty"`
	RevokedWorkers        map[string]int64                          `json:"revokedWorkers,omitempty"`
	WorkerTags            []string                                  `json:"workerTags,omitempty"`
}

type desiredWorkerConfig struct {
	gen       uint64
	hash      string
	push      protocol.WorkerConfigPush
	renderErr string
}

// MasterServer holds the single source of truth for Workers, Inbounds, Users, Outbounds, Routing, and telemetry.
type MasterServer struct {
	mu                      sync.RWMutex
	persistMu               sync.Mutex
	startedAt               time.Time
	workerToken             string
	probeCoreBin            string
	probeXrayBin            string
	probeMihomoBin          string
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
	ghProxy                 ghProxyCache
	store                   *db.DB
	keyring                 *secrets.Keyring
	ownsDB                  bool
	dirtyWorkers            map[string]bool
	dirtyInbounds           map[string]bool
	dirtyUsers              map[string]bool
	dirtyTrafficWorkers     map[string]bool
	dirtyNetDiagWorkers     map[string]bool
	dirtyTables             uint32                       // protected by s.mu; bitmask of dirty DB tables
	persistedDigests        map[string]map[string]string // protected by persistMu
	persistedTrafficBuckets map[string]map[string]protocol.TrafficCounter
	persistedNetDiag        map[string]map[string]protocol.NetDiagHistoryPoint // workerID -> testedAt -> point (protected by persistMu)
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
	notifyConfigProvider    func() notify.Config
	outboundPolicy          netutil.OutboundPolicy
	state                   persistedState
	dirtyMemberTraffic      map[memberTrafficBucketKey]protocol.TrafficCounter
	hub                     *wsHub
	activeSnapshot          map[string]string // workerID -> active client signature for expiry detection
	desiredGen              map[string]uint64
	desiredConfigs          map[string]*desiredWorkerConfig
	workerLogBuf            workerLogStore
	pendingCommands         map[string][]protocol.WorkerCommand // workerID -> queued remote commands
	pendingCertSyncDomains  map[string][]string                 // workerID -> sorted unique domains awaiting sync_cert (persisted in agent_kv_config)
	cmdWaiters              map[string]chan protocol.CommandResult
	workerOnlineUsers       map[string]map[string]int      // workerID -> user email -> active conn count
	workerOnlineUserIPs     map[string]map[string][]string // workerID -> user email -> active source IPs
	workerWasOnline         map[string]bool
	metricsHist             metricsHistoryStore // workerID -> in-memory 1h real-time metrics ring buffer
	ipLimitStrikes          map[string]int
	outboundTests           map[string]protocol.OutboundTestResult // "global:<id>" or "worker:<wid>:<tag>"
	eventBus                *events.Bus
	topologyRev             atomic.Uint64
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
	return NewMasterServerWithKeyring(database, workerToken, probeCoreBin, dataDir, nil)
}

// NewMasterServerWithKeyring constructs a MasterServer backed by a shared SQLite DB instance and secrets Keyring.
func NewMasterServerWithKeyring(database *db.DB, workerToken, probeCoreBin, dataDir string, keyring *secrets.Keyring) (*MasterServer, error) {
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
		ghProxy:                 ghProxyCache{dir: filepath.Join(dataDir, "gh-cache")},
		store:                   database,
		keyring:                 keyring,
		dirtyWorkers:            make(map[string]bool),
		dirtyInbounds:           make(map[string]bool),
		dirtyUsers:              make(map[string]bool),
		dirtyTrafficWorkers:     make(map[string]bool),
		dirtyNetDiagWorkers:     make(map[string]bool),
		persistedDigests:        make(map[string]map[string]string),
		persistedTrafficBuckets: make(map[string]map[string]protocol.TrafficCounter),
		persistedNetDiag:        make(map[string]map[string]protocol.NetDiagHistoryPoint),
		certStore:               initCertStore,
		dnsIssuer:               acmedns.NewIssuer(initCertStore),
		notifier:                notify.NewNotifier(),
		dirtyMemberTraffic:      make(map[memberTrafficBucketKey]protocol.TrafficCounter),
		hub:                     newWSHub(context.Background()),
		activeSnapshot:          make(map[string]string),
		desiredGen:              make(map[string]uint64),
		desiredConfigs:          make(map[string]*desiredWorkerConfig),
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
	s.resolveMissingDesiredConfigs(time.Now())
	return s, nil
}

func (s *MasterServer) invalidateWorkerConfigLocked(workerID string) {
	if s == nil || workerID == "" {
		return
	}
	s.desiredGen[workerID]++
	delete(s.desiredConfigs, workerID)
}

func (s *MasterServer) getCachedDesiredConfigLocked(workerID string) (desiredWorkerConfig, bool) {
	if s == nil || workerID == "" {
		return desiredWorkerConfig{}, false
	}
	cached := s.desiredConfigs[workerID]
	if cached == nil || cached.gen != s.desiredGen[workerID] {
		return desiredWorkerConfig{}, false
	}
	return *cached, true
}

func (s *MasterServer) resolveWorkerDesiredConfig(workerID string, now time.Time) (protocol.WorkerConfigPush, string, uint64, error) {
	if s == nil || workerID == "" {
		return protocol.WorkerConfigPush{}, "", 0, nil
	}
	for {
		s.mu.RLock()
		if _, exists := s.state.Workers[workerID]; !exists {
			s.mu.RUnlock()
			return protocol.WorkerConfigPush{}, "", 0, errors.New("worker not found")
		}
		gen := s.desiredGen[workerID]
		if cached := s.desiredConfigs[workerID]; cached != nil && cached.gen == gen {
			var err error
			if cached.renderErr != "" {
				err = errors.New(cached.renderErr)
			}
			push := cached.push
			hash := cached.hash
			s.mu.RUnlock()
			return push, hash, gen, err
		}
		snap := s.buildWorkerConfigSnapshotLocked(workerID, now)
		s.mu.RUnlock()

		renderedConfig, renderedSingboxConfig, portHoppingRules, sniMuxConfigs, selfSignedDomains, renderErr := renderWorkerConfigs(&snap, now.UnixMilli())
		var push protocol.WorkerConfigPush
		var hash string
		var errText string
		if renderErr != nil {
			errText = "render config failed: " + renderErr.Error()
		} else {
			push = protocol.WorkerConfigPush{
				XrayConfig:        renderedConfig,
				SingboxConfig:     renderedSingboxConfig,
				PortHopping:       portHoppingRules,
				SniMux:            sniMuxConfigs,
				SelfSignedDomains: selfSignedDomains,
			}
			hash = protocol.HashConfigPush(push)
			push.ConfigHash = hash
		}

		s.mu.Lock()
		if _, exists := s.state.Workers[workerID]; !exists {
			s.mu.Unlock()
			return protocol.WorkerConfigPush{}, "", 0, errors.New("worker not found")
		}
		if s.desiredGen[workerID] != gen {
			s.mu.Unlock()
			continue
		}
		s.desiredConfigs[workerID] = &desiredWorkerConfig{
			gen:       gen,
			hash:      hash,
			push:      push,
			renderErr: errText,
		}
		s.mu.Unlock()
		return push, hash, gen, renderErr
	}
}

func (s *MasterServer) resolveMissingDesiredConfigs(now time.Time) {
	if s == nil {
		return
	}
	s.mu.RLock()
	var missing []string
	for wid := range s.state.Workers {
		if _, ok := s.getCachedDesiredConfigLocked(wid); !ok {
			missing = append(missing, wid)
		}
	}
	s.mu.RUnlock()
	for _, wid := range missing {
		_, _, _, _ = s.resolveWorkerDesiredConfig(wid, now)
	}
}

// WorkerToken returns the active Worker authentication Bearer token.
func (s *MasterServer) WorkerToken() string {
	if s == nil {
		return ""
	}
	s.mu.RLock()
	tok := s.workerToken
	s.mu.RUnlock()
	return tok
}

// SetGlobalWorkerToken updates the active global Worker authentication Bearer token in memory.
func (s *MasterServer) SetGlobalWorkerToken(token string) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.workerToken = strings.TrimSpace(token)
	s.mu.Unlock()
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

func (s *MasterServer) effectiveNetDiagTargetsLocked() ([]protocol.NetDiagTarget, bool) {
	if s != nil && s.state.NetDiagConfig != nil && len(s.state.NetDiagConfig.Targets) > 0 {
		cp := append([]protocol.NetDiagTarget(nil), s.state.NetDiagConfig.Targets...)
		return cp, true
	}
	return netdiag.DefaultTargets(), false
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

// SetEventBus registers the shared event bus used to publish topology sync notifications.
func (s *MasterServer) SetEventBus(bus *events.Bus) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.eventBus = bus
	s.mu.Unlock()
}

// TopologyRevision returns a monotonic revision bumped whenever agent topology/users change.
func (s *MasterServer) TopologyRevision() uint64 {
	if s == nil {
		return 0
	}
	return s.topologyRev.Load()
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
	cp.Links = append([]protocol.UserInboundLink(nil), u.Links...)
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

func (s *MasterServer) isWorkerOnlineLocked(workerID string) bool {
	return s.hub != nil && s.hub.hasSession(workerID)
}

func (s *MasterServer) hydrateUserLocked(u *protocol.UserSpec, now time.Time) protocol.UserSpec {
	cp := *u
	cp.Scope = protocol.NormalizeInboundScope(u.Scope)
	cp.Tags = protocol.NormalizeTags(u.Tags)
	cp.Online = false
	cp.OnlineWorkers = nil
	cp.OnlineIPs = nil
	if strings.TrimSpace(cp.MaxIPAction) == "" {
		cp.MaxIPAction = "alert"
	}

	if u.EffectiveTelemetryKey() != "" {
		workerSeen := make(map[string]bool)
		var onlineWorkers []string
		ipSet := make(map[string]struct{})
		for wkID, wk := range s.state.Workers {
			if !s.isWorkerOnlineLocked(wkID) {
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

	nowMs := now.UnixMilli()
	links := make([]protocol.UserInboundLink, 0)
	if !isUserInactiveAt(cp, nowMs) && cp.Scope.Enabled {
		for _, ib := range s.state.Inbounds {
			if ib == nil || isInternalRelayInbound(ib) {
				continue
			}
			wk := s.state.Workers[ib.WorkerID]
			if wk == nil {
				continue
			}
			online := s.isWorkerOnlineLocked(wk.ID)
			if !MatchInboundByScope(wk, ib, cp.Scope, InboundMatchRender, online, nowMs) {
				continue
			}
			workerName := wk.Name
			if strings.TrimSpace(workerName) == "" {
				workerName = ib.WorkerID
			}
			publicHost := strings.TrimSpace(wk.PublicHost)
			if publicHost == "" {
				publicHost = "127.0.0.1"
			}
			effCore := cores.EffectiveCore(*ib)
			if xraycfg.IsClientlessProtocol(ib.Protocol) {
				rawLink := strings.TrimSpace(cores.BuildStandaloneShareLink(*ib, publicHost))
				if rawLink != "" {
					links = append(links, protocol.UserInboundLink{
						InboundID:  ib.ID,
						WorkerID:   ib.WorkerID,
						WorkerName: workerName,
						Remark:     formatSelfHostedNodeName(cp.Scope.NameTemplate, *wk, *ib, "", cp.Email),
						Core:       effCore,
						Protocol:   ib.Protocol,
						Port:       ib.Port,
						Enabled:    ib.Enabled,
						ShareLink:  rawLink,
					})
				}
				continue
			}

			cs := userToClientSpec(&cp, ib)
			if !strings.EqualFold(cp.Scope.HostOverrideMode, protocol.HostOverrideModeOverrideOnly) {
				directCS := cs
				nodeName := formatSelfHostedNodeName(cp.Scope.NameTemplate, *wk, *ib, "", cp.Email)
				directCS.Email = nodeName
				link := strings.TrimSpace(cores.BuildClientShareLink(*ib, directCS, publicHost))
				if link != "" {
					links = append(links, protocol.UserInboundLink{
						InboundID:  ib.ID,
						WorkerID:   ib.WorkerID,
						WorkerName: workerName,
						Remark:     nodeName,
						Core:       effCore,
						Protocol:   ib.Protocol,
						Port:       ib.Port,
						Enabled:    ib.Enabled,
						ShareLink:  link,
					})
				}
			}
			if !strings.EqualFold(cp.Scope.HostOverrideMode, protocol.HostOverrideModeDirectOnly) {
				for _, h := range s.matchingHostsForInboundLocked(ib.ID) {
					addrs := expandHostAddresses(h.Address)
					for idx, addr := range addrs {
						hLink, hRemark, effPort := buildOverriddenClientShareLink(*ib, cs, publicHost, h, addr, idx, len(addrs))
						if strings.TrimSpace(hLink) == "" {
							continue
						}
						nodeName := formatSelfHostedNodeName(cp.Scope.NameTemplate, *wk, *ib, hRemark, cp.Email)
						links = append(links, protocol.UserInboundLink{
							InboundID:      ib.ID,
							WorkerID:       ib.WorkerID,
							WorkerName:     workerName,
							Remark:         nodeName,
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
		}
	}
	slices.SortFunc(links, func(a, b protocol.UserInboundLink) int {
		if c := cmp.Compare(a.WorkerName, b.WorkerName); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Port, b.Port); c != 0 {
			return c
		}
		if c := cmp.Compare(a.InboundID, b.InboundID); c != 0 {
			return c
		}
		return cmp.Compare(a.HostOverrideID, b.HostOverrideID)
	})
	cp.Links = links
	cp.NodeCount = len(links)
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
