// Package provision coordinates intent, credit and provider operations.
package provision

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"compute-manager/internal/clock"
	"compute-manager/internal/intent"
	"compute-manager/internal/meter"
	"compute-manager/internal/provider"
	"compute-manager/internal/provider/akash"
	"github.com/vrooli/vrooli/packages/provider-effect-gate"
)

type Service struct {
	Billing interface {
		Payer(owner string) (string, error)
		VerifyPayer(context.Context, string) error
	}
	PurchaseCheck func(context.Context, string, string, string) (bool, error)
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

func (s Service) ReleaseReservation(ctx context.Context, id string) error {
	if id == "" {
		return nil
	}
	if err := s.Meter.Release(ctx, id); err != nil {
		return err
	}
	return s.markSettled(ctx, id, "released", 0)
}

func (s Service) FinalizeReservation(ctx context.Context, id string, amount float64) error {
	if id == "" {
		return nil
	}
	// Preserve the subscription ledger's whole-minute settlement policy.
	if _, err := meter.Minutes(amount); err != nil || amount < 1 {
		return errors.New("invalid settlement duration")
	}
	minutes := int64(amount)
	if err := s.Meter.Finalize(ctx, id, float64(minutes)); err != nil {
		return err
	}
	return s.markSettled(ctx, id, "finalized", minutes)
}

func (s Service) markSettled(ctx context.Context, id, state string, minutes int64) error {
	if s.DB == nil {
		return nil
	}
	// A confirmed settlement and its owner-visible usage must survive a
	// disconnect together. Retrying the same hold cannot append a second row.
	persist, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	tx, err := s.DB.BeginTx(persist, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stamp := s.now().UTC().Format(time.RFC3339Nano)
	result, err := tx.ExecContext(persist, `UPDATE reservations SET state=?,settled_at=? WHERE id=? AND state='held'`, state, stamp, id)
	if err != nil {
		return err
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if changed == 1 && state == "finalized" {
		_, err = tx.ExecContext(persist, `INSERT INTO usage_records(id,instance_id,tenant,quantity,started_at,ended_at)
 SELECT 'settlement:'||r.id,i.id,i.tenant,?,i.created_at,
 CASE WHEN i.destroyed_at IN ('','1970-01-01T00:00:00Z') THEN ? ELSE i.destroyed_at END
 FROM reservations r JOIN instances i ON i.id=r.instance_id AND i.reservation_id=r.id
 JOIN instance_intents t ON t.id=r.intent_id AND t.requested_by=i.tenant AND t.provider=i.provider AND t.instance_id=i.provider_instance_id
 WHERE r.id=? AND r.meter_key='compute_minutes' AND i.tenant<>'' AND t.state='fulfilled'`, minutes, stamp, id)
		if err != nil {
			return err
		}
	}
	return tx.Commit()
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
			return intent.Record{}, provider.Instance{}, ErrReviewChanged
		}
		quote = verified.Quote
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
	ceilingHold, err := s.Meter.AcquireCeilingHold(ctx, req.RequestedBy, amount, s.Window)
	if err != nil {
		record.ResolvedAt = clock.System{}.Now().UTC()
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
	reservation, err := s.Meter.Reserve(ctx, req.RequestedBy, float64(quantity), s.Window)
	if err != nil {
		record.ResolvedAt = clock.System{}.Now().UTC()
		refusalErr := fmt.Errorf("capacity refused: %w", err)
		if transitionErr := s.Intents.Transition(ctx, &record, intent.StateRefused); transitionErr != nil {
			refusalErr = errors.Join(refusalErr, fmt.Errorf("record refused intent: %w", transitionErr))
		}
		return record, provider.Instance{}, refusalErr
	}
	record.ReservationID = reservation.ID
	if err := s.Meter.RecordReservation(ctx, ceilingHold, record.ID, reservation.ID, quantity, s.now()); err != nil {
		releaseErr := s.Meter.Release(context.WithoutCancel(ctx), reservation.ID)
		return record, provider.Instance{}, errors.Join(fmt.Errorf("record reservation: %w", err), releaseErr)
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
	deadline := quote.ExpiresAt
	if raw, ok := req.Spec.Tags["vrooli-expiry"]; ok {
		// The handler binds this instant to both bootstrap and cleanup.
		// A malformed deadline cannot authorize a paid create.
		expiry, parseErr := time.Parse(time.RFC3339Nano, raw)
		if parseErr != nil || expiry.Before(deadline) {
			deadline = expiry
		}
	}
	if DirectCloud(req.Provider) && !s.now().Before(deadline) {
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
	record.InstanceID = created.ID
	record.ResolvedAt = clock.System{}.Now().UTC()
	if err := s.Intents.Transition(ctx, &record, intent.StateFulfilled); err != nil {
		return record, created, err
	}
	if s.DB != nil {
		_, _ = s.DB.ExecContext(ctx, `UPDATE reservations SET instance_id=? WHERE id=?`, created.ID, reservation.ID)
	}
	return record, created, nil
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
