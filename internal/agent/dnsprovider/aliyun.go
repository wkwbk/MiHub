package dnsprovider

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/cloudflare"
	"github.com/wkwbk/MiHub/internal/netutil"
)

const DefaultAliyunBaseURL = "https://alidns.aliyuncs.com"

// AliyunClient implements dnsprovider.Client using Aliyun DNS RPC API (2015-01-09) via stdlib HMAC-SHA1 signing.
type AliyunClient struct {
	AccessKeyID     string
	AccessKeySecret string
	BaseURL         string
	HTTPClient      *http.Client
}

func NewAliyunClient(accessKeyID, accessKeySecret string) *AliyunClient {
	return &AliyunClient{
		AccessKeyID:     strings.TrimSpace(accessKeyID),
		AccessKeySecret: strings.TrimSpace(accessKeySecret),
		BaseURL:         DefaultAliyunBaseURL,
		HTTPClient:      netutil.NewPooledHTTPClient(30 * time.Second),
	}
}

func (c *AliyunClient) ProviderType() string { return TypeAliyun }

func aliyunPercentEncode(s string) string {
	enc := url.QueryEscape(s)
	enc = strings.ReplaceAll(enc, "+", "%20")
	enc = strings.ReplaceAll(enc, "*", "%2A")
	enc = strings.ReplaceAll(enc, "%7E", "~")
	return enc
}

func randomNonce() string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func (c *AliyunClient) callRPC(ctx context.Context, action string, params map[string]string, dst any) error {
	if c.AccessKeyID == "" || c.AccessKeySecret == "" {
		return fmt.Errorf("aliyun accessKeyId and accessKeySecret are required")
	}
	base := strings.TrimRight(strings.TrimSpace(c.BaseURL), "/")
	if base == "" {
		base = DefaultAliyunBaseURL
	}
	client := c.HTTPClient
	if client == nil {
		client = netutil.NewPooledHTTPClient(30 * time.Second)
	}

	all := map[string]string{
		"Action":           action,
		"Format":           "JSON",
		"Version":          "2015-01-09",
		"AccessKeyId":      c.AccessKeyID,
		"SignatureMethod":  "HMAC-SHA1",
		"SignatureVersion": "1.0",
		"Timestamp":        time.Now().UTC().Format("2006-01-02T15:04:05Z"),
		"SignatureNonce":   randomNonce(),
	}
	for k, v := range params {
		if k != "" {
			all[k] = v
		}
	}

	keys := make([]string, 0, len(all))
	for k := range all {
		keys = append(keys, k)
	}
	slices.Sort(keys)

	pairs := make([]string, 0, len(keys))
	for _, k := range keys {
		pairs = append(pairs, aliyunPercentEncode(k)+"="+aliyunPercentEncode(all[k]))
	}
	canonicalQuery := strings.Join(pairs, "&")
	stringToSign := "GET&" + aliyunPercentEncode("/") + "&" + aliyunPercentEncode(canonicalQuery)

	mac := hmac.New(sha1.New, []byte(c.AccessKeySecret+"&"))
	_, _ = mac.Write([]byte(stringToSign))
	signature := base64.StdEncoding.EncodeToString(mac.Sum(nil))

	fullURL := base + "/?" + canonicalQuery + "&Signature=" + aliyunPercentEncode(signature)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fullURL, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var errBody struct {
			Code    string `json:"Code"`
			Message string `json:"Message"`
		}
		if json.Unmarshal(raw, &errBody) == nil && (errBody.Code != "" || errBody.Message != "") {
			return fmt.Errorf("aliyun DNS HTTP %d [%s]: %s", resp.StatusCode, errBody.Code, errBody.Message)
		}
		return fmt.Errorf("aliyun DNS HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	if dst != nil {
		if err := json.Unmarshal(raw, dst); err != nil {
			return fmt.Errorf("aliyun DNS decode %s: %w", action, err)
		}
	}
	return nil
}

func (c *AliyunClient) Verify(ctx context.Context) (string, error) {
	var res struct {
		TotalCount int `json:"TotalCount"`
	}
	if err := c.callRPC(ctx, "DescribeDomains", map[string]string{
		"PageNumber": "1",
		"PageSize":   "1",
	}, &res); err != nil {
		return "", err
	}
	return "active", nil
}

func (c *AliyunClient) ListZones(ctx context.Context) ([]cloudflare.Zone, error) {
	out := make([]cloudflare.Zone, 0)
	for page := 1; page <= 50; page++ {
		var res struct {
			TotalCount int `json:"TotalCount"`
			PageNumber int `json:"PageNumber"`
			PageSize   int `json:"PageSize"`
			Domains    struct {
				Domain []struct {
					DomainName string `json:"DomainName"`
				} `json:"Domain"`
			} `json:"Domains"`
		}
		if err := c.callRPC(ctx, "DescribeDomains", map[string]string{
			"PageNumber": strconv.Itoa(page),
			"PageSize":   "100",
		}, &res); err != nil {
			return nil, err
		}
		for _, d := range res.Domains.Domain {
			name := strings.TrimSpace(d.DomainName)
			if name == "" {
				continue
			}
			out = append(out, cloudflare.Zone{
				ID:     name,
				Name:   name,
				Status: "active",
			})
		}
		if len(res.Domains.Domain) < 100 || len(out) >= res.TotalCount {
			break
		}
	}
	return out, nil
}

func (c *AliyunClient) ListDNSRecords(ctx context.Context, zoneID string) ([]cloudflare.DNSRecord, error) {
	domainName := strings.TrimSuffix(strings.TrimSpace(zoneID), ".")
	if domainName == "" {
		return nil, fmt.Errorf("zoneID (domainName) is required")
	}
	out := make([]cloudflare.DNSRecord, 0)
	for page := 1; page <= 50; page++ {
		var res struct {
			TotalCount    int `json:"TotalCount"`
			DomainRecords struct {
				Record []struct {
					RecordId string `json:"RecordId"`
					RR       string `json:"RR"`
					Type     string `json:"Type"`
					Value    string `json:"Value"`
					TTL      int    `json:"TTL"`
				} `json:"Record"`
			} `json:"DomainRecords"`
		}
		if err := c.callRPC(ctx, "DescribeDomainRecords", map[string]string{
			"DomainName": domainName,
			"PageNumber": strconv.Itoa(page),
			"PageSize":   "100",
		}, &res); err != nil {
			return nil, err
		}
		for _, item := range res.DomainRecords.Record {
			recType := strings.ToUpper(strings.TrimSpace(item.Type))
			if !IsManagedRecordType(recType) {
				continue
			}
			out = append(out, cloudflare.DNSRecord{
				ID:      item.RecordId,
				Type:    recType,
				Name:    joinFQDN(item.RR, domainName),
				Content: item.Value,
				TTL:     item.TTL,
			})
		}
		if len(res.DomainRecords.Record) < 100 || len(out) >= res.TotalCount {
			break
		}
	}
	return out, nil
}

func (c *AliyunClient) CreateDNSRecord(ctx context.Context, zoneID string, rec cloudflare.DNSRecord) (*cloudflare.DNSRecord, error) {
	domainName := strings.TrimSuffix(strings.TrimSpace(zoneID), ".")
	if domainName == "" {
		return nil, fmt.Errorf("zoneID (domainName) is required")
	}
	recType := strings.ToUpper(strings.TrimSpace(rec.Type))
	if recType == "" {
		return nil, fmt.Errorf("record type is required")
	}
	rr := splitSubdomain(rec.Name, domainName)
	ttl := rec.TTL
	if ttl < 600 {
		ttl = 600
	}
	var res struct {
		RecordId string `json:"RecordId"`
	}
	if err := c.callRPC(ctx, "AddDomainRecord", map[string]string{
		"DomainName": domainName,
		"RR":         rr,
		"Type":       recType,
		"Value":      strings.TrimSpace(rec.Content),
		"TTL":        strconv.Itoa(ttl),
	}, &res); err != nil {
		return nil, err
	}
	return &cloudflare.DNSRecord{
		ID:      res.RecordId,
		Type:    recType,
		Name:    joinFQDN(rr, domainName),
		Content: strings.TrimSpace(rec.Content),
		TTL:     ttl,
	}, nil
}

func (c *AliyunClient) UpdateDNSRecord(ctx context.Context, zoneID, recordID string, rec cloudflare.DNSRecord) (*cloudflare.DNSRecord, error) {
	domainName := strings.TrimSuffix(strings.TrimSpace(zoneID), ".")
	rid := strings.TrimSpace(recordID)
	if rid == "" {
		return nil, fmt.Errorf("recordID is required")
	}
	recType := strings.ToUpper(strings.TrimSpace(rec.Type))
	rr := splitSubdomain(rec.Name, domainName)
	ttl := rec.TTL
	if ttl < 600 {
		ttl = 600
	}
	if err := c.callRPC(ctx, "UpdateDomainRecord", map[string]string{
		"RecordId": rid,
		"RR":       rr,
		"Type":     recType,
		"Value":    strings.TrimSpace(rec.Content),
		"TTL":      strconv.Itoa(ttl),
	}, nil); err != nil {
		return nil, err
	}
	return &cloudflare.DNSRecord{
		ID:      rid,
		Type:    recType,
		Name:    joinFQDN(rr, domainName),
		Content: strings.TrimSpace(rec.Content),
		TTL:     ttl,
	}, nil
}

func (c *AliyunClient) DeleteDNSRecord(ctx context.Context, _ string, recordID string) error {
	rid := strings.TrimSpace(recordID)
	if rid == "" {
		return fmt.Errorf("recordID is required")
	}
	return c.callRPC(ctx, "DeleteDomainRecord", map[string]string{"RecordId": rid}, nil)
}

func (c *AliyunClient) UpsertDNSRecord(ctx context.Context, zoneID string, rec cloudflare.DNSRecord) (*cloudflare.DNSRecord, string, error) {
	domainName := strings.TrimSuffix(strings.TrimSpace(zoneID), ".")
	recType := strings.ToUpper(strings.TrimSpace(rec.Type))
	targetName := joinFQDN(splitSubdomain(rec.Name, domainName), domainName)

	records, err := c.ListDNSRecords(ctx, domainName)
	if err != nil {
		return nil, "", err
	}
	for _, existing := range records {
		if strings.EqualFold(existing.Type, recType) && strings.EqualFold(strings.TrimSuffix(existing.Name, "."), targetName) {
			updated, err := c.UpdateDNSRecord(ctx, domainName, existing.ID, rec)
			if err != nil {
				return nil, "", err
			}
			return updated, "updated", nil
		}
	}
	created, err := c.CreateDNSRecord(ctx, domainName, rec)
	if err != nil {
		return nil, "", err
	}
	return created, "created", nil
}

func (c *AliyunClient) PresentTXT(ctx context.Context, domain, fqdn, value string) (func(context.Context) error, error) {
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
