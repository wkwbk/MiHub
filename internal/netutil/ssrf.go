package netutil

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"time"
)

var (
	// ErrBlockedDestination indicates a localhost or internal/reserved hostname was rejected.
	ErrBlockedDestination = errors.New("blocked internal destination")
	// ErrPrivateIP indicates a private, loopback, link-local, or reserved IP was rejected.
	ErrPrivateIP = errors.New("blocked private or reserved IP")
	// ErrDNSResolutionFailed indicates DNS resolution failed or returned no usable IP addresses.
	ErrDNSResolutionFailed = errors.New("DNS resolution failed")
)

// DialOptions configures SSRF-safe IP resolution and TCP dialing.
type DialOptions struct {
	Timeout      time.Duration
	KeepAlive    time.Duration
	AllowPrivate bool
	// ExtraIPCheck runs on every literal or DNS-resolved IP before dialing.
	// Returning a non-nil error aborts resolution/dialing immediately with that error.
	ExtraIPCheck func(ip net.IP) error
}

func ipNetworkForDial(network string) string {
	switch strings.ToLower(strings.TrimSpace(network)) {
	case "tcp4", "ip4":
		return "ip4"
	case "tcp6", "ip6":
		return "ip6"
	default:
		return "ip"
	}
}

func isDualStackNetwork(network string) bool {
	switch strings.ToLower(strings.TrimSpace(network)) {
	case "", "tcp", "ip":
		return true
	default:
		return false
	}
}

func orderIPsIPv4First(ips []net.IP) []net.IP {
	if len(ips) <= 1 {
		return ips
	}
	v4 := make([]net.IP, 0, len(ips))
	v6 := make([]net.IP, 0, len(ips))
	for _, ip := range ips {
		if ip.To4() != nil {
			v4 = append(v4, ip)
		} else {
			v6 = append(v6, ip)
		}
	}
	ordered := make([]net.IP, 0, len(ips))
	ordered = append(ordered, v4...)
	ordered = append(ordered, v6...)
	return ordered
}

// ResolveSafeIP validates host against SSRF rules (and optional ExtraIPCheck), resolving DNS if needed.
func ResolveSafeIP(ctx context.Context, network, host string, opts DialOptions) (net.IP, error) {
	ips, err := resolveSafeIPs(ctx, network, host, opts)
	if err != nil {
		if len(ips) > 0 {
			return ips[0], err
		}
		return nil, err
	}
	return ips[0], nil
}

func resolveSafeIPs(ctx context.Context, network, host string, opts DialOptions) ([]net.IP, error) {
	return resolveSafeIPsWithLookup(ctx, network, host, opts, net.DefaultResolver.LookupIP)
}

func resolveSafeIPsWithLookup(
	ctx context.Context,
	network, host string,
	opts DialOptions,
	lookupFn func(ctx context.Context, network, host string) ([]net.IP, error),
) ([]net.IP, error) {
	cleanHost := strings.Trim(strings.TrimSpace(host), "[]")
	if !opts.AllowPrivate && IsUnsafeHostname(cleanHost) {
		return nil, fmt.Errorf("%w: %s", ErrBlockedDestination, cleanHost)
	}
	if ip := net.ParseIP(cleanHost); ip != nil {
		if opts.ExtraIPCheck != nil {
			if err := opts.ExtraIPCheck(ip); err != nil {
				return []net.IP{ip}, err
			}
		}
		if !opts.AllowPrivate && IsPrivateOrReservedIP(ip) {
			return []net.IP{ip}, fmt.Errorf("%w: %s", ErrPrivateIP, cleanHost)
		}
		return []net.IP{ip}, nil
	}
	ips, err := lookupFn(ctx, ipNetworkForDial(network), cleanHost)
	if err != nil {
		return nil, fmt.Errorf("%w for %s: %w", ErrDNSResolutionFailed, cleanHost, err)
	}
	if len(ips) == 0 {
		return nil, fmt.Errorf("%w: DNS resolution returned no IPs for %s", ErrDNSResolutionFailed, cleanHost)
	}
	for _, ip := range ips {
		if opts.ExtraIPCheck != nil {
			if err := opts.ExtraIPCheck(ip); err != nil {
				return []net.IP{ip}, err
			}
		}
		if !opts.AllowPrivate && IsPrivateOrReservedIP(ip) {
			return []net.IP{ip}, fmt.Errorf("%w: DNS resolved %s to %s", ErrPrivateIP, cleanHost, ip.String())
		}
	}
	if isDualStackNetwork(network) {
		return orderIPsIPv4First(ips), nil
	}
	return ips, nil
}

// SafeDialContext resolves addr with SSRF protection and connects using validated IPs (IPv4-preferred, up to 4 candidates).
func SafeDialContext(ctx context.Context, network, addr string, opts DialOptions) (net.Conn, error) {
	if strings.TrimSpace(network) == "" {
		network = "tcp"
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	keepAlive := opts.KeepAlive
	if keepAlive == 0 {
		keepAlive = 30 * time.Second
	}
	dialer := &net.Dialer{
		Timeout:   timeout,
		KeepAlive: keepAlive,
	}
	if opts.AllowPrivate && opts.ExtraIPCheck == nil {
		return dialer.DialContext(ctx, network, addr)
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	ips, err := resolveSafeIPs(ctx, network, host, opts)
	if err != nil {
		return nil, err
	}
	limit := min(len(ips), 4)
	var lastErr error
	for i := 0; i < limit; i++ {
		if ctx.Err() != nil {
			if lastErr != nil {
				return nil, lastErr
			}
			return nil, ctx.Err()
		}
		conn, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(ips[i].String(), port))
		if dialErr == nil {
			return conn, nil
		}
		lastErr = dialErr
	}
	return nil, lastErr
}

var (
	sharedTransportsOnce     sync.Once
	safeTransportVerify      *http.Transport
	safeTransportInsecure    *http.Transport
	privateTransportVerify   *http.Transport
	privateTransportInsecure *http.Transport
)

func initSharedTransports() {
	baseDialer := &net.Dialer{
		Timeout:   15 * time.Second,
		KeepAlive: 30 * time.Second,
	}
	safeDial := func(dialCtx context.Context, network, addr string) (net.Conn, error) {
		return SafeDialContext(dialCtx, network, addr, DialOptions{
			Timeout:   15 * time.Second,
			KeepAlive: 30 * time.Second,
		})
	}
	newTransport := func(insecure, allowPrivate bool) *http.Transport {
		dialFn := safeDial
		if allowPrivate {
			dialFn = baseDialer.DialContext
		}
		return &http.Transport{
			Proxy:               nil,
			DialContext:         dialFn,
			ForceAttemptHTTP2:   true,
			MaxIdleConns:        100,
			MaxIdleConnsPerHost: 10,
			IdleConnTimeout:     90 * time.Second,
			TLSHandshakeTimeout: 10 * time.Second,
			TLSClientConfig: &tls.Config{
				InsecureSkipVerify: insecure,
			},
		}
	}
	safeTransportVerify = newTransport(false, false)
	safeTransportInsecure = newTransport(true, false)
	privateTransportVerify = newTransport(false, true)
	privateTransportInsecure = newTransport(true, true)
}

func sharedTransport(insecure, allowPrivate bool) *http.Transport {
	sharedTransportsOnce.Do(initSharedTransports)
	if allowPrivate {
		if insecure {
			return privateTransportInsecure
		}
		return privateTransportVerify
	}
	if insecure {
		return safeTransportInsecure
	}
	return safeTransportVerify
}

// NewPooledHTTPClient returns an http.Client sharing http.DefaultTransport's connection pool with the given timeout.
func NewPooledHTTPClient(timeout time.Duration) *http.Client {
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: http.DefaultTransport,
	}
}

var (
	githubFetchExactHosts = map[string]struct{}{
		"raw.githubusercontent.com":  {},
		"github.com":                 {},
		"gist.githubusercontent.com": {},
		"api.github.com":             {},
	}
	githubFetchSuffixes = []string{
		".githubusercontent.com",
		".github.com",
		".github.io",
	}
	cgnatPrefix      = netip.MustParsePrefix("100.64.0.0/10")
	benchmarkPrefix  = netip.MustParsePrefix("198.18.0.0/15")
	testNet1Prefix   = netip.MustParsePrefix("192.0.2.0/24")
	testNet2Prefix   = netip.MustParsePrefix("198.51.100.0/24")
	testNet3Prefix   = netip.MustParsePrefix("203.0.113.0/24")
	ietfProtoPrefix  = netip.MustParsePrefix("192.0.0.0/24")
	thisNetPrefix    = netip.MustParsePrefix("0.0.0.0/8")
	docV6Prefix      = netip.MustParsePrefix("2001:db8::/32")
	nat64WellKnown   = netip.MustParsePrefix("64:ff9b::/96")
	nat64LocalPrefix = netip.MustParsePrefix("64:ff9b:1::/48")
	sixToFourPrefix  = netip.MustParsePrefix("2002::/16")
	teredoPrefix     = netip.MustParsePrefix("2001::/32")
	bmwgV6Prefix     = netip.MustParsePrefix("2001:2::/48")
	siteLocalV6      = netip.MustParsePrefix("fec0::/10")
	docV6NewPrefix   = netip.MustParsePrefix("3fff::/20")
	discardV6Prefix  = netip.MustParsePrefix("100::/64")
	v4CompatV6Prefix = netip.MustParsePrefix("::/96")
)

// URLValidator validates a destination URL before connecting.
type URLValidator func(rawURL string) (*url.URL, error)

// NoRedirects can be passed as FetchOptions.MaxRedirects to explicitly disallow all HTTP redirects.
const NoRedirects = -1

// FetchOptions configures SafeFetch behavior.
type FetchOptions struct {
	Validator          URLValidator
	Timeout            time.Duration
	MaxRedirects       int
	DisableRedirects   bool
	InsecureSkipVerify bool
	// AllowPrivate disables SSRF private/loopback IP blocking strictly inside local unit tests.
	AllowPrivate bool
	Transport    http.RoundTripper
}

// OutboundPolicy configures outbound HTTP/network policy (private-network allowance and optional custom transport).
type OutboundPolicy struct {
	AllowPrivate bool
	Transport    http.RoundTripper
}

// ApplyToFetch returns a copy of opts with AllowPrivate and Transport populated from p.
func (p OutboundPolicy) ApplyToFetch(opts FetchOptions) FetchOptions {
	if p.AllowPrivate {
		opts.AllowPrivate = true
	}
	if p.Transport != nil && opts.Transport == nil {
		opts.Transport = p.Transport
	}
	return opts
}

// IsUnsafeHostname reports whether host is localhost, internal/local domain, or metadata host.
func IsUnsafeHostname(host string) bool {
	cleaned := strings.ToLower(strings.TrimSuffix(strings.Trim(strings.TrimSpace(host), "[]"), "."))
	if cleaned == "" {
		return true
	}
	if cleaned == "localhost" ||
		cleaned == "metadata.google.internal" ||
		cleaned == "metadata" ||
		strings.HasSuffix(cleaned, ".localhost") ||
		strings.HasSuffix(cleaned, ".local") ||
		strings.HasSuffix(cleaned, ".internal") ||
		strings.HasSuffix(cleaned, ".localdomain") {
		return true
	}
	return false
}

// IsPrivateOrReservedIP reports whether ip falls into loopback, private, link-local, CGNAT, benchmark, multicast, or reserved ranges.
func IsPrivateOrReservedIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return true
	}
	addr = addr.Unmap()
	if !addr.IsValid() ||
		addr.IsUnspecified() ||
		addr.IsLoopback() ||
		addr.IsPrivate() ||
		addr.IsLinkLocalUnicast() ||
		addr.IsLinkLocalMulticast() ||
		addr.IsMulticast() ||
		addr.IsInterfaceLocalMulticast() {
		return true
	}
	if addr.Is4() {
		for _, pfx := range []netip.Prefix{
			thisNetPrefix,
			cgnatPrefix,
			benchmarkPrefix,
			ietfProtoPrefix,
			testNet1Prefix,
			testNet2Prefix,
			testNet3Prefix,
		} {
			if pfx.Contains(addr) {
				return true
			}
		}
		// 240.0.0.0/4 & 255.255.255.255
		b := addr.As4()
		if b[0] >= 240 {
			return true
		}
	} else if addr.Is6() {
		for _, pfx := range []netip.Prefix{
			docV6Prefix,
			nat64WellKnown,
			nat64LocalPrefix,
			sixToFourPrefix,
			teredoPrefix,
			bmwgV6Prefix,
			siteLocalV6,
			docV6NewPrefix,
			discardV6Prefix,
			v4CompatV6Prefix,
		} {
			if pfx.Contains(addr) {
				return true
			}
		}
	}
	return false
}

// ValidateHTTPURL parses rawURL and enforces non-empty http/https scheme and hostname.
func ValidateHTTPURL(rawURL string) (*url.URL, error) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return nil, fmt.Errorf("URL cannot be empty")
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return nil, fmt.Errorf("invalid URL format: %w", err)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return nil, fmt.Errorf("unsupported URL scheme %q (only http/https allowed)", u.Scheme)
	}
	host := strings.Trim(strings.TrimSpace(u.Hostname()), "[]")
	if host == "" {
		return nil, fmt.Errorf("URL host cannot be empty")
	}
	return u, nil
}

// ValidatePublicNetworkURL ensures rawURL is http(s) and does not point to localhost or private/reserved IP literals.
func ValidatePublicNetworkURL(rawURL string) (*url.URL, error) {
	u, err := ValidateHTTPURL(rawURL)
	if err != nil {
		return nil, err
	}
	host := strings.Trim(strings.TrimSpace(u.Hostname()), "[]")
	if IsUnsafeHostname(host) {
		return nil, fmt.Errorf("blocked internal or localhost destination: %s", host)
	}
	if ip := net.ParseIP(host); ip != nil && IsPrivateOrReservedIP(ip) {
		return nil, fmt.Errorf("blocked private or reserved IP destination: %s", host)
	}
	return u, nil
}

func validateFetchAllowlistHost(u *url.URL) error {
	host := strings.ToLower(strings.TrimSuffix(strings.Trim(strings.TrimSpace(u.Hostname()), "[]"), "."))
	if ip := net.ParseIP(host); ip != nil {
		return nil
	}
	if _, exact := githubFetchExactHosts[host]; exact {
		return nil
	}
	for _, sfx := range githubFetchSuffixes {
		if strings.HasSuffix(host, sfx) {
			return nil
		}
	}
	return fmt.Errorf("host %q is not in the external fetch allowlist", host)
}

// ValidatePublicFetchURL restricts external fetches to public IP literals or GitHub allowlisted hosts.
func ValidatePublicFetchURL(rawURL string) (*url.URL, error) {
	u, err := ValidatePublicNetworkURL(rawURL)
	if err != nil {
		return nil, err
	}
	if err := validateFetchAllowlistHost(u); err != nil {
		return nil, err
	}
	return u, nil
}

// SafeFetch executes an HTTP request while checking SSRF rules on initial URL, DNS-resolved IPs, and redirect hops (default max 3).
func SafeFetch(ctx context.Context, req *http.Request, opts FetchOptions) (*http.Response, error) {
	if req == nil || req.URL == nil {
		return nil, fmt.Errorf("nil request or URL")
	}
	validator := opts.Validator
	if validator == nil {
		validator = ValidatePublicNetworkURL
	}
	isFetchAllowlist := opts.Validator != nil && reflect.ValueOf(opts.Validator).Pointer() == reflect.ValueOf(ValidatePublicFetchURL).Pointer()
	validateURL := func(rawURL string) error {
		u, err := ValidateHTTPURL(rawURL)
		if err != nil {
			return err
		}
		if !opts.AllowPrivate {
			_, err = validator(rawURL)
			return err
		}
		if isFetchAllowlist {
			return validateFetchAllowlistHost(u)
		}
		return nil
	}
	if err := validateURL(req.URL.String()); err != nil {
		return nil, err
	}

	maxRedirects := opts.MaxRedirects
	switch {
	case opts.DisableRedirects || maxRedirects < 0:
		maxRedirects = 0
	case maxRedirects == 0:
		maxRedirects = 3
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	deadline := time.Now().Add(timeout)
	if ctxDeadline, ok := ctx.Deadline(); ok && ctxDeadline.Before(deadline) {
		deadline = ctxDeadline
	}

	transport := opts.Transport
	if transport == nil {
		transport = sharedTransport(opts.InsecureSkipVerify, opts.AllowPrivate)
	}

	client := &http.Client{
		Transport: transport,
		Timeout:   timeout,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	currReq := req.Clone(ctx)
	for hop := 0; ; hop++ {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return nil, context.DeadlineExceeded
		}
		client.Timeout = remaining
		resp, err := client.Do(currReq)
		if err != nil {
			return nil, err
		}
		if !isRedirectStatus(resp.StatusCode) {
			return resp, nil
		}
		loc := strings.TrimSpace(resp.Header.Get("Location"))
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()

		if loc == "" {
			return nil, fmt.Errorf("redirect response (%d) missing Location header", resp.StatusCode)
		}
		if hop >= maxRedirects {
			return nil, fmt.Errorf("too many redirects (max %d)", maxRedirects)
		}
		targetURL, err := currReq.URL.Parse(loc)
		if err != nil {
			return nil, fmt.Errorf("invalid redirect Location %q: %w", loc, err)
		}
		if err := validateURL(targetURL.String()); err != nil {
			return nil, fmt.Errorf("redirect target rejected: %w", err)
		}

		nextMethod := currReq.Method
		preserveBody := true
		if resp.StatusCode == http.StatusMovedPermanently ||
			resp.StatusCode == http.StatusFound ||
			resp.StatusCode == http.StatusSeeOther {
			if nextMethod != http.MethodGet && nextMethod != http.MethodHead {
				nextMethod = http.MethodGet
				preserveBody = false
			}
		}
		var nextBody io.ReadCloser
		if preserveBody && nextMethod != http.MethodGet && nextMethod != http.MethodHead && req.GetBody != nil {
			if clonedBody, bodyErr := req.GetBody(); bodyErr == nil {
				nextBody = clonedBody
			}
		}
		nextReq, err := http.NewRequestWithContext(ctx, nextMethod, targetURL.String(), nextBody)
		if err != nil {
			if nextBody != nil {
				_ = nextBody.Close()
			}
			return nil, err
		}
		if nextBody != nil && req.GetBody != nil {
			nextReq.GetBody = req.GetBody
			nextReq.ContentLength = req.ContentLength
		}
		crossHost := !strings.EqualFold(targetURL.Host, currReq.URL.Host)
		schemeDowngrade := strings.EqualFold(currReq.URL.Scheme, "https") && !strings.EqualFold(targetURL.Scheme, "https")
		for k, vals := range currReq.Header {
			if strings.EqualFold(k, "Host") {
				continue
			}
			if (crossHost || schemeDowngrade) && isSensitiveRedirectHeader(k) {
				continue
			}
			for _, v := range vals {
				nextReq.Header.Add(k, v)
			}
		}
		currReq = nextReq
	}
}

func isSensitiveRedirectHeader(key string) bool {
	return strings.EqualFold(key, "Authorization") ||
		strings.EqualFold(key, "Proxy-Authorization") ||
		strings.EqualFold(key, "Cookie") ||
		strings.EqualFold(key, "X-MiHub-Secret")
}

func isRedirectStatus(code int) bool {
	return code == http.StatusMovedPermanently ||
		code == http.StatusFound ||
		code == http.StatusSeeOther ||
		code == http.StatusTemporaryRedirect ||
		code == http.StatusPermanentRedirect
}
