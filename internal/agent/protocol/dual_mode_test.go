package protocol

import (
	"slices"
	"testing"
)

func TestEffectiveTelemetryKeyAndOwnerHelpers(t *testing.T) {
	uLegacy := UserSpec{ID: "usr-1", Email: "alice@example.com"}
	if got := uLegacy.EffectiveTelemetryKey(); got != "alice@example.com" {
		t.Fatalf("legacy user telemetry key: got %q, want alice@example.com", got)
	}
	if uLegacy.EffectiveAuthMode() != UserAuthModeDirect {
		t.Fatalf("legacy user default authMode: got %q, want direct", uLegacy.EffectiveAuthMode())
	}

	uNew := UserSpec{ID: "usr-2", TelemetryKey: "usr-2", Email: "renamed@example.com", AuthMode: UserAuthModeProfile}
	if got := uNew.EffectiveTelemetryKey(); got != "usr-2" {
		t.Fatalf("immutable telemetry key: got %q, want usr-2", got)
	}
	if uNew.EffectiveAuthMode() != UserAuthModeProfile {
		t.Fatalf("explicit authMode: got %q, want profile", uNew.EffectiveAuthMode())
	}

	owner := UserSpec{ID: OwnerUserID, Email: OwnerDefaultEmail}
	if !owner.IsSystemOwner() {
		t.Fatalf("expected usr_owner to be recognized as system owner")
	}
	if owner.EffectiveAuthMode() != UserAuthModeProfile {
		t.Fatalf("expected owner default authMode=profile, got %q", owner.EffectiveAuthMode())
	}

	c := ClientSpec{ID: "usr-3", TelemetryKey: "usr-3", Email: "bob@example.com"}
	if got := c.EffectiveTelemetryKey(); got != "usr-3" {
		t.Fatalf("client telemetry key: got %q, want usr-3", got)
	}
}

func TestNormalizeTagsAndProfileSelfHostedSource(t *testing.T) {
	tags := NormalizeTags([]string{" JP ", "jp", "Home", "", "  ", "Home"})
	if !slices.Equal(tags, []string{"JP", "Home"}) {
		t.Fatalf("NormalizeTags unexpected: %+v", tags)
	}

	src := ProfileSelfHostedSource{
		Enabled:      true,
		Mode:         "SELECTOR",
		WorkerTags:   []string{" JP ", "jp", "家宽"},
		TagMatchMode: "all",
		Protocols:    []string{"VLESS", "vless", "Hysteria2"},
	}
	norm, err := src.Normalized()
	if err != nil {
		t.Fatalf("Normalized failed: %v", err)
	}
	if norm.Mode != SelfHostedModeSelector {
		t.Fatalf("mode: got %q, want selector", norm.Mode)
	}
	if norm.TagMatchMode != TagMatchModeAll {
		t.Fatalf("tagMatchMode: got %q, want all", norm.TagMatchMode)
	}
	if norm.HostOverrideMode != HostOverrideModeBoth {
		t.Fatalf("hostOverrideMode default: got %q, want both", norm.HostOverrideMode)
	}
	if !norm.EffectiveIncludeClientless() {
		t.Fatalf("expected default includeClientless=true")
	}
	if !slices.Equal(norm.WorkerTags, []string{"JP", "家宽"}) {
		t.Fatalf("workerTags: got %+v", norm.WorkerTags)
	}
	if !slices.Equal(norm.Protocols, []string{"vless", "hysteria2"}) {
		t.Fatalf("protocols: got %+v", norm.Protocols)
	}

	// Default tagMatchMode should be "any"
	defNorm, err := (ProfileSelfHostedSource{Enabled: true}).Normalized()
	if err != nil {
		t.Fatalf("default Normalized failed: %v", err)
	}
	if defNorm.Mode != SelfHostedModeAll || defNorm.TagMatchMode != TagMatchModeAny {
		t.Fatalf("unexpected defaults: mode=%q tagMatchMode=%q", defNorm.Mode, defNorm.TagMatchMode)
	}

	// Invalid enum values must fail validation.
	if _, err := (ProfileSelfHostedSource{Mode: "bogus"}).Normalized(); err == nil {
		t.Fatalf("expected error for invalid mode")
	}
	if _, err := (ProfileSelfHostedSource{TagMatchMode: "xor"}).Normalized(); err == nil {
		t.Fatalf("expected error for invalid tagMatchMode")
	}
	if _, err := (ProfileSelfHostedSource{HostOverrideMode: "bad"}).Normalized(); err == nil {
		t.Fatalf("expected error for invalid hostOverrideMode")
	}
}
