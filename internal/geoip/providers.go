package geoip

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/wkwbk/MiHub/internal/netutil"
	"golang.org/x/text/encoding/simplifiedchinese"
)

const (
	defaultIPAPIBatchEndpoint = "http://ip-api.com/batch?fields=status,message,query,countryCode,country,regionName,city,lat,lon,timezone,as,org,isp"
	defaultIPInfoBaseURL      = "https://ipinfo.io"
	defaultIPSBBaseURL        = "https://api.ip.sb/geoip"
	defaultPconlineEndpoint   = "https://whois.pconline.com.cn/ipJson.jsp"
	defaultIPCNBaseURL        = "https://ip.cn/ip"
	defaultBatchTimeout       = 8 * time.Second
	defaultSingleTimeout      = 2 * time.Second
	defaultCNTimeout          = 2500 * time.Millisecond
)

var (
	defaultExitGeoEndpoints = []string{
		"https://ipinfo.io/json",
		"http://ip-api.com/json/?fields=status,query,countryCode,as,org,isp",
		"https://api.ip.sb/geoip",
	}
	ipcnTableLocRegex       = regexp.MustCompile(`(?is)所在地理位置[\s\S]*?<td[^>]*>[\s\S]*?<span[^>]*>\s*([^<]+?)\s*</span>`)
	ipcnDescriptionLocRegex = regexp.MustCompile(`(?i)<meta\s+name=["']description["']\s+content=["'][^"']*?归属地为[：:]\s*([^，,"'<]+?)(?:，|提供|["'])`)
	ipcnCarrierSuffixRegex  = regexp.MustCompile(`(?i)(?:移动|联通|电信|電信|广电|廣電|铁通|鐵通|教育网|教育網|宽带|寬帶|通信|通訊|网络|網絡|阿里云|腾讯云|华为云|百度云|金山云|天翼云|移动云|联通云|BGP|IDC)$`)
)

// BatchProvider resolves geolocation attributes for a batch of public IPs.
type BatchProvider interface {
	LookupBatch(ctx context.Context, ips []string) map[string]Info
}

// SingleProvider resolves geolocation attributes for a single public IP.
type SingleProvider interface {
	LookupIP(ctx context.Context, ip string) (Info, bool)
}

// CNLocationProvider refines mainland China province/city for an IPv4 address.
type CNLocationProvider interface {
	LookupCNLocation(ctx context.Context, ipv4 string) (Location, bool)
}

// IPAPIBatchProvider queries ip-api.com's batch JSON endpoint in chunks of 100.
type IPAPIBatchProvider struct {
	Endpoint string
	Fetch    FetchConfig
}

// LookupBatch fetches geolocation info for up to 100 IPs per request.
func (p *IPAPIBatchProvider) LookupBatch(ctx context.Context, ips []string) map[string]Info {
	out := make(map[string]Info, len(ips))
	if len(ips) == 0 {
		return out
	}
	endpoint := strings.TrimSpace(p.Endpoint)
	if endpoint == "" {
		endpoint = defaultIPAPIBatchEndpoint
	}

	for i := 0; i < len(ips); i += 100 {
		end := i + 100
		if end > len(ips) {
			end = len(ips)
		}
		reqBytes, _ := json.Marshal(ips[i:end])
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(reqBytes))
		if err != nil {
			continue
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := netutil.SafeFetch(ctx, req, netutil.FetchOptions{
			Timeout:      defaultBatchTimeout,
			AllowPrivate: p.Fetch.AllowPrivate,
			Transport:    p.Fetch.Transport,
		})
		if err != nil {
			continue
		}
		if resp.StatusCode == http.StatusTooManyRequests {
			_ = resp.Body.Close()
			break
		}
		if resp.StatusCode != http.StatusOK {
			_ = resp.Body.Close()
			continue
		}
		var rows []struct {
			Status      string  `json:"status"`
			Query       string  `json:"query"`
			CountryCode string  `json:"countryCode"`
			Country     string  `json:"country"`
			RegionName  string  `json:"regionName"`
			City        string  `json:"city"`
			Lat         float64 `json:"lat"`
			Lon         float64 `json:"lon"`
			Timezone    string  `json:"timezone"`
			As          string  `json:"as"`
			Org         string  `json:"org"`
			ISP         string  `json:"isp"`
		}
		decodeErr := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&rows)
		_ = resp.Body.Close()
		if decodeErr != nil {
			continue
		}
		for _, row := range rows {
			if row.Status != "success" || row.Query == "" {
				continue
			}
			asn := NormalizeASN(row.As)
			if asn == "" {
				if fields := strings.Fields(row.As); len(fields) > 0 {
					asn = strings.ToUpper(fields[0])
				}
			}
			org := row.Org
			if org == "" {
				org = row.ISP
			}
			out[row.Query] = Info{
				IP:          row.Query,
				CountryCode: row.CountryCode,
				Country:     row.Country,
				Region:      row.RegionName,
				City:        row.City,
				Lat:         row.Lat,
				Lon:         row.Lon,
				Timezone:    strings.TrimSpace(row.Timezone),
				ASN:         asn,
				Org:         org,
				ISP:         row.ISP,
			}
		}
	}
	return out
}

// IPInfoProvider queries ipinfo.io for a single IP.
type IPInfoProvider struct {
	BaseURL string
	Fetch   FetchConfig
}

// LookupIP fetches geolocation info from ipinfo.io.
func (p *IPInfoProvider) LookupIP(ctx context.Context, ip string) (Info, bool) {
	base := strings.TrimRight(strings.TrimSpace(p.BaseURL), "/")
	if base == "" {
		base = defaultIPInfoBaseURL
	}
	return fetchSingleGeoJSON(ctx, base+"/"+url.PathEscape(ip)+"/json", p.Fetch)
}

// IPSBProvider queries api.ip.sb for a single IP.
type IPSBProvider struct {
	BaseURL string
	Fetch   FetchConfig
}

// LookupIP fetches geolocation info from api.ip.sb.
func (p *IPSBProvider) LookupIP(ctx context.Context, ip string) (Info, bool) {
	base := strings.TrimRight(strings.TrimSpace(p.BaseURL), "/")
	if base == "" {
		base = defaultIPSBBaseURL
	}
	return fetchSingleGeoJSON(ctx, base+"/"+url.PathEscape(ip), p.Fetch)
}

func fetchSingleGeoJSON(ctx context.Context, endpoint string, cfg FetchConfig) (Info, bool) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return Info{}, false
	}
	req.Header.Set("User-Agent", "curl/8.0")
	resp, err := netutil.SafeFetch(ctx, req, netutil.FetchOptions{
		Timeout:      defaultSingleTimeout,
		AllowPrivate: cfg.AllowPrivate,
		Transport:    cfg.Transport,
	})
	if err != nil {
		return Info{}, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Info{}, false
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil || len(raw) == 0 {
		return Info{}, false
	}
	info, ok := ParseGeoJSON(raw)
	if !ok || !info.HasData() {
		return Info{}, false
	}
	return info, true
}

// PconlineProvider queries whois.pconline.com.cn for mainland China province/city.
type PconlineProvider struct {
	Endpoint string
	Fetch    FetchConfig
}

// LookupCNLocation resolves province and city for a mainland China IPv4 address.
func (p *PconlineProvider) LookupCNLocation(ctx context.Context, ipv4 string) (Location, bool) {
	base := strings.TrimSpace(p.Endpoint)
	if base == "" {
		base = defaultPconlineEndpoint
	}
	endpoint := base + "?ip=" + url.QueryEscape(ipv4) + "&json=true"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return Location{}, false
	}
	resp, err := netutil.SafeFetch(ctx, req, netutil.FetchOptions{
		Timeout:      defaultCNTimeout,
		AllowPrivate: p.Fetch.AllowPrivate,
		Transport:    p.Fetch.Transport,
	})
	if err != nil {
		return Location{}, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Location{}, false
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
	if err != nil {
		return Location{}, false
	}
	return ParsePconlineLocation(raw, resp.Header.Get("Content-Type"), ipv4)
}

// IPCNProvider scrapes ip.cn as a fallback domestic province/city provider.
type IPCNProvider struct {
	BaseURL string
	Fetch   FetchConfig
}

// LookupCNLocation resolves province and city for a mainland China IPv4 address via ip.cn.
func (p *IPCNProvider) LookupCNLocation(ctx context.Context, ipv4 string) (Location, bool) {
	base := strings.TrimRight(strings.TrimSpace(p.BaseURL), "/")
	if base == "" {
		base = defaultIPCNBaseURL
	}
	endpoint := base + "/" + url.PathEscape(ipv4) + ".html"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return Location{}, false
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/140.0.0.0 Safari/537.36")
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	req.Header.Set("Referer", "https://ip.cn/")

	resp, err := netutil.SafeFetch(ctx, req, netutil.FetchOptions{
		Timeout:      defaultCNTimeout,
		AllowPrivate: p.Fetch.AllowPrivate,
		Transport:    p.Fetch.Transport,
	})
	if err != nil {
		return Location{}, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Location{}, false
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
	if err != nil {
		return Location{}, false
	}
	return ParseIPCNLocation(string(raw))
}

// ParseGeoJSON normalizes ipinfo.io, ip-api.com, and api.ip.sb JSON payloads into Info.
func ParseGeoJSON(body []byte) (Info, bool) {
	if len(body) == 0 {
		return Info{}, false
	}
	var data map[string]any
	if err := json.Unmarshal(body, &data); err != nil {
		return Info{}, false
	}
	if status, ok := data["status"].(string); ok && strings.EqualFold(strings.TrimSpace(status), "fail") {
		return Info{}, false
	}
	if bogon, ok := data["bogon"].(bool); ok && bogon {
		return Info{}, false
	}
	if hasNonEmptyError(data["error"]) {
		return Info{}, false
	}

	var info Info
	if ip := firstMapString(data, "ip", "query"); ip != "" {
		info.IP = ip
	}
	if cc := firstMapString(data, "country_code", "countryCode"); cc != "" {
		info.CountryCode = strings.ToUpper(cc)
	}
	if c := firstMapString(data, "country"); c != "" {
		if info.CountryCode == "" && len(c) == 2 && isASCIIAlpha2(c) {
			info.CountryCode = strings.ToUpper(c)
		} else if len(c) > 2 {
			info.Country = c
		}
	}
	info.Region = firstMapString(data, "regionName", "region")
	info.City = firstMapString(data, "city")
	info.Timezone = firstMapString(data, "timezone")
	if lat, ok := firstMapFloat(data, "lat", "latitude"); ok {
		info.Lat = lat
	}
	if lon, ok := firstMapFloat(data, "lon", "longitude"); ok {
		info.Lon = lon
	}
	if info.Lat == 0 && info.Lon == 0 {
		if locStr := firstMapString(data, "loc"); locStr != "" {
			if parts := strings.Split(locStr, ","); len(parts) == 2 {
				if lat, err1 := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64); err1 == nil {
					if lon, err2 := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64); err2 == nil {
						info.Lat = lat
						info.Lon = lon
					}
				}
			}
		}
	}

	asRaw := firstMapString(data, "as")
	switch v := data["asn"].(type) {
	case float64:
		if v > 0 {
			info.ASN = fmt.Sprintf("AS%d", int(v))
		}
	case string:
		info.ASN = NormalizeASN(v)
	}
	if info.ASN == "" && asRaw != "" {
		info.ASN = NormalizeASN(asRaw)
	}

	ispRaw := firstMapString(data, "isp")
	if org := firstMapString(data, "asn_organization"); org != "" {
		info.Org = org
	} else if org := firstMapString(data, "org"); org != "" {
		fields := strings.Fields(org)
		if len(fields) > 0 {
			if tokenASN := NormalizeASN(fields[0]); tokenASN != "" {
				if info.ASN == "" {
					info.ASN = tokenASN
				}
				if stripped := strings.TrimSpace(strings.TrimPrefix(org, fields[0])); stripped != "" {
					info.Org = stripped
				} else {
					info.Org = org
				}
			} else {
				info.Org = org
			}
		}
	} else if ispRaw != "" {
		info.Org = ispRaw
	} else if asRaw != "" {
		if fields := strings.Fields(asRaw); len(fields) > 1 && NormalizeASN(fields[0]) != "" {
			info.Org = strings.TrimSpace(strings.TrimPrefix(asRaw, fields[0]))
		}
	}

	info.ISP = ispRaw
	if info.ISP == "" {
		info.ISP = info.Org
	}
	return info, info.IP != "" || info.HasData()
}

// DetectExitGeo queries external GeoIP endpoints through a proxy-aware HTTP client
// to determine the exit IP, country, ASN, and organization.
func DetectExitGeo(ctx context.Context, client *http.Client) (Info, bool) {
	return detectExitGeoFromEndpoints(ctx, client, defaultExitGeoEndpoints)
}

var defaultExitGeoClient = netutil.NewPooledHTTPClient(10 * time.Second)

func detectExitGeoFromEndpoints(ctx context.Context, client *http.Client, endpoints []string) (Info, bool) {
	if client == nil {
		client = defaultExitGeoClient
	}
	for _, ep := range endpoints {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, ep, nil)
		if err != nil {
			continue
		}
		req.Header.Set("User-Agent", "curl/8.0")
		resp, err := client.Do(req)
		if err != nil {
			continue
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 16*1024))
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK || len(body) == 0 {
			continue
		}
		if info, ok := ParseGeoJSON(body); ok && info.IP != "" {
			return info, true
		}
	}
	return Info{}, false
}

// ParsePconlineLocation decodes GB18030/UTF-8 responses from whois.pconline.com.cn.
func ParsePconlineLocation(raw []byte, contentType, expectedIP string) (Location, bool) {
	decoded := bytes.TrimSpace(decodePossiblyGBK(raw, contentType))
	if len(decoded) == 0 {
		return Location{}, false
	}

	var payload struct {
		IP     string `json:"ip"`
		Pro    string `json:"pro"`
		City   string `json:"city"`
		Region string `json:"region"`
		Err    string `json:"err"`
	}
	if err := json.Unmarshal(decoded, &payload); err != nil {
		return Location{}, false
	}
	if strings.TrimSpace(payload.Err) != "" {
		return Location{}, false
	}
	if respIP := strings.TrimSpace(payload.IP); respIP != "" && expectedIP != "" && respIP != expectedIP {
		return Location{}, false
	}

	pro := strings.TrimSpace(payload.Pro)
	city := strings.TrimSpace(payload.City)
	if city == "" {
		city = strings.TrimSpace(payload.Region)
	}
	if pro == "" && city == "" {
		return Location{}, false
	}
	return Location{Region: pro, City: city}, true
}

// ParseIPCNLocation extracts mainland China province and city from an ip.cn HTML page.
func ParseIPCNLocation(htmlText string) (Location, bool) {
	if match := ipcnTableLocRegex.FindStringSubmatch(htmlText); len(match) >= 2 {
		if loc, ok := parseIPCNFields(match[1], false); ok {
			return loc, true
		}
	}
	if match := ipcnDescriptionLocRegex.FindStringSubmatch(htmlText); len(match) >= 2 {
		return parseIPCNFields(match[1], true)
	}
	return Location{}, false
}

func parseIPCNFields(raw string, stripCarrier bool) (Location, bool) {
	parts := strings.Fields(html.UnescapeString(raw))
	if len(parts) < 2 || parts[0] != "中国" {
		return Location{}, false
	}
	locParts := parts[1:]
	if stripCarrier && len(locParts) >= 2 && ipcnCarrierSuffixRegex.MatchString(locParts[len(locParts)-1]) {
		locParts = locParts[:len(locParts)-1]
	}
	if len(locParts) == 1 {
		return Location{Region: locParts[0]}, true
	}
	return Location{
		Region: locParts[0],
		City:   strings.Join(locParts[1:], " "),
	}, true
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

func firstMapFloat(m map[string]any, keys ...string) (float64, bool) {
	for _, k := range keys {
		switch v := m[k].(type) {
		case float64:
			return v, true
		case int:
			return float64(v), true
		case string:
			if f, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil {
				return f, true
			}
		}
	}
	return 0, false
}

func firstMapString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k].(string); ok {
			if s := strings.TrimSpace(v); s != "" {
				return s
			}
		}
	}
	return ""
}

func hasNonEmptyError(val any) bool {
	switch v := val.(type) {
	case nil:
		return false
	case bool:
		return v
	case string:
		return strings.TrimSpace(v) != ""
	case map[string]any:
		return len(v) > 0
	default:
		return true
	}
}

func isASCIIAlpha2(s string) bool {
	return len(s) == 2 &&
		((s[0] >= 'a' && s[0] <= 'z') || (s[0] >= 'A' && s[0] <= 'Z')) &&
		((s[1] >= 'a' && s[1] <= 'z') || (s[1] >= 'A' && s[1] <= 'Z'))
}
