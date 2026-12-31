package protocol

import (
	"encoding/json"
	"fmt"
	"strings"
)

const (
	ScopeModeAll      = "all"
	ScopeModeSelector = "selector"
	ScopeModeManual   = "manual"

	TagMatchModeAny = "any"
	TagMatchModeAll = "all"

	HostOverrideModeBoth         = "both"
	HostOverrideModeOverrideOnly = "override_only"
	HostOverrideModeDirectOnly   = "direct_only"
)

// InboundScope defines declarative self-hosted worker/inbound authorization & rendering rules owned by an Agent User.
type InboundScope struct {
	Enabled            bool     `json:"enabled"`
	Mode               string   `json:"mode,omitempty"` // "all" | "selector" (default) | "manual"
	WorkerIDs          []string `json:"workerIds,omitempty"`
	Regions            []string `json:"regions,omitempty"`
	WorkerTags         []string `json:"workerTags,omitempty"`
	TagMatchMode       string   `json:"tagMatchMode,omitempty"` // "any" (default) | "all"
	Protocols          []string `json:"protocols,omitempty"`
	Cores              []string `json:"cores,omitempty"`
	InboundTags        []string `json:"inboundTags,omitempty"`
	InboundIDs         []string `json:"inboundIds,omitempty"`
	ExcludeInboundIDs  []string `json:"excludeInboundIds,omitempty"`
	SkipOfflineWorkers bool     `json:"skipOfflineWorkers,omitempty"`
	HostOverrideMode   string   `json:"hostOverrideMode,omitempty"` // "both" (default) | "override_only" | "direct_only"
	IncludeClientless  *bool    `json:"includeClientless,omitempty"`
	NameTemplate       string   `json:"nameTemplate,omitempty"`
}

// DefaultInboundScope returns a safe, disabled-by-default InboundScope (never implicitly authorizes inbounds).
func DefaultInboundScope() InboundScope {
	defaultTrue := true
	return InboundScope{
		Enabled:           false,
		Mode:              ScopeModeSelector,
		TagMatchMode:      TagMatchModeAny,
		HostOverrideMode:  HostOverrideModeBoth,
		IncludeClientless: &defaultTrue,
	}
}

// EffectiveTelemetryKey returns the immutable telemetry tracking key for a user, defaulting to ID.
func (u UserSpec) EffectiveTelemetryKey() string {
	if k := strings.TrimSpace(u.TelemetryKey); k != "" {
		return k
	}
	return strings.TrimSpace(u.ID)
}

// EffectiveTelemetryKey returns the immutable telemetry tracking key for a materialized inbound client, defaulting to ID.
func (c ClientSpec) EffectiveTelemetryKey() string {
	if k := strings.TrimSpace(c.TelemetryKey); k != "" {
		return k
	}
	return strings.TrimSpace(c.ID)
}

// NormalizeTags trims, deduplicates (preserving first occurrence case), and drops empty tags.
func NormalizeTags(raw []string) []string {
	if len(raw) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		t := strings.TrimSpace(item)
		if t == "" || strings.EqualFold(t, "__untagged__") {
			continue
		}
		key := strings.ToLower(t)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, t)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func normalizeLowerTokens(raw []string) []string {
	if len(raw) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		t := strings.ToLower(strings.TrimSpace(item))
		if t == "" {
			continue
		}
		if _, dup := seen[t]; dup {
			continue
		}
		seen[t] = struct{}{}
		out = append(out, t)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func normalizeTrimmedIDs(raw []string) []string {
	if len(raw) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		t := strings.TrimSpace(item)
		if t == "" || strings.EqualFold(t, "__untagged__") {
			continue
		}
		if _, dup := seen[t]; dup {
			continue
		}
		seen[t] = struct{}{}
		out = append(out, t)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// EffectiveIncludeClientless returns true by default unless explicitly set to false.
func (s InboundScope) EffectiveIncludeClientless() bool {
	if s.IncludeClientless == nil {
		return true
	}
	return *s.IncludeClientless
}

// Normalized validates and returns a canonical copy of InboundScope.
func (s InboundScope) Normalized() (InboundScope, error) {
	out := s
	mode := strings.ToLower(strings.TrimSpace(out.Mode))
	switch mode {
	case "", ScopeModeSelector:
		out.Mode = ScopeModeSelector
	case ScopeModeAll, ScopeModeManual:
		out.Mode = mode
	default:
		return InboundScope{}, fmt.Errorf("scope.mode 仅支持 all、selector 或 manual")
	}

	tagMatch := strings.ToLower(strings.TrimSpace(out.TagMatchMode))
	switch tagMatch {
	case "", TagMatchModeAny:
		out.TagMatchMode = TagMatchModeAny
	case TagMatchModeAll:
		out.TagMatchMode = TagMatchModeAll
	default:
		return InboundScope{}, fmt.Errorf("scope.tagMatchMode 仅支持 any 或 all")
	}

	hostOverrideMode := strings.ToLower(strings.TrimSpace(out.HostOverrideMode))
	switch hostOverrideMode {
	case "", HostOverrideModeBoth:
		out.HostOverrideMode = HostOverrideModeBoth
	case HostOverrideModeOverrideOnly, HostOverrideModeDirectOnly:
		out.HostOverrideMode = hostOverrideMode
	default:
		return InboundScope{}, fmt.Errorf("scope.hostOverrideMode 仅支持 both、override_only 或 direct_only")
	}

	out.WorkerIDs = normalizeTrimmedIDs(out.WorkerIDs)
	out.Regions = NormalizeTags(out.Regions)
	out.WorkerTags = NormalizeTags(out.WorkerTags)
	out.Protocols = normalizeLowerTokens(out.Protocols)
	out.Cores = normalizeLowerTokens(out.Cores)
	out.InboundTags = NormalizeTags(out.InboundTags)
	out.InboundIDs = normalizeTrimmedIDs(out.InboundIDs)
	out.ExcludeInboundIDs = normalizeTrimmedIDs(out.ExcludeInboundIDs)
	out.NameTemplate = strings.TrimSpace(out.NameTemplate)
	if out.IncludeClientless == nil {
		defaultTrue := true
		out.IncludeClientless = &defaultTrue
	} else {
		v := *out.IncludeClientless
		out.IncludeClientless = &v
	}
	return out, nil
}

// NormalizeInboundScope returns a canonicalized InboundScope, falling back to safe defaults for unrecognized enums.
func NormalizeInboundScope(in InboundScope) InboundScope {
	out := in
	switch strings.ToLower(strings.TrimSpace(out.Mode)) {
	case ScopeModeAll, ScopeModeSelector, ScopeModeManual:
		out.Mode = strings.ToLower(strings.TrimSpace(out.Mode))
	default:
		out.Mode = ScopeModeSelector
	}
	switch strings.ToLower(strings.TrimSpace(out.TagMatchMode)) {
	case TagMatchModeAll:
		out.TagMatchMode = TagMatchModeAll
	default:
		out.TagMatchMode = TagMatchModeAny
	}
	switch strings.ToLower(strings.TrimSpace(out.HostOverrideMode)) {
	case HostOverrideModeOverrideOnly, HostOverrideModeDirectOnly:
		out.HostOverrideMode = strings.ToLower(strings.TrimSpace(out.HostOverrideMode))
	default:
		out.HostOverrideMode = HostOverrideModeBoth
	}
	norm, _ := out.Normalized()
	return norm
}

// ParseInboundScope decodes a raw JSON/map representation into a validated InboundScope.
func ParseInboundScope(raw any) (InboundScope, bool, error) {
	if raw == nil {
		return DefaultInboundScope(), false, nil
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return InboundScope{}, false, fmt.Errorf("scope 格式错误")
	}
	var scope InboundScope
	if err := json.Unmarshal(b, &scope); err != nil {
		return InboundScope{}, false, fmt.Errorf("scope 必须为有效对象")
	}
	norm, err := scope.Normalized()
	if err != nil {
		return InboundScope{}, false, err
	}
	return norm, true, nil
}
