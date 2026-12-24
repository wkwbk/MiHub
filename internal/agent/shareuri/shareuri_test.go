package shareuri

import (
	"encoding/base64"
	"encoding/json"
	"net/url"
	"strings"
	"testing"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
)

func TestResolveEndpoint(t *testing.T) {
	host, port, hostPort := ResolveEndpoint("  ", 0, "example.com", 443)
	if host != "example.com" || port != 443 || hostPort != "example.com:443" {
		t.Fatalf("unexpected fallback endpoint: %s %d %s", host, port, hostPort)
	}

	host, port, hostPort = ResolveEndpoint("2001:db8::1", 8443, "example.com", 443)
	if host != "2001:db8::1" || port != 8443 || hostPort != "[2001:db8::1]:8443" {
		t.Fatalf("unexpected override endpoint: %s %d %s", host, port, hostPort)
	}

	host, port, hostPort = ResolveEndpoint("", 0, "", 8080)
	if host != "127.0.0.1" || port != 8080 || hostPort != "127.0.0.1:8080" {
		t.Fatalf("unexpected default host endpoint: %s %d %s", host, port, hostPort)
	}
}

func TestBuildVLESSAndTrojan(t *testing.T) {
	stream := protocol.StreamSettings{
		Network:  "ws",
		Security: "tls",
		WSSettings: &protocol.WSSettings{
			Path: "/ws",
			Host: "cdn.example.com",
		},
		TLSSettings: &protocol.TLSSettings{
			ServerName:    "sni.example.com",
			ALPN:          []string{"h2", "http/1.1"},
			AllowInsecure: true,
		},
	}

	vlessURI := BuildVLESS("11111111-1111-1111-1111-111111111111", "edge.example.com:443", "node A", "none", "xtls-rprx-vision", stream, SecurityQueryOptions{
		DefaultRealityFP: "chrome",
	})
	u, err := url.Parse(vlessURI)
	if err != nil {
		t.Fatalf("parse vless uri: %v", err)
	}
	if u.Scheme != "vless" || u.User.Username() != "11111111-1111-1111-1111-111111111111" || u.Fragment != "node A" {
		t.Fatalf("unexpected vless url parts: %+v", u)
	}
	q := u.Query()
	if q.Get("type") != "ws" || q.Get("security") != "tls" || q.Get("encryption") != "none" || q.Get("flow") != "xtls-rprx-vision" {
		t.Fatalf("unexpected vless query: %v", q)
	}
	if q.Get("path") != "/ws" || q.Get("host") != "cdn.example.com" || q.Get("sni") != "sni.example.com" || q.Get("allowInsecure") != "" {
		t.Fatalf("unexpected vless stream query: %v", q)
	}

	trojanURI := BuildTrojan("pass/123", "edge.example.com:443", "trojan node", stream, SecurityQueryOptions{
		IncludeAllowInsecure: true,
	})
	tu, err := url.Parse(trojanURI)
	if err != nil {
		t.Fatalf("parse trojan uri: %v", err)
	}
	if tu.Scheme != "trojan" || tu.Query().Get("allowInsecure") != "1" {
		t.Fatalf("unexpected trojan uri: %s", trojanURI)
	}

	specialTrojanURI := BuildTrojan("pa@ss:w/ord", "edge.example.com:443", "node B", protocol.StreamSettings{
		Network:  "tcp",
		Security: "none",
		TLSSettings: &protocol.TLSSettings{
			ServerName:    "stale-tls.example.com",
			AllowInsecure: true,
		},
		RealitySettings: &protocol.RealitySettings{
			PublicKey:   "stale-pbk",
			ServerNames: []string{"stale-reality.example.com"},
		},
	}, SecurityQueryOptions{IncludeAllowInsecure: true})
	stu, err := url.Parse(specialTrojanURI)
	if err != nil {
		t.Fatalf("parse special trojan uri: %v", err)
	}
	if stu.User.Username() != "pa@ss:w/ord" || stu.Host != "edge.example.com:443" {
		t.Fatalf("expected Trojan password escaping without breaking host, got user=%q host=%q uri=%s", stu.User.Username(), stu.Host, specialTrojanURI)
	}
	sq := stu.Query()
	if sq.Get("security") != "none" || sq.Get("sni") != "" || sq.Get("pbk") != "" || sq.Get("allowInsecure") != "" {
		t.Fatalf("expected stale security params to stay omitted for security=none, got %v", sq)
	}

	bothSetURI := BuildVLESS("11111111-1111-1111-1111-111111111111", "edge.example.com:443", "tls-wins", "none", "", protocol.StreamSettings{
		Network:  "tcp",
		Security: "tls",
		TLSSettings: &protocol.TLSSettings{
			ServerName:    "real-tls.example.com",
			Fingerprint:   "firefox",
			AllowInsecure: true,
		},
		RealitySettings: &protocol.RealitySettings{
			ServerNames: []string{"should-not-overwrite.example.com"},
			PublicKey:   "should-not-appear",
			Fingerprint: "chrome",
		},
	}, SecurityQueryOptions{IncludeAllowInsecure: true})
	btu, err := url.Parse(bothSetURI)
	if err != nil {
		t.Fatalf("parse mixed security vless uri: %v", err)
	}
	bq := btu.Query()
	if bq.Get("sni") != "real-tls.example.com" || bq.Get("fp") != "firefox" || bq.Get("pbk") != "" || bq.Get("allowInsecure") != "1" {
		t.Fatalf("expected TLS params preserved without Reality overwrite, got %v", bq)
	}
}

func TestBuildVMessAndHysteria2(t *testing.T) {
	stream := protocol.StreamSettings{
		Network:  "grpc",
		Security: "reality",
		GRPCSettings: &protocol.GRPCSettings{
			ServiceName: "grpcSvc",
			MultiMode:   true,
		},
		RealitySettings: &protocol.RealitySettings{
			ServerNames: []string{"www.example.com"},
			PublicKey:   "pub",
			ShortIds:    []string{"abcd"},
		},
	}
	vmessURI := BuildVMess("1.2.3.4", 443, "uuid-1", "vm", stream)
	if !strings.HasPrefix(vmessURI, "vmess://") {
		t.Fatalf("expected vmess prefix, got %s", vmessURI)
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(vmessURI, "vmess://"))
	if err != nil {
		t.Fatalf("decode vmess: %v", err)
	}
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatalf("unmarshal vmess payload: %v", err)
	}
	if payload["net"] != "grpc" || payload["type"] != "multi" || payload["tls"] != "reality" || payload["sni"] != "www.example.com" {
		t.Fatalf("unexpected vmess payload: %v", payload)
	}

	hyURI := BuildHysteria2("pw", "host.example.com", "host.example.com:443", "hy-node", protocol.StreamSettings{
		TLSSettings: &protocol.TLSSettings{AllowInsecure: true},
	}, &protocol.Hysteria2Settings{
		ObfsType:     "salamander",
		ObfsPassword: "obfspw",
		PortHopping:  "20000-30000",
	})
	hu, err := url.Parse(hyURI)
	if err != nil {
		t.Fatalf("parse hy2 uri: %v", err)
	}
	hq := hu.Query()
	if hu.Scheme != "hysteria2" || hq.Get("insecure") != "1" || hq.Get("obfs") != "salamander" || hq.Get("mport") != "20000-30000" {
		t.Fatalf("unexpected hy2 uri: %s", hyURI)
	}
}
