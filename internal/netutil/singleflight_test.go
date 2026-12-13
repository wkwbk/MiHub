package netutil

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestSingleflightCoalescesConcurrentCallers(t *testing.T) {
	var group Singleflight[string]
	var calls atomic.Int32
	gate := make(chan struct{})
	started := make(chan struct{}, 1)

	const workers = 8
	var wg sync.WaitGroup
	wg.Add(workers)

	results := make([]string, workers)
	sharedFlags := make([]bool, workers)
	errs := make([]error, workers)

	for i := 0; i < workers; i++ {
		idx := i
		go func() {
			defer wg.Done()
			val, shared, err := group.Do(context.Background(), "same-key", time.Second, func(context.Context) (string, error) {
				calls.Add(1)
				select {
				case started <- struct{}{}:
				default:
				}
				<-gate
				return "coalesced-value", nil
			})
			results[idx] = val
			sharedFlags[idx] = shared
			errs[idx] = err
		}()
	}

	<-started
	// Give peers a brief moment to register on the in-flight key before releasing.
	time.Sleep(25 * time.Millisecond)
	close(gate)
	wg.Wait()

	if got := calls.Load(); got != 1 {
		t.Fatalf("expected fn executed once for concurrent same-key callers, got %d", got)
	}
	sharedCount := 0
	for i := 0; i < workers; i++ {
		if errs[i] != nil {
			t.Fatalf("caller %d unexpected error: %v", i, errs[i])
		}
		if results[i] != "coalesced-value" {
			t.Fatalf("caller %d got %q, want coalesced-value", i, results[i])
		}
		if sharedFlags[i] {
			sharedCount++
		}
	}
	if sharedCount == 0 {
		t.Fatalf("expected shared flag set when concurrent callers coalesce")
	}
}

func TestSingleflightErrorAndFreshCallAfterCompletion(t *testing.T) {
	var group Singleflight[int]
	var calls atomic.Int32
	boom := errors.New("leader failed")

	val, _, err := group.Do(context.Background(), "err-key", time.Second, func(context.Context) (int, error) {
		calls.Add(1)
		return 0, boom
	})
	if !errors.Is(err, boom) || val != 0 {
		t.Fatalf("expected boom error on first call, got val=%d err=%v", val, err)
	}

	// Subsequent call after completion must re-run fn rather than serving stale failure.
	val, shared, err := group.Do(context.Background(), "err-key", time.Second, func(context.Context) (int, error) {
		calls.Add(1)
		return 42, nil
	})
	if err != nil || shared || val != 42 {
		t.Fatalf("expected fresh non-shared success 42, got val=%d shared=%v err=%v", val, shared, err)
	}
	if calls.Load() != 2 {
		t.Fatalf("expected 2 total executions across sequential runs, got %d", calls.Load())
	}
}

func TestSingleflightCallerCancellationDoesNotPoisonPeers(t *testing.T) {
	var group Singleflight[string]
	leaderStarted := make(chan struct{})
	releaseLeader := make(chan struct{})

	var wg sync.WaitGroup
	wg.Add(2)

	var cancelErr error
	go func() {
		defer wg.Done()
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
		defer cancel()
		_, _, cancelErr = group.Do(ctx, "cancel-key", time.Second, func(leaderCtx context.Context) (string, error) {
			close(leaderStarted)
			select {
			case <-releaseLeader:
				return "peer-ok", nil
			case <-leaderCtx.Done():
				return "", leaderCtx.Err()
			}
		})
	}()

	<-leaderStarted
	var peerVal string
	var peerErr error
	go func() {
		defer wg.Done()
		peerVal, _, peerErr = group.Do(context.Background(), "cancel-key", time.Second, func(context.Context) (string, error) {
			t.Error("peer should coalesce onto active leader instead of invoking fn")
			return "", nil
		})
	}()

	time.Sleep(50 * time.Millisecond)
	close(releaseLeader)
	wg.Wait()

	if !errors.Is(cancelErr, context.DeadlineExceeded) {
		t.Fatalf("expected canceled caller error DeadlineExceeded, got %v", cancelErr)
	}
	if peerErr != nil || peerVal != "peer-ok" {
		t.Fatalf("expected peer waiter to succeed despite cancelled caller, got val=%q err=%v", peerVal, peerErr)
	}
}
