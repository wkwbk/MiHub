package subscription

import (
	"github.com/wkwbk/MiSub-Go/internal/core"
)

// SmartPreset mirrors @misub/core SmartPreset ("minimal" | "balanced" | "full").
type SmartPreset = string

// MultiSocksListen mirrors "127.0.0.1" | "0.0.0.0".
type MultiSocksListen = string

// MultiSocksConfig holds Multi-Socks outbound listener settings.
type MultiSocksConfig struct {
	Enabled         bool             `json:"enabled,omitempty"`
	Lite            bool             `json:"lite,omitempty"`
	BasePort        int              `json:"basePort,omitempty"`
	StartPort       int              `json:"startPort,omitempty"`
	MaxPorts        int              `json:"maxPorts,omitempty"`
	Listen          MultiSocksListen `json:"listen,omitempty"`
	Username        string           `json:"username,omitempty"`
	Password        string           `json:"password,omitempty"`
	ExplicitByQuery bool             `json:"explicitByQuery,omitempty"`
}

// MultiSocksBinding pairs a node with a local SOCKS listener port.
type MultiSocksBinding struct {
	Port        int          `json:"port"`
	Listen      string       `json:"listen,omitempty"`
	Protocol    string       `json:"protocol,omitempty"`
	Node        *core.NodeIR `json:"node"`
	Proxy       string       `json:"proxy"`
	ProxyName   string       `json:"proxyName,omitempty"`
	Region      string       `json:"region,omitempty"`
	CountryCode string       `json:"countryCode,omitempty"`
	Username    string       `json:"username,omitempty"`
	Password    string       `json:"password,omitempty"`
}

// CustomVisualRule is a user-defined routing rule entry matching @misub/core CustomVisualRule.
type CustomVisualRule struct {
	Name          string   `json:"name"`
	Action        string   `json:"action"` // "proxy" | "direct" | "reject"
	DomainSuffix  []string `json:"domainSuffix,omitempty"`
	DomainKeyword []string `json:"domainKeyword,omitempty"`
	IpCidr        []string `json:"ipCidr,omitempty"`
	SrcIpCidr     []string `json:"srcIpCidr,omitempty"`
	RuleSet       []string `json:"ruleSet,omitempty"`
}

// CustomVisualRulesConfig represents custom visual routing rules and preset config.
type CustomVisualRulesConfig struct {
	SelectedRules     []string           `json:"selectedRules,omitempty"`
	CustomRules       []CustomVisualRule `json:"customRules,omitempty"`
	GroupByCountry    *bool              `json:"groupByCountry,omitempty"`
	IncludeAutoSelect *bool              `json:"includeAutoSelect,omitempty"`
}

// NormalizedCustomVisualRules is the resolved non-nil CustomVisualRulesConfig.
type NormalizedCustomVisualRules struct {
	SelectedRules     []string
	CustomRules       []CustomVisualRule
	GroupByCountry    bool
	IncludeAutoSelect bool
}

// VisualRuleCategory describes one builtin visual rule category.
type VisualRuleCategory struct {
	ID            string
	Emoji         string
	LabelZh       string
	LabelEn       string
	GroupName     string
	DefaultAction string // "proxy" | "direct" | "reject"
	Geosite       []string
	Geoip         []string
	Domains       []string
	IpCidrs       []string
	ClashProvider string
	SurgeList     string
}

// ClashBaseConfigOverride holds base config overrides for Clash/Mihomo.
type ClashBaseConfigOverride struct {
	AllowLan           *bool          `json:"allowLan,omitempty"`
	Ipv6               *bool          `json:"ipv6,omitempty"`
	Mode               string         `json:"mode,omitempty"`
	LogLevel           string         `json:"logLevel,omitempty"`
	MixedPort          int            `json:"mixedPort,omitempty"`
	FindProcessMode    string         `json:"findProcessMode,omitempty"`
	ExternalController string         `json:"externalController,omitempty"`
	EnableSniffer      *bool          `json:"enableSniffer,omitempty"`
	Extra              map[string]any `json:"-"`
}

// SingboxBaseConfigOverride holds base config overrides for Sing-Box.
type SingboxBaseConfigOverride struct {
	LogLevel    string `json:"logLevel,omitempty"`
	Ipv6        *bool  `json:"ipv6,omitempty"`
	DefaultMode string `json:"defaultMode,omitempty"`
	StrictRoute *bool  `json:"strictRoute,omitempty"`
}

// SurgeBaseConfigOverride holds base config overrides for Surge.
type SurgeBaseConfigOverride struct {
	Ipv6            *bool  `json:"ipv6,omitempty"`
	LogLevel        string `json:"logLevel,omitempty"`
	SkipProxy       string `json:"skipProxy,omitempty"`
	DnsServer       string `json:"dnsServer,omitempty"`
	InternetTestUrl string `json:"internetTestUrl,omitempty"`
	ProxyTestUrl    string `json:"proxyTestUrl,omitempty"`
}

// BaseConfigOverrides groups per-client base config overrides.
type BaseConfigOverrides struct {
	Clash   any `json:"clash,omitempty"`   // string YAML or *ClashBaseConfigOverride / map[string]any
	Singbox any `json:"singbox,omitempty"` // string JSON or *SingboxBaseConfigOverride / map[string]any
	Surge   any `json:"surge,omitempty"`   // string INI or *SurgeBaseConfigOverride
}

// AdvancedBaseConfig represents advanced client generation overrides.
type AdvancedBaseConfig struct {
	EnableClashApi        bool                 `json:"enableClashApi,omitempty"`
	ExternalController    string               `json:"externalController,omitempty"`
	ExternalUiDownloadUrl string               `json:"externalUiDownloadUrl,omitempty"`
	BaseConfig            *BaseConfigOverrides `json:"baseConfig,omitempty"`
}

// RegionOverrideRule matches proxy names to a custom region display name.
type RegionOverrideRule struct {
	Pattern string `json:"pattern"`
	Region  string `json:"region"`
	Flags   string `json:"flags,omitempty"`
}

// SubscriptionDnsPolicyEntry specifies per-subscription DNS routing policy.
type SubscriptionDnsPolicyEntry struct {
	Mode          string   `json:"mode,omitempty"`
	Servers       []string `json:"servers,omitempty"`
	ProxyGroup    string   `json:"proxyGroup,omitempty"`
	DomainFilters []string `json:"domainFilters,omitempty"`
}

// BuiltinGeneratorOptions unifies all options accepted by builtin generators and renderers.
type BuiltinGeneratorOptions struct {
	InjectSmartGroups       *bool                        `json:"injectSmartGroups,omitempty"`
	SmartPreset             string                       `json:"smartPreset,omitempty"`
	EnableRelay             bool                         `json:"enableRelay,omitempty"`
	CustomVisualRules       *CustomVisualRulesConfig     `json:"customVisualRules,omitempty"`
	AdvancedBaseConfig      *AdvancedBaseConfig        `json:"advancedBaseConfig,omitempty"`
	UserAgent               string                       `json:"userAgent,omitempty"`
	HiddifyCompatible       bool                         `json:"hiddifyCompatible,omitempty"`
	SearchParams            map[string]string            `json:"searchParams,omitempty"`
	IsMeta                  *bool                        `json:"isMeta,omitempty"`
	CustomDnsOverride       string                       `json:"customDnsOverride,omitempty"`
	DnsMode                 string                       `json:"dnsMode,omitempty"`
	SubscriptionDnsPolicies []SubscriptionDnsPolicyEntry `json:"subscriptionDnsPolicies,omitempty"`
	ManagedConfigUrl        string                       `json:"managedConfigUrl,omitempty"`
	Interval                int                          `json:"interval,omitempty"`
	FileName                string                       `json:"fileName,omitempty"`
	IsChinaClient           bool                         `json:"isChinaClient,omitempty"`
	RegionOverrides         []RegionOverrideRule         `json:"regionOverrides,omitempty"`
	PreferredProxyKeys      []string                     `json:"preferredProxyKeys,omitempty"`
	CompactNames            *bool                        `json:"compactNames,omitempty"`
	RuleBundle              []ShadowrocketRuleBundleEntry `json:"ruleBundle,omitempty"`
	MultiSocks              *MultiSocksConfig            `json:"multiSocks,omitempty"`
	PreferMrsRules          *bool                        `json:"preferMrsRules,omitempty"`
	AddFlagEmoji            *bool                        `json:"addFlagEmoji,omitempty"`
	EnableUdp               *bool                        `json:"enableUdp,omitempty"`
	EnableTfo               *bool                        `json:"enableTfo,omitempty"`
	SkipCertVerify          *bool                        `json:"skipCertVerify,omitempty"`
}

// TemplateMeta stores metadata on UnifiedTemplateModel.
type TemplateMeta struct {
	Name              string `json:"name"`
	Source            string `json:"source"`
	Target            string `json:"target"`
	InjectSmartGroups bool   `json:"injectSmartGroups"`
	IsMeta            bool   `json:"isMeta"`
}

// TemplateGroup represents a policy group in a UnifiedTemplateModel.
type TemplateGroup struct {
	Name    string         `json:"name"`
	Type    string         `json:"type"`
	Members []string       `json:"members"`
	Filters []string       `json:"filters,omitempty"`
	Options map[string]any `json:"options,omitempty"`
	Hidden  bool           `json:"hidden,omitempty"`
}

// TemplateRule represents a structured or string rule inside UnifiedTemplateModel.
type TemplateRule struct {
	Raw      string   `json:"raw,omitempty"`
	Type     string   `json:"type,omitempty"`
	Value    string   `json:"value,omitempty"`
	Policy   string   `json:"policy,omitempty"`
	Source   string   `json:"source,omitempty"`
	Extras   []string `json:"extras,omitempty"`
	IsString bool     `json:"-"`
}

// ChainProxyConfig configures custom chain proxy deployment on a template model.
type ChainProxyConfig struct {
	Group  string `json:"group,omitempty"`
	Entry  string `json:"entry,omitempty"`
	Prefix string `json:"prefix,omitempty"`
}

// TemplateSettings holds generation settings on UnifiedTemplateModel.
type TemplateSettings struct {
	ManagedConfigUrl  string               `json:"managedConfigUrl"`
	Interval          int                  `json:"interval"`
	SkipCertVerify    bool                 `json:"skipCertVerify"`
	EnableUdp         bool                 `json:"enableUdp"`
	CustomDnsOverride string               `json:"customDnsOverride"`
	DnsMode           string               `json:"dnsMode"`
	RegionOverrides   []RegionOverrideRule `json:"regionOverrides"`
	IsChinaClient     bool                 `json:"isChinaClient,omitempty"`
}

// TemplateExtras holds extended declarations on UnifiedTemplateModel.
type TemplateExtras struct {
	ChainProxy []ChainProxyConfig `json:"chainProxy,omitempty"`
}

// UnifiedTemplateModel is the client-agnostic intermediate representation of INI/template profiles.
type UnifiedTemplateModel struct {
	Meta     TemplateMeta     `json:"meta"`
	Proxies  []*core.NodeIR   `json:"proxies"`
	Groups   []TemplateGroup  `json:"groups"`
	Rules    []TemplateRule   `json:"rules"`
	Settings TemplateSettings `json:"settings"`
	Extras   TemplateExtras   `json:"extras"`
}

// TemplateSourceDescriptor identifies a template source for RenderOutput.
type TemplateSourceDescriptor struct {
	Kind  string `json:"kind"` // "none", "builtin", "custom", "remote"
	Value string `json:"value"`
}

// RenderOutputOptions holds inputs to ProcessorService-compatible RenderOutput.
type RenderOutputOptions struct {
	TargetFormat     string
	CombinedNodeList string
	SubName          string
	Config           map[string]any
	BuiltinOptions   BuiltinGeneratorOptions
	TemplateSource   TemplateSourceDescriptor
	TemplateText     string // pre-loaded content for custom/remote templates
	TemplateFormat   string // optional format hint ("ini", etc.)
	ManagedConfigUrl string
	UserInfoHeader   string
}

// RenderOutputResult represents rendered subscription output.
type RenderOutputResult struct {
	Content     string            `json:"content"`
	ContentType string            `json:"contentType"`
	Headers     map[string]string `json:"headers"`
	FileName    string            `json:"fileName,omitempty"`
}

// ShadowrocketRuleBundleEntry describes one rule bundle entry injected into Shadowrocket custom templates.
type ShadowrocketRuleBundleEntry struct {
	Text  string `json:"text"`
	Key   string `json:"key,omitempty"`
	Proxy bool   `json:"proxy,omitempty"`
}

// ShadowrocketSourceItem describes a subscription/source item for Shadowrocket manual proxy sorting.
type ShadowrocketSourceItem struct {
	ID       string `json:"id"`
	IsManual bool   `json:"isManual,omitempty"`
}

// RegionPolicyGroup is an abstract policy group before client-specific serialization.
type RegionPolicyGroup struct {
	Name      string         `json:"name"`
	Type      string         `json:"type"`
	Proxies   []string       `json:"proxies"`
	Hidden    *bool          `json:"hidden,omitempty"`
	Url       string         `json:"url,omitempty"`
	Interval  any            `json:"interval,omitempty"`
	Tolerance any            `json:"tolerance,omitempty"`
	Timeout   any            `json:"timeout,omitempty"`
	Lazy      *bool          `json:"lazy,omitempty"`
	Strategy  string         `json:"strategy,omitempty"`
	Filter    string         `json:"filter,omitempty"`
	Options   map[string]any `json:"options,omitempty"`
}
