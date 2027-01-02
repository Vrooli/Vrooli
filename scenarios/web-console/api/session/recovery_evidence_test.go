package session

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"web-console/internal/backend"
	"web-console/internal/pty"
	"web-console/internal/ptyfake"
	"web-console/internal/sessionstore"
)

func TestPersistentExitNeedsEvidence(t *testing.T) {
	for _, tc := range []struct {
		name string
		ids  []string
		err  error
		gone bool
	}{
		{"still running", []string{"original"}, nil, false},
		{"unreadable", nil, errors.New("socket unavailable"), false},
		{"missing", []string{"different"}, nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			sm := NewManagerWithFactory(nil)
			store := sessionstore.NewInMemory()
			sm.SetStore(store)
			if err := store.Save(ctx, sessionstore.Metadata{ID: "original", Backend: backend.Persistent, Detached: true, Status: sessionstore.StatusLive, Cols: 80, Rows: 24, AgentType: sessionstore.AgentCodex, AgentSessionID: "thread"}); err != nil {
				t.Fatal(err)
			}
			sm.tmuxDiscoverFunc = func() ([]string, error) { return tc.ids, tc.err }
			exits, stops := 0, 0
			sm.SetProcessExitObserver(func(context.Context, string) error { exits++; return nil })
			sm.SetAgentDaemonStopper(func(context.Context, string) { stops++ })
			sm.recordProcessExit("original", backend.Persistent)
			row, err := store.Get(ctx, "original")
			if err != nil {
				t.Fatal(err)
			}
			if tc.gone {
				if row.Status != sessionstore.StatusAwaitingRecovery || exits != 1 || stops != 1 {
					t.Fatalf("missing pane: %s exits=%d stops=%d", row.Status, exits, stops)
				}
				return
			}
			if row.Status != sessionstore.StatusLive || exits != 0 || stops != 0 {
				t.Errorf("false crash: %s exits=%d stops=%d", row.Status, exits, stops)
			}
		})
	}
}

func TestWatchdogRetriesAfterTransientAttachmentFailure(t *testing.T) {
	ctx := context.Background()
	sm := NewManagerWithFactory(nil)
	store := sessionstore.NewInMemory()
	sm.SetStore(store)
	if err := store.Save(ctx, sessionstore.Metadata{ID: "still-here", Backend: backend.Persistent, Detached: true, Cols: 80, Rows: 24, AgentSessionID: "original"}); err != nil {
		t.Fatal(err)
	}
	sm.tmuxAttachFunc = func(string) (pty.PTY, error) { return nil, errors.New("busy") }
	for _, err := range []error{errors.New("inventory unavailable"), nil} {
		sm.tmuxDiscoverFunc = func() ([]string, error) { return []string{"still-here"}, err }
		sm.reattachOrphanedSessions()
		row, getErr := store.Get(ctx, "still-here")
		if getErr != nil || row.Status != sessionstore.StatusLive || row.AgentSessionID != "original" {
			t.Fatalf("lost retryable row: %s, %v", row.Status, getErr)
		}
	}
	sm.tmuxAttachFunc = func(string) (pty.PTY, error) { return ptyfake.NewFakePTYWithOutput(), nil }
	sm.reattachOrphanedSessions()
	defer sm.Shutdown()
	sess, ok := sm.Get("still-here")
	if !ok || sess.cleanupDone == nil {
		t.Fatal("retry did not restore a shutdown-tracked pane")
	}
}

type unavailableLookup struct{ sessionstore.Store }

func (unavailableLookup) Get(context.Context, string) (sessionstore.Metadata, error) {
	return sessionstore.Metadata{}, errors.New("inventory unavailable")
}

func TestRecoveryDoesNotAdoptProtectedRows(t *testing.T) {
	ctx := context.Background()
	for _, m := range []sessionstore.Metadata{
		{ID: "archived", ArchivedAt: time.Now()},
		{ID: "dismissed", Status: sessionstore.StatusDismissed},
		{ID: "managed", LaunchMode: sessionstore.LaunchModeCodexAppServer},
		{ID: "unreadable"},
	} {
		t.Run(m.ID, func(t *testing.T) {
			store := sessionstore.NewInMemory()
			m.AgentSessionID = "original"
			if err := store.Save(ctx, m); err != nil {
				t.Fatal(err)
			}
			sm := NewManagerWithFactory(nil)
			sm.tmuxDiscoverFunc = func() ([]string, error) { return []string{m.ID}, nil }
			sm.tmuxAttachFunc = func(string) (pty.PTY, error) { t.Fatal("adopted a protected row"); return nil, nil }
			var inventory sessionstore.Store = store
			if m.ID == "unreadable" {
				inventory = unavailableLookup{store}
			}
			report := sm.Recover(ctx, inventory, nil)
			row, err := store.Get(ctx, m.ID)
			if err != nil || report.Adopted != 0 || row.AgentSessionID != "original" {
				t.Fatalf("overwrote stored identity: %v %+v", err, report)
			}
		})
	}
}

func TestRecoverSharesRetriesAndLimitsConcurrency(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	store := sessionstore.NewInMemory()
	sm := NewManagerWithFactory(nil)
	sm.SetStore(store)
	defer sm.Shutdown()
	ids := []string{"a", "b", "c", "d", "e", "f", "g", "h", "i"}
	for _, id := range ids {
		if err := store.Save(ctx, sessionstore.Metadata{ID: id, Backend: backend.Persistent, Detached: true, Cols: 80, Rows: 24}); err != nil {
			t.Fatal(err)
		}
	}
	sm.tmuxDiscoverFunc = func() ([]string, error) { return ids, nil }
	entered := make(chan string, 64)
	release := make(chan struct{})
	sm.tmuxAttachFunc = func(name string) (pty.PTY, error) {
		entered <- name
		<-release
		return nil, errors.New("busy")
	}
	done := make(chan RecoveryReport, 1)
	go func() { done <- sm.Recover(ctx, store, backend.New()) }()
	seen := map[string]bool{}
	for range 4 {
		select {
		case name := <-entered:
			seen[name] = true
		case <-time.After(time.Second):
			cancel()
			close(release)
			t.Fatal("a blocked terminal stalled the first pass")
		}
	}
	select {
	case <-entered:
		t.Error("more than four concurrent attaches")
	default:
	}
	close(release)
	for len(seen) < len(ids) {
		select {
		case name := <-entered:
			if seen[name] {
				cancel()
				t.Fatal("retried before all terminals were attempted")
			}
			seen[name] = true
		case <-time.After(time.Second):
			t.Fatal("blocked first pass")
		}
	}
	cancel()
	select {
	case report := <-done:
		if report.AwaitingRecovery != 0 || len(entered) != 0 {
			t.Fatalf("unexpected retry or crash: %+v", report)
		}
	case <-time.After(time.Second):
		t.Fatal("cancellation did not interrupt retries")
	}
}

func TestRecoverPublishesHealthySessionsWhileAnotherAttachIsBlocked(t *testing.T) {
	ctx := context.Background()
	store := sessionstore.NewInMemory()
	sm := NewManagerWithFactory(nil)
	sm.SetStore(store)
	defer sm.Shutdown()
	ids := []string{"first", "second", "third", "fourth", "fifth"}
	for _, id := range ids {
		if err := store.Save(ctx, sessionstore.Metadata{ID: id, Backend: backend.Persistent, Detached: true, Cols: 80, Rows: 24}); err != nil {
			t.Fatal(err)
		}
	}
	sm.tmuxDiscoverFunc = func() ([]string, error) { return ids, nil }
	blocked := make(chan string, 1)
	release := make(chan struct{})
	var first sync.Once
	sm.tmuxAttachFunc = func(name string) (pty.PTY, error) {
		slow := false
		first.Do(func() { slow = true; blocked <- name })
		if slow {
			<-release
		}
		return ptyfake.NewFakePTYWithOutput(), nil
	}
	ready := make(chan string, len(ids))
	sm.SetProcessRecoveryObserver(func(_ context.Context, id string) error { ready <- id; return nil })
	done := make(chan RecoveryReport, 1)
	go func() { done <- sm.Recover(ctx, store, backend.New()) }()
	slow := <-blocked
	deadline := time.After(2 * time.Second)
	for range len(ids) - 1 {
		select {
		case id := <-ready:
			if _, ok := sm.Get(id); !ok || sm.tmuxSessionPrefix+id == slow {
				t.Errorf("invalid ready session %s", id)
			}
		case <-deadline:
			close(release)
			<-done
			t.Fatal("healthy sessions stalled behind slow attachment")
		}
	}
	close(release)
	if report := <-done; report.Recovered != len(ids) {
		t.Fatalf("recovery report: %+v", report)
	}
}
