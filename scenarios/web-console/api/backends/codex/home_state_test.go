package codex

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadRolloutRootUsesSharedSessionMeta(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rollout.jsonl")
	if err := os.WriteFile(path, []byte("{\"type\":\"session_meta\",\"payload\":{\"id\":\"thread-1\",\"session_id\":\"root-1\",\"cwd\":\"/workspace\",\"thread_source\":\"subagent\"}}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	root, ok := ReadRolloutRoot(path)
	if !ok {
		t.Fatal("valid session_meta did not resolve rollout root")
	}
	if root.ThreadID != "thread-1" || root.RootID != "root-1" || root.CWD != "/workspace" || !root.SubAgent {
		t.Fatalf("rollout root=%+v", root)
	}
}

func TestReadRolloutRootRejectsMissingThreadID(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rollout.jsonl")
	if err := os.WriteFile(path, []byte("{\"type\":\"session_meta\",\"payload\":{\"session_id\":\"root-1\"}}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if root, ok := ReadRolloutRoot(path); ok || root != (RolloutRoot{}) {
		t.Fatalf("missing thread id produced root=%+v ok=%v", root, ok)
	}
}

func TestReadRolloutRootLongMetadataWithoutNewline(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rollout.jsonl")
	body := `{"type":"session_meta","payload":{"instructions":"` + strings.Repeat("x", 192<<10) + `","id":"original"}}`
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	if root, ok := ReadRolloutRoot(path); !ok || root.ThreadID != "original" {
		t.Fatalf("root=%+v ok=%v", root, ok)
	}
}

func BenchmarkReadRolloutRoot(b *testing.B) {
	for _, size := range []int{512, 32 << 10} {
		b.Run(fmt.Sprintf("%d", size), func(b *testing.B) {
			path := filepath.Join(b.TempDir(), "rollout.jsonl")
			body := `{"type":"session_meta","payload":{"id":"original","instructions":"` + strings.Repeat("x", size) + `"}}` + "\n" + strings.Repeat("x", 256<<10)
			if err := os.WriteFile(path, []byte(body), 0600); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, ok := ReadRolloutRoot(path); !ok {
					b.Fatal("missing root")
				}
			}
		})
	}
}
