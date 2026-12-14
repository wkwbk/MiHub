package sysmon

import (
	"bytes"
	"fmt"
	"os"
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
	head        int
	count       int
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
		lines:    make([]string, 0, min(capacity, 64)),
	}
}

func (r *RingLog) appendChunkLocked(chunk []byte) {
	if len(chunk) == 0 {
		return
	}
	if bytes.IndexByte(chunk, '\r') < 0 {
		for len(chunk) > 0 {
			space := maxPartialLineBytes - r.partial.Len()
			if space <= 0 {
				line := r.partial.String()
				r.partial.Reset()
				r.pushLocked(line)
				space = maxPartialLineBytes
			}
			if len(chunk) < space {
				r.partial.Write(chunk)
				return
			}
			r.partial.Write(chunk[:space])
			line := r.partial.String()
			r.partial.Reset()
			r.pushLocked(line)
			chunk = chunk[space:]
		}
		return
	}
	for _, b := range chunk {
		if b == '\r' {
			continue
		}
		r.partial.WriteByte(b)
		if r.partial.Len() >= maxPartialLineBytes {
			line := r.partial.String()
			r.partial.Reset()
			r.pushLocked(line)
		}
	}
}

// Write implements io.Writer, buffering partial lines until newline is seen.
func (r *RingLog) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	rem := p
	for len(rem) > 0 {
		nl := bytes.IndexByte(rem, '\n')
		if nl < 0 {
			r.appendChunkLocked(rem)
			break
		}
		r.appendChunkLocked(rem[:nl])
		line := r.partial.String()
		r.partial.Reset()
		r.pushLocked(line)
		rem = rem[nl+1:]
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
	_, _ = fmt.Fprintln(os.Stderr, line)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pushLocked(fmt.Sprintf("%s %s", time.Now().Format("2006/01/02 15:04:05"), line))
}

func (r *RingLog) pushLocked(line string) {
	if line == "" {
		return
	}
	if len(r.lines) < r.capacity {
		r.lines = append(r.lines, line)
		r.count = len(r.lines)
		return
	}
	r.lines[r.head] = line
	r.head = (r.head + 1) % r.capacity
	r.count = r.capacity
}

// Lines returns a snapshot copy of the buffered lines in chronological order.
func (r *RingLog) Lines() []string {
	r.mu.Lock()
	defer r.mu.Unlock()

	out := make([]string, r.count, r.count+1)
	if r.count > 0 {
		if len(r.lines) < r.capacity {
			copy(out, r.lines)
		} else {
			n := copy(out, r.lines[r.head:])
			copy(out[n:], r.lines[:r.head])
		}
	}
	if rem := strings.TrimSpace(r.partial.String()); rem != "" {
		if len(out) >= r.capacity {
			out = append(out[1:], rem)
		} else {
			out = append(out, rem)
		}
	}
	return out
}
