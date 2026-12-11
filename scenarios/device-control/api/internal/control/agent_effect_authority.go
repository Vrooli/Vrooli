package control

import (
	"context"
	"errors"
	"time"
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

func agentExecutionSession(ctx context.Context) (Session, bool) {
	session, ok := ctx.Value(agentExecutionSessionKey{}).(Session)
	return session, ok && session.ID != "" && session.LeaseToken != ""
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
	if session, attached := agentExecutionSession(ctx); attached {
		current, err := s.sessionForLease(ctx, deviceID, session.LeaseToken)
		if err != nil || current.ID != session.ID {
			return Session{}, false, ErrDeviceTargetLease
		}
		return current, false, nil
	}
	session, err := s.AcquireContext(ctx, deviceID, actor, 2*time.Minute)
	return session, true, err
}
