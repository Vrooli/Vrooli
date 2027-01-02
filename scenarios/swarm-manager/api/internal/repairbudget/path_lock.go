package repairbudget

import (
	"path/filepath"
	"sync"
)

type ledgerPathLocks struct {
	mu      sync.Mutex
	entries map[string]*ledgerPathLock
}

type ledgerPathLock struct {
	mu    sync.Mutex
	users int
}

var sharedLedgerLocks ledgerPathLocks

// lock serializes every Ledger handle that names the same file. References are
// registered before waiting and retired only after the entry mutex is released,
// so concurrent handles cannot bypass an in-progress admission or lose updates.
func (locks *ledgerPathLocks) lock(path string) func() {
	key := filepath.Clean(path)
	locks.mu.Lock()
	if locks.entries == nil {
		locks.entries = make(map[string]*ledgerPathLock)
	}
	entry := locks.entries[key]
	if entry == nil {
		entry = &ledgerPathLock{}
		locks.entries[key] = entry
	}
	entry.users++
	locks.mu.Unlock()

	entry.mu.Lock()
	return func() {
		entry.mu.Unlock()
		locks.mu.Lock()
		entry.users--
		if entry.users == 0 {
			delete(locks.entries, key)
		}
		locks.mu.Unlock()
	}
}
