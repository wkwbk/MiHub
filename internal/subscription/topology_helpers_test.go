package subscription

import (
	"testing"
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

func TestCompileSafeTemplateRegex(t *testing.T) {
	if re := compileSafeTemplateRegex(`^(a+)+$`, "i"); re != nil {
		t.Fatalf("expected nested quantifier regex to be rejected")
	}

	re := compileSafeTemplateRegex(`(港|HK|Hong Kong|HKG)`, "i")
	if re == nil {
		t.Fatalf("expected safe regex to compile")
	}
	if matched, err := re.MatchString("🇭🇰 HK-01"); err != nil || !matched {
		t.Fatalf("expected regex to match HK-01, matched=%v err=%v", matched, err)
	}
	if matched, err := re.MatchString("🇺🇸 US-01"); err != nil || matched {
		t.Fatalf("expected regex not to match US-01, matched=%v err=%v", matched, err)
	}
}
