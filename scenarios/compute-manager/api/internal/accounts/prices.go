package accounts

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"compute-manager/internal/plain"
	"compute-manager/internal/provider"

	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
)

// freshness is how long a provider's price may stand for a new order.
const freshness = 5 * time.Minute

// Catalog is the stored price of each size, for orders other apps place by the
// month.
type Catalog struct {
	Repo Repository
	Now  func() time.Time
	// Offers reads what a provider sells now. With it, a price that is too old
	// is read again. Without it, an old price is refused.
	Offers func(ctx context.Context, providerID string) ([]provider.Offer, error)
}

const (
	localQEMU = "local-qemu"
	// A computer on this host has no provider bill. The rows say so out loud,
	// so that "free" is always a stated fact and never a missing price.
	localQEMUPriceSource  = "urn:vrooli:compute-manager:host-local-qemu-zero-provider-compute-ipv4-charge"
	localQEMUPriceVersion = "declared-host-local-zero-provider-compute-ipv4-charge-v1"
)

var localQEMUProfiles = []string{"headless-linux", "desktop-linux"}

func (c Catalog) now() time.Time {
	if c.Now != nil {
		return c.Now().UTC()
	}
	return time.Now().UTC()
}

func usable(f provider.PriceFact, now time.Time) bool {
	return f.SourceURL != "" && f.SourceVersion != "" && !f.ObservedAt.After(now) && now.Before(f.ExpiresAt)
}

// LookupPrice returns the current monthly price of one size in one region.
func (c Catalog) LookupPrice(ctx context.Context, providerID, region, size string, includeIPv4 bool) (provider.PriceFact, error) {
	fact, found, err := c.Repo.Price(ctx, providerID, region, size)
	if err != nil {
		return provider.PriceFact{}, err
	}
	if providerID == localQEMU {
		if !found || !usable(fact, c.now()) || fact.SourceURL != localQEMUPriceSource || fact.ServerMinor != 0 || fact.IPv4Minor != 0 {
			return provider.PriceFact{}, plain.Errorf("local-qemu has no declared price for %s in %s", size, region)
		}
		return fact, nil
	}
	if (!found || !usable(fact, c.now())) && c.Offers != nil {
		offers, err := c.Offers(ctx, providerID)
		if err != nil {
			return provider.PriceFact{}, fmt.Errorf("read the prices of %s: %w", providerID, err)
		}
		if err := c.Record(ctx, providerID, offers); err != nil {
			return provider.PriceFact{}, err
		}
		if fact, found, err = c.Repo.Price(ctx, providerID, region, size); err != nil {
			return provider.PriceFact{}, err
		}
	}
	if !found || !usable(fact, c.now()) {
		return provider.PriceFact{}, plain.Errorf("%s has not said today what %[3]s costs in %[2]s", providerID, region, size)
	}
	if !includeIPv4 {
		fact.IPv4Minor = 0
	}
	return fact, nil
}

// Record stores the monthly price of everything a provider sells now. A size
// that is sold out, or has no monthly price, keeps no price to order at.
func (c Catalog) Record(ctx context.Context, providerID string, offers []provider.Offer) error {
	row, ok := find(providerID)
	if !ok {
		return ErrUnknown
	}
	tx, err := c.Repo.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM provider_setup_prices WHERE provider_id=?`, providerID); err != nil {
		return err
	}
	for _, o := range offers {
		if o.Available != nil && !*o.Available {
			continue
		}
		fact, ok := priceFact(row, o)
		if !ok {
			continue
		}
		if err := putPrice(ctx, tx, fact); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func priceFact(row Provider, o provider.Offer) (provider.PriceFact, bool) {
	total, ok := minor(o.Monthly)
	if !ok || o.ObservedAt.IsZero() {
		return provider.PriceFact{}, false
	}
	var address int64
	if o.AddressMonthly != nil {
		if o.AddressMonthly.Currency != o.Monthly.Currency {
			return provider.PriceFact{}, false
		}
		// The address is rounded down and the server takes the rest, so the two
		// still add up to the whole.
		address = o.AddressMonthly.Micros / 10_000
	}
	terms, err := json.Marshal([]any{o.Region, o.Size, o.Monthly.Currency, o.Monthly.Micros, o.AddressMonthly.GetMicros(), o.TaxBasis})
	if err != nil {
		return provider.PriceFact{}, false
	}
	sum := sha256.Sum256(terms)
	return provider.PriceFact{
		Provider: row.ID, OfferID: o.Size, Region: o.Region, Size: o.Size, Currency: o.Monthly.Currency,
		ServerMinor: total - address, IPv4Minor: address, TaxBasis: "pre-tax",
		SourceURL: row.PriceSource, SourceVersion: "sha256:" + hex.EncodeToString(sum[:]),
		ObservedAt: o.ObservedAt.UTC(), ExpiresAt: o.ObservedAt.UTC().Add(freshness),
	}, true
}

// minor rounds a part of a cent up. An order cap must never be passed by the
// part that was rounded away.
func minor(m *sharedv1.Money) (int64, bool) {
	if m == nil || m.Currency == "" || m.Micros <= 0 {
		return 0, false
	}
	return (m.Micros + 9_999) / 10_000, true
}

// RecordLocalQEMUOffer states that a computer on this host has no provider
// charge.
func (c Catalog) RecordLocalQEMUOffer(ctx context.Context, profile string) (provider.PriceFact, error) {
	if !slices.Contains(localQEMUProfiles, profile) {
		return provider.PriceFact{}, fmt.Errorf("unsupported local-qemu profile %q", profile)
	}
	if c.Repo.DB == nil {
		return provider.PriceFact{}, errors.New("the price store is unavailable")
	}
	now := c.now()
	fact := provider.PriceFact{
		Provider: localQEMU, OfferID: "host-local-qemu:" + profile, Region: "local", Size: profile, Currency: "USD", TaxBasis: "pre-tax",
		SourceURL: localQEMUPriceSource, SourceVersion: localQEMUPriceVersion, ObservedAt: now, ExpiresAt: now.Add(30 * 24 * time.Hour),
	}
	return fact, c.Repo.PutPrice(ctx, fact)
}
