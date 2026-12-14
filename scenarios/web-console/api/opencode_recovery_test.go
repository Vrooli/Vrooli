package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	sessionsH "web-console/handlers/sessions"
	"web-console/internal/sessionstore"
)

func TestOpenCodeHistoryChecksNativeIdentityAcrossBatches(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	t.Setenv("XDG_DATA_HOME", dir)
	path := filepath.Join(dir, "opencode", "opencode.db")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec(`
 CREATE TABLE session_v2(id TEXT PRIMARY KEY,directory TEXT,parent_id TEXT);
 CREATE TABLE session_message(session_id TEXT);
 CREATE TABLE session(id TEXT PRIMARY KEY,directory TEXT,parent_id TEXT);
 CREATE TABLE message(session_id TEXT);
 INSERT INTO session_v2 VALUES ('ses_two','/work',NULL),('ses_child','/work','ses_two'),('ses_empty','/work',NULL);
 INSERT INTO session_message VALUES ('ses_two'),('ses_child');
 INSERT INTO session VALUES ('ses_one','/work',NULL);
 INSERT INTO message VALUES ('ses_one');`)
	if err != nil {
		t.Fatal(err)
	}
	var rows []sessionstore.Metadata
	add := func(id, native, dir, version string) {
		rows = append(rows, sessionstore.Metadata{ID: id, AgentType: sessionstore.AgentOpenCode, AgentSessionID: native, CWD: dir, ProviderVersion: version})
	}
	add("legacy", "ses_one", "/work", "")
	add("v1", "ses_one", "/work", "1.19.5")
	for i := range 1050 {
		add(fmt.Sprint(i), fmt.Sprintf("ses_missing%d", i), "/work", "")
	}
	add("v2", "ses_two", "/work", "2.3.2")
	add("wrong-dir", "ses_two", "/other", "")
	add("wrong-major", "ses_two", "/work", "1.19.5")
	add("empty", "ses_empty", "/work", "")
	add("child", "ses_child", "/work", "")
	got := openCodeHistory(ctx, rows)
	if len(got) != 3 || got["legacy"] != 1 || got["v1"] != 1 || got["v2"] != 2 {
		t.Fatalf("unexpected history matches: %v", got)
	}
	if _, err := db.Exec("INSERT INTO session_v2 VALUES ('ses_one','/work',NULL); INSERT INTO session_message VALUES ('ses_one')"); err != nil {
		t.Fatal(err)
	}
	if mixed := openCodeHistory(ctx, rows); mixed["legacy"] != 0 || mixed["v1"] != 1 {
		t.Fatal("ambiguous legacy history must not override a versioned match")
	}
}

func TestOpenCodeMissingStoreRefusesRecoveryBeforeLaunch(t *testing.T) {
	ctx := context.Background()
	srv := newRecoveryTestServer(t)
	defer srv.sessions.Shutdown()
	dir := t.TempDir()
	t.Setenv("XDG_DATA_HOME", dir)
	saveOrphan(t, srv, "old", sessionstore.AgentOpenCode, "ses_missing")
	a := sessionsH.Adapter{Store: srv.sessionStore, Manager: srv.sessions, OpenCodeHistory: openCodeHistory}
	interrupted, err := a.ListRecoverable(ctx)
	if err != nil || len(interrupted) != 1 || interrupted[0].Recoverable || interrupted[0].NotRecoverable == "" {
		t.Fatalf("interrupted: %+v %v", interrupted, err)
	}
	archive, err := a.ListArchived(ctx)
	if err != nil || len(archive) != 1 || archive[0].RestoreState != sessionsH.RestoreStateReadOnly || archive[0].RestoreStateReason != interrupted[0].NotRecoverable {
		t.Fatalf("archive: %+v %v", archive, err)
	}
	if _, err := a.Recover(ctx, sessionsH.RecoverInput{ID: "old"}); !errors.Is(err, sessionsH.ErrFailedPrecondition) {
		t.Fatalf("missing conversation: %v", err)
	}
	if len(srv.sessions.List()) != 0 {
		t.Fatal("launched an empty replacement")
	}
	if _, err := os.Stat(filepath.Join(dir, "opencode", "opencode.db")); !os.IsNotExist(err) {
		t.Fatalf("history inspection created database: %v", err)
	}
}

func TestOpenCodeRecoveryChecksUnversionedHistoryAgainstActiveCLI(t *testing.T) {
	srv := newRecoveryTestServer(t)
	defer srv.sessions.Shutdown()
	saveOrphan(t, srv, "old", sessionstore.AgentOpenCode, "ses_legacy")
	checkedActive := false
	a := sessionsH.Adapter{Store: srv.sessionStore, Manager: srv.sessions,
		OpenCodeHistory: func(_ context.Context, rows []sessionstore.Metadata) map[string]int {
			checkedActive = rows[0].ProviderVersion == "2.3.2"
			if checkedActive {
				return nil
			}
			return map[string]int{"old": 1}
		},
		PrepareOpenCode: func(_ context.Context, cmd string, major int) (sessionsH.OpenCodeLaunch, error) {
			if major != 1 {
				t.Fatalf("lost original store: %d", major)
			}
			return sessionsH.OpenCodeLaunch{Command: cmd, Version: "2.3.2"}, nil
		}}
	_, err := a.Recover(context.Background(), sessionsH.RecoverInput{ID: "old"})
	if !errors.Is(err, sessionsH.ErrFailedPrecondition) || !checkedActive || len(srv.sessions.List()) != 0 {
		t.Fatalf("unverified native recovery: %v", err)
	}
}
