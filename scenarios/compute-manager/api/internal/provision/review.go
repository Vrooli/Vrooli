package provision

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"time"

	"compute-manager/internal/intent"
	"compute-manager/internal/meter"
	"compute-manager/internal/provider"
)

var ErrReviewChanged = errors.New("purchase review changed or expired; preview this selection again")

type Confirmation struct {
	Seconds int64
	Digest  string
}

type Review struct {
	Minutes     int64
	PayerID     string
	Quote       StoredQuote
	Digest      string
	Unavailable string
	capacityErr error
}

// DirectCloud identifies the provider-billed rental path. Provider readiness,
// operator authorization and price approval are separate checks.
func DirectCloud(name string) bool {
	return name == "hetzner" || name == "digitalocean"
}

// Review is a price comparison, not a reservation. A digest detects drift;
// authentication and spend admission are independent, mandatory checks.
func (s Service) Review(ctx context.Context, req intent.Request, seconds int64) (Review, error) {
	if !DirectCloud(req.Provider) || req.RequestedBy == "" || req.IdempotencyKey == "" || req.Spec.Image == "" || req.Spec.Region == "" || req.Spec.Size == "" || seconds <= 0 || seconds > math.MaxInt64/int64(time.Second) {
		return Review{}, errors.New("invalid cloud selection or lifetime")
	}
	q, err := priceSelection(ctx, s.Prices, req.Provider, req.Spec.Region, req.Spec.Size, req.IdempotencyKey, true, s.MoneyCap, s.now())
	if err != nil {
		return Review{}, err
	}
	r := Review{Quote: q}
	quantity, err := meter.Minutes((time.Duration(seconds) * time.Second).Minutes())
	if err != nil {
		return Review{}, err
	}
	r.Minutes = quantity
	switch {
	case q.State != "approved":
		r.Unavailable = q.Reason
	case s.Effects == nil || !s.Effects.AllowsMutation(req.Provider):
		r.Unavailable = "Provider purchases are disabled."
	case s.Meter.TenantCeilingMinutes > 0 && quantity > s.Meter.TenantCeilingMinutes:
		r.Unavailable = "The requested lifetime exceeds the compute minute limit."
	case s.Bootstrap == nil:
		r.Unavailable = "Configure Bridge onboarding for this provider."
	case s.PurchaseCheck == nil:
		r.Unavailable = "Provider readiness is unavailable."
	default:
		// Count the same held reservations and in-flight holds as admission.
		// Preview is read-only. Create takes the atomic hold after rechecking.
		s.Meter.DB = s.DB
		if s.Meter.Now == nil {
			s.Meter.Now = s.Now
		}
		if err := s.Meter.CheckCeiling(ctx, req.RequestedBy, float64(quantity)); err != nil {
			if !errors.Is(err, meter.ErrCeilingExceeded) {
				return Review{}, err
			}
			r.capacityErr = err
			r.Unavailable = "The requested lifetime exceeds the remaining compute minutes."
			break
		}
		if !s.providerReady(ctx, q) {
			r.Unavailable = "Verify this offer and provider account in setup."
		}
	}
	if !s.now().Before(q.ExpiresAt) {
		return Review{}, ErrReviewChanged
	}
	if r.Unavailable != "" {
		return r, nil
	}
	if s.Billing != nil {
		r.PayerID, err = s.Billing.Payer(req.RequestedBy)
		if err != nil || r.PayerID == "" {
			r.Unavailable = "Link one subscription account to this compute owner before ordering."
			return r, nil
		}
		r.Quote.PayerBinding = payerBinding(req.RequestedBy, r.PayerID)
	}
	// Only creation time varies between reads of the same price observation.
	q.CreatedAt = time.Time{}
	data, err := json.Marshal(struct {
		Owner, Image, Payer string
		Seconds             int64
		Cap                 MoneyCap
		Quote               StoredQuote
	}{req.RequestedBy, req.Spec.Image, r.PayerID, seconds, s.MoneyCap, q})
	if err != nil {
		return Review{}, err
	}
	sum := sha256.Sum256(data)
	r.Digest = "v1-" + hex.EncodeToString(sum[:])
	return r, nil
}

func (s Service) CreateReviewed(ctx context.Context, req intent.Request, confirmation Confirmation, selected provider.Provider) (intent.Record, provider.Instance, error) {
	return s.create(ctx, req, (time.Duration(confirmation.Seconds) * time.Second).Minutes(), selected, &confirmation)
}

// The display reference is never used to approve a renewal.
func payerBinding(owner, payer string) string {
	if owner == "" || payer == "" {
		return ""
	}
	sum := sha256.Sum256([]byte("compute-payer-v1\x00" + owner + "\x00" + payer))
	return hex.EncodeToString(sum[:])
}

func (q StoredQuote) PayerReference() string {
	if len(q.PayerBinding) != sha256.Size*2 {
		return ""
	}
	return q.PayerBinding[:12]
}
