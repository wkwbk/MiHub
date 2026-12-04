package api

import (
	"bytes"
	"context"
	"encoding/json"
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

type probeService struct {
	cache              *repo.CacheRepo
	allowPrivateFetch  bool
	allowPrivateTcping bool
	httpTransport      http.RoundTripper
	dohEndpoint        string
	ipAPIEndpoint      string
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

type ipGeoInfo struct {
	CountryCode string `json:"countryCode"`
	Country     string `json:"country"`
	City        string `json:"city,omitempty"`
	ASN         string `json:"asn"`
	Org         string `json:"org"`
	ISP         string `json:"isp"`
}

func newProbeService(cache *repo.CacheRepo) *probeService {
	return &probeService{cache: cache}
}

func (s *probeService) ConfigureTestHooks(allowPrivateFetch, allowPrivateTcping bool, tr http.RoundTripper, dohEp, ipApiEp string) {
	s.allowPrivateFetch = allowPrivateFetch
	s.allowPrivateTcping = allowPrivateTcping
	s.httpTransport = tr
	s.dohEndpoint = dohEp
	s.ipAPIEndpoint = ipApiEp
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
	if !s.allowPrivateTcping && isUnsafeProbeHost(task.Host) {
		return map[string]any{"status": "error", "latency": -1, "mode": "tcping", "message": "Private or restricted address"}
	}
	targetAddr := net.JoinHostPort(task.Host, strconv.Itoa(task.Port))
	if !s.allowPrivateTcping && net.ParseIP(task.Host) == nil {
		ips, dnsErr := net.DefaultResolver.LookupIP(ctx, "ip", task.Host)
		if dnsErr != nil || len(ips) == 0 {
			return map[string]any{"status": "error", "latency": -1, "mode": "tcping", "message": "DNS resolution failed"}
		}
		var safeIP net.IP
		for _, ip := range ips {
			if netutil.IsPrivateOrReservedIP(ip) {
				return map[string]any{"status": "error", "latency": -1, "mode": "tcping", "message": "Private or restricted address"}
			}
			if safeIP == nil {
				safeIP = ip
			}
		}
		if safeIP != nil {
			targetAddr = net.JoinHostPort(safeIP.String(), strconv.Itoa(task.Port))
		}
	}

	started := time.Now()
	conn, dialErr := net.DialTimeout("tcp", targetAddr, timeout)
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
	for dom := range domains {
		if resolvedIP := s.resolveDomainDoH(ctx, dom, forceRefresh); resolvedIP != "" {
			domainToIP[dom] = resolvedIP
			ipsSet[resolvedIP] = struct{}{}
		}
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
			"country":     geo.Country,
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
	resolvedIP := s.queryCloudflareDoH(ctx, domain)
	if resolvedIP != "" && s.cache != nil {
		expMs := time.Now().Add(6 * time.Hour).UnixMilli()
		_ = s.cache.PutJSON(ctx, cacheKey, map[string]any{"ip": resolvedIP}, &expMs)
	}
	return resolvedIP
}

func (s *probeService) lookupIPGeoBatch(ctx context.Context, ipsSet map[string]struct{}, forceRefresh bool) map[string]ipGeoInfo {
	geoByIP := make(map[string]ipGeoInfo, len(ipsSet))
	missingIPs := make([]string, 0)
	for ip := range ipsSet {
		if parsed := net.ParseIP(ip); parsed != nil && netutil.IsPrivateOrReservedIP(parsed) {
			continue
		}
		cacheKey := "node_inspect_ip:" + ip
		if !forceRefresh && s.cache != nil {
			var cached ipGeoInfo
			if found, _ := s.cache.GetJSON(ctx, cacheKey, &cached); found && (cached.CountryCode != "" || cached.ASN != "") {
				geoByIP[ip] = cached
				continue
			}
		}
		missingIPs = append(missingIPs, ip)
	}
	for i := 0; i < len(missingIPs); i += 100 {
		end := i + 100
		if end > len(missingIPs) {
			end = len(missingIPs)
		}
		chunk := missingIPs[i:end]
		batchReqBytes, _ := json.Marshal(chunk)
		ipAPIEndpoint := "http://ip-api.com/batch?fields=status,message,query,countryCode,country,city,as,org,isp"
		if s.ipAPIEndpoint != "" {
			ipAPIEndpoint = s.ipAPIEndpoint
		}
		req, reqErr := http.NewRequestWithContext(ctx, http.MethodPost, ipAPIEndpoint, bytes.NewReader(batchReqBytes))
		if reqErr != nil {
			continue
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := netutil.SafeFetch(ctx, req, netutil.FetchOptions{
			Timeout:             8 * time.Second,
			AllowPrivateForTest: s.allowPrivateFetch,
			Transport:           s.httpTransport,
		})
		if err != nil {
			continue
		}
		var rows []struct {
			Status      string `json:"status"`
			Query       string `json:"query"`
			CountryCode string `json:"countryCode"`
			Country     string `json:"country"`
			City        string `json:"city"`
			As          string `json:"as"`
			Org         string `json:"org"`
			ISP         string `json:"isp"`
		}
		if json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&rows) == nil {
			expMs := time.Now().Add(24 * time.Hour).UnixMilli()
			for _, row := range rows {
				if row.Status != "success" || row.Query == "" {
					continue
				}
				asn := row.As
				if fields := strings.Fields(row.As); len(fields) > 0 {
					asn = fields[0]
				}
				org := row.Org
				if org == "" {
					org = row.ISP
				}
				g := ipGeoInfo{
					CountryCode: row.CountryCode,
					Country:     row.Country,
					City:        row.City,
					ASN:         strings.ToUpper(asn),
					Org:         org,
					ISP:         row.ISP,
				}
				geoByIP[row.Query] = g
				if s.cache != nil {
					_ = s.cache.PutJSON(ctx, "node_inspect_ip:"+row.Query, g, &expMs)
				}
			}
		}
		resp.Body.Close()
	}
	return geoByIP
}

func (s *probeService) queryCloudflareDoH(ctx context.Context, domain string) string {
	base := "https://cloudflare-dns.com/dns-query"
	if s.dohEndpoint != "" {
		base = s.dohEndpoint
	}
	u := base + "?name=" + url.QueryEscape(domain) + "&type=A"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("Accept", "application/dns-json")
	resp, err := netutil.SafeFetch(ctx, req, netutil.FetchOptions{
		Timeout:             5 * time.Second,
		AllowPrivateForTest: s.allowPrivateFetch,
		Transport:           s.httpTransport,
	})
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	var parsed struct {
		Answer []struct {
			Type int    `json:"type"`
			Data string `json:"data"`
		} `json:"Answer"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 256<<10)).Decode(&parsed) != nil {
		return ""
	}
	for _, ans := range parsed.Answer {
		if ans.Type == 1 && net.ParseIP(ans.Data) != nil {
			return ans.Data
		}
	}
	return ""
}

func isUnsafeProbeHost(host string) bool {
	if netutil.IsUnsafeHostname(host) {
		return true
	}
	if ip := net.ParseIP(host); ip != nil && netutil.IsPrivateOrReservedIP(ip) {
		return true
	}
	return false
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
