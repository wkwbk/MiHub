package dnsprovider

import (
	"context"
	"fmt"

	"github.com/wkwbk/MiHub/internal/agent/cloudflare"
)

// CloudflareAdapter adapts *cloudflare.Client to the unified dnsprovider.Client interface.
type CloudflareAdapter struct {
	Raw *cloudflare.Client
}

func NewCloudflareAdapter(c *cloudflare.Client) *CloudflareAdapter {
	return &CloudflareAdapter{Raw: c}
}

func (a *CloudflareAdapter) ProviderType() string { return "cloudflare" }

func (a *CloudflareAdapter) Verify(ctx context.Context) (string, error) {
	if a.Raw == nil {
		return "", fmt.Errorf("cloudflare client unavailable")
	}
	res, err := a.Raw.VerifyToken(ctx)
	if err != nil {
		return "", err
	}
	return res.Status, nil
}

func (a *CloudflareAdapter) ListZones(ctx context.Context) ([]cloudflare.Zone, error) {
	return a.Raw.ListZones(ctx)
}

func (a *CloudflareAdapter) ListDNSRecords(ctx context.Context, zoneID string) ([]cloudflare.DNSRecord, error) {
	return a.Raw.ListDNSRecords(ctx, zoneID)
}

func (a *CloudflareAdapter) CreateDNSRecord(ctx context.Context, zoneID string, rec cloudflare.DNSRecord) (*cloudflare.DNSRecord, error) {
	return a.Raw.CreateDNSRecord(ctx, zoneID, rec)
}

func (a *CloudflareAdapter) UpdateDNSRecord(ctx context.Context, zoneID, recordID string, rec cloudflare.DNSRecord) (*cloudflare.DNSRecord, error) {
	return a.Raw.UpdateDNSRecord(ctx, zoneID, recordID, rec)
}

func (a *CloudflareAdapter) DeleteDNSRecord(ctx context.Context, zoneID, recordID string) error {
	return a.Raw.DeleteDNSRecord(ctx, zoneID, recordID)
}

func (a *CloudflareAdapter) UpsertDNSRecord(ctx context.Context, zoneID string, rec cloudflare.DNSRecord) (*cloudflare.DNSRecord, string, error) {
	return a.Raw.UpsertDNSRecord(ctx, zoneID, rec)
}

func (a *CloudflareAdapter) PresentTXT(ctx context.Context, domain, fqdn, value string) (func(context.Context) error, error) {
	return a.Raw.PresentTXT(ctx, domain, fqdn, value)
}
