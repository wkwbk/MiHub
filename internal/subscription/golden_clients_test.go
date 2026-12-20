package subscription

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wkwbk/MiHub/internal/core"
)

type clientOutputsFixture struct {
	Cases []clientOutputCase `json:"cases"`
}

type clientOutputCase struct {
	ID             string         `json:"id"`
	Description    string         `json:"description"`
	TargetFormat   string         `json:"targetFormat"`
	GeneratorAPI   string         `json:"generatorApi"`
	InputNodes     []string       `json:"inputNodes"`
	Options        map[string]any `json:"options"`
	ExpectedOutput string         `json:"expectedOutput"`
}

func firstDiffLine(expected, actual string) string {
	expLines := strings.Split(expected, "\n")
	actLines := strings.Split(actual, "\n")
	n := len(expLines)
	if len(actLines) < n {
		n = len(actLines)
	}
	for i := 0; i < n; i++ {
		if expLines[i] != actLines[i] {
			return strings.Join([]string{
				"first diff at line " + itoa(i+1) + ":",
				"  EXP: " + expLines[i],
				"  ACT: " + actLines[i],
			}, "\n")
		}
	}
	return "length diff: expected " + itoa(len(expLines)) + " lines (" + itoa(len(expected)) + " bytes), got " + itoa(len(actLines)) + " lines (" + itoa(len(actual)) + " bytes)"
}

func itoa(n int) string {
	return coreItoa(n)
}

func coreItoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := false
	if n < 0 {
		neg = true
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

func parseBuiltinOptsFromMap(m map[string]any) BuiltinGeneratorOptions {
	if m == nil {
		return BuiltinGeneratorOptions{}
	}
	b, _ := json.Marshal(m)
	var opts BuiltinGeneratorOptions
	_ = json.Unmarshal(b, &opts)
	return opts
}

func TestGoldenClientOutputs(t *testing.T) {
	path := filepath.Join("..", "..", "testdata", "golden", "client-outputs.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	var fixture clientOutputsFixture
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatalf("unmarshal %s: %v", path, err)
	}
	if len(fixture.Cases) != 13 {
		t.Fatalf("expected 13 golden cases, got %d", len(fixture.Cases))
	}

	for _, tc := range fixture.Cases {
		tc := tc
		t.Run(tc.ID, func(t *testing.T) {
			nodeList := strings.Join(tc.InputNodes, "\n")
			var actual string

			switch tc.GeneratorAPI {
			case "transformBuiltinSubscription":
				opts := parseBuiltinOptsFromMap(tc.Options)
				actual = TransformBuiltinSubscription(nodeList, tc.TargetFormat, opts)

			case "generateProxiesOnly":
				actual = GenerateProxiesOnly(nodeList, BuiltinGeneratorOptions{})

			case "ProcessorService.renderOutput":
				rawBuiltin, _ := tc.Options["builtinOptions"].(map[string]any)
				bOpts := parseBuiltinOptsFromMap(rawBuiltin)
				var tmplSrc TemplateSourceDescriptor
				if tsMap, ok := tc.Options["templateSource"].(map[string]any); ok {
					tmplSrc.Kind, _ = tsMap["kind"].(string)
					tmplSrc.Value, _ = tsMap["value"].(string)
				}
				subName, _ := tc.Options["subName"].(string)
				res := RenderOutput(RenderOutputOptions{
					TargetFormat:     tc.TargetFormat,
					CombinedNodeList: nodeList,
					SubName:          subName,
					BuiltinOptions:   bOpts,
					TemplateSource:   tmplSrc,
				})
				actual = res.Content

			case "sortShadowrocketNodeList+base64EncodeUtf8":
				// Fixture case expects PreferredProxyKeys: nil and CompactNames: false.
				sorted := SortShadowrocketNodeList(nodeList, nil, false)
				actual = core.UTF8ToBase64(sorted)

			case "cleanNodeUrlsText":
				actual = core.CleanNodeURLsText(nodeList)

			default:
				t.Fatalf("unknown generatorApi %q", tc.GeneratorAPI)
			}

			if actual != tc.ExpectedOutput {
				t.Errorf("%s mismatch:\n%s", tc.ID, firstDiffLine(tc.ExpectedOutput, actual))
			}
		})
	}
}

func TestShadowrocketManualKeysAndCompactNames(t *testing.T) {
	tVal := true
	manualSources := []ManualProxySourceItem{
		{
			URL:     "socks5://u:p@nl-socks.example.com:1080#NL-SOCKS5",
			Name:    "NL-SOCKS5",
			Enabled: &tVal,
		},
	}
	keys := ManualProxyKeys(manualSources)
	if len(keys) != 1 {
		t.Fatalf("expected 1 manual proxy key, got %d", len(keys))
	}
	nodes := strings.Join([]string{
		"trojan://pass@us.example.com:443#%F0%9F%87%BA%F0%9F%87%B8%20%E7%BE%8E%E5%9B%BD%20Trojan%202x",
		"socks5://u:p@nl-socks.example.com:1080#NL-SOCKS5",
	}, "\n")
	sorted := SortShadowrocketNodeList(nodes, keys, true)
	lines := strings.Split(strings.TrimSpace(sorted), "\n")
	if len(lines) != 2 {
		t.Fatalf("expected 2 lines, got %d", len(lines))
	}
	if !strings.HasPrefix(lines[0], "socks5://") {
		t.Fatalf("expected manual NL-SOCKS5 pinned first, got %q", lines[0])
	}
	if !strings.Contains(lines[1], "#%F0%9F%87%BA%F0%9F%87%B8") && !strings.Contains(lines[1], "Trojan") {
		t.Fatalf("unexpected compacted second line: %q", lines[1])
	}
}

func TestUserAgentAndVersionDetection(t *testing.T) {
	if got := DetermineTargetFormat("HiddifyNext/2.0.5 (ClashMeta)", nil); got != "singbox" {
		t.Fatalf("hiddify target mismatch: got %q", got)
	}
	if got := DetermineTargetFormat("clash-verge/v2.0.0", nil); got != "clash" {
		t.Fatalf("clash-verge target mismatch: got %q", got)
	}
	if got := DetermineTargetFormat("Shadowrocket/2400", nil); got != "base64" {
		t.Fatalf("shadowrocket target mismatch: got %q", got)
	}
	if got := DetermineTargetFormat("Surge/5.0", nil); got != "surge&ver=4" {
		t.Fatalf("surge iOS target mismatch: got %q", got)
	}
	if got := DetermineTargetFormat("Surge-Mac/5.2", nil); got != "surge&ver=5" {
		t.Fatalf("surge mac target mismatch: got %q", got)
	}
	if got := DetermineTargetFormat("Mozilla/5.0 Chrome/120.0", map[string]string{"singbox": ""}); got != "singbox" {
		t.Fatalf("explicit singbox query mismatch: got %q", got)
	}

	if !IsMetaCore("clash-verge/v2.0.0", nil) || IsMetaCore("clash-for-windows/0.20", nil) {
		t.Fatalf("IsMetaCore mismatch")
	}
	if !IsMetaCore("", map[string]string{"meta": "1"}) {
		t.Fatalf("IsMetaCore meta=1 mismatch")
	}

	if !IsSingbox114OrLater("SFA/1.14.6 (sing-box 1.14.6)", nil) {
		t.Fatalf("expected 1.14+ true")
	}
	if !IsSingboxBefore114("sing-box/1.12.0", nil) || IsSingbox114OrLater("sing-box/1.12.0", nil) {
		t.Fatalf("expected 1.12 before 1.14")
	}
	if !IsKnownProxyClientAgent("Quantumult%20X/1.4.4") || IsKnownProxyClientAgent("Mozilla/5.0 Chrome/120") {
		t.Fatalf("IsKnownProxyClientAgent mismatch")
	}
	if !IsKnownProxyClientAgent("Exclave/0.17.80") || !IsKnownProxyClientAgent("v2rayNG/2.4.5") {
		t.Fatalf("expected Exclave/0.17.80 and v2rayNG/2.4.5 recognized as known proxy clients")
	}
	if IsCrawlerOrImAgent("Exclave/0.17.80") || IsCrawlerOrImAgent("v2rayNG/2.4.5") {
		t.Fatalf("proxy clients must not be flagged as crawlers")
	}
	if IsBrowserAgent("Exclave/0.17.80") || IsBrowserAgent("v2rayNG/2.4.5") {
		t.Fatalf("proxy clients must not be flagged as browsers")
	}
	if ShouldRouteToBrowserPortal("text/html, */*", "Exclave/0.17.80", nil) || ShouldRouteToBrowserPortal("text/html, */*", "v2rayNG/2.4.5", nil) {
		t.Fatalf("proxy clients must not route to browser portal even with text/html Accept")
	}
	if got := DetermineTargetFormat("Exclave/0.17.80", nil); got != "base64" {
		t.Fatalf("exclave target mismatch: got %q, want base64", got)
	}
	if got := DetermineTargetFormat("v2rayNG/2.4.5", nil); got != "base64" {
		t.Fatalf("v2rayNG target mismatch: got %q, want base64", got)
	}
	if !IsBrowserAgent("Mozilla/5.0 Chrome/120.0.0.0 Safari/537.36") || IsBrowserAgent("Mozilla/5.0 Clash/1.18 Chrome/120") {
		t.Fatalf("IsBrowserAgent mismatch")
	}
	if !IsCrawlerOrImAgent("MicroMessenger/8.0") || IsCrawlerOrImAgent("MiHub-Backend/1.0 MicroMessenger") {
		t.Fatalf("IsCrawlerOrImAgent mismatch")
	}
}

func TestUAAliasesAllowSnell(t *testing.T) {
	// 1. Query param aliases & new UA mappings
	cases := []struct {
		ua     string
		params map[string]string
		want   string
	}{
		{"Mozilla/5.0", map[string]string{"flag": "clash"}, "clash"},
		{"Mozilla/5.0", map[string]string{"sing-box": ""}, "singbox"},
		{"Mozilla/5.0", map[string]string{"raw": "1"}, "nodes"},
		{"Nikki/1.19.0", nil, "clash"},
		{"SFRA/1.12.0", nil, "singbox"},
		{"SFA 1.14.0", nil, "singbox"},
	}
	for _, tc := range cases {
		if got := DetermineTargetFormat(tc.ua, tc.params); got != tc.want {
			t.Fatalf("DetermineTargetFormat(%q, %v) = %q, want %q", tc.ua, tc.params, got, tc.want)
		}
	}
	if !IsMetaCore("Nikki/1.19.0", nil) {
		t.Fatalf("expected IsMetaCore true for Nikki/1.19.0")
	}

	// 2. Sing-box unknown UA omits snell (1.14-only) while sing-box/1.14.0 includes it
	nodes := strings.Join([]string{
		"vless://11111111-1111-4111-8111-111111111111@hk.example.com:443?security=tls#HK-VLESS",
		"snell://snell-psk-secret@kr.example.com:443?version=4#KR-Snell",
	}, "\n")
	for _, ua := range []string{"HiddifyNext/2.5.7", ""} {
		sbOut := TransformBuiltinSubscription(nodes, "singbox", BuiltinGeneratorOptions{UserAgent: ua})
		if strings.Contains(sbOut, `"type": "snell"`) {
			t.Fatalf("expected unknown Sing-box UA %q to omit snell outbound, got:\n%s", ua, sbOut)
		}
	}
	sb114Out := TransformBuiltinSubscription(nodes, "singbox", BuiltinGeneratorOptions{UserAgent: "sing-box/1.14.0"})
	if !strings.Contains(sb114Out, `"type": "snell"`) {
		t.Fatalf("expected sing-box/1.14.0 to include snell outbound, got:\n%s", sb114Out)
	}
}
