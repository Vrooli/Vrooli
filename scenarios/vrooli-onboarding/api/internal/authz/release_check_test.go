package authz

import (
	"testing"

	managedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/managed"
	managedconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/managed/managedv1connect"
)

func TestCheckReleaseIsAnExternallyFetchingMetadataActionNeedingAPerson(t *testing.T) {
	effect, known := ClassifyProcedure(managedconnect.ReleaseServiceCheckReleaseProcedure)
	if !known || effect != OperationEffectMutation {
		t.Fatalf("CheckRelease effect = %v, known %v; want mutation", effect, known)
	}
	request := &managedv1.CheckReleaseRequest{Target: "local", SourceId: "signed", Profile: "minimal"}
	if !takesAPerson(effect, request) {
		t.Fatal("CheckRelease did not require a person")
	}
	for _, procedure := range []string{
		managedconnect.ManagedServiceGetManagedRuntimeProcedure,
		managedconnect.FullSetupServiceGetFullSetupProcedure,
	} {
		ordinary, known := ClassifyProcedure(procedure)
		if !known || ordinary != OperationEffectRead {
			t.Fatalf("%s ordinary status = %v, known %v; want read", procedure, ordinary, known)
		}
	}
}
