package authz

import (
	"testing"

	gitsourcev1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/gitsource"
	gitsourceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/gitsource/gitsourcev1connect"
	libraryconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library/libraryv1connect"
	managedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/managed"
	managedconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/managed/managedv1connect"
)

// Managed reviews are reads, managed confirmations take a person, and package
// and Git sources ask for a person whenever they read private input or build.
func TestManagedAndSourceProceduresHaveExplicitEffects(t *testing.T) {
	for procedure, want := range map[string]OperationEffect{
		managedconnect.ManagedServiceGetManagedRuntimeProcedure:      OperationEffectRead,
		managedconnect.ManagedServiceReviewManagedRuntimeProcedure:   OperationEffectRead,
		managedconnect.ManagedServiceConfirmManagedRuntimeProcedure:  OperationEffectMutation,
		managedconnect.ManagedServiceReviewManagedRollbackProcedure:  OperationEffectRead,
		managedconnect.ManagedServiceConfirmManagedRollbackProcedure: OperationEffectMutation,
		managedconnect.ManagedServiceGetCompanionChoiceProcedure:      OperationEffectRead,
		managedconnect.ManagedServiceReviewCompanionChoiceProcedure:   OperationEffectRead,
		managedconnect.ManagedServiceConfirmCompanionChoiceProcedure:  OperationEffectMutation,
		libraryconnect.LibraryServiceInspectPackageSourceProcedure:   OperationEffectMutation,
		libraryconnect.LibraryServiceGetPackageProvenanceProcedure:   OperationEffectRead,
		gitsourceconnect.GitSourceServiceInspectGitSourceProcedure:   OperationEffectMutation,
		gitsourceconnect.GitSourceServiceExecuteGitSourceProcedure:   OperationEffectMutation,
		gitsourceconnect.GitSourceServiceBindGitSourceProcedure:      OperationEffectMutation,
		gitsourceconnect.GitSourceServicePlanGitSourceProcedure:      OperationEffectMutation,
	} {
		effect, known := ClassifyProcedure(procedure)
		if !known || effect != want {
			t.Errorf("%s effect = %v, known %v; want %v", procedure, effect, known, want)
		}
	}
	for _, request := range []any{
		&managedv1.ConfirmManagedRuntimeRequest{Version: "v1.2.3"},
		&managedv1.ConfirmManagedRollbackRequest{},
		&managedv1.ConfirmCompanionChoiceRequest{},
		&gitsourcev1.InspectGitSourceRequest{},
		&gitsourcev1.ExecuteGitSourceRequest{},
		&gitsourcev1.BindGitSourceRequest{},
		&gitsourcev1.PlanGitSourceRequest{},
	} {
		if effect, _ := ClassifyProcedure(procedureFor(request)); !takesAPerson(effect, request) {
			t.Errorf("%T did not require a person", request)
		}
	}
}

func procedureFor(request any) string {
	switch request.(type) {
	case *managedv1.ConfirmManagedRuntimeRequest:
		return managedconnect.ManagedServiceConfirmManagedRuntimeProcedure
	case *managedv1.ConfirmManagedRollbackRequest:
		return managedconnect.ManagedServiceConfirmManagedRollbackProcedure
	case *managedv1.ConfirmCompanionChoiceRequest:
		return managedconnect.ManagedServiceConfirmCompanionChoiceProcedure
	case *gitsourcev1.InspectGitSourceRequest:
		return gitsourceconnect.GitSourceServiceInspectGitSourceProcedure
	case *gitsourcev1.ExecuteGitSourceRequest:
		return gitsourceconnect.GitSourceServiceExecuteGitSourceProcedure
	case *gitsourcev1.BindGitSourceRequest:
		return gitsourceconnect.GitSourceServiceBindGitSourceProcedure
	case *gitsourcev1.PlanGitSourceRequest:
		return gitsourceconnect.GitSourceServicePlanGitSourceProcedure
	default:
		return ""
	}
}
