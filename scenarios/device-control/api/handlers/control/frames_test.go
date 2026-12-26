package control

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	internal "github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
	"github.com/vrooli/vrooli/scenarios/device-control/framebundle"
)

type frameDeviceFixture struct{ *fakes.Strategy }

func (f *frameDeviceFixture) Enumerate(context.Context) ([]strategy.Device, error) {
	return []strategy.Device{{ID: "android-frame-1", Serial: "FRAME1234", Endpoint: "emulator-1", Model: "Fixture phone", StrategyID: f.ID(), Transport: "emulator", Health: strategy.StatusAvailable, ObservedAt: time.Now()}}, nil
}
func (f *frameDeviceFixture) ReadState(context.Context) (strategy.DeviceState, error) {
	return strategy.DeviceState{ScreenState: "on", LockState: "unlocked"}, nil
}

func TestDeviceFramesHandlerReturnsBoundedFrameBundle(t *testing.T) {
	fixture := &frameDeviceFixture{Strategy: fakes.New("android-adb", strategy.StatusAvailable, strategy.CapScreenshot, strategy.CapInput)}
	service := internal.New(strategyregistry.New(fixture))
	t.Cleanup(func() { _ = service.QuiesceObservers(context.Background()) })
	ctx := t.Context()
	rows := service.Devices(ctx)
	require.Len(t, rows, 1)
	lease, err := service.AcquireObservationContext(ctx, rows[0].ID, "viewer", time.Minute)
	require.NoError(t, err)
	router := mux.NewRouter()
	Module(service).Mount(router)
	body, _ := json.Marshal(map[string]any{"actor": "viewer", "lease_token": lease.LeaseToken, "count": 1, "max_ms": 500})
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/v1/devices/"+rows[0].ID+"/frames", bytes.NewReader(body)))
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	require.Equal(t, "application/vnd.vrooli.frame-bundle", response.Header().Get("Content-Type"))
	require.Equal(t, "1", response.Header().Get("X-Surface-Frame-Count"))
	frames, err := framebundle.Read(bytes.NewReader(response.Body.Bytes()))
	require.NoError(t, err)
	require.Len(t, frames, 1)
	require.Equal(t, 2, frames[0].Width)
	require.Equal(t, "image/png", frames[0].MediaType)
	// An invalid request body is refused without touching capture.
	response = httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/v1/devices/"+rows[0].ID+"/frames", bytes.NewReader([]byte(`{"unknown":true}`))))
	require.Equal(t, http.StatusBadRequest, response.Code)
}
