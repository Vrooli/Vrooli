package retainedruntime

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// Include both scans and the final verification. Every iteration installs a
// new release in a disposable store, never an already retained release.
func BenchmarkCaptureTree(b *testing.B) {
	for _, size := range []int{48, 5769} {
		b.Run(fmt.Sprint(size), func(b *testing.B) {
			root := b.TempDir()
			b.Setenv("HOME", root)
			src := filepath.Join(root, "source")
			write := func(path string, data []byte) {
				dest := filepath.Join(src, path)
				if err := os.MkdirAll(filepath.Dir(dest), 0700); err != nil {
					b.Fatal(err)
				}
				if err := os.WriteFile(dest, data, 0600); err != nil {
					b.Fatal(err)
				}
			}
			write(".vrooli/runtime-release.json", []byte(`{"version":1,"state_contract":"fixture-v1","paths":["runtime"]}`))
			data := make([]byte, 4096)
			for i := range size {
				write(fmt.Sprintf("runtime/vendor/pkg-%04d/dist/assets/%04d.js", i/24, i), data)
			}
			s := NewStore(filepath.Join(root, "releases"))
			spec := CaptureSpec{Scenario: "sample", Variant: "bench", SourceDir: src, BuildIdentity: "test", ServiceManifest: []byte("{}")}
			b.ReportAllocs()
			b.SetBytes(int64(size * len(data)))
			for b.Loop() {
				r, err := s.Capture(b.Context(), spec)
				if err != nil {
					b.Fatal(err)
				}
				b.StopTimer()
				if err := os.RemoveAll(filepath.Dir(r.RuntimeDir)); err != nil {
					b.Fatal(err)
				}
				b.StartTimer()
			}
		})
	}
}
