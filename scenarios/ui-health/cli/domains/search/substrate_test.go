package search

import (
	"testing"

	searchv1 "github.com/vrooli/vrooli/packages/proto/gen/go/ui-health/v1/search"
)

func TestSubstrateResponseContractCarriesScopeAndDegradation(t *testing.T) {
	response := &searchv1.SearchUISubstrateResponse{
		Scope:        "one scenario ui/src; static source relationships only",
		Degradations: []*searchv1.UISubstrateDegradation{{Code: "source_scan_bounded", Message: "result set may be incomplete"}},
	}
	if response.GetScope() == "" || len(response.GetDegradations()) != 1 || response.GetDegradations()[0].GetCode() != "source_scan_bounded" {
		t.Fatalf("scope/degradation contract lost: %+v", response)
	}
}
