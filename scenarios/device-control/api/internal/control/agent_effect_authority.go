package control

import (
	"context"
	"errors"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/hostdesktop"
)

var ErrAgentRunOperationUnauthorized = errors.New("Agent Manager device authorization is no longer valid")

type agentEffectAuthorityKey struct{}
type agentExecutionSessionKey struct{}

// WithAgentEffectAuthority binds an owner supplied authority check to one
// agent run context. Device effects invoke it immediately before dispatch.
func WithAgentEffectAuthority(ctx context.Context, authorize func(context.Context) error) context.Context {
	if authorize == nil {
		return ctx
	}
	return context.WithValue(ctx, agentEffectAuthorityKey{}, authorize)
}

// WithAgentExecutionSession lets a grant-bound agent reuse the target turn's
// exclusive lease instead of trying to acquire a competing lease.
func WithAgentExecutionSession(ctx context.Context, session Session) context.Context {
	return context.WithValue(ctx, agentExecutionSessionKey{}, session)
}

// A grant is an internal observation of one exact turn. It carries no
// bearer and never qualifies for public token-based operations. A missing
// or stale authority on an attached request must not acquire a new lease.
func (s *Service) agentExecutionSession(ctx context.Context, deviceID string) (Session, error) {
	issued, attached := ctx.Value(agentExecutionSessionKey{}).(Session)
	if !attached {
		return Session{}, nil
	}
	authorize, _ := ctx.Value(agentEffectAuthorityKey{}).(func(context.Context) error)
	if authorize == nil || issued.ID == "" || issued.DeviceID != deviceID {
		return Session{}, ErrDeviceTargetLease
	}
	_, current, err := s.DeviceTargetAgentSession(ctx, deviceID)
	if err != nil || issued != current || current.Bridge != s.attachmentFor(deviceID) {
		return Session{}, ErrDeviceTargetLease
	}
	return current, nil
}

func authorizeAgentRunOperation(ctx context.Context) error {
	authorize, _ := ctx.Value(agentEffectAuthorityKey{}).(func(context.Context) error)
	if authorize == nil {
		return nil
	}
	if err := authorize(ctx); err != nil {
		return errors.Join(ErrAgentRunOperationUnauthorized, err)
	}
	return nil
}

func (s *Service) agentIterationLease(ctx context.Context, deviceID, actor string) (Session, bool, error) {
	session, err := s.agentExecutionSession(ctx, deviceID)
	if err != nil || session.ID != "" {
		return session, false, err
	}
	if deviceID == hostdesktop.ID {
		if adapter, ok := s.localDesktopStrategy(deviceID); ok {
			session, err = adapter.AgentLease(ctx)
			return session, false, err
		}
		session, err = s.desktopAgentLease(ctx)
		return session, false, err
	}
	session, err = s.AcquireContext(ctx, deviceID, actor, 2*time.Minute)
	return session, true, err
}
