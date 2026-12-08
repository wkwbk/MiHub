package protocol

import (
	"reflect"
	"testing"
)

func TestIsSingboxProtocol(t *testing.T) {
	for _, p := range []string{"hysteria2", "HYSTERIA2", " tuic ", "anytls", "naive", "shadowtls", "snell", "direct", "tailscale"} {
		if !IsSingboxProtocol(p) {
			t.Fatalf("expected IsSingboxProtocol(%q) to be true", p)
		}
	}
	for _, p := range []string{"", "vless", "vmess", "trojan", "shadowsocks", "socks", "hysteria"} {
		if IsSingboxProtocol(p) {
			t.Fatalf("expected IsSingboxProtocol(%q) to be false", p)
		}
	}
}

func TestInboundActive(t *testing.T) {
	now := int64(1000)
	if InboundActive(InboundSpec{Enabled: false}, now) {
		t.Fatalf("disabled inbound must be inactive")
	}
	if InboundActive(InboundSpec{Enabled: true, ExpiryTime: 1000}, now) {
		t.Fatalf("expired inbound (ExpiryTime == now) must be inactive")
	}
	if !InboundActive(InboundSpec{Enabled: true, ExpiryTime: 1001}, now) {
		t.Fatalf("unexpired inbound must be active")
	}
	if InboundActive(InboundSpec{Enabled: true, TotalGB: 100, Up: 60, Down: 40}, now) {
		t.Fatalf("quota-exceeded inbound must be inactive")
	}
	if !InboundActive(InboundSpec{Enabled: true, TotalGB: 100, Up: 50, Down: 49}, now) {
		t.Fatalf("inbound below quota must be active")
	}
}

func TestDeepMergeMap(t *testing.T) {
	dst := map[string]any{
		"a": 1,
		"nested": map[string]any{
			"keep": "yes",
			"over": "old",
		},
	}
	src := map[string]any{
		"b": 2,
		"nested": map[string]any{
			"over": "new",
			"add":  true,
		},
	}
	DeepMergeMap(dst, src)

	if dst["a"] != 1 || dst["b"] != 2 {
		t.Fatalf("top-level merge failed: %+v", dst)
	}
	nested := dst["nested"].(map[string]any)
	if nested["keep"] != "yes" || nested["over"] != "new" || nested["add"] != true {
		t.Fatalf("nested merge failed: %+v", nested)
	}
}

func TestMapGetters(t *testing.T) {
	if MapStr(nil, "k") != "" || MapInt(nil, "k") != 0 || MapStrSlice(nil, "k") != nil || MapIntSlice(nil, "k") != nil || MapSliceFirst(nil, "k") != nil {
		t.Fatalf("expected nil-safe zero returns")
	}

	m := map[string]any{
		"s":       "  hello  ",
		"i":       42,
		"i64":     int64(84),
		"f64":     float64(99),
		"snum":    " 123 ",
		"strs":    []string{"a", "b"},
		"anyStrs": []any{" x ", "", "y"},
		"ints":    []int{1, 2, 3},
		"anyInts": []any{int(1), int64(2), float64(3)},
		"maps":    []map[string]any{{"host": "a.com"}},
		"anyMaps": []any{map[string]any{"host": "b.com"}},
	}

	if got := MapStr(m, "s"); got != "hello" {
		t.Fatalf("MapStr got %q", got)
	}
	if MapInt(m, "i") != 42 || MapInt(m, "i64") != 84 || MapInt(m, "f64") != 99 || MapInt(m, "snum") != 123 {
		t.Fatalf("MapInt mismatch")
	}
	if !reflect.DeepEqual(MapStrSlice(m, "strs"), []string{"a", "b"}) {
		t.Fatalf("MapStrSlice []string mismatch")
	}
	if !reflect.DeepEqual(MapStrSlice(m, "anyStrs"), []string{"x", "y"}) {
		t.Fatalf("MapStrSlice []any mismatch")
	}
	if !reflect.DeepEqual(MapIntSlice(m, "ints"), []int{1, 2, 3}) {
		t.Fatalf("MapIntSlice []int mismatch")
	}
	if !reflect.DeepEqual(MapIntSlice(m, "anyInts"), []int{1, 2, 3}) {
		t.Fatalf("MapIntSlice []any mixed numeric mismatch: %v", MapIntSlice(m, "anyInts"))
	}
	if got := MapSliceFirst(m, "maps"); got["host"] != "a.com" {
		t.Fatalf("MapSliceFirst []map mismatch: %+v", got)
	}
	if got := MapSliceFirst(m, "anyMaps"); got["host"] != "b.com" {
		t.Fatalf("MapSliceFirst []any mismatch: %+v", got)
	}
}
