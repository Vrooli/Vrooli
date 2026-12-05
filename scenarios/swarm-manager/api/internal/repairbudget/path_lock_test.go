package repairbudget

import (
	"runtime"
	"strconv"
	"testing"
	"time"
)

func TestLedgerPathLocksSharePathAndRetireAfterWaiters(t *testing.T) {
	var locks ledgerPathLocks
	releaseFirst := locks.lock("effort/repair.json")

	// A different effort file must not wait behind this path's holder.
	releaseOther := locks.lock("effort/other.json")
	releaseOther()

	started := make(chan struct{})
	acquired := make(chan func(), 1)
	go func() {
		close(started)
		acquired <- locks.lock("effort/repair.json")
	}()
	<-started
	waitForLedgerLockUsers(t, &locks, "effort/repair.json", 2)
	for range 1000 {
		runtime.Gosched()
		select {
		case release := <-acquired:
			release()
			t.Fatal("same-path waiter acquired before holder release")
		default:
		}
	}

	releaseFirst()
	select {
	case release := <-acquired:
		release()
	case <-time.After(2 * time.Second):
		t.Fatal("same-path waiter did not finish after holder release")
	}

	for i := range 1000 {
		release := locks.lock("effort/" + strconv.Itoa(i) + ".json")
		release()
	}
	assertNoLedgerLockEntries(t, &locks)
}

func TestLedgerPathLocksAcquireDuringFinalEntryRetirement(t *testing.T) {
	var locks ledgerPathLocks
	const path = "effort/retiring.json"
	releaseFirst := locks.lock(path)
	locks.mu.Lock()
	retired := make(chan struct{})
	go func() {
		releaseFirst()
		close(retired)
	}()

	entry := locks.entries[path]
	if entry == nil {
		locks.mu.Unlock()
		t.Fatal("first path lock entry missing")
	}
	deadline := time.Now().Add(2 * time.Second)
	for !entry.mu.TryLock() {
		if time.Now().After(deadline) {
			locks.mu.Unlock()
			t.Fatal("holder did not release path lock before retirement")
		}
		runtime.Gosched()
	}
	entry.mu.Unlock()

	started := make(chan struct{})
	acquired := make(chan func(), 1)
	go func() {
		close(started)
		acquired <- locks.lock(path)
	}()
	<-started
	// Acquisition and final registry deletion now race after the old mutex was unlocked.
	locks.mu.Unlock()

	select {
	case <-retired:
	case <-time.After(2 * time.Second):
		t.Fatal("retiring path holder did not finish")
	}
	select {
	case release := <-acquired:
		release()
	case <-time.After(2 * time.Second):
		t.Fatal("acquisition racing retirement did not finish")
	}
	assertNoLedgerLockEntries(t, &locks)
}

func waitForLedgerLockUsers(t *testing.T, locks *ledgerPathLocks, path string, want int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		locks.mu.Lock()
		entry := locks.entries[path]
		users := 0
		if entry != nil {
			users = entry.users
		}
		locks.mu.Unlock()
		if users == want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("path %q lock users = %d, want %d", path, users, want)
		}
		runtime.Gosched()
	}
}

func assertNoLedgerLockEntries(t *testing.T, locks *ledgerPathLocks) {
	t.Helper()
	locks.mu.Lock()
	defer locks.mu.Unlock()
	if len(locks.entries) != 0 {
		t.Fatalf("idle ledger lock table retained %d entries", len(locks.entries))
	}
}
