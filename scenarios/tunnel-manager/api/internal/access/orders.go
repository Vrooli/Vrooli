package access

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// ErrNotSaved says that there is no saved application with this ID.
type ErrNotSaved struct{ ID string }

func (e ErrNotSaved) Error() string {
	return fmt.Sprintf("there is no saved application with the ID %q", e.ID)
}

// ErrRefused says why an order isn't carried out.
type ErrRefused struct{ Reason string }

func (e ErrRefused) Error() string { return e.Reason }

func (s *service) Restore(ctx context.Context, savedID string) (Saved, *Finding, error) {
	if err := s.begin(ctx); err != nil {
		return Saved{}, nil, err
	}
	defer s.end()
	all, err := s.deps.Store.SavedApplications(ctx)
	if err != nil {
		return Saved{}, nil, err
	}
	i := slices.IndexFunc(all, func(v Saved) bool { return v.ID == savedID })
	if i < 0 {
		return Saved{}, nil, ErrNotSaved{ID: savedID}
	}
	saved := all[i]
	account, err := s.deps.Setup.Account(ctx)
	if err != nil {
		return Saved{}, nil, ErrRefused{fmt.Sprintf("The Access setup can't be read, so it isn't known what this would open: %v.", err)}
	}
	addresses, err := s.deps.Addresses.Addresses(ctx)
	if err != nil {
		return Saved{}, nil, err
	}
	declared, err := s.deps.Store.Declarations(ctx)
	if err != nil {
		return Saved{}, nil, err
	}
	instead, err := restoreTarget(saved, account, addresses, declared)
	if err != nil {
		return Saved{}, nil, err
	}
	if _, err := s.deps.Setup.PutBack(ctx, saved.Application, instead); err != nil {
		return Saved{}, nil, fmt.Errorf("put the saved application back: %w", err)
	}
	saved.RestoredAt = s.deps.Clock.Now().UTC()
	host := parsePattern(saved.Address).host
	err = errors.Join(
		s.deps.Store.MarkRestored(ctx, saved.ID, saved.RestoredAt),
		s.deps.Store.addEvent(ctx, Event{At: saved.RestoredAt, Host: host, Text: fmt.Sprintf("The saved application %q was put back.", saved.Application.Name)}))
	if err != nil {
		return saved, nil, err
	}
	seen, err := s.look(ctx, []string{host})
	return saved, seen.find(host), err
}

// Simulate the replacement across every affected address before writing.
func restoreTarget(saved Saved, account Account, addresses []Address, declared map[string]Declaration) (string, error) {
	instead := ""
	after := Account{Groups: account.Groups, Applications: []Application{saved.Application}}
	for _, app := range account.Applications {
		if replaces(saved, app) {
			instead = app.ID
			continue
		}
		after.Applications = append(after.Applications, app)
	}
	for _, a := range addresses {
		if _, public := declared[a.Host]; public || !standsBefore(saved.Application, a.Host) && !overrides(saved.Application, a.Host) {
			continue
		}
		if Judge(a.Host, after).State == Open {
			return "", ErrRefused{fmt.Sprintf("This application would open %s to everyone. Declare the address public first if that is meant.", a.Host)}
		}
	}
	return instead, nil
}

func (s *service) DeclarePublic(ctx context.Context, d Declaration) (*Declaration, error) {
	d.Host, d.Reason = normalHost(d.Host), strings.TrimSpace(d.Reason)
	if err := s.begin(ctx); err != nil {
		return nil, err
	}
	defer s.end()
	now := s.deps.Clock.Now().UTC()
	if d.Reason == "" {
		if err := s.deps.Store.dropDeclaration(ctx, d.Host); err != nil {
			return nil, err
		}
		return nil, s.deps.Store.addEvent(ctx, Event{At: now, Host: d.Host, Text: "It is no longer declared open to everyone."})
	}
	addresses, err := s.deps.Addresses.Addresses(ctx)
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(addresses, func(a Address) bool { return a.Host == d.Host && a.InManifest }) {
		return nil, ErrUnknownAddress{Host: d.Host}
	}
	d.DeclaredAt = now
	if err := s.deps.Store.setDeclaration(ctx, d); err != nil {
		return nil, err
	}
	return &d, s.deps.Store.addEvent(ctx, Event{At: now, Host: d.Host, Text: "A person declared it open to everyone: " + d.Reason})
}

// Closed returns the addresses that must stay off the tunnel, with the reason.
func (s *service) Closed(ctx context.Context) (map[string]string, error) {
	closures, err := s.deps.Store.Closures(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(closures))
	for host, c := range closures {
		out[host] = c.Reason
	}
	return out, nil
}

// newNameLooks and newNamePause give a new DNS record time to be found.
const (
	newNameLooks = 5
	newNamePause = afterwardsPause / 2
)

// Refuse says which of these addresses must not be on the tunnel, because it
// isn't proven that they ask for the sign-in. They need their DNS record, and
// not yet their place on the tunnel.
func (s *service) Refuse(ctx context.Context, hosts []string, allowPublic bool) (map[string]string, error) {
	refused := map[string]string{}
	left := hosts
	for try := 0; try < newNameLooks && len(left) > 0; try++ {
		if try > 0 {
			if err := s.deps.Pause(ctx, newNamePause); err != nil {
				return nil, err
			}
		}
		seen, err := s.lookAt(ctx, published{s.deps.Addresses}, left)
		if err != nil {
			return nil, err
		}
		left = seen.refusals(left, refused, allowPublic)
	}
	return refused, nil
}

func (seen sight) refusals(left []string, refused map[string]string, allowPublic bool) []string {
	var again []string
	for _, host := range left {
		f := seen.find(host)
		switch {
		case f == nil:
			refused[host] = "It has no route."
		case f.Declared != nil && !allowPublic:
			refused[host] = "This address is declared public. Choose a private address."
		case f.Declared != nil:
			delete(refused, host)
		case f.State == Asks:
			delete(refused, host)
		default:
			refused[host] = f.Detail
			// Only what couldn't be checked may still turn out well.
			if f.State == NotKnown {
				again = append(again, host)
			}
		}
	}
	return again
}

// published lists addresses as if they were on the tunnel already.
type published struct{ of Addresses }

func (p published) Addresses(ctx context.Context) ([]Address, error) {
	list, err := p.of.Addresses(ctx)
	for i := range list {
		list[i].Published, list[i].OnTunnel = true, true
	}
	return list, err
}
