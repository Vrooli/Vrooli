// Package reconcile compares what a provider account holds with what this app
// rented there. It records what it finds and never changes anything at a
// provider. It also matches provider invoices to rentals.
package reconcile

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"compute-manager/internal/provider"
)

// settling is how long a provider's own list may still show a server it has
// already confirmed gone.
const settling = time.Hour

type Service struct {
	DB        *sql.DB
	Providers *provider.Registry
	Rentals   Rentals
	// Outside is told about a live rental whose server the provider no longer
	// has. Nil means nobody needs to know.
	Outside func(ctx context.Context, providerID, serverID string) error
	Now     func() time.Time
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

// Compare reads one provider account and records what is there. Offers are the
// sizes it sells now, for the price of what it finds.
func (s *Service) Compare(ctx context.Context, providerID string, offers []provider.Offer) error {
	now := s.now()
	err := s.compare(ctx, providerID, offers, now)
	return errors.Join(err, s.note(ctx, providerID, now, err))
}

// Unreadable records that a provider could not be asked at all.
func (s *Service) Unreadable(ctx context.Context, providerID string, cause error) error {
	return s.note(ctx, providerID, s.now(), cause)
}

func (s *Service) note(ctx context.Context, providerID string, now time.Time, cause error) error {
	good, problem := stamp(now), ""
	if cause != nil {
		good, problem = "", Plain(cause)
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO provider_comparisons(provider_id,tried_at,good_at,problem) VALUES(?,?,?,?)
 ON CONFLICT(provider_id) DO UPDATE SET tried_at=excluded.tried_at,good_at=CASE WHEN excluded.good_at='' THEN provider_comparisons.good_at ELSE excluded.good_at END,problem=excluded.problem`, providerID, stamp(now), good, problem)
	return err
}

// Plain says what went wrong in words a person can use.
func Plain(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, provider.ErrKeyRefused):
		return "It refuses the key."
	case errors.Is(err, provider.ErrProviderUnavailable):
		return "It does not answer."
	}
	return "It gave an answer we could not read."
}

type resourceKey struct {
	kind provider.ResourceKind
	id   string
}

func (s *Service) compare(ctx context.Context, providerID string, offers []provider.Offer, now time.Time) error {
	p, err := s.Providers.Get(providerID)
	if err != nil {
		return err
	}
	servers, err := p.List(ctx)
	if err != nil {
		return err
	}
	var leftovers []provider.Leftover
	if source, ok := p.(provider.LeftoverSource); ok {
		if leftovers, err = source.Leftovers(ctx); err != nil {
			return err
		}
	}
	// Rentals are read after the provider, so a server rented meanwhile is
	// already in our records and is not taken for someone else's.
	rentals, err := s.Rentals.Rented(ctx)
	if err != nil {
		return err
	}
	ours := map[resourceKey]Rented{}
	marks := map[string]bool{}
	for _, r := range rentals {
		if r.Provider != providerID {
			continue
		}
		if r.Live || now.Sub(r.EndedAt) < settling {
			marks[r.Mark] = r.Mark != ""
		}
		for _, owned := range r.Resources {
			ours[resourceKey{owned.Kind, owned.ID}] = r
		}
		if r.ServerID != "" {
			ours[resourceKey{provider.ResourceServer, r.ServerID}] = r
		}
	}
	prices := make(map[[2]string]provider.Offer, len(offers))
	for _, o := range offers {
		prices[[2]string{o.Region, o.Size}] = o
	}

	var seen []Found
	present := map[resourceKey]bool{}
	for _, server := range servers {
		key := resourceKey{provider.ResourceServer, server.ID}
		present[key] = true
		rental, known := ours[key]
		mark, _ := provider.MarkOf(server.Tags)
		if marks[mark] || (known && (rental.Live || now.Sub(rental.EndedAt) < settling)) {
			continue
		}
		offer := prices[[2]string{server.Region, server.Size}]
		if server.Hourly != nil {
			offer.Hourly = server.Hourly
		}
		if server.Monthly != nil {
			offer.Monthly = server.Monthly
		}
		found := Found{Provider: providerID, Resource: provider.Resource{Kind: provider.ResourceServer, ID: server.ID}, Name: server.Name, Region: server.Region, Size: server.Size, Address: server.Address, Offer: offer, Bytes: offer.DiskBytes, Monthly: offer.Monthly, CreatedAt: server.CreatedAt}
		if known {
			found.RentalID = rental.ID
		}
		seen = append(seen, found)
	}
	for _, left := range leftovers {
		key := resourceKey{left.Kind, left.ID}
		rental, known := ours[key]
		if known && (rental.Live || now.Sub(rental.EndedAt) < settling) {
			continue
		}
		found := Found{Provider: providerID, Resource: left.Resource, Name: left.Name, Region: left.Region, Bytes: left.Bytes, Monthly: left.Monthly, CreatedAt: left.CreatedAt}
		if known {
			found.RentalID = rental.ID
		}
		seen = append(seen, found)
	}
	gone, claimed, err := s.missing(ctx, p, seen, ours)
	if err != nil {
		return err
	}
	if err := s.record(ctx, seen, gone, claimed, now); err != nil {
		return err
	}
	return s.outside(ctx, p, rentals, present)
}

// missing sorts what was there before and is not now: gone for certain, or
// claimed by a rental. A list can be short, so only an exact answer counts.
func (s *Service) missing(ctx context.Context, p provider.Provider, seen []Found, ours map[resourceKey]Rented) (gone, claimed []Found, err error) {
	before, err := s.Found(ctx, p.Name())
	if err != nil {
		return nil, nil, err
	}
	now := map[resourceKey]bool{}
	for _, f := range seen {
		now[resourceKey{f.Kind, f.ID}] = true
	}
	owner, _ := p.(provider.ResourceOwner)
	for _, f := range before {
		key := resourceKey{f.Kind, f.ID}
		if !f.GoneAt.IsZero() || now[key] {
			continue
		}
		if rental, ok := ours[key]; ok && rental.Live {
			claimed = append(claimed, f)
			continue
		}
		if f.Kind == provider.ResourceServer {
			if _, readErr := p.Describe(ctx, f.ID); errors.Is(readErr, provider.ErrInstanceNotFound) {
				gone = append(gone, f)
			}
			continue
		}
		// A disk that is in use again is no leftover either.
		if owner == nil {
			continue
		}
		if confirmErr := owner.ConfirmGone(ctx, f.Resource); confirmErr == nil {
			gone = append(gone, f)
		} else if !errors.Is(confirmErr, provider.ErrProviderUnavailable) && !errors.Is(confirmErr, provider.ErrKeyRefused) {
			claimed = append(claimed, f)
		}
	}
	return gone, claimed, nil
}

func (s *Service) record(ctx context.Context, seen, gone, claimed []Found, now time.Time) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, f := range seen {
		if err := s.put(ctx, tx, f, now); err != nil {
			return err
		}
	}
	for _, f := range gone {
		// It went away between the two looks. The last one that saw it is the
		// only time we can stand behind.
		if _, err := tx.ExecContext(ctx, `UPDATE provider_found SET gone_at=last_seen_at WHERE provider_id=? AND kind=? AND resource_id=?`, f.Provider, f.Kind, f.ID); err != nil {
			return err
		}
	}
	for _, f := range claimed {
		if _, err := tx.ExecContext(ctx, `DELETE FROM provider_found WHERE provider_id=? AND kind=? AND resource_id=?`, f.Provider, f.Kind, f.ID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// outside reports live rentals whose server the provider no longer has.
func (s *Service) outside(ctx context.Context, p provider.Provider, rentals []Rented, present map[resourceKey]bool) error {
	if s.Outside == nil {
		return nil
	}
	var failures []error
	for _, r := range rentals {
		if r.Provider != p.Name() || !r.Live || r.Parked || r.ServerID == "" || present[resourceKey{provider.ResourceServer, r.ServerID}] {
			continue
		}
		if _, err := p.Describe(ctx, r.ServerID); errors.Is(err, provider.ErrInstanceNotFound) {
			if err := s.Outside(ctx, p.Name(), r.ServerID); err != nil {
				failures = append(failures, fmt.Errorf("rental %s: %w", r.ID, err))
			}
		}
	}
	return errors.Join(failures...)
}

// Summary describes a found server or leftover in a few words.
func (f Found) Summary() string {
	var parts []string
	if f.Offer.Cores > 0 {
		parts = append(parts, fmt.Sprintf("%g cores", f.Offer.Cores))
	}
	if f.Offer.MemoryBytes > 0 {
		parts = append(parts, fmt.Sprintf("%d GB memory", f.Offer.MemoryBytes>>30))
	}
	if f.Offer.GPUName != "" {
		parts = append(parts, f.Offer.GPUName)
	}
	if f.Bytes > 0 {
		parts = append(parts, fmt.Sprintf("%d GB disk", f.Bytes/1_000_000_000))
	}
	if len(parts) == 0 {
		parts = append(parts, f.Size)
	}
	return strings.Join(parts, ", ")
}
