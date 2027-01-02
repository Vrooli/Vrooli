package logging

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOpenBoundedKeepsFileAtOrBelowLimit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "agent.stdout.log")
	writer, err := OpenBounded(path, 64)
	if err != nil {
		t.Fatalf("OpenBounded: %v", err)
	}
	for _, line := range []string{
		"first-line-abcdefghij\n",
		"second-line-abcdefghij\n",
		"third-line-abcdefghij\n",
		"fourth-line-abcdefghij\n",
		"fifth-line-abcdefghij\n",
	} {
		if n, err := writer.Write([]byte(line)); err != nil || n != len(line) {
			t.Fatalf("Write(%q) = %d, %v", line, n, err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() > 64 {
		t.Fatalf("bounded log size = %d, want <= 64", info.Size())
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("bounded log mode = %o, want 600", info.Mode().Perm())
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "fifth-line") {
		t.Fatalf("bounded log lost newest line: %q", data)
	}
}

func TestOpenBoundedTrimsOversizedSingleWrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agent.stdout.log")
	writer, err := OpenBounded(path, 16)
	if err != nil {
		t.Fatal(err)
	}
	payload := strings.Repeat("x", 32) + "tail"
	n, err := writer.Write([]byte(payload))
	if err != nil || n != len(payload) {
		t.Fatalf("Write = %d, %v", n, err)
	}
	_ = writer.Close()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if int64(len(data)) > 16 || !strings.HasSuffix(string(data), "tail") {
		t.Fatalf("trimmed log = %q (len %d)", data, len(data))
	}
}
