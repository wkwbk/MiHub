package netutil

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDetectPublicIPv4FromEndpoints(t *testing.T) {
	errSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "down", http.StatusBadGateway)
	}))
	defer errSrv.Close()

	privateSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("127.0.0.1\n"))
	}))
	defer privateSrv.Close()

	v6Srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("2400:3200::1\n"))
	}))
	defer v6Srv.Close()

	publicSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("  1.1.1.1 \n"))
	}))
	defer publicSrv.Close()

	ip, err := DetectPublicIPFromEndpoints(context.Background(), http.DefaultClient, []string{
		errSrv.URL,
		privateSrv.URL,
		v6Srv.URL,
		publicSrv.URL,
	}, false)
	if err != nil || ip != "1.1.1.1" {
		t.Fatalf("unexpected public IPv4 result: ip=%q err=%v", ip, err)
	}
}

func TestDetectPublicIPv6FromEndpoints(t *testing.T) {
	v4Srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("1.1.1.1\n"))
	}))
	defer v4Srv.Close()

	v4MappedV6Srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("::ffff:198.51.100.1\n"))
	}))
	defer v4MappedV6Srv.Close()

	ulaSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("fd00::1\n"))
	}))
	defer ulaSrv.Close()

	publicV6Srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(" 2606:4700:4700::1111 \n"))
	}))
	defer publicV6Srv.Close()

	ip, err := DetectPublicIPFromEndpoints(context.Background(), http.DefaultClient, []string{
		v4Srv.URL,
		v4MappedV6Srv.URL,
		ulaSrv.URL,
		publicV6Srv.URL,
	}, true)
	if err != nil || ip != "2606:4700:4700::1111" {
		t.Fatalf("unexpected public IPv6 result: ip=%q err=%v", ip, err)
	}
}
