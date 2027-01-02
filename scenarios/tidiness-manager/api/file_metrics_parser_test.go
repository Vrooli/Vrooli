package main

import (
	"strings"
	"testing"

	facts "github.com/vrooli/vrooli/packages/proto/gen/go/code-facts/v1/facts"
)

func TestFileMetricsFromFactsParsesCountersAndRejectsInvalidValues(t *testing.T) {
	attrs := map[string]string{
		"file_path": "src/main.go", "line_count": "42", "file_extension": ".go", "language": "go",
		"lexical_metrics_version": "1", "code_lines": "30", "comment_lines": "12",
		"todo_count": "1", "fixme_count": "2", "hack_count": "3", "as_any_count": "4",
		"as_type_assertion_count": "5", "ts_ignore_count": "6", "non_null_assertion_count": "7",
		"fallback_import_count": "8", "fallback_function_count": "9",
		"test_classification_version": "1", "is_test_file": "false", "has_test_file": "true",
	}
	factFor := func(attributes map[string]string) *facts.GenericFact {
		return &facts.GenericFact{Family: facts.FactFamily_FACT_FAMILY_FILE_METRICS, Attributes: attributes}
	}
	scanner := &LightScanner{scenarioPath: "."}

	parsed, err := scanner.fileMetricsFromFacts([]*facts.GenericFact{factFor(attrs)}, nil)
	if err != nil {
		t.Fatalf("parse file metrics: %v", err)
	}
	if len(parsed) != 1 {
		t.Fatalf("parsed %d metrics, want one", len(parsed))
	}
	metric := parsed[0]
	if metric.CodeLines != 30 || metric.CommentLines != 12 || metric.TodoCount != 1 || metric.FixmeCount != 2 || metric.HackCount != 3 || metric.AsAnyCount != 4 || metric.AsTypeAssertionCount != 5 || metric.TsIgnoreCount != 6 || metric.NonNullAssertionCount != 7 || metric.FallbackImportCount != 8 || metric.FallbackFunctionCount != 9 {
		t.Fatalf("parsed counters lost or changed: %+v", metric)
	}

	for _, tc := range []struct {
		name, key, value string
	}{
		{name: "nonnumeric", key: "todo_count", value: "many"},
		{name: "negative", key: "fallback_function_count", value: "-1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			invalid := make(map[string]string, len(attrs))
			for key, value := range attrs {
				invalid[key] = value
			}
			invalid[tc.key] = tc.value
			_, err := scanner.fileMetricsFromFacts([]*facts.GenericFact{factFor(invalid)}, nil)
			if err == nil || !strings.Contains(err.Error(), tc.key) {
				t.Fatalf("error = %v, want invalid %s", err, tc.key)
			}
		})
	}
}
