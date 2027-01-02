// Package support serves whether this person supports Vrooli.
package support

import (
	"context"
	"errors"
	"net/http"

	"connectrpc.com/connect"
	supportv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/support"
	supportconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/support/supportv1connect"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/authz"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/module"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/support"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// Module mounts SupportService.
func Module(service *support.Service, targetInterceptors ...connect.Interceptor) module.Module {
	interceptors := append([]connect.Interceptor{authz.MutationInterceptor()}, targetInterceptors...)
	path, handler := supportconnect.NewSupportServiceHandler(&connectHandler{service: service}, connect.WithInterceptors(interceptors...))
	return module.Connect("support", path, handler, Endpoints)
}

// Endpoints describes every route of this module.
var Endpoints = []module.EndpointDescriptor{
	{ID: "support_get", Path: supportconnect.SupportServiceGetSupportProcedure, Method: http.MethodPost, Summary: "Read support", Description: "Whether this person supports Vrooli, what can be paid, and whether the balloon may pass.", Category: "support"},
	{ID: "support_refresh", Path: supportconnect.SupportServiceRefreshSupportProcedure, Method: http.MethodPost, Summary: "Ask vrooli.com again", Description: "Fetches the signed supporter record again, for example after a payment.", Category: "support"},
	{ID: "support_set_invitation", Path: supportconnect.SupportServiceSetInvitationProcedure, Method: http.MethodPost, Summary: "Answer the balloon", Description: "Keeps that the balloon was seen, or that it must not pass again.", Category: "support"},
}

type connectHandler struct{ service *support.Service }

func (h *connectHandler) GetSupport(ctx context.Context, _ *connect.Request[supportv1.GetSupportRequest]) (*connect.Response[supportv1.GetSupportResponse], error) {
	return answer(h.service.Get(ctx))
}

func (h *connectHandler) RefreshSupport(ctx context.Context, _ *connect.Request[supportv1.RefreshSupportRequest]) (*connect.Response[supportv1.GetSupportResponse], error) {
	return answer(h.service.Refresh(ctx))
}

func (h *connectHandler) SetInvitation(ctx context.Context, request *connect.Request[supportv1.SetInvitationRequest]) (*connect.Response[supportv1.GetSupportResponse], error) {
	return answer(h.service.SetInvitation(ctx, request.Msg.GetSeen(), request.Msg.GetNeverAgain()))
}

func answer(view support.View, err error) (*connect.Response[supportv1.GetSupportResponse], error) {
	if errors.Is(err, support.ErrUnreachable) {
		return nil, connect.NewError(connect.CodeUnavailable, support.ErrUnreachable)
	}
	if err != nil {
		// Only saving an invitation can fail here. Keep local paths private.
		return nil, connect.NewError(connect.CodeInternal, errors.New("This computer could not save your answer. Try again later."))
	}
	response := &supportv1.GetSupportResponse{Supporter: view.Support.Supporter, Through: view.Support.Through, MayInvite: view.MayInvite, SignedIn: view.SignedIn}
	if !view.Support.CheckedAt.IsZero() {
		response.CheckedAt = timestamppb.New(view.Support.CheckedAt)
	}
	for _, amount := range view.Amounts {
		response.Amounts = append(response.Amounts, &supportv1.Amount{Id: amount.ID, Label: amount.Label, PayUrl: amount.PayURL})
	}
	answer := connect.NewResponse(response)
	answer.Header().Set("Cache-Control", "no-store")
	return answer, nil
}
