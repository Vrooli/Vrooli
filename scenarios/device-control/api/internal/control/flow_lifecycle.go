package control

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

func (e *flowStep) foreground(ctx context.Context) error {
	state, err := e.adapter.(strategy.StateReader).ReadState(ctx)
	if err != nil {
		return err
	}
	if state.ForegroundPackage == "" || state.Unavailable["foreground_package"] != "" {
		return fmt.Errorf("foreground application is unknown")
	}
	if state.ForegroundPackage != e.step.Target {
		return fmt.Errorf("foreground application %q does not match %q", state.ForegroundPackage, e.step.Target)
	}
	return nil
}

func (e *flowStep) installArtifact(ctx context.Context) error {
	proof, err := e.service.installVerifiedAndroidArtifact(ctx, e.deviceID, e.session, e.adapter, e.step)
	e.chapter.ArtifactInstall = proof
	if proof != nil {
		e.chapter.Outcome = proof.Outcome
	}
	if err == nil {
		e.chapter.Message = fmt.Sprintf("installed and verified %s version %s from %s", proof.PackageName, proof.VersionName, proof.ImmutableRef)
	}
	return err
}

func stepString(step Step, name string) string {
	v, _ := step.Arguments[name].(string)
	if v != "" {
		return v
	}
	return step.Target
}

func (e *flowStep) application(ctx context.Context) error {
	pkg := stepString(e.step, "package")
	lifecycle := e.adapter.(strategy.AppLifecycle)
	var err error
	if e.op.Route == strategy.RouteInstall {
		err = e.actuate(ctx, strategy.Actuation{Action: e.step.Kind, Package: pkg, Value: stepString(e.step, "value")})
	} else {
		request := strategy.AppLifecycleRequest{Operation: e.step.Kind, Package: pkg, Value: stepString(e.step, "value"), Permission: stepString(e.step, "permission")}
		if e.step.Kind == "package-state" {
			request.Value, _ = e.step.Arguments["expected"].(string)
		}
		var state strategy.AppLifecycleResult
		err = e.dispatch(ctx, func() error {
			var dispatchErr error
			state, dispatchErr = lifecycle.AppLifecycle(ctx, request)
			return dispatchErr
		})
		if err == nil && state.Status != strategy.StatusAvailable {
			e.outcome().DispatchStatus = "rejected"
			err = &strategy.AvailabilityError{Reason: state.Reason, NextAction: "re-probe app lifecycle capability before retrying"}
		}
		if err == nil && e.step.Kind == "package-state" {
			return e.verifyPackage(request, state)
		}
	}
	// User-supplied postconditions are additional checks. An unrelated
	// capability or screen check cannot replace a package readback.
	if e.op.Readback == "" || (e.agentLaunchReadback && e.step.Kind == "launch") {
		return err
	}
	if authErr := authorizeAgentRunOperation(ctx); authErr != nil {
		e.outcome().ObservationStatus, e.outcome().PostconditionStatus = "unavailable", "unavailable"
		return errors.Join(err, authErr)
	}
	return e.readLifecycle(ctx, lifecycle, pkg, err)
}

func (e *flowStep) verifyPackage(request strategy.AppLifecycleRequest, state strategy.AppLifecycleResult) error {
	out := e.outcome()
	out.ObservationSource = "AppLifecycle.package-state"
	out.CausalityStatus = "not_applicable"
	if state.Package != request.Package || state.Package == "" {
		out.ObservationStatus, out.PostconditionStatus = "unavailable", "unavailable"
		return fmt.Errorf("package-state did not identify the requested package")
	}
	out.ObservedState = "absent"
	if state.Installed {
		out.ObservedState = "present"
	}
	if request.Value != "" && request.Value != out.ObservedState {
		out.ObservationStatus, out.PostconditionStatus = "mismatching", "failed"
		return fmt.Errorf("package-state expected %s, observed %s", request.Value, out.ObservedState)
	}
	out.ObservationStatus, out.PostconditionStatus = "matching", "verified"
	return nil
}

// A fresh matching state does not prove acceptance if dispatch itself failed.
func (e *flowStep) readLifecycle(ctx context.Context, lifecycle strategy.AppLifecycle, pkg string, dispatchErr error) error {
	out := e.outcome()
	action, operation := e.step.Kind, e.op.Readback
	out.ObservationSource = "AppLifecycle." + operation
	out.ObservationStatus, out.PostconditionStatus = "unavailable", "unavailable"
	if err := ctx.Err(); err != nil {
		return errors.Join(dispatchErr, err)
	}
	state, err := lifecycle.AppLifecycle(ctx, strategy.AppLifecycleRequest{Operation: operation, Package: pkg})
	if err != nil || state.Status != strategy.StatusAvailable {
		if dispatchErr != nil {
			return fmt.Errorf("%s dispatch result is uncertain and %s readback is unavailable: %w", action, operation, dispatchErr)
		}
		if err != nil {
			return fmt.Errorf("%s was acknowledged but %s readback failed: %w", action, operation, err)
		}
		return fmt.Errorf("%s was acknowledged but %s is unavailable: %s", action, operation, state.Reason)
	}
	matched := false
	switch operation {
	case "foreground-state":
		out.ObservedState = observedForegroundPackage(state)
		matched = out.ObservedState == pkg
	case "package-state":
		out.ObservedState = state.Package
		matched = state.Installed && out.ObservedState == pkg
	case "home-state":
		out.ObservedState = state.HomeComponent
		home, _, _ := strings.Cut(state.HomeComponent, "/")
		matched = out.ObservedState == pkg || home == pkg
	}
	if out.ObservedState == "" {
		if dispatchErr != nil {
			return fmt.Errorf("%s dispatch result is uncertain and %s readback is unavailable: %w", action, operation, dispatchErr)
		}
		return fmt.Errorf("%s was acknowledged but %s readback is unavailable", action, operation)
	}
	if matched && pkg != "" {
		out.ObservationStatus, out.PostconditionStatus = "matching", "verified"
	} else {
		out.ObservationStatus, out.PostconditionStatus = "mismatching", "failed"
	}
	if dispatchErr != nil {
		return fmt.Errorf("%s dispatch returned an error; acceptance remains uncertain after %s readback: %w", action, operation, dispatchErr)
	}
	if out.PostconditionStatus != "verified" {
		return fmt.Errorf("%s was acknowledged but %s did not verify %s", action, operation, pkg)
	}
	return nil
}

func (e *flowStep) screen(ctx context.Context) error {
	wanted := "on"
	if e.step.Target == "sleep" {
		wanted = "off"
	}
	out := e.outcome()
	out.Action = "screen-" + e.step.Target
	read, ok := screenStateReader(e.adapter)
	if !ok {
		return fmt.Errorf("screen state readback is unavailable for this transport")
	}
	if before, err := read(ctx); err == nil && before.ScreenState == wanted {
		out.ObservationStatus, out.ObservationSource, out.ObservedState = "matching", "StateReader", before.ScreenState
		out.PostconditionStatus, out.CausalityStatus = "verified", "not_applicable"
		return nil
	}
	var err error
	if screen, ok := e.adapter.(strategy.ScreenController); ok {
		err = e.dispatch(ctx, func() error { return screen.SetScreenState(ctx, wanted) })
	} else {
		err = e.command(ctx)
	}
	if err == nil {
		for _, condition := range e.step.Postconditions {
			if _, ok := screenConditionTarget(condition.Kind); ok {
				return nil
			}
		}
	}
	if authErr := authorizeAgentRunOperation(ctx); authErr != nil {
		return errors.Join(err, authErr)
	}
	verifyErr := e.observeScreen(ctx, wanted)
	if err != nil {
		return fmt.Errorf("screen command returned an error; acceptance is uncertain: %w", err)
	}
	return verifyErr
}

func (e *flowStep) observeScreen(ctx context.Context, wanted string) error {
	read, ok := screenStateReader(e.adapter)
	if !ok {
		return fmt.Errorf("screen state readback is unavailable for this transport")
	}
	observed, readErr, err := waitForScreenState(ctx, read, wanted)
	recordScreenObservation(e.outcome(), observed, wanted, readErr, "StateReader")
	return err
}
