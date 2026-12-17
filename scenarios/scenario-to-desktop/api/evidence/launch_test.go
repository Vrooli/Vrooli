package evidence

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	deliveryramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
	"scenario-to-desktop-api/smoketest"
)

func launchFixture(t *testing.T) (smoketest.EvidenceManifestInput, smoketest.PackagedLaunchSample) {
	t.Helper()
	observed := smoketest.LaunchAvailability{State: "available", Reason: "observed"}
	return smoketest.EvidenceManifestInput{
			RunID: "run-1", ScenarioName: "fixture", DemoTracePath: filepath.Join(t.TempDir(), "demo.json"),
			Journey: &deliveryramp.JourneyResult{
				Disposition: deliveryramp.DispositionPass,
				Steps:       []deliveryramp.JourneyStep{{Disposition: deliveryramp.StepPassed, Geometry: &deliveryramp.Geometry{Width: 1200, Height: 800}}},
			},
			ProtocolPassed: true, JourneyCaptureID: "journey-1", RecordingCaptureID: "recording-1",
		}, smoketest.PackagedLaunchSample{
			SchemaVersion: smoketest.PackagedLaunchSchemaVersion, SampleID: "run-1:demo", Scenario: "fixture", CapturedAt: time.Now(),
			Marks: []smoketest.PackagedLaunchMark{
				{Name: "process_spawn", Availability: observed},
				{Name: "first_window", ElapsedNs: 100_000_000, Availability: observed},
				{Name: "first_contentful_paint", ElapsedNs: 200_000_000, Availability: observed},
				{Name: "main_window_shown", ElapsedNs: 300_000_000, Availability: observed},
				{Name: "app_ready", ElapsedNs: 400_000_000, Availability: observed},
			},
		}
}

func writeLaunchFixture(t *testing.T, path string, value any) []byte {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	return data
}

func TestPackagedLaunchOneSnapshotDrivesVisualProofAndPersistence(t *testing.T) {
	input, sample := launchFixture(t)
	data := writeLaunchFixture(t, input.DemoTracePath, sample)
	manifest := validManifest(deliveryramp.ProfileVisual, deliveryramp.StateFailed)
	recording := filepath.Join(t.TempDir(), "recording.mp4")
	manifest.Artifacts[0].LocalPath = recording
	proof := appendPerformanceArtifacts(&manifest, input)
	// A source snapshot can disappear or be superseded before finalization.
	if err := os.Remove(input.DemoTracePath); err != nil {
		t.Fatal(err)
	}
	manifest.Gates = manifestGates(t.Context(), input, "", manifest.Profile, proof, true, true, manifest.Provenance.StartedAt, manifest.Provenance.CompletedAt)
	if err := commitManifest(manifest); err != nil {
		t.Fatal(err)
	}
	if len(manifest.Performance.TraceRefs) != 1 || len(manifest.Performance.DemoPhases) == 0 || len(manifest.Artifacts) != 2 {
		t.Fatalf("missing launch performance evidence: %+v", manifest.Performance)
	}
	artifact := manifest.Artifacts[1]
	persisted, err := os.ReadFile(artifact.LocalPath)
	if err != nil || artifact.Kind != "demo_packaged_launch" || artifact.Checksum != checksumBytes(data) || checksumBytes(persisted) != artifact.Checksum {
		t.Fatalf("launch artifact does not match the checked bytes: %+v, err=%v", artifact, err)
	}
}

func TestPackagedLaunchRequiresRealWindowAndMatchingDemo(t *testing.T) {
	for _, test := range []struct {
		name   string
		modify func(*smoketest.PackagedLaunchSample)
		want   deliveryramp.GateDisposition
	}{
		{"splash and renderer paint only", func(sample *smoketest.PackagedLaunchSample) { sample.Marks = sample.Marks[:3] }, deliveryramp.GateUnavailable},
		{"no app ready", func(sample *smoketest.PackagedLaunchSample) { sample.Marks = sample.Marks[:4] }, deliveryramp.GateUnavailable},
		{"explicitly unavailable", func(sample *smoketest.PackagedLaunchSample) { sample.Marks[4].Availability.State = "unavailable" }, deliveryramp.GateUnavailable},
		{"reversed", func(sample *smoketest.PackagedLaunchSample) { sample.Marks[4].ElapsedNs = 1 }, deliveryramp.GateFailed},
		{"wrong run", func(sample *smoketest.PackagedLaunchSample) { sample.SampleID = "other:demo" }, deliveryramp.GateUnavailable},
		{"wrong kind", func(sample *smoketest.PackagedLaunchSample) { sample.SampleID = "run-1:protocol" }, deliveryramp.GateUnavailable},
		{"wrong scenario", func(sample *smoketest.PackagedLaunchSample) { sample.Scenario = "other" }, deliveryramp.GateUnavailable},
		{"invalid duplicate", func(sample *smoketest.PackagedLaunchSample) { sample.Marks = append(sample.Marks, sample.Marks[4]) }, deliveryramp.GateUnavailable},
		{"unsupported schema", func(sample *smoketest.PackagedLaunchSample) { sample.SchemaVersion = "unknown" }, deliveryramp.GateUnavailable},
	} {
		t.Run(test.name, func(t *testing.T) {
			input, sample := launchFixture(t)
			test.modify(&sample)
			writeLaunchFixture(t, input.DemoTracePath, sample)
			proof := appendPerformanceArtifacts(&deliveryramp.Manifest{}, input)
			gate := proof.gate(input.Journey, true, time.Now(), time.Now())
			if gate.Disposition != test.want || gate.Reason == "" {
				t.Fatalf("visual gate = %+v, want %s", gate, test.want)
			}
		})
	}
}

func TestVisualLaunchRefusesGeometryAloneAndMissingFrames(t *testing.T) {
	input, sample := launchFixture(t)
	for _, path := range []string{"", input.DemoTracePath} {
		attempt := input
		attempt.DemoTracePath = path
		proof := appendPerformanceArtifacts(&deliveryramp.Manifest{}, attempt)
		if got := proof.gate(input.Journey, true, time.Now(), time.Now()); got.Disposition != deliveryramp.GateUnavailable {
			t.Fatalf("accepted usable geometry without a persisted trace: %+v", got)
		}
	}
	writeLaunchFixture(t, input.DemoTracePath, sample)
	proof := appendPerformanceArtifacts(&deliveryramp.Manifest{}, input)
	if got := proof.gate(input.Journey, false, time.Now(), time.Now()); got.Disposition != deliveryramp.GateFailed || !strings.Contains(got.Reason, "frames") {
		t.Fatal(got)
	}
	input.Journey.Steps[0].Geometry.Width = 0
	if got := proof.gate(input.Journey, true, time.Now(), time.Now()); got.Disposition != deliveryramp.GateFailed {
		t.Fatal(got)
	}
	input.Journey.Steps[0].Geometry.Width = 1200
	input.Journey.Steps[0].Disposition = deliveryramp.StepFailed
	if got := proof.gate(input.Journey, true, time.Now(), time.Now()); got.Disposition != deliveryramp.GateFailed {
		t.Fatal(got)
	}
}

func TestLegacyLaunchStillRequiresValidatedDemoEvents(t *testing.T) {
	input, _ := launchFixture(t)
	trace := smoketest.LaunchTrace{SchemaVersion: smoketest.LaunchTraceSchemaVersion, RunID: input.RunID + ":demo", RunKind: smoketest.LaunchRunDemo, StartedAt: time.Now()}
	for i, name := range []smoketest.LaunchEventName{
		smoketest.EventRecorderStarted, smoketest.EventDemoSpawn, smoketest.EventElectronReady,
		smoketest.EventSplashCreated, smoketest.EventSplashLoadCompleted, smoketest.EventSplashFirstPaint,
		smoketest.EventMainWindowCreated, smoketest.EventMainWindowLoad, smoketest.EventMainWindowShown, smoketest.EventAppReady,
	} {
		trace.Events = append(trace.Events, smoketest.LaunchEvent{Name: name, MonotonicNs: int64(i), Component: "fixture", Role: "shell", WallTime: time.Now()})
	}
	writeLaunchFixture(t, input.DemoTracePath, trace)
	proof := appendPerformanceArtifacts(&deliveryramp.Manifest{}, input)
	if got := proof.gate(input.Journey, true, time.Now(), time.Now()); got.Disposition != deliveryramp.GatePassed {
		t.Fatal(got)
	}
	trace.Events = trace.Events[:len(trace.Events)-1]
	writeLaunchFixture(t, input.DemoTracePath, trace)
	proof = appendPerformanceArtifacts(&deliveryramp.Manifest{}, input)
	if got := proof.gate(input.Journey, true, time.Now(), time.Now()); got.Disposition != deliveryramp.GateUnavailable {
		t.Fatal(got)
	}
}
