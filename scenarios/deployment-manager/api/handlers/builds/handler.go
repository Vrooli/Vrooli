// Package builds coordinates private validation runs. Only the release
// service can promote a qualified candidate or publish to a destination.
package builds

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"deployment-manager/handlers/planner"
	"deployment-manager/internal/authz"
	"deployment-manager/shared"
	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/storage"
	repocontract "github.com/vrooli/repo-contract-go"
)

type Step struct {
	ID    string `json:"id"`
	State string `json:"state"`
}
type Artifact struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Bytes  int64  `json:"bytes"`
}
type BuildTrack struct {
	Findings     map[string]PhaseFindings `json:"findings,omitempty"`
	PhaseIndex   int                      `json:"phase_index,omitempty"`
	PhaseTotal   int                      `json:"phase_total,omitempty"`
	EmulatorRuns map[string]string        `json:"emulator_runs,omitempty"`
	Reports      []DeviceReport           `json:"reports,omitempty"`
	ID           string                   `json:"id"`
	Name         string                   `json:"name"`
	Owner        string                   `json:"owner"`
	State        string                   `json:"state"`
	Steps        []Step                   `json:"steps"`
	JobID        string                   `json:"job_id,omitempty"`
	Message      string                   `json:"message,omitempty"`
	Target       string                   `json:"target,omitempty"`
	Artifacts    []Artifact               `json:"artifacts,omitempty"`
}
type Build struct {
	Digest     string              `json:"digest,omitempty"`
	ID         string              `json:"id"`
	Scenario   string              `json:"scenario"`
	Version    string              `json:"version"`
	Commit     string              `json:"commit"`
	Platforms  []string            `json:"platforms"`
	Devices    map[string][]string `json:"devices"`
	Gaps       []string            `json:"gaps"`
	Tracks     []BuildTrack        `json:"tracks"`
	StartedAt  time.Time           `json:"started_at"`
	FinishedAt *time.Time          `json:"finished_at,omitempty"`
}
type Handler struct {
	checking sync.Map
	dir      string
	permit   func(context.Context, string) error
	auth     authn.Config
	mu       sync.Mutex
	active   map[string]context.CancelFunc
	worker   func(context.Context, Build, BuildTrack, func(BuildTrack))
}

func NewHandler(auth ...authn.Config) *Handler {
	h := &Handler{active: map[string]context.CancelFunc{}}
	if len(auth) > 0 {
		h.auth = auth[0]
	}
	h.worker = h.execute
	resolver, err := storage.NewResolver(storage.ResolverConfig{AppID: "vrooli", Profile: storage.ProfileAuto})
	if err != nil {
		return h
	}
	namespace, err := storage.ScenarioNamespace("deployment-manager")
	if err != nil {
		return h
	}
	dir, err := resolver.Path(storage.Options{ScenarioID: namespace}, storage.ClassState, "builds")
	if err != nil || os.MkdirAll(dir, 0700) != nil {
		return h
	}
	h.dir = dir
	return h
}

const route = "/api/v1/builds"

func (h *Handler) RegisterRoutes(router *mux.Router) {
	router.HandleFunc(route, h.start).Methods("POST")
	router.HandleFunc(route, h.list).Methods("GET")
	router.HandleFunc(route+"/{id}", h.read).Methods("GET")
	router.HandleFunc(route+"/{id}/cancel", h.stop).Methods("POST")
	router.HandleFunc(route+"/{id}/files/{platform}", h.download).Methods("GET")
	router.HandleFunc(route+"/{id}/devices/{platform}", h.reportDevice).Methods("POST")
	router.HandleFunc(route+"/{id}/emulator", h.testEmulator).Methods("POST")
	router.HandleFunc(route+"/{id}/linux-launch", h.linuxLaunch).Methods("POST")
	h.RegisterReview(router)
	h.recoverRuns()
}

var scenarioName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,99}$`)
var releaseVersion = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[a-zA-Z0-9-]+(\.[a-zA-Z0-9-]+)*)?$`)
var labels = map[string]string{"linux": "Linux", "windows": "Windows", "macos": "macOS", "android": "Android", "ios": "iOS", "test-genie": "Test Genie"}

func scenarioSource(app string) (string, string, error) {
	root, err := repocontract.ResolveRepoRoot()
	if err != nil {
		return "", "", err
	}
	c, err := repocontract.LoadDefault(root)
	if err != nil {
		return "", "", err
	}
	dir, err := c.ScenarioRoot(root, app)
	if err != nil {
		return "", "", err
	}
	if file, err := os.Stat(filepath.Join(dir, ".vrooli", "service.json")); err != nil || !file.Mode().IsRegular() {
		return "", "", os.ErrNotExist
	}
	return root, dir, nil
}

func (h *Handler) WithPermission(permit func(context.Context, string) error) *Handler {
	h.permit = permit
	return h
}

func (h *Handler) canBuild(ctx context.Context) bool {
	return authz.RequireWrite(ctx) == nil && (authz.RequireReleaseDecision(ctx) == nil || h.permit != nil && h.permit(ctx, "pack") == nil)
}

func (h *Handler) start(w http.ResponseWriter, r *http.Request) {
	if !h.canBuild(r.Context()) {
		shared.JSONError(w, "Deployment write access is required.", 403)
		return
	}
	q, valid := decodeBuild(w, r)
	if !valid {
		shared.JSONError(w, "Choose an app, a valid version and at least one platform.", 400)
		return
	}
	root, _, err := scenarioSource(q.Scenario)
	if err != nil {
		shared.JSONError(w, "Choose an installed scenario.", 400)
		return
	}
	run := q.plan()
	_, err = planner.Validate(r.Context(), run.Platforms, run.Devices)
	if err != nil {
		shared.JSONError(w, err.Error(), 400)
		return
	}
	// Selecting devices reserves checks. Only a passing report closes a gap.
	run.Gaps = slices.Clone(run.Platforms)
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "--no-replace-objects", "rev-parse", "--verify", "HEAD^{commit}")
	cmd.Dir = root
	if out, err := cmd.Output(); err == nil {
		run.Commit = strings.TrimSpace(string(out))
	}
	run.StartedAt = time.Now().UTC()
	h.admit(w, run)
}

type buildRequest struct {
	Scenario  string              `json:"scenario"`
	Version   string              `json:"version"`
	Platforms []string            `json:"platforms"`
	Devices   map[string][]string `json:"devices"`
}

func decodeBuild(w http.ResponseWriter, r *http.Request) (buildRequest, bool) {
	var q buildRequest
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32768))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&q) != nil || decoder.Decode(new(any)) != io.EOF || !scenarioName.MatchString(q.Scenario) || len(q.Version) > 64 || !releaseVersion.MatchString(q.Version) || len(q.Platforms) < 1 || len(q.Platforms) > 5 {
		return q, false
	}
	return q, true
}

func (q buildRequest) plan() Build {
	run := Build{ID: uuid.NewString(), Scenario: q.Scenario, Version: q.Version, Platforms: q.Platforms, Devices: q.Devices}
	if run.Devices == nil {
		run.Devices = map[string][]string{}
	}
	for _, id := range append(slices.Clone(q.Platforms), "test-genie") {
		owner := "Scenario to Desktop"
		switch id {
		case "android", "ios":
			owner = "Scenario to " + labels[id]
		case "test-genie":
			owner = "Test Genie"
		}
		run.Tracks = append(run.Tracks, BuildTrack{ID: id, Name: labels[id], Owner: owner, State: "queued", Steps: queuedSteps(id)})
	}
	return run
}

func (h *Handler) admit(w http.ResponseWriter, run Build) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for id := range h.active {
		previous, err := h.Get(id)
		if err != nil {
			shared.JSONError(w, "Check build history before retrying.", 503)
			return
		}
		if previous.Scenario == run.Scenario {
			if previous.Version == run.Version && slices.Equal(previous.Platforms, run.Platforms) && sameDevices(previous.Devices, run.Devices) {
				shared.JSONOK(w, previous)
				return
			}
			shared.JSONError(w, "A build for this app is already running. Open it from the Street.", 409)
			return
		}
	}
	if err := h.save(run); err != nil {
		shared.JSONError(w, "Couldn’t reserve this build. Check workspace storage.", 503)
		return
	}
	h.launch(run, false)
	shared.JSONSuccess(w, run, 202)
}

func sameDevices(a, b map[string][]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if x, ok := b[k]; !ok || !slices.Equal(v, x) {
			return false
		}
	}
	return true
}

func (h *Handler) stop(w http.ResponseWriter, r *http.Request) {
	if !h.canBuild(r.Context()) {
		shared.JSONError(w, "Deployment write access is required.", 403)
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	cancel := h.active[mux.Vars(r)["id"]]
	if cancel == nil {
		shared.JSONError(w, "Build is no longer active.", 409)
		return
	}
	cancel()
	shared.JSONSuccess(w, map[string]bool{"requested": true}, 202)
}

func (h *Handler) read(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	run, err := h.Get(mux.Vars(r)["id"])
	if err != nil {
		shared.JSONError(w, "Build record unavailable.", 404)
		return
	}
	shared.JSONOK(w, run)
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	runs, err := h.history()
	if err != nil {
		shared.JSONError(w, "Can’t read build history.", 503)
		return
	}
	shared.JSONOK(w, runs[:min(20, len(runs))])
}

func (h *Handler) history() ([]Build, error) {
	files, err := os.ReadDir(h.dir)
	if err != nil {
		return nil, err
	}
	runs := []Build{}
	for _, file := range files {
		if id, ok := strings.CutSuffix(file.Name(), ".build.json"); ok {
			run, err := h.Get(id)
			if err != nil {
				return nil, err
			}
			runs = append(runs, run)
		}
	}
	slices.SortFunc(runs, func(a, b Build) int {
		if (a.FinishedAt == nil) != (b.FinishedAt == nil) {
			if a.FinishedAt == nil {
				return -1
			}
			return 1
		}
		return b.StartedAt.Compare(a.StartedAt)
	})
	return runs, nil
}

func (h *Handler) Get(id string) (Build, error) {
	var run Build
	if h.dir == "" || uuid.Validate(id) != nil {
		return run, os.ErrNotExist
	}
	data, err := h.readRecord(id + ".build.json")
	if err != nil {
		return run, err
	}
	if json.Unmarshal(data, &run) != nil || id != run.ID {
		return Build{}, errors.New("invalid build record")
	}
	run.Digest = fmt.Sprintf("%x", sha256.Sum256(data))
	return run, nil
}

func (h *Handler) save(run Build) error {
	if h.dir == "" {
		return os.ErrNotExist
	}
	run.Digest = ""
	data, err := json.Marshal(run)
	if err != nil {
		return err
	}
	return storage.WriteFileAtomic(filepath.Join(h.dir, run.ID+".build.json"), data, 0600)
}

// NewIsolatedHandler binds execution to an isolated workspace and producer.
func NewIsolatedHandler(dir string, worker func(context.Context, Build, BuildTrack, func(BuildTrack))) *Handler {
	return &Handler{dir: dir, worker: worker, active: map[string]context.CancelFunc{}}
}

// Keep receipt reads under the build store even if a local file is replaced
// with a link while a build is being recovered.
func (h *Handler) readRecord(path string) ([]byte, error) {
	if h.dir == "" {
		return nil, os.ErrNotExist
	}
	root, err := os.OpenRoot(h.dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return root.ReadFile(path)
}
