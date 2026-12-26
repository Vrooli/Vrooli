// Package costs says what the month has cost, what it will cost and where
// money goes that nobody uses. It counts price times running time until the
// provider's own figures are there, and then uses those.
package costs

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"time"

	"compute-manager/internal/provider"
	"compute-manager/internal/reconcile"

	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
)

//go:embed schema.sql
var schema string

func Schema() string { return schema }

// Accounts says which providers may be read.
type Accounts interface {
	Connected(ctx context.Context) (map[string]bool, error)
	Disconnected(ctx context.Context) (map[string]time.Time, error)
}

// Prices is what a provider sells. It is read at every look, so it must not ask
// the provider each time.
type Prices interface {
	Offers(ctx context.Context, providerID string) ([]provider.Offer, error)
}

// Rates is the exchange rate of a day.
type Rates interface {
	On(ctx context.Context, day time.Time, from, to string) (*big.Rat, error)
	Refresh(ctx context.Context) error
}

// Limit knows the person's currency and keeps each promise at its true cost.
type Limit interface {
	Currency(ctx context.Context) (string, error)
	SetActual(ctx context.Context, commitmentID string, amount *sharedv1.Money) error
}

// Usage reads how busy a computer was. A missing answer means nobody knows,
// and then nothing is called unused.
type Usage interface {
	// Hours tells for each hour with readings, by its start in UTC, whether the
	// computer was used.
	Hours(ctx context.Context, computerID string, from, to time.Time) (map[time.Time]bool, error)
	Habit(ctx context.Context, computerID string) (Habit, error)
}

// Habit is how a computer was used in the last 30 days.
type Habit struct {
	// Days with readings.
	Days int
	// IdleDays is how many whole days in a row, up to now, nobody used it. Nil
	// when that is not known.
	IdleDays *int
	// The highest seen. Zero means it was not read.
	Cores                                  float64
	MemoryBytes, GPUMemoryBytes, DiskBytes int64
}

// Preferences lists the computers a person wants no advice about.
type Preferences interface {
	NeverSuggest(ctx context.Context) (map[string]bool, error)
}

// Service answers for costs. DB, Providers, Rentals, Reconcile, Accounts,
// Prices, Rates and Limit are required.
type Service struct {
	DB        *sql.DB
	Providers *provider.Registry
	Rentals   reconcile.Rentals
	Reconcile *reconcile.Service
	Accounts  Accounts
	Prices    Prices
	Rates     Rates
	Limit     Limit
	// Without these, the page says less. It never says something untrue.
	Usage       Usage
	Preferences Preferences
	Now         func() time.Time
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

// Refresh reads the rates and every connected provider's own figures. One that
// does not answer never holds back the others.
func (s *Service) Refresh(ctx context.Context) error {
	failures := []error{s.Rates.Refresh(ctx)}
	connected, err := s.Accounts.Connected(ctx)
	if err != nil {
		return errors.Join(append(failures, err)...)
	}
	for id := range connected {
		p, err := s.Providers.Get(id)
		if err != nil {
			continue
		}
		source, ok := p.(provider.ChargeSource)
		if !ok {
			continue
		}
		err = s.readCharges(ctx, id, source)
		if err != nil {
			err = fmt.Errorf("read the figures of %s: %w", id, err)
		}
		failures = append(failures, err)
	}
	return errors.Join(append(failures, s.settle(ctx))...)
}

// Run refreshes now and then every interval.
func (s *Service) Run(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		if err := s.Refresh(ctx); err != nil && ctx.Err() == nil {
			slog.Warn("cost figures are not all current", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func stamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	// A fixed width keeps text order and time order the same in the database.
	return t.UTC().Format("2006-01-02T15:04:05.000000000Z")
}

func parse(value string) time.Time {
	t, _ := time.Parse(time.RFC3339Nano, value)
	return t
}
