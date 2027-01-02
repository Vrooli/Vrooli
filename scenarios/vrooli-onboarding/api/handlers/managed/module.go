package managedhandler

import (
	"connectrpc.com/connect"
	managedv1connect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/managed/managedv1connect"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/authz"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/managed"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/module"
)

func Module(service *managed.Service, targetInterceptors ...connect.Interceptor) module.Module {
	interceptors := []connect.Interceptor{authz.MutationInterceptor()}
	interceptors = append(interceptors, targetInterceptors...)
	path, handler := managedv1connect.NewManagedServiceHandler(NewConnectHandler(service), connect.WithInterceptors(interceptors...))
	return module.Connect("managed", path, handler, Endpoints)
}

var Endpoints = []module.EndpointDescriptor{
	{ID: "managed_get", Path: managedv1connect.ManagedServiceGetManagedRuntimeProcedure, Method: "POST", Summary: "Get the managed Windows connection", Description: "Reports the current account's optional managed connection, retained release and available choices.", Category: "host"},
	{ID: "managed_review", Path: managedv1connect.ManagedServiceReviewManagedRuntimeProcedure, Method: "POST", Summary: "Review a fixed signed release", Description: "Returns the immutable version, identity and measured costs without changing the installation.", Category: "host"},
	{ID: "managed_confirm", Path: managedv1connect.ManagedServiceConfirmManagedRuntimeProcedure, Method: "POST", Summary: "Confirm the reviewed release", Description: "Installs, updates or repairs only the exact reviewed fixed release for the current account.", Category: "host"},
	{ID: "managed_review_rollback", Path: managedv1connect.ManagedServiceReviewManagedRollbackProcedure, Method: "POST", Summary: "Review going back to the kept release", Description: "Returns the current release and the verified release kept before it without changing state.", Category: "host"},
	{ID: "managed_confirm_rollback", Path: managedv1connect.ManagedServiceConfirmManagedRollbackProcedure, Method: "POST", Summary: "Go back to the reviewed release", Description: "Selects only the reviewed, retained and verified release for the current account.", Category: "host"},
	{ID: "managed_review_removal", Path: managedv1connect.ManagedServiceReviewManagedRemovalProcedure, Method: "POST", Summary: "Review removing the managed connection", Description: "Verifies the current account's managed runtime, retained predecessor and in-use guards. Returns only exact removable runtime paths and retained app data without changing anything.", Category: "host"},
	{ID: "managed_confirm_removal", Path: managedv1connect.ManagedServiceConfirmManagedRemovalProcedure, Method: "POST", Summary: "Confirm removing the managed connection", Description: "After separate explicit irreversible approval, removes only the reviewed managed runtime generations and receipt, keeps app data, and independently observes what remains.", Category: "host"},
	{ID: "managed_companion_get", Path: managedv1connect.ManagedServiceGetCompanionChoiceProcedure, Method: "POST", Summary: "Get desktop availability choice", Description: "Reports this account's separate, off-by-default desktop availability policy and why it cannot be enabled yet. Never grants access.", Category: "host"},
	{ID: "managed_companion_review", Path: managedv1connect.ManagedServiceReviewCompanionChoiceProcedure, Method: "POST", Summary: "Review desktop availability", Description: "Returns the immutable review of making this computer available or turning desktop availability off without changing state.", Category: "host"},
	{ID: "managed_companion_confirm", Path: managedv1connect.ManagedServiceConfirmCompanionChoiceProcedure, Method: "POST", Summary: "Confirm desktop availability choice", Description: "After exact human review, stores the per-account choice and reconciles only an existing user-scoped Bridge agent service when a matching verified companion and existing permissions allow it.", Category: "host"},
}
