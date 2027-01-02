package access

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

const comesBack = "It comes back by itself once its Access setup asks for the sign-in and a stranger is led there."

// close takes an address off the tunnel. The record comes first, because the
// next sync would put the address back without it.
func (r *repair) close(ctx context.Context, f Finding, reason string) error {
	host := f.Address.Host
	step := Step{Host: host, Action: CloseAddress, Outcome: Failed, Application: f.Setup.Application}
	defer func() { r.add(step) }()
	closure := Closure{Host: host, Reason: reason, ComesBack: comesBack, ClosedAt: r.now}
	if f.Closed != nil {
		closure = *f.Closed
	}
	if err := r.deps.Store.setClosure(ctx, closure); err != nil {
		step.Detail = fmt.Sprintf("The address is still open: %v.", err)
		return err
	}
	if err := r.deps.Tunnel.Serve(ctx, host, false); err != nil {
		step.Detail = fmt.Sprintf("The address couldn't be taken off the tunnel and is still open: %v. The next round tries again.", err)
		return err
	}
	step.Outcome, step.Detail = Done, fmt.Sprintf("Taken off the tunnel. %s %s", reason, comesBack)
	w := r.watch[host]
	w.openSince, w.openLast = time.Time{}, time.Time{}
	return r.setWatched(ctx, host, w)
}

// reopen puts closed addresses back whose sign-in is proven again.
func (r *repair) reopen(ctx context.Context) error {
	closures, err := r.deps.Store.Closures(ctx)
	if err != nil {
		return err
	}
	for _, c := range sorted(closures) {
		if r.order.Host != "" && r.order.Host != c.Host {
			continue
		}
		f := r.seen.find(c.Host)
		if f == nil || !f.Address.InManifest {
			// Its route is gone, so there is nothing to come back.
			if !r.order.DryRun {
				err = errors.Join(err, r.deps.Store.dropClosure(ctx, c.Host))
			}
			continue
		}
		err = errors.Join(err, r.tryReopen(ctx, *f, c))
	}
	return err
}

func (r *repair) tryReopen(ctx context.Context, f Finding, c Closure) error {
	wanted := f.Setup.State == Asks || f.Declared != nil
	if f.Closed == nil || !f.Address.Enabled || !wanted || r.order.Host == "" && r.now.Before(c.NextTryAt) {
		return nil
	}
	if !r.acts() {
		r.add(Step{Host: c.Host, Action: ReopenAddress, Outcome: Planned, Detail: "Its Access setup asks for the sign-in again."})
		return nil
	}
	return r.open(ctx, f, c)
}

func (r *repair) open(ctx context.Context, f Finding, c Closure) error {
	step := Step{Host: c.Host, Action: ReopenAddress, Outcome: Failed}
	refused, unsure, err := r.publish(ctx, f, func(on bool) error { return r.deps.Tunnel.Serve(ctx, c.Host, on) })
	if err != nil || refused != "" {
		c.Tries++
		// Every try leaves the address without a proof for a moment, so they
		// get rarer.
		c.NextTryAt = r.now.Add(min(time.Duration(c.Tries)*5*time.Minute, time.Hour))
		if err != nil {
			refused = err.Error()
		}
		step.Detail = fmt.Sprintf("It stays closed: %s.", strings.TrimSuffix(refused, "."))
		r.add(step)
		return errors.Join(err, r.deps.Store.setClosure(ctx, c))
	}
	step.Outcome = Done
	step.Detail = fmt.Sprintf("Back on the tunnel, and a stranger is led to our sign-in. Between switching it on and seeing that lay %.1f seconds.", unsure.Seconds())
	if f.Declared != nil {
		step.Detail = "Back on the tunnel, because a person declared it open to everyone."
	}
	r.add(step)
	return r.deps.Store.dropClosure(ctx, c.Host)
}

// publish switches an address on once its sign-in is proven, and off again if
// it doesn't hold. Access stands before the tunnel, so a name that has its DNS
// record leads to the sign-in even while the tunnel doesn't serve it: that is
// looked at first, and the look after switching on only confirms it. It returns
// why the address wasn't published, and how long it was on without that
// confirmation.
func (s *service) publish(ctx context.Context, f Finding, serve func(on bool) error) (refused string, unsure time.Duration, err error) {
	if f.Declared != nil {
		return "", 0, serve(true)
	}
	if refused = s.signInMissing(ctx, f); refused != "" {
		return refused, 0, nil
	}
	start := s.deps.Clock.Now()
	if err := serve(true); err != nil {
		return "", 0, errors.Join(err, serve(false))
	}
	refused = s.signInMissing(ctx, f)
	unsure = s.deps.Clock.Now().Sub(start)
	if refused != "" {
		return refused, unsure, serve(false)
	}
	return "", unsure, nil
}

// signInMissing says why a stranger isn't led to our sign-in at every path that
// counts; empty when they are.
func (s *service) signInMissing(ctx context.Context, f Finding) string {
	team, err := s.deps.Setup.TeamOrigin(ctx)
	if err != nil {
		return fmt.Sprintf("our own sign-in isn't known: %v", err)
	}
	probe := Finding{Address: f.Address, Setup: f.Setup}
	probe.Address.PublicOpen = false
	s.visit(ctx, &probe, team)
	for _, c := range probe.Outside.Checks {
		if c.State != Asks {
			return c.Path + " " + c.Detail
		}
	}
	return ""
}
