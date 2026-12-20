package subscription

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestAllTemplateVariablesExpandedInClashYAML(t *testing.T) {
	nodes := strings.Join([]string{
		"ss://YWVzLTI1Ni1nY206cGFzc3dvcmQ=@198.51.100.1:8388#HK-01",
		"vless://11111111-1111-1111-1111-111111111111@198.51.100.2:443?encryption=none&type=tcp#US-01",
	}, "\n")

	// Test Clash YAML template expansion for all basic & strategy placeholders
	yamlTpl := `proxy-groups:
  - name: "🚀 <%file_name%> (<%node_count%>)"
    type: select
    proxies:
      - "<%proxies%>"
      - DIRECT
rules:
  - "<%rules%>"
`
	falseFlag := false
	rendered := RenderClashYamlProfileTemplate(yamlTpl, nodes, BuiltinGeneratorOptions{FileName: "VIP", AddFlagEmoji: &falseFlag})
	if rendered == "" {
		t.Fatalf("expected rendered Clash YAML output")
	}
	var parsed map[string]any
	if err := yaml.Unmarshal([]byte(rendered), &parsed); err != nil {
		t.Fatalf("rendered YAML parse failed: %v\n%s", err, rendered)
	}
	pgs := parsed["proxy-groups"].([]any)
	pg0 := pgs[0].(map[string]any)
	if pg0["name"] != "🚀 VIP (2)" {
		t.Fatalf("expected expanded YAML group name, got %v", pg0["name"])
	}
	pg0Proxies := pg0["proxies"].([]any)
	if len(pg0Proxies) != 3 || pg0Proxies[0] != "HK-01" || pg0Proxies[1] != "US-01" || pg0Proxies[2] != "DIRECT" {
		t.Fatalf("expected proxies expanded in YAML group proxies, got %+v", pg0Proxies)
	}
	rulesList := parsed["rules"].([]any)
	if len(rulesList) < 3 || rulesList[0] != "GEOIP,LAN,DIRECT" {
		t.Fatalf("expected rules expanded in YAML rules, got %+v", rulesList)
	}
}
