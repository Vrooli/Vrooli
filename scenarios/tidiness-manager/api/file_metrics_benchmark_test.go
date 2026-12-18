package main

import (
	"fmt"
	"testing"

	facts "github.com/vrooli/vrooli/packages/proto/gen/go/code-facts/v1/facts"
)

func BenchmarkFileMetricsFromFacts(b *testing.B) {
	const fileCount = 10000
	factsIn := make([]*facts.GenericFact, fileCount)
	for i := range factsIn {
		factsIn[i] = &facts.GenericFact{
			Family: facts.FactFamily_FACT_FAMILY_FILE_METRICS,
			Attributes: map[string]string{
				"file_path": fmt.Sprintf("src/file-%05d.go", i), "line_count": "42",
				"file_extension": ".go", "language": "go", "lexical_metrics_version": "1",
				"code_lines": "30", "comment_lines": "12", "todo_count": "1", "fixme_count": "2",
				"hack_count": "3", "as_any_count": "0", "as_type_assertion_count": "0",
				"ts_ignore_count": "0", "non_null_assertion_count": "0", "fallback_import_count": "4",
				"fallback_function_count": "5", "test_classification_version": "1",
				"is_test_file": "false", "has_test_file": "true",
			},
		}
	}
	scanner := &LightScanner{scenarioPath: "."}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := scanner.fileMetricsFromFacts(factsIn, nil); err != nil {
			b.Fatal(err)
		}
	}
}
