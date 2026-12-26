package control

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

// remoteWorkspaceInput carries one human workspace gesture/controller command
// across the Bridge lane. The control plane still owns the workspace lease;
// the node confirms that lease with Bridge and applies the command under one
// bounded local session with its normal screen and geometry checks (D-068).
func (s *Service) remoteWorkspaceInput(ctx context.Context, session Session, owner string, action DeviceTargetInput) error {
	flow, err := workspaceInputFlow(action)
	if err != nil {
		return ErrDeviceTargetInput
	}
	token, err := s.workspaceDispatchToken(ctx, session)
	if err != nil {
		return err
	}
	result, err := s.executeRemoteFlow(ctx, flow, session.DeviceID, session.Actor, token, session, remoteFlowExecution{
		confirmed: true, workspaceOwner: owner, workspaceActor: session.Actor,
	})
	if err != nil {
		return err
	}
	if result.Disposition != "passed" {
		return workspaceFlowFailure(result)
	}
	return nil
}

func (s *Service) remoteWorkspaceActuation(ctx context.Context, session Session, owner string, command DirectActuation) (Audit, error) {
	flow, err := workspaceActuationFlow(command)
	if err != nil {
		return Audit{}, err
	}
	token, err := s.workspaceDispatchToken(ctx, session)
	if err != nil {
		return Audit{}, err
	}
	result, err := s.executeRemoteFlow(ctx, flow, session.DeviceID, session.Actor, token, session, remoteFlowExecution{
		confirmed: true, workspaceOwner: owner, workspaceActor: session.Actor,
	})
	if err != nil {
		return Audit{}, err
	}
	if result.Disposition != "passed" {
		return Audit{}, workspaceFlowFailure(result)
	}
	transport := firstNonEmpty(strings.TrimSpace(command.Transport), strings.TrimSpace(result.Binding.Transport))
	record := Audit{ID: uuid.NewString(), Actor: session.Actor, DeviceID: session.DeviceID, Transport: transport,
		CausationID: uuid.NewString(), LeaseID: session.ID, Verb: "direct-actuation", Outcome: "success",
		CreatedAt: time.Now().UTC(), RedactionVerified: true, Interactive: true}
	s.journal.Append(ctx, record)
	return record, nil
}

func (s *Service) remoteWorkspaceController(ctx context.Context, session Session, owner string, state strategy.ControllerState, hold time.Duration) (any, error) {
	clear := hold == 0 && len(state.Buttons) == 0 && len(state.Axes) == 0
	step := Step{ID: "controller", Kind: "controller", RequiredCapabilities: []string{strategy.CapControllerState}}
	if clear {
		step.Kind = "controller-clear"
	} else {
		if hold < time.Millisecond || hold > maxControllerHold || validateControllerState(state, false) != nil {
			return nil, ErrDeviceTargetInput
		}
		step.Arguments = map[string]any{"duration_ms": hold.Milliseconds()}
		if len(state.Buttons) > 0 {
			step.Arguments["buttons"] = append([]string(nil), state.Buttons...)
		}
		if len(state.Axes) > 0 {
			axes := make([]map[string]any, 0, len(state.Axes))
			for _, axis := range state.Axes {
				axes = append(axes, map[string]any{"name": axis.Name, "value": axis.Value})
			}
			step.Arguments["axes"] = axes
		}
		// Flow validation requires the step deadline to leave time for neutral release.
		step.TimeoutMS = hold.Milliseconds() + 5000
	}
	flow := Flow{ID: "workspace-controller", Steps: []Step{step}}
	token, err := s.workspaceDispatchToken(ctx, session)
	if err != nil {
		return nil, err
	}
	result, err := s.executeRemoteFlow(ctx, flow, session.DeviceID, session.Actor, token, session, remoteFlowExecution{
		confirmed: true, workspaceOwner: owner, workspaceActor: session.Actor,
	})
	if err != nil {
		return nil, err
	}
	if result.Disposition != "passed" {
		return nil, workspaceFlowFailure(result)
	}
	if clear {
		return ControllerClearResult{ReleaseAcknowledged: true}, nil
	}
	return ControllerStateResult{State: state, StartedAt: time.Now().UTC().Add(-hold), HoldMS: hold.Milliseconds(), Termination: "completed", ReleaseOK: true}, nil
}

func workspaceInputFlow(action DeviceTargetInput) (Flow, error) {
	if !action.valid() {
		return Flow{}, ErrDeviceTargetInput
	}
	step := Step{ID: "input", RequiredCapabilities: []string{strategy.CapInput}}
	if key := action.keyCode(); key != "" {
		step.Kind, step.Target = "key", key
	} else if action.Kind == "text" {
		step.Kind, step.Target = "text", action.Text
	} else {
		switch action.Kind {
		case "tap":
			step.Kind = "tap"
			step.Arguments = map[string]any{
				"x": float64(*action.X), "y": float64(*action.Y),
				"width": action.Width, "height": action.Height, "coordinate_space": "pixel",
			}
		case "swipe":
			step.Kind = "swipe"
			step.Arguments = map[string]any{
				"start_x": float64(*action.X) / float64(action.Width),
				"start_y": float64(*action.Y) / float64(action.Height),
				"end_x":   float64(*action.EndX) / float64(action.Width),
				"end_y":   float64(*action.EndY) / float64(action.Height),
				"width":   action.Width, "height": action.Height,
				"duration_ms": action.DurationMS,
			}
		default:
			return Flow{}, ErrDeviceTargetInput
		}
	}
	return Flow{ID: "workspace-input", Steps: []Step{step}}, nil
}

func workspaceActuationFlow(command DirectActuation) (Flow, error) {
	if err := validateDirectActuationRequest(command); err != nil {
		return Flow{}, err
	}
	steps := make([]Step, 0, 1)
	switch {
	case command.Key != "":
		repeat := command.Repeat
		if repeat == 0 {
			repeat = 1
		}
		for index := 0; index < repeat; index++ {
			steps = append(steps, Step{ID: fmt.Sprintf("key-%d", index+1), Kind: "key", Target: strings.TrimSpace(command.Key), RequiredCapabilities: []string{strategy.CapInput}})
		}
	case command.Text != "":
		steps = append(steps, Step{ID: "text", Kind: "text", Target: command.Text, RequiredCapabilities: []string{strategy.CapInput}})
	case command.Property != "":
		steps = append(steps, Step{ID: "property", Kind: "property-set", RequiredCapabilities: []string{strategy.CapProperty},
			Arguments: map[string]any{"name": strings.TrimSpace(command.Property), "value": command.Value}})
	default:
		action := strings.TrimSpace(firstNonEmpty(command.Media, command.Action))
		kind := "media-" + action
		arguments := map[string]any(nil)
		switch strings.ToLower(action) {
		case "volume-up", "volume-down", "mute":
			kind, arguments = "media-volume", map[string]any{"value": action}
		case "volume-set":
			kind, arguments = "media-volume", map[string]any{"value": command.Value}
		case "play", "pause", "stop", "next", "previous":
		default:
			return Flow{}, fmt.Errorf("direct media action %q has no flow step", action)
		}
		steps = append(steps, Step{ID: "media", Kind: kind, RequiredCapabilities: []string{strategy.CapMedia}, Arguments: arguments})
	}
	return Flow{ID: "workspace-actuation", Transport: strings.TrimSpace(command.Transport), Steps: steps}, nil
}

func workspaceFlowFailure(result RunResult) error {
	for _, chapter := range result.Chapters {
		if chapter.Disposition == "passed" {
			continue
		}
		switch chapter.FailureClass {
		case "frame-size":
			return ErrDeviceTargetFrame
		case "host-session":
			return ErrDeviceTargetLease
		}
		switch chapter.FailureCode {
		case strategy.FailureDeviceLocked, strategy.FailureScreenOff, strategy.FailureSurfaceUnavailable:
			return ErrDeviceTargetUnavailable
		}
		message := strings.TrimSpace(chapter.Message)
		if message == "" {
			message = result.Disposition
		}
		return fmt.Errorf("%w: %s", ErrDeviceTargetUnavailable, message)
	}
	if result.Disposition != "passed" {
		return ErrDeviceTargetUnavailable
	}
	return nil
}
