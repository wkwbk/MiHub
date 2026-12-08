package cloudflare

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const DefaultBaseURL = "https://api.cloudflare.com/client/v4"

// Client is a pure Go stdlib client for Cloudflare API v4 (Zone:Read + DNS:Edit).
type Client struct {
	Token      string
	BaseURL    string
	HTTPClient *http.Client
}

// NewClient creates a Cloudflare API v4 client using the provided API Token.
func NewClient(token string) *Client {
	return &Client{
		Token:      strings.TrimSpace(token),
		BaseURL:    DefaultBaseURL,
		HTTPClient: &http.Client{Timeout: 30 * time.Second},
	}
}

// TokenVerifyResult describes the response from /user/tokens/verify.
type TokenVerifyResult struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}

// Zone represents a Cloudflare DNS zone (domain).
type Zone struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Status string `json:"status"`
}

// DNSRecord represents a Cloudflare DNS record.
type DNSRecord struct {
	ID      string `json:"id,omitempty"`
	Type    string `json:"type"`
	Name    string `json:"name"`
	Content string `json:"content"`
	TTL     int    `json:"ttl"`
	Proxied *bool  `json:"proxied,omitempty"`
}

type apiError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type apiEnvelope[T any] struct {
	Success bool       `json:"success"`
	Errors  []apiError `json:"errors"`
	Result  T          `json:"result"`
}

func (c *Client) baseURL() string {
	b := strings.TrimRight(strings.TrimSpace(c.BaseURL), "/")
	if b == "" {
		return DefaultBaseURL
	}
	return b
}

func (c *Client) httpClient() *http.Client {
	if c.HTTPClient != nil {
		return c.HTTPClient
	}
	return &http.Client{Timeout: 30 * time.Second}
}

func doJSON[T any](ctx context.Context, c *Client, method, reqPath string, payload any) (T, error) {
	var zero T
	token := strings.TrimSpace(c.Token)
	if token == "" {
		return zero, fmt.Errorf("cloudflare API token is empty")
	}

	var bodyReader io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return zero, err
		}
		bodyReader = bytes.NewReader(raw)
	}

	req, err := http.NewRequestWithContext(ctx, method, c.baseURL()+reqPath, bodyReader)
	if err != nil {
		return zero, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.httpClient().Do(req)
	if err != nil {
		return zero, fmt.Errorf("cloudflare API %s %s: %w", method, reqPath, err)
	}
	defer resp.Body.Close()

	rawResp, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return zero, fmt.Errorf("read cloudflare response %s %s: %w", method, reqPath, err)
	}

	var env apiEnvelope[T]
	if err := json.Unmarshal(rawResp, &env); err != nil {
		return zero, fmt.Errorf("cloudflare HTTP %d on %s %s: invalid JSON response", resp.StatusCode, method, reqPath)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || !env.Success {
		if len(env.Errors) > 0 {
			msgs := make([]string, 0, len(env.Errors))
			for _, e := range env.Errors {
				if e.Code != 0 {
					msgs = append(msgs, fmt.Sprintf("[%d] %s", e.Code, e.Message))
				} else if e.Message != "" {
					msgs = append(msgs, e.Message)
				}
			}
			return zero, fmt.Errorf("cloudflare API HTTP %d: %s", resp.StatusCode, strings.Join(msgs, "; "))
		}
		return zero, fmt.Errorf("cloudflare API HTTP %d on %s %s", resp.StatusCode, method, reqPath)
	}
	return env.Result, nil
}

// VerifyToken checks whether the configured API token is valid and active.
func (c *Client) VerifyToken(ctx context.Context) (*TokenVerifyResult, error) {
	res, err := doJSON[TokenVerifyResult](ctx, c, http.MethodGet, "/user/tokens/verify", nil)
	if err != nil {
		return nil, err
	}
	if !strings.EqualFold(strings.TrimSpace(res.Status), "active") {
		return nil, fmt.Errorf("cloudflare token status is %q (expected active)", res.Status)
	}
	return &res, nil
}

// ListZones returns zones accessible by the configured API token.
func (c *Client) ListZones(ctx context.Context) ([]Zone, error) {
	zones, err := doJSON[[]Zone](ctx, c, http.MethodGet, "/zones?per_page=50", nil)
	if err != nil {
		return nil, err
	}
	return zones, nil
}

// ListDNSRecords lists A, AAAA, CNAME, and TXT records in a zone.
func (c *Client) ListDNSRecords(ctx context.Context, zoneID string) ([]DNSRecord, error) {
	zid := strings.TrimSpace(zoneID)
	if zid == "" {
		return nil, fmt.Errorf("zoneID is required")
	}
	records, err := doJSON[[]DNSRecord](ctx, c, http.MethodGet, "/zones/"+url.PathEscape(zid)+"/dns_records?per_page=100", nil)
	if err != nil {
		return nil, err
	}
	filtered := make([]DNSRecord, 0, len(records))
	for _, r := range records {
		switch strings.ToUpper(strings.TrimSpace(r.Type)) {
		case "A", "AAAA", "CNAME", "TXT":
			r.Type = strings.ToUpper(strings.TrimSpace(r.Type))
			filtered = append(filtered, r)
		}
	}
	return filtered, nil
}

func normalizeRecordInput(rec DNSRecord) (DNSRecord, error) {
	rec.Type = strings.ToUpper(strings.TrimSpace(rec.Type))
	rec.Name = strings.TrimSpace(rec.Name)
	rec.Content = strings.TrimSpace(rec.Content)
	if rec.Type == "" || rec.Name == "" || rec.Content == "" {
		return rec, fmt.Errorf("dns record type, name, and content are required")
	}
	if rec.TTL <= 0 {
		rec.TTL = 1 // Cloudflare automatic TTL
	}
	if rec.Type == "TXT" {
		rec.Proxied = nil
	}
	return rec, nil
}

// CreateDNSRecord creates a DNS record inside zoneID.
func (c *Client) CreateDNSRecord(ctx context.Context, zoneID string, rec DNSRecord) (*DNSRecord, error) {
	zid := strings.TrimSpace(zoneID)
	if zid == "" {
		return nil, fmt.Errorf("zoneID is required")
	}
	norm, err := normalizeRecordInput(rec)
	if err != nil {
		return nil, err
	}
	created, err := doJSON[DNSRecord](ctx, c, http.MethodPost, "/zones/"+url.PathEscape(zid)+"/dns_records", norm)
	if err != nil {
		return nil, err
	}
	return &created, nil
}

// UpdateDNSRecord updates an existing DNS record inside zoneID.
func (c *Client) UpdateDNSRecord(ctx context.Context, zoneID, recordID string, rec DNSRecord) (*DNSRecord, error) {
	zid := strings.TrimSpace(zoneID)
	rid := strings.TrimSpace(recordID)
	if zid == "" || rid == "" {
		return nil, fmt.Errorf("zoneID and recordID are required")
	}
	norm, err := normalizeRecordInput(rec)
	if err != nil {
		return nil, err
	}
	updated, err := doJSON[DNSRecord](ctx, c, http.MethodPut, "/zones/"+url.PathEscape(zid)+"/dns_records/"+url.PathEscape(rid), norm)
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

// DeleteDNSRecord deletes a DNS record from zoneID.
func (c *Client) DeleteDNSRecord(ctx context.Context, zoneID, recordID string) error {
	zid := strings.TrimSpace(zoneID)
	rid := strings.TrimSpace(recordID)
	if zid == "" || rid == "" {
		return fmt.Errorf("zoneID and recordID are required")
	}
	_, err := doJSON[map[string]any](ctx, c, http.MethodDelete, "/zones/"+url.PathEscape(zid)+"/dns_records/"+url.PathEscape(rid), nil)
	return err
}

// FindZoneByDomain matches the most specific Cloudflare zone for a domain or wildcard (e.g. *.example.com).
func (c *Client) FindZoneByDomain(ctx context.Context, domain string) (*Zone, error) {
	norm := strings.ToLower(strings.TrimSpace(domain))
	norm = strings.TrimSuffix(norm, ".")
	norm = strings.TrimPrefix(norm, "*.")
	if norm == "" {
		return nil, fmt.Errorf("domain is required")
	}

	zones, err := c.ListZones(ctx)
	if err != nil {
		return nil, err
	}

	var best *Zone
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
		return nil, fmt.Errorf("no matching Cloudflare zone found for %q", domain)
	}
	return best, nil
}

// PresentTXT creates a temporary ACME DNS-01 TXT record and returns a cleanup callback.
func (c *Client) PresentTXT(ctx context.Context, domain, fqdn, value string) (func(context.Context) error, error) {
	zone, err := c.FindZoneByDomain(ctx, domain)
	if err != nil {
		return nil, err
	}
	created, err := c.CreateDNSRecord(ctx, zone.ID, DNSRecord{
		Type:    "TXT",
		Name:    fqdn,
		Content: value,
		TTL:     60,
	})
	if err != nil {
		return nil, err
	}
	zoneID := zone.ID
	recordID := created.ID
	return func(cleanupCtx context.Context) error {
		if recordID == "" {
			return nil
		}
		return c.DeleteDNSRecord(cleanupCtx, zoneID, recordID)
	}, nil
}
