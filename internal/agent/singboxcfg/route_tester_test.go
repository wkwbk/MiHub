package singboxcfg

import (
	"testing"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/agent/xraycfg"
)

func TestEvaluateRouteSingboxRuleSetsAndSemantics(t *testing.T) {
	outbounds := []protocol.OutboundSpec{
		{Tag: "direct", Protocol: "freedom", IsDefault: true},
		{Tag: "blocked", Protocol: "blackhole"},
		{
			Tag:      "hk-1",
			Protocol: "vless",
			Settings: map[string]any{"vnext": []any{map[string]any{"address": "198.51.100.1", "port": 443, "users": []any{map[string]any{"id": "11111111-1111-1111-1111-111111111111"}}}}},
		},
		{
			Tag:      "hk-2",
			Protocol: "vless",
			Settings: map[string]any{"vnext": []any{map[string]any{"address": "198.51.100.2", "port": 443, "users": []any{map[string]any{"id": "11111111-1111-1111-1111-111111111111"}}}}},
		},
	}
	balancers := []protocol.BalancerSpec{
		{Tag: "hk-pool", Enabled: true, Strategy: "leastPing", Selector: []string{"hk-"}},
	}
	sbInbounds := map[string]bool{"hy2-in": true}

	rules := []xraycfg.RouteRuleWithSource{
		{
			Source: "xray-only",
			Rule: protocol.RoutingRuleSpec{
				ID:          "r-xray-only",
				Remark:      "Xray Only Inbound",
				Enabled:     true,
				InboundTag:  []string{"vless-xray-in"},
				Domain:      []string{"api.openai.com"},
				OutboundTag: "blocked",
			},
		},
		{
			Source: "ai-rule",
			Rule: protocol.RoutingRuleSpec{
				ID:          "r-ai",
				Remark:      "AI RuleSet",
				Enabled:     true,
				Domain:      []string{"geosite:openai"},
				BalancerTag: "hk-pool",
			},
		},
		{
			Source: "regex-rule",
			Rule: protocol.RoutingRuleSpec{
				ID:          "r-regex",
				Remark:      "Ads Regex",
				Enabled:     true,
				Domain:      []string{`regexp:^ads\.`},
				OutboundTag: "blocked",
			},
		},
		{
			Source: "suffix-rule",
			Rule: protocol.RoutingRuleSpec{
				ID:          "r-suffix",
				Remark:      "Plain suffix",
				Enabled:     true,
				Domain:      []string{"foo.com"},
				OutboundTag: "blocked",
			},
		},
	}

	resAI := EvaluateRoute(protocol.RouteTestRequest{
		WorkerID:   "wk-1",
		Domain:     "api.openai.com",
		Port:       443,
		Network:    "tcp",
		InboundTag: "hy2-in",
	}, rules, outbounds, balancers, sbInbounds)
	if resAI.Core != "sing-box" || !resAI.Matched || resAI.ActionType != "balancer" || resAI.FinalBalancerTag != "hk-pool" {
		t.Fatalf("unexpected sing-box AI route result: %+v", resAI)
	}
	if len(resAI.Trace) < 1 || resAI.Trace[0].Matched || resAI.Trace[0].Reason == "" {
		t.Fatalf("expected first Xray-only rule skipped with reason, got %+v", resAI.Trace)
	}

	resRegex := EvaluateRoute(protocol.RouteTestRequest{
		WorkerID: "wk-1",
		Domain:   "ads.tracker.net",
	}, rules, outbounds, balancers, sbInbounds)
	if !resRegex.Matched || resRegex.FinalOutboundTag != "blocked" {
		t.Fatalf("expected domain_regex to block ads.tracker.net, got %+v", resRegex)
	}

	// Plain domain in sing-box compiles to domain_suffix (not arbitrary substring).
	resSub := EvaluateRoute(protocol.RouteTestRequest{
		WorkerID: "wk-1",
		Domain:   "foo.com.evil.org",
	}, rules, outbounds, balancers, sbInbounds)
	if resSub.Matched {
		t.Fatalf("expected plain domain foo.com to behave as domain_suffix in sing-box (not substring), got %+v", resSub)
	}
}
