package evidence

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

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
