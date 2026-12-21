package dnsprovider

import (
	"context"
	"fmt"
	"strings"

	"github.com/wkwbk/MiHub/internal/agent/certmgr/acmedns"
	"github.com/wkwbk/MiHub/internal/agent/cloudflare"
)

const (
	TypeCloudflare = "cloudflare"
	TypeAliyun     = "aliyun"
	TypeDNSPod     = "dnspod"
)

// IsManagedRecordType reports whether raw is one of the managed DNS record types (A, AAAA, CNAME, TXT).
func IsManagedRecordType(raw string) bool {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case "A", "AAAA", "CNAME", "TXT":
		return true
	default:
		return false
	}
}

// Client unifies DNS zone/record management and ACME DNS-01 across multiple DNS providers.
type Client interface {
	acmedns.DNS01Provider
	ProviderType() string
	Verify(ctx context.Context) (string, error)
	ListZones(ctx context.Context) ([]cloudflare.Zone, error)
	ListDNSRecords(ctx context.Context, zoneID string) ([]cloudflare.DNSRecord, error)
	CreateDNSRecord(ctx context.Context, zoneID string, rec cloudflare.DNSRecord) (*cloudflare.DNSRecord, error)
	UpdateDNSRecord(ctx context.Context, zoneID, recordID string, rec cloudflare.DNSRecord) (*cloudflare.DNSRecord, error)
	DeleteDNSRecord(ctx context.Context, zoneID, recordID string) error
	UpsertDNSRecord(ctx context.Context, zoneID string, rec cloudflare.DNSRecord) (*cloudflare.DNSRecord, string, error)
}

func splitSubdomain(fqdn, zoneName string) string {
	host := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(fqdn), "."))
	zone := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(zoneName), "."))
	if host == "" || host == "@" || host == zone {
		return "@"
	}
	suffix := "." + zone
	if strings.HasSuffix(host, suffix) {
		sub := strings.TrimSuffix(host, suffix)
		if sub != "" {
			return sub
		}
	}
	return host
}

func joinFQDN(sub, zoneName string) string {
	s := strings.TrimSuffix(strings.TrimSpace(sub), ".")
	z := strings.TrimSuffix(strings.TrimSpace(zoneName), ".")
	if s == "" || s == "@" || strings.EqualFold(s, z) {
		return z
	}
	if strings.HasSuffix(strings.ToLower(s), "."+strings.ToLower(z)) {
		return s
	}
	return s + "." + z
}

// MatchBestZone finds the longest matching DNS zone suffix for domain.
func MatchBestZone(zones []cloudflare.Zone, domain string) (*cloudflare.Zone, error) {
	return matchBestZone(zones, domain)
}

func matchBestZone(zones []cloudflare.Zone, domain string) (*cloudflare.Zone, error) {
	norm := strings.ToLower(strings.TrimSpace(domain))
	norm = strings.TrimSuffix(norm, ".")
	norm = strings.TrimPrefix(norm, "*.")
	if norm == "" {
		return nil, fmt.Errorf("domain is required")
	}
	var best *cloudflare.Zone
	for i := range zones {
		zName := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(zones[i].Name), "."))
		if zName == "" {
			continue
		}
		if norm == zName || strings.HasSuffix(norm, "."+zName) {
			if best == nil || len(zName) > len(best.Name) {
				cp := zones[i]
				cp.Name = zName
				best = &cp
			}
		}
	}
	if best == nil {
		return nil, fmt.Errorf("no matching DNS zone found for %q", domain)
	}
	return best, nil
}

func presentTXTRecord(ctx context.Context, c Client, domain, fqdn, value string) (func(context.Context) error, error) {
	zones, err := c.ListZones(ctx)
	if err != nil {
		return nil, err
	}
	zone, err := matchBestZone(zones, domain)
	if err != nil {
		return nil, err
	}
	created, err := c.CreateDNSRecord(ctx, zone.ID, cloudflare.DNSRecord{
		Type:    "TXT",
		Name:    fqdn,
		Content: value,
		TTL:     600,
	})
	if err != nil {
		return nil, err
	}
	recID := created.ID
	zoneID := zone.ID
	return func(cleanupCtx context.Context) error {
		if recID == "" {
			return nil
		}
		return c.DeleteDNSRecord(cleanupCtx, zoneID, recID)
	}, nil
}
