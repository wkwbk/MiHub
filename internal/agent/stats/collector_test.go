package stats

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"golang.org/x/net/http2"
	"golang.org/x/net/http2/h2c"
)

func TestParseStatsOutputJSONAndLegacy(t *testing.T) {
	jsonRaw := []byte(`{
		"stat": [
			{"name": "user>>>alice>>>traffic>>>uplink", "value": "1024"},
			{"name": "user>>>alice>>>traffic>>>downlink", "value": 4096},
			{"name": "inbound>>>vless-443>>>traffic>>>uplink", "value": 1024},
			{"name": "inbound>>>vless-443>>>traffic>>>downlink", "value": "4096"},
			{"name": "outbound>>>direct>>>traffic>>>uplink", "value": 9999}
		]
	}`)

	rep, err := ParseStatsOutput(jsonRaw)
	if err != nil {
		t.Fatalf("ParseStatsOutput JSON failed: %v", err)
	}
	if rep.Users["alice"].Up != 1024 || rep.Users["alice"].Down != 4096 {
		t.Fatalf("unexpected user alice traffic: %+v", rep.Users["alice"])
	}
	if rep.Inbounds["vless-443"].Up != 1024 || rep.Inbounds["vless-443"].Down != 4096 {
		t.Fatalf("unexpected inbound traffic: %+v", rep.Inbounds["vless-443"])
	}

	legacyRaw := []byte(`
stat: <
  name: "user>>>bob>>>traffic>>>uplink"
  value: 500
>
stat: <
  name: "user>>>bob>>>traffic>>>downlink"
  value: 1500
>
`)
	rep2, err := ParseStatsOutput(legacyRaw)
	if err != nil {
		t.Fatalf("ParseStatsOutput legacy failed: %v", err)
	}
	if rep2.Users["bob"].Up != 500 || rep2.Users["bob"].Down != 1500 {
		t.Fatalf("unexpected legacy user bob traffic: %+v", rep2.Users["bob"])
	}
}

func TestDeltaBufferMergeBackOnFailure(t *testing.T) {
	buf := NewDeltaBuffer()
	rep1, _ := ParseStatsOutput([]byte(`{"stat":[{"name":"user>>>u1>>>traffic>>>uplink","value":100}]}`))
	rep2, _ := ParseStatsOutput([]byte(`{"stat":[{"name":"user>>>u1>>>traffic>>>uplink","value":250},{"name":"user>>>u1>>>traffic>>>downlink","value":500}]}`))

	buf.Add(rep1)
	taken := buf.Take()
	if taken == nil || taken.Users["u1"].Up != 100 {
		t.Fatalf("expected 100 up, got %+v", taken)
	}

	// Simulate failed heartbeat -> merge back + new delta arrives
	buf.Add(taken)
	buf.Add(rep2)

	merged := buf.Take()
	if merged == nil || merged.Users["u1"].Up != 350 || merged.Users["u1"].Down != 500 {
		t.Fatalf("expected merged 350 up / 500 down, got %+v", merged)
	}
	if buf.Take() != nil {
		t.Fatal("expected empty buffer after Take()")
	}
}

func encodeTestStatMsg(name string, value int64) []byte {
	var msg []byte
	msg = append(msg, 0x0a)
	msg = binary.AppendUvarint(msg, uint64(len(name)))
	msg = append(msg, name...)
	msg = append(msg, 0x10)
	msg = binary.AppendUvarint(msg, uint64(value))
	return msg
}

func encodeTestQueryStatsResponse(items []struct {
	name  string
	value int64
}) []byte {
	var body []byte
	for _, it := range items {
		stat := encodeTestStatMsg(it.name, it.value)
		body = append(body, 0x0a)
		body = binary.AppendUvarint(body, uint64(len(stat)))
		body = append(body, stat...)
	}
	frame := make([]byte, 5+len(body))
	frame[0] = 0
	binary.BigEndian.PutUint32(frame[1:5], uint32(len(body)))
	copy(frame[5:], body)
	return frame
}

func TestQueryXrayStatsGRPC(t *testing.T) {
	mode := "ok"
	h2Srv := httptest.NewUnstartedServer(h2c.NewHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != xrayQueryStatsPath {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Content-Type") != "application/grpc" {
			http.Error(w, "bad content-type", http.StatusUnsupportedMediaType)
			return
		}
		reqBody, _ := io.ReadAll(r.Body)
		if !bytes.Equal(reqBody, grpcQueryStatsResetReq) {
			http.Error(w, "unexpected request frame", http.StatusBadRequest)
			return
		}

		w.Header().Set("Content-Type", "application/grpc")
		w.Header().Add("Trailer", "Grpc-Status")
		w.Header().Add("Trailer", "Grpc-Message")

		switch mode {
		case "empty":
			w.WriteHeader(http.StatusOK)
			w.Header().Set("Grpc-Status", "0")
		case "err":
			w.WriteHeader(http.StatusOK)
			w.Header().Set("Grpc-Status", "14")
			w.Header().Set("Grpc-Message", "unavailable")
		default:
			w.WriteHeader(http.StatusOK)
			frame := encodeTestQueryStatsResponse([]struct {
				name  string
				value int64
			}{
				{name: "user>>>alice>>>traffic>>>uplink", value: 1234},
				{name: "user>>>alice>>>traffic>>>downlink", value: 5678},
				{name: "inbound>>>vless-443>>>traffic>>>uplink", value: 1000},
				{name: "inbound>>>vless-443>>>traffic>>>downlink", value: 2000},
				{name: "outbound>>>direct>>>traffic>>>uplink", value: 9999},
			})
			_, _ = w.Write(frame)
			w.Header().Set("Grpc-Status", "0")
		}
	}), &http2.Server{}))
	h2Srv.Start()
	defer h2Srv.Close()

	addr := strings.TrimPrefix(h2Srv.URL, "http://")

	rep, err := QueryXrayStats(context.Background(), "nonexistent-xray-bin", addr)
	if err != nil {
		t.Fatalf("QueryXrayStats gRPC failed: %v", err)
	}
	if rep.Users["alice"].Up != 1234 || rep.Users["alice"].Down != 5678 {
		t.Fatalf("unexpected user stats: %+v", rep.Users["alice"])
	}
	if rep.Inbounds["vless-443"].Up != 1000 || rep.Inbounds["vless-443"].Down != 2000 {
		t.Fatalf("unexpected inbound stats: %+v", rep.Inbounds["vless-443"])
	}

	mode = "empty"
	repEmpty, err := QueryXrayStats(context.Background(), "nonexistent-xray-bin", addr)
	if err != nil || !IsEmpty(repEmpty) {
		t.Fatalf("expected empty report without error, got rep=%+v err=%v", repEmpty, err)
	}

	mode = "err"
	if _, err := QueryXrayStats(context.Background(), "nonexistent-xray-bin", addr); err == nil || !strings.Contains(err.Error(), "grpc status 14") {
		t.Fatalf("expected grpc status 14 error, got %v", err)
	}
}

func encodeTestOnlineIPListResponse(ips map[string]int64) []byte {
	var body []byte
	for ip, ts := range ips {
		var entry []byte
		entry = append(entry, 0x0a)
		entry = binary.AppendUvarint(entry, uint64(len(ip)))
		entry = append(entry, ip...)
		entry = append(entry, 0x10)
		entry = binary.AppendUvarint(entry, uint64(ts))

		body = append(body, 0x12)
		body = binary.AppendUvarint(body, uint64(len(entry)))
		body = append(body, entry...)
	}
	frame := make([]byte, 5+len(body))
	frame[0] = 0
	binary.BigEndian.PutUint32(frame[1:5], uint32(len(body)))
	copy(frame[5:], body)
	return frame
}

func TestQueryXrayOnlineIPsGRPC(t *testing.T) {
	h2Srv := httptest.NewUnstartedServer(h2c.NewHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != xrayGetOnlineIPsPath {
			http.NotFound(w, r)
			return
		}
		rawReq, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/grpc")
		w.Header().Add("Trailer", "Grpc-Status")

		if bytes.Contains(rawReq, []byte("user>>>alice>>>online")) {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(encodeTestOnlineIPListResponse(map[string]int64{
				"203.0.113.10":      1700000001,
				"2001:db8:1:2::1":   1700000002,
				"2001:db8:1:2::99":  1700000003,
			}))
			w.Header().Set("Grpc-Status", "0")
			return
		}
		w.WriteHeader(http.StatusOK)
		w.Header().Set("Grpc-Status", "5")
	}), &http2.Server{}))
	h2Srv.Start()
	defer h2Srv.Close()

	addr := strings.TrimPrefix(h2Srv.URL, "http://")
	got, err := QueryXrayOnlineIPsGRPC(context.Background(), addr, []string{"alice", "idle", "alice"})
	if err != nil {
		t.Fatalf("QueryXrayOnlineIPsGRPC failed: %v", err)
	}
	aliceIPs := got["alice"]
	if len(aliceIPs) != 2 || aliceIPs[0] != "2001:db8:1:2::/64" || aliceIPs[1] != "203.0.113.10" {
		t.Fatalf("expected deduplicated/normalized alice IPs, got %v", aliceIPs)
	}
	if _, hasIdle := got["idle"]; hasIdle {
		t.Fatalf("expected idle user with Grpc-Status 5 to be omitted, got %+v", got)
	}
}
