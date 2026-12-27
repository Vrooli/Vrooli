package ai

// Route local work first. Check consent and cost before any paid route,
// including a queued fallback after the local wait budget expires.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"image-tools/internal/backends"
	"image-tools/internal/capability"
	internaljobs "image-tools/internal/jobs"
	"image-tools/internal/resolver"
	"image-tools/internal/safety"
)

// Quotes must fit in the remaining budget. Allow one rounding step for
// addition (e.g. 0.1 + 0.2), never an absolute allowance on a closed cap.
func exceedsBudget(used, quote, limit float64) bool {
	if !(used >= 0 && used < limit) || math.IsInf(limit, 0) {
		return true
	}
	return quote > limit || used+quote > math.Nextafter(limit, math.Inf(1))
}

// Admission must verify every cap, including any lower deployment cap after recovery.
func (e *Engine) checkSpend(ctx context.Context, self string, ref time.Time, estimate, maxJob float64) error {
	cfg := e.deps.Route
	maxJob = min(cfg.MaxJobUSD, maxJob)
	if !(estimate > 0) || math.IsInf(estimate, 0) {
		return ErrSpendUnavailable
	}
	if safety.OverBudget(exceedsBudget(0, estimate, maxJob)) {
		return fmt.Errorf("%w: estimated cost $%.2f exceeds the per-job cap $%.2f", ErrSpendCap, estimate, maxJob)
	}
	ledger, err := e.cloudSpend(ctx, self, ref)
	if err != nil {
		return ErrSpendUnavailable
	}
	if d := safety.FromContext(ctx); d != nil {
		settings, err := d.Settings(ctx)
		if err != nil {
			return ErrSpendUnavailable
		}
		month := ledger.RecordedUSD + ledger.PendingUSD
		if safety.OverBudget(exceedsBudget(month, estimate, settings.MonthlyUSD)) {
			return fmt.Errorf("%w: $%.2f recorded or committed plus $%.2f exceeds the monthly limit of $%.2f", ErrSpendCap, month, estimate, settings.MonthlyUSD)
		}
	}
	recorded, committed := ledger.dailyRecorded, ledger.dailyPending
	if safety.OverBudget(exceedsBudget(recorded+committed, estimate, cfg.MaxDailyUSD)) {
		return fmt.Errorf("%w: the rolling daily cap of $%.2f leaves too little room for this step ($%.3f estimated)", ErrSpendCap, cfg.MaxDailyUSD, estimate)
	}
	return nil
}

// routeLimits resolves the per-request knobs against the deployment defaults.
func (e *Engine) routeLimits(req PlanRequest) (waitBudget time.Duration, maxJob float64) {
	cfg := e.deps.Route
	waitBudget, maxJob = cfg.WaitBudget, cfg.MaxJobUSD
	if req.MaxWaitSeconds != nil {
		waitBudget = time.Duration(max(*req.MaxWaitSeconds, 0)) * time.Second
	}
	if req.MaxCostUSD != nil && *req.MaxCostUSD >= 0 {
		maxJob = min(maxJob, *req.MaxCostUSD)
	}
	return waitBudget, maxJob
}

func (e *Engine) stayLocal(req PlanRequest, pinned bool) string {
	if pinned {
		return routeStayPinned
	}
	if req.RequireGPU || req.ForceCPU || len(req.Adapters) > 0 {
		return routeStayLocalReq
	}
	switch strings.ToLower(strings.TrimSpace(req.FallbackPolicy)) {
	case "local_only":
		return routeStayLocalReq
	case "cloud_allowed", "any":
		return ""
	}
	if req.AllowBYOK || e.deps.Route.Enabled {
		return ""
	}
	return routeStayNotAllow
}

// MetaConsentBasis is the job meta key that says why consent was or was not
// needed: faces_detected=N, detector_unavailable, not_required_local, ...
const MetaConsentBasis = "consent_basis"

// ErrConsentRequired is returned when a route that leaves this machine needs the
// caller's consent affirmation and the request does not carry one.
var ErrConsentRequired = internaljobs.Refused("consent", errors.New("ai: consent affirmation required for this route"))

// cloudPreview uses the same confirmation fact and caller authority as the
// eventual admission. A local fallback is possible while planning.
func (e *Engine) cloudPreview(ctx context.Context, op, weight string, affirmed bool, faces safety.FaceCountFunc) (bool, string) {
	if e.deps.Gate == nil {
		return false, ""
	}
	need := e.deps.Gate.Confirmation(ctx, safety.Weight(weight), op, backends.TierBYOK.String(), faces)
	answer := need.Preview(ctx, affirmed)
	return !answer.Allowed, answer.Reason
}

// Only explicit cloud requests bypass the automatic fallback cooldown.
func demandsCloud(req PlanRequest) bool {
	return req.AllowBYOK || strings.TrimSpace(req.Role) != ""
}

// routePlan is the outcome of planRoute.
type routePlan struct {
	res      resolver.Resolution
	state    *RouteState
	warnings []string
	params   map[string]string
	// allowBYOK is true when the pinned provider is the cloud, which admission
	// must be allowed to revalidate.
	allowBYOK bool
}

// planRoute keeps an explicit cloud choice, an unavailable local model,
// and a viable local choice separate. Only the last can wait in the queue.
func (e *Engine) planRoute(ctx context.Context, req PlanRequest) (routePlan, error) {
	c, err := e.candidates(ctx, req)
	if err != nil {
		return routePlan{}, err
	}
	res, resolveErr := c.Resolve(ctx, c.req)
	out := routePlan{res: res}
	if !e.deps.Route.Active {
		return out, resolveErr
	}
	wait, state := e.quote(req, res.Model)
	out.state = state
	cloud := resolveErr == nil && res.Tier == backends.TierBYOK.String()
	if d := safety.FromContext(ctx); d != nil {
		if err := d.Route(ctx, req.Use); err != nil {
			if cloud || resolveErr != nil {
				return out, fmt.Errorf("%w: %v", ErrConsentRequired, err)
			}
			return out.local(routeStayConsent), nil
		}
	}
	if cloud {
		if err := e.checkRouteCost(ctx, out.state, false, "", e.now()); err != nil {
			return out, err
		}
		return out.cloud(res, routeReasonRequested), nil
	}
	return e.automaticRoute(ctx, c, req, out, wait, resolveErr)
}

func (p routePlan) local(reason string) routePlan {
	p.state.Reason = reason
	p.state.LocalModel, p.state.LocalProvider, p.state.LocalTier = p.res.Model.ID, p.res.Provider, p.res.Tier
	return p
}

func (p routePlan) cloud(res resolver.Resolution, reason string) routePlan {
	p.state.Choice, p.state.Reason = routeChoiceCloud, reason
	p.res, p.allowBYOK = res, true
	p.params = map[string]string{"openrouter_role": p.state.Role}
	return p
}

func (e *Engine) automaticRoute(ctx context.Context, c candidates, req PlanRequest, p routePlan, wait time.Duration, unavailable error) (routePlan, error) {
	if !cloudEligibleOp(req.Operation) {
		return routePlan{res: p.res}, unavailable
	}
	if reason := e.stayLocal(req, c.req.ModelOverride != ""); reason != "" {
		return p.local(reason), unavailable
	}
	if unavailable != nil {
		return e.noLocalRoute(ctx, c, req, p, unavailable)
	}
	p = p.local("")
	if blocked, why := e.cloudPreview(ctx, req.Operation, p.res.Weight, req.ConsentAffirmed, req.InputFaces); blocked {
		p.warnings = append(p.warnings, "cloud route not used for this job: "+why+" (affirm consent to allow it)")
		return p.local(routeStayConsent), nil
	}
	if err := e.checkRouteCost(ctx, p.state, !demandsCloud(req), "", e.now()); err != nil {
		p.warnings = append(p.warnings, "cloud route not available for this job: "+strings.TrimPrefix(err.Error(), ErrSpendCap.Error()+": "))
		if errors.Is(err, ErrCloudCooldown) {
			return p.local(routeStayCooldown), nil
		}
		return p.local(routeStayCap), nil
	}
	return p.preferGPU(ctx, c, req, wait), nil
}

func (e *Engine) noLocalRoute(ctx context.Context, c candidates, req PlanRequest, p routePlan, cause error) (routePlan, error) {
	s := p.state
	if err := e.checkRouteCost(ctx, s, !demandsCloud(req), "", e.now()); err != nil {
		return p, fmt.Errorf("%w (cloud fallback declined: %v)", cause, err)
	}
	cloud, err := c.cloud(ctx)
	if err != nil {
		return p, fmt.Errorf("%w (cloud fallback unavailable: %v)", cause, err)
	}
	if blocked, why := e.cloudPreview(ctx, req.Operation, cloud.Weight, req.ConsentAffirmed, req.InputFaces); blocked {
		return p, fmt.Errorf("%w (cloud fallback declined: %s)", cause, why)
	}
	s.LocalTier = "none"
	p.warnings = append(p.warnings, fmt.Sprintf("no local model can run %s on this host (%v); routed to the cloud role %s (estimated $%.2f, cap $%.2f)", req.Operation, cause, s.Role, s.EstimatedCostUSD, s.MaxCostUSD))
	return p.cloud(cloud, routeReasonNoLocal), nil
}

func (p routePlan) preferGPU(ctx context.Context, c candidates, req PlanRequest, wait time.Duration) routePlan {
	s := p.state
	if p.res.Tier == backends.TierLocalCPU.String() {
		cloud, err := c.cloud(ctx)
		if err == nil {
			p.warnings = append(p.warnings, fmt.Sprintf("this host has no usable GPU for %s; routed to the cloud role %s instead of the CPU model %q (estimated $%.2f, cap $%.2f; pass --fallback-policy local_only to stay local)", req.Operation, s.Role, p.res.Model.ID, s.EstimatedCostUSD, s.MaxCostUSD))
			return p.cloud(cloud, routeReasonNoGPU)
		}
		p.warnings = append(p.warnings, "cloud route preferred over the CPU model but unavailable: "+err.Error())
	}
	if len(p.res.Adapters) > 0 {
		return p.local(routeStayLocalReq)
	}
	if wait <= 0 {
		return p.local(routeStayNoWait)
	}
	s.Fallback = true
	s.WaitBudgetSeconds = int(math.Ceil(wait.Seconds()))
	return p
}

func (pl Payload) dueForCloud(waited time.Duration) bool {
	s := pl.Route
	return s != nil && s.Fallback && !s.Rerouted && s.WaitBudgetSeconds > 0 &&
		pl.Tier != backends.TierBYOK.String() && waited >= time.Duration(s.WaitBudgetSeconds)*time.Second
}

// RerouteToCloud moves a queued job at most once, subject to its pinned wait, consent and spend limits.
func (e *Engine) RerouteToCloud(ctx context.Context, job internaljobs.Job) (*internaljobs.Reroute, error) {
	if !e.deps.Route.Active || len(job.Payload) == 0 {
		return nil, nil
	}
	var pl Payload
	if err := json.Unmarshal(job.Payload, &pl); err != nil {
		return nil, nil
	}
	state, waited := pl.Route, e.now().Sub(job.CreatedAt)
	if !pl.dueForCloud(waited) {
		return nil, nil
	}
	if blocked, _ := e.cloudPreview(ctx, pl.Operation, string(capability.ConsentWeightFor(pl.Operation)), pl.ConsentAffirmed || pl.ConsentWaived, nil); blocked {
		return nil, nil
	}
	if err := e.checkRouteCost(ctx, state, true, job.ID, job.CreatedAt); err != nil {
		return nil, err
	}
	base, err := e.candidates(ctx, PlanRequest{Operation: pl.Operation, AllowBYOK: true, FallbackPolicy: "cloud_allowed", Role: state.Role})
	if err != nil {
		return nil, err
	}
	cloud, err := base.cloud(ctx)
	if err != nil {
		return nil, err
	}
	moved := *state
	moved.Choice, moved.Reason, moved.Rerouted, moved.Fallback = routeChoiceCloud, routeReasonWait, true, false
	moved.WaitedSeconds = int(waited.Seconds())
	// Keep the local route so a cloud refusal can return the job to it.
	moved.LocalPayload, moved.LocalEstimatedSeconds = append(json.RawMessage(nil), job.Payload...), job.EstimatedSeconds
	pl.ModelID, pl.Backend, pl.Tier, pl.GPU, pl.AllowBYOK = cloud.Model.ID, cloud.Provider, cloud.Tier, false, true
	pl.AutoAcquire, pl.GPUUUID, pl.RequireGPU = false, "", false
	pl.Params = cloneParams(pl.Params)
	if pl.Params["openrouter_role"] == "" {
		pl.Params["openrouter_role"] = moved.Role
	}
	pl.Route = &moved
	raw, err := json.Marshal(pl)
	if err != nil {
		return nil, err
	}
	return &internaljobs.Reroute{
		Payload:          raw,
		Lane:             LaneForTier(pl.Tier),
		EstimatedSeconds: e.deps.Registry.Evidence.Wait(ctx, pl.Operation, pl.ModelID, pl.Tier),
		Message: fmt.Sprintf("re-routed to the cloud (%s): waited %ds for local %s (%s) against a %ds budget; estimated $%.2f, cap $%.2f",
			moved.Role, moved.WaitedSeconds, moved.LocalModel, moved.LocalTier, state.WaitBudgetSeconds, moved.EstimatedCostUSD, moved.MaxCostUSD),
	}, nil
}

func (e *Engine) checkRouteCost(ctx context.Context, s *RouteState, automatic bool, self string, ref time.Time) error {
	if automatic {
		if err := e.checkCooldown(ctx); err != nil {
			return err
		}
	}
	return e.checkSpend(ctx, self, ref, s.EstimatedCostUSD, s.MaxCostUSD)
}

func (e *Engine) admitCloudSpend(ctx context.Context, job internaljobs.Job, pl Payload) error {
	cfg := e.deps.Route
	if !cfg.Active {
		return nil
	}
	s := RouteState{MaxCostUSD: cfg.MaxJobUSD}
	if pl.Route != nil {
		s = *pl.Route
	}
	// The pinned quote covers the full batch, including every variation.
	if s.EstimatedCostUSD <= 0 {
		s.EstimatedCostUSD = cfg.estimate(pl.Params["openrouter_role"], pl.Variations)
	}
	err := e.checkRouteCost(ctx, &s, s.Rerouted, job.ID, job.CreatedAt)
	if err != nil && s.Rerouted {
		code := "spend_cap"
		if errors.Is(err, ErrCloudCooldown) {
			code = "cloud_cooldown"
		}
		if back := e.fellBackLocal(pl, code, err); back != nil {
			return back
		}
	}
	return err
}

// ErrCloudCooldown is returned while automatic cloud routing is paused after a
// cloud route was refused before billing.
var ErrCloudCooldown = internaljobs.Refused("cooldown", errors.New("ai: cloud routing is paused"))

const routeRefusalRowLimit = 50

// A recent refusal before billing pauses automatic routing across restarts.
func (e *Engine) cloudCooldown(ctx context.Context) (until time.Time, active bool, err error) {
	cooldown := e.deps.Route.Cooldown
	if !e.deps.Route.Active || cooldown <= 0 {
		return time.Time{}, false, nil
	}
	if e.deps.Jobs == nil {
		return time.Time{}, true, errors.New("the job history that records cloud refusals is not wired")
	}
	jobs, err := e.deps.Jobs.ListRouteRefusals(ctx, routeRefusalRowLimit)
	if err != nil {
		return time.Time{}, true, fmt.Errorf("read recorded cloud refusals: %w", err)
	}
	now := e.now()
	for _, job := range jobs {
		at, perr := time.Parse(time.RFC3339, job.Meta[MetaCloudRefusedAt])
		if perr != nil {
			continue
		}
		if end := at.Add(cooldown); end.After(now) && end.After(until) {
			until, active = end, true
		}
	}
	return until, active, nil
}

// checkCooldown returns an ErrCloudCooldown-wrapped refusal while the pause holds.
func (e *Engine) checkCooldown(ctx context.Context) error {
	until, active, err := e.cloudCooldown(ctx)
	switch {
	case err != nil:
		return fmt.Errorf("%w: %v", ErrCloudCooldown, err)
	case active:
		return fmt.Errorf("%w until %s after a cloud route was refused (%s)", ErrCloudCooldown, until.UTC().Format("15:04:05Z"), EnvCloudCooldown)
	}
	return nil
}

var (
	refusalCode   = regexp.MustCompile(`"code"\s*:\s*"([a-z0-9_.-]+)"`)
	refusalStatus = regexp.MustCompile(`"http_status"\s*:\s*(\d{3})`)
	refusalDial   = regexp.MustCompile(`(?i)connection refused|no such host|dial tcp|service unavailable|http 503`)
)

// Only refusals known to precede billing are eligible for local fallback.
func cloudRefusal(err error) (string, bool) {
	if err == nil {
		return "", false
	}
	text := err.Error()
	if m := refusalCode.FindStringSubmatch(text); m != nil {
		switch m[1] {
		case "insufficient_credits", "payment_required", "unauthorized", "forbidden", "invalid_api_key", "missing_api_key",
			"authentication_failed", "missing_credentials", "provider_unavailable", "rate_limited", "quota_exceeded":
			return m[1], true
		}
	}
	if m := refusalStatus.FindStringSubmatch(text); m != nil {
		switch m[1] {
		case "401", "402", "403", "429", "503":
			return "http_" + m[1], true
		}
	}
	if refusalDial.MatchString(text) {
		return "provider_unreachable", true
	}
	return "", false
}

// refusalMeta is the record of a refused cloud route.
func (e *Engine) refusalMeta(code string, cause error) map[string]string {
	text := strings.Join(strings.Fields(cause.Error()), " ")
	if len(text) > 300 {
		text = text[:300] + "..."
	}
	return map[string]string{MetaCloudRefusedAt: e.now().UTC().Format(time.RFC3339), MetaCloudRefusal: code + ": " + text}
}

// Restore the exact local payload after an unbilled cloud refusal. Never repeat paid work.
func (e *Engine) fellBackLocal(pl Payload, code string, cause error) error {
	if pl.Route == nil || !pl.Route.Rerouted || len(pl.Route.LocalPayload) == 0 {
		return nil
	}
	var local Payload
	if err := json.Unmarshal(pl.Route.LocalPayload, &local); err != nil || local.Tier == backends.TierBYOK.String() {
		return nil
	}
	refusal := e.refusalMeta(code, cause)
	state := pl.Route
	if local.Route != nil {
		restored := *local.Route
		state = &restored
	} else {
		restored := *pl.Route
		state = &restored
	}
	state.Choice, state.Reason, state.Fallback, state.Rerouted = routeChoiceLocal, routeReasonFellBack, false, true
	state.WaitedSeconds = pl.Route.WaitedSeconds
	state.LocalPayload, state.LocalEstimatedSeconds = nil, 0
	state.CloudRefusedAt, state.CloudRefusal = refusal[MetaCloudRefusedAt], refusal[MetaCloudRefusal]
	local.Route = state
	raw, err := json.Marshal(local)
	if err != nil {
		return nil
	}
	meta := routeMeta(state, e.deps.Route)
	return &internaljobs.RouteBackError{
		Move: internaljobs.Reroute{
			Payload:          raw,
			Lane:             LaneForTier(local.Tier),
			EstimatedSeconds: pl.Route.LocalEstimatedSeconds,
			Message:          fmt.Sprintf("cloud route refused (%s); back on the local route %s (%s)", code, state.LocalModel, state.LocalTier),
			Meta:             meta,
		},
		Cause: cause,
	}
}

// Expose the route and its reason without retaining prompts or the serialized payload.
func routeMeta(state *RouteState, cfg RouteConfig) map[string]string {
	if state == nil {
		return nil
	}
	m := map[string]string{"route_choice": state.Choice}
	set := func(key, value string) {
		if value != "" {
			m[key] = value
		}
	}
	set("route_reason", state.Reason)
	if state.Rerouted {
		m["route_rerouted"] = "true"
		m["route_waited_seconds"] = strconv.Itoa(state.WaitedSeconds)
	}
	if state.Choice == routeChoiceLocal && state.Fallback {
		m["route_fallback"] = "armed"
	}
	if state.WaitBudgetSeconds > 0 {
		m["route_wait_budget_seconds"] = strconv.Itoa(state.WaitBudgetSeconds)
	}
	set(MetaCloudRefusedAt, state.CloudRefusedAt)
	set(MetaCloudRefusal, state.CloudRefusal)
	set("route_local_model", state.LocalModel)
	set("route_local_provider", state.LocalProvider)
	set("route_local_tier", state.LocalTier)
	set("route_role", state.Role)
	set("route_role_reason", state.RoleReason)
	m["route_max_cost_usd"] = strconv.FormatFloat(state.MaxCostUSD, 'f', -1, 64)
	if state.EstimatedCostUSD > 0 {
		m["route_estimated_cost_usd"] = strconv.FormatFloat(state.EstimatedCostUSD, 'f', -1, 64)
	}
	if cfg.Active {
		m["route_daily_cap_usd"] = strconv.FormatFloat(cfg.MaxDailyUSD, 'f', -1, 64)
	}
	return m
}

func cloneParams(in map[string]string) map[string]string {
	out := make(map[string]string, len(in)+1)
	for k, v := range in {
		out[k] = v
	}
	return out
}
