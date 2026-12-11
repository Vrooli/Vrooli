package transitionrunner

import "sync"

type keyedLocks struct {
	mu      sync.Mutex
	entries map[string]*keyedLock
}

type keyedLock struct {
	mu    sync.Mutex
	users int
}

// lock serializes work for one key and retires the mutex after its holder and
// all registered waiters release it. The entry reference count is protected by
// keyedLocks.mu; each entry mutex protects the keyed work itself.
func (locks *keyedLocks) lock(key string) func() {
	locks.mu.Lock()
	if locks.entries == nil {
		locks.entries = make(map[string]*keyedLock)
	}
	entry := locks.entries[key]
	if entry == nil {
		entry = &keyedLock{}
		locks.entries[key] = entry
	}
	entry.users++
	locks.mu.Unlock()

	entry.mu.Lock()
	return func() {
		// Unlock the entry before dropping our reference. A new caller that
		// arrives during cleanup either joins this entry or creates a fresh
		// one after it is already safe to use the same key.
		entry.mu.Unlock()
		locks.mu.Lock()
		entry.users--
		if entry.users == 0 {
			delete(locks.entries, key)
		}
		locks.mu.Unlock()
	}
}
