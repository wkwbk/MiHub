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
	"time"

	"github.com/wkwbk/MiHub/internal/agent/certmgr"
	"github.com/wkwbk/MiHub/internal/agent/notify"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/agent/singboxcfg"
	"github.com/wkwbk/MiHub/internal/agent/xraycfg"
	"github.com/wkwbk/MiHub/internal/db"
	"github.com/wkwbk/MiHub/internal/repo"
)

type cloudflareState struct {
	APIToken string `json:"apiToken,omitempty"`
}

type managedCertRecord struct {
	Domain          string   `json:"domain"`
	Email           string   `json:"email,omitempty"`
	Method          string   `json:"method,omitempty"`
	UpdatedAt       string   `json:"updatedAt,omitempty"`
	TargetWorkerIDs []string `json:"targetWorkerIds,omitempty"`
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
	ManagedCerts          map[string]*managedCertRecord             `json:"managedCerts,omitempty"`
	Notify                *notify.Config                            `json:"notify,omitempty"`
	TrafficHistory        map[string][]protocol.TrafficBucket       `json:"trafficHistory,omitempty"`
	NetDiagHistory        map[string][]protocol.NetDiagHistoryPoint `json:"netDiagHistory,omitempty"`
}

// MasterServer holds the single source of truth for Workers, Inbounds, Users, Outbounds, Routing, and telemetry.
type MasterServer struct {
	mu                  sync.RWMutex
	persistMu           sync.Mutex
	startedAt           time.Time
	workerToken         string
	probeCoreBin        string
	cfBaseURL           string
	repoSlug            string
	ghCacheDir          string
	store               *db.DB
	dataRepo            *repo.DataRepo
	ownsDB              bool
	dirtyWorkers        map[string]bool
	dirtyInbounds       map[string]bool
	dirtyUsers          map[string]bool
	dirtyTrafficWorkers map[string]bool
	dirtyNetDiagWorkers map[string]bool
	watcherCancel       context.CancelFunc
	watcherWG           sync.WaitGroup
	closed              bool
	closeOnce           sync.Once
	inProcessOnce       sync.Once
	inProcessMux        *http.ServeMux
	certMgr             *certmgr.Manager
	notifier            *notify.Notifier
	state               persistedState
	activeSnapshot      map[string]string                      // workerID -> active client signature for expiry detection
	workerLogs          map[string][]string                    // workerID -> latest up to 50 log lines
	pendingCommands     map[string][]protocol.WorkerCommand    // workerID -> queued remote commands
	workerOnlineUsers   map[string]map[string]int              // workerID -> user email -> active conn count
	workerOnlineUserIPs map[string]map[string][]string         // workerID -> user email -> active source IPs
	workerWasOnline     map[string]bool
	ipLimitStrikes      map[string]int
	outboundTests       map[string]protocol.OutboundTestResult // "global:<id>" or "worker:<wid>:<tag>"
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
	s := &MasterServer{
		startedAt:           time.Now(),
		workerToken:         workerToken,
		probeCoreBin:        strings.TrimSpace(probeCoreBin),
		repoSlug:            "wkwbk/MiHub",
		ghCacheDir:          filepath.Join(dataDir, "gh-cache"),
		store:               database,
		dataRepo:            repo.NewDataRepo(database),
		dirtyWorkers:        make(map[string]bool),
		dirtyInbounds:       make(map[string]bool),
		dirtyUsers:          make(map[string]bool),
		dirtyTrafficWorkers: make(map[string]bool),
		dirtyNetDiagWorkers: make(map[string]bool),
		certMgr:             certmgr.NewManager(filepath.Join(dataDir, "certs"), ""),
		notifier:            notify.NewNotifier(),
		activeSnapshot:      make(map[string]string),
		workerLogs:          make(map[string][]string),
		pendingCommands:     make(map[string][]protocol.WorkerCommand),
		workerOnlineUsers:   make(map[string]map[string]int),
		workerOnlineUserIPs: make(map[string]map[string][]string),
		workerWasOnline:     make(map[string]bool),
		ipLimitStrikes:      make(map[string]int),
		outboundTests:       make(map[string]protocol.OutboundTestResult),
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
			ManagedCerts:          make(map[string]*managedCertRecord),
			Notify:                &defNotify,
			TrafficHistory:        make(map[string][]protocol.TrafficBucket),
			NetDiagHistory:        make(map[string][]protocol.NetDiagHistoryPoint),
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

	email := strings.TrimSpace(u.Email)
	if email != "" {
		var onlineWorkers []string
		for wkID, wk := range s.state.Workers {
			if wk == nil || now.Sub(wk.LastSeen) > 30*time.Second {
				continue
			}
			if s.workerOnlineUsers[wkID][email] > 0 {
				cp.Online = true
				name := strings.TrimSpace(wk.Name)
				if name == "" {
					name = wkID
				}
				onlineWorkers = append(onlineWorkers, name)
			}
		}
		sort.Strings(onlineWorkers)
		if len(onlineWorkers) > 0 {
			cp.OnlineWorkers = onlineWorkers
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
		var link string
		if singboxcfg.IsSingboxProtocol(ib.Protocol) {
			link = singboxcfg.BuildClientShareLink(*ib, cs, publicHost)
		} else {
			link = xraycfg.BuildClientShareLink(*ib, cs, publicHost)
		}
		links = append(links, protocol.UserInboundLink{
			InboundID:  ib.ID,
			WorkerID:   ib.WorkerID,
			WorkerName: workerName,
			Remark:     ib.Remark,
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

func (s *MasterServer) migrateLegacyClientsToUsersLocked() bool {
	if s.state.Users == nil {
		s.state.Users = make(map[string]*protocol.UserSpec)
	}
	if len(s.state.Users) > 0 {
		return false
	}

	inbounds := make([]*protocol.InboundSpec, 0, len(s.state.Inbounds))
	for _, ib := range s.state.Inbounds {
		if ib == nil || isInternalRelayInbound(ib) || len(ib.Clients) == 0 {
			continue
		}
		inbounds = append(inbounds, ib)
	}
	if len(inbounds) == 0 {
		return false
	}
	sort.Slice(inbounds, func(i, j int) bool {
		if inbounds[i].CreatedAt != inbounds[j].CreatedAt {
			return inbounds[i].CreatedAt < inbounds[j].CreatedAt
		}
		return inbounds[i].ID < inbounds[j].ID
	})

	byEmail := make(map[string]*protocol.UserSpec)
	inboundSeen := make(map[string]map[string]bool)
	nowStr := time.Now().UTC().Format(time.RFC3339)

	for _, ib := range inbounds {
		for _, c := range ib.Clients {
			email := strings.TrimSpace(c.Email)
			if email == "" {
				email = fmt.Sprintf("%s-%s", ib.Remark, c.ID)
			}
			key := strings.ToLower(email)
			u, exists := byEmail[key]
			if !exists {
				rawID, err := xraycfg.GenerateUUIDv4()
				var uid string
				if err == nil {
					uid = "usr-" + rawID[:8]
				} else {
					uid = "usr-" + c.ID
				}
				uuidVal := strings.TrimSpace(c.UUID)
				if uuidVal == "" {
					if g, err := xraycfg.GenerateUUIDv4(); err == nil {
						uuidVal = g
					}
				}
				passVal := strings.TrimSpace(c.Password)
				if passVal == "" {
					if g, err := xraycfg.GenerateUUIDv4(); err == nil {
						passVal = g
					}
				}
				u = &protocol.UserSpec{
					ID:            uid,
					Email:         email,
					UUID:          uuidVal,
					Password:      passVal,
					Flow:          strings.TrimSpace(c.Flow),
					Enable:        c.Enable,
					ExpiryTime:    c.ExpiryTime,
					TotalGB:       c.TotalGB,
					ResetDay:      c.ResetDay,
					LastResetAt:   c.LastResetAt,
					QuotaDisabled: c.QuotaDisabled,
					MaxOnlineIPs:  c.MaxOnlineIPs,
					Up:            c.Up,
					Down:          c.Down,
					SubSync:       c.SubSync,
					InboundIDs:    []string{},
					CreatedAt:     ib.CreatedAt,
					UpdatedAt:     nowStr,
				}
				if u.CreatedAt == "" {
					u.CreatedAt = nowStr
				}
				byEmail[key] = u
				s.state.Users[u.ID] = u
				inboundSeen[u.ID] = make(map[string]bool)
			} else {
				if u.UUID == "" && strings.TrimSpace(c.UUID) != "" {
					u.UUID = strings.TrimSpace(c.UUID)
				}
				if u.Password == "" && strings.TrimSpace(c.Password) != "" {
					u.Password = strings.TrimSpace(c.Password)
				}
				if u.Flow == "" && strings.TrimSpace(c.Flow) != "" {
					u.Flow = strings.TrimSpace(c.Flow)
				}
				u.Up += c.Up
				u.Down += c.Down
				if c.TotalGB > u.TotalGB {
					u.TotalGB = c.TotalGB
				}
				if c.ExpiryTime > u.ExpiryTime {
					u.ExpiryTime = c.ExpiryTime
				}
				if c.ResetDay > u.ResetDay {
					u.ResetDay = c.ResetDay
				}
				if c.LastResetAt > u.LastResetAt {
					u.LastResetAt = c.LastResetAt
				}
				if c.MaxOnlineIPs > u.MaxOnlineIPs {
					u.MaxOnlineIPs = c.MaxOnlineIPs
				}
				u.Enable = u.Enable || c.Enable
				u.SubSync = u.SubSync || c.SubSync
				u.QuotaDisabled = u.QuotaDisabled && c.QuotaDisabled
			}
			if !inboundSeen[u.ID][ib.ID] {
				inboundSeen[u.ID][ib.ID] = true
				u.InboundIDs = append(u.InboundIDs, ib.ID)
			}
		}
		ib.Clients = nil
	}

	log.Printf("[master] migrated legacy inbound clients into %d global user(s)", len(s.state.Users))
	return len(s.state.Users) > 0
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

func (s *MasterServer) migrateLegacyOutboundsToGlobalLocked() bool {
	if s.state.GlobalOutbounds == nil {
		s.state.GlobalOutbounds = make(map[string]*protocol.GlobalOutboundSpec)
	}
	if s.state.WorkerDefaultOutbound == nil {
		s.state.WorkerDefaultOutbound = make(map[string]string)
	}
	if len(s.state.GlobalOutbounds) > 0 {
		return false
	}

	workerIDs := make([]string, 0, len(s.state.Outbounds))
	for wkID := range s.state.Outbounds {
		workerIDs = append(workerIDs, wkID)
	}
	sort.Strings(workerIDs)

	migrated := false
	byKey := make(map[string]*protocol.GlobalOutboundSpec)
	nowStr := time.Now().UTC().Format(time.RFC3339)

	for _, wkID := range workerIDs {
		list := s.state.Outbounds[wkID]
		kept := make([]protocol.OutboundSpec, 0, len(list))
		for _, ob := range list {
			if ob.IsDefault && strings.TrimSpace(s.state.WorkerDefaultOutbound[wkID]) == "" {
				s.state.WorkerDefaultOutbound[wkID] = ob.Tag
			}
			if ob.Tag == "direct" || ob.Tag == "blocked" || strings.HasPrefix(ob.Tag, "relay-to-") {
				kept = append(kept, ob)
				continue
			}
			dedupKey := ob.Tag + "|" + ob.Protocol + "|" + ob.SourceURI
			gob, exists := byKey[dedupKey]
			if !exists {
				rawID, _ := xraycfg.GenerateUUIDv4()
				gid := "gob-" + ob.ID
				if len(rawID) >= 8 {
					gid = "gob-" + rawID[:8]
				}
				gob = &protocol.GlobalOutboundSpec{
					ID:              gid,
					Tag:             ob.Tag,
					Remark:          ob.Remark,
					Protocol:        ob.Protocol,
					DomainStrategy:  ob.DomainStrategy,
					SourceURI:       ob.SourceURI,
					Settings:        ob.Settings,
					StreamSettings:  ob.StreamSettings,
					Enabled:         true,
					ApplyAllWorkers: false,
					WorkerIDs:       []string{wkID},
					CreatedAt:       ob.CreatedAt,
					UpdatedAt:       nowStr,
				}
				if gob.CreatedAt == "" {
					gob.CreatedAt = nowStr
				}
				byKey[dedupKey] = gob
				s.state.GlobalOutbounds[gob.ID] = gob
			} else if !slices.Contains(gob.WorkerIDs, wkID) {
				gob.WorkerIDs = append(gob.WorkerIDs, wkID)
			}
			migrated = true
		}
		s.state.Outbounds[wkID] = kept
	}
	if migrated {
		log.Printf("[master] migrated legacy per-worker outbounds into %d global outbound(s)", len(s.state.GlobalOutbounds))
	}
	return migrated
}

func (s *MasterServer) migrateLegacyRulesToProfilesLocked() bool {
	if s.state.RoutingProfiles == nil {
		s.state.RoutingProfiles = make(map[string]*protocol.RoutingProfileSpec)
	}
	if len(s.state.RoutingProfiles) > 0 {
		return false
	}

	workerIDs := make([]string, 0, len(s.state.Rules))
	for wkID := range s.state.Rules {
		workerIDs = append(workerIDs, wkID)
	}
	sort.Strings(workerIDs)

	migrated := false
	nowStr := time.Now().UTC().Format(time.RFC3339)

	for _, wkID := range workerIDs {
		rules := s.state.Rules[wkID]
		keptRelay := make([]protocol.RoutingRuleSpec, 0)
		customRules := make([]protocol.RoutingRuleSpec, 0)
		for _, r := range rules {
			if strings.HasPrefix(r.ID, "rule-relay-") {
				keptRelay = append(keptRelay, r)
			} else {
				customRules = append(customRules, r)
			}
		}
		if len(customRules) == 0 {
			continue
		}
		wkName := wkID
		if wk := s.state.Workers[wkID]; wk != nil && strings.TrimSpace(wk.Name) != "" {
			wkName = wk.Name
		}
		rawID, _ := xraycfg.GenerateUUIDv4()
		pid := "rp-" + wkID
		if len(rawID) >= 8 {
			pid = "rp-" + rawID[:8]
		}
		s.state.RoutingProfiles[pid] = &protocol.RoutingProfileSpec{
			ID:              pid,
			Name:            fmt.Sprintf("主机规则 · %s", wkName),
			Description:     "从原单机路由规则自动迁移",
			Enabled:         true,
			Priority:        100,
			ApplyAllWorkers: false,
			WorkerIDs:       []string{wkID},
			Rules:           customRules,
			CreatedAt:       nowStr,
			UpdatedAt:       nowStr,
		}
		s.state.Rules[wkID] = keptRelay
		migrated = true
	}
	if migrated {
		log.Printf("[master] migrated legacy per-worker routing rules into %d routing profile(s)", len(s.state.RoutingProfiles))
	}
	return migrated
}

func (s *MasterServer) workerActiveSignatureLocked(workerID string, nowMs int64) string {
	parts := make([]string, 0)
	now := time.UnixMilli(nowMs)
	for _, ib := range s.state.Inbounds {
		if ib.WorkerID != workerID || !ib.Enabled {
			continue
		}
		if xraycfg.IsClientlessProtocol(ib.Protocol) {
			parts = append(parts, ib.ID+":standalone")
			continue
		}
		mat := s.materializeInboundLocked(ib, now)
		for _, c := range xraycfg.ActiveClients(mat, nowMs) {
			parts = append(parts, ib.ID+":"+c.ID)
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
	}

	for workerID, wk := range s.state.Workers {
		isOnline := now.Sub(wk.LastSeen) <= 30*time.Second
		if wasOnline, seen := s.workerWasOnline[workerID]; seen && wasOnline && !isOnline {
			alerts = append(alerts, pendingAlert{
				key:       "offline:" + workerID,
				eventType: "worker_offline",
				title:     fmt.Sprintf("主机离线告警 · %s", wk.Name),
				body:      fmt.Sprintf("Worker %s (%s) 超过 30 秒未上报心跳。", wk.Name, wk.PublicHost),
			})
		}
		s.workerWasOnline[workerID] = isOnline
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
}

// Close stops background watchers, flushes pending worker telemetry, and closes owned DB resources.
func (s *MasterServer) Close() error {
	var closeErr error
	s.closeOnce.Do(func() {
		s.mu.Lock()
		s.closed = true
		cancel := s.watcherCancel
		s.watcherCancel = nil
		s.mu.Unlock()
		if cancel != nil {
			cancel()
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
	workerOnline := exists && now.Sub(wk.LastSeen) <= 30*time.Second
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
	useSingbox := singboxcfg.IsSingboxProtocol(ib.Protocol)
	for i := range ib.Clients {
		if useSingbox {
			ib.Clients[i].ShareLink = singboxcfg.BuildClientShareLink(*ib, ib.Clients[i], publicHost)
		} else {
			ib.Clients[i].ShareLink = xraycfg.BuildClientShareLink(*ib, ib.Clients[i], publicHost)
		}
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
	if firstLink == "" && xraycfg.IsClientlessProtocol(ib.Protocol) {
		firstLink = xraycfg.BuildStandaloneShareLink(*ib, publicHost)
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

func normalizeInboundSpec(req protocol.UpsertInboundRequest, existing *protocol.InboundSpec, workerName string) (*protocol.InboundSpec, error) {
	protoName := strings.ToLower(strings.TrimSpace(req.Protocol))
	if protoName == "" && existing != nil {
		protoName = existing.Protocol
	}
	if protoName == "" {
		protoName = "vless"
	}
	switch protoName {
	case "vless", "vmess", "trojan", "shadowsocks", "hysteria2", "tuic", "anytls", "wireguard", "mixed", "http", "dokodemo-door":
	default:
		return nil, fmt.Errorf("unsupported protocol %q (use vless, vmess, trojan, shadowsocks, hysteria2, tuic, anytls, wireguard, mixed, http, dokodemo-door)", protoName)
	}

	tag := strings.TrimSpace(req.Tag)
	if strings.EqualFold(tag, "api") {
		return nil, fmt.Errorf("tag %q is reserved for internal Xray API", tag)
	}
	if tag == "" && existing != nil && strings.TrimSpace(existing.Tag) != "" {
		tag = strings.TrimSpace(existing.Tag)
	}
	if tag == "" {
		tag = fmt.Sprintf("%s-%d", protoName, req.Port)
	}

	trafficReset := strings.ToLower(strings.TrimSpace(req.TrafficReset))
	if trafficReset == "" && existing != nil {
		trafficReset = strings.ToLower(strings.TrimSpace(existing.TrafficReset))
	}
	switch trafficReset {
	case "", "never", "daily", "weekly", "monthly":
		if trafficReset == "" {
			trafficReset = "never"
		}
	default:
		return nil, fmt.Errorf("unsupported trafficReset %q (use never, daily, weekly, monthly)", req.TrafficReset)
	}

	if req.Port < 1 || req.Port > 65535 {
		return nil, fmt.Errorf("port must be between 1 and 65535")
	}
	if req.SharePort < 0 || req.SharePort > 65535 {
		return nil, fmt.Errorf("sharePort must be between 0 and 65535")
	}

	var id, createdAt string
	if existing != nil {
		id = existing.ID
		createdAt = existing.CreatedAt
	} else {
		rawID, err := xraycfg.GenerateUUIDv4()
		if err != nil {
			return nil, err
		}
		id = "ib-" + rawID[:8]
		createdAt = time.Now().UTC().Format(time.RFC3339)
	}

	listen := strings.TrimSpace(req.Listen)
	if listen == "" {
		listen = "0.0.0.0"
	}
	remark := strings.TrimSpace(req.Remark)
	if remark == "" {
		remark = fmt.Sprintf("%s-%s-%d", workerName, protoName, req.Port)
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	} else if existing != nil {
		enabled = existing.Enabled
	}

	var stream protocol.StreamSettings
	if req.StreamSettings != nil {
		stream = *req.StreamSettings
	} else if existing != nil {
		stream = existing.StreamSettings
	}
	if stream.Network == "" {
		stream.Network = "tcp"
	}
	stream.Network = strings.ToLower(strings.TrimSpace(stream.Network))
	if stream.Security == "" {
		if protoName == "vless" && req.StreamSettings == nil {
			stream.Security = "reality"
		} else {
			stream.Security = "none"
		}
	}
	stream.Security = strings.ToLower(strings.TrimSpace(stream.Security))

	if protoName == "shadowsocks" {
		stream.Network = "tcp"
		stream.Security = "none"
	} else if protoName == "anytls" {
		stream.Network = "tcp"
		stream.Security = "tls"
	} else if singboxcfg.IsSingboxProtocol(protoName) {
		stream.Network = "udp"
		stream.Security = "tls"
	}

	switch stream.Network {
	case "ws":
		if stream.WSSettings == nil {
			stream.WSSettings = &protocol.WSSettings{Path: "/"}
		}
		if stream.WSSettings.Path == "" {
			stream.WSSettings.Path = "/"
		}
	case "grpc":
		if stream.GRPCSettings == nil {
			stream.GRPCSettings = &protocol.GRPCSettings{ServiceName: "grpc"}
		}
	case "xhttp":
		if stream.XHTTPSettings == nil {
			stream.XHTTPSettings = &protocol.XHTTPSettings{Path: "/", Mode: "auto"}
		}
		if stream.XHTTPSettings.Path == "" {
			stream.XHTTPSettings.Path = "/"
		}
		if stream.XHTTPSettings.Mode == "" {
			stream.XHTTPSettings.Mode = "auto"
		}
	case "httpupgrade":
		if stream.HTTPUpgradeSettings == nil {
			stream.HTTPUpgradeSettings = &protocol.HTTPUpgradeSettings{Path: "/"}
		}
		if stream.HTTPUpgradeSettings.Path == "" {
			stream.HTTPUpgradeSettings.Path = "/"
		}
	}

	switch stream.Security {
	case "reality":
		if stream.RealitySettings == nil {
			stream.RealitySettings = &protocol.RealitySettings{}
		}
		r := stream.RealitySettings
		if len(r.ServerNames) == 0 {
			r.ServerNames = []string{"www.microsoft.com"}
		}
		if strings.TrimSpace(r.Dest) == "" {
			r.Dest = r.ServerNames[0] + ":443"
		}
		if strings.TrimSpace(r.PrivateKey) == "" || strings.TrimSpace(r.PublicKey) == "" {
			priv, pub, err := xraycfg.GenerateRealityKeyPair()
			if err != nil {
				return nil, err
			}
			r.PrivateKey = priv
			r.PublicKey = pub
		}
		if len(r.ShortIds) == 0 {
			sid, err := xraycfg.GenerateShortID()
			if err != nil {
				return nil, err
			}
			r.ShortIds = []string{sid}
		}
		if strings.TrimSpace(r.Fingerprint) == "" {
			r.Fingerprint = "chrome"
		}
	case "tls":
		if stream.TLSSettings == nil {
			alpn := []string{"h2", "http/1.1"}
			allowInsecure := false
			if singboxcfg.IsSingboxProtocol(protoName) {
				if protoName != "anytls" {
					alpn = []string{"h3"}
				}
				allowInsecure = true
			}
			stream.TLSSettings = &protocol.TLSSettings{
				ServerName:    "bing.com",
				ALPN:          alpn,
				AllowInsecure: allowInsecure,
			}
		} else if singboxcfg.IsSingboxProtocol(protoName) {
			if len(stream.TLSSettings.ALPN) == 0 {
				if protoName == "anytls" {
					stream.TLSSettings.ALPN = []string{"h2", "http/1.1"}
				} else {
					stream.TLSSettings.ALPN = []string{"h3"}
				}
			}
			if (strings.TrimSpace(stream.TLSSettings.CertFile) == "" || strings.TrimSpace(stream.TLSSettings.KeyFile) == "") &&
				strings.TrimSpace(stream.TLSSettings.ServerName) == "" {
				stream.TLSSettings.ServerName = "bing.com"
			}
		}
	}

	var hy2Settings *protocol.Hysteria2Settings
	if protoName == "hysteria2" {
		if req.Hysteria2Settings != nil {
			cp := *req.Hysteria2Settings
			hy2Settings = &cp
		} else if existing != nil && existing.Hysteria2Settings != nil {
			cp := *existing.Hysteria2Settings
			hy2Settings = &cp
		} else {
			hy2Settings = &protocol.Hysteria2Settings{}
		}
		if hop, hopErr := singboxcfg.ValidatePortHopping(hy2Settings.PortHopping); hopErr != nil {
			return nil, hopErr
		} else {
			hy2Settings.PortHopping = hop
		}
	}

	var tuicSettings *protocol.TuicSettings
	if protoName == "tuic" {
		if req.TuicSettings != nil {
			cp := *req.TuicSettings
			tuicSettings = &cp
		} else if existing != nil && existing.TuicSettings != nil {
			cp := *existing.TuicSettings
			tuicSettings = &cp
		} else {
			tuicSettings = &protocol.TuicSettings{CongestionControl: "bbr"}
		}
		if strings.TrimSpace(tuicSettings.CongestionControl) == "" {
			tuicSettings.CongestionControl = "bbr"
		}
	}

	sniffing := protocol.SniffingSettings{
		Enabled:      true,
		DestOverride: xraycfg.DefaultSniffingDestOverride,
	}
	if req.Sniffing != nil {
		sniffing = *req.Sniffing
		if len(sniffing.DestOverride) == 0 {
			sniffing.DestOverride = xraycfg.DefaultSniffingDestOverride
		}
	}

	method := strings.TrimSpace(req.Method)
	serverPass := strings.TrimSpace(req.Password)
	if protoName == "shadowsocks" {
		if method == "" {
			method = "2022-blake3-aes-128-gcm"
		}
		if serverPass == "" {
			if existing != nil && existing.Password != "" && existing.Method == method {
				serverPass = existing.Password
			} else {
				var err error
				serverPass, err = xraycfg.GenerateSSPassword(method)
				if err != nil {
					return nil, err
				}
			}
		}
	}

	var normalizedClients []protocol.ClientSpec
	if existing != nil && isInternalRelayInbound(existing) {
		clients := req.Clients
		if len(clients) == 0 {
			clients = existing.Clients
		}
		existingClientsByID := make(map[string]protocol.ClientSpec)
		for _, ec := range existing.Clients {
			if ec.ID != "" {
				existingClientsByID[ec.ID] = ec
			}
		}
		normalizedClients = make([]protocol.ClientSpec, 0, len(clients))
		for idx, c := range clients {
			nc, err := normalizeClientSpec(c, protoName, method, stream, fmt.Sprintf("%s-%d", remark, idx+1))
			if err != nil {
				return nil, err
			}
			if prev, ok := existingClientsByID[nc.ID]; ok {
				nc.Up = prev.Up
				nc.Down = prev.Down
				if prev.LastResetAt > 0 {
					nc.LastResetAt = prev.LastResetAt
				}
				if nc.Enable {
					nc.QuotaDisabled = false
				} else {
					nc.QuotaDisabled = prev.QuotaDisabled
				}
			}
			if nc.ResetDay > 0 && nc.LastResetAt == 0 {
				nc.LastResetAt = time.Now().UnixMilli()
			}
			normalizedClients = append(normalizedClients, nc)
		}
	}

	var wgSettings *protocol.WireguardInboundSettings
	if protoName == "wireguard" {
		if req.WireguardSettings != nil {
			cp := *req.WireguardSettings
			cp.Peers = append([]protocol.WireguardPeerSpec(nil), req.WireguardSettings.Peers...)
			wgSettings = &cp
		} else if existing != nil && existing.WireguardSettings != nil {
			cp := *existing.WireguardSettings
			cp.Peers = append([]protocol.WireguardPeerSpec(nil), existing.WireguardSettings.Peers...)
			wgSettings = &cp
		} else {
			wgSettings = &protocol.WireguardInboundSettings{
				MTU:        1420,
				SubnetIP:   "10.0.0.0",
				SubnetCIDR: 24,
				DNS:        "1.1.1.1, 1.0.0.1",
			}
		}
		if strings.TrimSpace(wgSettings.SecretKey) == "" {
			priv, pub, err := xraycfg.GenerateWireguardKeyPair()
			if err != nil {
				return nil, err
			}
			wgSettings.SecretKey = priv
			wgSettings.PublicKey = pub
		} else if strings.TrimSpace(wgSettings.PublicKey) == "" {
			if pub, err := xraycfg.DeriveWireguardPublicKey(wgSettings.SecretKey); err == nil {
				wgSettings.PublicKey = pub
			}
		}
		if wgSettings.MTU <= 0 {
			wgSettings.MTU = 1420
		}
		if wgSettings.SubnetCIDR <= 0 {
			wgSettings.SubnetCIDR = 24
		}
		if len(wgSettings.Peers) == 0 {
			pPriv, pPub, err := xraycfg.GenerateWireguardKeyPair()
			if err != nil {
				return nil, err
			}
			wgSettings.Peers = []protocol.WireguardPeerSpec{
				{
					PrivateKey: pPriv,
					PublicKey:  pPub,
					AllowedIPs: []string{"10.0.0.2/32"},
					KeepAlive:  25,
				},
			}
		} else {
			for i := range wgSettings.Peers {
				p := &wgSettings.Peers[i]
				if strings.TrimSpace(p.PublicKey) == "" && strings.TrimSpace(p.PrivateKey) != "" {
					if pub, err := xraycfg.DeriveWireguardPublicKey(p.PrivateKey); err == nil {
						p.PublicKey = pub
					}
				} else if strings.TrimSpace(p.PublicKey) == "" {
					pPriv, pPub, err := xraycfg.GenerateWireguardKeyPair()
					if err != nil {
						return nil, err
					}
					p.PrivateKey = pPriv
					p.PublicKey = pPub
				}
				if len(p.AllowedIPs) == 0 {
					p.AllowedIPs = []string{fmt.Sprintf("10.0.0.%d/32", i+2)}
				}
			}
		}
	}

	var mixedSettings *protocol.MixedInboundSettings
	if protoName == "mixed" {
		if req.MixedSettings != nil {
			cp := *req.MixedSettings
			cp.Accounts = append([]protocol.ProxyAccount(nil), req.MixedSettings.Accounts...)
			mixedSettings = &cp
		} else if existing != nil && existing.MixedSettings != nil {
			cp := *existing.MixedSettings
			cp.Accounts = append([]protocol.ProxyAccount(nil), existing.MixedSettings.Accounts...)
			mixedSettings = &cp
		} else {
			mixedSettings = &protocol.MixedInboundSettings{Auth: "noauth", UDP: false}
		}
		if strings.TrimSpace(mixedSettings.Auth) == "" {
			mixedSettings.Auth = "noauth"
		}
	}

	var httpSettings *protocol.HTTPInboundSettings
	if protoName == "http" {
		if req.HTTPSettings != nil {
			cp := *req.HTTPSettings
			cp.Accounts = append([]protocol.ProxyAccount(nil), req.HTTPSettings.Accounts...)
			httpSettings = &cp
		} else if existing != nil && existing.HTTPSettings != nil {
			cp := *existing.HTTPSettings
			cp.Accounts = append([]protocol.ProxyAccount(nil), existing.HTTPSettings.Accounts...)
			httpSettings = &cp
		} else {
			httpSettings = &protocol.HTTPInboundSettings{}
		}
	}

	var tunnelSettings *protocol.TunnelInboundSettings
	if protoName == "dokodemo-door" {
		if req.TunnelSettings != nil {
			cp := *req.TunnelSettings
			tunnelSettings = &cp
		} else if existing != nil && existing.TunnelSettings != nil {
			cp := *existing.TunnelSettings
			tunnelSettings = &cp
		} else {
			tunnelSettings = &protocol.TunnelInboundSettings{Network: "tcp,udp"}
		}
		if strings.TrimSpace(tunnelSettings.Network) == "" {
			tunnelSettings.Network = "tcp,udp"
		}
	}

	ssNetwork := strings.TrimSpace(req.SSNetwork)
	if ssNetwork == "" && existing != nil {
		ssNetwork = strings.TrimSpace(existing.SSNetwork)
	}
	if protoName == "shadowsocks" && ssNetwork == "" {
		ssNetwork = "tcp,udp"
	}

	decryption := strings.TrimSpace(req.Decryption)
	if decryption == "" && existing != nil {
		decryption = strings.TrimSpace(existing.Decryption)
	}
	if protoName == "vless" && decryption == "" {
		decryption = "none"
	}
	encryption := strings.TrimSpace(req.Encryption)
	if encryption == "" && existing != nil {
		encryption = strings.TrimSpace(existing.Encryption)
	}
	if protoName == "vless" && encryption == "" {
		encryption = "none"
	}

	testseed := append([]int(nil), req.Testseed...)
	if len(testseed) == 0 && existing != nil && len(existing.Testseed) == 4 && req.StreamSettings == nil {
		testseed = append([]int(nil), existing.Testseed...)
	}

	fallbacks := append([]protocol.FallbackSpec(nil), req.Fallbacks...)

	var prevUp, prevDown, prevResetAt int64
	var prevRelayLandingID string
	if existing != nil {
		prevUp = existing.Up
		prevDown = existing.Down
		prevResetAt = existing.LastTrafficResetAt
		prevRelayLandingID = existing.RelayLandingInboundID
	}
	if trafficReset != "never" && prevResetAt == 0 {
		prevResetAt = time.Now().UnixMilli()
	}

	return &protocol.InboundSpec{
		ID:                    id,
		WorkerID:              req.WorkerID,
		Tag:                   tag,
		Remark:                remark,
		Protocol:              protoName,
		Listen:                listen,
		Port:                  req.Port,
		ShareHost:             strings.TrimSpace(req.ShareHost),
		SharePort:             req.SharePort,
		Enabled:               enabled,
		SniMux:                req.SniMux && supportsSniMux(protoName, stream.Security),
		Method:                method,
		Password:              serverPass,
		SSNetwork:             ssNetwork,
		IVCheck:               req.IVCheck,
		Decryption:            decryption,
		Encryption:            encryption,
		Testseed:              testseed,
		Fallbacks:             fallbacks,
		TotalGB:               req.TotalGB,
		ExpiryTime:            req.ExpiryTime,
		TrafficReset:          trafficReset,
		LastTrafficResetAt:    prevResetAt,
		StreamSettings:        stream,
		Sniffing:              sniffing,
		Hysteria2Settings:     hy2Settings,
		TuicSettings:          tuicSettings,
		WireguardSettings:     wgSettings,
		MixedSettings:         mixedSettings,
		HTTPSettings:          httpSettings,
		TunnelSettings:        tunnelSettings,
		Clients:               normalizedClients,
		Up:                    prevUp,
		Down:                  prevDown,
		RelayLandingInboundID: prevRelayLandingID,
		CreatedAt:             createdAt,
		UpdatedAt:             time.Now().UTC().Format(time.RFC3339),
	}, nil
}

func normalizeClientSpec(
	c protocol.ClientSpec,
	protoName string,
	ssMethod string,
	stream protocol.StreamSettings,
	fallbackEmail string,
) (protocol.ClientSpec, error) {
	if strings.TrimSpace(c.ID) == "" {
		rawID, err := xraycfg.GenerateUUIDv4()
		if err != nil {
			return c, err
		}
		c.ID = "cl-" + rawID[:8]
	}
	c.Online = false
	if c.ResetDay < 0 || c.ResetDay > 28 {
		return c, fmt.Errorf("resetDay must be between 0 and 28")
	}
	if c.MaxOnlineIPs < 0 {
		c.MaxOnlineIPs = 0
	}
	if c.ResetDay > 0 && c.LastResetAt == 0 {
		c.LastResetAt = time.Now().UnixMilli()
	}
	c.Email = strings.TrimSpace(c.Email)
	if c.Email == "" {
		c.Email = fallbackEmail
	}

	switch protoName {
	case "vless", "vmess":
		if strings.TrimSpace(c.UUID) == "" {
			u, err := xraycfg.GenerateUUIDv4()
			if err != nil {
				return c, err
			}
			c.UUID = u
		}
		if protoName == "vless" && stream.Network == "tcp" && stream.Security == "reality" && strings.TrimSpace(c.Flow) == "" {
			c.Flow = "xtls-rprx-vision"
		}
	case "trojan", "hysteria2", "anytls":
		if strings.TrimSpace(c.Password) == "" {
			p, err := xraycfg.GenerateUUIDv4()
			if err != nil {
				return c, err
			}
			c.Password = p
		}
	case "tuic":
		if strings.TrimSpace(c.UUID) == "" {
			u, err := xraycfg.GenerateUUIDv4()
			if err != nil {
				return c, err
			}
			c.UUID = u
		}
		if strings.TrimSpace(c.Password) == "" {
			p, err := xraycfg.GenerateUUIDv4()
			if err != nil {
				return c, err
			}
			c.Password = p
		}
	case "shadowsocks":
		if strings.TrimSpace(c.Password) == "" {
			p, err := xraycfg.GenerateSSPassword(ssMethod)
			if err != nil {
				return c, err
			}
			c.Password = p
		}
	}
	return c, nil
}

// ExportStateSnapshot returns the full redacted Master Agent state snapshot for backup export.
func (s *MasterServer) ExportStateSnapshot() (map[string]any, error) {
	s.mu.RLock()
	rawState, err := json.Marshal(s.state)
	s.mu.RUnlock()
	if err != nil {
		return nil, err
	}

	var snapshot persistedState
	if err := json.Unmarshal(rawState, &snapshot); err != nil {
		return nil, err
	}
	if snapshot.Workers == nil {
		snapshot.Workers = make(map[string]*protocol.WorkerInfo)
	}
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
	if snapshot.ManagedCerts == nil {
		snapshot.ManagedCerts = make(map[string]*managedCertRecord)
	}
	// Never export plaintext Cloudflare API, notification, or per-worker secrets outside Master local state.
	for _, wk := range snapshot.Workers {
		if wk != nil {
			wk.Token = ""
			wk.HasToken = false
		}
	}
	snapshot.Cloudflare = nil
	if snapshot.Notify != nil {
		redacted := *snapshot.Notify
		redacted.TelegramBotToken = ""
		redacted.WebhookSecret = ""
		snapshot.Notify = &redacted
	}

	out := map[string]any{
		"success":    true,
		"version":    GetMasterVersion(),
		"exportedAt": time.Now().UTC().Format(time.RFC3339),
		"state":      snapshot,
	}
	rawOut, err := json.Marshal(out)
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
		State                 *persistedState                         `json:"state"`
		Workers               map[string]*protocol.WorkerInfo         `json:"workers"`
		Inbounds              map[string]*protocol.InboundSpec        `json:"inbounds"`
		Users                 map[string]*protocol.UserSpec           `json:"users"`
		Hosts                 map[string]*protocol.HostOverrideSpec   `json:"hosts"`
		GlobalOutbounds       map[string]*protocol.GlobalOutboundSpec `json:"globalOutbounds"`
		RoutingProfiles       map[string]*protocol.RoutingProfileSpec `json:"routingProfiles"`
		Balancers             map[string]*protocol.BalancerSpec       `json:"balancers"`
		Observatory           *protocol.ObservatoryConfig             `json:"observatory"`
		WorkerDefaultOutbound map[string]string                       `json:"workerDefaultOutbound"`
		Versions              map[string]int64                        `json:"versions"`
		Outbounds             map[string][]protocol.OutboundSpec      `json:"outbounds"`
		Rules                 map[string][]protocol.RoutingRuleSpec   `json:"rules"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, err
	}

	var imported persistedState
	if payload.State != nil {
		imported = *payload.State
	} else {
		imported = persistedState{
			Workers:               payload.Workers,
			Inbounds:              payload.Inbounds,
			Users:                 payload.Users,
			Hosts:                 payload.Hosts,
			GlobalOutbounds:       payload.GlobalOutbounds,
			RoutingProfiles:       payload.RoutingProfiles,
			Balancers:             payload.Balancers,
			Observatory:           payload.Observatory,
			WorkerDefaultOutbound: payload.WorkerDefaultOutbound,
			Versions:              payload.Versions,
			Outbounds:             payload.Outbounds,
			Rules:                 payload.Rules,
		}
	}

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
	if imported.ManagedCerts == nil {
		imported.ManagedCerts = make(map[string]*managedCertRecord)
	}

	s.mu.Lock()
	for id, wk := range imported.Workers {
		if wk == nil {
			continue
		}
		wk.HasToken = false
		if strings.TrimSpace(wk.Token) == "" {
			if prev := s.state.Workers[id]; prev != nil && strings.TrimSpace(prev.Token) != "" {
				wk.Token = prev.Token
			}
		}
	}
	if imported.Cloudflare == nil {
		imported.Cloudflare = s.state.Cloudflare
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
	s.state = imported
	s.migrateLegacyClientsToUsersLocked()
	s.migrateLegacyOutboundsToGlobalLocked()
	s.migrateLegacyRulesToProfilesLocked()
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
	if err := s.saveStateLocked(); err != nil {
		s.mu.Unlock()
		return nil, err
	}
	workersCount := len(s.state.Workers)
	inboundsCount := len(s.state.Inbounds)
	usersCount := len(s.state.Users)
	s.mu.Unlock()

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
	snap, err := s.ExportStateSnapshot()
	if err != nil {
		writeInternalError(w, http.StatusInternalServerError, "state.export", err, "failed to export state")
		return
	}
	writeJSON(w, http.StatusOK, snap)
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
