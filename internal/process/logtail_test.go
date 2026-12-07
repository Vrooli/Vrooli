package process

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadLogTailPreservesRawLineBytes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "scenario.log")
	if err := os.WriteFile(path, []byte("one\r\ntwo\r\nthree"), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name  string
		lines int
		want  string
	}{
		{name: "tail", lines: 2, want: "two\r\nthree\n"},
		{name: "all existing lines", lines: 4, want: "one\r\ntwo\r\nthree"},
		{name: "all bytes", lines: 0, want: "one\r\ntwo\r\nthree"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ReadLogTail(path, tc.lines, 0)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tc.want {
				t.Fatalf("tail = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestReadLogTailUsesBoundedSuffixForLargeFiles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "large.log")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	const maxBytes = 1 << 20
	const fileSize = int64(1 << 30)
	if err := file.Truncate(fileSize); err != nil {
		t.Fatal(err)
	}
	if _, err := file.WriteAt([]byte("\nlast line\n"), fileSize-int64(len("\nlast line\n"))); err != nil {
		t.Fatal(err)
	}

	got, err := ReadLogTail(path, 1, maxBytes)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "last line\n" {
		t.Fatalf("tail = %q, want last line", got)
	}
}

func TestReadLogTailRejectsIncompleteBoundedLine(t *testing.T) {
	path := filepath.Join(t.TempDir(), "oversized.log")
	if err := os.WriteFile(path, []byte(strings.Repeat("x", (1<<20)+2)), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadLogTail(path, 1, 1<<20); err != ErrLogTailTooLarge {
		t.Fatalf("ReadLogTail error = %v, want %v", err, ErrLogTailTooLarge)
	}
}
