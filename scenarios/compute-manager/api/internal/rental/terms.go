package rental

import (
	"time"

	"compute-manager/internal/limit"
	"compute-manager/internal/provider"

	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
)

// term is when a rental should end and the latest it may.
type term struct {
	about, latest time.Time
	kept          bool
}

// forTime ends after d. Where a provider charges whole hours, it ends just
// before the hour does, so the last minute never costs another hour.
func forTime(start time.Time, d time.Duration, price limit.Price) term {
	end := start.Add(d)
	if paid := start.Add(price.Units(d)); price.Unit > 4*endMargin && end.Add(endMargin).After(paid) {
		end = paid.Add(-endMargin)
	}
	return term{about: end, latest: end}
}

// forTasks turns expected time into an end: the start-up, the tasks with a
// quarter to spare, and time to bring the files home.
func forTasks(start time.Time, expected, atMost, setup time.Duration, price limit.Price) term {
	if atMost <= 0 {
		atMost = withSlack(expected)
	}
	latest := forTime(start, setup+atMost+finishReserve, price).latest
	about := start.Add(setup + expected)
	if about.After(latest) {
		about = latest
	}
	return term{about: about, latest: latest}
}

// startFor is when a computer has to start to be ready for its task. It never
// starts in the month before the task's, because the yes was for that month.
func startFor(task time.Time, setup time.Duration) time.Time {
	return latest(task.Add(-setup), limit.MonthOf(task).Start)
}

// tasksTerm is when a computer for tasks at this time starts and ends.
func tasksTerm(f *rentalv1.ForTasks, task, now time.Time, offer provider.Offer, price limit.Price) (start time.Time, t term, err error) {
	expected, atMost := f.GetExpected().AsDuration(), f.GetAtMost().AsDuration()
	if expected <= 0 || atMost < 0 || (atMost > 0 && atMost < expected) {
		return start, t, invalid("say how long the tasks should take")
	}
	start = latest(now, startFor(task, taskSetup(offer)))
	return start, forTasks(start, expected, atMost, taskSetup(offer), price), nil
}

func withSlack(d time.Duration) time.Duration { return d + d/4 }

func setupTime(o provider.Offer) time.Duration {
	if o.UsuallyReady > 0 {
		return o.UsuallyReady
	}
	return usualSetup
}

// taskSetup is how long until a new computer can run a task.
func taskSetup(o provider.Offer) time.Duration { return setupTime(o) + monitorSetup }

func (t term) on(r *Rental) {
	r.EndsAt, r.AboutEndAt, r.Kept = t.latest, t.about, t.kept
	if t.kept {
		r.EndsAt, r.AboutEndAt, r.AtMost = time.Time{}, time.Time{}, nil
		return
	}
	r.AtMost = r.commitment().Whole()
	r.AtMost.Micros += r.EarlierMicros
}
