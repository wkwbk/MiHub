package cloudflare

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func boolPtr(v bool) *bool { return &v }

func TestCloudflareClientOperations(t *testing.T) {
	var mu sync.Mutex
	records := map[string]DNSRecord{
		"rec-a":  {ID: "rec-a", Type: "A", Name: "us1.example.com", Content: "198.51.100.10", TTL: 1, Proxied: boolPtr(true)},
		"rec-mx": {ID: "rec-mx", Type: "MX", Name: "example.com", Content: "mail.example.com", TTL: 300},
	}
	nextID := 1

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer cf-secret-token" {
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": false,
				"errors":  []map[string]any{{"code": 10000, "message": "Authentication error"}},
			})
			return
		}

		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/user/tokens/verify":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"result":  TokenVerifyResult{ID: "tok-1", Status: "active"},
			})

		case r.Method == http.MethodGet && r.URL.Path == "/zones":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"result": []Zone{
					{ID: "z-root", Name: "example.com", Status: "active"},
					{ID: "z-sub", Name: "eu.example.com", Status: "active"},
				},
			})

		case r.Method == http.MethodGet && r.URL.Path == "/zones/z-root/dns_records":
			mu.Lock()
			list := make([]DNSRecord, 0, len(records))
			for _, rec := range records {
				list = append(list, rec)
			}
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": list})

		case r.Method == http.MethodPost && r.URL.Path == "/zones/z-root/dns_records":
			var req DNSRecord
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			mu.Lock()
			nextID++
			id := "rec-" + string(rune('0'+nextID))
			req.ID = id
			records[id] = req
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": req})

		case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/zones/z-root/dns_records/"):
			id := strings.TrimPrefix(r.URL.Path, "/zones/z-root/dns_records/")
			var req DNSRecord
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			mu.Lock()
			req.ID = id
			records[id] = req
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": req})

		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/zones/z-root/dns_records/"):
			id := strings.TrimPrefix(r.URL.Path, "/zones/z-root/dns_records/")
			mu.Lock()
			_, existed := records[id]
			delete(records, id)
			mu.Unlock()
			if !existed {
				w.WriteHeader(http.StatusNotFound)
				_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "errors": []map[string]any{{"message": "not found"}}})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": map[string]string{"id": id}})

		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	ctx := context.Background()

	// Bad token fails cleanly without leaking token
	badClient := NewClient("wrong-token")
	badClient.BaseURL = srv.URL
	if _, err := badClient.VerifyToken(ctx); err == nil {
		t.Fatalf("expected VerifyToken to fail for wrong token")
	}

	c := NewClient("cf-secret-token")
	c.BaseURL = srv.URL

	verifyRes, err := c.VerifyToken(ctx)
	if err != nil || verifyRes.Status != "active" {
		t.Fatalf("VerifyToken failed: %v (%+v)", err, verifyRes)
	}

	// FindZoneByDomain chooses longest matching suffix for wildcard & subdomain
	zWild, err := c.FindZoneByDomain(ctx, "*.example.com")
	if err != nil || zWild.ID != "z-root" {
		t.Fatalf("expected z-root for *.example.com, got %+v err=%v", zWild, err)
	}
	zSub, err := c.FindZoneByDomain(ctx, "*.node.eu.example.com")
	if err != nil || zSub.ID != "z-sub" {
		t.Fatalf("expected z-sub for *.node.eu.example.com, got %+v err=%v", zSub, err)
	}
	if _, err := c.FindZoneByDomain(ctx, "other.org"); err == nil {
		t.Fatalf("expected error for unmatched domain")
	}

	// ListDNSRecords filters out MX and keeps A
	listed, err := c.ListDNSRecords(ctx, "z-root")
	if err != nil || len(listed) != 1 || listed[0].Type != "A" {
		t.Fatalf("unexpected listed records: %+v err=%v", listed, err)
	}

	// Create, Update, Delete
	created, err := c.CreateDNSRecord(ctx, "z-root", DNSRecord{
		Type:    "A",
		Name:    "jp1.example.com",
		Content: "203.0.113.5",
		Proxied: boolPtr(false),
	})
	if err != nil || created.TTL != 1 || created.ID == "" {
		t.Fatalf("CreateDNSRecord failed: %+v err=%v", created, err)
	}

	updated, err := c.UpdateDNSRecord(ctx, "z-root", created.ID, DNSRecord{
		Type:    "A",
		Name:    "jp1.example.com",
		Content: "203.0.113.5",
		TTL:     120,
		Proxied: boolPtr(true),
	})
	if err != nil || updated.Proxied == nil || !*updated.Proxied || updated.TTL != 120 {
		t.Fatalf("UpdateDNSRecord failed: %+v err=%v", updated, err)
	}

	if err := c.DeleteDNSRecord(ctx, "z-root", created.ID); err != nil {
		t.Fatalf("DeleteDNSRecord failed: %v", err)
	}

	// PresentTXT creates TXT record and cleanup removes it
	cleanup, err := c.PresentTXT(ctx, "*.example.com", "_acme-challenge.example.com", "digest-value")
	if err != nil {
		t.Fatalf("PresentTXT failed: %v", err)
	}
	listedAfterPresent, err := c.ListDNSRecords(ctx, "z-root")
	if err != nil {
		t.Fatalf("ListDNSRecords after PresentTXT failed: %v", err)
	}
	foundTXT := false
	for _, rec := range listedAfterPresent {
		if rec.Type == "TXT" && rec.Name == "_acme-challenge.example.com" && rec.Content == "digest-value" {
			foundTXT = true
		}
	}
	if !foundTXT {
		t.Fatalf("expected temporary TXT record present, got %+v", listedAfterPresent)
	}
	if err := cleanup(ctx); err != nil {
		t.Fatalf("cleanup TXT failed: %v", err)
	}
	listedAfterCleanup, _ := c.ListDNSRecords(ctx, "z-root")
	for _, rec := range listedAfterCleanup {
		if rec.Type == "TXT" {
			t.Fatalf("expected TXT record deleted after cleanup, still got %+v", rec)
		}
	}
}

func TestCloudflareClientBatchDNSRecords(t *testing.T) {
	var requests []BatchDNSRecordsRequest
	var failBatch bool

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer cf-secret-token" {
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "errors": []map[string]any{{"message": "unauthorized"}}})
			return
		}
		if r.Method != http.MethodPost || r.URL.Path != "/zones/z-root/dns_records/batch" {
			http.NotFound(w, r)
			return
		}
		if failBatch {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "errors": []map[string]any{{"code": 1004, "message": "TTL must be 1 for proxied records"}}})
			return
		}

		var body BatchDNSRecordsRequest
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode batch request: %v", err)
		}
		requests = append(requests, body)

		res := BatchDNSRecordsResult{
			Deletes: make([]DNSRecord, 0, len(body.Deletes)),
			Patches: make([]DNSRecord, 0, len(body.Patches)),
		}
		for _, d := range body.Deletes {
			res.Deletes = append(res.Deletes, DNSRecord{ID: d.ID, Type: "A", Name: "deleted.example.com"})
		}
		for _, p := range body.Patches {
			ttl := 1
			if p.TTL != nil {
				ttl = *p.TTL
			}
			res.Patches = append(res.Patches, DNSRecord{
				ID:      p.ID,
				Type:    "A",
				Name:    p.ID + ".example.com",
				Proxied: p.Proxied,
				TTL:     ttl,
			})
		}

		_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": res})
	}))
	defer srv.Close()

	ctx := context.Background()
	c := NewClient("cf-secret-token")
	c.BaseURL = srv.URL

	// Validation checks
	if _, err := c.BatchDNSRecords(ctx, "", BatchDNSRecordsRequest{}); err == nil {
		t.Fatalf("expected error for empty zoneID")
	}
	if _, err := c.BatchDNSRecords(ctx, "z-root", BatchDNSRecordsRequest{Deletes: []BatchDeleteItem{{ID: " "}}}); err == nil {
		t.Fatalf("expected error for empty delete id")
	}
	if _, err := c.BatchDNSRecords(ctx, "z-root", BatchDNSRecordsRequest{Patches: []BatchPatchItem{{ID: ""}}}); err == nil {
		t.Fatalf("expected error for empty patch id")
	}

	// Single mixed batch: deletes + patches
	ttl300 := 300
	res, err := c.BatchDNSRecords(ctx, "z-root", BatchDNSRecordsRequest{
		Deletes: []BatchDeleteItem{{ID: "d-1"}, {ID: "d-2"}},
		Patches: []BatchPatchItem{
			{ID: "p-1", Proxied: boolPtr(true)},
			{ID: "p-2", TTL: &ttl300},
		},
	})
	if err != nil {
		t.Fatalf("BatchDNSRecords failed: %v", err)
	}
	if len(requests) != 1 || len(requests[0].Deletes) != 2 || len(requests[0].Patches) != 2 {
		t.Fatalf("unexpected single batch request shape: %+v", requests)
	}
	if len(res.Deletes) != 2 || len(res.Patches) != 2 {
		t.Fatalf("unexpected single batch result: %+v", res)
	}
	if res.Patches[0].Proxied == nil || !*res.Patches[0].Proxied || res.Patches[1].TTL != 300 {
		t.Fatalf("unexpected patched record attributes: %+v", res.Patches)
	}

	// >200 ops chunking: 2 deletes + 203 patches = 205 ops -> chunk 1 (2 + 198 = 200), chunk 2 (0 + 5 = 5)
	requests = nil
	patches := make([]BatchPatchItem, 0, 203)
	for i := 0; i < 203; i++ {
		id := string([]byte{'p', '-', '0' + byte(i/100), '0' + byte((i/10)%10), '0' + byte(i%10)})
		patches = append(patches, BatchPatchItem{ID: id, Proxied: boolPtr(false)})
	}
	chunkedRes, err := c.BatchDNSRecords(ctx, "z-root", BatchDNSRecordsRequest{
		Deletes: []BatchDeleteItem{{ID: "d-a"}, {ID: "d-b"}},
		Patches: patches,
	})
	if err != nil {
		t.Fatalf("chunked BatchDNSRecords failed: %v", err)
	}
	if len(requests) != 2 {
		t.Fatalf("expected 2 chunked batch calls, got %d", len(requests))
	}
	if len(requests[0].Deletes) != 2 || len(requests[0].Patches) != 198 {
		t.Fatalf("expected first chunk 2 deletes + 198 patches, got %d deletes + %d patches", len(requests[0].Deletes), len(requests[0].Patches))
	}
	if len(requests[1].Deletes) != 0 || len(requests[1].Patches) != 5 {
		t.Fatalf("expected second chunk 0 deletes + 5 patches, got %d deletes + %d patches", len(requests[1].Deletes), len(requests[1].Patches))
	}
	if len(chunkedRes.Deletes) != 2 || len(chunkedRes.Patches) != 203 {
		t.Fatalf("expected aggregated 2 deletes + 203 patches, got %d deletes + %d patches", len(chunkedRes.Deletes), len(chunkedRes.Patches))
	}

	// Error propagation from Cloudflare API
	failBatch = true
	if _, err := c.BatchDNSRecords(ctx, "z-root", BatchDNSRecordsRequest{Deletes: []BatchDeleteItem{{ID: "d-1"}}}); err == nil {
		t.Fatalf("expected BatchDNSRecords to propagate Cloudflare API error")
	}
}

func TestCloudflareClientPaginationAndImportExport(t *testing.T) {
	var failExport bool
	var capturedFilename string
	var capturedFileBody string
	var capturedProxied string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer cf-secret-token" {
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "errors": []map[string]any{{"message": "unauthorized"}}})
			return
		}

		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/zones/z-root/dns_records":
			page := r.URL.Query().Get("page")
			if page == "" || page == "1" {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"success": true,
					"result": []DNSRecord{
						{ID: "r1", Type: "a", Name: "one.example.com", Content: "1.1.1.1", TTL: 1, Proxied: boolPtr(true)},
						{ID: "r-mx", Type: "MX", Name: "example.com", Content: "mail.example.com", TTL: 300},
					},
					"result_info": map[string]any{"page": 1, "per_page": 1000, "count": 2, "total_count": 3, "total_pages": 2},
				})
				return
			}
			if page == "2" {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"success": true,
					"result": []DNSRecord{
						{ID: "r2", Type: "TXT", Name: "_txt.example.com", Content: "v=spf1 ~all", TTL: 120},
					},
					"result_info": map[string]any{"page": 2, "per_page": 1000, "count": 1, "total_count": 3, "total_pages": 2},
				})
				return
			}
			http.NotFound(w, r)

		case r.Method == http.MethodGet && r.URL.Path == "/zones/z-root/dns_records/export":
			if failExport {
				w.WriteHeader(http.StatusForbidden)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"success": false,
					"errors":  []map[string]any{{"code": 9109, "message": "export forbidden"}},
				})
				return
			}
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			_, _ = w.Write([]byte("example.com.\t1\tIN\tA\t1.1.1.1\n"))

		case r.Method == http.MethodPost && r.URL.Path == "/zones/z-root/dns_records/import":
			if err := r.ParseMultipartForm(4 << 20); err != nil {
				t.Fatalf("ParseMultipartForm: %v", err)
			}
			capturedProxied = r.FormValue("proxied")
			file, header, err := r.FormFile("file")
			if err != nil {
				t.Fatalf("FormFile: %v", err)
			}
			defer file.Close()
			raw, err := io.ReadAll(file)
			if err != nil {
				t.Fatalf("read uploaded file: %v", err)
			}
			capturedFilename = header.Filename
			capturedFileBody = string(raw)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"result": map[string]any{
					"recs_added":           2,
					"total_records_parsed": 3,
				},
			})

		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	ctx := context.Background()
	c := NewClient("cf-secret-token")
	c.BaseURL = srv.URL

	// 1. Paginated ListDNSRecords loads all pages and normalizes supported types
	records, err := c.ListDNSRecords(ctx, "z-root")
	if err != nil {
		t.Fatalf("ListDNSRecords paginated failed: %v", err)
	}
	if len(records) != 2 || records[0].ID != "r1" || records[0].Type != "A" || records[1].ID != "r2" || records[1].Type != "TXT" {
		t.Fatalf("unexpected paginated records: %+v", records)
	}

	// 2. ExportDNSRecords returns BIND text and maps error responses
	exported, err := c.ExportDNSRecords(ctx, "z-root")
	if err != nil {
		t.Fatalf("ExportDNSRecords failed: %v", err)
	}
	if !strings.Contains(exported, "example.com.") || !strings.Contains(exported, "1.1.1.1") {
		t.Fatalf("unexpected exported BIND content: %q", exported)
	}
	failExport = true
	if _, err := c.ExportDNSRecords(ctx, "z-root"); err == nil || !strings.Contains(err.Error(), "export forbidden") {
		t.Fatalf("expected export error message, got %v", err)
	}

	// 3. ImportDNSRecords sends multipart file + proxied flag and decodes summary
	bindText := "app 300 IN A 2.2.2.2\n"
	if _, err := c.ImportDNSRecords(ctx, "z-root", "test.txt", "  ", true); err == nil {
		t.Fatalf("expected error for blank BIND content")
	}
	impRes, err := c.ImportDNSRecords(ctx, "z-root", "../zone-backup.txt", bindText, true)
	if err != nil {
		t.Fatalf("ImportDNSRecords failed: %v", err)
	}
	if capturedFilename != "zone-backup.txt" || capturedFileBody != bindText || capturedProxied != "true" {
		t.Fatalf("unexpected multipart payload: file=%q proxied=%q body=%q", capturedFilename, capturedProxied, capturedFileBody)
	}
	if impRes.RecsAdded != 2 || impRes.TotalRecordsParsed != 3 {
		t.Fatalf("unexpected import result: %+v", impRes)
	}
}

func TestCloudflareClientMetadataFields(t *testing.T) {
	var createdRaw map[string]any
	var updatedRaw map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/zones/z-meta/dns_records":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"result": []map[string]any{
					{
						"id":          "r-meta-1",
						"type":        "A",
						"name":        "app.example.com",
						"content":     "1.2.3.4",
						"ttl":         1,
						"proxied":     true,
						"comment":     "Origin ingress",
						"tags":        []string{"env:prod", "team:core"},
						"created_on":  "2026-01-10T08:00:00Z",
						"modified_on": "2026-02-15T09:30:00Z",
					},
				},
			})

		case r.Method == http.MethodPost && r.URL.Path == "/zones/z-meta/dns_records":
			if err := json.NewDecoder(r.Body).Decode(&createdRaw); err != nil {
				t.Fatalf("decode create: %v", err)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"result": map[string]any{
					"id":      "r-created",
					"type":    createdRaw["type"],
					"name":    createdRaw["name"],
					"content": createdRaw["content"],
					"ttl":     createdRaw["ttl"],
					"comment": createdRaw["comment"],
				},
			})

		case r.Method == http.MethodPut && r.URL.Path == "/zones/z-meta/dns_records/r-meta-1":
			if err := json.NewDecoder(r.Body).Decode(&updatedRaw); err != nil {
				t.Fatalf("decode update: %v", err)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"result": map[string]any{
					"id":      "r-meta-1",
					"type":    updatedRaw["type"],
					"name":    updatedRaw["name"],
					"content": updatedRaw["content"],
					"ttl":     updatedRaw["ttl"],
					"comment": updatedRaw["comment"],
				},
			})

		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	ctx := context.Background()
	c := NewClient("cf-secret-token")
	c.BaseURL = srv.URL

	listed, err := c.ListDNSRecords(ctx, "z-meta")
	if err != nil || len(listed) != 1 {
		t.Fatalf("ListDNSRecords metadata failed: %v (%+v)", err, listed)
	}
	rec := listed[0]
	if rec.Comment == nil || *rec.Comment != "Origin ingress" {
		t.Fatalf("expected decoded comment, got %+v", rec.Comment)
	}
	if len(rec.Tags) != 2 || rec.Tags[0] != "env:prod" || rec.CreatedOn != "2026-01-10T08:00:00Z" || rec.ModifiedOn != "2026-02-15T09:30:00Z" {
		t.Fatalf("expected decoded tags and timestamps, got %+v", rec)
	}

	rawComment := "  primary\r\nedge node  "
	created, err := c.CreateDNSRecord(ctx, "z-meta", DNSRecord{
		Type:       "A",
		Name:       "new.example.com",
		Content:    "5.6.7.8",
		Proxied:    boolPtr(false),
		Comment:    &rawComment,
		Tags:       []string{"should-be-stripped"},
		CreatedOn:  "2026-01-01T00:00:00Z",
		ModifiedOn: "2026-01-01T00:00:00Z",
	})
	if err != nil {
		t.Fatalf("CreateDNSRecord failed: %v", err)
	}
	if _, hasTags := createdRaw["tags"]; hasTags {
		t.Fatalf("expected CreateDNSRecord to strip tags, got %+v", createdRaw)
	}
	if _, hasCreated := createdRaw["created_on"]; hasCreated {
		t.Fatalf("expected CreateDNSRecord to strip created_on, got %+v", createdRaw)
	}
	if created.Comment == nil || *created.Comment != "primary  edge node" {
		t.Fatalf("expected sanitized single-line comment, got %+v", created.Comment)
	}

	emptyComment := "   "
	if _, err := c.UpdateDNSRecord(ctx, "z-meta", "r-meta-1", DNSRecord{
		Type:    "A",
		Name:    "app.example.com",
		Content: "1.2.3.4",
		Proxied: boolPtr(true),
		Comment: &emptyComment,
		Tags:    []string{"should-be-stripped"},
	}); err != nil {
		t.Fatalf("UpdateDNSRecord clear comment failed: %v", err)
	}
	val, hasComment := updatedRaw["comment"]
	if !hasComment || val != "" {
		t.Fatalf("expected UpdateDNSRecord to explicitly send empty comment \"\", got %+v", updatedRaw)
	}
	if _, hasTags := updatedRaw["tags"]; hasTags {
		t.Fatalf("expected UpdateDNSRecord to strip tags, got %+v", updatedRaw)
	}
}

func TestListZonesPagination(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/zones" {
			http.NotFound(w, r)
			return
		}
		page := r.URL.Query().Get("page")
		switch page {
		case "1":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"result": []Zone{
					{ID: "z-1", Name: "one.example.com", Status: "active"},
					{ID: "z-2", Name: "two.example.com", Status: "active"},
				},
				"result_info": map[string]any{"page": 1, "per_page": 50, "total_pages": 2, "count": 2, "total_count": 3},
			})
		case "2":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"result": []Zone{
					{ID: "z-2", Name: "two.example.com", Status: "active"},
					{ID: "z-3", Name: "three.example.com", Status: "active"},
				},
				"result_info": map[string]any{"page": 2, "per_page": 50, "total_pages": 2, "count": 2, "total_count": 3},
			})
		default:
			t.Fatalf("unexpected page query: %q", page)
		}
	}))
	defer srv.Close()

	c := NewClient("cf-secret-token")
	c.BaseURL = srv.URL

	zones, err := c.ListZones(context.Background())
	if err != nil {
		t.Fatalf("ListZones failed: %v", err)
	}
	if len(zones) != 3 {
		t.Fatalf("expected 3 deduplicated zones across 2 pages, got %d (%+v)", len(zones), zones)
	}
	if zones[0].ID != "z-1" || zones[1].ID != "z-2" || zones[2].ID != "z-3" {
		t.Fatalf("unexpected zone order/ids: %+v", zones)
	}
}
