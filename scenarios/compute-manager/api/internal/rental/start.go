package rental

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"compute-manager/internal/limit"
	"compute-manager/internal/provider"

	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
)

// journal is the open operations a step of one rental belongs to.
type journal []*Operation

func (e *Engine) journal(ctx context.Context, r *Rental) (journal, error) {
	mover := r.ID
	if r.MovedFrom != "" {
		mover = r.MovedFrom
	}
	return e.operations(ctx, e.DB, `WHERE (rental_id=? OR (rental_id=? AND kind='move_to_smaller')) AND `+openOperation+` AND state<>2 ORDER BY created_at,id`, r.ID, mover)
}

// mark moves one step, and finishes an operation whose steps are all done.
func (j journal) mark(kind, state string, why Why, at time.Time) {
	for _, op := range j {
		if !op.has(kind) {
			continue
		}
		op.mark(kind, state, why, at)
		switch {
		case !slices.ContainsFunc(op.Steps, func(s Step) bool { return s.State != stepDone && s.State != stepSkipped }):
			op.State, op.Why = rentalv1.OperationState_OPERATION_STATE_DONE, Why{}
			if state == stepSkipped {
				op.Why = why
			}
		case state == stepFailed:
			op.State, op.Why = rentalv1.OperationState_OPERATION_STATE_RETRYING, why
		default:
			op.State, op.Why = rentalv1.OperationState_OPERATION_STATE_WORKING, why
		}
	}
}

// refuse ends the operations of these kinds, or all of them.
func (j journal) refuse(why Why, next *rentalv1.Offer, kinds ...string) {
	for _, op := range j {
		if op.Open() && (len(kinds) == 0 || slices.Contains(kinds, op.Kind)) {
			op.State, op.Why, op.NextBest = rentalv1.OperationState_OPERATION_STATE_REFUSED, why, next
		}
	}
}

// begin starts a held rental when its time has come.
func (e *Engine) begin(ctx context.Context, r *Rental) error {
	now := e.now()
	j, err := e.journal(ctx, r)
	if err != nil {
		return err
	}
	if now.After(r.StartsAt.Add(startGrace)) || !r.Kept && !r.EndsAt.After(now) {
		return e.neverStarted(ctx, r, j, whyWasOffAtStart, nil)
	}
	if r.MovedFrom != "" {
		if old, err := e.load(ctx, e.DB, r.MovedFrom); err != nil || !old.State.Running() {
			return e.neverStarted(ctx, r, j, whyReplacedNotOn, nil)
		}
	}
	account, err := e.account(ctx, r.Provider)
	if err != nil {
		return err
	}
	if refusal := account.mayRent(); refusal != nil {
		return e.neverStarted(ctx, r, j, refusal.Why, nil)
	}
	r.State = Starting
	for _, op := range j {
		op.State = rentalv1.OperationState_OPERATION_STATE_WORKING
	}
	return e.commit(ctx, r, change{ops: j})
}

// create asks the provider for the server, once. Everything after a lost
// reply only looks for the server that carries this rental's mark.
func (e *Engine) create(ctx context.Context, r *Rental) error {
	now := e.now()
	from, err := e.provider(r.Provider)
	if err != nil {
		return err
	}
	j, err := e.journal(ctx, r)
	if err != nil {
		return err
	}
	if !r.AskedAt.IsZero() {
		return e.lookFor(ctx, r, j, from)
	}
	if !r.Kept && !r.EndsAt.After(now) {
		return e.neverStarted(ctx, r, j, whyEndBeforeStart, nil)
	}
	if now.After(r.StartsAt.Add(startGrace)) {
		return e.neverStarted(ctx, r, j, whyNotInTime, nil)
	}
	if !e.allowsMutation(r.Provider) {
		return e.neverStarted(ctx, r, j, whyChangesOff, nil)
	}
	spec, err := e.order(ctx, r, from)
	if err != nil {
		var refusal *Refusal
		if errors.As(err, &refusal) {
			return e.neverStarted(ctx, r, j, refusal.Why, nil)
		}
		return err
	}
	if err := e.reserveCredit(ctx, r); err != nil {
		var refusal *Refusal
		if errors.As(err, &refusal) {
			return e.neverStarted(ctx, r, j, refusal.Why, nil)
		}
		return err
	}
	account := e.accountName(ctx, from)
	if why, err := e.priceStands(ctx, r, from); err != nil {
		return err
	} else if why.Reason != "" {
		return e.neverStarted(ctx, r, j, why, e.nextBest(ctx, r))
	}
	r.AskedAt, r.Account = now, account
	r.Mark = provider.RentalBinding(r.runID(), spec.Tags["vrooli-tenant"], spec.Tags["vrooli-request"])
	j.mark(stepCreate, stepWorking, Why{}, now)
	// The record is written first. If this process dies in the next line, the
	// server is found by its mark.
	if err := e.commit(ctx, r, change{ops: j}); err != nil {
		return err
	}
	server, err := from.Create(ctx, spec)
	if err == nil && server.ID != "" {
		return e.started(ctx, r, j, server)
	}
	if definite(err) {
		why, next := whyProviderRefused.said(because(err).Reason), (*rentalv1.Offer)(nil)
		switch {
		case errors.Is(err, provider.ErrSoldOut):
			why, next = whySoldOut, e.nextBest(ctx, r)
		case errors.Is(err, provider.ErrOnboardingKey):
			why = whyOnboardingKey
		case errors.Is(err, provider.ErrKeyRefused):
			why = whyKeyTurnedDown
		}
		return e.neverStarted(ctx, r, j, why, next)
	}
	return nil
}

var errNoPrice = errors.New("today's price is not known")

// priceStands reads price and stock at the provider once more, as the last
// thing before the order and under this rental's lock. A person agrees to a
// price, not to whatever it costs by then. When it cannot be read, nothing is
// ordered, and the next look tries again.
func (e *Engine) priceStands(ctx context.Context, r *Rental, from provider.Provider) (why Why, err error) {
	if r.Price.Free {
		return why, nil
	}
	if _, ok := from.(provider.OfferSource); !ok {
		return whyNoPrice, nil
	}
	offer, err := e.findOffer(ctx, r.Provider, r.Region, r.Size, 0)
	if errors.Is(err, provider.ErrSoldOut) || err == nil && offer.Available != nil && !*offer.Available {
		return whySoldOut, nil
	}
	if err != nil {
		return why, fmt.Errorf("%w: %w", errNoPrice, err)
	}
	price, err := priceOf(from, offer)
	if r.Price.HourlyMicros == 0 {
		// A deployment's order is agreed to by the month.
		price.HourlyMicros = 0
	}
	if err != nil || price.Above(r.Price) {
		return whyPriceWentUp, nil
	}
	return why, nil
}

// definite reports an answer that proves nothing was made. Anything else may
// have left a server behind.
func definite(err error) bool {
	if err == nil || errors.Is(err, provider.ErrCreateResponseLost) {
		return false
	}
	var refused *provider.Refusal
	return errors.Is(err, provider.ErrSoldOut) || errors.Is(err, provider.ErrKeyRefused) || errors.As(err, &refused) && refused.Status < 500
}

// order is the exact request a provider gets.
func (e *Engine) order(ctx context.Context, r *Rental, from provider.Provider) (provider.Spec, error) {
	spec := r.Spec
	spec.Tags = map[string]string{}
	for k, v := range r.Spec.Tags {
		spec.Tags[k] = v
	}
	spec.Tags[provider.MarkManaged] = "compute-manager"
	spec.Tags[provider.MarkIntent] = r.runID()
	spec.Tags["vrooli-tenant"] = r.Owner
	spec.Tags["vrooli-request"] = r.RequestKey
	spec.EndAt, spec.SpendAtMost = r.EndsAt, r.AtMost
	if !r.Kept {
		spec.Tags["vrooli-expiry"] = stamp(r.EndsAt)
	}
	if r.Saved != nil && r.Saved.Ready {
		spec.Image = r.Saved.ID
	}
	// A computer nobody can reach would only cost money.
	if e.joins(r) || r.Purpose == ForDeployment {
		if e.Bridge == nil {
			return spec, &Refusal{rentalv1.Gate_GATE_CANNOT, whyBridgeNotSetUp}
		}
		// Asked again here: a start may be hours after the press.
		if e.joins(r) && !e.Bridge.JoinsRented(ctx) {
			return spec, &Refusal{rentalv1.Gate_GATE_CANNOT, whyBridgeCannotJoin}
		}
		script, err := e.Bridge.FirstBoot(ctx)
		if err != nil {
			return spec, fmt.Errorf("prepare first start: %w", err)
		}
		// The provider is told Bridge's onboarding key, so the server accepts
		// Bridge from its first boot. The script is still sent for providers
		// that only run user data, but it is no longer what the join relies on.
		key, err := e.Bridge.OnboardingKey(ctx)
		if err != nil {
			return spec, fmt.Errorf("read the onboarding key: %w", err)
		}
		spec.UserData, spec.SSHAuthorizedKey = script, key
	}
	return spec, nil
}

// accountName asks which account the key opens. It is written down with the
// rental, so another account's "not found" is never taken for "gone".
func (e *Engine) accountName(ctx context.Context, from provider.Provider) string {
	prober, ok := from.(provider.KeyProber)
	if !ok {
		return ""
	}
	powers, err := prober.ProbeKey(ctx)
	if err != nil {
		return ""
	}
	return powers.Account
}

func (e *Engine) lookFor(ctx context.Context, r *Rental, j journal, from provider.Provider) error {
	found, err := e.marked(ctx, r, from)
	if err != nil {
		return err
	}
	if len(found) == 0 {
		if e.now().Before(r.AskedAt.Add(lostAfter)) {
			// Said once, and not written again at every look.
			why := lookedFor("the computer", r.AskedAt)
			if !slices.ContainsFunc(j, func(op *Operation) bool { return op.has(stepCreate) && op.Why != why }) {
				return nil
			}
			j.mark(stepCreate, stepWorking, why, e.now())
			return e.commit(ctx, r, change{ops: j})
		}
		return e.neverStarted(ctx, r, j, whyReplyLost, e.nextBest(ctx, r))
	}
	// More than one would mean the provider made it twice. All of them are
	// written down, so all of them end.
	for _, extra := range found[1:] {
		r.Resources = append(r.Resources, own(provider.ResourceServer, extra.ID))
	}
	return e.started(ctx, r, j, found[0])
}

// marked finds this rental's servers by the mark alone.
func (e *Engine) marked(ctx context.Context, r *Rental, from provider.Provider) ([]provider.Instance, error) {
	if exact, ok := from.(provider.IntentRecoveryProvider); ok {
		server, found, err := exact.RecoverIntent(ctx, provider.IntentRecoveryRequest{IntentID: r.runID(), IdempotencyKey: r.RequestKey, Provider: r.Provider, Facts: r.Spec.Tags})
		if err != nil || !found {
			return nil, err
		}
		return []provider.Instance{server}, nil
	}
	servers, err := from.List(ctx)
	if err != nil {
		return nil, err
	}
	servers = slices.DeleteFunc(servers, func(s provider.Instance) bool {
		return s.ID == "" || s.Tags[provider.MarkIntent] != r.runID() || s.Tags[provider.MarkBinding] != "" && s.Tags[provider.MarkBinding] != r.Mark
	})
	slices.SortFunc(servers, func(a, b provider.Instance) int { return a.CreatedAt.Compare(b.CreatedAt) })
	return servers, nil
}

// started writes down the server the provider gave.
func (e *Engine) started(ctx context.Context, r *Rental, j journal, server provider.Instance) error {
	now := e.now()
	if server.Address == "" {
		// Some clouds answer a create before the address is known, and the join
		// needs a host to reach. Read it back at once, and until it arrives the
		// next looks come at retryEvery rather than at seenEvery (see tend).
		if from, err := e.provider(r.Provider); err == nil {
			if got, err := from.Describe(ctx, server.ID); err == nil && got.Address != "" {
				server.Address = got.Address
			}
		}
	}
	r.ServerID, r.Address, r.SeenAt = server.ID, server.Address, now
	r.ToldEnd = r.EndsAt
	if server.SSHUser != "" {
		r.Spec.SSHUser = server.SSHUser
	}
	if server.SSHPort != 0 {
		r.Spec.SSHPort = server.SSHPort
	}
	r.StartedAt = now
	if at := server.CreatedAt.UTC(); at.After(r.AskedAt.Add(-time.Minute)) && at.Before(now) {
		// Providers tell the time in whole seconds. It never started before it
		// was asked for, and a second too early would count a whole hour more.
		r.StartedAt = latest(r.AskedAt, at)
	}
	r.Resources = append(r.Resources, own(provider.ResourceServer, server.ID))
	for _, res := range server.Made {
		if r.owns(res) == nil {
			r.Resources = append(r.Resources, Owned{Resource: res})
		}
	}
	r.State = On
	j.mark(stepCreate, stepDone, Why{}, now)
	if !e.joins(r) {
		j.mark(stepJoin, stepDone, Why{}, now)
	} else {
		j.mark(stepJoin, stepWorking, Why{}, now)
	}
	// What came with it is listed at once. A failure is tried again later.
	_ = e.learnResources(ctx, r)
	return e.commit(ctx, r, change{edit: limit.Edit{Put: []limit.Commitment{r.commitment()}}, listed: true, ops: j})
}

func (e *Engine) learnResources(ctx context.Context, r *Rental) error {
	if r.ResourcesKnown {
		return nil
	}
	from, err := e.provider(r.Provider)
	if err != nil {
		return err
	}
	owner, ok := from.(provider.ResourceOwner)
	if !ok {
		r.ResourcesKnown = true
		return nil
	}
	given, err := owner.ResourcesOf(ctx, r.ServerID)
	if err != nil {
		return err
	}
	for _, res := range given {
		if r.owns(res) == nil {
			r.Resources = append(r.Resources, Owned{Resource: res})
		}
	}
	r.ResourcesKnown = true
	return nil
}

// neverStarted closes a rental the provider never made. Nothing was charged,
// so nothing stays promised. A parked computer is still parked.
func (e *Engine) neverStarted(ctx context.Context, r *Rental, j journal, why Why, next *rentalv1.Offer) error {
	r.failed(why)
	r.Pending = nil
	edit := limit.Edit{Drop: []string{r.runID()}}
	listed := !r.Kept
	switch {
	case r.State == Returning:
		r.State, r.Kept, r.EndsAt = Parked, true, time.Time{}
	default:
		r.State, r.EndedAt = NeverStarted, e.now()
		r.EndedBy, r.Cost, r.Basis = "", limit.Money(r.Price.Currency, r.EarlierMicros), sharedv1.Basis_BASIS_OUR_COUNT
	}
	j.refuse(why, next)
	return e.commit(ctx, r, change{edit: edit, listed: listed, ops: j})
}

// confirmLater lets a later end count, or puts the old one back. Until then
// the old end stands, here and at the watcher.
func (e *Engine) confirmLater(ctx context.Context, r *Rental) error {
	j, err := e.journal(ctx, r)
	if err != nil {
		return err
	}
	p := *r.Pending
	now := e.now()
	refuse := func(why Why) error {
		r.Pending = nil
		for _, op := range j {
			if op.ID == p.OperationID {
				op.mark(stepTellWatcher, stepFailed, why, now)
				op.State, op.Why = rentalv1.OperationState_OPERATION_STATE_REFUSED, why
			}
		}
		return e.commit(ctx, r, change{edit: limit.Edit{Put: []limit.Commitment{r.commitment()}}, listed: true, ops: j})
	}
	if !r.State.Running() && r.State != Starting && r.State != Returning {
		return refuse(whyEnding)
	}
	if e.watching(ctx).Chosen {
		confirmed, err := e.Watch.Changed(ctx)
		if err != nil || !confirmed {
			return refuse(whyWatcherSilent)
		}
	}
	if err := e.tellEnd(ctx, r, p.EndsAt); err != nil {
		return refuse(whyLaterEndRefused)
	}
	r.Pending = nil
	term{about: p.AboutEndAt, latest: p.EndsAt, kept: p.Kept}.on(r)
	r.ToldEnd = r.EndsAt
	if p.State != "" {
		r.State, r.Then = p.State, p.Then
	}
	for _, op := range j {
		if op.ID == p.OperationID {
			journal{op}.mark(stepTellWatcher, stepDone, Why{}, now)
		}
	}
	return e.commit(ctx, r, change{edit: limit.Edit{Put: []limit.Commitment{r.commitment()}}, ops: j})
}

// tellEnd passes an end on to a provider that ends rentals by itself.
func (e *Engine) tellEnd(ctx context.Context, r *Rental, at time.Time) error {
	from, err := e.provider(r.Provider)
	if err != nil || r.ServerID == "" {
		return err
	}
	if ender, ok := from.(provider.SelfEnder); ok && !at.Equal(r.ToldEnd) {
		return ender.EndAt(ctx, r.ServerID, at)
	}
	return nil
}

// nextBest is the cheapest other offer that is at least as big.
func (e *Engine) nextBest(ctx context.Context, r *Rental) *rentalv1.Offer {
	need := &rentalv1.Need{Cores: r.Offer.Cores, MemoryBytes: r.Offer.MemoryBytes, GpuMemoryBytes: r.Offer.GPUMemoryBytes}
	list, err := e.ListOffers(ctx, OfferQuery{Need: need, Duration: max(time.Hour, r.EndsAt.Sub(r.StartsAt)), Keep: r.Kept})
	if err != nil {
		return nil
	}
	for _, o := range list.Offers {
		same := o.ProviderId == r.Provider && o.Region == r.Region && o.Size == r.Size
		if !same && o.Gate == rentalv1.Gate_GATE_UNSPECIFIED && o.Stock != rentalv1.Stock_STOCK_SOLD_OUT {
			return o
		}
	}
	return nil
}
