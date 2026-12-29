package rebaselineprogress

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestProgressReaderRejectsOversizedOrRedirectedRecords(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "progress.json")
	if p, err := Read(path); err != nil || p != nil {
		t.Fatalf("absent progress: %+v %v", p, err)
	}
	p := Progress{Version: Version, Candidate: strings.Repeat("a", 64), Watchdog: strings.Repeat("b", 64), SourceRoot: "/" + strings.Repeat("a&", 1800)}
	if err := Write(path, p); err != nil {
		t.Fatal(err)
	}
	bad := p
	bad.SourceRoot = strings.Repeat("&", maxRecordBytes)
	if err := Write(path, bad); err == nil {
		t.Fatal("accepted oversized write")
	}
	bad = p
	bad.Candidate = "invalid"
	if err := Write(path, bad); err == nil {
		t.Fatal("accepted invalid identity")
	}
	if got, err := Read(path); err != nil || got == nil || *got != p {
		t.Fatalf("read: %+v %v", got, err)
	}
	if runtime.GOOS != "windows" {
		link := filepath.Join(dir, "link")
		if err := os.Symlink(path, link); err != nil {
			t.Fatal(err)
		}
		if _, err := Read(link); err == nil {
			t.Fatal("accepted symlink")
		}
	}
	if _, err := Read(dir); err == nil {
		t.Fatal("accepted directory")
	}
	payload, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(payload, []byte(strings.Repeat(" ", maxRecordBytes))...), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Read(path); err == nil {
		t.Fatal("accepted oversized valid JSON")
	}
}
