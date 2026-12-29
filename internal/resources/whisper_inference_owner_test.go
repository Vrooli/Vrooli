package resources

import (
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/vrooli/cli-core/cliutil"
	manifestpkg "github.com/vrooli/vrooli/internal/resources/manifest"
	"github.com/vrooli/vrooli/packages/capacity/activityedge"
)

func TestWhisperInferenceOwnerRequiresExactBridgeRoute(t *testing.T) {
	network := &activityEdgeNamespace{SocketPath: "/tmp/bridge.sock", UpstreamPort: 18090}
	base := []string{"resource-whisper", "upstream-bridge", "--socket", network.SocketPath,
		"--upstream", "127.0.0.1:18090", "--peer-pid", "73", "--parent-pid", "10"}
	if !activityBridgeArgumentsMatch(base, 73, network) {
		t.Fatal("exact managed bridge route rejected")
	}
	for index, value := range map[int]string{1: "activity-edge", 3: "/tmp/other.sock", 5: "127.0.0.1:18091", 7: "74"} {
		bad := append([]string(nil), base...)
		bad[index] = value
		if activityBridgeArgumentsMatch(bad, 73, network) {
			t.Errorf("incorrect bridge argument accepted at index %d", index)
		}
	}
}

func TestManagedWhisperStatusRequiresCurrentInferenceOwner(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("managed Whisper inference owner is Linux-specific")
	}
	dir := t.TempDir()
	resolver := resolveCompanionDir
	resolveCompanionDir = func(string) (string, error) { return dir, nil }
	t.Cleanup(func() { resolveCompanionDir = resolver })
	ownerPath := filepath.Join(dir, activityedge.WhisperInferenceOwnerFile)
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer backend.Close()
	manifest := ResourceManifest{
		Name:            "whisper",
		ActivityNetwork: &manifestpkg.ResourceActivityNetwork{},
		HealthChecks:    []manifestpkg.ResourceHealthCheck{{Type: "http", Target: backend.URL, TimeoutSeconds: 2}},
	}
	controller := NewController(dir, dir)
	driver := managedServiceDriver{}
	state := ManagedServiceState{
		PID: os.Getpid(), Incarnation: "incarnation", OwnershipTokenHash: "token hash",
		ArtifactSHA256: strings.Repeat("a", 64),
		SelectedData:   &ManagedLaunchData{Name: "small-model", SHA256: strings.Repeat("b", 64)},
	}
	binding, err := cliutil.ObserveProcessBinding(state.PID)
	if err != nil {
		t.Fatal(err)
	}
	current := activityedge.WhisperInferenceOwner{
		Generation: managedLaunchDataGeneration(state), RuntimeSHA256: state.ArtifactSHA256,
		ModelSHA256: state.SelectedData.SHA256, Owner: binding, Bridge: binding, Worker: binding,
		Port: backend.Listener.Addr().(*net.TCPAddr).Port,
	}
	write := func(record activityedge.WhisperInferenceOwner) {
		t.Helper()
		if err := activityedge.WriteWhisperInferenceOwner(ownerPath, record); err != nil {
			t.Fatal(err)
		}
	}
	assertServing := func(state ManagedServiceState, serving bool) {
		t.Helper()
		status, err := driver.withRunningHealth(t.Context(), controller, Status{}, manifest, state, false)
		if err != nil || !status.Running || status.Serving == nil || *status.Serving != serving ||
			status.Healthy == nil || *status.Healthy != serving {
			t.Fatalf("running status = %+v, err = %v, want serving=%t", status, err, serving)
		}
		if !serving && (status.StatusCode != StatusCodeUnavailable || status.ProbeError == "") {
			t.Fatalf("unavailable status lacks owner diagnostic: %+v", status)
		}
	}

	legacy := state
	legacy.SelectedData = nil
	assertServing(legacy, true)
	assertServing(state, false)
	write(activityedge.WhisperInferenceOwner{Generation: current.Generation, Pending: true})
	assertServing(state, false)
	write(current)
	assertServing(state, true)
	stale := current
	stale.Generation = strings.Repeat("c", 64)
	write(stale)
	assertServing(state, false)
	write(current)
	assertServing(state, true)
}
