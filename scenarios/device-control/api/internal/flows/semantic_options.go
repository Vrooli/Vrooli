package flows

import (
	"context"
	"errors"
	"math"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	inferencev1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/shared"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

const (
	SemanticOptionRole       = "decide.accurate"
	semanticOptionPrivacy    = "device-control.semantic-options:user-goal-and-visible-accessibility-controls"
	semanticFallbackOption   = "no_suitable_control"
	semanticOptionTimeout    = 2500 * time.Millisecond
	semanticColdStartTimeout = 20 * time.Second
	semanticFallbackTimeout  = 2500 * time.Millisecond
	semanticModelWarmTTL     = 4 * time.Minute
	semanticLeaseRole        = "decide.local.accurate"
	semanticLeaseMaxDwell    = 2 * time.Minute
	semanticLeaseQueueWait   = 20 * time.Second
	semanticLeaseRenewAhead  = 15 * time.Second
)

// SemanticOptionDeadlines allows a role's observed model to use a measured
// warm-call budget and a separate cold-load budget after residency expires.
type SemanticOptionDeadlines struct {
	Warm      time.Duration
	ColdStart time.Duration
}

// SemanticOptionController selects only executable controls and bounded
// navigation actions supported by the current accessibility snapshot. It
// abstains on low confidence or an invalid choice.
type SemanticOptionController struct {
	Gateway          DecisionRunner
	Timeout          time.Duration // Default warm-call deadline; retained for callers that tune it.
	ColdStartTimeout time.Duration
	FallbackTimeout  time.Duration
	WarmModelTTL     time.Duration
	DeadlinesByModel map[string]SemanticOptionDeadlines
	ThresholdByModel map[string]float64
	DefaultThreshold float64
	PolicyRevision   string
	modelMu          sync.Mutex
	lastModel        string
	modelWarmAt      time.Time
}

// HasExecutableOptions reports whether a complete semantic snapshot yields at
// least one uniquely addressable control or bounded navigation choice. The
// agent loop uses this before image fallback so an unresolvable accessibility
// tree can gain a visual observation without sending the same tree to a model
// that will necessarily abstain.
func (c *SemanticOptionController) HasExecutableOptions(world AgentWorld) bool {
	if c == nil {
		return false
	}
	return HasExecutableSemanticOptions(world)
}

// HasExecutableSemanticOptions reports whether a complete semantic snapshot
// contains a uniquely addressable control or bounded navigation choice. It is
// shared by local and Gateway planners when deciding whether image fallback
// can add useful grounding.
func HasExecutableSemanticOptions(world AgentWorld) bool {
	if world.Semantics == nil || world.Semantics.Truncated {
		return false
	}
	choiceSet := buildSemanticOptionChoiceSet(world)
	return len(choiceSet.ControlOptionIDs) > 0 || len(choiceSet.Options) > 0
}

// HasAddressableSemanticControls reports whether the current snapshot offers
// at least one uniquely resolvable visible control. Safe navigation keys and
// scroll choices can make a semantic decision executable without providing a
// target for the user's task, so they must not suppress image fallback.
func HasAddressableSemanticControls(world AgentWorld) bool {
	if world.Semantics == nil || world.Semantics.Truncated {
		return false
	}
	return len(buildSemanticOptionChoiceSet(world).ControlOptionIDs) > 0
}

type semanticLeaseSession struct {
	mu    sync.Mutex
	lease *inferencev1.AcquireLeaseResponse
}

type semanticLeaseSessionKey struct{}

// BeginRun attaches a lazy, run-scoped lease session. Acquisition happens only
// if a semantic decision is actually requested. The returned release function
// is safe to call more than once and uses a short detached cleanup context.
func (c *SemanticOptionController) BeginRun(ctx context.Context) (context.Context, func()) {
	if c == nil {
		return ctx, func() {}
	}
	if _, ok := c.Gateway.(ResidencyLeaseRunner); !ok {
		return ctx, func() {}
	}
	session := &semanticLeaseSession{}
	runCtx := context.WithValue(ctx, semanticLeaseSessionKey{}, session)
	var once sync.Once
	return runCtx, func() {
		once.Do(func() {
			session.mu.Lock()
			lease := session.lease
			session.lease = nil
			session.mu.Unlock()
			if lease == nil || lease.GetLeaseId() == "" {
				return
			}
			runner := c.Gateway.(ResidencyLeaseRunner)
			releaseCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
			defer cancel()
			_, _ = runner.ReleaseLease(releaseCtx, connect.NewRequest(&inferencev1.ReleaseLeaseRequest{LeaseId: lease.GetLeaseId()}))
		})
	}
}

func (c *SemanticOptionController) ensureLease(ctx context.Context) (*inferencev1.AcquireLeaseResponse, string, string) {
	runner, ok := c.Gateway.(ResidencyLeaseRunner)
	if !ok {
		return nil, "", "not_supported"
	}
	session, ok := ctx.Value(semanticLeaseSessionKey{}).(*semanticLeaseSession)
	if !ok || session == nil {
		return nil, "residency_session_missing", "refused"
	}
	session.mu.Lock()
	defer session.mu.Unlock()
	now := time.Now()
	if session.lease == nil {
		leaseCtx, cancel := context.WithTimeout(ctx, semanticLeaseQueueWait)
		defer cancel()
		resp, err := runner.AcquireLease(leaseCtx, connect.NewRequest(&inferencev1.AcquireLeaseRequest{
			ResourceRole: semanticLeaseRole, MaxDwellMs: semanticLeaseMaxDwell.Milliseconds(), QueueTimeoutMs: semanticLeaseQueueWait.Milliseconds(),
		}))
		if err != nil {
			return nil, "residency_acquire_failed", "acquire_failed"
		}
		if resp == nil || resp.Msg == nil || resp.Msg.GetStatus() != inferencev1.ResidencyLeaseStatus_RESIDENCY_LEASE_STATUS_ACQUIRED {
			if resp != nil && resp.Msg != nil && resp.Msg.GetReason() != "" {
				return nil, "residency_" + resp.Msg.GetReason(), "refused"
			}
			return nil, "residency_refused", "refused"
		}
		lease := resp.Msg
		if lease.GetLeaseId() == "" || lease.GetResourceRole() != semanticLeaseRole || strings.TrimSpace(lease.GetModel()) == "" || strings.TrimSpace(lease.GetDigest()) == "" || lease.GetDeclaredVramBytes() <= 0 || lease.GetExpiresAtUnixMs() <= now.UnixMilli() {
			if lease.GetLeaseId() != "" {
				cleanupCtx, cleanupCancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
				_, _ = runner.ReleaseLease(cleanupCtx, connect.NewRequest(&inferencev1.ReleaseLeaseRequest{LeaseId: lease.GetLeaseId()}))
				cleanupCancel()
			}
			return nil, "residency_identity_invalid", "identity_invalid"
		}
		session.lease = lease
		return lease, "", "acquired"
	}
	lease := session.lease
	if lease.GetResourceRole() != semanticLeaseRole || lease.GetLeaseId() == "" || lease.GetModel() == "" || lease.GetDigest() == "" {
		return nil, "residency_identity_invalid", "identity_invalid"
	}
	expires := time.UnixMilli(lease.GetExpiresAtUnixMs())
	leaseEvent := "reused"
	if time.Until(expires) <= semanticLeaseRenewAhead {
		renewCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		resp, err := runner.RenewLease(renewCtx, connect.NewRequest(&inferencev1.RenewLeaseRequest{LeaseId: lease.GetLeaseId(), MaxDwellMs: semanticLeaseMaxDwell.Milliseconds()}))
		if err != nil || resp == nil || resp.Msg == nil || resp.Msg.GetStatus() != inferencev1.ResidencyLeaseStatus_RESIDENCY_LEASE_STATUS_ACQUIRED || resp.Msg.GetLeaseId() != lease.GetLeaseId() || resp.Msg.GetResourceRole() != semanticLeaseRole || resp.Msg.GetExpiresAtUnixMs() <= now.UnixMilli() {
			return nil, "residency_renewal_failed", "renewal_failed"
		}
		lease.ExpiresAtUnixMs = resp.Msg.GetExpiresAtUnixMs()
		leaseEvent = "renewed"
	}
	if time.Now().UnixMilli() >= lease.GetExpiresAtUnixMs() {
		return nil, "residency_expired", "expired"
	}
	return lease, "", leaseEvent
}

func NewSemanticOptionController(gateway DecisionRunner) *SemanticOptionController {
	return &SemanticOptionController{
		Gateway: gateway, Timeout: semanticOptionTimeout, ColdStartTimeout: semanticColdStartTimeout,
		FallbackTimeout: semanticFallbackTimeout, WarmModelTTL: semanticModelWarmTTL, DefaultThreshold: 0.75, PolicyRevision: "builtin-semantic-policy-v1",
		DeadlinesByModel: map[string]SemanticOptionDeadlines{}, ThresholdByModel: map[string]float64{},
	}
}

func (c *SemanticOptionController) decisionDeadline(now time.Time) (time.Duration, string, string) {
	warm := c.Timeout
	if warm <= 0 {
		warm = semanticOptionTimeout
	}
	cold := c.ColdStartTimeout
	if cold <= 0 {
		cold = semanticColdStartTimeout
	}
	ttl := c.WarmModelTTL
	if ttl <= 0 {
		ttl = semanticModelWarmTTL
	}

	c.modelMu.Lock()
	defer c.modelMu.Unlock()
	if c.lastModel == "" {
		return cold, "cold_start", ""
	}
	model := c.lastModel
	policy := c.DeadlinesByModel[model]
	if !c.modelWarmAt.IsZero() {
		age := now.Sub(c.modelWarmAt)
		if age >= 0 && age < ttl {
			if policy.Warm > 0 {
				warm = policy.Warm
			}
			return warm, "warm_model", model
		}
	}
	if policy.ColdStart > 0 {
		cold = policy.ColdStart
	}
	return cold, "cold_model_reload", model
}

func (c *SemanticOptionController) noteWarmModel(model string) {
	if model == "" {
		return
	}
	c.modelMu.Lock()
	c.lastModel = model
	c.modelWarmAt = time.Now()
	c.modelMu.Unlock()
}

func (c *SemanticOptionController) invalidateModelResidency() {
	c.modelMu.Lock()
	c.modelWarmAt = time.Time{}
	c.modelMu.Unlock()
}

// Choose returns a semantic-target or key plan. used=false means abstain and
// the caller should use its configured generative fallback.
func (c *SemanticOptionController) Choose(ctx context.Context, world AgentWorld) (plan AgentPlan, evidence *AgentInferenceEvidence, used bool, err error) {
	if c == nil || c.Gateway == nil || world.Semantics == nil || world.Semantics.Truncated {
		return AgentPlan{}, nil, false, nil
	}
	choiceSet := buildSemanticOptionChoiceSet(world)
	// A complete screen can still provide an executable recovery choice when
	// it has no uniquely addressable controls (for example, Back or Home).
	// Skip the model only when the closed set contains no executable option.
	if len(choiceSet.ControlOptionIDs) == 0 && len(choiceSet.Options) == 0 {
		return AgentPlan{}, nil, false, nil
	}
	options := choiceSet.Options
	optionIDs := choiceSet.OptionIDs
	byID := choiceSet.ByID
	var lease *inferencev1.AcquireLeaseResponse
	leaseWaitMS := int64(0)
	leaseEvent := "not_requested_remote_route"
	if inferenceProfile(ctx) == sharedv1.Profile_PROFILE_LOCAL_ONLY {
		leaseEvent = "not_supported"
	}
	if _, leaseCapable := c.Gateway.(ResidencyLeaseRunner); leaseCapable && inferenceProfile(ctx) == sharedv1.Profile_PROFILE_LOCAL_ONLY {
		leaseStarted := time.Now()
		var reason string
		lease, reason, leaseEvent = c.ensureLease(ctx)
		leaseWaitMS = time.Since(leaseStarted).Milliseconds()
		if reason != "" {
			evidence := &AgentInferenceEvidence{Role: SemanticOptionRole, Outcome: reason, LatencyMS: leaseWaitMS, ResidencyLeaseMS: leaseWaitMS, ResidencyLeaseEvent: leaseEvent, ResidencyDecisionClass: "not_run", PolicyRevision: c.PolicyRevision, PrivacyClass: sharedv1.PrivacyClass_PRIVACY_CLASS_CONFIDENTIAL.String(), PrivacyProvenance: semanticOptionPrivacy}
			return AgentPlan{}, evidence, false, nil
		}
	}
	// Navigation options are explicit and have a bounded, reversible mapping.
	timeout, deadlineClass, deadlinePolicyModel := c.decisionDeadline(time.Now())
	residencyDecisionClass := deadlineClass
	if lease != nil {
		timeout = c.Timeout
		if timeout <= 0 {
			timeout = semanticOptionTimeout
		}
		if modelWarmTimeout := c.DeadlinesByModel[lease.GetModel()].Warm; modelWarmTimeout > 0 {
			timeout = modelWarmTimeout
		}
		deadlineClass = "warm_resident_lease"
		// An acquired lease can include queueing and model initialization. Keep
		// that admission distinct from later warm steps; the owner API currently
		// does not expose load-only duration or observed VRAM.
		if leaseEvent == "acquired" {
			residencyDecisionClass = "lease_acquired_state_unknown"
			if lease.GetResidencyMemoryObserved() {
				if lease.GetResidentBeforeAcquire() {
					residencyDecisionClass = "warm_resident_admission"
				} else {
					residencyDecisionClass = "cold_model_admission"
				}
			}
		} else {
			residencyDecisionClass = "warm_resident_lease"
		}
		deadlinePolicyModel = lease.GetModel()
	}
	callCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	evidence = &AgentInferenceEvidence{
		Role: SemanticOptionRole, Source: InferenceSourceFromContext(ctx), InputModalities: []string{"text", "accessibility"}, OptionIDs: optionIDs, ResidencyLeaseMS: leaseWaitMS, PrivacyClass: sharedv1.PrivacyClass_PRIVACY_CLASS_CONFIDENTIAL.String(),
		ResidencyLeaseEvent: leaseEvent, ResidencyDecisionClass: residencyDecisionClass,
		PrivacyProvenance: semanticOptionPrivacy, DeadlineMS: timeout.Milliseconds(), DeadlineClass: deadlineClass, DeadlinePolicyModel: deadlinePolicyModel, PolicyRevision: c.PolicyRevision,
	}
	if lease != nil {
		evidence.ResidencyModel = lease.GetModel()
		evidence.ResidencyDigest = lease.GetDigest()
		evidence.ResidencyDeclaredVRAMBytes = lease.GetDeclaredVramBytes()
		evidence.ResidencyResidentBeforeAcquire = lease.GetResidentBeforeAcquire()
		evidence.ResidencyMemoryObserved = lease.GetResidencyMemoryObserved()
		evidence.ResidencyEnsureMS = lease.GetEnsureResidentMs()
		evidence.ResidencyObservedVRAMBytes = lease.GetObservedVramBytes()
	}
	if metadata, capture := SemanticCalibrationMetadataFromContext(ctx); capture {
		evidence.CalibrationWorld = cloneSemanticCalibrationWorld(world)
		evidence.CalibrationRepresentation = metadata.Representation
		evidence.CalibrationScreenContext = metadata.ScreenContext
	}
	callStarted := time.Now()
	request := connect.NewRequest(&inferencev1.DecideRequest{
		// Keep option semantics in the typed closed set only. Repeating the
		// visible labels and current-screen data in state makes screen names
		// compete with options (and duplicates option text); the frozen
		// decide.fast fixture showed goal-only state was materially better.
		Role: SemanticOptionRole, State: "The user wants to: " + strings.TrimSpace(world.Goal),
		Questions: []*inferencev1.DecisionQuestion{{Id: "control", Type: inferencev1.DecisionQuestionType_DECISION_QUESTION_TYPE_CHOICE, Instructions: "Choose the one visible semantic control or reversible navigation key that best advances the goal. Choose no_suitable_control if the visible controls do not provide a safe next step.", Options: options}},
		Profile:   sharedv1.Profile_PROFILE_LOCAL_ONLY, PrivacyClass: sharedv1.PrivacyClass_PRIVACY_CLASS_CONFIDENTIAL, PrivacyProvenance: semanticOptionPrivacy,
	})
	if inferenceRoutingFromContext(ctx).Source == InferenceSourceVrooliCredit {
		request.Msg.RootOperationId = uuid.NewString()
		evidence.RootOperationID = request.Msg.GetRootOperationId()
	}
	if lease != nil {
		request.Msg.PinResourceRole = semanticLeaseRole
		request.Msg.ResidencyLeaseId = lease.GetLeaseId()
	} else if inferenceRoutingFromContext(ctx).Source == InferenceSourceOwnKey && UsesAgentManagerRunInference(ctx) {
		// Remote run-bound decisions are admitted by Gateway only through the
		// enum-constrained OpenRouter-backed classify path. Pin it explicitly so
		// a local residency preference cannot select an unusable resource route.
		request.Msg.PinResourceRole = "classify.fast"
	}
	evidence.GatewayCallAttempted = true
	response, callErr := c.Gateway.Decide(callCtx, request)
	evidence.GatewayDecideMS = time.Since(callStarted).Milliseconds()
	evidence.LatencyMS = leaseWaitMS + evidence.GatewayDecideMS
	if callErr != nil {
		evidence.Outcome = "gateway_error"
		if errors.Is(callErr, context.DeadlineExceeded) || errors.Is(callCtx.Err(), context.DeadlineExceeded) {
			evidence.Outcome = "deadline_exceeded"
			c.invalidateModelResidency()
		}
		return AgentPlan{}, evidence, false, nil
	}
	if response == nil || response.Msg == nil || response.Msg.GetError() != nil {
		evidence.Outcome = "gateway_rejected"
		return AgentPlan{}, evidence, false, nil
	}
	msg := response.Msg
	evidence.Provider = msg.GetProvider()
	evidence.Model = msg.GetModel()
	c.noteWarmModel(evidence.Model)
	evidence.ProviderCallsMade = 1
	if msg.GetUsage() != nil {
		usage := msg.GetUsage()
		if usage.GetInputTokensProvenance() != inferencev1.UsageProvenance_USAGE_PROVENANCE_UNSPECIFIED {
			v := usage.GetInputTokens()
			evidence.InputTokens = &v
			evidence.InputProvenance = usage.GetInputTokensProvenance().String()
		}
		if usage.GetOutputTokensProvenance() != inferencev1.UsageProvenance_USAGE_PROVENANCE_UNSPECIFIED {
			v := usage.GetOutputTokens()
			evidence.OutputTokens = &v
			evidence.OutputProvenance = usage.GetOutputTokensProvenance().String()
		}
		if usage.GetCostProvenance() != inferencev1.UsageProvenance_USAGE_PROVENANCE_UNSPECIFIED {
			v := usage.GetCostMicros()
			evidence.CostMicros = &v
			evidence.CostProvenance = usage.GetCostProvenance().String()
		}
	}
	if len(msg.GetAnswers()) != 1 {
		evidence.Outcome = "invalid_answer_count"
		return AgentPlan{}, evidence, false, nil
	}
	answer := msg.GetAnswers()[0]
	evidence.CandidateOptionID = answer.GetChoice()
	if answer.GetType() != inferencev1.DecisionQuestionType_DECISION_QUESTION_TYPE_CHOICE {
		evidence.Outcome = "invalid_answer_type"
		return AgentPlan{}, evidence, false, nil
	}
	if answer.GetChoice() == semanticFallbackOption {
		evidence.Outcome = "abstained_no_suitable_control"
		return AgentPlan{}, evidence, false, nil
	}
	threshold := c.ThresholdByModel[msg.GetModel()]
	if threshold == 0 {
		threshold = c.DefaultThreshold
		if threshold == 0 {
			threshold = 0.75
		}
	}
	evidence.AcceptanceThreshold = threshold
	if math.IsNaN(threshold) || math.IsInf(threshold, 0) || threshold < 0 || threshold > 1 {
		evidence.Outcome = "invalid_acceptance_threshold"
		return AgentPlan{}, evidence, false, nil
	}
	if answer.Confidence != nil {
		confidence := answer.GetConfidence()
		evidence.CandidateConfidence = &confidence
	}
	if answer.Confidence == nil {
		evidence.Outcome = "low_confidence"
		return AgentPlan{}, evidence, false, nil
	}
	confidence := answer.GetConfidence()
	if math.IsNaN(confidence) || math.IsInf(confidence, 0) || confidence < 0 || confidence > 1 {
		evidence.Outcome = "invalid_confidence"
		return AgentPlan{}, evidence, false, nil
	}
	if confidence < threshold {
		evidence.Outcome = "low_confidence"
		return AgentPlan{}, evidence, false, nil
	}
	selected, ok := byID[answer.GetChoice()]
	if !ok {
		evidence.Outcome = "invalid_choice"
		return AgentPlan{}, evidence, false, nil
	}
	evidence.Outcome = "selected"
	evidence.SelectedOptionID = answer.GetChoice()
	return selected, evidence, true, nil
}

// semanticOptionDescription keeps known toggle/selection state attached to its
// opaque typed option. This preserves state needed for a goal without putting
// the screen name or a duplicate option list into the decision state.
func semanticOptionDescription(label string, element strategy.SemanticElement) string {
	var states []string
	if element.Selected != nil {
		if *element.Selected {
			states = append(states, "currently selected")
		} else {
			states = append(states, "not currently selected")
		}
	}
	if element.Checked != nil {
		if *element.Checked {
			states = append(states, "currently checked")
		} else {
			states = append(states, "not currently checked")
		}
	}
	if len(states) == 0 {
		return label
	}
	return label + " (" + strings.Join(states, "; ") + ")"
}
