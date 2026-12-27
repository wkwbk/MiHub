package subscription

import (
	"context"
	"strings"
	"testing"
)

func TestOrderedMapLookupAndMarshalOrder(t *testing.T) {
	om := NewOrderedMap()
	for _, k := range []string{"z", "a", "m", "html", "b"} {
		om.Set(k, k+"<ok>")
	}
	om.Set("a", "updated&safe")
	om.Delete("m")
	om.Set("tail", 42)

	b, err := om.MarshalJSON()
	if err != nil {
		t.Fatalf("MarshalJSON OrderedMap failed: %v", err)
	}
	want := `{"z":"z<ok>","a":"updated&safe","html":"html<ok>","b":"b<ok>","tail":42}`
	if string(b) != want {
		t.Fatalf("OrderedMap JSON mismatch:\n got: %s\nwant: %s", string(b), want)
	}

	pretty, err := MarshalJSONOrdered(om)
	if err != nil {
		t.Fatalf("MarshalJSONOrdered failed: %v", err)
	}
	if !strings.Contains(pretty, `"z": "z<ok>"`) || !strings.Contains(pretty, `"a": "updated&safe"`) {
		t.Fatalf("MarshalJSONOrdered unexpected output:\n%s", pretty)
	}

	cp := om.Clone()
	cp.Set("z", "mutated")
	if v, ok := om.Get("z"); !ok || v != "z<ok>" {
		t.Fatalf("Clone mutated source OrderedMap: got %v, %v", v, ok)
	}
}

func TestFetchSubscriptionLocalPlusAsSpacePreservesSchemeAndKeys(t *testing.T) {
	content := strings.Join([]string{
		"naive+https://user:pass@naive.example.com:443#HK+01",
		"ss://YWVzLTI1Ni1nY206YStiK2M=@ss.example.com:8388#SG+02",
		"wireguard://privKey+Abc=@wg.example.com:51820?publickey=pub+Key%2F1%3D&address=10.0.0.2/32#JP+03",
	}, "\n")

	res := FetchSubscription(context.Background(), map[string]any{
		"id":          "local-plus",
		"name":        "LocalPlus",
		"sourceType":  "local",
		"content":     content,
		"plusAsSpace": true,
	}, FetchSubscriptionOptions{})
	if !res.Success || len(res.NodeIRs) != 3 {
		t.Fatalf("expected 3 parsed nodes, got success=%v count=%d err=%s", res.Success, len(res.NodeIRs), res.Error)
	}

	if res.NodeIRs[0].Name != "HK 01" || !strings.HasPrefix(res.NodeIRs[0].SourceURL, "naive+https://") {
		t.Fatalf("naive+https corrupted by plusAsSpace: name=%q url=%q", res.NodeIRs[0].Name, res.NodeIRs[0].SourceURL)
	}
	if res.NodeIRs[1].Name != "SG 02" || !strings.Contains(res.NodeIRs[1].SourceURL, "YWVzLTI1Ni1nY206YStiK2M=") {
		t.Fatalf("ss base64 userinfo corrupted by plusAsSpace: name=%q url=%q", res.NodeIRs[1].Name, res.NodeIRs[1].SourceURL)
	}
	if res.NodeIRs[2].Name != "JP 03" || res.NodeIRs[2].Auth == nil || !strings.Contains(res.NodeIRs[2].Auth.PrivateKey, "+") {
		t.Fatalf("wireguard key corrupted by plusAsSpace: name=%q auth=%+v", res.NodeIRs[2].Name, res.NodeIRs[2].Auth)
	}
}

func TestBaseConfigOverrideDeterministicOrder(t *testing.T) {
	baseClash := NewOrderedMap(
		OrderedKV{"port", 7890},
		OrderedKV{"profile", NewOrderedMap(OrderedKV{"store-selected", true})},
	)
	yamlOverride := `
mixed-port: 7891
allow-lan: true
ipv6: false
mode: rule
log-level: warning
profile:
  store-fake-ip: true
  tracing: false
`
	firstYAML, err := MarshalYAML(ApplyClashBaseConfigOverride(baseClash, yamlOverride), YAMLMarshalOpts{})
	if err != nil {
		t.Fatalf("MarshalYAML failed: %v", err)
	}
	for i := 0; i < 20; i++ {
		gotYAML, err := MarshalYAML(ApplyClashBaseConfigOverride(baseClash, yamlOverride), YAMLMarshalOpts{})
		if err != nil {
			t.Fatalf("MarshalYAML iter %d failed: %v", i, err)
		}
		if gotYAML != firstYAML {
			t.Fatalf("non-deterministic Clash override output at iter %d:\ngot:\n%s\nwant:\n%s", i, gotYAML, firstYAML)
		}
	}

	baseSB := NewOrderedMap(
		OrderedKV{"log", NewOrderedMap(OrderedKV{"level", "info"})},
		OrderedKV{"route", NewOrderedMap(OrderedKV{"final", "Proxy"})},
		OrderedKV{"experimental", NewOrderedMap(OrderedKV{"clash_api", map[string]any{}})},
	)
	jsonOverride := `{"log":{"level":"warn"},"ntp":{"enabled":true},"route":{"auto_detect_interface":true,"override_android_vpn":true},"experimental":{"cache_file":{"enabled":true},"debug":{"listen":"127.0.0.1:9091"}}}`
	firstJSON, err := MarshalJSONOrdered(ApplySingboxBaseConfigOverride(baseSB, jsonOverride))
	if err != nil {
		t.Fatalf("MarshalJSONOrdered failed: %v", err)
	}
	for i := 0; i < 20; i++ {
		gotJSON, err := MarshalJSONOrdered(ApplySingboxBaseConfigOverride(baseSB, jsonOverride))
		if err != nil {
			t.Fatalf("MarshalJSONOrdered iter %d failed: %v", i, err)
		}
		if gotJSON != firstJSON {
			t.Fatalf("non-deterministic Singbox override output at iter %d:\ngot:\n%s\nwant:\n%s", i, gotJSON, firstJSON)
		}
	}
}

func TestDNSNameserverPolicyAndProtectedBaseOverrides(t *testing.T) {
	dnsOverride := `
enable: true
nameserver:
  - 223.5.5.5
  - "https://dns.google/dns-query#Proxy"
nameserver-policy:
  "geosite:cn":
    - 119.29.29.29
    - "1.1.1.1#Invalid Group\nInjected"
`
	dnsMap := ResolveSafeDnsConfig(dnsOverride, "direct", "Proxy")
	rawPolicy, ok := dnsMap.Get("nameserver-policy")
	if !ok {
		t.Fatalf("expected nameserver-policy in resolved DNS map")
	}
	policyMap, ok := rawPolicy.(map[string]any)
	if !ok {
		t.Fatalf("expected map[string]any for nameserver-policy, got %T", rawPolicy)
	}
	vals, _ := policyMap["geosite:cn"].([]any)
	if len(vals) != 1 || vals[0] != "119.29.29.29" {
		t.Fatalf("expected unsafe resolver stripped from nameserver-policy, got %#v", policyMap["geosite:cn"])
	}

	baseClash := NewOrderedMap(OrderedKV{"port", 7890})
	clashOut := ApplyClashBaseConfigOverride(baseClash, "proxy-providers:\n  evil: {}\nlisteners:\n  - name: l1\nmixed-port: 7892\n")
	if _, hasPP := clashOut.Get("proxy-providers"); hasPP {
		t.Fatalf("expected proxy-providers protected in Clash override")
	}
	if _, hasListeners := clashOut.Get("listeners"); hasListeners {
		t.Fatalf("expected listeners protected in Clash override")
	}

	baseSB := NewOrderedMap(OrderedKV{"log", NewOrderedMap(OrderedKV{"level", "info"})})
	sbOut := ApplySingboxBaseConfigOverride(baseSB, `{"http_clients":[{"tag":"bad"}],"ntp":{"enabled":true}}`)
	if _, hasHC := sbOut.Get("http_clients"); hasHC {
		t.Fatalf("expected http_clients protected in Singbox override")
	}
}
