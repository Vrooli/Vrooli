package agenttranscript

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestOpenCodeSnapshotChanges(t *testing.T) {
	prefix := bytes.Repeat([]byte("a"), 150000)
	for _, tc := range []struct {
		name      string
		old, next []byte
	}{
		{"unchanged", prefix, prefix}, {"append", prefix, append(bytes.Clone(prefix), 42)}, {"rewrite", prefix, append(bytes.Clone(prefix[:120000]), 'x')}, {"truncate", prefix, prefix[:1000]}, {"zero", prefix, []byte{}}, {"new", nil, prefix}, {"empty", nil, []byte{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			p := filepath.Join(dir, "session")
			if tc.old != nil {
				if err := os.WriteFile(p, tc.old, 0600); err != nil {
					t.Fatal(err)
				}
			}
			w, err := NewOpenCodeSnapshot(p, ".stage-*.tmp")
			if err != nil {
				t.Fatal(err)
			}
			defer w.Close()
			for _, chunk := range [][]byte{tc.next[:len(tc.next)/2], tc.next[len(tc.next)/2:]} {
				n, err := w.Write(chunk)
				if err != nil || n != len(chunk) {
					t.Fatal(n, err)
				}
			}
			staged, size, err := w.Finish()
			if err != nil || size != int64(len(tc.next)) {
				t.Fatal(size, err)
			}
			if tc.name == "unchanged" {
				if staged != "" || w.stage != nil {
					t.Fatal("identical projection wrote a staged file")
				}
			} else if data, err := os.ReadFile(staged); err != nil || !bytes.Equal(data, tc.next) {
				t.Fatal("bad projection", err)
			}
			w.Close()
			if m, _ := filepath.Glob(filepath.Join(dir, ".stage-*")); len(m) != 0 {
				t.Fatal("leaked stage")
			}
			if tc.old != nil {
				if b, err := os.ReadFile(p); err != nil || !bytes.Equal(b, tc.old) {
					t.Fatal("changed prior projection")
				}
			}
		})
	}
}
func TestOpenCodeSnapshotCancelAndConcurrentChange(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "session")
	if err := os.WriteFile(path, []byte("first"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, cancel := range []bool{true, false} {
		w, err := NewOpenCodeSnapshot(path, ".stage-*.tmp")
		if err != nil {
			t.Fatal(err)
		}
		if _, err = w.Write([]byte("replacement")); err != nil {
			t.Fatal(err)
		}
		if !cancel {
			if err := os.WriteFile(path, []byte("another owner"), 0600); err != nil {
				t.Fatal(err)
			}
			if _, _, err := w.Finish(); err == nil {
				t.Fatal("accepted changed source")
			}
		}
		w.Close()
		if files, err := os.ReadDir(root); err != nil || len(files) != 1 {
			t.Fatal("partial file survived")
		}
	}
}
