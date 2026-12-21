package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/wkwbk/MiHub/internal/core"
	"github.com/wkwbk/MiHub/internal/geoip"
	"github.com/wkwbk/MiHub/internal/netutil"
	"github.com/wkwbk/MiHub/internal/repo"
)

var (
	cdnASNs = map[string]string{
		"AS13335": "Cloudflare", "AS209242": "Cloudflare", "AS132892": "Cloudflare",
		"AS54113": "Fastly", "AS20940": "Akamai", "AS16625": "Akamai",
		"AS32787": "Akamai", "AS19551": "Imperva", "AS199524": "Gcore",
		"AS60068": "CDN77", "AS200019": "CDN77", "AS15133": "Edgio",
		"AS393560": "BunnyCDN", "AS20446": "Highwinds", "AS33438": "StackPath",
	}
	cdnOrgRegexes = []struct {
		re       *regexp.Regexp
		provider string
	}{
		{regexp.MustCompile(`(?i)cloudflare`), "Cloudflare"},
		{regexp.MustCompile(`(?i)fastly`), "Fastly"},
		{regexp.MustCompile(`(?i)cloudfront`), "CloudFront"},
		{regexp.MustCompile(`(?i)akamai`), "Akamai"},
		{regexp.MustCompile(`(?i)imperva|incapsula`), "Imperva"},
		{regexp.MustCompile(`(?i)g-?core`), "Gcore"},
		{regexp.MustCompile(`(?i)bunny\s?cdn|bunnyway`), "BunnyCDN"},
		{regexp.MustCompile(`(?i)cdn77|datacamp.*cdn`), "CDN77"},
	}
	cdnCIDRs = []struct {
		pfx      netip.Prefix
		provider string
	}{
		{netip.MustParsePrefix("173.245.48.0/20"), "Cloudflare"},
		{netip.MustParsePrefix("103.21.244.0/22"), "Cloudflare"},
		{netip.MustParsePrefix("103.22.200.0/22"), "Cloudflare"},
		{netip.MustParsePrefix("103.31.4.0/22"), "Cloudflare"},
		{netip.MustParsePrefix("141.101.64.0/18"), "Cloudflare"},
		{netip.MustParsePrefix("108.162.192.0/18"), "Cloudflare"},
		{netip.MustParsePrefix("190.93.240.0/20"), "Cloudflare"},
		{netip.MustParsePrefix("188.114.96.0/20"), "Cloudflare"},
		{netip.MustParsePrefix("197.234.240.0/22"), "Cloudflare"},
		{netip.MustParsePrefix("198.41.128.0/17"), "Cloudflare"},
		{netip.MustParsePrefix("162.158.0.0/15"), "Cloudflare"},
		{netip.MustParsePrefix("104.16.0.0/13"), "Cloudflare"},
		{netip.MustParsePrefix("104.24.0.0/14"), "Cloudflare"},
		{netip.MustParsePrefix("172.64.0.0/13"), "Cloudflare"},
		{netip.MustParsePrefix("131.0.72.0/22"), "Cloudflare"},
		{netip.MustParsePrefix("151.101.0.0/16"), "Fastly"},
		{netip.MustParsePrefix("199.232.0.0/16"), "Fastly"},
	}
)

const dohEndpointCooldownTTL = 5 * time.Minute

var defaultDoHEndpoints = []string{
	"https://cloudflare-dns.com/dns-query",
	"https://doh.pub/dns-query",
	"https://dns.alidns.com/resolve",
}

type probeService struct {
	mu                 sync.RWMutex
	cache              *repo.CacheRepo
	geo                *geoip.Client
	outbound           netutil.OutboundPolicy
	allowPrivateTcping bool
	dohEndpoint        string
	dohEndpoints       []string
	dohCooldown        map[string]time.Time
	systemLookupIP     func(ctx context.Context, network, host string) ([]net.IP, error)
}

type tcpingTarget struct {
	ID   string
	Host string
	Port int
}

type inspectNodeInput struct {
	ID  string
	URL string
}

func newProbeService(cache *repo.CacheRepo, outbound netutil.OutboundPolicy) *probeService {
	s := &probeService{
		cache:          cache,
		outbound:       outbound,
		dohCooldown:    make(map[string]time.Time),
		systemLookupIP: net.DefaultResolver.LookupIP,
	}
	s.rebuildGeoClient(geoip.FetchConfig{
		AllowPrivate: outbound.AllowPrivate,
		Transport:    outbound.Transport,
	}, "")
	return s
}

func (s *probeService) rebuildGeoClient(fetchCfg geoip.FetchConfig, ipApiEp string) {
	opts := geoip.ClientOptions{
		Cache: s.cache,
		Fetch: fetchCfg,
	}
	if ipApiEp != "" || fetchCfg.Transport != nil {
		opts.BatchProvider = &geoip.IPAPIBatchProvider{Endpoint: ipApiEp, Fetch: fetchCfg}
		opts.SingleFallbacks = []geoip.SingleProvider{}
		opts.CNProviders = []geoip.CNLocationProvider{}
	}
	s.geo = geoip.NewClient(opts)
}

func (s *probeService) ConfigureTestNetwork(cfg NetworkTestConfig) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.outbound = cfg.Outbound
	s.allowPrivateTcping = cfg.AllowPrivateTcping
	s.dohEndpoint = cfg.DoHEndpoint
	s.dohEndpoints = nil
	s.dohCooldown = make(map[string]time.Time)
	s.rebuildGeoClient(geoip.FetchConfig{
		AllowPrivate: cfg.Outbound.AllowPrivate,
		Transport:    cfg.Outbound.Transport,
	}, cfg.IPAPIEndpoint)
}

// Tcping runs concurrent TCP dial probes (concurrency 10) with SSRF/private-IP guards.
func (s *probeService) Tcping(ctx context.Context, targets []tcpingTarget, timeoutMs int) map[string]map[string]any {
	timeout := time.Duration(timeoutMs) * time.Millisecond
	results := make(map[string]map[string]any, len(targets))
	var resMu sync.Mutex
	sem := make(chan struct{}, 10)
	var wg sync.WaitGroup

	for _, t := range targets {
		wg.Add(1)
		go func(task tcpingTarget) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			entry := s.probeSingleTCP(ctx, task, timeoutMs, timeout)
			resMu.Lock()
			results[task.ID] = entry
			resMu.Unlock()
		}(t)
	}
	wg.Wait()
	return results
}

func (s *probeService) probeSingleTCP(ctx context.Context, task tcpingTarget, timeoutMs int, timeout time.Duration) map[string]any {
	if task.Host == "" || task.Port < 1 || task.Port > 65535 {
		return map[string]any{"status": "error", "latency": -1, "mode": "tcping", "message": "Invalid host or port"}
	}
	s.mu.RLock()
	allowPrivateTcping := s.allowPrivateTcping
	s.mu.RUnlock()
	targetAddr := net.JoinHostPort(task.Host, strconv.Itoa(task.Port))
	if !allowPrivateTcping {
		safeIP, err := netutil.ResolveSafeIP(ctx, "tcp", task.Host, netutil.DialOptions{})
		if err != nil {
			if errors.Is(err, netutil.ErrBlockedDestination) || errors.Is(err, netutil.ErrPrivateIP) {
				return map[string]any{"status": "error", "latency": -1, "mode": "tcping", "message": "Private or restricted address"}
			}
			if errors.Is(err, netutil.ErrDNSResolutionFailed) {
				return map[string]any{"status": "error", "latency": -1, "mode": "tcping", "message": "DNS resolution failed"}
			}
			return map[string]any{"status": "error", "latency": -1, "mode": "tcping", "message": err.Error()}
		}
		targetAddr = net.JoinHostPort(safeIP.String(), strconv.Itoa(task.Port))
	}

	started := time.Now()
	dialer := &net.Dialer{Timeout: timeout}
	conn, dialErr := dialer.DialContext(ctx, "tcp", targetAddr)
	if dialErr != nil {
		if ne, ok := dialErr.(net.Error); ok && ne.Timeout() {
			return map[string]any{"status": "timeout", "latency": timeoutMs, "mode": "tcping"}
		}
		return map[string]any{"status": "error", "latency": -1, "mode": "tcping", "message": dialErr.Error()}
	}
	_ = conn.Close()
	lat := int(time.Since(started).Milliseconds())
	if lat < 1 {
		lat = 1
	}
	return map[string]any{"status": "ok", "latency": lat, "mode": "tcping"}
}

// InspectNodes resolves domains via DoH (6h cache), queries ip-api batch geo (24h cache), and classifies CDN/Relay/Direct.
func (s *probeService) InspectNodes(ctx context.Context, inputs []inspectNodeInput, forceRefresh bool) map[string]map[string]any {
	type parsedNode struct {
		id     string
		server string
		port   string
		proto  string
		net    string
		isIP   bool
		isUDP  bool
	}
	items := make([]parsedNode, 0, len(inputs))
	domains := make(map[string]struct{})
	ipsSet := make(map[string]struct{})

	for _, in := range inputs {
		ir := core.ParseURLToNodeIRRaw(in.URL)
		if ir == nil || ir.Server == "" {
			continue
		}
		srv := strings.Trim(strings.TrimSpace(ir.Server), "[]")
		isIP := net.ParseIP(srv) != nil
		if isIP {
			ipsSet[srv] = struct{}{}
		} else {
			domains[strings.ToLower(srv)] = struct{}{}
		}
		netType := "tcp"
		if ir.Transport != nil && ir.Transport.Type != "" {
			netType = strings.ToLower(ir.Transport.Type)
		}
		proto := strings.ToLower(ir.Protocol)
		isUDP := proto == "hysteria" || proto == "hysteria2" || proto == "hy2" || proto == "tuic" || proto == "wireguard" || proto == "wg"
		items = append(items, parsedNode{
			id:     in.ID,
			server: srv,
			port:   strconv.Itoa(ir.Port),
			proto:  proto,
			net:    netType,
			isIP:   isIP,
			isUDP:  isUDP,
		})
	}

	domainToIP := make(map[string]string, len(domains))
	if len(domains) > 0 {
		domainList := make([]string, 0, len(domains))
		for dom := range domains {
			domainList = append(domainList, dom)
		}
		workerCount := min(len(domainList), 10)
		jobs := make(chan string, len(domainList))
		for _, dom := range domainList {
			jobs <- dom
		}
		close(jobs)

		var mu sync.Mutex
		var wg sync.WaitGroup
		wg.Add(workerCount)
		for i := 0; i < workerCount; i++ {
			go func() {
				defer wg.Done()
				for dom := range jobs {
					if ctx.Err() != nil {
						return
					}
					if resolvedIP := s.resolveDomainDoH(ctx, dom, forceRefresh); resolvedIP != "" {
						mu.Lock()
						domainToIP[dom] = resolvedIP
						ipsSet[resolvedIP] = struct{}{}
						mu.Unlock()
					}
				}
			}()
		}
		wg.Wait()
	}

	geoByIP := s.lookupIPGeoBatch(ctx, ipsSet, forceRefresh)

	results := make(map[string]map[string]any, len(items))
	for _, it := range items {
		ip := it.server
		if !it.isIP {
			ip = domainToIP[strings.ToLower(it.server)]
		}
		geo := geoByIP[ip]
		cdnProvider := detectCDNProvider(ip, geo.ASN, geo.Org, geo.ISP)
		netType := "unknown"
		isRelay := false
		if cdnProvider != "" {
			netType = "cdn"
		} else if ip != "" {
			netType = "direct"
			if isDomesticCountry(geo.CountryCode) {
				netType = "relay"
				isRelay = true
			}
		}
		countryName := countryCodeToChineseName(geo.CountryCode)
		if countryName == "" {
			countryName = geo.Country
		}
		results[it.id] = map[string]any{
			"id":          it.id,
			"server":      it.server,
			"port":        it.port,
			"ip":          ip,
			"isDomain":    !it.isIP,
			"protocol":    it.proto,
			"network":     it.net,
			"isUdpOnly":   it.isUDP,
			"countryCode": geo.CountryCode,
			"country":     countryName,
			"flag":        countryCodeToFlag(geo.CountryCode),
			"asn":         geo.ASN,
			"org":         geo.Org,
			"networkType": netType,
			"cdnProvider": cdnProvider,
			"isRelay":     isRelay,
		}
	}
	return results
}

func (s *probeService) resolveDomainDoH(ctx context.Context, domain string, forceRefresh bool) string {
	cacheKey := "node_inspect_dns:" + domain
	if !forceRefresh && s.cache != nil {
		var cached struct {
			IP string `json:"ip"`
		}
		if found, _ := s.cache.GetJSON(ctx, cacheKey, &cached); found && cached.IP != "" {
			return cached.IP
		}
	}

	resolvedIP := s.resolveDomainMultiDoH(ctx, domain)
	if resolvedIP != "" && s.cache != nil {
		expMs := time.Now().Add(6 * time.Hour).UnixMilli()
		_ = s.cache.PutJSON(ctx, cacheKey, map[string]any{"ip": resolvedIP}, &expMs)
	}
	return resolvedIP
}

func (s *probeService) lookupIPGeoBatch(ctx context.Context, ipsSet map[string]struct{}, forceRefresh bool) map[string]geoip.Info {
	s.mu.RLock()
	geo := s.geo
	s.mu.RUnlock()
	if geo == nil {
		return map[string]geoip.Info{}
	}
	return geo.LookupBatch(ctx, ipsSet, forceRefresh)
}

func (s *probeService) LookupClientGeo(ctx context.Context, ip, cfCountry string) (geoip.Info, bool) {
	s.mu.RLock()
	geo := s.geo
	s.mu.RUnlock()
	if geo == nil {
		return geoip.Info{}, false
	}
	return geo.LookupClient(ctx, ip, cfCountry)
}

func (s *probeService) LookupCachedClientGeo(ctx context.Context, ip, cfCountry string) (geoip.Info, bool) {
	s.mu.RLock()
	geo := s.geo
	s.mu.RUnlock()
	if geo == nil {
		return geoip.Info{}, false
	}
	return geo.LookupCachedClient(ctx, ip, cfCountry)
}

func (s *probeService) selectDoHCandidates() (endpoints []string, allowCooldown bool, allowSystemFallback bool, outbound netutil.OutboundPolicy, lookupFn func(context.Context, string, string) ([]net.IP, error)) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	outbound = s.outbound
	lookupFn = s.systemLookupIP

	if s.dohEndpoint != "" {
		return []string{s.dohEndpoint}, false, false, outbound, nil
	}
	if len(s.dohEndpoints) > 0 {
		candidates := s.filterCooldownEndpointsLocked(s.dohEndpoints)
		return candidates, true, lookupFn != nil, outbound, lookupFn
	}
	candidates := s.filterCooldownEndpointsLocked(defaultDoHEndpoints)
	if lookupFn == nil {
		lookupFn = net.DefaultResolver.LookupIP
	}
	return candidates, true, true, outbound, lookupFn
}

func (s *probeService) filterCooldownEndpointsLocked(candidates []string) []string {
	if len(s.dohCooldown) == 0 {
		return candidates
	}
	now := time.Now()
	active := make([]string, 0, len(candidates))
	for _, ep := range candidates {
		if until, ok := s.dohCooldown[ep]; ok && now.Before(until) {
			continue
		}
		active = append(active, ep)
	}
	if len(active) > 0 {
		return active
	}
	return candidates
}

func (s *probeService) markDoHCooldown(endpoint string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dohCooldown == nil {
		s.dohCooldown = make(map[string]time.Time)
	}
	s.dohCooldown[endpoint] = time.Now().Add(dohEndpointCooldownTTL)
}

const resolveDomainL1CacheTTL = 10 * time.Minute

// ResolveDomainsBatch resolves hostnames concurrently using the selected DoH provider (or system DNS)
// with a 10-minute L1 runtime cache.
func (s *probeService) ResolveDomainsBatch(ctx context.Context, domains []string, provider string, ipType string) map[string]string {
	out := make(map[string]string, len(domains))
	if s == nil || len(domains) == 0 {
		return out
	}
	normProvider := strings.ToLower(strings.TrimSpace(provider))
	if normProvider == "" {
		normProvider = "auto"
	}
	normIPType := strings.TrimSpace(ipType)
	if normIPType == "" {
		normIPType = "IPv4"
	}

	var recordTypes []string
	switch normIPType {
	case "IPv6":
		recordTypes = []string{"AAAA"}
	case "IPv4First":
		recordTypes = []string{"A", "AAAA"}
	case "IPv6First":
		recordTypes = []string{"AAAA", "A"}
	default:
		recordTypes = []string{"A"}
		normIPType = "IPv4"
	}

	unique := make([]string, 0, len(domains))
	seen := make(map[string]struct{}, len(domains))
	for _, raw := range domains {
		d := strings.ToLower(strings.Trim(strings.TrimSpace(raw), "[]"))
		if d == "" || net.ParseIP(d) != nil {
			continue
		}
		if _, dup := seen[d]; dup {
			continue
		}
		seen[d] = struct{}{}
		cacheKey := repo.RuntimePrefixResolveDom + normProvider + ":" + normIPType + ":" + d
		if s.cache != nil {
			if cached, ok := s.cache.RuntimeGet(cacheKey); ok {
				if ip, ok2 := cached.(string); ok2 && ip != "" {
					out[d] = ip
					continue
				}
			}
		}
		unique = append(unique, d)
	}
	if len(unique) == 0 {
		return out
	}

	workerCount := min(len(unique), 10)
	jobs := make(chan string, len(unique))
	for _, d := range unique {
		jobs <- d
	}
	close(jobs)

	var mu sync.Mutex
	var wg sync.WaitGroup
	wg.Add(workerCount)
	for i := 0; i < workerCount; i++ {
		go func() {
			defer wg.Done()
			for dom := range jobs {
				if ctx.Err() != nil {
					return
				}
				domCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
				ip := s.resolveSingleDomainWithProvider(domCtx, dom, normProvider, recordTypes)
				cancel()
				if ip == "" {
					continue
				}
				if s.cache != nil {
					cacheKey := repo.RuntimePrefixResolveDom + normProvider + ":" + normIPType + ":" + dom
					s.cache.RuntimeSet(cacheKey, ip, resolveDomainL1CacheTTL)
				}
				mu.Lock()
				out[dom] = ip
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	return out
}

func (s *probeService) resolveSingleDomainWithProvider(ctx context.Context, domain, provider string, recordTypes []string) string {
	var endpoints []string
	allowCooldown := false
	allowSystemFallback := false
	outbound := netutil.OutboundPolicy{}
	var lookupFn func(context.Context, string, string) ([]net.IP, error)

	switch provider {
	case "cloudflare":
		_, _, _, outbound, _ = s.selectDoHCandidates()
		endpoints = []string{"https://cloudflare-dns.com/dns-query"}
	case "alidns":
		_, _, _, outbound, _ = s.selectDoHCandidates()
		endpoints = []string{"https://dns.alidns.com/resolve"}
	case "dnspod":
		_, _, _, outbound, _ = s.selectDoHCandidates()
		endpoints = []string{"https://doh.pub/dns-query"}
	case "google":
		_, _, _, outbound, _ = s.selectDoHCandidates()
		endpoints = []string{"https://dns.google/resolve"}
	case "system":
		_, _, _, outbound, lookupFn = s.selectDoHCandidates()
		if lookupFn == nil {
			lookupFn = net.DefaultResolver.LookupIP
		}
		return lookupSystemDNSWithTypes(ctx, domain, outbound.AllowPrivate, recordTypes, lookupFn)
	default:
		endpoints, allowCooldown, allowSystemFallback, outbound, lookupFn = s.selectDoHCandidates()
	}

	for _, endpoint := range endpoints {
		for _, rt := range recordTypes {
			if ctx.Err() != nil {
				return ""
			}
			ip, networkErr := queryDoHEndpoint(ctx, endpoint, domain, rt, outbound)
			if networkErr {
				if allowCooldown {
					s.markDoHCooldown(endpoint)
				}
				break
			}
			if ip != "" {
				return ip
			}
		}
	}
	if allowSystemFallback && lookupFn != nil && ctx.Err() == nil {
		return lookupSystemDNSWithTypes(ctx, domain, outbound.AllowPrivate, recordTypes, lookupFn)
	}
	return ""
}

func lookupSystemDNSWithTypes(ctx context.Context, domain string, allowPrivate bool, recordTypes []string, lookupFn func(context.Context, string, string) ([]net.IP, error)) string {
	ips, err := lookupFn(ctx, "ip", domain)
	if err != nil || len(ips) == 0 {
		return ""
	}
	for _, rt := range recordTypes {
		wantV4 := rt == "A"
		for _, ip := range ips {
			if ip == nil {
				continue
			}
			if !allowPrivate && netutil.IsPrivateOrReservedIP(ip) {
				continue
			}
			isV4 := ip.To4() != nil
			if wantV4 && isV4 {
				return ip.To4().String()
			}
			if !wantV4 && !isV4 {
				return ip.String()
			}
		}
	}
	return ""
}

func (s *probeService) resolveDomainMultiDoH(ctx context.Context, domain string) string {
	endpoints, allowCooldown, allowSystemFallback, outbound, lookupFn := s.selectDoHCandidates()
	for _, endpoint := range endpoints {
		if ctx.Err() != nil {
			return ""
		}
		ip, networkErr := queryDoHEndpoint(ctx, endpoint, domain, "A", outbound)
		if networkErr {
			if allowCooldown {
				s.markDoHCooldown(endpoint)
			}
			continue
		}
		if ip != "" {
			return ip
		}
		ip6, networkErr6 := queryDoHEndpoint(ctx, endpoint, domain, "AAAA", outbound)
		if networkErr6 {
			if allowCooldown {
				s.markDoHCooldown(endpoint)
			}
			continue
		}
		if ip6 != "" {
			return ip6
		}
	}
	if allowSystemFallback && lookupFn != nil && ctx.Err() == nil {
		return lookupSystemDNS(ctx, domain, outbound.AllowPrivate, lookupFn)
	}
	return ""
}

func queryDoHEndpoint(ctx context.Context, endpoint, domain, recordType string, outbound netutil.OutboundPolicy) (ip string, networkErr bool) {
	sep := "?"
	if strings.Contains(endpoint, "?") {
		sep = "&"
	}
	u := endpoint + sep + "name=" + url.QueryEscape(domain) + "&type=" + url.QueryEscape(recordType)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return "", false
	}
	req.Header.Set("Accept", "application/dns-json")
	resp, err := netutil.SafeFetch(ctx, req, outbound.ApplyToFetch(netutil.FetchOptions{
		Timeout: 3 * time.Second,
	}))
	if err != nil {
		return "", true
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", true
	}
	var parsed struct {
		Answer []struct {
			Type int    `json:"type"`
			Data string `json:"data"`
		} `json:"Answer"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 256<<10)).Decode(&parsed) != nil {
		return "", true
	}
	wantType := 1
	if strings.EqualFold(recordType, "AAAA") {
		wantType = 28
	}
	for _, ans := range parsed.Answer {
		if ans.Type != wantType {
			continue
		}
		parsedIP := net.ParseIP(strings.TrimSpace(ans.Data))
		if parsedIP == nil {
			continue
		}
		if !outbound.AllowPrivate && netutil.IsPrivateOrReservedIP(parsedIP) {
			continue
		}
		return parsedIP.String(), false
	}
	return "", false
}

func lookupSystemDNS(
	ctx context.Context,
	domain string,
	allowPrivate bool,
	lookupFn func(ctx context.Context, network, host string) ([]net.IP, error),
) string {
	sysCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	ips, err := lookupFn(sysCtx, "ip", domain)
	if err != nil || len(ips) == 0 {
		return ""
	}
	var fallbackV6 string
	for _, ip := range ips {
		if ip == nil {
			continue
		}
		if !allowPrivate && netutil.IsPrivateOrReservedIP(ip) {
			continue
		}
		if ip.To4() != nil {
			return ip.String()
		}
		if fallbackV6 == "" {
			fallbackV6 = ip.String()
		}
	}
	return fallbackV6
}

func detectCDNProvider(ip, asn, org, isp string) string {
	if addr, err := netip.ParseAddr(ip); err == nil {
		for _, c := range cdnCIDRs {
			if c.pfx.Contains(addr) {
				return c.provider
			}
		}
	}
	if prov, ok := cdnASNs[strings.ToUpper(strings.TrimSpace(asn))]; ok {
		return prov
	}
	combined := org + " " + isp
	for _, pat := range cdnOrgRegexes {
		if pat.re.MatchString(combined) {
			return pat.provider
		}
	}
	return ""
}

func isDomesticCountry(cc string) bool {
	return strings.EqualFold(strings.TrimSpace(cc), "CN")
}

func countryCodeToFlag(code string) string {
	return core.CountryCodeToFlag(code)
}

func countryCodeToChineseName(code string) string {
	return core.CountryCodeToChineseName(code)
}
