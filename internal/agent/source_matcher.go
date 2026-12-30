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
// from subscription rendering (honors SkipOfflineWorkers).
type InboundMatchMode int

const (
	InboundMatchAuth InboundMatchMode = iota
	InboundMatchRender
)

// SelfHostedResolvedNode represents one dynamically materialized self-hosted node ready for subscription pipelines.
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

// SelfHostedResolveResult holds the dynamically materialized nodes and member snapshot for a ProfileSelfHostedSource.
type SelfHostedResolveResult struct {
	MemberFound         bool
	Member              protocol.UserSpec
	MemberInactive      bool
	Nodes               []SelfHostedResolvedNode
	SkippedOffline      int
	SkippedAuthRequired int
}

// PreviewMatchedWorker summarizes a worker matched by a draft ProfileSelfHostedSource.
type PreviewMatchedWorker struct {
	ID               string   `json:"id"`
	Name             string   `json:"name"`
	Region           string   `json:"region,omitempty"`
	Tags             []string `json:"tags,omitempty"`
	Online           bool     `json:"online"`
	InboundCount     int      `json:"inboundCount"`
	SkippedByOffline bool     `json:"skippedByOffline,omitempty"`
}

// PreviewMatchedInbound summarizes an inbound matched by a draft ProfileSelfHostedSource.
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

// SelfHostedPreviewSummary aggregates counts for the Profile editor's live source previewer.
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

// SelfHostedPreviewResult is returned by PreviewSelfHostedSource for live editor previews.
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
	// Default: "any" (OR within dimension).
	for _, req := range requiredTags {
		if containsStringFold(entityTags, req) {
			return true
		}
	}
	return false
}

// MatchInboundBySource evaluates whether an inbound on wk matches src under the given mode.
// - InboundMatchAuth: ALWAYS ignores src.SkipOfflineWorkers and workerOnline to prevent credential loss on transient disconnects.
// - InboundMatchRender: honors src.SkipOfflineWorkers && !workerOnline.
func MatchInboundBySource(
	wk *protocol.WorkerInfo,
	ib *protocol.InboundSpec,
	src protocol.ProfileSelfHostedSource,
	mode InboundMatchMode,
	workerOnline bool,
	nowMs int64,
) bool {
	if !src.Enabled || wk == nil || ib == nil {
		return false
	}
	if isInternalRelayInbound(ib) {
		return false
	}
	if !protocol.InboundActive(*ib, nowMs) {
		return false
	}
	if xraycfg.IsClientlessProtocol(ib.Protocol) && !src.EffectiveIncludeClientless() {
		return false
	}
	if containsStringExact(src.ExcludeInboundIDs, ib.ID) {
		return false
	}
	if mode == InboundMatchRender && src.SkipOfflineWorkers && !workerOnline {
		return false
	}

	switch strings.ToLower(strings.TrimSpace(src.Mode)) {
	case "", protocol.SelfHostedModeAll:
		return true
	case protocol.SelfHostedModeManual:
		return containsStringExact(src.InboundIDs, ib.ID)
	case protocol.SelfHostedModeSelector:
		if len(src.WorkerIDs) > 0 && !containsStringExact(src.WorkerIDs, wk.ID) {
			return false
		}
		if len(src.Regions) > 0 && !containsStringFold(src.Regions, wk.Region) {
			return false
		}
		if len(src.WorkerTags) > 0 && !matchTagFilter(wk.Tags, src.WorkerTags, src.TagMatchMode) {
			return false
		}
		if len(src.Protocols) > 0 && !containsStringFold(src.Protocols, ib.Protocol) {
			return false
		}
		if len(src.Cores) > 0 && !containsStringFold(src.Cores, cores.EffectiveCore(*ib)) {
			return false
		}
		if len(src.InboundTags) > 0 && !matchTagFilter(ib.Tags, src.InboundTags, src.TagMatchMode) {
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

// ResolveProfileNodesForMember dynamically matches workers/inbounds under RLock (minimal copy)
// and materializes share links outside the lock so subscription traffic never contends with telemetry writes.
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

// ResolveProfileNodesForMember materializes self-hosted nodes for a concrete user.
// When memberID is empty (anonymous/public), only clientless inbounds (e.g. WireGuard)
// are materialized while auth-requiring inbounds are skipped cleanly and counted in SkippedAuthRequired.
func (s *MasterServer) ResolveProfileNodesForMember(
	ctx context.Context,
	rawSrc protocol.ProfileSelfHostedSource,
	memberID string,
) (SelfHostedResolveResult, error) {
	return s.resolveProfileNodes(ctx, rawSrc, memberID, false)
}

// ResolveProfileNodesForPreview materializes all matched self-hosted nodes for admin preview
// using deterministic placeholder credentials so no real user secrets are exposed.
func (s *MasterServer) ResolveProfileNodesForPreview(
	ctx context.Context,
	rawSrc protocol.ProfileSelfHostedSource,
) (SelfHostedResolveResult, error) {
	return s.resolveProfileNodes(ctx, rawSrc, "", true)
}

func (s *MasterServer) resolveProfileNodes(
	ctx context.Context,
	rawSrc protocol.ProfileSelfHostedSource,
	memberID string,
	previewPlaceholder bool,
) (SelfHostedResolveResult, error) {
	var res SelfHostedResolveResult
	src, err := rawSrc.Normalized()
	if err != nil {
		return res, err
	}

	memberID = strings.TrimSpace(memberID)
	anonymous := memberID == ""

	now := time.Now()
	nowMs := now.UnixMilli()

	// Phase A (under RLock): copy only matched lightweight snapshots.
	s.mu.RLock()
	if previewPlaceholder {
		res.Member = protocol.UserSpec{
			ID:       "__preview__",
			Email:    "preview",
			UUID:     "00000000-0000-4000-8000-000000000000",
			Password: "preview-placeholder",
			Flow:     "xtls-rprx-vision",
			Enable:   true,
		}
	} else if !anonymous {
		uPtr, uFound := s.state.Users[memberID]
		if uFound && uPtr != nil {
			if protocol.NormalizeUserKind(uPtr.Kind) == protocol.UserKindPublic {
				anonymous = true
			} else {
				res.MemberFound = true
				res.Member = *uPtr
				res.MemberInactive = isUserInactiveAt(res.Member, nowMs)
			}
		} else {
			res.MemberInactive = true
		}
	}

	var snapshots []matchedInboundSnapshot
	if src.Enabled && (previewPlaceholder || anonymous || (res.MemberFound && !res.MemberInactive)) {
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
			if !MatchInboundBySource(wk, ib, src, InboundMatchAuth, online, nowMs) {
				continue
			}
			if !MatchInboundBySource(wk, ib, src, InboundMatchRender, online, nowMs) {
				res.SkippedOffline++
				continue
			}
			isClientless := xraycfg.IsClientlessProtocol(ib.Protocol)
			if !previewPlaceholder && anonymous && !isClientless {
				res.SkippedAuthRequired++
				continue
			}
			var hostsCopy []protocol.HostOverrideSpec
			if !isClientless &&
				!strings.EqualFold(src.HostOverrideMode, protocol.HostOverrideModeDirectOnly) {
				hostsCopy = s.matchingHostsForInboundLocked(ib.ID)
			}
			ibCopy := *ib
			ibCopy.Clients = nil // avoid deep copying unrelated clients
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

	member := res.Member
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
			nodeName := formatSelfHostedNodeName(src.NameTemplate, snap.worker, snap.inbound, "", "")
			nodes = append(nodes, SelfHostedResolvedNode{
				Key:          fmt.Sprintf("sh:%s:standalone", snap.inbound.ID),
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
		// Direct link (unless hostOverrideMode == "override_only").
		if !strings.EqualFold(src.HostOverrideMode, protocol.HostOverrideModeOverrideOnly) {
			directClient := client
			nodeName := formatSelfHostedNodeName(src.NameTemplate, snap.worker, snap.inbound, "", member.Email)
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

		// HostOverride variants (unless hostOverrideMode == "direct_only").
		if !strings.EqualFold(src.HostOverrideMode, protocol.HostOverrideModeDirectOnly) && len(snap.hosts) > 0 {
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
					nodeName := formatSelfHostedNodeName(src.NameTemplate, snap.worker, snap.inbound, remarkLabel, member.Email)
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

// PreviewSelfHostedSource evaluates a draft ProfileSelfHostedSource for the Profile editor live previewer.
// Returns both active matched inbounds and inbounds that would be skipped due to SkipOfflineWorkers.
func (s *MasterServer) PreviewSelfHostedSource(rawSrc protocol.ProfileSelfHostedSource) (SelfHostedPreviewResult, error) {
	out := SelfHostedPreviewResult{
		MatchedWorkers:  []PreviewMatchedWorker{},
		MatchedInbounds: []PreviewMatchedInbound{},
	}
	src, err := rawSrc.Normalized()
	if err != nil {
		return out, err
	}
	if !src.Enabled {
		return out, nil
	}

	now := time.Now()
	nowMs := now.UnixMilli()

	// Snapshot under RLock quickly.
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
		if !MatchInboundBySource(wk, ib, src, InboundMatchAuth, online, nowMs) {
			continue
		}
		var hostsCopy []protocol.HostOverrideSpec
		if !xraycfg.IsClientlessProtocol(ib.Protocol) &&
			!strings.EqualFold(src.HostOverrideMode, protocol.HostOverrideModeDirectOnly) {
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
		skipped := src.SkipOfflineWorkers && !snap.online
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
			est = estimateInboundNodeCount(src.HostOverrideMode, variantCnt, isClientless)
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
