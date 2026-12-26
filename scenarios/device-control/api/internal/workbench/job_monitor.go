package workbench

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"path"
	"regexp"
	"sync"
	"time"

	basworkflows "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/workflows"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/workflows"
	actions "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	base "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/base"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/workbench/calendar"
)

const monitorMode = "local_observer"
const parallelMonitors = 2
const monitorWindow = 5 * time.Minute

// This is an explicit standing decision, never a stored browser credential.
// Only the private operator can issue it. The immutable active revision and
// fingerprint bind the exact local target, case sources, budgets and expiry.
type monitorGrant struct {
	Target      string `json:"target"`
	ApprovedAt  int64  `json:"approved_at"`
	ExpiresAt   int64  `json:"expires_at"`
	Fingerprint string `json:"fingerprint"`
}

type monitorPreview struct {
	grant     monitorGrant
	Approval  approval `json:"approval"`
	Target    string   `json:"target"`
	Cases     []string `json:"cases"`
	Steps     []string `json:"steps,omitempty"`
	Routes    []string `json:"routes"`
	ExpiresAt int64    `json:"expires_at"`
	NextAt    int64    `json:"next_at"`
}

var unsupportedMonitor = problem{400, "unsupported_monitor", "Choose a local observer that opens one scenario route and checks visible elements, without account data, variables or query parameters."}
var monitorReviewRequired = problem{428, "monitor_review_required", "Review the exact local routes and expiry before allowing automatic checks."}
var localRoute = regexp.MustCompile(`^/[a-zA-Z0-9_./-]{0,256}$`)
var visibleSelector = regexp.MustCompile(`^(@selector/[a-zA-Z0-9_./-]{1,160}|#[a-zA-Z_][a-zA-Z0-9_-]{0,127}|\[data-testid="[a-zA-Z0-9_.:-]{1,128}"\])$`)

// Workflow Health independently checks and pins all observer sources. A
// standing decision is narrower than a one-time review. Each case may open
// one literal local route and only test visibility. No profile, extraction,
// navigation arguments, tolerant steps, retries or branch recovery.
func monitorRoute(root, scenario string, catalog *workflows.ScenarioWorkflowCatalog, source string) (string, error) {
	for _, asset := range catalog.Cases {
		if asset.Path != source {
			continue
		}
		data, err := asset.ReadSource(root, 2<<20)
		if err != nil {
			return "", invalidAsset
		}
		def, err := workflows.DecodeDefinitionJSON(data)
		if err != nil || workflows.CheckLocalNavigation(def, scenario) != nil {
			return "", unsupportedMonitor
		}
		if _, err := visibilitySteps(def); err != nil {
			return "", err
		}
		nav := def.Nodes[0].GetAction().GetNavigate()
		if nav == nil || nav.GetDestinationType() != actions.NavigateDestinationType_NAVIGATE_DESTINATION_TYPE_SCENARIO || nav.GetWaitForSelector() != "" {
			return "", unsupportedMonitor
		}
		route := nav.GetScenarioPath()
		if route == "" {
			route = "/"
		}
		if !localRoute.MatchString(route) || path.Clean(route) != route {
			return "", unsupportedMonitor
		}
		return route, nil
	}
	return "", invalidAsset
}

// visibilitySteps is shared by local suites and saved browser checks.
// A passing run must prove at least one visible element after navigation.
func visibilitySteps(def *basworkflows.WorkflowDefinitionV2) ([]string, error) {
	settings := def.GetSettings()
	if workflows.CheckObserverDefinition(def) != nil || len(def.Nodes) < 2 || len(def.Nodes) > 32 ||
		len(def.Edges) != len(def.Nodes)-1 || settings.GetBrowserProfile() != nil || settings.GetUserAgent() != "" || settings.GetEntrySelector() != "" {
		return nil, unsupportedMonitor
	}
	nav := def.Nodes[0].GetAction().GetNavigate()
	if nav == nil || nav.GetWaitForSelector() != "" {
		return nil, unsupportedMonitor
	}
	selectors := make([]string, 0, len(def.Nodes)-1)
	for i, node := range def.Nodes {
		opts := node.GetExecutionSettings()
		if opts.GetResilience() != nil || opts.GetContinueOnError() {
			return nil, unsupportedMonitor
		}
		if i == 0 {
			continue
		}
		edge := def.Edges[i-1]
		if edge.Source != def.Nodes[i-1].Id || edge.Target != node.Id || edge.GetSourceHandle() != "" || edge.GetTargetHandle() != "" || edge.GetType() != 0 {
			return nil, unsupportedMonitor
		}
		act := node.GetAction()
		wait, assert := act.GetWait(), act.GetAssert()
		switch {
		case wait != nil && wait.GetState() == actions.WaitState_WAIT_STATE_VISIBLE && visibleSelector.MatchString(wait.GetSelector()):
			selectors = append(selectors, wait.GetSelector())
		case assert != nil && assert.GetMode() == base.AssertionMode_ASSERTION_MODE_VISIBLE && !assert.GetNegated() && assert.GetExpected() == nil && visibleSelector.MatchString(assert.GetSelector()):
			selectors = append(selectors, assert.GetSelector())
		default:
			return nil, unsupportedMonitor
		}
	}
	return selectors, nil
}

func (s *service) canEnroll(r *http.Request, owner string) bool {
	return s.monitorOwner != nil && s.monitorOwner(owner) && s.browser != nil && s.browser.PrivateStudio(r)
}

func bindMonitor(owner, id string, revision int, spec jobSpec, plan jobPlan, issued int64) monitorGrant {
	spec.Grant = nil
	g := monitorGrant{Target: plan.target(), ApprovedAt: issued, ExpiresAt: issued + int64(spec.ApprovalDays)*(24*time.Hour).Milliseconds()}
	h := sha256.New()
	_ = json.NewEncoder(h).Encode([]any{"local-observer/v1", owner, id, revision, spec, plan.root, plan.digest, plan.paths, plan.routes, g})
	g.Fingerprint = hex.EncodeToString(h.Sum(nil))
	return g
}

func (s *service) monitorReview(r *http.Request, owner string) (any, error) {
	var input struct {
		Revision int `json:"revision"`
	}
	if err := decode(r.Body, &input); err != nil {
		return nil, err
	}
	item, err := s.jobByID(r.Context(), owner, mux.Vars(r)["id"], input.Revision)
	if err != nil {
		return nil, err
	}
	if item.Active || item.Remaining == 0 {
		return nil, staleJob
	}
	a := approval{ID: uuid.NewString(), ExpiresAt: s.now().Add(monitorWindow).UnixMilli()}
	return s.reviewMonitor(r, owner, item, a)
}

// Recompute the signed review at activation, including all sources and the
// deployment namespace. Moving a schedule to a different instance cannot
// silently change the target of an existing decision.
func (s *service) reviewMonitor(r *http.Request, owner string, item job, a approval) (monitorPreview, error) {
	now := s.now()
	if !s.canEnroll(r, owner) {
		return monitorPreview{}, problem{403, "private_monitor", "Only the private local Studio owner can allow automatic checks."}
	}
	if item.Spec.Approval != monitorMode || item.Spec.Digest == "" || item.Spec.check(now) != nil || a.ID == "" || a.ExpiresAt <= now.UnixMilli() || a.ExpiresAt > now.Add(monitorWindow).UnixMilli() {
		return monitorPreview{}, monitorReviewRequired
	}
	if !s.scheduleReady(r.Context()) {
		return monitorPreview{}, scheduleUnavailable
	}
	if item.Spec.Kind == "suite" && !s.validation.available(r.Context()) {
		return monitorPreview{}, problem{503, "validation_unavailable", "Workflow Health is offline in this workspace. Reconnect it before allowing automatic checks."}
	}
	plan, err := s.observerPlan(r.Context(), owner, item.Spec)
	if err != nil {
		return monitorPreview{}, err
	}
	grant := bindMonitor(owner, item.ID, item.Revision+1, item.Spec, plan, a.ExpiresAt-monitorWindow.Milliseconds())
	next, err := calendar.NextOccurrence(item.Spec.Expression, item.Spec.Timezone, now)
	if err != nil || next.UnixMilli() >= grant.ExpiresAt {
		return monitorPreview{}, invalid("Choose a longer approval window or an earlier first check.")
	}
	a.Signature = hex.EncodeToString(s.sign(owner, "monitor:"+item.ID+":"+grant.Fingerprint, launch{Version: item.Revision, Inputs: map[string]string{"first": next.UTC().Format(time.RFC3339)}}, a))
	return monitorPreview{grant: grant, Approval: a, Target: grant.Target, Cases: plan.paths, Steps: plan.descriptions, Routes: plan.routes, ExpiresAt: grant.ExpiresAt, NextAt: next.UnixMilli()}, nil
}

func (s *service) activateMonitor(r *http.Request, owner string, item *job, a approval) error {
	review, err := s.reviewMonitor(r, owner, *item, a)
	if err != nil {
		return err
	}
	if !hmac.Equal([]byte(review.Approval.Signature), []byte(a.Signature)) {
		return monitorReviewRequired
	}
	item.Spec.Grant = &review.grant
	item.NextAt = review.NextAt
	return nil
}

func (s *service) monitorCurrent(ctx context.Context, owner string, run jobRun, plan jobPlan) bool {
	if s.monitorOwner == nil || !s.monitorOwner(owner) || !s.scheduleReady(ctx) || ctx.Err() != nil {
		return false
	}
	item, err := s.jobByID(ctx, owner, run.JobID, run.Revision)
	if err != nil || !item.Active || item.Spec.Grant == nil || run.Spec.Grant == nil {
		return false
	}
	g := *item.Spec.Grant
	now := s.now().UnixMilli()
	if now < g.ApprovedAt || now >= g.ExpiresAt || g != *run.Spec.Grant {
		return false
	}
	item.Spec.Grant, run.Spec.Grant = nil, nil
	return item.Spec == run.Spec && g == bindMonitor(owner, item.ID, item.Revision, item.Spec, plan, g.ApprovedAt)
}

type dueMonitor struct {
	owner string
	item  job
}

// Drain quick checks within the same wake instead of consuming one minute
// per pair. Let human review reservations complete first. Cron owns these
// workers and waits for them on shutdown.
func (s *service) runMonitors(ctx context.Context, due []dueMonitor) error {
	if len(due) == 0 {
		return nil
	}
	queue := make(chan int, len(due))
	for i := range due {
		queue <- i
	}
	close(queue)
	errs := make([]error, len(due))
	var workers sync.WaitGroup
	for range min(parallelMonitors, len(due)) {
		workers.Go(func() {
			for i := range queue {
				if ctx.Err() != nil {
					return
				}
				errs[i] = s.runMonitor(ctx, due[i])
			}
		})
	}
	workers.Wait()
	return errors.Join(errs...)
}
func (s *service) runMonitor(ctx context.Context, due dueMonitor) error {
	child, release := s.monitors.begin(ctx, monitorKey{due.owner, due.item.ID, due.item.Revision})
	if child == nil {
		return nil
	}
	defer release()
	run, err := s.reserve(child, due.owner, due.item, s.now(), false)
	if err == nil && run.Status == "running" {
		_, err = s.executeOccurrence(child, due.owner, run, dispatchOptions{})
	}
	if errors.Is(err, errConcurrent) || errors.Is(err, context.Canceled) {
		return nil
	}
	return err
}

// Cron owns these tasks and drains them on shutdown. A saturated minute leaves
// another due check unclaimed for the next tick. Pausing cancels the owner wait.
type monitorKey struct {
	owner, id string
	revision  int
}

type activeMonitors struct {
	mu      sync.Mutex
	cancels map[monitorKey]context.CancelFunc
}

func (m *activeMonitors) begin(parent context.Context, key monitorKey) (context.Context, func()) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.cancels) >= parallelMonitors || m.cancels[key] != nil {
		return nil, nil
	}
	if m.cancels == nil {
		m.cancels = map[monitorKey]context.CancelFunc{}
	}
	ctx, cancel := context.WithCancel(parent)
	m.cancels[key] = cancel
	return ctx, func() {
		cancel()
		m.mu.Lock()
		delete(m.cancels, key)
		m.mu.Unlock()
	}
}
func (m *activeMonitors) stop(key monitorKey) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if cancel := m.cancels[key]; cancel != nil {
		cancel()
	}
}
