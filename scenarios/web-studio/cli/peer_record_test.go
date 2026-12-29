package main

import (
	"path/filepath"
	"testing"
)

func TestPeerRecordStaysInTheRuntimeHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	got, err := peerRecordPath()
	if want := filepath.Join(home, ".vrooli", "peers", "web-studio.json"); err != nil || got != want {
		t.Fatalf("peer record = %q (%v), want %q", got, err, want)
	}
}
