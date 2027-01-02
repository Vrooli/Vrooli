package authz

import (
	"testing"

	managedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/managed"
	managedconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/managed/managedv1connect"
)

func TestFullSetupProceduresNeedAPersonOnlyForConfirmation(t *testing.T) {
	for procedure, want := range map[string]OperationEffect{
		managedconnect.FullSetupServiceGetFullSetupProcedure:             OperationEffectRead,
		managedconnect.FullSetupServiceReviewFullSetupProcedure:          OperationEffectRead,
		managedconnect.FullSetupServiceConfirmFullSetupProcedure:         OperationEffectMutation,
		managedconnect.FullSetupServiceVerifyFullSetupProcedure:          OperationEffectRead,
		managedconnect.FullSetupServiceReviewFullSetupUpgradeProcedure:   OperationEffectRead,
		managedconnect.FullSetupServiceConfirmFullSetupUpgradeProcedure:  OperationEffectMutation,
		managedconnect.FullSetupServiceReviewFullSetupRollbackProcedure:  OperationEffectRead,
		managedconnect.FullSetupServiceConfirmFullSetupRollbackProcedure: OperationEffectMutation,
	} {
		effect, known := ClassifyProcedure(procedure)
		if !known || effect != want {
			t.Errorf("%s effect = %v, known %v; want %v", procedure, effect, known, want)
		}
	}
	confirm := &managedv1.ConfirmFullSetupRequest{SourceId: "signed", Version: "v1.2.3", Profile: "development"}
	if !takesAPerson(OperationEffectMutation, confirm) {
		t.Fatal("ConfirmFullSetup did not require a person")
	}
	if takesAPerson(OperationEffectRead, &managedv1.ReviewFullSetupRequest{SourceId: "signed", Version: "v1.2.3", Profile: "development"}) {
		t.Fatal("ReviewFullSetup read required a person")
	}
	if !takesAPerson(OperationEffectMutation, &managedv1.ConfirmFullSetupRequest{SourceId: "signed", Version: "v1.2.4", Profile: "development"}) ||
		!takesAPerson(OperationEffectMutation, &managedv1.ConfirmFullSetupRollbackRequest{ReviewSha256: "digest"}) {
		t.Fatal("transition confirmation did not require a person")
	}
}
