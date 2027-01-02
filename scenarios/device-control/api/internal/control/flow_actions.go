package control

import (
	"bytes"
	"context"
	"fmt"
	"reflect"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

// The policy catalog assigns each operation to exactly one of these typed
// routes. An unknown route fails before any device operation.
var nativeHandlers = map[strategy.NativeRoute]func(*flowStep, context.Context) error{
	strategy.RouteInput:           (*flowStep).input,
	strategy.RouteNavigate:        (*flowStep).navigate,
	strategy.RouteWebView:         (*flowStep).webViewAction,
	strategy.RouteController:      (*flowStep).controller,
	strategy.RouteWait:            (*flowStep).wait,
	strategy.RouteObserve:         (*flowStep).observe,
	strategy.RouteFrameDifference: (*flowStep).frameDifference,
	strategy.RouteSemanticTarget:  (*flowStep).semanticTarget,
	strategy.RouteSemanticAssert:  (*flowStep).semanticAssert,
	strategy.RouteForeground:      (*flowStep).foreground,
	strategy.RouteLifecycle:       (*flowStep).application,
	strategy.RouteInstall:         (*flowStep).application,
	strategy.RouteArtifact:        (*flowStep).installArtifact,
	strategy.RouteCommand:         (*flowStep).command,
	strategy.RouteSettings:        (*flowStep).command,
	strategy.RouteRotate:          (*flowStep).rotate,
	strategy.RouteScreen:          (*flowStep).screen,
	strategy.RouteLogs:            (*flowStep).logs,
	strategy.RouteClipboard:       (*flowStep).readClipboard,
	strategy.RouteRecording:       (*flowStep).recording,
	strategy.RouteRestart:         (*flowStep).restart,
	strategy.RouteWireless:        (*flowStep).wireless,
	strategy.RouteWirelessAssert:  (*flowStep).assertWireless,
	strategy.RouteReverseTCP:      (*flowStep).reverseTCP,
	strategy.RouteProperty:        (*flowStep).property,
	strategy.RouteSensor:          (*flowStep).sensor,
	strategy.RouteMedia:           (*flowStep).media,
}

// Only effectful calls use dispatch. An error does not imply the native
// side rejected an operation, so an uncertain effect is never retried.
func (e *flowStep) dispatch(ctx context.Context, effect func() error) error {
	out := e.outcome()
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := authorizeAgentRunOperation(ctx); err != nil {
		return err
	}
	if isDeviceTargetActor(e.session.Actor) {
		if err := e.service.requireTargetInputScreen(ctx, e.session); err != nil {
			return err
		}
	}
	out.DispatchStatus = "adapter_error"
	if err := effect(); err != nil {
		return err
	}
	out.DispatchStatus = "acknowledged"
	return nil
}

func (e *flowStep) actuate(ctx context.Context, event strategy.Actuation) error {
	adapter, ok := e.adapter.(strategy.InputActuator)
	if !ok {
		return &strategy.UnsupportedCapabilityError{Capability: e.op.Capability, Operation: e.op.Kind}
	}
	event.CausationID = e.causationID
	return e.dispatch(ctx, func() error { return adapter.Actuate(ctx, event) })
}

func (e *flowStep) input(ctx context.Context) error {
	event, err := inputEvent(e.step)
	if err != nil {
		return err
	}
	if err = e.actuate(ctx, event); err != nil {
		return err
	}
	if e.step.Kind == "double-tap" {
		return e.actuate(ctx, event)
	}
	return nil
}

func (e *flowStep) navigate(ctx context.Context) error {
	if e.adapter.ID() != "ios-simctl" || !e.service.IsIOSSimulator(e.deviceID) {
		return ErrDeviceTargetUnavailable
	}
	return e.actuate(ctx, strategy.Actuation{Action: "open-url", Value: e.step.Target})
}

func (e *flowStep) controller(ctx context.Context) error {
	if e.step.Kind == "controller-clear" {
		if e.step.Target != "" || len(e.step.Arguments) != 0 || e.step.RetryBudget != 0 || e.flow.RetryBudget != 0 {
			return fmt.Errorf("a controller-clear step cannot specify a target, arguments or retries")
		}
		return e.dispatch(ctx, func() error {
			_, err := e.service.applyControllerClear(ctx, e.session, e.flow.Transport)
			return err
		})
	}
	state, hold, err := parseControllerStep(e.step)
	if err != nil {
		return err
	}
	return e.dispatch(ctx, func() error {
		_, err := e.service.applyControllerHold(ctx, e.session, e.flow.Transport, state, hold)
		return err
	})
}

func (e *flowStep) wait(ctx context.Context) error {
	settle := 25 * time.Millisecond
	if millis, _ := number(e.step.Arguments["settle_ms"]); millis > 0 {
		settle = time.Duration(millis) * time.Millisecond
	}
	timer := time.NewTimer(settle)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("bounded wait exceeded %dms", e.step.TimeoutMS)
	}
}

func (e *flowStep) frameDifference(context.Context) error {
	if len(e.previousFrame) == 0 || len(e.lastFrame) == 0 {
		return fmt.Errorf("frame-difference assertion requires two observe captures")
	}
	if bytes.Equal(e.previousFrame, e.lastFrame) {
		return fmt.Errorf("frame-difference assertion failed: before and after captures are identical")
	}
	return nil
}

func (e *flowStep) command(ctx context.Context) error {
	pkg, _ := e.step.Arguments["package"].(string)
	return e.actuate(ctx, strategy.Actuation{Action: e.step.Kind, Value: e.step.Target, Package: pkg})
}

func (e *flowStep) rotate(ctx context.Context) error {
	if e.baseline.Orientation == "" {
		snapshot, err := e.adapter.(strategy.StateReader).ReadState(ctx)
		if err != nil || snapshot.Orientation == "" || (snapshot.RotationSettings != nil && len(snapshot.RotationSettings) != 2) {
			return fmt.Errorf("rotation baseline is unavailable")
		}
		snapshot.LockState = ""
		e.prepareRestoration(snapshot)
	}
	return e.command(ctx)
}

func (e *flowStep) restart(ctx context.Context) error {
	return e.dispatch(ctx, func() error { return e.adapter.(strategy.DeviceRestarter).RestartDevice(ctx) })
}

func (e *flowStep) wireless(ctx context.Context) error {
	return e.dispatch(ctx, func() error {
		return e.adapter.(strategy.WirelessDebuggingController).SetWirelessDebugging(ctx, e.step.Target == "enable")
	})
}

func (e *flowStep) assertWireless(ctx context.Context) error {
	observed, err := e.adapter.(strategy.StateReader).ReadState(ctx)
	if err != nil || observed.WirelessDebugging == nil || observed.WirelessDebugging.NativeEnabled == nil || *observed.WirelessDebugging.NativeEnabled != (e.step.Target == "enable") {
		return fmt.Errorf("native wireless debugging expected state was not observed")
	}
	return nil
}

func (e *flowStep) reverseTCP(ctx context.Context) error {
	devicePort, hostPort, err := reverseTCPPorts(e.step)
	if err != nil {
		return err
	}
	return e.dispatch(ctx, func() error {
		if e.step.Kind == "reverse-tcp-remove" {
			return e.adapter.(strategy.ReverseTCPRemover).RemoveReverseTCP(ctx, devicePort, hostPort)
		}
		cleanup, err := e.adapter.(strategy.ReverseTCPForwarder).OpenReverseTCP(ctx, devicePort, hostPort)
		if cleanup != nil {
			e.restoration.Push(fmt.Sprintf("reverse-tcp-%d", devicePort), cleanup)
		}
		return err
	})
}

func (e *flowStep) property(ctx context.Context) error {
	p := e.adapter.(strategy.PropertyActuator)
	name := stepProperty(e.step)
	current, err := p.GetProperty(ctx, name)
	if err != nil {
		return err
	}
	switch e.step.Kind {
	case "property-get":
		return nil
	case "property-assert":
		if !reflect.DeepEqual(current, e.step.Arguments["equals"]) {
			return fmt.Errorf("property assertion failed for %s", name)
		}
		return nil
	case "property-set":
		value := stepValue(e.step)
		err := e.dispatch(ctx, func() error {
			return p.SetProperty(ctx, strategy.PropertySet{Name: name, Value: value, CausationID: e.causationID})
		})
		if err != nil {
			return err
		}
		e.service.rememberObservedState(e.deviceID, e.flow.Transport, name, value)
		class := strategy.StateBearing
		for _, property := range e.declaration.Properties {
			if property.Name == name && property.StateClass != "" {
				class = property.StateClass
				break
			}
		}
		e.changed(name, current, value, class, time.Time{})
		return nil
	}
	return fmt.Errorf("unsupported property step %q", e.step.Kind)
}

func (e *flowStep) sensor(ctx context.Context) error {
	readings, err := e.adapter.(strategy.SensorReader).ReadSensors(ctx)
	if err != nil {
		return err
	}
	for _, reading := range readings {
		old, changed, prior := e.service.observeState(e.deviceID, e.flow.Transport, reading.Name, reading.Value)
		if changed && prior {
			at := time.Now().UTC()
			if reading.ObservedAt != nil {
				at = *reading.ObservedAt
			}
			e.changed(reading.Name, old, reading.Value, reading.StateClass, at)
		}
	}
	return nil
}

func (e *flowStep) media(ctx context.Context) error {
	cmd, err := e.declaration.MediaCommandFor(e.step.Kind, stepValue(e.step))
	if err != nil {
		return err
	}
	if err = e.service.checkMediaVolume(ctx, e.adapter, cmd); err != nil {
		return err
	}
	cmd.CausationID = e.causationID
	err = e.dispatch(ctx, func() error { return e.adapter.(strategy.MediaController).ControlMedia(ctx, cmd) })
	if err == nil {
		e.changed("media."+cmd.Action, nil, cmd.Value, strategy.EventBearing, time.Time{})
	}
	return err
}

func (e *flowStep) changed(name string, before, after any, class string, at time.Time) {
	if class == "" {
		class = strategy.StateBearing
	}
	if at.IsZero() {
		at = time.Now().UTC()
	}
	e.service.EmitStateChange(strategy.StateChangeEvent{DeviceID: e.deviceID, Transport: e.flow.Transport, Attribute: name, OldValue: before, NewValue: after, ObservedAt: at, CausationID: e.causationID, StateClass: class})
}

// A media flow and an agent may select different transports, but both obey
// the same configured volume ceiling as the interactive volume endpoint.
func (s *Service) checkMediaVolume(ctx context.Context, d strategy.Strategy, cmd strategy.MediaCommand) error {
	var intent VolumeIntent
	switch cmd.Action {
	case "volume-up":
		intent = VolumeIntent{Kind: "directional", Direction: "up"}
	case "volume", "volume-set":
		level, ok := asNumber(cmd.Value)
		if !ok || !strategy.ValidVolume(level) {
			return fmt.Errorf("an absolute volume level is required")
		}
		intent = VolumeIntent{Kind: "absolute", Value: level}
	default:
		return nil
	}
	s.mu.Lock()
	ceiling := s.maxVolumePercent
	s.mu.Unlock()
	var before strategy.DeviceState
	if intent.Direction == "up" && ceiling < 100 {
		if reader, ok := d.(strategy.StateReader); ok {
			if err := authorizeAgentRunOperation(ctx); err != nil {
				return err
			}
			if state, err := reader.ReadState(ctx); err == nil {
				before = state
			}
		}
	}
	_, err := clampVolumePlan(intent, before, VolumePlan{Action: cmd.Action, ActionTransport: d.ID(), Repeat: 1}, ceiling)
	return err
}
