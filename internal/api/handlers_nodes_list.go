package api

import (
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/wkwbk/MiHub/internal/core"
	"github.com/wkwbk/MiHub/internal/repo"
)

type nodeFacetProtocol struct {
	Value string `json:"value"`
	Label string `json:"label"`
	Count int    `json:"count"`
}

type nodeFacetCountry struct {
	Value string `json:"value"`
	Count int    `json:"count"`
}

type nodeFacetNetwork struct {
	Value string `json:"value"`
	Count int    `json:"count"`
}

var manualNodeProtocolLabels = map[string]string{
	"anytls":    "AnyTLS",
	"vless":     "VLESS",
	"hysteria2": "HY2",
	"hysteria":  "Hysteria",
	"tuic":      "TUIC",
	"trojan":    "TROJAN",
	"ssr":       "SSR",
	"ss":        "SS",
	"vmess":     "VMESS",
	"wireguard": "WG",
	"masque":    "MASQUE",
	"openvpn":   "OpenVPN",
	"tailscale": "Tailscale",
	"juicity":   "Juicity",
	"ssh":       "SSH",
	"socks5":    "SOCKS5",
	"http":      "HTTP",
	"snell":     "SNELL",
	"naive":     "NAIVE",
	"ssd":       "SSD",
}

var countrySearchAliasIndex = buildCountrySearchAliasIndex()

func buildCountrySearchAliasIndex() map[string][]string {
	idx := make(map[string][]string)
	for _, entry := range core.CountryCatalogEntries {
		if !entry.IncludeInSearchMap {
			continue
		}
		codeKey := strings.ToLower(strings.TrimSpace(entry.Code))
		if codeKey == "" {
			continue
		}
		terms := make([]string, 0, 2+len(entry.SearchAliases)+len(entry.AltCodes))
		if entry.Zh != "" {
			terms = append(terms, entry.Zh)
		}
		terms = append(terms, entry.SearchAliases...)
		terms = append(terms, entry.AltCodes...)
		idx[codeKey] = terms
		for _, sc := range entry.SearchCodes {
			k := strings.ToLower(strings.TrimSpace(sc))
			if k != "" {
				idx[k] = terms
			}
		}
	}
	return idx
}

func normalizeManualNodeProtocol(rawURL, fallback string) string {
	detected := strings.ToLower(strings.TrimSpace(core.ParseNodeInfo(rawURL).Protocol))
	if detected == "" || detected == "unknown" {
		detected = strings.ToLower(strings.TrimSpace(fallback))
	}
	switch detected {
	case "", "unknown":
		return "unknown"
	case "https":
		return "http"
	case "hy2":
		return "hysteria2"
	case "hy":
		return "hysteria"
	case "wg":
		return "wireguard"
	case "socks":
		return "socks5"
	default:
		return detected
	}
}

func getManualNodeProtocolLabel(protocol string) string {
	if lbl, ok := manualNodeProtocolLabels[protocol]; ok {
		return lbl
	}
	if protocol == "" {
		return "LINK"
	}
	return strings.ToUpper(protocol)
}

func getEffectiveNodeCountryCode(netMap map[string]any) string {
	if netMap == nil {
		return ""
	}
	if exitCC := normalizeCountryCode(mapStr(netMap, "exitCountryCode")); exitCC != "" {
		return exitCC
	}
	if !mapBool(netMap, "isRelay") {
		return normalizeCountryCode(mapStr(netMap, "countryCode"))
	}
	return ""
}

func getEffectiveNodeNetworkType(netMap map[string]any) string {
	if netMap == nil {
		return ""
	}
	if mapBool(netMap, "isRelay") {
		return "relay"
	}
	net := strings.ToLower(mapStr(netMap, "networkType"))
	switch net {
	case "direct", "cdn", "relay":
		return net
	default:
		return ""
	}
}

func collectOrderedManualNodeTags(items []map[string]any, customOrder []string) []string {
	seen := make(map[string]struct{})
	allTags := make([]string, 0)
	for _, item := range items {
		for _, tag := range repo.NormalizeTagArray(item["tags"]) {
			if _, ok := seen[tag]; !ok {
				seen[tag] = struct{}{}
				allTags = append(allTags, tag)
			}
		}
	}
	if len(customOrder) == 0 {
		return allTags
	}
	ordered := make([]string, 0, len(allTags))
	remaining := make(map[string]struct{}, len(allTags))
	for _, tag := range allTags {
		remaining[tag] = struct{}{}
	}
	for _, tag := range customOrder {
		if _, ok := remaining[tag]; ok {
			ordered = append(ordered, tag)
			delete(remaining, tag)
		}
	}
	for _, tag := range allTags {
		if _, ok := remaining[tag]; ok {
			ordered = append(ordered, tag)
			delete(remaining, tag)
		}
	}
	return ordered
}

func matchesManualNodeTags(itemTags []string, filterTags []string) bool {
	if len(filterTags) == 0 {
		return true
	}
	if filterTags[0] == "__untagged__" {
		return len(itemTags) == 0
	}
	if len(itemTags) == 0 {
		return false
	}
	tagSet := make(map[string]struct{}, len(itemTags))
	for _, tag := range itemTags {
		tagSet[tag] = struct{}{}
	}
	for _, want := range filterTags {
		if _, ok := tagSet[want]; !ok {
			return false
		}
	}
	return true
}

func matchesManualNodeQuery(item map[string]any, itemTags []string, netMap map[string]any, query string) bool {
	if query == "" {
		return true
	}
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return true
	}
	nodeName := strings.ToLower(mapStr(item, "name"))
	if nodeName != "" {
		if strings.Contains(nodeName, q) {
			return true
		}
		for _, alias := range countrySearchAliasIndex[q] {
			if strings.Contains(nodeName, strings.ToLower(alias)) {
				return true
			}
		}
	}
	for _, tag := range itemTags {
		if strings.Contains(strings.ToLower(tag), q) {
			return true
		}
	}
	if netMap != nil {
		for _, eqField := range []string{"countryCode", "exitCountryCode"} {
			if v := strings.ToLower(mapStr(netMap, eqField)); v != "" && v == q {
				return true
			}
		}
		for _, subField := range []string{"ip", "country", "exitIp", "exitCountry", "exitAsn", "exitOrg"} {
			if v := strings.ToLower(mapStr(netMap, subField)); v != "" && strings.Contains(v, q) {
				return true
			}
		}
	}
	rawURL := mapStr(item, "url")
	parsed := core.ParseNodeInfo(rawURL)
	serverHost := normalizeIP(parsed.Server)
	if serverHost == "" {
		serverHost = normalizeIP(mapStr(item, "server"))
	}
	serverPort := strings.TrimSpace(parsed.Port)
	if serverPort == "" {
		if p := mapStr(item, "port"); p != "" {
			serverPort = p
		} else if n, ok := repo.ToInt64(item["port"]); ok && n > 0 {
			serverPort = strconv.FormatInt(n, 10)
		}
	}
	normalizedHostQuery := normalizeIP(q)
	if serverHost != "" {
		if strings.Contains(serverHost, q) || (normalizedHostQuery != "" && strings.Contains(serverHost, normalizedHostQuery)) {
			return true
		}
		if serverPort != "" {
			bareHostPort := serverHost + ":" + serverPort
			if strings.Contains(bareHostPort, q) {
				return true
			}
			if strings.Contains(serverHost, ":") && strings.Contains("["+serverHost+"]:"+serverPort, q) {
				return true
			}
		}
	}
	return false
}

func (rt *Router) handleNodesList(w http.ResponseWriter, r *http.Request) {
	nodes, err := rt.data.ListRemoteManualNodes(r.Context())
	if err != nil {
		rt.writeInternalFailMessage(w, r, "nodes.list", err, "读取独立节点列表失败")
		return
	}

	settingsMain, _, _ := rt.settings.GetMap(r.Context(), repo.SettingsKeyMain)
	customTagOrder := repo.NormalizeTagArray(settingsMain["manualNodeTagOrder"])

	protocolCounts := make(map[string]int)
	countryCounts := make(map[string]int)
	networkCounts := make(map[string]int)

	prepared := make([]map[string]any, len(nodes))
	for i, item := range nodes {
		cp := item
		if netMap, ok := item["network"].(map[string]any); ok && mapStr(netMap, "exitIp") != "" {
			cp = cloneMap(item)
			cp["network"] = classifyNodeNetwork(netMap)
		}
		prepared[i] = cp

		proto := normalizeManualNodeProtocol(mapStr(cp, "url"), mapStr(cp, "protocol"))
		if proto != "" && proto != "unknown" {
			protocolCounts[proto]++
		}
		if netMap, ok := cp["network"].(map[string]any); ok {
			if cc := getEffectiveNodeCountryCode(netMap); cc != "" {
				countryCounts[cc]++
			}
			if net := getEffectiveNodeNetworkType(netMap); net != "" {
				networkCounts[net]++
			}
		}
	}

	tags := collectOrderedManualNodeTags(prepared, customTagOrder)

	protocols := make([]nodeFacetProtocol, 0, len(protocolCounts))
	for val, count := range protocolCounts {
		protocols = append(protocols, nodeFacetProtocol{
			Value: val,
			Label: getManualNodeProtocolLabel(val),
			Count: count,
		})
	}
	sort.Slice(protocols, func(i, j int) bool {
		if protocols[i].Count != protocols[j].Count {
			return protocols[i].Count > protocols[j].Count
		}
		return protocols[i].Label < protocols[j].Label
	})

	countries := make([]nodeFacetCountry, 0, len(countryCounts))
	for code, count := range countryCounts {
		countries = append(countries, nodeFacetCountry{Value: code, Count: count})
	}
	sort.Slice(countries, func(i, j int) bool {
		if countries[i].Count != countries[j].Count {
			return countries[i].Count > countries[j].Count
		}
		return countries[i].Value < countries[j].Value
	})

	networks := make([]nodeFacetNetwork, 0, 3)
	for _, key := range []string{"direct", "cdn", "relay"} {
		if c := networkCounts[key]; c > 0 {
			networks = append(networks, nodeFacetNetwork{Value: key, Count: c})
		}
	}

	qParam := strings.TrimSpace(r.URL.Query().Get("q"))
	rawTagsParam := strings.TrimSpace(r.URL.Query().Get("tags"))
	var filterTags []string
	if rawTagsParam != "" {
		if rawTagsParam == "__untagged__" || strings.Contains(rawTagsParam, ",__untagged__") || strings.Contains(rawTagsParam, "__untagged__,") {
			filterTags = []string{"__untagged__"}
		} else {
			filterTags = repo.NormalizeTagArray(rawTagsParam)
		}
	}
	protocolFilter := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("protocol")))
	countryFilter := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("country")))
	networkFilter := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("network")))

	filtered := make([]map[string]any, 0, len(prepared))
	for _, item := range prepared {
		itemTags := repo.NormalizeTagArray(item["tags"])
		if !matchesManualNodeTags(itemTags, filterTags) {
			continue
		}
		if protocolFilter != "" && normalizeManualNodeProtocol(mapStr(item, "url"), mapStr(item, "protocol")) != protocolFilter {
			continue
		}
		netMap, _ := item["network"].(map[string]any)
		if countryFilter != "" && getEffectiveNodeCountryCode(netMap) != countryFilter {
			continue
		}
		if networkFilter != "" && getEffectiveNodeNetworkType(netMap) != networkFilter {
			continue
		}
		if !matchesManualNodeQuery(item, itemTags, netMap, qParam) {
			continue
		}
		filtered = append(filtered, item)
	}

	pageSize := 24
	if rawPS := strings.TrimSpace(r.URL.Query().Get("pageSize")); rawPS != "" {
		if ps, convErr := strconv.Atoi(rawPS); convErr == nil {
			if ps == -1 {
				pageSize = -1
			} else if ps > 0 {
				if ps > 500 {
					ps = 500
				}
				pageSize = ps
			}
		}
	}

	filteredTotal := len(filtered)
	totalPages := 1
	if pageSize > 0 {
		totalPages = (filteredTotal + pageSize - 1) / pageSize
		if totalPages < 1 {
			totalPages = 1
		}
	}

	page := 1
	if rawPage := strings.TrimSpace(r.URL.Query().Get("page")); rawPage != "" {
		if p, convErr := strconv.Atoi(rawPage); convErr == nil && p > 0 {
			page = p
		}
	}
	if page > totalPages {
		page = totalPages
	}

	var pageSlice []map[string]any
	if pageSize == -1 {
		page = 1
		pageSlice = filtered
	} else {
		start := (page - 1) * pageSize
		if start >= filteredTotal {
			pageSlice = []map[string]any{}
		} else {
			end := start + pageSize
			if end > filteredTotal {
				end = filteredTotal
			}
			pageSlice = filtered[start:end]
		}
	}

	pageItems := attachManualNodesClientCompat(pageSlice)
	if pageItems == nil {
		pageItems = []map[string]any{}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"data": map[string]any{
			"items":         pageItems,
			"total":         len(prepared),
			"filteredTotal": filteredTotal,
			"page":          page,
			"pageSize":      pageSize,
			"totalPages":    totalPages,
			"tags":          tags,
			"facets": map[string]any{
				"protocols": protocols,
				"networks":  networks,
				"countries": countries,
			},
		},
	})
}
