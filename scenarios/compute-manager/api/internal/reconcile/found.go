package reconcile

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"compute-manager/internal/limit"
	"compute-manager/internal/provider"

	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
)

// Found is one thing in a connected account that Compute Manager did not rent,
// or that an ended rental left behind.
type Found struct {
	Provider string
	provider.Resource
	Name, Region, Size, Address string
	// Offer is the size as sold. It is empty when the provider no longer lists it.
	Offer   provider.Offer
	Bytes   int64
	Monthly *sharedv1.Money
	// RentalID is the ended rental it came with, when that is known.
	RentalID                                   string
	CreatedAt, FirstSeenAt, LastSeenAt, GoneAt time.Time
}

const (
	computerPrefix = "found:"
	leftoverPrefix = "leftover:"
)

// PublicID is how every screen and call names it.
func (f Found) PublicID() string {
	if f.Kind == provider.ResourceServer {
		return ComputerID(f.Provider, f.ID)
	}
	return LeftoverID(f.Provider, f.Resource)
}

// ComputerID names a found server.
func ComputerID(providerID, serverID string) string {
	return computerPrefix + providerID + "/" + serverID
}

// LeftoverID names a disk, address or image nothing uses.
func LeftoverID(providerID string, r provider.Resource) string {
	return leftoverPrefix + providerID + "/" + string(r.Kind) + "/" + r.ID
}

// ParseLeftover reads a LeftoverID back.
func ParseLeftover(id string) (providerID string, r provider.Resource, ok bool) {
	rest, ok := strings.CutPrefix(id, leftoverPrefix)
	parts := strings.SplitN(rest, "/", 3)
	if !ok || len(parts) != 3 || parts[0] == "" || parts[2] == "" {
		return "", provider.Resource{}, false
	}
	switch kind := provider.ResourceKind(parts[1]); kind {
	case provider.ResourceDisk, provider.ResourceAddress, provider.ResourceImage:
		return parts[0], provider.Resource{Kind: kind, ID: parts[2]}, true
	}
	return "", provider.Resource{}, false
}

const foundColumns = `provider_id,kind,resource_id,name,region,size,address,offer_json,bytes,monthly_currency,monthly_micros,rental_id,created_at,first_seen_at,last_seen_at,gone_at`

// Found lists what the last good comparison saw, and what has gone since. An
// empty providerID means every provider.
func (s *Service) Found(ctx context.Context, providerID string) ([]Found, error) {
	return FoundIn(ctx, s.DB, providerID)
}

// FoundIn reads the same inside a caller's transaction.
func FoundIn(ctx context.Context, q limit.Querier, providerID string) ([]Found, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+foundColumns+` FROM provider_found WHERE ?1='' OR provider_id=?1 ORDER BY provider_id,kind='server' DESC,first_seen_at,resource_id`, providerID)
	if err != nil {
		return nil, fmt.Errorf("read found resources: %w", err)
	}
	defer rows.Close()
	var out []Found
	for rows.Next() {
		var f Found
		var offer, currency, created, first, last, gone string
		var micros int64
		if err := rows.Scan(&f.Provider, &f.Kind, &f.ID, &f.Name, &f.Region, &f.Size, &f.Address, &offer, &f.Bytes, &currency, &micros, &f.RentalID, &created, &first, &last, &gone); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(offer), &f.Offer); err != nil {
			return nil, fmt.Errorf("read found %s: %w", f.PublicID(), err)
		}
		if currency != "" {
			f.Monthly = &sharedv1.Money{Currency: currency, Micros: micros}
		}
		f.CreatedAt, f.FirstSeenAt, f.LastSeenAt, f.GoneAt = parse(created), parse(first), parse(last), parse(gone)
		out = append(out, f)
	}
	return out, rows.Err()
}

// Commitment is what this costs, for as long as it is there. It reports false
// when no price is known: a zero would say it is free.
func (f Found) Commitment() (limit.Commitment, bool) {
	price, err := limit.PriceOf(f.Offer.Hourly, f.Monthly, f.Offer.BillingUnit, 0)
	if f.Kind == provider.ResourceDisk || f.Kind == provider.ResourceImage {
		price, err = limit.StoragePrice(f.Monthly)
	}
	if err != nil {
		return limit.Commitment{}, false
	}
	since := f.CreatedAt
	if since.IsZero() {
		since = f.FirstSeenAt
	}
	return limit.Commitment{ID: f.PublicID(), Price: price, From: since, Until: f.GoneAt}, true
}

func (s *Service) put(ctx context.Context, tx *sql.Tx, f Found, now time.Time) error {
	offer, err := json.Marshal(f.Offer)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO provider_found(`+foundColumns+`) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,'')
 ON CONFLICT(provider_id,kind,resource_id) DO UPDATE SET name=excluded.name,region=excluded.region,size=excluded.size,address=excluded.address,offer_json=excluded.offer_json,bytes=excluded.bytes,monthly_currency=excluded.monthly_currency,monthly_micros=excluded.monthly_micros,rental_id=excluded.rental_id,created_at=excluded.created_at,last_seen_at=excluded.last_seen_at,gone_at=''`,
		f.Provider, f.Kind, f.ID, f.Name, f.Region, f.Size, f.Address, string(offer), f.Bytes, f.Monthly.GetCurrency(), f.Monthly.GetMicros(), f.RentalID, stamp(f.CreatedAt), stamp(now), stamp(now))
	if err != nil {
		return fmt.Errorf("record found %s: %w", f.PublicID(), err)
	}
	return nil
}

// Comparison says when a provider was last read, and what was wrong.
type Comparison struct {
	Provider        string
	TriedAt, GoodAt time.Time
	Problem         string
}

func (s *Service) Comparisons(ctx context.Context) ([]Comparison, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT provider_id,tried_at,good_at,problem FROM provider_comparisons ORDER BY provider_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Comparison
	for rows.Next() {
		var c Comparison
		var tried, good string
		if err := rows.Scan(&c.Provider, &tried, &good, &c.Problem); err != nil {
			return nil, err
		}
		c.TriedAt, c.GoodAt = parse(tried), parse(good)
		out = append(out, c)
	}
	return out, rows.Err()
}

func stamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}

func parse(value string) time.Time {
	t, _ := time.Parse(time.RFC3339Nano, value)
	return t
}
