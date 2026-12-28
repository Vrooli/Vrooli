package compute

import (
	"context"
	"log/slog"
	"slices"
	"time"
)

// CostState is how far Compute Manager is with one review. Anything but the two
// named here leaves its spends counted in full.
type CostState string

const (
	Final  CostState = "final"
	Unused CostState = "unused"
)

// Cost is Compute Manager's answer about one review digest.
type Cost struct {
	ReviewDigest string
	State        CostState
	Minor        int64
}

// Costs asks Compute Manager what reviews came to. It takes nothing from an
// agent: an agent that could say what its rental cost would say nothing.
type Costs interface {
	Costs(ctx context.Context, currency string, reviewDigests []string) ([]Cost, error)
}

const (
	// unusedAfter is how old a spend is before "never used" is believed: a
	// change may still be being written.
	unusedAfter = time.Hour
	costTimeout = 2 * time.Second
	costBatch   = 200
)

func (s *Service) WithCosts(costs Costs) *Service {
	s.costs = costs
	return s
}

// learnCosts asks about the last week's approved spends that have no final
// answer yet, for one agent or, with no profile, for all. Without an answer
// they stay counted in full, so a failure is only logged. It must be called
// without the lock: Compute Manager may be calling us.
func (s *Service) learnCosts(ctx context.Context, profile string) {
	if s.costs == nil {
		return
	}
	open, err := s.unsettled(ctx, profile)
	if err != nil {
		slog.Warn("compute spend costs were not read", "error", err)
		return
	}
	for currency, digests := range open {
		for batch := range slices.Chunk(digests, costBatch) {
			if err := s.learnBatch(ctx, currency, batch); err != nil {
				slog.Warn("Compute Manager did not say what compute spends cost", "error", err)
				return
			}
		}
	}
}

func (s *Service) learnBatch(ctx context.Context, currency string, digests []string) error {
	s.mu.Lock()
	asked := make(map[string]uint64, len(digests))
	for _, digest := range digests {
		asked[digest] = s.presses[digest]
	}
	s.mu.Unlock()

	ctx, cancel := context.WithTimeout(ctx, costTimeout)
	defer cancel()
	costs, err := s.costs.Costs(ctx, currency, digests)
	if err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	for _, cost := range costs {
		presses, ok := asked[cost.ReviewDigest]
		if !ok {
			continue
		}
		switch {
		case cost.State == Final && cost.Minor >= 0:
		case cost.State == Unused && s.presses[cost.ReviewDigest] == presses:
			// A press that arrived while we asked outdates this answer.
			young, err := s.proposedSince(ctx, cost.ReviewDigest, s.clock.Now().Add(-unusedAfter))
			if err != nil {
				return err
			}
			if young {
				continue
			}
			cost.Minor = 0
		default:
			continue
		}
		if err := s.keepCost(ctx, currency, cost); err != nil {
			return err
		}
	}
	return nil
}
