package cloudflare

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/netutil"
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
		HTTPClient: netutil.NewPooledHTTPClient(30 * time.Second),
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
	ID         string   `json:"id,omitempty"`
	Type       string   `json:"type"`
	Name       string   `json:"name"`
	Content    string   `json:"content"`
	TTL        int      `json:"ttl"`
	Proxied    *bool    `json:"proxied,omitempty"`
	Comment    *string  `json:"comment,omitempty"`
	Tags       []string `json:"tags,omitempty"`
	CreatedOn  string   `json:"created_on,omitempty"`
	ModifiedOn string   `json:"modified_on,omitempty"`
}

type apiError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type apiResultInfo struct {
	Page       int `json:"page"`
	PerPage    int `json:"per_page"`
	Count      int `json:"count"`
	TotalCount int `json:"total_count"`
	TotalPages int `json:"total_pages"`
}

type apiEnvelope[T any] struct {
	Success    bool           `json:"success"`
	Errors     []apiError     `json:"errors"`
	Result     T              `json:"result"`
	ResultInfo *apiResultInfo `json:"result_info,omitempty"`
}

func formatAPIError(method, reqPath string, statusCode int, errors []apiError) error {
	if len(errors) > 0 {
		msgs := make([]string, 0, len(errors))
		for _, e := range errors {
			if e.Code != 0 {
				msgs = append(msgs, fmt.Sprintf("[%d] %s", e.Code, e.Message))
			} else if e.Message != "" {
				msgs = append(msgs, e.Message)
			}
		}
		if len(msgs) > 0 {
			return fmt.Errorf("cloudflare API HTTP %d: %s", statusCode, strings.Join(msgs, "; "))
		}
	}
	return fmt.Errorf("cloudflare API HTTP %d on %s %s", statusCode, method, reqPath)
}

func parseAPIEnvelope[T any](method, reqPath string, statusCode int, rawResp []byte) (apiEnvelope[T], error) {
	var env apiEnvelope[T]
	if err := json.Unmarshal(rawResp, &env); err != nil {
		return env, fmt.Errorf("cloudflare HTTP %d on %s %s: invalid JSON response", statusCode, method, reqPath)
	}
	if statusCode < 200 || statusCode >= 300 || !env.Success {
		return env, formatAPIError(method, reqPath, statusCode, env.Errors)
	}
	return env, nil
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
	return netutil.NewPooledHTTPClient(30 * time.Second)
}

func doJSONEnvelope[T any](ctx context.Context, c *Client, method, reqPath string, payload any) (apiEnvelope[T], error) {
	var zero apiEnvelope[T]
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

	return parseAPIEnvelope[T](method, reqPath, resp.StatusCode, rawResp)
}

func doJSON[T any](ctx context.Context, c *Client, method, reqPath string, payload any) (T, error) {
	env, err := doJSONEnvelope[T](ctx, c, method, reqPath, payload)
	return env.Result, err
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

// ListZones returns zones accessible by the configured API token across Cloudflare result_info pages.
func (c *Client) ListZones(ctx context.Context) ([]Zone, error) {
	zones := make([]Zone, 0)
	seen := make(map[string]struct{})
	for page := 1; page <= 50; page++ {
		reqPath := fmt.Sprintf("/zones?per_page=50&page=%d", page)
		env, err := doJSONEnvelope[[]Zone](ctx, c, http.MethodGet, reqPath, nil)
		if err != nil {
			return nil, err
		}
		for _, z := range env.Result {
			if _, ok := seen[z.ID]; ok {
				continue
			}
			seen[z.ID] = struct{}{}
			zones = append(zones, z)
		}
		if env.ResultInfo == nil || env.ResultInfo.TotalPages <= page || len(env.Result) == 0 {
			break
		}
	}
	return zones, nil
}

// ListDNSRecords lists A, AAAA, CNAME, and TXT records in a zone, paging across Cloudflare result_info pages.
func (c *Client) ListDNSRecords(ctx context.Context, zoneID string) ([]DNSRecord, error) {
	zid := strings.TrimSpace(zoneID)
	if zid == "" {
		return nil, fmt.Errorf("zoneID is required")
	}
	filtered := make([]DNSRecord, 0)
	for page := 1; page <= 50; page++ {
		reqPath := fmt.Sprintf("/zones/%s/dns_records?per_page=1000&page=%d", url.PathEscape(zid), page)
		env, err := doJSONEnvelope[[]DNSRecord](ctx, c, http.MethodGet, reqPath, nil)
		if err != nil {
			return nil, err
		}
		for _, r := range env.Result {
			switch strings.ToUpper(strings.TrimSpace(r.Type)) {
			case "A", "AAAA", "CNAME", "TXT":
				r.Type = strings.ToUpper(strings.TrimSpace(r.Type))
				filtered = append(filtered, r)
			}
		}
		if env.ResultInfo == nil || env.ResultInfo.TotalPages <= page || len(env.Result) == 0 {
			break
		}
	}
	return filtered, nil
}

// ExportDNSRecords exports DNS records in zoneID as a BIND zone file.
func (c *Client) ExportDNSRecords(ctx context.Context, zoneID string) (string, error) {
	zid := strings.TrimSpace(zoneID)
	if zid == "" {
		return "", fmt.Errorf("zoneID is required")
	}
	token := strings.TrimSpace(c.Token)
	if token == "" {
		return "", fmt.Errorf("cloudflare API token is empty")
	}

	reqPath := "/zones/" + url.PathEscape(zid) + "/dns_records/export"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL()+reqPath, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "text/plain, application/json")

	resp, err := c.httpClient().Do(req)
	if err != nil {
		return "", fmt.Errorf("cloudflare API %s %s: %w", http.MethodGet, reqPath, err)
	}
	defer resp.Body.Close()

	rawResp, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return "", fmt.Errorf("read cloudflare response %s %s: %w", http.MethodGet, reqPath, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var env apiEnvelope[any]
		if json.Unmarshal(rawResp, &env) == nil && len(env.Errors) > 0 {
			return "", formatAPIError(http.MethodGet, reqPath, resp.StatusCode, env.Errors)
		}
		return "", fmt.Errorf("cloudflare API HTTP %d on %s %s", resp.StatusCode, http.MethodGet, reqPath)
	}
	return string(rawResp), nil
}

// ImportDNSRecordsResult summarizes parsed and added records from a BIND zone import.
type ImportDNSRecordsResult struct {
	RecsAdded          int `json:"recs_added"`
	TotalRecordsParsed int `json:"total_records_parsed"`
}

// ImportDNSRecords uploads a BIND zone file into zoneID via Cloudflare's multipart import API.
func (c *Client) ImportDNSRecords(ctx context.Context, zoneID, filename, content string, proxied bool) (*ImportDNSRecordsResult, error) {
	zid := strings.TrimSpace(zoneID)
	if zid == "" {
		return nil, fmt.Errorf("zoneID is required")
	}
	if strings.TrimSpace(content) == "" {
		return nil, fmt.Errorf("BIND zone content is required")
	}
	token := strings.TrimSpace(c.Token)
	if token == "" {
		return nil, fmt.Errorf("cloudflare API token is empty")
	}

	safeName := filepath.Base(strings.TrimSpace(filename))
	if safeName == "" || safeName == "." || safeName == "/" {
		safeName = "records.txt"
	}

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, err := mw.CreateFormFile("file", safeName)
	if err != nil {
		return nil, err
	}
	if _, err := io.WriteString(part, content); err != nil {
		return nil, err
	}
	if err := mw.WriteField("proxied", strconv.FormatBool(proxied)); err != nil {
		return nil, err
	}
	if err := mw.Close(); err != nil {
		return nil, err
	}

	reqPath := "/zones/" + url.PathEscape(zid) + "/dns_records/import"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL()+reqPath, &body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", mw.FormDataContentType())

	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, fmt.Errorf("cloudflare API %s %s: %w", http.MethodPost, reqPath, err)
	}
	defer resp.Body.Close()

	rawResp, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, fmt.Errorf("read cloudflare response %s %s: %w", http.MethodPost, reqPath, err)
	}
	env, err := parseAPIEnvelope[ImportDNSRecordsResult](http.MethodPost, reqPath, resp.StatusCode, rawResp)
	if err != nil {
		return nil, err
	}
	return &env.Result, nil
}

func normalizeRecordInput(rec DNSRecord, omitEmptyComment bool) (DNSRecord, error) {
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
	// Tags require a paid plan on Cloudflare; timestamps are system-managed read-only fields.
	rec.Tags = nil
	rec.CreatedOn = ""
	rec.ModifiedOn = ""
	if rec.Comment != nil {
		cleaned := strings.ReplaceAll(*rec.Comment, "\r", " ")
		cleaned = strings.ReplaceAll(cleaned, "\n", " ")
		cleaned = strings.TrimSpace(cleaned)
		if omitEmptyComment && cleaned == "" {
			rec.Comment = nil
		} else {
			rec.Comment = &cleaned
		}
	}
	return rec, nil
}

// CreateDNSRecord creates a DNS record inside zoneID.
func (c *Client) CreateDNSRecord(ctx context.Context, zoneID string, rec DNSRecord) (*DNSRecord, error) {
	zid := strings.TrimSpace(zoneID)
	if zid == "" {
		return nil, fmt.Errorf("zoneID is required")
	}
	norm, err := normalizeRecordInput(rec, true)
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
	norm, err := normalizeRecordInput(rec, false)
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

// ListDNSRecordsByName lists DNS records in zoneID matching recordType (optional) and exact FQDN name.
func (c *Client) ListDNSRecordsByName(ctx context.Context, zoneID, recordType, name string) ([]DNSRecord, error) {
	zid := strings.TrimSpace(zoneID)
	recType := strings.ToUpper(strings.TrimSpace(recordType))
	cleanName := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(name), "."))
	if zid == "" || cleanName == "" {
		return nil, fmt.Errorf("zoneID and name are required")
	}
	matches := make([]DNSRecord, 0)
	for page := 1; page <= 20; page++ {
		q := url.Values{}
		q.Set("per_page", "100")
		q.Set("page", fmt.Sprintf("%d", page))
		q.Set("name", cleanName)
		if recType != "" {
			q.Set("type", recType)
		}
		reqPath := fmt.Sprintf("/zones/%s/dns_records?%s", url.PathEscape(zid), q.Encode())
		env, err := doJSONEnvelope[[]DNSRecord](ctx, c, http.MethodGet, reqPath, nil)
		if err != nil {
			return nil, err
		}
		for _, r := range env.Result {
			rt := strings.ToUpper(strings.TrimSpace(r.Type))
			rn := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(r.Name), "."))
			if rn != cleanName {
				continue
			}
			if recType != "" && rt != recType {
				continue
			}
			r.Type = rt
			matches = append(matches, r)
		}
		if env.ResultInfo == nil || env.ResultInfo.TotalPages <= page || len(env.Result) == 0 {
			break
		}
	}
	return matches, nil
}

// UpsertDNSRecord updates the existing record matching (type, name) in zoneID, or creates one if absent.
func (c *Client) UpsertDNSRecord(ctx context.Context, zoneID string, rec DNSRecord) (*DNSRecord, string, error) {
	zid := strings.TrimSpace(zoneID)
	if zid == "" {
		return nil, "", fmt.Errorf("zoneID is required")
	}
	norm, err := normalizeRecordInput(rec, true)
	if err != nil {
		return nil, "", err
	}
	matches, err := c.ListDNSRecordsByName(ctx, zid, norm.Type, norm.Name)
	if err != nil {
		return nil, "", err
	}
	if len(matches) == 0 {
		created, err := c.CreateDNSRecord(ctx, zid, norm)
		if err != nil {
			return nil, "", err
		}
		return created, "created", nil
	}
	updated, err := c.UpdateDNSRecord(ctx, zid, matches[0].ID, rec)
	if err != nil {
		return nil, "", err
	}
	return updated, "updated", nil
}

const maxBatchOpsPerRequest = 200

// BatchDeleteItem identifies a DNS record to delete in a Cloudflare batch request.
type BatchDeleteItem struct {
	ID string `json:"id"`
}

// BatchPatchItem identifies partial updates for an existing DNS record in a batch request.
type BatchPatchItem struct {
	ID      string  `json:"id"`
	Proxied *bool   `json:"proxied,omitempty"`
	TTL     *int    `json:"ttl,omitempty"`
	Comment *string `json:"comment,omitempty"`
}

// BatchDNSRecordsRequest holds deletes and patches sent to Cloudflare's batch DNS endpoint.
type BatchDNSRecordsRequest struct {
	Deletes []BatchDeleteItem `json:"deletes,omitempty"`
	Patches []BatchPatchItem  `json:"patches,omitempty"`
}

// BatchDNSRecordsResult aggregates records returned by Cloudflare's batch DNS endpoint.
type BatchDNSRecordsResult struct {
	Deletes []DNSRecord `json:"deletes"`
	Patches []DNSRecord `json:"patches"`
	Puts    []DNSRecord `json:"puts"`
	Posts   []DNSRecord `json:"posts"`
}

// BatchDNSRecords executes batch DNS deletes and patches for zoneID, chunking to Cloudflare's 200-operation limit.
func (c *Client) BatchDNSRecords(ctx context.Context, zoneID string, req BatchDNSRecordsRequest) (*BatchDNSRecordsResult, error) {
	zid := strings.TrimSpace(zoneID)
	if zid == "" {
		return nil, fmt.Errorf("zoneID is required")
	}

	deletes := make([]BatchDeleteItem, 0, len(req.Deletes))
	for _, item := range req.Deletes {
		id := strings.TrimSpace(item.ID)
		if id == "" {
			return nil, fmt.Errorf("batch delete record id is required")
		}
		deletes = append(deletes, BatchDeleteItem{ID: id})
	}

	patches := make([]BatchPatchItem, 0, len(req.Patches))
	for _, item := range req.Patches {
		id := strings.TrimSpace(item.ID)
		if id == "" {
			return nil, fmt.Errorf("batch patch record id is required")
		}
		patches = append(patches, BatchPatchItem{
			ID:      id,
			Proxied: item.Proxied,
			TTL:     item.TTL,
			Comment: item.Comment,
		})
	}

	out := &BatchDNSRecordsResult{}
	if len(deletes) == 0 && len(patches) == 0 {
		return out, nil
	}

	path := "/zones/" + url.PathEscape(zid) + "/dns_records/batch"
	delIdx, patchIdx := 0, 0
	for delIdx < len(deletes) || patchIdx < len(patches) {
		var chunk BatchDNSRecordsRequest
		capacity := maxBatchOpsPerRequest
		if delIdx < len(deletes) {
			take := len(deletes) - delIdx
			if take > capacity {
				take = capacity
			}
			chunk.Deletes = deletes[delIdx : delIdx+take]
			delIdx += take
			capacity -= take
		}
		if capacity > 0 && patchIdx < len(patches) {
			take := len(patches) - patchIdx
			if take > capacity {
				take = capacity
			}
			chunk.Patches = patches[patchIdx : patchIdx+take]
			patchIdx += take
		}

		part, err := doJSON[BatchDNSRecordsResult](ctx, c, http.MethodPost, path, chunk)
		if err != nil {
			return nil, err
		}
		out.Deletes = append(out.Deletes, part.Deletes...)
		out.Patches = append(out.Patches, part.Patches...)
		out.Puts = append(out.Puts, part.Puts...)
		out.Posts = append(out.Posts, part.Posts...)
	}

	return out, nil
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
