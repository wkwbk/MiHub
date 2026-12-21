package api

import (
	"context"
	"sync"
	"time"

	"github.com/wkwbk/MiHub/internal/repo"
)

const telemetryFlushInterval = 2 * time.Second

type telemetryFlusher struct {
	data *repo.DataRepo

	mu      sync.Mutex
	started bool
	stopped bool
	stopCh  chan struct{}
	doneCh  chan struct{}
}

func newTelemetryFlusher(data *repo.DataRepo) *telemetryFlusher {
	return &telemetryFlusher{data: data}
}

func (f *telemetryFlusher) Ensure() {
	if f == nil || f.data == nil {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.stopped || f.started {
		return
	}
	f.started = true
	stopCh := make(chan struct{})
	doneCh := make(chan struct{})
	f.stopCh = stopCh
	f.doneCh = doneCh

	go func() {
		defer close(doneCh)
		ticker := time.NewTicker(telemetryFlushInterval)
		defer ticker.Stop()
		flush := func() {
			flushCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			_ = f.data.FlushTelemetry(flushCtx)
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

func (f *telemetryFlusher) Stop(ctx context.Context) {
	if f == nil || f.data == nil {
		return
	}
	f.mu.Lock()
	if f.stopped {
		doneCh := f.doneCh
		f.mu.Unlock()
		if doneCh != nil {
			select {
			case <-doneCh:
			case <-ctx.Done():
			}
		}
		return
	}
	f.stopped = true
	started := f.started
	stopCh := f.stopCh
	doneCh := f.doneCh
	f.mu.Unlock()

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
	_ = f.data.FlushTelemetry(flushCtx)
}

func (rt *Router) recordProfileDownloadAsync(profileID string) {
	if rt == nil || rt.data == nil || profileID == "" {
		return
	}
	rt.data.RecordProfileDownloadPending(profileID)
	rt.telemetry.Ensure()
}

func (rt *Router) recordUnlimitedShareUseAsync(in repo.ConsumeShareInput) {
	if rt == nil || rt.data == nil || in.ShareID == "" {
		return
	}
	rt.data.RecordUnlimitedShareUsePending(in)
	rt.telemetry.Ensure()
}
