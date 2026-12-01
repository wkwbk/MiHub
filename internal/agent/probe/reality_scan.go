package probe

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/wkwbk/MiSub-Go/internal/agent/protocol"
)

const (
	realityScanSingleTimeout   = 7 * time.Second
	realityScanDiscoverTimeout = 4 * time.Second
	realityScanMaxTargets      = 64
	realityScanMaxConcurrency  = 16
	realityDiscoverCIDRLimit   = 32
)

// DefaultRealityScanCandidates lists curated high-availability TLS 1.3 + H2 domains suitable for REALITY.
var DefaultRealityScanCandidates = []string{
	"www.cloudflare.com:443",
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

var errPrivateTargetBlocked = errors.New("target resolves to a private or loopback IP address (set allowPrivate to override)")

func isPrivateOrReservedIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return true
	}
	if ip4 := ip.To4(); ip4 != nil {
		// Carrier-grade NAT 100.64.0.0/10
		if ip4[0] == 100 && ip4[1] >= 64 && ip4[1] <= 127 {
			return true
		}
	}
	return false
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
	if ip := net.ParseIP(host); ip != nil {
		priv := isPrivateOrReservedIP(ip)
		if priv && !allowPrivate {
			return nil, ip.String(), true, errPrivateTargetBlocked
		}
		d := &net.Dialer{}
		conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(ip.String(), strconv.Itoa(port)))
		return conn, ip.String(), priv, err
	}

	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, "", false, err
	}
	if len(ips) == 0 {
		return nil, "", false, fmt.Errorf("DNS lookup returned no addresses for %s", host)
	}

	var chosenIP string
	var chosenPrivate bool
	for _, addr := range ips {
		priv := isPrivateOrReservedIP(addr.IP)
		if priv && !allowPrivate {
			continue
		}
		chosenIP = addr.IP.String()
		chosenPrivate = priv
		break
	}
	if chosenIP == "" {
		return nil, ips[0].IP.String(), true, errPrivateTargetBlocked
	}

	d := &net.Dialer{}
	conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(chosenIP, strconv.Itoa(port)))
	return conn, chosenIP, chosenPrivate, err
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

	probeCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	start := time.Now()
	conn, resolvedIP, isPriv, err := safeDialReality(probeCtx, dialHost, port, allowPrivate)
	res.IP = resolvedIP
	res.PrivateTarget = isPriv
	if err != nil {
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

// ScanRealityCandidates concurrently probes candidate domains/IPs/CIDRs and sorts feasible & fastest targets first.
func ScanRealityCandidates(ctx context.Context, inputs []string, allowPrivate bool) []protocol.RealityScanResult {
	targets := ParseRealityCandidateInputs(inputs)
	results := make([]protocol.RealityScanResult, len(targets))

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
				results[i] = protocol.RealityScanResult{Target: rawTarget, Reason: ctx.Err().Error()}
				return
			}
			host, port, err := splitRealityTarget(rawTarget)
			if err != nil {
				results[i] = protocol.RealityScanResult{Target: rawTarget, Reason: err.Error()}
				return
			}
			sni := ""
			if net.ParseIP(host) == nil {
				sni = host
			}
			results[i] = probeSingleReality(ctx, host, port, sni, 0, allowPrivate, realityScanDiscoverTimeout)
		}(idx, target)
	}
	wg.Wait()

	sort.SliceStable(results, func(i, j int) bool {
		if results[i].Feasible != results[j].Feasible {
			return results[i].Feasible
		}
		if results[i].CertValid != results[j].CertValid {
			return results[i].CertValid
		}
		li, lj := results[i].LatencyMs, results[j].LatencyMs
		if li <= 0 {
			li = 999999
		}
		if lj <= 0 {
			lj = 999999
		}
		if li != lj {
			return li < lj
		}
		return results[i].Target < results[j].Target
	})
	return results
}
