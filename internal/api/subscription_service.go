package api

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/agent"
	"github.com/wkwbk/MiHub/internal/core"
	"github.com/wkwbk/MiHub/internal/netutil"
	"github.com/wkwbk/MiHub/internal/repo"
	"github.com/wkwbk/MiHub/internal/subscription"
)

type subscriptionServiceDeps struct {
	data           *repo.DataRepo
	cache          *repo.CacheRepo
	settings       *repo.SettingsRepo
	master         *agent.MasterServer
	probe          *probeService
	outboundPolicy func() netutil.OutboundPolicy
}

// subscriptionService encapsulates instance-scoped subscription fetching,
// NodeIR assembly, template resolution, and singleflight render deduplication.
type subscriptionService struct {
	deps         subscriptionServiceDeps
	fetcher      *subscription.Fetcher
	renderFlight netutil.Singleflight[renderedSubEntry]
}

func newSubscriptionService(deps subscriptionServiceDeps) *subscriptionService {
	return &subscriptionService{
		deps:    deps,
		fetcher: subscription.NewFetcher(0),
	}
}

func (s *subscriptionService) Shutdown(ctx context.Context) {
	if s == nil || s.fetcher == nil {
		return
	}
	s.fetcher.DrainBackgroundRefreshes(ctx)
}

func (s *subscriptionService) getOutboundPolicy() netutil.OutboundPolicy {
	if s != nil && s.deps.outboundPolicy != nil {
		return s.deps.outboundPolicy()
	}
	return netutil.OutboundPolicy{}
}

func (s *subscriptionService) newOperatorContext(ctx context.Context, subName string) *core.OperatorContext {
	opCtx := &core.OperatorContext{
		SubName: subName,
	}
	if s != nil && s.deps.probe != nil {
		opCtx.ResolveDomains = func(domains []string, provider string, ipType string) map[string]string {
			return s.deps.probe.ResolveDomainsBatch(ctx, domains, provider, ipType)
		}
	}
	return opCtx
}

func (s *subscriptionService) isRequestMemberInactive(identity subscriptionRequestIdentity) bool {
	if !identity.IsConcreteUser || s == nil || s.deps.master == nil {
		return false
	}
	u, ok := s.deps.master.GetUserSnapshot(identity.UserID)
	if !ok {
		return true
	}
	inactive, _ := isBoundAgentUserInactive(u, time.Now().UnixMilli())
	return inactive
}

func (s *subscriptionService) resolveSubscriptionWithCache(
	ctx context.Context,
	sub map[string]any,
	opts subscription.FetchSubscriptionOptions,
) subscription.FetchSubscriptionResult {
	if s == nil || s.fetcher == nil {
		return subscription.ResolveSubscriptionWithCache(ctx, nil, nil, sub, opts)
	}
	return s.fetcher.ResolveWithCache(ctx, s.deps.cache, s.deps.data, sub, opts)
}

func (s *subscriptionService) collectAndBuildForPlan(
	ctx context.Context,
	plan map[string]any,
	globalAllMode bool,
	settingsMain map[string]any,
	searchParams map[string]string,
	forceRefresh bool,
	identity subscriptionRequestIdentity,
) builtSubscriptionPipeline {
	b := newSubscriptionPipelineBuilder(s, ctx, plan, globalAllMode, settingsMain, searchParams, forceRefresh, identity)
	if res, blocked := b.checkInactiveOrExpired(time.Now().UnixMilli()); blocked {
		return res
	}
	b.loadCatalogAndCollectRemoteSubs()
	b.fetchUpstreamSubs()

	var combinedIRs []*core.NodeIR
	if b.globalAllMode {
		combinedIRs = b.assembleGlobalNodes()
	} else if b.profile != nil && recordEnabledDefaultTrue(b.profile) {
		combinedIRs = b.assemblePlanNodes(b.profile)
	}
	return b.finalizeNodes(combinedIRs)
}

func (s *subscriptionService) resolveTemplateSource(ctx context.Context, plan subscription.TransformPlan, profile, settingsMain map[string]any) (subscription.TemplateSourceDescriptor, string, map[string]string) {
	headers := make(map[string]string)
	if plan.Mode != "template" {
		return subscription.TemplateSourceDescriptor{Kind: "none"}, "", headers
	}
	desc := plan.TemplateSource
	switch desc.Kind {
	case "", "none":
		return subscription.TemplateSourceDescriptor{Kind: "none"}, "", headers
	case "custom":
		if s != nil && s.deps.settings != nil {
			var list []map[string]any
			if found, err := s.deps.settings.GetJSON(ctx, repo.SettingsKeyRuleTemplates, &list); err == nil && found {
				for _, item := range list {
					if trimmedStr(item, "id") == desc.Value || trimmedStr(item, "name") == desc.Value {
						return subscription.TemplateSourceDescriptor{Kind: "custom", Value: desc.Value}, strVal(item, "content"), headers
					}
				}
			}
		}
		headers["X-MiHub-Template-Warning"] = "custom template not found: " + desc.Value
		return subscription.TemplateSourceDescriptor{Kind: "none"}, "", headers
	case "remote":
		policy := s.getOutboundPolicy()
		fetcher := subscription.FetchRemoteTemplateWithCache
		if s != nil && s.fetcher != nil {
			fetcher = s.fetcher.FetchRemoteTemplateWithCache
		}
		res, err := fetcher(ctx, s.deps.cache, desc.Value, policy)
		if err != nil {
			headers["X-MiHub-Template-Warning"] = err.Error()
			return subscription.TemplateSourceDescriptor{Kind: "none"}, "", headers
		}
		if res.CacheStatus != "" {
			headers["X-MiHub-Template-Cache"] = res.CacheStatus
		}
		if res.Warning != "" {
			headers["X-MiHub-Template-Warning"] = res.Warning
		}
		return desc, res.Content, headers
	default:
		return subscription.TemplateSourceDescriptor{Kind: "none"}, "", headers
	}
}

func (s *subscriptionService) buildGeneratorOptions(
	profile map[string]any,
	settingsMain map[string]any,
	targetFormat string,
	ua string,
	searchParams map[string]string,
	subName string,
	plan subscription.TransformPlan,
	multiSocks *subscription.MultiSocksConfig,
	pipeline builtSubscriptionPipeline,
	isChinaClient bool,
	intervalSec int,
) subscription.BuiltinGeneratorOptions {
	enableUdp := plan.Flags.EnableUdp
	skipCert := plan.Flags.SkipCertVerify
	addEmoji := plan.Flags.EnableFlagEmoji
	enableTfo := plan.Flags.EnableTfo

	dnsMode := strings.TrimSpace(searchParams["dns-mode"])
	if dnsMode == "" {
		dnsMode = trimmedStr(settingsMain, "dnsMode")
	}
	if dnsMode == "" {
		dnsMode = "clean"
	}

	isMeta := subscription.IsMetaCore(ua, searchParams) || (multiSocks != nil && multiSocks.Enabled)
	preferMrs := isMeta
	if rawMrs, exists := settingsMain["preferMrsRules"]; exists {
		preferMrs = toBoolFlag(rawMrs)
	}
	if profile != nil {
		if b, ok := profile["preferMrsRules"].(bool); ok {
			preferMrs = b
		}
	}
	injectSmart := plan.Mode != "template"

	return subscription.BuiltinGeneratorOptions{
		InjectSmartGroups:  &injectSmart,
		SmartPreset:        plan.SmartPreset,
		EnableRelay:        plan.EnableRelay,
		CustomVisualRules:  plan.CustomVisualRules,
		AdvancedBaseConfig: plan.AdvancedBaseConfig,
		UserAgent:          ua,
		HiddifyCompatible:  subscription.IsHiddifyAgent(ua),
		SearchParams:       searchParams,
		IsMeta:             &isMeta,
		CustomDnsOverride:  strVal(settingsMain, "customDnsOverride"),
		DnsMode:            dnsMode,
		Interval:           intervalSec,
		FileName:           subName,
		IsChinaClient:      isChinaClient,
		RegionOverrides:    resolveRegionOverrides(profile, settingsMain),
		MultiSocks:         multiSocks,
		PreferMrsRules:     &preferMrs,
		AddFlagEmoji:       &addEmoji,
		EnableUdp:          &enableUdp,
		EnableTfo:          &enableTfo,
		SkipCertVerify:     &skipCert,
		ProxyProviders:     pipeline.ClashProxyProviders,
	}
}

func (s *subscriptionService) renderPreparedOutput(
	r *http.Request,
	profile, settingsMain map[string]any,
	targetFormat string,
	ua string,
	searchParams map[string]string,
	subName string,
	plan subscription.TransformPlan,
	multiSocks *subscription.MultiSocksConfig,
	pipeline builtSubscriptionPipeline,
	intervalSec int,
	managedConfigURL string,
	userInfoHdr string,
) (subscription.RenderOutputResult, map[string]string) {
	isChinaClient := resolveIsChinaClient(r, searchParams)
	tplSrc, tplText, tplHeaders := s.resolveTemplateSource(r.Context(), plan, profile, settingsMain)
	bOpts := s.buildGeneratorOptions(profile, settingsMain, targetFormat, ua, searchParams, subName, plan, multiSocks, pipeline, isChinaClient, intervalSec)

	combinedList := strings.Join(pipeline.Nodes, "\n")

	rendered := subscription.RenderOutput(subscription.RenderOutputOptions{
		TargetFormat:     targetFormat,
		CombinedNodeList: combinedList,
		SubName:          subName,
		Config:           settingsMain,
		BuiltinOptions:   bOpts,
		TemplateSource:   tplSrc,
		TemplateText:     tplText,
		ManagedConfigUrl: managedConfigURL,
		UserInfoHeader:   userInfoHdr,
		NodeIRs:          pipeline.NodeIRs,
	})

	listRequested := plan.List
	if b, ok := parseOptionalBoolStr(searchParams["list"]); ok {
		listRequested = b
	}
	if listRequested && !isRawNodeTarget(targetFormat) {
		if extracted := subscription.ExtractProxySectionFromBuiltin(rendered.Content, targetFormat); extracted != "" {
			rendered.Content = extracted
			rendered.ContentType = "text/plain; charset=utf-8"
		}
	}

	return rendered, tplHeaders
}
