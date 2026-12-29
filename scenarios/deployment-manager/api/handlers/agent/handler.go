package agent

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect"
	site "deployment-manager/handlers/shops"
	"deployment-manager/internal/authz"
	"deployment-manager/internal/repairtask/transport"
	"deployment-manager/internal/shops"
	"deployment-manager/shared"
	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
	repocontract "github.com/vrooli/repo-contract-go"
	manager "github.com/vrooli/vrooli/packages/agentmanager-client-go"
	domain "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/domain"
)

func RegisterRoutes(r *mux.Router, auth authn.Config, setup *Setup) {
	o := newOwner(auth)
	o.setup = setup
	o.register(r)
}

func (o owner) register(r *mux.Router) {
	r.HandleFunc("/api/v1/agent/provider/{shop}", o.provider).Methods(http.MethodGet)
	r.HandleFunc("/api/v1/agent/tasks/{approval}", o.handle).Methods(http.MethodGet, http.MethodPost, http.MethodDelete)
}

type receipt struct {
	Observation *site.AgentObservation `json:"observation,omitempty"`
	Setup       *setupReceipt          `json:"setup,omitempty"`
	ID          string                 `json:"run_id"`
	Status      string                 `json:"status"`
	Progress    int32                  `json:"progress"`
	Files       int32                  `json:"files"`
	Review      string                 `json:"review_url,omitempty"`
}

func (o owner) handle(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	actor := authz.HumanReporter(r.Context())
	if actor == "" {
		shared.JSONError(w, "Sign in as an operator with permission to delegate deployment work.", 403)
		return
	}
	approval, err := uuid.Parse(mux.Vars(r)["approval"])
	if err != nil || approval == uuid.Nil {
		shared.JSONError(w, "This task reference is invalid.", 400)
		return
	}
	id := taskID(actor, approval.String())
	p, ok := readPlan(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	r = r.WithContext(ctx)
	svc, err := o.connect(r)
	if err != nil {
		failure(w, err)
		return
	}
	run, err := o.operate(ctx, svc, r.Method, id, actor, &p)
	if err != nil {
		failure(w, err)
		return
	}
	shared.JSONOK(w, o.receipt(r, run, p))
}

func readPlan(w http.ResponseWriter, r *http.Request) (plan, bool) {
	var p plan
	if r.Method != http.MethodPost {
		return p, true
	}
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32768))
	dec.DisallowUnknownFields()
	if media != "application/json" || dec.Decode(&p) != nil || dec.Decode(new(any)) != io.EOF || !p.valid() {
		shared.JSONError(w, "Check the selected issues and limits. Leave out credentials and keep the reviewed fee within the ceiling.", 400)
		return p, false
	}
	apps, err := shops.AvailableApps()
	if slices.ContainsFunc(apps, func(a shops.App) bool { return a.ID == p.App }) {
		return p, true
	}
	if err != nil {
		shared.JSONError(w, "Couldn’t confirm this app in the workspace.", 503)
	} else {
		shared.JSONError(w, "Choose an installed app.", 400)
	}
	return p, false
}

var (
	errWorkspace  = errors.New("Couldn’t locate the deployment workspace.")
	errMissingRun = errors.New("No run confirmed. Check your sign-in or retry the original task.")
	errReceipt    = errors.New("unexpected run receipt")
)

func (o owner) operate(ctx context.Context, svc manager.Service, method, id, actor string, p *plan) (*domain.Run, error) {
	var run *domain.Run
	var err error
	tag := "deployment-manager-" + id
	if method == http.MethodPost {
		run, err = o.start(ctx, svc, id, actor, p)
	} else {
		run, err = lookup(ctx, svc, id, tag)
	}
	if err != nil {
		return nil, err
	}
	if !matches(run, tag, id) {
		return nil, errReceipt
	}
	if method != http.MethodDelete {
		return run, nil
	}
	if err = svc.StopRun(ctx, run.Id); err != nil {
		return nil, err
	}
	// A stop acknowledgement does not establish the terminal state.
	stopped, err := svc.GetRun(ctx, run.Id)
	if err != nil {
		return nil, err
	}
	if !matches(stopped, tag, id) || stopped.Id != run.Id {
		return nil, errReceipt
	}
	return stopped, nil
}

func (o owner) start(ctx context.Context, svc manager.Service, id, actor string, p *plan) (*domain.Run, error) {
	task, req := p.build(id, actor)
	// Admission persists the absolute root. Bind it before creation so an exact
	// retry still matches after the task has started.
	root, err := repocontract.ResolveRepoRoot()
	if err != nil {
		return nil, errWorkspace
	}
	task.ProjectRoot = root
	if p.CheckWebsite {
		if err := o.attachObservation(ctx, svc, task, req, p); err != nil {
			return nil, err
		}
	}
	if _, err = transport.SaveWithOwner(ctx, svc, task); err != nil {
		return nil, err
	}
	return svc.CreateRun(ctx, req)
}

func lookup(ctx context.Context, svc manager.Service, id, tag string) (*domain.Run, error) {
	// Tag search returns a lightweight list row without the idempotency key.
	// Check the full owner receipt before exposing or stopping this run.
	listed, err := svc.GetRunByTag(ctx, tag)
	if err != nil {
		return nil, err
	}
	if listed == nil {
		return nil, errMissingRun
	}
	if listed.TaskId != id || listed.Tag != tag || uuid.Validate(listed.Id) != nil {
		return nil, errReceipt
	}
	run, err := svc.GetRun(ctx, listed.Id)
	if err != nil {
		return nil, err
	}
	if run == nil {
		return nil, errMissingRun
	}
	if run.Id != listed.Id {
		return nil, errReceipt
	}
	return run, nil
}

func (o owner) receipt(r *http.Request, run *domain.Run, p plan) receipt {
	ctx := r.Context()
	state := strings.ToLower(strings.TrimPrefix(run.Status.String(), "RUN_STATUS_"))
	result := receipt{Observation: p.observation, ID: run.Id, Status: state, Progress: run.ProgressPercent, Files: run.ChangedFiles}
	if state != "running" && state != "pending" && state != "starting" && o.review != nil {
		linkCtx, stop := context.WithTimeout(ctx, 2*time.Second)
		defer stop()
		if base, e := o.review(r.WithContext(linkCtx)); e == nil && base != "" {
			result.Review = strings.TrimRight(base, "/") + "/runs/" + run.Id
		}
	}
	if r.Method == http.MethodDelete && o.setup != nil {
		o.setup.cancel(ctx, run.TaskId)
	}
	result.Setup = o.setup.status(ctx, run.TaskId, run.Id, p)
	return result
}

func matches(run *domain.Run, tag, id string) bool {
	return run != nil && uuid.Validate(run.Id) == nil && run.TaskId == id && run.Tag == tag && run.IdempotencyKey == tag
}

func failure(w http.ResponseWriter, err error) {
	switch err {
	case errMissingRun:
		shared.JSONError(w, err.Error(), 404)
		return
	case errWorkspace:
		shared.JSONError(w, err.Error(), 503)
		return
	}
	ownerFailure(w, err)
}

func ownerFailure(w http.ResponseWriter, err error) {
	code := connect.CodeOf(err)
	switch {
	case errors.Is(err, shared.ErrRepairApproval):
		shared.JSONError(w, shared.ErrRepairApproval.Error(), 412)
	case errors.Is(err, authn.ErrHumanRequired), errors.Is(err, authn.ErrCapability), errors.Is(err, shared.ErrRepairRefused), code == connect.CodePermissionDenied, code == connect.CodeUnauthenticated:
		shared.JSONError(w, "Sign in with access to Agent Manager and Deployment Manager, then retry.", 403)
	case code == connect.CodeFailedPrecondition, code == connect.CodeResourceExhausted, code == connect.CodeInvalidArgument:
		shared.JSONError(w, "Agent Manager couldn’t admit this task. Check its run permissions and available capacity.", 409)
	default:
		shared.JSONError(w, "Couldn’t confirm the run with Agent Manager. Retry this task to check again.", 503)
	}
}
