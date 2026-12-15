package dnsprovider

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/cloudflare"
	"github.com/wkwbk/MiHub/internal/netutil"
)

const DefaultDNSPodBaseURL = "https://dnsapi.cn"

// DNSPodClient implements dnsprovider.Client using DNSPod v1 Token API (ID,Token).
type DNSPodClient struct {
	LoginToken string
	BaseURL    string
	HTTPClient *http.Client
}

func NewDNSPodClient(loginToken string) *DNSPodClient {
	return &DNSPodClient{
		LoginToken: strings.TrimSpace(loginToken),
		BaseURL:    DefaultDNSPodBaseURL,
		HTTPClient: netutil.NewPooledHTTPClient(30 * time.Second),
	}
}

func (c *DNSPodClient) ProviderType() string { return TypeDNSPod }

type dnspodStatus struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (c *DNSPodClient) postForm(ctx context.Context, path string, extra map[string]string, allowCodes ...string) ([]byte, dnspodStatus, error) {
	tok := strings.TrimSpace(c.LoginToken)
	parts := strings.SplitN(tok, ",", 2)
	if len(parts) != 2 || strings.TrimSpace(parts[0]) == "" || strings.TrimSpace(parts[1]) == "" {
		return nil, dnspodStatus{}, fmt.Errorf("DNSPod login_token must be formatted as ID,Token")
	}
	base := strings.TrimRight(strings.TrimSpace(c.BaseURL), "/")
	if base == "" {
		base = DefaultDNSPodBaseURL
	}
	client := c.HTTPClient
	if client == nil {
		client = netutil.NewPooledHTTPClient(30 * time.Second)
	}

	form := url.Values{}
	form.Set("login_token", tok)
	form.Set("format", "json")
	for k, v := range extra {
		if k != "" {
			form.Set(k, v)
		}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+path, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, dnspodStatus{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", "MiHub DNSClient/1.0")

	resp, err := client.Do(req)
	if err != nil {
		return nil, dnspodStatus{}, err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, dnspodStatus{}, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, dnspodStatus{}, fmt.Errorf("DNSPod HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}

	var env struct {
		Status dnspodStatus `json:"status"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, dnspodStatus{}, fmt.Errorf("DNSPod decode %s: %w", path, err)
	}
	if env.Status.Code == "1" {
		return raw, env.Status, nil
	}
	for _, allowed := range allowCodes {
		if env.Status.Code == allowed {
			return raw, env.Status, nil
		}
	}
	return nil, env.Status, fmt.Errorf("DNSPod API %s error [%s]: %s", path, env.Status.Code, env.Status.Message)
}

func (c *DNSPodClient) Verify(ctx context.Context) (string, error) {
	_, _, err := c.postForm(ctx, "/Domain.List", map[string]string{"offset": "0", "length": "1"}, "9")
	if err != nil {
		return "", err
	}
	return "active", nil
}

func (c *DNSPodClient) ListZones(ctx context.Context) ([]cloudflare.Zone, error) {
	const pageSize = 100
	out := make([]cloudflare.Zone, 0)
	for page := 0; page < 50; page++ {
		offset := page * pageSize
		raw, st, err := c.postForm(ctx, "/Domain.List", map[string]string{
			"offset": strconv.Itoa(offset),
			"length": strconv.Itoa(pageSize),
		}, "9")
		if err != nil {
			return nil, err
		}
		if st.Code == "9" {
			break
		}
		var payload struct {
			Domains []struct {
				Name   string `json:"name"`
				Status string `json:"status"`
			} `json:"domains"`
		}
		if err := json.Unmarshal(raw, &payload); err != nil {
			return nil, err
		}
		for _, d := range payload.Domains {
			name := strings.TrimSpace(d.Name)
			if name == "" {
				continue
			}
			status := strings.TrimSpace(d.Status)
			if status == "" || strings.EqualFold(status, "enable") {
				status = "active"
			}
			out = append(out, cloudflare.Zone{
				ID:     name,
				Name:   name,
				Status: status,
			})
		}
		if len(payload.Domains) < pageSize {
			break
		}
	}
	return out, nil
}

func (c *DNSPodClient) ListDNSRecords(ctx context.Context, zoneID string) ([]cloudflare.DNSRecord, error) {
	domain := strings.TrimSuffix(strings.TrimSpace(zoneID), ".")
	if domain == "" {
		return nil, fmt.Errorf("zoneID (domain) is required")
	}
	const pageSize = 500
	out := make([]cloudflare.DNSRecord, 0)
	for page := 0; page < 50; page++ {
		offset := page * pageSize
		raw, st, err := c.postForm(ctx, "/Record.List", map[string]string{
			"domain": domain,
			"offset": strconv.Itoa(offset),
			"length": strconv.Itoa(pageSize),
		}, "10")
		if err != nil {
			return nil, err
		}
		if st.Code == "10" {
			break
		}
		var payload struct {
			Records []struct {
				ID    string `json:"id"`
				Name  string `json:"name"`
				Type  string `json:"type"`
				Value string `json:"value"`
				TTL   string `json:"ttl"`
			} `json:"records"`
		}
		if err := json.Unmarshal(raw, &payload); err != nil {
			return nil, err
		}
		for _, r := range payload.Records {
			recType := strings.ToUpper(strings.TrimSpace(r.Type))
			if !IsManagedRecordType(recType) {
				continue
			}
			ttl, _ := strconv.Atoi(strings.TrimSpace(r.TTL))
			out = append(out, cloudflare.DNSRecord{
				ID:      strings.TrimSpace(r.ID),
				Type:    recType,
				Name:    joinFQDN(r.Name, domain),
				Content: r.Value,
				TTL:     ttl,
			})
		}
		if len(payload.Records) < pageSize {
			break
		}
	}
	return out, nil
}

func (c *DNSPodClient) CreateDNSRecord(ctx context.Context, zoneID string, rec cloudflare.DNSRecord) (*cloudflare.DNSRecord, error) {
	domain := strings.TrimSuffix(strings.TrimSpace(zoneID), ".")
	recType := strings.ToUpper(strings.TrimSpace(rec.Type))
	sub := splitSubdomain(rec.Name, domain)
	ttl := rec.TTL
	if ttl < 600 {
		ttl = 600
	}
	raw, _, err := c.postForm(ctx, "/Record.Create", map[string]string{
		"domain":      domain,
		"sub_domain":  sub,
		"record_type": recType,
		"record_line": "默认",
		"value":       strings.TrimSpace(rec.Content),
		"ttl":         strconv.Itoa(ttl),
	})
	if err != nil {
		return nil, err
	}
	var payload struct {
		Record struct {
			ID string `json:"id"`
		} `json:"record"`
	}
	_ = json.Unmarshal(raw, &payload)
	return &cloudflare.DNSRecord{
		ID:      strings.TrimSpace(payload.Record.ID),
		Type:    recType,
		Name:    joinFQDN(sub, domain),
		Content: strings.TrimSpace(rec.Content),
		TTL:     ttl,
	}, nil
}

func (c *DNSPodClient) resolveRecordLine(ctx context.Context, domain, recordID string) string {
	raw, _, err := c.postForm(ctx, "/Record.Info", map[string]string{
		"domain":    domain,
		"record_id": recordID,
	})
	if err != nil {
		return "默认"
	}
	var payload struct {
		Record struct {
			RecordLine string `json:"record_line"`
		} `json:"record"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return "默认"
	}
	if line := strings.TrimSpace(payload.Record.RecordLine); line != "" {
		return line
	}
	return "默认"
}

func (c *DNSPodClient) UpdateDNSRecord(ctx context.Context, zoneID, recordID string, rec cloudflare.DNSRecord) (*cloudflare.DNSRecord, error) {
	domain := strings.TrimSuffix(strings.TrimSpace(zoneID), ".")
	rid := strings.TrimSpace(recordID)
	if rid == "" {
		return nil, fmt.Errorf("recordID is required")
	}
	recType := strings.ToUpper(strings.TrimSpace(rec.Type))
	sub := splitSubdomain(rec.Name, domain)
	ttl := rec.TTL
	if ttl < 600 {
		ttl = 600
	}
	recordLine := c.resolveRecordLine(ctx, domain, rid)
	if _, _, err := c.postForm(ctx, "/Record.Modify", map[string]string{
		"domain":      domain,
		"record_id":   rid,
		"sub_domain":  sub,
		"record_type": recType,
		"record_line": recordLine,
		"value":       strings.TrimSpace(rec.Content),
		"ttl":         strconv.Itoa(ttl),
	}); err != nil {
		return nil, err
	}
	return &cloudflare.DNSRecord{
		ID:      rid,
		Type:    recType,
		Name:    joinFQDN(sub, domain),
		Content: strings.TrimSpace(rec.Content),
		TTL:     ttl,
	}, nil
}

func (c *DNSPodClient) DeleteDNSRecord(ctx context.Context, zoneID, recordID string) error {
	domain := strings.TrimSuffix(strings.TrimSpace(zoneID), ".")
	rid := strings.TrimSpace(recordID)
	if domain == "" || rid == "" {
		return fmt.Errorf("zoneID and recordID are required")
	}
	_, _, err := c.postForm(ctx, "/Record.Remove", map[string]string{
		"domain":    domain,
		"record_id": rid,
	})
	return err
}

func (c *DNSPodClient) UpsertDNSRecord(ctx context.Context, zoneID string, rec cloudflare.DNSRecord) (*cloudflare.DNSRecord, string, error) {
	domain := strings.TrimSuffix(strings.TrimSpace(zoneID), ".")
	recType := strings.ToUpper(strings.TrimSpace(rec.Type))
	targetName := joinFQDN(splitSubdomain(rec.Name, domain), domain)

	records, err := c.ListDNSRecords(ctx, domain)
	if err != nil {
		return nil, "", err
	}
	for _, existing := range records {
		if strings.EqualFold(existing.Type, recType) && strings.EqualFold(strings.TrimSuffix(existing.Name, "."), targetName) {
			updated, err := c.UpdateDNSRecord(ctx, domain, existing.ID, rec)
			if err != nil {
				return nil, "", err
			}
			return updated, "updated", nil
		}
	}
	created, err := c.CreateDNSRecord(ctx, domain, rec)
	if err != nil {
		return nil, "", err
	}
	return created, "created", nil
}

func (c *DNSPodClient) PresentTXT(ctx context.Context, domain, fqdn, value string) (func(context.Context) error, error) {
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
