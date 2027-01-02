package evidence

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	deliveryramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
	"scenario-to-desktop-api/captures"
	"scenario-to-desktop-api/smoketest"
)

func TestCommitManifestPreservesFailedProofAndBlocksAcceptance(t *testing.T) {
	for _, expected := range []deliveryramp.GateDisposition{deliveryramp.GatePassed, deliveryramp.GateUnavailable, deliveryramp.GateFailed} {
		t.Run(string(expected), func(t *testing.T) {
			m := validManifest(deliveryramp.ProfileVisual, deliveryramp.StateFailed)
			file := filepath.Join(t.TempDir(), "recording.mp4")
			m.Artifacts[0].LocalPath = file
			for i := range m.Gates {
				if m.Gates[i].Name == deliveryramp.GateVisual {
					m.Gates[i].Disposition = expected
				}
			}
			err := commitManifest(m)
			want := deliveryramp.StatePassed
			if expected != deliveryramp.GatePassed {
				want = deliveryramp.StateFailed
				var gate *smoketest.EvidenceGateError
				if !errors.As(err, &gate) || gate.Name != deliveryramp.GateVisual || gate.Disposition != expected {
					t.Fatalf("missing required failure for %s: %v", expected, err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(file + ".manifest.json")
			if err != nil {
				t.Fatal(err)
			}
			var got deliveryramp.Manifest
			if err := json.Unmarshal(data, &got); err != nil || got.State != want {
				t.Fatalf("persisted state %q, want %q: %v", got.State, want, err)
			}
		})
	}
}

func TestCommitManifestRejectsMissingVisualGate(t *testing.T) {
	m := validManifest(deliveryramp.ProfileVisual, deliveryramp.StatePassed)
	file := filepath.Join(t.TempDir(), "recording.mp4")
	m.Artifacts[0].LocalPath = file
	m.Gates = m.Gates[:1]
	if commitManifest(m) == nil {
		t.Fatal("accepted a protocol-only manifest for a visual profile")
	}
	if _, err := os.Stat(file + ".manifest.json"); !os.IsNotExist(err) {
		t.Fatal("malformed manifest became visible")
	}
}

func TestReportOnlyAfterDurableLocalProof(t *testing.T) {
	for _, tc := range []struct {
		name               string
		visualOK, reportOK bool
	}{{"local failure", false, true}, {"report unavailable", true, false}, {"release", true, true}} {
		t.Run(tc.name, func(t *testing.T) {
			m := validManifest(deliveryramp.ProfileReleaseVisual, deliveryramp.StateFailed)
			if !tc.visualOK {
				for i := range m.Gates {
					if m.Gates[i].Name == deliveryramp.GateVisual {
						m.Gates[i].Disposition = deliveryramp.GateUnavailable
					}
				}
			}
			m.Artifacts[0].LocalPath = filepath.Join(t.TempDir(), "recording.mp4")
			read := func() deliveryramp.RunState {
				b, err := os.ReadFile(m.Artifacts[0].LocalPath + ".manifest.json")
				if err != nil {
					t.Fatal(err)
				}
				var proof deliveryramp.Manifest
				if err = json.Unmarshal(b, &proof); err != nil {
					t.Fatal(err)
				}
				return proof.State
			}
			calls := 0
			err := commitAndReport(m, nil, func(digest string, _ []captures.Capture) bool {
				calls++
				if read() != deliveryramp.StateFailed || digest != m.Provenance.ArtifactDigest {
					t.Fatal("report preceded durable evidence or changed package identity")
				}
				return tc.reportOK
			})
			if (tc.visualOK && calls != 1) || (!tc.visualOK && calls != 0) {
				t.Fatalf("unexpected reports %d", calls)
			}
			pass := tc.visualOK && tc.reportOK
			if (err == nil) != pass || (read() == deliveryramp.StatePassed) != pass {
				t.Fatalf("release gate mismatch: %v", err)
			}
		})
	}
}

func TestManifestRequiresExactCapturePair(t *testing.T) {
	items := []captures.Capture{{ID: "j", Type: captures.CaptureJourney}, {ID: "r", Type: captures.CaptureRecording}}
	if err := validateCapturePair(items, "j", "r"); err != nil {
		t.Fatal(err)
	}
	if validateCapturePair(items, "j", "other") == nil || validateCapturePair(append(items, items[0]), "j", "r") == nil {
		t.Fatal("ambiguous or stale evidence")
	}
}

func TestManifestAcceptsOnlyMeasuredLocalJourney(t *testing.T) {
	path := filepath.Join(t.TempDir(), "artifact")
	if err := os.WriteFile(path, []byte("local artifact"), 0600); err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(*smoketest.EvidenceManifestInput){
		"measured":           func(i *smoketest.EvidenceManifestInput) {},
		"no completion":      func(i *smoketest.EvidenceManifestInput) { i.CompletedAt = time.Time{} },
		"before run":         func(i *smoketest.EvidenceManifestInput) { i.Journey.CreatedAt = i.StartedAt.Add(-time.Second) },
		"different scenario": func(i *smoketest.EvidenceManifestInput) { i.Captures[0].ScenarioName = "different" },
		"foreign run":        func(i *smoketest.EvidenceManifestInput) { i.Journey.SmokeTestID = "foreign" },
		"wrong runner": func(i *smoketest.EvidenceManifestInput) {
			i.Platform = "windows-amd64"
			i.Journey.Platform = i.Platform
		},
		"retired recording": func(i *smoketest.EvidenceManifestInput) { i.Captures[1].VoidedAt = &i.CompletedAt },
	} {
		t.Run(name, func(t *testing.T) {
			in := privateJourney()
			start := in.Captures[0].CreatedAt.Add(-time.Minute)
			platform := runtime.GOOS + "-" + runtime.GOARCH
			input := smoketest.EvidenceManifestInput{ScenarioName: in.ScenarioName, RunID: in.RunID, ArtifactPath: path, Platform: platform, StartedAt: start, CompletedAt: in.Captures[1].CreatedAt,
				Captures: in.Captures, RecordingCaptureID: in.Captures[1].ID, JourneyCaptureID: in.Captures[0].ID,
				Journey: &deliveryramp.JourneyResult{SmokeTestID: in.RunID, ScenarioName: in.ScenarioName, Platform: platform, CreatedAt: start, CompletedAt: in.Captures[0].CreatedAt}}
			mutate(&input)
			_, _, _, _, _, err := prepareManifestInput(NewManifestWriter(&captures.Service{}), input)
			if (err == nil) != (name == "measured" && runtime.GOOS == "linux") {
				t.Fatalf("unexpected manifest input result: %v", err)
			}
		})
	}
}
func TestFailedWorkflowStillRetainsFailureManifest(t *testing.T) {
	m := validManifest(deliveryramp.ProfileVisual, deliveryramp.StateFailed)
	m.Timeline.WorkflowRequired = true
	m.Timeline.Workflow = nil
	path := filepath.Join(t.TempDir(), "private.mp4")
	m.Artifacts[0].LocalPath = path
	for i := range m.Gates {
		if m.Gates[i].Name == deliveryramp.GateJourney {
			m.Gates[i].Disposition = deliveryramp.GateFailed
		}
	}
	var failure *smoketest.EvidenceGateError
	if err := commitManifest(m); !errors.As(err, &failure) || failure.Name != deliveryramp.GateJourney {
		t.Fatalf("lost workflow error: %v", err)
	}
	data, err := os.ReadFile(path + ".manifest.json")
	var got deliveryramp.Manifest
	if err != nil || json.Unmarshal(data, &got) != nil || got.State != deliveryramp.StateFailed || !got.Timeline.WorkflowRequired {
		t.Fatalf("lost failed proof: %v", err)
	}
}
