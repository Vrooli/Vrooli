// Package workbench owns local programs, schedules and their review receipts.
// Browser and native execution stay with their existing owners.
package workbench

import (
	"bytes"
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/agentaccess"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/landing"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/module"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/operator"
)

//go:embed schema.sql
var schema string

func Schema() string { return schema }

//go:embed browser_retention.sql
var browserRetentionSchema string

// BrowserRetentionSchema binds only after both domain schemas exist, including
// a fresh leased SQLite pool.
func BrowserRetentionSchema() string { return browserRetentionSchema }

type Database interface {
	BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error)
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// NativeProvider resolves both physical devices and private, short-lived
// emulator guests. The owner comes from the authenticated request only.
type NativeProvider interface {
	NativeController(owner, deviceID string) (*control.Service, bool)
	GuestController(owner, deviceID string) (*control.Service, bool)
}

type BrowserPlatform interface {
	projectSource
	SetRunProgramStore(agentaccess.RunProgramStore)
	ScheduleRegistrar
	BrowserRunner
	frameReader
}

type service struct {
	browser         BrowserRunner
	projects        projectSource
	auditor         landing.Auditor
	frames          frameReader
	comparator      frameComparator
	guest           func(owner, deviceID string) (guestRunner, bool)
	timers          ScheduleRegistrar
	validation      *validationOwner
	auth            authn.Config
	resolveScenario func(context.Context, string) (string, error)
	monitorOwner    func(string) bool
	monitors        activeMonitors
	releaseCancels  sync.Map // releaseKey -> context.CancelCauseFunc, live approvals only
	db              Database
	device          func(owner, deviceID string) (DeviceRunner, bool)
	catalog         *catalogIndex
	authorize       func(*http.Request) (string, bool)
	now             func() time.Time
	reviewKey       []byte
}

type operation func(*service, *http.Request, string) (any, error)

var routes = []struct {
	id, method, path, summary string
	run                       operation
}{
	{"browser_recording", "POST", "/recordings/program", "Open a stopped browser recording as a reusable draft", (*service).browserRecording},
	{"jobs", "GET", "/jobs", "List private schedules", (*service).listJobs},
	{"job", "PUT", "/jobs", "Save a paused schedule and bounded run policy", (*service).saveJob},
	{"job_active", "PUT", "/jobs/{id}/active", "Pause or activate a reviewed schedule", (*service).setJobActive},
	{"monitor_review", "POST", "/jobs/{id}/monitor-review", "Review anonymous checks and their expiry before activation", (*service).monitorReview},
	{"job_request", "POST", "/jobs/{id}/request", "Reserve one occurrence for review", (*service).requestReview},
	{"job_runs", "GET", "/job-runs", "List scheduled and one-time reviews", (*service).jobHistory},
	{"job_report", "GET", "/job-runs/{id}", "Inspect a scheduled occurrence", (*service).jobReport},
	{"job_review", "POST", "/job-runs/{id}/review", "Review one occurrence against current owner availability", (*service).reviewOccurrence},
	{"job_decision", "POST", "/job-runs/{id}/decide", "Decline or confirm one scoped review", (*service).decideOccurrence},
	{"programs", "GET", "/programs", "List current program drafts and bookmarks", (*service).programs},
	{"release_save", "PUT", "/releases", "Save a browser and Android release check by revision", (*service).saveRelease},
	{"release_remove", "DELETE", "/releases/{id}", "Remove a release check and its links, keeping source programs and evidence", (*service).removeRelease},
	{"release_review", "POST", "/releases/{id}/review", "Validate the pinned programs, test inputs and selected Android target", (*service).reviewRelease},
	{"release_run", "POST", "/releases/{id}/run", "Run one confirmed release check in the reviewed order", (*service).runRelease},
	{"release_runs", "GET", "/release-runs", "List linked browser and Android results", (*service).releaseHistory},
	{"release_report", "GET", "/release-runs/{id}", "Inspect the pinned release check and its original evidence links", (*service).releaseReport},
	{"release_stop", "POST", "/release-runs/{id}/stop", "Withdraw this release approval and stop unfinished work", (*service).stopRelease},
	{"release_forget", "DELETE", "/release-runs/{id}", "Remove a completed release link while keeping its original receipts", (*service).forgetRelease},
	{"save", "POST", "/programs", "Save a new immutable draft revision", (*service).save},
	{"draft", "GET", "/programs/{id}", "Open a program revision and its history", (*service).draft},
	{"bookmark", "PUT", "/bookmark", "Organize an asset by reference", (*service).bookmark},
	{"suite", "PUT", "/suites", "Save selected scenario cases as a private suite", (*service).saveSuite},
	{"handoff", "POST", "/suites/{id}/handoff", "Prepare the Workflow Health command for exactly the reviewed cases", (*service).handoff},
	{"check_profiles", "GET", "/check-profiles", "List reusable browser check profiles", (*service).checkProfiles},
	{"save_checks", "PUT", "/check-profiles", "Save a reusable browser check profile", (*service).saveChecks},
	{"delete_checks", "DELETE", "/check-profiles/{id}", "Remove a saved check profile without changing prior runs", (*service).deleteChecks},
	{"origins", "GET", "/origins", "Resolve private browser run links to draft revisions", (*service).origins},
	{"review", "POST", "/programs/{id}/review", "Validate a saved program and its selected targets", (*service).review},
	{"execute", "POST", "/programs/{id}/run", "Execute one confirmed program review", (*service).run},
	{"runs", "GET", "/runs", "List device program runs", (*service).runs},
	{"report", "GET", "/runs/{id}", "Inspect a private device run summary", (*service).report},
	{"catalog", "GET", "/catalog", "Index scenario-owned workflow assets", (*service).listCatalog},
	{"source", "GET", "/catalog/{id}", "Review a checked-in workflow at its source", (*service).source},
}

var Endpoints = func() []module.EndpointDescriptor {
	result := make([]module.EndpointDescriptor, len(routes))
	for i, r := range routes {
		result[i] = module.EndpointDescriptor{ID: "workbench_" + r.id, Method: r.method, Path: "/api/v1/workbench" + r.path, Summary: r.summary, Category: "workbench", RESTException: module.ThirdPartyJSONREST(r.method)}
	}
	return result
}()

func Module(db Database, provider NativeProvider, platform BrowserPlatform, auth authn.Config) module.Module {
	device := func(owner, deviceID string) (DeviceRunner, bool) {
		if provider == nil {
			return nil, false
		}
		runner, ok := provider.NativeController(owner, deviceID)
		return runner, ok && runner != nil
	}
	s := &service{auth: auth, resolveScenario: discovery.ResolveScenarioURLDefaultNoCLI, db: db, device: device, catalog: newCatalog(), authorize: operator.Authorize, now: time.Now, reviewKey: newReviewKey(), validation: localValidation(), monitorOwner: operator.IsLocalOwner}
	if provider != nil {
		s.guest = func(owner, id string) (guestRunner, bool) {
			device, ok := provider.GuestController(owner, id)
			return device, ok && device != nil
		}
	}
	s.browser, s.projects = platform, platform
	s.auditor = landing.LocalAuditor()
	s.frames = platform
	s.comparator = localComparator()
	if platform != nil {
		platform.SetRunProgramStore(agentPrograms{s})
	}
	if platform != nil && platform.RegisterReviewSweep(s.sweep) == nil {
		s.timers = platform
	}
	return s.module()
}

func (s *service) module() module.Module {
	return module.Module{Name: "workbench", Endpoints: Endpoints, Mount: func(router *mux.Router) {
		for i, r := range routes {
			router.HandleFunc(Endpoints[i].Path, func(w http.ResponseWriter, req *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("Cache-Control", "private, no-store")
				owner, ok := s.authorize(req)
				if !ok || owner == "" {
					sendError(w, problem{403, "owner_required", "Open the workbench as a local operator."})
					return
				}
				req, cancel := operator.WithDeadline(req)
				defer cancel()
				req.Body = http.MaxBytesReader(w, req.Body, 2<<20)
				value, err := r.run(s, req, owner)
				if err != nil {
					sendError(w, err)
					return
				}
				_ = json.NewEncoder(w).Encode(value)
			}).Methods(r.method)
		}
	}}
}

type problem struct {
	Status  int    `json:"-"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (p problem) Error() string     { return p.Message }
func invalid(message string) error  { return problem{400, "invalid_request", message} }
func conflict(message string) error { return problem{409, "conflict", message} }

var missing = problem{404, "not_found", "This item is unavailable in your workspace."}

func sendError(w http.ResponseWriter, err error) {
	var p problem
	if errors.Is(err, sql.ErrNoRows) {
		p = missing
	} else if !errors.As(err, &p) {
		p = problem{500, "storage_failed", "Unable to read or save this item. Refresh and try again."}
	}
	w.WriteHeader(p.Status)
	_ = json.NewEncoder(w).Encode(p)
}

func decode(in io.Reader, dst any) error {
	d := json.NewDecoder(in)
	d.DisallowUnknownFields()
	if err := d.Decode(dst); err != nil || d.Decode(&struct{}{}) != io.EOF {
		return invalid("Send one valid JSON document with the expected fields.")
	}
	return nil
}

func decodeRaw(data json.RawMessage, dst any) error { return decode(bytes.NewReader(data), dst) }
