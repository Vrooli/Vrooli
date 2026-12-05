package main

import (
	"context"
	"strings"
	"testing"
	"time"
	"web-console/internal/backend"
	"web-console/internal/sessionstore"
)

// Exercise startup reconciliation and the recovery handler against a durable
// store, with tmux discovery and replacement PTY isolated from live sessions.
func TestHostLossOpenCodeRecoveryWithDurableStore(t *testing.T) {
	useIsolatedSessionState(t)
	ctx := context.Background()
	store := sessionstore.NewSQL(setupTestDB(t))
	srv := newFakeTestServer()
	srv.sessionStore = store
	srv.sessions.SetStore(store)
	srv.sessions.SetTmuxHooks(nil, func() ([]string, error) { return nil, nil }, nil, nil, "wc-")
	t.Cleanup(srv.sessions.Shutdown)
	old := sessionstore.Metadata{ID: "host-loss-opencode", Backend: backend.Persistent, Shell: "/bin/bash", Cols: 100, Rows: 30, Created: time.Now().Add(-time.Hour), Detached: true, Status: sessionstore.StatusLive, AgentType: sessionstore.AgentOpenCode, AgentSessionID: "ses_fixture123", CWD: t.TempDir()}
	if err := store.Save(ctx, old); err != nil {
		t.Fatal(err)
	}
	report := srv.sessions.Recover(ctx, store, backend.New())
	if report.AwaitingRecovery != 1 {
		t.Fatalf("startup recovery report: %+v", report)
	}
	rows := callListRecoverable(t, srv)
	if len(rows) != 1 || !rows[0].GetRecoverable() {
		t.Fatalf("recoverable sessions: %+v", rows)
	}
	recovered, err := callRecover(t, srv, old.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(recovered.GetCommandSent(), "opencode --session ses_fixture123") {
		t.Fatalf("resume command: %q", recovered.GetCommandSent())
	}
	previous, err := store.Get(ctx, old.ID)
	if err != nil {
		t.Fatal(err)
	}
	if previous.Status != sessionstore.StatusDismissed || previous.RecoveredInto != recovered.GetNewSessionId() {
		t.Fatalf("previous session: %+v", previous)
	}
	replacement, err := store.Get(ctx, recovered.GetNewSessionId())
	if err != nil {
		t.Fatal(err)
	}
	if replacement.CWD != old.CWD {
		t.Fatalf("replacement cwd: %q, want %q", replacement.CWD, old.CWD)
	}
}
