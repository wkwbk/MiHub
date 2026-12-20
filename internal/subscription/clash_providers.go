package subscription

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

func sanitizeProxyProviderSlug(id string, idx int) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(id) {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return fmt.Sprintf("provider_%d", idx+1)
	}
	return b.String()
}

// BuildClashProxyProvidersMap builds Clash/Mihomo `proxy-providers` entries and returns the ordered map and unique provider names.
func BuildClashProxyProvidersMap(specs []ClashProxyProviderSpec, defaultInterval int) (*OrderedMap, []string) {
	if len(specs) == 0 {
		return nil, nil
	}
	providers := NewOrderedMap()
	names := make([]string, 0, len(specs))
	usedNames := make(map[string]int, len(specs))

	for idx, spec := range specs {
		u := strings.TrimSpace(spec.URL)
		if u == "" {
			continue
		}
		baseName := strings.TrimSpace(spec.Name)
		if baseName == "" {
			baseName = fmt.Sprintf("provider-%d", idx+1)
		}
		name := baseName
		if cnt := usedNames[baseName]; cnt > 0 {
			name = fmt.Sprintf("%s-%d", baseName, cnt+1)
		}
		for usedNames[name] > 0 {
			usedNames[baseName]++
			name = fmt.Sprintf("%s-%d", baseName, usedNames[baseName]+1)
		}
		usedNames[baseName]++
		usedNames[name]++
		names = append(names, name)

		iv := spec.Interval
		if iv <= 0 {
			iv = defaultInterval
		}
		if iv <= 0 {
			iv = 3600
		}

		slug := sanitizeProxyProviderSlug(spec.ID, idx)
		entry := NewOrderedMap(
			OrderedKV{"type", "http"},
			OrderedKV{"url", u},
			OrderedKV{"path", "./proxy_providers/" + slug + ".yaml"},
			OrderedKV{"interval", iv},
			OrderedKV{"health-check", NewOrderedMap(
				OrderedKV{"enable", true},
				OrderedKV{"url", DefaultTestUrl},
				OrderedKV{"interval", 300},
				OrderedKV{"lazy", true},
			)},
		)

		headerMap := NewOrderedMap()
		hasUAHeader := false
		if len(spec.CustomHeaders) > 0 {
			for _, k := range slices.Sorted(maps.Keys(spec.CustomHeaders)) {
				v := strings.TrimSpace(spec.CustomHeaders[k])
				if k == "" || v == "" {
					continue
				}
				if strings.EqualFold(k, "user-agent") {
					hasUAHeader = true
				}
				headerMap.Set(k, []string{v})
			}
		}
		if !hasUAHeader && strings.TrimSpace(spec.UserAgent) != "" {
			headerMap.Set("User-Agent", []string{strings.TrimSpace(spec.UserAgent)})
		}
		if len(headerMap.Entries) > 0 {
			entry.Set("header", headerMap)
		}
		if strings.TrimSpace(spec.Prefix) != "" {
			entry.Set("override", NewOrderedMap(OrderedKV{"additional-prefix", spec.Prefix}))
		}

		providers.Set(name, entry)
	}
	if len(names) == 0 {
		return nil, nil
	}
	return providers, names
}

func insertGroupMembersBeforeDirect(members []string, additions []string, afterAnchor string) []string {
	existing := make(map[string]bool, len(members))
	for _, m := range members {
		existing[m] = true
	}
	toAdd := make([]string, 0, len(additions))
	for _, a := range additions {
		if a != "" && !existing[a] {
			toAdd = append(toAdd, a)
			existing[a] = true
		}
	}
	if len(toAdd) == 0 {
		return members
	}

	insertIdx := -1
	if afterAnchor != "" {
		for i, m := range members {
			if m == afterAnchor {
				insertIdx = i + 1
				break
			}
		}
	}
	if insertIdx < 0 {
		for i, m := range members {
			if m == "DIRECT" {
				insertIdx = i
				break
			}
		}
	}
	if insertIdx < 0 {
		return append(append([]string(nil), members...), toAdd...)
	}

	out := make([]string, 0, len(members)+len(toAdd))
	out = append(out, members[:insertIdx]...)
	out = append(out, toAdd...)
	out = append(out, members[insertIdx:]...)
	return out
}

// AttachClashProxyProvidersToGroups wires Clash `proxy-providers` into generated policy groups
// (attaching `use:` to auto/fallback/manual/DNS/relay groups and adding per-provider select groups).
func AttachClashProxyProvidersToGroups(groups []RegionPolicyGroup, providerNames []string, hasRegularNodes bool) []RegionPolicyGroup {
	if len(providerNames) == 0 {
		return groups
	}

	existingGroupNames := make(map[string]bool, len(groups))
	for _, g := range groups {
		existingGroupNames[g.Name] = true
	}

	providerGroups := make([]RegionPolicyGroup, 0, len(providerNames))
	providerGroupNames := make([]string, 0, len(providerNames))
	for _, pName := range providerNames {
		gName := "📦 " + pName
		if existingGroupNames[gName] {
			idx := 2
			for existingGroupNames[fmt.Sprintf("%s-%d", gName, idx)] {
				idx++
			}
			gName = fmt.Sprintf("%s-%d", gName, idx)
		}
		existingGroupNames[gName] = true
		providerGroupNames = append(providerGroupNames, gName)
		providerGroups = append(providerGroups, RegionPolicyGroup{
			Name: gName,
			Type: "select",
			Use:  []string{pName},
		})
	}

	updated := make([]RegionPolicyGroup, 0, len(groups)+len(providerGroups))
	insertedProviderGroups := false

	for _, g := range groups {
		cp := g
		switch g.Name {
		case DefaultSelectGroup, DefaultRelayGroup, RelayCommonGroup:
			cp.Proxies = insertGroupMembersBeforeDirect(g.Proxies, providerGroupNames, DefaultManualGroup)
		case DNSProxyGroup, DefaultAutoGroup, DefaultFallbackGroup, DefaultManualGroup, RelayEntryGroup, RelayChainGroup:
			cp.Use = append([]string(nil), providerNames...)
			if !hasRegularNodes {
				filtered := make([]string, 0, len(g.Proxies))
				for _, m := range g.Proxies {
					if m != "DIRECT" && m != "REJECT" {
						filtered = append(filtered, m)
					}
				}
				cp.Proxies = filtered
			}
		}
		updated = append(updated, cp)
		if g.Name == DefaultManualGroup && !insertedProviderGroups {
			updated = append(updated, providerGroups...)
			insertedProviderGroups = true
		}
	}
	if !insertedProviderGroups {
		updated = append(updated, providerGroups...)
	}
	return updated
}
