package cache

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestStoreLRUEviction(t *testing.T) {
	s := New(3)
	s.Set("a", 1, 0)
	s.Set("b", 2, 0)
	s.Set("c", 3, 0)

	// Touch "a" so "b" becomes LRU.
	if v, ok := s.Get("a"); !ok || v.(int) != 1 {
		t.Fatalf("expected a=1, got %v %v", v, ok)
	}
	s.Set("d", 4, 0)

	if _, ok := s.Get("b"); ok {
		t.Fatalf("expected b to be evicted")
	}
	// Verify contents in deterministic order so "a" ends as LRU.
	for _, tc := range []struct {
		key  string
		want int
	}{
		{"a", 1},
		{"c", 3},
		{"d", 4},
	} {
		if v, ok := s.Get(tc.key); !ok || v.(int) != tc.want {
			t.Fatalf("expected %s=%d, got %v %v", tc.key, tc.want, v, ok)
		}
	}

	// Updating an existing key preserves capacity and promotes it to MRU.
	s.Set("c", 30, 0)
	s.Set("e", 5, 0)
	if _, ok := s.Get("a"); ok {
		t.Fatalf("expected a to be evicted after updating c and inserting e")
	}
	if v, ok := s.Get("c"); !ok || v.(int) != 30 {
		t.Fatalf("expected updated c=30, got %v %v", v, ok)
	}
}

func TestStoreTTLExpiryAndGetWithTTL(t *testing.T) {
	s := New(10)
	s.Set("perm", "forever", 0)
	if v, rem, ok := s.GetWithTTL("perm"); !ok || v.(string) != "forever" || rem != 0 {
		t.Fatalf("expected permanent entry with rem=0, got v=%v rem=%v ok=%v", v, rem, ok)
	}

	s.Set("temp", "value", 80*time.Millisecond)
	v, rem, ok := s.GetWithTTL("temp")
	if !ok || v.(string) != "value" || rem <= 0 || rem > 80*time.Millisecond {
		t.Fatalf("expected positive remaining TTL, got v=%v rem=%v ok=%v", v, rem, ok)
	}

	time.Sleep(100 * time.Millisecond)
	if _, _, ok := s.GetWithTTL("temp"); ok {
		t.Fatalf("expected temp entry to be expired")
	}
	if _, ok := s.Get("temp"); ok {
		t.Fatalf("expected temp entry to stay evicted")
	}
}

func TestStoreDeleteByPrefixDeleteFuncAndEpoch(t *testing.T) {
	s := New(16)
	s.Set("sub_resp:a", 1, 0)
	s.Set("sub_resp:b", 2, 0)
	s.Set("sub_guard:a", 3, 0)
	s.Set("other:x", 4, 0)

	if n := s.DeleteByPrefix("sub_resp:", "sub_guard:"); n != 3 {
		t.Fatalf("expected 3 deleted, got %d", n)
	}
	if _, ok := s.Get("sub_resp:a"); ok {
		t.Fatalf("expected sub_resp:a deleted")
	}
	if _, ok := s.Get("other:x"); !ok {
		t.Fatalf("expected other:x preserved")
	}

	s.Set("mem:keep", 1, 0)
	s.Set("mem:drop", 2, 0)
	if n := s.DeleteFunc(func(k string) bool { return strings.HasPrefix(k, "mem:") && k != "mem:keep" }); n != 1 {
		t.Fatalf("expected 1 deleted by DeleteFunc, got %d", n)
	}
	if _, ok := s.Get("mem:keep"); !ok {
		t.Fatalf("expected mem:keep preserved")
	}
	if _, ok := s.Get("mem:drop"); ok {
		t.Fatalf("expected mem:drop deleted")
	}

	e0 := s.Epoch()
	if e1 := s.BumpEpoch(); e1 != e0+1 {
		t.Fatalf("expected epoch %d, got %d", e0+1, e1)
	}
	s.Clear()
	if s.Epoch() != e0+2 {
		t.Fatalf("expected Clear to bump epoch to %d, got %d", e0+2, s.Epoch())
	}
	if _, ok := s.Get("other:x"); ok {
		t.Fatalf("expected other:x cleared")
	}
}

func TestStoreConcurrentSafety(t *testing.T) {
	s := New(64)
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < 200; i++ {
				key := fmt.Sprintf("p:%d:%d", id%3, i%50)
				s.Set(key, i, 50*time.Millisecond)
				s.Get(key)
				if i%17 == 0 {
					s.DeleteByPrefix(fmt.Sprintf("p:%d:", id%3))
				}
				if i%29 == 0 {
					s.BumpEpoch()
				}
			}
		}(g)
	}
	wg.Wait()
}
