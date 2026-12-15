package stats

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/netutil"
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

// SingboxTracker polls sing-box's Clash API /connections endpoint to derive incremental
// inbound/user traffic deltas and live active connection counts per user.
type SingboxTracker struct {
	mu      sync.Mutex
	baseURL string
	client  *http.Client
	prev    map[string]protocol.TrafficCounter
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
	return &SingboxTracker{
		baseURL: addr,
		client:  netutil.NewPooledHTTPClient(3 * time.Second),
		prev:    make(map[string]protocol.TrafficCounter),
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

// PollWithIPs fetches /connections from sing-box, computes incremental traffic since the previous poll,
// and returns the delta TrafficReport, active connection count per user, and normalized unique active client IPs per user.
func (s *SingboxTracker) PollWithIPs(ctx context.Context) (*protocol.TrafficReport, map[string]int, map[string][]string, error) {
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

	if len(payload.Connections) == 0 {
		s.mu.Lock()
		if len(s.prev) > 0 {
			clear(s.prev)
		}
		s.mu.Unlock()
		return &protocol.TrafficReport{}, nil, nil, nil
	}

	report := &protocol.TrafficReport{
		Users:        make(map[string]protocol.TrafficCounter),
		Inbounds:     make(map[string]protocol.TrafficCounter),
		UserInbounds: make(map[string]protocol.TrafficCounter),
	}
	activeUsers := make(map[string]int)
	userIPSet := make(map[string]map[string]bool)
	nextPrev := make(map[string]protocol.TrafficCounter, len(payload.Connections))

	s.mu.Lock()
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
			activeUsers[user]++
			if normIP := NormalizeClientIP(conn.Metadata.SourceIP); normIP != "" {
				if userIPSet[user] == nil {
					userIPSet[user] = make(map[string]bool)
				}
				userIPSet[user][normIP] = true
			}
			if deltaUp > 0 || deltaDown > 0 {
				u := report.Users[user]
				u.Up += deltaUp
				u.Down += deltaDown
				report.Users[user] = u
			}
		}

		inboundTag := strings.TrimSpace(conn.Metadata.Inbound)
		if inboundTag == "" {
			inboundTag = strings.TrimSpace(conn.Metadata.InboundName)
		}
		if inboundTag != "" && (deltaUp > 0 || deltaDown > 0) {
			ib := report.Inbounds[inboundTag]
			ib.Up += deltaUp
			ib.Down += deltaDown
			report.Inbounds[inboundTag] = ib
			if user != "" {
				uiKey := user + "|" + inboundTag
				ui := report.UserInbounds[uiKey]
				ui.Up += deltaUp
				ui.Down += deltaDown
				report.UserInbounds[uiKey] = ui
			}
		}
	}
	s.prev = nextPrev
	s.mu.Unlock()

	var userIPs map[string][]string
	if len(userIPSet) > 0 {
		userIPs = make(map[string][]string, len(userIPSet))
		for user, set := range userIPSet {
			list := make([]string, 0, len(set))
			for ip := range set {
				list = append(list, ip)
			}
			userIPs[user] = list
		}
	}

	return report, activeUsers, userIPs, nil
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
