package main

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/localhttp"
	apiserver "github.com/vrooli/api-core/server"

	"personal-planner/internal/workspaceaccess"
)

func TestPrivateDesktopInstallationUsesOneOwnerAndNoHostServices(t *testing.T) {
	install, err := plannerInstallation(func(key string) string {
		if key != apiserver.DesktopAppTokenFile {
			t.Fatalf("read host setting %q on private desktop", key)
		}
		return "/run/fixture-proof"
	})
	require.NoError(t, err)
	require.Equal(t, personalLocalMode, install.mode)
	require.Empty(t, install.ownerSocket)
	require.Empty(t, install.auth.Providers)
	require.Empty(t, install.auth.OwnerBindings)
	require.Nil(t, install.options.Portfolio.Reader)
	require.Empty(t, install.options.Portfolio.OwnerKey)
	require.True(t, install.options.PrivateDesktop)
	config := plannerServerConfiguration(install.mode, install.auth, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key, err := workspaceaccess.OwnerKey(r.Context())
		require.NoError(t, err)
		require.Equal(t, workspaceaccess.InstallationOwnerKey(nil), key)
		w.WriteHeader(http.StatusOK)
	}))
	require.Equal(t, "127.0.0.1", config.BindAddress)
	for host, expected := range map[string]int{"127.0.0.1:32000": http.StatusOK, "public.example.test": http.StatusForbidden} {
		req := httptest.NewRequest(http.MethodPost, "/", nil)
		req.RemoteAddr, req.Host = "127.0.0.1:123", host
		resp := httptest.NewRecorder()
		config.Handler.ServeHTTP(resp, req)
		require.Equal(t, expected, resp.Code)
	}
}

func TestHostInstallationRetainsExplicitProvidersAndSocket(t *testing.T) {
	env := map[string]string{
		"VROOLI_AUTH_MODE":                  localMultiUserMode,
		"VROOLI_VARIANT":                    "shadow",
		"PERSONAL_PLANNER_PORTFOLIO_READER": `["python3","/deployment/steward.py"]`,
	}
	install, err := plannerInstallation(func(key string) string { return env[key] })
	require.NoError(t, err)
	require.Equal(t, localMultiUserMode, install.mode)
	require.NotEmpty(t, install.auth.Providers)
	require.NotNil(t, install.options.Portfolio.Reader)
	require.Equal(t, localhttp.Supported, install.ownerSocket != "")
	require.False(t, install.options.PrivateDesktop)
}
