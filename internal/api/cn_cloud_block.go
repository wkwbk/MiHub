package api

import (
	"context"
	"net"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/netutil"
)

// cnResidentialISPAsns lists mainland China consumer/residential/academic ISP ASNs
// that must never be misclassified as domestic cloud/IDC providers.
var cnResidentialISPAsns = map[string]struct{}{
	// China Telecom
	"AS4134": {}, "AS4809": {}, "AS4811": {}, "AS4812": {}, "AS4816": {}, "AS4835": {}, "AS134774": {}, "AS141998": {},
	// China Unicom
	"AS4837": {}, "AS9929": {}, "AS10099": {}, "AS17621": {}, "AS17622": {}, "AS17623": {}, "AS17816": {},
	// China Mobile
	"AS9808": {}, "AS24400": {}, "AS24444": {}, "AS24445": {}, "AS24547": {},
	"AS56040": {}, "AS56041": {}, "AS56042": {}, "AS56044": {}, "AS56046": {}, "AS56047": {}, "AS56048": {},
	// China Broadnet (广电) / Tietong / Great Wall
	"AS7641": {}, "AS139774": {}, "AS9394": {}, "AS17964": {},
	// CERNET (教育网) & CSTNET (科技网)
	"AS4538": {}, "AS7497": {},
	"AS24348": {}, "AS24349": {}, "AS24350": {}, "AS24351": {}, "AS24352": {},
	"AS24353": {}, "AS24354": {}, "AS24355": {}, "AS24356": {}, "AS24357": {},
	"AS24358": {}, "AS24359": {}, "AS24360": {}, "AS24361": {}, "AS24362": {},
	"AS24363": {}, "AS24364": {}, "AS24365": {}, "AS24366": {}, "AS24367": {},
	"AS24368": {}, "AS24369": {}, "AS24370": {}, "AS24371": {}, "AS24372": {},
}

// cnCloudProviderAsns lists major mainland China cloud, IDC, and security-probe ASNs.
var cnCloudProviderAsns = map[string]struct{}{
	// Tencent Cloud (腾讯云)
	"AS45090": {}, "AS132203": {}, "AS132591": {}, "AS133478": {}, "AS137876": {}, "AS139341": {},
	// Alibaba Cloud (阿里云)
	"AS37963": {}, "AS45102": {}, "AS45103": {}, "AS45104": {}, "AS24429": {}, "AS134963": {},
	// Huawei Cloud (华为云)
	"AS136907": {}, "AS55990": {}, "AS131444": {}, "AS136958": {},
	// Baidu Cloud (百度云)
	"AS38365": {}, "AS55967": {}, "AS38627": {},
	// ByteDance / Volcengine (字节跳动 / 火山引擎)
	"AS138699": {}, "AS137718": {}, "AS396986": {}, "AS140061": {},
	// JD Cloud (京东云)
	"AS138950": {}, "AS136195": {},
	// UCloud (优刻得)
	"AS135377": {}, "AS59077": {},
	// Kingsoft Cloud (金山云)
	"AS134419": {}, "AS133775": {},
	// NetEase (网易云)
	"AS45062": {}, "AS134810": {},
	// QingCloud / Qiniu (青云 / 七牛云)
	"AS137753": {}, "AS136165": {},
	// 21Vianet / Azure China (世纪互联)
	"AS58519": {}, "AS58520": {}, "AS58543": {}, "AS45086": {}, "AS4847": {},
	// SINNET / NWCD (AWS 中国)
	"AS58879": {}, "AS137712": {}, "AS137713": {},
	// Domestic CDN / IDC / Security vendors (网宿 / 蓝汛 / 白山云 / 360 / 奇安信等)
	"AS55960": {}, "AS38353": {}, "AS138949": {}, "AS134770": {},
	"AS132510": {}, "AS55992": {}, "AS58563": {},
}

var cnCloudProviderKeywords = []string{
	"tencent",
	"alibaba",
	"aliyun",
	"alicloud",
	"huawei cloud",
	"huaweicloud",
	"baidu",
	"bytedance",
	"volcengine",
	"jd cloud",
	"jingdong",
	"ucloud",
	"kingsoft",
	"qingcloud",
	"qiniu",
	"21vianet",
	"sinnet",
	"nwcd",
	"chinanetcenter",
	"wangsu",
	"baishan",
	"qihoo",
	"qianxin",
	"sangfor",
	"nsfocus",
	"cloud computing",
	"data center",
}

func normalizeASNToken(asn string) string {
	s := strings.ToUpper(strings.TrimSpace(asn))
	if s == "" {
		return ""
	}
	if fields := strings.Fields(s); len(fields) > 0 {
		s = fields[0]
	}
	if !strings.HasPrefix(s, "AS") {
		s = "AS" + s
	}
	return s
}

// isDomesticCloudGeo reports whether a GeoIP record belongs to a mainland China
// cloud provider or IDC (while exempting non-CN IPs and CN residential/academic ISPs).
func isDomesticCloudGeo(geo ipGeoInfo) bool {
	if !strings.EqualFold(strings.TrimSpace(geo.CountryCode), "CN") {
		return false
	}
	asn := normalizeASNToken(geo.ASN)
	if asn != "" {
		if _, isResidential := cnResidentialISPAsns[asn]; isResidential {
			return false
		}
		if _, isCloud := cnCloudProviderAsns[asn]; isCloud {
			return true
		}
	}
	combined := strings.ToLower(strings.TrimSpace(geo.ISP + " " + geo.Org))
	if combined == "" {
		return false
	}
	for _, kw := range cnCloudProviderKeywords {
		if strings.Contains(combined, kw) {
			return true
		}
	}
	return false
}

// isBlockedDomesticCloudIP checks whether clientIP belongs to a mainland China cloud/IDC IP.
// Uses the existing cached probeService GeoIP lookup with a short fail-open timeout.
func (rt *Router) isBlockedDomesticCloudIP(ctx context.Context, clientIP string) bool {
	if rt == nil || rt.probe == nil {
		return false
	}
	ip := strings.TrimSpace(clientIP)
	if ip == "" {
		return false
	}
	parsed := net.ParseIP(ip)
	if parsed == nil || netutil.IsPrivateOrReservedIP(parsed) {
		return false
	}
	lookupCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	geoMap := rt.probe.lookupIPGeoBatch(lookupCtx, map[string]struct{}{ip: {}}, false)
	geo, ok := geoMap[ip]
	if !ok {
		return false
	}
	return isDomesticCloudGeo(geo)
}
