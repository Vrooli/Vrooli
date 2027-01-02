package opencodeversion

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// ses_de7c2ce8bffe14y7sm41YMzdDt is a real OpenCode 2.3.2 session created at
// 2026-11-26T14:23:13.268Z with counter 1. Minting at that instant must yield
// the same 12-digit time prefix, or minted ids would not sort like native ones.
func TestNewSessionIDMatchesNativeFormat(t *testing.T) {
	created := time.UnixMilli(1795702993268)
	if got := created.UTC().Format(time.RFC3339); got != "2026-11-26T14:23:13Z" {
		t.Fatalf("fixture instant drifted: %s", got)
	}
	id, err := NewSessionID(created, bytes.NewReader(bytes.Repeat([]byte{7}, 4096)))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(id, "ses_de7c2ce8bffe") || len(id) != len("ses_de7c2ce8bffe14y7sm41YMzdDt") {
		t.Fatalf("minted id %q does not match native shape ses_de7c2ce8bffe + 14 chars", id)
	}
	if !ValidSessionID(id) {
		t.Fatalf("minted id %q rejected by ValidSessionID", id)
	}
	later, err := NewSessionID(created.Add(time.Second), nil)
	if err != nil {
		t.Fatal(err)
	}
	if later >= id {
		t.Fatalf("newer id %q must sort before older id %q", later, id)
	}
}

func TestPaneBindingRoundTripAndReplacement(t *testing.T) {
	root := t.TempDir()
	if _, ok, err := ReadPaneBinding(root, "pane-1"); err != nil || ok {
		t.Fatalf("missing binding = ok %v err %v, want absent without error", ok, err)
	}
	first := PaneBinding{NativeSessionID: "ses_de7c2ce8bffe14y7sm41YMzdDt", ProviderMajor: 2, BoundAt: time.Unix(10, 0).UTC(), Source: PaneBindingSourceLauncher}
	if err := WritePaneBinding(root, "pane-1", first); err != nil {
		t.Fatal(err)
	}
	second := first
	second.NativeSessionID = "ses_de923f184ffeSAYXCef1v3XZ3E"
	if err := WritePaneBinding(root, "pane-1", second); err != nil {
		t.Fatal(err)
	}
	got, ok, err := ReadPaneBinding(root, "pane-1")
	if err != nil || !ok || got != second {
		t.Fatalf("read = %+v ok %v err %v, want %+v", got, ok, err, second)
	}
	entries, _ := os.ReadDir(filepath.Join(root, "opencode", "pane-1"))
	if len(entries) != 1 {
		t.Fatalf("atomic write left temp files: %v", entries)
	}
}

func TestPaneBindingRejectsUnsafeInput(t *testing.T) {
	root := t.TempDir()
	valid := PaneBinding{NativeSessionID: "ses_de7c2ce8bffe14y7sm41YMzdDt", ProviderMajor: 2}
	for _, pane := range []string{"", ".", "..", "a/b", "../escape"} {
		if err := WritePaneBinding(root, pane, valid); err == nil {
			t.Fatalf("pane id %q accepted", pane)
		}
	}
	for _, id := range []string{"", "ses_", "msg_de7c2ce8bffe14y7", "ses_de7c/../../x", "ses_short"} {
		if err := WritePaneBinding(root, "pane", PaneBinding{NativeSessionID: id}); err == nil {
			t.Fatalf("native id %q accepted", id)
		}
	}
	path, _ := PaneBindingPath(root, "pane")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"native_session_id":"../../etc"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := ReadPaneBinding(root, "pane"); err == nil || ok {
		t.Fatalf("corrupt binding read as ok=%v err=%v", ok, err)
	}
}

func TestSessionPreselectIsAnOpenCode2Capability(t *testing.T) {
	if FromMajor(1).SessionPreselect {
		t.Fatal("OpenCode 1 cannot create a session from --session")
	}
	if !FromMajor(2).SessionPreselect {
		t.Fatal("OpenCode 2 creates a missing --session id on the first prompt")
	}
}
