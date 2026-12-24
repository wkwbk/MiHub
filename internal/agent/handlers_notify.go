package agent

import (
	"context"
	"net/http"
	"time"

	"github.com/wkwbk/MiHub/internal/notify"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
)

// SetNotifyConfigProvider attaches a single-source-of-truth provider (e.g., settings['main'].notifications)
// so MasterServer reads live notification settings directly without duplicating them in agent_kv_config.
func (s *MasterServer) SetNotifyConfigProvider(fn func() notify.Config) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.notifyConfigProvider = fn
	s.mu.Unlock()
}

// NotifyConfig returns a copy of the current Master Agent alert configuration.
func (s *MasterServer) NotifyConfig() notify.Config {
	if s == nil {
		return notify.DefaultConfig()
	}
	s.mu.RLock()
	provider := s.notifyConfigProvider
	var cfgCopy notify.Config
	hasFallback := false
	if provider == nil && s.state.Notify != nil {
		cfgCopy = *s.state.Notify
		hasFallback = true
	}
	s.mu.RUnlock()
	if provider != nil {
		return provider()
	}
	if hasFallback {
		return cfgCopy
	}
	return notify.DefaultConfig()
}

// SyncNotifyConfig updates and persists Master Agent alert settings atomically.
// When a single-source-of-truth notifyConfigProvider is attached, the push/sync is a no-op.
func (s *MasterServer) SyncNotifyConfig(cfg notify.Config) error {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	hasProvider := s.notifyConfigProvider != nil
	s.mu.RUnlock()
	if hasProvider {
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
	if s.closed {
		s.mu.RUnlock()
		return
	}
	provider := s.notifyConfigProvider
	var cfgCopy notify.Config
	if provider == nil {
		if s.state.Notify == nil || !s.state.Notify.Enabled {
			s.mu.RUnlock()
			return
		}
		cfgCopy = *s.state.Notify
	}
	s.mu.RUnlock()

	if provider != nil {
		cfgCopy = provider()
		if !cfgCopy.Enabled {
			return
		}
	}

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
