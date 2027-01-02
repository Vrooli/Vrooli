package readings

import (
	"context"
	"time"

	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/shared"
)

// Sampler reads this machine. The agent's reader satisfies it.
type Sampler interface {
	Run(context.Context)
	Latest() *sharedv1.BasicReading
	SetPace(time.Duration)
}

// CoverHost gives the control-plane host readings when no agent on it reports
// them, using the same reader an agent uses. hostIDs names the registry
// records that stand for this host.
func (s *Store) CoverHost(ctx context.Context, sampler Sampler, hostIDs func(context.Context) []string) {
	go sampler.Run(ctx)
	ticker := time.NewTicker(LookingPace / 2)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			for _, id := range hostIDs(ctx) {
				s.coverOnce(id, sampler)
			}
		}
	}
}

func (s *Store) coverOnce(nodeID string, sampler Sampler) {
	s.mu.Lock()
	reportedByAgent := !s.entry(nodeID).agentAt.IsZero() && s.now().Sub(s.entry(nodeID).agentAt) <= currentIntervals*IdlePace
	s.mu.Unlock()
	if reportedByAgent {
		return
	}
	sampler.SetPace(s.NextPace(nodeID))
	if reading := sampler.Latest(); reading != nil {
		s.record(nodeID, reading, s.now(), false)
	}
}
