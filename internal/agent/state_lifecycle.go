package agent

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/cores"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/agent/xraycfg"
	"github.com/wkwbk/MiHub/internal/logging"
	"github.com/wkwbk/MiHub/internal/notify"
)

func (s *MasterServer) workerActiveSignatureLocked(workerID string, nowMs int64) string {
	parts := make([]string, 0)
	for _, ib := range s.state.Inbounds {
		if ib == nil || ib.WorkerID != workerID || !protocol.InboundActive(*ib, nowMs) {
			continue
		}
		if xraycfg.IsClientlessProtocol(ib.Protocol) {
			parts = append(parts, ib.ID+":standalone")
			continue
		}
		if isInternalRelayInbound(ib) {
			for _, c := range ib.Clients {
				if xraycfg.IsClientActive(c, nowMs) {
					parts = append(parts, ib.ID+":"+c.ID)
				}
			}
			continue
		}
		authIDs := s.authorizedUserIDsForInboundLocked(ib, nowMs)
		for uid := range authIDs {
			u := s.state.Users[uid]
			if u == nil || !u.Enable || (u.ExpiryTime > 0 && u.ExpiryTime <= nowMs) || u.QuotaDisabled || (u.TotalGB > 0 && u.Up+u.Down >= u.TotalGB) {
				continue
			}
			parts = append(parts, ib.ID+":"+u.ID)
		}
	}
	slices.Sort(parts)
	return strings.Join(parts, ",")
}

func (s *MasterServer) refreshAllSnapshotsLocked(nowMs int64) {
	for id := range s.state.Workers {
		s.activeSnapshot[id] = s.workerActiveSignatureLocked(id, nowMs)
	}
}

func shouldAutoResetAt(resetDay int, lastResetAt int64, now time.Time) bool {
	if resetDay < 1 || resetDay > 28 {
		return false
	}
	boundary := time.Date(now.Year(), now.Month(), resetDay, 0, 0, 0, 0, now.Location())
	if now.Before(boundary) {
		return false
	}
	if lastResetAt > 0 && !boundary.After(time.UnixMilli(lastResetAt)) {
		return false
	}
	return true
}

// ShouldAutoResetUser reports whether a global user with a configured monthly ResetDay (1..28)
// has crossed the current month's reset boundary without having been reset yet.
func ShouldAutoResetUser(u protocol.UserSpec, now time.Time) bool {
	return shouldAutoResetAt(u.ResetDay, u.LastResetAt, now)
}

func shouldAutoResetInbound(ib *protocol.InboundSpec, now time.Time) bool {
	if ib == nil {
		return false
	}
	mode := strings.ToLower(strings.TrimSpace(ib.TrafficReset))
	if mode == "" || mode == "never" {
		return false
	}
	var boundary time.Time
	switch mode {
	case "daily":
		boundary = time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	case "weekly":
		offset := (int(now.Weekday()) + 6) % 7 // Monday = 0
		dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
		boundary = dayStart.AddDate(0, 0, -offset)
	case "monthly":
		boundary = time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	default:
		return false
	}
	if ib.LastTrafficResetAt > 0 && !boundary.After(time.UnixMilli(ib.LastTrafficResetAt)) {
		return false
	}
	return true
}

func (s *MasterServer) runLifecycleTickLocked(now time.Time) bool {
	nowMs := now.UnixMilli()
	changed := false
	type pendingAlert struct {
		key, eventType, title, body string
	}
	var alerts []pendingAlert
	bumpedWorkers := make(map[string]bool)

	for _, ib := range s.state.Inbounds {
		if shouldAutoResetInbound(ib, now) {
			wasQuotaExhausted := ib.TotalGB > 0 && (ib.Up+ib.Down) >= ib.TotalGB
			ib.Up = 0
			ib.Down = 0
			ib.LastTrafficResetAt = nowMs
			changed = true
			if wasQuotaExhausted && ib.WorkerID != "" {
				bumpedWorkers[ib.WorkerID] = true
			}
			logging.Module("api").Info("inbound traffic auto-reset", "op", "inbound.auto_reset", "inbound_id", ib.ID, "cycle", ib.TrafficReset)
		}
		if ib != nil && ib.Enabled && ib.ExpiryTime > 0 && ib.ExpiryTime <= nowMs {
			ib.Enabled = false
			changed = true
			if ib.WorkerID != "" {
				bumpedWorkers[ib.WorkerID] = true
			}
			logging.Module("api").Info("inbound expired and disabled", "op", "inbound.auto_expire", "inbound_id", ib.ID)
		}
	}

	for workerID, wk := range s.state.Workers {
		isOnline := s.isWorkerOnlineLocked(workerID)
		if wasOnline, seen := s.workerWasOnline[workerID]; seen && wasOnline && !isOnline {
			if wk.LastSeen.IsZero() || now.Sub(wk.LastSeen) > 30*time.Second {
				alerts = append(alerts, pendingAlert{
					key:       "offline:" + workerID,
					eventType: "worker_offline",
					title:     fmt.Sprintf("主机离线告警 · %s", wk.Name),
					body:      fmt.Sprintf("Worker %s (%s) 连接已断开且超过 30 秒未恢复。", wk.Name, wk.PublicHost),
				})
			}
		}
		if isOnline || wk.LastSeen.IsZero() || now.Sub(wk.LastSeen) > 30*time.Second {
			s.workerWasOnline[workerID] = isOnline
		}
		for _, cert := range wk.Certs {
			if cert.DaysLeft >= 0 && cert.DaysLeft <= 7 {
				alerts = append(alerts, pendingAlert{
					key:       fmt.Sprintf("cert:%s:%s", workerID, cert.Domain),
					eventType: "cert_expiring",
					title:     fmt.Sprintf("TLS 证书临期 · %s", cert.Domain),
					body:      fmt.Sprintf("主机 %s 上的证书 %s 剩余有效期 %d 天，请检查自动续签。", wk.Name, cert.Domain, cert.DaysLeft),
				})
			}
		}
	}

	for _, u := range s.state.Users {
		if u == nil {
			continue
		}
		userBumped := false
		if ShouldAutoResetUser(*u, now) {
			u.Up = 0
			u.Down = 0
			u.LastResetAt = nowMs
			changed = true
			logging.Module("api").Info("user traffic auto-reset", "op", "user.auto_reset", "email", u.Email, "reset_day", u.ResetDay)
			if !u.Enable && u.QuotaDisabled && (u.ExpiryTime == 0 || u.ExpiryTime > nowMs) {
				u.Enable = true
				u.QuotaDisabled = false
				userBumped = true
				logging.Module("api").Info("user auto-reenabled after reset", "op", "user.auto_reenable", "email", u.Email)
			}
		}
		if u.Enable && u.ExpiryTime > 0 && u.ExpiryTime <= nowMs {
			u.Enable = false
			userBumped = true
			logging.Module("api").Info("user expired and disabled", "op", "user.auto_expire", "email", u.Email)
		}
		if userBumped {
			for _, ibID := range s.userAuthorizedInboundIDsLocked(u) {
				if ib := s.state.Inbounds[ibID]; ib != nil && ib.WorkerID != "" {
					bumpedWorkers[ib.WorkerID] = true
				}
			}
		}
	}

	for workerID := range s.state.Workers {
		sig := s.workerActiveSignatureLocked(workerID, nowMs)
		prev, existed := s.activeSnapshot[workerID]
		if bumpedWorkers[workerID] || (existed && prev != sig) {
			s.state.Versions[workerID]++
			changed = true
			logging.Module("worker").Info("worker config version bumped", "op", "worker.version_bump", "worker_id", workerID, "version", s.state.Versions[workerID])
		}
		s.activeSnapshot[workerID] = sig
	}
	if changed {
		s.markDirtyTablesLocked(tableInbounds | tableUsers | tableWorkerState)
		if err := s.saveStateLocked(); err != nil {
			logging.Module("system").Warn("lifecycle state save failed", "op", "lifecycle.save_state", "err", err.Error())
		}
	}
	if len(alerts) > 0 {
		provider := s.notifyConfigProvider
		var fallbackCopy *notify.Config
		if provider == nil && s.state.Notify != nil && s.state.Notify.Enabled {
			cp := *s.state.Notify
			fallbackCopy = &cp
		}
		if provider != nil || fallbackCopy != nil {
			for _, al := range alerts {
				a := al
				s.launchBackgroundTaskLocked(12*time.Second, func(ctx context.Context) {
					var cfg notify.Config
					if provider != nil {
						cfg = provider()
					} else if fallbackCopy != nil {
						cfg = *fallbackCopy
					}
					if !cfg.Enabled {
						return
					}
					_ = s.notifier.Send(ctx, &cfg, a.key, a.eventType, a.title, a.body)
				})
			}
		}
	}
	return changed
}

// launchBackgroundTaskLocked tracks a detached task under s.bgWG bound to s.hub.context().
// Callers MUST hold s.mu.Lock() or s.mu.RLock() so s.closed and s.bgWG.Add(1) synchronize with Close().
func (s *MasterServer) launchBackgroundTaskLocked(timeout time.Duration, fn func(ctx context.Context)) bool {
	if s.closed || fn == nil {
		return false
	}
	parent := s.hub.context()
	s.bgWG.Add(1)
	go func() {
		defer s.bgWG.Done()
		var ctx context.Context
		var cancel context.CancelFunc
		if timeout > 0 {
			ctx, cancel = context.WithTimeout(parent, timeout)
		} else {
			ctx, cancel = context.WithCancel(parent)
		}
		defer cancel()
		fn(ctx)
	}()
	return true
}

// StartWatchers launches background lifecycle, certificate renewal, and throttled worker telemetry flush loops.
func (s *MasterServer) StartWatchers(ctx context.Context) {
	watchCtx, cancel := context.WithCancel(ctx)
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		cancel()
		return
	}
	if s.watcherCancel != nil {
		s.watcherCancel()
	}
	s.watcherCancel = cancel
	s.watcherWG.Add(3)
	s.mu.Unlock()
	go func() {
		defer s.watcherWG.Done()
		ticker := time.NewTicker(1 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-watchCtx.Done():
				return
			case <-ticker.C:
				s.mu.Lock()
				s.runLifecycleTickLocked(time.Now())
				s.mu.Unlock()
			}
		}
	}()

	go func() {
		defer s.watcherWG.Done()
		ticker := time.NewTicker(12 * time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-watchCtx.Done():
				return
			case <-ticker.C:
				s.renewDueMasterCerts(watchCtx)
			}
		}
	}()

	go func() {
		defer s.watcherWG.Done()
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-watchCtx.Done():
				return
			case <-ticker.C:
				if err := s.flushDirtyWorkers(); err != nil {
					logging.Module("worker").Warn("flush dirty workers failed", "op", "worker.flush_dirty", "err", err.Error())
				}
			}
		}
	}()

	s.reconcileDialWorkers()
}

// Close stops active WebSocket sessions, Dial loops, background watchers, flushes pending telemetry, and closes owned DB resources.
func (s *MasterServer) Close() error {
	var closeErr error
	s.closeOnce.Do(func() {
		s.StopPanelEvents()
		s.mu.Lock()
		s.closed = true
		watcherCancel := s.watcherCancel
		s.watcherCancel = nil
		s.mu.Unlock()

		s.hub.closeAll()

		if watcherCancel != nil {
			watcherCancel()
		}
		s.watcherWG.Wait()
		s.bgWG.Wait()
		if err := s.flushDirtyWorkers(); err != nil {
			closeErr = err
		}
		if s.ownsDB && s.store != nil {
			if err := s.store.Close(); err != nil && closeErr == nil {
				closeErr = err
			}
		}
	})
	return closeErr
}

func (s *MasterServer) hydrateOnlineStateLocked(ib *protocol.InboundSpec, now time.Time) {
	if ib == nil {
		return
	}
	ib.OnlineCount = 0
	_, exists := s.state.Workers[ib.WorkerID]
	workerOnline := exists && s.isWorkerOnlineLocked(ib.WorkerID)
	onlineMap := s.workerOnlineUsers[ib.WorkerID]
	for i := range ib.Clients {
		key := ib.Clients[i].EffectiveTelemetryKey()
		isOnline := workerOnline && key != "" && onlineMap[key] > 0
		ib.Clients[i].Online = isOnline
		if isOnline {
			ib.OnlineCount++
		}
	}
}

func (s *MasterServer) hydrateShareLinksLocked(ib *protocol.InboundSpec) {
	publicHost := "127.0.0.1"
	if wk, ok := s.state.Workers[ib.WorkerID]; ok && strings.TrimSpace(wk.PublicHost) != "" {
		publicHost = wk.PublicHost
	}
	hosts := s.matchingHostsForInboundLocked(ib.ID)
	firstLink := ""
	for i := range ib.Clients {
		ib.Clients[i].ShareLink = cores.BuildClientShareLink(*ib, ib.Clients[i], publicHost)
		if len(hosts) > 0 {
			hostLinks := make([]protocol.ClientHostLink, 0, len(hosts))
			for _, h := range hosts {
				addrs := expandHostAddresses(h.Address)
				for idx, addr := range addrs {
					hLink, hRemark, effPort := buildOverriddenClientShareLink(*ib, ib.Clients[i], publicHost, h, addr, idx, len(addrs))
					if strings.TrimSpace(hLink) == "" {
						continue
					}
					hostLinks = append(hostLinks, protocol.ClientHostLink{
						HostID:    h.ID,
						Remark:    hRemark,
						Address:   addr,
						Port:      effPort,
						Tags:      append([]string(nil), h.Tags...),
						ShareLink: hLink,
					})
				}
			}
			ib.Clients[i].HostLinks = hostLinks
		} else {
			ib.Clients[i].HostLinks = nil
		}
		if firstLink == "" && ib.Clients[i].Enable && ib.Clients[i].ShareLink != "" {
			firstLink = ib.Clients[i].ShareLink
		}
	}
	if firstLink == "" && len(ib.Clients) > 0 {
		firstLink = ib.Clients[0].ShareLink
	}
	if firstLink == "" && cores.IsClientless(ib.Core, ib.Protocol) {
		firstLink = cores.BuildStandaloneShareLink(*ib, publicHost)
	}
	ib.ShareLink = firstLink
}

func defaultWorkerOutbounds() []protocol.OutboundSpec {
	return []protocol.OutboundSpec{
		{ID: "ob-direct", Tag: "direct", Remark: "直连 (Freedom)", Protocol: "freedom", IsDefault: true},
		{ID: "ob-blocked", Tag: "blocked", Remark: "黑洞拦截 (Blackhole)", Protocol: "blackhole"},
	}
}

func (s *MasterServer) workerBaseOutboundsLocked(workerID string) []protocol.OutboundSpec {
	if list := s.state.Outbounds[workerID]; len(list) > 0 {
		return list
	}
	return defaultWorkerOutbounds()
}

func (s *MasterServer) ensureDefaultOutboundsLocked(workerID string) []protocol.OutboundSpec {
	list := s.state.Outbounds[workerID]
	if len(list) == 0 {
		list = defaultWorkerOutbounds()
		s.state.Outbounds[workerID] = list
	}
	return list
}
