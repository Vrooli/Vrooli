package transitionrunner

import (
	"runtime"
	"strconv"
	"sync/atomic"
	"testing"
	"time"
)

func TestKeyedLocksSerializeSameKeyAndAllowIndependentKeys(t *testing.T) {
	var locks keyedLocks
	var active atomic.Int32
	releaseFirst := locks.lock("execution-a")
	if got := active.Add(1); got != 1 {
		t.Fatalf("first critical section active = %d", got)
	}

	// A different key must acquire while execution-a is still held.
	releaseOther := locks.lock("execution-b")
	releaseOther()

	started := make(chan struct{})
	acquired := make(chan func(), 1)
	go func() {
		close(started)
		release := locks.lock("execution-a")
		if got := active.Add(1); got != 1 {
			t.Errorf("same-key critical sections overlapped: active=%d", got)
		}
		acquired <- release
	}()
	<-started
	waitForLockUsers(t, &locks, "execution-a", 2)
	for range 1000 {
		runtime.Gosched()
		select {
		case release := <-acquired:
			release()
			t.Fatal("same-key waiter entered before the holder released")
		default:
		}
	}

	active.Add(-1)
	releaseFirst()
	select {
	case release := <-acquired:
		active.Add(-1)
		release()
	case <-time.After(2 * time.Second):
		t.Fatal("same-key waiter did not acquire after holder release")
	}
	assertNoKeyedLocks(t, &locks)
}

func TestKeyedLocksAcquiresWhileFinalEntryIsBeingRetired(t *testing.T) {
	var locks keyedLocks
	const key = "retiring-entry"
	releaseFirst := locks.lock(key)
	locks.mu.Lock()
	retired := make(chan struct{})
	go func() {
		releaseFirst()
		close(retired)
	}()

	entry := locks.entries[key]
	if entry == nil {
		locks.mu.Unlock()
		t.Fatal("first lock entry missing")
	}
	deadline := time.Now().Add(2 * time.Second)
	for !entry.mu.TryLock() {
		if time.Now().After(deadline) {
			locks.mu.Unlock()
			t.Fatal("holder did not release entry lock before retirement")
		}
		runtime.Gosched()
	}
	entry.mu.Unlock()

	started := make(chan struct{})
	acquired := make(chan func(), 1)
	go func() {
		close(started)
		acquired <- locks.lock(key)
	}()
	<-started
	// The holder has released entry.mu but still waits for locks.mu to remove
	// its reference. New acquisition races that deletion under the registry lock.
	locks.mu.Unlock()

	select {
	case <-retired:
	case <-time.After(2 * time.Second):
		t.Fatal("retiring holder did not finish")
	}
	select {
	case release := <-acquired:
		release()
	case <-time.After(2 * time.Second):
		t.Fatal("concurrent acquisition did not finish")
	}
	assertNoKeyedLocks(t, &locks)
}

func TestKeyedLocksRetireIdleEntries(t *testing.T) {
	var locks keyedLocks
	for i := range 1000 {
		release := locks.lock(strconv.Itoa(i))
		release()
	}
	assertNoKeyedLocks(t, &locks)
}

func waitForLockUsers(t *testing.T, locks *keyedLocks, key string, want int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		locks.mu.Lock()
		entry := locks.entries[key]
		users := 0
		if entry != nil {
			users = entry.users
		}
		locks.mu.Unlock()
		if users == want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("key %q users = %d, want %d", key, users, want)
		}
		runtime.Gosched()
	}
}

func assertNoKeyedLocks(t *testing.T, locks *keyedLocks) {
	t.Helper()
	locks.mu.Lock()
	defer locks.mu.Unlock()
	if len(locks.entries) != 0 {
		t.Fatalf("idle keyed locks retained %d entries", len(locks.entries))
	}
}
