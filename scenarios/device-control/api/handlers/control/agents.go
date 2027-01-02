package control

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/gorilla/mux"
	"github.com/vrooli/cli-core/cliutil"
	internal "github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	internalflows "github.com/vrooli/vrooli/scenarios/device-control/api/internal/flows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/operator"
)

func (h *handler) listAgents(w http.ResponseWriter, _ *http.Request) {
	write(w, http.StatusOK, map[string]any{"agents": h.service.ListAgents()})
}

func (h *handler) startAgent(w http.ResponseWriter, r *http.Request) {
	var in agentStartInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	owner, _ := operator.Authorize(r)
	a, code, err := h.executeAgentStart(r.Context(), r.Header, in, owner)
	if err != nil {
		if code == "invalid_inference_routing" || code == "invalid_semantic_calibration" || code == "invalid_agent_bounds" || code == "invalid_observation_preference" {
			writeError(w, http.StatusBadRequest, code, err.Error())
			return
		}
		writeError(w, http.StatusPreconditionFailed, "agent_unavailable", err.Error())
		return
	}
	write(w, http.StatusAccepted, map[string]any{"agent": a})
}

type agentStartInput struct {
	Goal                    string                                     `json:"goal"`
	DeviceID                string                                     `json:"device_id"`
	Actor                   string                                     `json:"actor"`
	SkillAvailable          bool                                       `json:"skill_available"`
	DryRun                  bool                                       `json:"dry_run"`
	Confirmed               bool                                       `json:"confirmed"`
	ExpectSelected          string                                     `json:"expect_selected"`
	ExpectText              string                                     `json:"expect_text"`
	ExpectForegroundPackage string                                     `json:"expect_foreground_package"`
	ExpectScreenState       string                                     `json:"expect_screen_state"`
	PlanningMode            string                                     `json:"planning_mode"`
	ObservationPreference   string                                     `json:"observation_preference,omitempty"`
	AISource                string                                     `json:"ai_source,omitempty"`
	AIMaxSpendMicros        int64                                      `json:"ai_max_spend_micros,omitempty"`
	MaxIterations           int                                        `json:"max_iterations,omitempty"`
	MaxDurationMS           int                                        `json:"max_duration_ms,omitempty"`
	SemanticCalibration     *internalflows.SemanticCalibrationMetadata `json:"semantic_calibration,omitempty"`
}

func (h *handler) executeAgentStart(ctx context.Context, headers http.Header, in agentStartInput, owner string) (internal.AgentRun, string, error) {
	policy, err := internalflows.AgentPolicyWithRunBounds(in.MaxIterations, in.MaxDurationMS)
	if err != nil {
		return internal.AgentRun{}, "invalid_agent_bounds", err
	}
	if strings.TrimSpace(owner) != "" && strings.TrimSpace(in.DeviceID) != "" {
		resolved, resolveErr := h.service.ResolveSessionDevice(ctx, owner, in.DeviceID)
		if resolveErr != nil {
			return internal.AgentRun{}, "agent_unavailable", resolveErr
		}
		in.DeviceID = resolved.ID
	}
	identityValues := append(headers.Values(cliutil.HeaderAgentIdentityToken), headers.Values(cliutil.HeaderWorkspaceTargetCredential)...)
	if len(identityValues) > 0 {
		if len(identityValues) != 1 || strings.TrimSpace(identityValues[0]) == "" || strings.Contains(identityValues[0], ",") || h.authorizeAgentRun == nil {
			return internal.AgentRun{}, "agent_authority_unavailable", errors.New("a valid Agent Manager device grant is required")
		}
		authorize, session, err := h.authorizeAgentRun(ctx, strings.TrimSpace(identityValues[0]), strings.TrimSpace(in.DeviceID))
		if err != nil || authorize == nil {
			return internal.AgentRun{}, "agent_run_refused", errors.New("the current Agent Manager run is not authorized for this exact device. In Web Console, open Devices, choose the device and select Share with this conversation. Then run device-control agent attach <device-id> and retry.")
		}
		ctx = internal.WithAgentEffectAuthority(ctx, authorize)
		ctx = internal.WithAgentExecutionSession(ctx, session)
	}
	creditCallerAuthorization := ""
	if strings.EqualFold(strings.TrimSpace(in.AISource), internalflows.InferenceSourceVrooliCredit) {
		if in.AIMaxSpendMicros <= 0 || policy.MaxIterations <= 0 || in.AIMaxSpendMicros/int64(policy.MaxIterations) <= 0 {
			return internal.AgentRun{}, "invalid_inference_routing", errors.New("Vrooli-credit inference requires a positive ai_max_spend_micros ceiling large enough for the bounded iteration count")
		}
		if h.resolveGatewayCreditCaller == nil {
			return internal.AgentRun{}, "credit_caller_unavailable", errors.New("Device Control LPBS caller service identity is unavailable")
		}
		resolved, err := h.resolveGatewayCreditCaller(ctx)
		if err != nil || strings.TrimSpace(resolved) == "" {
			return internal.AgentRun{}, "credit_caller_unavailable", errors.New("Device Control LPBS caller service identity is unavailable")
		}
		creditCallerAuthorization = resolved
	}
	routing := internalflows.InferenceRouting{
		Source: in.AISource, Authorization: aiCallerAuthorizationFromHeader(headers),
		ConsentGrant: headers.Get("X-Vrooli-AI-Consent-Grant"), CreditCallerAuthorization: creditCallerAuthorization,
	}
	if (strings.EqualFold(strings.TrimSpace(in.AISource), internalflows.InferenceSourceOwnKey) || strings.EqualFold(strings.TrimSpace(in.AISource), internalflows.InferenceSourceVrooliCredit)) && len(identityValues) > 0 {
		runTokens := headers.Values(cliutil.HeaderAgentIdentityToken)
		operationTokens := headers.Values(cliutil.HeaderAgentOperationToken)
		sessionIDs := headers.Values("X-Vrooli-Program-Runtime-Session-ID")
		programIDs := headers.Values("X-Vrooli-Program-Runtime-Program-ID")
		if len(runTokens) != 1 || len(operationTokens) != 1 || len(sessionIDs) != 1 || len(programIDs) != 1 {
			return internal.AgentRun{}, "invalid_inference_routing", errors.New("run-bound remote inference requires server-derived Agent Manager and Program Runtime proof")
		}
		routing.AgentManagerIdentityToken = strings.TrimSpace(runTokens[0])
		routing.AgentOperationToken = strings.TrimSpace(operationTokens[0])
		routing.ProgramRuntimeSessionID = strings.TrimSpace(sessionIDs[0])
		routing.ProgramRuntimeProgramID = strings.TrimSpace(programIDs[0])
		routing.MaxSpendMicros = in.AIMaxSpendMicros
		routing.MaxInferenceCalls = policy.MaxIterations
	}
	if strings.EqualFold(strings.TrimSpace(in.AISource), internalflows.InferenceSourceVrooliCredit) {
		routing.MaxSpendMicros = in.AIMaxSpendMicros
		routing.MaxInferenceCalls = policy.MaxIterations
	}
	ctx, err = internalflows.WithInferenceRouting(ctx, routing)
	if err != nil {
		return internal.AgentRun{}, "invalid_inference_routing", err
	}
	if in.SemanticCalibration != nil {
		if err := internalflows.ValidateSemanticCalibrationMetadata(*in.SemanticCalibration); err != nil {
			return internal.AgentRun{}, "invalid_semantic_calibration", err
		}
		if in.ExpectSelected == "" {
			return internal.AgentRun{}, "invalid_semantic_calibration", errors.New("semantic calibration requires an independently asserted selected control")
		}
		ctx = internalflows.WithSemanticCalibrationMetadata(ctx, *in.SemanticCalibration)
	}
	policy.ObservationPreference, err = internalflows.NormalizeObservationPreference(in.ObservationPreference)
	if err != nil {
		return internal.AgentRun{}, "invalid_observation_preference", err
	}
	a, err := h.service.StartAgentWithPlanningMode(ctx, in.Goal, in.DeviceID, in.Actor, in.SkillAvailable, in.DryRun, policy, in.Confirmed, internal.AgentOutcomeAssertions{SelectedControl: in.ExpectSelected, VisibleText: in.ExpectText, ForegroundPackage: in.ExpectForegroundPackage, ScreenState: in.ExpectScreenState}, internal.AgentPlanningMode(in.PlanningMode))
	if err != nil {
		return internal.AgentRun{}, "agent_unavailable", err
	}
	return a, "", nil
}

func validatePublicAgentPlanningMode(mode string) error {
	switch internal.AgentPlanningMode(strings.TrimSpace(mode)) {
	case "", internal.AgentPlanningAutomatic, internal.AgentPlanningDirect, internal.AgentPlanningDecision:
		return nil
	default:
		return errors.New("planning mode must be automatic, direct, or decide_accurate_controller")
	}
}

func aiCallerAuthorization(r *http.Request) string {
	if r == nil {
		return ""
	}
	return aiCallerAuthorizationFromHeader(r.Header)
}

func aiCallerAuthorizationFromHeader(header http.Header) string {
	if aiAuthorization := strings.TrimSpace(header.Get("X-Vrooli-AI-Caller-Authorization")); aiAuthorization != "" {
		return aiAuthorization
	}
	return header.Get("Authorization")
}

func (h *handler) abortAgent(w http.ResponseWriter, r *http.Request) {
	a, err := h.service.AbortAgent(mux.Vars(r)["id"], "operator requested abort")
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", err.Error())
		return
	}
	write(w, http.StatusOK, map[string]any{"agent": a})
}

func (h *handler) promoteAgent(w http.ResponseWriter, r *http.Request) {
	a, err := h.service.PromoteAgent(mux.Vars(r)["id"])
	if err != nil {
		writeError(w, http.StatusConflict, "promotion_refused", err.Error())
		return
	}
	write(w, http.StatusOK, map[string]any{"agent": a})
}
