// Package meter is the only compute-manager package allowed to coordinate
// business-suite credit reservations.
package meter

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"
)

var ErrInsufficientCredits = errors.New("insufficient credits")

type Reservation struct {
	ID        string
	ExpiresAt time.Time
}

type Credits interface {
	ReserveComputeMinutes(ctx context.Context, user, intentID string, quantity int64, window time.Duration) (Reservation, error)
	RefreshReservation(ctx context.Context, user string, previous Reservation, quantity int64, window time.Duration) (Reservation, error)
	ReleaseReservation(ctx context.Context, id string) error
	FinalizeReservation(ctx context.Context, id string, amount float64) error
}

type Service struct{ Credits Credits }

// Minutes rounds a reservation up to the next whole credit unit. Fractional
// requests must not evade the ceiling by truncating to zero.
func Minutes(amount float64) (int64, error) {
	if math.IsNaN(amount) || amount <= 0 || amount >= float64(math.MaxInt64) {
		return 0, errors.New("invalid compute minute quantity")
	}
	return int64(math.Ceil(amount)), nil
}

func (s Service) Reserve(ctx context.Context, user, intentID string, quantity int64, window time.Duration) (Reservation, error) {
	if s.Credits == nil {
		return Reservation{}, fmt.Errorf("meter credits service is unavailable")
	}
	r, err := s.Credits.ReserveComputeMinutes(ctx, user, intentID, quantity, window)
	if err != nil {
		if errors.Is(err, ErrInsufficientCredits) {
			return Reservation{}, fmt.Errorf("%w: upgrade required", err)
		}
		return Reservation{}, err
	}
	return r, nil
}

// Refresh keeps the same subscription hold. A refresh never grants more
// minutes or changes the instance's approved lifetime.
func (s Service) Refresh(ctx context.Context, user string, previous Reservation, quantity int64, window time.Duration) (Reservation, error) {
	if s.Credits == nil || previous.ID == "" || previous.ExpiresAt.IsZero() || user == "" || quantity <= 0 || window < 2*time.Second || window%time.Second != 0 || window > 24*time.Hour {
		return Reservation{}, errors.New("invalid compute reservation refresh")
	}
	next, err := s.Credits.RefreshReservation(ctx, user, previous, quantity, window)
	if err != nil {
		return Reservation{}, err
	}
	if next.ID != previous.ID || !next.ExpiresAt.Equal(previous.ExpiresAt.Add(window/2)) {
		return Reservation{}, errors.New("subscription service changed the compute reservation")
	}
	return next, nil
}

func (s Service) Release(ctx context.Context, id string) error {
	if s.Credits == nil {
		return fmt.Errorf("meter credits service is unavailable")
	}
	return s.Credits.ReleaseReservation(ctx, id)
}

func (s Service) Finalize(ctx context.Context, id string, amount float64) error {
	if s.Credits == nil {
		return fmt.Errorf("meter credits service is unavailable")
	}
	return s.Credits.FinalizeReservation(ctx, id, amount)
}
