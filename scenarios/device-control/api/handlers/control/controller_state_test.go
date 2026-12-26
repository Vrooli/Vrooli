package control

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	internal "github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/androidtvremote"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

type controllerHTTPFixture struct {
	*fakes.Strategy
	mu          sync.Mutex
	states      []strategy.ControllerState
	failNeutral bool
}

type remoteControllerHTTPClient struct {
	mu         sync.Mutex
	directions []string
}

func (*remoteControllerHTTPClient) Key(context.Context, string) error                  { return nil }
func (*remoteControllerHTTPClient) Media(context.Context, strategy.MediaCommand) error { return nil }
func (c *remoteControllerHTTPClient) KeyDirection(_ context.Context, key, direction string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.directions = append(c.directions, key+":"+direction)
	return nil
}
func (c *remoteControllerHTTPClient) snapshot() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.directions...)
}

func (f *controllerHTTPFixture) SetControllerState(ctx context.Context, state strategy.ControllerState) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.states = append(f.states, strategy.ControllerState{Buttons: append([]string(nil), state.Buttons...), Axes: append([]strategy.ControllerAxis(nil), state.Axes...)})
	if len(state.Buttons) == 0 && len(state.Axes) == 0 && f.failNeutral {
		return errors.New("neutral write failed")
	}
	return nil
}

func TestControllerStateHTTPBoundedHoldReleaseAndClear(t *testing.T) {
	fixture := &controllerHTTPFixture{Strategy: fakes.New("controller-http", strategy.StatusAvailable, strategy.CapControllerState)}
	service := internal.New(strategyregistry.New(fixture))
	lease, err := service.Acquire("controller-http", "operator", time.Minute)
	require.NoError(t, err)
	router := mux.NewRouter()
	Module(service).Mount(router)

	body := `{"actor":"operator","lease_token":"` + lease.LeaseToken + `","state":{"buttons":["A","B"],"axes":[{"name":"left-x","value":0.5}]},"hold_ms":5}`
	held := httptest.NewRecorder()
	router.ServeHTTP(held, httptest.NewRequest(http.MethodPost, "/api/v1/devices/controller-http/controller/hold", strings.NewReader(body)))
	require.Equal(t, http.StatusOK, held.Code, held.Body.String())
	var result internal.ControllerStateResult
	require.NoError(t, json.Unmarshal(held.Body.Bytes(), &result))
	require.Equal(t, "completed", result.Termination)
	require.True(t, result.ReleaseOK)
	require.NotEmpty(t, result.AuditID)

	fixture.mu.Lock()
	require.Len(t, fixture.states, 2)
	require.Equal(t, []string{"A", "B"}, fixture.states[0].Buttons)
	require.Equal(t, 0.5, fixture.states[0].Axes[0].Value)
	require.Empty(t, fixture.states[1].Buttons)
	require.Empty(t, fixture.states[1].Axes)
	fixture.mu.Unlock()

	clear := httptest.NewRecorder()
	clearBody := `{"actor":"operator","lease_token":"` + lease.LeaseToken + `"}`
	router.ServeHTTP(clear, httptest.NewRequest(http.MethodPost, "/api/v1/devices/controller-http/controller/clear", strings.NewReader(clearBody)))
	require.Equal(t, http.StatusOK, clear.Code, clear.Body.String())
	var clearResult internal.ControllerClearResult
	require.NoError(t, json.Unmarshal(clear.Body.Bytes(), &clearResult))
	require.True(t, clearResult.ReleaseAcknowledged)
	require.False(t, clearResult.Verified)
	require.NotEmpty(t, clearResult.AuditID)
	fixture.mu.Lock()
	require.Len(t, fixture.states, 3)
	require.Empty(t, fixture.states[2].Buttons)
	fixture.mu.Unlock()
}

func TestControllerStateHTTPRejectsUnboundedDeadlineBeforeDispatch(t *testing.T) {
	fixture := &controllerHTTPFixture{Strategy: fakes.New("controller-http", strategy.StatusAvailable, strategy.CapControllerState)}
	service := internal.New(strategyregistry.New(fixture))
	lease, err := service.Acquire("controller-http", "operator", time.Minute)
	require.NoError(t, err)
	router := mux.NewRouter()
	Module(service).Mount(router)
	body := `{"actor":"operator","lease_token":"` + lease.LeaseToken + `","state":{"buttons":["A"]},"hold_ms":5,"deadline_ms":999999}`
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/v1/devices/controller-http/controller/hold", strings.NewReader(body)))
	require.Equal(t, http.StatusBadRequest, response.Code)
	fixture.mu.Lock()
	require.Empty(t, fixture.states)
	fixture.mu.Unlock()
}

func TestControllerStateHTTPRetainsTypedReleaseFailure(t *testing.T) {
	fixture := &controllerHTTPFixture{Strategy: fakes.New("controller-http", strategy.StatusAvailable, strategy.CapControllerState), failNeutral: true}
	service := internal.New(strategyregistry.New(fixture))
	lease, err := service.Acquire("controller-http", "operator", time.Minute)
	require.NoError(t, err)
	router := mux.NewRouter()
	Module(service).Mount(router)
	body := `{"actor":"operator","lease_token":"` + lease.LeaseToken + `","state":{"buttons":["A"]},"hold_ms":5}`
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/v1/devices/controller-http/controller/hold", strings.NewReader(body)))
	require.Equal(t, http.StatusConflict, response.Code)
	var payload struct {
		Result internal.ControllerStateResult `json:"result"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &payload))
	require.Equal(t, "release_failed", payload.Result.Termination)
	require.False(t, payload.Result.ReleaseOK)
	require.NotEmpty(t, payload.Result.AuditID)
}

func TestControllerStateHTTPUsesAndroidTVRemoteSupportAndRejectsAxes(t *testing.T) {
	client := &remoteControllerHTTPClient{}
	adapter := androidtvremote.New(
		androidtvremote.WithClient(client),
		androidtvremote.WithDevices(androidtvremote.Device{Serial: "remote-serial", Name: "Fixture TV", Endpoint: "127.0.0.1:6466", IdentityKey: "fixture-remote"}),
	)
	service := internal.New(strategyregistry.New(adapter))
	devices := service.Devices(context.Background())
	require.Len(t, devices, 1)
	device := devices[0]
	lease, err := service.Acquire(device.ID, "operator", time.Minute)
	require.NoError(t, err)
	router := mux.NewRouter()
	Module(service).Mount(router)

	hold := func(state, duration string) *httptest.ResponseRecorder {
		body := `{"actor":"operator","lease_token":"` + lease.LeaseToken + `","transport":"` + adapter.ID() + `","state":` + state + `,"hold_ms":` + duration + `}`
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/v1/devices/"+device.ID+"/controller/hold", strings.NewReader(body)))
		return response
	}

	digital := hold(`{"buttons":["DPAD_UP","BACK"]}`, "5")
	require.Equal(t, http.StatusOK, digital.Code, digital.Body.String())
	var result internal.ControllerStateResult
	require.NoError(t, json.Unmarshal(digital.Body.Bytes(), &result))
	require.Equal(t, "completed", result.Termination)
	require.True(t, result.ReleaseOK)
	require.Equal(t, []string{"BACK:START_LONG", "DPAD_UP:START_LONG", "BACK:END_LONG", "DPAD_UP:END_LONG"}, client.snapshot())

	analog := hold(`{"axes":[{"name":"left-x","value":0.5}]}`, "5")
	require.Equal(t, http.StatusConflict, analog.Code, analog.Body.String())
	require.Contains(t, analog.Body.String(), "analog axis")
	var unsupported struct {
		Result internal.ControllerStateResult `json:"result"`
	}
	require.NoError(t, json.Unmarshal(analog.Body.Bytes(), &unsupported))
	require.Equal(t, "unsupported", unsupported.Result.Termination)
	require.False(t, unsupported.Result.ReleaseOK, "profile rejection must occur before an actuation/release attempt")
	require.Equal(t, []string{"BACK:START_LONG", "DPAD_UP:START_LONG", "BACK:END_LONG", "DPAD_UP:END_LONG"}, client.snapshot(), "unsupported analog input must not be translated into digital key presses")
}
