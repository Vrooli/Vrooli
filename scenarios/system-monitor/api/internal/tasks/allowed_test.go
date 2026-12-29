package tasks

import (
	"context"
	"errors"
	"testing"
	"time"

	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/computers"
	tasksv1 "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/tasks"
)

type saying struct {
	Compute
	computers []*computersv1.Computer
	err       error
}

func (c saying) Computers(context.Context, Caller) ([]*computersv1.Computer, error) {
	return c.computers, c.err
}

// No agent reaches another computer yet, so this is asked directly: only a
// clear yes lets one in, and a person is never asked for it.
func TestOnlyAClearYesLetsAnAgentUseAnotherComputer(t *testing.T) {
	mac := func(p *computersv1.Preferences) []*computersv1.Computer {
		return []*computersv1.Computer{{Id: "rental:1", NodeId: "mac", Preferences: p}}
	}
	for name, tc := range map[string]struct {
		said saying
		want error
	}{
		"allowed":             {saying{computers: mac(&computersv1.Preferences{AgentsAllowed: true})}, nil},
		"not allowed":         {saying{computers: mac(nil)}, agentsMayNo},
		"runs no tasks":       {saying{computers: mac(&computersv1.Preferences{AgentsAllowed: true, NeverRunTasks: true})}, neverRuns},
		"not on the list":     {saying{}, errUnsaid},
		"nobody can be asked": {saying{err: errors.New("no answer")}, errUnsaid},
	} {
		s := New(Options{Compute: tc.said, Now: func() time.Time { return time.Unix(1e9, 0) }})
		place := Place{ComputerID: "node:mac", NodeID: "mac"}
		if err := s.allowed(context.Background(), &tasksv1.Who{Kind: "agent"}, place, 0); err != tc.want {
			t.Errorf("%s: an agent is told %v, want %v", name, err, tc.want)
		}
		if err := s.allowed(context.Background(), &tasksv1.Who{Kind: "person"}, place, 0); err != nil && tc.want != neverRuns {
			t.Errorf("%s: a person is told %v", name, err)
		}
	}
}
