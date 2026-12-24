package security

import (
	"sync"
	"time"
)

// ReplayCache prevents nonce reuse within a configurable time window.
type ReplayCache struct {
	mu      sync.Mutex
	entries map[string]time.Time
	ttl     time.Duration
	maxSize int
}

func NewReplayCache(ttl time.Duration, maxSize int) *ReplayCache {
	if ttl <= 0 {
		ttl = 60 * time.Second
	}
	if maxSize <= 0 {
		maxSize = 10000
	}
	return &ReplayCache{
		entries: make(map[string]time.Time),
		ttl:     ttl,
		maxSize: maxSize,
	}
}

// CheckAndStore returns true if the key is fresh and stores it; false if replayed.
func (r *ReplayCache) CheckAndStore(key string, now time.Time) bool {
	if key == "" {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	if exp, exists := r.entries[key]; exists && now.Before(exp) {
		return false
	}

	if len(r.entries) >= r.maxSize {
		r.evictExpiredLocked(now)
	}
	// If still full after evicting expired, clear oldest half to stay bounded.
	if len(r.entries) >= r.maxSize {
		count := 0
		target := r.maxSize / 2
		for k := range r.entries {
			delete(r.entries, k)
			count++
			if count >= target {
				break
			}
		}
	}

	r.entries[key] = now.Add(r.ttl)
	return true
}

func (r *ReplayCache) evictExpiredLocked(now time.Time) {
	for k, exp := range r.entries {
		if !now.Before(exp) {
			delete(r.entries, k)
		}
	}
}
