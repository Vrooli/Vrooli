package deviceworkspace

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/identity"
)

func TestAndroidHistoryUsesPrivateOwnerGateway(t *testing.T) {
	principal := identity.Principal{
		Subject: GatewayRole.Principal("web-console"), Verified: true, Kind: identity.ActorService,
		Audience: GatewayRole.Audience, Scopes: []string{GatewayRole.Scope},
	}
	verifier := workspaceVerifier(func(_ context.Context, _ string) (identity.Principal, error) {
		return principal, nil
	})
	router := mux.NewRouter()
	Module(control.New(strategyregistry.New()), verifier).Mount(router)
	const target = "/api/v1/device/targets/unknown/history"
	owner := strings.Repeat("a", 64)
	for _, path := range []string{target, target + "/" + uuid.NewString()} {
		calls := []struct {
			token  bool
			owners []string
			status int
		}{
			{false, []string{owner}, http.StatusUnauthorized},
			{true, nil, http.StatusBadRequest},
			{true, []string{owner, owner}, http.StatusBadRequest},
			{true, []string{owner}, http.StatusNotFound},
		}
		for _, call := range calls {
			req := httptest.NewRequest(http.MethodGet, path, nil)
			if call.token {
				req.Header.Set("Authorization", "Bearer fixture")
			}
			for _, key := range call.owners {
				req.Header.Add(OwnerHeader, key)
			}
			out := httptest.NewRecorder()
			router.ServeHTTP(out, req)
			require.Equal(t, call.status, out.Code, out.Body.String())
			require.Equal(t, "no-store", out.Header().Get("Cache-Control"))
			require.NotContains(t, out.Body.String(), owner)
		}
	}
}
