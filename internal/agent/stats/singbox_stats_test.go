package stats

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
)

func TestSingboxTrackerPollDeltasAndPruning(t *testing.T) {
	var step atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/connections" {
			http.NotFound(w, r)
			return
		}
		switch step.Load() {
		case 1:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"connections": []map[string]any{
					{
						"id":       "conn-1",
						"upload":   1000,
						"download": 4000,
						"metadata": map[string]any{
							"inbound": "hysteria2-8443",
							"user":    "alice",
						},
					},
				},
			})
		case 2:
			// conn-1 grows; conn-2 opens via inboundName fallback
			_ = json.NewEncoder(w).Encode(map[string]any{
				"connections": []map[string]any{
					{
						"id":       "conn-1",
						"upload":   1500,
						"download": 6500,
						"metadata": map[string]any{
							"inbound": "hysteria2-8443",
							"user":    "alice",
						},
					},
					{
						"id":       "conn-2",
						"upload":   200,
						"download": 800,
						"metadata": map[string]any{
							"inboundName": "tuic-9443",
							"user":        "bob",
						},
					},
				},
			})
		default:
			// Both connections closed
			_ = json.NewEncoder(w).Encode(map[string]any{
				"connections": []any{},
			})
		}
	}))
	defer srv.Close()

	tracker := NewSingboxTracker(srv.URL)
	ctx := context.Background()

	// Poll 1
	step.Store(1)
	rep1, users1, _, err := tracker.PollWithIPs(ctx)
	if err != nil {
		t.Fatalf("poll 1 failed: %v", err)
	}
	if rep1.Users["alice"].Up != 1000 || rep1.Users["alice"].Down != 4000 {
		t.Fatalf("unexpected alice delta 1: %+v", rep1.Users["alice"])
	}
	if rep1.Inbounds["hysteria2-8443"].Down != 4000 || users1["alice"] != 1 {
		t.Fatalf("unexpected poll 1 inbound/users: %+v %+v", rep1.Inbounds, users1)
	}

	// Poll 2 (incremental delta for conn-1)
	step.Store(2)
	rep2, users2, _, err := tracker.PollWithIPs(ctx)
	if err != nil {
		t.Fatalf("poll 2 failed: %v", err)
	}
	if rep2.Users["alice"].Up != 500 || rep2.Users["alice"].Down != 2500 {
		t.Fatalf("expected alice incremental delta 500/2500, got %+v", rep2.Users["alice"])
	}
	if rep2.Users["bob"].Up != 200 || rep2.Inbounds["tuic-9443"].Down != 800 {
		t.Fatalf("unexpected bob/tuic delta: %+v %+v", rep2.Users, rep2.Inbounds)
	}
	if users2["alice"] != 1 || users2["bob"] != 1 {
		t.Fatalf("expected activeUsers alice=1 bob=1, got %+v", users2)
	}

	// Poll 3 (empty connections prunes prev map)
	step.Store(3)
	rep3, users3, _, err := tracker.PollWithIPs(ctx)
	if err != nil {
		t.Fatalf("poll 3 failed: %v", err)
	}
	if !IsEmpty(rep3) || len(users3) != 0 {
		t.Fatalf("expected empty report & users when closed, got %+v %+v", rep3, users3)
	}
	tracker.mu.Lock()
	prevLen := len(tracker.prev)
	tracker.mu.Unlock()
	if prevLen != 0 {
		t.Fatalf("expected prev map pruned to 0, got %d", prevLen)
	}
}

func TestOnlineTrackerGraceWindow(t *testing.T) {
	ot := NewOnlineTracker(30 * time.Second)
	t0 := time.Unix(1000, 0)

	ot.RecordTrafficUsers(&protocol.TrafficReport{
		Users: map[string]protocol.TrafficCounter{
			"alice": {Up: 10, Down: 20},
			"idle":  {Up: 0, Down: 0},
		},
	}, t0)
	ot.SetLiveCounts(map[string]int{"bob": 2}, t0)

	snap1 := ot.Snapshot(t0.Add(15 * time.Second))
	if snap1["alice"] != 1 || snap1["bob"] != 2 || snap1["idle"] != 0 {
		t.Fatalf("unexpected snapshot within grace: %+v", snap1)
	}

	// Live connections drop, alice and bob remain within 30s grace
	ot.SetLiveCounts(nil, t0.Add(20*time.Second))
	snap2 := ot.Snapshot(t0.Add(25 * time.Second))
	if snap2["alice"] != 1 || snap2["bob"] != 1 {
		t.Fatalf("expected grace retention for alice & bob, got %+v", snap2)
	}

	// Past grace window
	snap3 := ot.Snapshot(t0.Add(35 * time.Second))
	if snap3 != nil {
		t.Fatalf("expected nil snapshot after grace window, got %+v", snap3)
	}
}

func TestNormalizeClientIPAndPollWithIPs(t *testing.T) {
	if got := NormalizeClientIP("203.0.113.10:54321"); got != "203.0.113.10" {
		t.Fatalf("NormalizeClientIP v4 = %q", got)
	}
	v6a := NormalizeClientIP("[2001:db8:aaaa:1111::1]:443")
	v6b := NormalizeClientIP("2001:db8:aaaa:1111:ffff:1234::9")
	if v6a != "2001:db8:aaaa:1111::/64" || v6a != v6b {
		t.Fatalf("expected matching /64 IPv6 prefix, got %q vs %q", v6a, v6b)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"connections": []map[string]any{
				{"id": "c1", "upload": 100, "download": 200, "metadata": map[string]any{"inbound": "hy2-8443", "user": "alice", "sourceIP": "2001:db8:1:2::1"}},
				{"id": "c2", "upload": 50, "download": 50, "metadata": map[string]any{"inbound": "hy2-8443", "user": "alice", "sourceIP": "2001:db8:1:2::99"}},
				{"id": "c3", "upload": 50, "download": 50, "metadata": map[string]any{"inbound": "hy2-8443", "user": "alice", "sourceIP": "198.51.100.7"}},
			},
		})
	}))
	defer srv.Close()

	tracker := NewSingboxTracker(srv.URL)
	_, _, userIPs, err := tracker.PollWithIPs(context.Background())
	if err != nil {
		t.Fatalf("PollWithIPs failed: %v", err)
	}
	if len(userIPs["alice"]) != 2 {
		t.Fatalf("expected 2 unique IP groups (1 IPv6 /64 + 1 IPv4), got %v", userIPs["alice"])
	}
}

func TestSingboxTrackerKickUserConnections(t *testing.T) {
	var deleted []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/connections" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"connections": []map[string]any{
					{"id": "conn-a1", "metadata": map[string]any{"user": "alice"}},
					{"id": "conn-b1", "metadata": map[string]any{"user": "bob"}},
					{"id": "conn-a2", "metadata": map[string]any{"user": "alice"}},
				},
			})
			return
		}
		if r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/connections/") {
			deleted = append(deleted, strings.TrimPrefix(r.URL.Path, "/connections/"))
			w.WriteHeader(http.StatusNoContent)
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	tracker := NewSingboxTracker(srv.URL)
	closed, err := tracker.KickUserConnections(context.Background(), "alice")
	if err != nil {
		t.Fatalf("KickUserConnections failed: %v", err)
	}
	if closed != 2 || len(deleted) != 2 || deleted[0] != "conn-a1" || deleted[1] != "conn-a2" {
		t.Fatalf("expected 2 alice connections closed, got closed=%d deleted=%v", closed, deleted)
	}
}

func TestSingboxTrackerWebSocketStreamCapturesShortLivedConnections(t *testing.T) {
	frames := []map[string]any{
		{
			"connections": []map[string]any{
				{
					"id": "conn-short-1", "upload": 1200, "download": 3400,
					"metadata": map[string]any{"inbound": "hy2-8443", "user": "alice", "sourceIP": "198.51.100.10"},
				},
			},
		},
		{
			"connections": []map[string]any{
				{
					"id": "conn-short-1", "upload": 2000, "download": 5000,
					"metadata": map[string]any{"inbound": "hy2-8443", "user": "alice", "sourceIP": "198.51.100.10"},
				},
				{
					"id": "conn-short-2", "upload": 800, "download": 1600,
					"metadata": map[string]any{"inbound": "hy2-8443", "user": "alice", "sourceIP": "203.0.113.20"},
				},
			},
		},
		{
			"connections": []map[string]any{
				{
					"id": "conn-short-3", "upload": 500, "download": 900,
					"metadata": map[string]any{"inbound": "tuic-9443", "user": "bob", "sourceIP": "192.0.2.9"},
				},
			},
		},
		{
			"connections": []any{},
		},
	}

	var sentAll atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/connections" {
			http.NotFound(w, r)
			return
		}
		if r.URL.Query().Get("interval") == "" {
			http.Error(w, "missing interval", http.StatusBadRequest)
			return
		}
		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return
		}
		defer conn.CloseNow()

		for _, frame := range frames {
			raw, _ := json.Marshal(frame)
			if err := conn.Write(r.Context(), websocket.MessageText, raw); err != nil {
				return
			}
		}
		sentAll.Store(true)
		<-r.Context().Done()
	}))
	defer srv.Close()

	tracker := NewSingboxTracker(srv.URL)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		tracker.RunStream(ctx, func() bool { return true })
	}()
	defer func() {
		cancel()
		<-done
	}()

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		tracker.mu.Lock()
		ready := sentAll.Load() && tracker.streamActive && len(tracker.prev) == 0 && tracker.pending.Users["bob"].Up == 500
		tracker.mu.Unlock()
		if ready {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}

	rep, activeUsers, userIPs, err := tracker.PollWithIPs(ctx)
	if err != nil {
		t.Fatalf("PollWithIPs (stream) failed: %v", err)
	}
	if rep.Users["alice"].Up != 2800 || rep.Users["alice"].Down != 6600 {
		t.Fatalf("expected alice stream total 2800/6600, got %+v", rep.Users["alice"])
	}
	if rep.Users["bob"].Up != 500 || rep.Users["bob"].Down != 900 {
		t.Fatalf("expected bob stream total 500/900, got %+v", rep.Users["bob"])
	}
	if rep.Inbounds["hy2-8443"].Up != 2800 || rep.Inbounds["hy2-8443"].Down != 6600 ||
		rep.Inbounds["tuic-9443"].Up != 500 || rep.Inbounds["tuic-9443"].Down != 900 {
		t.Fatalf("unexpected inbound totals: %+v", rep.Inbounds)
	}
	if !slices.Equal(userIPs["alice"], []string{"198.51.100.10", "203.0.113.20"}) {
		t.Fatalf("unexpected alice window IPs: %v", userIPs["alice"])
	}
	if !slices.Equal(userIPs["bob"], []string{"192.0.2.9"}) {
		t.Fatalf("unexpected bob window IPs: %v", userIPs["bob"])
	}
	if len(activeUsers) != 0 {
		t.Fatalf("expected 0 live activeUsers after all short connections closed, got %+v", activeUsers)
	}

	// Second poll must not double-count and must age out closed connections' IPs.
	rep2, active2, userIPs2, err := tracker.PollWithIPs(ctx)
	if err != nil {
		t.Fatalf("second PollWithIPs failed: %v", err)
	}
	if !IsEmpty(rep2) || len(active2) != 0 || len(userIPs2) != 0 {
		t.Fatalf("expected empty second drain, got rep=%+v active=%+v ips=%+v", rep2, active2, userIPs2)
	}

	tracker.Reset()
}
