package sysmon

import (
	"bytes"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"
)

const (
	DefaultRingCapacity = 50
	maxPartialLineBytes = 8192
)

// RingLog is a concurrency-safe fixed-capacity line ring buffer implementing io.Writer.
type RingLog struct {
	mu          sync.Mutex
	capacity    int
	lines       []string
	partial     bytes.Buffer
	forwardFunc func(string)
}

// SetForwardFunc configures an optional callback invoked by AppendLine instead of logging/pushing directly.
// When set, callers typically bridge AppendLine into a logging.Manager that tees formatted lines back to RingLog.Write.
func (r *RingLog) SetForwardFunc(fn func(string)) {
	r.mu.Lock()
	r.forwardFunc = fn
	r.mu.Unlock()
}

// NewRingLog creates a RingLog keeping up to capacity lines (defaults to 50 if <= 0).
func NewRingLog(capacity int) *RingLog {
	if capacity <= 0 {
		capacity = DefaultRingCapacity
	}
	return &RingLog{
		capacity: capacity,
		lines:    make([]string, 0, capacity),
	}
}

// Write implements io.Writer, buffering partial lines until newline is seen.
func (r *RingLog) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	for _, b := range p {
		if b == '\r' {
			continue
		}
		if b == '\n' {
			line := r.partial.String()
			r.partial.Reset()
			r.pushLocked(line)
			continue
		}
		r.partial.WriteByte(b)
		if r.partial.Len() >= maxPartialLineBytes {
			line := r.partial.String()
			r.partial.Reset()
			r.pushLocked(line)
		}
	}
	return len(p), nil
}

// AppendLine adds a single timestamped line to the ring buffer and mirrors it to standard logs.
func (r *RingLog) AppendLine(msg string) {
	line := strings.TrimSpace(msg)
	if line == "" {
		return
	}
	r.mu.Lock()
	fn := r.forwardFunc
	r.mu.Unlock()
	if fn != nil {
		fn(line)
		return
	}
	log.Printf("%s", line)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pushLocked(fmt.Sprintf("%s %s", time.Now().Format("2006/01/02 15:04:05"), line))
}

func (r *RingLog) pushLocked(line string) {
	if line == "" {
		return
	}
	if len(r.lines) >= r.capacity {
		copy(r.lines, r.lines[1:])
		r.lines[len(r.lines)-1] = line
		return
	}
	r.lines = append(r.lines, line)
}

// Lines returns a snapshot copy of the buffered lines in chronological order.
func (r *RingLog) Lines() []string {
	r.mu.Lock()
	defer r.mu.Unlock()

	out := make([]string, len(r.lines), len(r.lines)+1)
	copy(out, r.lines)
	if rem := strings.TrimSpace(r.partial.String()); rem != "" {
		if len(out) >= r.capacity {
			out = append(out[1:], rem)
		} else {
			out = append(out, rem)
		}
	}
	return out
}
