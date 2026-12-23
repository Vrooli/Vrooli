package control

import (
	"bufio"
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

// The observation catalog is queryable data: every modality with its gating
// capability, acquisition shape and requirement, so a program can select one
// without parsing documentation or hardcoding a transport.
func TestListObservationsReturnsTheModalityCatalog(t *testing.T) {
	router := mux.NewRouter()
	Module(internal.New(strategyregistry.New())).Mount(router)

	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/observations", nil))
	require.Equal(t, http.StatusOK, response.Code)

	var body struct {
		Observations []struct {
			Modality    string `json:"modality"`
			Mode        string `json:"mode"`
			Acquirer    string `json:"acquirer"`
			Direct      bool   `json:"direct"`
			Requirement string `json:"requirement"`
		} `json:"observations"`
		Modalities  []string `json:"modalities"`
		Preferences []struct {
			Value       string `json:"value"`
			Description string `json:"description"`
		} `json:"observation_preferences"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
	require.NotEmpty(t, body.Observations)

	byModality := map[string]struct {
		Modality    string `json:"modality"`
		Mode        string `json:"mode"`
		Acquirer    string `json:"acquirer"`
		Direct      bool   `json:"direct"`
		Requirement string `json:"requirement"`
	}{}
	for _, o := range body.Observations {
		byModality[o.Modality] = o
		require.NotEmpty(t, o.Requirement, o.Modality)
	}
	require.Contains(t, body.Modalities, "semantics")
	require.Equal(t, "SemanticObserver or SemanticResolver", byModality["semantics"].Acquirer)
	require.True(t, byModality["screenshot"].Direct)
	require.False(t, byModality["console"].Direct)
	require.Equal(t, strategy.ObservationStream, byModality["console"].Mode)

	// The observation routing policy is discoverable from the same read.
	require.Len(t, body.Preferences, 4)
	require.Equal(t, "semantic-first", body.Preferences[0].Value)
	require.NotEmpty(t, body.Preferences[0].Description)
}

type observationFixture struct {
	*fakes.Strategy
}

func (f *observationFixture) Enumerate(context.Context) ([]strategy.Device, error) {
	return []strategy.Device{{
		ID: "obs-device", Name: "Obs Device", StrategyID: f.ID(), Transport: "usb",
		Health: strategy.StatusAvailable, ObservedAt: time.Now().UTC(), IdentityKey: "obs-device-identity",
		Transports: []strategy.DeviceTransport{{
			StrategyID: f.ID(), Name: "usb", Health: strategy.StatusAvailable,
			Capabilities: map[string]strategy.Capability{
				strategy.CapScreenshot: {Name: strategy.CapScreenshot, Status: strategy.StatusAvailable},
			},
		}},
	}}, nil
}

// The per-device read projects the catalog against the retained declaration, so
// "what can I observe here" is answered from data with an exact reason.
func TestDeviceObservationsProjectsTheCatalogPerTransport(t *testing.T) {
	adapter := &observationFixture{Strategy: fakes.New("obs-fixture", strategy.StatusAvailable, strategy.CapScreenshot)}
	service := internal.New(strategyregistry.New(adapter))
	require.Len(t, service.Devices(context.Background()), 1)

	router := mux.NewRouter()
	Module(service).Mount(router)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/devices/obs-device/observations", nil))
	require.Equal(t, http.StatusOK, response.Code)

	var body struct {
		DeviceID   string `json:"device_id"`
		Transports []struct {
			Transport    string `json:"transport"`
			Status       string `json:"status"`
			Observations []struct {
				Modality    string `json:"modality"`
				Available   bool   `json:"available"`
				Reason      string `json:"reason"`
				Requirement string `json:"requirement"`
			} `json:"observations"`
		} `json:"transports"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
	require.Equal(t, "obs-device", body.DeviceID)
	require.Len(t, body.Transports, 1)
	require.Equal(t, "usb", body.Transports[0].Transport)

	status := map[string]struct {
		Modality    string `json:"modality"`
		Available   bool   `json:"available"`
		Reason      string `json:"reason"`
		Requirement string `json:"requirement"`
	}{}
	for _, o := range body.Transports[0].Observations {
		status[o.Modality] = o
	}
	require.True(t, status["screenshot"].Available)
	require.False(t, status["semantics"].Available)
	require.NotEmpty(t, status["semantics"].Reason)
	require.False(t, status["console"].Available)
	require.NotEmpty(t, status["console"].Reason)
}

// streamFixture declares a semantic tree and implements the semantic observer,
// so the live stream can be exercised end to end through the handler.
type streamFixture struct {
	*fakes.Strategy
}

func (f *streamFixture) Enumerate(context.Context) ([]strategy.Device, error) {
	return []strategy.Device{{
		ID: "stream-device", Name: "Stream Device", StrategyID: f.ID(), Transport: "usb",
		Health: strategy.StatusAvailable, ObservedAt: time.Now().UTC(), IdentityKey: "stream-device-identity",
		Transports: []strategy.DeviceTransport{{
			StrategyID: f.ID(), Name: "usb", Health: strategy.StatusAvailable,
			Capabilities: map[string]strategy.Capability{
				strategy.CapSemanticTree: {Name: strategy.CapSemanticTree, Status: strategy.StatusAvailable},
			},
		}},
	}}, nil
}

func (f *streamFixture) ObserveSemantics(context.Context) (strategy.SemanticSnapshot, error) {
	return strategy.SemanticSnapshot{
		Elements:   []strategy.SemanticElement{{ResourceID: "com.example:id/sign_in", Text: "Sign in", Clickable: true}},
		ObservedAt: time.Now().UTC(),
		Source:     "fixture",
	}, nil
}

func TestDeviceObservationStreamRejectsUnknownModality(t *testing.T) {
	router := mux.NewRouter()
	Module(internal.New(strategyregistry.New())).Mount(router)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/devices/stream-device/stream?modality=cdp", nil))
	require.Equal(t, http.StatusBadRequest, response.Code)
	require.Contains(t, response.Body.String(), "valid modalities")
}

func TestDeviceObservationStreamRefusesLogsWithoutPackage(t *testing.T) {
	router := mux.NewRouter()
	Module(internal.New(strategyregistry.New())).Mount(router)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/devices/stream-device/stream?modality=logs", nil))
	// The refusal precedes the streaming response, so the caller gets an honest
	// status instead of an empty stream.
	require.Equal(t, http.StatusBadRequest, response.Code)
	require.Contains(t, response.Body.String(), "package")
}

func TestDeviceObservationStreamEmitsSemanticsSnapshot(t *testing.T) {
	adapter := &streamFixture{Strategy: fakes.New("stream-fixture", strategy.StatusAvailable, strategy.CapSemanticTree)}
	service := internal.New(strategyregistry.New(adapter))
	require.NotEmpty(t, service.Devices(context.Background()))

	router := mux.NewRouter()
	Module(service).Mount(router)
	server := httptest.NewServer(router)
	defer server.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+"/api/v1/devices/stream-device/stream?modality=semantics&interval_ms=250", nil)
	require.NoError(t, err)
	response, err := server.Client().Do(request)
	require.NoError(t, err)
	defer response.Body.Close()
	require.Equal(t, http.StatusOK, response.StatusCode)
	require.Contains(t, response.Header.Get("Content-Type"), "text/event-stream")

	reader := bufio.NewReader(response.Body)
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatalf("read stream before an event arrived: %v", err)
		}
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		var event internal.ObservationEvent
		require.NoError(t, json.Unmarshal([]byte(strings.TrimSpace(strings.TrimPrefix(line, "data: "))), &event))
		require.Equal(t, "semantics", event.Modality)
		require.Equal(t, internal.ObservationKindSnapshot, event.Kind)
		require.Contains(t, string(event.Data), "sign_in")
		return
	}
}
