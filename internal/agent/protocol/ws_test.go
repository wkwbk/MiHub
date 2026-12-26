package protocol

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/coder/websocket"
)

func TestHTTPToWSURLAndWSToHTTPBaseURL(t *testing.T) {
	cases := []struct {
		name       string
		raw        string
		defPath    string
		appendPath bool
		want       string
		wantErr    bool
	}{
		{"pull http", "http://127.0.0.1:18080/", "/api/v1/worker/ws", true, "ws://127.0.0.1:18080/api/v1/worker/ws", false},
		{"pull https subpath", "https://panel.example.com/mihub/", "/api/v1/worker/ws", true, "wss://panel.example.com/mihub/api/v1/worker/ws", false},
		{"pull ws already suffixed", "wss://panel.example.com/api/v1/worker/ws", "/api/v1/worker/ws", true, "wss://panel.example.com/api/v1/worker/ws", false},
		{"dial root default", "https://edge.example.com", "/ws", false, "wss://edge.example.com/ws", false},
		{"dial custom path", "wss://edge.example.com/ws/secret-99", "/ws", false, "wss://edge.example.com/ws/secret-99", false},
		{"bad scheme", "ftp://edge.example.com", "/ws", false, "", true},
		{"missing host", "https:///ws", "/ws", false, "", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := HTTPToWSURL(tc.raw, tc.defPath, tc.appendPath)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got %q", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected err: %v", err)
			}
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}

	if got := WSToHTTPBaseURL("wss://panel.example.com/sub/api/v1/worker/ws"); got != "https://panel.example.com/sub" {
		t.Fatalf("WSToHTTPBaseURL mismatch: got %q", got)
	}
	if got := WSToHTTPBaseURL("ws://127.0.0.1:18080"); got != "http://127.0.0.1:18080" {
		t.Fatalf("WSToHTTPBaseURL mismatch: got %q", got)
	}
}

func TestValidateAndRedactProxyURL(t *testing.T) {
	if u, err := ValidateProxyURL(""); err != nil || u != nil {
		t.Fatalf("expected nil,nil for empty proxy, got %v,%v", u, err)
	}
	u, err := ValidateProxyURL("socks5h://user:secret@127.0.0.1:7890")
	if err != nil {
		t.Fatalf("ValidateProxyURL socks5h failed: %v", err)
	}
	if u.Scheme != "socks5" || u.Host != "127.0.0.1:7890" {
		t.Fatalf("unexpected normalized proxy URL: %+v", u)
	}
	if _, err := ValidateProxyURL("ftp://127.0.0.1:21"); err == nil {
		t.Fatalf("expected error for ftp proxy scheme")
	}

	redacted := RedactProxyURL("socks5://alice:topsecret@127.0.0.1:7890")
	if strings.Contains(redacted, "topsecret") || !strings.Contains(redacted, "127.0.0.1:7890") {
		t.Fatalf("RedactProxyURL failed: %q", redacted)
	}

	hc, err := BuildWSHTTPClient("http://127.0.0.1:8080", true)
	if err != nil {
		t.Fatalf("BuildWSHTTPClient failed: %v", err)
	}
	if hc.Timeout != 0 {
		t.Fatalf("BuildWSHTTPClient must keep Timeout=0 so hijacked WS connections are not killed, got %v", hc.Timeout)
	}
}

func TestWSEnvelopeRoundTrip(t *testing.T) {
	done := make(chan WSEnvelope, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			t.Errorf("accept failed: %v", err)
			return
		}
		defer c.CloseNow()
		c.SetReadLimit(WSReadLimit)
		env, err := ReadWSMessage(r.Context(), c)
		if err != nil {
			t.Errorf("read failed: %v", err)
			return
		}
		done <- env
		_ = WriteWSMessage(r.Context(), c, WSMsgRegisterAck, WorkerRegisterAck{
			OK:         true,
			WorkerID:   "wk-1",
			ConfigHash: "abcdef1234567890",
		})
	}))
	defer srv.Close()

	wsURL, err := HTTPToWSURL(srv.URL, "/ws", false)
	if err != nil {
		t.Fatalf("HTTPToWSURL: %v", err)
	}
	hc, err := BuildWSHTTPClient("", false)
	if err != nil {
		t.Fatalf("BuildWSHTTPClient: %v", err)
	}
	conn, _, err := websocket.Dial(context.Background(), wsURL, &websocket.DialOptions{HTTPClient: hc})
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	defer conn.CloseNow()
	conn.SetReadLimit(WSReadLimit)

	if err := WriteWSMessage(context.Background(), conn, WSMsgRegister, WorkerRegisterRequest{
		ID:          "wk-1",
		Name:        "Node-1",
		AppliedHash: "deadbeef",
	}); err != nil {
		t.Fatalf("WriteWSMessage: %v", err)
	}

	gotEnv := <-done
	if gotEnv.Type != WSMsgRegister {
		t.Fatalf("unexpected envelope type: %s", gotEnv.Type)
	}
	var reg WorkerRegisterRequest
	if err := json.Unmarshal(gotEnv.Payload, &reg); err != nil || reg.ID != "wk-1" || reg.AppliedHash != "deadbeef" {
		t.Fatalf("unexpected register payload: %+v err=%v", reg, err)
	}

	ackEnv, err := ReadWSMessage(context.Background(), conn)
	if err != nil || ackEnv.Type != WSMsgRegisterAck {
		t.Fatalf("expected register_ack, got %+v err=%v", ackEnv, err)
	}
	var ack WorkerRegisterAck
	if err := json.Unmarshal(ackEnv.Payload, &ack); err != nil || !ack.OK || ack.ConfigHash != "abcdef1234567890" {
		t.Fatalf("unexpected ack payload: %+v err=%v", ack, err)
	}
}

func TestWriteWSMessageNilPayloadOmitsPayload(t *testing.T) {
	done := make(chan WSEnvelope, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return
		}
		defer c.CloseNow()
		env, err := ReadWSMessage(r.Context(), c)
		if err == nil {
			done <- env
		}
	}))
	defer srv.Close()

	wsURL, _ := HTTPToWSURL(srv.URL, "/ws", false)
	hc, _ := BuildWSHTTPClient("", false)
	conn, _, err := websocket.Dial(context.Background(), wsURL, &websocket.DialOptions{HTTPClient: hc})
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	defer conn.CloseNow()

	if err := WriteWSMessage(context.Background(), conn, WSMsgRequestLogs, nil); err != nil {
		t.Fatalf("WriteWSMessage(nil): %v", err)
	}
	got := <-done
	if got.Type != WSMsgRequestLogs || len(got.Payload) != 0 {
		t.Fatalf("expected empty payload on nil input, got type=%s payload=%q", got.Type, string(got.Payload))
	}
}
