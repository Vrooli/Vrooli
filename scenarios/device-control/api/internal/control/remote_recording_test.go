package control

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	devicedomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

// syntheticMP4 renders a short clip so a routed recording has real bytes to
// verify. It skips when ffmpeg is unavailable, matching the local recording
// tests.
func syntheticMP4(t *testing.T) []byte {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg is required for video evidence")
	}
	path := filepath.Join(t.TempDir(), "recording.mp4")
	out, err := exec.Command("ffmpeg", "-y", "-loglevel", "error", "-f", "lavfi", "-i", "color=c=blue:s=32x32:r=10:d=1", "-c:v", "libx264", "-t", "1", path).CombinedOutput()
	if err != nil {
		t.Fatalf("render synthetic clip: %v (%s)", err, out)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read synthetic clip: %v", err)
	}
	return data
}

// Capture routes a recording for a device reachable only through a trusted node
// and persists the fetched clip as local video evidence.
func TestCaptureRoutesRemoteRecording(t *testing.T) {
	clip := syntheticMP4(t)
	service, err := NewWithDB(strategyregistry.New(fakes.New("phone-1", strategy.StatusAvailable, strategy.CapScreenRecording)), nil, evidenceRoots(t))
	if err != nil {
		t.Fatalf("service: %v", err)
	}
	service.devices.UpsertIdentity(devicedomain.Record{ID: "phone-1", Kind: "desktop", HostNodeID: "mac-mini", Serial: "serial-1"})
	dispatcher := &capturingDispatch{run: FleetRun{ID: "run-1", NodeID: "mac-mini", ExitCode: 0, ArtifactRefs: []string{"bridge://run/run-1/recording.mp4"}}}
	service.SetFleetDispatch(dispatcher)
	service.SetBridgeDeviceLeases(&stubLeases{})
	service.SetBridgeArtifacts(&stubArtifacts{art: FleetArtifact{RunID: "run-1", Name: "recording.mp4", MediaType: "video/mp4", Data: clip}})

	result, err := service.Capture(context.Background(), CaptureRequest{Device: "phone-1", Kind: "recording", Seconds: 2, Actor: "cli", Wake: true})
	if err != nil {
		t.Fatalf("capture: %v", err)
	}
	if result.Disposition != "passed" || len(result.Evidence) != 1 {
		t.Fatalf("result = %+v, want a passed recording with one evidence reference", result)
	}
	if result.Evidence[0].Kind != "video" || result.Evidence[0].Producer != "device-control@mac-mini" {
		t.Fatalf("evidence = %+v, want a remote video reference", result.Evidence[0])
	}
	if dispatcher.got.Verb != "device record" || len(dispatcher.got.Args) != 3 || dispatcher.got.Args[0] != "serial-1" || dispatcher.got.Args[1] != "--seconds" || dispatcher.got.Args[2] != "2" {
		t.Fatalf("job = %+v, want the serial-named two-second recording", dispatcher.got)
	}
}
