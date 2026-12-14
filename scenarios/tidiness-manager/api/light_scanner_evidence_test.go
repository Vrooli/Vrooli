package main

import (
	"testing"

	facts "github.com/vrooli/vrooli/packages/proto/gen/go/code-facts/v1/facts"
)

func TestCodeFactsEvidencePreservesCurrentAndDegradedIdentity(t *testing.T) {
	report := &facts.CodeFactsReport{Cache: &facts.CacheMetadata{
		SourceHash: "source", ConfigHash: "config", GraphHash: "graph", ProviderVersion: "provider-v1", State: "hit", Hit: true,
	}}
	current := codeFactsEvidence(report)
	if current.Status != "current" || current.SourceHash != "source" || current.ConfigHash != "config" || len(current.GraphHashes) != 1 || current.GraphHashes[0] != "graph" || current.ProviderVersion != "provider-v1" || !current.CacheHit || len(current.FactFamilies) != 2 {
		t.Fatalf("current provider evidence was not preserved: %+v", current)
	}

	report.Warnings = []*facts.Warning{{Code: "unsupported_input", Message: "one source is unsupported", Status: facts.EvidenceStatus_EVIDENCE_STATUS_UNSUPPORTED}}
	degraded := codeFactsEvidence(report)
	if degraded.Status != "degraded" || len(degraded.Warnings) != 1 || degraded.Warnings[0].Status != facts.EvidenceStatus_EVIDENCE_STATUS_UNSUPPORTED.String() {
		t.Fatalf("provider warning was hidden or treated as current: %+v", degraded)
	}
}

func TestCodeFactsEvidenceWithoutIdentityIsUnknown(t *testing.T) {
	if got := codeFactsEvidence(&facts.CodeFactsReport{}); got.Status != "unknown" || got.SourceHash != "" {
		t.Fatalf("missing provider identity = %+v, want unknown", got)
	}
}
