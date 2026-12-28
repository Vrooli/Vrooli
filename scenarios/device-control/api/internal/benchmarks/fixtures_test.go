package benchmarks

import (
	"context"
	"image"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	internalflows "github.com/vrooli/vrooli/scenarios/device-control/api/internal/flows"
)

type fixtureBrowserSession struct {
	mu       sync.Mutex
	deviceID string
	address  string
	closed   bool
}

func (s *fixtureBrowserSession) DeviceID() string { return s.deviceID }
func (s *fixtureBrowserSession) Navigate(_ context.Context, address string) error {
	s.mu.Lock()
	s.address = address
	s.mu.Unlock()
	return nil
}
func (s *fixtureBrowserSession) Click(context.Context, float64, float64) error { return nil }
func (s *fixtureBrowserSession) Text(context.Context, string) error            { return nil }
func (s *fixtureBrowserSession) Key(context.Context, string) error             { return nil }
func (s *fixtureBrowserSession) Frame(context.Context) (image.Image, error) {
	return image.NewRGBA(image.Rect(0, 0, 800, 600)), nil
}
func (s *fixtureBrowserSession) Close(context.Context) error {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	return nil
}

func TestDeclaredBrowserFixturePageIsServedFromCatalog(t *testing.T) {
	catalog, err := LoadCatalog("")
	require.NoError(t, err)
	benchmark, ok := catalog.Benchmark("rich-browser-planner-quality")
	require.True(t, ok)
	require.NotNil(t, benchmark.Architecture)
	require.Equal(t, "rich-browser", benchmark.Architecture.Fixture)
	require.Len(t, benchmark.Architecture.Cases, 10)
	body, ok := architectureFixtureHTML(benchmark.Architecture.Fixture)
	require.True(t, ok)
	require.Contains(t, string(body), "Save changes")
	require.Contains(t, string(body), "Enable dark mode")
	require.Contains(t, string(body), "Search notes")
	require.Contains(t, string(body), `role="option"`)
	require.Contains(t, string(body), `aria-selected="true"`)
	require.Contains(t, string(body), "Team workspace")
	require.Contains(t, string(body), "aria-selected")
	require.Contains(t, string(body), "Outcome: none")
	require.Contains(t, string(body), "saved with note")
	require.False(t, validArchitectureFixtureName("../catalog"))
	_, ok = architectureFixtureHTML("missing")
	require.False(t, ok)

	router := mux.NewRouter()
	PlaygroundModule(catalog, NewPlaygroundOracle()).Mount(router)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/benchmarks/playground/fixture/rich-browser", nil))
	require.Equal(t, http.StatusOK, recorder.Code)
	require.Contains(t, recorder.Body.String(), "Status: idle")
	require.Contains(t, recorder.Header().Get("Content-Security-Policy"), "script-src 'unsafe-inline'")

	missing := httptest.NewRecorder()
	router.ServeHTTP(missing, httptest.NewRequest(http.MethodGet, "/benchmarks/playground/fixture/not-declared", nil))
	require.Equal(t, http.StatusNotFound, missing.Code)
}

func TestArchitectureFixtureRunnerOpensAndRetiresManagedBrowser(t *testing.T) {
	const fixtureDevice = "browser:11111111-1111-4111-8111-111111111111"
	benchmark := architectureBenchmark("rich-browser-planner-quality", ArchitectureSpec{
		Harness: ArchitectureHarnessPlannerQuality, Fixture: "rich-browser", Steps: 2, Channels: []string{"state", "semantics"},
		Cases: []PlannerQualityCase{{ID: "settle", Goal: "Wait for the screen to settle.", ExpectStepKind: "wait"}},
	})
	backend := newFakeLiveBackend()
	backend.devices = append(backend.devices, control.Device{ID: fixtureDevice, Name: "Fixture Browser", Status: "available", Health: "available"})
	backend.plannerPlans = map[string]internalflows.AgentPlan{"Wait for the screen to settle.": {StepKind: "wait"}}
	session := &fixtureBrowserSession{deviceID: fixtureDevice}
	runner := &ArchitectureRunner{
		LiveSessions: backend, Browser: fakeBrowserFactory{session: session},
		BaseURL: "http://fixture.local/", Owner: "operator",
	}
	controller := ControllerSpec{ID: "fixture", Kind: ControllerArchitectureHarness, Options: map[string]any{"transport": "live-session"}}
	require.NoError(t, runner.Gate(context.Background(), benchmark, controller))

	result, err := runner.Execute(context.Background(), TrialSpec{
		ExperimentID: "exp-fixture", Benchmark: benchmark, Controller: controller,
		Trial: 1, Seed: 5, Timeout: 5 * time.Second,
	})
	require.NoError(t, err)
	require.True(t, result.Success, result.Reason)
	require.Equal(t, "http://fixture.local/benchmarks/playground/fixture/rich-browser", session.address)
	require.True(t, session.closed, "fixture browser target must be retired after the trial")
	require.Equal(t, fixtureDevice, result.Evidence["device_id"])

	require.ErrorContains(t, (&ArchitectureRunner{LiveSessions: backend}).Gate(context.Background(), benchmark, controller), "requires a managed browser")
	noBase := &ArchitectureRunner{LiveSessions: backend, Browser: fakeBrowserFactory{session: &fixtureBrowserSession{deviceID: fixtureDevice}}}
	require.ErrorContains(t, noBase.Gate(context.Background(), benchmark, controller), "requires the API base URL")
	inProcess := ControllerSpec{ID: "fixture", Kind: ControllerArchitectureHarness, Options: map[string]any{"transport": "in-process"}}
	require.ErrorContains(t, runner.Gate(context.Background(), benchmark, inProcess), "requires transport=live-session")
}
