package destinations

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"data-backup-manager/internal/engine"
	"data-backup-manager/internal/failures"
)

// Maintenance is what is known about cleaning up a repository. Without it every
// backup leaves another index file, and opening the repository reads them all.
type Maintenance struct {
	// DoneAt is when the last complete one ended; zero is never.
	DoneAt time.Time
	// LookedAt is when that was last found out.
	LookedAt time.Time
	// Held says why this app doesn't do it. It is empty when it does.
	Held string
}

const (
	// maintainEvery is below a day, so that a store gets its turn each night.
	maintainEvery = 20 * time.Hour
	// lookAgain is how often a repository is opened to see whether what held
	// its maintenance is gone.
	lookAgain = 24 * time.Hour
)

// Due reports whether it is time to maintain, or to look whether that is
// possible by now.
func (m Maintenance) Due(now time.Time) bool {
	if m.Held != "" {
		return now.Sub(m.LookedAt) >= lookAgain
	}
	return now.Sub(m.DoneAt) >= maintainEvery
}

func (s *service) LastMaintenance(ctx context.Context, id string) (Maintenance, error) {
	return s.repo.Maintenance(ctx, id)
}

// Maintain cleans a repository up, unless something holds it, and keeps what it
// found. The first maintenance of a repository deletes what has gathered since
// its beginning and can take hours, so a person starts that one.
func (s *service) Maintain(ctx context.Context, id string) (Maintenance, error) {
	ctx = engine.WithPatience(ctx, engine.ForALook)
	keep := func(m Maintenance) (Maintenance, error) {
		m.LookedAt = time.Now().UTC()
		return m, s.repo.SaveMaintenance(ctx, id, m)
	}
	measured, _, err := s.repo.Measurement(ctx, id)
	if err != nil {
		return Maintenance{}, err
	}
	var known engine.Maintenance
	if err := s.WithResolvedDestinationForRead(ctx, id, func(d Destination) error {
		var err error
		if err = s.connect(ctx, d.Name, d.RepositoryLocation); err == nil {
			known, err = s.eng.RepoMaintenance(ctx, d.Name)
		}
		return err
	}); err != nil {
		return Maintenance{}, err
	}
	now := Maintenance{DoneAt: known.LastFull}
	switch {
	case measured.Damage != "":
		now.Held = "part of the store can't be read, so nothing is deleted from it"
		return keep(now)
	case known.LastFull.IsZero():
		now.Held = "it was never cleaned up, and somebody has to start the first time"
		if known.Owner != "" {
			now.Held += "; the store lets only " + known.Owner + " do it"
		}
		return keep(now)
	case !now.Due(time.Now()):
		return keep(now) // Somebody did it by hand.
	}
	err = s.WithResolvedDestinationForWrite(ctx, id, func(d Destination) error { return s.eng.RepoMaintain(ctx, d.Name) })
	switch {
	case err == nil:
		return keep(Maintenance{DoneAt: time.Now().UTC()})
	case ctx.Err() != nil || failures.NothingLearned(failures.Classify(err).Code):
		return now, err
	case strings.Contains(err.Error(), "must be run by designated user"):
		now.Held = "the store lets only " + known.Owner + " do it"
	default:
		now.Held = "the last attempt failed: " + failures.BoundedDetail(err)
	}
	now, saveErr := keep(now)
	return now, errors.Join(fmt.Errorf("maintain repository: %w", err), saveErr)
}
