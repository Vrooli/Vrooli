package workbench

import (
	"context"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/execution"
)

type guestRunner interface {
	DeviceRunner
	NativeSurface(ctx context.Context, id, owner string) (control.NativeSurface, error)
}
type guestCheck struct {
	ProgramID string `json:"program_id"`
	Version   int    `json:"version"`
	DeviceID  string `json:"device_id"`
}

func (g guestCheck) launch() launch { return launch{DeviceID: g.DeviceID, Version: g.Version} }

type guestPlan struct {
	flow     execution.Flow
	runner   guestRunner
	warnings []string
}

var disposableOnly = conflict("Choose an idle temporary Android guest. Release live control before validating.")
var guestStepLimit = invalid("Use a short Android draft with Home, Back, controller holds or recorded gestures. No text, retries or profiles.")

// A browser draft can never expand its own authority to a personal device.
// Both preflight and dispatch resolve an exact, independently owned guest.
func (s *service) guestPlan(ctx context.Context, owner string, after guestCheck) (*guestPlan, error) {
	if s.guest == nil {
		return nil, disposableOnly
	}
	device, ok := s.guest(owner, after.DeviceID)
	if !ok {
		return nil, disposableOnly
	}
	live, err := device.NativeSurface(ctx, after.DeviceID, owner)
	if err != nil || live.ID != after.DeviceID || !live.Android || !live.CanControl || live.Driver != "idle" || live.Availability != "ready" {
		return nil, disposableOnly
	}
	flow, err := s.resolve(ctx, owner, after.ProgramID, after.launch())
	if err != nil {
		return nil, err
	}
	if len(flow.Steps) > 8 || flow.RetryBudget != 0 || flow.Transport != "" || flow.AuthProfileID != "" || flow.ApplicationID != "" ||
		flow.ApplicationRevision != "" || flow.SuppressActuation || flow.AllowUnredactedCapture || !flow.RedactSensitiveContent ||
		flow.MaxDurationMS < 0 || flow.MaxDurationMS > 30000 {
		return nil, guestStepLimit
	}
	if flow.MaxDurationMS == 0 {
		flow.MaxDurationMS = 30000
	}
	for _, step := range flow.Steps {
		if step.RetryBudget != 0 || step.TimeoutMS < 0 || step.TimeoutMS > 30000 || len(step.Preconditions) > 0 || len(step.Postconditions) > 0 {
			return nil, guestStepLimit
		}
		switch step.Kind {
		case "key":
			if (step.Target != "KEYCODE_HOME" && step.Target != "KEYCODE_BACK") || len(step.Arguments) != 0 {
				return nil, guestStepLimit
			}
		case "tap", "swipe":
			width, _ := step.Arguments["width"].(float64)
			height, _ := step.Arguments["height"].(float64)
			if step.Target != "" || width < 1 || height < 1 {
				return nil, guestStepLimit
			}
		case "controller": // The shared controller validator runs in resolve and again at dispatch.
		default:
			return nil, guestStepLimit
		}
	}
	report := device.Validate(ctx, flow, after.DeviceID)
	if !report.Runnable || len(report.Gaps) > 0 {
		return nil, conflict("The guest cannot perform these steps. Review its input capabilities or choose another guest.")
	}
	return &guestPlan{flow: flow, runner: device, warnings: report.Warnings}, nil
}
