package dnsprovider

import (
	"context"
	"encoding/json"
	"fmt"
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

func TestAliyunAndDNSPodFilterNonManagedRecordTypes(t *testing.T) {
	aliSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("Action") != "DescribeDomainRecords" {
			http.Error(w, "unexpected action", http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"TotalCount": 6,
			"DomainRecords": map[string]any{
				"Record": []map[string]any{
					{"RecordId": "a1", "RR": "www", "Type": "A", "Value": "1.1.1.1", "TTL": 600},
					{"RecordId": "ns1", "RR": "@", "Type": "NS", "Value": "ns1.alidns.com", "TTL": 86400},
					{"RecordId": "mx1", "RR": "@", "Type": "MX", "Value": "mail.example.com", "TTL": 600},
					{"RecordId": "txt1", "RR": "@", "Type": "TXT", "Value": "v=spf1 -all", "TTL": 600},
					{"RecordId": "srv1", "RR": "_sip._tcp", "Type": "SRV", "Value": "10 5 5060 sip.example.com", "TTL": 600},
					{"RecordId": "caa1", "RR": "@", "Type": "CAA", "Value": "0 issue letsencrypt.org", "TTL": 600},
				},
			},
		})
	}))
	defer aliSrv.Close()

	ali := NewAliyunClient("ak", "sec")
	ali.BaseURL = aliSrv.URL
	aliRecs, err := ali.ListDNSRecords(context.Background(), "example.com")
	if err != nil || len(aliRecs) != 2 || aliRecs[0].Type != "A" || aliRecs[1].Type != "TXT" {
		t.Fatalf("expected Aliyun to return only A/TXT, got %+v err=%v", aliRecs, err)
	}

	dpSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status": map[string]any{"code": "1", "message": "ok"},
			"records": []map[string]any{
				{"id": "d1", "name": "@", "type": "NS", "value": "f1g1ns1.dnspod.net", "ttl": "86400"},
				{"id": "d2", "name": "v6", "type": "AAAA", "value": "2001:db8::1", "ttl": "600"},
				{"id": "d3", "name": "@", "type": "SOA", "value": "soa.dnspod.net", "ttl": "600"},
				{"id": "d4", "name": "c", "type": "CNAME", "value": "target.example.org", "ttl": "600"},
			},
		})
	}))
	defer dpSrv.Close()

	dp := NewDNSPodClient("123,tok")
	dp.BaseURL = dpSrv.URL
	dpRecs, err := dp.ListDNSRecords(context.Background(), "example.org")
	if err != nil || len(dpRecs) != 2 || dpRecs[0].Type != "AAAA" || dpRecs[1].Type != "CNAME" {
		t.Fatalf("expected DNSPod to return only AAAA/CNAME, got %+v err=%v", dpRecs, err)
	}
}

func TestDNSPodPaginationStatusAndRecordLinePreservation(t *testing.T) {
	var modifiedLine string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		switch r.URL.Path {
		case "/Domain.List":
			offset := r.FormValue("offset")
			if offset == "0" {
				domains := make([]map[string]any, 100)
				for i := range domains {
					domains[i] = map[string]any{"name": fmt.Sprintf("z%03d.example.org", i), "status": "enable"}
				}
				_ = json.NewEncoder(w).Encode(map[string]any{
					"status":  map[string]any{"code": "1", "message": "ok"},
					"domains": domains,
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status":  map[string]any{"code": "1", "message": "ok"},
				"domains": []map[string]any{{"name": "z100.example.org", "status": "enable"}},
			})
		case "/Record.List":
			offset := r.FormValue("offset")
			if offset == "0" {
				recs := make([]map[string]any, 500)
				for i := range recs {
					recs[i] = map[string]any{"id": fmt.Sprintf("id-%d", i), "name": fmt.Sprintf("h%d", i), "type": "A", "value": "1.1.1.1", "ttl": "600"}
				}
				_ = json.NewEncoder(w).Encode(map[string]any{
					"status":  map[string]any{"code": "1", "message": "ok"},
					"records": recs,
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status":  map[string]any{"code": "1", "message": "ok"},
				"records": []map[string]any{{"id": "id-500", "name": "h500", "type": "A", "value": "2.2.2.2", "ttl": "600"}},
			})
		case "/Record.Info":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status": map[string]any{"code": "1", "message": "ok"},
				"record": map[string]any{"id": r.FormValue("record_id"), "record_line": "电信"},
			})
		case "/Record.Modify":
			modifiedLine = r.FormValue("record_line")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status": map[string]any{"code": "1", "message": "ok"},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	dp := NewDNSPodClient("123,tok")
	dp.BaseURL = srv.URL
	ctx := context.Background()

	zones, err := dp.ListZones(ctx)
	if err != nil || len(zones) != 101 {
		t.Fatalf("expected 101 paginated zones, got len=%d err=%v", len(zones), err)
	}
	if zones[0].Status != "active" || zones[100].Name != "z100.example.org" {
		t.Fatalf("expected normalized status='active' and last zone z100, got first=%+v last=%+v", zones[0], zones[100])
	}

	recs, err := dp.ListDNSRecords(ctx, "z000.example.org")
	if err != nil || len(recs) != 501 || recs[500].ID != "id-500" {
		t.Fatalf("expected 501 paginated records, got len=%d err=%v", len(recs), err)
	}

	if _, err := dp.UpdateDNSRecord(ctx, "z000.example.org", "id-500", cloudflare.DNSRecord{
		Type:    "A",
		Name:    "h500.z000.example.org",
		Content: "3.3.3.3",
		TTL:     1,
	}); err != nil {
		t.Fatalf("UpdateDNSRecord failed: %v", err)
	}
	if modifiedLine != "电信" {
		t.Fatalf("expected preserved record_line=电信, got %q", modifiedLine)
	}
}
