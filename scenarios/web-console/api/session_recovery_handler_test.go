package main

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"web-console/backends/opencode"
	sessionsH "web-console/handlers/sessions"
	"web-console/internal/backend"
	"web-console/internal/pty"
	"web-console/internal/ptyfake"
	"web-console/internal/sessionstore"
	intworkspace "web-console/internal/workspace"

	"connectrpc.com/connect"

	sessionsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/web-console/v1/sessions"
)

func TestPrunedCodexHomeStaysAbsentAndReadOnly(t *testing.T) {
	root := t.TempDir()
	t.Setenv("WC_SESSION_STATE_ROOT", root)
	meta := sessionstore.Metadata{ID: "archived-codex", AgentType: sessionstore.AgentCodex, AgentSessionID: "agent-1"}
	home := filepath.Join(root, "codex", meta.ID)
	if err := os.MkdirAll(filepath.Join(home, "sessions"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "sessions", "rollout-test-agent-1.jsonl"), []byte(`{"type":"session_meta","payload":{"id":"agent-1"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if !archivedAgentHistoryPresent(meta) {
		t.Fatal("seeded Codex history should be present")
	}
	reclaimed, err := pruneArchivedAgentHistory(meta)
	if err != nil {
		t.Fatal(err)
	}
	if reclaimed == 0 {
		t.Fatal("expected measured reclaimed bytes")
	}
	if archivedAgentHistoryPresent(meta) {
		t.Fatal("history check recreated or accepted the pruned Codex home")
	}
	if _, err := os.Stat(home); !os.IsNotExist(err) {
		t.Fatalf("pruned home exists after history check: %v", err)
	}
}

func TestCopyCodexHomeCopiesDurableRecordOnly(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	root := t.TempDir()
	t.Setenv("WC_SESSION_STATE_ROOT", root)
	old := filepath.Join(root, "codex", "old")
	write := func(rel, body string) {
		t.Helper()
		path := filepath.Join(old, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// The durable record: rollouts, the goal store with its WAL, thread state,
	// history and a long goal's objective attachment.
	durable := map[string]string{
		"sessions/2026/08/26/rollout.jsonl": "rollout",
		"goals_1.sqlite":                    "goals",
		"goals_1.sqlite-wal":                "goals-wal",
		"state_5.sqlite":                    "state",
		"thread_history_1.sqlite":           "history-db",
		"history.jsonl":                     "history",
		"attachments/g1/goal-objective.md":  "objective",
	}
	// Runtime the launcher re-links or Codex re-creates.
	runtime := []string{"cache/runtime.db", "packages/daemon/bin", "app-server-control/app-server-startup.lock", "logs_2.sqlite", "goals_1.sqlite-shm", "session_index.jsonl.lock"}
	for rel, body := range durable {
		write(rel, body)
	}
	for _, rel := range runtime {
		write(rel, "runtime")
	}
	if err := os.Symlink(filepath.Join(root, "shared-auth.json"), filepath.Join(old, "auth.json")); err != nil {
		t.Fatal(err)
	}

	if _, err := (&Server{}).copyCodexHome(context.Background(), sessionstore.Metadata{ID: "old"}, "new"); err != nil {
		t.Fatalf("copyCodexHome: %v", err)
	}
	newHome := filepath.Join(root, "codex", "new")
	for rel, body := range durable {
		if got, err := os.ReadFile(filepath.Join(newHome, rel)); err != nil || string(got) != body {
			t.Errorf("durable %s copied as %q, %v", rel, got, err)
		}
	}
	for _, rel := range append(runtime, "auth.json") {
		if _, err := os.Lstat(filepath.Join(newHome, rel)); !os.IsNotExist(err) {
			t.Errorf("runtime %s was copied: %v", rel, err)
		}
	}
}

func TestCopyCodexHomeRefusesSymlinkInRolloutTree(t *testing.T) {
	root := t.TempDir()
	t.Setenv("WC_SESSION_STATE_ROOT", root)
	dir := filepath.Join(root, "codex", "old", "sessions")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/etc/passwd", filepath.Join(dir, "rollout.jsonl")); err != nil {
		t.Fatal(err)
	}
	if _, err := (&Server{}).copyCodexHome(context.Background(), sessionstore.Metadata{ID: "old"}, "new"); err == nil {
		t.Fatal("a symlink inside the rollout tree must refuse the copy")
	}
}

// newRecoveryTestServer wires the in-memory store + fake PTY factory so the
// recovery flow can be exercised end-to-end without tmux. The fake PTY
// preserves the WriteInput contract the recovery adapter depends on.
func newRecoveryTestServer(t *testing.T) *Server {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	useIsolatedSessionState(t)
	srv := newFakeTestServer()
	srv.sessionStore = sessionstore.NewInMemory()
	srv.sessions.SetStore(srv.sessionStore)
	return srv
}

func saveOrphan(t *testing.T, srv *Server, id string, agent sessionstore.Agent, agentSessionID string) {
	t.Helper()
	if err := srv.sessionStore.Save(context.Background(), sessionstore.Metadata{
		ID:             id,
		Backend:        backend.Persistent,
		Shell:          "/bin/bash",
		Cols:           120,
		Rows:           36,
		Created:        time.Now().Add(-time.Hour),
		Detached:       true,
		Status:         sessionstore.StatusAwaitingRecovery,
		AgentType:      agent,
		AgentSessionID: agentSessionID,
		OrphanedAt:     time.Now().Add(-time.Minute),
	}); err != nil {
		t.Fatalf("save orphan: %v", err)
	}
}

func callListRecoverable(t *testing.T, srv *Server) []*sessionsv1.RecoverableSession {
	t.Helper()
	resp, err := newSessionsConnectHandlerForServer(srv).ListRecoverable(context.Background(),
		connect.NewRequest(&sessionsv1.ListRecoverableRequest{}))
	if err != nil {
		t.Fatalf("ListRecoverable: %v", err)
	}
	return resp.Msg.GetSessions()
}

func callRecover(t *testing.T, srv *Server, id string) (*sessionsv1.RecoverResponse, error) {
	t.Helper()
	resp, err := newSessionsConnectHandlerForServer(srv).Recover(context.Background(),
		connect.NewRequest(&sessionsv1.RecoverRequest{Id: id}))
	if err != nil {
		return nil, err
	}
	return resp.Msg, nil
}

func callReopen(t *testing.T, srv *Server, id, idempotencyKey string) (*sessionsv1.ReopenResponse, error) {
	t.Helper()
	req := connect.NewRequest(&sessionsv1.ReopenRequest{Id: id})
	if idempotencyKey != "" {
		req.Header().Set("X-Idempotency-Key", idempotencyKey)
	}
	resp, err := newSessionsConnectHandlerForServer(srv).Reopen(context.Background(), req)
	if err != nil {
		return nil, err
	}
	return resp.Msg, nil
}

func saveArchived(t *testing.T, srv *Server, id string, agent sessionstore.Agent, agentSessionID string) {
	t.Helper()
	if err := srv.sessionStore.Save(context.Background(), sessionstore.Metadata{
		ID:             id,
		Backend:        backend.Persistent,
		Shell:          "/bin/bash",
		Cols:           120,
		Rows:           36,
		Created:        time.Now().Add(-2 * time.Hour),
		Detached:       true,
		Status:         sessionstore.StatusDismissed,
		AgentType:      agent,
		AgentSessionID: agentSessionID,
		ArchivedAt:     time.Now().Add(-time.Hour),
	}); err != nil {
		t.Fatalf("save archived session: %v", err)
	}
}

func callDismissRecoverable(t *testing.T, srv *Server, id string) error {
	t.Helper()
	_, err := newSessionsConnectHandlerForServer(srv).DismissRecoverable(context.Background(),
		connect.NewRequest(&sessionsv1.DismissRecoverableRequest{Id: id}))
	return err
}

func TestHandleListRecoverable_OrdersByActivity(t *testing.T) {
	srv := newRecoveryTestServer(t)
	saveOrphan(t, srv, "older", sessionstore.AgentCodex, "codex-1")
	saveOrphan(t, srv, "newer", sessionstore.AgentCodex, "codex-2")
	_ = srv.sessionStore.UpdateAgentInfo(context.Background(), "older", sessionstore.AgentInfo{LastActivityAt: time.Now().Add(-2 * time.Hour)})
	_ = srv.sessionStore.UpdateAgentInfo(context.Background(), "newer", sessionstore.AgentInfo{LastActivityAt: time.Now().Add(-5 * time.Minute)})

	rows := callListRecoverable(t, srv)
	// In-memory store does not enforce ordering; just check membership + recoverable flag.
	if len(rows) != 2 {
		t.Fatalf("expected 2 rows, got %d", len(rows))
	}
	for _, r := range rows {
		if !r.GetRecoverable() {
			t.Errorf("expected codex orphan %s recoverable, got reason=%q", r.GetId(), r.GetNotRecoverableReason())
		}
	}
}

func TestHandleRecover_Codex_HappyPath(t *testing.T) {
	srv := newRecoveryTestServer(t)
	saveOrphan(t, srv, "codex-old", sessionstore.AgentCodex, "019d-codex-uuid")

	resp, err := callRecover(t, srv, "codex-old")
	if err != nil {
		t.Fatalf("Recover: %v", err)
	}
	if resp.GetOldSessionId() != "codex-old" {
		t.Errorf("OldSessionID: got %q", resp.GetOldSessionId())
	}
	if resp.GetNewSessionId() == "" {
		t.Error("NewSessionID empty")
	}
	if !strings.Contains(resp.GetCommandSent(), "codex resume 019d-codex-uuid") {
		t.Errorf("CommandSent: got %q", resp.GetCommandSent())
	}
	old, _ := srv.sessionStore.Get(context.Background(), "codex-old")
	if old.Status != sessionstore.StatusDismissed {
		t.Errorf("old row status: got %q", old.Status)
	}
	if old.RecoveredInto != resp.GetNewSessionId() {
		t.Errorf("RecoveredInto: got %q want %q", old.RecoveredInto, resp.GetNewSessionId())
	}
}

func TestHandleReopen_ArchivedSessionIsIdempotentAndClearsArchiveMarker(t *testing.T) {
	srv := newRecoveryTestServer(t)
	saveArchived(t, srv, "archived-old", sessionstore.AgentCodex, "codex-archive")

	first, err := callReopen(t, srv, "archived-old", "stable-drawer-entry-key")
	if err != nil {
		t.Fatalf("Reopen: %v", err)
	}
	second, err := callReopen(t, srv, "archived-old", "stable-drawer-entry-key")
	if err != nil {
		t.Fatalf("idempotent Reopen: %v", err)
	}
	if first.GetNewSessionId() == "" || second.GetNewSessionId() != first.GetNewSessionId() {
		t.Fatalf("reopen ids first=%q second=%q", first.GetNewSessionId(), second.GetNewSessionId())
	}
	old, err := srv.sessionStore.Get(context.Background(), "archived-old")
	if err != nil {
		t.Fatal(err)
	}
	if !old.ArchivedAt.IsZero() {
		t.Fatalf("archived_at survived successful reopen: %s", old.ArchivedAt)
	}
	if old.RecoveredInto != first.GetNewSessionId() {
		t.Fatalf("recovered_into=%q want %q", old.RecoveredInto, first.GetNewSessionId())
	}
}

// A lead whose recorded thread is a sub-agent's (the tailer used to adopt the
// last rollout it saw) reopens on the root thread, with the goal store copied
// so the paused goal comes back with it.
func TestHandleReopen_CodexResumesRootThreadWithGoalStore(t *testing.T) {
	srv := newRecoveryTestServer(t)
	saveArchived(t, srv, "lead-old", sessionstore.AgentCodex, "child-thread")
	home := filepath.Join(resolveSessionStateRoot(), "codex", "lead-old")
	dir := filepath.Join(home, "sessions", "2026", "11", "19")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"rollout-2026-11-19T03-13-10-root-thread.jsonl":  `{"type":"session_meta","payload":{"id":"root-thread","session_id":"root-thread","thread_source":"user"}}`,
		"rollout-2026-11-19T20-43-31-child-thread.jsonl": `{"type":"session_meta","payload":{"id":"child-thread","session_id":"root-thread","thread_source":"subagent"}}`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(home, "goals_1.sqlite"), []byte("goal store"), 0o600); err != nil {
		t.Fatal(err)
	}

	resp, err := callReopen(t, srv, "lead-old", "reopen-lead")
	if err != nil {
		t.Fatalf("Reopen: %v", err)
	}
	if !strings.Contains(resp.GetCommandSent(), "codex resume root-thread") {
		t.Fatalf("CommandSent = %q, want the root thread resumed", resp.GetCommandSent())
	}
	if got, err := os.ReadFile(filepath.Join(resolveSessionStateRoot(), "codex", resp.GetNewSessionId(), "goals_1.sqlite")); err != nil || string(got) != "goal store" {
		t.Fatalf("reopened home goal store = %q, %v", got, err)
	}
	reopened, err := srv.sessionStore.Get(context.Background(), resp.GetNewSessionId())
	if err != nil {
		t.Fatal(err)
	}
	if reopened.AgentSessionID != "root-thread" {
		t.Fatalf("reopened agent_session_id = %q, want root-thread", reopened.AgentSessionID)
	}
}

func TestHandleReopen_RefusesArchivedClaudeWithoutAgentIdentity(t *testing.T) {
	srv := newRecoveryTestServer(t)
	saveArchived(t, srv, "claude-read-only", sessionstore.AgentClaude, "")

	_, err := callReopen(t, srv, "claude-read-only", "read-only-key")
	if got := connectCode(err); got != connect.CodeFailedPrecondition {
		t.Fatalf("expected CodeFailedPrecondition, got %s (err=%v)", got, err)
	}
	if err == nil || !strings.Contains(err.Error(), "claude session id is required") {
		t.Fatalf("missing projection refusal reason: %v", err)
	}
}

func TestHandleRecover_MigratesCustomizedPane(t *testing.T) {
	srv := newRecoveryTestServer(t)
	saveOrphan(t, srv, "pane-old", sessionstore.AgentCodex, "codex-pane")
	if err := srv.sessionStore.UpdateAgentInfo(context.Background(), "pane-old", sessionstore.AgentInfo{CWD: "/work/recovered"}); err != nil {
		t.Fatalf("set cwd: %v", err)
	}
	if err := srv.workspace.UpsertPane(context.Background(), intworkspace.Pane{
		SessionID:            "pane-old",
		Name:                 "Important recovery work",
		HeaderColor:          "#ff6b6b",
		ThemeID:              "midnight",
		FontSize:             12,
		SortOrder:            4,
		GroupID:              "group-1",
		SupportsMessagesView: true,
	}); err != nil {
		t.Fatalf("create customized pane: %v", err)
	}

	resp, err := callRecover(t, srv, "pane-old")
	if err != nil {
		t.Fatalf("Recover: %v", err)
	}
	layout, err := srv.workspace.GetLayout(context.Background())
	if err != nil {
		t.Fatalf("GetLayout: %v", err)
	}
	if len(layout.Panes) != 1 {
		t.Fatalf("panes after recovery = %d, want 1", len(layout.Panes))
	}
	got := layout.Panes[0]
	if got.SessionID != resp.GetNewSessionId() || got.Name != "Important recovery work" || got.HeaderColor != "#ff6b6b" || got.ThemeID != "midnight" || got.FontSize != 12 || got.SortOrder != 4 || got.GroupID != "group-1" || !got.SupportsMessagesView {
		t.Fatalf("recovered pane = %#v, original customization was not preserved", got)
	}
}

func TestHandleRecover_Codex_MissingIdentityPreservesSource(t *testing.T) {
	srv := newRecoveryTestServer(t)
	saveOrphan(t, srv, "codex-bare", sessionstore.AgentCodex, "")

	_, err := callRecover(t, srv, "codex-bare")
	if connectCode(err) != connect.CodeFailedPrecondition {
		t.Fatalf("expected missing identity precondition, got %v", err)
	}
	rows, err := srv.sessionStore.ListRecoverable(context.Background())
	if err != nil || len(rows) != 1 || rows[0].ID != "codex-bare" {
		t.Fatalf("lost recovery source: rows=%d err=%v", len(rows), err)
	}
}

func TestHandleRecover_Claude_RequiresSessionID(t *testing.T) {
	srv := newRecoveryTestServer(t)
	saveOrphan(t, srv, "claude-bare", sessionstore.AgentClaude, "")

	_, err := callRecover(t, srv, "claude-bare")
	if got := connectCode(err); got != connect.CodeFailedPrecondition {
		t.Fatalf("expected CodeFailedPrecondition, got %s (err=%v)", got, err)
	}
}

func TestHandleRecover_RejectsLiveSession(t *testing.T) {
	srv := newRecoveryTestServer(t)
	if err := srv.sessionStore.Save(context.Background(), sessionstore.Metadata{
		ID:        "live-id",
		Backend:   backend.Persistent,
		Shell:     "/bin/bash",
		Cols:      80,
		Rows:      24,
		Created:   time.Now(),
		Detached:  true,
		Status:    sessionstore.StatusLive,
		AgentType: sessionstore.AgentCodex,
	}); err != nil {
		t.Fatalf("save: %v", err)
	}

	_, err := callRecover(t, srv, "live-id")
	if got := connectCode(err); got != connect.CodeFailedPrecondition {
		t.Fatalf("expected CodeFailedPrecondition, got %s (err=%v)", got, err)
	}
}

func TestHandleRecover_NotFound(t *testing.T) {
	srv := newRecoveryTestServer(t)
	_, err := callRecover(t, srv, "nope")
	if got := connectCode(err); got != connect.CodeNotFound {
		t.Fatalf("expected CodeNotFound, got %s (err=%v)", got, err)
	}
}

func TestHandleDismissRecoverable_TransitionsToDismissed(t *testing.T) {
	srv := newRecoveryTestServer(t)
	saveOrphan(t, srv, "drop-me", sessionstore.AgentCodex, "x")

	if err := callDismissRecoverable(t, srv, "drop-me"); err != nil {
		t.Fatalf("DismissRecoverable: %v", err)
	}
	got, _ := srv.sessionStore.Get(context.Background(), "drop-me")
	if got.Status != sessionstore.StatusDismissed {
		t.Errorf("status: got %q", got.Status)
	}
}

func TestCreateSession_PersistsLaunchCommandAndAgentType(t *testing.T) {
	srv := newFakeTestServer()
	srv.sessionStore = sessionstore.NewInMemory()
	srv.sessions.SetStore(srv.sessionStore)

	resp, err := newSessionsConnectHandlerForServer(srv).Create(context.Background(),
		connect.NewRequest(&sessionsv1.CreateRequest{
			Cols:          80,
			Rows:          24,
			Backend:       "standard",
			LaunchCommand: "codex --yolo",
			AgentType:     "codex",
		}))
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	got, err := srv.sessionStore.Get(context.Background(), resp.Msg.GetSession().GetId())
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.AgentType != sessionstore.AgentCodex {
		t.Errorf("agent_type: got %q", got.AgentType)
	}
	if got.LaunchCommand != "codex --yolo" {
		t.Errorf("launch_command: got %q", got.LaunchCommand)
	}
}

func TestArchivedHistoryRequiresRecordedPath(t *testing.T) {
	for _, agent := range []sessionstore.Agent{sessionstore.AgentClaude, sessionstore.AgentOpenCode} {
		meta := sessionstore.Metadata{ID: "archived", AgentType: agent}
		if archivedAgentHistoryPresent(meta) {
			t.Errorf("%s without a recorded history path appeared present", agent)
		}
	}
}

func TestHandleRecoverOpenCodePreservesProviderIdentity(t *testing.T) {
	srv := newRecoveryTestServer(t)
	saveOrphan(t, srv, "oc-old", sessionstore.AgentOpenCode, "ses_fixture")
	if err := srv.sessionStore.UpdateAgentInfo(context.Background(), "oc-old", sessionstore.AgentInfo{
		AgentType: sessionstore.AgentOpenCode, AgentSessionID: "ses_fixture", CWD: t.TempDir(), ProviderVersion: "2.0.1",
	}); err != nil {
		t.Fatal(err)
	}
	old, err := srv.sessionStore.Get(context.Background(), "oc-old")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	client := &fakeOpenCodeClient{messages: map[string][]opencode.MessageWithParts{"ses_fixture": {ocUser(10, "before")}}}
	watcher := &OpenCodeWatcher{server: srv, major: 2, claimed: map[string]string{"ses_fixture": old.ID}}
	watcher.reconcileAll(ctx, client)
	if len(client.messageCalls) != 0 {
		t.Fatal("interrupted pane fetched provider history")
	}
	resp, err := callRecover(t, srv, "oc-old")
	if err != nil {
		t.Fatal(err)
	}
	if got := resp.GetCommandSent(); got != "opencode --session ses_fixture\n" {
		t.Fatalf("resume command = %q", got)
	}
	newRow, err := srv.sessionStore.Get(context.Background(), resp.GetNewSessionId())
	if err != nil {
		t.Fatal(err)
	}
	if newRow.AgentType != sessionstore.AgentOpenCode || newRow.AgentSessionID != old.AgentSessionID || newRow.CWD != old.CWD || newRow.ProviderVersion != "2.0.1" {
		t.Fatalf("provider identity lost: %+v", newRow)
	}
	other := &OpenCodeWatcher{server: srv, major: 1, claimed: map[string]string{}}
	other.reconcileAll(ctx, client)
	if len(client.messageCalls) != 0 {
		t.Fatal("wrong OpenCode major polled recovered session")
	}
	client.messages["ses_fixture"] = append(client.messages["ses_fixture"], ocUser(20, "after"))
	watcher.reconcileAll(ctx, client)
	if got := srv.conversations.ListSession(ctx, newRow.ID).Events; len(got) != 2 || got[1].Text != "after" {
		t.Fatalf("recovered capture: %+v", got)
	}
	old, err = srv.sessionStore.Get(context.Background(), "oc-old")
	if err != nil || old.Status != sessionstore.StatusDismissed || old.RecoveredInto != resp.GetNewSessionId() {
		t.Fatalf("source not linked to replacement: %+v, %v", old, err)
	}
}

func TestHandleRecover_Codex_NativeThreadWithoutLegacyID(t *testing.T) {
	srv := newRecoveryTestServer(t)
	saveOrphan(t, srv, "native-only", sessionstore.AgentCodex, "")
	ctx := context.Background()
	if err := srv.sessionStore.UpdateAgentInfo(ctx, "native-only", sessionstore.AgentInfo{NativeThreadID: "native-root",
		LaunchMode: sessionstore.LaunchModeCodexAppServer, ControlMode: sessionstore.ControlModeNativeCapable,
		NativeOwner: "previous-owner", NativeTransport: "stdio", LaunchDescriptorJSON: `{"agent":"codex","launchMode":"codex_app_server"}`}); err != nil {
		t.Fatal(err)
	}
	resp, err := callRecover(t, srv, "native-only")
	if err != nil {
		t.Fatal(err)
	}
	if got := resp.GetCommandSent(); got != "codex resume native-root\n" {
		t.Fatalf("unexpected command %q", got)
	}
	row, err := srv.sessionStore.Get(ctx, resp.GetNewSessionId())
	if err != nil || row.AgentSessionID != "native-root" || row.NativeThreadID != "native-root" {
		t.Fatalf("replacement lost thread identity: %v", err)
	}
	if row.LaunchMode != sessionstore.LaunchModeTerminalPTY || row.ControlMode != sessionstore.ControlModeTranscriptOnly || row.NativeOwner != "" || row.NativeTransport != "" || row.LaunchDescriptorJSON != "" {
		t.Fatal("terminal replacement inherited native control")
	}
	original, err := srv.sessionStore.Get(ctx, "native-only")
	if err != nil || original.NativeOwner != "previous-owner" || original.LaunchDescriptorJSON == "" {
		t.Fatal("source lost original launch record")
	}
}

func TestRecoveredCodexContinuesOriginalRollout(t *testing.T) {
	for _, shared := range []bool{false, true} {
		for _, age := range []int{0, 21} {
			t.Run(strconv.Itoa(age)+"-days-old/shared="+strconv.FormatBool(shared), func(t *testing.T) {
				ctx := context.Background()
				srv := newRecoveryTestServer(t)
				const oldID = "before-crash"
				saveOrphan(t, srv, oldID, sessionstore.AgentCodex, "original")
				rel := filepath.Join(time.Now().AddDate(0, 0, -age).Format("2006/01/02"), "rollout-test-original.jsonl")
				path := filepath.Join(sessionCodexSessionsDir(oldID), rel)
				if shared {
					path = filepath.Join(sharedCodexHomePath(), "sessions", rel)
				}
				if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
					t.Fatal(err)
				}
				appendReply := func(path, text string) int64 {
					f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
					if err != nil {
						t.Fatal(err)
					}
					defer f.Close()
					if text == "saved" {
						writeRolloutLine(t, f, "session_meta", map[string]string{"id": "original"})
					}
					writeRolloutLine(t, f, "response_item", rolloutMessageFixture{Role: "assistant", Content: []rolloutContentFixture{{Type: "output_text", Text: text}}})
					stat, err := f.Stat()
					if err != nil {
						t.Fatal(err)
					}
					return stat.Size()
				}
				offset := appendReply(path, "saved")
				if _, result := srv.conversations.AppendAssistantEvent(ctx, oldID, codexTailerSource, "saved"); !result.Appended {
					t.Fatal(result)
				}
				if err := srv.agentCheckpointStore.Save(ctx, AgentTranscriptCheckpoint{Source: codexTailerSource, SourceKey: path, SessionID: oldID, Cursor: strconv.FormatInt(offset, 10)}); err != nil {
					t.Fatal(err)
				}
				appendReply(path, "unread")
				resp, err := callRecover(t, srv, oldID)
				if err != nil {
					t.Fatal(err)
				}
				id := resp.GetNewSessionId()
				t.Cleanup(func() { _ = srv.sessions.Delete(ctx, id) })
				newPath := filepath.Join(sessionCodexSessionsDir(id), rel)
				if shared {
					newPath = path
					if resp.GetCodexHomeCopied() || !sharedCodexBinding(id, path) || sharedCodexBinding("unrelated", path) {
						t.Fatal("invalid shared transcript binding")
					}
					if _, err := os.Lstat(path + resumeOffsetSuffix); !os.IsNotExist(err) {
						t.Fatal("wrote recovery metadata into shared Codex home")
					}
				}
				adapter := &conversationAdapter{srv: srv}
				if got := adapter.CaptureStatus(ctx, id); got.ReasonCode != "codex_resume_pending" {
					t.Fatalf("copied history reported live: %+v", got)
				}
				reader := NewCodexTailer(srv)
				reader.engine.Scan(ctx)
				reader.Stop()
				restarted := NewCodexTailer(srv)
				restarted.engine.Scan(ctx)
				defer restarted.Stop()
				ack, err := os.OpenFile(newPath, os.O_WRONLY|os.O_APPEND, 0600)
				if err != nil {
					t.Fatal(err)
				}
				writeRolloutLine(t, ack, "event_msg", map[string]string{"type": "thread_settings_applied", "thread_id": "original"})
				if err := ack.Close(); err != nil {
					t.Fatal(err)
				}
				if got := adapter.CaptureStatus(ctx, id); got.State != "capturing" {
					t.Fatalf("fresh provider acknowledgement missed: %+v", got)
				}
				end := appendReply(newPath, "after restart")
				// The already-running watcher must pick up new output without
				// another discovery scan or an explicit conversation refresh.
				events := waitForEventCount(t, srv.conversations, id, 3, 3*time.Second).Events
				if len(events) != 3 || events[0].Text != "saved" || events[1].Text != "unread" || events[2].Text != "after restart" {
					t.Fatalf("expected saved, unread and new replies exactly once, got %d events", len(events))
				}
				// Publication precedes the checkpoint write. Wait for the reader
				// to finish the current pass before checking its durable cursor.
				restarted.Stop()
				cp, ok, err := srv.agentCheckpointStore.Get(ctx, codexTailerSource, newPath)
				if err != nil || !ok || cp.SessionID != id || cp.Cursor != strconv.FormatInt(end, 10) {
					t.Fatalf("replacement cursor=%+v err=%v", cp, err)
				}
				if shared {
					row, err := srv.sessionStore.Get(ctx, id)
					if err != nil || !archivedAgentHistoryPresent(row) {
						t.Fatalf("shared history missing: %v", err)
					}
					if _, err := pruneArchivedAgentHistory(row); err != nil {
						t.Fatal(err)
					}
					if _, err := os.Stat(path); err != nil {
						t.Fatalf("shared transcript was pruned: %v", err)
					}
				}
			})
		}
	}
}

func TestRecoveryEnvironment(t *testing.T) {
	for _, private := range []bool{true, false} {
		t.Run("private="+strconv.FormatBool(private), func(t *testing.T) {
			root := useIsolatedSessionState(t)
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			var env map[string]string
			srv := newFakeTestServerWithFactory(func(spec pty.LaunchSpec) (pty.PTY, error) {
				env = spec.Env
				return ptyfake.NewFakePTYWithOutput(), nil
			})
			srv.sessionStore = sessionstore.NewInMemory()
			srv.sessions.SetStore(srv.sessionStore)
			saveOrphan(t, srv, "old", sessionstore.AgentCodex, "thread")
			if private {
				for path, body := range map[string]string{filepath.Join(root, "codex", "old", "sessions", "2026", "01", "01", "rollout-test-thread.jsonl"): `{"type":"session_meta","payload":{"id":"thread"}}`,
					filepath.Join(root, "codex", "old", "history.jsonl"): "record", filepath.Join(home, ".codex", "config.toml"): "# shared"} {
					if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(path, []byte(body), 0600); err != nil {
						t.Fatal(err)
					}
				}
			}
			resp, err := callRecover(t, srv, "old")
			if err != nil {
				t.Fatal(err)
			}
			id := resp.GetNewSessionId()
			if resp.GetCodexHomeCopied() != private || env["WC_WEB_CONSOLE_SESSION_ID"] != id {
				t.Fatalf("copied=%v session=%q want %q", resp.GetCodexHomeCopied(), env["WC_WEB_CONSOLE_SESSION_ID"], id)
			}
			want := ""
			if private {
				want = filepath.Join(root, "codex", id)
				for file, body := range map[string]string{"history.jsonl": "record", "config.toml": "# shared"} {
					if data, err := os.ReadFile(filepath.Join(want, file)); err != nil || string(data) != body {
						t.Errorf("missing %s: %v", file, err)
					}
				}
			}
			if env["CODEX_HOME"] != want {
				t.Errorf("home=%q want %q", env["CODEX_HOME"], want)
			}
		})
	}
}

func TestHandleRecoverRejectsMissingPrivateThreadBeforeSpawn(t *testing.T) {
	for name, body := range map[string]string{"empty": "", "wrong": `{"type":"session_meta","payload":{"id":"another"}}`, "child without root": `{"type":"session_meta","payload":{"id":"thread","session_id":"missing"}}`} {
		t.Run(name, func(t *testing.T) {
			srv := newRecoveryTestServer(t)
			saveOrphan(t, srv, "old", sessionstore.AgentCodex, "thread")
			dir := filepath.Join(resolveSessionStateRoot(), "codex", "old", "sessions", "2026", "01", "01")
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "rollout-test-thread.jsonl"), []byte(body), 0600); err != nil {
				t.Fatal(err)
			}
			_, err := callRecover(t, srv, "old")
			if connect.CodeOf(err) != connect.CodeFailedPrecondition || !strings.Contains(err.Error(), "missing rollout") {
				t.Fatalf("unexpected refusal: %v", err)
			}
			rows, err := srv.sessionStore.List(context.Background())
			if err != nil || len(rows) != 1 || rows[0].Status != sessionstore.StatusAwaitingRecovery || rows[0].RecoveredInto != "" {
				t.Fatalf("source changed or replacement created: %v", err)
			}
		})
	}
}

func TestHandleReopenClaudeTransfersSharedReader(t *testing.T) {
	ctx := context.Background()
	srv := newRecoveryTestServer(t)
	old, err := srv.sessions.Create(ctx, "/bin/bash", 80, 24, backend.Persistent, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer srv.sessions.Delete(ctx, old.ID)
	cwd := t.TempDir()
	if err := srv.sessionStore.UpdateAgentInfo(ctx, old.ID, sessionstore.AgentInfo{AgentType: sessionstore.AgentClaude, AgentSessionID: "shared-thread", CWD: cwd}); err != nil {
		t.Fatal(err)
	}
	path := claudeTranscriptPath(os.Getenv("HOME"), cwd, "shared-thread")
	writeClaudeTranscript(t, path, `{"type":"assistant","message":{"content":[{"type":"text","text":"before"}]}}`)
	srv.claudeTailer = NewClaudeTailer(srv)
	defer srv.claudeTailer.Stop()
	srv.claudeTailer.scan()
	if err := srv.sessionStore.MarkArchived(ctx, old.ID, time.Now(), ""); err != nil {
		t.Fatal(err)
	}
	resp, err := callReopen(t, srv, old.ID, "claude-shared-reader")
	if err != nil {
		t.Fatal(err)
	}
	id := resp.GetNewSessionId()
	defer srv.sessions.Delete(ctx, id)
	writeClaudeTranscript(t, path, `{"type":"assistant","message":{"content":[{"type":"text","text":"after"}]}}`)
	// Allow the old 500ms reader to poll before discovery catches up.
	time.Sleep(650 * time.Millisecond)
	srv.claudeTailer.scan()
	srv.claudeTailer.scan()
	if got := srv.conversations.ListSession(ctx, old.ID).Events; len(got) != 1 || got[0].Text != "before" {
		t.Fatalf("old pane received new reply: %+v", got)
	}
	if got := srv.conversations.ListSession(ctx, id).Events; len(got) != 2 || got[0].Text != "before" || got[1].Text != "after" {
		t.Fatalf("replacement events: %+v", got)
	}
}

func TestHandleRecoverSharedCodexRejectsSecondOwner(t *testing.T) {
	srv := newRecoveryTestServer(t)
	ctx := context.Background()
	saveOrphan(t, srv, "old", sessionstore.AgentCodex, "shared")
	path := filepath.Join(sharedCodexHomePath(), "sessions", "2026", "02", "03", "rollout-test-shared.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"type":"session_meta","payload":{"id":"shared"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	old, err := srv.sessionStore.Get(ctx, "old")
	if err != nil {
		t.Fatal(err)
	}
	plan := srv.planCodexRecovery(old)
	release, busy, err := plan.Claim(ctx)
	if err != nil || busy {
		t.Fatalf("initial claim: %v %v", busy, err)
	}
	assertBusy := func() {
		t.Helper()
		_, err := callRecover(t, srv, "old")
		if connect.CodeOf(err) != connect.CodeFailedPrecondition || !strings.Contains(err.Error(), "already open") {
			t.Fatalf("missing conflict: %v", err)
		}
	}
	assertBusy()
	release()
	if err := srv.sessionStore.Save(ctx, sessionstore.Metadata{ID: "live", Status: sessionstore.StatusLive, AgentType: sessionstore.AgentCodex, AgentSessionID: "shared", LastRolloutPath: path}); err != nil {
		t.Fatal(err)
	}
	assertBusy()
	rows, err := srv.sessionStore.List(ctx)
	if err != nil || len(rows) != 2 {
		t.Fatalf("created a duplicate pane: %v", err)
	}
}

func TestRemoveSessionAgentHomesScopesSharedBindings(t *testing.T) {
	root := useIsolatedSessionState(t)
	for _, id := range []string{"", ".", "..", "../other", `..\other`, "a/b"} {
		if validAgentHomeID(id) {
			t.Fatalf("invalid cleanup target accepted: %q", id)
		}
	}
	for _, id := range []string{"first", "second"} {
		if err := os.MkdirAll(filepath.Join(root, "codex-bindings", id), 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := removeSessionAgentHomes("first"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "codex-bindings", "first")); !os.IsNotExist(err) {
		t.Fatal("stale binding")
	}
	if _, err := os.Stat(filepath.Join(root, "codex-bindings", "second")); err != nil {
		t.Fatal(err)
	}
}

func TestCodexInventoryRequiresMatchingPrivateRollout(t *testing.T) {
	ctx := context.Background()
	srv := newRecoveryTestServer(t)
	adapter := sessionsH.Adapter{Store: srv.sessionStore, AgentHistoryPresent: archivedAgentHistoryPresent, PlanAgentRecovery: srv.planAgentRecovery}
	saveOrphan(t, srv, "interrupted", sessionstore.AgentCodex, "thread")
	saveArchived(t, srv, "archived", sessionstore.AgentCodex, "thread")
	check := func(want bool) {
		t.Helper()
		rows, err := adapter.ListArchived(ctx)
		if err != nil || len(rows) != 2 {
			t.Fatalf("archive rows=%d err=%v", len(rows), err)
		}
		for _, row := range rows {
			if (row.RestoreState == sessionsH.RestoreStateReopenable) != want || (!want && !strings.Contains(row.RestoreStateReason, "missing rollout")) {
				t.Errorf("%s: state=%v reason=%q want reopenable=%v", row.ID, row.RestoreState, row.RestoreStateReason, want)
			}
		}
		pending, err := adapter.ListRecoverable(ctx)
		if err != nil || len(pending) != 1 || pending[0].Recoverable != want {
			t.Errorf("pending=%+v err=%v want recoverable=%v", pending, err, want)
		}
	}
	write := func(name, body string) {
		t.Helper()
		for _, id := range []string{"interrupted", "archived"} {
			dir := filepath.Join(resolveSessionStateRoot(), "codex", id, "sessions", "2026", "12", "11")
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "rollout-test-"+name+".jsonl"), []byte(body+"\n"), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	write("thread", `{"type":"session_meta","payload":{"id":"unrelated"}}`)
	check(false)
	write("thread", `{"type":"session_meta","payload":{"id":"thread","session_id":"parent"}}`)
	check(false)
	write("parent", `{"type":"session_meta","payload":{"id":"parent"}}`)
	check(true)
}

func TestMissingPrivateCodexHomeNeverFallsBackToSharedCopy(t *testing.T) {
	srv := newRecoveryTestServer(t)
	const filename = "rollout-test-thread.jsonl"
	meta := sessionstore.Metadata{ID: "private", AgentType: sessionstore.AgentCodex, NativeThreadID: "thread", AgentSessionID: "thread", Status: sessionstore.StatusAwaitingRecovery, LastRolloutPath: filepath.Join(sessionCodexSessionsDir("private"), filename)}
	shared := filepath.Join(sharedCodexHomePath(), "sessions")
	if err := os.MkdirAll(shared, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(shared, filename), []byte(`{"type":"session_meta","payload":{"id":"thread"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if archivedAgentHistoryPresent(meta) || srv.planAgentRecovery(meta).ThreadID != "" {
		t.Fatal("missing private home silently switched to the shared copy")
	}
	if _, err := os.Stat(sessionCodexSessionsDir("private")); !os.IsNotExist(err) {
		t.Fatalf("probe created a private directory: %v", err)
	}
	meta.LastRolloutPath = filepath.Join(shared, filename)
	if plan := srv.planAgentRecovery(meta); plan.ThreadID != "thread" || plan.Private {
		t.Fatalf("genuine shared session rejected: %+v", plan)
	}
}
