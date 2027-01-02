package validationcatalog

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	validationmatrix "github.com/vrooli/vrooli/packages/delivery-ramp-go/validationmatrix"
)

type staticResolver string

func (r staticResolver) ResolveScenarioURLDefault(context.Context, string) (string, error) {
	return string(r), nil
}

func TestResolveMapsProviderOwnedJourneyCatalog(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/validation/catalog" || r.URL.Query().Get("scenario") != "sample" {
			t.Fatalf("unexpected catalog request: %s", r.URL.String())
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"journeys":[{"journey_id":"sample/bas/cases/login.json","display_name":"Login","source_path":"bas/cases/login.json","execution_mode":"observer","required":true,"category":"existing-browser-case","requirements":["auth"],"estimated_duration_seconds":12,"safety":{"mutating":false,"requires_isolation":false,"requires_confirmation":false}}]}`))
	}))
	defer server.Close()

	catalog, err := NewClient(staticResolver(server.URL), server.Client()).Resolve(context.Background(), "sample")
	if err != nil {
		t.Fatal(err)
	}
	if len(catalog.Journeys) != 2 || catalog.Journeys[0].JourneyID != "sample/bas/cases/login.json" || catalog.Journeys[0].Safety.Mutating {
		t.Fatalf("unexpected catalog: %+v", catalog)
	}
	platform := catalog.Journeys[1]
	if platform.JourneyID != "desktop-smoke" || platform.ExecutionMode != "platform" || !platform.Required || platform.SourcePath != "" {
		t.Fatalf("desktop smoke must be a generic required platform journey without a provider source path: %+v", platform)
	}
	selection, err := (validationmatrix.MatrixSelection{
		ScenarioName: "sample",
		Journeys:     []validationmatrix.JourneySelection{{JourneyID: "desktop-smoke", Required: true}},
	}).WithCatalog(context.Background(), NewClient(staticResolver(server.URL), server.Client()))
	if err != nil {
		t.Fatalf("platform journey should be accepted by the shared catalog contract: %v", err)
	}
	if len(selection.Journeys) != 1 || selection.Journeys[0].ExecutionMode != "platform" {
		t.Fatalf("platform selection did not resolve to the generic catalog entry: %+v", selection.Journeys)
	}
}

func TestDesktopSmokeCatalogEntryDoesNotReplaceProviderEntry(t *testing.T) {
	journeys := []validationmatrix.JourneySelection{{
		JourneyID: "desktop-smoke", DisplayName: "Provider-owned custom smoke", SourcePath: "custom/smoke.json", ExecutionMode: "observer",
	}}
	merged := withDesktopSmokeJourney(journeys)
	if len(merged) != 1 || merged[0].DisplayName != "Provider-owned custom smoke" || merged[0].ExecutionMode != "observer" {
		t.Fatalf("provider-owned catalog entry must win over platform default: %+v", merged)
	}
	if len(journeys) != 1 {
		t.Fatalf("catalog merge mutated the provider snapshot: %+v", journeys)
	}
}

func TestPackagedWebConsoleMonetizationJourneyIsRegisteredOnlyForWebConsole(t *testing.T) {
	journeys := []validationmatrix.JourneySelection{{JourneyID: "existing", DisplayName: "Existing provider journey"}}
	webConsole := withPackagedWebConsoleMonetizationJourney("web-console", journeys)
	if len(webConsole) != 2 || webConsole[1].JourneyID != "web-console:sp1/packaged-metered-ai" || webConsole[1].ExecutionMode != "s2d-packaged-fixture" || webConsole[1].SourcePath == "" {
		t.Fatalf("Web Console packaged monetization journey was not registered with its runnable fixture: %+v", webConsole)
	}
	if len(journeys) != 1 {
		t.Fatalf("Web Console catalog registration mutated the provider snapshot: %+v", journeys)
	}
	other := withPackagedWebConsoleMonetizationJourney("device-control", journeys)
	if len(other) != 1 {
		t.Fatalf("Web Console-specific fixture leaked into another scenario catalog: %+v", other)
	}
	selection, err := (validationmatrix.MatrixSelection{
		ScenarioName: "web-console",
		Journeys:     []validationmatrix.JourneySelection{{JourneyID: "web-console:sp1/packaged-metered-ai", Required: true}},
	}).WithCatalog(context.Background(), staticCatalog{journeys: webConsole})
	if err != nil {
		t.Fatalf("registered packaged Web Console journey was rejected by matrix selection: %v", err)
	}
	if len(selection.Journeys) != 1 || selection.Journeys[0].ExecutionMode != "s2d-packaged-fixture" {
		t.Fatalf("selected Web Console journey did not resolve to the packaged fixture: %+v", selection.Journeys)
	}
}

func TestPackagedWebConsoleJourneyReplacesStaleProviderPathForOwnedID(t *testing.T) {
	journeys := []validationmatrix.JourneySelection{{
		JourneyID: "web-console:sp1/packaged-metered-ai", DisplayName: "Stale provider copy",
		SourcePath: "scenarios/web-console/api:TestWebConsolePackagedMonetizationJourney", ExecutionMode: "provider",
	}}
	merged := withPackagedWebConsoleMonetizationJourney("web-console", journeys)
	if len(merged) != 1 || merged[0].SourcePath != "scenarios/web-console/api:TestWebConsolePackagedMeteringRefusal" || merged[0].ExecutionMode != "s2d-packaged-fixture" {
		t.Fatalf("S2D-owned packaged journey kept stale provider provenance: %+v", merged)
	}
	if journeys[0].SourcePath != "scenarios/web-console/api:TestWebConsolePackagedMonetizationJourney" {
		t.Fatalf("catalog merge mutated provider snapshot: %+v", journeys)
	}
}

type staticCatalog struct {
	journeys []validationmatrix.JourneySelection
}

func (c staticCatalog) Resolve(context.Context, string) (validationmatrix.CatalogSnapshot, error) {
	return validationmatrix.CatalogSnapshot{Journeys: c.journeys}, nil
}

func TestResolveFailsClosedOnProviderError(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	defer server.Close()
	_, err := NewClient(staticResolver(server.URL), server.Client()).Resolve(context.Background(), "sample")
	if err == nil {
		t.Fatal("expected catalog provider error")
	}
}

var _ validationmatrix.CatalogResolver = (*Client)(nil)

func stallCatalogRequest(ctx context.Context, delay time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(delay):
	}
}

func TestResolveBoundsStalledHTTPUnderBackground(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		stallCatalogRequest(r.Context(), 500*time.Millisecond)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"journeys":[]}`))
	}))
	defer server.Close()
	client := NewClient(staticResolver(server.URL), server.Client())
	client.requestTimeout = 30 * time.Millisecond
	started := time.Now()
	if _, err := client.Resolve(context.Background(), "sample"); err == nil {
		t.Fatal("expected stalled catalog request to fail")
	}
	if elapsed := time.Since(started); elapsed > 250*time.Millisecond {
		t.Fatalf("stalled catalog request blocked for %s, want bounded operation timeout", elapsed)
	}
}

type blockingResolver struct{}

func (blockingResolver) ResolveScenarioURLDefault(ctx context.Context, _ string) (string, error) {
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case <-time.After(500 * time.Millisecond):
		return "http://127.0.0.1:1", nil
	}
}

func TestResolveBoundsStalledDiscoveryUnderBackground(t *testing.T) {
	client := NewClient(blockingResolver{}, nil)
	client.requestTimeout = 30 * time.Millisecond
	started := time.Now()
	if _, err := client.Resolve(context.Background(), "sample"); err == nil {
		t.Fatal("expected stalled discovery to fail")
	}
	if elapsed := time.Since(started); elapsed > 250*time.Millisecond {
		t.Fatalf("stalled discovery blocked for %s, want bounded operation timeout", elapsed)
	}
}

func TestResolveHonorsCallerCancellation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		stallCatalogRequest(r.Context(), 500*time.Millisecond)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"journeys":[]}`))
	}))
	defer server.Close()
	client := NewClient(staticResolver(server.URL), server.Client())
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(30*time.Millisecond, cancel)
	started := time.Now()
	if _, err := client.Resolve(ctx, "sample"); err == nil {
		t.Fatal("expected cancelled catalog request to fail")
	}
	if elapsed := time.Since(started); elapsed > 250*time.Millisecond {
		t.Fatalf("caller cancellation took %s, want prompt return", elapsed)
	}
}

func TestResolveAcceptsSlowLegitimateCatalogResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		stallCatalogRequest(r.Context(), 60*time.Millisecond)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"journeys":[]}`))
	}))
	defer server.Close()
	client := NewClient(staticResolver(server.URL), server.Client())
	client.requestTimeout = time.Second
	catalog, err := client.Resolve(context.Background(), "sample")
	if err != nil {
		t.Fatalf("slow legitimate catalog response failed: %v", err)
	}
	if len(catalog.Journeys) != 1 || catalog.Journeys[0].JourneyID != "desktop-smoke" {
		t.Fatalf("catalog = %+v, want desktop smoke journey", catalog.Journeys)
	}
}

type countingTransport struct {
	base  http.RoundTripper
	calls int
}

func (t *countingTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	t.calls++
	return t.base.RoundTrip(request)
}

func TestResolveUsesInjectedClientAndHonorsItsTimeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		stallCatalogRequest(r.Context(), 500*time.Millisecond)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"journeys":[]}`))
	}))
	defer server.Close()
	base := server.Client().Transport
	if base == nil {
		base = http.DefaultTransport
	}
	transport := &countingTransport{base: base}
	injected := &http.Client{Transport: transport, Timeout: 30 * time.Millisecond}
	client := NewClient(staticResolver(server.URL), injected)
	started := time.Now()
	if _, err := client.Resolve(context.Background(), "sample"); err == nil {
		t.Fatal("expected injected client timeout to fail stalled request")
	}
	if elapsed := time.Since(started); elapsed > 250*time.Millisecond {
		t.Fatalf("injected client timeout took %s, want prompt return", elapsed)
	}
	if transport.calls != 1 {
		t.Fatalf("injected client calls = %d, want 1", transport.calls)
	}
}

func TestResolveOwnedTransportBoundsStalledHTTPUnderBackground(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		stallCatalogRequest(r.Context(), 500*time.Millisecond)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"journeys":[]}`))
	}))
	defer server.Close()
	client := NewClient(staticResolver(server.URL), nil)
	client.requestTimeout = 30 * time.Millisecond
	started := time.Now()
	if _, err := client.Resolve(context.Background(), "sample"); err == nil {
		t.Fatal("expected stalled catalog request on owned transport to fail")
	}
	if elapsed := time.Since(started); elapsed > 250*time.Millisecond {
		t.Fatalf("owned catalog request blocked for %s, want bounded operation timeout", elapsed)
	}
}
