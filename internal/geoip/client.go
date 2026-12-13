package geoip

import (
	"context"
	"net"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/netutil"
)

const (
	batchCachePrefix      = "node_inspect_ip:"
	cnLocationCachePrefix = "client_ip_cn_loc:"
	defaultCacheTTL       = 24 * time.Hour
)

// ClientOptions configures a GeoIP Client with optional caching and provider chains.
// Passing nil for SingleFallbacks or CNProviders uses the built-in defaults;
// passing an empty non-nil slice disables that fallback/refinement stage.
type ClientOptions struct {
	Cache           Cache
	BatchProvider   BatchProvider
	SingleFallbacks []SingleProvider
	CNProviders     []CNLocationProvider
	CacheTTL        time.Duration
	Fetch           FetchConfig
}

// Client orchestrates cached batch lookups and single-client IP geolocation with
// single-IP fallbacks and mainland China domestic city refinement.
type Client struct {
	cache           Cache
	batchProvider   BatchProvider
	singleFallbacks []SingleProvider
	cnProviders     []CNLocationProvider
	cacheTTL        time.Duration
}

// NewClient constructs a GeoIP Client using the provided options or defaults.
func NewClient(opts ClientOptions) *Client {
	ttl := opts.CacheTTL
	if ttl <= 0 {
		ttl = defaultCacheTTL
	}
	batch := opts.BatchProvider
	if batch == nil {
		batch = &IPAPIBatchProvider{Fetch: opts.Fetch}
	}
	singleFallbacks := opts.SingleFallbacks
	if singleFallbacks == nil {
		singleFallbacks = []SingleProvider{
			&IPInfoProvider{Fetch: opts.Fetch},
			&IPSBProvider{Fetch: opts.Fetch},
		}
	}
	cnProviders := opts.CNProviders
	if cnProviders == nil {
		cnProviders = []CNLocationProvider{
			&PconlineProvider{Fetch: opts.Fetch},
			&IPCNProvider{Fetch: opts.Fetch},
		}
	}
	return &Client{
		cache:           opts.Cache,
		batchProvider:   batch,
		singleFallbacks: singleFallbacks,
		cnProviders:     cnProviders,
		cacheTTL:        ttl,
	}
}

// LookupBatch resolves base geolocation (country, ASN, Org, ISP) for a set of IPs,
// using the 24h SQLite cache without invoking single-IP fallbacks or CN refinement.
func (c *Client) LookupBatch(ctx context.Context, ipsSet map[string]struct{}, forceRefresh bool) map[string]Info {
	geoByIP := make(map[string]Info, len(ipsSet))
	missingIPs := make([]string, 0, len(ipsSet))
	for ip := range ipsSet {
		if parsed := net.ParseIP(ip); parsed != nil && netutil.IsPrivateOrReservedIP(parsed) {
			continue
		}
		if !forceRefresh && c.cache != nil {
			var cached Info
			if found, _ := c.cache.GetJSON(ctx, batchCachePrefix+ip, &cached); found && (cached.CountryCode != "" || cached.ASN != "") {
				geoByIP[ip] = cached
				continue
			}
		}
		missingIPs = append(missingIPs, ip)
	}
	if len(missingIPs) == 0 || c.batchProvider == nil {
		return geoByIP
	}

	fetched := c.batchProvider.LookupBatch(ctx, missingIPs)
	expMs := time.Now().Add(c.cacheTTL).UnixMilli()
	if c.cache != nil && len(fetched) > 0 {
		if bc, ok := c.cache.(batchCache); ok {
			batchItems := make(map[string]any, len(fetched))
			for ip, info := range fetched {
				geoByIP[ip] = info
				batchItems[batchCachePrefix+ip] = info
			}
			_ = bc.PutJSONBatch(ctx, batchItems, &expMs)
			return geoByIP
		}
	}
	for ip, info := range fetched {
		geoByIP[ip] = info
		if c.cache != nil {
			_ = c.cache.PutJSON(ctx, batchCachePrefix+ip, info, &expMs)
		}
	}
	return geoByIP
}

// LookupCachedClient resolves geolocation strictly from local cache and trusted proxy headers
// without issuing any outbound HTTP requests to external GeoIP providers.
func (c *Client) LookupCachedClient(ctx context.Context, clientIP, cfCountry string) (Info, bool) {
	ip, isIPv4, ok := NormalizePublicIP(clientIP)
	var geo Info
	if ok && c != nil && c.cache != nil {
		var cached Info
		if found, _ := c.cache.GetJSON(ctx, batchCachePrefix+ip, &cached); found && cached.HasData() {
			geo = cached
		}
	}

	if cfCC := strings.TrimSpace(cfCountry); geo.CountryCode == "" && cfCC != "" {
		geo.CountryCode = cfCC
	}

	if ok && strings.EqualFold(strings.TrimSpace(geo.CountryCode), "CN") && isIPv4 && c != nil && c.cache != nil {
		var cachedLoc Location
		if found, _ := c.cache.GetJSON(ctx, cnLocationCachePrefix+ip, &cachedLoc); found && (cachedLoc.Region != "" || cachedLoc.City != "") {
			geo.Region = cachedLoc.Region
			geo.City = cachedLoc.City
		}
	}

	return geo, geo.HasData()
}

// LookupClient resolves a client IP for access logs and notifications:
// batch cache/query -> single-IP fallback -> CF-IPCountry fallback -> CN IPv4 domestic refinement.
func (c *Client) LookupClient(ctx context.Context, clientIP, cfCountry string) (Info, bool) {
	ip, isIPv4, ok := NormalizePublicIP(clientIP)
	if !ok {
		return Info{}, false
	}

	var geo Info
	var hasGeo bool

	baseCtx, baseCancel := context.WithTimeout(ctx, 3*time.Second)
	geoMap := c.LookupBatch(baseCtx, map[string]struct{}{ip: {}}, false)
	baseCancel()
	if g, found := geoMap[ip]; found && g.HasData() {
		geo = g
		hasGeo = true
	}

	if !hasGeo && len(c.singleFallbacks) > 0 {
		for _, provider := range c.singleFallbacks {
			if provider == nil {
				continue
			}
			if g, found := provider.LookupIP(ctx, ip); found && g.HasData() {
				geo = g
				hasGeo = true
				if c.cache != nil && (g.CountryCode != "" || g.ASN != "") {
					expMs := time.Now().Add(c.cacheTTL).UnixMilli()
					_ = c.cache.PutJSON(ctx, batchCachePrefix+ip, g, &expMs)
				}
				break
			}
		}
	}

	if cfCC := strings.TrimSpace(cfCountry); geo.CountryCode == "" && cfCC != "" {
		geo.CountryCode = cfCC
		hasGeo = true
	}

	if strings.EqualFold(strings.TrimSpace(geo.CountryCode), "CN") && isIPv4 && len(c.cnProviders) > 0 {
		if cnLoc, found := c.lookupCNLocation(ctx, ip); found && (cnLoc.Region != "" || cnLoc.City != "") {
			// Overwrite both Region and City together so province-only results clear bogus ip-api city/street names.
			geo.Region = cnLoc.Region
			geo.City = cnLoc.City
			hasGeo = true
		}
	}

	return geo, hasGeo
}

func (c *Client) lookupCNLocation(ctx context.Context, ipv4 string) (Location, bool) {
	cacheKey := cnLocationCachePrefix + ipv4
	if c.cache != nil {
		var cached Location
		if found, _ := c.cache.GetJSON(ctx, cacheKey, &cached); found && (cached.Region != "" || cached.City != "") {
			return cached, true
		}
	}

	var loc Location
	var ok bool
	for _, provider := range c.cnProviders {
		if provider == nil {
			continue
		}
		if loc, ok = provider.LookupCNLocation(ctx, ipv4); ok && (loc.Region != "" || loc.City != "") {
			break
		}
	}
	if !ok || (loc.Region == "" && loc.City == "") {
		return Location{}, false
	}

	if c.cache != nil {
		expMs := time.Now().Add(c.cacheTTL).UnixMilli()
		_ = c.cache.PutJSON(ctx, cacheKey, loc, &expMs)
	}
	return loc, true
}
