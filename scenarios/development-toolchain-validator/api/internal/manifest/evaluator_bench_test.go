package manifest_test

import (
	"fmt"
	"testing"

	manifest "development-toolchain-validator/internal/manifest"
)

func BenchmarkEvaluateManyFilesManyRules(b *testing.B) {
	m := manifest.Manifest{AllowedPaths: []string{"src/**"}}
	for i := 0; i < 24; i++ {
		m.ContentRules = append(m.ContentRules, manifest.ContentRule{
			PathGlob: "src/**/*.go", MustContain: []string{fmt.Sprintf("marker-%02d", i)},
		})
	}
	diff := make([]manifest.DiffFile, 200)
	for i := range diff {
		diff[i] = manifest.DiffFile{Path: fmt.Sprintf("src/pkg%d/file.go", i), Content: "package p\n"}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		manifest.Evaluate(m, diff)
	}
}
