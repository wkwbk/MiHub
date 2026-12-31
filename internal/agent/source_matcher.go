package agent

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/cores"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/agent/xraycfg"
)

// InboundMatchMode separates authorization calculation (never drops offline workers)
// from link rendering (honors SkipOfflineWorkers and clientless inclusion).
type InboundMatchMode int

const (
	InboundMatchAuth InboundMatchMode = iota
	InboundMatchRender
)

// SelfHostedResolvedNode represents one materialized self-hosted node ready for subscription pipelines.
type SelfHostedResolvedNode struct {
	Key            string `json:"key"`
	Name           string `json:"name"`
	URL            string `json:"url"`
	WorkerID       string `json:"workerId"`
	WorkerName     string `json:"workerName"`
	InboundID      string `json:"inboundId"`
	Protocol       string `json:"protocol"`
	HostOverrideID string `json:"hostOverrideId,omitempty"`
	IsClientless   bool   `json:"isClientless,omitempty"`
}

// SelfHostedResolveResult holds materialized nodes and telemetry for a single Agent User.
type SelfHostedResolveResult struct {
	UserFound      bool
	UserID         string
	UserEmail      string
	Tags           []string
	Active         bool
	DisableReason  string
	Upload         int64
	Download       int64
	Total          int64
	ExpiryTimeMs   int64
	Nodes          []SelfHostedResolvedNode
	SkippedOffline int
}

// PreviewMatchedWorker summarizes a worker matched by a draft InboundScope.
type PreviewMatchedWorker struct {
	ID               string   `json:"id"`
	Name             string   `json:"name"`
	Region           string   `json:"region,omitempty"`
	Tags             []string `json:"tags,omitempty"`
	Online           bool     `json:"online"`
	InboundCount     int      `json:"inboundCount"`
	SkippedByOffline bool     `json:"skippedByOffline,omitempty"`
}

// PreviewMatchedInbound summarizes an inbound matched by a draft InboundScope.
type PreviewMatchedInbound struct {
	ID                 string   `json:"id"`
	WorkerID           string   `json:"workerId"`
	WorkerName         string   `json:"workerName"`
	WorkerOnline       bool     `json:"workerOnline"`
	Remark             string   `json:"remark"`
	Protocol           string   `json:"protocol"`
	Core               string   `json:"core"`
	Port               int      `json:"port"`
	Tags               []string `json:"tags,omitempty"`
	Clientless         bool     `json:"clientless,omitempty"`
	HostOverrideCount  int      `json:"hostOverrideCount"`
	VariantCount       int      `json:"variantCount"`
	EstimatedNodeCount int      `json:"estimatedNodeCount"`
	SkippedByOffline   bool     `json:"skippedByOffline,omitempty"`
}

// SelfHostedPreviewSummary aggregates counts for the Agent User InboundScope previewer.
type SelfHostedPreviewSummary struct {
	TotalWorkers           int `json:"totalWorkers"`
	OnlineWorkers          int `json:"onlineWorkers"`
	OfflineWorkers         int `json:"offlineWorkers"`
	TotalInbounds          int `json:"totalInbounds"`
	ActiveInbounds         int `json:"activeInbounds"`
	SkippedOfflineInbounds int `json:"skippedOfflineInbounds"`
	TotalVariants          int `json:"totalVariants"`
	EstimatedNodeCount     int `json:"estimatedNodeCount"`
}

// SelfHostedPreviewResult is returned by PreviewInboundScope for live editor previews.
type SelfHostedPreviewResult struct {
	MatchedWorkers  []PreviewMatchedWorker   `json:"matchedWorkers"`
	MatchedInbounds []PreviewMatchedInbound  `json:"matchedInbounds"`
	Summary         SelfHostedPreviewSummary `json:"summary"`
}

func containsStringFold(list []string, target string) bool {
	t := strings.TrimSpace(target)
	if t == "" {
		return false
	}
	for _, item := range list {
		if strings.EqualFold(strings.TrimSpace(item), t) {
			return true
		}
	}
	return false
}

func containsStringExact(list []string, target string) bool {
	t := strings.TrimSpace(target)
	if t == "" {
		return false
	}
	for _, item := range list {
		if strings.TrimSpace(item) == t {
			return true
		}
	}
	return false
}

func matchTagFilter(entityTags, requiredTags []string, matchMode string) bool {
	if len(requiredTags) == 0 {
		return true
	}
	if len(entityTags) == 0 {
		return false
	}
	if strings.EqualFold(strings.TrimSpace(matchMode), protocol.TagMatchModeAll) {
		for _, req := range requiredTags {
			if !containsStringFold(entityTags, req) {
				return false
			}
		}
		return true
	}
	for _, req := range requiredTags {
		if containsStringFold(entityTags, req) {
			return true
		}
	}
	return false
}

func hasSelectorDimensions(scope protocol.InboundScope) bool {
	return len(scope.WorkerIDs) > 0 ||
		len(scope.Regions) > 0 ||
		len(scope.WorkerTags) > 0 ||
		len(scope.Protocols) > 0 ||
		len(scope.Cores) > 0 ||
		len(scope.InboundTags) > 0
}

// MatchInboundByScope evaluates whether an inbound on wk matches scope under the given mode.
// - InboundMatchAuth: ignores SkipOfflineWorkers / workerOnline and rejects clientless protocols.
// - InboundMatchRender: honors SkipOfflineWorkers && !workerOnline, and honors IncludeClientless.
func MatchInboundByScope(
	wk *protocol.WorkerInfo,
	ib *protocol.InboundSpec,
	scope protocol.InboundScope,
	mode InboundMatchMode,
	workerOnline bool,
	nowMs int64,
) bool {
	if !scope.Enabled || wk == nil || ib == nil {
		return false
	}
	if isInternalRelayInbound(ib) {
		return false
	}
	if !protocol.InboundActive(*ib, nowMs) {
		return false
	}
	if xraycfg.IsClientlessProtocol(ib.Protocol) {
		if mode == InboundMatchAuth {
			return false
		}
		if !scope.EffectiveIncludeClientless() {
			return false
		}
	}
	if containsStringExact(scope.ExcludeInboundIDs, ib.ID) {
		return false
	}
	if mode == InboundMatchRender && scope.SkipOfflineWorkers && !workerOnline {
		return false
	}
	return matchScopeRules(wk, ib, scope)
}

func matchScopeRules(wk *protocol.WorkerInfo, ib *protocol.InboundSpec, scope protocol.InboundScope) bool {
	switch strings.ToLower(strings.TrimSpace(scope.Mode)) {
	case protocol.ScopeModeAll:
		return true
	case protocol.ScopeModeManual:
		return containsStringExact(scope.InboundIDs, ib.ID)
	case "", protocol.ScopeModeSelector:
		if containsStringExact(scope.InboundIDs, ib.ID) {
			return true
		}
		// Safety guard: an empty selector with no dimensions and no explicit inboundIds matches nothing.
		if !hasSelectorDimensions(scope) {
			return false
		}
		if len(scope.WorkerIDs) > 0 && !containsStringExact(scope.WorkerIDs, wk.ID) {
			return false
		}
		if len(scope.Regions) > 0 && !containsStringFold(scope.Regions, wk.Region) {
			return false
		}
		if len(scope.WorkerTags) > 0 && !matchTagFilter(wk.Tags, scope.WorkerTags, scope.TagMatchMode) {
			return false
		}
		if len(scope.Protocols) > 0 && !containsStringFold(scope.Protocols, ib.Protocol) {
			return false
		}
		if len(scope.Cores) > 0 && !containsStringFold(scope.Cores, cores.EffectiveCore(*ib)) {
			return false
		}
		if len(scope.InboundTags) > 0 && !matchTagFilter(ib.Tags, scope.InboundTags, scope.TagMatchMode) {
			return false
		}
		return true
	default:
		return false
	}
}

type matchedInboundSnapshot struct {
	worker  protocol.WorkerInfo
	online  bool
	inbound protocol.InboundSpec
	hosts   []protocol.HostOverrideSpec
}

func isUserInactiveAt(u protocol.UserSpec, nowMs int64) bool {
	if !u.Enable {
		return true
	}
	if u.ExpiryTime > 0 && u.ExpiryTime <= nowMs {
		return true
	}
	if u.QuotaDisabled || (u.TotalGB > 0 && u.Up+u.Down >= u.TotalGB) {
		return true
	}
	return false
}

func userDisableReasonAt(u protocol.UserSpec, nowMs int64) string {
	if !u.Enable {
		return "disabled"
	}
	if u.ExpiryTime > 0 && u.ExpiryTime <= nowMs {
		return "expired"
	}
	if u.QuotaDisabled || (u.TotalGB > 0 && u.Up+u.Down >= u.TotalGB) {
		return "quota_exhausted"
	}
	return ""
}

func formatSelfHostedNodeName(
	tpl string,
	wk protocol.WorkerInfo,
	ib protocol.InboundSpec,
	hostRemark string,
	userEmail string,
) string {
	baseRemark := strings.TrimSpace(ib.Remark)
	if baseRemark == "" {
		baseRemark = fmt.Sprintf("%s-%s-%d", wk.Name, ib.Protocol, ib.Port)
	}
	effectiveRemark := baseRemark
	if strings.TrimSpace(hostRemark) != "" {
		effectiveRemark = strings.TrimSpace(hostRemark)
	}
	tpl = strings.TrimSpace(tpl)
	if tpl == "" {
		return effectiveRemark
	}
	replacer := strings.NewReplacer(
		"{workerName}", strings.TrimSpace(wk.Name),
		"{workerRegion}", strings.TrimSpace(wk.Region),
		"{remark}", baseRemark,
		"{hostRemark}", strings.TrimSpace(hostRemark),
		"{protocol}", strings.ToUpper(strings.TrimSpace(ib.Protocol)),
		"{port}", strconv.Itoa(ib.Port),
		"{email}", strings.TrimSpace(userEmail),
	)
	out := strings.TrimSpace(replacer.Replace(tpl))
	if out == "" {
		return effectiveRemark
	}
	return out
}

func countHostOverrideVariants(hosts []protocol.HostOverrideSpec) (overrideCount int, variantCount int) {
	for _, h := range hosts {
		addrs := expandHostAddresses(h.Address)
		if len(addrs) == 0 {
			continue
		}
		overrideCount++
		variantCount += len(addrs)
	}
	return overrideCount, variantCount
}

func estimateInboundNodeCount(hostOverrideMode string, variantCount int, isClientless bool) int {
	if isClientless {
		return 1
	}
	switch strings.ToLower(strings.TrimSpace(hostOverrideMode)) {
	case protocol.HostOverrideModeDirectOnly:
		return 1
	case protocol.HostOverrideModeOverrideOnly:
		return variantCount
	default: // both
		return 1 + variantCount
	}
}

func sortInboundSnapshots(snapshots []matchedInboundSnapshot) {
	slices.SortFunc(snapshots, func(a, b matchedInboundSnapshot) int {
		if c := cmp.Compare(strings.ToLower(a.worker.Name), strings.ToLower(b.worker.Name)); c != 0 {
			return c
		}
		if c := cmp.Compare(a.inbound.Port, b.inbound.Port); c != 0 {
			return c
		}
		return cmp.Compare(a.inbound.ID, b.inbound.ID)
	})
}

// ResolveAgentUserNodes materializes all finished self-hosted nodes for a concrete Agent User
// according to the user's own InboundScope, copying minimal snapshots under RLock and building links outside the lock.
func (s *MasterServer) ResolveAgentUserNodes(ctx context.Context, userID string) (SelfHostedResolveResult, error) {
	var res SelfHostedResolveResult
	uid := strings.TrimSpace(userID)
	if uid == "" {
		res.DisableReason = "not_found"
		return res, nil
	}

	nowMs := time.Now().UnixMilli()
	var member protocol.UserSpec
	var scope protocol.InboundScope
	var snapshots []matchedInboundSnapshot

	s.mu.RLock()
	uPtr, found := s.state.Users[uid]
	if !found || uPtr == nil {
		s.mu.RUnlock()
		res.DisableReason = "not_found"
		return res, nil
	}
	member = *uPtr
	scope = protocol.NormalizeInboundScope(member.Scope)
	res.UserFound = true
	res.UserID = member.ID
	res.UserEmail = member.Email
	res.Tags = append([]string(nil), member.Tags...)
	res.Upload = member.Up
	res.Download = member.Down
	res.Total = member.TotalGB
	res.ExpiryTimeMs = member.ExpiryTime

	if reason := userDisableReasonAt(member, nowMs); reason != "" {
		res.Active = false
		res.DisableReason = reason
		s.mu.RUnlock()
		return res, nil
	}
	res.Active = true

	if scope.Enabled {
		snapshots = make([]matchedInboundSnapshot, 0, len(s.state.Inbounds))
		for _, ib := range s.state.Inbounds {
			if ib == nil {
				continue
			}
			wk := s.state.Workers[ib.WorkerID]
			if wk == nil {
				continue
			}
			online := s.isWorkerOnlineLocked(wk.ID)
			// First check eligibility ignoring online status so we can count skipped-offline inbounds accurately.
			if !MatchInboundByScope(wk, ib, scope, InboundMatchRender, true, nowMs) {
				continue
			}
			if !MatchInboundByScope(wk, ib, scope, InboundMatchRender, online, nowMs) {
				res.SkippedOffline++
				continue
			}
			isClientless := xraycfg.IsClientlessProtocol(ib.Protocol)
			var hostsCopy []protocol.HostOverrideSpec
			if !isClientless && !strings.EqualFold(scope.HostOverrideMode, protocol.HostOverrideModeDirectOnly) {
				hostsCopy = s.matchingHostsForInboundLocked(ib.ID)
			}
			ibCopy := *ib
			ibCopy.Clients = nil
			snapshots = append(snapshots, matchedInboundSnapshot{
				worker:  *wk,
				online:  online,
				inbound: ibCopy,
				hosts:   hostsCopy,
			})
		}
	}
	s.mu.RUnlock()

	if len(snapshots) == 0 {
		return res, nil
	}

	sortInboundSnapshots(snapshots)

	nodes := make([]SelfHostedResolvedNode, 0, len(snapshots))
	for _, snap := range snapshots {
		publicHost := strings.TrimSpace(snap.worker.PublicHost)
		if publicHost == "" {
			publicHost = "127.0.0.1"
		}
		if xraycfg.IsClientlessProtocol(snap.inbound.Protocol) {
			rawLink := strings.TrimSpace(cores.BuildStandaloneShareLink(snap.inbound, publicHost))
			if rawLink == "" {
				continue
			}
			nodeName := formatSelfHostedNodeName(scope.NameTemplate, snap.worker, snap.inbound, "", member.Email)
			nodes = append(nodes, SelfHostedResolvedNode{
				Key:          fmt.Sprintf("sh:%s:%s:standalone", snap.inbound.ID, member.ID),
				Name:         nodeName,
				URL:          rawLink,
				WorkerID:     snap.worker.ID,
				WorkerName:   snap.worker.Name,
				InboundID:    snap.inbound.ID,
				Protocol:     snap.inbound.Protocol,
				IsClientless: true,
			})
			continue
		}

		client := userToClientSpec(&member, &snap.inbound)
		if !strings.EqualFold(scope.HostOverrideMode, protocol.HostOverrideModeOverrideOnly) {
			directClient := client
			nodeName := formatSelfHostedNodeName(scope.NameTemplate, snap.worker, snap.inbound, "", member.Email)
			directClient.Email = nodeName
			rawLink := strings.TrimSpace(cores.BuildClientShareLink(snap.inbound, directClient, publicHost))
			if rawLink != "" {
				nodes = append(nodes, SelfHostedResolvedNode{
					Key:        fmt.Sprintf("sh:%s:%s", snap.inbound.ID, member.ID),
					Name:       nodeName,
					URL:        rawLink,
					WorkerID:   snap.worker.ID,
					WorkerName: snap.worker.Name,
					InboundID:  snap.inbound.ID,
					Protocol:   snap.inbound.Protocol,
				})
			}
		}

		if !strings.EqualFold(scope.HostOverrideMode, protocol.HostOverrideModeDirectOnly) && len(snap.hosts) > 0 {
			for _, h := range snap.hosts {
				addrs := expandHostAddresses(h.Address)
				for idx, addr := range addrs {
					overriddenClient := client
					overriddenClient.Email = ""
					link, remarkLabel, _ := buildOverriddenClientShareLink(snap.inbound, overriddenClient, publicHost, h, addr, idx, len(addrs))
					link = strings.TrimSpace(link)
					if link == "" {
						continue
					}
					nodeName := formatSelfHostedNodeName(scope.NameTemplate, snap.worker, snap.inbound, remarkLabel, member.Email)
					nodes = append(nodes, SelfHostedResolvedNode{
						Key:            fmt.Sprintf("sh:%s:%s:h:%s:%d", snap.inbound.ID, member.ID, h.ID, idx),
						Name:           nodeName,
						URL:            link,
						WorkerID:       snap.worker.ID,
						WorkerName:     snap.worker.Name,
						InboundID:      snap.inbound.ID,
						Protocol:       snap.inbound.Protocol,
						HostOverrideID: h.ID,
					})
				}
			}
		}
	}

	res.Nodes = nodes
	return res, nil
}

// PreviewInboundScope evaluates a draft InboundScope for the Agent User editor live previewer.
func (s *MasterServer) PreviewInboundScope(rawScope protocol.InboundScope) (SelfHostedPreviewResult, error) {
	out := SelfHostedPreviewResult{
		MatchedWorkers:  []PreviewMatchedWorker{},
		MatchedInbounds: []PreviewMatchedInbound{},
	}
	scope, err := rawScope.Normalized()
	if err != nil {
		return out, err
	}
	if !scope.Enabled {
		return out, nil
	}

	nowMs := time.Now().UnixMilli()

	s.mu.RLock()
	snapshots := make([]matchedInboundSnapshot, 0, len(s.state.Inbounds))
	for _, ib := range s.state.Inbounds {
		if ib == nil {
			continue
		}
		wk := s.state.Workers[ib.WorkerID]
		if wk == nil {
			continue
		}
		online := s.isWorkerOnlineLocked(wk.ID)
		if !MatchInboundByScope(wk, ib, scope, InboundMatchRender, true, nowMs) {
			continue
		}
		var hostsCopy []protocol.HostOverrideSpec
		if !xraycfg.IsClientlessProtocol(ib.Protocol) &&
			!strings.EqualFold(scope.HostOverrideMode, protocol.HostOverrideModeDirectOnly) {
			hostsCopy = s.matchingHostsForInboundLocked(ib.ID)
		}
		ibCopy := *ib
		ibCopy.Clients = nil
		snapshots = append(snapshots, matchedInboundSnapshot{
			worker:  *wk,
			online:  online,
			inbound: ibCopy,
			hosts:   hostsCopy,
		})
	}
	s.mu.RUnlock()

	sortInboundSnapshots(snapshots)

	workerMap := make(map[string]*PreviewMatchedWorker)
	workerOrder := make([]string, 0)

	for _, snap := range snapshots {
		skipped := scope.SkipOfflineWorkers && !snap.online
		isClientless := xraycfg.IsClientlessProtocol(snap.inbound.Protocol)
		overrideCnt, variantCnt := 0, 0
		if !isClientless {
			overrideCnt, variantCnt = countHostOverrideVariants(snap.hosts)
		}

		mw, exists := workerMap[snap.worker.ID]
		if !exists {
			mw = &PreviewMatchedWorker{
				ID:               snap.worker.ID,
				Name:             snap.worker.Name,
				Region:           snap.worker.Region,
				Tags:             append([]string(nil), snap.worker.Tags...),
				Online:           snap.online,
				SkippedByOffline: skipped,
			}
			workerMap[snap.worker.ID] = mw
			workerOrder = append(workerOrder, snap.worker.ID)
		}
		mw.InboundCount++

		est := 0
		if !skipped {
			est = estimateInboundNodeCount(scope.HostOverrideMode, variantCnt, isClientless)
		}

		out.MatchedInbounds = append(out.MatchedInbounds, PreviewMatchedInbound{
			ID:                 snap.inbound.ID,
			WorkerID:           snap.worker.ID,
			WorkerName:         snap.worker.Name,
			WorkerOnline:       snap.online,
			Remark:             snap.inbound.Remark,
			Protocol:           snap.inbound.Protocol,
			Core:               cores.EffectiveCore(snap.inbound),
			Port:               snap.inbound.Port,
			Tags:               append([]string(nil), snap.inbound.Tags...),
			Clientless:         isClientless,
			HostOverrideCount:  overrideCnt,
			VariantCount:       variantCnt,
			EstimatedNodeCount: est,
			SkippedByOffline:   skipped,
		})

		out.Summary.TotalInbounds++
		out.Summary.TotalVariants += variantCnt
		if skipped {
			out.Summary.SkippedOfflineInbounds++
		} else {
			out.Summary.ActiveInbounds++
			out.Summary.EstimatedNodeCount += est
		}
	}

	for _, wid := range workerOrder {
		mw := workerMap[wid]
		out.MatchedWorkers = append(out.MatchedWorkers, *mw)
		out.Summary.TotalWorkers++
		if mw.Online {
			out.Summary.OnlineWorkers++
		} else {
			out.Summary.OfflineWorkers++
		}
	}

	return out, nil
}
