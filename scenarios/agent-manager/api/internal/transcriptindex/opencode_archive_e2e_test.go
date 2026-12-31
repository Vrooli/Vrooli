package transcriptindex_test

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"agent-manager/internal/adapters/runner"
	"agent-manager/internal/adapters/runner/codecs"
	"agent-manager/internal/adapters/runner/opencodearchive"
	"agent-manager/internal/conversationsearch"
	"agent-manager/internal/domain"
	"agent-manager/internal/invocationreadmodel"
	"agent-manager/internal/runsignal"
	"agent-manager/internal/transcriptindex"

	"github.com/google/uuid"
	"github.com/vrooli/cli-core/agenttranscript"
	_ "modernc.org/sqlite"
)

// This uses OpenCode's durable session_message/session_part table shape in a
// temporary DB. It proves the adapter and full local Agent Manager path, but
// is fixture evidence, not a live archive or unseen-harness showcase.
func TestOpenCodeArchiveFlowsThroughIndexSearchAndResume(t *testing.T) {
	r := newRig(t, transcriptindex.DefaultRecallMaxBytes)
	if err := os.MkdirAll(filepath.Dir(r.openCodeDB), 0o700); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", r.openCodeDB)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, statement := range []string{
		`CREATE TABLE session_message (id TEXT PRIMARY KEY, session_id TEXT NOT NULL, seq INTEGER NOT NULL, data TEXT NOT NULL)`,
		`CREATE TABLE session_part (message_id TEXT NOT NULL, session_id TEXT NOT NULL, ordinal INTEGER NOT NULL, data TEXT NOT NULL)`,
		`INSERT INTO session_message VALUES ('msg-user', 'ses_archive_47', 1, '{"id":"msg-user","sessionID":"ses_archive_47","role":"user","time":{"created":1763798400000}}')`,
		`INSERT INTO session_part VALUES ('msg-user', 'ses_archive_47', 0, '{"id":"part-user","type":"text","text":"Which archive path should remain searchable?"}')`,
		`INSERT INTO session_message VALUES ('msg-assistant', 'ses_archive_47', 2, '{"id":"msg-assistant","sessionID":"ses_archive_47","role":"assistant","time":{"created":1763798401000}}')`,
		`INSERT INTO session_part VALUES ('msg-assistant', 'ses_archive_47', 0, '{"id":"part-assistant","type":"text","text":"Keep OpenCode archive identity through the shared parser."}')`,
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	if summary := r.tick(); summary.Discovered != 1 || summary.Read != 1 {
		t.Fatalf("OpenCode archive indexing summary = %+v", summary)
	}
	archiveCache := opencodearchive.CacheDirectory(r.openCodeDB, r.openCodeCache)
	entries, err := os.ReadDir(archiveCache)
	if err != nil || len(entries) != 1 {
		t.Fatalf("OpenCode archive cache entries = %v, err=%v", entries, err)
	}
	archivePath := filepath.Join(archiveCache, entries[0].Name())
	row := r.row(archivePath)
	if row.Harness != "opencode" || row.SessionID != "ses_archive_47" {
		t.Fatalf("indexed OpenCode identity = harness %q session %q", row.Harness, row.SessionID)
	}
	if row.Active {
		t.Fatal("rebuilding the archive made historical work appear active")
	}
	initialRunID := row.RunID

	// A later native database message refreshes the derived JSONL source and
	// remains on the same local indexed session lineage.
	db, err = sql.Open("sqlite", r.openCodeDB)
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`INSERT INTO session_message VALUES ('msg-followup', 'ses_archive_47', 3, '{"id":"msg-followup","sessionID":"ses_archive_47","role":"assistant","time":{"created":1763798402000}}')`,
		`INSERT INTO session_part VALUES ('msg-followup', 'ses_archive_47', 0, '{"id":"part-followup","type":"text","text":"The archive tail updated incrementally."}')`,
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if summary := r.tick(); summary.Read != 1 {
		t.Fatalf("OpenCode archive tail summary = %+v", summary)
	}
	row = r.row(archivePath)
	if row.RunID != initialRunID || row.SessionID != "ses_archive_47" {
		t.Fatalf("OpenCode archive tail changed session lineage: initial run %q, current row %+v", initialRunID, row)
	}

	ctx := context.Background()
	normalizer, err := conversationsearch.NewNormalizer(conversationsearch.NormalizerConfig{})
	if err != nil {
		t.Fatal(err)
	}
	source, err := conversationsearch.NewSQLiteSource(r.db.DB, normalizer)
	if err != nil {
		t.Fatal(err)
	}
	searchRepo := conversationsearch.NewSQLiteRepository(r.db.DB)
	searchIndexer, err := conversationsearch.NewIndexer(conversationsearch.IndexerOptions{Source: source, Repository: searchRepo})
	if err != nil {
		t.Fatal(err)
	}
	job, err := searchIndexer.RunOnce(ctx, 0)
	if err != nil || job.State != conversationsearch.ReindexComplete {
		t.Fatalf("OpenCode search indexing job = %#v, err=%v", job, err)
	}
	service, err := conversationsearch.NewService(searchRepo, searchRepo, searchRepo, []byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	response, err := service.SearchText(ctx, conversationsearch.TextSearchRequest{
		Query: "updated incrementally", PageSize: 10,
		Filters: conversationsearch.SearchFilters{Harnesses: []string{"opencode"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, hit := range response.Hits {
		if hit.Document.SourceRunID == row.RunID && hit.Document.SourceSessionID == row.SessionID && strings.Contains(hit.Document.Content, "updated incrementally") {
			found = true
		}
	}
	if !found {
		t.Fatalf("OpenCode archive tail query produced %d hits without session identity", len(response.Hits))
	}

	format, ok := agenttranscript.FormatFor("opencode")
	if !ok {
		t.Fatal("shared OpenCode format descriptor is unavailable")
	}
	codec := codecs.NewOpenCodeForTest()
	resume := codec.BuildContinueArgs(codec.NewState(), runner.ContinueRequest{
		RunID: uuid.New(), SessionID: row.SessionID, Prompt: "continue this indexed session",
		ResolvedConfig: &domain.RunConfig{RunnerType: domain.RunnerTypeOpenCode},
	})
	if !hasArgPair(resume, format.ResumeFlag, row.SessionID) {
		t.Fatalf("shared OpenCode resume flag %q missing from %#v", format.ResumeFlag, resume)
	}

	// Resume serialization is checked locally only; the adapter never launches
	// OpenCode or transmits the selected context.
	if strings.Contains(strings.Join(resume, " "), "Which archive path") {
		t.Fatal("resume args unexpectedly contain archived conversation content")
	}
}

func TestOpenCodeArchiveTypedInlineUsage(t *testing.T) {
	r := newRig(t, transcriptindex.DefaultRecallMaxBytes)
	r.now = time.UnixMilli(1763798402000).Add(time.Minute)
	if err := os.MkdirAll(filepath.Dir(r.openCodeDB), 0700); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", r.openCodeDB)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, q := range []string{
		`CREATE TABLE session_message(id TEXT PRIMARY KEY, session_id TEXT,type TEXT,seq INTEGER,data TEXT)`,
		`CREATE TABLE session_part(message_id TEXT,session_id TEXT,ordinal INTEGER,type TEXT,data TEXT)`,
		`INSERT INTO session_message VALUES ('u','ses_inline','user',1,'{"text":"read the ledger","time":{"created":1763798400000}}')`,
		`INSERT INTO session_message VALUES ('a','ses_inline','assistant',2,'{"model":{"id":"test-model"},"tokens":{"input":37,"output":12,"cache":{"read":200,"write":6}},"content":[{"type":"text","text":"one"},{"type":"text","text":"two"}],"time":{"created":1763798401000,"firstToken":1763798401100,"streamed":1763798401850,"completed":1763798401900}}')`,
		`INSERT INTO session_message VALUES ('b','ses_inline','assistant',3,'{"tokens":{"input":9,"output":3},"content":[],"time":{"created":1763798402000}}')`,
		`INSERT INTO session_message VALUES ('c','ses_inline','assistant',4,'{"tokens":{"input":9,"output":3},"content":[],"time":{"created":1763798402000}}')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if got := r.tick(); got.Read != 1 {
		t.Fatalf("index: %+v", got)
	}
	cache := opencodearchive.CacheDirectory(r.openCodeDB, r.openCodeCache)
	paths, err := filepath.Glob(filepath.Join(cache, "*.jsonl"))
	if err != nil || len(paths) != 1 {
		t.Fatalf("projection: %v %v", paths, err)
	}
	data, err := os.ReadFile(paths[0])
	if err != nil {
		t.Fatal(err)
	}
	var messages []agenttranscript.Message
	for _, line := range strings.Split(string(data), "\n") {
		messages = append(messages, agenttranscript.ParseMessages("opencode", []byte(line))...)
	}
	if len(messages) != 3 || messages[0].Role != "user" || messages[0].Text != "read the ledger" || messages[1].Role != "assistant" || messages[2].Text != "two" {
		t.Fatalf("messages: %+v", messages)
	}
	r.tick()
	if !r.row(paths[0]).Active {
		t.Fatal("recent native event should keep import active")
	}
	r.now = r.now.Add(11 * time.Minute)
	r.tick()
	if r.row(paths[0]).Active {
		t.Fatal("cache mtime kept an idle conversation alive")
	}
	rows := r.usageRows(r.row(paths[0]).RunID)
	if len(rows) != 3 {
		t.Fatalf("usage rows: %+v", rows)
	}
	for _, row := range rows {
		if row.ObservedAt.UnixMilli() == 1763798402000 && row.Usage.InputTokens == 9 {
			continue
		}
		u := row.Usage
		if row.ObservedAt.UnixMilli() != 1763798401000 || u.InputTokens != 37 || u.OutputTokens != 12 || u.CacheReadTokens != 200 || u.CacheCreationTokens != 6 || u.Model != "test-model" {
			t.Fatalf("usage: %+v", row)
		}
	}

	// The steward reads the invocation cohort, not the indexer's private rows.
	ctx := context.Background()
	if err := r.svc.ProjectPendingInvocationReadModels(ctx); err != nil {
		t.Fatal(err)
	}
	store := r.repos.InvocationReadModel.(interface {
		CohortRows(context.Context, []string, string) ([]invocationreadmodel.CohortRun, error)
	})
	cohort, err := store.CohortRows(ctx, []string{r.row(paths[0]).RunID}, "")
	if err != nil || len(cohort) != 1 || cohort[0].TotalTokens != 37+12+200+6+2*(9+3) {
		t.Fatalf("projected OpenCode usage: %+v, error %v", cohort, err)
	}

	spent, found, err := r.repos.InvocationReadModel.(interface {
		TimeAccountingForRun(context.Context, string) (runsignal.TimeAccounting, bool, error)
	}).TimeAccountingForRun(ctx, r.row(paths[0]).RunID)
	if err != nil || !found || spent.ModelGeneratingMS != 750 {
		t.Fatalf("archive stream timing: %+v found %v err %v", spent, found, err)
	}
	// Simulate an older projection with no provider message IDs and one
	// missing contribution. Schema initialization must queue the correction.
	id := r.row(paths[0]).RunID
	for _, statement := range []string{
		"UPDATE transcript_usage SET message_id='' WHERE run_id=?",
		"UPDATE invocation_read_model_runs SET total_tokens=267 WHERE run_id=?",
	} {
		if _, err := r.db.ExecContext(ctx, statement, id); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := r.db.ExecContext(ctx, "DELETE FROM schema_migrations_done WHERE name='2026-12-21-opencode-message-usage'"); err != nil {
		t.Fatal(err)
	}
	if err := r.db.InitializeSchema(); err != nil {
		t.Fatal(err)
	}
	if err := r.svc.ProjectPendingInvocationReadModels(ctx); err != nil {
		t.Fatal(err)
	}
	cohort, err = store.CohortRows(ctx, []string{id}, "")
	if err != nil || len(cohort) != 1 || cohort[0].TotalTokens != 279 {
		t.Fatalf("legacy message backfill: %+v %v", cohort, err)
	}
}

func TestOpenCodeArchiveRebindsSwappedLegacyInodesAtomically(t *testing.T) {
	r := newRig(t, transcriptindex.DefaultRecallMaxBytes)
	ctx := context.Background()
	if err := os.MkdirAll(filepath.Dir(r.openCodeDB), 0700); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", r.openCodeDB)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE session_message(id TEXT,session_id TEXT,seq INTEGER,type TEXT,data TEXT);
 CREATE TABLE session_part(message_id TEXT,session_id TEXT,ordinal INTEGER,data TEXT);
 INSERT INTO session_message VALUES ('a','ses_a',1,'assistant','{"tokens":{"input":17},"content":[{"type":"text","text":"alpha"}],"time":{"created":1763798401000}}');
 INSERT INTO session_message VALUES ('b','ses_b',1,'assistant','{"tokens":{"input":39},"content":[{"type":"text","text":"beta"}],"time":{"created":1763798402000}}')`); err != nil {
		t.Fatal(err)
	}
	r.tick()
	root := opencodearchive.CacheDirectory(r.openCodeDB, r.openCodeCache)
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := r.db.ExecContext(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	old := map[string]transcriptindex.FileRow{}
	for _, sid := range []string{"ses_a", "ses_b"} {
		path := filepath.Join(root, opencodearchive.SessionFilename(sid))
		f := r.row(path)
		old[sid] = f
		exec("UPDATE runs SET import_source_session_id='' WHERE id=?", f.RunID)
	}
	for sid, f := range old {
		swapped := "ses_a"
		if sid == "ses_a" {
			swapped = "ses_b"
		}
		key := "inode-" + sid
		exec("UPDATE runs SET session_id=?,import_source_session_id=? WHERE id=?", swapped, swapped, f.RunID)
		exec("UPDATE transcript_files SET file_key=?,session_id=?,header_session_id=? WHERE file_key=?", key, swapped, swapped, f.Key)
		exec("UPDATE transcript_usage SET file_key=? WHERE file_key=?", key, f.Key)
	}
	exec("UPDATE transcript_files SET head_hash='bad' WHERE file_key='inode-ses_b'")
	r.restart()
	if s, err := r.index.RunOnce(ctx); err != nil || len(s.Failures) == 0 {
		t.Fatalf("mismatch accepted: %+v %v", s, err)
	}
	if got := r.row(old["ses_a"].Path); got.SessionID != "ses_b" || got.Key != "inode-ses_a" {
		t.Fatalf("partial repair: %+v", got)
	}
	exec("UPDATE transcript_files SET head_hash=? WHERE file_key='inode-ses_b'", old["ses_b"].HeadHash)
	r.tick()
	r.restart()
	r.tick()
	for sid, f := range old {
		got := r.row(f.Path)
		usage := r.usageRows(f.RunID)
		run, err := r.repos.Runs.Get(ctx, uuid.MustParse(f.RunID))
		if err != nil || got.Key != f.Key || got.RunID != f.RunID || got.SessionID != sid || run.SessionID != sid || run.ImportSourceSessionID != sid || len(usage) != 1 || usage[0].FileKey != f.Key || usage[0].Usage.InputTokens != map[string]int{"ses_a": 17, "ses_b": 39}[sid] {
			t.Fatalf("broken binding: %+v %+v %v", got, usage, err)
		}
	}
}

func TestOpenCodeArchiveFinalizesEarlierMessageBeyondHead(t *testing.T) {
	r := newRig(t, transcriptindex.DefaultRecallMaxBytes)
	if err := os.MkdirAll(filepath.Dir(r.openCodeDB), 0700); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", r.openCodeDB)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE session_message(id TEXT,session_id TEXT,seq INTEGER,type TEXT,data TEXT);
 CREATE TABLE session_part(message_id TEXT,session_id TEXT,ordinal INTEGER,data TEXT);`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO session_message VALUES ('u','ses_mutable',1,'user',?)`, `{"text":"`+strings.Repeat("x", 9000)+`","time":{"created":1763798400000}}`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO session_message VALUES ('a','ses_mutable',2,'assistant','{"tokens":{"input":0},"content":[],"time":{"created":1763798401000}}')`); err != nil {
		t.Fatal(err)
	}
	r.tick()
	path := filepath.Join(opencodearchive.CacheDirectory(r.openCodeDB, r.openCodeCache), opencodearchive.SessionFilename("ses_mutable"))
	first := r.row(path)
	if _, err := db.Exec(`UPDATE session_message SET data='{"tokens":{"input":19},"content":[{"type":"text","text":"finished"}],"time":{"created":1763798401000}}' WHERE id='a';
 INSERT INTO session_message VALUES ('b','ses_mutable',3,'assistant','{"tokens":{"input":11},"content":[],"time":{"created":1763798402000}}')`); err != nil {
		t.Fatal(err)
	}
	r.restart()
	r.tick()
	r.tick()
	row := r.row(path)
	rows := r.usageRows(row.RunID)
	if row.RunID != first.RunID || row.Key != first.Key || len(rows) != 2 || rows[0].Usage.InputTokens+rows[1].Usage.InputTokens != 30 {
		t.Fatalf("mutable message lost or double counted: %v, rows=%+v", row.RunID, rows)
	}
}
