package surfaces

import (
	"connectrpc.com/connect"
	"context"
	"errors"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	surfaces "github.com/vrooli/vrooli/packages/proto/gen/go/portal/v1/surfaces"
	"github.com/vrooli/vrooli/packages/proto/gen/go/portal/v1/surfaces/surfacesv1connect"
	accounts "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-authenticator/v1/accounts"
	"github.com/vrooli/vrooli/packages/proto/gen/go/scenario-authenticator/v1/accounts/accounts_v1connect"
	"net/http/httptest"
	"testing"
)

type operatorAccountFixture struct {
	accounts_v1connect.UnimplementedAccountsServiceHandler
}

func (operatorAccountFixture) Login(_ context.Context, r *connect.Request[accounts.LoginRequest]) (*connect.Response[accounts.LoginResponse], error) {
	if r.Msg.Email != "owner@example.test" || r.Msg.Password != "correct" {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("private database detail"))
	}
	if r.Header().Get("Cookie") != "" || r.Header().Get("Authorization") != "" {
		return nil, connect.NewError(connect.CodeInternal, errors.New("unexpected forwarded authority"))
	}
	return connect.NewResponse(&accounts.LoginResponse{Tokens: &accounts.TokenPair{AccessToken: "issued-token"}}), nil
}
func TestOperatorLoginUsesDiscoveredOwnerAndPrivateResponse(t *testing.T) {
	_, handler := accounts_v1connect.NewAccountsServiceHandler(operatorAccountFixture{})
	authenticator := httptest.NewServer(handler)
	defer authenticator.Close()
	h := &OperatorHandler{resolve: func(_ context.Context, name string) (string, error) {
		require.Equal(t, "scenario-authenticator", name)
		return authenticator.URL, nil
	}, client: authenticator.Client()}
	router := mux.NewRouter()
	operatorModule(h).Mount(router)
	portal := httptest.NewServer(router)
	defer portal.Close()
	client := surfacesv1connect.NewOperatorSessionServiceClient(portal.Client(), portal.URL)
	r := connect.NewRequest(&accounts.LoginRequest{Email: "owner@example.test", Password: "correct"})
	r.Header().Set("Cookie", "browser-cookie")
	r.Header().Set("Authorization", "Bearer unrelated")
	result, err := client.Login(context.Background(), r)
	require.NoError(t, err)
	require.Equal(t, "issued-token", result.Msg.Tokens.AccessToken)
	require.Equal(t, "no-store", result.Header().Get("Cache-Control"))
	r.Msg.Password = "wrong"
	_, err = client.Login(context.Background(), r)
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
	require.NotContains(t, err.Error(), "private database detail")
}

type deviceGrants struct {
	operatorAccountFixture
	granted []string
}

func (g *deviceGrants) GrantScope(_ context.Context, r *connect.Request[accounts.GrantScopeRequest]) (*connect.Response[accounts.ScopeResponse], error) {
	if r.Msg.PrincipalId != "" || r.Msg.AccessToken != "self" {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("unexpected identity"))
	}
	g.granted = append(g.granted, r.Msg.Scope)
	return connect.NewResponse(&accounts.ScopeResponse{PrincipalId: "operator", Scopes: g.granted}), nil
}
func TestOperatorDeviceControlExplicitSelfGrant(t *testing.T) {
	g := &deviceGrants{}
	_, handler := accounts_v1connect.NewAccountsServiceHandler(g)
	auth := httptest.NewServer(handler)
	defer auth.Close()
	h := &OperatorHandler{resolve: func(context.Context, string) (string, error) { return auth.URL, nil }, client: auth.Client()}
	_, err := h.EnableDeviceControl(context.Background(), connect.NewRequest(&surfaces.EnableDeviceControlRequest{}))
	require.Error(t, err)
	require.Empty(t, g.granted)
	result, err := h.EnableDeviceControl(context.Background(), connect.NewRequest(&surfaces.EnableDeviceControlRequest{AccessToken: "self"}))
	require.NoError(t, err)
	require.Equal(t, []string{"device-control:read", "device-control:write"}, result.Msg.Scopes)
}
