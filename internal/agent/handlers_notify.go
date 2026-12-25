package agent

import (
	"context"
	"net/http"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/netdiag"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/notify"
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

func parseNetDiagWindowHours(raw string) int {
	switch raw {
	case "1":
		return 1
	case "6":
		return 6
	case "12":
		return 12
	case "24":
		return 24
	default:
		return 0
	}
}

func (s *MasterServer) handleWorkerNetDiag(w http.ResponseWriter, r *http.Request, workerID string) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	windowHours := parseNetDiagWindowHours(r.URL.Query().Get("hours"))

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
	allHist := s.state.NetDiagHistory[workerID]
	var diagHist []protocol.NetDiagHistoryPoint
	if windowHours > 0 && len(allHist) > 0 {
		cutoff := time.Now().UTC().Add(-time.Duration(windowHours) * time.Hour)
		diagHist = make([]protocol.NetDiagHistoryPoint, 0, len(allHist))
		for _, pt := range allHist {
			if ts, err := time.Parse(time.RFC3339, pt.TestedAt); err == nil && ts.Before(cutoff) {
				continue
			}
			diagHist = append(diagHist, pt)
		}
	} else {
		diagHist = append([]protocol.NetDiagHistoryPoint(nil), allHist...)
	}
	trafficHist := append([]protocol.TrafficBucket(nil), s.state.TrafficHistory[workerID]...)
	targets, isCustom := s.effectiveNetDiagTargetsLocked()
	workerName := wk.Name
	s.mu.RUnlock()

	writeJSON(w, http.StatusOK, map[string]any{
		"success":         true,
		"workerId":        workerID,
		"workerName":      workerName,
		"latest":          latest,
		"history":         diagHist,
		"trafficHistory":  trafficHist,
		"targets":         targets,
		"isCustomTargets": isCustom,
		"defaultTargets":  netdiag.DefaultTargets(),
	})
}

func (s *MasterServer) handleNetDiagConfig(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		s.mu.RLock()
		targets, isCustom := s.effectiveNetDiagTargetsLocked()
		s.mu.RUnlock()
		writeJSON(w, http.StatusOK, map[string]any{
			"success":        true,
			"targets":        targets,
			"isCustom":       isCustom,
			"defaultTargets": netdiag.DefaultTargets(),
		})
	case http.MethodPut:
		var req protocol.NetDiagConfig
		if !decodeJSON(w, r, &req) {
			return
		}
		norm, err := netdiag.NormalizeTargets(req.Targets)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		s.mu.Lock()
		if len(norm) == 0 {
			s.state.NetDiagConfig = nil
		} else {
			s.state.NetDiagConfig = &protocol.NetDiagConfig{Targets: norm}
		}
		s.markDirtyTablesLocked(tableKVConfig)
		if err := s.saveStateLocked(); err != nil {
			s.mu.Unlock()
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		effectiveTargets, isCustom := s.effectiveNetDiagTargetsLocked()
		s.mu.Unlock()

		s.broadcastNetDiagConfig()
		s.publishPanelEvent(panelTopicWorkers)
		writeJSON(w, http.StatusOK, map[string]any{
			"success":        true,
			"targets":        effectiveTargets,
			"isCustom":       isCustom,
			"defaultTargets": netdiag.DefaultTargets(),
		})
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}
