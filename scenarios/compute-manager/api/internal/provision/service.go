// Package provision coordinates intent, credit and provider operations.
package provision

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"compute-manager/internal/intent"
	"compute-manager/internal/meter"
	"compute-manager/internal/provider"
	"compute-manager/internal/provider/akash"
	"github.com/vrooli/vrooli/packages/provider-effect-gate"
)

type Service struct {
	Billing interface {
		Payer(owner string) (string, error)
		CheckComputeMinutes(context.Context, string, int64) error
	}
	PurchaseCheck func(context.Context, string, string, string) (bool, error)
	Bootstrap     func(context.Context, time.Time) (string, error)
	Intents       intent.Service
	Meter         meter.Service
	Prices        PriceCatalog
	MoneyCap      MoneyCap
	// Effects defaults to stub when absent. Every production source must have
	// an explicit live setting before provision may cross its mutation boundary.
	Effects   *effectgate.Gate
	Provider  provider.Provider
	Providers *provider.Registry
	Window    time.Duration
	DB        *sql.DB
	Now       func() time.Time
}

func (s Service) Create(ctx context.Context, req intent.Request, amount float64) (intent.Record, provider.Instance, error) {
	return s.create(ctx, req, amount, s.Provider, nil)
}

func (s Service) CreateWithProvider(ctx context.Context, req intent.Request, amount float64, selected provider.Provider) (intent.Record, provider.Instance, error) {
	return s.create(ctx, req, amount, selected, nil)
}

func (s Service) create(ctx context.Context, req intent.Request, amount float64, selected provider.Provider, review *Confirmation) (intent.Record, provider.Instance, error) {
	if selected == nil {
		return intent.Record{}, provider.Instance{}, fmt.Errorf("provider is unavailable")
	}
	if req.Provider != "" && req.Provider != selected.Name() {
		return intent.Record{}, provider.Instance{}, fmt.Errorf("requested provider %q does not match selected provider %q", req.Provider, selected.Name())
	}
	req.Provider = selected.Name()
	// CD3's admitted selection always includes one IPv4 address; carry that
	// exact selection through both the quote and provider request.
	req.Spec.IPv4 = true
	quantity, err := meter.Minutes(amount)
	if err != nil {
		return intent.Record{}, provider.Instance{}, err
	}
	var quote StoredQuote
	if review != nil {
		verified, checkErr := s.Review(ctx, req, review.Seconds)
		if checkErr != nil {
			return intent.Record{}, provider.Instance{}, errors.Join(ErrReviewChanged, checkErr)
		}
		if verified.Digest == "" || verified.Digest != review.Digest {
			return intent.Record{}, provider.Instance{}, errors.Join(ErrReviewChanged, verified.capacityErr)
		}
		quote = verified.Quote
	}
	var deadline time.Time
	if DirectCloud(selected.Name()) {
		if quantity > math.MaxInt64/int64(time.Minute) {
			return intent.Record{}, provider.Instance{}, errors.New("invalid rental duration")
		}
		duration := time.Duration(quantity) * time.Minute
		if review != nil {
			duration = time.Duration(review.Seconds) * time.Second
		}
		now := s.now().UTC()
		deadline = now.Add(duration)
		if raw, exists := req.Spec.Tags["vrooli-expiry"]; exists {
			supplied, parseErr := time.Parse(time.RFC3339Nano, raw)
			if parseErr != nil || !supplied.After(now) || supplied.After(deadline) {
				return intent.Record{}, provider.Instance{}, ErrReviewChanged
			}
			deadline = supplied.UTC()
		}
		// Only these four claims can reach the direct-cloud adapter. The
		// adapter replaces owner and request with the opaque rental binding.
		req.Spec.Tags = map[string]string{"vrooli-managed": "compute-manager", "vrooli-tenant": req.RequestedBy, "vrooli-request": req.IdempotencyKey, "vrooli-expiry": deadline.Format(time.RFC3339Nano)}
	}
	record, err := s.Intents.CreateIntent(ctx, req)
	if err != nil {
		return record, provider.Instance{}, err
	}
	if record.State != intent.StateOpen {
		return record, provider.Instance{}, nil
	}
	if s.DB == nil {
		return record, provider.Instance{}, fmt.Errorf("spend admission unavailable: durable quote store is not configured")
	}
	if selected.Name() == "local-qemu" {
		err = validateLocalQEMUSelection(req.Spec.Region, req.Spec.Size, req.Spec.Profile)
	}
	if err == nil && review == nil {
		quote, err = priceSelection(ctx, s.Prices, selected.Name(), req.Spec.Region, req.Spec.Size, req.IdempotencyKey, req.Spec.IPv4, s.MoneyCap, s.now())
	}
	if err == nil && review == nil && s.Billing != nil && quote.State == "approved" {
		var payer string
		payer, err = s.Billing.Payer(req.RequestedBy)
		quote.PayerBinding = payerBinding(req.RequestedBy, payer)
		if err != nil || quote.PayerBinding == "" {
			err = errors.New("subscription account binding required")
		}
	}
	if err == nil && selected.Name() == akash.Name {
		err = akash.ValidateIntentBinding(quote.PriceProvenanceJSON, record.Spec)
	}
	if err != nil {
		unavailable := StoredQuote{IdempotencyKey: req.IdempotencyKey, Provider: selected.Name(), Region: req.Spec.Region, Size: req.Spec.Size, IPv4: true, Term: "monthly", State: "refused_billing_facts", Reason: err.Error(), SourceVersion: "unavailable", CreatedAt: s.now()}
		if _, storeErr := persistQuote(ctx, s.DB, &unavailable, s.MoneyCap); storeErr != nil {
			err = errors.Join(err, storeErr)
		}
		record.ResolvedAt = s.now().UTC()
		refusalErr := err
		if transitionErr := s.Intents.Transition(ctx, &record, intent.StateRefused); transitionErr != nil {
			refusalErr = errors.Join(refusalErr, fmt.Errorf("record refused intent: %w", transitionErr))
		}
		return record, provider.Instance{}, refusalErr
	}
	if s.Effects == nil || !s.Effects.AllowsMutation(selected.Name()) {
		effect := effectgate.Stub
		if s.Effects != nil {
			effect = s.Effects.ModeFor(selected.Name())
		}
		quote.State = "refused_effect_gate"
		quote.Reason = fmt.Sprintf("source effect gate is %q; provider call is disabled", effect)
	}
	if selected.Name() == akash.Name && quote.State == "approved" {
		funding, ok := selected.(interface {
			CheckBidFunding(context.Context, string) (string, error)
		})
		if !ok {
			quote.State = "refused_readiness"
			quote.Reason = "Akash sandbox funding review is unavailable."
		} else if binding, err := funding.CheckBidFunding(ctx, quote.PriceProvenanceJSON); err != nil || binding == "" {
			quote.State = "refused_readiness"
			quote.Reason = "Confirm the selected Akash sandbox chain, matching signer and wallet metadata before reservation."
		} else {
			// ValidateIntentBinding already verified these exact typed bid facts.
			record.Spec["akash_lease"].(map[string]any)["sandbox_binding"] = binding
		}
	}
	if DirectCloud(selected.Name()) && quote.State == "approved" && review == nil && !s.providerReady(ctx, quote) {
		quote.State = "refused_readiness"
		quote.Reason = "Verify the selected provider account and offer before acquisition."
	}
	// The Bridge key operation can initialize its owner. Do it only on a
	// fresh, approved intent after the effect gate and before any hold or
	// provider create. Nothing from the key operation enters the journal.
	if DirectCloud(selected.Name()) && quote.State == "approved" {
		var invalid error
		var firstBoot string
		if deadline.After(s.now()) && s.Bootstrap != nil {
			boot, cancel := context.WithTimeout(ctx, 10*time.Second)
			firstBoot, invalid = s.Bootstrap(boot, deadline)
			cancel()
		}
		if invalid != nil || strings.TrimSpace(firstBoot) == "" {
			quote.State = "refused_bootstrap"
			quote.Reason = "Bridge onboarding and the shutdown timer must be ready before this rental can start."
		} else {
			req.Spec.UserData = firstBoot
		}
	}
	newQuote, err := persistQuote(ctx, s.DB, &quote, s.MoneyCap)
	if err != nil {
		return record, provider.Instance{}, err
	}
	if !newQuote {
		return record, provider.Instance{}, fmt.Errorf("existing stored quote for idempotency key %q requires reconciliation; provider create was not repeated", req.IdempotencyKey)
	}
	if quote.State != "approved" {
		record.ResolvedAt = s.now().UTC()
		refusalErr := fmt.Errorf("spend refused: %s", quote.Reason)
		if transitionErr := s.Intents.Transition(ctx, &record, intent.StateRefused); transitionErr != nil {
			refusalErr = errors.Join(refusalErr, fmt.Errorf("record refused intent: %w", transitionErr))
		}
		return record, provider.Instance{}, refusalErr
	}
	// Use the intent ledger for both the temporary hold and its replacement.
	s.Meter.DB = s.DB
	if s.Meter.Now == nil {
		s.Meter.Now = s.Now
	}
	ceilingHold, err := s.Meter.AcquireCeilingHold(ctx, req.RequestedBy, amount, s.Window)
	if err != nil {
		record.ResolvedAt = s.now()
		if transitionErr := s.Intents.Transition(ctx, &record, intent.StateRefused); transitionErr != nil {
			err = errors.Join(err, fmt.Errorf("record refused intent: %w", transitionErr))
		}
		return record, provider.Instance{}, err
	}
	defer func() {
		if ceilingHold != "" {
			_ = s.Meter.ReleaseCeilingHold(context.WithoutCancel(ctx), ceilingHold)
		}
	}()
	reservation, err := s.Meter.Reserve(ctx, req.RequestedBy, record.ID, quantity, s.Window)
	if err != nil {
		record.ResolvedAt = s.now()
		refusalErr := fmt.Errorf("capacity refused: %w", err)
		if transitionErr := s.Intents.Transition(ctx, &record, intent.StateRefused); transitionErr != nil {
			refusalErr = errors.Join(refusalErr, fmt.Errorf("record refused intent: %w", transitionErr))
		}
		return record, provider.Instance{}, refusalErr
	}
	record.ReservationID = reservation.ID
	if err := s.Meter.RecordReservation(ctx, ceilingHold, record.ID, reservation, quantity, s.now()); err != nil {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		record.ResolvedAt = s.now()
		transitionErr := s.Intents.Transition(cleanup, &record, intent.StateRefused)
		var releaseErr error
		if reservation.ID != "" {
			releaseErr = s.Meter.Release(cleanup, reservation.ID)
		}
		return record, provider.Instance{}, errors.Join(fmt.Errorf("record reservation: %w", err), transitionErr, releaseErr)
	}
	ceilingHold = ""
	if err := s.Intents.SaveOpen(ctx, record); err != nil {
		err = errors.Join(err, s.ReleaseReservation(context.WithoutCancel(ctx), reservation.ID))
		return record, provider.Instance{}, err
	}
	req.Spec.Tags = withIntentTag(req.Spec.Tags, record.ID)
	// Reserving subscription minutes may outlive the approved price. Check
	// at dispatch, while it is still certain no provider order was sent.
	var created provider.Instance
	if deadline.IsZero() || quote.ExpiresAt.Before(deadline) {
		deadline = quote.ExpiresAt
	}
	if reservation.ExpiresAt.Before(deadline) {
		deadline = reservation.ExpiresAt
	}
	if (DirectCloud(selected.Name()) && !s.currentRentalQuote(ctx, quote)) || !s.now().Before(deadline) {
		err = ErrReviewChanged
	} else {
		created, err = selected.Create(ctx, req.Spec)
	}
	if err != nil {
		if errors.Is(err, provider.ErrCreateResponseLost) {
			return record, provider.Instance{}, err
		}
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		record.ResolvedAt = s.now()
		if transitionErr := s.Intents.Transition(cleanup, &record, intent.StateRefused); transitionErr != nil {
			err = errors.Join(err, fmt.Errorf("record refused intent: %w", transitionErr))
		}
		err = errors.Join(err, s.ReleaseReservation(cleanup, reservation.ID))
		return record, provider.Instance{}, err
	}
	// The provider committed. A disconnected buyer must still be able to
	// recover the original purchase and its reservation.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := s.Intents.Fulfill(ctx, &record, created, s.now()); err != nil {
		return record, created, err
	}
	return record, created, nil
}

func (s Service) providerReady(ctx context.Context, quote StoredQuote) bool {
	if s.PurchaseCheck == nil {
		return false
	}
	ready, err := s.PurchaseCheck(ctx, quote.Provider, quote.Region, quote.Size)
	return err == nil && ready
}

// An account probe, billing status or published price may change during the
// reservation. Compare the same persisted catalogue again before dispatch.
func (s Service) currentRentalQuote(ctx context.Context, approved StoredQuote) bool {
	if !s.providerReady(ctx, approved) {
		return false
	}
	current, err := priceSelection(ctx, s.Prices, approved.Provider, approved.Region, approved.Size, approved.IdempotencyKey, approved.IPv4, s.MoneyCap, s.now())
	if err != nil {
		return false
	}
	current.ID, current.CreatedAt, current.PayerBinding = approved.ID, approved.CreatedAt, approved.PayerBinding
	return current == approved
}

func validateLocalQEMUSelection(region, size, profile string) error {
	if region != "local" {
		return fmt.Errorf("local-qemu requires exact host-local region 'local'")
	}
	if profile != "headless-linux" && profile != "desktop-linux" {
		return fmt.Errorf("local-qemu profile %q is unsupported or missing", profile)
	}
	if size != profile {
		return fmt.Errorf("local-qemu quote size %q must exactly match profile %q", size, profile)
	}
	return nil
}

func (s Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func withIntentTag(tags map[string]string, intentID string) map[string]string {
	result := make(map[string]string, len(tags)+1)
	for key, value := range tags {
		result[key] = value
	}
	result["vrooli-intent-id"] = intentID
	return result
}
