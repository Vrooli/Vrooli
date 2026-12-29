package access

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
)

type repairPlan struct {
	toClose, touched  []Finding
	wildcards         map[string]*Saved
	removals          map[string]Application
	needsWildcard     map[string]bool // keyed by host
	dependsOnWildcard map[string]bool // removals that depend on wildcard restoration
}

// Deduplicate shared applications before issuing provider writes.
func (r *repair) planRepairs(ripe []Finding) repairPlan {
	plan := repairPlan{
		wildcards:         map[string]*Saved{},
		removals:          map[string]Application{},
		needsWildcard:     map[string]bool{},
		dependsOnWildcard: map[string]bool{},
	}
	for _, f := range ripe {
		m, ok := r.remedyFor(f.Address.Host)
		if !ok {
			if f.Proven {
				plan.toClose = append(plan.toClose, f)
			} else {
				r.add(Step{Host: f.Address.Host, Action: RemoveApplication, Outcome: Failed, Application: f.Setup.Application,
					Detail: "Nothing that may be removed would make this address ask for the sign-in."})
			}
			continue
		}
		plan.touched = append(plan.touched, f)
		if m.wildcard != nil {
			plan.wildcards[m.wildcard.ID] = m.wildcard
			plan.needsWildcard[f.Address.Host] = true
		}
		for _, app := range m.remove {
			plan.removals[app.ID] = app
			plan.dependsOnWildcard[app.ID] = plan.dependsOnWildcard[app.ID] || m.wildcard != nil
		}
	}
	return plan
}

func (r *repair) repairApplications(ctx context.Context, plan repairPlan) (map[string]string, string) {
	why := map[string]string{}
	wildcardFailed := ""
	// The wildcard comes first: until it stands again, removing anything else
	// opens more than it closes.
	for _, saved := range sorted(plan.wildcards) {
		if err := r.putBack(ctx, *saved); err != nil {
			wildcardFailed = err.Error()
		}
	}
	for _, app := range sorted(plan.removals) {
		if plan.dependsOnWildcard[app.ID] && wildcardFailed != "" {
			continue
		}
		if host, err := r.remove(ctx, app); err != nil {
			why[host] = err.Error()
		}
	}
	return why, wildcardFailed
}

func (r *repair) fix(ctx context.Context, ripe []Finding) error {
	plan := r.planRepairs(ripe)
	why, wildcardFailed := r.repairApplications(ctx, plan)
	if !r.acts() {
		for _, f := range plan.toClose {
			r.add(Step{Host: f.Address.Host, Action: CloseAddress, Outcome: Planned, Application: f.Setup.Application, Detail: f.Detail})
		}
		return nil
	}
	stillOpen, err := r.lookAfterwards(ctx, plan.touched)
	if err != nil {
		return err
	}
	for _, f := range append(plan.toClose, stillOpen...) {
		reason := f.Detail
		if r.ordered[f.Address.Host] {
			continue // nobody looked twice, so the watcher goes on from here
		}
		because := why[f.Address.Host]
		if plan.needsWildcard[f.Address.Host] && wildcardFailed != "" {
			because = wildcardFailed
		}
		if because != "" {
			reason += " It couldn't be repaired: " + because + "."
		}
		err = errors.Join(err, r.close(ctx, f, reason))
	}
	return err
}

func (r *repair) putBack(ctx context.Context, saved Saved) error {
	step := Step{Action: PutBackWildcard, Outcome: Planned, SavedID: saved.ID,
		Application: &AppliedApplication{ID: saved.Application.ID, Name: saved.Application.Name, Address: saved.Address, Policies: inWords(saved.Application, r.seen.account.Groups)},
		Detail:      "The wildcard application is gone or weaker than it was. The saved copy goes back as it was."}
	defer func() { r.add(step) }()
	if !r.acts() {
		return nil
	}
	instead := ""
	for _, app := range r.seen.account.Applications {
		if replaces(saved, app) {
			instead = app.ID
		}
	}
	now, err := r.deps.Setup.PutBack(ctx, saved.Application, instead)
	if err != nil {
		step.Outcome, step.Detail = Failed, fmt.Sprintf("The saved wildcard application couldn't be put back: %v.", err)
		return err
	}
	step.Outcome, step.Detail = Done, "The saved wildcard application was put back as it was."
	if instead == "" {
		step.Detail += " It has a new audience tag, which the apps pick up within five minutes; until then they may refuse a sign-in."
	}
	step.Application.ID = now.ID
	return r.deps.Store.MarkRestored(ctx, saved.ID, r.now)
}

// remove saves an application and removes it. It returns the address it was
// for.
func (r *repair) remove(ctx context.Context, app Application) (string, error) {
	pattern := parsePattern(app.Addresses[0])
	applied := match{app: app, pattern: pattern}.applied(r.seen.account.Groups)
	does := gripOf(app, r.seen.account.Groups).words
	if len(app.Overrides) > 0 {
		does += " and makes a path public"
	}
	step := Step{Host: pattern.host, Action: RemoveApplication, Outcome: Planned, Application: &applied,
		Detail: fmt.Sprintf("The application %q overrides the wildcard and %s. It is saved and removed, so the wildcard counts again.", app.Name, does)}
	defer func() { r.add(step) }()
	if !r.acts() {
		return pattern.host, nil
	}
	fail := func(format string, args ...any) (string, error) {
		err := fmt.Errorf(format, args...)
		step.Outcome, step.Detail = Failed, fmt.Sprintf("The application %q is still there: %v.", app.Name, err)
		return pattern.host, err
	}
	// What is removed is what is saved: read it once more, and leave it alone
	// if somebody changed it in the meantime.
	now, err := r.deps.Setup.Application(ctx, app.ID)
	switch {
	case errors.Is(err, errNotThere):
		step.Outcome, step.Detail = Done, fmt.Sprintf("The application %q was gone already.", app.Name)
		return pattern.host, nil
	case err != nil:
		return fail("it can't be read to be saved: %w", err)
	case !sameRules(now, app):
		return fail("somebody changed it just now")
	}
	saved, err := r.deps.Store.Save(ctx, SavedRemoved, now, applied.Address, fmt.Sprintf("It stood before %s and %s.", applied.Address, does), r.now)
	if err != nil {
		return fail("it can't be saved: %w", err)
	}
	step.SavedID = saved.ID
	if err := r.deps.Setup.Remove(ctx, app.ID); err != nil {
		return fail("%w", err)
	}
	step.Outcome = Done
	step.Detail = fmt.Sprintf("The application %q was saved and removed, so the wildcard counts again. It %s.", app.Name, does)
	return pattern.host, nil
}

// lookAfterwards looks at the addresses a step was taken for until they ask,
// and returns those that are still proven open at the end.
func (r *repair) lookAfterwards(ctx context.Context, touched []Finding) ([]Finding, error) {
	left := touched
	for try := 0; len(left) > 0; try++ {
		if try > 0 {
			if err := r.deps.Pause(ctx, afterwardsPause); err != nil {
				return nil, err
			}
		}
		hosts := make([]string, 0, len(left))
		for _, f := range left {
			hosts = append(hosts, f.Address.Host)
		}
		seen, err := r.look(ctx, hosts)
		if err != nil {
			return nil, err
		}
		left = nil
		for _, f := range seen.report.Findings {
			if f.State == Asks {
				w := r.watch[f.Address.Host]
				w.openSince, w.openLast = time.Time{}, time.Time{}
				if err := r.setWatched(ctx, f.Address.Host, w); err != nil {
					return nil, err
				}
				continue
			}
			left = append(left, f)
		}
		if try+1 >= afterwardsLooks {
			break
		}
	}
	// Without a proof nothing is closed. The sighting stays, so the next round
	// goes on from here.
	return slices.DeleteFunc(left, func(f Finding) bool { return !f.provenAndOurs() }), nil
}
