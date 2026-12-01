package acceptance

import (
	"encoding/json"
	"fmt"
	"strings"

	"audio-tools/internal/conformance"
	qualification "audio-tools/internal/qualification"
)

const (
	TargetRevision = "portable-voice-v2"
	Method         = "audio-tools-acceptance-v2"
	Cohort         = "voice-pilot-en-v1"
	Policy         = "policy-v1"
)

// MachineJSON builds the owner-backed, transcript-free envelope joined by
// audio-tools.setpoint-read. Claims are derived from conformance evidence.
func MachineJSON(run conformance.Run, deviceProfile, corpusRevision, policyRevision string, claims map[string]any) ([]byte, error) {
	if strings.TrimSpace(run.Code.Server) == "" {
		return nil, fmt.Errorf("acceptance receipt requires the server build fingerprint")
	}
	if strings.TrimSpace(run.Cell.EngineID) == "" || strings.TrimSpace(run.Cell.ModelID) == "" || strings.TrimSpace(run.Cell.Strategy) == "" {
		return nil, fmt.Errorf("acceptance receipt requires a complete provider cell")
	}
	if strings.TrimSpace(deviceProfile) == "" || strings.TrimSpace(corpusRevision) == "" || strings.TrimSpace(policyRevision) == "" {
		return nil, fmt.Errorf("acceptance receipt requires device, corpus, and policy identities")
	}
	if claims == nil {
		claims = map[string]any{}
	}
	providerCell := map[string]string{"engine_id": run.Cell.EngineID, "model_id": run.Cell.ModelID,
		"strategy": run.Cell.Strategy, "device_profile": deviceProfile}
	switch run.Cell.ProviderTier {
	case "":
	case "local", "byok", "vrooli":
		providerCell["provider_tier"] = run.Cell.ProviderTier
	default:
		return nil, fmt.Errorf("acceptance receipt has unsupported provider tier %q", run.Cell.ProviderTier)
	}
	envelope := map[string]any{
		"target_revision": TargetRevision, "method": Method, "cohort": Cohort,
		"build": run.Code.Server, "device_profile": deviceProfile,
		"policy_revision": policyRevision, "corpus_revision": corpusRevision,
		// Persist the execution cell beside the claim so the setpoint can join
		// the asserted route/provider to the owner evidence columns.
		"provider_cell": providerCell,
		"run_id":        run.RunID, "lane": run.Lane, "acceptance": claims,
	}
	if _, claimed := claims["interactive-latency"]; claimed {
		if latency := realtimeLatencyProof(run); latency.Complete() {
			envelope[qualification.RealtimeLatencyOwnerField] = latency
		}
	}
	return json.Marshal(envelope)
}

// MachineJSONForCell builds the same target envelope for a non-browser
// qualification cell. The claim is still joined only when the persisted
// artifact is passed, so a failed quality receipt remains visible negative
// evidence rather than becoming acceptance through its payload alone.
func MachineJSONForCell(build, deviceProfile, corpusRevision, policyRevision, engineID, modelID, capability, strategy string, claims map[string]any) ([]byte, error) {
	if strings.TrimSpace(build) == "" || strings.TrimSpace(engineID) == "" || strings.TrimSpace(modelID) == "" || strings.TrimSpace(capability) == "" || strings.TrimSpace(strategy) == "" {
		return nil, fmt.Errorf("cell acceptance receipt requires build and complete provider identity")
	}
	if strings.TrimSpace(deviceProfile) == "" || strings.TrimSpace(corpusRevision) == "" || strings.TrimSpace(policyRevision) == "" {
		return nil, fmt.Errorf("cell acceptance receipt requires device, corpus, and policy identities")
	}
	if claims == nil {
		claims = map[string]any{}
	}
	return json.Marshal(map[string]any{
		"target_revision": TargetRevision, "method": Method, "cohort": Cohort,
		"build": build, "device_profile": deviceProfile,
		"policy_revision": policyRevision, "corpus_revision": corpusRevision,
		"provider_cell": map[string]string{"engine_id": engineID, "model_id": modelID, "capability": capability,
			"strategy": strategy, "device_profile": deviceProfile},
		"acceptance": claims,
	})
}

// ClaimsForRealtimeRun returns independent claims supported by a complete
// real-time 60-minute conformance run. Recognition quality is deliberately
// not part of the transport/provider-evidence gate: the evidence inventory
// treats recognition mistakes separately from interval loss and recovery.
// Accelerated or partial runs earn no claims.
func ClaimsForRealtimeRun(run conformance.Run) map[string]any {
	if run.Lane != conformance.LaneRealtime || run.DurationMs < qualification.MinimumRealtimeLatencyDuration || strings.TrimSpace(run.Fault) != "" {
		return nil
	}
	claims := map[string]any{}
	transportAssertions := []string{
		"interval_accounting_exactly_once", "capture_signal_observed",
		"browser_retention_bounded", "server_retention_bounded",
		"capture_callback_processing_budget", "zero_duplicate_committed_segments",
		"zero_silent_terminal_outcomes", "provider_cell_identity",
		"wire_rate_within_budget",
	}
	if conformance.PassedAssertions(run, transportAssertions...) {
		claims["dictation-trust"] = map[string]any{"in_band": true, "negative_controls_passed": true}
		claims["provider-evidence"] = map[string]any{"in_band": true, "negative_controls_passed": true}
	}
	// The realtime conformance assertions compute timing over observed turns,
	// but the adopted latency gate also requires at least 30 paced attempts for
	// each route/profile cohort. Do not let a long single-turn soak claim the
	// latency row.
	if realtimeLatencyProof(run).Complete() {
		claims["interactive-latency"] = map[string]any{"in_band": true, "negative_controls_passed": true, "attempts": run.Turns}
	}
	if len(claims) == 0 {
		return nil
	}
	return claims
}

func realtimeLatencyProof(run conformance.Run) qualification.RealtimeLatencyProof {
	if run.Lane != conformance.LaneRealtime || run.Fault != "" ||
		!conformance.PassedAssertions(run, qualification.RealtimeLatencyAssertions()...) {
		return qualification.RealtimeLatencyProof{}
	}
	proof := qualification.RealtimeLatencyProof{
		DurationMs:   run.DurationMs,
		Attempts:     run.Turns,
		Observations: make(map[string]string, len(run.Assertions)),
	}
	for _, observation := range run.Assertions {
		if observation.Outcome == conformance.OutcomePassed {
			proof.Observations[observation.Name] = observation.Detail
		}
	}
	return proof
}
