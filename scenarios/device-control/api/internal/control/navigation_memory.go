package control

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/navigationmemory"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

// PlanKnownGoal targets screens learned from earlier successful runs of the
// same stable task/goal key. It enables deterministic replay without a model
// call after a typed terminal assertion has established the destination.
func (s *Service) PlanKnownGoal(ctx context.Context, deviceID, goalKey string, current strategy.SemanticSnapshot) ([]navigationmemory.Transition, bool, error) {
	planner, found, err := s.LoadKnownGoalPlanner(ctx, deviceID, goalKey)
	if err != nil || !found {
		return nil, false, err
	}
	path, found := planner.Route(current)
	return path, found, nil
}

// LoadKnownGoalPlanner snapshots the confirmed transitions and typed terminal
// screens for one run. The immutable planner can route later fresh snapshots
// without querying durable storage on every action edge.
func (s *Service) LoadKnownGoalPlanner(ctx context.Context, deviceID, goalKey string) (navigationmemory.GoalPlanner, bool, error) {
	if s.db == nil {
		return navigationmemory.GoalPlanner{}, false, nil
	}
	return navigationmemory.NewStore(s.db).LoadGoalPlanner(ctx, strings.TrimSpace(deviceID), strings.TrimSpace(goalKey))
}

// RememberNavigationTransition stores only evidence-backed confirmed edges;
// navigationmemory.Store rejects destructive or malformed transitions.
func (s *Service) RememberNavigationTransition(ctx context.Context, deviceID string, edge navigationmemory.Transition, observedAt time.Time) error {
	if s.db == nil {
		return fmt.Errorf("navigation memory is unavailable without durable storage")
	}
	return navigationmemory.NewStore(s.db).Record(ctx, deviceID, edge, observedAt)
}

// RememberVerifiedGoal records a destination only after a typed terminal
// assertion was independently observed by the caller.
func (s *Service) RememberVerifiedGoal(ctx context.Context, deviceID, goalKey string, terminal strategy.SemanticSnapshot, evidenceRef string, observedAt time.Time) error {
	if s.db == nil {
		return fmt.Errorf("navigation memory is unavailable without durable storage")
	}
	return navigationmemory.NewStore(s.db).RecordVerifiedGoal(ctx, deviceID, goalKey, terminal, evidenceRef, observedAt)
}
