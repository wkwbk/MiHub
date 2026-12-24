package agent

import (
	"strings"
	"sync"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/logging"
)

// workerLogStore buffers bounded redacted worker logs, on-demand demand windows, and HTTP waiters under a leaf mutex.
type workerLogStore struct {
	mu          sync.Mutex
	logs        map[string][]string
	updatedAt   map[string]time.Time
	wantedUntil map[string]time.Time
	waiters     map[string][]chan struct{}
}

func (w *workerLogStore) Store(workerID string, rawLines []string, now time.Time) int {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.logs == nil {
		w.logs = make(map[string][]string)
	}
	if w.updatedAt == nil {
		w.updatedAt = make(map[string]time.Time)
	}
	start := 0
	if len(rawLines) > maxWorkerLogLines {
		start = len(rawLines) - maxWorkerLogLines
	}
	lines := make([]string, 0, len(rawLines[start:]))
	for _, line := range rawLines[start:] {
		cleaned := logging.ScrubText(line, false, 2000)
		if strings.TrimSpace(cleaned) != "" {
			lines = append(lines, cleaned)
		}
	}
	w.logs[workerID] = lines
	w.updatedAt[workerID] = now
	if waiters := w.waiters[workerID]; len(waiters) > 0 {
		for _, ch := range waiters {
			close(ch)
		}
		delete(w.waiters, workerID)
	}
	return len(lines)
}

func (w *workerLogStore) MarkWantedAndMaybeWait(workerID string, now time.Time, isOnline, forceRefresh bool) (chan struct{}, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.wantedUntil == nil {
		w.wantedUntil = make(map[string]time.Time)
	}
	w.wantedUntil[workerID] = now.Add(workerLogDemandWindow)
	updatedAt := w.updatedAt[workerID]
	needWait := isOnline && (forceRefresh || len(w.logs[workerID]) == 0 || updatedAt.IsZero() || now.Sub(updatedAt) > workerLogFreshThreshold)
	if !needWait {
		return nil, false
	}
	if w.waiters == nil {
		w.waiters = make(map[string][]chan struct{})
	}
	ch := make(chan struct{})
	w.waiters[workerID] = append(w.waiters[workerID], ch)
	return ch, true
}

func (w *workerLogStore) RemoveWaiter(workerID string, target chan struct{}) {
	w.mu.Lock()
	defer w.mu.Unlock()
	list := w.waiters[workerID]
	for i, ch := range list {
		if ch == target {
			w.waiters[workerID] = append(list[:i], list[i+1:]...)
			break
		}
	}
	if len(w.waiters[workerID]) == 0 {
		delete(w.waiters, workerID)
	}
}

func (w *workerLogStore) Snapshot(workerID string) ([]string, time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()
	raw := w.logs[workerID]
	lines := make([]string, len(raw))
	copy(lines, raw)
	return lines, w.updatedAt[workerID]
}

func (w *workerLogStore) ShouldRequestOnHeartbeat(workerID string, now time.Time) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	until := w.wantedUntil[workerID]
	if until.IsZero() || !now.Before(until) {
		return false
	}
	updatedAt := w.updatedAt[workerID]
	return updatedAt.IsZero() || now.Sub(updatedAt) > workerLogFreshThreshold
}

func (w *workerLogStore) IsWanted(workerID string, now time.Time) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	until := w.wantedUntil[workerID]
	return !until.IsZero() && now.Before(until)
}

func (w *workerLogStore) HasLogs(workerID string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(w.logs[workerID]) > 0
}

func (w *workerLogStore) Delete(workerID string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(w.logs, workerID)
	delete(w.updatedAt, workerID)
	delete(w.wantedUntil, workerID)
	for _, ch := range w.waiters[workerID] {
		close(ch)
	}
	delete(w.waiters, workerID)
}

func (w *workerLogStore) PruneExcept(valid map[string]*protocol.WorkerInfo) {
	w.mu.Lock()
	defer w.mu.Unlock()
	pruneWorkerMap(w.logs, valid)
	pruneWorkerMap(w.updatedAt, valid)
	pruneWorkerMap(w.wantedUntil, valid)
	for wid, waiters := range w.waiters {
		if valid[wid] == nil {
			for _, ch := range waiters {
				close(ch)
			}
			delete(w.waiters, wid)
		}
	}
}
