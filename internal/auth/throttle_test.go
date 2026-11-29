package auth

import (
	"fmt"
	"testing"
	"time"
)

func TestThrottlePrunes(t *testing.T) {
	th := newThrottle()
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	th.begin("idle", now)
	for range 5 {
		th.begin("locked", now) // the 5th failure locks it for 30s
	}

	now = now.Add(throttleForget)
	th.begin("other", now)
	if _, ok := th.entries["idle"]; ok {
		t.Error("an entry idle for throttleForget was kept")
	}
	if _, ok := th.entries["locked"]; !ok {
		t.Fatal("an entry whose lock ended less than throttleForget ago was dropped, resetting its doubling")
	}

	now = now.Add(throttleForget)
	th.begin("other", now)
	if _, ok := th.entries["locked"]; ok {
		t.Error("an entry idle for throttleForget after its lock was kept")
	}
	if len(th.entries) != 1 {
		t.Errorf("entries = %v, want only other", th.entries)
	}
}

func TestThrottleBoundsEntries(t *testing.T) {
	th := newThrottle()
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	for range 5 {
		th.begin("target", now) // the 5th failure locks it for 30s
	}
	th.begin("counted", now)
	for i := range throttleMaxEntries + 10 {
		th.begin(fmt.Sprintf("made-up-%d", i), now)
	}
	if n := len(th.entries); n > throttleMaxEntries {
		t.Fatalf("entries = %d, over the cap %d", n, throttleMaxEntries)
	}
	if th.begin("target", now) {
		t.Fatal("a flood of made-up usernames lifted the lock of another one")
	}

	// A minute on, begin's regular prune scans the full map (evict is then
	// a no-op). Both counts are still within throttleForget, so it keeps the
	// target's (the next failure doubles the lock) and that of a username
	// that is not locked.
	now = now.Add(time.Minute)
	th.begin("one-more", now)
	if f := th.entries["counted"]; f == nil || f.count != 1 {
		t.Fatalf("counted = %+v, want its one failure kept", f)
	}
	if !th.begin("target", now) {
		t.Fatal("target still locked after its 30s lock")
	}
	if f := th.entries["target"]; f == nil || f.count != 6 || f.lockedUntil.Sub(now) != time.Minute {
		t.Fatalf("target = %+v, want the 6th failure and a doubled 60s lock", f)
	}
}

func TestThrottleFullOfLockedEntriesFailsClosed(t *testing.T) {
	th := newThrottle()
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	for i := range throttleMaxEntries {
		th.entries[fmt.Sprintf("locked-%d", i)] = &failures{
			count: throttleFreeFailures, last: now, lockedUntil: now.Add(throttleMaxLock),
		}
	}
	start := time.Now()
	for i := range 1000 {
		if th.begin(fmt.Sprintf("new-%d", i), now) {
			t.Fatal("a new username was let through while the map is full of locked entries")
		}
	}
	if n := len(th.entries); n > throttleMaxEntries {
		t.Fatalf("entries = %d, over the cap %d", n, throttleMaxEntries)
	}
	// Only the first refusal scans the map; the rest wait for the next
	// eviction window instead of scanning again.
	if d := time.Since(start); d > time.Second {
		t.Fatalf("1000 refusals took %v", d)
	}

	// Once the locks have ended and the entries are idle, room frees up.
	now = now.Add(throttleMaxLock + throttleForget)
	if !th.begin("new-after", now) {
		t.Fatal("a new username was refused after the locked entries expired")
	}
	if n := len(th.entries); n != 1 {
		t.Fatalf("entries = %d after eviction, want 1", n)
	}
}

func TestThrottleEvictPrunesOutsideTheWindow(t *testing.T) {
	th := newThrottle()
	t0 := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	for i := range throttleMaxEntries {
		th.entries[fmt.Sprintf("idle-%d", i)] = &failures{count: 1, last: t0}
	}
	now := t0.Add(throttleForget)
	// begin's own prune ran 30s ago, so only evict's forced prune can make
	// room for the new username now.
	th.lastPrune = now.Add(-30 * time.Second)
	if !th.begin("new", now) {
		t.Fatal("a full map of idle entries refused a new username; evict did not prune")
	}
	if n := len(th.entries); n != 1 {
		t.Fatalf("entries = %d, want only new", n)
	}
}
