package core

// CountryCatalogEntry defines canonical region/country metadata shared with the frontend.
type CountryCatalogEntry struct {
	Code               string   `json:"code"`
	Zh                 string   `json:"zh"`
	DisplayZh          string   `json:"displayZh,omitempty"`
	AltCodes           []string `json:"altCodes,omitempty"`
	TemplateCode       string   `json:"templateCode,omitempty"`
	SearchAliases      []string `json:"searchAliases,omitempty"`
	SearchCodes        []string `json:"searchCodes,omitempty"`
	IncludeInSearchMap bool     `json:"includeInSearchMap,omitempty"`
}

// CountryCatalogEntries holds the ordered canonical country catalog used by frontend node display, sorting, and search.
var CountryCatalogEntries = []CountryCatalogEntry{
	{Code: "HK", Zh: "香港", SearchAliases: []string{"HK"}, IncludeInSearchMap: true},
	{Code: "TW", Zh: "台湾", SearchAliases: []string{"臺灣"}, IncludeInSearchMap: true},
	{Code: "MO", Zh: "澳门"},
	{Code: "SG", Zh: "新加坡", SearchAliases: []string{"狮城"}, IncludeInSearchMap: true},
	{Code: "JP", Zh: "日本", IncludeInSearchMap: true},
	{Code: "US", Zh: "美国", SearchAliases: []string{"美國"}, SearchCodes: []string{"usa"}, IncludeInSearchMap: true},
	{Code: "KR", Zh: "韩国", SearchAliases: []string{"韓國"}, IncludeInSearchMap: true},
	{
		Code:               "GB",
		Zh:                 "英国",
		AltCodes:           []string{"UK"},
		TemplateCode:       "UK",
		SearchAliases:      []string{"英國"},
		SearchCodes:        []string{"uk"},
		IncludeInSearchMap: true,
	},
	{Code: "DE", Zh: "德国", SearchAliases: []string{"德國"}, IncludeInSearchMap: true},
	{Code: "FR", Zh: "法国", SearchAliases: []string{"法國"}, IncludeInSearchMap: true},
	{Code: "CA", Zh: "加拿大", IncludeInSearchMap: true},
	{Code: "AU", Zh: "澳大利亚", SearchAliases: []string{"澳洲", "澳大利亞"}, IncludeInSearchMap: true},
	{Code: "CN", Zh: "中国", SearchAliases: []string{"大陸", "内地"}, IncludeInSearchMap: true},
	{Code: "MY", Zh: "马来西亚", SearchAliases: []string{"馬來西亞"}, IncludeInSearchMap: true},
	{Code: "TH", Zh: "泰国", SearchAliases: []string{"泰國"}, IncludeInSearchMap: true},
	{Code: "VN", Zh: "越南", IncludeInSearchMap: true},
	{Code: "PH", Zh: "菲律宾", SearchAliases: []string{"菲律賓"}, IncludeInSearchMap: true},
	{Code: "ID", Zh: "印尼", SearchAliases: []string{"印度尼西亚"}, IncludeInSearchMap: true},
	{Code: "IN", Zh: "印度", IncludeInSearchMap: true},
	{Code: "PK", Zh: "巴基斯坦", IncludeInSearchMap: true},
	{Code: "BD", Zh: "孟加拉", DisplayZh: "孟加拉国", SearchAliases: []string{"孟加拉國"}, IncludeInSearchMap: true},
	{Code: "AE", Zh: "阿联酋", SearchAliases: []string{"阿聯酋"}, IncludeInSearchMap: true},
	{Code: "SA", Zh: "沙特", DisplayZh: "沙特阿拉伯", IncludeInSearchMap: true},
	{Code: "TR", Zh: "土耳其", IncludeInSearchMap: true},
	{Code: "RU", Zh: "俄罗斯", SearchAliases: []string{"俄羅斯"}, IncludeInSearchMap: true},
	{Code: "BR", Zh: "巴西", IncludeInSearchMap: true},
	{Code: "MX", Zh: "墨西哥", IncludeInSearchMap: true},
	{Code: "AR", Zh: "阿根廷", IncludeInSearchMap: true},
	{Code: "CL", Zh: "智利", IncludeInSearchMap: true},
	{Code: "ZA", Zh: "南非", IncludeInSearchMap: true},
	{Code: "EG", Zh: "埃及", IncludeInSearchMap: true},
	{Code: "NG", Zh: "尼日利亚", SearchAliases: []string{"尼日利亞"}, IncludeInSearchMap: true},
	{Code: "KE", Zh: "肯尼亚", SearchAliases: []string{"肯尼亞"}, IncludeInSearchMap: true},
	{Code: "IL", Zh: "以色列", IncludeInSearchMap: true},
	{Code: "IR", Zh: "伊朗", IncludeInSearchMap: true},
	{Code: "IQ", Zh: "伊拉克", IncludeInSearchMap: true},
	{Code: "UA", Zh: "乌克兰", SearchAliases: []string{"烏克蘭"}, IncludeInSearchMap: true},
	{Code: "PL", Zh: "波兰", SearchAliases: []string{"波蘭"}, IncludeInSearchMap: true},
	{Code: "CZ", Zh: "捷克", IncludeInSearchMap: true},
	{Code: "HU", Zh: "匈牙利", IncludeInSearchMap: true},
	{Code: "RO", Zh: "罗马尼亚", SearchAliases: []string{"羅馬尼亞"}, IncludeInSearchMap: true},
	{Code: "GR", Zh: "希腊", SearchAliases: []string{"希臘"}, IncludeInSearchMap: true},
	{Code: "PT", Zh: "葡萄牙", IncludeInSearchMap: true},
	{Code: "ES", Zh: "西班牙", IncludeInSearchMap: true},
	{Code: "IT", Zh: "意大利", IncludeInSearchMap: true},
	{Code: "NL", Zh: "荷兰", SearchAliases: []string{"荷蘭"}, IncludeInSearchMap: true},
	{Code: "BE", Zh: "比利时", SearchAliases: []string{"比利時"}, IncludeInSearchMap: true},
	{Code: "SE", Zh: "瑞典", IncludeInSearchMap: true},
	{Code: "NO", Zh: "挪威", IncludeInSearchMap: true},
	{Code: "DK", Zh: "丹麦", SearchAliases: []string{"丹麥"}, IncludeInSearchMap: true},
	{Code: "FI", Zh: "芬兰", SearchAliases: []string{"芬蘭"}, IncludeInSearchMap: true},
	{Code: "CH", Zh: "瑞士", IncludeInSearchMap: true},
	{Code: "AT", Zh: "奥地利", SearchAliases: []string{"奧地利"}, IncludeInSearchMap: true},
	{Code: "IE", Zh: "爱尔兰", SearchAliases: []string{"愛爾蘭"}, IncludeInSearchMap: true},
	{Code: "NZ", Zh: "新西兰", SearchAliases: []string{"紐西蘭"}, IncludeInSearchMap: true},
	{Code: "LU", Zh: "卢森堡"},
	{Code: "IS", Zh: "冰岛"},
	{Code: "EE", Zh: "爱沙尼亚"},
	{Code: "LV", Zh: "拉脱维亚"},
	{Code: "LT", Zh: "立陶宛"},
	{Code: "MD", Zh: "摩尔多瓦"},
	{Code: "KZ", Zh: "哈萨克斯坦"},
	{Code: "CO", Zh: "哥伦比亚"},
	{Code: "PE", Zh: "秘鲁"},
	{Code: "KH", Zh: "柬埔寨"},
	{Code: "MM", Zh: "缅甸"},
	{Code: "LA", Zh: "老挝"},
	{Code: "MN", Zh: "蒙古"},
	{Code: "NP", Zh: "尼泊尔"},
	{Code: "RS", Zh: "塞尔维亚"},
	{Code: "HR", Zh: "克罗地亚"},
	{Code: "SK", Zh: "斯洛伐克"},
	{Code: "SI", Zh: "斯洛文尼亚"},
	{Code: "CY", Zh: "塞浦路斯"},
	{Code: "MT", Zh: "马耳他"},
}

// FrontendGeoCatalogPayload is the canonical JSON schema generated for web/src/core/node/geo-catalog.generated.json.
type FrontendGeoCatalogPayload struct {
	Countries      []CountryCatalogEntry `json:"countries"`
	RegionEmoji    map[string]string     `json:"regionEmoji"`
	RegionKeywords []RegionKeywordEntry  `json:"regionKeywords"`
}

// FrontendGeoCatalog returns a copy of the canonical country catalog, region emoji table, and ordered region keywords for frontend codegen.
func FrontendGeoCatalog() FrontendGeoCatalogPayload {
	countries := make([]CountryCatalogEntry, 0, len(CountryCatalogEntries))
	for _, entry := range CountryCatalogEntries {
		cp := entry
		cp.AltCodes = append([]string(nil), entry.AltCodes...)
		cp.SearchAliases = append([]string(nil), entry.SearchAliases...)
		cp.SearchCodes = append([]string(nil), entry.SearchCodes...)
		countries = append(countries, cp)
	}
	emojis := make(map[string]string, len(RegionEmoji))
	for k, v := range RegionEmoji {
		emojis[k] = v
	}
	keywords := make([]RegionKeywordEntry, 0, len(regionKeywords))
	for _, entry := range regionKeywords {
		keywords = append(keywords, RegionKeywordEntry{
			Region:   entry.Region,
			Keywords: append([]string(nil), entry.Keywords...),
		})
	}
	return FrontendGeoCatalogPayload{
		Countries:      countries,
		RegionEmoji:    emojis,
		RegionKeywords: keywords,
	}
}
