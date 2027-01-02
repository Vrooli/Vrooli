// Package rates keeps the exchange rate of each day. A day with no known rate
// has none: nothing here guesses.
package rates

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"time"

	"compute-manager/internal/provider/decimal"

	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
)

//go:embed schema.sql
var schema string

func Schema() string { return schema }

// The bank publishes each working day around 16:00 in Frankfurt, for anyone to
// use: https://www.ecb.europa.eu/stats/policy_and_exchange_rates/euro_reference_exchange_rates/html/index.en.html
const DefaultURL = "https://www.ecb.europa.eu/stats/eurofxref/eurofxref-hist-90d.xml"

const (
	euro    = "EUR"
	dayForm = "2006-01-02"
	// Weekends and bank holidays have no rate of their own. The last one before
	// them stands, for at most this long.
	carry = 6 * 24 * time.Hour
)

var ErrUnknown = errors.New("the exchange rate for that day is not known")

type Store struct {
	DB         *sql.DB
	URL        string
	HTTPClient *http.Client
	Now        func() time.Time
}

func (s *Store) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

// Refresh reads the last 90 days and keeps them. A rate that is already here
// stays as it was, so a past month never changes.
func (s *Store) Refresh(ctx context.Context) error {
	address := s.URL
	if address == "" {
		address = DefaultURL
	}
	client := s.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("read exchange rates: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("read exchange rates: HTTP %d", resp.StatusCode)
	}
	var list struct {
		Days []struct {
			Day   string `xml:"time,attr"`
			Rates []struct {
				Currency string `xml:"currency,attr"`
				Rate     string `xml:"rate,attr"`
			} `xml:"Cube"`
		} `xml:"Cube>Cube"`
	}
	if err := xml.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&list); err != nil {
		return fmt.Errorf("read exchange rates: %w", err)
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	kept := 0
	for _, day := range list.Days {
		if _, err := time.Parse(dayForm, day.Day); err != nil {
			return errors.New("the exchange rates carry an unreadable day")
		}
		for _, r := range day.Rates {
			if rate, ok := decimal.Parse(r.Rate); !ok || rate.Sign() <= 0 || len(r.Currency) != 3 {
				return errors.New("the exchange rates carry an unreadable rate")
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO exchange_rates(day,currency,per_euro) VALUES(?,?,?) ON CONFLICT DO NOTHING`, day.Day, r.Currency, r.Rate); err != nil {
				return err
			}
			kept++
		}
	}
	if kept == 0 {
		return errors.New("the exchange rates were empty")
	}
	return tx.Commit()
}

func (s *Store) perEuro(ctx context.Context, currency string, day time.Time) (*big.Rat, error) {
	if currency == euro {
		return big.NewRat(1, 1), nil
	}
	var text string
	err := s.DB.QueryRowContext(ctx, `SELECT per_euro FROM exchange_rates WHERE currency=? AND day<=? AND day>=? ORDER BY day DESC LIMIT 1`,
		currency, day.Format(dayForm), day.Add(-carry).Format(dayForm)).Scan(&text)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("%w: %s on %s", ErrUnknown, currency, day.Format(dayForm))
	}
	if err != nil {
		return nil, err
	}
	rate, ok := decimal.Parse(text)
	if !ok || rate.Sign() <= 0 {
		return nil, fmt.Errorf("%w: %s", ErrUnknown, currency)
	}
	return rate, nil
}

// On is what one unit of from is worth in to on that day.
func (s *Store) On(ctx context.Context, day time.Time, from, to string) (*big.Rat, error) {
	if from == to && from != "" {
		return big.NewRat(1, 1), nil
	}
	a, err := s.perEuro(ctx, from, day)
	if err != nil {
		return nil, err
	}
	b, err := s.perEuro(ctx, to, day)
	if err != nil {
		return nil, err
	}
	return new(big.Rat).Quo(b, a), nil
}

// Convert turns an amount into another currency at today's rate.
func (s *Store) Convert(ctx context.Context, amount *sharedv1.Money, currency string) (*sharedv1.Money, error) {
	rate, err := s.On(ctx, s.now(), amount.GetCurrency(), currency)
	if err != nil {
		return nil, err
	}
	return decimal.FromRat(currency, new(big.Rat).Mul(rate, big.NewRat(amount.GetMicros(), 1_000_000))), nil
}
