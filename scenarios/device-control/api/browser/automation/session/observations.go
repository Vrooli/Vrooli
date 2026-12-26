package session

import (
	"context"
	"errors"

	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
)

// StreamObservations follows the session's console and/or network events
// through the driver's privately owned read-only CDP session. One observe
// admission is authorized for the current page before the stream opens; the
// ready callback runs after that check and before any event is read, so a
// caller can commit its response only for an admitted stream.
func (s *Session) StreamObservations(
	ctx context.Context,
	modalities []string,
	ready func(*driver.NavigationStateResponse) error,
	emit func(driver.SessionObservation) error,
) error {
	if s.isClosed() {
		return errors.New("session closed")
	}
	state, err := s.ReadNavigationState(ctx, "observe", "", "")
	if err != nil {
		return err
	}
	if ready != nil {
		if err := ready(state); err != nil {
			return err
		}
	}
	return s.client.StreamSessionObservations(ctx, s.id, s.executionID, s.leaseID, modalities, emit)
}
