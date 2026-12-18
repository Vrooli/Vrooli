package reconcile

import (
	"github.com/vrooli/cli-core/cliapp"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/reconcile"
	"strings"
	"testing"
)

func TestQuarantineReportsReviewAndBilling(t *testing.T) {
	finding := &v1.Finding{Id: "f1", ProviderInstanceId: "server-1", Status: "quarantined"}
	var ctx cliapp.OperationContext
	result := (&handlers{}).quarantineReport(ctx, &v1.QuarantineFindingResponse{Finding: finding})
	text := strings.Join(result.Result, " ")
	if !strings.Contains(text, "billing may continue") || strings.Contains(text, "destroyed") || !strings.Contains(formatFinding(finding), "quarantined") {
		t.Fatal(text)
	}
}
