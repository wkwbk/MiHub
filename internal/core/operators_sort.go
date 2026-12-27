package core

import (
	"math"
	"strconv"
	"strings"

	"github.com/dlclark/regexp2"
	"golang.org/x/text/collate"
	"golang.org/x/text/language"
)

func buildRegionCodeToZhMap() map[string]string {
	m := make(map[string]string)
	for _, entry := range regionKeywords {
		for _, kw := range entry.Keywords {
			code := strings.TrimSpace(kw)
			if asciiCode23Re.MatchString(code) {
				upper := strings.ToUpper(code)
				if _, exists := m[upper]; !exists {
					m[upper] = entry.Region
				}
			}
		}
	}
	if gb, ok := m["GB"]; ok {
		if _, exists := m["UK"]; !exists {
			m["UK"] = gb
		}
	}
	return m
}

func buildZhToCodeMap() map[string]string {
	m := make(map[string]string)
	for _, entry := range regionKeywords {
		for _, kw := range entry.Keywords {
			code := strings.TrimSpace(kw)
			if asciiCode23Re.MatchString(code) {
				m[entry.Region] = strings.ToUpper(code)
				break
			}
		}
	}
	return m
}

func toRegionCode(zhRegion string) string {
	region := strings.TrimSpace(zhRegion)
	if region == "" {
		return ""
	}
	if asciiCode23Re.MatchString(region) {
		return strings.ToUpper(region)
	}
	if code, ok := regionZhToCode[region]; ok {
		return code
	}
	return region
}

func toRegionZh(value string) string {
	region := strings.TrimSpace(value)
	if region == "" {
		return ""
	}
	if hasCJKRe.MatchString(region) {
		return region
	}
	if zh, ok := regionCodeToZh[strings.ToUpper(region)]; ok {
		return zh
	}
	return region
}

func EnsureRegionInfo(r *NodeRecord, enableEmoji bool) *NodeRecord {
	if r == nil || r.RegionZh != "" {
		return r
	}
	regionZh := ExtractNodeRegion(r.Name)
	var regionCode string
	if r.ExtraFields != nil {
		if rc := anyToString(r.ExtraFields["regionCode"]); rc != "" {
			regionCode = rc
		}
		if rz := anyToString(r.ExtraFields["regionZh"]); rz != "" {
			regionZh = rz
		}
	}
	if regionZh == "其他" && r.Server != "" {
		regionZh = ExtractNodeRegion(r.Server)
	}
	if regionCode == "" {
		regionCode = toRegionCode(regionZh)
	}
	emoji := ""
	if enableEmoji {
		emoji = GetRegionEmoji(regionZh)
	}
	cp := *r
	cp.Region = regionCode
	cp.RegionZh = regionZh
	cp.RegionCode = regionCode
	cp.Emoji = emoji
	return &cp
}

func MakeComparator(keys []OperatorSortKey, nameIgnoreEmoji bool) func(a, b *NodeRecord) int {
	customOrderMaps := make([]map[string]int, len(keys))
	type compiledRegex struct {
		re    *regexp2.Regexp
		index int
	}
	customRegexLists := make([][]compiledRegex, len(keys))
	regexCaches := make([]map[string]int, len(keys))

	for i, k := range keys {
		if k.Key == "regex" {
			var list []compiledRegex
			for idx, rawItem := range k.CustomOrder {
				var pat, rawFlags string
				switch tv := rawItem.(type) {
				case string:
					pat = strings.TrimSpace(tv)
					rawFlags = "i"
				case map[string]any:
					pat = strings.TrimSpace(anyToString(tv["pattern"]))
					rawFlags = anyToString(tv["flags"])
					if rawFlags == "" {
						rawFlags = "i"
					}
				}
				if pat == "" || !IsSafeUserRegexPattern(pat, 512) {
					continue
				}
				fl := strings.ReplaceAll(strings.ReplaceAll(rawFlags, "g", ""), "y", "")
				if re, err := CompileUserRegex(pat, fl); err == nil {
					list = append(list, compiledRegex{re: re, index: idx})
				}
			}
			customRegexLists[i] = list
			if len(list) > 0 {
				regexCaches[i] = make(map[string]int)
			}
			continue
		}

		var orderStrs []string
		if len(k.CustomOrder) > 0 {
			for _, item := range k.CustomOrder {
				orderStrs = append(orderStrs, anyToString(item))
			}
		} else if k.Key == "region" {
			orderStrs = defaultSortRegionOrder
		} else if k.Key == "protocol" {
			orderStrs = defaultSortProtocolOrder
		}
		if len(orderStrs) > 0 {
			m := make(map[string]int, len(orderStrs))
			for idx, s := range orderStrs {
				m[s] = idx
			}
			customOrderMaps[i] = m
		}
	}

	collator := collate.New(language.Und, collate.Numeric, collate.Loose)
	cmpStr := func(a, b string) int {
		return collator.CompareString(a, b)
	}
	cmpNum := func(a, b string) int {
		an, okA := anyToFiniteFloat(a)
		bn, okB := anyToFiniteFloat(b)
		if !okA && !okB {
			return 0
		}
		if !okA {
			return 1
		}
		if !okB {
			return -1
		}
		if an < bn {
			return -1
		}
		if an > bn {
			return 1
		}
		return 0
	}
	cmpIP := func(a, b string) int {
		ma := ipv4StrictRe.FindStringSubmatch(a)
		mb := ipv4StrictRe.FindStringSubmatch(b)
		if ma != nil && mb != nil {
			for idx := 1; idx <= 4; idx++ {
				ai, _ := strconv.Atoi(ma[idx])
				bi, _ := strconv.Atoi(mb[idx])
				if ai != bi {
					if ai < bi {
						return -1
					}
					return 1
				}
			}
			return 0
		}
		if ma != nil {
			return -1
		}
		if mb != nil {
			return 1
		}
		return cmpStr(a, b)
	}

	getRegexIdx := func(name string, keyIdx int, list []compiledRegex) int {
		cache := regexCaches[keyIdx]
		if cache != nil {
			if c, ok := cache[name]; ok {
				return c
			}
		}
		matchedIdx := math.MaxInt
		for _, item := range list {
			if UserRegexMatch(item.re, name) {
				matchedIdx = item.index
				break
			}
		}
		if cache != nil {
			cache[name] = matchedIdx
		}
		return matchedIdx
	}

	return func(ra, rb *NodeRecord) int {
		for i, k := range keys {
			if k.Key == "" {
				continue
			}
			order := 1
			if strings.EqualFold(k.Order, "desc") {
				order = -1
			}
			orderMap := customOrderMaps[i]

			switch k.Key {
			case "regex":
				list := customRegexLists[i]
				if len(list) == 0 {
					continue
				}
				raIdx := getRegexIdx(ra.Name, i, list)
				rbIdx := getRegexIdx(rb.Name, i, list)
				if raIdx != rbIdx {
					if raIdx < rbIdx {
						return -1
					}
					return 1
				}
				continue
			case "name":
				va, vb := ra.Name, rb.Name
				if nameIgnoreEmoji {
					va = stripSingleLeadingEmoji(va)
					vb = stripSingleLeadingEmoji(vb)
				}
				if c := cmpStr(va, vb); c != 0 {
					return c * order
				}
				continue
			case "region":
				va := ra.RegionZh
				if va == "" {
					va = ra.Region
				}
				vb := rb.RegionZh
				if vb == "" {
					vb = rb.Region
				}
				if orderMap != nil {
					ia, okA := orderMap[va]
					if !okA {
						ia = math.MaxInt
					}
					ib, okB := orderMap[vb]
					if !okB {
						ib = math.MaxInt
					}
					if ia != ib {
						if ia < ib {
							return -1 * order
						}
						return 1 * order
					}
				}
				if c := cmpStr(va, vb); c != 0 {
					return c * order
				}
				continue
			case "tag":
				var ta, tb string
				if len(ra.Tags) > 0 {
					ta = ra.Tags[0]
				} else {
					ta = ra.Tag
				}
				if len(rb.Tags) > 0 {
					tb = rb.Tags[0]
				} else {
					tb = rb.Tag
				}
				if c := cmpStr(ta, tb); c != 0 {
					return c * order
				}
				continue
			case "port":
				if c := cmpNum(ra.Port, rb.Port); c != 0 {
					return c * order
				}
				continue
			case "server":
				if c := cmpIP(ra.Server, rb.Server); c != 0 {
					return c * order
				}
				continue
			default:
				va := recordFieldString(ra, k.Key)
				vb := recordFieldString(rb, k.Key)
				if orderMap != nil {
					ia, okA := orderMap[va]
					if !okA {
						ia = math.MaxInt
					}
					ib, okB := orderMap[vb]
					if !okB {
						ib = math.MaxInt
					}
					if ia != ib {
						if ia < ib {
							return -1 * order
						}
						return 1 * order
					}
				}
				if c := cmpStr(va, vb); c != 0 {
					return c * order
				}
			}
		}
		return 0
	}
}

func recordFieldString(r *NodeRecord, key string) string {
	switch key {
	case "protocol":
		return r.Protocol
	case "name":
		return r.Name
	case "region":
		return r.Region
	case "regionZh":
		return r.RegionZh
	case "server":
		return r.Server
	case "port":
		return r.Port
	}
	if r.ExtraFields != nil {
		return anyToString(r.ExtraFields[key])
	}
	return ""
}
