package api

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/agent"
	"github.com/wkwbk/MiHub/internal/core"
	"github.com/wkwbk/MiHub/internal/repo"
	"github.com/wkwbk/MiHub/internal/subscription"
)

type builtSubscriptionPipeline struct {
	IsExpired           bool
	Nodes               []string
	NodeIRs             []*core.NodeIR
	ClashProxyProviders []subscription.ClashProxyProviderSpec
	RealNodeCount       int
	AggregatedUserInfo  map[string]int64
	SourceResults       []subscription.FetchSubscriptionResult
	ServedCache         bool
	ServedStale         bool
}

func isClashProxyProviderSub(sub map[string]any) bool {
	return sub != nil && toBoolFlag(sub["clashProxyProvider"]) && !repo.IsLocalSubscriptionRecord(sub) && trimmedStr(sub, "url") != ""
}

func buildClashProxyProviderSpec(sub map[string]any, prefixCfg effectivePrefixSettings) subscription.ClashProxyProviderSpec {
	subID := trimmedStr(sub, "id")
	subName := trimmedStr(sub, "name")
	if subName == "" {
		subName = trimmedStr(sub, "detectedName")
	}
	if subName == "" {
		subName = subID
	}
	var prefixParts []string
	if prefixCfg.PrependTagName {
		if tag := firstTag(sub); tag != "" {
			prefixParts = append(prefixParts, tag)
		}
	}
	if prefixCfg.EnableSubscriptions && subName != "" {
		prefixParts = append(prefixParts, subName)
	}
	prefix := ""
	if len(prefixParts) > 0 {
		prefix = strings.Join(prefixParts, " | ") + " | "
	}
	return subscription.ClashProxyProviderSpec{
		ID:            subID,
		Name:          subName,
		URL:           trimmedStr(sub, "url"),
		UserAgent:     trimmedStr(sub, "customUserAgent"),
		CustomHeaders: repo.SanitizeCustomHeaders(sub["customHeaders"]),
		Prefix:        prefix,
	}
}

func (rt *Router) newOperatorContext(ctx context.Context, subName string) *core.OperatorContext {
	return rt.subSvc.newOperatorContext(ctx, subName)
}

func (rt *Router) collectAndBuildSubscription(
	ctx context.Context,
	profile map[string]any,
	settingsMain map[string]any,
	searchParams map[string]string,
	forceRefresh bool,
) builtSubscriptionPipeline {
	return rt.collectAndBuildSubscriptionForSubUser(
		ctx,
		profile,
		settingsMain,
		searchParams,
		forceRefresh,
		nil,
	)
}

type subItemOverride struct {
	Exclude   string
	Include   string
	Operators any
}

type subscriptionPipelineBuilder struct {
	svc           *subscriptionService
	ctx           context.Context
	profile       map[string]any // bound route plan for envelope/prefix/transform settings
	globalAllMode bool
	settingsMain  map[string]any
	searchParams  map[string]string
	forceRefresh  bool
	subUser       *repo.SubUser

	aggInfo                 map[string]int64
	hasAggInfo              bool
	sawSelfHostedUsers      int
	inactiveSelfHostedUsers int
	unlimitedSelfHosted     []agent.SelfHostedResolveResult
	mergeStrategy           string
	countedAgentUsers       map[string]struct{}

	allResources []map[string]any
	resourceMap  map[string]map[string]any
	profMap      map[string]map[string]any

	remoteSubs        []map[string]any
	subOverridesByKey map[string]subItemOverride
	prefixCfg         effectivePrefixSettings
	plusAsSpace       bool
	skipTransform     bool

	fetchResults  []subscription.FetchSubscriptionResult
	fetchBySubID  map[string]subscription.FetchSubscriptionResult
	servedCache   bool
	servedStale   bool
	clashProvider []subscription.ClashProxyProviderSpec
}

func newSubscriptionPipelineBuilder(
	svc *subscriptionService,
	ctx context.Context,
	plan map[string]any,
	globalAllMode bool,
	settingsMain map[string]any,
	searchParams map[string]string,
	forceRefresh bool,
	subUser *repo.SubUser,
) *subscriptionPipelineBuilder {
	return &subscriptionPipelineBuilder{
		svc:               svc,
		ctx:               ctx,
		profile:           plan,
		globalAllMode:     globalAllMode,
		settingsMain:      settingsMain,
		searchParams:      searchParams,
		forceRefresh:      forceRefresh,
		subUser:           subUser,
		aggInfo:           make(map[string]int64),
		mergeStrategy:     strings.ToLower(trimmedStr(settingsMain, "mergeExpireStrategy")),
		countedAgentUsers: make(map[string]struct{}),
		subOverridesByKey: make(map[string]subItemOverride),
		prefixCfg:         resolveEffectivePrefixSettings(settingsMain, plan),
		plusAsSpace:       toBoolFlag(settingsMain["plusAsSpace"]),
		skipTransform:     searchParams["__skipTransform"] == "1",
	}
}

func (b *subscriptionPipelineBuilder) mergeSelfHostedUserInfo(res agent.SelfHostedResolveResult) {
	if res.UserID == "" {
		return
	}
	if _, seen := b.countedAgentUsers[res.UserID]; seen {
		return
	}
	b.countedAgentUsers[res.UserID] = struct{}{}
	b.hasAggInfo = true
	b.aggInfo["upload"] += res.Upload
	b.aggInfo["download"] += res.Download
	if res.Total > 0 {
		b.aggInfo["total"] += res.Total
	}
	if res.ExpiryTimeMs > 0 {
		expSec := res.ExpiryTimeMs / 1000
		if b.aggInfo["expire"] == 0 {
			b.aggInfo["expire"] = expSec
		} else if b.mergeStrategy == "min" {
			if expSec < b.aggInfo["expire"] {
				b.aggInfo["expire"] = expSec
			}
		} else if expSec > b.aggInfo["expire"] {
			b.aggInfo["expire"] = expSec
		}
	}
}

func (b *subscriptionPipelineBuilder) loadCatalogAndCollectRemoteSubs() {
	if catalog, err := b.svc.deps.data.GetSubscriptionCatalog(b.ctx); err == nil && catalog != nil {
		b.allResources = catalog.Resources
		b.resourceMap = catalog.ResourceByID
		b.profMap = catalog.ProfileByID
	} else {
		b.resourceMap = map[string]map[string]any{}
		b.profMap = map[string]map[string]any{}
	}

	if b.globalAllMode {
		// Global all-resources preview (defaultOperators tool)
		for _, item := range b.allResources {
			if !recordEnabledDefaultTrue(item) {
				continue
			}
			if repo.IsSubscriptionRecord(item) && !isClashProxyProviderSub(item) {
				b.remoteSubs = append(b.remoteSubs, item)
			}
		}
		return
	}

	visitedCollect := make(map[string]struct{})
	seenSub := make(map[string]struct{})
	var collectSubs func(p map[string]any, depth int)
	collectSubs = func(p map[string]any, depth int) {
		if p == nil || depth > 3 {
			return
		}
		pid := trimmedStr(p, "id")
		if pid != "" {
			if _, seen := visitedCollect[pid]; seen {
				return
			}
			visitedCollect[pid] = struct{}{}
		}
		if refs, ok := p["subscriptions"].([]any); ok {
			for _, ref := range refs {
				subID := ""
				var ov subItemOverride
				switch v := ref.(type) {
				case string:
					subID = strings.TrimSpace(v)
				case map[string]any:
					subID = trimmedStr(v, "id")
					ov = subItemOverride{
						Exclude:   trimmedStr(v, "exclude"),
						Include:   trimmedStr(v, "include"),
						Operators: v["operators"],
					}
				}
				if subID == "" {
					continue
				}
				sub := b.resourceMap[subID]
				if sub == nil || !recordEnabledDefaultTrue(sub) {
					continue
				}
				if _, dup := seenSub[subID]; !dup {
					seenSub[subID] = struct{}{}
					if !isClashProxyProviderSub(sub) {
						b.remoteSubs = append(b.remoteSubs, sub)
					}
				}
				ovKey := pid + "::" + subID
				if _, exists := b.subOverridesByKey[ovKey]; !exists {
					b.subOverridesByKey[ovKey] = ov
				}
			}
		} else if refs, ok := p["subscriptions"].([]string); ok {
			for _, rawID := range refs {
				subID := strings.TrimSpace(rawID)
				if subID == "" {
					continue
				}
				sub := b.resourceMap[subID]
				if sub == nil || !recordEnabledDefaultTrue(sub) {
					continue
				}
				if _, dup := seenSub[subID]; !dup {
					seenSub[subID] = struct{}{}
					if !isClashProxyProviderSub(sub) {
						b.remoteSubs = append(b.remoteSubs, sub)
					}
				}
			}
		}
		if depth < 3 {
			if subProfs, ok := p["subProfiles"].([]any); ok {
				for _, spRef := range subProfs {
					spID := strings.TrimSpace(fmt.Sprint(spRef))
					if spID == "" {
						continue
					}
					child := b.profMap[spID]
					if child == nil || !recordEnabledDefaultTrue(child) {
						continue
					}
					collectSubs(child, depth+1)
				}
			}
		}
	}
	if b.profile != nil && recordEnabledDefaultTrue(b.profile) {
		collectSubs(b.profile, 0)
	}
}

func (b *subscriptionPipelineBuilder) fetchUpstreamSubs() {
	cacheTTL := subscription.ShortCacheTTL
	if mins := resolveFetchMinIntervalMinutes(b.subUser, b.settingsMain); mins > 0 {
		if d := time.Duration(mins) * time.Minute; d > cacheTTL {
			cacheTTL = d
		}
	}
	policy := b.svc.getOutboundPolicy()
	b.fetchResults = b.svc.fetcher.FetchConcurrent(b.ctx, b.svc.deps.cache, b.svc.deps.data, b.remoteSubs, subscription.FetchSubscriptionOptions{
		CacheTTL:           cacheTTL,
		InsecureSkipVerify: toBoolFlag(b.settingsMain["skipCertVerify"]),
		ForceRefresh:       b.forceRefresh,
		PersistRuntime:     true,
		AllowPrivate:       policy.AllowPrivate,
		Transport:          policy.Transport,
	})
	b.fetchBySubID = make(map[string]subscription.FetchSubscriptionResult, len(b.remoteSubs))
	for idx, sub := range b.remoteSubs {
		if idx < len(b.fetchResults) {
			b.fetchBySubID[trimmedStr(sub, "id")] = b.fetchResults[idx]
		}
	}
}

func (b *subscriptionPipelineBuilder) buildManualNodeIR(mn map[string]any) (*core.NodeIR, bool) {
	var ir *core.NodeIR
	nodeName := trimmedStr(mn, "name")

	if repo.IsRawConfigManualNode(mn) {
		rawFmt := strings.ToLower(trimmedStr(mn, "rawFormat"))
		rawCfg, _ := mn["rawConfig"].(map[string]any)
		ir = parseRawConfigNodeIR(rawFmt, rawCfg, core.ParseNodeIROptions{ExtractMetadata: true})
		if ir == nil {
			return nil, false
		}
		if nodeName != "" {
			ir = core.SetNodeIRName(ir, nodeName)
		}
		if ir.SourceURL != "" && b.plusAsSpace {
			ir.SourceURL = applyPlusAsSpaceToManualURL(ir.SourceURL)
		}
	} else {
		rawURL := trimmedStr(mn, "url")
		if rawURL == "" {
			return nil, false
		}
		if b.plusAsSpace {
			rawURL = applyPlusAsSpaceToManualURL(rawURL)
		}
		if nodeName != "" {
			rawURL = core.SetNodeName(rawURL, nodeName)
		}
		ir = core.ParseURLToNodeIR(rawURL, core.ParseNodeIROptions{ExtractMetadata: true, Validate: core.BoolPtr(false)})
		if ir == nil {
			return nil, false
		}
		ir.SourceURL = rawURL
	}

	if b.prefixCfg.EnableManualNodes && b.prefixCfg.ManualNodePrefix != "" {
		ir = core.PrependNodeIRName(ir, b.prefixCfg.ManualNodePrefix)
	}
	if b.prefixCfg.PrependTagName {
		if tag := firstTag(mn); tag != "" {
			ir = core.PrependNodeIRName(ir, tag)
		}
	}
	return ir, true
}

func (b *subscriptionPipelineBuilder) processSubNodes(sub map[string]any, ownerPID string) []*core.NodeIR {
	subID := trimmedStr(sub, "id")
	res, ok := b.fetchBySubID[subID]
	if !ok || !res.Success {
		return nil
	}
	if res.FromCache {
		b.servedCache = true
	}
	if res.StaleRevalidating {
		b.servedStale = true
	}
	subNodes := make([]*core.NodeIR, 0, len(res.NodeIRs))
	for _, ir := range res.NodeIRs {
		if ir != nil {
			subNodes = append(subNodes, core.CloneNodeIR(ir))
		}
	}

	// 1. Disabled nodes filter (SourceURL, Name, or extracted match names)
	if disabledSet := toStringSet(sub["disabledNodes"]); len(disabledSet) > 0 {
		kept := make([]*core.NodeIR, 0, len(subNodes))
		for _, ir := range subNodes {
			if isSubNodeDisabled(ir, disabledSet) {
				continue
			}
			kept = append(kept, ir)
		}
		subNodes = kept
	}

	ov := b.subOverridesByKey[ownerPID+"::"+subID]
	subName := trimmedStr(sub, "name")
	if subName == "" {
		subName = res.DetectedName
	}

	// 2. Operators before per-sub exclude/include
	opsRaw := sub["operators"]
	if hasNonEmptyOperators(ov.Operators) {
		opsRaw = ov.Operators
	}
	if !b.skipTransform {
		subNodes = applyOperatorsIR(subNodes, opsRaw, b.svc.newOperatorContext(b.ctx, subName))
	}

	// 3. Per-sub exclude / include (respecting profile item overrides)
	excl := trimmedStr(sub, "exclude")
	if ov.Exclude != "" {
		excl = ov.Exclude
	}
	if excl != "" {
		subNodes = core.ApplyFilterRulesIR(subNodes, excl)
	}
	incl := trimmedStr(sub, "include")
	if ov.Include != "" {
		incl = ov.Include
	}
	if incl != "" {
		rs := core.BuildRuleSet(strings.Split(incl, "\n"), false)
		subNodes = core.FilterNodesIR(subNodes, rs, true)
	}

	if b.prefixCfg.EnableSubscriptions && subName != "" {
		for i, ir := range subNodes {
			subNodes[i] = core.PrependNodeIRName(ir, subName)
		}
	}
	if b.prefixCfg.PrependTagName {
		if tag := firstTag(sub); tag != "" {
			for i, ir := range subNodes {
				subNodes[i] = core.PrependNodeIRName(ir, tag)
			}
		}
	}

	if len(res.UserInfo) > 0 {
		if !toBoolFlag(sub["excludeTraffic"]) {
			b.hasAggInfo = true
			b.aggInfo["upload"] += res.UserInfo["upload"]
			b.aggInfo["download"] += res.UserInfo["download"]
			b.aggInfo["total"] += res.UserInfo["total"]
		}
		if exp := res.UserInfo["expire"]; exp > 0 {
			b.hasAggInfo = true
			if b.aggInfo["expire"] == 0 {
				b.aggInfo["expire"] = exp
			} else if b.mergeStrategy == "min" {
				if exp < b.aggInfo["expire"] {
					b.aggInfo["expire"] = exp
				}
			} else if exp > b.aggInfo["expire"] {
				b.aggInfo["expire"] = exp
			}
		}
	}
	return subNodes
}

func (b *subscriptionPipelineBuilder) assembleGlobalNodes() []*core.NodeIR {
	var combinedIRs []*core.NodeIR
	for _, item := range b.allResources {
		if !recordEnabledDefaultTrue(item) {
			continue
		}
		if repo.IsManualNodeRecord(item) {
			if ir, ok := b.buildManualNodeIR(item); ok {
				combinedIRs = append(combinedIRs, ir)
			}
		} else if repo.IsSubscriptionRecord(item) && isClashProxyProviderSub(item) {
			b.clashProvider = append(b.clashProvider, buildClashProxyProviderSpec(item, b.prefixCfg))
		}
	}
	for _, sub := range b.remoteSubs {
		combinedIRs = append(combinedIRs, b.processSubNodes(sub, "")...)
	}
	return combinedIRs
}

func (b *subscriptionPipelineBuilder) assemblePlanNodes(rootPlan map[string]any) []*core.NodeIR {
	visitedWalk := make(map[string]struct{})
	emittedSub := make(map[string]struct{})
	emittedNode := make(map[string]struct{})

	var assembleProfile func(p map[string]any, depth int, isChild bool) []*core.NodeIR
	assembleProfile = func(p map[string]any, depth int, isChild bool) []*core.NodeIR {
		if p == nil || depth > 3 {
			return nil
		}
		pid := trimmedStr(p, "id")
		if pid != "" {
			if _, seen := visitedWalk[pid]; seen {
				return nil
			}
			visitedWalk[pid] = struct{}{}
		}
		var scopeNodes []*core.NodeIR

		// Source 1: Mode 2 self-hosted users selected directly on the plan (finished node sources).
		shUserIDs := dedupStringSlice(toStringSlice(p["selfHostedUsers"]), true)
		if len(shUserIDs) > 0 && b.svc.deps.master != nil {
			for _, uid := range shUserIDs {
				b.sawSelfHostedUsers++
				shRes, shErr := b.svc.deps.master.ResolveAgentUserNodes(b.ctx, uid)
				if shErr != nil || !shRes.UserFound {
					b.inactiveSelfHostedUsers++
					continue
				}
				if shRes.Total > 0 || shRes.ExpiryTimeMs > 0 {
					b.mergeSelfHostedUserInfo(shRes)
				} else {
					b.unlimitedSelfHosted = append(b.unlimitedSelfHosted, shRes)
				}
				if !shRes.Active {
					b.inactiveSelfHostedUsers++
					continue
				}
				firstUserTag := ""
				if len(shRes.Tags) > 0 {
					firstUserTag = strings.TrimSpace(shRes.Tags[0])
				}
				for _, shNode := range shRes.Nodes {
					if _, dup := emittedNode[shNode.Key]; dup {
						continue
					}
					emittedNode[shNode.Key] = struct{}{}
					rawURL := strings.TrimSpace(shNode.URL)
					if rawURL == "" {
						continue
					}
					if b.plusAsSpace {
						rawURL = applyPlusAsSpaceToManualURL(rawURL)
					}
					if shNode.Name != "" {
						rawURL = core.SetNodeName(rawURL, shNode.Name)
					}
					ir := core.ParseURLToNodeIR(rawURL, core.ParseNodeIROptions{ExtractMetadata: true, Validate: core.BoolPtr(false)})
					if ir == nil {
						continue
					}
					if shNode.Name != "" {
						ir = core.SetNodeIRName(ir, shNode.Name)
					}
					ir.SourceURL = rawURL
					if b.prefixCfg.PrependTagName && firstUserTag != "" {
						ir = core.PrependNodeIRName(ir, firstUserTag)
					}
					scopeNodes = append(scopeNodes, ir)
				}
			}
		}

		addManualNode := func(nid string) {
			if nid == "" {
				return
			}
			if _, dup := emittedNode[nid]; dup {
				return
			}
			node := b.resourceMap[nid]
			if node == nil || !recordEnabledDefaultTrue(node) {
				return
			}
			emittedNode[nid] = struct{}{}
			if ir, ok := b.buildManualNodeIR(node); ok {
				scopeNodes = append(scopeNodes, ir)
			}
		}
		if refs, ok := p["manualNodes"].([]any); ok {
			for _, ref := range refs {
				addManualNode(strings.TrimSpace(fmt.Sprint(ref)))
			}
		} else if refs, ok := p["manualNodes"].([]string); ok {
			for _, ref := range refs {
				addManualNode(strings.TrimSpace(ref))
			}
		}

		addSub := func(subID string) {
			if subID == "" {
				return
			}
			if _, dup := emittedSub[subID]; dup {
				return
			}
			sub := b.resourceMap[subID]
			if sub == nil || !recordEnabledDefaultTrue(sub) {
				return
			}
			emittedSub[subID] = struct{}{}
			if isClashProxyProviderSub(sub) {
				b.clashProvider = append(b.clashProvider, buildClashProxyProviderSpec(sub, b.prefixCfg))
			} else {
				scopeNodes = append(scopeNodes, b.processSubNodes(sub, pid)...)
			}
		}
		if refs, ok := p["subscriptions"].([]any); ok {
			for _, ref := range refs {
				subID := ""
				switch v := ref.(type) {
				case string:
					subID = strings.TrimSpace(v)
				case map[string]any:
					subID = trimmedStr(v, "id")
				}
				addSub(subID)
			}
		} else if refs, ok := p["subscriptions"].([]string); ok {
			for _, ref := range refs {
				addSub(strings.TrimSpace(ref))
			}
		}

		if depth < 3 {
			if subProfs, ok := p["subProfiles"].([]any); ok {
				for _, spRef := range subProfs {
					spID := strings.TrimSpace(fmt.Sprint(spRef))
					if spID == "" {
						continue
					}
					child := b.profMap[spID]
					if child == nil || !recordEnabledDefaultTrue(child) {
						continue
					}
					scopeNodes = append(scopeNodes, assembleProfile(child, depth+1, true)...)
				}
			}
		}

		if isChild && len(scopeNodes) > 0 {
			scopeNodes = core.DedupNodeIRs(scopeNodes)
			if !b.skipTransform {
				scopeNodes = applyOperatorsIR(scopeNodes, p["operators"], b.svc.newOperatorContext(b.ctx, ""))
			}
			if excl := trimmedStr(p, "exclude"); excl != "" {
				scopeNodes = core.ApplyFilterRulesIR(scopeNodes, excl)
			}
			if incl := trimmedStr(p, "include"); incl != "" {
				rs := core.BuildRuleSet(strings.Split(incl, "\n"), false)
				scopeNodes = core.FilterNodesIR(scopeNodes, rs, true)
			}
		}
		return scopeNodes
	}

	return assembleProfile(rootPlan, 0, false)
}

func (b *subscriptionPipelineBuilder) finalizeNodes(combinedIRs []*core.NodeIR) builtSubscriptionPipeline {
	combinedIRs = core.DedupNodeIRs(combinedIRs)

	// Plan-level / global operators + ?rename=
	if !b.skipTransform {
		var opsRaw any
		if b.profile != nil {
			opsRaw = b.profile["operators"]
		}
		if !hasNonEmptyOperators(opsRaw) {
			opsRaw = b.settingsMain["defaultOperators"]
		}
		combinedIRs = applyOperatorsIR(combinedIRs, opsRaw, b.svc.newOperatorContext(b.ctx, trimmedStr(b.profile, "name")))
		if renameOp := parseRenameQueryToOperator(b.searchParams["rename"]); renameOp != nil {
			combinedIRs = core.RunOperatorChainIR(combinedIRs, []core.OperatorRule{*renameOp}, &core.OperatorContext{})
		}
	}

	// Plan exclude / include rules, then global & query param overrides
	if b.profile != nil {
		combinedIRs = applyIncludeExcludeIR(combinedIRs, trimmedStr(b.profile, "exclude"), trimmedStr(b.profile, "include"))
	}
	combinedIRs = applyIncludeExcludeIR(combinedIRs, trimmedStr(b.settingsMain, "exclude"), trimmedStr(b.settingsMain, "include"))

	// Query param include / exclude overrides
	combinedIRs = applyIncludeExcludeIR(combinedIRs, strings.TrimSpace(b.searchParams["exclude"]), strings.TrimSpace(b.searchParams["include"]))

	realCount := 0
	for _, ir := range combinedIRs {
		if subscription.IsRealProxyNodeIR(ir) {
			realCount++
		}
	}

	// For unlimited/non-expiring self-hosted users when no capped source contributed UserInfo,
	// emit their accumulated traffic counters cleanly.
	if !b.hasAggInfo && len(b.unlimitedSelfHosted) > 0 {
		for _, shRes := range b.unlimitedSelfHosted {
			b.mergeSelfHostedUserInfo(shRes)
		}
	}

	var finalInfo map[string]int64
	if b.hasAggInfo {
		finalInfo = b.aggInfo
	}
	if b.subUser != nil && !b.subUser.HideTrafficInfo {
		var effExpSec int64
		if b.subUser.ExpiresAt != nil && *b.subUser.ExpiresAt > 0 {
			effExpSec = *b.subUser.ExpiresAt / 1000
		} else if b.subUser.ExpireMode == "after_first_use" && b.subUser.FirstUsedAt == nil && b.subUser.ExpireDurationSec > 0 {
			effExpSec = (time.Now().UnixMilli() + b.subUser.ExpireDurationSec*1000) / 1000
		}
		if effExpSec > 0 {
			if finalInfo == nil {
				finalInfo = make(map[string]int64)
			}
			if curExp := finalInfo["expire"]; curExp <= 0 || effExpSec < curExp {
				finalInfo["expire"] = effExpSec
			}
		}
	}

	// Pure self-hosted plan whose referenced self-hosted users are all disabled/expired/exhausted -> emit expired notice.
	if len(combinedIRs) == 0 && len(b.clashProvider) == 0 && len(b.remoteSubs) == 0 &&
		b.sawSelfHostedUsers > 0 && b.inactiveSelfHostedUsers == b.sawSelfHostedUsers {
		return builtSubscriptionPipeline{
			IsExpired:          true,
			Nodes:              []string{expiredProfileNodeURL},
			NodeIRs:            core.ExtractNodeIRs(expiredProfileNodeURL),
			RealNodeCount:      0,
			AggregatedUserInfo: finalInfo,
			SourceResults:      b.fetchResults,
			ServedCache:        b.servedCache,
			ServedStale:        b.servedStale,
		}
	}

	if toBoolFlag(b.settingsMain["enableTrafficNode"]) && len(finalInfo) > 0 {
		if infoNodes := buildTrafficInfoNodes(finalInfo); len(infoNodes) > 0 {
			infoIRs := make([]*core.NodeIR, 0, len(infoNodes))
			for _, u := range infoNodes {
				if ir := core.ParseURLToNodeIRRaw(u); ir != nil {
					ir.SourceURL = u
					infoIRs = append(infoIRs, ir)
				}
			}
			combinedIRs = append(infoIRs, combinedIRs...)
		}
	}

	return builtSubscriptionPipeline{
		Nodes:               subscription.NodeIRsToURIs(combinedIRs),
		NodeIRs:             combinedIRs,
		ClashProxyProviders: b.clashProvider,
		RealNodeCount:       realCount,
		AggregatedUserInfo:  finalInfo,
		SourceResults:       b.fetchResults,
		ServedCache:         b.servedCache,
		ServedStale:         b.servedStale,
	}
}

func recordEnabledDefaultTrue(item map[string]any) bool {
	if b, ok := item["enabled"].(bool); ok {
		return b
	}
	return true
}

func isSubNodeDisabled(ir *core.NodeIR, disabledSet map[string]struct{}) bool {
	if ir.SourceURL != "" {
		if _, disabled := disabledSet[ir.SourceURL]; disabled {
			return true
		}
	}
	if _, disabled := disabledSet[ir.Name]; disabled {
		return true
	}
	if ir.SourceURL != "" {
		for _, nm := range extractNodeMatchNames(ir.SourceURL) {
			if _, disabled := disabledSet[nm]; disabled {
				return true
			}
		}
	}
	return false
}

func applyIncludeExcludeIR(nodes []*core.NodeIR, excludeStr, includeStr string) []*core.NodeIR {
	if excludeStr != "" {
		nodes = core.ApplyFilterRulesIR(nodes, excludeStr)
	}
	if includeStr != "" {
		rs := core.BuildRuleSet(strings.Split(includeStr, "\n"), false)
		nodes = core.FilterNodesIR(nodes, rs, true)
	}
	return nodes
}

func (rt *Router) collectAndBuildSubscriptionForSubUser(
	ctx context.Context,
	profile map[string]any,
	settingsMain map[string]any,
	searchParams map[string]string,
	forceRefresh bool,
	subUser *repo.SubUser,
) builtSubscriptionPipeline {
	if profile == nil {
		return rt.subSvc.collectAndBuildForPlan(ctx, nil, true, settingsMain, searchParams, forceRefresh, subUser)
	}
	return rt.subSvc.collectAndBuildForPlan(ctx, profile, false, settingsMain, searchParams, forceRefresh, subUser)
}
