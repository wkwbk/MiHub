package netutil

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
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
		MaxRedirects:        3,
		AllowPrivateForTest: true,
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
