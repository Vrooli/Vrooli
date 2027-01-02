package authz

import (
	"testing"

	setupv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/setup"
	setupconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/setup/setupv1connect"
)

func TestLeavingPlanIsReadAndConfirmationNeedsAPerson(t *testing.T) {
	if effect, known := ClassifyProcedure(setupconnect.SetupServicePlanLeavingProcedure); !known || effect != OperationEffectRead {
		t.Fatalf("PlanLeaving effect = %v, known %v", effect, known)
	}
	effect, known := ClassifyProcedure(setupconnect.SetupServiceConfirmLeavingProcedure)
	if !known || effect != OperationEffectConfirm {
		t.Fatalf("ConfirmLeaving effect = %v, known %v", effect, known)
	}
	if !takesAPerson(effect, &setupv1.ConfirmLeavingRequest{ConfirmName: "studio-pc"}) {
		t.Fatal("ConfirmLeaving with a name did not require a person")
	}
	execute, known := ClassifyProcedure(setupconnect.SetupServiceExecuteLeavingProcedure)
	if !known || execute != OperationEffectMutation || !takesAPerson(execute, &setupv1.ExecuteLeavingRequest{ApproveIrreversible: true}) {
		t.Fatalf("ExecuteLeaving effect = %v, known %v", execute, known)
	}
	verify, known := ClassifyProcedure(setupconnect.SetupServiceVerifyLeavingProcedure)
	if !known || verify != OperationEffectRead || takesAPerson(verify, &setupv1.VerifyLeavingRequest{}) {
		t.Fatalf("VerifyLeaving effect = %v, known %v", verify, known)
	}
}
