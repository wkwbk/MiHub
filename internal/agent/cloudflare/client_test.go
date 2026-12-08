package cloudflare

import (
	"context"
	"encoding/json"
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
