package geoip

import (
	"context"
	"net"
	"net/http"
	"regexp"
	"strings"

	"github.com/wkwbk/MiHub/internal/netutil"
)

var (
	asnDigitsRe  = regexp.MustCompile(`(?i)as\s*(\d+)`)
	pureDigitsRe = regexp.MustCompile(`^\d+$`)
)

// Info holds normalized IP geolocation and network ownership attributes.
type Info struct {
	IP          string  `json:"ip,omitempty"`
	CountryCode string  `json:"countryCode"`
	Country     string  `json:"country"`
	Region      string  `json:"region,omitempty"`
	City        string  `json:"city,omitempty"`
	Lat         float64 `json:"lat,omitempty"`
	Lon         float64 `json:"lon,omitempty"`
	Timezone    string  `json:"timezone,omitempty"`
	ASN         string  `json:"asn"`
	Org         string  `json:"org"`
	ISP         string  `json:"isp"`
}

// HasData reports whether any geolocation or network attribute is populated.
func (g Info) HasData() bool {
	return g.Country != "" || g.CountryCode != "" || g.Region != "" || g.City != "" || g.Timezone != "" || g.Lat != 0 || g.Lon != 0 || g.ISP != "" || g.Org != "" || g.ASN != ""
}

// Location holds province/region and city attributes for domestic refinement.
type Location struct {
	Region string `json:"region,omitempty"`
	City   string `json:"city,omitempty"`
}

// Cache abstracts JSON key-value caching without coupling geoip to database packages.
type Cache interface {
	GetJSON(ctx context.Context, key string, dst any) (bool, error)
	PutJSON(ctx context.Context, key string, val any, expiresAtMs *int64) error
}

type batchCache interface {
	PutJSONBatch(ctx context.Context, items map[string]any, expiresAtMs *int64) error
}

// FetchConfig configures SSRF-safe HTTP requests for GeoIP providers.
type FetchConfig struct {
	AllowPrivate bool
	Transport           http.RoundTripper
}

// NormalizeASN extracts and formats an ASN string into canonical "AS<digits>" form.
func NormalizeASN(raw string) string {
	trimmed := strings.TrimSpace(raw)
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

// NormalizePublicIP validates a raw IP string, rejects private/reserved ranges,
// and unwraps IPv4-mapped IPv6 addresses (::ffff:x.x.x.x) into canonical IPv4 form.
func NormalizePublicIP(raw string) (ip string, isIPv4 bool, ok bool) {
	cleaned := strings.TrimSpace(raw)
	cleaned = strings.TrimPrefix(cleaned, "[")
	cleaned = strings.TrimSuffix(cleaned, "]")
	parsed := net.ParseIP(cleaned)
	if parsed == nil || netutil.IsPrivateOrReservedIP(parsed) {
		return "", false, false
	}
	if v4 := parsed.To4(); v4 != nil {
		return v4.String(), true, true
	}
	return parsed.String(), false, true
}

// FormatCityDisplay formats region and city for human display while avoiding
// duplicate municipality/country labels and choosing locale-appropriate separators.
func FormatCityDisplay(info Info) string {
	country := strings.TrimSpace(info.Country)
	countryCode := strings.TrimSpace(info.CountryCode)
	region := strings.TrimSpace(info.Region)
	city := strings.TrimSpace(info.City)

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
