// Round-trip and dispatch-table coverage for the typed-operational
// event log. These tests are the executable proof that:
//
//   - Every event type Phase 1 introduces is registered in the dispatch
//     table at schema_version 1.
//   - BuildEvent → SQLiteRepository.SinceForRun preserves payload values
//     across JSON marshal/unmarshal.
//   - Unknown (event_type, schema_version) pairs are rejected, not
//     silently decoded as zero-valued payloads.
//
// Phase 3's TestAllEmittedEventsAreProcessed extends the dispatch-table
// invariant to cover the stats engine; the registration check here is
// the Phase 1 prerequisite.

package eventlog

import (
	"context"
	"encoding/json"
	"errors"
	browserclosure "github.com/vrooli/vrooli/packages/browser-closure"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"agent-manager/internal/domain"

	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
	_ "modernc.org/sqlite"
)

func newTestRepo(t *testing.T) *SQLiteRepository {
	t.Helper()
	dir := t.TempDir()
	dsn := "file:" + filepath.Join(dir, "events.db")
	db, err := sqlx.Connect("sqlite", dsn)
	if err != nil {
		t.Fatalf("connect sqlite: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	schema := `
	CREATE TABLE IF NOT EXISTS run_events (
		id TEXT PRIMARY KEY,
		run_id TEXT NOT NULL,
		sequence INTEGER NOT NULL,
		event_type TEXT NOT NULL,
		timestamp TEXT NOT NULL,
		schema_version INTEGER NOT NULL DEFAULT 1,
		data TEXT NOT NULL,
		UNIQUE(run_id, sequence)
	);
	CREATE TABLE event_retention_state (
		singleton INTEGER PRIMARY KEY CHECK (singleton = 1),
		generation INTEGER NOT NULL,
		floor_rowid INTEGER NOT NULL,
		updated_at TEXT NOT NULL
	);
	INSERT INTO event_retention_state VALUES (1, 4, 9, datetime('now'));`
	if _, err := db.Exec(schema); err != nil {
		t.Fatalf("create schema: %v", err)
	}
	return NewSQLiteRepository(db)
}

// insertRaw is the test-only counterpart to event.SQLiteStore.Append:
// stores a typed event row using the same column shape, without
// depending on the orchestration package.
func insertRaw(t *testing.T, repo *SQLiteRepository, runID uuid.UUID, seq int64, evt *domain.RunEvent) {
	t.Helper()
	body := evt.Data.(*domain.TypedEventData).Body
	_, err := repo.db.Exec(
		`INSERT INTO run_events (id, run_id, sequence, event_type, timestamp, schema_version, data)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		evt.ID, runID, seq, string(evt.EventType),
		evt.Timestamp.UTC().Format(time.RFC3339Nano),
		evt.SchemaVersion, []byte(body),
	)
	if err != nil {
		t.Fatalf("insert: %v", err)
	}
}

// TestAllPhase1EventTypesAreRegistered asserts that every typed event
// the eventlog package's payload structs name is registered in the
// dispatch table. Adding a new payload struct without registering it is
// a programmer error and CI catches it here.
func TestAllPhase1EventTypesAreRegistered(t *testing.T) {
	expected := []domain.RunEventType{
		domain.EventTypeRunnerFallbackAttempted,
		domain.EventTypeRunnerFallbackExhausted,
		domain.EventTypeModelFallbackAttempted,
		domain.EventTypeModelFallbackExhausted,
		domain.EventTypePolicyCandidateAttempt,
		domain.EventTypeModelHealthTransition,
		domain.EventTypeRunnerHealthTransition,
		domain.EventTypeSandboxOperation,
		domain.EventTypeHeartbeatMiss,
		domain.EventTypeCheckpointFailure,
		domain.EventTypeRetryAttempt,
		domain.EventTypeBrowserSession,
		domain.EventTypeBrowserAction,
		domain.EventTypeGoalLoopVerdict,
	}
	for _, et := range expected {
		if v := LatestSchemaVersion(et); v == 0 {
			t.Errorf("event type %s has no registered schema_version", et)
		}
	}
}

// TestBuildEvent_PopulatesEventTypeAndSchemaVersion confirms the
// emitter-side construction pulls metadata from the registry.
func TestBuildEvent_PopulatesEventTypeAndSchemaVersion(t *testing.T) {
	runID := uuid.New()
	payload := RunnerFallbackAttemptedPayload{
		From:      "claude-code",
		To:        "codex",
		Reason:    "binary missing",
		AttemptNo: 1,
	}
	evt, err := BuildEvent(runID, payload)
	if err != nil {
		t.Fatalf("BuildEvent: %v", err)
	}
	if evt.EventType != domain.EventTypeRunnerFallbackAttempted {
		t.Errorf("EventType = %s, want %s", evt.EventType, domain.EventTypeRunnerFallbackAttempted)
	}
	if evt.SchemaVersion != 1 {
		t.Errorf("SchemaVersion = %d, want 1", evt.SchemaVersion)
	}
	if evt.RunID != runID {
		t.Errorf("RunID = %s, want %s", evt.RunID, runID)
	}
	if evt.Data == nil {
		t.Fatal("Data is nil")
	}
	body := evt.Data.(*domain.TypedEventData).Body
	if len(body) == 0 {
		t.Fatal("payload body is empty")
	}
}

// TestRoundTrip_PerEventType writes one fixture event per registered type
// and reads it back through SinceForRun, asserting the decoded Go value
// equals the original.
func TestRoundTrip_PerEventType(t *testing.T) {
	repo := newTestRepo(t)
	runID := uuid.New()
	now := time.Now().UTC().Truncate(time.Microsecond)

	cases := []struct {
		name    string
		payload Payload
	}{
		{"runner.fallback.attempted", RunnerFallbackAttemptedPayload{From: "claude-code", To: "codex", Reason: "binary missing", AttemptNo: 1}},
		{"runner.fallback.exhausted", RunnerFallbackExhaustedPayload{Primary: "claude-code", CandidatesTried: []string{"codex", "opencode"}, LastReason: "all unavailable"}},
		{"model.fallback.attempted", ModelFallbackAttemptedPayload{From: "sonnet-4", To: "haiku", Reason: "rate limited", AttemptNo: 2, ChainPosition: 2, ChainLength: 3}},
		{"model.fallback.exhausted", ModelFallbackExhaustedPayload{Preset: "CHEAP", Chain: []string{"a", "b", "c"}, LastReason: "all unavailable"}},
		{"policy.candidate.attempt", PolicyCandidateAttemptPayload{CatalogDigest: "sha256:test", SnapshotIndex: 1, Runner: "codex", SelectionType: "runner_default", Outcome: "selected"}},
		{"model.health.transition", ModelHealthTransitionPayload{Runner: "claude-code", Model: "sonnet-4", FromStatus: "ok", ToStatus: "failed", Reason: "rate_limit", Message: "429"}},
		{"runner.health.transition", RunnerHealthTransitionPayload{Runner: "codex", FromStatus: "unknown", ToStatus: "ok", Reason: "probe_pass"}},
		{"sandbox.operation", SandboxOperationPayload{Operation: SandboxOpDelete, Success: true, DurationMS: 42, Reason: "finalize"}},
		{"heartbeat.miss", HeartbeatMissPayload{Target: HeartbeatTargetRun, AttemptNo: 1, Message: "db locked"}},
		{"checkpoint.failure", CheckpointFailurePayload{Phase: "running", Step: CheckpointFailureSavePhase, Message: "io error"}},
		{"retry.attempt", RetryAttemptPayload{Operation: "execute", AttemptNo: 1, MaxAttempts: 3, Reason: "network_transient"}},
		{"browser.session", BrowserSessionPayload{SessionID: "session-1", Mode: "managed", PermissionProfile: "observe", State: "closed", Runtime: &browserclosure.Evidence{BundleVersion: "br1-chrome-159.0.8154.107-playwright-core-1.65.0", BrowserVersion: "159.0.8154.107", ClosureSHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Driver: "playwright-core", DriverVersion: "1.65.0", DriverSHA256: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", Source: "verified-release", Channel: "desktop"}, ReportedBy: "device-control"}},
		{"browser.action", BrowserActionPayload{SessionID: "session-1", Mode: "managed", PermissionProfile: "observe", Action: "observe", Outcome: "completed", ReportedBy: "device-control"}},
		{"goal.loop.verdict", GoalLoopVerdictPayload{Verdict: "continue", Reason: "still indexing", Turn: 3, Terminal: false}},
	}

	for i, tc := range cases {
		evt, err := BuildEvent(runID, tc.payload)
		if err != nil {
			t.Fatalf("%s: BuildEvent: %v", tc.name, err)
		}
		evt.Timestamp = now.Add(time.Duration(i) * time.Millisecond)
		insertRaw(t, repo, runID, int64(i), evt)
	}

	records, err := repo.SinceForRun(context.Background(), runID, -1, 0)
	if err != nil {
		t.Fatalf("SinceForRun: %v", err)
	}
	if len(records) != len(cases) {
		t.Fatalf("got %d records, want %d", len(records), len(cases))
	}

	for i, tc := range cases {
		got := records[i]
		if got.SchemaVersion != 1 {
			t.Errorf("%s: SchemaVersion = %d, want 1", tc.name, got.SchemaVersion)
		}
		// Compare via reflection so each case can use its concrete struct
		// value (passed by value into BuildEvent) and the decoded *Payload
		// pointer. payloadValue strips the pointer for direct equality.
		decoded := payloadValue(got.Payload)
		if !reflect.DeepEqual(decoded, tc.payload) {
			t.Errorf("%s: decoded payload mismatch\n got: %#v\nwant: %#v", tc.name, decoded, tc.payload)
		}
	}
}

// TestDecode_RejectsUnregisteredVersion confirms that asking for a
// schema_version that hasn't been registered fails loudly. This is the
// guard rail behind the schema-version-is-forever contract: a typo in a
// version number becomes a hard error, not a silent zero-value decode.
func TestDecode_RejectsUnregisteredVersion(t *testing.T) {
	_, err := Decode(domain.EventTypeRunnerFallbackAttempted, 99, nil)
	if err == nil {
		t.Fatal("expected error for unregistered schema_version")
	}
}

// TestDecode_RejectsUnknownEventType confirms unknown event types are
// rejected even at schema_version 1.
func TestDecode_RejectsUnknownEventType(t *testing.T) {
	_, err := Decode(domain.RunEventType("totally.fake.event"), 1, nil)
	if err == nil {
		t.Fatal("expected error for unregistered event type")
	}
}

// TestEmitter_NilSinkIsNoOp makes sure constructing an Emitter with a
// nil sink doesn't panic — the contract for tests that pass a partial
// Deps in.
func TestEmitter_NilSinkIsNoOp(t *testing.T) {
	em := NewEmitter(nil, uuid.New())
	em.EmitRunnerFallbackAttempted(RunnerFallbackAttemptedPayload{})
	// no panic = pass
}

type recordingSink struct {
	events []*domain.RunEvent
	err    error
}

func (s *recordingSink) Emit(event *domain.RunEvent) error {
	s.events = append(s.events, event)
	return s.err
}

func TestEmitterWritesEveryTypedConveniencePayload(t *testing.T) {
	sink := &recordingSink{}
	emitter := NewEmitter(sink, uuid.New())
	emitter.EmitRunnerFallbackAttempted(RunnerFallbackAttemptedPayload{})
	emitter.EmitRunnerFallbackExhausted(RunnerFallbackExhaustedPayload{})
	emitter.EmitModelFallbackAttempted(ModelFallbackAttemptedPayload{})
	emitter.EmitModelFallbackExhausted(ModelFallbackExhaustedPayload{})
	emitter.EmitPolicyCandidateAttempt(PolicyCandidateAttemptPayload{})
	emitter.EmitModelHealthTransition(ModelHealthTransitionPayload{})
	emitter.EmitRunnerHealthTransition(RunnerHealthTransitionPayload{})
	emitter.EmitSandboxOperation(SandboxOperationPayload{})
	emitter.EmitHeartbeatMiss(HeartbeatMissPayload{})
	emitter.EmitCheckpointFailure(CheckpointFailurePayload{})
	emitter.EmitRetryAttempt(RetryAttemptPayload{})
	emitter.EmitBrowserSession(BrowserSessionPayload{})
	emitter.EmitBrowserAction(BrowserActionPayload{})
	emitter.EmitGoalLoopVerdict(GoalLoopVerdictPayload{})
	if len(sink.events) != len(typedEventTypes) {
		t.Fatalf("emitted events = %d, want %d", len(sink.events), len(typedEventTypes))
	}
	for _, event := range sink.events {
		if !event.EventType.IsTypedOperationalEvent() || event.SchemaVersion != LatestSchemaVersion(event.EventType) {
			t.Fatalf("invalid emitted event: %+v", event)
		}
	}

	// Emission is deliberately fire-and-forget: a sink failure must not
	// panic or prevent later operational events from being attempted.
	sink.err = errors.New("store unavailable")
	emitter.EmitRetryAttempt(RetryAttemptPayload{})
	if len(sink.events) != len(typedEventTypes)+1 {
		t.Fatal("sink failure prevented emit attempt")
	}
}

func TestRepositoryFiltersLegacyEventsAndHonorsCursorsAndLimits(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()
	runID, otherRunID := uuid.New(), uuid.New()
	first := MustBuildEvent(runID, RetryAttemptPayload{Operation: "first"})
	second := MustBuildEvent(runID, HeartbeatMissPayload{Message: "second"})
	legacy := &domain.RunEvent{ID: uuid.New(), RunID: runID, EventType: domain.EventTypeLog, Timestamp: time.Now(), SchemaVersion: 1, Data: &domain.TypedEventData{Type: domain.EventTypeLog, Body: json.RawMessage(`{}`)}}
	other := MustBuildEvent(otherRunID, SandboxOperationPayload{Operation: SandboxOpDelete})
	insertRaw(t, repo, runID, 1, first)
	insertRaw(t, repo, runID, 2, legacy)
	insertRaw(t, repo, runID, 3, second)
	insertRaw(t, repo, otherRunID, 1, other)

	forRun, err := repo.SinceForRun(ctx, runID, 1, 1)
	if err != nil || len(forRun) != 1 || forRun[0].EventType != domain.EventTypeHeartbeatMiss || forRun[0].Sequence != 3 {
		t.Fatalf("since for run = %+v, err=%v", forRun, err)
	}
	all, err := repo.SinceID(ctx, 0, 2)
	if err != nil || len(all) != 2 {
		t.Fatalf("since id = %+v, err=%v", all, err)
	}
	if _, err := repo.ByEventType(ctx, domain.EventTypeLog, time.Time{}, 0); err == nil {
		t.Fatal("legacy event type accepted by typed repository")
	}
	matching, err := repo.ByEventType(ctx, domain.EventTypeRetryAttempt, time.Time{}, 0)
	if err != nil || len(matching) != 1 || matching[0].RunID != runID {
		t.Fatalf("by event type = %+v, err=%v", matching, err)
	}
}

func TestReadCohortIncludesAllEventCategoriesAndUsesGlobalBoundedCursor(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()
	runA, runB, unrelated := uuid.New(), uuid.New(), uuid.New()

	insert := func(runID uuid.UUID, sequence int64, eventType domain.RunEventType, body string) {
		t.Helper()
		event := &domain.RunEvent{ID: uuid.New(), RunID: runID, EventType: eventType, Timestamp: time.Now().UTC(), SchemaVersion: 1, Data: &domain.TypedEventData{Type: eventType, Body: json.RawMessage(body)}}
		insertRaw(t, repo, runID, sequence, event)
	}
	insert(runA, 1, domain.EventTypeStatus, `{"status":"running"}`)
	insert(unrelated, 1, domain.EventTypeLog, `{"message":"ignore"}`)
	insert(runB, 1, domain.EventTypeError, `{"message":"failed"}`)
	insert(runA, 2, domain.EventTypeRetryAttempt, `{"operation":"retry"}`)

	first, err := repo.ReadCohort(ctx, []uuid.UUID{runA, runB}, 0, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != 2 || first[0].EventType != domain.EventTypeStatus || first[1].EventType != domain.EventTypeError {
		t.Fatalf("first cohort page = %+v", first)
	}
	second, err := repo.ReadCohort(ctx, []uuid.UUID{runA, runB}, first[len(first)-1].Rowid, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(second) != 1 || second[0].EventType != domain.EventTypeRetryAttempt || second[0].Rowid <= first[1].Rowid {
		t.Fatalf("second cohort page = %+v", second)
	}
	if _, err := repo.ReadCohort(ctx, []uuid.UUID{runA}, -1, 1); err == nil {
		t.Fatal("negative cursor accepted")
	}
}

func TestRetentionStateIsExplicit(t *testing.T) {
	repo := newTestRepo(t)
	state, err := repo.RetentionState(context.Background())
	if err != nil || state.Generation != 4 || state.FloorRowID != 9 {
		t.Fatalf("retention state = %+v, err=%v", state, err)
	}
}

func TestParseTimestampSupportsLegacySQLiteShapes(t *testing.T) {
	for _, raw := range []string{"2026-01-02T03:04:05", "2026-01-02 03:04:05"} {
		if _, err := parseTimestamp(raw); err != nil {
			t.Fatalf("parse %q: %v", raw, err)
		}
	}
	if _, err := parseTimestamp("not-a-timestamp"); err == nil {
		t.Fatal("invalid timestamp accepted")
	}
}

// payloadValue dereferences a Payload pointer to the underlying struct
// for reflect.DeepEqual comparisons.
func payloadValue(p Payload) any {
	v := reflect.ValueOf(p)
	if v.Kind() == reflect.Ptr {
		return v.Elem().Interface()
	}
	return p
}
