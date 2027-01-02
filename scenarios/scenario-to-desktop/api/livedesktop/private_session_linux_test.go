package livedesktop

import (
	"context"
	"crypto/sha256"
	"fmt"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"scenario-to-desktop-api/screenrecording"
	"scenario-to-desktop-api/target"

	"github.com/stretchr/testify/require"
)

func startPrivateTestSession(t *testing.T, ctx context.Context, tools ...string) (*Service, *Session) {
	t.Helper()
	for _, tool := range append([]string{"Xvfb", "xdpyinfo"}, tools...) {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is required", tool)
		}
	}
	service := newTestService(NewInMemoryStore(), NewLinuxBackend(newTestLogger()))
	service.WithDataDir(t.TempDir())
	session, err := service.StartPrivateSession(ctx, SessionConfig{Width: 640, Height: 480, ScenarioName: "fixture"})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, service.StopSession(session.ID)) })
	require.Equal(t, StateRunning, session.State)
	require.Nil(t, session.RemoteAccess)
	require.Zero(t, session.VNCPort)
	require.Zero(t, session.WSPort)
	return service, session
}

func TestPrivateDesktopScreenshotAndRecording(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	service, session := startPrivateTestSession(t, ctx, "ffmpeg", "xwd")
	path := filepath.Join(t.TempDir(), "capture.png")
	require.NoError(t, service.backend.CaptureScreenshot(ctx, session.Display, path))
	file, err := os.Open(path)
	require.NoError(t, err)
	defer file.Close()
	image, err := png.DecodeConfig(file)
	require.NoError(t, err)
	require.Equal(t, 640, image.Width)
	require.Equal(t, 480, image.Height)

	recorder := screenrecording.NewNativeFFmpegRecorder("ffmpeg")
	videoPath := filepath.Join(t.TempDir(), "capture.mp4")
	captureID, err := recorder.StartCapture(ctx, screenrecording.CaptureConfig{
		Display: session.Display.DisplayID(), X11AuthorityFile: displayX11Authority(session.Display),
		Width: 640, Height: 480, FPS: 15, OutputPath: videoPath,
	})
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = recorder.StopCapture(context.Background(), captureID) })
	require.Eventually(t, func() bool {
		info, err := os.Stat(videoPath)
		return err == nil && info.Size() > 0
	}, 5*time.Second, 100*time.Millisecond, "ffmpeg did not write to the recording")
	result, err := recorder.StopCapture(ctx, captureID)
	require.NoError(t, err)
	require.Positive(t, result.FileSizeBytes)
}

func TestPrivateDesktopPassesOwnedAuthorityToOfflineProcess(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	service, session := startPrivateTestSession(t, ctx, "bwrap", "python3")
	probe := exec.CommandContext(ctx, "bwrap", "--unshare-net", "--unshare-pid", "--as-pid-1", "--ro-bind", "/", "/", "--proc", "/proc", "--", "true")
	if err := probe.Run(); err != nil {
		t.Skipf("offline validation namespaces are unavailable: %v", err)
	}
	service.WithValidationAPIPortResolver(func(context.Context, string) (int, error) { return 1, nil })
	dir := t.TempDir()
	session.SetEnvVars(map[string]string{"XAUTHORITY": filepath.Join(dir, "absent")})
	artifact := filepath.Join(dir, "x11-probe")
	// The disposable process exits before CDP on purpose after it observes the
	// actual X11 authorization through bubblewrap's mount and network isolation.
	body := []byte("#!/bin/sh\nset -eu\ntest \"$XAUTHORITY\" = \"$XDG_RUNTIME_DIR/xauthority\"\nxdpyinfo >/dev/null\necho managed-offline-x11-ready >&2\nexit 37\n")
	require.NoError(t, os.WriteFile(artifact, body, 0o700))
	_, err := service.LaunchElectronValidation(ctx, session.ID, artifact, target.ElectronLaunchOptions{
		ContextID: "x11-probe", ArtifactDigest: fmt.Sprintf("sha256:%x", sha256.Sum256(body)),
		TargetID: "local-linux", JourneyID: "x11-probe", ProfileID: "offline", IsolationLeaseID: "x11-probe",
		OfflineNetwork: true,
	}, target.RendererExpectation{URLPrefix: "http://127.0.0.1:"})
	require.ErrorContains(t, err, "managed-offline-x11-ready")
}
