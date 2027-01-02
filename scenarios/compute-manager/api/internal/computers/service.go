package computers

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"compute-manager/internal/plain"

	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/computers"
)

var (
	ErrNotFound = errors.New("no such computer")
	// ErrNotOwned means only a computer a person owns can be forgotten.
	ErrNotOwned = errors.New("only a computer you own can be removed. A rented one is ended instead")
	ErrThisOne  = errors.New("Compute Manager runs on this computer")
	ErrInvalid  = errors.New("a name has at most 80 characters")
	// ErrUnknownSetup names the two things that can be installed.
	ErrUnknownSetup = errors.New("what can be set up is tasks or system_monitor")
)

// Busy says what stands in the way of removing a computer.
type Busy struct{ Tasks []string }

func (b Busy) Error() string {
	if len(b.Tasks) == 0 {
		return "its tasks could not be read, so it stays for now"
	}
	return "it still has tasks: " + strings.Join(b.Tasks, ", ")
}

const (
	// A gap longer than this in watching a computer ends its idle evidence.
	idleGap = 30 * time.Minute
	// Above this processor load a computer counts as used.
	busyCPU = 10.0
)

// Get returns one computer and the last hour of its readings.
func (s *Service) Get(ctx context.Context, viewer Viewer, id string) (*computersv1.Computer, []*computersv1.Reading, []Problem, error) {
	view, err := s.List(ctx, viewer)
	if err != nil {
		return nil, nil, nil, err
	}
	c := view.Find(id)
	if c == nil {
		return nil, nil, view.Problems, ErrNotFound
	}
	var history []*computersv1.Reading
	if s.Readings != nil && c.NodeId != "" {
		nodes, err := s.Readings.Readings(ctx, []string{c.NodeId}, false, viewer.Looking)
		if err != nil {
			view.Problems = append(view.Problems, Problem{Source: sourceBridge, Reason: plain.Of(err, unread)})
		}
		for _, r := range nodes[c.NodeId].History {
			history = append(history, r.Moment)
		}
	}
	return c, history, view.Problems, nil
}

// Change is what a person altered. A nil field is left alone.
type Change struct {
	Name                                       *string
	NeverSuggest, NeverRunTasks, AgentsAllowed *bool
	RemoveAfterTasks                           *bool
}

// Update stores a person's preferences for one computer.
func (s *Service) Update(ctx context.Context, viewer Viewer, id string, change Change) (*computersv1.Computer, error) {
	view, err := s.List(ctx, viewer)
	if err != nil {
		return nil, err
	}
	c := view.Find(id)
	if c == nil {
		return nil, ErrNotFound
	}
	preferences, err := s.store.preferences(ctx)
	if err != nil {
		return nil, err
	}
	p := preferences[c.Id]
	if change.Name != nil {
		name := strings.TrimSpace(*change.Name)
		if utf8.RuneCountInString(name) > 80 {
			return nil, ErrInvalid
		}
		// A rental's name is part of its record, which outlives this list.
		if rented := c.GetRental().GetRentalId(); rented == "" {
			p.Name = name
		} else if name == "" {
			return nil, ErrInvalid
		} else if err := s.Names.Rename(ctx, rented, name); err != nil {
			return nil, err
		}
	}
	for _, set := range []struct {
		from *bool
		to   *bool
	}{{change.NeverSuggest, &p.NeverSuggest}, {change.NeverRunTasks, &p.NeverRunTasks}, {change.AgentsAllowed, &p.AgentsAllowed}} {
		if set.from != nil {
			*set.to = *set.from
		}
	}
	if change.RemoveAfterTasks != nil {
		if *change.RemoveAfterTasks {
			if err := removable(c); err != nil {
				return nil, err
			}
		}
		p.RemoveAfterTasks = *change.RemoveAfterTasks
	}
	if err := s.store.savePreference(ctx, c.Id, p); err != nil {
		return nil, err
	}
	updated, err := s.List(ctx, viewer)
	if err != nil {
		return nil, err
	}
	return updated.Find(c.Id), nil
}

func removable(c *computersv1.Computer) error {
	switch {
	case c.Tenure != computersv1.Tenure_TENURE_OWNED:
		return ErrNotOwned
	case c.ThisComputer:
		return ErrThisOne
	}
	return nil
}

// Remove forgets an owned computer after checking that nothing is on it.
func (s *Service) Remove(ctx context.Context, viewer Viewer, id string) error {
	view, err := s.List(ctx, viewer)
	if err != nil {
		return err
	}
	c := view.Find(id)
	if c == nil {
		return ErrNotFound
	}
	if err := removable(c); err != nil {
		return err
	}
	if !c.TasksKnown {
		return Busy{}
	}
	if waiting := unfinished(c.Tasks); len(waiting) > 0 {
		return Busy{Tasks: waiting}
	}
	return s.forget(ctx, c)
}

func (s *Service) forget(ctx context.Context, c *computersv1.Computer) error {
	if s.Forgetter == nil {
		return plain.New("Bridge cannot be reached")
	}
	if err := s.Forgetter.Forget(ctx, c.NodeId); err != nil {
		return &plain.Error{Says: "Bridge did not forget it", Cause: err}
	}
	// The next list must not show it from an answer read before.
	s.nodes.drop(func(nodes []Node) []Node {
		return slices.DeleteFunc(slices.Clone(nodes), func(n Node) bool { return n.ID == c.NodeId })
	})
	if err := s.store.forget(ctx, c.Id); err != nil {
		return err
	}
	if s.Record != nil {
		return s.Record(ctx, "removed", c.Id, c.Name)
	}
	return nil
}

// Run follows setups every few seconds, and once a minute keeps idle evidence
// and removes computers that were waiting for their last task, until the
// context ends.
func (s *Service) Run(ctx context.Context) {
	setups, minute := time.NewTicker(5*time.Second), time.NewTicker(time.Minute)
	defer setups.Stop()
	defer minute.Stop()
	check := func(what string, round func(context.Context) error) {
		if err := round(ctx); err != nil && ctx.Err() == nil {
			slog.Warn(what+" could not be checked", "error", err)
		}
	}
	check("computers", s.Tick)
	for {
		select {
		case <-ctx.Done():
			return
		case <-setups.C:
			check("setups", s.Advance)
		case <-minute.C:
			check("computers", s.Tick)
		}
	}
}

// Tick is one round of Run.
func (s *Service) Tick(ctx context.Context) error {
	view, err := s.List(ctx, Viewer{})
	if err != nil {
		return err
	}
	seen, err := s.store.idle(ctx)
	if err != nil {
		return err
	}
	preferences, err := s.store.preferences(ctx)
	if err != nil {
		return err
	}
	now := s.Now().UTC()
	var readings map[string]NodeReadings
	if s.Readings != nil {
		// Without the hour's readings the peaks wait for the next round.
		if readings, err = s.Readings.Readings(ctx, nil, false, false); err != nil {
			slog.Warn("the last hour's readings could not be read", "error", err)
		}
	}
	changed := map[string]idle{}
	for _, c := range view.Computers {
		if preferences[c.Id].RemoveAfterTasks && c.TasksKnown && len(running(c.Tasks)) == 0 {
			if err := s.forget(ctx, c); err != nil {
				return err
			}
			continue
		}
		if err := s.look(ctx, c, readings[c.NodeId].History, now); err != nil {
			return err
		}
		// Only a reading and a read task list are evidence either way.
		if c.Reading == nil || c.Reading.CpuPercent == nil || !c.TasksKnown {
			continue
		}
		v, ok := seen[c.Id]
		if !ok || inUse(c) || now.Sub(v.ObservedAt) > idleGap {
			v.Since = now
		}
		v.ObservedAt = now
		changed[c.Id] = v
	}
	if err := s.store.saveIdle(ctx, changed); err != nil {
		return err
	}
	_, err = s.store.db.ExecContext(ctx, `DELETE FROM computer_hours WHERE hour<?`, now.Add(-hoursKept).Format(hourForm))
	return err
}
