package subscription

import (
	"strings"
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

func TestSortShadowrocketNodeListWithInvalidPrefixLines(t *testing.T) {
	hkURL := "vless://33333333-3333-3333-3333-333333333333@hk.example.com:443#HK Node"
	raw := strings.Join([]string{
		"not-a-valid-node-uri",
		"vless://11111111-1111-1111-1111-111111111111@127.0.0.1:443#LocalNode",
		"vless://22222222-2222-2222-2222-222222222222@us.example.com:443#US Node",
		hkURL,
	}, "\n")
	preferred := ManualProxyKeys([]ManualProxySourceItem{{URL: hkURL, Name: "HK Node"}})
	sorted := SortShadowrocketNodeList(raw, preferred, true)
	lines := strings.Split(strings.TrimSpace(sorted), "\n")
	if len(lines) != 4 {
		t.Fatalf("expected 4 lines, got %d: %q", len(lines), sorted)
	}
	if !strings.Contains(lines[0], "hk.example.com") {
		t.Fatalf("expected preferred HK node first even with invalid/local prefix lines, got:\n%s", sorted)
	}
	if !strings.Contains(lines[1], "us.example.com") {
		t.Fatalf("expected US node second, got:\n%s", sorted)
	}
	if lines[2] != "not-a-valid-node-uri" || !strings.Contains(lines[3], "#LocalNode") {
		t.Fatalf("expected invalid/local lines preserved intact at tail, got:\n%s", sorted)
	}
}
