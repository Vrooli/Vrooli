package main

import (
	"os"
	"testing"

	facts "github.com/vrooli/vrooli/packages/proto/gen/go/code-facts/v1/facts"
	"google.golang.org/protobuf/encoding/protojson"
)

// BenchmarkLightScannerCollectLanguageMetricsFromFactsReport measures the
// current-source consumer transformation without scanning files, invoking
// Make, or persisting scan history. The captured Code Facts response is loaded
// and decoded before timing. Set TIDINESS_FACTS_REPORT_JSON to a report path.
// Prior constructor and process-RSS samples could not attribute this consumer
// cost; the reusable fixture harness protects that evidence gap (R2, R10).
func BenchmarkLightScannerCollectLanguageMetricsFromFactsReport(b *testing.B) {
	path := os.Getenv("TIDINESS_FACTS_REPORT_JSON")
	if path == "" {
		b.Skip("set TIDINESS_FACTS_REPORT_JSON to a Code Facts protobuf JSON response")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		b.Fatal(err)
	}
	report := &facts.CodeFactsReport{}
	if err := protojson.Unmarshal(raw, report); err != nil {
		b.Fatalf("decode Code Facts report: %v", err)
	}
	if report.GetTarget().GetRootPath() == "" {
		b.Fatal("Code Facts report is missing target root")
	}
	scanner := NewLightScanner(report.GetTarget().GetRootPath(), 0)
	inventory, err := scanner.fileMetricsFromReport(report)
	if err != nil {
		b.Fatalf("project file inventory: %v", err)
	}
	languages := languagesFromFileMetrics(inventory)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = scanner.collectLanguageMetricsFromFacts(languages, inventory, report, nil)
	}
	b.ReportMetric(float64(len(inventory)), "files/report")
}
