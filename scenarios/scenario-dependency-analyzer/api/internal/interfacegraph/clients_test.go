package interfacegraph

import (
	"testing"

	factsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/code-facts/v1/facts"
)

func TestImportFactsFromProtoPreservesDocsEvidenceIdentityAndSource(t *testing.T) {
	response := importFactsResponseFromProto(&factsv1.DescribeFleetImportsResponse{
		Results: []*factsv1.CodeFactsResult{{
			Scenario: "nutrition-planner",
			Report: &factsv1.CodeFactsReport{Facts: []*factsv1.GenericFact{{
				Subject: "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions",
				Family:  factsv1.FactFamily_FACT_FAMILY_IMPORTS,
				Attributes: map[string]string{
					"import_path": "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions",
					"path":        "internal/delivery-reliability-research/sources/snapshot/bytes/packages/proto/gen/go/browser-automation-studio/v1/execution/execution.pb.go",
					"package_id":  "package:github.com/vrooli/vrooli/scenarios/nutrition-planner/docs-evidence/internal/delivery-reliability-research/snapshot/bytes/packages/proto/gen/go/browser-automation-studio/v1/execution",
					"language":    "go",
					"analyzer":    "go-code-graph",
				},
			}}},
		}},
	})
	if len(response.Results) != 1 || len(response.Results[0].Facts) != 1 {
		t.Fatalf("response facts = %#v, want one retained Code Facts import", response.Results)
	}
	fact := response.Results[0].Facts[0]
	if fact.PackageID == "" || fact.Path == "" || fact.ImportPath == "" {
		t.Fatalf("converted fact lost source identity: %#v", fact)
	}
	if !isDocsEvidencePackage(fact.PackageID) {
		t.Fatalf("package id %q was not identified as docs evidence", fact.PackageID)
	}
}
