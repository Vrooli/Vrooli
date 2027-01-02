package telemetry

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/vrooli/cli-core/harnesscontract"

	_ "modernc.org/sqlite"
)

func TestReadMapsAssistantAndCompactionMessages(t *testing.T) {
	path := filepath.Join(t.TempDir(), "opencode.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	schema := `
CREATE TABLE session_v2 (id text PRIMARY KEY, parent_id text, agent text, model text, cost real,
  tokens_input integer, tokens_output integer, tokens_reasoning integer, tokens_cache_read integer,
  tokens_cache_write integer, time_created integer, time_updated integer);
CREATE TABLE session_message (id text PRIMARY KEY, session_id text, type text, seq integer,
  time_created integer, time_updated integer, data text);`
	if _, err := db.Exec(schema); err != nil {
		t.Fatal(err)
	}
	created := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	assistant := map[string]any{
		"time": map[string]any{
			"created":    created.UnixMilli(),
			"firstToken": created.Add(400 * time.Millisecond).UnixMilli(),
			"streamed":   created.Add(900 * time.Millisecond).UnixMilli(),
			"completed":  created.Add(1500 * time.Millisecond).UnixMilli(),
		},
		"agent":  "build",
		"model":  map[string]any{"id": "deepseek-v4.1-flash", "providerID": "opencode-go"},
		"finish": "tool-calls",
		"cost":   0.25,
		"tokens": map[string]any{"input": 100, "output": 20, "reasoning": 5, "cache": map[string]any{"read": 900, "write": 50}},
		"content": []any{
			map[string]any{"type": "text", "text": "I will edit the file."},
			map[string]any{"type": "tool", "name": "edit", "time": map[string]any{
				"created": created.Add(1000 * time.Millisecond).UnixMilli(),
				"ran":     created.Add(1200 * time.Millisecond).UnixMilli(),
			}, "state": map[string]any{
				"status": "error", "error": map[string]any{"type": "tool.execution", "message": "could not find oldString"},
			}},
		},
	}
	// A real compaction row carries no model; it must inherit the session's.
	compaction := map[string]any{
		"time":   map[string]any{"created": created.UnixMilli()},
		"status": "failed",
		"reason": "auto",
		"error":  map[string]any{"type": "compaction.failed", "message": "summary reached output token limit"},
		"cost":   0.01,
		"tokens": map[string]any{"input": 10, "output": 2, "cache": map[string]any{"read": 90}},
	}
	sessionModel, _ := json.Marshal(map[string]any{"id": "deepseek-v4.1-flash", "providerID": "opencode-go"})
	mustExec(t, db, `INSERT INTO session_v2 VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`,
		"ses_1", "", "build", string(sessionModel), 0.26, 110, 22, 5, 990, 50, created.UnixMilli(), created.UnixMilli())
	mustExec(t, db, `INSERT INTO session_message VALUES (?,?,?,?,?,?,?)`,
		"msg_1", "ses_1", "assistant", 1, created.UnixMilli(), created.UnixMilli(), mustJSON(t, assistant))
	mustExec(t, db, `INSERT INTO session_message VALUES (?,?,?,?,?,?,?)`,
		"msg_2", "ses_1", "compaction", 2, created.UnixMilli(), created.UnixMilli(), mustJSON(t, compaction))

	got, err := Read(context.Background(), Options{Path: path, Since: created.Add(-time.Hour), Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Turns) != 1 || len(got.Compactions) != 1 || len(got.Sessions) != 1 {
		t.Fatalf("telemetry = %+v", got)
	}
	turn := got.Turns[0]
	if turn.Model != "opencode-go/deepseek-v4.1-flash" || turn.Provider != "opencode-go" {
		t.Fatalf("turn model = %q provider = %q", turn.Model, turn.Provider)
	}
	if !turn.HasText || !turn.HasToolCalls || turn.Empty() {
		t.Fatalf("turn content flags = %+v", turn)
	}
	if len(turn.ToolCalls) != 1 || turn.ToolCalls[0].Status != "error" || turn.ToolCalls[0].Error == "" || turn.ToolCalls[0].ErrorType != "tool.execution" {
		t.Fatalf("tool calls = %+v", turn.ToolCalls)
	}
	if turn.Usage.CachedInputTokens != 900 || turn.Usage.CacheWriteTokens != 50 || turn.Usage.ReasoningTokens != 5 {
		t.Fatalf("usage = %+v", turn.Usage)
	}
	if turn.DurationMS != 1500 {
		t.Fatalf("turn duration = %dms", turn.DurationMS)
	}
	if turn.ToolCalls[0].DurationMS != 200 {
		t.Fatalf("tool duration = %dms", turn.ToolCalls[0].DurationMS)
	}
	if turn.Phases == nil || *turn.Phases != (harnesscontract.TurnPhases{FirstTokenMS: 400, GenerationMS: 600, ToolMS: 200, SettlementMS: 300}) {
		t.Fatalf("turn phases = %+v", turn.Phases)
	}
	if got.Compactions[0].Status != "failed" || got.Compactions[0].Error == "" || got.Compactions[0].ErrorType != "compaction.failed" {
		t.Fatalf("compaction = %+v", got.Compactions[0])
	}
	if got.Compactions[0].Model != "opencode-go/deepseek-v4.1-flash" || got.Compactions[0].Agent != "build" {
		t.Fatalf("compaction identity = %+v", got.Compactions[0])
	}
	session := got.Sessions[0]
	if session.ID != "ses_1" || session.Compactions != 1 || session.Usage.CachedInputTokens != 990 {
		t.Fatalf("session = %+v", session)
	}
}

func TestReadFiltersBySessionAndWindow(t *testing.T) {
	path := filepath.Join(t.TempDir(), "opencode.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`
CREATE TABLE session_v2 (id text PRIMARY KEY, parent_id text, agent text, model text, cost real,
  tokens_input integer, tokens_output integer, tokens_reasoning integer, tokens_cache_read integer,
  tokens_cache_write integer, time_created integer, time_updated integer);
CREATE TABLE session_message (id text PRIMARY KEY, session_id text, type text, seq integer,
  time_created integer, time_updated integer, data text);`); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	for index, session := range []string{"ses_a", "ses_b"} {
		payload := mustJSON(t, map[string]any{
			"time":   map[string]any{"created": now.Add(-time.Duration(index) * time.Hour).UnixMilli()},
			"model":  map[string]any{"id": "m", "providerID": "p"},
			"finish": "stop",
			"content": []any{
				map[string]any{"type": "text", "text": "ok"},
			},
		})
		mustExec(t, db, `INSERT INTO session_message VALUES (?,?,?,?,?,?,?)`,
			"msg_"+session, session, "assistant", 1, now.UnixMilli(), now.UnixMilli(), payload)
	}
	got, err := Read(context.Background(), Options{Path: path, SessionID: "ses_a", Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Turns) != 1 || got.Turns[0].SessionID != "ses_a" {
		t.Fatalf("filtered turns = %+v", got.Turns)
	}
}

func mustJSON(t *testing.T, value any) string {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func mustExec(t *testing.T, db *sql.DB, query string, args ...any) {
	t.Helper()
	if _, err := db.Exec(query, args...); err != nil {
		t.Fatal(err)
	}
}

func TestHistoricalWindowExcludesLaterEvidence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "opencode.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mustExec(t, db, `CREATE TABLE session_v2 (id text PRIMARY KEY,parent_id text,agent text,model text,cost real,tokens_input integer,tokens_output integer,tokens_reasoning integer,tokens_cache_read integer,tokens_cache_write integer,time_created integer,time_updated integer);
 CREATE TABLE session_message (id text PRIMARY KEY,session_id text,type text,seq integer,time_created integer,time_updated integer,data text);`)
	for _, row := range []struct {
		id               string
		created, updated int
	}{
		{"in", 100, 200}, {"later", 201, 201}, {"changed", 150, 201}, {"prior", 99, 99},
	} {
		mustExec(t, db, `INSERT INTO session_v2 VALUES (?,NULL,'build','{}',1,0,0,0,0,0,?,?)`, row.id, row.created, row.updated)
		mustExec(t, db, `INSERT INTO session_message VALUES (?,?,'assistant',1,?,?,'{}')`, row.id, row.id, row.created, row.updated)
	}
	options := Options{Path: path, Since: time.UnixMilli(100), Until: time.UnixMilli(200)}
	got, err := Read(context.Background(), options)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Sessions) != 1 || got.Sessions[0].ID != "in" || len(got.Turns) != 1 || got.Turns[0].SessionID != "in" {
		t.Fatalf("sessions=%d turns=%d", len(got.Sessions), len(got.Turns))
	}
	options.Since = options.Until.Add(time.Second)
	if _, err := Read(context.Background(), options); err == nil {
		t.Fatal("reversed window accepted")
	}
}

func TestCompletedShellCanHaveNonzeroExit(t *testing.T) {
	var m sessionMessage
	if err := json.Unmarshal([]byte(`{"content":[
 {"type":"tool","name":"shell","state":{"status":"completed","metadata":{"exit":7}}},
 {"type":"tool","name":"bash","state":{"status":"completed","metadata":{"exit":1}}},
 {"type":"tool","name":"shell","state":{"status":"completed","metadata":{"exit":0}}},
 {"type":"tool","name":"edit","state":{"status":"completed","metadata":{"exit":7}}},
 {"type":"tool","name":"shell","state":{"status":"error","error":{"type":"denied"},"metadata":{"exit":7}}}
 ]}`), &m); err != nil {
		t.Fatal(err)
	}
	calls := m.turn("test").ToolCalls
	for i, want := range []string{"shell_exit", "shell_exit", "", "", "denied"} {
		if calls[i].ErrorType != want || (calls[i].Status == "error") != (want != "") {
			t.Errorf("call %d=%+v", i, calls[i])
		}
	}
}
