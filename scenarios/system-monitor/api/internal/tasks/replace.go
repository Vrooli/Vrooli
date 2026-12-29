package tasks

import (
	"context"
	"errors"
	"strings"

	"github.com/vrooli/vrooli/packages/capacity/schedule"
	capacityv1 "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/capacity"
)

// A running task stays where it is while its computer answers. When that
// computer is silent, a person may have it start over somewhere else. The run
// they leave behind is marked superseded: it is never the task's current run
// again, it counts for nothing, and its computer is asked to end it as soon as
// it answers.

// stillRunning refuses a move that could run a task twice.
func stillRunning() error {
	return cannot("it is running. Stop it first, then start it on another computer")
}

// mayReplace says whether this press may start a running task over elsewhere.
// It asks the computer itself, now: what was seen a while ago is not enough.
func (u *updating) mayReplace(ctx context.Context) error {
	p := u.run.Place
	switch {
	case p.Local:
		return stillRunning()
	case u.who.agent():
		return denied("this is running and its computer is not answering. Only a person can start it over elsewhere, so an agent cannot")
	}
	ask, stop := context.WithTimeout(ctx, rulesPatience)
	defer stop()
	_, err := u.read(ask, p, []string{u.run.ID})
	var refused *Refusal
	if err == nil || errors.As(err, &refused) {
		return stillRunning()
	}
	// Asked after the call failed, so this is what Bridge says now.
	node, err := u.node(ctx, p)
	switch {
	case errors.Is(err, errGone):
		return stillRunning()
	case err != nil:
		return away("Vrooli Bridge is not answering, so it cannot be told whether %s is", u.name())
	case node.Online && u.now().Sub(u.run.ObservedAt) < inFlight:
		return away("%s has only just stopped answering. Try again in a minute", sentence(u.name()))
	}
	return nil
}

// endReplaced asks the computer of a replaced run to end it. The caller holds
// the task's lock.
func (s *Service) endReplaced(ctx context.Context, t *task, r *run) error {
	job, err := s.control(ctx, r.Place, &capacityv1.ControlJobRequest{Id: r.ID, Action: "cancel"})
	var refused *Refusal
	switch {
	case err == nil:
		return s.db.save(ctx, s.now(), s.observe(t, r, job))
	case errors.As(err, &refused):
		s.fresh(ctx, t, r) // It no longer knows it, or it just ended.
		return nil
	}
	return errAway
}

// replacedNote says what became of the run that the current one replaced.
// runs are newest first and current is the task's current run.
func (s *Service) replacedNote(ctx context.Context, current *run, runs []*run, wantsFiles bool) string {
	for _, r := range runs {
		if r == current || r.Seq > current.Seq || r.withdrawn() {
			continue
		}
		if r.Wanted != superseded {
			return ""
		}
		name := "the other computer"
		if node, err := s.node(ctx, r.Place); err == nil && node.Name != "" {
			name = node.Name
		}
		switch {
		case r.Phase != settled:
			return "It started over. The old run on " + name + " is ended when " + name + " answers"
		case schedule.State(r.Job.GetState()) != schedule.StateCompleted:
			return ""
		}
		parts := []string{"The old run had finished on " + name + " meanwhile. It is not counted"}
		if wantsFiles {
			parts = append(parts, "Its files are kept")
		}
		return strings.Join(parts, ". ")
	}
	return ""
}
