package control

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	internal "github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/hosttools"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

func TestComponentActionEndpointRunsVerifyAndReturnsGuidedInstallWhenUnpinned(t *testing.T) {
	t.Setenv(hosttools.EnvComponentDir, t.TempDir())
	t.Cleanup(hosttools.Invalidate)
	service := internal.New(strategyregistry.New(fakes.New("android-adb", strategy.StatusAvailable)))
	router := mux.NewRouter()
	Module(service).Mount(router)

	guided := httptest.NewRecorder()
	router.ServeHTTP(guided, httptest.NewRequest(http.MethodPost, "/api/v1/components/ffmpeg/actions/"+strategy.ActionInstallFFmpeg, nil))
	require.Equal(t, http.StatusOK, guided.Code)
	var guidedBody struct {
		Component  string `json:"component"`
		ActionID   string `json:"action_id"`
		Status     string `json:"status"`
		NextAction string `json:"next_action"`
		Readiness  *struct {
			Installable bool `json:"installable"`
		} `json:"readiness"`
	}
	require.NoError(t, json.Unmarshal(guided.Body.Bytes(), &guidedBody))
	require.Equal(t, strategy.ComponentFFmpeg, guidedBody.Component)
	require.Equal(t, strategy.ActionInstallFFmpeg, guidedBody.ActionID)
	require.Equal(t, "guided", guidedBody.Status)
	require.NotEmpty(t, guidedBody.NextAction)
	require.NotNil(t, guidedBody.Readiness)
	require.False(t, guidedBody.Readiness.Installable, "a host-package component must remain a guided action")

	verified := httptest.NewRecorder()
	router.ServeHTTP(verified, httptest.NewRequest(http.MethodPost, "/api/v1/components/adb/actions/"+strategy.ActionVerifyADB, nil))
	require.Equal(t, http.StatusOK, verified.Code)
	var verifiedBody struct {
		ActionID string `json:"action_id"`
		Status   string `json:"status"`
		Health   *struct {
			Status string `json:"status"`
		} `json:"health"`
	}
	require.NoError(t, json.Unmarshal(verified.Body.Bytes(), &verifiedBody))
	require.Equal(t, strategy.ActionVerifyADB, verifiedBody.ActionID)
	require.NotNil(t, verifiedBody.Health)
	require.NotEmpty(t, verifiedBody.Status)

	missing := httptest.NewRecorder()
	router.ServeHTTP(missing, httptest.NewRequest(http.MethodPost, "/api/v1/components/missing/actions/"+strategy.ActionVerifyADB, nil))
	require.Equal(t, http.StatusNotFound, missing.Code)

	invalid := httptest.NewRecorder()
	router.ServeHTTP(invalid, httptest.NewRequest(http.MethodPost, "/api/v1/components/adb/actions/"+strategy.ActionPairAndroidTVRemote, nil))
	require.Equal(t, http.StatusBadRequest, invalid.Code)
}
