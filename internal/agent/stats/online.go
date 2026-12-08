package stats

import (
	"strings"
	"sync"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
)

// OnlineTracker merges active connection counts (sing-box) and recent traffic deltas (Xray)
// using a short grace window so idle-but-connected users remain marked online between polls.
type OnlineTracker struct {
	mu         sync.Mutex
	grace      time.Duration
	lastSeen   map[string]time.Time
	liveCounts map[string]int
}

// NewOnlineTracker builds an OnlineTracker with the given grace window (defaults to 60s).
func NewOnlineTracker(grace time.Duration) *OnlineTracker {
	if grace <= 0 {
		grace = 60 * time.Second
	}
	return &OnlineTracker{
		grace:      grace,
		lastSeen:   make(map[string]time.Time),
		liveCounts: make(map[string]int),
	}
}

// RecordTrafficUsers marks any user with non-zero traffic delta as seen at now.
func (o *OnlineTracker) RecordTrafficUsers(rep *protocol.TrafficReport, now time.Time) {
	if rep == nil || len(rep.Users) == 0 {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	for email, c := range rep.Users {
		name := strings.TrimSpace(email)
		if name == "" {
			continue
		}
		if c.Up > 0 || c.Down > 0 {
			o.lastSeen[name] = now
		}
	}
}

// SetLiveCounts replaces live connection counts (e.g. from sing-box /connections) and refreshes lastSeen.
func (o *OnlineTracker) SetLiveCounts(counts map[string]int, now time.Time) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if len(counts) == 0 {
		if len(o.liveCounts) > 0 {
			clear(o.liveCounts)
		}
		return
	}
	next := make(map[string]int, len(counts))
	for user, count := range counts {
		name := strings.TrimSpace(user)
		if name == "" || count <= 0 {
			continue
		}
		next[name] = count
		o.lastSeen[name] = now
	}
	o.liveCounts = next
}

// Snapshot prunes expired users beyond grace and returns active user -> weight (>=1), or nil if empty.
func (o *OnlineTracker) Snapshot(now time.Time) map[string]int {
	o.mu.Lock()
	defer o.mu.Unlock()

	for user, ts := range o.lastSeen {
		if now.Sub(ts) > o.grace {
			delete(o.lastSeen, user)
		}
	}

	if len(o.lastSeen) == 0 && len(o.liveCounts) == 0 {
		return nil
	}

	out := make(map[string]int, len(o.lastSeen)+len(o.liveCounts))
	for user := range o.lastSeen {
		out[user] = 1
	}
	for user, count := range o.liveCounts {
		if count > out[user] {
			out[user] = count
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
