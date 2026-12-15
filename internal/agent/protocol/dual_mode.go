package protocol

import (
	"encoding/json"
	"fmt"
	"strings"
)

const (
	// OwnerUserID is the fixed ID for the built-in system owner identity used by self-use profiles.
	OwnerUserID = "usr_owner"
	// OwnerDefaultEmail is the default display label for the built-in system owner identity.
	OwnerDefaultEmail = "owner@local"

	UserAuthModeProfile = "profile"
	UserAuthModeDirect  = "direct"

	SelfHostedModeAll      = "all"
	SelfHostedModeSelector = "selector"
	SelfHostedModeManual   = "manual"

	TagMatchModeAny = "any"
	TagMatchModeAll = "all"

	HostOverrideModeBoth         = "both"
	HostOverrideModeOverrideOnly = "override_only"
	HostOverrideModeDirectOnly   = "direct_only"
)

// IsSystemOwner reports whether the user represents the built-in system owner identity.
func (u UserSpec) IsSystemOwner() bool {
	return u.IsOwner || strings.EqualFold(strings.TrimSpace(u.ID), OwnerUserID)
}

// EffectiveTelemetryKey returns the immutable telemetry tracking key for a user.
// Falls back to Email (for legacy records) and finally ID.
func (u UserSpec) EffectiveTelemetryKey() string {
	if k := strings.TrimSpace(u.TelemetryKey); k != "" {
		return k
	}
	if e := strings.TrimSpace(u.Email); e != "" {
		return e
	}
	return strings.TrimSpace(u.ID)
}

// EffectiveAuthMode returns "profile" or "direct", defaulting to "direct" for legacy records without explicit mode.
func (u UserSpec) EffectiveAuthMode() string {
	switch strings.ToLower(strings.TrimSpace(u.AuthMode)) {
	case UserAuthModeProfile:
		return UserAuthModeProfile
	case UserAuthModeDirect:
		return UserAuthModeDirect
	default:
		if u.IsSystemOwner() {
			return UserAuthModeProfile
		}
		return UserAuthModeDirect
	}
}

// EffectiveTelemetryKey returns the immutable telemetry tracking key for a materialized inbound client.
func (c ClientSpec) EffectiveTelemetryKey() string {
	if k := strings.TrimSpace(c.TelemetryKey); k != "" {
		return k
	}
	if e := strings.TrimSpace(c.Email); e != "" {
		return e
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
		if t == "" {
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

// EffectiveIncludeClientless returns true by default unless explicitly set to false.
func (s ProfileSelfHostedSource) EffectiveIncludeClientless() bool {
	if s.IncludeClientless == nil {
		return true
	}
	return *s.IncludeClientless
}

// Normalized validates and returns a canonical copy of ProfileSelfHostedSource.
func (s ProfileSelfHostedSource) Normalized() (ProfileSelfHostedSource, error) {
	out := s
	mode := strings.ToLower(strings.TrimSpace(out.Mode))
	switch mode {
	case "", SelfHostedModeAll:
		out.Mode = SelfHostedModeAll
	case SelfHostedModeSelector, SelfHostedModeManual:
		out.Mode = mode
	default:
		return ProfileSelfHostedSource{}, fmt.Errorf("selfHostedSource.mode 仅支持 all、selector 或 manual")
	}

	tagMatch := strings.ToLower(strings.TrimSpace(out.TagMatchMode))
	switch tagMatch {
	case "", TagMatchModeAny:
		out.TagMatchMode = TagMatchModeAny
	case TagMatchModeAll:
		out.TagMatchMode = TagMatchModeAll
	default:
		return ProfileSelfHostedSource{}, fmt.Errorf("selfHostedSource.tagMatchMode 仅支持 any 或 all")
	}

	hostOverrideMode := strings.ToLower(strings.TrimSpace(out.HostOverrideMode))
	switch hostOverrideMode {
	case "", HostOverrideModeBoth:
		out.HostOverrideMode = HostOverrideModeBoth
	case HostOverrideModeOverrideOnly, HostOverrideModeDirectOnly:
		out.HostOverrideMode = hostOverrideMode
	default:
		return ProfileSelfHostedSource{}, fmt.Errorf("selfHostedSource.hostOverrideMode 仅支持 both、override_only 或 direct_only")
	}

	out.WorkerIDs = normalizeTrimmedIDs(out.WorkerIDs)
	out.WorkerGroups = NormalizeTags(out.WorkerGroups)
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
	}
	return out, nil
}

// ParseProfileSelfHostedSource decodes a raw JSON/map representation into a validated ProfileSelfHostedSource.
func ParseProfileSelfHostedSource(raw any) (ProfileSelfHostedSource, bool, error) {
	if raw == nil {
		return ProfileSelfHostedSource{}, false, nil
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return ProfileSelfHostedSource{}, false, fmt.Errorf("selfHostedSource 格式错误")
	}
	var src ProfileSelfHostedSource
	if err := json.Unmarshal(b, &src); err != nil {
		return ProfileSelfHostedSource{}, false, fmt.Errorf("selfHostedSource 必须为有效对象")
	}
	norm, err := src.Normalized()
	if err != nil {
		return ProfileSelfHostedSource{}, false, err
	}
	return norm, true, nil
}

// ToMap converts a ProfileSelfHostedSource into a JSON-compatible map for profile JSON persistence.
func (s ProfileSelfHostedSource) ToMap() map[string]any {
	b, err := json.Marshal(s)
	if err != nil {
		return nil
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		return nil
	}
	return m
}
