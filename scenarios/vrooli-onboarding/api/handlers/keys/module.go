// Package keys serves the keys a person has to bring.
package keys

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"connectrpc.com/connect"
	keysv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/keys"
	keysconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/keys/keysv1connect"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/authz"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/keys"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/module"
)

// Module mounts KeysService.
func Module(service *keys.Service, targetInterceptors ...connect.Interceptor) module.Module {
	interceptors := append([]connect.Interceptor{authz.MutationInterceptor()}, targetInterceptors...)
	path, handler := keysconnect.NewKeysServiceHandler(connectHandler{service}, connect.WithInterceptors(interceptors...))
	return module.Connect("keys", path, handler, Endpoints)
}

// Endpoints describes every route of this module.
var Endpoints = []module.EndpointDescriptor{
	{ID: "keys_list", Path: keysconnect.KeysServiceListKeysProcedure, Method: http.MethodPost, Summary: "List keys", Description: "The keys a person brings, who wants them, and whether they are here. With an address only that key, also when no app in use wants it. Never a value.", Category: "keys", Errors: []module.ErrorDesc{
		{Status: 400, Code: "invalid_argument", Description: "Only half of the address was given"},
		{Status: 404, Code: "not_found", Description: "Nothing here knows this key"},
	}},
	{ID: "keys_check", Path: keysconnect.KeysServiceCheckKeyProcedure, Method: http.MethodPost, Summary: "Try a key", Description: "Uses a stored key once at its own provider, with a question that costs nothing.", Category: "keys", Errors: []module.ErrorDesc{
		{Status: 404, Code: "not_found", Description: "No app here asks for this key"},
		{Status: 503, Code: "unavailable", Description: "The provider or the key store gave no clear answer"},
	}},
}

type connectHandler struct{ service *keys.Service }

func (h connectHandler) ListKeys(ctx context.Context, request *connect.Request[keysv1.ListKeysRequest]) (*connect.Response[keysv1.ListKeysResponse], error) {
	list, err := h.service.List(ctx, request.Msg.GetLogicalId(), request.Msg.GetField())
	for known, code := range codes {
		if errors.Is(err, known) {
			return nil, connect.NewError(code, known)
		}
	}
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(list), nil
}

var codes = map[error]connect.Code{
	keys.ErrHalf: connect.CodeInvalidArgument, keys.ErrNotFound: connect.CodeNotFound, keys.ErrNotStored: connect.CodeFailedPrecondition, keys.ErrNoCheck: connect.CodeFailedPrecondition,
	keys.ErrSilent: connect.CodeUnavailable, keys.ErrStore: connect.CodeUnavailable,
}

func (h connectHandler) CheckKey(ctx context.Context, request *connect.Request[keysv1.CheckKeyRequest]) (*connect.Response[keysv1.CheckKeyResponse], error) {
	answer, err := h.service.Check(ctx, request.Msg.GetLogicalId(), request.Msg.GetField())
	if err == nil {
		return connect.NewResponse(answer), nil
	}
	slog.Warn("a key was not tried", "key", request.Msg.GetLogicalId(), "field", request.Msg.GetField(), "error", err)
	for known, code := range codes {
		if errors.Is(err, known) {
			return nil, connect.NewError(code, known)
		}
	}
	return nil, connect.NewError(connect.CodeInternal, errors.New("the key could not be tried"))
}
