package control

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	internal "github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

type tvHTTPFixture struct {
	*fakes.Strategy
	current  string
	selected []string
}

func (f *tvHTTPFixture) InspectTVHardware(context.Context) (strategy.TVHardwareInspection, error) {
	port := 2
	return strategy.TVHardwareInspection{
		ObservedAt:   time.Now().UTC(),
		Inputs:       []strategy.TVHardwareInput{{ID: "input-hdmi2", Name: "HDMI 2", Port: &port, Status: strategy.HardwareFactObserved, State: strategy.HardwareFact{Status: strategy.HardwareFactObserved, Value: "connected", EvidenceSource: "fixture"}, EvidenceSource: "fixture"}},
		CurrentInput: strategy.HardwareFact{Status: strategy.HardwareFactObserved, Value: f.current, EvidenceSource: "fixture"},
		CapturePaths: []strategy.HardwareFact{{Status: strategy.HardwareFactUnknown, EvidenceSource: "fixture", Reason: "not measured"}},
	}, nil
}

func (f *tvHTTPFixture) SelectTVInput(_ context.Context, id string) error {
	f.selected = append(f.selected, id)
	f.current = id
	return nil
}

func TestTVHardwareHTTPInventoryAndSelectExposeTypedReadback(t *testing.T) {
	fixture := &tvHTTPFixture{Strategy: fakes.New("tv-http", strategy.StatusAvailable), current: "input-hdmi1"}
	service := internal.New(strategyregistry.New(fixture))
	lease, err := service.Acquire("tv-http", "operator", time.Minute)
	require.NoError(t, err)
	router := mux.NewRouter()
	Module(service).Mount(router)

	get := httptest.NewRecorder()
	router.ServeHTTP(get, httptest.NewRequest(http.MethodGet, "/api/v1/devices/tv-http/tv-hardware", nil))
	require.Equal(t, http.StatusOK, get.Code)
	var inventory strategy.TVHardwareInspection
	require.NoError(t, json.Unmarshal(get.Body.Bytes(), &struct {
		Inspection *strategy.TVHardwareInspection `json:"inspection"`
	}{Inspection: &inventory}))
	require.Equal(t, strategy.HardwareFactUnknown, inventory.CapturePaths[0].Status)

	post := httptest.NewRecorder()
	router.ServeHTTP(post, httptest.NewRequest(http.MethodPost, "/api/v1/devices/tv-http/tv-input/select", strings.NewReader(`{"actor":"operator","lease_token":"`+lease.LeaseToken+`","input_id":"input-hdmi2"}`)))
	require.Equal(t, http.StatusOK, post.Code)
	var selected internal.TVInputSelectionResult
	require.NoError(t, json.Unmarshal(post.Body.Bytes(), &selected))
	require.Equal(t, "passed", selected.Outcome)
	require.True(t, selected.Verified)
	require.Equal(t, "verified", selected.ReadbackStatus)
	require.Equal(t, []string{"input-hdmi2"}, fixture.selected)
}
