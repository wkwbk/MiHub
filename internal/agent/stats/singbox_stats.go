package stats

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/netutil"
)

const (
	defaultSingboxStreamIntervalMs = 250
	singboxStreamFreshWindow       = 2 * time.Second
)

var ipv6Mask64 = net.CIDRMask(64, 128)

// NormalizeClientIP canonicalizes a remote source address (stripping port and grouping IPv6 into /64).
func NormalizeClientIP(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if host, _, err := net.SplitHostPort(s); err == nil {
		s = host
	}
	s = strings.Trim(s, "[]")
	ip := net.ParseIP(s)
	if ip == nil {
		return ""
	}
	if v4 := ip.To4(); v4 != nil {
		return v4.String()
	}
	masked := ip.Mask(ipv6Mask64)
	return (&net.IPNet{IP: masked, Mask: ipv6Mask64}).String()
}

func newEmptyTrafficReport() *protocol.TrafficReport {
	return &protocol.TrafficReport{
		Users:        make(map[string]protocol.TrafficCounter),
		Inbounds:     make(map[string]protocol.TrafficCounter),
		UserInbounds: make(map[string]protocol.TrafficCounter),
	}
}

// SingboxTracker consumes sing-box's Clash API /connections WebSocket stream (with HTTP fallback)
// to accumulate incremental inbound/user traffic deltas, live active connection counts, and active client IPs.
type SingboxTracker struct {
	mu              sync.Mutex
	baseURL         string
	wsURL           string
	client          *http.Client
	prev            map[string]protocol.TrafficCounter
	pending         *protocol.TrafficReport
	liveUsers       map[string]int
	liveUserIPSet   map[string]map[string]bool
	windowUserIPSet map[string]map[string]bool
	streamActive    bool
	lastSnapAt      time.Time
}

// NewSingboxTracker creates a tracker targeting addr (defaults to 127.0.0.1:10086).
func NewSingboxTracker(apiAddr string) *SingboxTracker {
	addr := strings.TrimSpace(apiAddr)
	if addr == "" {
		addr = "127.0.0.1:10086"
	}
	if !strings.HasPrefix(addr, "http://") && !strings.HasPrefix(addr, "https://") {
		addr = "http://" + addr
	}
	addr = strings.TrimRight(addr, "/")

	wsBase := addr
	if strings.HasPrefix(wsBase, "https://") {
		wsBase = "wss://" + strings.TrimPrefix(wsBase, "https://")
	} else {
		wsBase = "ws://" + strings.TrimPrefix(wsBase, "http://")
	}
	wsURL := fmt.Sprintf("%s/connections?interval=%d", wsBase, defaultSingboxStreamIntervalMs)

	return &SingboxTracker{
		baseURL:         addr,
		wsURL:           wsURL,
		client:          netutil.NewPooledHTTPClient(3 * time.Second),
		prev:            make(map[string]protocol.TrafficCounter),
		pending:         newEmptyTrafficReport(),
		windowUserIPSet: make(map[string]map[string]bool),
	}
}

type clashConnectionsResp struct {
	Connections []struct {
		ID       string `json:"id"`
		Upload   int64  `json:"upload"`
		Download int64  `json:"download"`
		Metadata struct {
			Inbound     string `json:"inbound"`
			InboundName string `json:"inboundName"`
			User        string `json:"user"`
			SourceIP    string `json:"sourceIP"`
		} `json:"metadata"`
	} `json:"connections"`
}

func (s *SingboxTracker) ingestSnapshotLocked(payload clashConnectionsResp, now time.Time) {
	if s.pending == nil {
		s.pending = newEmptyTrafficReport()
	}
	if s.windowUserIPSet == nil {
		s.windowUserIPSet = make(map[string]map[string]bool)
	}
	if len(payload.Connections) == 0 {
		if len(s.prev) > 0 {
			clear(s.prev)
		}
		s.liveUsers = nil
		s.liveUserIPSet = nil
		s.lastSnapAt = now
		return
	}

	liveUsers := make(map[string]int)
	liveIPs := make(map[string]map[string]bool)
	nextPrev := make(map[string]protocol.TrafficCounter, len(payload.Connections))

	for _, conn := range payload.Connections {
		if conn.ID == "" {
			continue
		}
		cur := protocol.TrafficCounter{
			Up:   max(0, conn.Upload),
			Down: max(0, conn.Download),
		}
		nextPrev[conn.ID] = cur

		prev := s.prev[conn.ID]
		deltaUp := cur.Up - prev.Up
		if deltaUp < 0 {
			deltaUp = cur.Up
		}
		deltaDown := cur.Down - prev.Down
		if deltaDown < 0 {
			deltaDown = cur.Down
		}

		user := strings.TrimSpace(conn.Metadata.User)
		if user != "" {
			liveUsers[user]++
			if normIP := NormalizeClientIP(conn.Metadata.SourceIP); normIP != "" {
				if liveIPs[user] == nil {
					liveIPs[user] = make(map[string]bool)
				}
				liveIPs[user][normIP] = true
				if s.windowUserIPSet[user] == nil {
					s.windowUserIPSet[user] = make(map[string]bool)
				}
				s.windowUserIPSet[user][normIP] = true
			}
			if deltaUp > 0 || deltaDown > 0 {
				u := s.pending.Users[user]
				u.Up += deltaUp
				u.Down += deltaDown
				s.pending.Users[user] = u
			}
		}

		inboundTag := strings.TrimSpace(conn.Metadata.Inbound)
		if inboundTag == "" {
			inboundTag = strings.TrimSpace(conn.Metadata.InboundName)
		}
		if inboundTag != "" && (deltaUp > 0 || deltaDown > 0) {
			ib := s.pending.Inbounds[inboundTag]
			ib.Up += deltaUp
			ib.Down += deltaDown
			s.pending.Inbounds[inboundTag] = ib
			if user != "" {
				uiKey := user + "|" + inboundTag
				ui := s.pending.UserInbounds[uiKey]
				ui.Up += deltaUp
				ui.Down += deltaDown
				s.pending.UserInbounds[uiKey] = ui
			}
		}
	}

	s.prev = nextPrev
	if len(liveUsers) > 0 {
		s.liveUsers = liveUsers
	} else {
		s.liveUsers = nil
	}
	if len(liveIPs) > 0 {
		s.liveUserIPSet = liveIPs
	} else {
		s.liveUserIPSet = nil
	}
	s.lastSnapAt = now
}

func (s *SingboxTracker) drainLocked() (*protocol.TrafficReport, map[string]int, map[string][]string) {
	report := s.pending
	if report == nil || IsEmpty(report) {
		report = &protocol.TrafficReport{}
	}
	s.pending = newEmptyTrafficReport()

	var activeUsers map[string]int
	if len(s.liveUsers) > 0 {
		activeUsers = make(map[string]int, len(s.liveUsers))
		for user, cnt := range s.liveUsers {
			activeUsers[user] = cnt
		}
	}

	var userIPs map[string][]string
	if len(s.windowUserIPSet) > 0 {
		userIPs = make(map[string][]string, len(s.windowUserIPSet))
		for user, set := range s.windowUserIPSet {
			if len(set) == 0 {
				continue
			}
			list := make([]string, 0, len(set))
			for ip := range set {
				list = append(list, ip)
			}
			slices.Sort(list)
			userIPs[user] = list
		}
		if len(userIPs) == 0 {
			userIPs = nil
		}
	}

	nextWindowIPs := make(map[string]map[string]bool, len(s.liveUserIPSet))
	for user, set := range s.liveUserIPSet {
		cp := make(map[string]bool, len(set))
		for ip := range set {
			cp[ip] = true
		}
		nextWindowIPs[user] = cp
	}
	s.windowUserIPSet = nextWindowIPs

	return report, activeUsers, userIPs
}

// Reset clears cached connection state and pending deltas (called when sing-box stops).
func (s *SingboxTracker) Reset() {
	s.mu.Lock()
	clear(s.prev)
	s.pending = newEmptyTrafficReport()
	s.liveUsers = nil
	s.liveUserIPSet = nil
	s.windowUserIPSet = make(map[string]map[string]bool)
	s.lastSnapAt = time.Time{}
	s.mu.Unlock()
}

// RunStream maintains a persistent Clash API /connections WebSocket stream while isRunning() is true,
// continuously ingesting 250ms connection snapshots so short-lived connections are accounted for accurately.
func (s *SingboxTracker) RunStream(ctx context.Context, isRunning func() bool) {
	waitOrDone := func(d time.Duration) bool {
		t := time.NewTimer(d)
		defer t.Stop()
		select {
		case <-ctx.Done():
			return false
		case <-t.C:
			return true
		}
	}

	for {
		if ctx.Err() != nil {
			return
		}
		if isRunning != nil && !isRunning() {
			if !waitOrDone(500 * time.Millisecond) {
				return
			}
			continue
		}

		dialCtx, dialCancel := context.WithTimeout(ctx, 3*time.Second)
		conn, _, err := websocket.Dial(dialCtx, s.wsURL, nil)
		dialCancel()
		if err != nil {
			if !waitOrDone(1 * time.Second) {
				return
			}
			continue
		}
		conn.SetReadLimit(8 << 20)

		s.mu.Lock()
		s.streamActive = true
		s.mu.Unlock()

		for {
			if ctx.Err() != nil || (isRunning != nil && !isRunning()) {
				break
			}
			readCtx, readCancel := context.WithTimeout(ctx, 5*time.Second)
			_, data, err := conn.Read(readCtx)
			readCancel()
			if err != nil {
				break
			}
			var payload clashConnectionsResp
			if uErr := json.Unmarshal(data, &payload); uErr != nil {
				continue
			}
			s.mu.Lock()
			s.ingestSnapshotLocked(payload, time.Now())
			s.mu.Unlock()
		}

		_ = conn.CloseNow()
		s.mu.Lock()
		s.streamActive = false
		s.mu.Unlock()

		if !waitOrDone(500 * time.Millisecond) {
			return
		}
	}
}

// PollWithIPs drains accumulated deltas from the active WebSocket stream (or falls back to HTTP GET /connections
// when the stream is not active/fresh), returning the delta TrafficReport, active connection count per user,
// and normalized unique active client IPs per user.
func (s *SingboxTracker) PollWithIPs(ctx context.Context) (*protocol.TrafficReport, map[string]int, map[string][]string, error) {
	s.mu.Lock()
	if s.streamActive && !s.lastSnapAt.IsZero() && time.Since(s.lastSnapAt) <= singboxStreamFreshWindow {
		rep, users, ips := s.drainLocked()
		s.mu.Unlock()
		return rep, users, ips, nil
	}
	s.mu.Unlock()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.baseURL+"/connections", nil)
	if err != nil {
		return nil, nil, nil, err
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, nil, nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4<<10))
		return nil, nil, nil, fmt.Errorf("sing-box clash_api /connections HTTP %d", resp.StatusCode)
	}

	var payload clashConnectionsResp
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&payload); err != nil {
		return nil, nil, nil, fmt.Errorf("decode sing-box connections: %w", err)
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4<<10))

	s.mu.Lock()
	s.ingestSnapshotLocked(payload, time.Now())
	rep, users, ips := s.drainLocked()
	s.mu.Unlock()
	return rep, users, ips, nil
}

// KickUserConnections lists active connections from sing-box Clash API and closes those belonging to email.
func (s *SingboxTracker) KickUserConnections(ctx context.Context, email string) (int, error) {
	target := strings.TrimSpace(email)
	if target == "" {
		return 0, nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.baseURL+"/connections", nil)
	if err != nil {
		return 0, err
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4<<10))
		return 0, fmt.Errorf("sing-box clash_api /connections HTTP %d", resp.StatusCode)
	}
	var payload clashConnectionsResp
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&payload); err != nil {
		return 0, fmt.Errorf("decode sing-box connections: %w", err)
	}
	closed := 0
	for _, conn := range payload.Connections {
		if conn.ID == "" || !strings.EqualFold(strings.TrimSpace(conn.Metadata.User), target) {
			continue
		}
		delReq, err := http.NewRequestWithContext(ctx, http.MethodDelete, s.baseURL+"/connections/"+url.PathEscape(conn.ID), nil)
		if err != nil {
			continue
		}
		delResp, err := s.client.Do(delReq)
		if err != nil {
			continue
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(delResp.Body, 4<<10))
		_ = delResp.Body.Close()
		if delResp.StatusCode >= 200 && delResp.StatusCode < 300 {
			closed++
		}
	}
	return closed, nil
}
