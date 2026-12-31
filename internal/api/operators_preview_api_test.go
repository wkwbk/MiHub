package api_test

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/wkwbk/MiHub/internal/api"
	"github.com/wkwbk/MiHub/internal/netutil"
	"gopkg.in/yaml.v3"
)

func TestOperatorsPreviewAPIAndPrecedenceInExporters(t *testing.T) {
	inst := startBatch2App(t)
	base := inst.BaseURL()

	// Mock DoH server resolving hk.optest.example -> 198.51.100.77
	dohSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("name")))
		qtype := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("type")))
		w.Header().Set("Content-Type", "application/dns-json")
		if name == "hk.optest.example" && (qtype == "A" || qtype == "1") {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Status": 0,
				"Answer": []map[string]any{{"name": name, "type": 1, "TTL": 60, "data": "198.51.100.77"}},
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"Status": 3, "Answer": []any{}})
	}))
	defer dohSrv.Close()

	nodes := strings.Join([]string{
		"trojan://pass1@hk.optest.example:443#HK-Alpha",
		"trojan://pass1b@hk.optest.example:443#HK-Alpha-Dup",
		"trojan://pass2@203.0.113.20:443#Expire-Notice",
		"trojan://pass3@dead.optest.example:443#Dead-Node",
	}, "\n")
	rawBody := base64.StdEncoding.EncodeToString([]byte(nodes))

	subSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(rawBody))
	}))
	defer subSrv.Close()

	inst.Router().ConfigureTestNetwork(api.NetworkTestConfig{
		Outbound:    netutil.OutboundPolicy{AllowPrivate: true},
		DoHEndpoint: dohSrv.URL,
	})

	// Global flags intentionally enabled to verify per-node set-property precedence.
	if code, _ := doAdminJSON(t, base, http.MethodPatch, "/api/settings", map[string]any{
		"profileToken": "sub",
		"enableUdp":    true,
		"enableTfo":    true,
	}); code != http.StatusOK {
		t.Fatalf("patch settings failed: %d", code)
	}

	code, subRes := doAdminJSON(t, base, http.MethodPost, "/api/subscriptions", map[string]any{
		"name": "OpSub",
		"url":  subSrv.URL + "/nodes",
	})
	if code != http.StatusCreated {
		t.Fatalf("create sub failed: %d %+v", code, subRes)
	}
	subID := subRes["data"].(map[string]any)["id"].(string)

	// Persist profile with NO operators yet.
	code, profRes := doAdminJSON(t, base, http.MethodPost, "/api/profiles", map[string]any{
		"name":          "OpProfile",
		"linkId":        "op-profile",
		"enabled":       true,
		"subscriptions": []string{subID},
		"operators":     []any{},
	})
	if code != http.StatusCreated {
		t.Fatalf("create profile failed: %d %+v", code, profRes)
	}
	profileID := profRes["data"].(map[string]any)["id"].(string)

	draftOps := []map[string]any{
		{
			"id":      "f1",
			"type":    "filter",
			"enabled": true,
			"params": map[string]any{
				"exclude": map[string]any{
					"enabled": true,
					"rules":   []map[string]any{{"pattern": "Expire", "flags": "i"}},
				},
			},
		},
		{
			"id":      "d1",
			"type":    "dedup",
			"enabled": true,
			"params": map[string]any{
				"mode":            "serverPort",
				"includeProtocol": true,
			},
		},
		{
			"id":      "r1",
			"type":    "resolve-domain",
			"enabled": true,
			"params": map[string]any{
				"provider":         "auto",
				"ipType":           "IPv4",
				"removeUnresolved": true,
			},
		},
		{
			"id":      "sp1",
			"type":    "set-property",
			"enabled": true,
			"params": map[string]any{
				"udp":           "false",
				"dialerProxy":   "🚀 节点选择",
				"interfaceName": "eth9",
				"ipVersion":     "ipv4-prefer",
			},
		},
		{
			"id":      "rn1",
			"type":    "rename",
			"enabled": true,
			"params": map[string]any{
				"regex": map[string]any{
					"enabled": true,
					"rules":   []map[string]any{{"pattern": "HK-Alpha(-Dup)?$", "replacement": "HK-Resolved", "flags": ""}},
				},
			},
		},
	}

	// 1. Call POST /api/operators/preview with draft operators.
	code, previewRes := doAdminJSON(t, base, http.MethodPost, "/api/operators/preview", map[string]any{
		"profileId": profileID,
		"operators": draftOps,
	})
	if code != http.StatusOK {
		t.Fatalf("preview failed: %d %+v", code, previewRes)
	}
	if previewRes["success"] != true {
		t.Fatalf("expected preview success=true, got %+v", previewRes)
	}
	trace := previewRes["trace"].(map[string]any)
	if int(trace["beforeCount"].(float64)) != 4 || int(trace["afterCount"].(float64)) != 1 {
		t.Fatalf("unexpected trace counts: %+v", trace)
	}
	if int(trace["removedCount"].(float64)) != 3 || int(trace["dedupedCount"].(float64)) != 1 {
		t.Fatalf("unexpected removed/deduped counts: %+v", trace)
	}
	if int(trace["renamedCount"].(float64)) != 1 || int(trace["modifiedCount"].(float64)) != 1 {
		t.Fatalf("unexpected renamed/modified counts: %+v", trace)
	}
	keptList := trace["kept"].([]any)
	if len(keptList) != 1 {
		t.Fatalf("expected 1 kept item, got %d", len(keptList))
	}
	keptItem := keptList[0].(map[string]any)
	if keptItem["finalName"] != "OpSub - HK-Resolved" || keptItem["finalServer"] != "198.51.100.77" {
		t.Fatalf("unexpected kept item: %+v", keptItem)
	}

	// Verify persisted profile was NOT mutated by preview.
	code, getProfRes := doAdminJSON(t, base, http.MethodGet, "/api/data", nil)
	if code != http.StatusOK {
		t.Fatalf("get data failed: %d", code)
	}
	var foundOps int
	for _, p := range getProfRes["profiles"].([]any) {
		pm := p.(map[string]any)
		if pm["id"] == profileID {
			if ops, ok := pm["operators"].([]any); ok {
				foundOps = len(ops)
			}
		}
	}
	if foundOps != 0 {
		t.Fatalf("preview must not mutate persisted profile operators, got %d", foundOps)
	}

	// 2. Save operators to profile and verify exporter precedence in Clash / Sing-Box / Surge.
	if code, res := doAdminJSON(t, base, http.MethodPatch, "/api/profiles/"+profileID, map[string]any{
		"name":          "OpProfile",
		"enabled":       true,
		"subscriptions": []string{subID},
		"operators":     draftOps,
	}); code != http.StatusOK {
		t.Fatalf("update profile failed: %d %+v", code, res)
	}
	if code, uRes := doAdminJSON(t, base, http.MethodPost, "/api/sub-users", map[string]any{
		"name":   "OpUser",
		"kind":   "standard",
		"token":  "op-profile",
		"planId": profileID,
	}); code != http.StatusCreated {
		t.Fatalf("create user failed: %d %+v", code, uRes)
	}

	fetchSub := func(target string) string {
		t.Helper()
		resp, err := http.Get(base + "/sub/op-profile?target=" + target)
		if err != nil {
			t.Fatalf("fetch target %s: %v", target, err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("fetch target %s status=%d body=%s", target, resp.StatusCode, string(body))
		}
		return string(body)
	}

	clashYAML := fetchSub("clash")
	var clashDoc map[string]any
	if err := yaml.Unmarshal([]byte(clashYAML), &clashDoc); err != nil {
		t.Fatalf("clash YAML invalid: %v\n%s", err, clashYAML)
	}
	proxiesRaw, _ := clashDoc["proxies"].([]any)
	if len(proxiesRaw) == 0 {
		t.Fatalf("clash YAML missing proxies:\n%s", clashYAML)
	}
	pm := proxiesRaw[0].(map[string]any)
	if pm["server"] != "198.51.100.77" ||
		pm["sni"] != "hk.optest.example" ||
		pm["udp"] != false ||
		pm["dialer-proxy"] != "🚀 节点选择" ||
		pm["interface-name"] != "eth9" ||
		pm["ip-version"] != "ipv4-prefer" {
		t.Fatalf("unexpected clash proxy fields: %+v\n%s", pm, clashYAML)
	}

	singboxJSON := fetchSub("singbox")
	for _, want := range []string{
		`"server": "198.51.100.77"`,
		`"server_name": "hk.optest.example"`,
		`"detour": "🚀 节点选择"`,
		`"bind_interface": "eth9"`,
		`"domain_strategy": "prefer_ipv4"`,
	} {
		if !strings.Contains(singboxJSON, want) {
			t.Fatalf("sing-box JSON missing %q:\n%s", want, singboxJSON)
		}
	}

	surgeConf := fetchSub("surge")
	for _, want := range []string{
		"198.51.100.77",
		"sni=hk.optest.example",
		"interface=eth9",
	} {
		if !strings.Contains(surgeConf, want) {
			t.Fatalf("surge config missing %q:\n%s", want, surgeConf)
		}
	}
}
