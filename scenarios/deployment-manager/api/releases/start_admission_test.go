package releases

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	ledger "deployment-manager/internal/releases"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/storage"
)

// Stop just after enqueue, before the worker can acquire a lease or dispatch.
// The release, operation, replay and restart paths all use the SQLite ledger.
type interruptedWorker struct {
	*SQLRepository
	attempt chan string
}

func (w *interruptedWorker) AcquireOperationLease(_ context.Context, id, _ string, _ time.Duration) (*OperationLease, bool, error) {
	w.attempt <- id
	return nil, false, nil
}

func openLaunchLedger(t *testing.T, path string) (*sql.DB, *Handler, <-chan string) {
	t.Helper()
	dsn, err := storage.SQLiteDSNAt(path, storage.SQLiteTuning{})
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(ledger.Schema() + ledger.IndexesSchema()); err != nil {
		t.Fatal(err)
	}
	repo := &interruptedWorker{NewSQLRepository(db), make(chan string, 4)}
	h := NewHandler(repo, newMockLPBSConfig(), nil, &mockOrch{}, nil).
		WithAuthorization(func(context.Context) error { return nil }).WithDurableOperations(true)
	return db, h, repo.attempt
}

func requireLaunchAttempt(t *testing.T, attempts <-chan string, operationID string) {
	t.Helper()
	select {
	case id := <-attempts:
		if id != operationID {
			t.Fatalf("worker received %s, want %s", id, operationID)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("worker did not receive %s", operationID)
	}
}

type launchReply struct {
	Code      int
	Operation string `json:"operation_id"`
	Release   string `json:"release_id"`
	Replay    bool   `json:"idempotent_replay"`
	Error     string `json:"error"`
}

func submitLaunch(h *Handler, key string) launchReply {
	body := fmt.Sprintf(`{"git_commit_hash":"commit","release_version":"1","platforms":["linux-x64"],"idempotency_key":%q}`, key)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/profiles/lpbs-prod/releases/start", strings.NewReader(body))
	w := httptest.NewRecorder()
	h.Start(w, mux.SetURLVars(req, map[string]string{"id": "lpbs-prod"}))
	out := launchReply{Code: w.Code}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		out.Error = err.Error()
	}
	return out
}

func TestLaunchAdmissionSurvivesInterruption(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ledger.db")
	old, _, _ := openLaunchLedger(t, path)
	// A pre-upgrade process committed a lock and stopped during validation.
	if _, err := old.Exec(`CREATE TABLE IF NOT EXISTS release_profile_locks (
		profile_id TEXT PRIMARY KEY, acquired_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP);
		INSERT INTO release_profile_locks VALUES ('lpbs-prod', datetime('now','-30 days'))`); err != nil {
		t.Fatal(err)
	}
	old.Close()
	db, h, attempts := openLaunchLedger(t, path)
	if err := h.ResumeOperations(t.Context()); err != nil {
		t.Fatal(err)
	}
	first := submitLaunch(h, "new")
	if first.Code != http.StatusOK || first.Operation == "" {
		t.Fatalf("stale lock blocked start: %+v", first)
	}
	requireLaunchAttempt(t, attempts, first.Operation)
	db.Close()

	// Reopen the queued operation, then replay the old process's late cleanup.
	db, h, attempts = openLaunchLedger(t, path)
	if err := h.ResumeOperations(t.Context()); err != nil {
		t.Fatal(err)
	}
	requireLaunchAttempt(t, attempts, first.Operation)
	if _, err := db.Exec("DELETE FROM release_profile_locks WHERE profile_id='lpbs-prod'"); err != nil {
		t.Fatal(err)
	}
	assertLaunchPair(t, first, submitLaunch(h, "new"), true)
	assertLaunchPair(t, first, submitLaunch(h, "rival"), false)
}

func assertLaunchPair(t *testing.T, first, second launchReply, sameKey bool) {
	t.Helper()
	if first.Code != http.StatusOK || first.Operation != operationIDForRelease(first.Release) || first.Operation != second.Operation {
		t.Fatalf("expected one operation: first=%+v second=%+v", first, second)
	}
	if sameKey {
		if second.Code != http.StatusOK || !second.Replay {
			t.Fatalf("expected replay: %+v", second)
		}
	} else if second.Code != http.StatusConflict || second.Error != "release_in_flight" || second.Release != first.Release {
		t.Fatalf("expected conflict identifying the winner: %+v", second)
	}
}

// Both callers finish validation before either can write. Independent pools
// ensure the SQLite admission guard decides the winner.
func raceLaunches(t *testing.T, h1, h2 *Handler, secondKey string) (launchReply, launchReply) {
	t.Helper()
	ready := make(chan struct{}, 2)
	proceed := make(chan struct{})
	results := make(chan launchReply, 2)
	start := func(h *Handler, key string) {
		h.WithActorResolver(func(context.Context) (string, error) {
			ready <- struct{}{}
			<-proceed
			return "operator", nil
		})
		results <- submitLaunch(h, key)
	}
	go start(h1, "first")
	go start(h2, secondKey)
	for range 2 {
		select {
		case <-ready:
		case <-time.After(5 * time.Second):
			close(proceed)
			t.Fatal("admission was blocked before validation finished")
		}
	}
	close(proceed)
	first, second := <-results, <-results
	if first.Code != http.StatusOK || first.Replay {
		return second, first
	}
	return first, second
}

func TestLaunchAdmissionConcurrentRequests(t *testing.T) {
	for _, key := range []string{"first", "rival"} {
		t.Run(key, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "ledger.db")
			db, h1, _ := openLaunchLedger(t, path)
			_, h2, _ := openLaunchLedger(t, path)
			first, second := raceLaunches(t, h1, h2, key)
			assertLaunchPair(t, first, second, key == "first")
			var releases, platforms, operations int
			err := db.QueryRow(`SELECT (SELECT count(*) FROM releases), (SELECT count(*) FROM release_platforms), (SELECT count(*) FROM release_operations)`).Scan(&releases, &platforms, &operations)
			if err != nil || releases != 1 || platforms != 1 || operations != 1 {
				t.Fatalf("releases=%d platforms=%d operations=%d err=%v", releases, platforms, operations, err)
			}
		})
	}
}

func TestLaunchAdmissionCompletedWinnerRetainsKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ledger.db")
	db, h, _ := openLaunchLedger(t, path)
	_, rival, attempts := openLaunchLedger(t, path)
	var winner launchReply
	h.WithActorResolver(func(context.Context) (string, error) {
		winner = submitLaunch(rival, "same")
		requireLaunchAttempt(t, attempts, winner.Operation)
		_, err := db.Exec("UPDATE release_operations SET status='complete' WHERE id=?", winner.Operation)
		return "operator", err
	})
	got := submitLaunch(h, "same")
	assertLaunchPair(t, winner, got, true)
	next := submitLaunch(rival, "next")
	if next.Code != http.StatusOK || next.Replay || next.Operation == winner.Operation {
		t.Fatalf("new key could not advance: %+v", next)
	}
}

func TestInlineProfileLockLateCleanupPreservesCurrentOwner(t *testing.T) {
	db, repo := newAcquireSQLRepo(t)
	defer db.Close()
	take := func() func() {
		ok, release, err := repo.AcquireProfileLock(t.Context(), "lpbs-prod")
		if err != nil || !ok {
			t.Fatalf("acquired=%v err=%v", ok, err)
		}
		return release
	}
	stale := take()
	stale()
	current := take()
	defer current()
	stale()
	if ok, _, err := repo.AcquireProfileLock(t.Context(), "lpbs-prod"); err != nil || ok {
		t.Fatalf("late cleanup lost the new owner: acquired=%v err=%v", ok, err)
	}
}
