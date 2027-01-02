package ai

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

	"image-tools/internal/access"
	aigateway "image-tools/internal/aigateway"
	"image-tools/internal/backends"
	"image-tools/internal/capability"
	internaljobs "image-tools/internal/jobs"
	"image-tools/internal/models"
)

// Environment switches. Every value is optional; unset keeps the default.
const (
	EnvCloudFallback      = "IMAGE_TOOLS_CLOUD_FALLBACK"
	EnvCloudWaitBudget    = "IMAGE_TOOLS_CLOUD_WAIT_BUDGET"
	EnvCloudMaxJobUSD     = "IMAGE_TOOLS_CLOUD_MAX_JOB_USD"
	EnvCloudMaxDailyUSD   = "IMAGE_TOOLS_CLOUD_MAX_DAILY_USD"
	EnvCloudCostEstimates = "IMAGE_TOOLS_CLOUD_COST_ESTIMATES"
	EnvCloudCooldown      = "IMAGE_TOOLS_CLOUD_COOLDOWN"
)

// Gateway roles the routing policy chooses between.
const (
	RoleEditIdentity     = "image.edit.identity"
	RoleEditDefault      = "image.edit.default"
	RoleGenerateDefault  = "image.generate.default"
	RoleGenerateQuality  = "image.generate.quality"
	RoleVisionDefault    = "vision.default"
	routeLedgerWindow    = 24 * time.Hour
	routeLedgerRowLimit  = 2000
	routeChoiceLocal     = "local"
	routeChoiceCloud     = "cloud"
	routeReasonNoGPU     = "no_usable_gpu"
	routeReasonNoLocal   = "no_local_model"
	routeReasonWait      = "wait_budget_exceeded"
	routeReasonRequested = "caller_requested_cloud"

	// Reasons a job that could have used the cloud stays local (route_choice=local).
	routeStayPinned   = "local_model_pinned"
	routeStayLocalReq = "caller_requires_local"
	routeStayNotAllow = "cloud_not_permitted"
	routeStayCap      = "cloud_spend_cap"
	routeStayNoWait   = "no_wait_budget"
	routeStayCooldown = "cloud_cooldown"
	routeStayConsent  = "consent_required"

	// routeReasonFellBack marks a job whose cloud attempt was refused before any
	// billing and which went back to its original local route.
	routeReasonFellBack = "cloud_unavailable_fell_back_local"

	// MetaCloudRefusedAt and MetaCloudRefusal record a refused cloud route on a
	// job. The cooldown reads the first from the job table.
	MetaCloudRefusedAt = "route_cloud_refused_at"
	MetaCloudRefusal   = "route_cloud_refusal"
)

// EditStyle values for AIParams.edit_style / PlanRequest.EditStyle.
const (
	EditStyleIdentity = "identity"
	EditStyleStylized = "stylized"
)

var ErrSpendUnavailable = internaljobs.Refused("spending_unavailable", fmt.Errorf("%w: could not verify online spending", ErrSpendCap))

// ErrSpendCap stops an online route before billing. A missing ledger is a
// separate, retryable failure. Raising a limit cannot repair it.
var ErrSpendCap = internaljobs.Refused("spending", errors.New("ai: cloud spend cap"))

// RouteConfig governs automatic cloud use and spend checks. A zero value leaves routing inactive.
type RouteConfig struct {
	// Active turns the policy on. DefaultRouteConfig sets it.
	Active bool
	// Enabled allows automatic cloud use (GPU-less preference and wait-budget
	// re-route) when the caller states no preference. A caller's
	// fallback_policy=local_only always wins.
	Enabled bool
	// WaitBudget is how long a job may wait for local admission before it is
	// re-routed. Zero disables the wait trigger.
	WaitBudget time.Duration
	// MaxJobUSD and MaxDailyUSD are the per-job and rolling 24-hour caps.
	MaxJobUSD   float64
	MaxDailyUSD float64
	// CostEstimates is the per-role ceiling used BEFORE a call, because the real
	// cost is only known afterwards. Recorded cost_usd replaces it in the ledger.
	CostEstimates map[string]float64
	// DefaultEstimateUSD prices a role with no entry above.
	DefaultEstimateUSD float64
	// Cooldown pauses automatic cloud routing after a cloud route is refused
	// before billing (no credits, provider unavailable, authentication), so each
	// waiting job does not meet the same refusal in turn. Zero disables it. A
	// caller who demands the cloud is never held back by it.
	Cooldown time.Duration
}

// DefaultRouteConfig carries the operator-approved routing limits.
func DefaultRouteConfig() RouteConfig {
	return RouteConfig{
		Active:             true,
		Enabled:            true,
		WaitBudget:         10 * time.Minute,
		MaxJobUSD:          0.25,
		MaxDailyUSD:        3,
		DefaultEstimateUSD: 0.15,
		Cooldown:           30 * time.Minute,
		CostEstimates: map[string]float64{
			RoleEditIdentity:      0.14,
			RoleEditDefault:       0.05,
			RoleGenerateDefault:   0.05,
			RoleGenerateQuality:   0.14,
			"image.generate.fast": 0.03,
			// Vision roles answer in text: a call costs a fraction of a cent, so
			// a caption never counts as an image against the daily cap.
			RoleVisionDefault: 0.005,
		},
	}
}

// RouteConfigFromEnv rejects invalid limits before any job can incur a charge.
func RouteConfigFromEnv(getenv func(string) string) (RouteConfig, error) {
	cfg := DefaultRouteConfig()
	if raw := strings.TrimSpace(getenv(EnvCloudFallback)); raw != "" {
		switch strings.ToLower(raw) {
		case "1", "true", "yes", "on":
			cfg.Enabled = true
		case "0", "false", "no", "off":
			cfg.Enabled = false
		default:
			return cfg, fmt.Errorf("%s: %q is not on/off", EnvCloudFallback, raw)
		}
	}
	for _, option := range []struct {
		name  string
		value *time.Duration
	}{
		{EnvCloudWaitBudget, &cfg.WaitBudget}, {EnvCloudCooldown, &cfg.Cooldown},
	} {
		if raw := strings.TrimSpace(getenv(option.name)); raw != "" {
			d, err := time.ParseDuration(raw)
			if err != nil || d < 0 {
				return cfg, fmt.Errorf("%s: %q is not a non-negative duration such as 10m", option.name, raw)
			}
			*option.value = d
		}
	}
	err := cfg.readPrices(getenv)
	return cfg, err
}

func (c *RouteConfig) readPrices(getenv func(string) string) error {
	for _, option := range []struct {
		name  string
		value *float64
	}{
		{EnvCloudMaxJobUSD, &c.MaxJobUSD}, {EnvCloudMaxDailyUSD, &c.MaxDailyUSD},
	} {
		if raw := strings.TrimSpace(getenv(option.name)); raw != "" {
			v, ok := dollars(raw)
			if !ok {
				return fmt.Errorf("%s: %q is not a non-negative dollar amount such as 0.25", option.name, raw)
			}
			*option.value = v
		}
	}
	raw := strings.TrimSpace(getenv(EnvCloudCostEstimates))
	if raw == "" {
		return nil
	}
	for _, pair := range strings.Split(raw, ",") {
		role, value, _ := strings.Cut(pair, "=")
		role = strings.TrimSpace(role)
		v, ok := dollars(value)
		if role == "" || !ok || v <= 0 {
			return fmt.Errorf("%s: %q must be role=usd[,role=usd] with a positive cost", EnvCloudCostEstimates, pair)
		}
		c.CostEstimates[role] = v
	}
	return nil
}

func dollars(raw string) (float64, bool) {
	v, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	return v, err == nil && v >= 0 && !math.IsInf(v, 0)
}

func (c RouteConfig) estimate(role string, variations int) float64 {
	per, ok := c.CostEstimates[role]
	if !ok {
		per = c.DefaultEstimateUSD
	}
	return per * float64(max(variations, 1))
}

// JobSource supplies actual costs, queued commitments and refusals for the cooldown.
type JobSource interface {
	CloudLedger(ctx context.Context, limit int) (finished, pending []internaljobs.Job, err error)
	ListRouteRefusals(ctx context.Context, limit int) ([]internaljobs.Job, error)
}

// RouteState persists the cost quote and any permitted return to the original local route.
type RouteState struct {
	// Choice is where the job runs now: local or cloud.
	Choice string `json:"choice"`
	// Reason names why the cloud was chosen (empty while the job is local).
	Reason string `json:"reason,omitempty"`
	// Fallback arms the wait-budget re-route for a local job.
	Fallback          bool    `json:"fallback,omitempty"`
	WaitBudgetSeconds int     `json:"wait_budget_seconds,omitempty"`
	MaxCostUSD        float64 `json:"max_cost_usd,omitempty"`
	EstimatedCostUSD  float64 `json:"estimated_cost_usd,omitempty"`
	Role              string  `json:"role,omitempty"`
	RoleReason        string  `json:"role_reason,omitempty"`
	// Local* record the original local choice when the job moved to the cloud.
	LocalModel    string `json:"local_model,omitempty"`
	LocalProvider string `json:"local_provider,omitempty"`
	LocalTier     string `json:"local_tier,omitempty"`
	Rerouted      bool   `json:"rerouted,omitempty"`
	WaitedSeconds int    `json:"waited_seconds,omitempty"`
	// LocalPayload is the job's payload before it moved to the cloud, kept so a
	// refused cloud attempt can return the job to exactly its local route.
	LocalPayload          json.RawMessage `json:"local_payload,omitempty"`
	LocalEstimatedSeconds int             `json:"local_estimated_seconds,omitempty"`
	// CloudRefusedAt and CloudRefusal record a cloud route refused before
	// billing (RFC 3339 time and the provider's reason).
	CloudRefusedAt string `json:"cloud_refused_at,omitempty"`
	CloudRefusal   string `json:"cloud_refusal,omitempty"`
}

// cloudEligibleOp reports whether the gateway backend serves op.
func cloudEligibleOp(op string) bool {
	m, ok := capability.Get(op)
	return ok && m.Cloud != ""
}

// stylizedPrompt matches instructions that restyle the image (a change of
// medium or look) rather than edit something inside it.
var stylizedPrompt = regexp.MustCompile(`(?i)\b(anime|manga|cartoon\w*|comic\w*|illustrat\w*|cel[- ]?shad\w*|watercolou?r\w*|oil[- ]paint\w*|painting|painterly|sketch\w*|line[- ]?art|pixel[- ]?art|vector|flat colou?rs?|low[- ]poly|3d render\w*|claymation|ghibli|pop[- ]art|impressionis\w*|stylised|stylized|caricature|chibi|woodcut|ukiyo\W?e|concept art|digital art|in the style of|art style)\b`)

// ChooseCloudRole respects explicit roles and edit styles. Without a style signal, preserve identity.
func ChooseCloudRole(op, callerRole, editStyle, qualityPolicy, prompt string) (role, reason string) {
	if r := strings.TrimSpace(callerRole); r != "" {
		return r, "caller named the role"
	}
	if m, ok := capability.Get(op); ok && m.Cloud == "generate" {
		if qualityPolicy == "quality" {
			return RoleGenerateQuality, "quality policy asked for the quality generator"
		}
		return RoleGenerateDefault, "default generator"
	}
	switch strings.ToLower(strings.TrimSpace(editStyle)) {
	case EditStyleIdentity:
		return RoleEditIdentity, "edit_style=identity"
	case EditStyleStylized, "stylised":
		return RoleEditDefault, "edit_style=stylized"
	}
	if m := stylizedPrompt.FindString(prompt); m != "" {
		return RoleEditDefault, fmt.Sprintf("prompt restyles the image (%q)", strings.ToLower(m))
	}
	return RoleEditIdentity, "no restyle in the prompt; keeping the subject's identity"
}

func (e *Engine) now() time.Time {
	if e.deps.Now != nil {
		return e.deps.Now()
	}
	return time.Now()
}

// Spending contains only the caller's amounts and public service limits. The
// daily ledger also includes other owners and stays inside the engine.
type Spending struct {
	RecordedUSD        float64   `json:"recorded_usd"`
	PendingUSD         float64   `json:"pending_usd"`
	ResetsAt           time.Time `json:"resets_at"`
	DailyLimitUSD      float64   `json:"daily_limit_usd"`
	DefaultJobLimitUSD float64   `json:"default_job_limit_usd"`
}

type spendingLedger struct {
	Spending
	dailyRecorded, dailyPending float64
}

// MonthlySpending uses the same UTC month and quotes that gate paid jobs.
// The UI shows this separately from a household license or a provider bill.
func (e *Engine) MonthlySpending(ctx context.Context) (Spending, error) {
	ledger, err := e.cloudSpend(ctx, "", e.now())
	return ledger.Spending, err
}

func (e *Engine) cloudSpend(ctx context.Context, self string, ref time.Time) (spendingLedger, error) {
	var s spendingLedger
	history := e.deps.Jobs
	if history == nil {
		return s, errors.New("the job history that records cloud cost is not wired")
	}
	finished, active, err := history.CloudLedger(ctx, routeLedgerRowLimit)
	if err != nil {
		return s, fmt.Errorf("read cloud costs: %w", err)
	}
	owner := access.Owner(ctx)
	now := e.now().UTC()
	s.dailyRecorded, s.RecordedUSD, err = finishedSpend(finished, self, owner, now)
	if err != nil {
		return spendingLedger{}, err
	}
	s.ResetsAt = time.Date(now.Year(), now.Month()+1, 1, 0, 0, 0, 0, time.UTC)
	s.DailyLimitUSD = e.deps.Route.MaxDailyUSD
	s.DefaultJobLimitUSD = e.deps.Route.MaxJobUSD
	for _, job := range active {
		// Queue priority only orders waiting work. A resumed job cannot
		// reclaim money already committed by a newer admission or execution.
		if job.ID == self || (self != "" && job.State == internaljobs.StateQueued && job.CreatedAt.After(ref)) {
			continue
		}
		est := e.deps.Route.pendingCost(job.Payload)
		s.dailyPending += est
		if billingOwner(job) == owner {
			s.PendingUSD += est
		}
	}
	return s, nil
}

func billingOwner(job internaljobs.Job) string {
	if job.Owner == "" {
		return access.LocalOwner
	}
	return job.Owner
}

func finishedSpend(jobs []internaljobs.Job, self, owner string, now time.Time) (day, month float64, err error) {
	cutoff := now.Add(-routeLedgerWindow)
	first := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	if len(jobs) >= routeLedgerRowLimit {
		last := jobs[len(jobs)-1].FinishedAt
		if last == nil || !last.Before(first) || !last.Before(cutoff) {
			return 0, 0, errors.New("the cost history is incomplete")
		}
	}
	for _, job := range jobs {
		if job.ID == self || job.FinishedAt == nil {
			continue
		}
		amount := recordedJobCost(job)
		if !job.FinishedAt.Before(cutoff) {
			day += amount
		}
		if !job.FinishedAt.Before(first) && billingOwner(job) == owner {
			month += amount
		}
	}
	return day, month, nil
}

func (c RouteConfig) pendingCost(raw []byte) float64 {
	var pl Payload
	if json.Unmarshal(raw, &pl) != nil || pl.Tier != backends.TierBYOK.String() {
		return 0
	}
	if pl.Route != nil && pl.Route.EstimatedCostUSD > 0 {
		return pl.Route.EstimatedCostUSD
	}
	return c.estimate(pl.Params["openrouter_role"], pl.Variations)
}

// recordedJobCost is the cost a finished job recorded: its total on success, or
// the known per-attempt costs in the gateway evidence of a failed one.
func recordedJobCost(job internaljobs.Job) float64 {
	if job.State == internaljobs.StateSucceeded {
		cost, _ := aigateway.ParseCostUSD(job.Meta)
		return cost
	}
	raw := job.Meta[internaljobs.MetaGatewayExecutionEvidence]
	if raw == "" {
		return 0
	}
	var evidence aigateway.Evidence
	if json.Unmarshal([]byte(raw), &evidence) != nil {
		return 0
	}
	total := 0.0
	for _, v := range evidence.Variations {
		if v.CostUSD != nil && *v.CostUSD > 0 && !math.IsNaN(*v.CostUSD) && !math.IsInf(*v.CostUSD, 0) {
			total += *v.CostUSD
		}
	}
	return total
}

func (e *Engine) quote(req PlanRequest, model models.Model) (time.Duration, *RouteState) {
	wait, cap := e.routeLimits(req)
	role, why := ChooseCloudRole(req.Operation, req.Role, req.EditStyle, req.QualityPolicy, req.Prompt)
	if models.IsVisionOperation(req.Operation) && model.Runtime.GatewayRole != "" {
		role, why = model.Runtime.GatewayRole, "the model row's gateway role"
	}
	return wait, &RouteState{Choice: routeChoiceLocal, MaxCostUSD: cap, EstimatedCostUSD: e.deps.Route.estimate(role, req.Variations), Role: role, RoleReason: why}
}
