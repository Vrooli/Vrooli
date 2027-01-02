package watch

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	watchv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/watch"
	"google.golang.org/protobuf/types/known/timestamppb"

	"compute-manager/internal/plain"
	"compute-manager/internal/provider/rentable"
	"compute-manager/internal/rental"
	"compute-manager/internal/watch/keeper"
)

// ErrCannotWatch means the chosen computer can't be the watcher. The text says
// why.
var ErrCannotWatch = plain.New("this computer can't keep watch")

// ErrNoProgram means this copy of the app came without a watcher to install.
var ErrNoProgram = plain.New("this copy of Vrooli can't set up a watcher there yet")

// wrongWorld says why a watcher won't take the list, when one side rehearses
// and the other doesn't.
func wrongWorld(report *watchv1.WatchReport) string {
	switch report.GetRefused() {
	case keeper.RehearsalOnly:
		return "It is set up for a rehearsal with pretend providers, so it ends no real rentals. Remove it, then choose it again"
	case keeper.NotRehearsing:
		if len(report.GetRehearsalProviderIds()) == 0 {
			return "This is a rehearsal, and that computer has no pretend providers. It refused the list, so no real provider was called"
		}
		return "This is a rehearsal, and that computer has pretend providers only for " + strings.Join(report.GetRehearsalProviderIds(), ", ") + ". It refused the list, so no real provider was called"
	}
	return ""
}

// ComputerID names a joined computer the way ComputersService does.
func ComputerID(node string) string { return "node:" + node }

const (
	waiting       = "not checked yet"
	noWatcherHere = "no_watcher_in_this_copy"
)

func keyOf(report *watchv1.WatchReport, providerID string) *watchv1.ProviderKey {
	for _, key := range report.GetKeys() {
		if key.GetProviderId() == providerID {
			return key
		}
	}
	return nil
}

// keys says, for each provider that matters, whether the watcher there can act.
func (s *Service) keys(h host, needed []rentable.Row) []*watchv1.ProviderKey {
	var out []*watchv1.ProviderKey
	for _, row := range needed {
		key := &watchv1.ProviderKey{ProviderId: row.ID, ProviderName: row.Name}
		if found := keyOf(h.Report, row.ID); row.EndsItself() {
			key.Scope, key.Ready = "provider_ends_it", true
		} else if found != nil {
			key.Scope, key.Ready, key.Reason = found.GetScope(), found.GetReady(), found.GetReason()
		} else {
			key.Reason = waiting
		}
		out = append(out, key)
	}
	return out
}

// state is the promise that can be made about one watcher now.
func (s *Service) state(h host, needed []rentable.Row) (watchv1.WatchState, string) {
	now := s.Now()
	if reason := wrongWorld(h.Report); reason != "" {
		return watchv1.WatchState_WATCH_STATE_QUIET, reason
	}
	if !h.Installed && h.Problem != "" {
		// Being set up would sound as if it only took patience.
		return watchv1.WatchState_WATCH_STATE_QUIET, h.Problem
	}
	if !h.Installed || h.Report.GetLastCheckAt() == nil && now.Sub(h.HeardAt) <= QuietAfter {
		return watchv1.WatchState_WATCH_STATE_INSTALLING, h.Problem
	}
	if silent := now.Sub(h.HeardAt); silent > QuietAfter {
		return watchv1.WatchState_WATCH_STATE_QUIET, cmp.Or(h.Problem, "It hasn't answered for "+minutes(silent))
	}
	if h.Ahead.Abs() > keeper.ClockTolerance {
		who := "Its clock"
		if h.Report.ClockAheadSeconds != nil && (time.Duration(h.Report.GetClockAheadSeconds())*time.Second).Abs() <= keeper.ClockTolerance {
			who = "The clock on this computer"
		}
		return watchv1.WatchState_WATCH_STATE_CLOCK_WRONG, fmt.Sprintf("%s is wrong. The two are %s apart", who, minutes(h.Ahead.Abs()))
	}
	if off := time.Duration(h.Report.GetClockAheadSeconds()) * time.Second; off.Abs() > keeper.ClockTolerance {
		return watchv1.WatchState_WATCH_STATE_CLOCK_WRONG, "Both clocks are " + minutes(off.Abs()) + " off the provider's"
	}
	// It can answer while its own checking is stuck.
	if h.Report.GetNow().AsTime().Sub(h.Report.GetLastCheckAt().AsTime()) > QuietAfter {
		return watchv1.WatchState_WATCH_STATE_QUIET, "It answers, but it has stopped checking"
	}
	for _, key := range s.keys(h, needed) {
		if !key.GetReady() && s.onItsWay(h, key.GetProviderId()) {
			return watchv1.WatchState_WATCH_STATE_INSTALLING, "The key for " + key.GetProviderName() + " is on its way"
		}
		if !key.GetReady() {
			return watchv1.WatchState_WATCH_STATE_KEY_REFUSED, key.GetProviderName() + ": " + cmp.Or(h.Problem, key.GetReason())
		}
	}
	return watchv1.WatchState_WATCH_STATE_WATCHING, h.Problem
}

func minutes(d time.Duration) string {
	if n := int(d.Round(time.Minute) / time.Minute); n != 1 {
		return fmt.Sprintf("%d minutes", n)
	}
	return "1 minute"
}

// Watcher is what the app shows.
func (s *Service) Watcher(ctx context.Context) (*watchv1.Watcher, error) {
	hosts, err := s.store.hosts(ctx)
	if err != nil {
		return nil, err
	}
	out := &watchv1.Watcher{State: watchv1.WatchState_WATCH_STATE_NONE}
	if len(hosts) == 0 {
		return out, nil
	}
	needed, err := s.needed(ctx)
	if err != nil {
		return nil, err
	}
	var after *watchv1.Watcher
	var old []*watchv1.Watcher
	for _, h := range hosts {
		one := &watchv1.Watcher{ComputerId: ComputerID(h.Node), ComputerName: h.Name, SentVersion: h.Sent, ConfirmedVersion: h.Confirmed, Keys: s.keys(h, needed)}
		one.State, one.Reason = s.state(h, needed)
		if !h.HeardAt.IsZero() {
			one.LastHeardAt = timestamppb.New(h.HeardAt)
		}
		switch h.Role {
		case chosen:
			out = one
		case next:
			after = one
		default:
			one.Reason = h.Problem
			old = append(old, one)
		}
	}
	out.Next, out.Leaving = after, old
	return out, nil
}

// Changed sends the list now. It is true when nothing can act on an older one.
func (s *Service) Changed(ctx context.Context) (bool, error) { return s.tell(ctx) }

// Watching implements rental.Watch. Chosen stays true while an old watcher may
// still act on a list, because it would end a rental at the time it knows.
func (s *Service) Watching(ctx context.Context) (rental.Watching, error) {
	var out rental.Watching
	hosts, err := s.store.hosts(ctx)
	if err != nil {
		return out, err
	}
	needed, err := s.needed(ctx)
	if err != nil {
		return out, err
	}
	for _, h := range hosts {
		out.Chosen = out.Chosen || h.Role == chosen || h.holds()
		if h.Role == chosen {
			state, _ := s.state(h, needed)
			out.Awake, out.ComputerID = state == watchv1.WatchState_WATCH_STATE_WATCHING, ComputerID(h.Node)
		}
	}
	return out, nil
}

// Candidates lists where the watcher could live, best first.
func (s *Service) Candidates(ctx context.Context) ([]*watchv1.Candidate, error) {
	computers, err := s.Reach.Computers(ctx)
	if err != nil {
		return nil, err
	}
	places, err := s.Places(ctx)
	if err != nil {
		return nil, err
	}
	needed, err := s.needed(ctx)
	if err != nil {
		return nil, err
	}
	var keys []*watchv1.ProviderKey
	for _, row := range needed {
		key := &watchv1.ProviderKey{ProviderId: row.ID, ProviderName: row.Name, Scope: "provider_ends_it", Ready: true}
		if row.WatchField != "" {
			key.Scope = ""
			if _, err := s.Key(ctx, row.WatchField); err != nil {
				key.Ready, key.Reason = false, "the watcher needs a key of its own"
				if !errors.Is(err, keeper.ErrNoKey) {
					key.Reason = "the key here couldn't be read"
				}
			}
		}
		keys = append(keys, key)
	}
	var out []*watchv1.Candidate
	for _, c := range computers {
		place := places[c.Node]
		one := &watchv1.Candidate{ComputerId: ComputerID(c.Node), Name: c.Name, Kind: "own_computer", Keys: keys}
		switch {
		case place.Website:
			one.Kind = "server_with_website"
		case place.Rented:
			one.Kind = "server"
		}
		switch {
		case c.This:
			one.Reason = "this_computer"
		case place.Ends:
			one.Reason = "ends"
		case place.RunsTasksForRent:
			one.Reason = "runs_tasks_for_rent"
		case !c.Answering:
			one.Reason = "not_answering"
		case c.Refusal != "":
			one.Reason = c.Refusal
		case !s.Programs.Has(c.OS, c.Arch):
			one.Reason = noWatcherHere
		}
		one.Usable = one.Reason == ""
		one.WillStartWithoutSignIn = one.Usable && c.WillStartWithoutSignIn
		out = append(out, one)
	}
	kinds := []string{"own_computer", "server", "server_with_website"}
	slices.SortFunc(out, func(a, b *watchv1.Candidate) int {
		if a.GetUsable() != b.GetUsable() {
			if a.GetUsable() {
				return -1
			}
			return 1
		}
		return cmp.Or(cmp.Compare(slices.Index(kinds, a.GetKind()), slices.Index(kinds, b.GetKind())), strings.Compare(a.GetName(), b.GetName()))
	})
	if len(out) > 0 && out[0].GetUsable() {
		out[0].Suggested = true
	}
	return out, nil
}

// Choose moves the watcher. The new one takes over only after it has confirmed
// the list and shown that its keys work. An empty id leaves nothing on watch.
func (s *Service) Choose(ctx context.Context, computerID string) (*watchv1.Watcher, error) {
	if computerID == "" {
		if err := s.forgetLost(ctx); err != nil {
			return nil, err
		}
		if err := s.store.choose(ctx, "", ""); err != nil {
			return nil, err
		}
	} else {
		candidates, err := s.Candidates(ctx)
		if err != nil {
			return nil, err
		}
		i := slices.IndexFunc(candidates, func(c *watchv1.Candidate) bool { return c.GetComputerId() == computerID })
		if i < 0 {
			return nil, fmt.Errorf("%w: it isn't joined", ErrCannotWatch)
		}
		if candidates[i].GetReason() == noWatcherHere {
			return nil, fmt.Errorf("%w: %w", ErrCannotWatch, ErrNoProgram)
		}
		if !candidates[i].GetUsable() {
			return nil, fmt.Errorf("%w: %s", ErrCannotWatch, candidates[i].GetReason())
		}
		for _, key := range candidates[i].GetKeys() {
			if !key.GetReady() {
				return nil, fmt.Errorf("%w: %s: %s", ErrCannotWatch, key.GetProviderName(), key.GetReason())
			}
		}
		node := strings.TrimPrefix(computerID, "node:")
		if err := s.store.choose(ctx, node, candidates[i].GetName()); err != nil {
			return nil, err
		}
		s.worked(node)
	}
	s.nudge()
	return s.Watcher(ctx)
}

// forgetLost drops old watchers on computers that are no longer joined. Only a
// person asking again does this, because such a watcher may still hold a key.
func (s *Service) forgetLost(ctx context.Context) error {
	hosts, err := s.store.hosts(ctx)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(hosts, func(h host) bool { return h.Role == leaving }) {
		return nil
	}
	computers, err := s.Reach.Computers(ctx)
	if err != nil {
		return err
	}
	for _, h := range hosts {
		joined := slices.ContainsFunc(computers, func(c Computer) bool { return c.Node == h.Node })
		if h.Role == leaving && !joined {
			if err := s.store.forget(ctx, h.Node); err != nil {
				return err
			}
		}
	}
	return nil
}
