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
	baseFlight      netutil.Singleflight[Info]
	cnFlight        netutil.Singleflight[Location]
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
	if c.cache != nil {
		var cached Info
		if found, _ := c.cache.GetJSON(ctx, batchCachePrefix+ip, &cached); found && cached.HasData() {
			geo = cached
			hasGeo = true
		}
	}

	if !hasGeo {
		resolved, _, _ := c.baseFlight.Do(ctx, ip, 10*time.Second, func(flightCtx context.Context) (Info, error) {
			var res Info
			var resolvedOK bool
			baseCtx, baseCancel := context.WithTimeout(flightCtx, 3*time.Second)
			geoMap := c.LookupBatch(baseCtx, map[string]struct{}{ip: {}}, false)
			baseCancel()
			if g, found := geoMap[ip]; found && g.HasData() {
				res = g
				resolvedOK = true
			}
			if !resolvedOK && len(c.singleFallbacks) > 0 {
				for _, provider := range c.singleFallbacks {
					if provider == nil {
						continue
					}
					if g, found := provider.LookupIP(flightCtx, ip); found && g.HasData() {
						res = g
						resolvedOK = true
						if c.cache != nil && (g.CountryCode != "" || g.ASN != "") {
							expMs := time.Now().Add(c.cacheTTL).UnixMilli()
							_ = c.cache.PutJSON(flightCtx, batchCachePrefix+ip, g, &expMs)
						}
						break
					}
				}
			}
			return res, nil
		})
		if resolved.HasData() {
			geo = resolved
			hasGeo = true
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

	loc, _, err := c.cnFlight.Do(ctx, ipv4, 10*time.Second, func(flightCtx context.Context) (Location, error) {
		var resolved Location
		var found bool
		for _, provider := range c.cnProviders {
			if provider == nil {
				continue
			}
			if resolved, found = provider.LookupCNLocation(flightCtx, ipv4); found && (resolved.Region != "" || resolved.City != "") {
				break
			}
		}
		if !found || (resolved.Region == "" && resolved.City == "") {
			return Location{}, nil
		}
		if c.cache != nil {
			expMs := time.Now().Add(c.cacheTTL).UnixMilli()
			_ = c.cache.PutJSON(flightCtx, cacheKey, resolved, &expMs)
		}
		return resolved, nil
	})
	if err != nil || (loc.Region == "" && loc.City == "") {
		return Location{}, false
	}
	return loc, true
}
