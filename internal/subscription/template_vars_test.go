package subscription

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestAll15TemplateVariablesExpandedInINIAndYAML(t *testing.T) {
	nodes := strings.Join([]string{
		"ss://YWVzLTI1Ni1nY206cGFzc3dvcmQ=@198.51.100.1:8388#HK-01",
		"vless://11111111-1111-1111-1111-111111111111@198.51.100.2:443?encryption=none&type=tcp#US-01",
	}, "\n")

	iniTpl := `[custom]
custom_proxy_group=节点选择 (<%node_count%> · <%target_format%>)` + "`" + `select` + "`" + `[]<%region_strategy_chain%>` + "`" + `[]<%proxies%>
custom_proxy_group=香港节点` + "`" + `url-test` + "`" + `HK` + "`" + `http://www.gstatic.com/generate_204` + "`" + `300,,50
custom_proxy_group=VLESS节点` + "`" + `select` + "`" + `US` + "`" + `
custom_proxy_group=详情(<%region_group_counts%> | <%protocol_group_counts%>)` + "`" + `select` + "`" + `[]<%protocol_group_names%>` + "`" + `[]<%region_group_names%>` + "`" + `[]DIRECT
ruleset=节点选择 (<%node_count%> · <%target_format%>),[]FINAL`

	model := BuildOptimizedIniTemplateModel(iniTpl, nodes, "clash", BuiltinGeneratorOptions{
		FileName: "MyProfile",
	})
	if model.Meta.Name != "MyProfile" {
		t.Fatalf("expected file name MyProfile, got %q", model.Meta.Name)
	}
	var selectGroup, detailGroup *TemplateGroup
	for i := range model.Groups {
		g := &model.Groups[i]
		if strings.HasPrefix(g.Name, "节点选择 (2 · clash)") {
			selectGroup = g
		}
		if strings.HasPrefix(g.Name, "详情(") {
			detailGroup = g
		}
	}
	if selectGroup == nil {
		t.Fatalf("expected expanded scalar vars in group name, got %+v", model.Groups)
	}
	joinedMembers := strings.Join(selectGroup.Members, ",")
	if !strings.Contains(joinedMembers, "HK-01") || !strings.Contains(joinedMembers, "US-01") {
		t.Fatalf("expected proxies expanded in group members, got %+v", selectGroup.Members)
	}
	if detailGroup == nil || !strings.Contains(detailGroup.Name, "香港节点 (1)") || !strings.Contains(detailGroup.Name, "VLESS节点 (1)") {
		t.Fatalf("expected region_group_counts and protocol_group_counts expanded, got %+v", detailGroup)
	}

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
