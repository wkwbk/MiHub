package events

import (
	"context"
	"log"
	"sync"
	"time"
)

const (
	defaultWorkers     = 2
	defaultQueueSize   = 256
	defaultTaskTimeout = 30 * time.Second
)

// Handler consumes a domain event published on a topic.
type Handler func(ctx context.Context, payload any)

// Bus is a lightweight in-process event bus supporting synchronous dispatch (for consistent reads)
// and bounded asynchronous worker-pool dispatch (for non-critical side effects).
type Bus struct {
	logger      *log.Logger
	workers     int
	queueSize   int
	taskTimeout time.Duration

	subMu       sync.RWMutex
	subscribers map[string][]Handler

	asyncMu      sync.Mutex
	asyncStarted bool
	asyncClosed  bool
	asyncCtx     context.Context
	asyncCancel  context.CancelFunc
	asyncTasks   chan func(context.Context)
	asyncWG      sync.WaitGroup
}

// NewBus constructs a Bus with the specified logger, async worker count, and bounded queue capacity.
func NewBus(logger *log.Logger, workers, queueSize int) *Bus {
	if workers <= 0 {
		workers = defaultWorkers
	}
	if queueSize <= 0 {
		queueSize = defaultQueueSize
	}
	return &Bus{
		logger:      logger,
		workers:     workers,
		queueSize:   queueSize,
		taskTimeout: defaultTaskTimeout,
		subscribers: make(map[string][]Handler),
	}
}

// Subscribe registers a handler for topic. Handlers are invoked in registration order.
func (b *Bus) Subscribe(topic string, fn Handler) {
	if b == nil || topic == "" || fn == nil {
		return
	}
	b.subMu.Lock()
	b.subscribers[topic] = append(b.subscribers[topic], fn)
	b.subMu.Unlock()
}

func (b *Bus) snapshotHandlers(topic string) []Handler {
	b.subMu.RLock()
	list := b.subscribers[topic]
	if len(list) == 0 {
		b.subMu.RUnlock()
		return nil
	}
	cp := make([]Handler, len(list))
	copy(cp, list)
	b.subMu.RUnlock()
	return cp
}

func (b *Bus) invokeSafely(ctx context.Context, topic string, h Handler, payload any) {
	defer func() {
		if rec := recover(); rec != nil && b.logger != nil {
			b.logger.Printf("[events] panic recovered in subscriber topic=%s: %v", topic, rec)
		}
	}()
	h(ctx, payload)
}

// Publish dispatches payload synchronously to all subscribers of topic in registration order.
func (b *Bus) Publish(ctx context.Context, topic string, payload any) {
	if b == nil || topic == "" {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	handlers := b.snapshotHandlers(topic)
	for _, h := range handlers {
		b.invokeSafely(ctx, topic, h, payload)
	}
}

// PublishAsync enqueues payload for asynchronous execution across all current subscribers of topic.
func (b *Bus) PublishAsync(topic string, payload any) {
	if b == nil || topic == "" {
		return
	}
	handlers := b.snapshotHandlers(topic)
	if len(handlers) == 0 {
		return
	}
	b.SubmitAsync(func(ctx context.Context) {
		for _, h := range handlers {
			b.invokeSafely(ctx, topic, h, payload)
		}
	})
}

// SubmitAsync enqueues an arbitrary background task onto the Bus worker pool.
// If the bus is already shut down or its queue is full, the task is dropped without blocking.
func (b *Bus) SubmitAsync(fn func(context.Context)) {
	if b == nil || fn == nil {
		return
	}
	b.asyncMu.Lock()
	defer b.asyncMu.Unlock()
	if b.asyncClosed {
		return
	}
	if !b.asyncStarted {
		b.asyncStarted = true
		baseCtx, cancel := context.WithCancel(context.Background())
		b.asyncCtx = baseCtx
		b.asyncCancel = cancel
		ch := make(chan func(context.Context), b.queueSize)
		b.asyncTasks = ch
		for i := 0; i < b.workers; i++ {
			b.asyncWG.Add(1)
			go func() {
				defer b.asyncWG.Done()
				for task := range ch {
					b.runTask(baseCtx, task)
				}
			}()
		}
	}
	select {
	case b.asyncTasks <- fn:
	default:
		if b.logger != nil {
			b.logger.Printf("[events] async queue full (cap=%d), dropping task", b.queueSize)
		}
	}
}

func (b *Bus) runTask(baseCtx context.Context, task func(context.Context)) {
	defer func() {
		if rec := recover(); rec != nil && b.logger != nil {
			b.logger.Printf("[events] panic recovered in async task: %v", rec)
		}
	}()
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	taskCtx, cancel := context.WithTimeout(baseCtx, b.taskTimeout)
	defer cancel()
	task(taskCtx)
}

// Shutdown closes the async queue and waits for active tasks to finish until ctx expires.
// Safe to call multiple times.
func (b *Bus) Shutdown(ctx context.Context) {
	if b == nil {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	b.asyncMu.Lock()
	if b.asyncClosed {
		b.asyncMu.Unlock()
		return
	}
	b.asyncClosed = true
	started := b.asyncStarted
	ch := b.asyncTasks
	cancel := b.asyncCancel
	if started && ch != nil {
		close(ch)
	}
	b.asyncMu.Unlock()

	if !started {
		return
	}
	done := make(chan struct{})
	go func() {
		b.asyncWG.Wait()
		close(done)
	}()
	select {
	case <-done:
		if cancel != nil {
			cancel()
		}
	case <-ctx.Done():
		if cancel != nil {
			cancel()
		}
		grace := time.NewTimer(250 * time.Millisecond)
		defer grace.Stop()
		select {
		case <-done:
		case <-grace.C:
		}
	}
}
