package tailer

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"
)

type testCheckpointStore struct {
	mu sync.Mutex
	cp map[string]Checkpoint
}

func (s *testCheckpointStore) Get(_ context.Context, source, key string) (Checkpoint, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp, ok := s.cp[source+"\x00"+key]
	return cp, ok, nil
}

func (s *testCheckpointStore) Save(_ context.Context, cp Checkpoint) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cp[cp.Source+"\x00"+cp.SourceKey] = cp
	return nil
}

type testSource struct{}

func (testSource) DiscoverFiles(_ context.Context) ([]FileRef, error) { return nil, nil }
func (testSource) DecodeLine(_ string, line []byte) ([]Event, error) {
	return []Event{{Role: "assistant", Text: string(line[:len(line)-1]), Commit: true}}, nil
}
func (testSource) CaptureAgentInfo(string, string) {}

type decodeFailureSource struct{ singleFileSource }

func (decodeFailureSource) DecodeLine(path string, line []byte) ([]Event, error) {
	if string(line) == "broken\n" {
		return nil, errors.New("temporary decode failure")
	}
	return testSource{}.DecodeLine(path, line)
}

type eofRecordTestSource struct{ ref FileRef }

func (s eofRecordTestSource) DiscoverFiles(context.Context) ([]FileRef, error) {
	return []FileRef{s.ref}, nil
}
func (eofRecordTestSource) DecodeLine(_ string, line []byte) ([]Event, error) {
	return []Event{{Role: "assistant", Text: string(line), Commit: true}}, nil
}
func (eofRecordTestSource) CaptureAgentInfo(string, string)            {}
func (eofRecordTestSource) CompleteEOFLine(_ string, line []byte) bool { return json.Valid(line) }

type documentTestSource struct{ ref FileRef }

func (s documentTestSource) DiscoverFiles(context.Context) ([]FileRef, error) {
	return []FileRef{s.ref}, nil
}
func (documentTestSource) DecodeLine(string, []byte) ([]Event, error) { return nil, nil }
func (documentTestSource) CaptureAgentInfo(string, string)            {}
func (documentTestSource) HandlesDocument(string) bool                { return true }
func (documentTestSource) DecodeDocument(_ string, document []byte) ([]Event, bool, error) {
	var value map[string]any
	if json.Unmarshal(document, &value) != nil {
		return nil, false, nil
	}
	return []Event{{Role: "assistant", Text: "complete document", Commit: true}}, true, nil
}

func TestEngineRetriesPartialWholeDocument(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "conversation.json")
	if err := os.WriteFile(path, []byte("{\"messages\":["), 0o600); err != nil {
		t.Fatal(err)
	}
	store := &testCheckpointStore{cp: make(map[string]Checkpoint)}
	var got []string
	newEngine := func() *Engine {
		return New(Config{
			Name: "document-source", Source: documentTestSource{ref: FileRef{Path: path, SessionID: "session"}}, Checkpoints: store,
			Dispatch: func(event Event, _ string) bool { got = append(got, event.Text); return true },
		})
	}
	e := newEngine()
	e.Scan(ctx)
	e.Stop()
	if len(got) != 0 {
		t.Fatalf("partial document dispatched: %q", got)
	}
	if _, ok, _ := store.Get(ctx, "document-source", path); ok {
		t.Fatal("partial document advanced the checkpoint")
	}
	complete := []byte(`{"messages":[]}`)
	if err := os.WriteFile(path, complete, 0o600); err != nil {
		t.Fatal(err)
	}
	e = newEngine()
	e.Scan(ctx)
	e.Stop()
	if len(got) != 1 || got[0] != "complete document" {
		t.Fatalf("complete document events = %q", got)
	}
	if cp, ok, err := store.Get(ctx, "document-source", path); err != nil || !ok || cp.Cursor != strconv.Itoa(len(complete)) {
		t.Fatalf("document checkpoint = %+v, ok=%v, err=%v", cp, ok, err)
	}
}

func TestEngineCommitsCompleteEOFRecordAndRetriesPartialEOF(t *testing.T) {
	path := filepath.Join(t.TempDir(), "message.json")
	partial := []byte(`{"info":`)
	if err := os.WriteFile(path, partial, 0o600); err != nil {
		t.Fatal(err)
	}
	store := &testCheckpointStore{cp: make(map[string]Checkpoint)}
	var got []string
	newEngine := func() *Engine {
		return New(Config{
			Name: "eof-source", Source: eofRecordTestSource{ref: FileRef{Path: path, SessionID: "session"}}, Checkpoints: store,
			Dispatch: func(event Event, _ string) bool { got = append(got, event.Text); return true },
		})
	}
	engine := newEngine()
	engine.Scan(context.Background())
	engine.Stop()
	if len(got) != 0 {
		t.Fatalf("partial EOF record dispatched: %q", got)
	}
	if _, ok, _ := store.Get(context.Background(), "eof-source", path); ok {
		t.Fatal("partial EOF record advanced the checkpoint")
	}
	if err := os.WriteFile(path, []byte(`{"info":{"role":"assistant"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	engine = newEngine()
	engine.Scan(context.Background())
	engine.Stop()
	if len(got) != 1 || !json.Valid([]byte(got[0])) {
		t.Fatalf("completed EOF record = %q", got)
	}
	checkpoint, ok, err := store.Get(context.Background(), "eof-source", path)
	if err != nil || !ok || checkpoint.Cursor != "29" {
		t.Fatalf("EOF checkpoint = %+v ok=%t err=%v", checkpoint, ok, err)
	}
}

func TestEngineTailsCompleteLinesAndPersistsByteCursor(t *testing.T) {
	path := filepath.Join(t.TempDir(), "updates.jsonl")
	if err := os.WriteFile(path, []byte("one\ntwo\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	store := &testCheckpointStore{cp: make(map[string]Checkpoint)}
	var mu sync.Mutex
	var got []string
	e := New(Config{
		Name:        "test-source",
		Source:      testSource{},
		Checkpoints: store,
		Dispatch: func(event Event, sessionID string) bool {
			if sessionID != "session-1" {
				t.Errorf("session id = %q", sessionID)
			}
			mu.Lock()
			got = append(got, event.Text)
			mu.Unlock()
			return true
		},
	})

	// Scan is deliberately driven directly here; production callers can use
	// Start for the same engine after wiring a discovering source.
	e.source = singleFileSource{ref: FileRef{Path: path, SessionID: "session-1"}}
	e.Scan(context.Background())
	e.Stop()

	mu.Lock()
	defer mu.Unlock()
	if len(got) != 2 || got[0] != "one" || got[1] != "two" {
		t.Fatalf("events = %v", got)
	}
	cp, ok, err := store.Get(context.Background(), "test-source", path)
	if err != nil || !ok || cp.Cursor != "8" {
		t.Fatalf("checkpoint = %+v, ok=%v, err=%v", cp, ok, err)
	}
}

func TestEngineStartScansBeforeFirstPollInterval(t *testing.T) {
	path := filepath.Join(t.TempDir(), "existing.jsonl")
	if err := os.WriteFile(path, []byte("already here\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	indexed := make(chan string, 1)
	e := New(Config{
		Name: "startup-scan-source", Source: singleFileSource{ref: FileRef{Path: path, SessionID: "session-1"}},
		PollInterval: time.Hour,
		Dispatch:     func(event Event, _ string) bool { indexed <- event.Text; return true },
	})
	e.Start()
	defer e.Stop()
	select {
	case got := <-indexed:
		if got != "already here" {
			t.Fatalf("initial event = %q", got)
		}
	case <-time.After(time.Second):
		t.Fatal("initial scan waited for the recurring poll interval")
	}
}

func TestEngineRetriesLineAfterDispatchFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "updates.jsonl")
	if err := os.WriteFile(path, []byte("retry\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	store := &testCheckpointStore{cp: make(map[string]Checkpoint)}
	accepted := false
	var got []string
	e := New(Config{
		Name:         "retry-source",
		Source:       singleFileSource{ref: FileRef{Path: path, SessionID: "session-1"}},
		Checkpoints:  store,
		TailInterval: time.Millisecond,
		Dispatch: func(event Event, _ string) bool {
			if !accepted {
				return false
			}
			got = append(got, event.Text)
			return true
		},
	})
	e.Scan(context.Background())
	accepted = true
	e.Scan(context.Background())
	e.Stop()

	if len(got) != 1 || got[0] != "retry" {
		t.Fatalf("expected failed line to be retried, got %v", got)
	}
	if cp, ok, err := store.Get(context.Background(), "retry-source", path); err != nil || !ok || cp.Cursor != "6" {
		t.Fatalf("checkpoint = %+v, ok=%v, err=%v", cp, ok, err)
	}
}

func TestEngineDoesNotCheckpointPastDecodeFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "updates.jsonl")
	if err := os.WriteFile(path, []byte("broken\nlater\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	store := &testCheckpointStore{cp: make(map[string]Checkpoint)}
	var got []string
	newEngine := func() *Engine {
		return New(Config{
			Name: "decode-retry-source", Source: decodeFailureSource{singleFileSource{ref: FileRef{Path: path, SessionID: "session-1"}}}, Checkpoints: store,
			Dispatch: func(event Event, _ string) bool { got = append(got, event.Text); return true },
		})
	}
	engine := newEngine()
	engine.Scan(context.Background())
	engine.Stop()
	if len(got) != 0 {
		t.Fatalf("advanced past decode failure and dispatched later records: %v", got)
	}
	if _, ok, err := store.Get(context.Background(), "decode-retry-source", path); err != nil || ok {
		t.Fatalf("decode failure advanced checkpoint: ok=%t err=%v", ok, err)
	}

	// Repair the failed record and restart. Both it and the later
	// complete record must be projected; no later cursor may hide the repair.
	if err := os.WriteFile(path, []byte("repaired\nlater\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	engine = newEngine()
	engine.Scan(context.Background())
	engine.Stop()
	if len(got) != 2 || got[0] != "repaired" || got[1] != "later" {
		t.Fatalf("replayed records = %v", got)
	}
	if cp, ok, err := store.Get(context.Background(), "decode-retry-source", path); err != nil || !ok || cp.Cursor != "15" {
		t.Fatalf("checkpoint = %+v ok=%t err=%v", cp, ok, err)
	}
}

type singleFileSource struct{ ref FileRef }

func (s singleFileSource) DiscoverFiles(_ context.Context) ([]FileRef, error) {
	return []FileRef{s.ref}, nil
}

func (singleFileSource) DecodeLine(_ string, line []byte) ([]Event, error) {
	return testSource{}.DecodeLine("", line)
}
func (singleFileSource) CaptureAgentInfo(string, string) {}

func TestOneShotPerFileRescansCheckpointWithoutRetainingReaders(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "archive.jsonl")
	if err := os.WriteFile(path, []byte("first\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	store := &testCheckpointStore{cp: make(map[string]Checkpoint)}
	var got []string
	e := New(Config{
		Name: "archive", Source: singleFileSource{ref: FileRef{Path: path, SessionID: "session"}},
		Checkpoints: store, OneShotPerFile: true,
		Dispatch: func(event Event, _ string) bool { got = append(got, event.Text); return true },
	})
	defer e.Stop()

	for _, want := range []struct {
		line string
		text string
	}{{line: "first\n", text: "first"}, {line: "second\n", text: "second"}} {
		if want.text == "second" {
			f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := f.WriteString(want.line); err != nil {
				_ = f.Close()
				t.Fatal(err)
			}
			if err := f.Close(); err != nil {
				t.Fatal(err)
			}
		}
		e.Scan(ctx)
		deadline := time.Now().Add(time.Second)
		for {
			e.mu.Lock()
			readers := len(e.watchers)
			e.mu.Unlock()
			if readers == 0 {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("one-shot scan retained %d readers", readers)
			}
			time.Sleep(time.Millisecond)
		}
	}
	if len(got) != 2 || got[0] != "first" || got[1] != "second" {
		t.Fatalf("events after checkpointed scans = %v, want [first second]", got)
	}
}

func TestEngineStopsIdempotently(t *testing.T) {
	e := New(Config{Source: singleFileSource{ref: FileRef{Path: t.TempDir(), SessionID: "s"}}, PollInterval: time.Millisecond})
	e.Stop()
	e.Stop()
}

type snapshotSource struct {
	singleFileSource
	files []FileRef
	err   error
}

func (s *snapshotSource) DiscoverFiles(context.Context) ([]FileRef, error) {
	return s.files, s.err
}

func TestAuthoritativeDiscoveryStopsReadersAndResumesFromCheckpoint(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "retained.jsonl")
	if err := os.WriteFile(path, []byte("before\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ref := FileRef{Path: path, SessionID: "pane"}
	source := &snapshotSource{files: []FileRef{ref}}
	store := &testCheckpointStore{cp: make(map[string]Checkpoint)}
	var mu sync.Mutex
	var got []string
	e := New(Config{Name: "snapshot", Source: source, Checkpoints: store,
		StopUndiscovered: true, TailInterval: time.Hour,
		Dispatch: func(event Event, _ string) bool {
			mu.Lock()
			defer mu.Unlock()
			got = append(got, event.Text)
			return true
		},
	})
	defer e.Stop()
	e.Scan(ctx)
	e.mu.Lock()
	original := e.watchers[path]
	e.mu.Unlock()
	if original == nil {
		t.Fatal("initial reader missing")
	}

	// An unavailable inventory must not be interpreted as an empty inventory.
	source.files = nil
	source.err = errors.New("inventory unavailable")
	e.Scan(ctx)
	select {
	case <-original.done:
		t.Fatal("discovery failure stopped a retained reader")
	default:
	}
	source.err = nil
	e.Scan(ctx)
	select {
	case <-original.done:
	default:
		t.Fatal("successful empty snapshot left the reader running")
	}
	if cp, ok, err := store.Get(ctx, "snapshot", path); err != nil || !ok || cp.Cursor != "7" {
		t.Fatalf("stopping reader lost checkpoint: %+v, %v, %v", cp, ok, err)
	}
	// Data appended while excluded stays in the file for an explicit restore.
	if err := os.WriteFile(path, []byte("before\nafter\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	source.files = []FileRef{ref}
	e.Scan(ctx)
	e.Scan(ctx)
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 2 || got[0] != "before" || got[1] != "after" {
		t.Fatalf("restored projection lost or duplicated content: %v", got)
	}
	if cp, ok, err := store.Get(ctx, "snapshot", path); err != nil || !ok || cp.Cursor != "13" {
		t.Fatalf("restore did not advance checkpoint: %+v, %v, %v", cp, ok, err)
	}
}

func TestDefaultDiscoveryRetainsUndiscoveredReaders(t *testing.T) {
	path := filepath.Join(t.TempDir(), "retained.jsonl")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	source := &snapshotSource{files: []FileRef{{Path: path, SessionID: "pane"}}}
	e := New(Config{Source: source, TailInterval: time.Hour})
	defer e.Stop()
	e.Scan(context.Background())
	e.mu.Lock()
	original := e.watchers[path]
	e.mu.Unlock()
	if original == nil {
		t.Fatal("initial reader missing")
	}
	source.files = nil
	e.Scan(context.Background())
	select {
	case <-original.done:
		t.Fatal("partial discovery unexpectedly stopped a reader")
	default:
	}
}

type unavailableCheckpointStore struct {
	*testCheckpointStore
	unavailable bool
}

func (s *unavailableCheckpointStore) Get(ctx context.Context, source, key string) (Checkpoint, bool, error) {
	if s.unavailable {
		return Checkpoint{}, false, errors.New("storage unavailable")
	}
	return s.testCheckpointStore.Get(ctx, source, key)
}

func TestCheckpointReadOutageRetriesWithoutReplay(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "history.jsonl")
	if err := os.WriteFile(path, []byte("old\nnew\n"), 0600); err != nil {
		t.Fatal(err)
	}
	store := &unavailableCheckpointStore{&testCheckpointStore{cp: make(map[string]Checkpoint)}, true}
	if err := store.Save(ctx, Checkpoint{Source: "test", SourceKey: path, SessionID: "s", Cursor: "4"}); err != nil {
		t.Fatal(err)
	}
	var got []string
	e := New(Config{Name: "test", Source: singleFileSource{ref: FileRef{Path: path, SessionID: "s"}}, Checkpoints: store, OneShotPerFile: true, Dispatch: func(event Event, _ string) bool { got = append(got, event.Text); return true }})
	defer e.Stop()
	e.Scan(ctx)
	if len(got) != 0 {
		t.Fatalf("replayed without cursor: %v", got)
	}
	store.unavailable = false
	e.Scan(ctx)
	if len(got) != 1 || got[0] != "new" {
		t.Fatalf("expected only unread tail: %v", got)
	}
}

func TestReaderChangesOwnerWithoutAnEmptyScan(t *testing.T) {
	for _, authoritative := range []bool{false, true} {
		t.Run(strconv.FormatBool(authoritative), func(t *testing.T) {
			ctx := context.Background()
			path := filepath.Join(t.TempDir(), "shared.jsonl")
			old := FileRef{Path: path, SessionID: "old"}
			next := FileRef{Path: path, SessionID: "new"}
			source := &snapshotSource{files: []FileRef{old}}
			store := &testCheckpointStore{cp: make(map[string]Checkpoint)}
			var got []string
			e := New(Config{Name: "handoff", Source: source, Checkpoints: store, StopUndiscovered: authoritative, TailInterval: time.Hour,
				Dispatch: func(ev Event, id string) bool { got = append(got, id+":"+ev.Text); return true }})
			defer e.Stop()
			scan := func(content string, refs ...FileRef) {
				if err := os.WriteFile(path, []byte(content), 0600); err != nil {
					t.Fatal(err)
				}
				source.files = refs
				e.Scan(ctx)
			}
			scan("first\n", old)
			scan("first\nsecond\n", next)
			scan("first\nsecond\nthird\n", old, next)
			if len(got) != 2 || got[0] != "old:first" || got[1] != "new:second" {
				t.Fatalf("misrouted transcript: %v", got)
			}
			scan("first\nsecond\nthird\n", next, next)
			e.Stop()
			if len(got) != 3 || got[2] != "new:third" {
				t.Fatalf("failed to drain pending reply exactly once: %v", got)
			}
			cp, ok, _ := store.Get(ctx, "handoff", path)
			if !ok || cp.SessionID != "new" || cp.Cursor != "19" {
				t.Fatalf("checkpoint=%+v", cp)
			}
		})
	}
}

type turnBoundarySource struct {
	singleFileSource
	decoded int
}

func (s *turnBoundarySource) DecodeLine(string, []byte) ([]Event, error) {
	s.decoded++
	if s.decoded != 1 {
		return nil, nil
	}
	return []Event{{Text: "question"}, {Text: "tool"}, {Text: "answer", Commit: true}}, nil
}

type retryCheckpointStore struct {
	testCheckpointStore
	failed bool
}

func (s *retryCheckpointStore) Save(ctx context.Context, cp Checkpoint) error {
	if !s.failed {
		s.failed = true
		return errors.New("busy")
	}
	return s.testCheckpointStore.Save(ctx, cp)
}

func TestEngineRetriesTurnSuffixThenCheckpoint(t *testing.T) {
	path := filepath.Join(t.TempDir(), "updates.jsonl")
	if err := os.WriteFile(path, []byte("turn\n"), 0600); err != nil {
		t.Fatal(err)
	}
	store := &retryCheckpointStore{testCheckpointStore: testCheckpointStore{cp: make(map[string]Checkpoint)}}
	source := &turnBoundarySource{singleFileSource: singleFileSource{ref: FileRef{Path: path, SessionID: "s"}}}
	var got []string
	failed := false
	engine := New(Config{Name: "turns", Source: source, Checkpoints: store, TailInterval: time.Hour, Dispatch: func(ev Event, _ string) bool {
		if ev.Text == "tool" && !failed {
			failed = true
			return false
		}
		got = append(got, ev.Text)
		return true
	}})
	defer engine.Stop()
	ctx := context.Background()
	for range 2 {
		engine.Scan(ctx)
		if _, ok, _ := store.Get(ctx, "turns", path); ok {
			t.Fatal("committed before successful dispatch and checkpoint save")
		}
	}
	engine.Scan(ctx)
	cp, ok, err := store.Get(ctx, "turns", path)
	if err != nil || !ok || cp.Cursor != "5" || source.decoded != 1 || len(got) != 3 || got[0] != "question" || got[1] != "tool" || got[2] != "answer" {
		t.Fatalf("events=%v decoded=%d checkpoint=%+v err=%v", got, source.decoded, cp, err)
	}
}

type countingCheckpoints struct {
	*testCheckpointStore
	offsets []string
}

func (s *countingCheckpoints) Save(ctx context.Context, cp Checkpoint) error {
	s.offsets = append(s.offsets, cp.Cursor)
	return s.testCheckpointStore.Save(ctx, cp)
}

func TestArchiveCheckpointBatchStopsBeforeRejectedRecord(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.jsonl")
	if err := os.WriteFile(path, []byte("a\nb\nc\nd\ne\nf\ng\npartial"), 0600); err != nil {
		t.Fatal(err)
	}
	store := &countingCheckpoints{testCheckpointStore: &testCheckpointStore{cp: map[string]Checkpoint{}}}
	var delivered string
	reject := true
	e := New(Config{Name: "archive", Source: singleFileSource{ref: FileRef{Path: path, SessionID: "pane"}}, Checkpoints: store, OneShotPerFile: true, CheckpointBatchSize: 3, Dispatch: func(event Event, _ string) bool {
		if reject && event.Text == "e" {
			return false
		}
		delivered += event.Text
		return true
	}})
	defer e.Stop()
	e.Scan(context.Background())
	if delivered != "abcd" || len(store.offsets) != 2 || store.offsets[0] != "6" || store.offsets[1] != "8" {
		t.Fatalf("first pass %q, offsets %v", delivered, store.offsets)
	}
	reject = false
	e.Scan(context.Background())
	e.Scan(context.Background())
	if delivered != "abcdefg" || len(store.offsets) != 3 || store.offsets[2] != "14" {
		t.Fatalf("retry %q, offsets %v", delivered, store.offsets)
	}
}

func TestStopArchiveDuringImportFinishesOnlyInFlightBatch(t *testing.T) {
	path := filepath.Join(t.TempDir(), "archive.jsonl")
	if err := os.WriteFile(path, []byte("a\nb\nc\nd\ne\n"), 0600); err != nil {
		t.Fatal(err)
	}
	cp := &testCheckpointStore{cp: map[string]Checkpoint{}}
	var delivered string
	entered, release := make(chan struct{}), make(chan struct{})
	cfg := Config{Name: "archive", Source: singleFileSource{ref: FileRef{Path: path, SessionID: "pane"}}, Checkpoints: cp, OneShotPerFile: true, CheckpointBatchSize: 2,
		DispatchBatch: func(batch []Event, _ string) bool {
			if delivered == "" {
				close(entered)
				<-release
			}
			for _, event := range batch {
				delivered += event.Text
			}
			return true
		}}
	engine := New(cfg)
	engine.Start()
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		close(release)
		engine.Stop()
		t.Fatal("first batch not reached")
	}
	done := make(chan struct{})
	go func() { engine.Stop(); close(done) }()
	<-engine.stopCh
	close(release)
	<-done
	if delivered != "ab" {
		t.Fatalf("shutdown drained remaining history: %q", delivered)
	}
	replacement := New(cfg)
	replacement.Scan(context.Background())
	replacement.Stop()
	if delivered != "abcde" {
		t.Fatalf("resume skipped or repeated events: %q", delivered)
	}
}

type fileGroupSource struct {
	testSource
	files []FileRef
}

func (s fileGroupSource) DiscoverFiles(context.Context) ([]FileRef, error) { return s.files, nil }

func TestSingleRecordFilesBatchWithinOwnerAndReplayRejectedGroup(t *testing.T) {
	dir := t.TempDir()
	source := fileGroupSource{}
	for n, owner := range []string{"one", "one", "one", "two", "two"} {
		name := string(rune('a' + n))
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(name+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
		source.files = append(source.files, FileRef{Path: path, SourceKey: name, SessionID: owner})
	}
	cp := &testCheckpointStore{cp: map[string]Checkpoint{}}
	var attempts string
	engine := New(Config{Name: "archive", Source: source, Checkpoints: cp, OneShotPerFile: true, CheckpointBatchSize: 2,
		DispatchBatch: func(events []Event, owner string) bool {
			attempts += owner + "/"
			for _, event := range events {
				attempts += event.Text
			}
			return attempts != "one/ab"
		}})
	defer engine.Stop()
	engine.Scan(context.Background())
	if attempts != "one/abtwo/de" || len(cp.cp) != 2 {
		t.Fatalf("dispatch %q checkpoints %v", attempts, cp.cp)
	}
	engine.Scan(context.Background())
	engine.Scan(context.Background())
	if attempts != "one/abtwo/deone/abone/c" || len(cp.cp) != 5 {
		t.Fatalf("replay %q checkpoints %v", attempts, cp.cp)
	}
	for _, ref := range source.files {
		cursor := cp.cp["archive\x00"+ref.SourceKey]
		if cursor.Cursor != "2" || cursor.SessionID != ref.SessionID {
			t.Fatalf("wrong owner or offset %+v", cursor)
		}
	}
}

type retryFileGroup struct{ fileGroupSource }

func (retryFileGroup) DecodeLine(path string, line []byte) ([]Event, error) {
	return (decodeFailureSource{}).DecodeLine(path, line)
}

func TestArchiveReadGapPreservesOrderAcrossFiles(t *testing.T) {
	for _, gap := range []string{"missing", "decode", "partial"} {
		t.Run(gap, func(t *testing.T) {
			dir := t.TempDir()
			source := retryFileGroup{}
			for _, name := range []string{"a", "b", "c", "d"} {
				path := filepath.Join(dir, name)
				owner := "one"
				if name == "d" {
					owner = "two"
				}
				source.files = append(source.files, FileRef{Path: path, SourceKey: name, SessionID: owner})
				content := name + "\n"
				if name == "b" {
					switch gap {
					case "missing":
						continue
					case "decode":
						content = "broken\n"
					case "partial":
						content = "b"
					}
				}
				if err := os.WriteFile(path, []byte(content), 0600); err != nil {
					t.Fatal(err)
				}
			}
			cp := &testCheckpointStore{cp: map[string]Checkpoint{}}
			got := map[string]string{}
			e := New(Config{Name: "archive", Source: source, Checkpoints: cp, OneShotPerFile: true, CheckpointBatchSize: 64, DispatchBatch: func(events []Event, id string) bool {
				for _, event := range events {
					got[id] += event.Text
				}
				return true
			}})
			defer e.Stop()
			e.Scan(context.Background())
			if got["one"] != "a" || got["two"] != "d" || len(cp.cp) != 2 {
				t.Fatalf("gap advanced history %v, %d cursors", got, len(cp.cp))
			}
			if err := os.WriteFile(filepath.Join(dir, "b"), []byte("b\n"), 0600); err != nil {
				t.Fatal(err)
			}
			e.Scan(context.Background())
			e.Scan(context.Background())
			if got["one"] != "abc" || got["two"] != "d" || len(cp.cp) != 4 {
				t.Fatalf("replay %v, %d cursors", got, len(cp.cp))
			}
		})
	}
}

type recoveryFiles struct {
	testSource
	files []FileRef
}

func (s recoveryFiles) DiscoverFiles(context.Context) ([]FileRef, error) {
	return s.files, nil
}

func TestReleaseSessionDuringUnrelatedReplay(t *testing.T) {
	dir := t.TempDir()
	var files []FileRef
	for _, id := range []string{"busy", "recovering"} {
		path := filepath.Join(dir, id)
		if err := os.WriteFile(path, []byte("reply\n"), 0600); err != nil {
			t.Fatal(err)
		}
		files = append(files, FileRef{Path: path, SessionID: id})
	}
	started, resume := make(chan struct{}), make(chan struct{})
	engine := New(Config{
		Source:      recoveryFiles{files: files},
		Checkpoints: &testCheckpointStore{cp: make(map[string]Checkpoint)},
		Dispatch: func(_ Event, id string) bool {
			if id == "busy" {
				close(started)
				<-resume
			} else {
				t.Error("released owner was reopened by stale discovery")
			}
			return true
		},
	})
	defer engine.Stop()
	unblock := sync.OnceFunc(func() { close(resume) })
	defer unblock()
	done := make(chan struct{})
	go func() { engine.Scan(context.Background()); close(done) }()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("replay never started")
	}
	released := make(chan struct{})
	go func() { engine.ReleaseSession("recovering"); close(released) }()
	select {
	case <-released:
	case <-time.After(time.Second):
		t.Fatal("recovery blocked on another session")
	}
	// In contrast, releasing the busy session itself must wait for its
	// in-flight dispatch and final checkpoint before returning.
	engine.mu.Lock()
	reader := engine.watchers[files[0].Path]
	engine.mu.Unlock()
	drained := make(chan struct{})
	go func() { engine.ReleaseSession("busy"); close(drained) }()
	select {
	case <-reader.stopCh:
	case <-time.After(time.Second):
		t.Fatal("busy session was not signaled to stop")
	}
	select {
	case <-drained:
		t.Fatal("busy reader released before dispatch finished")
	default:
	}
	unblock()
	<-drained
	<-done
}
