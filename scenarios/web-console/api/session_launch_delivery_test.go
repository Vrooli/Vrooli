package main

import (
	"database/sql"
	"errors"
	"strings"
	"testing"

	"connectrpc.com/connect"
	sessionsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/web-console/v1/sessions"
	"web-console/internal/pty"
	"web-console/internal/ptyfake"
	"web-console/internal/sessionstore"
)

func TestCreateSessionRejectedLaunchCanRetry(t *testing.T) {
	var failedID string
	srv := newFakeTestServerWithFactory(func(spec pty.LaunchSpec) (pty.PTY, error) {
		terminal := ptyfake.NewFakePTYWithOutput()
		if failedID == "" {
			failedID = spec.SessionID
			terminal.SetWriteInputErr(errors.New("write rejected with private command text"))
		}
		return terminal, nil
	})
	defer srv.sessions.Shutdown()
	store := sessionstore.NewInMemory()
	srv.sessions.SetStore(store)
	srv.sessionStore = store
	ctx := t.Context()
	handler := newSessionsConnectHandlerForServer(srv)
	create := func() (string, error) {
		req := connect.NewRequest(&sessionsv1.CreateRequest{Cols: 80, Rows: 24, AgentType: "codex", LaunchCommand: "codex", ExecuteLaunchCommand: true})
		req.Header().Set("X-Idempotency-Key", "retry-launch")
		resp, err := handler.Create(ctx, req)
		if err != nil {
			return "", err
		}
		return resp.Msg.GetSession().GetId(), nil
	}
	failed, err := create()
	if connect.CodeOf(err) != connect.CodeInternal || failed != "" || !strings.Contains(err.Error(), "terminal could not accept the launch command") || strings.Contains(err.Error(), "private command text") {
		t.Fatalf("unexpected launch result %q: %v", failed, err)
	}
	if len(srv.sessions.List()) != 0 || srv.metrics.SessionsCreated.Load() != 0 {
		t.Fatal("rejected command published a session")
	}
	if _, err := store.Get(ctx, failedID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("rejected session still appears in history: %v", err)
	}
	retry, err := create()
	if err != nil || retry == "" || retry == failedID {
		t.Fatalf("retry reused failed session %q: %v", retry, err)
	}
	replay, err := create()
	if err != nil || replay != retry || len(srv.sessions.List()) != 1 || srv.metrics.SessionsCreated.Load() != 1 {
		t.Fatalf("unexpected retry replay %q: %v", replay, err)
	}
}
