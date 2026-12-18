package workflow

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
)

// ExecutionReserver reserves one slot on this workflow owner for a bounded
// cross-surface operation. The returned child context must be used for both
// phases. Only the matching ad-hoc execution can consume its reservation.
type ExecutionReserver interface {
	ReserveAdhocExecution(context.Context, uuid.UUID) (context.Context, context.CancelFunc, error)
}

const MaxExecutionReservation = 2 * time.Minute

var errInactiveReservation = errors.New("execution reservation is no longer available")

type reservationKey struct{}

// Protected by the execution owner's lifecycle mutex. A single slot covers
// both the caller and the browser runner until the last of them has exited.
type executionReservation struct {
	done          <-chan struct{}
	cancel        context.CancelFunc
	used, running bool
}

func reservationFrom(ctx context.Context) *executionReservation {
	v, _ := ctx.Value(reservationKey{}).(*executionReservation)
	return v
}

func (s *WorkflowService) ReserveAdhocExecution(ctx context.Context, id uuid.UUID) (context.Context, context.CancelFunc, error) {
	if s == nil || id == uuid.Nil || ctx.Err() != nil || reservationFrom(ctx) != nil {
		return nil, nil, errInactiveReservation
	}
	s.executionLifecycleMu.Lock()
	defer s.executionLifecycleMu.Unlock()
	if s.executionClosing {
		return nil, nil, ErrWorkflowServiceShuttingDown
	}
	if s.reservations[id] != nil {
		return nil, nil, errInactiveReservation
	}
	if err := s.takeExecutionSlotLocked(); err != nil {
		return nil, nil, err
	}
	if s.reservations == nil {
		s.reservations = make(map[uuid.UUID]*executionReservation)
	}
	bounded, cancel := context.WithTimeout(ctx, MaxExecutionReservation)
	lease := &executionReservation{cancel: cancel, done: bounded.Done()}
	s.reservations[id] = lease
	release := func() {
		s.executionLifecycleMu.Lock()
		defer s.executionLifecycleMu.Unlock()
		if s.reservations[id] == lease {
			s.endReservationLocked(id, lease)
		}
	}
	stop := context.AfterFunc(bounded, release)
	return context.WithValue(bounded, reservationKey{}, lease), func() {
		stop()
		release()
	}, nil
}

func (s *WorkflowService) endReservationLocked(id uuid.UUID, lease *executionReservation) {
	delete(s.reservations, id)
	lease.cancel()
	if !lease.running {
		s.executionSlotsInUse--
	}
}
