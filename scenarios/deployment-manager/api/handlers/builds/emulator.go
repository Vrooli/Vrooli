package builds

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"time"

	"deployment-manager/deployments"
	"deployment-manager/handlers/planner"
	"deployment-manager/internal/authz"
	"deployment-manager/shared"
	"github.com/gorilla/mux"
)

type emulatorInput struct {
	Device string `json:"device"`
	SHA256 string `json:"sha256"`
	Action string `json:"action"`
}

type emulatorOwner struct {
	available func(context.Context, string) bool
	check     func(context.Context, deployments.EmulatorCheck) (deployments.EmulatorResult, error)
}

func (h *Handler) testEmulator(w http.ResponseWriter, r *http.Request) {
	owner := emulatorOwner{planner.AvailableEmulator, deployments.NewHTTPAndroidRamp().CheckEmulator}
	h.runEmulator(w, r, owner)
}

func readEmulatorInput(w http.ResponseWriter, r *http.Request) (emulatorInput, bool) {
	var q emulatorInput
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	d.DisallowUnknownFields()
	ok := d.Decode(&q) == nil && d.Decode(new(any)) == io.EOF && q.Device != "" && len(q.SHA256) == 64 &&
		(q.Action == "confirm-temporary-test" || q.Action == "refresh")
	return q, ok
}

func (h *Handler) runEmulator(w http.ResponseWriter, r *http.Request, owner emulatorOwner) {
	if authz.HumanReporter(r.Context()) == "" {
		shared.JSONError(w, "Sign in as an operator to check an emulator.", 403)
		return
	}
	q, ok := readEmulatorInput(w, r)
	if !ok {
		shared.JSONError(w, "Select a test emulator and confirm the package.", 400)
		return
	}
	if _, busy := h.checking.LoadOrStore(q.Device, true); busy {
		shared.JSONError(w, "Another emulator check is in progress. Refresh in a moment.", 409)
		return
	}
	defer h.checking.Delete(q.Device)
	id := mux.Vars(r)["id"]
	run, track, ok := h.emulatorBuild(id, q)
	if !ok {
		shared.JSONError(w, "Choose an unreported Android package and device from this finished build.", 409)
		return
	}
	request := deployments.EmulatorCheck{BuildID: id, Scenario: run.Scenario, Version: run.Version, Device: q.Device, Hash: q.SHA256, RunID: track.EmulatorRuns[q.Device]}
	ctx, cancel := context.WithTimeout(r.Context(), 35*time.Second)
	defer cancel()
	if request.RunID == "" && (q.Action != "confirm-temporary-test" || !owner.available(ctx, q.Device)) {
		shared.JSONError(w, "Choose an available local Android test emulator. You can still report a manual test.", 409)
		return
	}
	result, err := owner.check(ctx, request)
	if err != nil {
		shared.JSONError(w, "Couldn’t verify the emulator test. Check the Android builder and refresh before retrying.", 502)
		return
	}
	h.saveEmulator(w, id, q, result)
}

// Only a finished Android track with exactly one retained package is eligible.
// The selector and checksum come from the saved build, never a caller's path.
func (h *Handler) emulatorBuild(id string, q emulatorInput) (Build, *BuildTrack, bool) {
	run, err := h.Get(id)
	if err != nil || !run.canReport("android", q.Device) {
		return Build{}, nil, false
	}
	t := run.completedTrack("android")
	if t == nil || t.JobID != "android-debug:"+q.SHA256 || t.Artifacts[0].SHA256 != q.SHA256 {
		return Build{}, nil, false
	}
	return run, t, !slices.ContainsFunc(t.Reports, func(report DeviceReport) bool { return report.Device == q.Device })
}

func (h *Handler) saveEmulator(w http.ResponseWriter, id string, q emulatorInput, result deployments.EmulatorResult) {
	h.mu.Lock()
	defer h.mu.Unlock()
	run, t, ok := h.emulatorBuild(id, q)
	if !ok || result.RunID == "" {
		shared.JSONError(w, "Build changed. Reload before continuing.", 409)
		return
	}
	if !result.State.Terminal() {
		if t.EmulatorRuns[q.Device] == result.RunID {
			shared.JSONOK(w, run)
			return
		}
		if t.EmulatorRuns == nil {
			t.EmulatorRuns = map[string]string{}
		}
		t.EmulatorRuns[q.Device] = result.RunID
		h.saveDevice(w, run)
		return
	}
	delete(t.EmulatorRuns, q.Device)
	h.recordDevice(w, run, t, DeviceReport{Device: q.Device, Passed: result.Passed, Reporter: "scenario-to-android", Method: "android-temporary", RunID: result.RunID, At: time.Now().UTC(), SHA256: q.SHA256})
}
