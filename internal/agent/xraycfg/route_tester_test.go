package xraycfg

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
)

func TestRenderXrayConfigFullWithBalancersAndObservatory(t *testing.T) {
	inbounds := []protocol.InboundSpec{
		{
			ID:       "ib-1",
			Tag:      "vless-24443",
			Protocol: "vless",
			Port:     24443,
			Enabled:  true,
			StreamSettings: protocol.StreamSettings{
				Network:  "tcp",
				Security: "reality",
				RealitySettings: &protocol.RealitySettings{
					Dest:        "www.microsoft.com:443",
					ServerNames: []string{"www.microsoft.com"},
					PrivateKey:  "priv",
					PublicKey:   "pub",
					ShortIds:    []string{"abcd"},
				},
			},
			Clients: []protocol.ClientSpec{
				{ID: "c1", Email: "alice", UUID: "11111111-1111-4111-8111-111111111111", Enable: true},
			},
		},
	}
	outbounds := []protocol.OutboundSpec{
		{ID: "ob-1", Tag: "direct", Protocol: "freedom", IsDefault: true},
		{ID: "ob-2", Tag: "blocked", Protocol: "blackhole"},
		{ID: "ob-3", Tag: "hk-1", Protocol: "socks"},
		{ID: "ob-4", Tag: "hk-2", Protocol: "socks"},
	}
	balancers := []protocol.BalancerSpec{
		{
			ID:          "bal-1",
			Tag:         "hk-pool",
			Selector:    []string{"hk-"},
			Strategy:    "leastPing",
			FallbackTag: "direct",
			Enabled:     true,
		},
	}
	rules := []protocol.RoutingRuleSpec{
		{
			ID:          "r1",
			Remark:      "openai via balancer",
			Enabled:     true,
			Type:        "field",
			Domain:      []string{"geosite:openai"},
			Port:        "443,8443",
			Network:     "tcp",
			BalancerTag: "hk-pool",
		},
	}
	obs := &protocol.ObservatoryConfig{
		Enabled:           true,
		ProbeURL:          "https://www.gstatic.com/generate_204",
		ProbeInterval:     "30s",
		EnableConcurrency: true,
	}

	raw, err := RenderXrayConfigFull(inbounds, outbounds, rules, balancers, obs, 1000)
	if err != nil {
		t.Fatalf("RenderXrayConfigFull failed: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	if _, ok := doc["observatory"]; !ok {
		t.Fatalf("expected observatory in config: %s", raw)
	}
	routing := doc["routing"].(map[string]any)
	bals := routing["balancers"].([]any)
	if len(bals) != 1 || bals[0].(map[string]any)["tag"] != "hk-pool" {
		t.Fatalf("expected hk-pool balancer, got %+v", bals)
	}
	renderedRules := routing["rules"].([]any)
	if len(renderedRules) < 2 {
		t.Fatalf("expected at least 2 rules")
	}
	rule1 := renderedRules[1].(map[string]any)
	if rule1["balancerTag"] != "hk-pool" || rule1["port"] != "443,8443" || rule1["network"] != "tcp" {
		t.Fatalf("unexpected rendered rule: %+v", rule1)
	}

	// Verify leastLoad emits burstObservatory instead of observatory
	balancers[0].Strategy = "leastLoad"
	rawBurst, err := RenderXrayConfigFull(inbounds, outbounds, rules, balancers, obs, 1000)
	if err != nil {
		t.Fatalf("RenderXrayConfigFull leastLoad failed: %v", err)
	}
	var burstDoc map[string]any
	_ = json.Unmarshal([]byte(rawBurst), &burstDoc)
	if _, ok := burstDoc["burstObservatory"]; !ok {
		t.Fatalf("expected burstObservatory for leastLoad")
	}
}

func TestBuildClientShareLinkIncludesTLSFingerprint(t *testing.T) {
	ib := protocol.InboundSpec{
		Tag:      "vless-443",
		Protocol: "vless",
		Port:     443,
		StreamSettings: protocol.StreamSettings{
			Network:  "ws",
			Security: "tls",
			WSSettings: &protocol.WSSettings{
				Path: "/ws",
				Host: "cdn.example.com",
			},
			TLSSettings: &protocol.TLSSettings{
				ServerName:  "cdn.example.com",
				Fingerprint: "safari",
			},
		},
	}
	link := BuildClientShareLink(ib, protocol.ClientSpec{
		UUID:  "11111111-1111-4111-8111-111111111111",
		Email: "test",
	}, "1.2.3.4")
	if !strings.Contains(link, "fp=safari") {
		t.Fatalf("expected fp=safari in TLS share link, got %s", link)
	}
}

func TestEvaluateRouteMatching(t *testing.T) {
	outbounds := []protocol.OutboundSpec{
		{Tag: "direct", Protocol: "freedom", IsDefault: true},
		{Tag: "blocked", Protocol: "blackhole"},
		{Tag: "us-1", Protocol: "socks"},
		{Tag: "us-2", Protocol: "socks"},
	}
	balancers := []protocol.BalancerSpec{
		{
			ID:       "bal-us",
			Tag:      "us-auto",
			Selector: []string{"us-"},
			Strategy: "leastPing",
			Enabled:  true,
		},
	}
	rules := []RouteRuleWithSource{
		{
			Source: "安全规则",
			Rule: protocol.RoutingRuleSpec{
				ID:          "r-priv",
				Remark:      "屏蔽内网",
				Enabled:     true,
				IP:          []string{"geoip:private"},
				OutboundTag: "blocked",
			},
		},
		{
			Source: "AI 分流",
			Rule: protocol.RoutingRuleSpec{
				ID:          "r-ai",
				Remark:      "OpenAI 走美国池",
				Enabled:     true,
				Domain:      []string{"geosite:openai", "full:custom.ai"},
				Port:        "443,8000-8500",
				Network:     "tcp",
				BalancerTag: "us-auto",
			},
		},
		{
			Source: "规则匹配",
			Rule: protocol.RoutingRuleSpec{
				ID:          "r-re",
				Remark:      "正则匹配",
				Enabled:     true,
				Domain:      []string{"regexp:^cdn-[0-9]+\\.example\\.org$"},
				InboundTag:  []string{"vless-443"},
				OutboundTag: "us-1",
			},
		},
	}

	// 1. Private IP -> blocked (including CGNAT and IPv6 loopback)
	for _, privIP := range []string{"192.168.10.5", "100.64.0.1", "::1"} {
		res1 := EvaluateRoute(protocol.RouteTestRequest{WorkerID: "w1", IP: privIP}, rules, outbounds, balancers)
		if !res1.Matched || res1.FinalOutboundTag != "blocked" || res1.ActionType != "outbound" {
			t.Fatalf("expected private IP %s to hit blocked, got %+v", privIP, res1)
		}
	}

	// 2. OpenAI domain + port 443 + tcp -> balancer us-auto with candidates [us-1, us-2]
	res2 := EvaluateRoute(protocol.RouteTestRequest{
		WorkerID: "w1",
		Domain:   "api.openai.com",
		Port:     443,
		Network:  "tcp",
	}, rules, outbounds, balancers)
	if !res2.Matched || res2.ActionType != "balancer" || res2.FinalBalancerTag != "us-auto" || len(res2.BalancerCandidates) != 2 {
		t.Fatalf("expected OpenAI to match balancer us-auto, got %+v", res2)
	}

	// 3. Regexp + inboundTag
	res3 := EvaluateRoute(protocol.RouteTestRequest{
		WorkerID:   "w1",
		Domain:     "cdn-12.example.org",
		InboundTag: "vless-443",
	}, rules, outbounds, balancers)
	if !res3.Matched || res3.FinalOutboundTag != "us-1" {
		t.Fatalf("expected regexp rule to hit us-1, got %+v", res3)
	}

	// 4. Unmatched -> default outbound
	res4 := EvaluateRoute(protocol.RouteTestRequest{
		WorkerID: "w1",
		Domain:   "unmatched.example.net",
		IP:       "1.1.1.1",
	}, rules, outbounds, balancers)
	if res4.Matched || res4.ActionType != "default" || res4.FinalOutboundTag != "direct" {
		t.Fatalf("expected unmatched route to fall back to default direct, got %+v", res4)
	}
}
