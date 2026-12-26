package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/database"
	conversationconnect "github.com/vrooli/vrooli/packages/proto/gen/go/web-console/v1/conversation/conversation_v1connect"
	sessionsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/web-console/v1/sessions/sessions_v1connect"
	continuityH "web-console/handlers/continuity"
	conversationH "web-console/handlers/conversation"
	sessionsH "web-console/handlers/sessions"
	"web-console/internal/continuity"
	"web-console/internal/sessionstore"
	"web-console/internal/workspace"
)

// Optional bridge to the same Messages pane used by the silent stream probe.
// Subscribe before submitting the resumed turn and reload only after seeing it.
func observeRecoveryBrowser(t *testing.T, srv *Server, id string, loseOwner func()) func() {
	t.Helper()
	bundle := os.Getenv("WC_TEST_MESSAGES_BUNDLE")
	if bundle == "" || id == "" {
		return func() {}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	t.Cleanup(cancel)
	cmd := recoveryBrowserCommand(ctx, t, srv, bundle, id, nil)
	input, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	output, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if cmd.ProcessState == nil {
			cancel()
			_ = cmd.Wait()
		}
	})
	send := func() {
		t.Helper()
		if err := json.NewEncoder(input).Encode(srv.conversations.ListSession(ctx, id).Events); err != nil {
			t.Fatal(err)
		}
	}
	send()
	signals := bufio.NewReader(output)
	if ready, err := signals.ReadString('\n'); err != nil || ready != "ready\n" {
		t.Fatalf("browser failed before follow-up: %q %v", ready, err)
	}
	return func() {
		t.Helper()
		send()
		if loseOwner != nil {
			// Wait for the replacement EventSource after reload. No focus,
			// reconnect or manual refresh should be needed to see the loss.
			if _, err := fmt.Fprintln(input, "disconnect"); err != nil {
				t.Fatal(err)
			}
			if ready, err := signals.ReadString('\n'); err != nil || ready != "watching\n" {
				t.Fatalf("reader not watching: %q %v", ready, err)
			}
			loseOwner()
		}
		input.Close()
		if err := cmd.Wait(); err != nil {
			t.Fatalf("browser recovery: %v", err)
		}
		if loseOwner != nil {
			t.Log("Native owner loss visible with transcript intact")
		}
		t.Log("Messages pane verified before follow-up, live and after reload")
	}
}

func recoveryBrowserCommand(ctx context.Context, t *testing.T, srv *Server, bundle, id string, setup func(*http.ServeMux)) *exec.Cmd {
	t.Helper()
	mux := http.NewServeMux()
	assets := http.FileServer(http.Dir(bundle))
	mux.Handle("/probe.js", assets)
	mux.Handle("/style.css", assets)
	mux.HandleFunc("/api/v1/events/stream", srv.handleEventStream)
	path, handler := conversationconnect.NewConversationServiceHandler(conversationH.NewConnectHandler(conversationH.Deps{Service: newConversationAdapter(srv)}))
	mux.Handle(path+"Get", handler)
	if setup != nil {
		setup(mux)
	}
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	cmd := exec.CommandContext(ctx, os.Getenv("WC_TEST_PYTHON"), "../ui/tests/e2e/native-messages.py", server.URL, id)
	cmd.Env = append(os.Environ(), "PYTHONPATH="+os.Getenv("WC_TEST_PYTHONPATH"))
	cmd.Stderr = os.Stderr
	return cmd
}

func TestArchiveBrowserPerformance(t *testing.T) {
	bundle := os.Getenv("WC_TEST_MESSAGES_BUNDLE")
	if bundle == "" {
		t.Skip("run stream-recovery.py --archive-performance")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("WC_SESSION_STATE_ROOT", t.TempDir())
	dir := filepath.Join(home, ".codex", "sessions", "2026", "01", "01")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for n := 1; n <= 1000; n++ {
		path := filepath.Join(dir, fmt.Sprintf("rollout-test-thread-%d.jsonl", n))
		body := fmt.Sprintf(`{"type":"session_meta","payload":{"id":"thread-%d"}}`, n)
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	db := setupTestDB(t)
	if err := ensureConversationProjectionIndex(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	_, err := db.Exec(`
 WITH RECURSIVE seq(n) AS (VALUES(1) UNION ALL SELECT n+1 FROM seq WHERE n<1000)
 INSERT INTO sessions(id,status,agent_type,agent_session_id,display_label,cwd,orphaned_at,shell)
 SELECT printf('pane-%04d',n),'awaiting_recovery','codex','thread-'||n,'Conversation '||n,'/workspace/console','2026-01-01T00:00:00Z','/bin/sh' FROM seq;
 INSERT INTO conversation_sessions(session_id,last_sequence) SELECT id,200 FROM sessions;
 INSERT INTO conversation_catalog(session_id,agent_type,lifecycle_state,created_at,last_activity_at) SELECT id,agent_type,'interrupted',created_at,orphaned_at FROM sessions;
 WITH RECURSIVE seq(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM seq WHERE i<200)
 INSERT INTO conversation_events(id,session_id,sequence,source,role,text,created_at,delivery_state,tts_state,consumption_state,author)
 SELECT session_id||'-'||i,session_id,i,'test','assistant','Saved reply '||i,'2026-01-01T00:00:00Z','received','idle','new','agent' FROM conversation_sessions CROSS JOIN seq`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE sessions SET last_rollout_path =
		CASE WHEN id <= 'pane-0500' THEN ? ELSE ? END || agent_session_id || '.jsonl'`,
		filepath.Join(dir, "rollout-test-"), filepath.Join(dir, "rollout-old-")); err != nil {
		t.Fatal(err)
	}
	store := sessionstore.NewSQL(db)
	srv := &Server{db: database.NewFromPrimary(db), sessionStore: store, conversations: NewConversationStoreWithRepository(NewSQLConversationRepository(db)), hub: NewConversationHub()}
	adapter := &sessionsH.Adapter{Store: store, Conversations: srv.conversations, Workspace: workspace.NewSQLStore(db), ContinuityCatalog: continuity.NewSQLCatalogStore(db)}
	var pinned, moved atomic.Int64
	adapter.InterruptedCodexHistory = func(ctx context.Context) func(sessionstore.Metadata) (string, bool) {
		check := interruptedCodexHistory(ctx)
		return func(m sessionstore.Metadata) (string, bool) {
			path, ok := check(m)
			if ok && path != "" {
				if path == m.LastRolloutPath {
					pinned.Add(1)
				} else {
					moved.Add(1)
				}
			}
			return path, ok
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	t.Cleanup(cancel)
	cmd := recoveryBrowserCommand(ctx, t, srv, bundle, "archive-performance", func(routes *http.ServeMux) {
		path, handler := sessionsconnect.NewSessionsServiceHandler(sessionsH.NewConnectHandler(sessionsH.Deps{Service: adapter}))
		routes.Handle(path+"ListArchived", handler)
		health := mux.NewRouter()
		continuityH.Module(continuityH.ModuleDeps{Service: srv}).Mount(health)
		routes.Handle("/", health)
	})
	output, err := cmd.Output()
	if err != nil {
		t.Fatalf("archive probe: %v %s", err, output)
	}
	t.Log(string(output))
	if pinned.Load() != 3000 || moved.Load() != 3000 {
		t.Fatalf("verified %d pinned and %d moved paths, expected 500 each per sample", pinned.Load(), moved.Load())
	}
}
