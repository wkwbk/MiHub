package netutil

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestValidatePublicNetworkAndFetchURL(t *testing.T) {
	blocked := []string{
		"http://localhost/sub",
		"http://127.0.0.1:8080/sub",
		"http://10.0.0.1/sub",
		"http://172.16.0.1/sub",
		"http://192.168.1.1/sub",
		"http://169.254.169.254/latest/meta-data",
		"http://100.64.0.1/sub",
		"http://[::1]:8080/sub",
		"http://[fe80::1]/sub",
		"http://[fc00::1]/sub",
		"http://metadata.google.internal/computeMetadata/v1/",
		"http://svc.cluster.local/sub",
		"ftp://example.com/file",
		"file:///etc/passwd",
	}
	for _, raw := range blocked {
		if _, err := ValidatePublicNetworkURL(raw); err == nil {
			t.Fatalf("expected SSRF validation to block %q", raw)
		}
	}

	allowedNet := []string{
		"https://example.com/sub",
		"http://8.8.8.8/sub",
		"https://[2606:4700:4700::1111]/sub",
	}
	for _, raw := range allowedNet {
		if _, err := ValidatePublicNetworkURL(raw); err != nil {
			t.Fatalf("expected %q to be allowed: %v", raw, err)
		}
	}

	// ValidatePublicFetchURL requires GitHub host allowlist (unless public IP literal)
	if _, err := ValidatePublicFetchURL("https://evil.example.com/rules.ini"); err == nil {
		t.Fatal("expected non-GitHub domain to be blocked by ValidatePublicFetchURL")
	}
	if _, err := ValidatePublicFetchURL("https://raw.githubusercontent.com/user/repo/main/list.txt"); err != nil {
		t.Fatalf("expected raw.githubusercontent.com allowed: %v", err)
	}
	if _, err := ValidatePublicFetchURL("https://gist.githubusercontent.com/u/1/raw"); err != nil {
		t.Fatalf("expected gist.githubusercontent.com allowed: %v", err)
	}
}

func TestSafeFetchRedirectsAndPrivateRedirectRejection(t *testing.T) {
	// 1. Server redirects to private IP -> rejected even when initial hop is allowed in test transport?
	// Test genuine SSRF blocking on redirect: initial URL validated; redirect to 127.0.0.1 blocked.
	hop := 0
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hop++
		if hop <= 4 {
			http.Redirect(w, r, "/step/"+string(rune('0'+hop)), http.StatusFound)
			return
		}
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	// >3 redirects rejected even when local test bypass enabled
	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/start", nil)
	if resp, err := SafeFetch(context.Background(), req, FetchOptions{
		MaxRedirects: 3,
		AllowPrivate: true,
	}); err == nil {
		resp.Body.Close()
		t.Fatal("expected >3 redirects to fail")
	} else if !strings.Contains(err.Error(), "too many redirects") {
		t.Fatalf("unexpected error for >3 redirects: %v", err)
	}

	// Private IP check helper directly verifies IPv4-mapped IPv6
	if !IsPrivateOrReservedIP(net.ParseIP("::ffff:127.0.0.1")) {
		t.Fatal("expected ::ffff:127.0.0.1 to be detected as private/loopback")
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestSafeFetchStrictRedirectBlockingAndCredentialStripping(t *testing.T) {
	// 1. Strict SSRF (AllowPrivate: false) rejects redirects to private IPs / non-HTTP schemes.
	for _, badTarget := range []string{
		"http://127.0.0.1/secret",
		"http://169.254.169.254/latest/meta-data",
		"file:///etc/passwd",
	} {
		tr := roundTripFunc(func(r *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusFound,
				Header:     http.Header{"Location": []string{badTarget}},
				Body:       io.NopCloser(strings.NewReader("")),
				Request:    r,
			}, nil
		})
		req, _ := http.NewRequest(http.MethodGet, "https://example.com/start", nil)
		resp, err := SafeFetch(context.Background(), req, FetchOptions{
			AllowPrivate: false,
			Transport:    tr,
		})
		if err == nil {
			resp.Body.Close()
			t.Fatalf("expected strict redirect to %q to be rejected", badTarget)
		}
	}

	// 2. Cross-host redirect strips Authorization, Proxy-Authorization, and Cookie.
	var seenHeaders http.Header
	crossHostTr := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host == "a.example" {
			return &http.Response{
				StatusCode: http.StatusFound,
				Header:     http.Header{"Location": []string{"https://b.example/target"}},
				Body:       io.NopCloser(strings.NewReader("")),
				Request:    r,
			}, nil
		}
		seenHeaders = r.Header.Clone()
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader("ok")),
			Request:    r,
		}, nil
	})
	req, _ := http.NewRequest(http.MethodGet, "https://a.example/start", nil)
	req.Header.Set("Authorization", "Bearer top-secret")
	req.Header.Set("Proxy-Authorization", "Basic abc")
	req.Header.Set("Cookie", "sid=xyz")
	req.Header.Set("X-Custom", "keep-me")
	resp, err := SafeFetch(context.Background(), req, FetchOptions{
		AllowPrivate: false,
		Transport:    crossHostTr,
	})
	if err != nil {
		t.Fatalf("cross-host redirect failed: %v", err)
	}
	resp.Body.Close()
	if seenHeaders.Get("Authorization") != "" || seenHeaders.Get("Proxy-Authorization") != "" || seenHeaders.Get("Cookie") != "" {
		t.Fatalf("expected credentials stripped on cross-host redirect, got %+v", seenHeaders)
	}
	if seenHeaders.Get("X-Custom") != "keep-me" {
		t.Fatalf("expected non-sensitive header preserved, got %q", seenHeaders.Get("X-Custom"))
	}

	// 3. HTTPS -> HTTP downgrade on same host strips sensitive headers; same-origin HTTPS->HTTPS preserves them.
	var downgradeHeaders http.Header
	downgradeTr := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Scheme == "https" && r.URL.Path == "/start" {
			return &http.Response{
				StatusCode: http.StatusFound,
				Header:     http.Header{"Location": []string{"http://a.example/downgraded"}},
				Body:       io.NopCloser(strings.NewReader("")),
				Request:    r,
			}, nil
		}
		downgradeHeaders = r.Header.Clone()
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader("ok")),
			Request:    r,
		}, nil
	})
	req2, _ := http.NewRequest(http.MethodGet, "https://a.example/start", nil)
	req2.Header.Set("Authorization", "Bearer top-secret")
	req2.Header.Set("Cookie", "sid=xyz")
	resp2, err := SafeFetch(context.Background(), req2, FetchOptions{
		AllowPrivate: false,
		Transport:    downgradeTr,
	})
	if err != nil {
		t.Fatalf("downgrade redirect failed: %v", err)
	}
	resp2.Body.Close()
	if downgradeHeaders.Get("Authorization") != "" || downgradeHeaders.Get("Cookie") != "" {
		t.Fatalf("expected credentials stripped on HTTPS->HTTP downgrade, got %+v", downgradeHeaders)
	}

	var sameOriginHeaders http.Header
	sameOriginTr := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/start" {
			return &http.Response{
				StatusCode: http.StatusFound,
				Header:     http.Header{"Location": []string{"https://a.example/next"}},
				Body:       io.NopCloser(strings.NewReader("")),
				Request:    r,
			}, nil
		}
		sameOriginHeaders = r.Header.Clone()
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader("ok")),
			Request:    r,
		}, nil
	})
	req3, _ := http.NewRequest(http.MethodGet, "https://a.example/start", nil)
	req3.Header.Set("Authorization", "Bearer top-secret")
	resp3, err := SafeFetch(context.Background(), req3, FetchOptions{
		AllowPrivate: false,
		Transport:    sameOriginTr,
	})
	if err != nil {
		t.Fatalf("same-origin redirect failed: %v", err)
	}
	resp3.Body.Close()
	if sameOriginHeaders.Get("Authorization") != "Bearer top-secret" {
		t.Fatalf("expected Authorization preserved on same-origin HTTPS redirect, got %q", sameOriginHeaders.Get("Authorization"))
	}

	// 4. Transition/reserved IPv6 prefixes (NAT64, 6to4, Teredo, RFC 9637) must be blocked.
	for _, rawIP := range []string{
		"64:ff9b::127.0.0.1",
		"64:ff9b:1::10.0.0.1",
		"2002:7f00:0001::1",
		"2001::1",
		"fec0::1",
		"3fff::1",
		"100::1",
	} {
		ip := net.ParseIP(rawIP)
		if ip == nil || !IsPrivateOrReservedIP(ip) {
			t.Fatalf("expected %s to be blocked as private/reserved IPv6", rawIP)
		}
	}

	// 5. 307 POST redirect preserves request body via GetBody.
	var redirectedBody string
	postRedirTr := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/step1" {
			return &http.Response{
				StatusCode: http.StatusTemporaryRedirect,
				Header:     http.Header{"Location": []string{"https://a.example/step2"}},
				Body:       io.NopCloser(strings.NewReader("")),
				Request:    r,
			}, nil
		}
		b, _ := io.ReadAll(r.Body)
		redirectedBody = string(b)
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader("ok")),
			Request:    r,
		}, nil
	})
	req4, _ := http.NewRequest(http.MethodPost, "https://a.example/step1", strings.NewReader(`{"hello":"world"}`))
	resp4, err := SafeFetch(context.Background(), req4, FetchOptions{
		AllowPrivate: false,
		Transport:    postRedirTr,
	})
	if err != nil {
		t.Fatalf("307 POST redirect failed: %v", err)
	}
	resp4.Body.Close()
	if redirectedBody != `{"hello":"world"}` {
		t.Fatalf("expected 307 redirect to preserve POST body, got %q", redirectedBody)
	}
}

func TestResolveSafeIPAndSafeDialContext(t *testing.T) {
	ctx := context.Background()

	for _, host := range []string{"localhost", "svc.local", "metadata.google.internal"} {
		if _, err := ResolveSafeIP(ctx, "tcp", host, DialOptions{}); !errors.Is(err, ErrBlockedDestination) {
			t.Fatalf("expected ErrBlockedDestination for %q, got %v", host, err)
		}
	}

	for _, host := range []string{"127.0.0.1", "10.0.0.1", "[::1]"} {
		if _, err := ResolveSafeIP(ctx, "tcp", host, DialOptions{}); !errors.Is(err, ErrPrivateIP) {
			t.Fatalf("expected ErrPrivateIP for %q, got %v", host, err)
		}
	}

	sentinel := errors.New("custom ip rejection")
	gotIP, err := ResolveSafeIP(ctx, "tcp", "8.8.8.8", DialOptions{
		ExtraIPCheck: func(ip net.IP) error {
			if ip.Equal(net.ParseIP("8.8.8.8")) {
				return sentinel
			}
			return nil
		},
	})
	if !errors.Is(err, sentinel) || gotIP == nil || !gotIP.Equal(net.ParseIP("8.8.8.8")) {
		t.Fatalf("expected sentinel error and returned IP 8.8.8.8, got ip=%v err=%v", gotIP, err)
	}

	if _, err := SafeDialContext(ctx, "tcp", "127.0.0.1:1", DialOptions{}); !errors.Is(err, ErrPrivateIP) {
		t.Fatalf("expected SafeDialContext to reject loopback without AllowPrivate, got %v", err)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen: %v", err)
	}
	defer ln.Close()

	done := make(chan struct{})
	go func() {
		defer close(done)
		if c, acceptErr := ln.Accept(); acceptErr == nil {
			_ = c.Close()
		}
	}()

	conn, err := SafeDialContext(ctx, "tcp", ln.Addr().String(), DialOptions{AllowPrivate: true})
	if err != nil {
		t.Fatalf("expected AllowPrivate SafeDialContext to succeed, got %v", err)
	}
	_ = conn.Close()
	<-done
}

func TestOutboundPolicyApplyToFetch(t *testing.T) {
	trPolicy := roundTripFunc(func(r *http.Request) (*http.Response, error) { return nil, nil })
	explicitCalled := false
	trExplicit := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		explicitCalled = true
		return nil, nil
	})

	// Zero policy preserves opts unchanged
	zero := (OutboundPolicy{}).ApplyToFetch(FetchOptions{Timeout: 5 * time.Second})
	if zero.AllowPrivate || zero.Transport != nil || zero.Timeout != 5*time.Second {
		t.Fatalf("unexpected zero policy application: %+v", zero)
	}

	// Policy populates AllowPrivate and nil Transport
	applied := (OutboundPolicy{AllowPrivate: true, Transport: trPolicy}).ApplyToFetch(FetchOptions{Timeout: 5 * time.Second})
	if !applied.AllowPrivate || applied.Transport == nil {
		t.Fatalf("expected policy to populate AllowPrivate and Transport, got %+v", applied)
	}

	// Existing explicit Transport on FetchOptions takes precedence
	preserved := (OutboundPolicy{AllowPrivate: true, Transport: trPolicy}).ApplyToFetch(FetchOptions{Transport: trExplicit})
	req, _ := http.NewRequest(http.MethodGet, "https://example.com", nil)
	_, _ = preserved.Transport.RoundTrip(req)
	if !explicitCalled {
		t.Fatalf("expected explicit Transport to take precedence over policy Transport")
	}
}

func TestSafeFetchMultiHopRedirectHeaderStripping(t *testing.T) {
	// 1. Cross-host redirect followed by same-host redirect must NOT resurrect stripped sensitive headers.
	hopHeaders := make([]http.Header, 0, 3)
	multiHopTr := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		hopHeaders = append(hopHeaders, r.Header.Clone())
		switch r.URL.String() {
		case "https://a.example/1":
			return &http.Response{
				StatusCode: http.StatusFound,
				Header:     http.Header{"Location": []string{"https://evil.example/2"}},
				Body:       io.NopCloser(strings.NewReader("")),
				Request:    r,
			}, nil
		case "https://evil.example/2":
			return &http.Response{
				StatusCode: http.StatusFound,
				Header:     http.Header{"Location": []string{"https://evil.example/3"}},
				Body:       io.NopCloser(strings.NewReader("")),
				Request:    r,
			}, nil
		default:
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader("ok")),
				Request:    r,
			}, nil
		}
	})

	req, _ := http.NewRequest(http.MethodGet, "https://a.example/1", nil)
	req.Header.Set("Authorization", "Bearer top-secret")
	req.Header.Set("Proxy-Authorization", "Basic abc")
	req.Header.Set("Cookie", "sid=xyz")
	req.Header.Set("X-MiHub-Secret", "wh-secret")
	req.Header.Set("X-Custom", "keep-me")
	resp, err := SafeFetch(context.Background(), req, FetchOptions{
		AllowPrivate: false,
		Transport:    multiHopTr,
	})
	if err != nil {
		t.Fatalf("multi-hop cross-host redirect failed: %v", err)
	}
	resp.Body.Close()
	if len(hopHeaders) != 3 {
		t.Fatalf("expected 3 hops, got %d", len(hopHeaders))
	}
	for i := 1; i < len(hopHeaders); i++ {
		h := hopHeaders[i]
		for _, k := range []string{"Authorization", "Proxy-Authorization", "Cookie", "X-MiHub-Secret"} {
			if got := h.Get(k); got != "" {
				t.Fatalf("hop %d leaked %s=%q", i+1, k, got)
			}
		}
		if h.Get("X-Custom") != "keep-me" {
			t.Fatalf("hop %d dropped non-sensitive header X-Custom: %q", i+1, h.Get("X-Custom"))
		}
	}

	// 2. HTTPS -> HTTP -> HTTP downgrade chain must NOT resurrect credentials on hop 3.
	downgradeHops := make([]http.Header, 0, 3)
	downgradeChainTr := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		downgradeHops = append(downgradeHops, r.Header.Clone())
		switch r.URL.String() {
		case "https://a.example/1":
			return &http.Response{
				StatusCode: http.StatusFound,
				Header:     http.Header{"Location": []string{"http://a.example/2"}},
				Body:       io.NopCloser(strings.NewReader("")),
				Request:    r,
			}, nil
		case "http://a.example/2":
			return &http.Response{
				StatusCode: http.StatusFound,
				Header:     http.Header{"Location": []string{"http://a.example/3"}},
				Body:       io.NopCloser(strings.NewReader("")),
				Request:    r,
			}, nil
		default:
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader("ok")),
				Request:    r,
			}, nil
		}
	})

	req2, _ := http.NewRequest(http.MethodGet, "https://a.example/1", nil)
	req2.Header.Set("Authorization", "Bearer top-secret")
	req2.Header.Set("Proxy-Authorization", "Basic abc")
	req2.Header.Set("Cookie", "sid=xyz")
	req2.Header.Set("X-MiHub-Secret", "wh-secret")
	resp2, err := SafeFetch(context.Background(), req2, FetchOptions{
		AllowPrivate: false,
		Transport:    downgradeChainTr,
	})
	if err != nil {
		t.Fatalf("multi-hop downgrade redirect failed: %v", err)
	}
	resp2.Body.Close()
	if len(downgradeHops) != 3 {
		t.Fatalf("expected 3 downgrade hops, got %d", len(downgradeHops))
	}
	for i := 1; i < len(downgradeHops); i++ {
		h := downgradeHops[i]
		for _, k := range []string{"Authorization", "Proxy-Authorization", "Cookie", "X-MiHub-Secret"} {
			if got := h.Get(k); got != "" {
				t.Fatalf("downgrade hop %d leaked %s=%q", i+1, k, got)
			}
		}
	}
}

func TestSafeFetchDisableRedirectsSchemeValidationAndTotalTimeout(t *testing.T) {
	// 1. DisableRedirects / MaxRedirects: NoRedirects rejects even 1 redirect, whereas omitted defaults to 3.
	redirSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/start" {
			http.Redirect(w, r, "/final", http.StatusFound)
			return
		}
		_, _ = w.Write([]byte("final-ok"))
	}))
	defer redirSrv.Close()

	for _, opts := range []FetchOptions{
		{AllowPrivate: true, DisableRedirects: true},
		{AllowPrivate: true, MaxRedirects: NoRedirects},
	} {
		req, _ := http.NewRequest(http.MethodGet, redirSrv.URL+"/start", nil)
		resp, err := SafeFetch(context.Background(), req, opts)
		if err == nil {
			resp.Body.Close()
			t.Fatal("expected redirect to fail when redirects are disabled")
		}
		if !strings.Contains(err.Error(), "too many redirects (max 0)") {
			t.Fatalf("unexpected error when redirects disabled: %v", err)
		}
	}

	reqDefault, _ := http.NewRequest(http.MethodGet, redirSrv.URL+"/start", nil)
	respDefault, err := SafeFetch(context.Background(), reqDefault, FetchOptions{AllowPrivate: true})
	if err != nil {
		t.Fatalf("expected omitted MaxRedirects to follow default 3 hops, got %v", err)
	}
	respDefault.Body.Close()

	// 2. AllowPrivate: true still validates scheme and allowlist (when ValidatePublicFetchURL is specified).
	reqBadScheme, _ := http.NewRequest(http.MethodGet, "file:///etc/passwd", nil)
	if resp, err := SafeFetch(context.Background(), reqBadScheme, FetchOptions{AllowPrivate: true}); err == nil {
		resp.Body.Close()
		t.Fatal("expected non-HTTP scheme rejected even with AllowPrivate")
	}

	badRedirTr := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusFound,
			Header:     http.Header{"Location": []string{"ftp://example.com/file"}},
			Body:       io.NopCloser(strings.NewReader("")),
			Request:    r,
		}, nil
	})
	reqHopBadScheme, _ := http.NewRequest(http.MethodGet, "http://127.0.0.1/start", nil)
	if resp, err := SafeFetch(context.Background(), reqHopBadScheme, FetchOptions{AllowPrivate: true, Transport: badRedirTr}); err == nil {
		resp.Body.Close()
		t.Fatal("expected non-HTTP redirect scheme rejected even with AllowPrivate")
	}

	reqNonAllowlist, _ := http.NewRequest(http.MethodGet, "https://evil.example.com/file", nil)
	if resp, err := SafeFetch(context.Background(), reqNonAllowlist, FetchOptions{AllowPrivate: true, Validator: ValidatePublicFetchURL}); err == nil {
		resp.Body.Close()
		t.Fatal("expected non-allowlist host rejected by ValidatePublicFetchURL even with AllowPrivate")
	}

	// 3. Single overall timeout covers the entire multi-hop redirect chain.
	slowTr := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		time.Sleep(45 * time.Millisecond)
		return &http.Response{
			StatusCode: http.StatusFound,
			Header:     http.Header{"Location": []string{r.URL.String() + "/next"}},
			Body:       io.NopCloser(strings.NewReader("")),
			Request:    r,
		}, nil
	})
	reqSlow, _ := http.NewRequest(http.MethodGet, "http://127.0.0.1/hop", nil)
	if resp, err := SafeFetch(context.Background(), reqSlow, FetchOptions{
		AllowPrivate: true,
		MaxRedirects: 5,
		Timeout:      100 * time.Millisecond,
		Transport:    slowTr,
	}); err == nil {
		resp.Body.Close()
		t.Fatal("expected total timeout across multi-hop redirects")
	}
}

func TestResolveSafeIPsOrderingAndSSRF(t *testing.T) {
	mockLookup := func(_ context.Context, _, _ string) ([]net.IP, error) {
		return []net.IP{
			net.ParseIP("2606:4700::6810:f8f9"),
			net.ParseIP("104.16.248.249"),
			net.ParseIP("2606:4700::6810:f9f9"),
			net.ParseIP("104.16.249.249"),
		}, nil
	}

	ips, err := resolveSafeIPsWithLookup(context.Background(), "tcp", "cloudflare-dns.com", DialOptions{}, mockLookup)
	if err != nil {
		t.Fatalf("expected dual-stack public IPs to succeed, got %v", err)
	}
	if len(ips) != 4 {
		t.Fatalf("expected 4 IPs, got %d", len(ips))
	}
	if ips[0].String() != "104.16.248.249" || ips[1].String() != "104.16.249.249" {
		t.Fatalf("expected IPv4 addresses ordered first, got %v", ips)
	}
	if ips[2].String() != "2606:4700::6810:f8f9" || ips[3].String() != "2606:4700::6810:f9f9" {
		t.Fatalf("expected IPv6 addresses ordered after IPv4, got %v", ips)
	}

	// Non-dual-stack network preserves original order.
	ipsV6Only, err := resolveSafeIPsWithLookup(context.Background(), "tcp6", "cloudflare-dns.com", DialOptions{}, mockLookup)
	if err != nil {
		t.Fatalf("expected tcp6 resolution to succeed, got %v", err)
	}
	if ipsV6Only[0].String() != "2606:4700::6810:f8f9" {
		t.Fatalf("expected original order for tcp6, got %v", ipsV6Only)
	}

	// If any resolved IP is private, the whole lookup must fail with ErrPrivateIP.
	mixedLookup := func(_ context.Context, _, _ string) ([]net.IP, error) {
		return []net.IP{
			net.ParseIP("1.1.1.1"),
			net.ParseIP("192.168.1.10"),
		}, nil
	}
	if _, err := resolveSafeIPsWithLookup(context.Background(), "tcp", "mixed.example.com", DialOptions{}, mixedLookup); !errors.Is(err, ErrPrivateIP) {
		t.Fatalf("expected ErrPrivateIP when any resolved IP is private, got %v", err)
	}
}
