package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/wkwbk/MiHub/internal/netutil"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestProbeServiceDoHFallbackAndCooldown(t *testing.T) {
	var primaryCalls atomic.Int32
	var secondaryCalls atomic.Int32

	primarySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		primaryCalls.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer primarySrv.Close()

	secondarySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		secondaryCalls.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"Answer": []map[string]any{{"type": 1, "data": "18.162.97.202"}},
		})
	}))
	defer secondarySrv.Close()

	svc := newProbeService(nil, netutil.OutboundPolicy{AllowPrivate: true})
	svc.dohEndpoints = []string{primarySrv.URL, secondarySrv.URL}
	svc.systemLookupIP = nil

	ip1 := svc.resolveDomainDoH(context.Background(), "node-a.example.com", true)
	if ip1 != "18.162.97.202" {
		t.Fatalf("expected fallback IP 18.162.97.202, got %q", ip1)
	}
	if primaryCalls.Load() != 1 || secondaryCalls.Load() != 1 {
		t.Fatalf("expected primary=1 secondary=1 calls, got primary=%d secondary=%d", primaryCalls.Load(), secondaryCalls.Load())
	}

	// Subsequent query should skip cooled-down primary and hit secondary directly.
	ip2 := svc.resolveDomainDoH(context.Background(), "node-b.example.com", true)
	if ip2 != "18.162.97.202" {
		t.Fatalf("expected secondary IP 18.162.97.202, got %q", ip2)
	}
	if primaryCalls.Load() != 1 {
		t.Fatalf("expected cooled-down primary to be skipped (calls=1), got %d", primaryCalls.Load())
	}
	if secondaryCalls.Load() != 2 {
		t.Fatalf("expected secondary calls=2, got %d", secondaryCalls.Load())
	}
}

func TestProbeServiceDoHAAAAFallback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		qType := r.URL.Query().Get("type")
		if qType == "A" {
			_ = json.NewEncoder(w).Encode(map[string]any{"Answer": []map[string]any{}})
			return
		}
		if qType == "AAAA" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Answer": []map[string]any{{"type": 28, "data": "2606:4700:4700::1111"}},
			})
			return
		}
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer srv.Close()

	svc := newProbeService(nil, netutil.OutboundPolicy{AllowPrivate: true})
	svc.dohEndpoints = []string{srv.URL}
	svc.systemLookupIP = nil

	ip := svc.resolveDomainDoH(context.Background(), "v6only.example.com", true)
	if ip != "2606:4700:4700::1111" {
		t.Fatalf("expected AAAA IP 2606:4700:4700::1111, got %q", ip)
	}
}

func TestProbeServiceSystemDNSFallbackFiltersFakeAndPrivateIPs(t *testing.T) {
	failingTransport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusBadGateway,
			Body:       io.NopCloser(strings.NewReader("bad gateway")),
			Request:    r,
		}, nil
	})

	svc := newProbeService(nil, netutil.OutboundPolicy{
		AllowPrivate: false,
		Transport:    failingTransport,
	})
	svc.dohEndpoints = []string{
		"https://doh-one.example/dns-query",
		"https://doh-two.example/dns-query",
	}
	svc.systemLookupIP = func(_ context.Context, _, _ string) ([]net.IP, error) {
		return []net.IP{
			net.ParseIP("198.18.0.1"),
			net.ParseIP("127.0.0.1"),
			net.ParseIP("2406:da1e:acc:2800:79dc:9b80:83d1:24ee"),
			net.ParseIP("18.162.97.202"),
		}, nil
	}

	ip := svc.resolveDomainDoH(context.Background(), "fallback.example.com", true)
	if ip != "18.162.97.202" {
		t.Fatalf("expected public IPv4 18.162.97.202 after filtering Fake-IP/private IPs, got %q", ip)
	}

	// If system DNS returns only private/Fake-IPs or errors, resolveDomainDoH returns empty string.
	svc.systemLookupIP = func(_ context.Context, _, _ string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("198.18.0.2")}, nil
	}
	if got := svc.resolveDomainDoH(context.Background(), "fakeip-only.example.com", true); got != "" {
		t.Fatalf("expected empty IP when only Fake-IP is returned, got %q", got)
	}

	svc.systemLookupIP = func(_ context.Context, _, _ string) ([]net.IP, error) {
		return nil, errors.New("dns failure")
	}
	if got := svc.resolveDomainDoH(context.Background(), "err.example.com", true); got != "" {
		t.Fatalf("expected empty IP on system DNS error, got %q", got)
	}
}
