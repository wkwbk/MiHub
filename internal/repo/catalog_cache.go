package repo

import (
	"context"
	"sync"
	"sync/atomic"
)

type catalogCache struct {
	mu       sync.RWMutex
	snapshot *SubscriptionCatalog
	gen      atomic.Uint64
}

func (c *catalogCache) Gen() uint64 {
	if c == nil {
		return 0
	}
	return c.gen.Load()
}

func (c *catalogCache) Invalidate() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.snapshot = nil
	c.mu.Unlock()
	c.gen.Add(1)
}

func (c *catalogCache) Get(
	ctx context.Context,
	load func(context.Context) ([]map[string]any, []map[string]any, error),
) (*SubscriptionCatalog, error) {
	c.mu.RLock()
	if c.snapshot != nil {
		cat := c.snapshot
		c.mu.RUnlock()
		return cat, nil
	}
	c.mu.RUnlock()

	genBefore := c.gen.Load()
	resources, profiles, err := load(ctx)
	if err != nil {
		return nil, err
	}
	resByID := make(map[string]map[string]any, len(resources))
	for _, it := range resources {
		if id, _ := it["id"].(string); id != "" {
			resByID[id] = it
		}
	}
	profByID := make(map[string]map[string]any, len(profiles))
	for _, it := range profiles {
		if id, _ := it["id"].(string); id != "" {
			profByID[id] = it
		}
	}
	cat := &SubscriptionCatalog{
		Resources:    resources,
		ResourceByID: resByID,
		Profiles:     profiles,
		ProfileByID:  profByID,
		Generation:   genBefore,
	}

	c.mu.Lock()
	if c.gen.Load() == genBefore {
		c.snapshot = cat
		c.mu.Unlock()
		return cat, nil
	}
	if c.snapshot != nil {
		existing := c.snapshot
		c.mu.Unlock()
		return existing, nil
	}
	cat.Generation = c.gen.Load()
	c.mu.Unlock()
	return cat, nil
}
