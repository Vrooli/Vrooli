package access

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

const (
	// secondLook is how long an address has to stay proven open before
	// anything is done about it.
	secondLook = time.Minute
	// sightingLasts ends a sighting that wasn't confirmed.
	sightingLasts = 15 * time.Minute
	// afterwards is how often, and how far apart, an address is looked at
	// after a step. Cloudflare takes a few seconds to apply a change.
	afterwardsLooks = 4
	afterwardsPause = 4 * time.Second
)

// Action is one kind of step.
type Action string

const (
	RemoveApplication Action = "remove_application"
	PutBackWildcard   Action = "put_back_wildcard"
	CloseAddress      Action = "close_address"
	ReopenAddress     Action = "reopen_address"
)

// Outcome is how far a step got.
type Outcome string

const (
	Planned Outcome = "planned"
	Waiting Outcome = "waiting"
	Done    Outcome = "done"
	Failed  Outcome = "failed"
)

// Step is one step of a round.
type Step struct {
	Host        string
	Action      Action
	Outcome     Outcome
	Detail      string
	Application *AppliedApplication
	SavedID     string
	AgainAt     time.Time
}

// Order says what a round may do.
type Order struct {
	// DryRun plans, and writes nothing down.
	DryRun bool
	// Host limits the round to one address.
	Host string
	// By names the verified caller who gave this order for Host; empty when
	// nobody did, or nobody knows who. On such an order the setup alone is
	// reason enough to remove an application for exactly this name that lets
	// everyone past without signing in, also where the route is switched off:
	// switching it on just to prove it would show the app to strangers.
	By string
	// ByPerson says that the caller is a person. Only a person may also have
	// a rule removed that lets in everyone who signs in, or some, or that
	// can't be judged.
	ByPerson bool
}

// ErrNotVerified says that an order needs to come from somebody known.
type ErrNotVerified struct{ Host string }

func (e ErrNotVerified) Error() string {
	return fmt.Sprintf("the rule for %s would be removed on its setup alone, and that needs a caller whose identity is verified", e.Host)
}

// ErrNeedsPerson says that only a person may give an order.
type ErrNeedsPerson struct{ Reason string }

func (e ErrNeedsPerson) Error() string { return e.Reason }

// Round is what one round did, and the look after it.
type Round struct {
	Steps  []Step
	Report Report
}

// repair is one round under way.
type repair struct {
	*service
	order Order
	now   time.Time
	seen  sight
	saved []Saved
	watch map[string]watched
	steps []Step
	// ordered holds the addresses that are due because somebody ordered it and
	// not because a second look proved it. Nothing but a removal follows there.
	ordered map[string]bool
}

func (s *service) Repair(ctx context.Context, order Order) (Round, error) {
	if err := s.begin(ctx); err != nil {
		return Round{}, err
	}
	defer s.end()
	var only []string
	if order.Host != "" {
		order.Host = normalHost(order.Host)
		only = []string{order.Host}
	}
	r := &repair{service: s, order: order, now: s.deps.Clock.Now().UTC(), ordered: map[string]bool{}}
	if err := r.load(ctx, only); err != nil {
		return Round{}, err
	}
	before := r.seen.report
	if err := r.keepGoodWildcards(ctx); err != nil {
		return Round{}, err
	}
	ripe, err := r.dueFindings(ctx)
	if err != nil {
		return Round{}, err
	}
	err = r.apply(ctx, ripe, only, before)
	round := Round{Steps: r.steps, Report: before}
	if r.changedSomething() {
		after, lookErr := s.look(ctx, only)
		if lookErr != nil {
			return round, errors.Join(err, lookErr)
		}
		round.Report = after.report
	}
	if only == nil {
		s.remember(round.Report)
	}
	return round, err
}

// Refresh the evidence before considering a reopen. A failed step can
// still have changed the provider, so failures must be recorded too.
func (r *repair) apply(ctx context.Context, ripe []Finding, only []string, before Report) error {
	err := r.fix(ctx, ripe)
	if r.changedSomething() {
		// What was closed may come back as soon as its cause is gone.
		fresh, lookErr := r.look(ctx, only)
		if err = errors.Join(err, lookErr); lookErr == nil {
			r.seen = fresh
		}
	}
	err = errors.Join(err, r.reopen(ctx))
	if !r.order.DryRun {
		err = errors.Join(err, r.record(ctx, before))
	}
	return err
}

func (r *repair) load(ctx context.Context, only []string) error {
	var err error
	if r.seen, err = r.look(ctx, only); err != nil {
		return err
	}
	if r.order.Host != "" && len(r.seen.report.Findings) == 0 {
		return ErrUnknownAddress{Host: r.order.Host}
	}
	if r.saved, err = r.deps.Store.SavedApplications(ctx); err != nil {
		return err
	}
	if r.watch, err = r.deps.Store.watched(ctx); err != nil {
		return err
	}
	return nil
}

func (s *service) begin(ctx context.Context) error {
	select {
	case s.round <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *service) end() { <-s.round }

func (r *repair) acts() bool { return !r.order.DryRun }

func (r *repair) changedSomething() bool {
	return slices.ContainsFunc(r.steps, func(s Step) bool { return s.Outcome == Done || s.Outcome == Failed })
}

func (r *repair) add(s Step) {
	if r.ordered[s.Host] && (s.Outcome == Done || s.Outcome == Failed) {
		s.Detail += fmt.Sprintf(" Ordered by %s.", r.order.By)
	}
	r.steps = append(r.steps, s)
}

// ErrUnknownAddress says that no route and no rule on the tunnel has this name.
type ErrUnknownAddress struct{ Host string }

func (e ErrUnknownAddress) Error() string { return fmt.Sprintf("%s is not an address of ours", e.Host) }

// keepGoodWildcards saves each wildcard application that asks for the sign-in
// both by its policies and in front of a stranger. A person who changes it to
// something that still asks has changed the good state, and the newer copy
// counts.
func (r *repair) keepGoodWildcards(ctx context.Context) error {
	if r.order.DryRun || r.seen.accountErr != nil {
		return nil
	}
	proven := verifiedWildcards(r.seen.report)
	for _, app := range r.seen.account.Applications {
		if !proven[app.ID] || gripOf(app, r.seen.account.Groups).state != Asks {
			continue
		}
		saved, err := r.deps.Store.Save(ctx, SavedWildcard, app, wildcardOf(app), "The wildcard while it was in order.", r.now)
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(r.saved, func(s Saved) bool { return s.ID == saved.ID }) {
			r.saved = append([]Saved{saved}, r.saved...)
		}
	}
	return nil
}

func verifiedWildcards(report Report) map[string]bool {
	proven := map[string]bool{}
	for _, f := range report.Findings {
		if f.State == Asks && f.Address.Published && f.Setup.Application != nil && !f.Setup.Application.Own {
			proven[f.Setup.Application.ID] = true
		}
	}
	return proven
}

func wildcardOf(app Application) string {
	for _, address := range app.Addresses {
		if p := parsePattern(address); p.whole() && strings.Contains(p.host, "*") {
			return p.host
		}
	}
	return ""
}

// dueFindings excludes public and unmanaged addresses before considering
// either a direct order or the normal two-observation requirement.
func (r *repair) dueFindings(ctx context.Context) ([]Finding, error) {
	var due []Finding
	for _, f := range r.seen.report.Findings {
		if f.Declared != nil || !f.Address.InManifest {
			continue
		}
		act, err := r.due(ctx, f)
		if err != nil {
			return nil, err
		}
		if act {
			due = append(due, f)
		}
	}
	return due, nil
}

func (r *repair) due(ctx context.Context, f Finding) (bool, error) {
	host := f.Address.Host
	if r.order.Host == host && f.Setup.State != Asks {
		ordered, err := r.dueByOrder(f)
		if err != nil {
			return false, err
		}
		if ordered {
			r.ordered[host] = true
			return true, nil
		}
	}
	if !f.provenAndOurs() {
		return false, r.clearSighting(ctx, f)
	}
	// A closed address still serving requests needs immediate attention.
	if r.order.DryRun || f.Closed != nil {
		return true, nil
	}
	return r.confirmSighting(ctx, f)
}

func (r *repair) clearSighting(ctx context.Context, f Finding) error {
	host := f.Address.Host
	w := r.watch[host]
	// An inconclusive check cannot disprove a previous sighting.
	if w.openSince.IsZero() || f.State == NotKnown || f.Outside != nil && f.Outside.State == NotKnown {
		return nil
	}
	w.openSince, w.openLast = time.Time{}, time.Time{}
	return r.setWatched(ctx, host, w)
}

func (r *repair) confirmSighting(ctx context.Context, f Finding) (bool, error) {
	host := f.Address.Host
	w := r.watch[host]
	if w.openSince.IsZero() || r.now.Sub(w.openLast) > sightingLasts {
		w.openSince = r.now
	}
	w.openLast = r.now
	if err := r.setWatched(ctx, host, w); err != nil {
		return false, err
	}
	again := w.openSince.Add(secondLook)
	if !r.now.Before(again) {
		return true, nil
	}
	r.add(Step{Host: host, Action: r.firstStepFor(f), Outcome: Waiting, AgainAt: again, Detail: "Seen open to everyone once. Nothing is done before a second look says the same."})
	return false, nil
}

func (r *repair) setWatched(ctx context.Context, host string, w watched) error {
	r.watch[host] = w
	if r.order.DryRun {
		return nil
	}
	return r.deps.Store.setWatched(ctx, host, w)
}

// dueByOrder says whether this order is reason enough to act on the setup
// alone, and why not where somebody could change that.
func (r *repair) dueByOrder(f Finding) (bool, error) {
	host := f.Address.Host
	if _, ok := r.removalFor(host, r.order.ByPerson); ok {
		if r.order.By == "" && !r.order.DryRun {
			if f.Proven {
				return false, nil // the second look decides
			}
			return false, ErrNotVerified{Host: host}
		}
		return true, nil
	}
	if _, ok := r.removalFor(host, true); ok && !f.Proven {
		return false, ErrNeedsPerson{fmt.Sprintf("Only a person may have this rule removed, because it doesn't simply let everyone past without signing in. %s", f.Setup.Detail)}
	}
	return false, nil
}

// provenAndOurs says that a stranger got in at a path whose cause may be
// closed.
func (f Finding) provenAndOurs() bool {
	return f.Proven && slices.ContainsFunc(f.Outside.Checks, func(c Check) bool {
		return c.State == Open && f.Setup.mayBeClosed(c.Path)
	})
}
