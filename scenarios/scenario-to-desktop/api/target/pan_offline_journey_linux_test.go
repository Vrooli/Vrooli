//go:build linux

package target

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestPanAppImageOfflineColdInstallAndRestart(t *testing.T) {
	artifact := os.Getenv("AT6_PAN_APPIMAGE")
	if artifact == "" {
		t.Skip("AT6_PAN_APPIMAGE selects the retained bundled Pan artifact")
	}
	const digest = "5aaf2a98f4b784eafd5405c91380cae9b484846286f55bb7ac89884af9342552"
	runPanOffline(t, artifact, digest, nil)
}

func TestPanAppImageOfflineLocalTranscription(t *testing.T) {
	artifact := os.Getenv("AT6_PAN_MODEL_APPIMAGE")
	if artifact == "" {
		t.Skip("AT6_PAN_MODEL_APPIMAGE selects the model-bearing Pan candidate")
	}
	digest := os.Getenv("AT6_PAN_MODEL_DIGEST")
	const originalWave = "33fe99597d4cacc637c6e277061b6a1955a6dec257a137887818212c6ca24944"
	runPanOffline(t, artifact, digest, readPanWave(t, "AT6_PAN_MODEL_WAV", originalWave))
}

func readPanWave(t *testing.T, environment, digest string) []byte {
	t.Helper()
	wave, err := os.ReadFile(os.Getenv(environment))
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprintf("%x", sha256.Sum256(wave)); got != digest {
		t.Fatalf("unexpected utterance fixture digest: %s", got)
	}
	return wave
}

func panFakeMicrophone(root string, wave []byte) ProcessStarter {
	return func(ctx context.Context, path string, args, env []string) (ElectronProcess, error) {
		utterance := filepath.Join(root, "utterance.wav")
		if err := os.WriteFile(utterance, wave, 0o600); err != nil {
			return nil, err
		}
		return startExecProcess(ctx, path, append(args,
			"--use-fake-device-for-media-stream",
			"--use-fake-ui-for-media-stream",
			"--use-file-for-fake-audio-capture="+utterance+"%noloop",
			"--disable-background-networking",
		), env)
	}
}

func TestPanAppImageOfflineManualUpgradeAndRollback(t *testing.T) {
	base := j10Artifact(t, "AT6_PAN_UPGRADE_BASE")
	next := j10Artifact(t, "AT6_PAN_UPGRADE_NEXT")
	const baseDigest = "f771caea860f5b234af8d4cb16a7751676fcfb34c5542df974fbd70a91b5196a"
	const nextDigest = "972cc143bb8b4c9056d1f4fa8abbb047896350cae57778e301901e285171f46f"
	// The older renderer needs the pre-roll from its qualification receipt.
	padded := readPanWave(t, "AT6_PAN_UPGRADE_PADDED_WAV", "eb5597c1b72b2cd1c7beb81610d442703c2b6fc50c2dbe88e92f82dfb11981a3")
	original := readPanWave(t, "AT6_PAN_MODEL_WAV", "33fe99597d4cacc637c6e277061b6a1955a6dec257a137887818212c6ca24944")
	display, authority := os.Getenv("DISPLAY"), os.Getenv("XAUTHORITY")
	if display == "" || authority == "" {
		t.Fatal("run on a dedicated Xvfb display with its generated authority file")
	}
	installation, err := os.MkdirTemp("/tmp", "pan-manual-update-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(installation) })
	installed := filepath.Join(installation, "Pan.AppImage")
	staged := filepath.Join(installation, "Pan.AppImage.pending")
	rollback := filepath.Join(installation, "Pan.previous.AppImage")
	root := filepath.Join(installation, "private")
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	if copyJ10Artifact(t, base, installed) != baseDigest || j10Digest(t, next) != nextDigest {
		t.Fatal("Pan artifact pair differs from the pinned model-bearing builds")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 135*time.Second)
	defer cancel()
	launch := func(phase, version, digest string, fixture []byte) {
		t.Helper()
		session, err := StartElectronSession(ctx, ElectronSessionOptions{
			ArtifactPath: installed, OfflineNetwork: true, StartupTimeout: 35 * time.Second,
			networkRoot: root,
			Launch: ElectronLaunchOptions{
				ContextID: "pan-offline-manual-update", ScenarioName: "audio-tools", ArtifactDigest: "sha256:" + digest,
				TargetID: "local-linux-x11", JourneyID: "pan-offline-manual-update", ProfileID: "update-home",
				IsolationLeaseID: "pan-offline-disposable", BundledRuntime: true,
			},
			Renderer: RendererExpectation{URLPrefix: "http://127.0.0.1:"},
			Environment: map[string]string{
				"DISPLAY": display, "XAUTHORITY": authority, "LIBGL_ALWAYS_SOFTWARE": "1",
				"PATH": "/usr/bin:/bin", "VROOLI_ROOT": "", "VROOLI_HOME": "",
			},
			StartProcess: panFakeMicrophone(root, fixture),
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = session.Close(context.Background()) })
		observePanOffline(t, ctx, session, "", phase, "model", version)
		requestPanExit(t, ctx, session)
		if err := session.Close(ctx); err != nil {
			t.Fatal(err)
		}
		if j10Digest(t, installed) != digest {
			t.Fatalf("%s app session changed installed bytes", phase)
		}
	}
	launch("cold", "0.0.2-at6.0", baseDigest, padded)
	if copyJ10Artifact(t, installed, rollback) != baseDigest {
		t.Fatal("previous AppImage backup differs from the installed build")
	}

	// Stop staging after copying only an initial prefix, as an interrupted
	// local copy would. The installed filename should still launch the base.
	src, err := os.Open(next)
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	partial, err := os.OpenFile(staged, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o700)
	if err != nil {
		t.Fatal(err)
	}
	_, err = io.CopyN(partial, src, 16*1024)
	closeErr := partial.Close()
	if err != nil || closeErr != nil {
		t.Fatalf("write interrupted staging prefix: copy=%v close=%v", err, closeErr)
	}
	if err := commitPanAppImage(t, staged, installed, nextDigest); err == nil || j10Digest(t, installed) != baseDigest {
		t.Fatal("interrupted staging must leave the prior exact AppImage installed")
	}
	t.Log("interrupted 16 KiB successor refused before replacing the installed AppImage")
	launch("interrupted", "0.0.2-at6.0", baseDigest, padded)

	copyJ10Artifact(t, next, staged)
	if err := commitPanAppImage(t, staged, installed, nextDigest); err != nil {
		t.Fatal(err)
	}
	launch("upgraded", "0.0.3-at6.0", nextDigest, original)

	if err := commitPanAppImage(t, rollback, installed, baseDigest); err != nil {
		t.Fatal(err)
	}
	launch("rolled-back", "0.0.2-at6.0", baseDigest, padded)
}

func commitPanAppImage(t *testing.T, staged, installed, digest string) error {
	t.Helper()
	if got := j10Digest(t, staged); got != digest {
		return fmt.Errorf("pending AppImage sha256 %s does not match %s", got, digest)
	}
	return os.Rename(staged, installed)
}

func runPanOffline(t *testing.T, artifact, digest string, wave []byte) {
	t.Helper()
	if got := j10Digest(t, artifact); got != digest {
		t.Fatalf("unexpected Pan AppImage digest: %s", got)
	}
	display, authority := os.Getenv("DISPLAY"), os.Getenv("XAUTHORITY")
	if display == "" || authority == "" {
		t.Fatal("run on a dedicated Xvfb display with its generated authority file")
	}
	// Deliberately use /tmp, which the validation sandbox masks. It must
	// expose only this exact installed file to the target.
	installation, err := os.MkdirTemp("/tmp", "pan-offline-install-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(installation) })
	installed := filepath.Join(installation, "Pan.AppImage")
	if copyJ10Artifact(t, artifact, installed) != digest {
		t.Fatal("installed artifact differs from the retained AppImage")
	}
	var hostRequests atomic.Int32
	canary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hostRequests.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer canary.Close()
	response, err := canary.Client().Get(canary.URL)
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusNoContent || hostRequests.Load() != 1 {
		t.Fatal("host canary needs an independent positive control")
	}

	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	root := filepath.Join(installation, "private")
	opts := ElectronSessionOptions{
		ArtifactPath: installed, OfflineNetwork: true, StartupTimeout: 35 * time.Second,
		Launch: ElectronLaunchOptions{
			ContextID: "pan-offline-clean-install", ScenarioName: "audio-tools", ArtifactDigest: "sha256:" + digest,
			TargetID: "local-linux-x11", JourneyID: "pan-offline-install", ProfileID: "clean-home",
			IsolationLeaseID: "pan-offline-disposable", OfflineDataRoot: root,
			// The historical no-model fixture predates the bundled API descriptor.
			BundledRuntime: len(wave) > 0,
		},
		Renderer: RendererExpectation{URLPrefix: "http://127.0.0.1:"},
		Environment: map[string]string{
			"DISPLAY": display, "XAUTHORITY": authority, "LIBGL_ALWAYS_SOFTWARE": "1",
			"PATH": "/usr/bin:/bin", "VROOLI_ROOT": "", "VROOLI_HOME": "",
		},
	}
	cohort := "retained"
	if len(wave) > 0 {
		cohort = "model"
		opts.StartProcess = panFakeMicrophone(root, wave)
	}
	first, err := StartElectronSession(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = first.Close(context.Background()) })
	observePanOffline(t, ctx, first, canary.URL, "cold", cohort)
	requestPanExit(t, ctx, first)

	second, err := first.RestartOffline(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = second.Close(context.Background()) })
	if second.networkRoot != root || first.PID() == second.PID() {
		t.Fatal("offline restart must launch a new process in the original private state root")
	}
	observePanOffline(t, ctx, second, canary.URL, "restart", cohort)
	requestPanExit(t, ctx, second)
	if err := second.Close(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatalf("private state root remains after close: %v", err)
	}
	if count := hostRequests.Load(); count != 1 {
		t.Fatalf("offline bundle reached the host-only canary: %d hits including positive control", count)
	}
	if j10Digest(t, installed) != digest {
		t.Fatal("installed artifact changed across restart")
	}
	t.Logf("Pan AppImage sha256:%s cold-launched, restarted offline with state retained, and released all private state", digest)
}

func observePanOffline(t *testing.T, ctx context.Context, session *ElectronSession, canary, mode, cohort string, version ...string) {
	t.Helper()
	args := []string{"pan_offline_journey.py", session.Endpoint(), session.Target().GetRendererUrl(), canary, mode, cohort}
	cmd := exec.CommandContext(ctx, "python3", append(args, version...)...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s Pan renderer: %v\n%s", mode, err, output)
	}
	t.Logf("%s: %s", mode, output)
}

func requestPanExit(t *testing.T, ctx context.Context, session *ElectronSession) {
	t.Helper()
	if err := session.RequestExit(ctx); err != nil {
		t.Fatal(fmt.Errorf("request Pan exit: %w", err))
	}
	if err := session.WaitForExit(ctx); err != nil {
		t.Fatal(fmt.Errorf("wait for Pan exit: %w", err))
	}
}
