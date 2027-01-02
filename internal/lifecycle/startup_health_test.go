package lifecycle

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	apihealth "github.com/vrooli/api-core/health"
	"github.com/vrooli/vrooli/internal/scenario"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
)

func startupHealthItem(target string) scenario.Scenario {
	return scenario.Scenario{Slug: "alpha", Manifest: scenario.ServiceManifest{Lifecycle: scenario.Lifecycle{Health: &scenario.HealthConfig{
		Timeout: 25, Interval: 1,
		Checks: []scenario.HealthCheck{{Name: "api", Type: "http", Target: target, Critical: true}},
	}}}}
}

func TestStartupHealthWaitsForReadinessAndPersistsExactAcceptedSample(t *testing.T) {
	var probes atomic.Int32
	var buildIdentity string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		ready := probes.Add(1) >= 3
		_ = json.NewEncoder(w).Encode(apihealth.Response{Status: apihealth.StatusHealthy, Service: "alpha", Timestamp: time.Now().Format(time.RFC3339), Readiness: ready, BuildIdentity: buildIdentity, StartOperationID: "start-current"})
	}))
	defer server.Close()
	clock := newFakeAwaitClock()
	runner := &Runner{deps: lifecycleDeps{now: clock.Now, sleep: clock.Sleep}}
	item := startupHealthItem(server.URL)
	item.Path = t.TempDir()
	if err := os.MkdirAll(filepath.Join(item.Path, "api"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(item.Path, "api", "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var err error
	buildIdentity, err = scenarioBuildIdentity(item)
	if err != nil {
		t.Fatal(err)
	}
	// Bind the health sample to this selected source build and this exact start.
	status, snapshot, err := runner.waitForHealthSnapshot(t.Context(), item, map[string]string{buildIdentityEnv: buildIdentity, startOperationIDEnv: "start-current"})
	if err != nil || status != scenarioruntime.HealthStatusHealthy || snapshot.Readiness == nil || !*snapshot.Readiness || probes.Load() != 3 {
		t.Fatalf("startup accepted status=%s snapshot=%+v err=%v probes=%d", status, snapshot, err, probes.Load())
	}
	store := openWaitTestStore(t, t.TempDir())
	instance, err := store.CreateInstance(t.Context(), scenarioruntime.Instance{Scenario: "alpha", BuildIdentity: buildIdentity, StartOperationID: "start-current", Status: scenarioruntime.StatusStarting})
	if err != nil {
		t.Fatal(err)
	}
	session := runtimeRegistrySession{enabled: true, store: store, instance: instance}
	if err := session.recordHealth(t.Context(), item, snapshot); err != nil {
		t.Fatal(err)
	}
	if err := session.markRunning(t.Context(), item); err != nil {
		t.Fatal(err)
	}
	stored, err := store.GetHealthSnapshot(t.Context(), instance.InstanceID)
	if err != nil || stored.Readiness == nil || !*stored.Readiness || stored.ResponseJSON != snapshot.ResponseJSON || probes.Load() != 3 {
		t.Fatalf("recording changed accepted observation: %+v, %v, probes=%d", stored, err, probes.Load())
	}
	running, err := store.GetInstance(t.Context(), instance.InstanceID)
	if err != nil || running.Status != scenarioruntime.StatusRunning {
		t.Fatalf("matching candidate was not marked running: %+v %v", running, err)
	}
}

func TestSelectedLifecycleIdentityFlowsThroughApiCoreHealthToRunning(t *testing.T) {
	item := startupHealthItem("http://placeholder")
	item.Manifest.Components = map[string]scenario.Component{
		"api": {Build: scenario.ComponentBuild{Kind: "go_module", Dir: "api", SourceIdentitySymbol: "github.com/vrooli/vrooli/scenarios/device-control/api/internal/buildidentity.SourceIdentity"}},
	}
	item.Path = t.TempDir()
	if err := os.MkdirAll(filepath.Join(item.Path, "api"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(item.Path, "api", "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	const operationID = "startop-api-core-health-contract"
	runner := &Runner{Root: t.TempDir(), Home: t.TempDir(), deps: lifecycleDeps{now: time.Now, sleep: func(time.Duration) {}}}
	selected, err := runner.beginRuntimeRegistryStart(t.Context(), item, false, operationID)
	if err != nil {
		t.Fatalf("select lifecycle source identity: %v", err)
	}
	t.Cleanup(func() {
		if err := selected.close(); err != nil {
			t.Errorf("close lifecycle runtime registry: %v", err)
		}
	})
	buildIdentity := selected.instance.BuildIdentity
	if buildIdentity == "" || selected.instance.StartOperationID != operationID {
		t.Fatalf("lifecycle selection omitted build/start identity: %+v", selected.instance)
	}
	env := map[string]string{}
	selected.injectEnv(env)
	for name, value := range env {
		t.Setenv(name, value)
	}
	// Simulate the immutable -X value embedded into the selected API artifact.
	// The lifecycle-selected value is still carried separately by the process
	// environment, so both identities must independently agree.
	server := httptest.NewServer(apihealth.New("alpha").ArtifactBuildIdentity(buildIdentity).Handler())
	defer server.Close()
	item.Manifest.Lifecycle.Health.Checks[0].Target = server.URL

	probeItem := item
	probeItem.Manifest.Components = nil // this health-contract test uses the lifecycle handler, not a child-process double.
	status, snapshot, err := runner.waitForHealthSnapshot(t.Context(), probeItem, env)
	if err != nil || status != scenarioruntime.HealthStatusHealthy {
		t.Fatalf("actual api-core handler did not satisfy identity health: status=%q snapshot=%+v err=%v", status, snapshot, err)
	}
	if snapshot.BuildIdentity != buildIdentity || snapshot.StartOperationID != operationID {
		t.Fatalf("probe lost served lifecycle identity: build=%q start=%q", snapshot.BuildIdentity, snapshot.StartOperationID)
	}
	if snapshot.BuildIdentity != selected.instance.BuildIdentity || snapshot.StartOperationID != selected.instance.StartOperationID {
		t.Fatalf("served identity differs from exact lifecycle selection: selected=(%q,%q) served=(%q,%q)", selected.instance.BuildIdentity, selected.instance.StartOperationID, snapshot.BuildIdentity, snapshot.StartOperationID)
	}
	var servedArtifact struct {
		ArtifactBuildIdentity string `json:"artifact_build_identity"`
	}
	if err := json.Unmarshal([]byte(snapshot.ResponseJSON), &servedArtifact); err != nil || servedArtifact.ArtifactBuildIdentity != buildIdentity {
		t.Fatalf("served artifact fingerprint=%q err=%v, want %q", servedArtifact.ArtifactBuildIdentity, err, buildIdentity)
	}
	if err := selected.recordHealth(t.Context(), item, snapshot); err != nil {
		t.Fatal(err)
	}
	if err := selected.markRunning(t.Context(), item); err != nil {
		t.Fatalf("matching source and actual served identity did not promote: %v", err)
	}
	if selected.instance.Status != scenarioruntime.StatusRunning {
		t.Fatalf("selected lifecycle instance status=%q, want running", selected.instance.Status)
	}
}

func TestCandidateRejectsStaleEmbeddedArtifactIdentityDespiteMatchingLifecycleEnvironment(t *testing.T) {
	item := startupHealthItem("http://127.0.0.1/health")
	item.Manifest.Components = map[string]scenario.Component{
		"relay": {Build: scenario.ComponentBuild{Kind: "cargo", Dir: "api"}, Run: scenario.ComponentRun{ArtifactHealthCheck: "api"}},
	}
	item.Path = t.TempDir()
	if err := os.MkdirAll(filepath.Join(item.Path, "api"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(item.Path, "api", "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runner := &Runner{Root: t.TempDir(), Home: t.TempDir(), deps: lifecycleDeps{now: time.Now, sleep: func(time.Duration) {}}}
	selected, err := runner.beginRuntimeRegistryStart(t.Context(), item, false, "startop-artifact-identity")
	if err != nil {
		t.Fatalf("select candidate: %v", err)
	}
	t.Cleanup(func() {
		if err := selected.close(); err != nil {
			t.Errorf("close runtime registry: %v", err)
		}
	})
	ready := true
	body, err := json.Marshal(apihealth.Response{
		Status: apihealth.StatusHealthy, Service: item.Slug, Readiness: true,
		BuildIdentity: selected.instance.BuildIdentity, StartOperationID: selected.instance.StartOperationID,
		ArtifactBuildIdentity: "sha256:stale-binary-source",
	})
	if err != nil {
		t.Fatal(err)
	}
	snapshot := scenarioruntime.HealthSnapshot{
		InstanceID: selected.instance.InstanceID, Scenario: item.Slug,
		Status: scenarioruntime.HealthStatusHealthy, Readiness: &ready,
		BuildIdentity: selected.instance.BuildIdentity, StartOperationID: selected.instance.StartOperationID,
		ResponseJSON: string(body),
	}
	if err := selected.recordHealth(t.Context(), item, snapshot); err == nil || !strings.Contains(err.Error(), "served artifact identity") {
		t.Fatalf("stale embedded binary accepted despite matching env identity: %v", err)
	}
	if err := selected.markRunning(t.Context(), item); err == nil {
		t.Fatal("stale embedded artifact transitioned to running")
	}
	current, err := selected.store.GetInstance(t.Context(), selected.instance.InstanceID)
	if err != nil || current.Status != scenarioruntime.StatusStarting {
		t.Fatalf("stale artifact instance status=%q err=%v, want starting", current.Status, err)
	}
}

func TestCandidateIdentityAndReadinessMismatchCannotTransitionToRunning(t *testing.T) {
	tests := []struct {
		name            string
		retainedRelease bool
		mutate          func(*scenario.Scenario, *scenarioruntime.Instance, *scenarioruntime.HealthSnapshot) error
	}{
		{name: "missing selected source identity", mutate: func(_ *scenario.Scenario, instance *scenarioruntime.Instance, _ *scenarioruntime.HealthSnapshot) error {
			instance.BuildIdentity = ""
			return nil
		}},
		{name: "missing selected start operation", mutate: func(_ *scenario.Scenario, instance *scenarioruntime.Instance, _ *scenarioruntime.HealthSnapshot) error {
			instance.StartOperationID = ""
			return nil
		}},
		{name: "current source changed", mutate: func(item *scenario.Scenario, _ *scenarioruntime.Instance, _ *scenarioruntime.HealthSnapshot) error {
			return os.WriteFile(filepath.Join(item.Path, "api", "main.go"), []byte("package main\n// changed after selection\n"), 0o644)
		}},
		{name: "missing served identity", mutate: func(_ *scenario.Scenario, _ *scenarioruntime.Instance, snapshot *scenarioruntime.HealthSnapshot) error {
			snapshot.BuildIdentity = ""
			return nil
		}},
		{name: "stale served identity", mutate: func(_ *scenario.Scenario, _ *scenarioruntime.Instance, snapshot *scenarioruntime.HealthSnapshot) error {
			snapshot.BuildIdentity = "sha256:stale"
			return nil
		}},
		{name: "mismatched start operation", mutate: func(_ *scenario.Scenario, _ *scenarioruntime.Instance, snapshot *scenarioruntime.HealthSnapshot) error {
			snapshot.StartOperationID = "start-old"
			return nil
		}},
		{name: "mismatched release-selection operation", retainedRelease: true, mutate: func(_ *scenario.Scenario, _ *scenarioruntime.Instance, snapshot *scenarioruntime.HealthSnapshot) error {
			snapshot.RuntimeReleaseOperationID = "select-old"
			return nil
		}},
		{name: "missing readiness", mutate: func(_ *scenario.Scenario, _ *scenarioruntime.Instance, snapshot *scenarioruntime.HealthSnapshot) error {
			snapshot.Readiness = nil
			return nil
		}},
		{name: "negative readiness", mutate: func(_ *scenario.Scenario, _ *scenarioruntime.Instance, snapshot *scenarioruntime.HealthSnapshot) error {
			ready := false
			snapshot.Readiness = &ready
			return nil
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			item := startupHealthItem("http://127.0.0.1/health")
			if tt.retainedRelease {
				item.RetainedReleaseID = "release-current"
				item.RetainedBuildIdentity = "sha256:release-current"
			}
			item.Path = t.TempDir()
			if err := os.MkdirAll(filepath.Join(item.Path, "api"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(item.Path, "api", "main.go"), []byte("package main\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			selected, err := scenarioBuildIdentity(item)
			if err != nil {
				t.Fatal(err)
			}
			store := openWaitTestStore(t, t.TempDir())
			instanceSpec := scenarioruntime.Instance{Scenario: item.Slug, BuildIdentity: selected, StartOperationID: "start-current", Status: scenarioruntime.StatusStarting}
			if tt.retainedRelease {
				instanceSpec.RuntimeReleaseID = "release-current"
				instanceSpec.RuntimeReleaseOperationID = "select-current"
			}
			instance, err := store.CreateInstance(t.Context(), instanceSpec)
			if err != nil {
				t.Fatal(err)
			}
			ready := true
			snapshot := scenarioruntime.HealthSnapshot{Status: scenarioruntime.HealthStatusHealthy, Readiness: &ready, BuildIdentity: selected, StartOperationID: "start-current"}
			if tt.retainedRelease {
				snapshot.RuntimeReleaseID = "release-current"
				snapshot.RuntimeReleaseOperationID = "select-current"
			}
			if err := tt.mutate(&item, &instance, &snapshot); err != nil {
				t.Fatal(err)
			}
			session := runtimeRegistrySession{enabled: true, store: store, instance: instance}
			if err := session.recordHealth(t.Context(), item, snapshot); err == nil {
				t.Fatal("mismatched or incomplete candidate proof was accepted")
			}
			// Even if a caller proceeds after recordHealth reports an error, the
			// final registry transition independently re-reads and checks proof.
			if err := session.markRunning(t.Context(), item); err == nil {
				t.Fatal("candidate was marked running after proof mismatch")
			}
			current, err := store.GetInstance(t.Context(), instance.InstanceID)
			if err != nil || current.Status != scenarioruntime.StatusStarting {
				t.Fatalf("mismatched candidate status=%q err=%v, want starting", current.Status, err)
			}
		})
	}
}

func TestReusedHealthRefreshReplacesFilteredProfileSnapshot(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(apihealth.Response{Status: apihealth.StatusHealthy, Service: "alpha", Timestamp: time.Now().Format(time.RFC3339), Readiness: true})
	}))
	defer server.Close()
	home := t.TempDir()
	store := openWaitTestStore(t, home)
	instance, err := store.CreateInstance(t.Context(), scenarioruntime.Instance{Scenario: "alpha"})
	if err != nil {
		t.Fatal(err)
	}
	old := scenarioruntime.HealthSnapshot{InstanceID: instance.InstanceID, Scenario: "alpha", Status: scenarioruntime.HealthStatusDegraded, Error: "ui_endpoint: unresolved placeholder UI_PORT"}
	if _, err := store.UpsertHealthSnapshot(t.Context(), old); err != nil {
		t.Fatal(err)
	}
	item := startupHealthItem(server.URL)
	runner := &Runner{Home: home, deps: lifecycleDeps{now: time.Now, sleep: func(time.Duration) {}}}
	ports := map[string]int{}
	// The selected profile only declares an API check, so the observation no
	// longer includes the inactive UI endpoint that degraded the previous row.
	snapshot := runner.observeScenarioAvailability(t.Context(), item, ports, nil)
	if err := runner.recordReusedHealth(t.Context(), item, instance, snapshot); err != nil {
		t.Fatal(err)
	}
	stored, err := store.GetHealthSnapshot(t.Context(), instance.InstanceID)
	if err != nil || stored.Status != scenarioruntime.HealthStatusHealthy || stored.Error != "" {
		t.Fatalf("refreshed health snapshot = %+v, %v", stored, err)
	}
}

func TestStartupHealthCannotAcceptDegradedButNotReady(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"status":"degraded","service":"alpha","timestamp":"2026-11-06T20:10:35Z","readiness":false,"functional":{"healthy":false,"reason":"startup initializing: in_flight_runs"}}`))
	}))
	defer server.Close()
	clock := newFakeAwaitClock()
	runner := &Runner{deps: lifecycleDeps{now: clock.Now, sleep: clock.Sleep}}
	_, snapshot, err := runner.waitForHealthSnapshot(t.Context(), startupHealthItem(server.URL), nil)
	if err == nil || snapshot.Readiness == nil || *snapshot.Readiness || snapshot.Error == "" {
		t.Fatalf("not-ready startup accepted: %+v, %v", snapshot, err)
	}
}

func TestStartupHealthRejectsPriorReleaseResponder(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(apihealth.Response{
			Status: apihealth.StatusHealthy, Service: "browser", Timestamp: time.Now().Format(time.RFC3339), Readiness: true,
			BuildIdentity: "sha256:release-new", RuntimeReleaseID: "release-old",
			RuntimeReleaseOperationID: "select-old", StartOperationID: "start-old",
		})
	}))
	defer server.Close()
	runner := &Runner{deps: lifecycleDeps{now: time.Now, sleep: func(time.Duration) {}}}
	env := map[string]string{
		buildIdentityEnv:             "sha256:release-new",
		runtimeReleaseIDEnv:          "release-new",
		runtimeReleaseOperationIDEnv: "select-new",
		startOperationIDEnv:          "start-new",
	}
	if _, snapshot, err := runner.waitForHealthSnapshot(t.Context(), startupHealthItem(server.URL), env); err == nil {
		t.Fatalf("stale release health accepted: %+v", snapshot)
	} else if snapshot.RuntimeReleaseID != "release-old" || snapshot.StartOperationID != "start-old" {
		t.Fatalf("failure discarded actual responder identity: %+v", snapshot)
	}
}

func TestStartupHealthCancellationCannotBecomeDegradedSuccess(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(apihealth.Response{Status: apihealth.StatusDegraded, Service: "alpha", Timestamp: time.Now().Format(time.RFC3339), Readiness: true})
	}))
	defer server.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	clock := newFakeAwaitClock()
	runner := &Runner{deps: lifecycleDeps{now: clock.Now, sleep: func(d time.Duration) { clock.Sleep(d); cancel() }}}
	if _, _, err := runner.waitForHealthSnapshot(ctx, startupHealthItem(server.URL), nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled startup = %v", err)
	}
}

// Reuse can preserve availability without inventing an image-identity witness.
func TestServingReuseSeparatesLegacyAvailabilityFromStartupImageProof(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		serving    bool
	}{
		{"legacy HTML", "<html>ready</html>", true},
		{"partial healthy", `{"status":"healthy","readiness":true}`, true},
		{"partial not ready", `{"status":"healthy","readiness":false}`, false},
		{"partial unhealthy", `{"status":"unhealthy"}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(tc.body)) }))
			defer server.Close()
			clock := newFakeAwaitClock()
			runner := &Runner{deps: lifecycleDeps{now: clock.Now, sleep: clock.Sleep}}
			item := startupHealthItem(server.URL)
			view := registryRuntimeView{Authoritative: true, Instance: scenarioruntime.Instance{BuildIdentity: "sha256:prior-serving-image"}}
			if got := runner.isRegistryRuntimeServingHealthy(item, view); got != tc.serving {
				t.Fatalf("serving=%t want=%t", got, tc.serving)
			}
			// The exact same body cannot qualify a freshly launched expected image.
			_, snapshot, err := runner.waitForHealthSnapshot(t.Context(), item, map[string]string{buildIdentityEnv: view.Instance.BuildIdentity})
			if err == nil || snapshot.BuildIdentity != "" {
				t.Fatalf("legacy endpoint proved image: snapshot=%+v err=%v", snapshot, err)
			}
		})
	}
}

func TestColdLegacyAvailabilityCannotQualifyRegistryArtifactIdentity(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("<html>ready</html>")) }))
	defer server.Close()
	clock := newFakeAwaitClock()
	runner := &Runner{deps: lifecycleDeps{now: clock.Now, sleep: clock.Sleep}}
	item := startupHealthItem(server.URL)
	// The compatibility API is availability-only when no image was requested.
	status, observation, err := runner.waitForHealthSnapshot(t.Context(), item, nil)
	if err != nil || status != scenarioruntime.HealthStatusHealthy || observation.BuildIdentity != "" {
		t.Fatalf("legacy availability=%s %+v %v", status, observation, err)
	}
	store := openWaitTestStore(t, t.TempDir())
	instance, err := store.CreateInstance(t.Context(), scenarioruntime.Instance{Scenario: item.Slug, BuildIdentity: "sha256:cold-artifact"})
	if err != nil {
		t.Fatal(err)
	}
	session := runtimeRegistrySession{enabled: true, store: store, instance: instance}
	if err := session.recordHealth(t.Context(), item, observation); err == nil {
		t.Fatal("unproved cold image accepted")
	}
	stored, err := store.GetHealthSnapshot(t.Context(), instance.InstanceID)
	if err != nil || stored.BuildIdentity != "" || stored.Status != scenarioruntime.HealthStatusHealthy {
		t.Fatalf("availability/identity observation fabricated: %+v %v", stored, err)
	}
}
