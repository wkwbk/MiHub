package core_test

import (
	"testing"

	"github.com/wkwbk/MiHub/internal/core"
)

func FuzzParseURLToNodeIR(f *testing.F) {
	seeds := []string{
		"",
		"not-a-valid-url",
		"vless://11111111-1111-1111-1111-111111111111@1.2.3.4:443?encryption=none&security=tls&type=ws&path=%2Fws#VLESS-Node",
		"vmess://eyJ2IjoiMiIsInBzIjoiVk1lc3MtVGVzdCIsImFkZCI6IjEuMi4zLjQiLCJwb3J0IjoiNDQzIiwiaWQiOiIxMTExMTExMS0xMTExLTExMTEtMTExMS0xMTExMTExMTExMTEiLCJhaWQiOiIwIiwibmV0Ijoid3MiLCJ0eXBlIjoibm9uZSIsInRscyI6InRscyJ9",
		"trojan://pass%3Aword@example.com:443?sni=example.com#Trojan-Node",
		"ss://YWVzLTI1Ni1nY206c2VjcmV0@1.2.3.4:8388#SS-Legacy",
		"ss://2022-blake3-aes-128-gcm:base64keybase64keybase64@1.2.3.4:8388#SS2022",
		"hysteria2://auth@1.2.3.4:443?sni=hy2.example.com&insecure=1#HY2",
		"tuic://11111111-1111-1111-1111-111111111111:secret@1.2.3.4:443?congestion_control=bbr#TUIC",
		"wireguard://privkey@1.2.3.4:51820?publickey=pubkey&address=10.0.0.2/32#WG",
		"anytls://password@1.2.3.4:443?sni=any.example.com#AnyTLS",
		"socks5://user:pass@127.0.0.1:1080#Socks",
		"vmess://###invalid-base64%%%",
	}
	for _, s := range seeds {
		f.Add(s)
	}

	f.Fuzz(func(t *testing.T, rawURL string) {
		if len(rawURL) > 16*1024 {
			return
		}
		_ = core.ValidateSS2022Node(rawURL)
		ir := core.ParseURLToNodeIR(rawURL, core.ParseNodeIROptions{ExtractMetadata: true})
		if ir != nil {
			_ = core.ValidateNodeIR(ir)
			_ = core.SerializeNodeIRToURL(ir)
			_ = core.NodeIRToClashProxy(ir, core.ClashProxyOptions{})
		}
	})
}

func FuzzExtractNodeIRs(f *testing.F) {
	seeds := []string{
		"",
		"vless://11111111-1111-1111-1111-111111111111@1.2.3.4:443#N1\ntrojan://pass@2.3.4.5:443#N2\n",
		"dmxlc3M6Ly8xMTExMTExMS0xMTExLTExMTEtMTExMS0xMTExMTExMTExMTFAMi4yLjIuMjo0NDMjQjY0Cg==",
		"proxies:\n  - name: ClashNode\n    type: ss\n    server: 1.2.3.4\n    port: 8388\n    cipher: aes-128-gcm\n    password: pass\n  - name: MasqueNode\n    type: masque\n    server: 3.3.3.3\n    port: 443\n    private-key: priv\n    public-key: pub\n    ip: 172.16.0.2/32\n",
		`{"outbounds":[{"type":"vmess","tag":"sb-vm","server":"1.2.3.4","server_port":443,"uuid":"11111111-1111-1111-1111-111111111111"}]}`,
		"a: &a [*a]\nproxies: *a",
		"{invalid: [yaml: :::\x00\xff",
	}
	for _, s := range seeds {
		f.Add(s)
	}

	f.Fuzz(func(t *testing.T, payload string) {
		if len(payload) > 64*1024 {
			return
		}
		irs := core.ExtractNodeIRs(payload)
		for _, ir := range irs {
			if ir != nil {
				_ = core.SerializeNodeIRToURL(ir)
			}
		}
	})
}

func FuzzApplyFilterRulesAndOperators(f *testing.F) {
	f.Add("HK\nkeep:/US|JP/i\n[unclosed-regex", `s/HK/HongKong/gi`, "HongKong-01")
	f.Add("expire\n到期\nkeep:/.*倍/", `prefix:[VIP] `, "US-Direct-1x")
	f.Add("", `{"type":"rename","pattern":"\\d+","replacement":"X"}`, "SG-Node-123")

	baseIRs := []*core.NodeIR{
		core.ParseURLToNodeIR("vless://11111111-1111-1111-1111-111111111111@1.2.3.4:443#HK-01", core.ParseNodeIROptions{ExtractMetadata: true}),
		core.ParseURLToNodeIR("trojan://pass@2.3.4.5:443#US-02", core.ParseNodeIROptions{ExtractMetadata: true}),
	}

	f.Fuzz(func(t *testing.T, filterText, opPattern, opReplace string) {
		if len(filterText) > 8*1024 || len(opPattern) > 1024 || len(opReplace) > 1024 {
			return
		}
		cloned := make([]*core.NodeIR, 0, len(baseIRs))
		for _, ir := range baseIRs {
			if ir != nil {
				cloned = append(cloned, core.CloneNodeIR(ir))
			}
		}
		filtered := core.ApplyFilterRulesIR(cloned, filterText)
		rules := []core.OperatorRule{
			{
				Type:    "rename",
				Enabled: core.BoolPtr(true),
				Params: map[string]any{
					"regex":       opPattern,
					"replacement": opReplace,
				},
			},
		}
		_ = core.RunOperatorChainIR(filtered, rules, &core.OperatorContext{SubName: "FuzzSub"})
	})
}
