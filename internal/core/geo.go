package core

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
)

type regionKeywordEntry struct {
	Region   string
	Keywords []string
}

// Exact ordered copy of REGION_KEYWORDS from packages/core/src/node/geo-utils.ts.
var regionKeywords = []regionKeywordEntry{
	{"香港", []string{"HK", "HKG", "HKT", "香港", "Hong Kong", "HongKong"}},
	{"台湾", []string{"TW", "TPE", "台湾", "台北", "Taiwan", "Taipei"}},
	{"新加坡", []string{"SG", "SIN", "新加坡", "Singapore"}},
	{"日本", []string{"JP", "JPN", "NRT", "HND", "KIX", "FUK", "东京", "大阪", "日本", "Japan", "Tokyo", "Osaka", "Fukuoka", "Yokohama"}},
	{"美国", []string{"US", "USA", "LAX", "SFO", "SEA", "JFK", "NYC", "ORD", "DFW", "IAD", "美国", "United States", "America", "Los Angeles", "New York", "San Francisco", "Seattle", "Chicago", "洛杉矶", "纽约", "旧金山", "西雅图", "芝加哥"}},
	{"朝鲜", []string{"KP", "PRK", "朝鲜", "北朝鲜", "平壤", "North Korea", "DPRK", "Pyongyang"}},
	{"韩国", []string{"KR", "KOR", "ICN", "韩国", "首尔", "Korea", "Seoul"}},
	{"英国", []string{"UK", "GB", "LHR", "LGW", "LON", "英国", "Britain", "London", "Manchester", "伦敦", "曼彻斯特"}},
	{"德国", []string{"DE", "DEU", "FRA", "MUC", "德国", "Germany", "Frankfurt", "Berlin", "Munich", "法兰克福", "柏林", "慕尼黑"}},
	{"法国", []string{"FR", "CDG", "ORY", "法国", "France", "Paris", "Lyon", "Marseille", "巴黎", "里昂", "马赛"}},
	{"加拿大", []string{"CA", "CAN", "YVR", "YYZ", "加拿大", "Canada", "Toronto", "Vancouver", "Montreal", "多伦多", "温哥华", "蒙特利尔"}},
	{"澳大利亚", []string{"AU", "AUS", "SYD", "MEL", "BNE", "PER", "澳大利亚", "Australia", "Sydney", "Melbourne", "Brisbane", "Perth", "悉尼", "墨尔本", "布里斯班", "珀斯"}},
	{"荷兰", []string{"NL", "NLD", "AMS", "荷兰", "Netherlands", "Amsterdam", "Rotterdam", "阿姆斯特丹", "鹿特丹"}},
	{"俄罗斯", []string{"RU", "RUS", "SVO", "DME", "俄罗斯", "Russia", "Moscow", "Saint Petersburg", "莫斯科", "圣彼得堡"}},
	{"印度", []string{"IN", "IND", "BOM", "DEL", "BLR", "印度", "India", "Mumbai", "Delhi", "Bangalore", "孟买", "德里", "班加罗尔"}},
	{"土耳其", []string{"TR", "TUR", "IST", "土耳其", "Turkey", "Istanbul", "Ankara", "伊斯坦布尔", "安卡拉"}},
	{"孟加拉", []string{"BD", "BGD", "DAC", "孟加拉", "孟加拉国", "Bangladesh", "Dhaka", "达卡"}},
	{"巴基斯坦", []string{"PK", "PAK", "ISB", "LHE", "巴基斯坦", "Pakistan", "Islamabad", "Lahore", "伊斯兰堡", "拉合尔"}},
	{"马来西亚", []string{"MY", "MYS", "KUL", "马来西亚", "Malaysia", "Kuala Lumpur", "吉隆坡"}},
	{"泰国", []string{"TH", "THA", "BKK", "泰国", "Thailand", "Bangkok", "Pattaya", "曼谷", "芭提雅"}},
	{"越南", []string{"VN", "VNM", "SGN", "HAN", "越南", "Vietnam", "Ho Chi Minh City", "Hanoi", "胡志明市", "河内"}},
	{"菲律宾", []string{"PH", "PHL", "MNL", "CEB", "菲律宾", "Philippines", "Manila", "Cebu", "马尼拉", "宿务"}},
	{"印尼", []string{"ID", "IDN", "CGK", "印尼", "印度尼西亚", "Indonesia", "Jakarta", "Surabaya", "Bandung", "雅加达", "泗水", "万隆"}},
	{"文莱", []string{"BN", "BRN", "BWN", "文莱", "Brunei", "Bandar Seri Begawan", "斯里巴加湾市"}},
	{"柬埔寨", []string{"KH", "KHM", "PNH", "柬埔寨", "Cambodia", "Phnom Penh", "金边"}},
	{"老挝", []string{"LA", "LAO", "VTE", "老挝", "Laos", "Vientiane", "万象"}},
	{"缅甸", []string{"MM", "MMR", "RGN", "缅甸", "Myanmar", "Burma", "Yangon", "Rangoon", "仰光"}},
	{"瑞士", []string{"CH", "CHE", "ZRH", "GVA", "瑞士", "Switzerland", "Zurich", "Geneva", "苏黎世", "日内瓦"}},
	{"意大利", []string{"IT", "ITA", "FCO", "MXP", "意大利", "Italy", "Rome", "Milan", "Naples", "罗马", "米兰", "那不勒斯"}},
	{"西班牙", []string{"ES", "ESP", "MAD", "BCN", "西班牙", "Spain", "Madrid", "Barcelona", "马德里", "巴塞罗那"}},
	{"巴西", []string{"BR", "BRA", "GRU", "GIG", "巴西", "Brazil", "São Paulo", "Rio de Janeiro", "圣保罗", "里约"}},
	{"阿根廷", []string{"AR", "ARG", "EZE", "阿根廷", "Argentina", "Buenos Aires", "布宜诺斯艾利斯"}},
	{"墨西哥", []string{"MX", "MEX", "墨西哥", "Mexico", "Mexico City", "墨西哥城"}},
	{"哥伦比亚", []string{"CO", "COL", "BOG", "哥伦比亚", "Colombia", "Bogota", "Bogotá", "波哥大"}},
	{"秘鲁", []string{"PE", "PER", "LIM", "秘鲁", "Peru", "Lima", "利马"}},
	{"南非", []string{"ZA", "ZAF", "JNB", "CPT", "南非", "South Africa", "Johannesburg", "Cape Town", "约翰内斯堡", "开普敦"}},
	{"埃及", []string{"EG", "EGY", "CAI", "埃及", "Egypt", "Cairo", "开罗"}},
	{"以色列", []string{"IL", "ISR", "TLV", "以色列", "Israel", "Tel Aviv", "Jerusalem", "特拉维夫", "耶路撒冷"}},
	{"阿联酋", []string{"AE", "ARE", "DXB", "AUH", "阿联酋", "UAE", "Dubai", "Abu Dhabi", "Sharjah", "迪拜", "阿布扎比", "沙迦"}},
	{"阿曼", []string{"OM", "OMN", "MCT", "阿曼", "Oman", "Muscat", "马斯喀特"}},
	{"沙特", []string{"SA", "SAU", "RUH", "JED", "沙特", "Saudi Arabia", "Riyadh", "Jeddah", "利雅得", "吉达"}},
	{"波兰", []string{"PL", "POL", "WAW", "波兰", "Poland", "Warsaw", "Krakow", "华沙", "克拉科夫"}},
	{"捷克", []string{"CZ", "CZE", "PRG", "捷克", "Czech Republic", "Prague", "布拉格"}},
	{"匈牙利", []string{"HU", "HUN", "BUD", "匈牙利", "Hungary", "Budapest", "布达佩斯"}},
	{"罗马尼亚", []string{"RO", "ROU", "OTP", "罗马尼亚", "Romania", "Bucharest", "布加勒斯特"}},
	{"保加利亚", []string{"BG", "BGR", "SOF", "保加利亚", "Bulgaria", "Sofia", "索非亚"}},
	{"希腊", []string{"GR", "GRC", "ATH", "希腊", "Greece", "Athens", "Thessaloniki", "雅典", "塞萨洛尼基"}},
	{"葡萄牙", []string{"PT", "PRT", "LIS", "葡萄牙", "Portugal", "Lisbon", "Porto", "里斯本", "波尔图"}},
	{"瑞典", []string{"SE", "SWE", "ARN", "瑞典", "Sweden", "Stockholm", "Gothenburg", "斯德哥尔摩", "哥德堡"}},
	{"挪威", []string{"NO", "NOR", "OSL", "挪威", "Norway", "Oslo", "Bergen", "奥斯陆", "卑尔根"}},
	{"丹麦", []string{"DK", "DNK", "CPH", "丹麦", "Denmark", "Copenhagen", "Aarhus", "哥本哈根", "奥胡斯"}},
	{"芬兰", []string{"FI", "FIN", "HEL", "芬兰", "Finland", "Helsinki", "赫尔辛基"}},
	{"奥地利", []string{"AT", "AUT", "VIE", "奥地利", "Austria", "Vienna", "Salzburg", "维也纳", "萨尔茨堡"}},
	{"爱尔兰", []string{"IE", "IRL", "DUB", "爱尔兰", "Ireland", "Dublin", "都柏林"}},
	{"冰岛", []string{"IS", "ISL", "KEF", "冰岛", "Iceland", "Reykjavik", "雷克雅未克"}},
	{"卢森堡", []string{"LU", "LUX", "卢森堡", "Luxembourg", "Luxembourg City", "卢森堡市"}},
	{"马耳他", []string{"MT", "MLT", "MLA", "马耳他", "Malta", "Valletta", "瓦莱塔"}},
	{"斯洛伐克", []string{"SK", "SVK", "BTS", "斯洛伐克", "Slovakia", "Bratislava", "布拉迪斯拉发"}},
	{"斯洛文尼亚", []string{"SI", "SVN", "LJU", "斯洛文尼亚", "Slovenia", "Ljubljana", "卢布尔雅那"}},
	{"克罗地亚", []string{"HR", "HRV", "ZAG", "克罗地亚", "Croatia", "Zagreb", "萨格勒布"}},
	{"拉脱维亚", []string{"LV", "LVA", "RIX", "拉脱维亚", "Latvia", "Riga", "里加"}},
	{"立陶宛", []string{"LT", "LTU", "VNO", "立陶宛", "Lithuania", "Vilnius", "维尔纽斯"}},
	{"爱沙尼亚", []string{"EE", "EST", "TLL", "爱沙尼亚", "Estonia", "Tallinn", "塔林"}},
	{"塞浦路斯", []string{"CY", "CYP", "LCA", "塞浦路斯", "Cyprus", "Nicosia", "尼科西亚"}},
	{"列支敦士登", []string{"LI", "LIE", "列支敦士登", "Liechtenstein", "Vaduz", "瓦杜兹"}},
	{"阿尔巴尼亚", []string{"AL", "ALB", "TIA", "阿尔巴尼亚", "Albania", "Tirana", "地拉那"}},
	{"安道尔", []string{"AD", "AND", "安道尔", "Andorra", "Andorra la Vella", "安道尔城"}},
	{"白俄罗斯", []string{"BY", "BLR", "MSQ", "白俄罗斯", "Belarus", "Minsk", "明斯克"}},
	{"波黑", []string{"BA", "BIH", "SJJ", "波黑", "波斯尼亚", "Bosnia", "Bosnia and Herzegovina", "Sarajevo", "萨拉热窝"}},
	{"摩尔多瓦", []string{"MD", "MDA", "KIV", "摩尔多瓦", "Moldova", "Chisinau", "Chișinău", "基希讷乌"}},
	{"摩纳哥", []string{"MC", "MCO", "摩纳哥", "Monaco", "Monte Carlo", "蒙特卡洛"}},
	{"黑山", []string{"ME", "MNE", "TGD", "黑山", "Montenegro", "Podgorica", "波德戈里察"}},
	{"北马其顿", []string{"MK", "MKD", "SKP", "北马其顿", "North Macedonia", "Macedonia", "Skopje", "斯科普里"}},
	{"塞尔维亚", []string{"RS", "SRB", "BEG", "塞尔维亚", "Serbia", "Belgrade", "贝尔格莱德"}},
	{"乌克兰", []string{"UA", "UKR", "KBP", "乌克兰", "Ukraine", "Kyiv", "Kiev", "基辅"}},
	{"科索沃", []string{"XK", "XKS", "PRN", "科索沃", "Kosovo", "Pristina", "普里什蒂纳"}},
	{"圣马力诺", []string{"SM", "SMR", "圣马力诺", "San Marino"}},
	{"梵蒂冈", []string{"VA", "VAT", "梵蒂冈", "Vatican", "Vatican City", "梵蒂冈城"}},
	{"格鲁吉亚", []string{"GE", "GEO", "TBS", "格鲁吉亚", "Georgia", "Tbilisi", "第比利斯"}},
	{"亚美尼亚", []string{"AM", "ARM", "EVN", "亚美尼亚", "Armenia", "Yerevan", "埃里温"}},
	{"阿塞拜疆", []string{"AZ", "AZE", "GYD", "阿塞拜疆", "Azerbaijan", "Baku", "巴库"}},
	{"比利时", []string{"BE", "BEL", "BRU", "比利时", "Belgium", "Brussels", "安特卫普", "布鲁塞尔", "Antwerp"}},
	{"南乔治亚和南桑威奇群岛", []string{"南乔治亚和南桑威奇群岛", "South Georgia & South Sandwich Islands"}},
	{"赫德岛和麦克唐纳群岛", []string{"赫德岛和麦克唐纳群岛", "Heard & McDonald Islands"}},
	{"圣皮埃尔和密克隆群岛", []string{"圣皮埃尔和密克隆群岛", "St. Pierre & Miquelon"}},
	{"圣文森特和格林纳丁斯", []string{"圣文森特和格林纳丁斯", "St. Vincent & Grenadines"}},
	{"科科斯（基林）群岛", []string{"科科斯（基林）群岛", "Cocos (Keeling) Islands"}},
	{"特克斯和凯科斯群岛", []string{"特克斯和凯科斯群岛", "Turks & Caicos Islands"}},
	{"美国本土外小岛屿", []string{"美国本土外小岛屿", "U.S. Outlying Islands"}},
	{"圣多美和普林西比", []string{"圣多美和普林西比", "São Tomé & Príncipe"}},
	{"斯瓦尔巴和扬马延", []string{"斯瓦尔巴和扬马延", "Svalbard & Jan Mayen"}},
	{"特立尼达和多巴哥", []string{"特立尼达和多巴哥", "Trinidad & Tobago"}},
	{"安提瓜和巴布达", []string{"安提瓜和巴布达", "Antigua & Barbuda"}},
	{"巴布亚新几内亚", []string{"巴布亚新几内亚", "Papua New Guinea"}},
	{"北马里亚纳群岛", []string{"北马里亚纳群岛", "Northern Mariana Islands"}},
	{"法属波利尼西亚", []string{"法属波利尼西亚", "French Polynesia"}},
	{"美属维尔京群岛", []string{"美属维尔京群岛", "U.S. Virgin Islands"}},
	{"圣基茨和尼维斯", []string{"圣基茨和尼维斯", "St. Kitts & Nevis"}},
	{"瓦利斯和富图纳", []string{"瓦利斯和富图纳", "Wallis & Futuna"}},
	{"英属维尔京群岛", []string{"英属维尔京群岛", "British Virgin Islands"}},
	{"英属印度洋领地", []string{"英属印度洋领地", "British Indian Ocean Territory"}},
	{"法属南部领地", []string{"法属南部领地", "French Southern Territories"}},
	{"荷属加勒比区", []string{"荷属加勒比区", "Caribbean Netherlands"}},
	{"吉尔吉斯斯坦", []string{"吉尔吉斯斯坦", "Kyrgyzstan"}},
	{"密克罗尼西亚", []string{"密克罗尼西亚", "Micronesia"}},
	{"皮特凯恩群岛", []string{"皮特凯恩群岛", "Pitcairn Islands"}},
	{"乌兹别克斯坦", []string{"乌兹别克斯坦", "Uzbekistan"}},
	{"新喀里多尼亚", []string{"新喀里多尼亚", "New Caledonia"}},
	{"阿尔及利亚", []string{"阿尔及利亚", "Algeria"}},
	{"埃塞俄比亚", []string{"埃塞俄比亚", "Ethiopia"}},
	{"布基纳法索", []string{"布基纳法索", "Burkina Faso"}},
	{"赤道几内亚", []string{"赤道几内亚", "Equatorial Guinea"}},
	{"厄立特里亚", []string{"厄立特里亚", "Eritrea"}},
	{"法属圭亚那", []string{"法属圭亚那", "French Guiana"}},
	{"法属圣马丁", []string{"法属圣马丁", "St. Martin"}},
	{"福克兰群岛", []string{"福克兰群岛", "Falkland Islands"}},
	{"刚果（布）", []string{"刚果（布）", "Congo-Brazzaville", "刚果布", "Brazzaville"}},
	{"刚果（金）", []string{"刚果（金）", "DR Congo", "刚果金", "Congo-Kinshasa", "Kinshasa"}},
	{"哥斯达黎加", []string{"哥斯达黎加", "Costa Rica"}},
	{"哈萨克斯坦", []string{"哈萨克斯坦", "Kazakhstan"}},
	{"荷属圣马丁", []string{"荷属圣马丁", "Sint Maarten"}},
	{"几内亚比绍", []string{"几内亚比绍", "Guinea-Bissau"}},
	{"马达加斯加", []string{"马达加斯加", "Madagascar"}},
	{"马绍尔群岛", []string{"马绍尔群岛", "Marshall Islands"}},
	{"毛里塔尼亚", []string{"毛里塔尼亚", "Mauritania"}},
	{"美属萨摩亚", []string{"美属萨摩亚", "American Samoa"}},
	{"蒙特塞拉特", []string{"蒙特塞拉特", "Montserrat"}},
	{"圣巴泰勒米", []string{"圣巴泰勒米", "St. Barthélemy"}},
	{"所罗门群岛", []string{"所罗门群岛", "Solomon Islands"}},
	{"塔吉克斯坦", []string{"塔吉克斯坦", "Tajikistan"}},
	{"土库曼斯坦", []string{"土库曼斯坦", "Turkmenistan"}},
	{"中非共和国", []string{"中非共和国", "Central African Republic"}},
	{"奥兰群岛", []string{"奥兰群岛", "Åland Islands"}},
	{"巴巴多斯", []string{"巴巴多斯", "Barbados"}},
	{"巴勒斯坦", []string{"巴勒斯坦", "Palestine", "巴勒斯坦领土"}},
	{"波多黎各", []string{"波多黎各", "Puerto Rico"}},
	{"玻利维亚", []string{"玻利维亚", "Bolivia"}},
	{"博茨瓦纳", []string{"博茨瓦纳", "Botswana"}},
	{"多米尼加", []string{"多米尼加", "Dominican Republic", "Dominican", "多米尼加共和国"}},
	{"多米尼克", []string{"多米尼克", "Dominica"}},
	{"厄瓜多尔", []string{"厄瓜多尔", "Ecuador"}},
	{"法罗群岛", []string{"法罗群岛", "Faroe Islands"}},
	{"格林纳达", []string{"格林纳达", "Grenada"}},
	{"瓜德罗普", []string{"瓜德罗普", "Guadeloupe"}},
	{"洪都拉斯", []string{"洪都拉斯", "Honduras"}},
	{"基里巴斯", []string{"基里巴斯", "Kiribati"}},
	{"津巴布韦", []string{"津巴布韦", "Zimbabwe"}},
	{"开曼群岛", []string{"开曼群岛", "Cayman Islands"}},
	{"科特迪瓦", []string{"科特迪瓦", "Cote d'Ivoire", "Ivory Coast"}},
	{"库克群岛", []string{"库克群岛", "Cook Islands"}},
	{"利比里亚", []string{"利比里亚", "Liberia"}},
	{"马尔代夫", []string{"马尔代夫", "Maldives"}},
	{"马提尼克", []string{"马提尼克", "Martinique"}},
	{"毛里求斯", []string{"毛里求斯", "Mauritius"}},
	{"莫桑比克", []string{"莫桑比克", "Mozambique"}},
	{"纳米比亚", []string{"纳米比亚", "Namibia"}},
	{"尼加拉瓜", []string{"尼加拉瓜", "Nicaragua"}},
	{"尼日利亚", []string{"尼日利亚", "Nigeria"}},
	{"诺福克岛", []string{"诺福克岛", "Norfolk Island"}},
	{"萨尔瓦多", []string{"萨尔瓦多", "El Salvador"}},
	{"塞拉利昂", []string{"塞拉利昂", "Sierra Leone"}},
	{"塞内加尔", []string{"塞内加尔", "Senegal"}},
	{"圣赫勒拿", []string{"圣赫勒拿", "St. Helena"}},
	{"圣卢西亚", []string{"圣卢西亚", "St. Lucia"}},
	{"斯里兰卡", []string{"斯里兰卡", "Sri Lanka"}},
	{"斯威士兰", []string{"斯威士兰", "Eswatini"}},
	{"坦桑尼亚", []string{"坦桑尼亚", "Tanzania"}},
	{"瓦努阿图", []string{"瓦努阿图", "Vanuatu"}},
	{"危地马拉", []string{"危地马拉", "Guatemala"}},
	{"委内瑞拉", []string{"委内瑞拉", "Venezuela"}},
	{"西撒哈拉", []string{"西撒哈拉", "Western Sahara"}},
	{"直布罗陀", []string{"直布罗陀", "Gibraltar"}},
	{"阿富汗", []string{"阿富汗", "Afghanistan"}},
	{"阿鲁巴", []string{"阿鲁巴", "Aruba"}},
	{"安哥拉", []string{"安哥拉", "Angola"}},
	{"安圭拉", []string{"安圭拉", "Anguilla"}},
	{"巴哈马", []string{"巴哈马", "Bahamas"}},
	{"巴拉圭", []string{"巴拉圭", "Paraguay"}},
	{"巴拿马", []string{"巴拿马", "Panama"}},
	{"百慕大", []string{"百慕大", "Bermuda"}},
	{"伯利兹", []string{"伯利兹", "Belize"}},
	{"布隆迪", []string{"布隆迪", "Burundi"}},
	{"布韦岛", []string{"布韦岛", "Bouvet Island"}},
	{"东帝汶", []string{"东帝汶", "Timor-Leste"}},
	{"佛得角", []string{"佛得角", "Cape Verde"}},
	{"冈比亚", []string{"冈比亚", "Gambia"}},
	{"格陵兰", []string{"格陵兰", "Greenland"}},
	{"根西岛", []string{"根西岛", "Guernsey"}},
	{"圭亚那", []string{"圭亚那", "Guyana"}},
	{"吉布提", []string{"吉布提", "Djibouti"}},
	{"几内亚", []string{"几内亚", "Guinea"}},
	{"喀麦隆", []string{"喀麦隆", "Cameroon"}},
	{"卡塔尔", []string{"卡塔尔", "Qatar"}},
	{"科摩罗", []string{"科摩罗", "Comoros"}},
	{"科威特", []string{"科威特", "Kuwait"}},
	{"肯尼亚", []string{"肯尼亚", "Kenya"}},
	{"库拉索", []string{"库拉索", "Curaçao"}},
	{"莱索托", []string{"莱索托", "Lesotho"}},
	{"黎巴嫩", []string{"黎巴嫩", "Lebanon"}},
	{"利比亚", []string{"利比亚", "Libya"}},
	{"留尼汪", []string{"留尼汪", "Réunion"}},
	{"卢旺达", []string{"卢旺达", "Rwanda"}},
	{"马恩岛", []string{"马恩岛", "Isle of Man"}},
	{"马拉维", []string{"马拉维", "Malawi"}},
	{"马约特", []string{"马约特", "Mayotte"}},
	{"摩洛哥", []string{"摩洛哥", "Morocco"}},
	{"南极洲", []string{"南极洲", "Antarctica"}},
	{"南苏丹", []string{"南苏丹", "South Sudan"}},
	{"尼泊尔", []string{"尼泊尔", "Nepal"}},
	{"尼日尔", []string{"尼日尔", "Niger"}},
	{"萨摩亚", []string{"萨摩亚", "Samoa"}},
	{"塞舌尔", []string{"塞舌尔", "Seychelles"}},
	{"圣诞岛", []string{"圣诞岛", "Christmas Island"}},
	{"苏里南", []string{"苏里南", "Suriname"}},
	{"索马里", []string{"索马里", "Somalia"}},
	{"突尼斯", []string{"突尼斯", "Tunisia"}},
	{"图瓦卢", []string{"图瓦卢", "Tuvalu"}},
	{"托克劳", []string{"托克劳", "Tokelau"}},
	{"乌干达", []string{"乌干达", "Uganda"}},
	{"乌拉圭", []string{"乌拉圭", "Uruguay"}},
	{"新西兰", []string{"新西兰", "New Zealand"}},
	{"叙利亚", []string{"叙利亚", "Syria"}},
	{"牙买加", []string{"牙买加", "Jamaica"}},
	{"伊拉克", []string{"伊拉克", "Iraq"}},
	{"赞比亚", []string{"赞比亚", "Zambia"}},
	{"泽西岛", []string{"泽西岛"}},
	{"澳门", []string{"澳门", "Macao", "Macau", "澳門", "中国澳门特别行政区"}},
	{"巴林", []string{"巴林", "Bahrain"}},
	{"贝宁", []string{"贝宁", "Benin"}},
	{"不丹", []string{"不丹", "Bhutan"}},
	{"多哥", []string{"多哥", "Togo"}},
	{"斐济", []string{"斐济", "Fiji"}},
	{"古巴", []string{"古巴", "Cuba"}},
	{"关岛", []string{"关岛", "Guam"}},
	{"海地", []string{"海地", "Haiti"}},
	{"加纳", []string{"加纳", "Ghana"}},
	{"加蓬", []string{"加蓬", "Gabon"}},
	{"马里", []string{"马里", "Mali"}},
	{"蒙古", []string{"蒙古", "Mongolia"}},
	{"瑙鲁", []string{"瑙鲁", "Nauru"}},
	{"纽埃", []string{"纽埃", "Niue"}},
	{"帕劳", []string{"帕劳", "Palau"}},
	{"苏丹", []string{"苏丹", "Sudan"}},
	{"汤加", []string{"汤加", "Tonga"}},
	{"也门", []string{"也门", "Yemen"}},
	{"伊朗", []string{"伊朗", "Iran"}},
	{"约旦", []string{"约旦", "Jordan"}},
	{"乍得", []string{"乍得", "Chad"}},
	{"智利", []string{"智利", "Chile"}},
	{"中国", []string{"中国", "China", "PRC"}},
}

// RegionEmoji maps region names to flag emojis verbatim from region-emoji.ts.
var RegionEmoji = map[string]string{
	"香港":           "🇭🇰",
	"台湾":           "🇨🇳",
	"新加坡":          "🇸🇬",
	"日本":           "🇯🇵",
	"美国":           "🇺🇸",
	"朝鲜":           "🇰🇵",
	"韩国":           "🇰🇷",
	"英国":           "🇬🇧",
	"德国":           "🇩🇪",
	"法国":           "🇫🇷",
	"加拿大":          "🇨🇦",
	"澳大利亚":         "🇦🇺",
	"荷兰":           "🇳🇱",
	"俄罗斯":          "🇷🇺",
	"印度":           "🇮🇳",
	"土耳其":          "🇹🇷",
	"孟加拉":          "🇧🇩",
	"巴基斯坦":         "🇵🇰",
	"马来西亚":         "🇲🇾",
	"泰国":           "🇹🇭",
	"越南":           "🇻🇳",
	"菲律宾":          "🇵🇭",
	"印尼":           "🇮🇩",
	"文莱":           "🇧🇳",
	"柬埔寨":          "🇰🇭",
	"老挝":           "🇱🇦",
	"缅甸":           "🇲🇲",
	"瑞士":           "🇨🇭",
	"意大利":          "🇮🇹",
	"西班牙":          "🇪🇸",
	"巴西":           "🇧🇷",
	"阿根廷":          "🇦🇷",
	"墨西哥":          "🇲🇽",
	"哥伦比亚":         "🇨🇴",
	"秘鲁":           "🇵🇪",
	"南非":           "🇿🇦",
	"埃及":           "🇪🇬",
	"以色列":          "🇮🇱",
	"阿联酋":          "🇦🇪",
	"阿曼":           "🇴🇲",
	"沙特":           "🇸🇦",
	"波兰":           "🇵🇱",
	"捷克":           "🇨🇿",
	"匈牙利":          "🇭🇺",
	"罗马尼亚":         "🇷🇴",
	"保加利亚":         "🇧🇬",
	"希腊":           "🇬🇷",
	"葡萄牙":          "🇵🇹",
	"瑞典":           "🇸🇪",
	"挪威":           "🇳🇴",
	"丹麦":           "🇩🇰",
	"芬兰":           "🇫🇮",
	"奥地利":          "🇦🇹",
	"爱尔兰":          "🇮🇪",
	"冰岛":           "🇮🇸",
	"卢森堡":          "🇱🇺",
	"马耳他":          "🇲🇹",
	"斯洛伐克":         "🇸🇰",
	"斯洛文尼亚":        "🇸🇮",
	"克罗地亚":         "🇭🇷",
	"拉脱维亚":         "🇱🇻",
	"立陶宛":          "🇱🇹",
	"爱沙尼亚":         "🇪🇪",
	"塞浦路斯":         "🇨🇾",
	"列支敦士登":        "🇱🇮",
	"阿尔巴尼亚":        "🇦🇱",
	"安道尔":          "🇦🇩",
	"白俄罗斯":         "🇧🇾",
	"波黑":           "🇧🇦",
	"摩尔多瓦":         "🇲🇩",
	"摩纳哥":          "🇲🇨",
	"黑山":           "🇲🇪",
	"北马其顿":         "🇲🇰",
	"塞尔维亚":         "🇷🇸",
	"乌克兰":          "🇺🇦",
	"科索沃":          "🇽🇰",
	"圣马力诺":         "🇸🇲",
	"梵蒂冈":          "🇻🇦",
	"格鲁吉亚":         "🇬🇪",
	"亚美尼亚":         "🇦🇲",
	"阿塞拜疆":         "🇦🇿",
	"比利时":          "🇧🇪",
	"南乔治亚和南桑威奇群岛":  "🇬🇸",
	"赫德岛和麦克唐纳群岛":   "🇭🇲",
	"圣皮埃尔和密克隆群岛":   "🇵🇲",
	"圣文森特和格林纳丁斯":   "🇻🇨",
	"科科斯（基林）群岛":    "🇨🇨",
	"特克斯和凯科斯群岛":    "🇹🇨",
	"美国本土外小岛屿":     "🇺🇲",
	"圣多美和普林西比":     "🇸🇹",
	"斯瓦尔巴和扬马延":     "🇸🇯",
	"特立尼达和多巴哥":     "🇹🇹",
	"安提瓜和巴布达":      "🇦🇬",
	"巴布亚新几内亚":      "🇵🇬",
	"北马里亚纳群岛":      "🇲🇵",
	"法属波利尼西亚":      "🇵🇫",
	"美属维尔京群岛":      "🇻🇮",
	"圣基茨和尼维斯":      "🇰🇳",
	"瓦利斯和富图纳":      "🇼🇫",
	"英属维尔京群岛":      "🇻🇬",
	"英属印度洋领地":      "🇮🇴",
	"法属南部领地":       "🇹🇫",
	"荷属加勒比区":       "🇧🇶",
	"吉尔吉斯斯坦":       "🇰🇬",
	"密克罗尼西亚":       "🇫🇲",
	"皮特凯恩群岛":       "🇵🇳",
	"乌兹别克斯坦":       "🇺🇿",
	"新喀里多尼亚":       "🇳🇨",
	"阿尔及利亚":        "🇩🇿",
	"埃塞俄比亚":        "🇪🇹",
	"布基纳法索":        "🇧🇫",
	"赤道几内亚":        "🇬🇶",
	"厄立特里亚":        "🇪🇷",
	"法属圭亚那":        "🇬🇫",
	"法属圣马丁":        "🇲🇫",
	"福克兰群岛":        "🇫🇰",
	"刚果（布）":        "🇨🇬",
	"刚果（金）":        "🇨🇩",
	"哥斯达黎加":        "🇨🇷",
	"哈萨克斯坦":        "🇰🇿",
	"荷属圣马丁":        "🇸🇽",
	"几内亚比绍":        "🇬🇼",
	"马达加斯加":        "🇲🇬",
	"马绍尔群岛":        "🇲🇭",
	"毛里塔尼亚":        "🇲🇷",
	"美属萨摩亚":        "🇦🇸",
	"蒙特塞拉特":        "🇲🇸",
	"圣巴泰勒米":        "🇧🇱",
	"所罗门群岛":        "🇸🇧",
	"塔吉克斯坦":        "🇹🇯",
	"土库曼斯坦":        "🇹🇲",
	"中非共和国":        "🇨🇫",
	"奥兰群岛":         "🇦🇽",
	"巴巴多斯":         "🇧🇧",
	"巴勒斯坦":         "🇵🇸",
	"波多黎各":         "🇵🇷",
	"玻利维亚":         "🇧🇴",
	"博茨瓦纳":         "🇧🇼",
	"多米尼加":         "🇩🇴",
	"多米尼克":         "🇩🇲",
	"厄瓜多尔":         "🇪🇨",
	"法罗群岛":         "🇫🇴",
	"格林纳达":         "🇬🇩",
	"瓜德罗普":         "🇬🇵",
	"洪都拉斯":         "🇭🇳",
	"基里巴斯":         "🇰🇮",
	"津巴布韦":         "🇿🇼",
	"开曼群岛":         "🇰🇾",
	"科特迪瓦":         "🇨🇮",
	"库克群岛":         "🇨🇰",
	"利比里亚":         "🇱🇷",
	"马尔代夫":         "🇲🇻",
	"马提尼克":         "🇲🇶",
	"毛里求斯":         "🇲🇺",
	"莫桑比克":         "🇲🇿",
	"纳米比亚":         "🇳🇦",
	"尼加拉瓜":         "🇳🇮",
	"尼日利亚":         "🇳🇬",
	"诺福克岛":         "🇳🇫",
	"萨尔瓦多":         "🇸🇻",
	"塞拉利昂":         "🇸🇱",
	"塞内加尔":         "🇸🇳",
	"圣赫勒拿":         "🇸🇭",
	"圣卢西亚":         "🇱🇨",
	"斯里兰卡":         "🇱🇰",
	"斯威士兰":         "🇸🇿",
	"坦桑尼亚":         "🇹🇿",
	"瓦努阿图":         "🇻🇺",
	"危地马拉":         "🇬🇹",
	"委内瑞拉":         "🇻🇪",
	"西撒哈拉":         "🇪🇭",
	"直布罗陀":         "🇬🇮",
	"阿富汗":          "🇦🇫",
	"阿鲁巴":          "🇦🇼",
	"安哥拉":          "🇦🇴",
	"安圭拉":          "🇦🇮",
	"巴哈马":          "🇧🇸",
	"巴拉圭":          "🇵🇾",
	"巴拿马":          "🇵🇦",
	"百慕大":          "🇧🇲",
	"伯利兹":          "🇧🇿",
	"布隆迪":          "🇧🇮",
	"布韦岛":          "🇧🇻",
	"东帝汶":          "🇹🇱",
	"佛得角":          "🇨🇻",
	"冈比亚":          "🇬🇲",
	"格陵兰":          "🇬🇱",
	"根西岛":          "🇬🇬",
	"圭亚那":          "🇬🇾",
	"吉布提":          "🇩🇯",
	"几内亚":          "🇬🇳",
	"喀麦隆":          "🇨🇲",
	"卡塔尔":          "🇶🇦",
	"科摩罗":          "🇰🇲",
	"科威特":          "🇰🇼",
	"肯尼亚":          "🇰🇪",
	"库拉索":          "🇨🇼",
	"莱索托":          "🇱🇸",
	"黎巴嫩":          "🇱🇧",
	"利比亚":          "🇱🇾",
	"留尼汪":          "🇷🇪",
	"卢旺达":          "🇷🇼",
	"马恩岛":          "🇮🇲",
	"马拉维":          "🇲🇼",
	"马约特":          "🇾🇹",
	"摩洛哥":          "🇲🇦",
	"南极洲":          "🇦🇶",
	"南苏丹":          "🇸🇸",
	"尼泊尔":          "🇳🇵",
	"尼日尔":          "🇳🇪",
	"萨摩亚":          "🇼🇸",
	"塞舌尔":          "🇸🇨",
	"圣诞岛":          "🇨🇽",
	"苏里南":          "🇸🇷",
	"索马里":          "🇸🇴",
	"突尼斯":          "🇹🇳",
	"图瓦卢":          "🇹🇻",
	"托克劳":          "🇹🇰",
	"乌干达":          "🇺🇬",
	"乌拉圭":          "🇺🇾",
	"新西兰":          "🇳🇿",
	"叙利亚":          "🇸🇾",
	"牙买加":          "🇯🇲",
	"伊拉克":          "🇮🇶",
	"赞比亚":          "🇿🇲",
	"泽西岛":          "🇯🇪",
	"澳门":           "🇲🇴",
	"巴林":           "🇧🇭",
	"贝宁":           "🇧🇯",
	"不丹":           "🇧🇹",
	"多哥":           "🇹🇬",
	"斐济":           "🇫🇯",
	"古巴":           "🇨🇺",
	"关岛":           "🇬🇺",
	"海地":           "🇭🇹",
	"加纳":           "🇬🇭",
	"加蓬":           "🇬🇦",
	"马里":           "🇲🇱",
	"蒙古":           "🇲🇳",
	"瑙鲁":           "🇳🇷",
	"纽埃":           "🇳🇺",
	"帕劳":           "🇵🇼",
	"苏丹":           "🇸🇩",
	"汤加":           "🇹🇴",
	"也门":           "🇾🇪",
	"伊朗":           "🇮🇷",
	"约旦":           "🇯🇴",
	"乍得":           "🇹🇩",
	"智利":           "🇨🇱",
	"中国":           "🇨🇳",
	"其他":           "🌍",
}

func isASCIIAlpha(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func isShortASCIIWord(s string) bool {
	if len(s) == 0 || len(s) > 3 {
		return false
	}
	for i := 0; i < len(s); i++ {
		if !isASCIIAlpha(s[i]) {
			return false
		}
	}
	return true
}

// ExtractNodeRegion identifies region name matching JS geo-utils.ts behavior exactly.
func ExtractNodeRegion(nodeName string) string {
	if nodeName == "" {
		return "其他"
	}
	normalized := strings.ToLower(nodeName)
	for _, entry := range regionKeywords {
		for _, kw := range entry.Keywords {
			lowerKW := strings.ToLower(kw)
			if isShortASCIIWord(lowerKW) {
				idx := strings.Index(normalized, lowerKW)
				if idx != -1 {
					letterBefore := idx > 0 && isASCIIAlpha(normalized[idx-1])
					afterPos := idx + len(lowerKW)
					letterAfter := afterPos < len(normalized) && isASCIIAlpha(normalized[afterPos])
					if !letterBefore && !letterAfter {
						return entry.Region
					}
				}
			} else if strings.Contains(normalized, lowerKW) {
				return entry.Region
			}
		}
	}
	return "其他"
}

// GetRegionEmoji returns the flag emoji for a region name.
func GetRegionEmoji(region string) string {
	if emoji, ok := RegionEmoji[region]; ok {
		return emoji
	}
	if region == "其他" || region == "" {
		return "🌍"
	}
	return ""
}

var (
	multiplierRe = regexp.MustCompile(`(?i)(?:^|\s|[\[(x])([0-9]+(?:\.[0-9]+)?)(?:\s*倍|x|X)(?:\s|$|[\])])`)
	tagRe        = regexp.MustCompile(`(?:\[|\(|#|\s)([a-zA-Z0-9_-]+)(?:\]|\)|\s|$)`)
	emojiFlagRe  = regexp.MustCompile(`[\x{1F1E6}-\x{1F1FF}]{2}`)
	bracketRe    = regexp.MustCompile(`[\[\]()#]`)
)

// ExtractNodeMetadata parses region, flag, multiplier, tags, and clean name from node name.
func ExtractNodeMetadata(name string) NodeIRMetadata {
	if name == "" {
		return NodeIRMetadata{
			OriginalName: "",
			CleanName:    "",
			Multiplier:   1.0,
			Tags:         []string{},
			Region:       "其他",
			Flag:         "",
		}
	}

	cleanName := name
	multiplier := 1.0
	if m := multiplierRe.FindStringSubmatch(name); len(m) > 1 {
		if f, err := strconv.ParseFloat(m[1], 64); err == nil {
			multiplier = f
		}
		cleanName = strings.TrimSpace(strings.Replace(cleanName, m[0], " ", 1))
	}

	flag := emojiFlagRe.FindString(name)
	region := ExtractNodeRegion(name)
	autoFlag := flag
	if autoFlag == "" {
		autoFlag = GetRegionEmoji(region)
	}

	// Emulate JS while ((tMatch = TAG_REGEX.exec(name)) !== null) including JS zero-width / overlapping match nuance:
	// Note TAG_REGEX starts at '['/'('/'#'/'\s' and ends at ']'/')'/'\s'/$, so after a match ending with space,
	// Go FindAllStringSubmatch doesn't overlap the trailing delimiter! Match JS exec behavior with manual index walk.
	tags := make([]string, 0)
	seenTags := make(map[string]bool)
	pos := 0
	for pos <= len(name) {
		loc := tagRe.FindStringSubmatchIndex(name[pos:])
		if loc == nil {
			break
		}
		tag := name[pos+loc[2] : pos+loc[3]]
		if !digitsOnlyRe.MatchString(tag) && len(tag) > 2 && !seenTags[tag] {
			seenTags[tag] = true
			tags = append(tags, tag)
		}
		advance := loc[1]
		if advance == 0 {
			pos++
		} else {
			pos += advance
		}
	}

	cleanName = emojiFlagRe.ReplaceAllString(cleanName, "")
	cleanName = bracketRe.ReplaceAllString(cleanName, "")
	cleanName = multiSpaceRe.ReplaceAllString(cleanName, " ")
	cleanName = strings.TrimSpace(cleanName)
	if cleanName == "" {
		cleanName = name
	}

	return NodeIRMetadata{
		OriginalName: name,
		CleanName:    cleanName,
		Multiplier:   multiplier,
		Region:       region,
		Flag:         autoFlag,
		Tags:         tags,
	}
}

// DetectNodeProtocol identifies and normalizes the scheme of a proxy URL.
func DetectNodeProtocol(rawURL string) string {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return "unknown"
	}
	m := schemeMatchRe.FindStringSubmatch(trimmed)
	if len(m) < 2 {
		return "unknown"
	}
	scheme := strings.ToLower(m[1])
	switch scheme {
	case "hy2":
		return "hysteria2"
	case "hy":
		return "hysteria"
	case "socks", "socks5-tls":
		return "socks5"
	case "wg":
		return "wireguard"
	case "mieru":
		return "mierus"
	default:
		if scheme == "naive" || strings.HasPrefix(scheme, "naive+") {
			return "naive"
		}
		return scheme
	}
}

var remarksQueryRe = regexp.MustCompile(`[?&](?:remarks|des|remark)=([^&#]+)`)
var ssrBracketPortRe = regexp.MustCompile(`^:(\d+):`)
var trailingSlashPortRe = regexp.MustCompile(`/\d+$`)

func parseHostPortRawString(value string) (server, port string) {
	seg := value
	if seg == "" {
		return "", ""
	}
	if cut := strings.IndexAny(seg, "/?#"); cut != -1 {
		seg = seg[:cut]
	}
	if strings.HasPrefix(seg, "[") {
		if cb := strings.IndexByte(seg, ']'); cb != -1 {
			srv := seg[1:cb]
			after := seg[cb+1:]
			if strings.HasPrefix(after, ":") {
				return srv, strings.SplitN(after[1:], "/", 2)[0]
			}
			return srv, ""
		}
	}
	parts := strings.Split(seg, ":")
	if len(parts) >= 2 {
		return parts[0], strings.SplitN(parts[1], "/", 2)[0]
	}
	return seg, ""
}

// ParseNodeInfo extracts protocol, decoded name, region, server, and port matching geo-utils.ts parseNodeInfo.
func ParseNodeInfo(nodeURL string) ParsedNodeInfo {
	if nodeURL == "" {
		return ParsedNodeInfo{Protocol: "unknown", Name: "未命名节点", Region: "其他", URL: nodeURL}
	}
	protocol := "unknown"
	if m := schemeMatchRe.FindStringSubmatch(nodeURL); len(m) > 1 {
		protocol = strings.ToLower(m[1])
	}

	nodeName := ""
	if hIdx := strings.LastIndexByte(nodeURL, '#'); hIdx != -1 {
		nodeName = JSDecodeURIComponent(nodeURL[hIdx+1:])
	}
	if nodeName == "" {
		if pm := remarksQueryRe.FindStringSubmatch(nodeURL); len(pm) > 1 && pm[1] != "" {
			nodeName = JSDecodeURIComponent(pm[1])
		}
	}
	if nodeName == "" {
		withoutProto := nodeURL
		if idx := strings.Index(nodeURL, "://"); idx != -1 {
			withoutProto = nodeURL[idx+3:]
		}
		parts := strings.FieldsFunc(withoutProto, func(r rune) bool {
			return r == ':' || r == '@' || r == '?' || r == '#'
		})
		if len(parts) > 0 && parts[0] != "" {
			nodeName = parts[0]
		} else {
			nodeName = "未命名节点"
		}
	}
	nodeName = strings.ReplaceAll(nodeName, "🇹🇼", "🇨🇳")

	var server, port string
	switch protocol {
	case "vmess":
		b64 := strings.SplitN(strings.SplitN(nodeURL[len("vmess://"):], "#", 2)[0], "?", 2)[0]
		b64 = strings.TrimSpace(b64)
		if at := strings.LastIndexByte(b64, '@'); at != -1 {
			server, port = parseHostPortRawString(b64[at+1:])
		} else if b64 != "" {
			if raw, err := Base64ToUTF8(b64); err == nil {
				var cfg map[string]any
				if json.Unmarshal([]byte(raw), &cfg) == nil && cfg != nil {
					server = anyToString(firstNonNil(cfg["add"], cfg["host"]))
					port = anyToString(cfg["port"])
					if ps := anyToString(cfg["ps"]); ps != "" {
						nodeName = ps
					}
				}
			}
		}
	case "ss":
		body := nodeURL[5:]
		if h := strings.IndexByte(body, '#'); h != -1 {
			body = body[:h]
		}
		if q := strings.IndexByte(body, '?'); q != -1 {
			body = body[:q]
		}
		serverPart := body
		if at := strings.LastIndexByte(body, '@'); at != -1 {
			serverPart = body[at+1:]
		} else if dec, err := DecodeAtobNormalized(body); err == nil && strings.ContainsRune(dec, '@') {
			serverPart = dec[strings.LastIndexByte(dec, '@')+1:]
		}
		server, port = parseHostPortRawString(serverPart)
	case "ssr":
		payload := nodeURL[6:]
		if h := strings.IndexByte(payload, '#'); h != -1 {
			payload = payload[:h]
		}
		if q := strings.IndexByte(payload, '?'); q != -1 {
			payload = payload[:q]
		}
		if dec, err := Base64ToUTF8(payload); err == nil {
			if strings.HasPrefix(dec, "[") {
				if cb := strings.IndexByte(dec, ']'); cb != -1 {
					server = dec[1:cb]
					if pm := ssrBracketPortRe.FindStringSubmatch(dec[cb+1:]); len(pm) > 1 {
						port = pm[1]
					}
				}
			} else {
				cp := strings.Split(dec, ":")
				if len(cp) >= 2 {
					server, port = cp[0], cp[1]
				}
			}
			paramStart := -1
			if sq := strings.Index(dec, "/?"); sq != -1 {
				paramStart = sq + 2
			} else if q := strings.IndexByte(dec, '?'); q != -1 {
				paramStart = q + 1
			}
			if paramStart != -1 {
				qp := ParseQueryString(dec[paramStart:])
				if rem := qp.GetOr("remarks"); rem != "" {
					if rDec := Base64DecodeString(rem); strings.TrimSpace(rDec) != "" {
						nodeName = strings.TrimSpace(rDec)
					}
				}
			}
		}
	case "wireguard":
		body := nodeURL[len("wireguard://"):]
		if h := strings.IndexByte(body, '#'); h != -1 {
			nodeName = JSDecodeURIComponent(body[h+1:])
			body = body[:h]
		}
		if at := strings.LastIndexByte(body, '@'); at != -1 {
			sp := strings.SplitN(body[at+1:], "?", 2)[0]
			server, port = parseHostPortRawString(sp)
		}
	case "v2rayn":
		if dec := DecodeV2raynNodeURL(nodeURL); dec != nil {
			if inner := anyToString(firstNonNil(dec.Config["Protocol"], dec.Config["protocol"], dec.Protocol)); inner != "" {
				protocol = strings.ToLower(inner)
			}
			if rem := anyToString(dec.Config["Remarks"]); rem != "" {
				nodeName = strings.ReplaceAll(rem, "🇹🇼", "🇨🇳")
			} else {
				nodeName = protocol + " 节点"
			}
			server = anyToString(dec.Config["Address"])
			port = anyToString(dec.Config["Port"])
		} else {
			nodeName = "v2rayn 节点"
		}
	default:
		if idx := strings.Index(nodeURL, "://"); idx != -1 {
			body := nodeURL[idx+3:]
			if h := strings.IndexByte(body, '#'); h != -1 {
				body = body[:h]
			}
			rawQuery := ""
			if q := strings.IndexByte(body, '?'); q != -1 {
				rawQuery = body[q+1:]
				body = body[:q]
			}
			sp := body
			at := strings.LastIndexByte(body, '@')
			if at != -1 {
				sp = body[at+1:]
			} else if protocol == "vless" && len(body) > 20 {
				if dec, err := Base64ToUTF8(body); err == nil && strings.ContainsRune(dec, '@') {
					sp = dec[strings.LastIndexByte(dec, '@')+1:]
				}
			}
			if strings.HasPrefix(sp, "[") {
				if cb := strings.IndexByte(sp, ']'); cb != -1 {
					server = sp[1:cb]
					after := sp[cb+1:]
					if strings.HasPrefix(after, ":") {
						port = strings.SplitN(after[1:], "/", 2)[0]
					}
				}
			} else {
				parts := strings.Split(sp, ":")
				if len(parts) >= 2 {
					server = parts[0]
					port = strings.SplitN(parts[1], "/", 2)[0]
				} else if len(parts) == 1 && parts[0] != "" {
					server = strings.SplitN(parts[0], "/", 2)[0]
				}
			}
			if port == "" && (protocol == "mierus" || protocol == "mieru") && rawQuery != "" {
				qpPort := strings.TrimSpace(ParseQueryString(rawQuery).GetOr("port"))
				if digitsOnlyRe.MatchString(qpPort) {
					port = qpPort
				}
			}
		}
	}

	return ParsedNodeInfo{
		Protocol: protocol,
		Name:     nodeName,
		Region:   ExtractNodeRegion(nodeName),
		Server:   server,
		Port:     port,
		URL:      nodeURL,
	}
}

// CalculateRegionStats aggregates node counts per detected region.
func CalculateRegionStats(nodes []string) map[string]int {
	stats := make(map[string]int)
	for _, n := range nodes {
		info := ParseNodeInfo(n)
		stats[info.Region]++
	}
	return stats
}
