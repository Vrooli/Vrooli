package control

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	internal "github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/androidadb"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
)

type verifySideEffectRunner struct{ calls atomic.Int64 }

func (r *verifySideEffectRunner) Run(context.Context, string, ...string) ([]byte, error) {
	r.calls.Add(1)
	return nil, errors.New("production ADB runner must not be called by strategy verification")
}

func TestStrategyVerifyHTTPMethodsUseStructuralFixtureWithoutCapturingOrActuating(t *testing.T) {
	runner := &verifySideEffectRunner{}
	service := internal.New(strategyregistry.New(androidadb.NewWithRunner(runner, "fixture-device")))
	router := mux.NewRouter()
	Module(service).Mount(router)

	for _, method := range []string{http.MethodGet, http.MethodPost} {
		t.Run(method, func(t *testing.T) {
			request := httptest.NewRequest(method, "/api/v1/strategies/android-adb/verify", nil)
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)

			require.Equal(t, http.StatusOK, response.Code)
			require.Contains(t, response.Body.String(), `"evidence_class":"structural-only"`)
			require.Contains(t, response.Body.String(), `"observe-interface"`)
			require.Contains(t, response.Body.String(), `"actuate-interface"`)
		})
	}
	require.Zero(t, runner.calls.Load(), "GET and POST strategy verification must never reach ADB capture/input probes")
}
