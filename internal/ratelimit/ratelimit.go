package ratelimit

import (
	"fmt"
	"sync"
	"time"
)

type RateLimiter struct {
	mu          sync.Mutex
	limits      map[string]*TokenBucket
	capacity    int
	rate        time.Duration
	lastCleanup time.Time
	entryTTL    time.Duration
}

type TokenBucket struct {
	tokens     int
	lastRefill time.Time
	lastSeen   time.Time
	capacity   int
	rate       time.Duration
}

func NewRateLimiter(capacity int, rate time.Duration) *RateLimiter {
	ttl := time.Duration(capacity) * rate * 10
	if ttl < 5*time.Minute {
		ttl = 5 * time.Minute
	}
	return &RateLimiter{
		limits:      make(map[string]*TokenBucket),
		capacity:    capacity,
		rate:        rate,
		lastCleanup: time.Now(),
		entryTTL:    ttl,
	}
}

func (r *RateLimiter) Allow(userID *uint64) bool {
	id := uint64(0)
	if userID != nil {
		id = *userID
	}
	return r.AllowKey(fmt.Sprintf("user:%d", id))
}

func (r *RateLimiter) AllowKey(key string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()

	now := time.Now()
	if now.Sub(r.lastCleanup) >= r.entryTTL {
		for k, b := range r.limits {
			if now.Sub(b.lastSeen) >= r.entryTTL {
				delete(r.limits, k)
			}
		}
		r.lastCleanup = now
	}

	bucket, exists := r.limits[key]
	if !exists {
		bucket = &TokenBucket{
			tokens:     r.capacity,
			lastRefill: now,
			lastSeen:   now,
			capacity:   r.capacity,
			rate:       r.rate,
		}
		r.limits[key] = bucket
	}

	return bucket.consume(now)
}

func (r *RateLimiter) Len() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.limits)
}

func (tb *TokenBucket) consume(now time.Time) bool {
	tb.lastSeen = now
	elapsed := now.Sub(tb.lastRefill)
	tokensToAdd := int(elapsed / tb.rate)

	if tokensToAdd > 0 {
		tb.tokens = min(tb.capacity, tb.tokens+tokensToAdd)
		tb.lastRefill = now
	}

	if tb.tokens > 0 {
		tb.tokens--
		return true
	}

	return false
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
