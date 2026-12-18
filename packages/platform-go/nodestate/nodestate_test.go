package nodestate

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestWriterRecordsConnectedAndDisconnectedTransitions(t *testing.T) {
	dir := t.TempDir()
	now := time.Unix(1_700_000_000, 0).UTC()
	writer := NewWriter(dir, "node-1", "http://cp.test").WithClock(func() time.Time { return now })

	if err := writer.Set(StateStarting, ""); err != nil {
		t.Fatalf("Set starting: %v", err)
	}
	status, err := Read(dir)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if status.Version != StatusVersion || status.State != StateStarting || status.NodeID != "node-1" {
		t.Fatalf("starting status = %+v", status)
	}

	now = now.Add(15 * time.Second)
	if err := writer.Connected(); err != nil {
		t.Fatalf("Connected: %v", err)
	}
	status, err = Read(dir)
	if err != nil {
		t.Fatalf("Read connected: %v", err)
	}
	if status.State != StateConnected || status.UpdatedUnix != now.Unix() || status.LastConnectedAt == "" {
		t.Fatalf("connected status = %+v", status)
	}
	if info, err := os.Stat(FilePath(dir)); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("status permissions = %v, err=%v", info, err)
	}

	now = now.Add(5 * time.Second)
	if err := writer.Disconnected("dial failed"); err != nil {
		t.Fatalf("Disconnected: %v", err)
	}
	status, err = Read(dir)
	if err != nil {
		t.Fatalf("Read disconnected: %v", err)
	}
	if status.State != StateDisconnected || status.Detail != "dial failed" || status.LastConnectedAt == "" {
		t.Fatalf("disconnected status = %+v", status)
	}
}

func TestWriteBoundsDetailAndNeverWritesTempFilesAsStatus(t *testing.T) {
	dir := t.TempDir()
	status := Status{State: StateDisconnected, Detail: "token=secretish\n" + strings.Repeat("x", 400)}
	if err := Write(dir, status, time.Unix(1_700_000_000, 0)); err != nil {
		t.Fatalf("Write: %v", err)
	}
	got, err := Read(dir)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if strings.Contains(got.Detail, "\n") || len(got.Detail) > maxDetailLength {
		t.Fatalf("detail was not normalized/bounded: %q", got.Detail)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != FileName {
		t.Fatalf("state dir entries = %v, want only %s", entries, FileName)
	}
}
