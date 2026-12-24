package events

import (
	"bytes"
	"context"
	"log"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestBusPublishSyncAndPanicIsolation(t *testing.T) {
	var logBuf bytes.Buffer
	bus := NewBus(log.New(&logBuf, "", 0), 2, 16)

	var order []string
	bus.Subscribe("test.sync", func(_ context.Context, payload any) {
		order = append(order, "first:"+payload.(string))
	})
	bus.Subscribe("test.sync", func(_ context.Context, _ any) {
		panic("boom")
	})
	bus.Subscribe("test.sync", func(_ context.Context, payload any) {
		order = append(order, "third:"+payload.(string))
	})

	bus.Publish(context.Background(), "test.sync", "ok")
	if len(order) != 2 || order[0] != "first:ok" || order[1] != "third:ok" {
		t.Fatalf("unexpected handler execution order: %+v", order)
	}
	if !strings.Contains(logBuf.String(), "panic recovered") {
		t.Fatalf("expected panic recovery log, got %q", logBuf.String())
	}
}

func TestBusPublishAsyncAndShutdownDrain(t *testing.T) {
	bus := NewBus(nil, 2, 16)

	var count atomic.Int32
	bus.Subscribe("test.async", func(ctx context.Context, payload any) {
		select {
		case <-time.After(20 * time.Millisecond):
			count.Add(int32(payload.(int)))
		case <-ctx.Done():
		}
	})

	for i := 0; i < 4; i++ {
		bus.PublishAsync("test.async", 1)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	bus.Shutdown(ctx)
	bus.Shutdown(ctx) // idempotent

	if got := count.Load(); got != 4 {
		t.Fatalf("expected all 4 async tasks to drain on shutdown, got %d", got)
	}

	// Post-shutdown publishes must safely no-op.
	bus.PublishAsync("test.async", 10)
	if got := count.Load(); got != 4 {
		t.Fatalf("expected post-shutdown PublishAsync to no-op, got %d", got)
	}
}

func TestBusShutdownBoundedWhenSubscriberIgnoresContext(t *testing.T) {
	bus := NewBus(nil, 1, 4)
	started := make(chan struct{})
	release := make(chan struct{})
	defer close(release)

	bus.Subscribe("test.stuck", func(_ context.Context, _ any) {
		close(started)
		<-release
	})
	bus.PublishAsync("test.stuck", nil)
	<-started

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()

	start := time.Now()
	bus.Shutdown(ctx)
	elapsed := time.Since(start)
	if elapsed > time.Second {
		t.Fatalf("expected Bus.Shutdown to return within bounded grace period, took %v", elapsed)
	}
}
