package codex

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestRolloutWalkSurvivesDisappearingDay(t *testing.T) {
	home := t.TempDir()
	month := filepath.Join(home, "sessions", "2026", "01")
	for _, day := range []string{"01", "02", "03"} {
		dir := filepath.Join(month, day)
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if day != "02" {
			if err := os.WriteFile(filepath.Join(dir, "rollout-test-"+day+".jsonl"), nil, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	var visited []string
	walkRollouts(t.Context(), home, func(path string) bool {
		day := filepath.Base(filepath.Dir(path))
		visited = append(visited, day)
		// WalkDir has already listed the month when retention removes day 02.
		if day == "01" {
			if err := os.Remove(filepath.Join(month, "02")); err != nil {
				t.Fatal(err)
			}
		}
		return true
	})
	if fmt.Sprint(visited) != "[01 03]" {
		t.Fatalf("expected both surviving days, visited %v", visited)
	}
}

func TestResumeLookupUsesOneRequestSnapshotAndChecksIdentity(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, "sessions")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	write := func(id, metadata string) string {
		t.Helper()
		path := filepath.Join(dir, "rollout-test-"+id+".jsonl")
		if err := os.WriteFile(path, []byte(`{"type":"session_meta","payload":`+metadata+`}`), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	lookup := NewResumeLookup(ctx, home)
	parent := write("root-a", `{"id":"root-a"}`)
	write("worker-a", `{"id":"worker-a","session_id":"root-a"}`)
	write("wrong-a", `{"id":"different-a"}`)
	for _, id := range []string{"worker-a", "root-a", "wrong-a", "a", "missing", ""} {
		want, expectedPath := ResumeRoot(home, id)
		got, path := lookup(id)
		if got != want || path != expectedPath {
			t.Fatalf("lookup %q = %q %q, direct = %q %q", id, got, path, want, expectedPath)
		}
	}
	if id, path := lookup("worker-a"); id != "root-a" || path != parent {
		t.Fatalf("child resolved to %q %q", id, path)
	}
	write("late", `{"id":"late"}`)
	if id, _ := lookup("late"); id != "" {
		t.Fatal("directory was scanned again during the same request")
	}
	if id, _ := NewResumeLookup(ctx, home)("late"); id != "late" {
		t.Fatal("next request did not see repaired history")
	}
	if err := os.Remove(parent); err != nil {
		t.Fatal(err)
	}
	if id, _ := lookup("worker-a"); id != "" {
		t.Fatal("lookup retained missing parent metadata")
	}
	cancel()
	if id, _ := lookup("root-a"); id != "" {
		t.Fatal("cancelled lookup returned a result")
	}
	if id, _ := NewResumeLookup(ctx, home)("late"); id != "" {
		t.Fatal("cancelled request started lookup")
	}
}

func BenchmarkSharedCodexLookup(b *testing.B) {
	home := b.TempDir()
	dir := filepath.Join(home, "sessions")
	if err := os.MkdirAll(dir, 0700); err != nil {
		b.Fatal(err)
	}
	var ids []string
	for i := 0; i < 1000; i++ {
		id := fmt.Sprintf("thread-%04d", i)
		name := filepath.Join(dir, "rollout-test-"+id+".jsonl")
		if err := os.WriteFile(name, []byte(`{"type":"session_meta","payload":{"id":"`+id+`"}}`), 0600); err != nil {
			b.Fatal(err)
		}
		if i%10 == 0 {
			ids = append(ids, id)
		}
	}
	for _, mode := range []string{"individual", "request"} {
		b.Run(mode, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				lookup := func(id string) (string, string) { return ResumeRoot(home, id) }
				if mode == "request" {
					lookup = NewResumeLookup(context.Background(), home)
				}
				for _, id := range ids {
					if got, _ := lookup(id); got != id {
						b.Fatalf("got %q for %q", got, id)
					}
				}
			}
		})
	}
}
