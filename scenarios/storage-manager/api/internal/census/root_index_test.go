package census

import (
	"fmt"
	"path/filepath"
	"testing"
)

func TestRootIndexMatchesOrderedWalk(t *testing.T) {
	base := t.TempDir()
	for _, roots := range [][]string{nil, {base + "/work", base + "/work/sub"}, {base + "/work/./sub", base + "/work", base + "/work/sub"}, {"/"}, {"relative", "other"}, {base + "/work/"}} {
		idx := indexRoots(roots)
		for _, p := range []string{base, base + "/work", base + "/work/sub/f", base + "/working/f", base + "/work/../other", base + "/work/./sub", "/", "relative/file", "unrelated"} {
			want, found := "", false
			for _, r := range roots {
				if isWithin(p, r) {
					want, found = r, true
					break
				}
			}
			got, ok := idx.first(p)
			if got != want || ok != found || ok != excluded(p, roots) {
				t.Fatalf("%q under %q got %q %t want %q %t", p, roots, got, ok, want, found)
			}
		}
	}
}
func BenchmarkCensusUnclaimed(b *testing.B) {
	roots := make([]string, 2000)
	for i := range roots {
		roots[i] = filepath.Join("/home/example/.local/share/owners", fmt.Sprint(i))
	}
	idx := indexRoots(roots)
	p := "/home/example/.local/share/undeclared/child/file"
	b.Run("walk", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			if underAny(p, roots) {
				b.Fatal("unexpected owner")
			}
		}
	})
	b.Run("index", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			if _, found := idx.first(p); found {
				b.Fatal("unexpected owner")
			}
		}
	})
}
func TestCleanParentMatchesDir(t *testing.T) {
	for _, sample := range []string{"/", "/a", "/a/b/c", "/a/a..b/é", "a/b", "."} {
		p := filepath.Clean(sample)
		if got := cleanParent(p); got != filepath.Dir(p) {
			t.Fatalf("parent of %s: %s", p, got)
		}
	}
}
