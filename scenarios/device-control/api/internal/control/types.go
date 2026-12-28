package control

import (
	"context"
	"strings"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/agentgraph"
	auditdomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/audit"
	devicedomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	executiondomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/execution"
	internalflows "github.com/vrooli/vrooli/scenarios/device-control/api/internal/flows"
	identitydomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/identity"
	sessionsdomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/sessions"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

type Device struct {
	ID             string                         `json:"id"`
	IdentityKey    string                         `json:"identity_key,omitempty"`
	Claims         []identitydomain.IdentityClaim `json:"claims,omitempty"`
	IdentityReason string                         `json:"identity_reason,omitempty"`
	Name           string                         `json:"name"`
	Kind           string                         `json:"kind"`
	DeviceClass    string                         `json:"device_class,omitempty"`
	OnboardingKind string                         `json:"onboarding_kind,omitempty"`
	Serial         string                         `json:"serial,omitempty"`
	Endpoint       string                         `json:"endpoint,omitempty"`
	Model          string                         `json:"model,omitempty"`
	OSVersion      string                         `json:"os_version,omitempty"`
	StrategyID     string                         `json:"strategy_id"`
	Status         string                         `json:"status"`
	Health         string                         `json:"health,omitempty"`
	HealthReason   string                         `json:"health_reason,omitempty"`
	HostNodeID     string                         `json:"host_node_id,omitempty"`
	Transport      string                         `json:"transport,omitempty"`
	TransportKind  string                         `json:"transport_kind,omitempty"`
	Capabilities   []strategy.Capability          `json:"capabilities"`
	Properties     []strategy.PropertyDescriptor  `json:"properties,omitempty"`
	Transports     []strategy.DeviceTransport     `json:"transports,omitempty"`
	ObservedAt     time.Time                      `json:"observed_at"`
	FirstSeenAt    time.Time                      `json:"first_seen_at,omitempty"`
	LastSeenAt     time.Time                      `json:"last_seen_at,omitempty"`
}

func deviceFromRecord(record devicedomain.Record) Device {
	capabilities := make([]strategy.Capability, len(record.Capabilities))
	copy(capabilities, record.Capabilities)
	kind := record.Kind
	// Retained identities can outlive the transport observation that created
	// them. Re-derive the stable kind from declared transport topology so a
	// disconnected emulator, simulator or desktop does not regress to a
	// physical device in the API after restart.
	if recordHasTransportKind(record, strategy.TransportKindADB) && strings.HasPrefix(strings.ToLower(strings.TrimSpace(record.Serial)), "emulator-") {
		kind = "emulator"
	}
	if recordHasTransportKind(record, strategy.TransportKindDesktop) {
		kind = "desktop"
	}
	onboardingKind := onboardingKindForRecord(record)
	if onboardingKind == "ios-simulator" {
		kind = "emulator"
	}
	health, healthReason := devicedomain.AggregateHealth(record, time.Now().UTC(), 15*time.Minute)
	// A reachable Bridge identity can have no actionable local routes.
	if record.BridgeID != "" && strings.HasPrefix(record.HealthReason, currentRouteObservationGap) {
		health, healthReason = record.Health, record.HealthReason
	}
	status := record.Status
	if status == "" || status == "available" {
		status = health
	}
	transports := append([]strategy.DeviceTransport(nil), record.Transports...)
	for i := range transports {
		transports[i].CastPeerSHA256 = ""
	}
	return Device{ID: record.ID, IdentityKey: record.IdentityKey, Claims: append([]identitydomain.IdentityClaim(nil), record.Claims...), IdentityReason: record.IdentityReason, Name: record.Name, Kind: kind, DeviceClass: firstNonEmpty(record.DeviceClass, mediaClass(record)), OnboardingKind: onboardingKind, Serial: record.Serial, Endpoint: record.Endpoint, Model: record.Model, OSVersion: record.OSVersion, StrategyID: record.StrategyID, Status: status, Health: health, HealthReason: healthReason, HostNodeID: record.HostNodeID, Transport: record.Transport, TransportKind: recordTransportKind(record), Capabilities: capabilities, Properties: append([]strategy.PropertyDescriptor(nil), record.Properties...), Transports: transports, ObservedAt: record.ObservedAt, FirstSeenAt: record.FirstSeenAt, LastSeenAt: record.LastSeenAt}
}

type (
	WebViewAttachment = strategy.WebViewEndpoint
	AttachedDevice    struct {
		ID, Name, HostNodeID, Kind, Transport, Serial, OSVersion, TrustState, Reachability, HealthReason string
		Revoked                                                                                          bool
	}
	AttachedReader interface {
		List(context.Context) ([]AttachedDevice, error)
		Get(context.Context, string) (AttachedDevice, error)
	}
)

type (
	Session          = sessionsdomain.Session
	Audit            = auditdomain.Record
	Step             = executiondomain.Step
	Flow             = executiondomain.Flow
	GapReport        = executiondomain.GapReport
	Chapter          = executiondomain.Chapter
	Resolution       = executiondomain.Resolution
	Condition        = executiondomain.Condition
	OperationOutcome = executiondomain.OperationOutcome
	RunBinding       = executiondomain.RunBinding
	RunResult        = executiondomain.RunResult
	AgentRun         struct {
		ID, Goal, DeviceID, Actor, State, Skill string
		Result                                  RunResult                              `json:"result"`
		CreatedAt                               time.Time                              `json:"created_at"`
		CompletedAt                             time.Time                              `json:"completed_at,omitempty"`
		DurationMS                              int64                                  `json:"duration_ms"`
		PlannerCalls                            int                                    `json:"planner_calls"`
		ActionAttempts                          int                                    `json:"action_attempts"`
		ActionCompletions                       int                                    `json:"action_completions"`
		InferenceCalls                          []internalflows.AgentInferenceEvidence `json:"inference_calls"`
		InferenceSource                         string                                 `json:"inference_source,omitempty"`
		DryRun                                  bool                                   `json:"dry_run,omitempty"`
		GoalVerified                            bool                                   `json:"goal_verified"`
		ExpectedSelectedControl                 string                                 `json:"-"`
		ExpectedVisibleText                     string                                 `json:"-"`
		ExpectedForegroundPackage               string                                 `json:"expected_foreground_package,omitempty"`
		ExpectedScreenState                     string                                 `json:"expected_screen_state,omitempty"`
		PlanningRole                            string                                 `json:"planning_role,omitempty"`
		PlanningMode                            AgentPlanningMode                      `json:"planning_mode,omitempty"`
		StageMetrics                            AgentStageMetrics                      `json:"stage_metrics"`
		SemanticCalibrationCaptureStatus        string                                 `json:"semantic_calibration_capture_status,omitempty"`
		SemanticCalibrationRecordsWritten       int                                    `json:"semantic_calibration_records_written,omitempty"`
		PromptHash                              string                                 `json:"prompt_hash,omitempty"`
		PolicyHash                              string                                 `json:"policy_hash,omitempty"`
		PlanHashes                              []string                               `json:"plan_hashes,omitempty"`
		PromotedFlowID                          string                                 `json:"promoted_flow_id,omitempty"`
		ProposedStep                            *AgentProposedStep                     `json:"proposed_step,omitempty"`
		PlannedSteps                            []Step                                 `json:"-"`
	}
	AgentProposedStep struct {
		Kind   string `json:"kind"`
		Target string `json:"target,omitempty"`
	}
	AgentStageMetrics struct {
		ObservationPreference                   string              `json:"observation_preference,omitempty"`
		ObservationPolicy                       string              `json:"observation_policy,omitempty"`
		ObservationPolicyRevision               string              `json:"observation_policy_revision,omitempty"`
		SelectedObservationModalities           []string            `json:"selected_observation_modalities,omitempty"`
		ObservationFallbackReasons              []string            `json:"observation_fallback_reasons,omitempty"`
		VisualObservationCalls                  int                 `json:"visual_observation_calls"`
		VisualObservationUS                     int64               `json:"visual_observation_us"`
		VisualObservationTimingUnavailableCalls int                 `json:"visual_observation_timing_unavailable_calls"`
		VisualPreparationCalls                  int                 `json:"visual_preparation_calls"`
		VisualPreparationUS                     int64               `json:"visual_preparation_us"`
		ObservationMS                           int64               `json:"observation_ms"`
		ObservationFreshnessMS                  int64               `json:"observation_freshness_ms"`
		StateObservationMS                      int64               `json:"state_observation_ms"`
		StateObservationReads                   int                 `json:"state_observation_reads"`
		StateObservationSource                  string              `json:"state_observation_source,omitempty"`
		StateObservationPath                    string              `json:"state_observation_path,omitempty"`
		StateObservationStatus                  string              `json:"state_observation_status,omitempty"`
		StateObservationFields                  []string            `json:"state_observation_fields,omitempty"`
		DecisionMS                              int64               `json:"decision_ms"`
		DecisionCalls                           int                 `json:"decision_calls"`
		SemanticDecisionMS                      int64               `json:"semantic_decision_ms"`
		SemanticDecisionBypassReason            string              `json:"semantic_decision_bypass_reason,omitempty"`
		SemanticObservationCalls                int                 `json:"semantic_observation_calls"`
		SemanticEventChannelCalls               int                 `json:"semantic_event_channel_calls"`
		SemanticDumpFallbackCalls               int                 `json:"semantic_dump_fallback_calls"`
		SemanticUIAutomatorStandardCalls        int                 `json:"semantic_uiautomator_standard_calls"`
		SemanticUIAutomatorCompressedCalls      int                 `json:"semantic_uiautomator_compressed_calls"`
		SemanticOtherSourceCalls                int                 `json:"semantic_other_source_calls"`
		SemanticEventChannelObserveUS           int64               `json:"semantic_event_channel_observe_us"`
		SemanticUIAutomatorStandardObserveUS    int64               `json:"semantic_uiautomator_standard_observe_us"`
		SemanticUIAutomatorCompressedObserveUS  int64               `json:"semantic_uiautomator_compressed_observe_us"`
		SemanticOtherSourceObserveUS            int64               `json:"semantic_other_source_observe_us"`
		SemanticSnapshotFlowReuses              int                 `json:"semantic_snapshot_flow_reuses"`
		SemanticSnapshotCacheReuses             int                 `json:"semantic_snapshot_cache_reuses"`
		FallbackPlannerMS                       int64               `json:"fallback_planner_ms"`
		FallbackDeadlineMS                      int64               `json:"fallback_deadline_ms,omitempty"`
		FallbackOutcome                         string              `json:"fallback_outcome,omitempty"`
		DirectRouteSteps                        int                 `json:"direct_route_steps"`
		DirectTypedRouteAttempts                int                 `json:"direct_typed_route_attempts"`
		DirectDeclaredStepAttempts              int                 `json:"direct_declared_step_attempts"`
		DirectHomeNavigationAttempts            int                 `json:"direct_home_navigation_attempts"`
		DirectSemanticLabelMatches              int                 `json:"direct_semantic_label_matches"`
		NavigationMemoryReplayAttempts          int                 `json:"navigation_memory_replay_attempts"`
		ActionMS                                int64               `json:"action_ms"`
		VerificationMS                          int64               `json:"verification_ms"`
		SemanticSource                          string              `json:"semantic_source,omitempty"`
		NavigationMemoryHit                     bool                `json:"navigation_memory_hit"`
		NavigationPathLength                    int                 `json:"navigation_path_length"`
		NavigationMemoryUS                      int64               `json:"navigation_memory_us"`
		Graph                                   *agentgraph.Summary `json:"graph,omitempty"`
		GraphSpecHash                           string              `json:"graph_spec_hash,omitempty"`
		GraphUsedGateway                        bool                `json:"graph_used_gateway,omitempty"`
	}
)
