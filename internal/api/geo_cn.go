package api

import (
	"bytes"
	"context"
	"encoding/json"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/wkwbk/MiHub/internal/netutil"
	"golang.org/x/text/encoding/simplifiedchinese"
)

const (
	defaultPconlineEndpoint = "https://whois.pconline.com.cn/ipJson.jsp"
	defaultIPCNBaseURL      = "https://ip.cn/ip"
	cnLocationCachePrefix   = "client_ip_cn_loc:"
	cnLocationCacheTTL      = 24 * time.Hour
	cnLocationFetchTimeout  = 2500 * time.Millisecond
)

var (
	ipcnTableLocRegex       = regexp.MustCompile(`(?is)所在地理位置[\s\S]*?<td[^>]*>[\s\S]*?<span[^>]*>\s*([^<]+?)\s*</span>`)
	ipcnDescriptionLocRegex = regexp.MustCompile(`(?i)<meta\s+name=["']description["']\s+content=["'][^"']*?归属地为[：:]\s*([^，,"'<]+?)(?:，|提供|["'])`)
	ipcnCarrierSuffixRegex  = regexp.MustCompile(`(?i)(?:移动|联通|电信|電信|广电|廣電|铁通|鐵通|教育网|教育網|宽带|寬帶|通信|通訊|网络|網絡|阿里云|腾讯云|华为云|百度云|金山云|天翼云|移动云|联通云|BGP|IDC)$`)
)

type cnIPLocation struct {
	Region string `json:"region,omitempty"`
	City   string `json:"city,omitempty"`
}

func (s *probeService) configureCNLocationTestHooks(pconlineEp, ipcnEp string) {
	s.cnLocationTestOverride = true
	s.cnPconlineEndpoint = pconlineEp
	s.cnIPCNEndpoint = ipcnEp
}

// lookupClientIPGeo resolves client IP geolocation using ip-api as the base source
// and refines mainland China IPv4 province/city via domestic databases while preserving ASN/ISP.
func (s *probeService) lookupClientIPGeo(ctx context.Context, clientIP, cfCountry string) (ipGeoInfo, bool) {
	parsed := net.ParseIP(strings.TrimSpace(clientIP))
	if parsed == nil || netutil.IsPrivateOrReservedIP(parsed) {
		return ipGeoInfo{}, false
	}
	ip := parsed.String()
	isIPv4 := false
	if v4 := parsed.To4(); v4 != nil {
		ip = v4.String()
		isIPv4 = true
	}

	var geo ipGeoInfo
	var hasGeo bool

	baseCtx, baseCancel := context.WithTimeout(ctx, 3*time.Second)
	geoMap := s.lookupIPGeoBatch(baseCtx, map[string]struct{}{ip: {}}, false)
	baseCancel()
	if g, ok := geoMap[ip]; ok && hasGeoFields(g) {
		geo = g
		hasGeo = true
	}

	cfCC := strings.TrimSpace(cfCountry)
	if geo.CountryCode == "" && cfCC != "" {
		geo.CountryCode = cfCC
		hasGeo = true
	}

	if strings.EqualFold(strings.TrimSpace(geo.CountryCode), "CN") && isIPv4 {
		if cnLoc, ok := s.lookupCNLocation(ctx, ip); ok && (cnLoc.Region != "" || cnLoc.City != "") {
			// Overwrite both Region and City together so province-only results clear bogus ip-api city/street names.
			geo.Region = cnLoc.Region
			geo.City = cnLoc.City
			hasGeo = true
		}
	}

	return geo, hasGeo
}

func hasGeoFields(g ipGeoInfo) bool {
	return g.Country != "" || g.CountryCode != "" || g.Region != "" || g.City != "" || g.ISP != "" || g.Org != "" || g.ASN != ""
}

func (s *probeService) lookupCNLocation(ctx context.Context, ip string) (cnIPLocation, bool) {
	cacheKey := cnLocationCachePrefix + ip
	if s.cache != nil {
		var cached cnIPLocation
		if found, _ := s.cache.GetJSON(ctx, cacheKey, &cached); found && (cached.Region != "" || cached.City != "") {
			return cached, true
		}
	}

	loc, ok := s.fetchPconlineCNLocation(ctx, ip)
	if !ok {
		loc, ok = s.fetchIPCNLocation(ctx, ip)
	}
	if !ok || (loc.Region == "" && loc.City == "") {
		return cnIPLocation{}, false
	}

	if s.cache != nil {
		expMs := time.Now().Add(cnLocationCacheTTL).UnixMilli()
		_ = s.cache.PutJSON(ctx, cacheKey, loc, &expMs)
	}
	return loc, true
}

func (s *probeService) fetchPconlineCNLocation(ctx context.Context, ip string) (cnIPLocation, bool) {
	base := defaultPconlineEndpoint
	if s.cnPconlineEndpoint != "" {
		base = s.cnPconlineEndpoint
	} else if s.cnLocationTestOverride {
		return cnIPLocation{}, false
	}
	endpoint := base + "?ip=" + url.QueryEscape(ip) + "&json=true"

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return cnIPLocation{}, false
	}
	resp, err := netutil.SafeFetch(ctx, req, netutil.FetchOptions{
		Timeout:             cnLocationFetchTimeout,
		AllowPrivateForTest: s.allowPrivateFetch,
		Transport:           s.httpTransport,
	})
	if err != nil {
		return cnIPLocation{}, false
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return cnIPLocation{}, false
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
	if err != nil {
		return cnIPLocation{}, false
	}
	return parsePconlineCNLocation(raw, resp.Header.Get("Content-Type"), ip)
}

func decodePossiblyGBK(raw []byte, contentType string) []byte {
	if strings.Contains(strings.ToLower(contentType), "gb") || !utf8.Valid(raw) {
		decoded, err := simplifiedchinese.GB18030.NewDecoder().Bytes(raw)
		if err == nil {
			return decoded
		}
	}
	return raw
}

func parsePconlineCNLocation(raw []byte, contentType, expectedIP string) (cnIPLocation, bool) {
	decoded := bytes.TrimSpace(decodePossiblyGBK(raw, contentType))
	if len(decoded) == 0 {
		return cnIPLocation{}, false
	}

	var payload struct {
		IP     string `json:"ip"`
		Pro    string `json:"pro"`
		City   string `json:"city"`
		Region string `json:"region"`
		Err    string `json:"err"`
	}
	if err := json.Unmarshal(decoded, &payload); err != nil {
		return cnIPLocation{}, false
	}
	if strings.TrimSpace(payload.Err) != "" {
		return cnIPLocation{}, false
	}
	if respIP := strings.TrimSpace(payload.IP); respIP != "" && expectedIP != "" && respIP != expectedIP {
		return cnIPLocation{}, false
	}

	pro := strings.TrimSpace(payload.Pro)
	city := strings.TrimSpace(payload.City)
	dist := strings.TrimSpace(payload.Region)
	if city == "" && dist != "" {
		city = dist
	}
	if pro == "" && city == "" {
		return cnIPLocation{}, false
	}
	return cnIPLocation{Region: pro, City: city}, true
}

func (s *probeService) fetchIPCNLocation(ctx context.Context, ip string) (cnIPLocation, bool) {
	base := defaultIPCNBaseURL
	if s.cnIPCNEndpoint != "" {
		base = strings.TrimRight(s.cnIPCNEndpoint, "/")
	} else if s.cnLocationTestOverride {
		return cnIPLocation{}, false
	}
	endpoint := base + "/" + url.PathEscape(ip) + ".html"

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return cnIPLocation{}, false
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/140.0.0.0 Safari/537.36")
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	req.Header.Set("Referer", "https://ip.cn/")

	resp, err := netutil.SafeFetch(ctx, req, netutil.FetchOptions{
		Timeout:             cnLocationFetchTimeout,
		AllowPrivateForTest: s.allowPrivateFetch,
		Transport:           s.httpTransport,
	})
	if err != nil {
		return cnIPLocation{}, false
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return cnIPLocation{}, false
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
	if err != nil {
		return cnIPLocation{}, false
	}
	return parseIPCNLocation(string(raw))
}

func parseIPCNLocation(htmlText string) (cnIPLocation, bool) {
	if match := ipcnTableLocRegex.FindStringSubmatch(htmlText); len(match) >= 2 {
		if loc, ok := parseIPCNFields(match[1], false); ok {
			return loc, true
		}
	}
	if match := ipcnDescriptionLocRegex.FindStringSubmatch(htmlText); len(match) >= 2 {
		return parseIPCNFields(match[1], true)
	}
	return cnIPLocation{}, false
}

func parseIPCNFields(raw string, stripCarrier bool) (cnIPLocation, bool) {
	parts := strings.Fields(html.UnescapeString(raw))
	if len(parts) < 2 || parts[0] != "中国" {
		return cnIPLocation{}, false
	}
	locParts := parts[1:]
	if stripCarrier && len(locParts) >= 2 && ipcnCarrierSuffixRegex.MatchString(locParts[len(locParts)-1]) {
		locParts = locParts[:len(locParts)-1]
	}
	if len(locParts) == 1 {
		return cnIPLocation{Region: locParts[0]}, true
	}
	return cnIPLocation{
		Region: locParts[0],
		City:   strings.Join(locParts[1:], " "),
	}, true
}

func formatGeoCityDisplay(geo ipGeoInfo) string {
	country := strings.TrimSpace(geo.Country)
	countryCode := strings.TrimSpace(geo.CountryCode)
	region := strings.TrimSpace(geo.Region)
	city := strings.TrimSpace(geo.City)

	if region != "" && (strings.EqualFold(region, country) || strings.EqualFold(region, countryCode)) {
		region = ""
	}
	if region != "" && city != "" {
		if strings.EqualFold(region, city) {
			return city
		}
		if containsNonASCII(region) || containsNonASCII(city) {
			return region + " " + city
		}
		return region + ", " + city
	}
	if city != "" {
		return city
	}
	return region
}

func containsNonASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return true
		}
	}
	return false
}
