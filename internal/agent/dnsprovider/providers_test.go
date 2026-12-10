package dnsprovider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/wkwbk/MiHub/internal/agent/cloudflare"
)

func TestAliyunClientCRUDUpsertAndPresentTXT(t *testing.T) {
	var seenActions []string
	var deletedID string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("Signature") == "" || q.Get("AccessKeyId") != "ak-test" {
			http.Error(w, `{"Code":"InvalidAccessKeyId","Message":"bad sig"}`, http.StatusForbidden)
			return
		}
		action := q.Get("Action")
		seenActions = append(seenActions, action)
		switch action {
		case "DescribeDomains":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"TotalCount": 1,
				"Domains": map[string]any{
					"Domain": []map[string]any{{"DomainName": "example.com"}},
				},
			})
		case "DescribeDomainRecords":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"TotalCount": 1,
				"DomainRecords": map[string]any{
					"Record": []map[string]any{
						{"RecordId": "rec-1", "RR": "vpn", "Type": "A", "Value": "1.1.1.1", "TTL": 600},
					},
				},
			})
		case "UpdateDomainRecord":
			_ = json.NewEncoder(w).Encode(map[string]any{"RecordId": q.Get("RecordId")})
		case "AddDomainRecord":
			_ = json.NewEncoder(w).Encode(map[string]any{"RecordId": "txt-123"})
		case "DeleteDomainRecord":
			deletedID = q.Get("RecordId")
			_ = json.NewEncoder(w).Encode(map[string]any{"RecordId": deletedID})
		default:
			http.Error(w, "unknown action", http.StatusBadRequest)
		}
	}))
	defer srv.Close()

	c := NewAliyunClient("ak-test", "secret-test")
	c.BaseURL = srv.URL

	ctx := context.Background()
	if st, err := c.Verify(ctx); err != nil || st != "active" {
		t.Fatalf("Verify failed: st=%q err=%v", st, err)
	}
	zones, err := c.ListZones(ctx)
	if err != nil || len(zones) != 1 || zones[0].Name != "example.com" {
		t.Fatalf("ListZones failed: %+v err=%v", zones, err)
	}
	upRec, act, err := c.UpsertDNSRecord(ctx, "example.com", cloudflare.DNSRecord{
		Type:    "A",
		Name:    "vpn.example.com",
		Content: "2.2.2.2",
	})
	if err != nil || act != "updated" || upRec.Content != "2.2.2.2" {
		t.Fatalf("UpsertDNSRecord failed: rec=%+v act=%q err=%v", upRec, act, err)
	}
	cleanup, err := c.PresentTXT(ctx, "vpn.example.com", "_acme-challenge.vpn.example.com", "val123")
	if err != nil {
		t.Fatalf("PresentTXT failed: %v", err)
	}
	if err := cleanup(ctx); err != nil || deletedID != "txt-123" {
		t.Fatalf("cleanup failed: deletedID=%q err=%v", deletedID, err)
	}
	if len(seenActions) < 6 {
		t.Fatalf("expected >=6 Aliyun RPC actions, got %v", seenActions)
	}
}

func TestDNSPodClientCRUDUpsertAndPresentTXT(t *testing.T) {
	emptyRecords := true
	var removedID string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.FormValue("login_token") != "12345,tokval" {
			_ = json.NewEncoder(w).Encode(map[string]any{"status": map[string]any{"code": "-1", "message": "bad token"}})
			return
		}
		switch r.URL.Path {
		case "/Domain.List":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status":  map[string]any{"code": "1", "message": "ok"},
				"domains": []map[string]any{{"name": "example.org", "status": "enable"}},
			})
		case "/Record.List":
			if emptyRecords {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"status": map[string]any{"code": "10", "message": "No records"},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status": map[string]any{"code": "1", "message": "ok"},
				"records": []map[string]any{
					{"id": "dp-1", "name": "node", "type": "A", "value": "3.3.3.3", "ttl": "600"},
				},
			})
		case "/Record.Create":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status": map[string]any{"code": "1", "message": "ok"},
				"record": map[string]any{"id": "dp-new"},
			})
		case "/Record.Modify":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status": map[string]any{"code": "1", "message": "ok"},
			})
		case "/Record.Remove":
			removedID = r.FormValue("record_id")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status": map[string]any{"code": "1", "message": "ok"},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := NewDNSPodClient("12345,tokval")
	c.BaseURL = srv.URL
	ctx := context.Background()

	if st, err := c.Verify(ctx); err != nil || st != "active" {
		t.Fatalf("Verify failed: st=%q err=%v", st, err)
	}
	recs, err := c.ListDNSRecords(ctx, "example.org")
	if err != nil || len(recs) != 0 {
		t.Fatalf("expected empty records on code 10, got %+v err=%v", recs, err)
	}

	emptyRecords = false
	up, act, err := c.UpsertDNSRecord(ctx, "example.org", cloudflare.DNSRecord{
		Type:    "A",
		Name:    "node.example.org",
		Content: "4.4.4.4",
	})
	if err != nil || act != "updated" || up.Content != "4.4.4.4" {
		t.Fatalf("DNSPod UpsertDNSRecord failed: rec=%+v act=%q err=%v", up, act, err)
	}

	cleanup, err := c.PresentTXT(ctx, "node.example.org", "_acme-challenge.node.example.org", "tok123")
	if err != nil {
		t.Fatalf("DNSPod PresentTXT failed: %v", err)
	}
	if err := cleanup(ctx); err != nil || removedID != "dp-new" {
		t.Fatalf("DNSPod cleanup failed: removedID=%q err=%v", removedID, err)
	}
}
