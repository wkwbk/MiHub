package api

import "testing"

func TestResolveEffectivePrefixSettings(t *testing.T) {
	tests := []struct {
		name         string
		settingsMain map[string]any
		profile      map[string]any
		want         effectivePrefixSettings
	}{
		{
			name:         "defaults when both nil",
			settingsMain: nil,
			profile:      nil,
			want: effectivePrefixSettings{
				EnableManualNodes:   true,
				EnableSubscriptions: true,
				ManualNodePrefix:    "手动节点",
				PrependTagName:      false,
			},
		},
		{
			name: "profile follow-global nulls inherit global disabled switches, prefix, and prependTagName",
			settingsMain: map[string]any{
				"defaultPrefixSettings": map[string]any{
					"enableManualNodes":   false,
					"enableSubscriptions": false,
					"manualNodePrefix":    "自定义全局",
					"prependTagName":      true,
				},
			},
			profile: map[string]any{
				"prefixSettings": map[string]any{
					"enableManualNodes":   nil,
					"enableSubscriptions": nil,
					"manualNodePrefix":    "",
					"prependTagName":      nil,
				},
			},
			want: effectivePrefixSettings{
				EnableManualNodes:   false,
				EnableSubscriptions: false,
				ManualNodePrefix:    "自定义全局",
				PrependTagName:      true,
			},
		},
		{
			name: "profile explicit overrides take precedence over global",
			settingsMain: map[string]any{
				"defaultPrefixSettings": map[string]any{
					"enableManualNodes":   false,
					"enableSubscriptions": false,
					"manualNodePrefix":    "全局前缀",
					"prependTagName":      true,
				},
			},
			profile: map[string]any{
				"prefixSettings": map[string]any{
					"enableManualNodes":   true,
					"enableSubscriptions": nil,
					"manualNodePrefix":    "专线",
					"prependTagName":      false,
				},
			},
			want: effectivePrefixSettings{
				EnableManualNodes:   true,
				EnableSubscriptions: false,
				ManualNodePrefix:    "专线",
				PrependTagName:      false,
			},
		},
		{
			name: "profile disables manual prefix when global enables it",
			settingsMain: map[string]any{
				"defaultPrefixSettings": map[string]any{
					"enableManualNodes":   true,
					"enableSubscriptions": true,
					"manualNodePrefix":    "手动节点",
					"prependTagName":      false,
				},
			},
			profile: map[string]any{
				"prefixSettings": map[string]any{
					"enableManualNodes": false,
					"prependTagName":    true,
				},
			},
			want: effectivePrefixSettings{
				EnableManualNodes:   false,
				EnableSubscriptions: true,
				ManualNodePrefix:    "手动节点",
				PrependTagName:      true,
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := resolveEffectivePrefixSettings(tc.settingsMain, tc.profile)
			if got != tc.want {
				t.Fatalf("resolveEffectivePrefixSettings() = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestHasNonEmptyOperators(t *testing.T) {
	if hasNonEmptyOperators(nil) {
		t.Fatalf("expected nil to be empty")
	}
	if hasNonEmptyOperators([]any{}) {
		t.Fatalf("expected empty []any to be empty")
	}
	if !hasNonEmptyOperators([]any{map[string]any{"type": "rename"}}) {
		t.Fatalf("expected non-empty []any to be non-empty")
	}
}

func TestFirstTag(t *testing.T) {
	if got := firstTag(nil); got != "" {
		t.Fatalf("expected empty tag for nil item, got %q", got)
	}
	if got := firstTag(map[string]any{"tags": []any{" ", "家宽", "备用"}}); got != "家宽" {
		t.Fatalf("expected first non-empty tag '家宽', got %q", got)
	}
	if got := firstTag(map[string]any{"tags": []string{"高速", "香港"}}); got != "高速" {
		t.Fatalf("expected first tag '高速', got %q", got)
	}
}
