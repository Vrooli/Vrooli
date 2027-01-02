package main

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

func TestArchiveBatchAtomicFailureAndCheckpointReplay(t *testing.T) {
	ctx := context.Background()
	db := setupTestDB(t)
	if err := ensureConversationFTS(ctx, db); err != nil {
		t.Fatal(err)
	}
	conversations := NewConversationStoreWithRepository(NewSQLConversationRepository(db))
	cp := &archiveFailOnceCheckpointStore{inner: NewSQLAgentTranscriptCheckpointStore(db)}
	indexer := NewNativeArchiveIndexer(conversations, cp, nil)
	path := filepath.Join(t.TempDir(), "history.jsonl")
	file := NativeArchiveFile{Harness: "claude", Path: path, SourceKey: "test-key", NativeSessionID: "native", WebConsoleSessionID: "archive"}
	var data []byte
	for i := range 75 {
		data = append(data, nativeArchiveCorpusLine("claude", "user", "message "+strconv.Itoa(i), false)...)
		data = append(data, '\n')
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	engine, err := indexer.NewEngine([]NativeArchiveFile{file})
	if err != nil {
		t.Fatal(err)
	}
	defer engine.Stop()
	if _, err := db.Exec(`CREATE TRIGGER reject_third BEFORE INSERT ON conversation_events WHEN NEW.sequence=3 BEGIN SELECT RAISE(ABORT,'injected failure'); END`); err != nil {
		t.Fatal(err)
	}
	engine.Scan(ctx)
	if n := conversations.CountSessionEvents(ctx, "archive"); n != 0 {
		t.Fatalf("partial transaction exposed %d rows", n)
	}
	if _, ok, err := cp.Get(ctx, "native-archive-index", "test-key"); err != nil || ok {
		t.Fatalf("advanced past rejected batch: %v %v", ok, err)
	}
	if _, err := db.Exec("DROP TRIGGER reject_third"); err != nil {
		t.Fatal(err)
	}
	cp.failNextSave()
	engine.Scan(ctx)
	if n := conversations.CountSessionEvents(ctx, "archive"); n != 64 {
		t.Fatalf("expected only first committed batch, got %d", n)
	}
	engine.Scan(ctx)
	events := conversations.ListSession(ctx, "archive").Events
	if len(events) != 75 {
		t.Fatalf("replay count %d", len(events))
	}
	for i, event := range events {
		if event.Sequence != int64(i+1) || event.Text != "message "+strconv.Itoa(i) {
			t.Fatalf("event %d: %+v", i, event)
		}
	}
	cursor, ok, err := cp.Get(ctx, "native-archive-index", "test-key")
	if err != nil || !ok || cursor.Cursor != strconv.Itoa(len(data)) {
		t.Fatalf("final checkpoint %+v %v", cursor, err)
	}
}

func TestArchiveFileCheckpointsRollbackTogether(t *testing.T) {
	ctx := context.Background()
	db := setupTestDB(t)
	store := NewSQLAgentTranscriptCheckpointStore(db)
	cps := []AgentTranscriptCheckpoint{
		{Source: "native-archive-index", SourceKey: "file-a", SessionID: "pane", Cursor: "1"},
		{Source: "native-archive-index", SourceKey: "file-b", SessionID: "pane", Cursor: "2"},
	}
	if err := store.Save(ctx, cps[0]); err != nil {
		t.Fatal(err)
	}
	cps[0].Cursor = "3"
	if _, err := db.Exec(`CREATE TRIGGER reject_second BEFORE INSERT ON agent_transcript_checkpoints
 WHEN new.source_key='file-b' BEGIN SELECT RAISE(ABORT,'injected failure'); END`); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveBatch(ctx, cps); err == nil {
		t.Fatal("expected checkpoint failure")
	}
	first, ok, err := store.Get(ctx, cps[0].Source, cps[0].SourceKey)
	if err != nil || !ok || first.Cursor != "1" {
		t.Fatalf("first cursor advanced after rollback %+v %v", first, err)
	}
	if _, ok, err := store.Get(ctx, cps[1].Source, cps[1].SourceKey); err != nil || ok {
		t.Fatalf("second cursor persisted %v %v", ok, err)
	}
	if _, err := db.Exec("DROP TRIGGER reject_second"); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveBatch(ctx, cps); err != nil {
		t.Fatal(err)
	}
	for _, cp := range cps {
		got, ok, err := store.Get(ctx, cp.Source, cp.SourceKey)
		if err != nil || !ok || got.Cursor != cp.Cursor || got.SessionID != cp.SessionID {
			t.Fatalf("replay %+v %v", got, err)
		}
	}
}

func TestArchiveOpenCodePartialFileRestart(t *testing.T) {
	ctx := context.Background()
	db := setupTestDB(t)
	conversations := NewConversationStoreWithRepository(NewSQLConversationRepository(db))
	indexer := NewNativeArchiveIndexer(conversations, NewSQLAgentTranscriptCheckpointStore(db), nil)
	roots := NativeArchiveRootsFromHome(t.TempDir())
	const id = "native-opencode-session-1"
	var files []NativeArchiveFile
	for i, text := range []string{"first", "second", "third"} {
		record := nativeArchiveCorpusLine("opencode", "assistant", text, false)
		if i == 1 {
			record = record[:len(record)-1]
		}
		path := writeOpenCodeArchiveRecord(t, roots, id, i, record)
		files = append(files, NativeArchiveFile{Harness: "opencode", Path: path, NativeSessionID: id, WebConsoleSessionID: "archive"})
	}
	if _, err := indexer.NewEngine(files); err == nil {
		t.Fatal("conflicting file cursors silently admitted")
	}
	for i := range files {
		files[i].SourceKey = "record-" + strconv.Itoa(i)
	}
	scan := func() {
		t.Helper()
		engine, err := indexer.NewEngine(files)
		if err != nil {
			t.Fatal(err)
		}
		engine.Scan(ctx)
		engine.Stop()
	}
	scan()
	if events := conversations.ListSession(ctx, "archive").Events; len(events) != 1 || events[0].Text != "first" {
		t.Fatalf("incomplete file was skipped %+v", events)
	}
	writeOpenCodeArchiveRecord(t, roots, id, 1, nativeArchiveCorpusLine("opencode", "assistant", "second", false))
	scan()
	scan()
	events := conversations.ListSession(ctx, "archive").Events
	if len(events) != 3 {
		t.Fatalf("expected three messages, got %d", len(events))
	}
	for i, text := range []string{"first", "second", "third"} {
		if events[i].Sequence != int64(i+1) || events[i].Text != text {
			t.Fatalf("message %d: %+v", i, events[i])
		}
	}
}
