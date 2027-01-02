package recovery

import (
	"context"
	"github.com/vrooli/api-core/schedule"
)

// The desktop supervisor is the only owner of bundled process recovery.
// Keep event history available and explicitly explain a manual restart request.
type desktopService struct{ *engine }

func NewDesktopService(repo Repository, clk schedule.Clock) Service {
	return &desktopService{engine: &engine{repo: repo, clock: clk, state: RecoveryState{Status: StatusIdle}}}
}

func (s *desktopService) Recover(ctx context.Context, _ bool) (EventOutcome, RecoveryEvent, error) {
	evt, err := s.persistSkipped(ctx, TriggerManual, "The desktop app manages connector recovery. Restart the desktop app to restart its connector.")
	return OutcomeSkipped, evt, err
}

func (*desktopService) Evaluate(context.Context) (RecoveryEvent, bool, error) {
	return RecoveryEvent{}, false, nil
}
