package geoip

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/netutil"
)

var defaultPublicIPv4Endpoints = []string{
	"https://api.ipify.org",
	"https://ifconfig.me",
	"https://ipv4.icanhazip.com",
}

// DetectPublicIPv4 probes external echo endpoints over IPv4 to discover the host's public IPv4.
func DetectPublicIPv4(ctx context.Context) (string, error) {
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	tr := &http.Transport{
		DialContext: func(dCtx context.Context, _ string, addr string) (net.Conn, error) {
			return dialer.DialContext(dCtx, "tcp4", addr)
		},
	}
	defer tr.CloseIdleConnections()
	client := &http.Client{
		Timeout:   5 * time.Second,
		Transport: tr,
	}
	return detectPublicIPv4FromEndpoints(ctx, client, defaultPublicIPv4Endpoints)
}

func detectPublicIPv4FromEndpoints(ctx context.Context, client *http.Client, endpoints []string) (string, error) {
	for _, endpoint := range endpoints {
		reqCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, endpoint, nil)
		if err != nil {
			cancel()
			continue
		}
		req.Header.Set("User-Agent", "curl/8.0")
		resp, err := client.Do(req)
		if err != nil {
			cancel()
			continue
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 128))
		_ = resp.Body.Close()
		cancel()
		if readErr != nil || resp.StatusCode < 200 || resp.StatusCode >= 300 {
			continue
		}
		addr, parseErr := netip.ParseAddr(strings.TrimSpace(string(body)))
		if parseErr != nil || !addr.Is4() {
			continue
		}
		if netutil.IsPrivateOrReservedIP(net.IP(addr.AsSlice())) {
			continue
		}
		return addr.String(), nil
	}
	return "", fmt.Errorf("自动探测公网 IPv4 失败")
}
