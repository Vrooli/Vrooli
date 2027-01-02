// Package setup serves the one paragraph that describes this computer.
package setup

import (
	"context"
	"errors"
	"net/http"

	"connectrpc.com/connect"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	setupv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/setup"
	setupconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/setup/setupv1connect"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/authz"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/module"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/setup"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// Module mounts SetupService.
func Module(service *setup.Service, targetInterceptors ...connect.Interceptor) module.Module {
	interceptors := append([]connect.Interceptor{authz.MutationInterceptor()}, targetInterceptors...)
	path, handler := setupconnect.NewSetupServiceHandler(&connectHandler{service: service}, connect.WithInterceptors(interceptors...))
	return module.Connect("setup", path, handler, Endpoints)
}

func endpoint(id, procedure, summary, description string, errs ...module.ErrorDesc) module.EndpointDescriptor {
	return module.EndpointDescriptor{ID: id, Path: procedure, Method: http.MethodPost, Summary: summary, Description: description, Category: "setup", Errors: errs}
}

// Endpoints describes every route of this module.
var Endpoints = []module.EndpointDescriptor{
	endpoint("setup_get", setupconnect.SetupServiceGetSetupProcedure, "Read the setup", "The paragraph with its rules, what was found on this computer, and the coding agents here."),
	endpoint("setup_list_wants", setupconnect.SetupServiceListWantsProcedure, "List what a person may want", "The wishes of the first day, each with its app and whether it can be had."),
	endpoint("setup_plan", setupconnect.SetupServicePlanSetupProcedure, "Plan a setup", "Turns apps, rules and wishes into one plan. LibraryService.ApplyChange makes it. Changes nothing.", module.ErrorDesc{Status: 400, Code: "invalid_argument", Description: "A wish that is not in the list"}),
	endpoint("setup_export", setupconnect.SetupServiceExportSetupProcedure, "Export the setup", "This computer's apps and rules in the shape PlanSetup reads. Holds no key and no answer about a person."),
	endpoint("setup_recovery", setupconnect.SetupServiceGetRecoveryProcedure, "Read whether this computer can be put back", "Where copies go, the last copy, and the last practice that worked."),
	endpoint("setup_practice_restore", setupconnect.SetupServiceStartPracticeRestoreProcedure, "Practise putting a copy back", "Puts a copy back in a safe place and compares it. Touches nothing in use.", module.ErrorDesc{Status: 400, Code: "failed_precondition", Description: "There is no copy, or a practice is running"}),
	endpoint("setup_recovery_sheet", setupconnect.SetupServiceMakeRecoverySheetProcedure, "Make the recovery sheet", "Locks the saved keys into a new file that only the given words open. The file is in the answer only. For a person, never an agent.", module.ErrorDesc{Status: 400, Code: "failed_precondition", Description: "The key store gave no file that opens"}),
	endpoint("setup_leaving", setupconnect.SetupServiceGetLeavingProcedure, "Read what leaving would do", "What goes, what stays, what cannot be undone from here, and the line a person runs. Changes nothing."),
	endpoint("setup_plan_leaving", setupconnect.SetupServicePlanLeavingProcedure, "Plan leaving", "Freezes one removal plan from recorded ownership and returns its guarded lines. Removes nothing.", module.ErrorDesc{Status: 400, Code: "invalid_argument", Description: "The scope is not all, agent or runtime"}, module.ErrorDesc{Status: 400, Code: "failed_precondition", Description: "Leaving cannot be prepared on this computer"}),
	endpoint("setup_confirm_leaving", setupconnect.SetupServiceConfirmLeavingProcedure, "Confirm leaving", "Rechecks a reviewed plan against live ownership and returns the guarded line a person runs. Removes nothing and mints no credential.", module.ErrorDesc{Status: 400, Code: "invalid_argument", Description: "The plan id, review version or computer name is missing"}, module.ErrorDesc{Status: 400, Code: "failed_precondition", Description: "The plan changed or the computer name does not match"}),
	endpoint("setup_execute_leaving", setupconnect.SetupServiceExecuteLeavingProcedure, "Execute leaving", "Performs the separately approved irreversible removal of one reviewed frozen plan, then observes what remains. Refuses agents, stale approval, protected data and remote targets.", module.ErrorDesc{Status: 400, Code: "invalid_argument", Description: "Explicit approval, plan id, review version or computer name is missing"}, module.ErrorDesc{Status: 400, Code: "failed_precondition", Description: "The plan is stale, refused or cannot be executed here"}),
	endpoint("setup_verify_leaving", setupconnect.SetupServiceVerifyLeavingProcedure, "Verify leaving", "Independently observes one frozen plan without removing anything so a partial or interrupted removal can be checked and retried.", module.ErrorDesc{Status: 400, Code: "invalid_argument", Description: "The plan id or review version is missing"}, module.ErrorDesc{Status: 400, Code: "failed_precondition", Description: "The plan is stale or unavailable"}),
}

type connectHandler struct{ service *setup.Service }

func answer[T any](message *T, err error) (*connect.Response[T], error) {
	if err != nil {
		return nil, wireError(err)
	}
	return connect.NewResponse(message), nil
}

func (h *connectHandler) GetSetup(ctx context.Context, _ *connect.Request[setupv1.GetSetupRequest]) (*connect.Response[setupv1.GetSetupResponse], error) {
	return answer(h.service.Get(ctx))
}

func (h *connectHandler) ListWants(ctx context.Context, request *connect.Request[setupv1.ListWantsRequest]) (*connect.Response[setupv1.ListWantsResponse], error) {
	return answer(h.service.ListWants(ctx, request.Msg.GetRefresh()))
}

func (h *connectHandler) PlanSetup(ctx context.Context, request *connect.Request[setupv1.PlanSetupRequest]) (*connect.Response[libraryv1.PlanChangeResponse], error) {
	return answer(h.service.Plan(ctx, request.Msg.GetSetup()))
}

func (h *connectHandler) ExportSetup(ctx context.Context, _ *connect.Request[setupv1.ExportSetupRequest]) (*connect.Response[setupv1.ExportSetupResponse], error) {
	exported, err := h.service.Export(ctx)
	return answer(&setupv1.ExportSetupResponse{Computer: h.service.Library.ThisComputer(), Setup: exported}, err)
}

func (h *connectHandler) GetRecovery(ctx context.Context, _ *connect.Request[setupv1.GetRecoveryRequest]) (*connect.Response[setupv1.GetRecoveryResponse], error) {
	return answer(h.service.Recovery(ctx))
}

func (h *connectHandler) StartPracticeRestore(ctx context.Context, _ *connect.Request[setupv1.StartPracticeRestoreRequest]) (*connect.Response[setupv1.StartPracticeRestoreResponse], error) {
	return answer(&setupv1.StartPracticeRestoreResponse{Started: true}, h.service.StartPractice(ctx))
}

// MakeRecoverySheet answers with every key, locked, which no cache may keep.
func (h *connectHandler) MakeRecoverySheet(ctx context.Context, request *connect.Request[setupv1.MakeRecoverySheetRequest]) (*connect.Response[setupv1.MakeRecoverySheetResponse], error) {
	sheet, err := h.service.MakeSheet(ctx, request.Msg.GetWords())
	response, err := answer(&setupv1.MakeRecoverySheetResponse{
		Computer: h.service.Library.ThisComputer(), File: sheet.File,
		FileName: sheet.FileName, KeyCount: int32(sheet.Keys), MadeAt: timestamppb.New(sheet.MadeAt),
	}, err)
	if err == nil {
		response.Header().Set("Cache-Control", "no-store")
	}
	return response, err
}

func (h *connectHandler) GetLeaving(ctx context.Context, _ *connect.Request[setupv1.GetLeavingRequest]) (*connect.Response[setupv1.GetLeavingResponse], error) {
	return answer(h.service.GetLeaving(ctx))
}

func (h *connectHandler) PlanLeaving(ctx context.Context, request *connect.Request[setupv1.PlanLeavingRequest]) (*connect.Response[setupv1.PlanLeavingResponse], error) {
	return answer(h.service.PlanLeaving(ctx, request.Msg))
}

func (h *connectHandler) ConfirmLeaving(ctx context.Context, request *connect.Request[setupv1.ConfirmLeavingRequest]) (*connect.Response[setupv1.ConfirmLeavingResponse], error) {
	return answer(h.service.ConfirmLeaving(ctx, request.Msg))
}

func (h *connectHandler) ExecuteLeaving(ctx context.Context, request *connect.Request[setupv1.ExecuteLeavingRequest]) (*connect.Response[setupv1.ExecuteLeavingResponse], error) {
	return answer(h.service.ExecuteLeaving(ctx, request.Msg))
}

func (h *connectHandler) VerifyLeaving(ctx context.Context, request *connect.Request[setupv1.VerifyLeavingRequest]) (*connect.Response[setupv1.VerifyLeavingResponse], error) {
	return answer(h.service.VerifyLeaving(ctx, request.Msg))
}

// wireError gives an error its code. The words stay: they are for a person.
func wireError(err error) error {
	if problem := module.CatalogError(err); problem != nil {
		return problem
	}
	var already *connect.Error
	if errors.As(err, &already) {
		return err
	}
	code := connect.CodeInternal
	switch {
	case errors.Is(err, context.Canceled):
		code = connect.CodeCanceled
	case errors.Is(err, context.DeadlineExceeded):
		code = connect.CodeDeadlineExceeded
	case errors.Is(err, setup.ErrWords), errors.Is(err, setup.ErrUnknownWant), errors.Is(err, setup.ErrLeavingInvalid):
		code = connect.CodeInvalidArgument
	case errors.Is(err, setup.ErrCopiesSilent):
		code = connect.CodeUnavailable
	case errors.Is(err, setup.ErrNoSheet), errors.Is(err, setup.ErrOldVrooli), errors.Is(err, setup.ErrNoCopies), errors.Is(err, setup.ErrPractisingNow), errors.Is(err, setup.ErrPracticeDenied),
		errors.Is(err, setup.ErrLeavingStale), errors.Is(err, setup.ErrLeavingRefused), errors.Is(err, setup.ErrLeavingBlocked):
		code = connect.CodeFailedPrecondition
	}
	return connect.NewError(code, err)
}
