package builds

import (
	"encoding/json"
	"net/http"
	"slices"
	"time"

	"deployment-manager/internal/authz"
	"deployment-manager/shared"
	"github.com/gorilla/mux"
)

// Manual observations have no producer run. Only a verified temporary
// journey can attach an emulator run to the build.
type DeviceReport struct {
	Method   string    `json:"method,omitempty"`
	RunID    string    `json:"run_id,omitempty"`
	Device   string    `json:"device"`
	Passed   bool      `json:"passed"`
	Reporter string    `json:"reporter"`
	At       time.Time `json:"at"`
	SHA256   string    `json:"sha256"`
}

func (h *Handler) reportDevice(w http.ResponseWriter, r *http.Request) {
	reporter := authz.HumanReporter(r.Context())
	if reporter == "" {
		shared.JSONError(w, "A signed-in operator must report this check.", 403)
		return
	}
	var input manualCheck
	if !input.decode(w, r) {
		shared.JSONError(w, "Choose a device and report the install result.", 400)
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	vars := mux.Vars(r)
	platform := vars["platform"]
	run, err := h.Get(vars["id"])
	if err != nil || !run.canReport(platform, input.Device) {
		shared.JSONError(w, "Choose a device from this finished build.", 409)
		return
	}
	track := run.completedTrack(platform)
	if track == nil || track.Artifacts[0].SHA256 != input.SHA256 {
		shared.JSONError(w, "The selected file does not match this build.", 409)
		return
	}
	if _, busy := h.checking.Load(input.Device); busy || track.EmulatorRuns[input.Device] != "" {
		shared.JSONError(w, "Wait for the automated result before reporting this check.", 409)
		return
	}
	h.recordDevice(w, run, track, DeviceReport{Device: input.Device, Passed: *input.Passed, Reporter: reporter, At: time.Now().UTC(), SHA256: input.SHA256})
}

func (run Build) completedTrack(platform string) *BuildTrack {
	for i, t := range run.Tracks {
		if t.ID == platform && t.State == "completed" && len(t.Artifacts) == 1 {
			return &run.Tracks[i]
		}
	}
	return nil
}

func (h *Handler) recordDevice(w http.ResponseWriter, run Build, t *BuildTrack, result DeviceReport) {
	platform := t.ID
	for _, prior := range t.Reports {
		if prior.Device != result.Device {
			continue
		}
		if prior.Passed == result.Passed {
			shared.JSONOK(w, run)
			return
		}
		shared.JSONError(w, "The original result is recorded. Start another build for a new check.", 409)
		return
	}
	t.Reports = append(t.Reports, result)
	if len(t.Reports) == len(run.Devices[platform]) && !slices.ContainsFunc(t.Reports, func(report DeviceReport) bool { return !report.Passed }) {
		run.Gaps = slices.DeleteFunc(run.Gaps, func(p string) bool { return p == platform })
	}

	h.saveDevice(w, run)
}

func (h *Handler) saveDevice(w http.ResponseWriter, run Build) {
	if h.save(run) != nil {
		shared.JSONError(w, "Couldn’t save this check.", 503)
		return
	}
	updated, err := h.Get(run.ID)
	if err != nil {
		shared.JSONError(w, "Couldn’t read this check.", 503)
		return
	}
	shared.JSONOK(w, updated)
}

func (run Build) canReport(platform, device string) bool {
	return run.FinishedAt != nil && slices.Contains(run.Devices[platform], device)
}

type manualCheck struct {
	Device, SHA256 string
	Passed         *bool
}

func (m *manualCheck) decode(w http.ResponseWriter, r *http.Request) bool {
	return json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(m) == nil && m.Passed != nil && m.Device != "" && len(m.SHA256) == 64
}
