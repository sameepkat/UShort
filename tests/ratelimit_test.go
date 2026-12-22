package tests

import (
	"testing"
	"time"

	"github.com/sameepkat/ushort/internal/ratelimit"
)

func TestRateLimiterAllowKey(t *testing.T) {
	limiter := ratelimit.NewRateLimiter(2, 100*time.Millisecond)

	if !limiter.AllowKey("ip:1.2.3.4") {
		t.Fatal("expected first request to pass")
	}
	if !limiter.AllowKey("ip:1.2.3.4") {
		t.Fatal("expected second request to pass")
	}
	if limiter.AllowKey("ip:1.2.3.4") {
		t.Fatal("expected third request to be rate limited")
	}
	// Separate IP has its own bucket
	if !limiter.AllowKey("ip:5.6.7.8") {
		t.Fatal("expected different IP to have its own bucket")
	}
	if limiter.Len() != 2 {
		t.Fatalf("expected 2 tracked buckets, got %d", limiter.Len())
	}

	time.Sleep(120 * time.Millisecond)
	if !limiter.AllowKey("ip:1.2.3.4") {
		t.Fatal("expected bucket to refill after rate interval")
	}
}
