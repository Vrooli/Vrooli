package learningruns

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func TestPersistedWindowsSurviveReportReconciliation(t *testing.T) {
	raw := `{"report_id":"r","status":"processing","report":{"comparison":{"baseline":{"window":{"from":"2026-01-01T00:00:00Z","to":"2026-01-08T00:00:00Z"}},"current":{"window":{"from":"2026-01-08T00:00:00Z","to":"2026-01-15T00:00:00Z"}}}}}`
	bf, bt, cf, ct, ok := persistedWindows(raw)
	if !ok || bf != "2026-01-01T00:00:00Z" || bt != "2026-01-08T00:00:00Z" || cf != "2026-01-08T00:00:00Z" || ct != "2026-01-15T00:00:00Z" {
		t.Fatalf("persisted windows=(%q,%q,%q,%q,%t)", bf, bt, cf, ct, ok)
	}
}

func TestSQLiteReportSurvivesRepositoryReopenAndScopesActor(t *testing.T) {
	path := filepath.Join(t.TempDir(), "portal.sqlite")
	open := func() *sql.DB {
		db, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		db.SetMaxOpenConns(1)
		return db
	}
	ctx := context.Background()
	db := open()
	if _, err := db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	repo := NewSQLiteRepository(db)
	now := time.Now().UTC().Format(time.RFC3339Nano)
	rec, created, err := repo.Create(ctx, Record{ID: "report-1", Actor: "alice", RequestID: "req-1", IntentDigest: "digest-1", IntentJSON: `{"target":"fixture"}`, Status: "admitting", CreatedAt: now, UpdatedAt: now})
	if err != nil || !created {
		t.Fatalf("create=(%+v,%v,%v)", rec, created, err)
	}
	rec.ProgramDigest, err = repo.PinDigest(ctx, rec.ID, rec.Actor, "task-contract-v1", false)
	if err != nil {
		t.Fatal(err)
	}
	rec.ComparisonDigest, err = repo.PinDigest(ctx, rec.ID, rec.Actor, "memory-contract-v1", true)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := repo.PinDigest(ctx, rec.ID, rec.Actor, "changed-task-contract", false); err != nil || got != "task-contract-v1" {
		t.Fatalf("task digest repin=(%q,%v)", got, err)
	}
	_, _, err = repo.Create(ctx, Record{ID: "stage-1", Actor: "alice", RequestID: "req-stage", IntentDigest: "stage-intent", IntentJSON: `{}`, Status: "running", CreatedAt: now, UpdatedAt: now})
	if err != nil {
		t.Fatal(err)
	}
	firstStage := Record{ID: "stage-1", Actor: "alice", Status: "processing", ReportJSON: `{"report":{"comparison":{"baseline":{"window":{"from":"a","to":"b"}},"current":{"window":{"from":"b","to":"c"}}}}}`}
	if _, staged, err := repo.PersistStage(ctx, firstStage); err != nil || !staged {
		t.Fatalf("first stage=(%t,%v)", staged, err)
	}
	secondStage := firstStage
	secondStage.ReportJSON = `{"report":{"comparison":{"baseline":{"window":{"from":"changed","to":"changed"}},"current":{"window":{"from":"changed","to":"changed"}}}}}`
	storedStage, staged, err := repo.PersistStage(ctx, secondStage)
	if err != nil || staged {
		t.Fatalf("competing stage=(%t,%v)", staged, err)
	}
	if bf, _, _, _, ok := persistedWindows(storedStage.ReportJSON); !ok || bf != "a" {
		t.Fatalf("first frozen interval was replaced: %s", storedStage.ReportJSON)
	}
	rec.Status = "complete"
	rec.ReportJSON = `{"report_id":"report-1","status":"complete","report":{"run":{"outcome":"ok"},"measurements":{},"comparison":{}}}`
	if err := repo.Update(ctx, rec); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	reopened := open()
	defer reopened.Close()
	reloaded, err := NewSQLiteRepository(reopened).ByID(ctx, "alice", "report-1")
	if err != nil || reloaded.ReportJSON != rec.ReportJSON || reloaded.Status != "complete" || reloaded.ProgramDigest != "task-contract-v1" || reloaded.ComparisonDigest != "memory-contract-v1" {
		t.Fatalf("reloaded=(%+v,%v)", reloaded, err)
	}
	if _, err := NewSQLiteRepository(reopened).ByID(ctx, "bob", "report-1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("other actor read err=%v", err)
	}
	if _, _, err := NewSQLiteRepository(reopened).Create(ctx, Record{ID: "report-2", Actor: "alice", RequestID: "req-1", IntentDigest: "different", IntentJSON: `{"target":"other"}`, Status: "admitting", CreatedAt: now, UpdatedAt: now}); !errors.Is(err, ErrConflict) {
		t.Fatalf("changed-intent conflict err=%v", err)
	}
}

func TestLearningMeasurementsProjectProgramRuntimeAttempt(t *testing.T) {
	got := learningMeasurements(map[string]any{
		"task_id": "task-1", "attempt_id": "attempt-1",
		"attempts": []any{map[string]any{"attempt_id": "attempt-1", "tool_round_trips": float64(4), "assertions_required": float64(10)}},
	})
	if got["tool_round_trips"] != float64(4) || got["assertions_required"] != float64(10) {
		t.Fatalf("projected measurements=%v", got)
	}
	if got["assertions_completed"] != nil || got["visual_reasoning_calls"] != nil {
		t.Fatalf("missing measurements must remain unknown: %v", got)
	}
}

func TestPendingReportUsesUIEnvelopeShape(t *testing.T) {
	data, err := json.Marshal(Envelope{ReportID: "r1", Status: "unknown", Report: PendingReport()})
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if got["report_id"] != "r1" || got["status"] != "unknown" {
		t.Fatalf("envelope=%s", data)
	}
	report, _ := got["report"].(map[string]any)
	for _, key := range []string{"run", "measurements", "comparison"} {
		if _, ok := report[key]; !ok {
			t.Fatalf("report missing %q: %s", key, data)
		}
	}
}

func TestTruncationProjectionPreservesTrueFalseAndUnknown(t *testing.T) {
	if truncationState(map[string]any{"truncated": true}) != true {
		t.Fatal("true truncation was lost")
	}
	if truncationState(map[string]any{"truncated": false}) != false {
		t.Fatal("known false truncation was lost")
	}
	if truncationState(map[string]any{}) != nil {
		t.Fatal("missing truncation evidence must stay unknown")
	}
}

type reconciliationRuntime struct {
	mu             sync.Mutex
	taskAdmissions int
	taskKeys       []string
	programs       map[string]Program
	uncertainFirst bool
	taskStdout     string
	taskLearning   string
	memoryStdout   string
}

func newReconciliationRuntime() *reconciliationRuntime {
	return &reconciliationRuntime{programs: map[string]Program{}, uncertainFirst: true}
}

func (r *reconciliationRuntime) Digest(_ context.Context, name string) (string, error) {
	if name == TaskProgram {
		return "task-contract-v1", nil
	}
	return "memory-contract-v1", nil
}

func (r *reconciliationRuntime) DeclaredExecution(_ context.Context, name, key string) (Program, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	p, found := r.programs[name+":"+key]
	return p, found, nil
}

func (r *reconciliationRuntime) RunDeclared(_ context.Context, name, digest, key, _ string, _ map[string]any) (Program, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if name == TaskProgram {
		r.taskAdmissions++
		r.taskKeys = append(r.taskKeys, key)
		if r.uncertainFirst && r.taskAdmissions == 1 {
			return Program{}, false, errors.New("transport outcome unknown")
		}
		stdout := r.taskStdout
		if stdout == "" {
			stdout = `{"status":"ok","signals":{"result":{"identity":{"context_key":"portal-do-task/v1/derived","acceptance_id":"portal.do-task/owner-receipts","acceptance_version":1,"acceptance_digest":"acceptance-digest"},"assertions":{"required":10,"completed":10,"passed":10,"results":{}},"browser":{"execution_id":"browser-run-1","workflow_id":"wf","workflow_version":2,"status":"completed"},"desktop":{"run_id":"dc-1","flow_id":"flow","flow_version":3,"device_id":"device","context_key":"owner-context","status":"passed"}}}}`
		}
		learning := r.taskLearning
		if learning == "" {
			learning = `{"task_id":"task-1","attempt_id":"attempt-1","measurements":{"assertions_required":10,"assertions_completed":10,"tool_round_trips":5}}`
		}
		p := Program{ID: "program-1", Status: "SUCCEEDED", Stdout: stdout, Learning: learning, Digest: digest}
		r.programs[name+":"+key] = p
		return p, true, nil
	}
	memoryStdout := r.memoryStdout
	if memoryStdout == "" {
		memoryStdout = `{"status":"ok","signals":{"rows":[],"reliability":{"truncated":false}}}`
	}
	p := Program{ID: "measure-" + strings.TrimPrefix(key, "portal-learning:report-1:"), Status: "SUCCEEDED", Stdout: memoryStdout, Digest: digest}
	r.programs[name+":"+key] = p
	return p, true, nil
}

func TestServicePersistsPartialOwnerReceiptAndUnknownMeasurementsOnFailure(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "learning-failure.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	repo := NewSQLiteRepository(db)
	runtime := newReconciliationRuntime()
	runtime.uncertainFirst = false
	runtime.taskStdout = `{"status":"failed","errors":[{"class":"desktop_failed","detail":"owner receipt mismatch"}],"signals":{"result":{"identity":{"context_key":"portal-do-task/v1/derived"},"assertions":{"required":10,"completed":8,"passed":7,"results":{}},"browser":{"execution_id":"browser-run-1","workflow_id":"wf","workflow_version":2,"status":"completed"},"desktop":{"status":"unknown"}}}}`
	runtime.taskLearning = `{"task_id":"task-1","attempt_id":"attempt-1","measurements":{"assertions_required":10,"assertions_completed":8}}`
	runtime.memoryStdout = `{"status":"ok","signals":{"rows":[]}}`
	service := NewService(repo, runtime, time.Now)
	input := Input{RequestID: "request-failure", Target: "target", WorkflowID: "wf", WorkflowVersion: 2, DeviceID: "device", ContextKey: "owner-context", FlowID: "flow", FlowVersion: 3}
	started, err := service.Start(ctx, "alice", input)
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	var rec Record
	for time.Now().Before(deadline) {
		rec, err = repo.ByID(ctx, "alice", started.ID)
		if err == nil && rec.Status == "partial" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if err != nil || rec.Status != "partial" {
		t.Fatalf("failure report=(%+v,%v)", rec, err)
	}
	var envelope Envelope
	if err := json.Unmarshal([]byte(rec.ReportJSON), &envelope); err != nil {
		t.Fatal(err)
	}
	owners := record(envelope.Report.Run["owner_receipts"])
	if stringField(record(owners["browser"]), "execution_id") != "browser-run-1" || stringField(record(owners["desktop"]), "run_id") != "" {
		t.Fatalf("partial receipts=%v", owners)
	}
	if envelope.Report.Measurements["assertions_required"] != float64(10) || envelope.Report.Measurements["assertions_completed"] != float64(8) || envelope.Report.Measurements["tool_round_trips"] != nil {
		t.Fatalf("failure measurements=%v", envelope.Report.Measurements)
	}
	if len(array(envelope.Report.Run["errors"])) != 1 || len(envelope.Report.Unknown) == 0 {
		t.Fatalf("failure evidence lost: %+v unknown=%v", envelope.Report.Run, envelope.Report.Unknown)
	}
	if envelope.Report.Comparison["truncated"] != nil {
		t.Fatalf("missing truncation must be unknown: %v", envelope.Report.Comparison["truncated"])
	}
}

func (r *reconciliationRuntime) Wait(_ context.Context, id string) (Program, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, p := range r.programs {
		if p.ID == id {
			return p, true, nil
		}
	}
	return Program{}, false, ErrNotFound
}

func TestServiceReconcilesUncertainAdmissionAndPersistsMappedReport(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "learning.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	repo := NewSQLiteRepository(db)
	runtime := newReconciliationRuntime()
	now := time.Now
	service := NewService(repo, runtime, now)
	input := Input{RequestID: "request-1", Target: "target", WorkflowID: "wf", WorkflowVersion: 2, DeviceID: "device", ContextKey: "owner-context", FlowID: "flow", FlowVersion: 3}
	first, err := service.Start(ctx, "alice", input)
	if err != nil {
		t.Fatal(err)
	}
	waitStatus := func(want string) Record {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			rec, getErr := repo.ByID(ctx, "alice", first.ID)
			if getErr == nil && rec.Status == want {
				return rec
			}
			time.Sleep(5 * time.Millisecond)
		}
		rec, getErr := repo.ByID(ctx, "alice", first.ID)
		t.Fatalf("report did not reach status %q: record=%+v err=%v", want, rec, getErr)
		return Record{}
	}
	waitStatus("unknown")
	if _, err := service.Get(ctx, "alice", first.ID); err != nil {
		t.Fatal(err)
	}
	completed := waitStatus("complete")
	var envelope Envelope
	if err := json.Unmarshal([]byte(completed.ReportJSON), &envelope); err != nil {
		t.Fatal(err)
	}
	if envelope.ReportID != first.ID || envelope.Status != "complete" {
		t.Fatalf("envelope=%+v", envelope)
	}
	if stringField(envelope.Report.Run, "context_key") != "portal-do-task/v1/derived" {
		t.Fatalf("run identity=%v", envelope.Report.Run)
	}
	owners := record(envelope.Report.Run["owner_receipts"])
	if stringField(record(owners["browser"]), "execution_id") != "browser-run-1" || stringField(record(owners["desktop"]), "run_id") != "dc-1" {
		t.Fatalf("owner receipts=%v", owners)
	}
	if envelope.Report.Measurements["assertions_required"] != float64(10) || envelope.Report.Measurements["assertions_completed"] != float64(10) {
		t.Fatalf("measurements=%v", envelope.Report.Measurements)
	}
	if envelope.Report.Comparison["truncated"] != false {
		t.Fatalf("comparison truncation=%v", envelope.Report.Comparison["truncated"])
	}
	if _, _, _, _, ok := persistedWindows(completed.ReportJSON); !ok {
		t.Fatalf("comparison windows missing: %s", completed.ReportJSON)
	}
	runtime.mu.Lock()
	if runtime.taskAdmissions != 2 || len(runtime.taskKeys) != 2 || runtime.taskKeys[0] != runtime.taskKeys[1] {
		t.Fatalf("task admissions=%d keys=%v", runtime.taskAdmissions, runtime.taskKeys)
	}
	runtime.mu.Unlock()
	duplicate, err := service.Start(ctx, "alice", input)
	if err != nil || duplicate.ID != first.ID {
		t.Fatalf("duplicate=(%+v,%v)", duplicate, err)
	}
	runtime.mu.Lock()
	defer runtime.mu.Unlock()
	if runtime.taskAdmissions != 2 {
		t.Fatalf("terminal idempotent retry admitted task %d times", runtime.taskAdmissions)
	}
}

func record(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}
