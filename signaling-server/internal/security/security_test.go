package security

import (
	"testing"
	"time"
)

func TestReplayCache(t *testing.T) {
	rc := NewReplayCache(10*time.Second, 2)
	now := time.Now()

	if !rc.CheckAndStore("k1", now) {
		t.Fatal("expected first k1 to be accepted")
	}
	if rc.CheckAndStore("k1", now.Add(2*time.Second)) {
		t.Fatal("expected replayed k1 to be rejected")
	}
	if !rc.CheckAndStore("k1", now.Add(11*time.Second)) {
		t.Fatal("expected expired k1 to be accepted again")
	}
}

func TestRateLimiter(t *testing.T) {
	rl := NewRateLimiter(1, 2)
	now := time.Now()

	if !rl.Allow("ip1", now) || !rl.Allow("ip1", now) {
		t.Fatal("expected initial burst of 2 to pass")
	}
	if rl.Allow("ip1", now) {
		t.Fatal("expected 3rd immediate request to be rate limited")
	}
	if !rl.Allow("ip1", now.Add(1500*time.Millisecond)) {
		t.Fatal("expected token refill after 1.5s")
	}
}
