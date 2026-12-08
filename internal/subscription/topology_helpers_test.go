package subscription

import (
	"testing"

	"github.com/wkwbk/MiHub/internal/core"
)

func TestGroupNodesByRegionWithoutMetadata(t *testing.T) {
	nodes := []RegionGroupNode{
		{Name: "SG-01", Tag: "SG-01"},
		{Name: "AU-Sydney", Tag: "AU-Sydney"},
		{Name: "HK-01", Tag: "HK-01"},
		{Name: "BR-SaoPaulo", Tag: "BR-SaoPaulo"},
		{Name: "NL-Amsterdam", Tag: "NL-Amsterdam"},
		{Name: "ES-Madrid", Tag: "ES-Madrid"},
	}

	buckets := GroupNodeLinesByRegion(nodes, nil)
	got := make([]string, 0, len(buckets))
	for _, b := range buckets {
		got = append(got, b.Name)
	}
	want := []string{
		"🇸🇬 狮城节点",
		"🇦🇺 澳洲节点",
		"🇭🇰 香港节点",
		"🇧🇷 巴西节点",
		"🇳🇱 荷兰节点",
		"🇪🇸 西班牙节点",
	}
	if len(got) != len(want) {
		t.Fatalf("bucket count mismatch: got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("bucket[%d] mismatch: got %q, want %q (all: %v)", i, got[i], want[i], got)
		}
	}
}

func TestCompileSafeTemplateRegexAndFilters(t *testing.T) {
	if re := compileSafeTemplateRegex(`^(a+)+$`, "i"); re != nil {
		t.Fatalf("expected nested quantifier regex to be rejected")
	}

	model := &UnifiedTemplateModel{
		Proxies: []*core.NodeIR{
			{Name: "🇭🇰 HK-01"},
			{Name: "🇺🇸 US-01"},
		},
		Groups: []TemplateGroup{
			{
				Name:    "HKGroup",
				Type:    "select",
				Filters: []string{`(?i)(港|HK|Hong Kong|HKG)`},
			},
			{
				Name:    "RejectedGroup",
				Type:    "select",
				Filters: []string{`^(a+)+$`},
			},
		},
	}
	resolveGroupFilters(model)

	if len(model.Groups[0].Members) != 1 || model.Groups[0].Members[0] != "🇭🇰 HK-01" {
		t.Fatalf("unexpected HKGroup members: %v", model.Groups[0].Members)
	}
	if len(model.Groups[1].Members) != 0 {
		t.Fatalf("expected RejectedGroup to have 0 members, got %v", model.Groups[1].Members)
	}
}
