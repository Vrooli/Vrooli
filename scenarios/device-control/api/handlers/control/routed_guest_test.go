package control

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	internal "github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

func TestRoutedGuestHandlersValidateRequestsAndRequireConfirmedReach(t *testing.T) {
	service := internal.New(strategyregistry.New(fakes.New("android-adb", strategy.StatusAvailable, strategy.CapScreenshot, strategy.CapInput)))
	t.Cleanup(func() { _ = service.QuiesceObservers(context.Background()) })
	router := mux.NewRouter()
	Module(service).Mount(router)
	post := func(path string, body string) *httptest.ResponseRecorder {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, path, bytes.NewBufferString(body)))
		return response
	}
	bad := post("/api/v1/routed-guests", `{"reach_id":"reach-1","lease_token":"token","unknown":true}`)
	require.Equal(t, http.StatusBadRequest, bad.Code)
	unconfirmed := post("/api/v1/routed-guests", `{"reach_id":"reach-1","actor":"control","lease_token":"token"}`)
	require.Equal(t, http.StatusConflict, unconfirmed.Code)
	closeBad := post("/api/v1/routed-guests/reach-1/close", `{"unknown":true}`)
	require.Equal(t, http.StatusBadRequest, closeBad.Code)
	statusBad := post("/api/v1/routed-guests/reach-1/status", `{"unknown":true}`)
	require.Equal(t, http.StatusBadRequest, statusBad.Code)
	statusUnconfirmed := post("/api/v1/routed-guests/reach-1/status", `{"lease_token":"token"}`)
	require.Equal(t, http.StatusConflict, statusUnconfirmed.Code)
}
