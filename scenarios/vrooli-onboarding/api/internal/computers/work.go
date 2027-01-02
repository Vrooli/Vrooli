package computers

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

// workEvery is how often waiting changes and unfinished moves are looked at when
// nothing new came.
const workEvery = 30 * time.Second

func (s *Service) wakeWork() {
	select {
	case s.kick <- struct{}{}:
	default:
	}
}

// Work makes waiting changes, brings a house along and carries on with moves,
// until ctx ends. A move
// that was cut off by a restart goes on from its journal.
func (s *Service) Work(ctx context.Context) {
	var working sync.WaitGroup
	defer working.Wait()
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		case <-s.kick:
		}
		s.begin(ctx, &working)
		timer.Reset(workEvery)
	}
}

// Once does everything that can be done now, and waits for it.
func (s *Service) Once(ctx context.Context) {
	var working sync.WaitGroup
	s.begin(ctx, &working)
	working.Wait()
}

// begin starts whatever is not under way. One app's move does not hold up another
// one's, or the waiting changes.
func (s *Service) begin(ctx context.Context, working *sync.WaitGroup) {
	start := func(name string, do func() error) {
		if _, busy := s.busy.LoadOrStore(name, true); busy {
			return
		}
		working.Go(func() {
			defer s.busy.Delete(name)
			if err := do(); err != nil && ctx.Err() == nil {
				slog.Error("work for other computers stopped", "work", name, "error", err)
			}
		})
	}
	start("waiting changes", func() error { return s.deliver(ctx) })
	start("the house that comes", func() error { return s.carryBring(ctx) })
	moves, err := s.moves.read(ctx)
	if err != nil {
		slog.Error("the journal of moves cannot be read", "error", err)
		return
	}
	for _, one := range moves {
		if one.Finished {
			continue
		}
		start(one.ID, func() error {
			// Read again: it may have ended between the list and here.
			now, err := s.moves.read(ctx)
			if err != nil {
				return err
			}
			for _, m := range now {
				if m.ID == one.ID && !m.Finished {
					return s.carryOn(ctx, &m)
				}
			}
			return nil
		})
	}
}
