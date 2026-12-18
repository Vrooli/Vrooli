package main

import (
	"testing"

	facts "github.com/vrooli/vrooli/packages/proto/gen/go/code-facts/v1/facts"
)

// A stale catalog generation still yields metrics computed from each file's
// current bytes, so it must not fail the whole scan; a genuinely unavailable
// measurement must.
func TestFileMetricsFromFactsTreatsStaleCatalogAsAdvisory(t *testing.T) {
	scanner := &LightScanner{}
	stale := []*facts.Warning{{Code: "file_metrics_stale_catalog", Message: "changed after the active generation"}}
	if _, err := scanner.fileMetricsFromFacts(nil, stale); err != nil {
		t.Fatalf("stale catalog warning should be advisory, got %v", err)
	}
	unavailable := []*facts.Warning{{Code: "file_metrics_unavailable", Message: "unsupported binary source"}}
	if _, err := scanner.fileMetricsFromFacts(nil, unavailable); err == nil {
		t.Fatal("an unavailable file measurement must still fail the scan")
	}
}
