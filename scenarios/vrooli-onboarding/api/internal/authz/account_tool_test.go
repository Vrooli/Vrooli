package authz

import (
	"testing"

	hostconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/host/hostv1connect"
)

func TestAccountToolProceduresRequireAPerson(t *testing.T) {
	for _, procedure := range []string{
		hostconnect.HostServicePlanAccountToolProcedure,
		hostconnect.HostServiceApplyAccountToolProcedure,
	} {
		effect, known := ClassifyProcedure(procedure)
		if !known || effect != OperationEffectMutation {
			t.Errorf("%s effect = %v, known %v; want mutation", procedure, effect, known)
		}
	}
}
