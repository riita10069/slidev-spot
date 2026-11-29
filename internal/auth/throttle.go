package auth

import (
	"sync"
	"time"
)

// The sign-in throttle (FR-007): after throttleFreeFailures consecutive
// failures for a username, attempts are refused for throttleBaseLock, and
// each further failure doubles that, up to throttleMaxLock.
const (
	throttleFreeFailures = 5
	throttleBaseLock     = 30 * time.Second
	throttleMaxLock      = 15 * time.Minute
	// An entry is dropped, which starts its count again, once
	// throttleForget has passed since its last failure and since its lock
	// ended. Waiting out a lock alone never resets the doubling.
	throttleForget     = 15 * time.Minute
	throttlePruneEvery = time.Minute
	// throttleMaxEntries is a hard bound on the memory that sign-ins with
	// many made-up usernames can take (an entry is well under 200 bytes).
	// When the map is full and nothing can be evicted, a username that is
	// not tracked yet is refused (fails closed) until room frees up.
	throttleMaxEntries = 100_000
)

// throttle counts consecutive sign-in failures per normalized username, in
// memory. One container serves every request, so that is enough; a restart
// forgets the counts.
type throttle struct {
	mu        sync.Mutex
	entries   map[string]*failures
	lastPrune time.Time
	lastEvict time.Time
}

type failures struct {
	count       int
	last        time.Time
	lockedUntil time.Time
}

func newThrottle() *throttle {
	return &throttle{entries: map[string]*failures{}}
}

// begin reports whether an attempt for key may check its password, and if
// so counts it as a failure already: parallel attempts then cannot all get
// through before the first of them fails. succeeded takes the count back.
func (t *throttle) begin(key string, now time.Time) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.prune(now)
	f := t.entries[key]
	if f == nil {
		// Evicting scans the map, so it runs at most once per
		// throttlePruneEvery; in between a full map refuses new usernames.
		if len(t.entries) >= throttleMaxEntries && now.Sub(t.lastEvict) >= throttlePruneEvery {
			t.lastEvict = now
			t.evict(now)
		}
		if len(t.entries) >= throttleMaxEntries {
			return false
		}
		f = &failures{}
		t.entries[key] = f
	}
	if now.Before(f.lockedUntil) {
		return false
	}
	f.count++
	f.last = now
	if f.count >= throttleFreeFailures {
		f.lockedUntil = now.Add(lockFor(f.count))
	}
	return true
}

// succeeded forgets the failures of key.
func (t *throttle) succeeded(key string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.entries, key)
}

// lockFor is how long the count-th consecutive failure locks the username.
func lockFor(count int) time.Duration {
	d := throttleBaseLock
	for i := throttleFreeFailures; i < count && d < throttleMaxLock; i++ {
		d *= 2
	}
	return min(d, throttleMaxLock)
}

// prune drops idle entries, at most once per throttlePruneEvery. t.mu is
// held.
func (t *throttle) prune(now time.Time) {
	if now.Sub(t.lastPrune) < throttlePruneEvery {
		return
	}
	t.lastPrune = now
	for k, f := range t.entries {
		if now.Sub(f.last) >= throttleForget && now.Sub(f.lockedUntil) >= throttleForget {
			delete(t.entries, k)
		}
	}
}

// evict makes room when the map is full by pruning now, whatever the
// prune window. It drops only what prune would drop, so a flood of new
// usernames cannot reset another username's count. t.mu is held.
func (t *throttle) evict(now time.Time) {
	if t.lastPrune.Equal(now) {
		return // begin's prune has just scanned the map
	}
	t.lastPrune = time.Time{}
	t.prune(now)
}
