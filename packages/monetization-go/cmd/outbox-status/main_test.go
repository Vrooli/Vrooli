package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAggregateOutboxSnapshotUsesOnlyStatusColumns(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test db?#.sqlite")
	db, err := sql.Open("sqlite", (&url.URL{Scheme: "file", Path: path}).String())
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`CREATE TABLE monetization_usage_outbox(status TEXT,attempts INTEGER,delivered_at TIMESTAMP,next_attempt_at TIMESTAMP,updated_at TIMESTAMP);
 INSERT INTO monetization_usage_outbox VALUES ('pending',777410,NULL,'2026-12-17 04:24:00-05:00','2026-12-17 09:19:00'),('delivered',1,'2026-12-17 10:00:00',NULL,NULL),('private-value',100,NULL,NULL,NULL),('pending',2,NULL,'invalid',NULL)`)
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	result, err := inspect(t.Context(), path)
	if err != nil || result != (report{Total: 4, Delivered: 1, Pending: 2, Other: 1, UnacknowledgedAttempts: 777412, MinAttempts: 2, MaxAttempts: 777410, UnparsedClock: 1, ClockMismatch: 1}) {
		t.Fatalf("status: %+v %v", result, err)
	}
	encoded, _ := json.Marshal(result)
	if strings.Contains(string(encoded), "private-value") {
		t.Fatal("unknown status contents leaked")
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("snapshot changed")
	}
	files, _ := os.ReadDir(filepath.Dir(path))
	if len(files) != 1 {
		t.Fatal("status check created a sidecar")
	}
	if err = os.WriteFile(path+"-wal", []byte("synthetic"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := inspect(t.Context(), path); err == nil {
		t.Fatal("accepted unconsolidated snapshot")
	}
}
