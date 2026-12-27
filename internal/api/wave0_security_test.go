package api

import (
	"fmt"
	"testing"
	"time"
)

func TestExtAPIFailRateLimiter_DoesNotDropAtCapacity(t *testing.T) {
	limiter := newExtAPIFailRateLimiter()
	now := time.Unix(1_700_000_000, 0)

	// Fill all 4096 slots with distinct IPs.
	for i := 0; i < 4096; i++ {
		ip := fmt.Sprintf("198.51.%d.%d", i/256, i%256)
		limiter.RecordFailure(ip, now.Add(time.Duration(i)*time.Millisecond))
	}

	// The 4097th IP must still be tracked and locked out after extAPIFailMaxAttempts failures.
	targetIP := "203.0.113.250"
	later := now.Add(10 * time.Second)
	for i := 0; i < extAPIFailMaxAttempts; i++ {
		limiter.RecordFailure(targetIP, later)
	}
	locked, retryAfter := limiter.Check(targetIP, later)
	if !locked || retryAfter <= 0 {
		t.Fatalf("expected 4097th IP %s to be locked after %d failures, got locked=%v retryAfter=%d", targetIP, extAPIFailMaxAttempts, locked, retryAfter)
	}
}
