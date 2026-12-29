package fullsetuphandler

import (
	"connectrpc.com/connect"
	managedv1connect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/managed/managedv1connect"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/authz"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/fullsetup"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/module"
)

func Module(service *fullsetup.Service, targetInterceptors ...connect.Interceptor) module.Module {
	interceptors := []connect.Interceptor{authz.MutationInterceptor()}
	interceptors = append(interceptors, targetInterceptors...)
	path, handler := managedv1connect.NewFullSetupServiceHandler(NewConnectHandler(service), connect.WithInterceptors(interceptors...))
	return module.Connect("fullsetup", path, handler, Endpoints)
}

var Endpoints = []module.EndpointDescriptor{
	{ID: "full_setup_get", Path: managedv1connect.FullSetupServiceGetFullSetupProcedure, Method: "POST", Summary: "Get the signed full local setup", Description: "Reports this account's signed full/default/developer installation readiness, the server-trusted release sources and profiles available here, and lightweight read-only recovery status for pending transitions and retained rollback review.", Category: "host"},
	{ID: "full_setup_review", Path: managedv1connect.FullSetupServiceReviewFullSetupProcedure, Method: "POST", Summary: "Review a signed full local setup", Description: "Returns one immutable reviewed plan for a server-trusted signed release and full profile choice with measured acquisition, footprint, dependencies, approval boundaries and blockers. Changes no account state.", Category: "host"},
	{ID: "full_setup_confirm", Path: managedv1connect.FullSetupServiceConfirmFullSetupProcedure, Method: "POST", Summary: "Confirm the reviewed full local setup", Description: "Installs only the exact reviewed signed full/default/developer release for the current account at this computer after a verified person confirms the exact review digest.", Category: "host"},
	{ID: "full_setup_verify", Path: managedv1connect.FullSetupServiceVerifyFullSetupProcedure, Method: "POST", Summary: "Verify the signed full local setup", Description: "Independently reports installed files, readiness, missing dependencies, ownership removal compatibility and approval boundaries without changing anything.", Category: "host"},
	{ID: "full_setup_review_upgrade", Path: managedv1connect.FullSetupServiceReviewFullSetupUpgradeProcedure, Method: "POST", Summary: "Review a signed full local setup upgrade", Description: "Returns one immutable plan to upgrade a ready verified current-account full setup to a newer exact clean signed release and retain its previous known-good generation. Changes nothing.", Category: "host"},
	{ID: "full_setup_confirm_upgrade", Path: managedv1connect.FullSetupServiceConfirmFullSetupUpgradeProcedure, Method: "POST", Summary: "Confirm the reviewed full local setup upgrade", Description: "Upgrades only the exact reviewed signed release for the current account at this computer after a verified person confirms the exact review digest and unchanged selection.", Category: "host"},
	{ID: "full_setup_review_rollback", Path: managedv1connect.FullSetupServiceReviewFullSetupRollbackProcedure, Method: "POST", Summary: "Review rolling back to the retained full setup", Description: "Returns one immutable plan to restore only the retained owned signed full setup generation from private disk evidence, including recovery after an interrupted upgrade. Changes nothing.", Category: "host"},
	{ID: "full_setup_confirm_rollback", Path: managedv1connect.FullSetupServiceConfirmFullSetupRollbackProcedure, Method: "POST", Summary: "Confirm the reviewed full setup rollback", Description: "Restores only the exact reviewed retained signed full setup generation for the current account at this computer after a verified person confirms the exact review digest.", Category: "host"},
}
