package agent

import (
	"context"
	"net/http"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/notify"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
)

// NotifyConfig returns a copy of the current Master Agent alert configuration.
func (s *MasterServer) NotifyConfig() notify.Config {
	if s == nil {
		return notify.DefaultConfig()
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.state.Notify == nil {
		return notify.DefaultConfig()
	}
	return *s.state.Notify
}

// SyncNotifyConfig updates and persists Master Agent alert settings atomically.
func (s *MasterServer) SyncNotifyConfig(cfg notify.Config) error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	prevPtr := s.state.Notify
	var prevVal notify.Config
	hadPrev := prevPtr != nil
	if hadPrev {
		prevVal = *prevPtr
	}
	next := cfg
	s.state.Notify = &next
	s.markDirtyTablesLocked(tableKVConfig)
	err := s.saveStateLocked()
	if err != nil {
		if hadPrev {
			restored := prevVal
			s.state.Notify = &restored
		} else {
			s.state.Notify = nil
		}
		s.mu.Unlock()
		return err
	}
	s.mu.Unlock()
	return nil
}

func (s *MasterServer) dispatchAlertAsync(eventKey, eventType, title, body string) {
	s.mu.RLock()
	if s.closed || s.state.Notify == nil || !s.state.Notify.Enabled {
		s.mu.RUnlock()
		return
	}
	cfgCopy := *s.state.Notify
	s.mu.RUnlock()

	if !s.notifier.CanSend(&cfgCopy, eventKey, eventType) {
		return
	}

	s.mu.RLock()
	_ = s.launchBackgroundTaskLocked(12*time.Second, func(ctx context.Context) {
		_ = s.notifier.Send(ctx, &cfgCopy, eventKey, eventType, title, body)
	})
	s.mu.RUnlock()
}

func (s *MasterServer) handleWorkerNetDiag(w http.ResponseWriter, r *http.Request, workerID string) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	s.mu.RLock()
	wk, exists := s.state.Workers[workerID]
	if !exists {
		s.mu.RUnlock()
		writeError(w, http.StatusNotFound, "worker not found")
		return
	}
	var latest *protocol.NetDiagReport
	if wk.NetDiag != nil {
		cp := *wk.NetDiag
		cp.Results = append([]protocol.NetDiagItem(nil), wk.NetDiag.Results...)
		latest = &cp
	}
	diagHist := append([]protocol.NetDiagHistoryPoint(nil), s.state.NetDiagHistory[workerID]...)
	trafficHist := append([]protocol.TrafficBucket(nil), s.state.TrafficHistory[workerID]...)
	workerName := wk.Name
	s.mu.RUnlock()

	writeJSON(w, http.StatusOK, map[string]any{
		"success":        true,
		"workerId":       workerID,
		"workerName":     workerName,
		"latest":         latest,
		"history":        diagHist,
		"trafficHistory": trafficHist,
	})
}
