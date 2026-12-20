package cache

import (
	"container/list"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const defaultMaxEntries = 2048

type entry struct {
	key       string
	val       any
	expiresAt time.Time // zero means no expiry
}

func (e *entry) isExpired(now time.Time) bool {
	return !e.expiresAt.IsZero() && !now.Before(e.expiresAt)
}

// Store is a thread-safe bounded LRU + TTL in-memory cache with a monotonic invalidation epoch.
type Store struct {
	mu         sync.Mutex
	maxEntries int
	items      map[string]*list.Element
	order      *list.List // front = MRU, back = LRU
	epoch      atomic.Uint64
}

// New constructs a Store bounded to maxEntries (defaults to 2048 when <= 0).
func New(maxEntries int) *Store {
	if maxEntries <= 0 {
		maxEntries = defaultMaxEntries
	}
	return &Store{
		maxEntries: maxEntries,
		items:      make(map[string]*list.Element),
		order:      list.New(),
	}
}

// Get retrieves val for key, lazily evicting expired entries and promoting hits to MRU.
func (s *Store) Get(key string) (any, bool) {
	val, _, ok := s.GetWithTTL(key)
	return val, ok
}

// GetWithTTL retrieves val and remaining TTL (0 when no expiry is set), promoting hits to MRU.
func (s *Store) GetWithTTL(key string) (any, time.Duration, bool) {
	if s == nil {
		return nil, 0, false
	}
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()

	elem, ok := s.items[key]
	if !ok {
		return nil, 0, false
	}
	ent := elem.Value.(*entry)
	if ent.isExpired(now) {
		s.removeElementLocked(elem)
		return nil, 0, false
	}
	s.order.MoveToFront(elem)
	var rem time.Duration
	if !ent.expiresAt.IsZero() {
		rem = ent.expiresAt.Sub(now)
	}
	return ent.val, rem, true
}

// Set inserts or updates key with optional ttl (<= 0 means no expiry), evicting the LRU tail if full.
func (s *Store) Set(key string, val any, ttl time.Duration) {
	if s == nil {
		return
	}
	var exp time.Time
	if ttl > 0 {
		exp = time.Now().Add(ttl)
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	if elem, ok := s.items[key]; ok {
		ent := elem.Value.(*entry)
		ent.val = val
		ent.expiresAt = exp
		s.order.MoveToFront(elem)
		return
	}
	ent := &entry{
		key:       key,
		val:       val,
		expiresAt: exp,
	}
	elem := s.order.PushFront(ent)
	s.items[key] = elem
	for s.order.Len() > s.maxEntries {
		tail := s.order.Back()
		if tail == nil {
			break
		}
		s.removeElementLocked(tail)
	}
}

// Delete removes key from the cache if present.
func (s *Store) Delete(key string) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if elem, ok := s.items[key]; ok {
		s.removeElementLocked(elem)
	}
}

// DeleteByPrefix removes all entries whose key matches any of the supplied prefixes.
func (s *Store) DeleteByPrefix(prefixes ...string) int {
	if s == nil || len(prefixes) == 0 {
		return 0
	}
	active := make([]string, 0, len(prefixes))
	for _, p := range prefixes {
		if p != "" {
			active = append(active, p)
		}
	}
	if len(active) == 0 {
		return 0
	}
	return s.DeleteFunc(func(key string) bool {
		for _, p := range active {
			if strings.HasPrefix(key, p) {
				return true
			}
		}
		return false
	})
}

// DeleteFunc removes all entries for which fn(key) returns true and returns the count removed.
func (s *Store) DeleteFunc(fn func(key string) bool) int {
	if s == nil || fn == nil {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	removed := 0
	for k, elem := range s.items {
		if fn(k) {
			s.removeElementLocked(elem)
			removed++
		}
	}
	return removed
}

// Clear removes all entries and increments the monotonic epoch.
func (s *Store) Clear() {
	if s == nil {
		return
	}
	s.mu.Lock()
	clear(s.items)
	s.order.Init()
	s.mu.Unlock()
	s.epoch.Add(1)
}

// Epoch returns the current monotonic invalidation epoch.
func (s *Store) Epoch() uint64 {
	if s == nil {
		return 0
	}
	return s.epoch.Load()
}

// BumpEpoch increments and returns the monotonic invalidation epoch.
func (s *Store) BumpEpoch() uint64 {
	if s == nil {
		return 0
	}
	return s.epoch.Add(1)
}

func (s *Store) removeElementLocked(elem *list.Element) {
	ent := elem.Value.(*entry)
	delete(s.items, ent.key)
	s.order.Remove(elem)
}
