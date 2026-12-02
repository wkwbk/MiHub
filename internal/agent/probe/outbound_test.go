package probe

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
)

func TestBuildOutboundProbeURI(t *testing.T) {
	socksURI, err := BuildOutboundProbeURI(protocol.OutboundSpec{
		Tag:      "hk-socks",
		Protocol: "socks",
		Settings: map[string]any{
			"servers": []map[string]any{
				{
					"address": "1.2.3.4",
					"port":    1080,
					"users":   []map[string]any{{"user": "u1", "pass": "p1"}},
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("BuildOutboundProbeURI socks failed: %v", err)
	}
	if !strings.HasPrefix(socksURI, "socks5://u1:p1@1.2.3.4:1080#hk-socks") {
		t.Fatalf("unexpected socks URI: %s", socksURI)
	}

	trojanURI, err := BuildOutboundProbeURI(protocol.OutboundSpec{
		Tag:      "jp-trojan",
		Protocol: "trojan",
		Settings: map[string]any{
			"servers": []map[string]any{
				{"address": "jp.example.com", "port": 443, "password": "secret"},
			},
		},
		StreamSettings: &protocol.StreamSettings{
			Network:  "ws",
			Security: "tls",
			WSSettings: &protocol.WSSettings{
				Path: "/ws",
				Host: "jp.example.com",
			},
			TLSSettings: &protocol.TLSSettings{
				ServerName: "jp.example.com",
			},
		},
	})
	if err != nil {
		t.Fatalf("BuildOutboundProbeURI trojan failed: %v", err)
	}
	if !strings.Contains(trojanURI, "trojan://secret@jp.example.com:443") || !strings.Contains(trojanURI, "sni=jp.example.com") {
		t.Fatalf("unexpected trojan URI: %s", trojanURI)
	}
}

func TestTestOutboundsBlackholeAndFreedom(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	results := TestOutbounds(context.Background(), "", []protocol.OutboundSpec{
		{ID: "ob-blk", Tag: "blocked", Protocol: "blackhole"},
		{ID: "ob-dir", Tag: "direct", Protocol: "freedom"},
		{ID: "ob-wg-bad", Tag: "wg", Protocol: "wireguard", Settings: map[string]any{}},
	}, Options{
		TestURL:             srv.URL,
		Timeout:             2 * time.Second,
		AllowPrivateForTest: true,
	})

	if len(results) != 3 {
		t.Fatalf("expected 3 results, got %d", len(results))
	}
	if !results[0].OK || results[0].ProbeMode != "skipped" {
		t.Fatalf("expected blackhole skipped OK, got %+v", results[0])
	}
	if !results[1].OK || results[1].ProbeMode != "direct" {
		t.Fatalf("expected freedom direct OK, got %+v", results[1])
	}
	if results[2].OK || results[2].Error == "" {
		t.Fatalf("expected incomplete wireguard failure, got %+v", results[2])
	}
}
