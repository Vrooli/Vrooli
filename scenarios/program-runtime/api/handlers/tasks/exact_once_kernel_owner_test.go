package tasks

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/storage"
	programsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/program-runtime/v1/programs"
	_ "modernc.org/sqlite"

	"program-runtime/internal/contracts"
	"program-runtime/internal/library"
	"program-runtime/internal/programs"
	"program-runtime/internal/sessions"
	taskstore "program-runtime/internal/tasks"
)

func TestKernelOwnerTaskDoesNotReplayAcrossInterruptionBoundaries(t *testing.T) {
	const token = "prt_resume_v1_AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	const taskID = "task-e2e-once"
	const attemptID = "attempt-e2e-once"
	cases := []struct {
		name, phase, mode, wantState, wantOutcome, wantClass string
		wantEffects                                          int32
		allowNewAttempt                                      bool
	}{
		{name: "before-start", phase: "before-start", mode: "interrupt", wantState: "uncertain", wantOutcome: "unknown"},
		{name: "after-start-before-effect", phase: "after-start-before-effect", mode: "interrupt", wantState: "uncertain", wantOutcome: "unknown"},
		{name: "after-effect-before-complete", phase: "after-effect-before-complete", mode: "interrupt", wantState: "uncertain", wantOutcome: "unknown", wantEffects: 1},
		{name: "after-complete", phase: "after-complete", mode: "interrupt", wantState: "completed", wantOutcome: "verified_success", wantEffects: 1},
		{name: "healthy-empty", mode: "healthy-empty", wantState: "completed", wantOutcome: "verified_success", allowNewAttempt: true},
		{name: "unavailable-before-effect", mode: "unavailable", wantState: "completed", wantOutcome: "failed", wantClass: "scenario_unreachable", allowNewAttempt: true},
		{name: "degraded-typed-refusal", mode: "degraded", wantState: "completed", wantOutcome: "failed", wantClass: "no_grant", allowNewAttempt: true},
		{name: "malformed-provider-response", mode: "malformed", wantState: "completed", wantOutcome: "failed", wantClass: "binding_error", allowNewAttempt: true},
		{name: "partial-effect-refusal", mode: "partial-effect", wantState: "uncertain", wantOutcome: "unknown", wantClass: "no_grant", wantEffects: 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			boundary, mode := tc.phase, tc.mode
			ctx := context.Background()
			dbPath := filepath.Join(t.TempDir(), "owner.db")
			db, dsn := openExactOnceDB(t, dbPath)
			for _, schema := range []string{taskstore.Schema(), library.Schema(), programs.Schema()} {
				_, err := db.Exec(schema)
				require.NoError(t, err)
			}
			store := taskstore.NewStore(db)
			repo := library.NewRepository(db)
			index := contracts.NewIndex()
			finish := archivedFixture(t, repo, "vrooli-memory.finish-attempt", `print({"status":"ok"})`,
				[]byte(`{"name":"vrooli-memory.finish-attempt","version":"1","inputs":{},"budget":{"output_bytes":4096}}`))
			operationSource := `import json
def failed(exc, outcome="failed", where="provider"):
    status, klass = program.classify(exc)
    return {"status":"partial","signals":{"outcome":outcome,"provider":{"status":status}},"errors":[{"class":klass,"detail":str(exc),"where":where}],"evidence":[]}
mode = inputs["mode"]
if mode == "healthy-empty":
    rows = fixture.provider.read()
    result = {"status":"ok","signals":{"outcome":"verified_success","provider":{"status":"healthy-empty"}},"errors":[],"evidence":["provider:empty"]} if rows.count() == 0 else {"status":"partial","signals":{"outcome":"failed"},"errors":[],"evidence":[]}
elif mode == "unavailable":
    try:
        rows = fixture.provider.read()
        result = {"status":"ok","signals":{"outcome":"verified_success","provider":{"status":"healthy-recovered"}},"errors":[],"evidence":["provider:recovered"]} if rows.count() == 0 else {"status":"partial","signals":{"outcome":"failed"},"errors":[],"evidence":[]}
    except program.BindingError as exc:
        result = failed(exc)
elif mode == "degraded":
    try:
        rows = fixture.provider.read()
        if rows.count() == 0:
            result = {"status":"ok","signals":{"outcome":"verified_success","provider":{"status":"healthy-recovered"}},"errors":[],"evidence":["provider:recovered"]}
        elif rows.head(1)[0].get("health") == "degraded":
            raise program.BindingError("provider reported degraded", binding_id="fixture/provider/read", status="refused", klass="no_grant")
        else:
            result = {"status":"ok","signals":{"outcome":"verified_success"},"errors":[],"evidence":["provider:healthy"]}
    except program.BindingError as exc:
        result = failed(exc)
elif mode == "malformed":
    try:
        rows = fixture.provider.read()
        result = {"status":"ok","signals":{"outcome":"verified_success","provider":{"status":"healthy-recovered"}},"errors":[],"evidence":["provider:recovered"]} if rows.count() == 0 else {"status":"partial","signals":{"outcome":"failed"},"errors":[],"evidence":[]}
    except program.BindingError as exc:
        result = failed(exc)
elif mode == "partial-effect":
    fixture.effects.first()
    try:
        fixture.effects.second()
        result = {"status":"ok","signals":{"outcome":"verified_success"},"errors":[],"evidence":["effect:first","effect:second"]}
    except program.BindingError as exc:
        result = failed(exc, outcome="unknown", where="effects.second")
else:
    result = fixture.effects.first().head(1)[0]
print(json.dumps(result))`
			operation := archivedFixture(t, repo, "fixture.accepted", operationSource, []byte(`{"name":"fixture.accepted","version":"1","inputs":{"mode":{"type":"string","required":true}},"budget":{"output_bytes":4096},"bindings":[{"id":"fixture/provider/read","effect":"read"},{"id":"fixture/effects/first","effect":"write"},{"id":"fixture/effects/second","effect":"write"}],"learning_task":{"scope":"fixture-usage","operation":"fixture.accepted","context_fields":["mode"],"outcome":{"status_path":"signals.outcome","mapping":{"verified_success":"verified_success","failed":"failed","unknown":"unknown"},"evidence_paths":["evidence"]}}}`))
			librarySpecs := []programs.LibrarySpec{
				{Name: finish.Name, Scenario: finish.Scenario, Contract: true, Current: true, Source: finish.Source, Declaration: finish.Declaration, Digest: finish.Digest},
				{Name: operation.Name, Scenario: operation.Scenario, Contract: true, Current: true, Source: operation.Source, Declaration: operation.Declaration, Digest: operation.Digest},
			}

			reached := make(chan struct{})
			release := make(chan struct{})
			var reachedOnce sync.Once
			var effectCalls atomic.Int32
			var providerCalls atomic.Int32
			var ownerMu sync.RWMutex
			var activeStore = store
			var activeBridge *Bridge
			gate := func() {
				reachedOnce.Do(func() { close(reached) })
				<-release
			}
			mux := http.NewServeMux()
			mux.HandleFunc("/internal/program-runtime/bindings/reachability", func(w http.ResponseWriter, _ *http.Request) {
				_, _ = fmt.Fprint(w, `{"fixture":{"reachable":true},"vrooli-memory":{"reachable":true}}`)
			})
			mux.HandleFunc("/internal/program-runtime/bindings/execute", func(w http.ResponseWriter, r *http.Request) {
				var body struct {
					BindingID string `json:"binding_id"`
				}
				require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
				switch body.BindingID {
				case "fixture/provider/read":
					call := providerCalls.Add(1)
					if call > 1 {
						_, _ = fmt.Fprint(w, `{"rows":[]}`)
						return
					}
					switch mode {
					case "healthy-empty":
						_, _ = fmt.Fprint(w, `{"rows":[]}`)
					case "unavailable":
						http.Error(w, `{"status":"unavailable","class":"scenario_unreachable","error":"fixture unavailable"}`, http.StatusServiceUnavailable)
					case "degraded":
						_, _ = fmt.Fprint(w, `{"rows":[{"health":"degraded"}]}`)
					case "malformed":
						_, _ = fmt.Fprint(w, `{"rows":{}}`)
					default:
						t.Errorf("unexpected provider mode %q", mode)
					}
				case "fixture/effects/first", "fixture/effects/run":
					effectCalls.Add(1)
					if boundary == "after-effect-before-complete" {
						gate()
					}
					_, _ = fmt.Fprint(w, `{"rows":[{"status":"ok","signals":{"outcome":"verified_success"},"errors":[],"evidence":["effect:local"]}]}`)
				case "fixture/effects/second":
					http.Error(w, `{"status":"refused","class":"no_grant","error":"second local effect refused"}`, http.StatusForbidden)
				default:
					t.Errorf("unexpected binding %q", body.BindingID)
				}
			})
			mux.HandleFunc("/internal/program-runtime/tasks/", func(w http.ResponseWriter, r *http.Request) {
				action := strings.TrimPrefix(r.URL.Path, "/internal/program-runtime/tasks/")
				ownerMu.RLock()
				bridge := activeBridge
				ownerMu.RUnlock()
				if action == "start" && boundary == "before-start" {
					gate()
					http.Error(w, "interrupted before start", http.StatusServiceUnavailable)
					return
				}
				if action == "start" && boundary == "after-start-before-effect" {
					response := httptest.NewRecorder()
					bridge.ServeHTTP(response, r)
					gate()
					copyExactOnceResponse(w, response)
					return
				}
				bridge.ServeHTTP(w, r)
			})
			server := httptest.NewServer(mux)
			kernel, err := filepath.Abs("../../../kernel/host/engine.py")
			require.NoError(t, err)
			runner := programs.NewSubprocessRunnerWithBindings(kernel, []programs.BindingSpec{{ID: "fixture/effects/run", Scenario: "fixture", Group: "effects", Command: "run", Effect: "write", Reachable: true, RowsField: "rows"}, {ID: "fixture/provider/read", Scenario: "fixture", Group: "provider", Command: "read", Effect: "read", Reachable: true, RowsField: "rows"}, {ID: "fixture/effects/first", Scenario: "fixture", Group: "effects", Command: "first", Effect: "write", Reachable: true, RowsField: "rows"}, {ID: "fixture/effects/second", Scenario: "fixture", Group: "effects", Command: "second", Effect: "write", Reachable: true, RowsField: "rows"}}, server.URL+"/internal/program-runtime/bindings/execute", "")
			runner.SetLibraryProvider(func() []programs.LibrarySpec { return librarySpecs })
			sessionsManager := sessions.NewManager(sessions.Options{})
			service := programs.NewService(programs.Options{Store: db, Runner: runner, OnTerminal: func(ctx context.Context, programID string) error {
				ownerMu.RLock()
				current := activeStore
				ownerMu.RUnlock()
				return current.Recover(ctx, programID)
			}})
			activeBridge = &Bridge{Store: store, Contracts: index, Library: repo, Sessions: sessionsManager, Programs: service}
			t.Cleanup(func() { _ = runner.Close(); server.Close(); _ = db.Close() })

			session, err := sessionsManager.Create(ctx, "exact-once-"+boundary, "", nil)
			require.NoError(t, err)
			source := fmt.Sprintf(`import json
r = tasks.run(operation="fixture.accepted", inputs={"mode":%q}, task_id=%q, attempt_id=%q, resume_token=%q).head(1)[0]
print(json.dumps(r))`, mode, taskID, attemptID, token)
			submit := func(source string) *programsv1.Program {
				program, submitErr := service.Submit(ctx, session.ID, source, programsv1.Provenance_PROVENANCE_TEST, false)
				require.NoError(t, submitErr)
				return program
			}
			firstResult := make(chan *programsv1.Program, 1)
			if boundary == "" {
				program := submit(source)
				require.Equal(t, programsv1.ProgramStatus_PROGRAM_STATUS_SUCCEEDED, program.Status, program.FailureDetail)
				record, getErr := store.Get(ctx, attemptID)
				require.NoError(t, getErr)
				t.Logf("fault row mode=%s program_id=%s task_id=%s attempt_id=%s result=%v state=%s outcome=%s delivery=%s effects=%d provider_calls=%d", mode, record.ProgramID, record.TaskID, record.AttemptID, record.Result, record.State, record.Outcome, record.Delivery, effectCalls.Load(), providerCalls.Load())
				require.Equal(t, tc.wantState, record.State)
				require.Equal(t, tc.wantOutcome, record.Outcome)
				require.Contains(t, program.Stdout, fmt.Sprintf(`"outcome": "%s"`, tc.wantOutcome))
				wantEnvelopeStatus := "partial"
				if tc.wantOutcome == "verified_success" {
					wantEnvelopeStatus = "ok"
				}
				require.Contains(t, program.Stdout, fmt.Sprintf(`"status": "%s"`, wantEnvelopeStatus))
				if tc.wantClass != "" {
					require.Contains(t, program.Stdout, tc.wantClass)
				}
				require.Equal(t, tc.wantEffects, effectCalls.Load())
				if mode == "healthy-empty" || mode == "unavailable" || mode == "degraded" || mode == "malformed" {
					require.EqualValues(t, 1, providerCalls.Load())
				}
				if mode == "partial-effect" {
					require.EqualValues(t, 1, effectCalls.Load())
					require.Equal(t, "blocked", record.Delivery)
				}
				runner.KillSession(session.ID)
				ownerDB, openErr := sql.Open("sqlite", dsn)
				require.NoError(t, openErr)
				ownerDB.SetMaxOpenConns(1)
				t.Cleanup(func() { _ = ownerDB.Close() })
				activeStore = taskstore.NewStore(ownerDB)
				activeBridge.Store = activeStore
				require.NoError(t, activeStore.Recover(ctx, ""))
				replay := submit(source)
				require.Equal(t, programsv1.ProgramStatus_PROGRAM_STATUS_SUCCEEDED, replay.Status, replay.FailureDetail)
				require.Equal(t, tc.wantEffects, effectCalls.Load(), "same-ID replay must not repeat local writes")
				if tc.allowNewAttempt {
					next := submit(strings.Replace(source, attemptID, "attempt-e2e-once-new", 1))
					require.Equal(t, programsv1.ProgramStatus_PROGRAM_STATUS_SUCCEEDED, next.Status, next.FailureDetail)
					require.Equal(t, tc.wantEffects, effectCalls.Load(), "no-write control must remain effect-free")
					if mode != "healthy-empty" {
						require.Contains(t, next.Stdout, `"outcome": "verified_success"`, "recovered provider should produce a healthy control")
						require.EqualValues(t, 2, providerCalls.Load())
					}
				} else {
					next := submit(strings.Replace(source, attemptID, "attempt-e2e-once-new", 1))
					require.Equal(t, programsv1.ProgramStatus_PROGRAM_STATUS_FAILED, next.Status, "unresolved partial effects must refuse a fresh attempt")
					require.Equal(t, tc.wantEffects, effectCalls.Load())
				}
				return
			}
			go func() {
				program, submitErr := service.Submit(ctx, session.ID, source, programsv1.Provenance_PROVENANCE_TEST, false)
				if submitErr != nil {
					firstResult <- &programsv1.Program{FailureDetail: submitErr.Error()}
					return
				}
				firstResult <- program
			}()
			if boundary == "after-complete" {
				select {
				case program := <-firstResult:
					require.Equal(t, programsv1.ProgramStatus_PROGRAM_STATUS_SUCCEEDED, program.Status, program.FailureDetail)
				case <-time.After(20 * time.Second):
					t.Fatal("task kernel did not complete")
				}
				record, getErr := store.Get(ctx, attemptID)
				require.NoError(t, getErr)
				require.Equal(t, "completed", record.State)
				runner.KillSession(session.ID)
				ownerMu.Lock()
				ownerDB, openErr := sql.Open("sqlite", dsn)
				if openErr != nil {
					ownerMu.Unlock()
					t.Fatal(openErr)
				}
				ownerDB.SetMaxOpenConns(1)
				t.Cleanup(func() { _ = ownerDB.Close() })
				activeStore = taskstore.NewStore(ownerDB)
				activeBridge.Store = activeStore
				ownerMu.Unlock()
				require.NoError(t, activeStore.Recover(ctx, ""))
				second := submit(source)
				require.Equal(t, programsv1.ProgramStatus_PROGRAM_STATUS_SUCCEEDED, second.Status, second.FailureDetail)
				require.Contains(t, second.Stdout, "effect:local")
				require.EqualValues(t, 1, effectCalls.Load(), "completed receipt replay must return stored result without effect execution")
				return
			}
			select {
			case <-reached:
			case <-time.After(20 * time.Second):
				t.Fatal("kernel did not reach interruption boundary")
			}
			runner.KillSession(session.ID)
			close(release)
			select {
			case program := <-firstResult:
				require.Equal(t, programsv1.ProgramStatus_PROGRAM_STATUS_FAILED, program.Status)
			case <-time.After(20 * time.Second):
				t.Fatal("interrupted task kernel did not terminate")
			}
			ownerMu.Lock()
			ownerDB, openErr := sql.Open("sqlite", dsn)
			if openErr != nil {
				ownerMu.Unlock()
				t.Fatal(openErr)
			}
			ownerDB.SetMaxOpenConns(1)
			t.Cleanup(func() { _ = ownerDB.Close() })
			activeStore = taskstore.NewStore(ownerDB)
			activeBridge.Store = activeStore
			ownerMu.Unlock()
			require.NoError(t, activeStore.Recover(ctx, ""))
			uncertain, err := activeStore.Get(ctx, attemptID)
			require.NoError(t, err)
			require.Equal(t, "uncertain", uncertain.State)
			require.Equal(t, "unknown", uncertain.Outcome)
			require.Equal(t, "blocked", uncertain.Delivery)
			wantEffects := int32(0)
			if boundary == "after-effect-before-complete" {
				wantEffects = 1
			}
			require.Equal(t, wantEffects, effectCalls.Load())

			retry := submit(source)
			require.Equal(t, programsv1.ProgramStatus_PROGRAM_STATUS_FAILED, retry.Status)
			nextAttempt := strings.Replace(source, attemptID, "attempt-e2e-once-new", 1)
			next := submit(nextAttempt)
			require.Equal(t, programsv1.ProgramStatus_PROGRAM_STATUS_FAILED, next.Status)
			inspection := fmt.Sprintf("import json\nr=tasks.get(attempt_id=%q,resume_token=%q).head(1)[0]\nprint(json.dumps({k:r[k] for k in ('state','outcome','delivery')}))", attemptID, token)
			inspected := submit(inspection)
			require.Equal(t, programsv1.ProgramStatus_PROGRAM_STATUS_SUCCEEDED, inspected.Status, inspected.FailureDetail)
			for _, state := range []string{`"state": "uncertain"`, `"outcome": "unknown"`, `"delivery": "blocked"`} {
				require.Contains(t, inspected.Stdout, state)
			}
			require.Equal(t, wantEffects, effectCalls.Load(), "uncertain task retry must not invoke the local effect")
		})
	}
}

func openExactOnceDB(t *testing.T, path string) (*sql.DB, string) {
	t.Helper()
	dsn, err := storage.SQLiteDSNAt(path, storage.SQLiteTuning{TxLock: "immediate"})
	require.NoError(t, err)
	db, err := sql.Open("sqlite", dsn)
	require.NoError(t, err)
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	return db, dsn
}

func copyExactOnceResponse(w http.ResponseWriter, response *httptest.ResponseRecorder) {
	for key, values := range response.Header() {
		for _, value := range values {
			w.Header().Add(key, value)
		}
	}
	w.WriteHeader(response.Code)
	_, _ = w.Write(response.Body.Bytes())
}
