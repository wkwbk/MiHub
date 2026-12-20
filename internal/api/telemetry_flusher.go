package api

import (
	"context"
	"time"

	"github.com/wkwbk/MiHub/internal/repo"
)

const telemetryFlushInterval = 2 * time.Second

func (rt *Router) ensureTelemetryFlusher() {
	if rt == nil || rt.data == nil {
		return
	}
	rt.telemetryMu.Lock()
	defer rt.telemetryMu.Unlock()
	if rt.telemetryStopped || rt.telemetryStarted {
		return
	}
	rt.telemetryStarted = true
	stopCh := make(chan struct{})
	doneCh := make(chan struct{})
	rt.telemetryStopCh = stopCh
	rt.telemetryDoneCh = doneCh

	go func() {
		defer close(doneCh)
		ticker := time.NewTicker(telemetryFlushInterval)
		defer ticker.Stop()
		flush := func() {
			flushCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			_ = rt.data.FlushTelemetry(flushCtx)
			cancel()
		}
		for {
			select {
			case <-ticker.C:
				flush()
			case <-stopCh:
				flush()
				return
			}
		}
	}()
}

func (rt *Router) stopTelemetryFlusher(ctx context.Context) {
	if rt == nil || rt.data == nil {
		return
	}
	rt.telemetryMu.Lock()
	if rt.telemetryStopped {
		doneCh := rt.telemetryDoneCh
		rt.telemetryMu.Unlock()
		if doneCh != nil {
			select {
			case <-doneCh:
			case <-ctx.Done():
			}
		}
		return
	}
	rt.telemetryStopped = true
	started := rt.telemetryStarted
	stopCh := rt.telemetryStopCh
	doneCh := rt.telemetryDoneCh
	rt.telemetryMu.Unlock()

	if started && stopCh != nil {
		close(stopCh)
		if doneCh != nil {
			select {
			case <-doneCh:
			case <-ctx.Done():
			}
		}
		return
	}
	flushCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	_ = rt.data.FlushTelemetry(flushCtx)
}

func (rt *Router) recordProfileDownloadAsync(profileID string) {
	if rt == nil || rt.data == nil || profileID == "" {
		return
	}
	rt.data.RecordProfileDownloadPending(profileID)
	rt.ensureTelemetryFlusher()
}

func (rt *Router) recordUnlimitedShareUseAsync(in repo.ConsumeShareInput) {
	if rt == nil || rt.data == nil || in.ShareID == "" {
		return
	}
	rt.data.RecordUnlimitedShareUsePending(in)
	rt.ensureTelemetryFlusher()
}
