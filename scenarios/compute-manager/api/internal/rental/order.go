package rental

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"compute-manager/internal/limit"
	"compute-manager/internal/provider"

	"github.com/google/uuid"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// Another app orders a computer under its own key. It gets a price quote held
// to the approved cap, and it counts toward the month like everything else.

// Cap is the most one order may cost in a month, as a person approved it.
type Cap struct {
	Currency     string
	MonthlyMinor int64
	TaxBasis     string
}

type Order struct {
	Key, Digest, Owner string
	Provider           string
	Purpose            Purpose
	Deployment         string
	Name               string
	Spec               provider.Spec
	Lifetime           time.Duration
}

// Quote is the price one order was decided on.
type Quote struct {
	ID            string    `json:"id"`
	Key           string    `json:"idempotency_key"`
	Provider      string    `json:"provider"`
	OfferID       string    `json:"offer_id"`
	Region        string    `json:"region"`
	Size          string    `json:"size"`
	IPv4          bool      `json:"ipv4"`
	Term          string    `json:"term"`
	Currency      string    `json:"currency"`
	ServerMinor   int64     `json:"server_minor_per_month"`
	IPv4Minor     int64     `json:"ipv4_minor_per_month"`
	MonthlyMinor  int64     `json:"monthly_minor"`
	TaxBasis      string    `json:"tax_basis"`
	SourceURL     string    `json:"source_url"`
	SourceVersion string    `json:"source_version"`
	ObservedAt    time.Time `json:"observed_at"`
	ExpiresAt     time.Time `json:"expires_at"`
	Provenance    string    `json:"price_provenance_json,omitempty"`
	Fingerprint   string    `json:"price_provenance_fingerprint,omitempty"`
	PayerBinding  string    `json:"payer_binding,omitempty"`
	State         string    `json:"state"`
	Reason        string    `json:"reason,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
}

// SpendReceipt is a quote, the cap it was held to, and what came of it.
type SpendReceipt struct {
	Quote
	Cap Cap
	// The rental, once the provider made it.
	RentalID string
	Owner    string
	// open, fulfilled or refused.
	RequestState string
}

const (
	approved = "approved"
	term30   = "monthly"
)

// Place an order, or read what became of it. The provider is asked at most
// once for one key.
func (e *Engine) Order(ctx context.Context, o Order) (*Rental, error) {
	if o.Key == "" || o.Owner == "" || o.Lifetime <= 0 || o.Purpose == ForPerson {
		return nil, invalid("an order needs a key, an owner and a time")
	}
	if op, err := e.operation(ctx, e.DB, `WHERE request_key=?`, o.Key); !errors.Is(err, ErrNotFound) {
		if err != nil {
			return nil, err
		}
		if op.Digest != o.Digest || op.Owner != o.Owner {
			return nil, ErrKeyReused
		}
		return e.follow(ctx, op)
	}
	now := e.now()
	op := &Operation{ID: uuid.NewString(), RequestKey: o.Key, Digest: o.Digest, Owner: o.Owner, AskedBy: o.Owner, Kind: "rent", Change: &rentalv1.Change{}, State: rentalv1.OperationState_OPERATION_STATE_WORKING, Steps: plan(stepCreate)}
	quote, r, err := e.quote(ctx, o)
	if err != nil {
		var refusal *Refusal
		if !errors.As(err, &refusal) {
			return nil, err
		}
		return nil, e.refuseOrder(ctx, op, quote, refusal)
	}
	p := &proposal{actor: Actor{Owner: o.Owner, Service: true}, change: op.Change, kind: op.Kind, state: op.State, steps: op.Steps, rentals: []*Rental{r}, atMost: r.AtMost}
	p.edit.Put = []limit.Commitment{r.commitment()}
	quote.CreatedAt = now
	p.also = func(tx txn) error { return e.saveQuote(ctx, tx, quote) }
	if _, err := e.enact(ctx, p, op); err != nil {
		var refusal *Refusal
		if !errors.As(err, &refusal) {
			return nil, err
		}
		quote.State, quote.Reason = "refused_over_limit", refusal.Reason
		return nil, e.refuseOrder(ctx, op, quote, refusal)
	}
	return e.follow(ctx, op)
}

// follow moves an order on and says where it is.
func (e *Engine) follow(ctx context.Context, op *Operation) (*Rental, error) {
	if op.RentalID == "" {
		return nil, &Refusal{Why: op.Why}
	}
	if err := e.work(ctx, op.RentalID); err != nil {
		return nil, err
	}
	r, err := e.load(ctx, e.DB, op.RentalID)
	if err == nil && r.State == NeverStarted {
		return nil, &Refusal{Why: Why{Code: r.FailureCode, Reason: r.Failure}}
	}
	return r, err
}

// quote prices an order and holds it to every condition but the month, which
// is checked where the order is written down.
func (e *Engine) quote(ctx context.Context, o Order) (*Quote, *Rental, error) {
	now := e.now()
	q := &Quote{Key: o.Key, Provider: o.Provider, Region: o.Spec.Region, Size: o.Spec.Size, IPv4: true, Term: term30, State: "refused_billing_facts", SourceVersion: "unavailable", CreatedAt: now}
	refuse := func(state, reason string) (*Quote, *Rental, error) {
		q.State, q.Reason = state, reason
		return q, nil, &Refusal{Why: Why{Reason: reason}}
	}
	from, err := e.provider(o.Provider)
	if err != nil {
		return refuse(q.State, "This provider is not known here.")
	}
	_, sells := from.(provider.OfferSource)
	if sells && o.Purpose == ForService {
		return refuse(q.State, "Rent this through RentalService, where a person sees the price first.")
	}
	if e.Prices == nil {
		return refuse(q.State, "No price list is set up.")
	}
	fact, err := e.Prices.LookupPrice(ctx, o.Provider, o.Spec.Region, o.Spec.Size, true)
	if err != nil {
		return refuse(q.State, "No price is known: "+because(err).Reason)
	}
	q.OfferID, q.Currency, q.ServerMinor, q.IPv4Minor, q.TaxBasis = fact.OfferID, fact.Currency, fact.ServerMinor, fact.IPv4Minor, fact.TaxBasis
	q.SourceURL, q.SourceVersion, q.ObservedAt, q.ExpiresAt = fact.SourceURL, fact.SourceVersion, fact.ObservedAt.UTC(), fact.ExpiresAt.UTC()
	q.Provenance, q.Fingerprint = fact.ProvenanceJSON, fact.ProvenanceFingerprint
	q.MonthlyMinor = fact.ServerMinor + fact.IPv4Minor
	switch {
	case fact.Provider != o.Provider || fact.Region != o.Spec.Region || fact.Size != o.Spec.Size || fact.OfferID == "" || fact.SourceURL == "" || fact.SourceVersion == "" || fact.ServerMinor < 0 || fact.IPv4Minor < 0 || q.MonthlyMinor < fact.ServerMinor:
		return refuse(q.State, "The price list does not answer for exactly this order.")
	case fact.ObservedAt.IsZero() || fact.ObservedAt.After(now) || !now.Before(fact.ExpiresAt):
		return refuse(q.State, "The price is too old.")
	case fact.Currency != e.OrderCap.Currency || fact.TaxBasis != e.OrderCap.TaxBasis || e.OrderCap.MonthlyMinor <= 0:
		return refuse(q.State, "The approved cap is in another currency or tax basis.")
	case q.MonthlyMinor > e.OrderCap.MonthlyMinor:
		return refuse("refused_over_cap", fmt.Sprintf("monthly quote %s %d exceeds cap %d", fact.Currency, q.MonthlyMinor, e.OrderCap.MonthlyMinor))
	case !e.allowsMutation(o.Provider):
		return refuse("refused_effect_gate", "Changes at this provider are switched off.")
	}
	free := q.MonthlyMinor == 0
	payer := sharedv1.Payer_PAYER_OWN_ACCOUNT
	if !free {
		account, err := e.account(ctx, o.Provider)
		if err != nil {
			return nil, nil, err
		}
		if refusal := account.mayRent(); refusal != nil {
			return refuse("refused_readiness", refusal.Reason)
		}
		payer = account.Payer
	}
	spec := o.Spec
	spec.IPv4 = true
	if !free && !sells {
		return refuse("refused_readiness", "This provider has no way to check an order before it is placed.")
	}
	if sells {
		if e.Ready == nil {
			return refuse("refused_readiness", "The provider account cannot be checked.")
		}
		if ready, err := e.Ready(ctx, o.Provider, o.Spec.Region, o.Spec.Size); err != nil || !ready {
			return refuse("refused_readiness", "Verify the provider account and this offer first.")
		}
	}
	facts := from.Facts()
	price := limit.Price{Currency: q.Currency, Free: true}
	if !free {
		if price, err = limit.PriceOf(nil, limit.Money(q.Currency, q.MonthlyMinor*10_000), facts.RoundingUnit, facts.MinimumBillable); err != nil {
			return refuse(q.State, "The price cannot be used.")
		}
	}
	r := e.newRental(Actor{Owner: o.Owner}, o.Provider, provider.Offer{Region: spec.Region, Size: spec.Size}, price, payer, now)
	r.Purpose, r.Deployment, r.Name, r.RequestKey, r.Spec = o.Purpose, o.Deployment, o.Name, o.Key, spec
	if spec.Image != "" {
		r.Image = spec.Image
	}
	end := now.Add(o.Lifetime)
	term{about: end, latest: end}.on(r)
	if payer == sharedv1.Payer_PAYER_VROOLI_CREDIT {
		if e.Credits == nil {
			return refuse("refused_billing_facts", "Vrooli credit is not set up here.")
		}
		who, err := e.Credits.Payer(o.Owner)
		if err != nil || who == "" {
			return refuse("refused_billing_facts", "Link the account whose credit pays for this.")
		}
		sum := sha256.Sum256([]byte("compute-payer-v1\x00" + o.Owner + "\x00" + who))
		q.PayerBinding = hex.EncodeToString(sum[:])
	}
	q.State, q.Reason = approved, ""
	return q, r, nil
}

func (e *Engine) refuseOrder(ctx context.Context, op *Operation, q *Quote, refusal *Refusal) error {
	op.State, op.Why, op.RentalID, op.Steps = rentalv1.OperationState_OPERATION_STATE_REFUSED, refusal.Why, "", nil
	err := e.write(ctx, func(tx txn) error {
		if err := e.saveQuote(ctx, tx, q); err != nil {
			return err
		}
		return e.saveOperation(ctx, tx, op)
	})
	if err != nil {
		return err
	}
	return refusal
}

func (e *Engine) saveQuote(ctx context.Context, tx txn, q *Quote) error {
	q.ID = uuid.NewString()
	raw, err := json.Marshal(q)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO spend_quotes (id,idempotency_key,provider,offer_id,region,size,ipv4,term,currency,server_minor,ipv4_minor,monthly_minor,tax_basis,source_url,source_version,observed_at,expires_at,state,reason,quote_json,created_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		q.ID, q.Key, q.Provider, q.OfferID, q.Region, q.Size, q.IPv4, q.Term, q.Currency, q.ServerMinor, q.IPv4Minor, q.MonthlyMinor, q.TaxBasis, q.SourceURL, q.SourceVersion, stamp(q.ObservedAt), stamp(q.ExpiresAt), q.State, q.Reason, string(raw), stamp(q.CreatedAt)); err != nil {
		return fmt.Errorf("save quote: %w", err)
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO spend_admissions (idempotency_key,quote_id,cap_currency,cap_monthly_minor,cap_tax_basis,decision,reason,created_at) VALUES (?,?,?,?,?,?,?,?)`,
		q.Key, q.ID, e.OrderCap.Currency, e.OrderCap.MonthlyMinor, e.OrderCap.TaxBasis, q.State, q.Reason, stamp(q.CreatedAt))
	return err
}

// Spend reads the decision about one order.
func (e *Engine) Spend(ctx context.Context, key string) (SpendReceipt, error) {
	var out SpendReceipt
	var raw, decision, reason string
	err := e.DB.QueryRowContext(ctx, `SELECT q.quote_json,a.cap_currency,a.cap_monthly_minor,a.cap_tax_basis,a.decision,a.reason FROM spend_quotes q JOIN spend_admissions a ON a.idempotency_key=q.idempotency_key AND a.quote_id=q.id WHERE q.idempotency_key=?`, key).
		Scan(&raw, &out.Cap.Currency, &out.Cap.MonthlyMinor, &out.Cap.TaxBasis, &decision, &reason)
	if errors.Is(err, sql.ErrNoRows) {
		return out, ErrNotFound
	}
	if err != nil {
		return out, err
	}
	if err := json.Unmarshal([]byte(raw), &out.Quote); err != nil || out.Key != key || out.State != decision || out.Reason != reason {
		return out, errors.New("the stored quote and the decision do not match")
	}
	op, err := e.operation(ctx, e.DB, `WHERE request_key=?`, key)
	if err != nil {
		return out, err
	}
	out.Owner, out.RequestState = op.Owner, "open"
	if op.RentalID == "" {
		out.RequestState = "refused"
		return out, nil
	}
	r, err := e.load(ctx, e.DB, op.RentalID)
	if err != nil {
		return out, err
	}
	switch {
	case r.ServerID != "":
		out.RentalID, out.RequestState = r.ID, "fulfilled"
	case r.State == NeverStarted:
		out.RequestState = "refused"
	}
	return out, nil
}

// PayerReference names the paying account without showing it.
func (q Quote) PayerReference() string {
	if len(q.PayerBinding) != sha256.Size*2 {
		return ""
	}
	return q.PayerBinding[:12]
}

// OrderOperation reads an order, an end or a renewal by the key the other app
// chose.
func (e *Engine) OrderOperation(ctx context.Context, key string) (*Operation, error) {
	return e.operation(ctx, e.DB, `WHERE request_key=?`, key)
}

// EndByKey ends a rental once for one key, and moves the end on as far as it
// goes now.
func (e *Engine) EndByKey(ctx context.Context, actor Actor, key, rentalID string) (*Operation, *Rental, error) {
	digest := newID("end", rentalID)
	r, err := e.Rental(ctx, actor, rentalID)
	if err != nil {
		return nil, nil, err
	}
	op, err := e.operation(ctx, e.DB, `WHERE request_key=?`, key)
	if errors.Is(err, ErrNotFound) {
		op, err = e.endOnce(ctx, actor, key, digest, r)
	}
	if err != nil {
		return nil, nil, err
	}
	if op.Digest != digest {
		return nil, nil, ErrKeyReused
	}
	if op.Open() {
		if err := e.work(ctx, rentalID); err != nil {
			return nil, nil, err
		}
	}
	if op, err = e.operation(ctx, e.DB, `WHERE id=?`, op.ID); err != nil {
		return nil, nil, err
	}
	r, err = e.load(ctx, e.DB, rentalID)
	return op, r, err
}

func (e *Engine) endOnce(ctx context.Context, actor Actor, key, digest string, r *Rental) (*Operation, error) {
	c := &rentalv1.Change{ComputerId: r.ComputerID(), Action: &rentalv1.Change_EndNow{EndNow: &rentalv1.EndNow{}}}
	for range 4 {
		op := &Operation{ID: uuid.NewString(), RequestKey: key, Digest: digest, Change: c}
		p, err := e.propose(ctx, actor, c, 0)
		if err != nil {
			return nil, err
		}
		r = p.subject()
		switch r.State {
		case Ended:
			p = &proposal{actor: actor, kind: "end_now", state: rentalv1.OperationState_OPERATION_STATE_DONE, steps: plan(), rentals: []*Rental{r}}
		case StillCharging, Ending:
			if p.refusal != nil {
				// It is ending already. This key follows the same end.
				p = &proposal{actor: actor, kind: "end_now", state: rentalv1.OperationState_OPERATION_STATE_WORKING, steps: plan(stepAskProvider, stepConfirmGone), rentals: []*Rental{r}}
			}
		}
		done, err := e.enact(ctx, p, op)
		if errors.Is(err, errChanged) {
			continue
		}
		return done, err
	}
	return nil, errChanged
}

// Renewal is another app asking for a later end, bound to the quote it holds.
type Renewal struct {
	Key, Owner, RentalID, Provider, ServerID string
	Prior, Requested                         time.Time
	SpendKey, Fingerprint                    string
	State, Reason                            string
	CreatedAt, UpdatedAt                     time.Time
}

// Renew moves a deployment's end later. It passes the month like any other
// change, and the order's own cap again at today's price.
func (e *Engine) Renew(ctx context.Context, want Renewal) (Renewal, error) {
	if old, err := e.RenewalByKey(ctx, want.Key); !errors.Is(err, ErrNotFound) {
		if err == nil && (old.RentalID != want.RentalID || old.Owner != want.Owner || !old.Requested.Equal(want.Requested) || old.Fingerprint != want.Fingerprint) {
			return Renewal{}, ErrKeyReused
		}
		return old, err
	}
	actor := Actor{Owner: want.Owner, Service: true}
	r, err := e.Rental(ctx, actor, want.RentalID)
	if err != nil {
		return Renewal{}, err
	}
	want.Provider, want.ServerID, want.Prior, want.SpendKey = r.Provider, r.ServerID, r.EndsAt, r.RequestKey
	want.CreatedAt = e.now()
	record := func(tx txn) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO renewal_operations(idempotency_key,owner,instance_id,provider,provider_instance_id,prior_expires_at,requested_until,spend_idempotency_key,quote_fingerprint,state,reason,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			want.Key, want.Owner, want.RentalID, want.Provider, want.ServerID, stamp(want.Prior), stamp(want.Requested), want.SpendKey, want.Fingerprint, want.State, want.Reason, stamp(want.CreatedAt), stamp(want.CreatedAt))
		return err
	}
	refused := func(reason string) (Renewal, error) {
		want.State, want.Reason, want.UpdatedAt = "refused", reason, want.CreatedAt
		return want, e.write(ctx, record)
	}
	if fact, err := e.Prices.LookupPrice(ctx, r.Provider, r.Region, r.Size, true); err != nil {
		return refused("Today's price is not known, so the end stays as it is.")
	} else if fact.Currency != e.OrderCap.Currency || fact.TaxBasis != e.OrderCap.TaxBasis || fact.ServerMinor+fact.IPv4Minor > e.OrderCap.MonthlyMinor {
		return refused("Today's price is above the approved cap for one order.")
	}
	want.State, want.Reason = "pending", "Waiting for the new end to count."
	c := &rentalv1.Change{ComputerId: r.ComputerID(), Action: &rentalv1.Change_ChangeEnd{ChangeEnd: &rentalv1.ChangeEnd{EndsAt: timestamppb.New(want.Requested)}}}
	for range 4 {
		p, err := e.propose(ctx, actor, c, 0)
		if err != nil {
			return Renewal{}, err
		}
		op := &Operation{ID: uuid.NewString(), RequestKey: "renewal:" + want.Key, Change: c}
		p.also = record
		_, err = e.enact(ctx, p, op)
		var refusal *Refusal
		switch {
		case errors.Is(err, errChanged):
			continue
		case errors.As(err, &refusal):
			return refused(refusal.Reason)
		case err != nil:
			return Renewal{}, err
		}
		return e.RenewalByKey(ctx, want.Key)
	}
	return Renewal{}, errChanged
}

// RenewalByKey reads a renewal. Its operation says how it went.
func (e *Engine) RenewalByKey(ctx context.Context, key string) (Renewal, error) {
	var r Renewal
	var prior, requested, created, updated string
	err := e.DB.QueryRowContext(ctx, `SELECT idempotency_key,owner,instance_id,provider,provider_instance_id,prior_expires_at,requested_until,spend_idempotency_key,quote_fingerprint,state,reason,created_at,updated_at FROM renewal_operations WHERE idempotency_key=?`, key).
		Scan(&r.Key, &r.Owner, &r.RentalID, &r.Provider, &r.ServerID, &prior, &requested, &r.SpendKey, &r.Fingerprint, &r.State, &r.Reason, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrNotFound
	}
	if err != nil {
		return r, err
	}
	r.Prior, r.Requested, r.CreatedAt, r.UpdatedAt = parse(prior), parse(requested), parse(created), parse(updated)
	op, err := e.operation(ctx, e.DB, `WHERE request_key=?`, "renewal:"+key)
	if errors.Is(err, ErrNotFound) {
		return r, nil
	}
	if err != nil {
		return r, err
	}
	switch op.State {
	case rentalv1.OperationState_OPERATION_STATE_DONE:
		r.State, r.Reason, r.UpdatedAt = "renewed", "The new end counts.", op.UpdatedAt
	case rentalv1.OperationState_OPERATION_STATE_REFUSED:
		r.State, r.Reason, r.UpdatedAt = "refused", op.Reason, op.UpdatedAt
	}
	return r, nil
}
