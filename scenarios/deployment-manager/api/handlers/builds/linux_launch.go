package builds

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"

	"deployment-manager/deployments"
	"deployment-manager/internal/authz"
	"deployment-manager/shared"
	"github.com/gorilla/mux"
)

//go:embed private_launch.py
var launchScript string

type launchInput struct{ Action, Device, SHA256 string }

func (q *launchInput) decode(w http.ResponseWriter, r *http.Request) bool {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048))
	d.DisallowUnknownFields()
	return d.Decode(q) == nil && d.Decode(new(any)) == io.EOF && q.Device == "local" && q.Action == "confirm-offline-launch" && len(q.SHA256) == 64
}

func (run Build) launchTarget(hash string) *BuildTrack {
	if run.Scenario != "web-console" || !run.canReport("linux", "local") {
		return nil
	}
	track := run.completedTrack("linux")
	if track == nil || track.Target != "linux-amd64" || track.Artifacts[0].SHA256 != hash || filepath.Ext(track.Artifacts[0].Path) != ".AppImage" {
		return nil
	}
	return track
}

func (h *Handler) linuxLaunch(w http.ResponseWriter, r *http.Request) {
	h.checkLaunch(w, r, h.launchPrivate)
}

type launchChecker func(*http.Request, Build, *BuildTrack) error

// A missing prerequisite leaves the check pending for a manual observation.
func (h *Handler) checkLaunch(w http.ResponseWriter, r *http.Request, check launchChecker) {
	actor := authz.HumanReporter(r.Context())
	if actor == "" || !h.canBuild(r.Context()) {
		shared.JSONError(w, "Sign in with permission to run a private build.", 403)
		return
	}
	var q launchInput
	if !q.decode(w, r) {
		shared.JSONError(w, "Confirm the exact Linux package.", 400)
		return
	}
	if _, busy := h.checking.LoadOrStore("local", true); busy {
		shared.JSONError(w, "A local check is already running.", 409)
		return
	}
	defer h.checking.Delete("local")
	run, err := h.Get(mux.Vars(r)["id"])
	track := run.launchTarget(q.SHA256)
	if err != nil || track == nil {
		shared.JSONError(w, "Choose a finished Web Console build for this Linux computer.", 409)
		return
	}
	for _, prior := range track.Reports {
		if prior.Device == "local" {
			shared.JSONOK(w, run)
			return
		}
	}
	if err := check(r, run, track); err != nil {
		launchError(w, err)
		return
	}
	h.saveLaunch(w, run.ID, track.JobID, actor, q.SHA256)
}

func launchError(w http.ResponseWriter, err error) {
	if errors.Is(err, errLaunchAccess) {
		shared.JSONError(w, "Desktop builder read access is required for this check.", 403)
		return
	}
	shared.JSONError(w, "Couldn’t confirm offline startup. Check the package, Bubblewrap and Xvfb, or report a manual test.", 503)
}

func (h *Handler) saveLaunch(w http.ResponseWriter, id, job, actor, hash string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	current, err := h.Get(id)
	track := current.launchTarget(hash)
	if err != nil || track == nil || track.JobID != job {
		shared.JSONError(w, "The build changed. Review the current package.", 409)
		return
	}
	h.recordDevice(w, current, track, DeviceReport{Device: "local", Reporter: actor, Method: "offline-launch", At: time.Now().UTC(), SHA256: hash, Passed: true})
}

var errLaunchAccess = errors.New("desktop read access required")

func (h *Handler) launchPrivate(r *http.Request, run Build, t *BuildTrack) error {
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		return errors.New("requires Linux x64")
	}
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Minute)
	defer cancel()
	client, err := deployments.NewDesktopPackagerClient(nil)
	if err != nil {
		return err
	}
	artifact := t.Artifacts[0]
	file := deployments.PrivateInstaller{ID: t.JobID, Target: t.Target, File: filepath.Base(artifact.Path), State: t.State}
	response, err := client.InstallerFile(r.WithContext(ctx), h.auth, &file, true)
	if err != nil {
		return err
	}
	if response == nil {
		return errLaunchAccess
	}
	defer response.Body.Close()
	if file.SHA256 != artifact.SHA256 || file.Bytes > 4<<30 || (artifact.Bytes != 0 && artifact.Bytes != file.Bytes) {
		return errors.New("private receipt changed")
	}
	return verifyLaunch(ctx, response.Body, file.Bytes, artifact.SHA256, run.Version)
}

func verifyLaunch(ctx context.Context, src io.Reader, size int64, hash, version string) error {
	root, _, err := scenarioSource("web-console")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp("", "private-*.AppImage")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	digest := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(f, digest), io.LimitReader(src, size+1))
	closeErr := f.Close()
	if copyErr != nil || closeErr != nil || n != size || hex.EncodeToString(digest.Sum(nil)) != hash {
		return errors.New("installer bytes changed")
	}
	// The embedded entry point runs only the packaged startup check. It
	// mounts the two Web Console verification scripts, never the checkout.
	cmd := exec.CommandContext(ctx, "/usr/bin/python3", "-IB", "-c", launchScript, f.Name(), root, version)
	cmd.Env = []string{"PATH=/usr/bin:/bin"}
	return cmd.Run()
}
