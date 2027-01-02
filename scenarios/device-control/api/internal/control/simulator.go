package control

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/recordings"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

// ValidateNavigationStep permits only destinations the recorder can retain
// verbatim. An operator must replace redacted addresses before replay.
func ValidateNavigationStep(step Step) error {
	if step.Kind != "navigate" || step.RetryBudget != 0 || len(step.Arguments) != 0 {
		return errors.New("a simulator navigation step takes one address and no retries or arguments")
	}
	if len(step.Target) > 8192 || step.Target == "" {
		return errors.New("a simulator navigation step requires a web address of at most 8192 bytes")
	}
	event := recordings.NavigationEvent(step.Target)
	if event.Redacted || event.URL != step.Target {
		return errors.New("use an HTTP or HTTPS address without credentials, tokens, query parameters or fragments")
	}
	return nil
}

func (s *Service) IsIOSSimulator(id string) bool {
	row, ok := s.devices.Get(id)
	return ok && row.ID == id && row.HostNodeID == "" && row.StrategyID == "ios-simctl"
}

func (s *Service) simulatorRoute(id, capability string) (strategy.Strategy, error) {
	if !s.IsIOSSimulator(id) {
		return nil, ErrDeviceTargetUnavailable
	}
	route, err := s.requireCurrentEffectRoute(id, "simctl")
	if err != nil {
		return nil, ErrDeviceTargetUnavailable
	}
	row, ok := s.devices.Get(id)
	if !ok || row.Serial == "" {
		return nil, ErrDeviceTargetUnavailable
	}
	profile, ok := findTransportProfile(row.Transports, route)
	if !ok || profile.StrategyID != "ios-simctl" || profile.Capabilities[capability].Status != strategy.StatusAvailable {
		return nil, ErrDeviceTargetUnavailable
	}
	adapter, ok := s.strategyForTransportProfile(row, profile)
	if !ok {
		return nil, ErrDeviceTargetUnavailable
	}
	return adapter, nil
}

// ObserveIOSSimulator reads only the previously selected, currently booted
// device. The provider has no permission to boot or change the simulator.
func (s *Service) ObserveIOSSimulator(ctx context.Context, id string) (strategy.Frame, error) {
	adapter, err := s.simulatorRoute(id, strategy.CapScreenshot)
	observer, ok := adapter.(strategy.Observer)
	if err != nil || !ok {
		return strategy.Frame{}, ErrDeviceTargetUnavailable
	}
	probe, cancel := context.WithTimeout(ctx, deviceTargetIOTimeout)
	defer cancel()
	frame, err := observer.Observe(probe)
	if err != nil {
		return strategy.Frame{}, ErrDeviceTargetUnavailable
	}
	return normalizeTargetPNG(frame)
}

// NavigateIOSSimulator exposes web navigation only. The lower-level simctl
// adapter also supports app-specific deep links on explicit journey requests.
func (s *Service) NavigateIOSSimulator(ctx context.Context, id, owner, token, address string) error {
	session, err := s.nativeSession(ctx, id, owner, token)
	if err != nil {
		return err
	}
	u, err := url.Parse(address)
	if err != nil || len(address) > 8192 || strings.TrimSpace(address) != address || u.User != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return ErrDeviceTargetInput
	}
	op, finish, err := s.registerSessionOperation(ctx, session, id, deviceTargetIOTimeout)
	if err != nil {
		return ErrDeviceTargetLease
	}
	defer finish()
	adapter, err := s.simulatorRoute(id, strategy.CapInput)
	actor, ok := adapter.(strategy.InputActuator)
	if err != nil || !ok {
		return ErrDeviceTargetUnavailable
	}
	if op.Err() != nil {
		return ErrDeviceTargetLease
	}
	cause := uuid.NewString()
	err = actor.Actuate(op, strategy.Actuation{Action: "open-url", Value: address, CausationID: cause})
	outcome := "success"
	if err != nil {
		outcome = "failed"
	}

	s.journal.Append(ctx, Audit{ID: uuid.NewString(), Actor: session.Actor, DeviceID: id, Transport: "simctl", CausationID: cause, LeaseID: session.ID, Verb: "device-target-navigate", Outcome: outcome, CreatedAt: time.Now().UTC(), RedactionVerified: true, Interactive: true})
	if err != nil {
		if op.Err() != nil {
			return ErrDeviceTargetInputUncertain
		}
		return ErrDeviceTargetUnavailable
	}
	return nil
}
