package event_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"agent-manager/internal/adapters/runner"

	"agent-manager/internal/adapters/event"
	"agent-manager/internal/domain"

	"github.com/google/uuid"
)

// A parser resumed mid-file can derive a different payload for a line already
// stored. A transcript event keeps its first record; any other event is refused.
func TestReplayKeepsStoredTranscriptEvidence(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()
	store := event.NewSQLiteStore(db, newTestLogger())
	ctx := context.Background()
	runID, id := uuid.New(), uuid.NewSHA1(uuid.NameSpaceOID, []byte("line"))
	make := func(input int, keep bool) *domain.RunEvent {
		return &domain.RunEvent{ID: id, RunID: runID, EventType: domain.EventTypeMetric, Timestamp: time.Now().UTC(), KeepStoredOnReplay: keep, Data: &domain.UsageEventData{PayloadKind: domain.PayloadKindUsage, InputTokens: input}}
	}
	if err := store.Append(ctx, runID, make(100, true)); err != nil {
		t.Fatal(err)
	}
	if err := store.Append(ctx, runID, make(0, false)); err == nil {
		t.Fatal("a changed payload without the transcript mark must be refused")
	}
	replay := make(0, true)
	if err := store.Append(ctx, runID, replay); err != nil || !replay.PersistenceReplay {
		t.Fatalf("transcript replay: %v %+v", err, replay)
	}
	events, err := store.Get(ctx, runID, event.GetOptions{AfterSequence: -1})
	if err != nil || len(events) != 1 {
		t.Fatalf("events: %d %v", len(events), err)
	}
	if usage, ok := events[0].Data.(*domain.UsageEventData); !ok || usage.InputTokens != 100 {
		t.Fatalf("stored evidence changed: %+v", events[0].Data)
	}
}

type transcriptSink func(*domain.RunEvent) error

func (f transcriptSink) Emit(e *domain.RunEvent) error { return f(e) }
func (transcriptSink) Close() error                    { return nil }

type appendAttempt struct {
	id       uuid.UUID
	sequence int64
	replay   bool
}

type ambiguousAppendSink struct {
	ctx                context.Context
	store              *event.SQLiteStore
	runID              uuid.UUID
	transient          error
	attempts           []appendAttempt
	sequenceReadAtCall []int
}

func (s *ambiguousAppendSink) Emit(e *domain.RunEvent) error {
	err := s.store.Append(s.ctx, s.runID, e)
	s.attempts = append(s.attempts, appendAttempt{id: e.ID, sequence: e.Sequence, replay: e.PersistenceReplay})
	if err != nil {
		return err
	}
	if len(s.attempts) == 1 {
		return s.transient
	}
	return nil
}

func (s *ambiguousAppendSink) Close() error { return nil }

func (s *ambiguousAppendSink) LastSequence() int64 {
	s.sequenceReadAtCall = append(s.sequenceReadAtCall, len(s.attempts))
	return 0
}

func TestLiveTranscriptSurvivesSQLiteContentionAndReplay(t *testing.T) {
	db, cleanup := setupTestDB(t)
	t.Cleanup(cleanup)
	db.SetMaxOpenConns(2)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	writer, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	if _, err = writer.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		t.Fatal(err)
	}
	defer writer.ExecContext(context.Background(), "ROLLBACK")
	reader, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = reader.ExecContext(ctx, "PRAGMA busy_timeout=1"); err != nil {
		t.Fatal(err)
	}
	reader.Close()
	store := event.NewSQLiteStore(db, newTestLogger())
	runID := uuid.New()
	path := filepath.Join(t.TempDir(), "stdout")
	if err = os.WriteFile(path, []byte("record\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	failed := make(chan error, 1)
	type outcome struct {
		cursor int64
		err    error
	}
	done := make(chan outcome, 1)
	parse := func(id uuid.UUID, _ string) runner.TranscriptParseResult {
		return runner.TranscriptParseResult{Timestamp: time.Unix(123, 0).UTC(), Events: []*domain.RunEvent{domain.NewLogEvent(id, "info", "actual transcript")}}
	}
	go func() {
		cursor, _, err := runner.Consume(ctx, runner.ConsumeArgs{RunID: runID, Transcript: path, Live: true, PollInterval: time.Millisecond, ParseFn: parse, EventSink: transcriptSink(func(e *domain.RunEvent) error {
			err := store.Append(ctx, runID, e)
			if err != nil {
				select {
				case failed <- err:
				default:
				}
			}
			return err
		}), StopAfterTranscriptResult: func(runner.TranscriptParseResult) bool { return true }})
		done <- outcome{cursor, err}
	}()
	select {
	case err := <-failed:
		var typed *domain.DatabaseError
		if !errors.As(err, &typed) || !typed.IsTransient {
			t.Fatalf("contention not retryable: %T %v", err, err)
		}
	case <-ctx.Done():
		t.Fatal("contention was not observed")
	}
	if _, err = writer.ExecContext(ctx, "ROLLBACK"); err != nil {
		t.Fatal(err)
	}
	select {
	case result := <-done:
		if result.err != nil || result.cursor != 7 {
			t.Fatalf("tail stopped: %+v", result)
		}
	case <-ctx.Done():
		t.Fatal("tail did not recover after writer released")
	}
	// Replaying from the committed source occurrence must not create a second row.
	if _, _, err = runner.Consume(ctx, runner.ConsumeArgs{RunID: runID, Transcript: path, ParseFn: parse, EventSink: transcriptSink(func(e *domain.RunEvent) error { return store.Append(ctx, runID, e) })}); err != nil {
		t.Fatal(err)
	}
	if count, err := store.Count(ctx, runID); err != nil || count != 1 {
		t.Fatalf("replay count=%d err=%v", count, err)
	}
}

// A database can commit an append and lose the response. Retrying that same
// transcript occurrence must use its stable ID so SQLite keeps the first row,
// while the transcript cursor waits for an acknowledged replay.
func TestLiveTranscriptAmbiguousAppendAcknowledgesStoredReplay(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()
	store := event.NewSQLiteStore(db, newTestLogger())
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	runID := uuid.New()
	path := filepath.Join(t.TempDir(), "stdout")
	const transcriptLine = `{"type":"assistant","message":"literal transcript record"}` + "\n"
	if err := os.WriteFile(path, []byte(transcriptLine), 0o600); err != nil {
		t.Fatal(err)
	}
	var advances []struct {
		cursor int64
		seq    int64
		calls  int
	}
	accounted := 0
	transient := &domain.DatabaseError{IsTransient: true, Cause: errors.New("response lost after commit")}
	sink := &ambiguousAppendSink{ctx: ctx, store: store, runID: runID, transient: transient}
	parse := func(id uuid.UUID, line string) runner.TranscriptParseResult {
		if line != transcriptLine {
			t.Fatalf("parser input = %q, want literal transcript line %q", line, transcriptLine)
		}
		return runner.TranscriptParseResult{Events: []*domain.RunEvent{domain.NewLogEvent(id, "info", "literal transcript record")}}
	}
	cursor, _, err := runner.Consume(ctx, runner.ConsumeArgs{
		RunID: runID, Transcript: path, Live: true, PollInterval: time.Millisecond,
		ParseFn: parse, EventSink: sink,
		OnEvents: func(events []*domain.RunEvent) {
			accounted++
			if len(events) != 1 || events[0].Data.(*domain.LogEventData).Message != "literal transcript record" {
				t.Errorf("accounted events = %+v", events)
			}
		},
		OnAdvance: func(next int64, lastSeq int64) error {
			advances = append(advances, struct {
				cursor int64
				seq    int64
				calls  int
			}{next, lastSeq, len(sink.attempts)})
			return nil
		},
		StopAfterTranscriptResult: func(runner.TranscriptParseResult) bool { return true },
	})
	if err != nil {
		t.Fatalf("Consume: %v", err)
	}
	if len(sink.attempts) != 2 || sink.attempts[0].id == uuid.Nil || sink.attempts[0].id != sink.attempts[1].id {
		t.Fatalf("append attempts = %+v, want two attempts with the same nonzero event ID", sink.attempts)
	}
	wantID := sink.attempts[0].id
	if sink.attempts[0].sequence != 0 || sink.attempts[0].replay || sink.attempts[1].sequence != 0 || !sink.attempts[1].replay {
		t.Fatalf("append attempt receipts = %+v, want initial sequence 0 commit then sequence 0 replay", sink.attempts)
	}
	if len(sink.sequenceReadAtCall) != 1 || sink.sequenceReadAtCall[0] != 2 {
		t.Fatalf("sequence reads = %v, want one read after the acknowledged second append", sink.sequenceReadAtCall)
	}
	if accounted != 1 {
		t.Fatalf("accounted %d records, want 1", accounted)
	}
	wantCursor := int64(len(transcriptLine))
	if cursor != wantCursor || len(advances) != 1 || advances[0].cursor != wantCursor || advances[0].seq != 0 || advances[0].calls != 2 {
		t.Fatalf("cursor=%d advances=%+v, want one advance (%d, seq 0) after two append calls", cursor, advances, wantCursor)
	}
	stored, err := store.Get(ctx, runID, event.GetOptions{AfterSequence: -1})
	if err != nil || len(stored) != 1 {
		t.Fatalf("stored events = %d, err=%v; want one row", len(stored), err)
	}
	if stored[0].ID != wantID || stored[0].Sequence != 0 || stored[0].Data.(*domain.LogEventData).Message != "literal transcript record" {
		t.Fatalf("stored event = %+v, want stable ID %s, sequence 0, literal payload", stored[0], wantID)
	}
}
