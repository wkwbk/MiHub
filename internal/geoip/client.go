package geoip

import (
	"context"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/wkwbk/MiHub/internal/netutil"
)

const (
	batchCachePrefix        = "node_inspect_ip:"
	cnLocationCachePrefix   = "client_ip_cn_loc:"
	defaultCacheTTL         = 24 * time.Hour
	defaultNegativeCacheTTL = 5 * time.Minute
	maxL1CacheEntries       = 2048
)

// ClientOptions configures a GeoIP Client with optional caching and provider chains.
// Passing nil for SingleFallbacks or CNProviders uses the built-in defaults;
// passing an empty non-nil slice disables that fallback/refinement stage.
type ClientOptions struct {
	Cache            Cache
	BatchProvider    BatchProvider
	SingleFallbacks  []SingleProvider
	CNProviders      []CNLocationProvider
	CacheTTL         time.Duration
	NegativeCacheTTL time.Duration
	Fetch            FetchConfig
}

type l1InfoEntry struct {
	info      Info
	miss      bool
	expiresAt time.Time
}

type l1LocEntry struct {
	loc       Location
	miss      bool
	expiresAt time.Time
}

// Client orchestrates cached batch lookups and single-client IP geolocation with
// single-IP fallbacks and mainland China domestic city refinement.
type Client struct {
	cache           Cache
	batchProvider   BatchProvider
	singleFallbacks []SingleProvider
	cnProviders     []CNLocationProvider
	cacheTTL        time.Duration
	negTTL          time.Duration
	baseFlight      netutil.Singleflight[Info]
	cnFlight        netutil.Singleflight[Location]
	l1Mu            sync.RWMutex
	baseL1          map[string]l1InfoEntry
	cnL1            map[string]l1LocEntry
}

// NewClient constructs a GeoIP Client using the provided options or defaults.
func NewClient(opts ClientOptions) *Client {
	ttl := opts.CacheTTL
	if ttl <= 0 {
		ttl = defaultCacheTTL
	}
	negTTL := opts.NegativeCacheTTL
	if negTTL <= 0 {
		negTTL = defaultNegativeCacheTTL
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
		negTTL:          negTTL,
		baseL1:          make(map[string]l1InfoEntry),
		cnL1:            make(map[string]l1LocEntry),
	}
}

func (c *Client) getBaseL1(ip string) (info Info, miss bool, ok bool) {
	now := time.Now()
	c.l1Mu.RLock()
	ent, found := c.baseL1[ip]
	c.l1Mu.RUnlock()
	if !found || now.After(ent.expiresAt) {
		return Info{}, false, false
	}
	return ent.info, ent.miss, true
}

func (c *Client) setBaseL1(ip string, info Info, miss bool, ttl time.Duration) {
	if ttl <= 0 || ip == "" {
		return
	}
	now := time.Now()
	c.l1Mu.Lock()
	if c.baseL1 == nil {
		c.baseL1 = make(map[string]l1InfoEntry)
	}
	if _, exists := c.baseL1[ip]; !exists && len(c.baseL1) >= maxL1CacheEntries {
		for k, v := range c.baseL1 {
			if now.After(v.expiresAt) {
				delete(c.baseL1, k)
			}
		}
		if len(c.baseL1) >= maxL1CacheEntries {
			c.baseL1 = make(map[string]l1InfoEntry)
		}
	}
	c.baseL1[ip] = l1InfoEntry{
		info:      info,
		miss:      miss,
		expiresAt: now.Add(ttl),
	}
	c.l1Mu.Unlock()
}

func (c *Client) getCNL1(ipv4 string) (loc Location, miss bool, ok bool) {
	now := time.Now()
	c.l1Mu.RLock()
	ent, found := c.cnL1[ipv4]
	c.l1Mu.RUnlock()
	if !found || now.After(ent.expiresAt) {
		return Location{}, false, false
	}
	return ent.loc, ent.miss, true
}

func (c *Client) setCNL1(ipv4 string, loc Location, miss bool, ttl time.Duration) {
	if ttl <= 0 || ipv4 == "" {
		return
	}
	now := time.Now()
	c.l1Mu.Lock()
	if c.cnL1 == nil {
		c.cnL1 = make(map[string]l1LocEntry)
	}
	if _, exists := c.cnL1[ipv4]; !exists && len(c.cnL1) >= maxL1CacheEntries {
		for k, v := range c.cnL1 {
			if now.After(v.expiresAt) {
				delete(c.cnL1, k)
			}
		}
		if len(c.cnL1) >= maxL1CacheEntries {
			c.cnL1 = make(map[string]l1LocEntry)
		}
	}
	c.cnL1[ipv4] = l1LocEntry{
		loc:       loc,
		miss:      miss,
		expiresAt: now.Add(ttl),
	}
	c.l1Mu.Unlock()
}

// LookupBatch resolves base geolocation (country, ASN, Org, ISP) for a set of IPs,
// using the L1 memory cache and 24h SQLite cache without invoking single-IP fallbacks or CN refinement.
func (c *Client) LookupBatch(ctx context.Context, ipsSet map[string]struct{}, forceRefresh bool) map[string]Info {
	return c.lookupBatch(ctx, ipsSet, forceRefresh, true)
}

func (c *Client) lookupBatch(ctx context.Context, ipsSet map[string]struct{}, forceRefresh bool, cacheNegative bool) map[string]Info {
	geoByIP := make(map[string]Info, len(ipsSet))
	missingIPs := make([]string, 0, len(ipsSet))
	for rawIP := range ipsSet {
		ip := strings.TrimSpace(rawIP)
		if ip == "" {
			continue
		}
		if parsed := net.ParseIP(ip); parsed != nil && netutil.IsPrivateOrReservedIP(parsed) {
			continue
		}
		if !forceRefresh {
			if l1Info, miss, ok := c.getBaseL1(ip); ok {
				if !miss && (l1Info.CountryCode != "" || l1Info.ASN != "") {
					geoByIP[ip] = l1Info
				}
				continue
			}
			if c.cache != nil {
				var cached Info
				if found, _ := c.cache.GetJSON(ctx, batchCachePrefix+ip, &cached); found && (cached.CountryCode != "" || cached.ASN != "") {
					c.setBaseL1(ip, cached, false, c.cacheTTL)
					geoByIP[ip] = cached
					continue
				}
			}
		}
		missingIPs = append(missingIPs, ip)
	}
	if len(missingIPs) == 0 || c.batchProvider == nil {
		return geoByIP
	}

	fetched := c.batchProvider.LookupBatch(ctx, missingIPs)
	expMs := time.Now().Add(c.cacheTTL).UnixMilli()
	batchItems := make(map[string]any, len(fetched))
	for _, ip := range missingIPs {
		info, ok := fetched[ip]
		if !ok || !info.HasData() {
			if cacheNegative {
				c.setBaseL1(ip, Info{}, true, c.negTTL)
			}
			continue
		}
		c.setBaseL1(ip, info, false, c.cacheTTL)
		geoByIP[ip] = info
		batchItems[batchCachePrefix+ip] = info
	}
	if c.cache != nil && len(batchItems) > 0 {
		if bc, ok := c.cache.(batchCache); ok {
			_ = bc.PutJSONBatch(ctx, batchItems, &expMs)
			return geoByIP
		}
		for key, info := range batchItems {
			_ = c.cache.PutJSON(ctx, key, info, &expMs)
		}
	}
	return geoByIP
}

// LookupCachedClient resolves geolocation strictly from local cache and trusted proxy headers
// without issuing any outbound HTTP requests to external GeoIP providers.
func (c *Client) LookupCachedClient(ctx context.Context, clientIP, cfCountry string) (Info, bool) {
	ip, isIPv4, ok := NormalizePublicIP(clientIP)
	var geo Info
	if ok && c != nil {
		if l1Info, miss, found := c.getBaseL1(ip); found {
			if !miss && l1Info.HasData() {
				geo = l1Info
			}
		} else if c.cache != nil {
			var cached Info
			if found, _ := c.cache.GetJSON(ctx, batchCachePrefix+ip, &cached); found && cached.HasData() {
				c.setBaseL1(ip, cached, false, c.cacheTTL)
				geo = cached
			}
		}
	}

	if cfCC := strings.TrimSpace(cfCountry); geo.CountryCode == "" && cfCC != "" {
		geo.CountryCode = cfCC
	}

	if ok && strings.EqualFold(strings.TrimSpace(geo.CountryCode), "CN") && isIPv4 && c != nil {
		if l1Loc, miss, found := c.getCNL1(ip); found {
			if !miss && (l1Loc.Region != "" || l1Loc.City != "") {
				geo.Region = l1Loc.Region
				geo.City = l1Loc.City
			}
		} else if c.cache != nil {
			var cachedLoc Location
			if found, _ := c.cache.GetJSON(ctx, cnLocationCachePrefix+ip, &cachedLoc); found && (cachedLoc.Region != "" || cachedLoc.City != "") {
				c.setCNL1(ip, cachedLoc, false, c.cacheTTL)
				geo.Region = cachedLoc.Region
				geo.City = cachedLoc.City
			}
		}
	}

	return geo, geo.HasData()
}

// LookupClient resolves a client IP for access logs and notifications:
// L1 cache -> batch cache/query -> single-IP fallback -> CF-IPCountry fallback -> CN IPv4 domestic refinement.
func (c *Client) LookupClient(ctx context.Context, clientIP, cfCountry string) (Info, bool) {
	ip, isIPv4, ok := NormalizePublicIP(clientIP)
	if !ok {
		return Info{}, false
	}

	var geo Info
	var hasGeo bool
	var negMiss bool
	if l1Info, miss, found := c.getBaseL1(ip); found {
		if miss {
			negMiss = true
		} else if l1Info.HasData() {
			geo = l1Info
			hasGeo = true
		}
	} else if c.cache != nil {
		var cached Info
		if found, _ := c.cache.GetJSON(ctx, batchCachePrefix+ip, &cached); found && cached.HasData() {
			c.setBaseL1(ip, cached, false, c.cacheTTL)
			geo = cached
			hasGeo = true
		}
	}

	if !hasGeo && !negMiss {
		resolved, _, _ := c.baseFlight.Do(ctx, ip, 10*time.Second, func(flightCtx context.Context) (Info, error) {
			var res Info
			var resolvedOK bool
			baseCtx, baseCancel := context.WithTimeout(flightCtx, 3*time.Second)
			geoMap := c.lookupBatch(baseCtx, map[string]struct{}{ip: {}}, false, false)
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
						c.setBaseL1(ip, g, false, c.cacheTTL)
						if c.cache != nil && (g.CountryCode != "" || g.ASN != "") {
							expMs := time.Now().Add(c.cacheTTL).UnixMilli()
							_ = c.cache.PutJSON(flightCtx, batchCachePrefix+ip, g, &expMs)
						}
						break
					}
				}
			}
			if !resolvedOK {
				c.setBaseL1(ip, Info{}, true, c.negTTL)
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
	if l1Loc, miss, found := c.getCNL1(ipv4); found {
		if miss || (l1Loc.Region == "" && l1Loc.City == "") {
			return Location{}, false
		}
		return l1Loc, true
	}

	cacheKey := cnLocationCachePrefix + ipv4
	if c.cache != nil {
		var cached Location
		if found, _ := c.cache.GetJSON(ctx, cacheKey, &cached); found && (cached.Region != "" || cached.City != "") {
			c.setCNL1(ipv4, cached, false, c.cacheTTL)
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
			c.setCNL1(ipv4, Location{}, true, c.negTTL)
			return Location{}, nil
		}
		c.setCNL1(ipv4, resolved, false, c.cacheTTL)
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
