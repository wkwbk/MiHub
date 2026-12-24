package repo

import (
	"strings"
	"sync"
)

type telemetryBuffer struct {
	mu               sync.Mutex
	pendingDownloads map[string]int64
	pendingShareUses map[string]PendingShareUsage
}

func (b *telemetryBuffer) RecordDownload(profileID string) {
	id := strings.TrimSpace(profileID)
	if id == "" {
		return
	}
	b.mu.Lock()
	if b.pendingDownloads == nil {
		b.pendingDownloads = make(map[string]int64)
	}
	b.pendingDownloads[id]++
	b.mu.Unlock()
}

func (b *telemetryBuffer) RecordShareUse(in ConsumeShareInput) {
	shareID := strings.TrimSpace(in.ShareID)
	if shareID == "" {
		return
	}
	ua := strings.TrimSpace(in.UserAgent)
	if len(ua) > 256 {
		ua = ua[:256]
	}
	ip := strings.TrimSpace(in.ClientIP)
	nowMs := in.NowMs

	b.mu.Lock()
	if b.pendingShareUses == nil {
		b.pendingShareUses = make(map[string]PendingShareUsage)
	}
	cur := b.pendingShareUses[shareID]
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
	b.pendingShareUses[shareID] = cur
	b.mu.Unlock()
}

func (b *telemetryBuffer) Swap() (map[string]int64, map[string]PendingShareUsage) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.pendingDownloads) == 0 && len(b.pendingShareUses) == 0 {
		return nil, nil
	}
	dlBatch := b.pendingDownloads
	shBatch := b.pendingShareUses
	b.pendingDownloads = make(map[string]int64)
	b.pendingShareUses = make(map[string]PendingShareUsage)
	return dlBatch, shBatch
}

func (b *telemetryBuffer) Requeue(dlBatch map[string]int64, shBatch map[string]PendingShareUsage) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.pendingDownloads == nil {
		b.pendingDownloads = make(map[string]int64)
	}
	if b.pendingShareUses == nil {
		b.pendingShareUses = make(map[string]PendingShareUsage)
	}
	for id, delta := range dlBatch {
		b.pendingDownloads[id] += delta
	}
	for id, u := range shBatch {
		cur := b.pendingShareUses[id]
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
		b.pendingShareUses[id] = cur
	}
}

func (b *telemetryBuffer) DownloadDelta(profileID string) int64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.pendingDownloads[profileID]
}

func (b *telemetryBuffer) ShareDelta(shareID string) (PendingShareUsage, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	u, ok := b.pendingShareUses[shareID]
	return u, ok
}

func (b *telemetryBuffer) ClearDownloads(profileIDs ...string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(profileIDs) == 0 {
		clear(b.pendingDownloads)
		return
	}
	for _, id := range profileIDs {
		delete(b.pendingDownloads, strings.TrimSpace(id))
	}
}

func (b *telemetryBuffer) ClearShareUses(shareIDs ...string) {
	if len(shareIDs) == 0 {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, id := range shareIDs {
		delete(b.pendingShareUses, strings.TrimSpace(id))
	}
}

func (b *telemetryBuffer) Clear() {
	b.mu.Lock()
	defer b.mu.Unlock()
	clear(b.pendingDownloads)
	clear(b.pendingShareUses)
}
