// Package account serves signing this computer in to vrooli.com.
package account

import (
	"context"
	"errors"
	"net/http"

	"connectrpc.com/connect"
	monetization "github.com/vrooli/vrooli/packages/monetization-go"
	supportv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/support"
	supportconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/support/supportv1connect"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/authz"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/module"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// Accounts is the computer's one sign-in, shared by every app.
type Accounts interface {
	Standing(context.Context) monetization.Standing
	Start(context.Context, bool) (monetization.SignInAttempt, error)
	State(string) monetization.SignInState
	SignOut(context.Context) (monetization.Standing, error)
}

// Module mounts AccountService. accounts is nil when this computer has no
// credential store.
func Module(accounts Accounts, targetInterceptors ...connect.Interceptor) module.Module {
	interceptors := append([]connect.Interceptor{authz.MutationInterceptor()}, targetInterceptors...)
	path, handler := supportconnect.NewAccountServiceHandler(&connectHandler{accounts: accounts}, connect.WithInterceptors(interceptors...))
	return module.Connect("account", path, handler, Endpoints)
}

// Endpoints describes every route of this module.
var Endpoints = []module.EndpointDescriptor{
	{ID: "account_get", Path: supportconnect.AccountServiceGetAccountProcedure, Method: http.MethodPost, Summary: "Read the sign-in", Description: "Whether this computer is signed in to vrooli.com, and as whom.", Category: "account"},
	{ID: "account_start_sign_in", Path: supportconnect.AccountServiceStartSignInProcedure, Method: http.MethodPost, Summary: "Start signing in", Description: "Gives the page of vrooli.com to sign in on, with a code for any device.", Category: "account"},
	{ID: "account_get_sign_in", Path: supportconnect.AccountServiceGetSignInProcedure, Method: http.MethodPost, Summary: "Follow a sign-in", Description: "Whether a started sign-in is waiting, done, refused or expired.", Category: "account"},
	{ID: "account_sign_out", Path: supportconnect.AccountServiceSignOutProcedure, Method: http.MethodPost, Summary: "Sign out", Description: "Ends this computer's sign-in here and on vrooli.com.", Category: "account"},
}

type connectHandler struct{ accounts Accounts }

var errNoStore = connect.NewError(connect.CodeFailedPrecondition, errors.New("this computer has nowhere safe to keep a sign-in"))

func (h *connectHandler) GetAccount(ctx context.Context, _ *connect.Request[supportv1.GetAccountRequest]) (*connect.Response[supportv1.GetAccountResponse], error) {
	if h.accounts == nil {
		return nil, errNoStore
	}
	standing := h.accounts.Standing(ctx)
	// Only the person who can manage this computer's sign-in needs the
	// address. A look-only view can still say whether it is signed in.
	if authz.RequireMutation(ctx) != nil {
		standing.Email = ""
	}
	return answer(standing), nil
}

func (h *connectHandler) StartSignIn(ctx context.Context, request *connect.Request[supportv1.StartSignInRequest]) (*connect.Response[supportv1.StartSignInResponse], error) {
	if h.accounts == nil {
		return nil, errNoStore
	}
	attempt, err := h.accounts.Start(ctx, request.Msg.GetBrowserHere())
	if errors.Is(err, monetization.ErrSessionConfigured) {
		return nil, connect.NewError(connect.CodeAlreadyExists, errors.New("this computer is already signed in. Sign out first"))
	}
	if err != nil {
		// The cause can name local paths, and the person can only try again.
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("sign-in could not start. Try again later"))
	}
	// The code is empty when the browser returns to this computer by itself.
	return private(&supportv1.StartSignInResponse{AttemptId: attempt.ID, SignInUrl: attempt.URL, Code: attempt.Code, ExpiresAt: timestamppb.New(attempt.ExpiresAt)}), nil
}

func (h *connectHandler) GetSignIn(_ context.Context, request *connect.Request[supportv1.GetSignInRequest]) (*connect.Response[supportv1.GetSignInResponse], error) {
	if h.accounts == nil {
		return nil, errNoStore
	}
	state := map[monetization.SignInState]supportv1.SignInState{
		monetization.SignInWaiting: supportv1.SignInState_SIGN_IN_STATE_WAITING,
		monetization.SignInDone:    supportv1.SignInState_SIGN_IN_STATE_DONE,
		monetization.SignInRefused: supportv1.SignInState_SIGN_IN_STATE_REFUSED,
		monetization.SignInExpired: supportv1.SignInState_SIGN_IN_STATE_EXPIRED,
	}[h.accounts.State(request.Msg.GetAttemptId())]
	return private(&supportv1.GetSignInResponse{State: state}), nil
}

func (h *connectHandler) SignOut(ctx context.Context, _ *connect.Request[supportv1.SignOutRequest]) (*connect.Response[supportv1.GetAccountResponse], error) {
	if h.accounts == nil {
		return nil, errNoStore
	}
	standing, err := h.accounts.SignOut(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.New("this computer could not be signed out"))
	}
	return answer(standing), nil
}

func answer(standing monetization.Standing) *connect.Response[supportv1.GetAccountResponse] {
	return private(&supportv1.GetAccountResponse{SignedIn: standing.SignedIn, Email: standing.Email, Trouble: standing.Trouble})
}

func private[T any](message *T) *connect.Response[T] {
	response := connect.NewResponse(message)
	response.Header().Set("Cache-Control", "no-store")
	return response
}
