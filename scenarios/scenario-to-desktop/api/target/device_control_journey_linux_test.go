package target

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vrooli/platform-go/chromesandbox"
)

// Run only against an explicitly selected, digest-pinned Linux package.
// The renderer, Studio API, storage, automation driver and inner Chromium all
// come from the AppImage. Only the site visited by the operator is synthetic.
func TestDeviceControlAppImageOfflineBrowser(t *testing.T) {
	artifact := os.Getenv("DEVICE_CONTROL_APPIMAGE")
	if artifact == "" {
		t.Skip("select a Device Control AppImage and its SHA-256")
	}
	digest := os.Getenv("DEVICE_CONTROL_APPIMAGE_SHA256")
	if !filepath.IsAbs(artifact) || filepath.Ext(artifact) != ".AppImage" || digest == "" || j10Digest(t, artifact) != digest {
		t.Fatal("provide an absolute Device Control AppImage path and its exact SHA-256")
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatal(err)
	}
	scratch, err := os.MkdirTemp("/tmp", "dc-package-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(scratch)
	clean := []string{"PATH=/usr/bin:/bin", "HOME=" + scratch, "LANG=C.UTF-8"}
	display, authority := privateStudioDisplay(t, clean)

	var mu sync.Mutex
	var events []string
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/favicon.ico" {
			w.WriteHeader(204)
			return
		}
		mu.Lock()
		events = append(events, r.Method+" "+r.URL.Path)
		mu.Unlock()
		w.Header().Set("Cache-Control", "no-store")
		switch {
		case r.Method == "GET" && r.URL.Path == "/demo":
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(parcelDesk))
		case r.Method == "POST" && (r.URL.Path == "/typed" || r.URL.Path == "/checked"):
			w.WriteHeader(204)
		default:
			http.NotFound(w, r)
		}
	}))
	defer fixture.Close()
	site, err := NewOfflineLoopbackUpstream(fixture.URL)
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(scratch, "private")
	options := ElectronSessionOptions{
		ArtifactPath: artifact, OfflineNetwork: true, StartProcess: installedStudioProcess,
		Launch: ElectronLaunchOptions{
			ContextID: "device-control-offline", ScenarioName: "device-control", ArtifactDigest: "sha256:" + digest,
			TargetID: "local-linux-x11", JourneyID: "device-control-managed-browser", ProfileID: "clean-home",
			IsolationLeaseID: filepath.Base(scratch), OfflineDataRoot: root, BundledRuntime: true, ForceX11: true,
			PrivateSecretService: true, OfflineLoopbackUpstreams: []OfflineLoopbackUpstream{site},
		},
		Renderer:    RendererExpectation{URLPrefix: "http://127.0.0.1:"},
		Environment: map[string]string{"DISPLAY": display, "XAUTHORITY": authority, "CHROME_DEVEL_SANDBOX": chromesandbox.Helper(), "LIBGL_ALWAYS_SOFTWARE": "1"},
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	started := time.Now()
	session, err := StartElectronSession(ctx, options)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := session.Close(context.Background()); err != nil {
			t.Error(err)
		}
	}()
	for _, phase := range []string{"install", "reopen"} {
		if phase == "reopen" {
			started = time.Now()
			next, err := session.Restart(ctx)
			if err != nil {
				t.Fatal(err)
			}
			session = next
		}
		t.Logf("%s reached private Studio in %s", phase, time.Since(started).Round(time.Millisecond))
		render := exec.CommandContext(ctx, node, "device_control_journey.cjs", session.Endpoint(), session.Target().GetRendererUrl(), site.LocalURL()+"/demo", phase, os.Getenv("DEVICE_CONTROL_APPIMAGE_EVIDENCE"))
		render.Env = clean
		output, err := render.CombinedOutput()
		if err != nil {
			t.Fatalf("%s renderer check: %v\n%s", phase, err, output)
		}
		t.Logf("%s", output)
		if err := session.RequestExit(ctx); err != nil {
			t.Fatal(err)
		}
		if err := session.WaitForExit(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if err := session.Close(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatal("private state still present after session cleanup")
	}
	mu.Lock()
	defer mu.Unlock()
	if !slices.Equal(events, []string{"GET /demo", "POST /typed", "GET /demo", "POST /checked", "GET /demo", "POST /checked", "GET /demo"}) {
		t.Fatalf("unexpected site activity during input, recording, one replay and restore: %q", events)
	}
	t.Log("confirmed typed input, recorded action, one replay, profile restore and clean shutdown", digest)
}

// Never trust an inherited DISPLAY. xvfb-run owns Xauthority, the X server
// and the private cookie until we close its child's standard input.
func privateStudioDisplay(t *testing.T, clean []string) (string, string) {
	t.Helper()
	cmd := exec.Command("xvfb-run", "-a", "-s", "-screen 0 1440x960x24 -nolisten tcp", "sh", "-c", `echo "$DISPLAY $XAUTHORITY"; cat >/dev/null`)
	cmd.Env = clean
	control, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = control.Close()
		if err := cmd.Wait(); err != nil {
			t.Error(err)
		}
	})
	var display, authority string
	if _, err := fmt.Fscanln(out, &display, &authority); err != nil {
		t.Fatal(err)
	}
	return display, authority
}

// This exercises an installed app in an entirely private filesystem, PID and
// network namespace. Its ordinary primary database is the disposable fixture.
// No routed database lease exists. Retain target-side provenance and CDP
// selection without forwarding validation overrides or inherited credentials.
func installedStudioProcess(ctx context.Context, path string, args, env []string) (ElectronProcess, error) {
	child := []string{"PATH=/usr/bin:/bin", "LANG=C.UTF-8"}
	for _, entry := range env {
		key, _, _ := strings.Cut(entry, "=")
		switch key {
		case "S2D_BUNDLED_TARGET_PATH", "APPIMAGE_EXTRACT_AND_RUN", "CHROME_DEVEL_SANDBOX", "LIBGL_ALWAYS_SOFTWARE":
			child = append(child, entry)
		}
	}
	return startExecProcess(ctx, path, args, child)
}

const parcelDesk = `<!doctype html>
<title>Parcel desk</title>
<style>
 body { margin:0; background:#10284a; color:white; text-align:center; font:34px sans-serif }
 h1 { margin:0; padding-top:6vh; font: bold 8vh/10vh sans-serif }
 input,button { display:block; box-sizing:border-box; width:50%; height:14vh; font:inherit;
                color:#10284a; border:0; margin:6vh auto; border-radius:16px }
 button { background:#79e1c4 }
</style>
<h1>Parcel desk</h1>
<input id="parcel" placeholder="Enter a code" autocomplete="off">
<button id="check">Check status</button>
<p id="result">Waiting</p>
<script>
 document.querySelector('#check').onclick = async () => {
   const code = document.querySelector('#parcel').value;
   const response = await fetch(code === 'atlas' ? '/typed' : code ? '/unexpected' : '/checked', {method:'POST'});
   if (!response.ok) return;
   document.body.style.background = '#126859';
   document.querySelector('#result').textContent = code ? 'Parcel received' : 'No code supplied';
 }
</script>`
