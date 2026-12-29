package access

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
)

// unknownLasts is how long an address may stay unchecked before the person is
// told.
const unknownLasts = time.Hour

// wholeAccount stands in place of a hostname for what concerns all of them.
const wholeAccount = "All addresses"

// noticeSummary groups one round of events by severity, so even a wildcard
// failure affecting many addresses produces a single notification.
type noticeSummary struct {
	lines                                        []string
	closed, failed, staysClosed, open, unchecked int
}

func (n *noticeSummary) add(host, detail string) {
	if host == "" {
		host = "The wildcard"
	}
	n.lines = append(n.lines, host+": "+detail)
}

func (n noticeSummary) notice(since time.Time) Notice {
	out := Notice{Body: strings.Join(n.lines, "\n\n"), Urgency: "normal", Since: since}
	switch {
	case n.closed > 0:
		subject := plural(n.closed, "address was", "addresses were")
		if !since.IsZero() {
			subject = plural(n.closed, "address is", "addresses are")
		}
		out.Title, out.Urgency = subject+" closed because anyone could get in", "critical"
	case n.failed > 0:
		out.Title, out.Urgency = "An open address could not be repaired", "critical"
	case n.open > 0:
		out.Title, out.Urgency = plural(n.open, "address lets", "addresses let")+" people in without the usual sign-in", "high"
	case n.staysClosed > 0:
		out.Title = plural(n.staysClosed, "closed address stays", "closed addresses stay") + " closed"
	case n.unchecked > 0:
		out.Title = "It can't be checked whether " + plural(n.unchecked, "address asks", "addresses ask") + " for the sign-in"
	default:
		out.Title = "The sign-in of your addresses was repaired"
	}
	return out
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

func (r *repair) record(ctx context.Context, seen Report) error {
	var summary noticeSummary
	acted := map[string]bool{}
	for _, step := range r.steps {
		if err := r.recordStep(ctx, step, acted, &summary); err != nil {
			return err
		}
	}
	if err := r.recordRemark(ctx, seen.Remark); err != nil {
		return err
	}
	for _, f := range seen.Findings {
		if acted[f.Address.Host] || f.Closed != nil {
			continue
		}
		if err := r.recordFinding(ctx, f, &summary); err != nil {
			return err
		}
	}
	if len(summary.lines) == 0 {
		return nil
	}
	return r.deps.Store.addNotice(ctx, summary.notice(time.Time{}), r.now)
}

// Record an attempted repair even when a repeated failure would duplicate
// the previous notification. Waiting is recorded only on the first sighting.
func (r *repair) recordStep(ctx context.Context, step Step, acted map[string]bool, n *noticeSummary) error {
	host := step.Host
	w := r.watch[host]
	if step.Outcome == Planned || step.Outcome == Waiting && !w.openSince.Equal(r.now) {
		return nil
	}
	if err := r.deps.Store.addEvent(ctx, Event{At: r.now, Host: host, Text: step.Detail, Step: &step}); err != nil {
		return err
	}
	if step.Outcome == Waiting {
		return nil
	}
	acted[host] = true
	key := ""
	if step.Outcome == Failed {
		key = "failed " + string(step.Action) + " " + step.Detail
		if key == w.told {
			return nil
		}
	}
	if key != w.told {
		w.told = key
		if err := r.setWatched(ctx, host, w); err != nil {
			return err
		}
	}
	n.addStep(step)
	return nil
}

func (n *noticeSummary) addStep(step Step) {
	switch {
	case step.Outcome == Failed && step.Action == ReopenAddress:
		n.staysClosed++
	case step.Outcome == Failed:
		n.failed++
	case step.Action == CloseAddress:
		n.closed++
	}
	n.add(step.Host, step.Detail)
}

// Account-level read failures belong in history, once per change.
func (r *repair) recordRemark(ctx context.Context, remark string) error {
	account := r.watch[wholeAccount]
	if account.told == remark {
		return nil
	}
	account.told = remark
	if err := r.setWatched(ctx, wholeAccount, account); err != nil {
		return err
	}
	if remark == "" {
		return nil
	}
	return r.deps.Store.addEvent(ctx, Event{At: r.now, Host: wholeAccount, Text: remark})
}

func (f Finding) needsNotice() bool {
	return f.Address.Published && f.Declared == nil && f.State != Asks
}

// Only report a continuous gap in evidence after its grace period. A
// confirmed sign-in or an unpublished address clears this clock.
func (w *watched) unknownNoticeDue(now time.Time) bool {
	if w.unknownSince.IsZero() {
		w.unknownSince = now
	}
	if now.Sub(w.unknownSince) < unknownLasts || w.told == string(NotKnown) {
		return false
	}
	w.told = string(NotKnown)
	return true
}

func (r *repair) recordFinding(ctx context.Context, f Finding, n *noticeSummary) error {
	host := f.Address.Host
	w := r.watch[host]
	before := w
	switch {
	case !f.needsNotice():
		w.told, w.unknownSince = "", time.Time{}
	case f.State == NotKnown:
		if w.unknownNoticeDue(r.now) {
			n.unchecked++
			n.add(host, f.Detail)
		}
	case slices.ContainsFunc(r.steps, func(step Step) bool { return step.Host == host && step.Outcome == Waiting }):
		return nil // A second look is pending.
	default:
		w.unknownSince = time.Time{}
		key := string(f.State) + " " + f.Setup.Detail
		if w.told != key {
			w.told = key
			n.open++
			n.add(host, f.Detail+" Nothing was done about it.")
			if err := r.deps.Store.addEvent(ctx, Event{At: r.now, Host: host, Text: f.Detail}); err != nil {
				return err
			}
		}
	}
	if w == before {
		return nil
	}
	return r.setWatched(ctx, host, w)
}

// catchUp puts together what a person has to know who heard nothing since then:
// what is wrong now, and what was done to their setup, each address once. What
// was wrong in the meantime and passed without a step is left out. It is nil
// when nothing is left to tell.
func (s *service) catchUp(ctx context.Context, since time.Time, now Report) (*Notice, error) {
	watch, err := s.deps.Store.watched(ctx)
	if err != nil {
		return nil, err
	}
	events, err := s.deps.Store.Events(ctx, keptEvents)
	if err != nil {
		return nil, err
	}
	var summary noticeSummary
	told := map[string]bool{}
	for _, f := range now.Findings {
		host := f.Address.Host
		if summary.currentIssue(f, watch[host]) {
			told[host] = true
		}
	}
	summary.completed(events, since, told)
	if len(summary.lines) == 0 {
		return nil, nil
	}
	notice := summary.notice(since)
	return &notice, nil
}

func (n *noticeSummary) currentIssue(f Finding, w watched) bool {
	host := f.Address.Host
	switch {
	case f.Closed != nil:
		n.closed++
		n.add(host, fmt.Sprintf("Closed. %s %s", f.Closed.Reason, f.Closed.ComesBack))
		return true
	case !f.needsNotice() || w.told == "":
		return false
	case f.State == NotKnown:
		n.unchecked++
	default:
		n.open++
	}
	n.add(host, f.Detail)
	return true
}

// Events are newest first. A current issue takes precedence over a repair
// that has since stopped working.
func (n *noticeSummary) completed(events []Event, since time.Time, told map[string]bool) {
	for _, e := range events {
		if e.At.Before(since) || e.Step == nil || e.Step.Outcome != Done || told[e.Host] {
			continue
		}
		told[e.Host] = true
		n.add(e.Host, e.Step.Detail)
	}
}
