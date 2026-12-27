// Package entitlement reads the shop's signed household purchase. Households
// can import the same file on another offline computer. Subscription sessions,
// provider credentials and hosted credits do not enter the photo library.
package entitlement

import (
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/api-core/consumeridentity"
	client "github.com/vrooli/vrooli/packages/entitlementclient-go"
)

const (
	Batch          = "batch"
	AlbumTools     = "album-tools"
	Teach          = "teach"
	OtherComputers = "other-computers"
	current        = "image-tools:household"
)

var (
	ErrRefunded   = errors.New("this purchase was refunded")
	errFile       = errors.New("could not verify this file")
	errNotCovered = errors.New("keep the existing license for this release")
)

// Path is a dedicated private directory. Keys and Release come from the
// trusted desktop package, independently of the transferred file.
type Store struct {
	Path       string
	Keys       *consumeridentity.KeySet
	Release    time.Time
	shopOrigin string
	mu         sync.Mutex
}

type License struct {
	Status         string
	UpdatesThrough time.Time
	Features       []string
	receipt        string
	eligible       bool
}

func (l License) Allows(feature string) bool {
	return l.eligible && l.Status == "active" && slices.Contains(l.Features, feature)
}

func (s *Store) verify(raw string) (License, error) {
	if s.Keys == nil {
		return License{}, client.ErrLeaseTrustUnavailable
	}
	if s.Release.IsZero() || len(raw) > 64<<10 {
		return License{}, client.ErrLeaseMalformed
	}
	binding := client.LeaseBinding{Resource: "image-tools", Audience: "vrooli.desktop.household", Scopes: []string{"household-license"}}
	p, err := client.VerifyFor(raw, s.Keys, time.Now(), binding)
	if err != nil {
		return License{}, err
	}
	if p.PlanTier != "household" || !strings.HasPrefix(p.UserIdentity, "household:") || len(p.AppEntitlements) != 1 ||
		(p.Status != "active" && p.Status != "refunded") {
		return License{}, client.ErrLeaseBinding
	}
	app := p.AppEntitlements[0]
	if app.AppKey != binding.Resource || app.Status != p.Status || len(app.Limits) != 1 ||
		app.Limits[0].Key != "updates_through" || app.Limits[0].Value <= 0 {
		return License{}, client.ErrLeaseBinding
	}
	end := time.Unix(app.Limits[0].Value, 0).UTC()
	return License{Status: p.Status, UpdatesThrough: end, Features: app.Features, receipt: p.UserIdentity, eligible: !s.Release.After(end)}, nil
}

// A signed refund is permanent for that receipt, including if someone later
// reopens an older copy. It has no effect on a separate, later purchase.
func (s *Store) checkRefund(cache client.LeaseStore, l License) (License, error) {
	record, err := cache.Load(l.receipt)
	if errors.Is(err, client.ErrLeaseUnavailable) {
		return l, nil
	}
	if err != nil {
		return License{}, err
	}
	refund, err := s.verify(record.Lease)
	if err != nil {
		return License{}, err
	}
	if refund.receipt != l.receipt || refund.Status != "refunded" {
		return License{}, client.ErrLeaseBinding
	}
	return refund, nil
}

func (s *Store) Load() (License, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cache, err := client.NewFileLeaseStore(s.Path)
	if err != nil {
		return License{}, err
	}
	return s.load(cache)
}

func (s *Store) load(cache client.LeaseStore) (License, error) {
	record, err := cache.Load(current)
	if err != nil {
		return License{}, err
	}
	l, err := s.verify(record.Lease)
	if err != nil {
		return License{}, err
	}
	return s.checkRefund(cache, l)
}

func (s *Store) Import(token string) (License, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	token = strings.TrimSpace(token)
	l, err := s.verify(token)
	if err != nil {
		return License{}, errors.Join(errFile, err)
	}
	cache, err := client.NewFileLeaseStore(s.Path)
	if err != nil {
		return License{}, err
	}
	record := client.LeaseRecord{Lease: token}
	if l.Status == "refunded" {
		if err := cache.Save(l.receipt, record); err != nil {
			return License{}, err
		}
		// An independent newer purchase remains active. On a fresh computer
		// keep the refund visible even when the purchase was never imported.
		if _, err := cache.Load(current); errors.Is(err, client.ErrLeaseUnavailable) {
			return l, cache.Save(current, record)
		}
		return l, nil
	}
	checked, err := s.checkRefund(cache, l)
	if err != nil {
		return License{}, err
	}
	if checked.Status == "refunded" {
		return checked, ErrRefunded
	}
	// A misplaced receipt must never disable a working purchase. An actual
	// signed refund above still takes effect independently of release date.
	if !l.Allows(Batch) {
		if prior, err := s.load(cache); err == nil && prior.Allows(Batch) {
			return prior, errNotCovered
		}
	}
	return l, cache.Save(current, record)
}
