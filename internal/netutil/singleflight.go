package netutil

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"time"
)

type sfCall[T any] struct {
	done   chan struct{}
	shared atomic.Bool
	val    T
	err    error
}

// Singleflight coalesces concurrent calls sharing the same key onto a single leader invocation.
// Each caller honors its own context cancellation without aborting the leader or poisoning peers.
type Singleflight[T any] struct {
	mu    sync.Mutex
	calls map[string]*sfCall[T]
}

// Do executes fn at most once concurrently for key, returning (value, shared, err).
// The leader runs inside context.WithoutCancel(ctx), optionally bounded by leaderTimeout.
func (g *Singleflight[T]) Do(
	ctx context.Context,
	key string,
	leaderTimeout time.Duration,
	fn func(context.Context) (T, error),
) (T, bool, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	g.mu.Lock()
	if g.calls == nil {
		g.calls = make(map[string]*sfCall[T])
	}
	if call, exists := g.calls[key]; exists {
		call.shared.Store(true)
		g.mu.Unlock()
		select {
		case <-call.done:
			return call.val, true, call.err
		case <-ctx.Done():
			var zero T
			return zero, true, ctx.Err()
		}
	}

	call := &sfCall[T]{done: make(chan struct{})}
	g.calls[key] = call
	g.mu.Unlock()

	go func() {
		leaderCtx := context.WithoutCancel(ctx)
		var cancel context.CancelFunc
		if leaderTimeout > 0 {
			leaderCtx, cancel = context.WithTimeout(leaderCtx, leaderTimeout)
		} else {
			leaderCtx, cancel = context.WithCancel(leaderCtx)
		}
		defer cancel()

		defer func() {
			if r := recover(); r != nil {
				call.err = fmt.Errorf("singleflight panic: %v", r)
			}
			g.mu.Lock()
			if cur, ok := g.calls[key]; ok && cur == call {
				delete(g.calls, key)
			}
			g.mu.Unlock()
			close(call.done)
		}()

		call.val, call.err = fn(leaderCtx)
	}()

	select {
	case <-call.done:
		return call.val, call.shared.Load(), call.err
	case <-ctx.Done():
		var zero T
		return zero, call.shared.Load(), ctx.Err()
	}
}
