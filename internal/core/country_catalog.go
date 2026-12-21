package core

import "strings"

// CountryCodeToFlag converts a 2-letter ISO country code (or "UK") to its regional indicator flag emoji.
func CountryCodeToFlag(code string) string {
	cc := strings.ToUpper(strings.TrimSpace(code))
	if cc == "UK" {
		cc = "GB"
	}
	if len(cc) != 2 || cc[0] < 'A' || cc[0] > 'Z' || cc[1] < 'A' || cc[1] > 'Z' {
		return ""
	}
	const offset = rune(0x1F1E6 - 'A')
	return string([]rune{rune(cc[0]) + offset, rune(cc[1]) + offset})
}

var countryCodeZhNames = map[string]string{
	"AD": "安道尔", "AE": "阿联酋", "AF": "阿富汗", "AG": "安提瓜和巴布达", "AI": "安圭拉",
	"AL": "阿尔巴尼亚", "AM": "亚美尼亚", "AO": "安哥拉", "AQ": "南极洲", "AR": "阿根廷",
	"AS": "美属萨摩亚", "AT": "奥地利", "AU": "澳大利亚", "AW": "阿鲁巴", "AX": "奥兰群岛",
	"AZ": "阿塞拜疆", "BA": "波黑", "BB": "巴巴多斯", "BD": "孟加拉国", "BE": "比利时",
	"BF": "布基纳法索", "BG": "保加利亚", "BH": "巴林", "BI": "布隆迪", "BJ": "贝宁",
	"BL": "圣巴泰勒米", "BM": "百慕大", "BN": "文莱", "BO": "玻利维亚", "BQ": "荷属加勒比",
	"BR": "巴西", "BS": "巴哈马", "BT": "不丹", "BV": "布韦岛", "BW": "博茨瓦纳",
	"BY": "白俄罗斯", "BZ": "伯利兹", "CA": "加拿大", "CC": "科科斯群岛", "CD": "刚果(金)",
	"CF": "中非", "CG": "刚果(布)", "CH": "瑞士", "CI": "科特迪瓦", "CK": "库克群岛",
	"CL": "智利", "CM": "喀麦隆", "CN": "中国", "CO": "哥伦比亚", "CR": "哥斯达黎加",
	"CU": "古巴", "CV": "佛得角", "CW": "库拉索", "CX": "圣诞岛", "CY": "塞浦路斯",
	"CZ": "捷克", "DE": "德国", "DJ": "吉布提", "DK": "丹麦", "DM": "多米尼克",
	"DO": "多米尼加", "DZ": "阿尔及利亚", "EC": "厄瓜多尔", "EE": "爱沙尼亚", "EG": "埃及",
	"EH": "西撒哈拉", "ER": "厄立特里亚", "ES": "西班牙", "ET": "埃塞俄比亚", "FI": "芬兰",
	"FJ": "斐济", "FK": "福克兰群岛", "FM": "密克罗尼西亚", "FO": "法罗群岛", "FR": "法国",
	"GA": "加蓬", "GB": "英国", "GD": "格林纳达", "GE": "格鲁吉亚", "GF": "法属圭亚那",
	"GG": "根西岛", "GH": "加纳", "GI": "直布罗陀", "GL": "格陵兰", "GM": "冈比亚",
	"GN": "几内亚", "GP": "瓜德罗普", "GQ": "赤道几内亚", "GR": "希腊", "GS": "南乔治亚",
	"GT": "危地马拉", "GU": "关岛", "GW": "几内亚比绍", "GY": "圭亚那", "HK": "香港",
	"HM": "赫德岛", "HN": "洪都拉斯", "HR": "克罗地亚", "HT": "海地", "HU": "匈牙利",
	"ID": "印尼", "IE": "爱尔兰", "IL": "以色列", "IM": "马恩岛", "IN": "印度",
	"IO": "英属印度洋领地", "IQ": "伊拉克", "IR": "伊朗", "IS": "冰岛", "IT": "意大利",
	"JE": "泽西岛", "JM": "牙买加", "JO": "约旦", "JP": "日本", "KE": "肯尼亚",
	"KG": "吉尔吉斯斯坦", "KH": "柬埔寨", "KI": "基里巴斯", "KM": "科摩罗", "KN": "圣基茨和尼维斯",
	"KP": "朝鲜", "KR": "韩国", "KW": "科威特", "KY": "开曼群岛", "KZ": "哈萨克斯坦",
	"LA": "老挝", "LB": "黎巴嫩", "LC": "圣卢西亚", "LI": "列支敦士登", "LK": "斯里兰卡",
	"LR": "利比里亚", "LS": "莱索托", "LT": "立陶宛", "LU": "卢森堡", "LV": "拉脱维亚",
	"LY": "利比亚", "MA": "摩洛哥", "MC": "摩纳哥", "MD": "摩尔多瓦", "ME": "黑山",
	"MF": "法属圣马丁", "MG": "马达加斯加", "MH": "马绍尔群岛", "MK": "北马其顿", "ML": "马里",
	"MM": "缅甸", "MN": "蒙古", "MO": "澳门", "MP": "北马里亚纳群岛", "MQ": "马提尼克",
	"MR": "毛里塔尼亚", "MS": "蒙特塞拉特", "MT": "马耳他", "MU": "毛里求斯", "MV": "马尔代夫",
	"MW": "马拉维", "MX": "墨西哥", "MY": "马来西亚", "MZ": "莫桑比克", "NA": "纳米比亚",
	"NC": "新喀里多尼亚", "NE": "尼日尔", "NF": "诺福克岛", "NG": "尼日利亚", "NI": "尼加拉瓜",
	"NL": "荷兰", "NO": "挪威", "NP": "尼泊尔", "NR": "瑙鲁", "NU": "纽埃",
	"NZ": "新西兰", "OM": "阿曼", "PA": "巴拿马", "PE": "秘鲁", "PF": "法属波利尼西亚",
	"PG": "巴布亚新几内亚", "PH": "菲律宾", "PK": "巴基斯坦", "PL": "波兰", "PM": "圣皮埃尔和密克隆",
	"PN": "皮特凯恩群岛", "PR": "波多黎各", "PS": "巴勒斯坦", "PT": "葡萄牙", "PW": "帕劳",
	"PY": "巴拉圭", "QA": "卡塔尔", "RE": "留尼汪", "RO": "罗马尼亚", "RS": "塞尔维亚",
	"RU": "俄罗斯", "RW": "卢旺达", "SA": "沙特阿拉伯", "SB": "所罗门群岛", "SC": "塞舌尔",
	"SD": "苏丹", "SE": "瑞典", "SG": "新加坡", "SH": "圣赫勒拿", "SI": "斯洛文尼亚",
	"SJ": "斯瓦尔巴", "SK": "斯洛伐克", "SL": "塞拉利昂", "SM": "圣马力诺", "SN": "塞内加尔",
	"SO": "索马里", "SR": "苏里南", "SS": "南苏丹", "ST": "圣多美和普林西比", "SV": "萨尔瓦多",
	"SX": "荷属圣马丁", "SY": "叙利亚", "SZ": "斯威士兰", "TC": "特克斯和凯科斯群岛", "TD": "乍得",
	"TF": "法属南部领地", "TG": "多哥", "TH": "泰国", "TJ": "塔吉克斯坦", "TK": "托克劳",
	"TL": "东帝汶", "TM": "土库曼斯坦", "TN": "突尼斯", "TO": "汤加", "TR": "土耳其",
	"TT": "特立尼达和多巴哥", "TV": "图瓦卢", "TW": "台湾", "TZ": "坦桑尼亚", "UA": "乌克兰",
	"UG": "乌干达", "UK": "英国", "UM": "美国本土外小岛屿", "US": "美国", "UY": "乌拉圭",
	"UZ": "乌兹别克斯坦", "VA": "梵蒂冈", "VC": "圣文森特和格林纳丁斯", "VE": "委内瑞拉", "VG": "英属维尔京群岛",
	"VI": "美属维尔京群岛", "VN": "越南", "VU": "瓦努阿图", "WF": "瓦利斯和富图纳", "WS": "萨摩亚",
	"XK": "科索沃", "YE": "也门", "YT": "马约特", "ZA": "南非", "ZM": "赞比亚",
	"ZW": "津巴布韦",
}

// CountryCodeToChineseName resolves a 2-letter ISO country code to its Chinese display name.
func CountryCodeToChineseName(code string) string {
	return countryCodeZhNames[strings.ToUpper(strings.TrimSpace(code))]
}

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
