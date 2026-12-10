package geoip

import (
	"context"
	"net/http"

	"github.com/wkwbk/MiHub/internal/netutil"
)

// DetectPublicIPv4 probes external echo endpoints over IPv4 to discover the host's public IPv4.
func DetectPublicIPv4(ctx context.Context) (string, error) {
	return netutil.DetectPublicIPv4(ctx)
}

// DetectPublicIPv6 probes external echo endpoints over IPv6 to discover the host's public IPv6.
func DetectPublicIPv6(ctx context.Context) (string, error) {
	return netutil.DetectPublicIPv6(ctx)
}

func detectPublicIPv4FromEndpoints(ctx context.Context, client *http.Client, endpoints []string) (string, error) {
	return netutil.DetectPublicIPFromEndpoints(ctx, client, endpoints, false)
}

func detectPublicIPv6FromEndpoints(ctx context.Context, client *http.Client, endpoints []string) (string, error) {
	return netutil.DetectPublicIPFromEndpoints(ctx, client, endpoints, true)
}
