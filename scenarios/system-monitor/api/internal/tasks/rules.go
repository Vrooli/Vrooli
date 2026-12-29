package tasks

import (
	"context"
	"errors"
	"slices"
	"time"

	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/computers"
	tasksv1 "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/tasks"
)

// What a person set for another computer is kept in Compute Manager alone. It is
// asked when a task is placed and when it is sent, and goes on counting while the
// task waits in that computer's queue. This computer has its own switch for
// agents, which its queue reads itself, and none for tasks as a whole.

const (
	// rulesPatience is how long one look at the settings may take.
	rulesPatience = 5 * time.Second
	// lately is how old an answer may be that decides about a task already made.
	// FollowRentals reads the same list more often than that.
	lately = 45 * time.Second
)

// AgentsOff is a computer's own queue refusing what an agent asks for.
const AgentsOff = `tasks from agents are turned off. A person can turn them on in System Monitor on that computer: Plan, choose it, "Rules, queue and run history", Policy, "Tasks from agents"`

var (
	neverRuns   = &Refusal{Detail: `it is set to run no tasks. A person can change that in Compute Manager, on that computer's page: "It can run tasks"`}
	agentsMayNo = &Refusal{Detail: `agents may not use it. A person can change that in Compute Manager, on that computer's page: "Agents can use it"`}
	// errUnsaid is for an agent: silence is not a yes. A person's task goes on.
	errUnsaid = errors.New("Compute Manager does not say whether agents may use it")
)

// allowed says whether a task may run at a place, by an answer of Compute
// Manager that is at most this old. A *Refusal is a no.
func (s *Service) allowed(ctx context.Context, who *tasksv1.Who, p Place, age time.Duration) error {
	if p.Local {
		return nil
	}
	list, err := s.listed(ctx, age)
	// Without an answer, what a person last said about tasks there still counts.
	c := computerAt(list, p)
	switch byAgent := who.GetKind() == agent; {
	case c.GetPreferences().GetNeverRunTasks():
		return neverRuns
	case !byAgent:
		return nil
	case err != nil || c == nil:
		return errUnsaid
	case !c.GetPreferences().GetAgentsAllowed():
		return agentsMayNo
	}
	return nil
}

func computerAt(list []*computersv1.Computer, p Place) *computersv1.Computer {
	i := slices.IndexFunc(list, func(c *computersv1.Computer) bool {
		return c.GetId() == p.ComputerID || p.NodeID != "" && c.GetNodeId() == p.NodeID
	})
	if i < 0 {
		return nil
	}
	return list[i]
}

// listed is Compute Manager's list, read again when it is older than age. With
// an error it is the last one known.
func (s *Service) listed(ctx context.Context, age time.Duration) ([]*computersv1.Computer, error) {
	if s.compute == nil {
		return nil, errAway
	}
	s.mu.Lock()
	list, old, mute := s.list, s.now().Sub(s.listedAt), s.now().Sub(s.unlistedAt)
	s.mu.Unlock()
	if old < age {
		return list, nil
	}
	if age > 0 && mute < silence {
		// Many tasks may be waiting. They do not each wait for an answer.
		return list, errAway
	}
	ask, stop := context.WithTimeout(ctx, rulesPatience)
	defer stop()
	fresh, err := s.nameComputers(ask)
	if err != nil {
		return list, err
	}
	return fresh, nil
}

// standDown takes a run out of its queue again, and has it wait here for a yes
// under a new id. The caller holds the task's lock.
func (s *Service) standDown(ctx context.Context, t *task, r *run, no error) error {
	switch err := s.pull(ctx, t, r); {
	case errors.Is(err, errBegan), errors.Is(err, errMaybe):
		return nil // What runs goes on. What may be there is looked at again.
	case err != nil:
		return err
	}
	next := s.newRun(t, r, r.Start, r.Round)
	next.Place, next.Refusal = r.Place, no.Error()
	return s.db.save(ctx, s.now(), saving{runs: []*run{r, next}})
}

// hears puts a no from the rules in words for whoever is placing a task.
func hears(p Place, err error) error {
	var no *Refusal
	switch {
	case errors.As(err, &no):
		return cannot("%s: %s", p.Name, no.Detail)
	case errors.Is(err, errUnsaid):
		return away("%s: %s, so nothing an agent asks for runs there now. Try again in a minute", p.Name, errUnsaid)
	}
	return err
}
