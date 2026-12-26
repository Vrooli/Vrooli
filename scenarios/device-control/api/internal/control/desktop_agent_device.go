package control

import (
	"context"
	"fmt"
	"strings"
	"time"

	devicedomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/hostdesktop"
)

// ensureDesktopAgentDevice binds the host-desktop device to the current
// approved DesktopAgentTurn. Only a caller whose verified Agent Manager run
// holds that exact turn can refresh the binding. The binding and location
// strategy override are discarded when the turn is absent or the verifier
// refuses, so no stale desktop authority survives the turn.
func (s *Service) ensureDesktopAgentDevice(ctx context.Context, owner, deviceID string) (string, bool, error) {
	deviceID = strings.TrimSpace(deviceID)
	if deviceID != hostdesktop.ID {
		return deviceID, false, nil
	}
	if viewer := s.LocalDesktop(ctx); viewer != nil {
		return s.registerDesktopStrategy(ctx, deviceID, newDesktopLocalStrategy(viewer), "Local desktop")
	}
	turn := s.CurrentDesktopAgent(ctx)
	if turn == nil {
		return "", true, fmt.Errorf("local signed desktop helper is unavailable to this caller; open Device Control on this computer or use the local operator surface")
	}
	s.mu.Lock()
	authorizer := s.desktopAgentAuthorizer
	s.mu.Unlock()
	if authorizer == nil {
		return "", true, fmt.Errorf("desktop turn authority is unavailable")
	}
	if err := authorizer(ctx, turn.Binding()); err != nil {
		return "", true, fmt.Errorf("desktop turn is not authorized for this caller: %w", err)
	}
	return s.registerDesktopStrategy(ctx, deviceID, newDesktopAgentStrategy(turn), "Approved local desktop")
}

func (s *Service) registerDesktopStrategy(ctx context.Context, deviceID string, adapter strategy.Strategy, model string) (string, bool, error) {
	declaration, err := adapter.Describe(ctx)
	if err != nil {
		return "", true, fmt.Errorf("describe local desktop strategy: %w", err)
	}
	if declaration.Status != strategy.StatusAvailable {
		reason := strings.TrimSpace(declaration.Reason)
		if reason == "" {
			reason = "local desktop strategy is unavailable"
		}
		return "", true, fmt.Errorf("desktop: %s", reason)
	}
	now := time.Now().UTC()
	s.devices.Upsert(devicedomain.Record{
		ID: deviceID, Name: "Local desktop", Kind: "desktop", DeviceClass: "desktop",
		Serial: deviceID, Model: model, StrategyID: adapter.ID(),
		Transport: "local", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable,
		ObservedAt: now, Capabilities: mapCaps(declaration), Operations: append([]string(nil), declaration.Operations...),
		Transports: []strategy.DeviceTransport{{
			StrategyID: adapter.ID(), Name: "local", Health: strategy.StatusAvailable,
			ObservedAt: &now, Capabilities: declaration.Capabilities,
		}},
	})
	s.setDeviceStrategy(deviceID, adapter)
	return deviceID, true, nil
}

// desktopAgentLease returns the exact held Device Control lease owned by the
// current approved desktop turn. The live agent loop reuses this lease so a
// signed desktop turn never creates a competing device lease.
func (s *Service) desktopAgentLease(ctx context.Context) (Session, error) {
	turn := s.CurrentDesktopAgent(ctx)
	if turn == nil {
		return Session{}, fmt.Errorf("%w: approved desktop turn is no longer active", ErrDeviceTargetLease)
	}
	actor := desktopOwnerActorPrefix + turn.actor()
	now := time.Now()
	s.sessionMu.Lock()
	defer s.sessionMu.Unlock()
	for _, session := range s.sessions {
		if session.DeviceID == hostdesktop.ID && session.State == "held" && now.Before(session.ExpiresAt) &&
			!session.ObservationOnly && session.Actor == actor {
			return session, nil
		}
	}
	return Session{}, fmt.Errorf("%w: approved desktop turn has no held lease", ErrDeviceTargetLease)
}
