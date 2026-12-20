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

func countryCodeToChineseName(code string) string {
	return countryCodeZhNames[strings.ToUpper(strings.TrimSpace(code))]
}
