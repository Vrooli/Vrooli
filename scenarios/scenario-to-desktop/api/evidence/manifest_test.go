package evidence

import (
	"testing"
	"time"

	deliveryramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
	"scenario-to-desktop-api/smoketest"
)

func TestManifestGatesUseIndependentSignals(t *testing.T) {
	now := time.Now().UTC()
	steps := []deliveryramp.JourneyStep{{Disposition: deliveryramp.StepPassed, Geometry: &deliveryramp.Geometry{Width: 640, Height: 480}}}
	journey := &deliveryramp.JourneyResult{Disposition: deliveryramp.DispositionPass, Steps: steps}
	cases := []struct {
		name      string
		input     smoketest.EvidenceManifestInput
		recording bool
		want      map[deliveryramp.GateName]deliveryramp.GateDisposition
	}{
		{"protocol failure", smoketest.EvidenceManifestInput{ProtocolPassed: false, Journey: journey, JourneyCaptureID: "j", RecordingCaptureID: "r"}, true, map[deliveryramp.GateName]deliveryramp.GateDisposition{deliveryramp.GateProtocol: deliveryramp.GateFailed, deliveryramp.GateVisual: deliveryramp.GatePassed}},
		{"journey failure does not fail visual", smoketest.EvidenceManifestInput{ProtocolPassed: true, Journey: &deliveryramp.JourneyResult{Disposition: deliveryramp.DispositionFailed, Steps: steps}, JourneyCaptureID: "j", RecordingCaptureID: "r"}, true, map[deliveryramp.GateName]deliveryramp.GateDisposition{deliveryramp.GateVisual: deliveryramp.GatePassed, deliveryramp.GateJourney: deliveryramp.GateFailed}},
		{"recording failure", smoketest.EvidenceManifestInput{ProtocolPassed: true, Journey: journey, JourneyCaptureID: "j", RecordingCaptureID: "r"}, false, map[deliveryramp.GateName]deliveryramp.GateDisposition{deliveryramp.GateCapture: deliveryramp.GateFailed, deliveryramp.GateVisual: deliveryramp.GateFailed}},
		{"persistence failure", smoketest.EvidenceManifestInput{ProtocolPassed: true, Journey: journey, JourneyCaptureID: "", RecordingCaptureID: "r"}, true, map[deliveryramp.GateName]deliveryramp.GateDisposition{deliveryramp.GatePersistence: deliveryramp.GateFailed}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, gate := range manifestGates(t.Context(), tc.input, "", deliveryramp.ProfileVisual, demoLaunchProof{observed: true}, tc.recording, true, now, now.Add(time.Second)) {
				if want, ok := tc.want[gate.Name]; ok && gate.Disposition != want {
					t.Fatalf("%s=%s want %s", gate.Name, gate.Disposition, want)
				}
			}
		})
	}
}
