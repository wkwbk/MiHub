package api

import (
	"maps"
	"net/netip"
	"regexp"
	"strings"
)

var asnDigitsRe = regexp.MustCompile(`(?i)as\s*(\d+)`)
var pureDigitsRe = regexp.MustCompile(`^\d+$`)

func normalizeCountryCode(code string) string {
	return strings.ToUpper(strings.TrimSpace(code))
}

func normalizeASN(asn string) string {
	trimmed := strings.TrimSpace(asn)
	if trimmed == "" {
		return ""
	}
	if m := asnDigitsRe.FindStringSubmatch(trimmed); len(m) == 2 && m[1] != "" {
		return "AS" + m[1]
	}
	if pureDigitsRe.MatchString(trimmed) {
		return "AS" + trimmed
	}
	return ""
}

func normalizeIP(ip string) string {
	trimmed := strings.TrimSpace(ip)
	trimmed = strings.TrimPrefix(trimmed, "[")
	trimmed = strings.TrimSuffix(trimmed, "]")
	return strings.ToLower(trimmed)
}

func isSameIPFamily(ipA, ipB string) bool {
	a, errA := netip.ParseAddr(normalizeIP(ipA))
	b, errB := netip.ParseAddr(normalizeIP(ipB))
	if errA != nil || errB != nil {
		return false
	}
	return a.Is4() == b.Is4() && a.Is6() == b.Is6()
}

func isSameSubnet(ipA, ipB string) bool {
	a, errA := netip.ParseAddr(normalizeIP(ipA))
	b, errB := netip.ParseAddr(normalizeIP(ipB))
	if errA != nil || errB != nil {
		return false
	}
	if a.Is4() && b.Is4() {
		pA, err1 := a.Prefix(24)
		pB, err2 := b.Prefix(24)
		return err1 == nil && err2 == nil && pA == pB
	}
	if a.Is6() && b.Is6() {
		pA, err1 := a.Prefix(48)
		pB, err2 := b.Prefix(48)
		return err1 == nil && err2 == nil && pA == pB
	}
	return false
}

func mapStr(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	v, _ := m[key].(string)
	return strings.TrimSpace(v)
}

func mapBool(m map[string]any, key string) bool {
	if m == nil {
		return false
	}
	b, _ := m[key].(bool)
	return b
}

func classifyNodeNetwork(info map[string]any) map[string]any {
	next := make(map[string]any, len(info)+6)
	if info != nil {
		maps.Copy(next, info)
	}

	entryIP := normalizeIP(mapStr(next, "ip"))
	entryCC := normalizeCountryCode(mapStr(next, "countryCode"))
	entryASN := normalizeASN(mapStr(next, "asn"))
	exitIP := normalizeIP(mapStr(next, "exitIp"))
	exitCC := normalizeCountryCode(mapStr(next, "exitCountryCode"))
	exitASN := normalizeASN(mapStr(next, "exitAsn"))
	cdnProvider := mapStr(next, "cdnProvider")
	prevNetType := strings.ToLower(mapStr(next, "networkType"))
	prevIsRelay := mapBool(next, "isRelay")
	prevRelayReason := mapStr(next, "relayReason")

	networkType := "unknown"
	isRelay := false
	relayReason := ""

	switch {
	case cdnProvider != "" || prevNetType == "cdn":
		networkType = "cdn"
		isRelay = false
	case entryCC == "CN":
		networkType = "relay"
		isRelay = true
		relayReason = "cn_entry"
	case exitIP != "":
		switch {
		case entryIP != "" && exitIP == entryIP:
			networkType = "direct"
			isRelay = false
			relayReason = "verified_direct"
		case entryCC != "" && exitCC != "" && entryCC != exitCC:
			networkType = "relay"
			isRelay = true
			relayReason = "country_mismatch"
		case entryIP != "" && isSameIPFamily(entryIP, exitIP) && isSameSubnet(entryIP, exitIP):
			networkType = "direct"
			isRelay = false
			relayReason = "verified_direct"
		case entryASN != "" && exitASN != "" && entryASN != exitASN:
			networkType = "relay"
			isRelay = true
			relayReason = "asn_mismatch"
		case entryASN != "" && exitASN != "" && entryASN == exitASN:
			networkType = "direct"
			isRelay = false
			relayReason = "verified_direct"
		case entryIP != "" && isSameIPFamily(entryIP, exitIP):
			networkType = "relay"
			isRelay = true
			relayReason = "subnet_mismatch"
		default:
			if entryIP != "" {
				networkType = "direct"
				relayReason = "verified_direct"
			} else if prevNetType != "" {
				networkType = prevNetType
			}
			isRelay = false
		}
	case prevIsRelay || prevNetType == "relay":
		networkType = "relay"
		isRelay = true
		relayReason = prevRelayReason
	case entryIP != "" || prevNetType == "direct":
		networkType = "direct"
		isRelay = false
	}

	effectiveCC := exitCC
	if effectiveCC == "" && !isRelay {
		effectiveCC = entryCC
	}

	if entryIP != "" {
		next["ip"] = entryIP
	} else {
		delete(next, "ip")
	}
	if entryCC != "" {
		next["countryCode"] = entryCC
	} else {
		delete(next, "countryCode")
	}
	if entryASN != "" {
		next["asn"] = entryASN
	} else {
		delete(next, "asn")
	}
	if exitIP != "" {
		next["exitIp"] = exitIP
	} else {
		delete(next, "exitIp")
	}
	if exitCC != "" {
		next["exitCountryCode"] = exitCC
		if mapStr(next, "exitCountry") == "" {
			if zh := countryCodeToChineseName(exitCC); zh != "" {
				next["exitCountry"] = zh
			} else {
				next["exitCountry"] = exitCC
			}
		}
		if mapStr(next, "exitFlag") == "" {
			if fl := countryCodeToFlag(exitCC); fl != "" {
				next["exitFlag"] = fl
			}
		}
	} else {
		delete(next, "exitCountryCode")
		delete(next, "exitCountry")
		delete(next, "exitFlag")
	}
	if exitASN != "" {
		next["exitAsn"] = exitASN
	} else {
		delete(next, "exitAsn")
	}

	next["networkType"] = networkType
	next["isRelay"] = isRelay
	if relayReason != "" {
		next["relayReason"] = relayReason
	} else {
		delete(next, "relayReason")
	}
	if effectiveCC != "" {
		next["effectiveCountryCode"] = effectiveCC
	} else {
		delete(next, "effectiveCountryCode")
	}

	return next
}

var exitNetworkFields = []string{
	"exitIp",
	"exitCountryCode",
	"exitCountry",
	"exitFlag",
	"exitAsn",
	"exitOrg",
	"exitProbedAt",
}

func mergeEntryNetworkWithExisting(freshEntry, previous map[string]any, now string) map[string]any {
	merged := make(map[string]any, len(freshEntry)+len(exitNetworkFields)+2)
	if freshEntry != nil {
		maps.Copy(merged, freshEntry)
	}

	freshIP := normalizeIP(mapStr(merged, "ip"))
	prevIP := normalizeIP(mapStr(previous, "ip"))
	prevExitIP := normalizeIP(mapStr(previous, "exitIp"))

	if prevExitIP != "" && freshIP != "" && freshIP == prevIP {
		for _, k := range exitNetworkFields {
			if val, ok := previous[k]; ok && val != nil && val != "" {
				merged[k] = val
			}
		}
	} else {
		for _, k := range exitNetworkFields {
			delete(merged, k)
		}
	}

	if now != "" {
		merged["updatedAt"] = now
	}
	return classifyNodeNetwork(merged)
}

func mergeExitProbeIntoNetwork(existing map[string]any, exitIP, exitCC, exitASN, exitOrg, now string) map[string]any {
	merged := make(map[string]any, len(existing)+len(exitNetworkFields)+2)
	if existing != nil {
		maps.Copy(merged, existing)
	}

	if normIP := normalizeIP(exitIP); normIP != "" {
		merged["exitIp"] = normIP
	}
	if normCC := normalizeCountryCode(exitCC); normCC != "" {
		merged["exitCountryCode"] = normCC
		if zh := countryCodeToChineseName(normCC); zh != "" {
			merged["exitCountry"] = zh
		} else {
			merged["exitCountry"] = normCC
		}
		if fl := countryCodeToFlag(normCC); fl != "" {
			merged["exitFlag"] = fl
		} else {
			delete(merged, "exitFlag")
		}
	}
	if normASN := normalizeASN(exitASN); normASN != "" {
		merged["exitAsn"] = normASN
	} else {
		delete(merged, "exitAsn")
	}
	if trimmedOrg := strings.TrimSpace(exitOrg); trimmedOrg != "" {
		merged["exitOrg"] = trimmedOrg
	} else {
		delete(merged, "exitOrg")
	}
	if now != "" {
		merged["exitProbedAt"] = now
		merged["updatedAt"] = now
	}

	return classifyNodeNetwork(merged)
}

func cloneNetworkForStorage(info map[string]any) map[string]any {
	if len(info) == 0 {
		return nil
	}
	out := make(map[string]any, len(info))
	maps.Copy(out, info)
	delete(out, "id")
	delete(out, "__url")
	return out
}
