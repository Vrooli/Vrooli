package surfaces

import (
	"connectrpc.com/connect"
	"context"
	"errors"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/connectx"
	"github.com/vrooli/api-core/discovery"
	surfaces "github.com/vrooli/vrooli/packages/proto/gen/go/portal/v1/surfaces"
	"github.com/vrooli/vrooli/packages/proto/gen/go/portal/v1/surfaces/surfacesv1connect"
	accounts "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-authenticator/v1/accounts"
	"github.com/vrooli/vrooli/packages/proto/gen/go/scenario-authenticator/v1/accounts/accounts_v1connect"
	"net/http"
	"portal/internal/module"
	"portal/internal/voicesession"
	"time"
)

const voiceSessionHeader = "X-Portal-Voice-Session"

type browserVoiceKey struct{}
type OperatorHandler struct {
	voiceMode string
	resolve   func(context.Context, string) (string, error)
	client    connect.HTTPClient
}

var OperatorEndpoints = []module.EndpointDescriptor{
	{ID: "operator_enable_device_control", Path: surfacesv1connect.OperatorSessionServiceEnableDeviceControlProcedure, Method: "POST", Summary: "Enable Device Control read and write for the authenticated account", Category: "identity"},
	{ID: "operator_login", Path: surfacesv1connect.OperatorSessionServiceLoginProcedure, Method: "POST", Summary: "Operator login", Category: "identity"},
	{ID: "operator_register", Path: surfacesv1connect.OperatorSessionServiceRegisterProcedure, Method: "POST", Summary: "Operator register", Category: "identity"},
	{ID: "operator_refresh", Path: surfacesv1connect.OperatorSessionServiceRefreshProcedure, Method: "POST", Summary: "Operator refresh", Category: "identity"},
	{ID: "operator_logout", Path: surfacesv1connect.OperatorSessionServiceLogoutProcedure, Method: "POST", Summary: "Operator logout", Category: "identity"},
}

func OperatorModule(mode string) module.Module {
	return operatorModule(&OperatorHandler{voiceMode: mode, resolve: discovery.ResolveScenarioURLDefault, client: &http.Client{Timeout: 10 * time.Second}})
}
func operatorModule(h *OperatorHandler) module.Module {
	path, handler := surfacesv1connect.NewOperatorSessionServiceHandler(h, connect.WithReadMaxBytes(16*1024))
	private := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if voicesession.RequiresAccount(h.voiceMode) && r.Header.Get(voiceSessionHeader) == "1" {
			if !apihttp.MatchesWebSocketOrigin(r) {
				_ = connect.NewErrorWriter().Write(w, r, connect.NewError(connect.CodePermissionDenied, errors.New("same-origin voice session required")))
				return
			}
			r = r.WithContext(context.WithValue(r.Context(), browserVoiceKey{}, true))
		}
		handler.ServeHTTP(w, r)
	})
	return module.Module{Name: "operator-sessions", Endpoints: OperatorEndpoints, Mount: func(r *mux.Router) { connectx.RegisterServices(r, connectx.ServiceMount{Path: path, Handler: private}) }}
}
func operatorForward[Req, Resp any](ctx context.Context, h *OperatorHandler, request *Req, call func(context.Context, accounts_v1connect.AccountsServiceClient, *connect.Request[Req]) (*connect.Response[Resp], error)) (*connect.Response[Resp], error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	base, err := h.resolve(ctx, "scenario-authenticator")
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("account service unavailable"))
	}
	client := accounts_v1connect.NewAccountsServiceClient(h.client, base, connect.WithReadMaxBytes(64*1024))
	browser := ctx.Value(browserVoiceKey{}) == true
	if browser {
		switch msg := any(request).(type) {
		case *accounts.LoginRequest:
			msg.Resource = voicesession.Resource
		case *accounts.RegisterRequest:
			msg.Resource = voicesession.Resource
		}
	}
	result, err := call(ctx, client, connect.NewRequest(request))
	if err != nil {
		code := connect.CodeOf(err)
		if code != connect.CodeUnauthenticated && code != connect.CodeInvalidArgument && code != connect.CodeAlreadyExists && code != connect.CodeResourceExhausted {
			code = connect.CodeUnavailable
		}
		return nil, connect.NewError(code, errors.New("account request could not be completed"))
	}
	response := connect.NewResponse(result.Msg)
	if browser {
		var cookie *http.Cookie
		switch msg := any(result.Msg).(type) {
		case *accounts.LogoutResponse:
			cookie = voicesession.ClearCookie()
		case interface{ GetTokens() *accounts.TokenPair }:
			if msg.GetTokens() != nil {
				cookie = voicesession.Cookie(msg.GetTokens())
				if cookie == nil {
					return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("invalid Portal session"))
				}
			}
		}
		if cookie != nil {
			response.Header().Add("Set-Cookie", cookie.String())
		}
	}
	return response, nil
}
func (h *OperatorHandler) Login(ctx context.Context, r *connect.Request[accounts.LoginRequest]) (*connect.Response[accounts.LoginResponse], error) {
	return operatorForward(ctx, h, r.Msg, func(ctx context.Context, c accounts_v1connect.AccountsServiceClient, r *connect.Request[accounts.LoginRequest]) (*connect.Response[accounts.LoginResponse], error) {
		return c.Login(ctx, r)
	})
}
func (h *OperatorHandler) Register(ctx context.Context, r *connect.Request[accounts.RegisterRequest]) (*connect.Response[accounts.RegisterResponse], error) {
	return operatorForward(ctx, h, r.Msg, func(ctx context.Context, c accounts_v1connect.AccountsServiceClient, r *connect.Request[accounts.RegisterRequest]) (*connect.Response[accounts.RegisterResponse], error) {
		return c.Register(ctx, r)
	})
}
func (h *OperatorHandler) Refresh(ctx context.Context, r *connect.Request[accounts.RefreshRequest]) (*connect.Response[accounts.RefreshResponse], error) {
	return operatorForward(ctx, h, r.Msg, func(ctx context.Context, c accounts_v1connect.AccountsServiceClient, r *connect.Request[accounts.RefreshRequest]) (*connect.Response[accounts.RefreshResponse], error) {
		return c.Refresh(ctx, r)
	})
}
func (h *OperatorHandler) Logout(ctx context.Context, r *connect.Request[accounts.LogoutRequest]) (*connect.Response[accounts.LogoutResponse], error) {
	return operatorForward(ctx, h, r.Msg, func(ctx context.Context, c accounts_v1connect.AccountsServiceClient, r *connect.Request[accounts.LogoutRequest]) (*connect.Response[accounts.LogoutResponse], error) {
		return c.Logout(ctx, r)
	})
}

// EnableDeviceControl is an explicit account action, independent of sign-in,
// local desktop pairing, and compositor consent. The issuer selects the
// authenticated principal. Partial grants can be retried idempotently.
func (h *OperatorHandler) EnableDeviceControl(ctx context.Context, r *connect.Request[surfaces.EnableDeviceControlRequest]) (*connect.Response[accounts.ScopeResponse], error) {
	if r.Msg.GetAccessToken() == "" {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("sign in to enable Device Control"))
	}
	return operatorForward(ctx, h, r.Msg, func(ctx context.Context, c accounts_v1connect.AccountsServiceClient, r *connect.Request[surfaces.EnableDeviceControlRequest]) (*connect.Response[accounts.ScopeResponse], error) {
		var result *connect.Response[accounts.ScopeResponse]
		for _, scope := range []string{"device-control:read", "device-control:write"} {
			next, err := c.GrantScope(ctx, connect.NewRequest(&accounts.GrantScopeRequest{AccessToken: r.Msg.AccessToken, Scope: scope}))
			if err != nil {
				return nil, err
			}
			if next.Msg.PrincipalId == "" || (result != nil && next.Msg.PrincipalId != result.Msg.PrincipalId) {
				return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("invalid account response"))
			}
			result = next
		}
		return result, nil
	})
}
