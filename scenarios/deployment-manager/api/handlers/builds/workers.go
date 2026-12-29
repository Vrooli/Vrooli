package builds

import (
	"context"
	"io"
	"log"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"deployment-manager/deployments"
	"deployment-manager/internal/authz"
	"deployment-manager/shared"
	"github.com/gorilla/mux"
)

func active(state string) bool { return state == "queued" || state == "running" }
func desktop(id string) bool   { return id == "linux" || id == "windows" || id == "macos" }

func queuedSteps(id string) []Step {
	switch id {
	case "android":
		return []Step{{"bundle", "queued"}, {"build", "queued"}, {"verify", "queued"}}
	case "ios":
		return []Step{{"plan", "queued"}, {"project", "queued"}, {"host", "queued"}, {"signing", "queued"}}
	case "test-genie":
		return []Step{{"plan", "queued"}}
	default:
		return []Step{{"plan", "queued"}, {"bundle", "queued"}, {"preflight", "queued"}, {"generate", "queued"}, {"build", "queued"}}
	}
}

func (h *Handler) recoverRuns() {
	runs, err := h.history()
	if err != nil {
		log.Printf("build history unavailable: %v", err)
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, run := range runs {
		if run.FinishedAt == nil && h.active[run.ID] == nil {
			h.launch(run, true)
		}
	}
}

// Reserve before starting workers. Each producer owns one track and only
// publishes snapshots. A failed lane never cancels independent checks.
func (h *Handler) launch(plan Build, recovering bool) {
	ctx, cancel := context.WithDeadline(context.Background(), plan.StartedAt.Add(90*time.Minute))
	h.active[plan.ID] = cancel
	state := plan
	state.Tracks = slices.Clone(plan.Tracks)
	persist := func() {
		if err := h.save(state); err != nil {
			log.Printf("build %s checkpoint failed: %v", plan.ID, err)
			cancel()
		}
	}
	var group sync.WaitGroup
	for i, t := range plan.Tracks {
		if !active(t.State) {
			continue
		}
		group.Go(func() {
			report := func(next BuildTrack) {
				h.mu.Lock()
				defer h.mu.Unlock()
				if next.Steps == nil {
					next.Steps = []Step{}
				}
				if reflect.DeepEqual(state.Tracks[i], next) {
					return
				}
				next.Steps = slices.Clone(next.Steps)
				next.Artifacts = slices.Clone(next.Artifacts)
				state.Tracks[i] = next
				persist()
			}
			// Reattach by owner ID only. Never replay an interrupted submission.
			if recovering && (t.JobID == "" || !(desktop(t.ID) || t.ID == "test-genie")) {
				t.State = "unknown"
				t.Message = "Connection interrupted. Confirm the previous job before retrying."
				report(t)
				return
			}
			h.worker(ctx, plan, t, report)
		})
	}
	go func() {
		group.Wait()
		h.mu.Lock()
		defer h.mu.Unlock()
		state.finish()
		persist()
		cancel()
		delete(h.active, plan.ID)
	}()
}

func (state *Build) finish() {
	for i, t := range state.Tracks {
		if t.ID != "test-genie" && !slices.Contains(state.Gaps, t.ID) && !slices.ContainsFunc(t.Steps, func(s Step) bool { return s.ID == "device" && s.State == "completed" }) {
			state.Gaps = append(state.Gaps, t.ID)
		}
		if active(t.State) {
			state.Tracks[i].State = "unknown"
			state.Tracks[i].Message = "No final receipt. Check the previous job before retrying."
		}
	}
	now := time.Now().UTC()
	state.FinishedAt = &now
}

func (h *Handler) execute(ctx context.Context, plan Build, t BuildTrack, report func(BuildTrack)) {
	switch t.ID {
	case "test-genie":
		h.TestGenie(ctx, plan, report)
	case "ios":
		appleBuild(ctx, plan, t, report)
	case "android":
		t.State = "running"
		t.Steps = queuedSteps(t.ID)
		t.Steps[0].State = "running"
		t.Message = "Checking the web bundle"
		report(t)
		_, dir, err := scenarioSource(plan.Scenario)
		source := filepath.Join(dir, "ui", "dist")
		index, e := os.Stat(filepath.Join(source, "index.html"))
		if err != nil || e != nil || !index.Mode().IsRegular() {
			t.State = "failed"
			t.Steps[0].State = "failed"
			t.Message = "Build this app’s web UI before packaging Android."
			report(t)
			return
		}
		t.Steps[0].State = "completed"
		t.Steps[1].State = "running"
		t.Message = "Building debug APK and AAB"
		report(t)
		hash, size, err := deployments.NewHTTPAndroidRamp().BuildDebug(ctx, plan.Scenario, source, plan.Version)
		switch {
		case ctx.Err() != nil:
			t.State = "unknown"
			t.Message = "Stopped waiting. Check Android build history before retrying."
		case err != nil:
			t.State = "failed"
			t.Message = deployments.AndroidBuildMessage(err)
		default:
			t.State = "completed"
			t.Message = "Debug package ready"
			t.JobID = "android-debug:" + hash
			t.Artifacts = []Artifact{{Path: t.JobID, SHA256: hash, Bytes: size}}
			t.Steps[2].State = "completed"
		}
		t.Steps[1].State = t.State
		report(t)
	default:
		desktopBuild(ctx, plan, t, report)
	}
}

func desktopBuild(ctx context.Context, plan Build, t BuildTrack, report func(BuildTrack)) {
	client, err := deployments.NewDesktopPackagerClient(nil)
	if err != nil {
		t.State = "failed"
		t.Message = "Check the desktop builder address."
		report(t)
		return
	}
	key := plan.ID + "/" + t.ID
	if t.JobID == "" {
		t.State = "running"
		t.Steps = queuedSteps(t.ID)
		t.Steps[0].State = "running"
		t.Message = "Starting desktop builder"
		report(t)
		start, stop := context.WithTimeout(ctx, 30*time.Second)
		t.JobID, err = client.PackVersion(start, plan.Scenario, t.ID, key, plan.Version)
		stop()
		if err != nil {
			t.Message = "Waiting for the builder to confirm the job."
			// Inspect by the original request key if the start reply was lost.
			t.State = "running"
		}
		report(t)
	}
	if !followDesktop(ctx, client, plan, key, &t, report) {
		cancelDesktop(client, plan, key, &t)
		report(t)
	}
}

func followDesktop(ctx context.Context, client *deployments.DesktopPackagerClient, plan Build, key string, t *BuildTrack, report func(BuildTrack)) bool {
	failures := 0
	for ctx.Err() == nil {
		read, stop := context.WithTimeout(ctx, 10*time.Second)
		status, err := client.InspectInstaller(read, plan.Scenario, key, t.JobID, plan.StartedAt)
		stop()
		if ctx.Err() != nil {
			break
		}
		if err != nil {
			failures++
			t.Message = "Reconnecting to the desktop builder"
			if failures >= 6 {
				t.State = "unknown"
				t.Message = "Couldn’t confirm the build. Check its history before starting again."
			}
		} else {
			failures = 0
			t.observeDesktop(plan.Scenario, status)
		}
		report(*t)
		if !active(t.State) {
			return true
		}
		select {
		case <-ctx.Done():
		case <-time.After(2 * time.Second):
		}
	}
	return false
}

func (t *BuildTrack) observeDesktop(scenario string, status deployments.PrivateInstaller) {
	if status.ID != "" {
		t.JobID = status.ID
	}
	t.Target = status.Target
	t.State = status.State
	t.Message = status.Remedy
	if status.State == "starting" {
		t.State = "running"
		t.Message = "Confirming the start request"
	}
	if status.State == "unconfirmed" || status.State == "expired" {
		t.State = "unknown"
	}
	if len(status.Stages) > 0 {
		t.Steps = []Step{}
		for _, s := range status.Stages {
			t.Steps = append(t.Steps, Step{s.ID, s.State})
		}
	}

	if status.State == "completed" {
		pending := slices.Concat(status.Unavailable, status.Deferred, status.Starting)
		t.Message = "Installer ready"
		if len(pending) > 0 {
			t.Message = "Installer built. Check services: " + strings.Join(pending, ", ")
		}
		t.Artifacts = []Artifact{{Path: strings.Join([]string{scenario, t.JobID, status.File}, "/"), SHA256: status.SHA256, Bytes: status.Bytes}}
	}
}

func cancelDesktop(client *deployments.DesktopPackagerClient, plan Build, key string, t *BuildTrack) {
	t.State = "unknown"
	t.Message = "Cancellation unconfirmed. Check the desktop builder before retrying."
	if t.JobID == "" {
		return
	}
	stopCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if client.CancelInstaller(stopCtx, t.JobID) != nil {
		return
	}
	for stopCtx.Err() == nil {
		status, err := client.InspectInstaller(stopCtx, plan.Scenario, key, t.JobID, plan.StartedAt)
		if err != nil {
			return
		}
		if status.State == "cancelled" {
			t.State = "cancelled"
			t.Message = "Build cancelled"
			return
		}
		if !active(status.State) {
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
}

// Resolve bytes through the producer and its own read authorization. The
// browser supplies neither a builder path nor a replacement pipeline ID.
func (h *Handler) download(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	run, err := h.Get(mux.Vars(r)["id"])
	id := mux.Vars(r)["platform"]
	if err != nil || (!desktop(id) && id != "android") {
		http.NotFound(w, r)
		return
	}
	track := run.completedTrack(id)
	if track == nil {
		installerUnavailable(w)
		return
	}
	if id == "android" {
		downloadAPK(w, r, run, track.Artifacts[0].SHA256)
		return
	}
	h.downloadDesktop(w, r, *track)
}

func installerUnavailable(w http.ResponseWriter) {
	shared.JSONError(w, "Installer unavailable. Check the desktop builder.", 503)
}

func downloadAPK(w http.ResponseWriter, r *http.Request, run Build, digest string) {
	if authz.HumanReporter(r.Context()) == "" {
		shared.JSONError(w, "Sign in as an operator to download this APK.", 403)
		return
	}
	res, err := deployments.NewHTTPAndroidRamp().DebugAPK(r.Context(), digest)
	if err != nil {
		shared.JSONError(w, "Couldn’t verify this APK with the Android builder.", 503)
		return
	}
	defer res.Body.Close()
	w.Header().Set("Content-Type", "application/vnd.android.package-archive")
	w.Header().Set("Content-Length", strconv.FormatInt(res.ContentLength, 10))
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": run.Scenario + "-" + run.Version + ".apk"}))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Vrooli-Artifact-SHA256", strings.TrimPrefix(res.Header.Get("X-Vrooli-APK-Checksum"), "sha256:"))
	_, _ = io.Copy(w, res.Body)
}

func (h *Handler) downloadDesktop(w http.ResponseWriter, r *http.Request, t BuildTrack) {
	client, err := deployments.NewDesktopPackagerClient(nil)
	if err != nil {
		installerUnavailable(w)
		return
	}
	file := deployments.PrivateInstaller{ID: t.JobID, Target: t.Target, File: filepath.Base(t.Artifacts[0].Path), State: t.State}
	resp, err := client.InstallerFile(r, h.auth, &file, true)
	if err != nil {
		installerUnavailable(w)
		return
	}
	if resp == nil {
		shared.JSONError(w, file.Remedy, 403)
		return
	}
	defer resp.Body.Close()
	if digest := t.Artifacts[0].SHA256; digest != "" && digest != file.SHA256 {
		shared.JSONError(w, "The build digest changed. Make a fresh installer.", 409)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", strconv.FormatInt(file.Bytes, 10))
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": file.File}))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Vrooli-Artifact-SHA256", file.SHA256)
	_, _ = io.Copy(w, resp.Body)
}
