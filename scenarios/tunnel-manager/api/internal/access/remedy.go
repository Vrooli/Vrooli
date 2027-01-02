package access

import (
	"slices"
)

// remedy is what makes one address ask for the sign-in again without closing
// it. Nil parts mean that this kind of step isn't needed.
type remedy struct {
	remove   []Application
	wildcard *Saved
}

// remedyFor finds the smallest set of steps after which the setup asks. It
// tries each on a copy of the account first, so nothing is removed that leaves
// the address as open as before.
func (r *repair) remedyFor(host string) (remedy, bool) {
	if r.seen.accountErr != nil {
		return remedy{}, false
	}
	if r.ordered[host] {
		remove, ok := r.removalFor(host, r.order.ByPerson)
		return remedy{remove: remove}, ok
	}
	remove, enough := r.removalFor(host, false)
	if enough && r.after(host, remedy{remove: remove}).State == Asks {
		return remedy{remove: remove}, true
	}
	for i := range r.saved {
		saved := &r.saved[i]
		if !r.canRestore(saved) {
			continue
		}
		for _, m := range []remedy{{wildcard: saved}, {wildcard: saved, remove: remove}} {
			if r.after(host, m).State == Asks {
				return m, true
			}
		}
	}
	return remedy{remove: remove}, enough
}

func (r *repair) canRestore(saved *Saved) bool {
	return saved.Kind == SavedWildcard && r.newestFor(saved) && r.lostOrWeaker(*saved)
}

// removalFor names the applications that keep the host from asking, as far as
// they may be removed: without a person, only those that let everyone past
// without signing in. It also says whether removing them helps. What is left
// may be a rule for some, or for everyone who signs in: that is a person's to
// judge.
func (r *repair) removalFor(host string, byPerson bool) ([]Application, bool) {
	if r.seen.accountErr != nil {
		return nil, false
	}
	var remove []Application
	for _, app := range r.seen.account.Applications {
		if r.blocksSignIn(app, host, byPerson) && r.removable(app) {
			remove = append(remove, app)
		}
	}
	if len(remove) == 0 {
		return nil, false
	}
	now, then := Judge(host, r.seen.account), r.after(host, remedy{remove: remove})
	switch {
	case then.State == Asks:
		return remove, true
	case then.State == NotKnown || then.unasked():
		return remove, false
	}
	return remove, now.unasked() || worse(now.State, then.State)
}

func (r *repair) blocksSignIn(app Application, host string, byPerson bool) bool {
	g := gripOf(app, r.seen.account.Groups)
	wrong := g.state == Open && g.unasked || byPerson && g.state != Asks
	return wrong && standsBefore(app, host) || overrides(app, host)
}

// after judges the host as if the steps had been taken.
func (r *repair) after(host string, m remedy) SetupSignal {
	account := Account{Groups: r.seen.account.Groups}
	for _, app := range r.seen.account.Applications {
		gone := slices.ContainsFunc(m.remove, func(a Application) bool { return a.ID == app.ID })
		if m.wildcard != nil && replaces(*m.wildcard, app) {
			gone = true
		}
		if !gone {
			account.Applications = append(account.Applications, app)
		}
	}
	if m.wildcard != nil {
		account.Applications = append(account.Applications, m.wildcard.Application)
	}
	return Judge(host, account)
}

// standsBefore says whether an application stands in front of the host, or of
// a path there other than the public one.
func standsBefore(app Application, host string) bool {
	return !protectsNothing(app.Type) && slices.ContainsFunc(app.Addresses, func(address string) bool {
		p := parsePattern(address)
		return p.matches(host) && !isPublicPath(p.path)
	})
}

// overrides says whether an application makes a path of the host public, other
// than the one that is so on purpose.
func overrides(app Application, host string) bool {
	return !protectsNothing(app.Type) && slices.ContainsFunc(app.Overrides, func(o Override) bool {
		return parsePattern(o.Address).matches(host) && !isPublicPath(o.Path)
	})
}

// removable says whether every address of the application is one of our own
// names, spelled out. A wildcard stays as it is, and so does an application
// that also stands in front of somebody else's name, or of one that a person
// declared public.
func (r *repair) removable(app Application) bool {
	if !judgedByPolicies(app.Type) || !app.PoliciesRead || len(app.Addresses) == 0 {
		return false
	}
	for _, address := range app.Addresses {
		host := parsePattern(address).host
		if _, declared := r.seen.declarations[host]; declared || !r.seen.ours[host] {
			return false
		}
	}
	return true
}

func (r *repair) newestFor(saved *Saved) bool {
	for i := range r.saved {
		if s := &r.saved[i]; s.Kind == SavedWildcard && s.Address == saved.Address {
			return s.ID == saved.ID
		}
	}
	return false
}

// replaces says whether an application in the account is the one the copy was
// made of: by its ID, or by the wildcard it stands for.
func replaces(saved Saved, app Application) bool {
	return app.ID == saved.Application.ID || saved.Address != "" && wildcardOf(app) == saved.Address
}

// lostOrWeaker says whether the wildcard is gone or lets everyone in. One that
// lets in some, or that can't be read, is left to the person.
func (r *repair) lostOrWeaker(saved Saved) bool {
	if gripOf(saved.Application, r.seen.account.Groups).state != Asks {
		return false
	}
	for _, app := range r.seen.account.Applications {
		if replaces(saved, app) && !protectsNothing(app.Type) {
			return gripOf(app, r.seen.account.Groups).state == Open
		}
	}
	return true
}

func (r *repair) firstStepFor(f Finding) Action {
	switch m, ok := r.remedyFor(f.Address.Host); {
	case !ok:
		return CloseAddress
	case m.wildcard != nil:
		return PutBackWildcard
	default:
		return RemoveApplication
	}
}
