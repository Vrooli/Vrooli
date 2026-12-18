package deviceworkspace

import (
	"context"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
)

// RunAuthorizer checks a run against the exact native control turn. A grant
// can outlive a turn when the operator takes control and hands it back.
type RunAuthorizer struct {
	Current func(context.Context, string) (control.DeviceTargetRunBinding, control.Session, error)
	Verify  func(context.Context, string, control.DeviceTargetRunBinding) error
}

func (a RunAuthorizer) Bind(ctx context.Context, identity, targetID string) (func(context.Context) error, control.Session, error) {
	binding, session, err := a.Current(ctx, targetID)
	if err != nil || binding.TargetID != targetID || session.ID == "" || session.DeviceID != targetID {
		return nil, control.Session{}, ErrAgentRunRefused
	}
	// Re-read after the remote grant check. The operator can take control
	// while the request is in flight, including during initial admission.
	check := func(effectCtx context.Context) error {
		if err := a.Verify(effectCtx, identity, binding); err != nil {
			return err
		}
		current, held, err := a.Current(effectCtx, targetID)
		if err != nil || current != binding || held.ID != session.ID || held.Bridge != session.Bridge {
			return ErrAgentRunRefused
		}
		return nil
	}
	if err := check(ctx); err != nil {
		return nil, control.Session{}, err
	}
	return check, session, nil
}
