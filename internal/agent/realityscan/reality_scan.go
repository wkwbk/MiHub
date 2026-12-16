package realityscan

import (
	"cmp"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/netutil"
)

const (
	realityScanSingleTimeout   = 7 * time.Second
	realityScanDiscoverTimeout = 4 * time.Second
	realityHTTPProbeTimeout    = 1500 * time.Millisecond
	realityScanMaxTargets      = 64
	realityScanMaxConcurrency  = 16
	realityDiscoverCIDRLimit   = 32
)

// DefaultRealityScanCandidates lists curated high-availability TLS 1.3 + H2 domains suitable for REALITY.
var DefaultRealityScanCandidates = []string{
	"www.microsoft.com:443",
	"www.amazon.com:443",
	"aws.amazon.com:443",
	"www.samsung.com:443",
	"www.nvidia.com:443",
	"www.amd.com:443",
	"www.intel.com:443",
	"www.sony.com:443",
	"dl.google.com:443",
	"www.icloud.com:443",
	"www.apple.com:443",
}

var (
	errPrivateTargetBlocked     = errors.New("target resolves to a private or loopback IP address (set allowPrivate to override)")
	errCloudflareTargetExcluded = errors.New("Cloudflare and Cloudflare-hosted targets are excluded for REALITY")
)

var cloudflareIPPrefixes = mustParsePrefixes([]string{
	// Official Cloudflare IPv4 ranges (https://www.cloudflare.com/ips-v4)
	"173.245.48.0/20",
	"103.21.244.0/22",
	"103.22.200.0/22",
	"103.31.4.0/22",
	"141.101.64.0/18",
	"108.162.192.0/18",
	"190.93.240.0/20",
	"188.114.96.0/20",
	"197.234.240.0/22",
	"198.41.128.0/17",
	"162.158.0.0/15",
	"104.16.0.0/13",
	"104.24.0.0/14",
	"172.64.0.0/13",
	"131.0.72.0/22",
	// Cloudflare public DNS / Anycast IPv4 ranges
	"1.1.1.0/24",
	"1.0.0.0/24",
	// Official Cloudflare IPv6 ranges (https://www.cloudflare.com/ips-v6)
	"2400:cb00::/32",
	"2606:4700::/32",
	"2803:f800::/32",
	"2405:b500::/32",
	"2405:8100::/32",
	"2a06:98c0::/29",
	"2c0f:f248::/32",
})

var cloudflareHostSuffixes = []string{
	"cloudflare.com",
	"cloudflare.net",
	"cloudflare.org",
	"cloudflare-dns.com",
	"cloudflare-ech.com",
	"cloudflare-esni.com",
	"cloudflare-gateway.com",
	"cloudflare-ipfs.com",
	"cloudflareaccess.com",
	"cloudflareclient.com",
	"cloudflareinsights.com",
	"cloudflareok.com",
	"cloudflareportal.com",
	"cloudflarepreview.com",
	"cloudflaressl.com",
	"cloudflarestatus.com",
	"cloudflarestorage.com",
	"cloudflarestream.com",
	"cloudflareworkers.com",
	"cfargotunnel.com",
	"cf-ipfs.com",
	"workers.dev",
	"pages.dev",
	"r2.dev",
	"trycloudflare.com",
	"one.one.one.one",
	"warp.plus",
}

func mustParsePrefixes(cidrs []string) []netip.Prefix {
	out := make([]netip.Prefix, 0, len(cidrs))
	for _, raw := range cidrs {
		out = append(out, netip.MustParsePrefix(raw))
	}
	return out
}

func isCloudflareIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return false
	}
	addr = addr.Unmap()
	for _, p := range cloudflareIPPrefixes {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}

func isCloudflareHostname(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	h = strings.TrimPrefix(h, "*.")
	h = strings.TrimSuffix(h, ".")
	if h == "" {
		return false
	}
	for _, suffix := range cloudflareHostSuffixes {
		if h == suffix || strings.HasSuffix(h, "."+suffix) {
			return true
		}
	}
	return false
}

func isCloudflareCertificates(certs []*x509.Certificate) bool {
	for i, cert := range certs {
		if cert == nil {
			continue
		}
		if i == 0 {
			cn := strings.TrimSpace(cert.Subject.CommonName)
			if isCloudflareHostname(cn) || strings.Contains(strings.ToLower(cn), "cloudflare") {
				return true
			}
			for _, san := range cert.DNSNames {
				if isCloudflareHostname(san) || strings.Contains(strings.ToLower(san), "cloudflare") {
					return true
				}
			}
			for _, org := range cert.Subject.Organization {
				if strings.Contains(strings.ToLower(org), "cloudflare") {
					return true
				}
			}
		}
		if strings.Contains(strings.ToLower(cert.Issuer.CommonName), "cloudflare") {
			return true
		}
		for _, org := range cert.Issuer.Organization {
			if strings.Contains(strings.ToLower(org), "cloudflare") {
				return true
			}
		}
	}
	return false
}

func isCloudflareHTTPHeaders(h http.Header) bool {
	if h == nil {
		return false
	}
	if strings.Contains(strings.ToLower(h.Get("Server")), "cloudflare") {
		return true
	}
	for _, key := range []string{"Cf-Ray", "Cf-Cache-Status", "Cf-Mitigated", "Cf-Bgj", "Cf-Polished"} {
		if strings.TrimSpace(h.Get(key)) != "" {
			return true
		}
	}
	return false
}

func probeCloudflareHTTPHeaders(ctx context.Context, tlsConn *tls.Conn, host string, port int) bool {
	if tlsConn == nil {
		return false
	}
	reqCtx, cancel := context.WithTimeout(ctx, realityHTTPProbeTimeout)
	defer cancel()
	if deadline, ok := reqCtx.Deadline(); ok {
		_ = tlsConn.SetDeadline(deadline)
	}

	var used atomic.Bool
	protocols := new(http.Protocols)
	protocols.SetHTTP1(true)
	protocols.SetHTTP2(true)

	tr := &http.Transport{
		Protocols:         protocols,
		DisableKeepAlives: true,
		DialTLSContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			if used.Swap(true) {
				return nil, errors.New("connection already consumed")
			}
			return tlsConn, nil
		},
	}
	defer tr.CloseIdleConnections()

	targetHost := strings.TrimSpace(host)
	if targetHost == "" {
		targetHost = "localhost"
	}
	reqURL := "https://" + net.JoinHostPort(targetHost, strconv.Itoa(port)) + "/"
	req, err := http.NewRequestWithContext(reqCtx, http.MethodHead, reqURL, nil)
	if err != nil {
		return false
	}
	req.Header.Set("User-Agent", "Mozilla/5.0")

	resp, err := tr.RoundTrip(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return isCloudflareHTTPHeaders(resp.Header)
}

func splitRealityTarget(raw string) (string, int, error) {
	target := strings.TrimSpace(raw)
	if target == "" {
		return "", 0, fmt.Errorf("target is required")
	}
	// Strip URL scheme/path if pasted accidentally
	if idx := strings.Index(target, "://"); idx > 0 {
		target = target[idx+3:]
	}
	if slash := strings.IndexByte(target, '/'); slash >= 0 {
		target = target[:slash]
	}

	host, portStr := target, "443"
	if h, p, err := net.SplitHostPort(target); err == nil {
		host, portStr = h, p
	} else {
		host = strings.Trim(target, "[]")
	}
	host = strings.TrimSpace(host)
	if host == "" {
		return "", 0, fmt.Errorf("invalid target host")
	}
	port, err := strconv.Atoi(strings.TrimSpace(portStr))
	if err != nil || port < 1 || port > 65535 {
		return "", 0, fmt.Errorf("invalid target port %q", portStr)
	}
	return host, port, nil
}

func tlsVersionName(v uint16) string {
	switch v {
	case tls.VersionTLS13:
		return "1.3"
	case tls.VersionTLS12:
		return "1.2"
	case tls.VersionTLS11:
		return "1.1"
	case tls.VersionTLS10:
		return "1.0"
	default:
		return "unknown"
	}
}

func realityCurveName(id tls.CurveID) string {
	switch id {
	case tls.X25519:
		return "X25519"
	case tls.X25519MLKEM768:
		return "X25519MLKEM768"
	case tls.CurveP256:
		return "P-256"
	case tls.CurveP384:
		return "P-384"
	case tls.CurveP521:
		return "P-521"
	case 0:
		return ""
	default:
		return fmt.Sprintf("0x%04x", uint16(id))
	}
}

func filterUsableSANs(dnsNames []string) []string {
	out := make([]string, 0, len(dnsNames))
	seen := make(map[string]struct{})
	for _, n := range dnsNames {
		n = strings.TrimSpace(n)
		if n == "" || strings.HasPrefix(n, "*.") {
			continue
		}
		if _, ok := seen[n]; ok {
			continue
		}
		seen[n] = struct{}{}
		out = append(out, n)
	}
	return out
}

func firstUsableSAN(leaf *x509.Certificate) string {
	if leaf == nil {
		return ""
	}
	cn := strings.TrimSpace(leaf.Subject.CommonName)
	if cn != "" && !strings.HasPrefix(cn, "*.") {
		return cn
	}
	for _, n := range leaf.DNSNames {
		n = strings.TrimSpace(n)
		if n != "" && !strings.HasPrefix(n, "*.") {
			return n
		}
	}
	return ""
}

func writeProxyProtocolHeader(conn net.Conn, xver int) error {
	if xver == 1 {
		_, err := conn.Write([]byte("PROXY TCP4 127.0.0.1 127.0.0.1 12345 443\r\n"))
		return err
	}
	if xver >= 2 {
		// PROXY protocol v2 signature + LOCAL command (0x20) + UNSPEC (0x00) + len 0
		hdr := make([]byte, 16)
		copy(hdr[:12], []byte{0x0d, 0x0a, 0x0d, 0x0a, 0x00, 0x0d, 0x0a, 0x51, 0x55, 0x49, 0x54, 0x0a})
		hdr[12] = 0x20
		hdr[13] = 0x00
		binary.BigEndian.PutUint16(hdr[14:16], 0)
		_, err := conn.Write(hdr)
		return err
	}
	return nil
}

func safeDialReality(ctx context.Context, host string, port int, allowPrivate bool) (net.Conn, string, bool, error) {
	ip, err := netutil.ResolveSafeIP(ctx, "tcp", host, netutil.DialOptions{
		AllowPrivate: allowPrivate,
		ExtraIPCheck: func(candidate net.IP) error {
			if isCloudflareIP(candidate) {
				return errCloudflareTargetExcluded
			}
			return nil
		},
	})
	if err != nil {
		ipStr := ""
		if ip != nil {
			ipStr = ip.String()
		}
		if errors.Is(err, errCloudflareTargetExcluded) {
			return nil, ipStr, false, errCloudflareTargetExcluded
		}
		if errors.Is(err, netutil.ErrBlockedDestination) || errors.Is(err, netutil.ErrPrivateIP) {
			return nil, ipStr, true, errPrivateTargetBlocked
		}
		return nil, ipStr, false, err
	}
	isPriv := netutil.IsPrivateOrReservedIP(ip)
	cleanHost := strings.Trim(strings.TrimSpace(host), "[]")
	if !isPriv && net.ParseIP(cleanHost) == nil {
		if cname, cErr := net.DefaultResolver.LookupCNAME(ctx, cleanHost); cErr == nil && isCloudflareHostname(cname) {
			return nil, ip.String(), false, errCloudflareTargetExcluded
		}
	}
	d := &net.Dialer{}
	conn, dialErr := d.DialContext(ctx, "tcp", net.JoinHostPort(ip.String(), strconv.Itoa(port)))
	return conn, ip.String(), isPriv, dialErr
}

func probeSingleReality(ctx context.Context, dialHost string, port int, sni string, xver int, allowPrivate bool, timeout time.Duration) protocol.RealityScanResult {
	addr := net.JoinHostPort(dialHost, strconv.Itoa(port))
	res := protocol.RealityScanResult{
		Target: addr,
		Host:   dialHost,
		Port:   port,
	}
	if sni != "" {
		res.Host = sni
	}

	if isCloudflareHostname(dialHost) || isCloudflareHostname(sni) {
		res.Cloudflare = true
		res.Reason = errCloudflareTargetExcluded.Error()
		return res
	}

	probeCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	start := time.Now()
	conn, resolvedIP, isPriv, err := safeDialReality(probeCtx, dialHost, port, allowPrivate)
	res.IP = resolvedIP
	res.PrivateTarget = isPriv
	if err != nil {
		if errors.Is(err, errCloudflareTargetExcluded) {
			res.Cloudflare = true
		}
		res.Reason = err.Error()
		return res
	}
	defer conn.Close()
	if deadline, ok := probeCtx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}

	if xver >= 1 {
		if err := writeProxyProtocolHeader(conn, xver); err != nil {
			res.Reason = "proxy protocol header write failed: " + err.Error()
			return res
		}
	}

	cfg := &tls.Config{
		ServerName:         sni,
		InsecureSkipVerify: true,
		NextProtos:         []string{"h2", "http/1.1"},
		CurvePreferences:   []tls.CurveID{tls.X25519, tls.X25519MLKEM768},
		MinVersion:         tls.VersionTLS12,
	}
	tlsConn := tls.Client(conn, cfg)
	if err := tlsConn.HandshakeContext(probeCtx); err != nil {
		res.Reason = "TLS handshake failed: " + err.Error()
		return res
	}
	defer tlsConn.Close()
	res.LatencyMs = time.Since(start).Milliseconds()

	st := tlsConn.ConnectionState()
	res.TLS13 = st.Version == tls.VersionTLS13
	res.TLSVersion = tlsVersionName(st.Version)
	res.ALPN = st.NegotiatedProtocol
	res.H2 = st.NegotiatedProtocol == "h2"
	res.CurveID = realityCurveName(st.CurveID)
	res.X25519 = st.CurveID == tls.X25519 || st.CurveID == tls.X25519MLKEM768

	verifyHost := sni
	if len(st.PeerCertificates) > 0 {
		leaf := st.PeerCertificates[0]
		for _, cert := range st.PeerCertificates {
			res.CertChainBytes += len(cert.Raw)
		}
		res.CertSubject = strings.TrimSpace(leaf.Subject.CommonName)
		if res.CertSubject == "" && len(leaf.DNSNames) > 0 {
			res.CertSubject = leaf.DNSNames[0]
		}
		if len(leaf.Issuer.Organization) > 0 {
			res.CertIssuer = leaf.Issuer.Organization[0]
		} else {
			res.CertIssuer = leaf.Issuer.CommonName
		}
		res.NotAfter = leaf.NotAfter.UTC().Format(time.RFC3339)
		res.ServerNames = filterUsableSANs(leaf.DNSNames)

		if verifyHost == "" {
			if discovered := firstUsableSAN(leaf); discovered != "" {
				verifyHost = discovered
				res.Host = discovered
				res.Target = net.JoinHostPort(discovered, strconv.Itoa(port))
			}
		}

		if verifyHost != "" {
			opts := x509.VerifyOptions{Intermediates: x509.NewCertPool()}
			for _, cert := range st.PeerCertificates[1:] {
				opts.Intermediates.AddCert(cert)
			}
			if _, err := leaf.Verify(opts); err == nil {
				res.CertChainValid = true
			}
			opts.DNSName = verifyHost
			if _, err := leaf.Verify(opts); err == nil {
				res.CertValid = true
			} else if !allowPrivate || !res.PrivateTarget {
				res.Reason = "certificate not trusted: " + err.Error()
			}
		} else {
			res.Reason = "no usable non-wildcard domain in certificate"
		}
	} else {
		res.Reason = "no peer certificate presented"
	}

	if isCloudflareHostname(verifyHost) || isCloudflareCertificates(st.PeerCertificates) {
		res.Cloudflare = true
	} else {
		httpHost := verifyHost
		if httpHost == "" {
			httpHost = dialHost
		}
		if probeCloudflareHTTPHeaders(probeCtx, tlsConn, httpHost, port) {
			res.Cloudflare = true
		}
	}

	if res.Cloudflare {
		res.Feasible = false
		res.Reason = errCloudflareTargetExcluded.Error()
		return res
	}

	res.Feasible = res.TLS13 && res.H2 && res.X25519 && res.CertValid
	if !res.Feasible && res.Reason == "" {
		switch {
		case !res.TLS13:
			res.Reason = "server does not negotiate TLS 1.3"
		case !res.H2:
			res.Reason = "server does not negotiate HTTP/2 (h2)"
		case !res.X25519:
			res.Reason = "server did not use X25519 key exchange"
		default:
			res.Reason = "certificate verification failed"
		}
	}
	return res
}

// ScanRealityTarget tests one operator-supplied REALITY target (host:port + optional SNI + xver).
func ScanRealityTarget(ctx context.Context, target, sni string, xver int, allowPrivate bool) (protocol.RealityScanResult, error) {
	host, port, err := splitRealityTarget(target)
	if err != nil {
		return protocol.RealityScanResult{}, err
	}
	cleanSNI := strings.TrimSpace(sni)
	if cleanSNI == "" && net.ParseIP(host) == nil {
		cleanSNI = host
	}
	return probeSingleReality(ctx, host, port, cleanSNI, xver, allowPrivate, realityScanSingleTimeout), nil
}

func expandCIDRTargets(cidr string, port int, max int) ([]string, error) {
	_, ipNet, err := net.ParseCIDR(strings.TrimSpace(cidr))
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, max)
	for ip := ipNet.IP.Mask(ipNet.Mask); ipNet.Contains(ip); {
		cp := make(net.IP, len(ip))
		copy(cp, ip)
		out = append(out, net.JoinHostPort(cp.String(), strconv.Itoa(port)))
		if len(out) >= max {
			break
		}
		for j := len(ip) - 1; j >= 0; j-- {
			ip[j]++
			if ip[j] > 0 {
				break
			}
		}
	}
	return out, nil
}

// ParseRealityCandidateInputs expands domain, host:port, IP, and CIDR tokens into normalized probe targets.
func ParseRealityCandidateInputs(inputs []string) []string {
	if len(inputs) == 0 {
		return append([]string(nil), DefaultRealityScanCandidates...)
	}
	seen := make(map[string]struct{})
	out := make([]string, 0, realityScanMaxTargets)
	add := func(t string) {
		if len(out) >= realityScanMaxTargets {
			return
		}
		if _, ok := seen[t]; ok {
			return
		}
		seen[t] = struct{}{}
		out = append(out, t)
	}

	for _, raw := range inputs {
		for _, tok := range strings.FieldsFunc(raw, func(r rune) bool {
			return r == ',' || r == '\n' || r == '\r' || r == ';' || r == ' ' || r == '\t'
		}) {
			tok = strings.TrimSpace(tok)
			if tok == "" {
				continue
			}
			if strings.Contains(tok, "/") && !strings.Contains(tok, "://") {
				expanded, err := expandCIDRTargets(tok, 443, realityDiscoverCIDRLimit)
				if err == nil {
					for _, t := range expanded {
						add(t)
					}
					continue
				}
			}
			host, port, err := splitRealityTarget(tok)
			if err != nil {
				continue
			}
			add(net.JoinHostPort(host, strconv.Itoa(port)))
		}
	}
	if len(out) == 0 {
		return append([]string(nil), DefaultRealityScanCandidates...)
	}
	return out
}

// ScanRealityCandidatesWithStats concurrently probes candidate domains/IPs/CIDRs, excludes Cloudflare and Cloudflare-hosted targets, and sorts feasible & fastest targets first.
func ScanRealityCandidatesWithStats(ctx context.Context, inputs []string, allowPrivate bool) ([]protocol.RealityScanResult, int) {
	targets := ParseRealityCandidateInputs(inputs)
	rawResults := make([]protocol.RealityScanResult, len(targets))

	sem := make(chan struct{}, realityScanMaxConcurrency)
	var wg sync.WaitGroup
	for idx, target := range targets {
		wg.Add(1)
		go func(i int, rawTarget string) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				rawResults[i] = protocol.RealityScanResult{Target: rawTarget, Reason: ctx.Err().Error()}
				return
			}
			host, port, err := splitRealityTarget(rawTarget)
			if err != nil {
				rawResults[i] = protocol.RealityScanResult{Target: rawTarget, Reason: err.Error()}
				return
			}
			sni := ""
			if net.ParseIP(host) == nil {
				sni = host
			}
			rawResults[i] = probeSingleReality(ctx, host, port, sni, 0, allowPrivate, realityScanDiscoverTimeout)
		}(idx, target)
	}
	wg.Wait()

	results := make([]protocol.RealityScanResult, 0, len(rawResults))
	filteredCloudflare := 0
	for _, item := range rawResults {
		if item.Cloudflare {
			filteredCloudflare++
			continue
		}
		results = append(results, item)
	}

	slices.SortStableFunc(results, func(a, b protocol.RealityScanResult) int {
		if a.Feasible != b.Feasible {
			if a.Feasible {
				return -1
			}
			return 1
		}
		if a.CertValid != b.CertValid {
			if a.CertValid {
				return -1
			}
			return 1
		}
		li, lj := a.LatencyMs, b.LatencyMs
		if li <= 0 {
			li = 999999
		}
		if lj <= 0 {
			lj = 999999
		}
		if c := cmp.Compare(li, lj); c != 0 {
			return c
		}
		return cmp.Compare(a.Target, b.Target)
	})
	return results, filteredCloudflare
}

// ExecuteScan runs either single-target probe or candidate discovery for Master and Worker.
func ExecuteScan(ctx context.Context, req protocol.RealityScanRequest, allowPrivate bool) (map[string]any, error) {
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode == "" {
		if strings.TrimSpace(req.Target) != "" && len(req.Targets) == 0 {
			mode = "single"
		} else {
			mode = "discover"
		}
	}
	if mode == "single" {
		res, err := ScanRealityTarget(ctx, req.Target, req.SNI, req.Xver, allowPrivate)
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"mode":    "single",
			"result":  res,
			"results": []protocol.RealityScanResult{res},
		}, nil
	}
	inputs := req.Targets
	if len(inputs) == 0 && strings.TrimSpace(req.Target) != "" {
		inputs = []string{req.Target}
	}
	results, filteredCF := ScanRealityCandidatesWithStats(ctx, inputs, allowPrivate)
	return map[string]any{
		"mode":               "discover",
		"results":            results,
		"filteredCloudflare": filteredCF,
	}, nil
}
