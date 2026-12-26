package control

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/evidence"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"

	"github.com/google/uuid"
)

// Failure diagnostics are observational, bounded by the run, and use the same
// producer redaction policy as explicit observations. Unknown/locked/off screens
// are not captured, and the original assertion outcome is always preserved.
func (s *Service) captureAssertionFailure(ctx context.Context, strat strategy.Strategy, flow Flow, step Step, actor string) (*evidence.Reference, error) {
	reader, ok := strat.(strategy.StateReader)
	if !ok {
		return nil, fmt.Errorf("live screen state unavailable")
	}
	state, err := reader.ReadState(ctx)
	if err != nil || state.LockState != "unlocked" || state.ScreenState != "on" {
		return nil, strategy.NewFailureError(strategy.FailureSurfaceUnavailable, "visible surface unavailable")
	}
	observer, ok := strat.(strategy.Observer)
	if !ok {
		return nil, fmt.Errorf("screen observation unavailable")
	}
	frame, err := observer.Observe(ctx)
	if err != nil {
		return nil, err
	}
	redacted, err := evidence.CaptureWithPolicy(frame.Bytes, frame.MediaType, evidence.DefaultPolicy, flow.RedactSensitiveContent, flow.AllowUnredactedCapture, actor, sensitiveRegions(step))
	if err != nil {
		return nil, err
	}
	ref, err := evidence.NewReference(uuid.NewString(), redacted.Bytes, redacted)
	if err != nil {
		return nil, err
	}
	if err := s.persistArtifact(ctx, ref.ID, redacted.Bytes, "image"); err != nil {
		return nil, err
	}
	return &ref, nil
}

func sensitiveRegions(step Step) []evidence.Region {
	raw, ok := step.Arguments["sensitive_regions"].([]any)
	if !ok {
		return nil
	}
	regions := make([]evidence.Region, 0, len(raw))
	for _, item := range raw {
		values, ok := item.([]any)
		if !ok || len(values) != 4 {
			continue
		}
		coordinates := make([]int, 4)
		valid := true
		for i, value := range values {
			number, ok := value.(float64)
			if !ok {
				valid = false
				break
			}
			coordinates[i] = int(number)
		}
		if valid {
			regions = append(regions, evidence.Region{X0: coordinates[0], Y0: coordinates[1], X1: coordinates[2], Y1: coordinates[3]})
		}
	}
	return regions
}

func coordinates(step Step) (float64, float64, error) {
	if raw, ok := step.Arguments["x"]; ok {
		x, xok := number(raw)
		y, yok := number(step.Arguments["y"])
		if xok && yok {
			return x, y, nil
		}
	}
	parts := strings.Split(step.Target, ",")
	if len(parts) == 2 {
		x, xerr := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
		y, yerr := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
		if xerr == nil && yerr == nil {
			return x, y, nil
		}
	}
	return 0, 0, fmt.Errorf("tap step %q requires target coordinates x,y", step.ID)
}

func number(value any) (float64, bool) {
	switch v := value.(type) {
	case float64:
		return v, true
	case int:
		return float64(v), true
	case json.Number:
		f, err := v.Float64()
		return f, err == nil
	default:
		return 0, false
	}
}
