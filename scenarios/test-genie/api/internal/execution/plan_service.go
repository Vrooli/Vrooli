package execution

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"test-genie/internal/orchestrator"
	"test-genie/internal/orchestrator/applicability"
	"test-genie/internal/orchestrator/phases"
	"test-genie/internal/orchestrator/profileplanner"
)

const (
	planHistoryWindow = 90 * 24 * time.Hour
	maxHistoryRows    = 2000
)

// ExecutionPlanner exposes scenario-aware plan previews for API/UI/CLI surfaces.
type ExecutionPlanner interface {
	Preview(ctx context.Context, req orchestrator.SuiteExecutionRequest) (*ExecutionPlanPreview, error)
}

type executionPlanBuilder interface {
	PreviewExecution(req orchestrator.SuiteExecutionRequest) (*orchestrator.ExecutionPlanPreview, error)
}

type phaseSampleReader interface {
	ListPhaseSamples(ctx context.Context, scenario string, phaseNames []string, since time.Time, limit int) ([]PhaseDurationSample, error)
	ListPlanSamples(ctx context.Context, scenario string, since time.Time, limit int) ([]PlanDurationSample, error)
}

// ExecutionPlanService builds scenario-aware phase plans enriched with historical estimates.
type ExecutionPlanService struct {
	builder executionPlanBuilder
	samples phaseSampleReader
	now     func() time.Time
}

func NewExecutionPlanService(builder executionPlanBuilder, samples phaseSampleReader) *ExecutionPlanService {
	return &ExecutionPlanService{
		builder: builder,
		samples: samples,
		now:     time.Now,
	}
}

// Preview returns the actual selected phase plan plus timing guidance.
func (s *ExecutionPlanService) Preview(ctx context.Context, req orchestrator.SuiteExecutionRequest) (*ExecutionPlanPreview, error) {
	basePlan, err := s.previewBasePlan(req)
	if err != nil {
		return nil, err
	}

	preview := &ExecutionPlanPreview{
		ScenarioName:             basePlan.ScenarioName,
		TargetKind:               basePlan.TargetKind,
		TargetID:                 basePlan.TargetID,
		PresetUsed:               basePlan.PresetUsed,
		Warnings:                 append([]string(nil), basePlan.Warnings...),
		PhaseSetDigest:           basePlan.PhaseSetDigest,
		DescriptorSnapshotDigest: basePlan.DescriptorSnapshotDigest,
		ConfigurationFingerprint: basePlan.ConfigurationFingerprint,
		Phases:                   make([]PlannedPhase, 0, len(basePlan.Phases)),
		NotApplicablePhases:      make([]PlannedPhase, 0, len(basePlan.NotApplicablePhases)),
	}
	for _, phase := range basePlan.OmittedPhases {
		preview.OmittedPhases = append(preview.OmittedPhases, plannedPhaseWithEstimate(phase, profileplanner.Estimate{Unknown: true}))
	}
	if validationUsesComprehensiveCandidates(req) {
		// The candidate plan is comprehensive because quick/smoke are adaptive
		// profiles, but the validation request's original preset remains the
		// execution knob carried to the durable run. Keep the identity aligned
		// with that actual request rather than the planner-only candidate.
		preview.ConfigurationFingerprint = orchestrator.ExecutionConfigurationFingerprint(req, basePlan.DescriptorSnapshotDigest)
	}

	phaseNames := make([]string, 0, len(basePlan.Phases))
	for _, phase := range basePlan.Phases {
		phaseNames = append(phaseNames, phase.Name)
	}

	since := s.now().UTC().Add(-planHistoryWindow)
	var phaseSamples []PhaseDurationSample
	if len(phaseNames) > 0 {
		var err error
		phaseSamples, err = s.samples.ListPhaseSamples(ctx, basePlan.ScenarioName, phaseNames, since, maxHistoryRows)
		if err != nil {
			return nil, err
		}
	}

	estimator := profileplanner.NewEstimator(basePlan.ScenarioName, plannerSamples(phaseSamples))

	if profile, ok := adaptiveProfileForRequest(req, basePlan.PresetUsed); ok {
		profilePlan := profileplanner.PlanProfile(profile, plannerCandidates(basePlan.Phases), estimator)
		preview.PresetUsed = profilePlan.Profile.Name
		preview.Profile = &ProfilePlan{
			Name:          profilePlan.Profile.Name,
			Strategy:      string(profilePlan.Profile.Strategy),
			BudgetSeconds: profilePlan.Profile.BudgetSeconds,
		}
		preview.Summary.BudgetSeconds = profilePlan.Profile.BudgetSeconds
		preview.Summary.UnknownEstimateCount = profilePlan.UnknownEstimateCount
		preview.Summary.RequiredEstimatedDurationSeconds = profilePlan.RequiredEstimatedTotalSeconds
		preview.Summary.BudgetOverflowSeconds = profilePlan.BudgetOverflowSeconds
		preview.Summary.BudgetExceededByRequired = profilePlan.BudgetExceededByRequired
		preview.Summary.BudgetFitMode = profilePlan.FitMode
		if profilePlan.BudgetExceededByRequired {
			preview.Summary.BudgetConditions = []string{profileplanner.ReasonBudgetExceededByRequired}
		}

		for _, decision := range profilePlan.Selected {
			phase, ok := findBasePlannedPhase(basePlan.Phases, decision.Candidate.Name)
			if !ok {
				continue
			}
			previewPhase := plannedPhaseWithEstimate(phase, decision.Estimate)
			previewPhase.SelectionReasons = append([]string(nil), decision.Reasons...)
			preview.Phases = append(preview.Phases, previewPhase)
			addSelectedPhaseSummary(&preview.Summary, previewPhase)
		}
		for _, decision := range profilePlan.Omitted {
			phase, ok := findBasePlannedPhase(basePlan.Phases, decision.Candidate.Name)
			if !ok {
				continue
			}
			previewPhase := plannedPhaseWithEstimate(phase, decision.Estimate)
			previewPhase.SelectionStatus = "omitted"
			previewPhase.SelectionReasons = nil
			previewPhase.OmissionReasons = append([]string(nil), decision.Reasons...)
			preview.OmittedPhases = append(preview.OmittedPhases, previewPhase)
		}
		canonicalizeAdaptivePhases(basePlan.Phases, preview)
		appendNotApplicablePhases(preview, basePlan.NotApplicablePhases)
		return s.applyRunLevelEstimate(ctx, req, basePlan, preview, since)
	}

	for _, phase := range basePlan.Phases {
		timeoutSeconds := clampNonNegative(phase.TimeoutSeconds)
		estimate := estimator.Estimate(phase.Name, timeoutSeconds)
		previewPhase := plannedPhaseWithEstimate(phase, estimate)
		preview.Phases = append(preview.Phases, previewPhase)
		addSelectedPhaseSummary(&preview.Summary, previewPhase)
	}
	appendNotApplicablePhases(preview, basePlan.NotApplicablePhases)
	return s.applyRunLevelEstimate(ctx, req, basePlan, preview, since)
}

// ResolveAdaptivePlan recomputes the phase set through the same planner used
// for admission previews. It is called only when an admitted quick/smoke
// request became stale before execution.
func (s *ExecutionPlanService) ResolveAdaptivePlan(ctx context.Context, req orchestrator.SuiteExecutionRequest) (orchestrator.AdaptivePlanResolution, error) {
	req.ResolvedPhases = nil
	req.PredictedPhaseDurationsMilliseconds = nil
	preview, err := s.Preview(ctx, req)
	if err != nil {
		return orchestrator.AdaptivePlanResolution{}, err
	}
	resolution := orchestrator.AdaptivePlanResolution{
		ResolvedPhases:                      make([]string, 0, len(preview.Phases)),
		PredictedPhaseDurationsMilliseconds: make(map[string]int64, len(preview.Phases)),
	}
	for _, phase := range preview.Phases {
		name := strings.TrimSpace(phase.Name)
		if name == "" {
			continue
		}
		resolution.ResolvedPhases = append(resolution.ResolvedPhases, name)
		if phase.EstimatedDurationSeconds > 0 {
			resolution.PredictedPhaseDurationsMilliseconds[strings.ToLower(name)] = int64(phase.EstimatedDurationSeconds) * 1000
		}
	}
	if len(resolution.ResolvedPhases) == 0 {
		return orchestrator.AdaptivePlanResolution{}, fmt.Errorf("planner returned no runnable phases")
	}
	return resolution, nil
}

// applyRunLevelEstimate first looks for an exact, same-scenario full-run key.
// It deliberately refuses legacy or mismatched descriptor/config rows: a phase
// set digest existed to make this comparison fail closed, not merely to appear
// in the durable run index. When no exact history exists, phase estimates remain
// useful but are truthfully labeled additive and include fixed overhead.
func (s *ExecutionPlanService) applyRunLevelEstimate(ctx context.Context, req orchestrator.SuiteExecutionRequest, base *orchestrator.ExecutionPlanPreview, preview *ExecutionPlanPreview, since time.Time) (*ExecutionPlanPreview, error) {
	if preview == nil || base == nil {
		return preview, nil
	}
	planSamples, err := s.samples.ListPlanSamples(ctx, base.ScenarioName, since, maxHistoryRows)
	if err != nil {
		return nil, err
	}
	comparable := comparableRunSamples(planSamples, preview.PhaseSetDigest, base.DescriptorSnapshotDigest, base.ConfigurationFingerprint)
	if len(comparable) > 0 {
		estimate := profileplanner.EstimateComparableRun(comparable)
		preview.Summary.EstimatedDurationSeconds = estimate.DurationSeconds
		preview.Summary.EstimateSource = estimate.Source
		preview.Summary.EstimateConfidence = estimate.Confidence
		preview.Summary.EstimateSampleSize = estimate.SampleSize
		preview.Summary.EstimateMode = "comparable_full_run"
		return preview, nil
	}
	// A custom phase selection and a preset use the same fallback: selected
	// phases are real, but their historical total is absent or non-comparable.
	_ = req
	overheadSeconds := measuredOrchestrationOverheadSeconds(planSamples)
	preview.Summary.EstimatedDurationSeconds += overheadSeconds
	preview.Summary.OrchestrationOverheadSeconds = overheadSeconds
	preview.Summary.EstimateSource = EstimateSourceBlendedHistory
	preview.Summary.EstimateConfidence = EstimateConfidenceLow
	preview.Summary.EstimateMode = "additive_phase_history"
	return preview, nil
}

// canonicalizeAdaptivePhases makes the planner's externally visible phase
// order independent of the cost ordering used to fit a quick/smoke profile.
// The fit is allowed to use history to decide membership, but that history is
// not an execution-contract change when the selected set is unchanged. Stable
// catalog order also gives validation identity and the executor the same
// representation on every preview.
func canonicalizeAdaptivePhases(base []orchestrator.PlannedPhase, preview *ExecutionPlanPreview) {
	if preview == nil {
		return
	}
	order := make(map[string]int, len(base))
	for index, phase := range base {
		key := strings.ToLower(strings.TrimSpace(phase.Name))
		if key != "" {
			order[key] = index
		}
	}
	phaseOrder := func(left, right PlannedPhase) bool {
		leftKey := strings.ToLower(strings.TrimSpace(left.Name))
		rightKey := strings.ToLower(strings.TrimSpace(right.Name))
		leftIndex, leftKnown := order[leftKey]
		rightIndex, rightKnown := order[rightKey]
		if leftKnown && rightKnown && leftIndex != rightIndex {
			return leftIndex < rightIndex
		}
		if leftKnown != rightKnown {
			return leftKnown
		}
		return leftKey < rightKey
	}
	sort.SliceStable(preview.Phases, func(i, j int) bool { return phaseOrder(preview.Phases[i], preview.Phases[j]) })
	sort.SliceStable(preview.OmittedPhases, func(i, j int) bool { return phaseOrder(preview.OmittedPhases[i], preview.OmittedPhases[j]) })
	names := make([]string, 0, len(preview.Phases))
	for _, phase := range preview.Phases {
		if name := strings.TrimSpace(phase.Name); name != "" {
			names = append(names, name)
		}
	}
	preview.PhaseSetDigest = phases.PhaseSetDigest(names)
}

// measuredOrchestrationOverheadSeconds estimates startup, readiness, cleanup,
// and persistence time from completed runs. A phase sum can exceed wall time
// when phases overlap, so only non-negative residuals are admitted; this keeps
// parallel execution from turning overlap into negative orchestration cost.
func measuredOrchestrationOverheadSeconds(samples []PlanDurationSample) int {
	residuals := make([]int, 0, len(samples))
	for _, sample := range samples {
		if sample.StartedAt.IsZero() || sample.CompletedAt.IsZero() || sample.CompletedAt.Before(sample.StartedAt) {
			continue
		}
		wallSeconds := int(math.Ceil(sample.CompletedAt.Sub(sample.StartedAt).Seconds()))
		phaseSeconds := int(math.Ceil(float64(maxInt64(0, sample.PhaseDurationMilliseconds)) / 1000))
		if residual := wallSeconds - phaseSeconds; residual >= 0 {
			residuals = append(residuals, residual)
		}
	}
	if len(residuals) == 0 {
		return 0
	}
	sort.Ints(residuals)
	return residuals[(len(residuals)-1)/2]
}

func comparableRunSamples(samples []PlanDurationSample, phaseSetDigest, descriptorDigest, configurationFingerprint string) []profileplanner.RunSample {
	if phaseSetDigest == "" || descriptorDigest == "" || configurationFingerprint == "" {
		return nil
	}
	out := make([]profileplanner.RunSample, 0, len(samples))
	for _, sample := range samples {
		if sample.PhaseSetDigest != phaseSetDigest || sample.DescriptorSnapshotDigest != descriptorDigest || sample.ConfigurationFingerprint != configurationFingerprint {
			continue
		}
		out = append(out, profileplanner.RunSample{DurationSeconds: sample.DurationSeconds, TerminalOutcome: sample.TerminalOutcome, CompletedAt: sample.CompletedAt})
	}
	return out
}

func (s *ExecutionPlanService) previewBasePlan(req orchestrator.SuiteExecutionRequest) (*orchestrator.ExecutionPlanPreview, error) {
	if validationUsesComprehensiveCandidates(req) {
		candidateReq := req
		candidateReq.Preset = phases.PresetComprehensive.String()
		return s.builder.PreviewExecution(candidateReq)
	}
	if _, ok := adaptiveProfileForRequest(req, ""); !ok {
		return s.builder.PreviewExecution(req)
	}
	candidateReq := req
	candidateReq.Preset = phases.PresetComprehensive.String()
	return s.builder.PreviewExecution(candidateReq)
}

func validationUsesComprehensiveCandidates(req orchestrator.SuiteExecutionRequest) bool {
	if !req.ValidationRun || len(req.Phases) > 0 {
		return false
	}
	switch phases.NormalizeKey(req.Preset) {
	case phases.PresetQuick.String(), phases.PresetSmoke.String():
		return true
	default:
		return false
	}
}

func adaptiveProfileForRequest(req orchestrator.SuiteExecutionRequest, presetUsed string) (profileplanner.Profile, bool) {
	// Validation receipts must compare one admitted execution contract from
	// admission through finalization. History-driven membership changes are
	// useful for ordinary quick/smoke feedback, but they would let a provider
	// run completed during validation change the phase set being authenticated.
	if req.ValidationRun || len(req.Phases) > 0 {
		return profileplanner.Profile{}, false
	}
	name := phases.NormalizeKey(req.Preset)
	if name == "" {
		name = phases.NormalizeKey(presetUsed)
	}
	switch name {
	case phases.PresetQuick.String():
		profile, _ := phases.AdaptiveProfile(name)
		return profileplanner.Profile{
			Name:          profile.Name.String(),
			BudgetSeconds: profile.BudgetSeconds,
			Strategy:      profileplanner.ProfileStrategy(profile.Strategy),
		}, true
	case phases.PresetSmoke.String():
		profile, _ := phases.AdaptiveProfile(name)
		return profileplanner.Profile{
			Name:          profile.Name.String(),
			BudgetSeconds: profile.BudgetSeconds,
			Strategy:      profileplanner.ProfileStrategy(profile.Strategy),
		}, true
	default:
		return profileplanner.Profile{}, false
	}
}

func plannerSamples(samples []PhaseDurationSample) []profileplanner.Sample {
	out := make([]profileplanner.Sample, 0, len(samples))
	for _, sample := range samples {
		out = append(out, profileplanner.Sample{
			ScenarioName:         sample.ScenarioName,
			PhaseName:            sample.PhaseName,
			Status:               sample.Status,
			DurationMilliseconds: sample.DurationMilliseconds,
			DurationSeconds:      sample.DurationSeconds,
			CompletedAt:          sample.CompletedAt,
			CPUReliability:       sample.CPUReliability,
			MemoryReliability:    sample.MemoryReliability,
		})
	}
	return out
}

func plannerCandidates(phases []orchestrator.PlannedPhase) []profileplanner.Candidate {
	out := make([]profileplanner.Candidate, 0, len(phases))
	for index, phase := range phases {
		out = append(out, profileplanner.Candidate{
			Name:             phase.Name,
			DisplayName:      phase.DisplayName,
			TimeoutSeconds:   clampNonNegative(phase.TimeoutSeconds),
			Policy:           phase.Policy,
			Order:            index,
			ConcurrencyMode:  phase.ConcurrencyMode,
			ConcurrencyGroup: phase.ConcurrencyGroup,
		})
	}
	return out
}

func plannedPhaseWithEstimate(phase orchestrator.PlannedPhase, estimate profileplanner.Estimate) PlannedPhase {
	return PlannedPhase{
		Name:                           phase.Name,
		DisplayName:                    phase.DisplayName,
		Description:                    phase.Description,
		Provider:                       phase.Provider,
		Source:                         phase.Source,
		Optional:                       phase.Optional,
		EstimatedDurationSeconds:       estimate.DurationSeconds,
		TimeoutSeconds:                 clampNonNegative(phase.TimeoutSeconds),
		EstimateSource:                 estimate.Source,
		EstimateConfidence:             estimate.Confidence,
		EstimateSampleSize:             estimate.SampleSize,
		EstimatePointSampleCount:       estimate.PointSampleCount,
		EstimateCensoredSampleCount:    estimate.CensoredSampleCount,
		EstimateExcludedSampleCount:    estimate.ExcludedSampleCount,
		EstimateReliabilityComposition: estimate.ReliabilityComposition,
		EstimateLowConfidenceReason:    estimate.LowConfidenceReason,
		EstimateUnknown:                estimate.Unknown,
		SelectionStatus:                phase.SelectionStatus,
		SelectionReasons:               append([]string(nil), phase.SelectionReasons...),
		OmissionReasons:                append([]string(nil), phase.OmissionReasons...),
		ApplicabilityStatus:            phase.ApplicabilityStatus,
		ApplicabilityReasons:           append([]applicability.Reason(nil), phase.ApplicabilityReasons...),
		ProviderReadiness:              phase.ProviderReadiness,
		Freshness:                      phase.Freshness,
		Policy:                         phase.Policy,
		DocPath:                        phase.DocPath,
		DescriptorPath:                 phase.DescriptorPath,
		FindingSource:                  phase.FindingSource,
		ProfileMembership:              append([]string(nil), phase.ProfileMembership...),
		FreshnessRequirement:           phase.FreshnessRequirement,
		PhaseClass:                     phase.PhaseClass,
		RuntimeClass:                   phase.RuntimeClass,
		ConcurrencyMode:                phase.ConcurrencyMode,
		ConcurrencyGroup:               phase.ConcurrencyGroup,
		Dimensions:                     append([]string(nil), phase.Dimensions...),
		RequiredResources:              append([]string(nil), phase.RequiredResources...),
	}
}

func appendNotApplicablePhases(preview *ExecutionPlanPreview, phases []orchestrator.PlannedPhase) {
	for _, phase := range phases {
		preview.NotApplicablePhases = append(preview.NotApplicablePhases, PlannedPhase{
			Name:                 phase.Name,
			DisplayName:          phase.DisplayName,
			Description:          phase.Description,
			Provider:             phase.Provider,
			Source:               phase.Source,
			Optional:             phase.Optional,
			TimeoutSeconds:       clampNonNegative(phase.TimeoutSeconds),
			SelectionStatus:      phase.SelectionStatus,
			ApplicabilityStatus:  phase.ApplicabilityStatus,
			ApplicabilityReasons: append([]applicability.Reason(nil), phase.ApplicabilityReasons...),
			ProviderReadiness:    phase.ProviderReadiness,
			Freshness:            phase.Freshness,
			Policy:               phase.Policy,
			DocPath:              phase.DocPath,
			DescriptorPath:       phase.DescriptorPath,
			FindingSource:        phase.FindingSource,
			ProfileMembership:    append([]string(nil), phase.ProfileMembership...),
			FreshnessRequirement: phase.FreshnessRequirement,
			PhaseClass:           phase.PhaseClass,
			RuntimeClass:         phase.RuntimeClass,
			ConcurrencyMode:      phase.ConcurrencyMode,
			ConcurrencyGroup:     phase.ConcurrencyGroup,
			Dimensions:           append([]string(nil), phase.Dimensions...),
			RequiredResources:    append([]string(nil), phase.RequiredResources...),
		})
	}
}

func addSelectedPhaseSummary(summary *ExecutionPlanSummary, phase PlannedPhase) {
	summary.PhaseCount++
	summary.EstimatedDurationSeconds += phase.EstimatedDurationSeconds
	summary.TimeoutSeconds += phase.TimeoutSeconds
}

func findBasePlannedPhase(items []orchestrator.PlannedPhase, name string) (orchestrator.PlannedPhase, bool) {
	key := phases.NormalizeKey(name)
	for _, item := range items {
		if phases.NormalizeKey(item.Name) == key {
			return item, true
		}
	}
	return orchestrator.PlannedPhase{}, false
}

func clampNonNegative(value int) int {
	if value < 0 {
		return 0
	}
	return value
}

var _ ExecutionPlanner = (*ExecutionPlanService)(nil)
