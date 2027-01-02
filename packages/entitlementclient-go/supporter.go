package entitlementclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/vrooli/api-core/consumeridentity"
)

// How an account supports Vrooli, as carried in Payload.Supporter.
const (
	SupporterBySupport = "support"
	SupporterByPlan    = "plan"
)

// SupporterMaxAge is how long the authority's last word on support holds while
// it cannot be asked again. It outlives the lease's paid-feature window on
// purpose: support only changes how things look.
const SupporterMaxAge = 90 * 24 * time.Hour

// supporterClockSkew forgives a computer whose clock runs behind the authority.
const supporterClockSkew = 24 * time.Hour

// ErrSupportStale means the last answer is older than SupporterMaxAge.
var ErrSupportStale = errors.New("support was last checked too long ago")

// Support is what every app reads about a supporter.
type Support struct {
	Supporter bool
	// Through is SupporterBySupport or SupporterByPlan, empty when neither.
	Through string
	// CheckedAt is when the authority looked. Zero when it never did.
	CheckedAt time.Time
}

// SupportFrom reads the supporter claim of an already verified lease.
func SupportFrom(payload Payload) Support {
	through := payload.Supporter
	if through != SupporterBySupport && through != SupporterByPlan {
		through = ""
	}
	return Support{Supporter: through != "", Through: through, CheckedAt: payload.IssuedAt}
}

// VerifySupporter checks a signed lease for its supporter claim only. It
// accepts a lease whose paid-feature window has closed, up to SupporterMaxAge
// after it was issued.
func VerifySupporter(token string, keys *consumeridentity.KeySet, now time.Time) (Support, error) {
	payload, err := verifySigned(token, keys)
	if err != nil {
		return Support{}, err
	}
	if payload.IssuedAt.IsZero() || payload.IssuedAt.After(now.Add(supporterClockSkew)) {
		return Support{}, ErrLeaseMalformed
	}
	if now.Sub(payload.IssuedAt) > SupporterMaxAge {
		return Support{CheckedAt: payload.IssuedAt}, ErrSupportStale
	}
	return SupportFrom(payload), nil
}

// SupporterRecord is the one supporter record of this computer: the latest
// signed lease, in a file every app reads. As a LeaseStore it is how a Client
// writes that file.
type SupporterRecord struct {
	Path string
	// Authority names the issuer whose keys, held by Keys, the file must be
	// signed with. The file cannot name its own.
	Authority string
	Keys      IssuerKeyStore
}

// Read answers without any network. No record is an ordinary "not a
// supporter"; a record that cannot be trusted is one with the reason.
func (r SupporterRecord) Read(ctx context.Context, now time.Time) (Support, error) {
	record, err := r.Load("")
	if errors.Is(err, ErrLeaseUnavailable) {
		return Support{}, nil
	}
	if err != nil {
		return Support{}, err
	}
	if r.Keys == nil {
		return Support{}, ErrLeaseTrustUnavailable
	}
	raw, err := r.Keys.Load(ctx, r.Authority)
	if err != nil || len(raw) == 0 {
		return Support{}, ErrLeaseTrustUnavailable
	}
	keys, err := consumeridentity.ParseJWKS(raw)
	if err != nil {
		return Support{}, ErrLeaseTrustUnavailable
	}
	return VerifySupporter(record.Lease, keys, now)
}

// Load returns the one record, whoever it is about.
func (r SupporterRecord) Load(string) (LeaseRecord, error) {
	body, err := os.ReadFile(r.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return LeaseRecord{}, ErrLeaseUnavailable
	}
	if err != nil {
		return LeaseRecord{}, fmt.Errorf("read supporter record: %w", err)
	}
	var record LeaseRecord
	if err := json.Unmarshal(body, &record); err != nil || record.Lease == "" {
		return LeaseRecord{}, ErrLeaseMalformed
	}
	return record, nil
}

// Save replaces the record with the latest verified lease.
func (r SupporterRecord) Save(_ string, record LeaseRecord) error {
	if record.Lease == "" {
		return errors.New("signed lease is required")
	}
	if err := os.MkdirAll(filepath.Dir(r.Path), 0o700); err != nil {
		return fmt.Errorf("create supporter record directory: %w", err)
	}
	return writeLeaseRecord(r.Path, record)
}

// Delete removes the record.
func (r SupporterRecord) Delete(string) error { return r.Clear() }

// Clear removes the record.
func (r SupporterRecord) Clear() error {
	if err := os.Remove(r.Path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("remove supporter record: %w", err)
	}
	return nil
}
