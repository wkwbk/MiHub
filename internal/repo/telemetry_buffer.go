package repo

import (
	"strings"
	"sync"
)

type telemetryBuffer struct {
	mu              sync.Mutex
	pendingUserUses map[string]PendingSubUserUsage
}

func (b *telemetryBuffer) RecordSubUserUse(in ConsumeSubUserInput) {
	userID := strings.TrimSpace(in.UserID)
	if userID == "" {
		return
	}
	ua := strings.TrimSpace(in.UserAgent)
	if len(ua) > 256 {
		ua = ua[:256]
	}
	ip := strings.TrimSpace(in.ClientIP)
	nowMs := in.NowMs

	b.mu.Lock()
	if b.pendingUserUses == nil {
		b.pendingUserUses = make(map[string]PendingSubUserUsage)
	}
	cur := b.pendingUserUses[userID]
	cur.Delta++
	if nowMs >= cur.LastUsedAt {
		cur.LastUsedAt = nowMs
		if ip != "" {
			cur.LastIP = ip
		}
		if ua != "" {
			cur.LastUA = ua
		}
	}
	b.pendingUserUses[userID] = cur
	b.mu.Unlock()
}

func (b *telemetryBuffer) Swap() map[string]PendingSubUserUsage {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.pendingUserUses) == 0 {
		return nil
	}
	batch := b.pendingUserUses
	b.pendingUserUses = make(map[string]PendingSubUserUsage)
	return batch
}

func (b *telemetryBuffer) Requeue(batch map[string]PendingSubUserUsage) {
	if len(batch) == 0 {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.pendingUserUses == nil {
		b.pendingUserUses = make(map[string]PendingSubUserUsage)
	}
	for id, u := range batch {
		cur := b.pendingUserUses[id]
		cur.Delta += u.Delta
		if u.LastUsedAt > cur.LastUsedAt {
			cur.LastUsedAt = u.LastUsedAt
			if u.LastIP != "" {
				cur.LastIP = u.LastIP
			}
			if u.LastUA != "" {
				cur.LastUA = u.LastUA
			}
		} else {
			if cur.LastIP == "" && u.LastIP != "" {
				cur.LastIP = u.LastIP
			}
			if cur.LastUA == "" && u.LastUA != "" {
				cur.LastUA = u.LastUA
			}
		}
		b.pendingUserUses[id] = cur
	}
}

func (b *telemetryBuffer) SubUserDelta(userID string) (PendingSubUserUsage, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	u, ok := b.pendingUserUses[userID]
	return u, ok
}

func (b *telemetryBuffer) ClearSubUserUses(userIDs ...string) {
	if len(userIDs) == 0 {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, id := range userIDs {
		delete(b.pendingUserUses, strings.TrimSpace(id))
	}
}

func (b *telemetryBuffer) Clear() {
	b.mu.Lock()
	defer b.mu.Unlock()
	clear(b.pendingUserUses)
}
