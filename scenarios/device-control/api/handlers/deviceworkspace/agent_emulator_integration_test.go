package deviceworkspace

import (
	"bytes"
	"context"
	"encoding/json"
	"image/png"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/provenance"
	"github.com/vrooli/cli-core/cliutil"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/androidadb"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

// This opt-in proof uses a private ADB server, empty HOME and real temporary
// guest. The only substitute is the local authority's active-run assertion.
func TestOrdinaryAgentAgainstIsolatedAndroid(t *testing.T) {
	sdk := os.Getenv("DEVICE_CONTROL_TEST_ANDROID_SDK_ROOT")
	cli := os.Getenv("DEVICE_CONTROL_TEST_AGENT_CLI")
	if sdk == "" || cli == "" {
		t.Skip("requires explicit Android SDK and freshly built Device Control and resource CLIs")
	}
	root := t.TempDir()
	for key, value := range map[string]string{
		"HOME": root, "TMPDIR": root, "JAVA_HOME": filepath.Join(sdk, "toolchains/jdk-17"),
		"PATH":             filepath.Dir(cli) + ":" + filepath.Join(sdk, "platform-tools") + ":" + filepath.Join(sdk, "toolchains/jdk-17/bin") + ":/usr/bin:/bin",
		"ANDROID_SDK_ROOT": sdk, "ANDROID_ADB_SERVER_ADDRESS": "", "ADB_SERVER_SOCKET": "", "ANDROID_SERIAL": "",
		"ANDROID_AVD_HOME": filepath.Join(root, "avd"), "ANDROID_EMULATOR_HOME": filepath.Join(root, ".android"), "ADB_LOCAL_TRANSPORT_MAX_PORT": "5553",
		"ANDROID_EMULATOR_CONSOLE_PORT": "5668",
	} {
		t.Setenv(key, value)
		if value == "" {
			require.NoError(t, os.Unsetenv(key))
		}
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	require.NoError(t, err)
	port := strconv.Itoa(listener.Addr().(*net.TCPAddr).Port)
	require.NoError(t, listener.Close())
	t.Setenv("ANDROID_ADB_SERVER_PORT", port)
	adb := func(args ...string) ([]byte, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		return exec.CommandContext(ctx, filepath.Join(sdk, "platform-tools/adb"), args...).CombinedOutput()
	}
	output, err := adb("--one-device", "no-physical-device-"+uuid.NewString(), "start-server")
	require.NoError(t, err, string(output))
	defer func() { _, err := adb("kill-server"); require.NoError(t, err) }()

	first, other := uuid.NewString(), uuid.NewString()
	expiry := time.Now().Add(20 * time.Minute).Unix()
	am := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Token string `json:"token"`
		}
		if r.URL.Path != provenance.VerifyPath || json.NewDecoder(r.Body).Decode(&request) != nil || (request.Token != first && request.Token != other) {
			w.WriteHeader(401)
			return
		}
		_ = json.NewEncoder(w).Encode(cliutil.VerifyResult{Valid: true, RunStatus: "running", Claims: &cliutil.VerifiedClaims{RunID: request.Token, Subject: "fixture-owner", ExpiresAt: expiry}})
	}))
	defer am.Close()
	service := control.New(registry.New(androidadb.New()))
	defer service.QuiesceObservers(context.Background())
	authority := AgentManagerAuthority(func(context.Context) (string, error) { return am.URL, nil })
	defer authority.Close()
	router := mux.NewRouter()
	router.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "healthy"})
	})
	AgentModule(service, authority).Mount(router)
	api := httptest.NewServer(router)
	defer api.Close()
	brokerDir, err := os.MkdirTemp("/tmp", "device-agent-")
	require.NoError(t, err)
	defer os.RemoveAll(brokerDir)
	socketDir := filepath.Join(brokerDir, "vrooli-agent-manager-"+strconv.Itoa(os.Getuid()))
	require.NoError(t, os.Mkdir(socketDir, 0700))
	socket, err := net.Listen("unix", filepath.Join(socketDir, "identity.sock"))
	require.NoError(t, err)
	broker := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/credential" {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})}
	go func() { _ = broker.Serve(socket) }()
	defer broker.Close()
	variant := "fixture-" + uuid.NewString()
	invoke := func(token string, args ...string) ([]byte, error) {
		cmd := exec.CommandContext(t.Context(), cli, append(append([]string{"agent"}, args...), "--json")...)
		cmd.Env = []string{"HOME=" + root, "PATH=" + os.Getenv("PATH"), "TMPDIR=" + brokerDir, "VROOLI_CLI_CONFIG_DIR=" + root, "VROOLI_VARIANT=" + variant,
			"DEVICE_CONTROL_API_BASE_URL=" + api.URL, cliutil.EnvIdentityToken + "=" + token}
		return cmd.CombinedOutput()
	}
	call := func(args ...string) []byte {
		t.Helper()
		out, err := invoke(first, args...)
		require.NoError(t, err, string(out))
		return out
	}
	_, err = invoke("inactive", "emulator")
	require.Error(t, err)
	var target control.DeviceTarget
	require.NoError(t, json.Unmarshal(call("emulator"), &target))
	require.Equal(t, "emulator", target.Kind)
	require.True(t, target.CanControl)
	require.NotEmpty(t, target.ControlID)
	require.Equal(t, first, target.AgentRunID)
	// The operator environment has its own sentinel ADB daemon.
	// Neither that daemon nor its normal target inventory should see this guest.
	seen, err := adb("devices")
	require.NoError(t, err)
	require.NotContains(t, string(seen), "emulator-")
	require.Empty(t, service.ListDeviceTargets(t.Context(), "fixture-owner"))
	var again control.DeviceTarget
	require.NoError(t, json.Unmarshal(call("emulator"), &again))
	require.Equal(t, target.ID, again.ID)
	require.Equal(t, target.ControlID, again.ControlID)
	_, err = invoke(other, "attach", target.ID)
	require.Error(t, err)
	call("attach", target.ID)
	file := filepath.Join(root, "first.png")
	call("frame", target.ID, "--control", target.ControlID, "--out", file)
	raw, err := os.ReadFile(file)
	require.NoError(t, err)
	frame, err := png.DecodeConfig(bytes.NewReader(raw))
	require.NoError(t, err)
	t.Logf("isolated emulator returned %dx%d PNG", frame.Width, frame.Height)
	call("key", target.ID, "--control", target.ControlID, "--key", "home")
	call("swipe", target.ID, "--control", target.ControlID, "--width", strconv.Itoa(frame.Width), "--height", strconv.Itoa(frame.Height),
		"--x", strconv.Itoa(frame.Width/2), "--y", strconv.Itoa(frame.Height*3/4), "--end-x", strconv.Itoa(frame.Width/2), "--end-y", strconv.Itoa(frame.Height/4), "--duration-ms", "250")
	call("tap", target.ID, "--control", target.ControlID, "--width", strconv.Itoa(frame.Width), "--height", strconv.Itoa(frame.Height), "--x", "4", "--y", "4")
	call("release", target.ID, "--control", target.ControlID)
	_, err = invoke(first, "attach", target.ID)
	require.Error(t, err)
	profiles, err := filepath.Glob(filepath.Join(root, "agent-avd-*"))
	require.NoError(t, err)
	for _, path := range profiles {
		_ = filepath.Walk(path, func(name string, info os.FileInfo, err error) error {
			if err == nil {
				rel, _ := filepath.Rel(path, name)
				t.Logf("guest residue %q (%d bytes)", rel, info.Size())
			}
			return nil
		})
	}
	require.Empty(t, profiles)
}
