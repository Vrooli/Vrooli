package setup

import (
	"context"
	"errors"
	"slices"
	"time"

	setupv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/setup"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// CopyPlan is one plan of the app that makes copies.
type CopyPlan struct {
	ID string
	On bool
	// Places are the names of where its copies go.
	Places []string
}

// Practice is one try at putting a copy back somewhere safe.
type Practice struct {
	Running, Worked bool
	At              time.Time
}

// CopyHealth is how the copies themselves are.
type CopyHealth struct {
	LastAt time.Time
	// Late counts what should have been copied by now and was not.
	Late int
	// Failed is true when the last run reported for any target failed in
	// whole or in part, even if its previous good copy is still recent.
	Failed bool
}

// Copies is the app that makes copies and practises putting them back.
type Copies interface {
	Plans(ctx context.Context) ([]CopyPlan, error)
	Health(ctx context.Context) (CopyHealth, error)
	Practices(ctx context.Context) ([]Practice, error)
	// Practise puts a copy back in a safe place and compares it. It never touches
	// what is in use. key makes asking twice the same as asking once.
	Practise(ctx context.Context, plan, key string) error
}

// Errors for a practice that cannot start. Their text is for a person.
var (
	ErrNoCopies       = errors.New("no copy is made yet, so there is nothing to practise with")
	ErrCopiesSilent   = errors.New("the app that keeps your copies does not answer")
	ErrPractisingNow  = errors.New("a practice is running already")
	ErrPracticeDenied = errors.New("the practice could not start. Look at your copies first")
)

func placesOf(plans []CopyPlan) []string {
	var places []string
	for _, plan := range plans {
		if plan.On {
			places = append(places, plan.Places...)
		}
	}
	slices.Sort(places)
	return slices.Compact(places)
}

// Recovery reports the latest copy activity and the most recent successful
// practice separately. One practice checks one target. A later failed run or
// practice is still a problem even when an earlier practice worked.
func (s *Service) Recovery(ctx context.Context) (*setupv1.GetRecoveryResponse, error) {
	answer := &setupv1.GetRecoveryResponse{Computer: s.Library.ThisComputer()}
	ctx, cancel := context.WithTimeout(ctx, 2*readTimeout)
	defer cancel()
	silent := func() (*setupv1.GetRecoveryResponse, error) {
		answer.Trouble = "The app that keeps your copies does not answer, so we cannot say whether there is one."
		return answer, nil
	}
	if s.Copies == nil {
		return silent()
	}
	plans, err := s.Copies.Plans(ctx)
	if err != nil {
		return silent()
	}
	health, err := s.Copies.Health(ctx)
	if err != nil {
		return silent()
	}
	practices, err := s.Copies.Practices(ctx)
	if err != nil {
		return silent()
	}
	words := WordsFor("copy")
	answer.Available, answer.Destination, answer.ManageHref = true, joined(placesOf(plans)), s.Page(ctx, words.Owner, words.Path)
	if !health.LastAt.IsZero() {
		answer.LastCopyAt = timestamppb.New(health.LastAt)
	}
	slices.SortStableFunc(practices, func(a, b Practice) int { return b.At.Compare(a.At) })
	failedLast, finished := false, false
	for _, practice := range practices {
		switch {
		case practice.Running:
			answer.PracticeRunning = true
		case practice.Worked && answer.PracticedAt == nil:
			answer.PracticedAt = timestamppb.New(practice.At)
			finished = true
		case !practice.Worked && !finished:
			failedLast, finished = true, true
		}
	}
	switch {
	case answer.Destination == "":
		answer.Trouble = "No automatic backup is scheduled to a known destination."
	case health.LastAt.IsZero():
		answer.Trouble = "No copy was finished yet."
	case failedLast:
		answer.Trouble = "The last practice did not work."
	case health.Failed:
		answer.Trouble = "A recent backup run failed for some or all of its items. Check the copies before relying on them."
	case health.Late > 0:
		answer.Trouble = "Not everything was copied in time."
	}
	return answer, nil
}

// StartPractice practises putting a copy back. The work goes on after the answer;
// Recovery shows it.
func (s *Service) StartPractice(ctx context.Context) error {
	if s.Copies == nil {
		return ErrCopiesSilent
	}
	plans, err := s.Copies.Plans(ctx)
	if err != nil {
		return ErrCopiesSilent
	}
	practices, err := s.Copies.Practices(ctx)
	if err != nil {
		return ErrCopiesSilent
	}
	if slices.ContainsFunc(practices, func(practice Practice) bool { return practice.Running }) {
		return ErrPractisingNow
	}
	at := slices.IndexFunc(plans, func(plan CopyPlan) bool { return plan.On && len(plan.Places) > 0 })
	if at < 0 {
		return ErrNoCopies
	}
	failed := make(chan error, 1)
	go func() {
		work, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Hour)
		defer cancel()
		failed <- s.Copies.Practise(work, plans[at].ID, "practice-"+s.Now().UTC().Format("20060102T1504"))
	}()
	// A refusal comes at once. Everything after that is the practice itself.
	select {
	case err := <-failed:
		if err != nil {
			return errors.Join(ErrPracticeDenied, err)
		}
		return nil
	case <-time.After(s.settle):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
