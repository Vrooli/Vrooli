package depgraph

import (
	"strconv"
	"testing"
)

func BenchmarkTopologicalSortLinear(b *testing.B) {
	for _, size := range []int{250, 1000} {
		b.Run(strconv.Itoa(size), func(b *testing.B) {
			g := New()
			for i := 0; i < size; i++ {
				var deps []string
				if i > 0 {
					deps = []string{strconv.Itoa(i - 1)}
				}
				g.AddNode(strconv.Itoa(i), deps)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := g.TopologicalSort(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
