package control

import (
	"context"
	"errors"
	"fmt"
	"strings"

	internalflows "github.com/vrooli/vrooli/scenarios/device-control/api/internal/flows"

	"github.com/google/uuid"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

func (s *Service) ListSavedFlows(ctx context.Context, device, cohort string) ([]internalflows.SavedFlow, error) {
	if s.library == nil {
		return nil, fmt.Errorf("durable flow library unavailable")
	}
	if strings.TrimSpace(device) == "" || strings.TrimSpace(cohort) == "" {
		return nil, fmt.Errorf("device and context required")
	}
	return s.library.List(ctx, device, cohort)
}

func (s *Service) GetSavedFlow(ctx context.Context, id string, version int32) (internalflows.SavedFlow, error) {
	if s.library == nil {
		return internalflows.SavedFlow{}, fmt.Errorf("durable flow library unavailable")
	}
	if id == "" || version < 0 {
		return internalflows.SavedFlow{}, fmt.Errorf("invalid flow selector")
	}
	return s.library.Get(ctx, id, version)
}

func (s *Service) SaveValidatedFlow(ctx context.Context, runID, device, cohort, id string, expected int32) (internalflows.SavedFlow, error) {
	if s.library == nil {
		return internalflows.SavedFlow{}, fmt.Errorf("durable flow library unavailable")
	}
	if prior, found, err := s.library.FindSource(ctx, runID, device, cohort); err != nil {
		return internalflows.SavedFlow{}, err
	} else if found {
		if (id == "" && expected == 0 && prior.Version == 1) || (id == prior.ID && expected+1 == prior.Version) {
			return prior, nil
		}
		return internalflows.SavedFlow{}, fmt.Errorf("source run already promoted with different revision intent")
	}
	s.mu.Lock()
	result, ok := s.runs[runID]
	flow, found := s.flowRuns[runID]
	actualDevice := s.runDevices[runID]
	s.mu.Unlock()
	if (!ok || !found) && s.retainedRuns != nil {
		retained, err := s.retainedRuns.Get(ctx, runID)
		if err == nil {
			result, flow, actualDevice, ok, found = retained.Result, retained.Flow, retained.DeviceID, true, true
		} else if !errors.Is(err, internalflows.ErrInvalidRequest) {
			return internalflows.SavedFlow{}, fmt.Errorf("read retained run: %w", err)
		}
	}
	if !ok || !found || actualDevice != device || result.Disposition != "passed" || result.Incomplete {
		return internalflows.SavedFlow{}, fmt.Errorf("promotion requires a passing complete run on the exact device")
	}
	if err := ValidatePromotionCandidate(flow); err != nil {
		return internalflows.SavedFlow{}, err
	}
	if len(result.Chapters) != len(flow.Steps) {
		return internalflows.SavedFlow{}, fmt.Errorf("promotion requires evidence for every step")
	}
	receipt := internalflows.ValidationReceipt{Disposition: "passed"}
	for i, ch := range result.Chapters {
		if ch.ID != flow.Steps[i].ID {
			return internalflows.SavedFlow{}, fmt.Errorf("chapter identity differs from candidate")
		}
		receipt.StepIDs = append(receipt.StepIDs, ch.ID)
		if ch.Disposition != "passed" {
			return internalflows.SavedFlow{}, fmt.Errorf("promotion requires all chapters to pass")
		}
	}
	if err := validatePromotionTargets(result); err != nil {
		return internalflows.SavedFlow{}, err
	}
	if id == "" {
		if expected != 0 {
			return internalflows.SavedFlow{}, fmt.Errorf("new flow requires expected version zero")
		}
		id = uuid.NewString()
	} else {
		if expected < 1 {
			return internalflows.SavedFlow{}, fmt.Errorf("repair requires expected version")
		}
		prior, err := s.library.Get(ctx, id, expected)
		if err != nil {
			return internalflows.SavedFlow{}, err
		}
		if prior.DeviceID != device || prior.ContextKey != cohort {
			return internalflows.SavedFlow{}, fmt.Errorf("repair context differs")
		}
		if err := internalflows.PreserveFlowChecks(prior.Flow, flow); err != nil {
			return internalflows.SavedFlow{}, err
		}
	}
	return s.library.Save(ctx, internalflows.SavedFlow{ID: id, DeviceID: device, ContextKey: cohort, SourceRunID: runID, Flow: flow, Receipt: receipt}, expected)
}

func (s *Service) RunSavedFlow(ctx context.Context, id string, version int32, device, cohort, actor string) (RunResult, error) {
	return s.runSavedFlow(ctx, id, version, device, cohort, actor, nil)
}

func (s *Service) runSavedFlow(ctx context.Context, id string, version int32, device, cohort, actor string, afterPublish func(RunResult)) (RunResult, error) {
	if version < 1 {
		return RunResult{}, fmt.Errorf("exact saved version required")
	}
	f, err := s.GetSavedFlow(ctx, id, version)
	if err != nil {
		return RunResult{}, err
	}
	if f.DeviceID != device || f.ContextKey != cohort {
		return RunResult{}, fmt.Errorf("saved flow device/context mismatch")
	}
	return s.runWithOptions(ctx, f.Flow, device, actor, "", flowOptions{binding: RunBinding{
		SavedFlowID:      f.ID,
		SavedFlowVersion: f.Version,
		ContextKey:       f.ContextKey,
	}, afterPublish: afterPublish})
}

func (s *Service) ValidateRepair(ctx context.Context, id string, version int32, candidate Flow) error {
	if version < 1 {
		return fmt.Errorf("repair requires exact expected version")
	}
	baseline, err := s.GetSavedFlow(ctx, id, version)
	if err != nil {
		return err
	}
	current, err := s.GetSavedFlow(ctx, id, 0)
	if err != nil {
		return err
	}
	if current.Version != version {
		return fmt.Errorf("flow version conflict")
	}
	return internalflows.PreserveFlowChecks(baseline.Flow, candidate)
}

func validatePromotionTargets(result RunResult) error {
	for _, resolution := range result.Resolutions {
		if resolution.Rung == internalflows.VisionRung {
			return fmt.Errorf("vision-resolved run requires deterministic targeting before promotion")
		}
	}
	return nil
}

// ValidatePromotionCandidate defines the acceptance contract shared by preflight and persistence.
func ValidatePromotionCandidate(flow Flow) error {
	if flow.SuppressActuation {
		return fmt.Errorf("dry-run cannot be promoted")
	}
	if len(flow.Steps) == 0 {
		return fmt.Errorf("empty flow cannot be promoted")
	}
	if !strategy.Operation(flow.Steps[len(flow.Steps)-1].Kind).Assertion {
		return fmt.Errorf("promotion requires a terminal outcome assertion")
	}
	return validateFlowContract(flow)
}
