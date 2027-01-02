package main

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	sessionsH "web-console/handlers/sessions"
	"web-console/internal/sessionstore"
	"web-console/internal/workspace"
)

func TestRecoveryClaimsSharedConversation(t *testing.T) {
	for _, agent := range []sessionstore.Agent{sessionstore.AgentClaude, sessionstore.AgentOpenCode} {
		t.Run(string(agent), func(t *testing.T) {
			srv := newRecoveryTestServer(t)
			defer srv.sessions.Shutdown()
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			for _, id := range []string{"original", "duplicate"} {
				saveOrphan(t, srv, id, agent, "ses_original")
			}
			entered, release := make(chan struct{}), make(chan struct{})
			var started atomic.Bool
			wait := func() {
				if started.CompareAndSwap(false, true) {
					close(entered)
					select {
					case <-release:
					case <-ctx.Done():
					}
				}
			}
			a := sessionsH.Adapter{Store: srv.sessionStore, Manager: srv.sessions, Events: srv.events, Metrics: srv.metrics,
				AgentHistoryPresent: func(sessionstore.Metadata) bool { wait(); return true },
				OpenCodeHistory: func(_ context.Context, rows []sessionstore.Metadata) map[string]int {
					found := map[string]int{}
					for _, row := range rows {
						if row.AgentType == sessionstore.AgentOpenCode {
							wait()
							found[row.ID] = 2
						}
					}
					return found
				}}
			recoverPane := func(id string) error { _, err := a.Recover(ctx, sessionsH.RecoverInput{ID: id}); return err }
			result := make(chan error, 1)
			go func() { result <- recoverPane("original") }()
			select {
			case <-entered:
			case err := <-result:
				t.Fatalf("unexpected early return: %v", err)
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			for _, id := range []string{"original", "duplicate"} {
				if err := recoverPane(id); !errors.Is(err, sessionsH.ErrFailedPrecondition) {
					t.Errorf("concurrent %s: %v", id, err)
				}
			}
			close(release)
			if err := <-result; err != nil {
				t.Fatal(err)
			}
			if err := recoverPane("duplicate"); !errors.Is(err, sessionsH.ErrFailedPrecondition) {
				t.Fatalf("second owner: %v", err)
			}
			if got := len(srv.sessions.List()); got != 1 {
				t.Fatalf("created %d panes", got)
			}
			interrupted, err := a.ListRecoverable(ctx)
			if err != nil || len(interrupted) != 1 || interrupted[0].Recoverable || interrupted[0].NotRecoverable == "" || interrupted[0].LiveSessionID == "" {
				t.Fatalf("interrupted: %+v %v", interrupted, err)
			}
			archived, err := a.ListArchived(ctx)
			if err != nil || len(archived) != 1 || archived[0].RestoreState != sessionsH.RestoreStateReadOnly || archived[0].RestoreStateReason != interrupted[0].NotRecoverable || archived[0].LiveSessionID != interrupted[0].LiveSessionID {
				t.Fatalf("archive: %+v %v", archived, err)
			}
		})
	}
}

type failedRecoveryWorkspace struct {
	workspace.Store
	cancel context.CancelFunc
}

func (w failedRecoveryWorkspace) ReassignRoleSession(context.Context, string, string) error {
	w.cancel()
	return errors.New("role migration unavailable")
}

func TestRecoveryClaimsFailedPreparationCanRetry(t *testing.T) {
	srv := newRecoveryTestServer(t)
	defer srv.sessions.Shutdown()
	saveOrphan(t, srv, "original", sessionstore.AgentClaude, "ses_original")
	ctx := context.Background()
	if err := srv.workspace.UpsertPane(ctx, workspace.Pane{SessionID: "original", Name: "Keep me"}); err != nil {
		t.Fatal(err)
	}
	request, cancel := context.WithCancel(ctx)
	defer cancel()
	a := sessionsH.Adapter{Store: srv.sessionStore, Manager: srv.sessions, Events: srv.events, Metrics: srv.metrics, Conversations: srv.conversations, Workspace: failedRecoveryWorkspace{srv.workspace, cancel}}
	input := sessionsH.RecoverInput{ID: "original"}
	if _, err := a.Recover(request, input); !errors.Is(err, sessionsH.ErrInternal) || request.Err() == nil {
		t.Fatalf("expected canceled role failure: %v", err)
	}
	if len(srv.sessions.List()) != 0 {
		t.Fatal("empty replacement still running")
	}
	rows, err := srv.sessionStore.List(ctx)
	if err != nil || len(rows) != 1 || rows[0].ID != "original" || rows[0].Status != sessionstore.StatusAwaitingRecovery {
		t.Fatalf("source changed or replacement survived: %+v %v", rows, err)
	}
	layout, err := srv.workspace.GetLayout(ctx)
	if err != nil || len(layout.Panes) != 1 || layout.Panes[0].SessionID != "original" || layout.Panes[0].Name != "Keep me" {
		t.Fatalf("lost pane: %+v %v", layout, err)
	}
	a.Workspace = srv.workspace
	if _, err := a.Recover(ctx, input); err != nil {
		t.Fatalf("retry blocked: %v", err)
	}
}
