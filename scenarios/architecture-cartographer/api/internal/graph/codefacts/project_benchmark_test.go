package codefacts

import (
	"os"
	"testing"

	"architecture-cartographer/internal/graph"
	factsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/code-facts/v1/facts"
	"google.golang.org/protobuf/encoding/protojson"
)

// BenchmarkProjectCodeFactsReport measures the current-source graph projection
// without fetching or persisting snapshots. The captured response is loaded
// and decoded before timing. Set ARCHITECTURE_FACTS_REPORT_JSON to its path.
// Prior constructor and process-RSS samples could not attribute this consumer
// cost; the reusable fixture harness protects that evidence gap (R2, R10).
func BenchmarkProjectCodeFactsReport(b *testing.B) {
	path := os.Getenv("ARCHITECTURE_FACTS_REPORT_JSON")
	if path == "" {
		b.Skip("set ARCHITECTURE_FACTS_REPORT_JSON to a Code Facts protobuf JSON response")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		b.Fatal(err)
	}
	report := &factsv1.CodeFactsReport{}
	if err := protojson.Unmarshal(raw, report); err != nil {
		b.Fatalf("decode Code Facts report: %v", err)
	}
	if report.GetTarget().GetRootPath() == "" {
		b.Fatal("Code Facts report is missing target root")
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := project(report, graph.LanguageGo); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportMetric(float64(len(report.GetGraphs())), "parse-units/report")
}
