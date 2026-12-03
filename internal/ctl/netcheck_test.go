package ctl

import (
	"testing"
)

func TestValidatePublicIP(t *testing.T) {
	valid := []struct {
		in   string
		want string
	}{
		{"1.1.1.1", "1.1.1.1"},
		{" 8.8.8.8 ", "8.8.8.8"},
		{"2606:4700:4700::1111", "2606:4700:4700::1111"},
		{"[2001:4860:4860::8888]", "2001:4860:4860::8888"},
		{"2400:3200::1", "2400:3200::1"},
	}
	for _, tc := range valid {
		got, err := ValidatePublicIP(tc.in)
		if err != nil {
			t.Fatalf("ValidatePublicIP(%q) unexpected error: %v", tc.in, err)
		}
		if got != tc.want {
			t.Fatalf("ValidatePublicIP(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	invalid := []string{
		"",
		"   ",
		"not-an-ip",
		"01.1.1.1",
		"256.1.1.1",
		"0.0.0.0",
		"10.0.0.1",
		"100.64.0.1",
		"127.0.0.1",
		"169.254.169.254",
		"172.16.0.1",
		"192.0.2.1",
		"192.168.1.1",
		"198.18.0.1",
		"198.51.100.1",
		"203.0.113.1",
		"224.0.0.1",
		"255.255.255.255",
		"::",
		"::1",
		"::ffff:1.1.1.1",
		"fe80::1",
		"fe80::1%eth0",
		"fc00::1",
		"fd12:3456::1",
		"ff02::1",
		"2001:db8::1",
		"4000::1",
	}
	for _, ip := range invalid {
		if got, err := ValidatePublicIP(ip); err == nil {
			t.Fatalf("ValidatePublicIP(%q) succeeded with %q, expected error", ip, got)
		}
	}
}

func TestValidateHTTPSPortAndDomain(t *testing.T) {
	if port, err := ValidateHTTPSPort("443"); err != nil || port != 443 {
		t.Fatalf("expected 443 valid, got %d, %v", port, err)
	}
	if port, err := ValidateHTTPSPort("28443"); err != nil || port != 28443 {
		t.Fatalf("expected 28443 valid, got %d, %v", port, err)
	}
	for _, bad := range []string{"", "0", "0443", "80", "65536", "-1", "abc"} {
		if _, err := ValidateHTTPSPort(bad); err == nil {
			t.Fatalf("ValidateHTTPSPort(%q) expected error", bad)
		}
	}

	if err := ValidateDomain("panel.example.com"); err != nil {
		t.Fatalf("expected valid domain, got %v", err)
	}
	for _, bad := range []string{"", "localhost", "-bad.example.com", "bad..com"} {
		if err := ValidateDomain(bad); err == nil {
			t.Fatalf("ValidateDomain(%q) expected error", bad)
		}
	}

	p := GenerateRandomHTTPSPort()
	if p < 20000 || p > 50000 {
		t.Fatalf("GenerateRandomHTTPSPort() = %d, out of [20000, 50000]", p)
	}
}

func TestParseNonCaddyListeners(t *testing.T) {
	ssOut := `State  Recv-Q Send-Q Local Address:Port Peer Address:Port Process
LISTEN 0      511    0.0.0.0:80         0.0.0.0:*     users:(("nginx",pid=123,fd=6))
LISTEN 0      511    0.0.0.0:8080       0.0.0.0:*     users:(("other",pid=456,fd=6))
LISTEN 0      4096   *:443              *:*           users:(("caddy",pid=789,fd=9))`

	got80 := ParseNonCaddyListeners("ss", ssOut, 80)
	if len(got80) != 1 || got80[0] == "" {
		t.Fatalf("expected 1 non-caddy listener on :80, got %v", got80)
	}
	got443 := ParseNonCaddyListeners("ss", ssOut, 443)
	if len(got443) != 0 {
		t.Fatalf("expected caddy listener on :443 to be ignored, got %v", got443)
	}

	netstatOut := `Active Internet connections (only servers)
Proto Recv-Q Send-Q Local Address           Foreign Address         State       PID/Program name
tcp        0      0 0.0.0.0:443             0.0.0.0:*               LISTEN      555/apache2`
	gotNS := ParseNonCaddyListeners("netstat", netstatOut, 443)
	if len(gotNS) != 1 {
		t.Fatalf("expected 1 netstat match on :443, got %v", gotNS)
	}
}
