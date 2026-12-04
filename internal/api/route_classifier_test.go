package api

import "testing"

func TestClassifyNodeNetworkPriorityRules(t *testing.T) {
	t.Run("CDN stays cdn when exit differs and promotes effectiveCountryCode", func(t *testing.T) {
		res := classifyNodeNetwork(map[string]any{
			"ip":              "172.64.146.66",
			"countryCode":     "US",
			"asn":             "AS13335",
			"cdnProvider":     "Cloudflare",
			"exitIp":          "139.190.108.69",
			"exitCountryCode": "ID",
			"exitAsn":         "AS17451",
		})
		if res["networkType"] != "cdn" || res["isRelay"] != false {
			t.Fatalf("expected cdn & isRelay=false, got %+v", res)
		}
		if _, hasReason := res["relayReason"]; hasReason {
			t.Fatalf("expected no relayReason for cdn, got %+v", res["relayReason"])
		}
		if res["effectiveCountryCode"] != "ID" {
			t.Fatalf("expected effectiveCountryCode=ID, got %v", res["effectiveCountryCode"])
		}
	})

	t.Run("CN entry without and with exit", func(t *testing.T) {
		noExit := classifyNodeNetwork(map[string]any{
			"ip":          "114.114.114.114",
			"countryCode": "CN",
		})
		if noExit["networkType"] != "relay" || noExit["isRelay"] != true || noExit["relayReason"] != "cn_entry" {
			t.Fatalf("unexpected CN no-exit result: %+v", noExit)
		}
		if _, hasEff := noExit["effectiveCountryCode"]; hasEff {
			t.Fatalf("expected no effectiveCountryCode for unprobed CN relay, got %v", noExit["effectiveCountryCode"])
		}

		withExit := classifyNodeNetwork(map[string]any{
			"ip":              "114.114.114.114",
			"countryCode":     "CN",
			"exitIp":          "54.65.1.1",
			"exitCountryCode": "JP",
			"exitAsn":         "AS16509",
		})
		if withExit["networkType"] != "relay" || withExit["isRelay"] != true || withExit["relayReason"] != "cn_entry" {
			t.Fatalf("unexpected CN with-exit result: %+v", withExit)
		}
		if withExit["effectiveCountryCode"] != "JP" || withExit["exitCountry"] != "日本" || withExit["exitFlag"] != "🇯🇵" {
			t.Fatalf("expected JP exit metadata, got %+v", withExit)
		}
	})

	t.Run("cross-region overseas relay HK -> ID", func(t *testing.T) {
		res := mergeExitProbeIntoNetwork(
			map[string]any{
				"ip":          "18.162.97.202",
				"countryCode": "HK",
				"country":     "香港",
				"flag":        "🇭🇰",
				"asn":         "AS16509",
				"networkType": "direct",
				"isRelay":     false,
			},
			"139.190.108.69",
			"id",
			"AS17451",
			"Biznet",
			"2026-12-04T14:00:00Z",
		)
		if res["networkType"] != "relay" || res["isRelay"] != true || res["relayReason"] != "country_mismatch" {
			t.Fatalf("expected country_mismatch relay, got %+v", res)
		}
		if res["effectiveCountryCode"] != "ID" || res["exitCountry"] != "印尼" || res["exitFlag"] != "🇮🇩" {
			t.Fatalf("unexpected exit country fields: %+v", res)
		}
	})

	t.Run("same-region cross-ASN relay", func(t *testing.T) {
		res := classifyNodeNetwork(map[string]any{
			"ip":              "18.162.97.202",
			"countryCode":     "HK",
			"asn":             "AS16509",
			"exitIp":          "218.102.1.1",
			"exitCountryCode": "HK",
			"exitAsn":         "AS4760",
		})
		if res["networkType"] != "relay" || res["isRelay"] != true || res["relayReason"] != "asn_mismatch" {
			t.Fatalf("expected asn_mismatch relay, got %+v", res)
		}
	})

	t.Run("same IP or same /24 subnet with mismatched GeoIP ASNs stays verified_direct", func(t *testing.T) {
		sameIPDiffASN := classifyNodeNetwork(map[string]any{
			"ip":              "35.212.143.49",
			"countryCode":     "US",
			"asn":             "AS43515",
			"org":             "Google Cloud (us-west1)",
			"exitIp":          "35.212.143.49",
			"exitCountryCode": "US",
			"exitAsn":         "AS19527",
			"exitOrg":         "Google LLC",
		})
		if sameIPDiffASN["networkType"] != "direct" || sameIPDiffASN["isRelay"] != false || sameIPDiffASN["relayReason"] != "verified_direct" {
			t.Fatalf("expected verified_direct for same IP with different GeoIP ASN, got %+v", sameIPDiffASN)
		}

		sameIPDiffCC := classifyNodeNetwork(map[string]any{
			"ip":              "35.212.143.49",
			"countryCode":     "US",
			"asn":             "AS43515",
			"exitIp":          "35.212.143.49",
			"exitCountryCode": "SG",
			"exitAsn":         "AS19527",
		})
		if sameIPDiffCC["networkType"] != "direct" || sameIPDiffCC["isRelay"] != false || sameIPDiffCC["relayReason"] != "verified_direct" {
			t.Fatalf("expected verified_direct for same IP even with country mismatch, got %+v", sameIPDiffCC)
		}

		sameSubnetDiffASN := classifyNodeNetwork(map[string]any{
			"ip":              "35.212.143.49",
			"countryCode":     "US",
			"asn":             "AS43515",
			"exitIp":          "35.212.143.50",
			"exitCountryCode": "US",
			"exitAsn":         "AS19527",
		})
		if sameSubnetDiffASN["networkType"] != "direct" || sameSubnetDiffASN["isRelay"] != false || sameSubnetDiffASN["relayReason"] != "verified_direct" {
			t.Fatalf("expected verified_direct for same /24 subnet with different GeoIP ASN, got %+v", sameSubnetDiffASN)
		}
	})

	t.Run("same-ASN dual-stack or floating IP verified direct", func(t *testing.T) {
		dual := classifyNodeNetwork(map[string]any{
			"ip":              "1.2.3.4",
			"countryCode":     "US",
			"asn":             "AS14061",
			"exitIp":          "2604:a880:1:20::1",
			"exitCountryCode": "US",
			"exitAsn":         "AS14061",
		})
		if dual["networkType"] != "direct" || dual["isRelay"] != false || dual["relayReason"] != "verified_direct" {
			t.Fatalf("expected verified_direct for dual-stack same ASN, got %+v", dual)
		}
	})

	t.Run("missing-ASN subnet fallback for v4/24 and v6/48", func(t *testing.T) {
		diff4 := classifyNodeNetwork(map[string]any{
			"ip":              "1.2.3.4",
			"countryCode":     "JP",
			"exitIp":          "1.2.9.4",
			"exitCountryCode": "JP",
		})
		if diff4["networkType"] != "relay" || diff4["isRelay"] != true || diff4["relayReason"] != "subnet_mismatch" {
			t.Fatalf("expected subnet_mismatch for different /24, got %+v", diff4)
		}

		same4 := classifyNodeNetwork(map[string]any{
			"ip":              "1.2.3.4",
			"countryCode":     "JP",
			"exitIp":          "1.2.3.99",
			"exitCountryCode": "JP",
		})
		if same4["networkType"] != "direct" || same4["isRelay"] != false || same4["relayReason"] != "verified_direct" {
			t.Fatalf("expected verified_direct for same /24, got %+v", same4)
		}

		diff6 := classifyNodeNetwork(map[string]any{
			"ip":              "2001:db8:1234::1",
			"countryCode":     "JP",
			"exitIp":          "2001:db8:9999::1",
			"exitCountryCode": "JP",
		})
		if diff6["networkType"] != "relay" || diff6["isRelay"] != true || diff6["relayReason"] != "subnet_mismatch" {
			t.Fatalf("expected subnet_mismatch for different /48, got %+v", diff6)
		}

		same6 := classifyNodeNetwork(map[string]any{
			"ip":              "2001:db8:1234:1::10",
			"countryCode":     "JP",
			"exitIp":          "2001:db8:1234:ffff::99",
			"exitCountryCode": "JP",
		})
		if same6["networkType"] != "direct" || same6["isRelay"] != false || same6["relayReason"] != "verified_direct" {
			t.Fatalf("expected verified_direct for same /48, got %+v", same6)
		}
	})

	t.Run("mergeEntryNetworkWithExisting keeps exit only when entry IP unchanged", func(t *testing.T) {
		prev := map[string]any{
			"ip":              "18.162.97.202",
			"countryCode":     "HK",
			"asn":             "AS16509",
			"exitIp":          "139.190.108.69",
			"exitCountryCode": "ID",
			"exitCountry":     "印尼",
			"exitFlag":        "🇮🇩",
			"exitAsn":         "AS17451",
		}
		same := mergeEntryNetworkWithExisting(
			map[string]any{"ip": "18.162.97.202", "countryCode": "HK", "asn": "AS16509"},
			prev,
			"2026-12-04T14:00:00Z",
		)
		if same["exitIp"] != "139.190.108.69" || same["isRelay"] != true {
			t.Fatalf("expected exit info preserved when IP unchanged, got %+v", same)
		}

		changed := mergeEntryNetworkWithExisting(
			map[string]any{"ip": "54.65.1.1", "countryCode": "JP", "asn": "AS16509"},
			prev,
			"2026-12-04T14:01:00Z",
		)
		if _, hasExit := changed["exitIp"]; hasExit || changed["isRelay"] != false {
			t.Fatalf("expected exit info cleared when entry IP changed, got %+v", changed)
		}
	})
}
