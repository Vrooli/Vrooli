package rental

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"compute-manager/internal/limit"

	"github.com/google/uuid"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// A repeating task rents a computer each round, often while nobody is there.
// The person's yes is kept here, one held operation for each round they were
// shown: this kind of computer, at this time, for at most this much. Nothing
// else is ever rented on it. The operation holds its money until its time
// comes, and then becomes the rental in the same transaction.

// Round makes an operation one of the later rounds of a repeating task.
type Round struct {
	// Approval is the operation of the rent a person agreed to.
	Approval string    `json:"approval"`
	At       time.Time `json:"at"`
	About    int64     `json:"about_micros"`
	// Setup is how much earlier its computer starts, to be ready then.
	Setup time.Duration `json:"setup,omitempty"`
}

const (
	// askAhead is how long before the month ends a person is asked about the
	// next one.
	askAhead = 5 * 24 * time.Hour
	// tellFor is how long a round that got no computer stays worth telling.
	tellFor = 7 * 24 * time.Hour
	// mostRounds only stops a mistake. Two months of nights are 62.
	mostRounds = 200
)

const held = rentalv1.OperationState_OPERATION_STATE_HELD

// RoundKey names one round for good, so that it is never rented twice and
// anyone can look up what became of it.
func RoundKey(approval string, at time.Time) string {
	return "round:" + approval + ":" + strconv.FormatInt(at.Unix(), 10)
}

// unrented is a later round no computer was asked for yet.
func (o *Operation) unrented() bool { return o.Round != nil && o.State == held && o.RentalID == "" }

func (o *Operation) roundAt() time.Time {
	if o.Round != nil {
		return o.Round.At
	}
	return o.Change.GetRent().GetStartAt().AsTime()
}

func promiseID(o *Operation) string { return "round:" + o.ID }

// promise holds a round's money in the month the round is in.
func promise(o *Operation) limit.Commitment {
	return limit.Commitment{ID: promiseID(o), Price: limit.Price{Currency: o.AtMost.GetCurrency(), OnceMicros: o.AtMost.GetMicros()}, From: o.Round.At, Until: o.Round.At.Add(time.Second)}
}

// heldRents are the computers of tasks that are still to be rented, soonest
// first. The first one of a planned task already has its record.
func (e *Engine) heldRents(ctx context.Context, q limit.Querier, which func(*Operation) bool) ([]*Operation, error) {
	all, err := e.operations(ctx, q, `WHERE state=? AND kind='rent'`, int32(held))
	if err != nil {
		return nil, err
	}
	all = slices.DeleteFunc(all, func(o *Operation) bool { return o.Change.GetRent().GetForTasks() == nil || !which(o) })
	slices.SortFunc(all, func(a, b *Operation) int { return a.roundAt().Compare(b.roundAt()) })
	return all, nil
}

func (o *Operation) under(approval string) bool {
	return o.ID == approval || o.Round != nil && o.Round.Approval == approval
}

func sameTasks(a, b []string) bool {
	a, b = slices.Clone(a), slices.Clone(b)
	slices.Sort(a)
	slices.Sort(b)
	return slices.Equal(a, b)
}

// ---- agreeing ----

// proposeRounds adds the later rounds to a rent. A task has one yes: what was
// agreed for it before is left out.
func (e *Engine) proposeRounds(ctx context.Context, p *proposal, r *Rental, rent *rentalv1.Rent, first time.Time) error {
	if p.round != nil {
		return nil
	}
	times, err := roundTimes(rent.GetRounds())
	if err != nil {
		return err
	}
	if len(r.TaskIDs) == 0 {
		if len(times) > 0 {
			return invalid("only a repeating task rents again")
		}
		return nil
	}
	before, err := e.heldRents(ctx, e.DB, func(o *Operation) bool {
		return sameTasks(o.Change.GetRent().GetForTasks().GetTaskIds(), r.TaskIDs)
	})
	if err != nil {
		return err
	}
	for _, o := range before {
		if _, _, err := e.leaveOut(ctx, p, o); err != nil {
			return err
		}
	}
	if len(times) == 0 {
		return nil
	}
	month := limit.MonthOf(first)
	for _, at := range times {
		if !at.After(first) || !month.Contains(at) {
			return invalid("later rounds come after the first one, in the same month")
		}
	}
	p.agree(rent, r, e.now(), times)
	p.agreed = agreedRounds(p.rounds)
	return nil
}

func roundTimes(stamps []*timestamppb.Timestamp) ([]time.Time, error) {
	if len(stamps) > mostRounds {
		return nil, invalid("that is too many rounds")
	}
	var out []time.Time
	for _, stamp := range stamps {
		if !stamp.IsValid() {
			return nil, invalid("a round needs a time")
		}
		// The key counts whole seconds, so two rounds never share one.
		out = append(out, stamp.AsTime().Truncate(time.Second))
	}
	slices.SortFunc(out, time.Time.Compare)
	return slices.CompactFunc(out, time.Time.Equal), nil
}

// agree adds rounds to rent at these times. Only a person can.
func (p *proposal) agree(rent *rentalv1.Rent, r *Rental, now time.Time, times []time.Time) {
	if p.actor.Agent != nil || p.actor.Service {
		p.cannot(whyPersonOnlyAgree)
	}
	for _, at := range times {
		again := proto.Clone(rent).(*rentalv1.Rent)
		again.Rounds, again.StartAt = nil, timestamppb.New(at)
		op := &Operation{ID: uuid.NewString(), Kind: "rent", State: held, Change: &rentalv1.Change{Action: &rentalv1.Change_Rent{Rent: again}}, Steps: plan(stepCreate, stepJoin, stepMonitor), AtMost: r.AtMost, Round: &Round{At: at, About: r.outlook(now).about, Setup: taskSetup(r.Offer)}}
		p.rounds = append(p.rounds, op)
		p.edit.Put = append(p.edit.Put, promise(op))
	}
}

// leaveOut takes a held rent back. It returns what that was expected to cost,
// and its computer when that is known already.
func (e *Engine) leaveOut(ctx context.Context, p *proposal, o *Operation) (about int64, r *Rental, err error) {
	p.leftOut = append(p.leftOut, o)
	p.facts = append(p.facts, "without", o.ID)
	if o.RentalID == "" {
		p.edit.Drop = append(p.edit.Drop, promiseID(o))
		return o.Round.About, nil, nil
	}
	if r, err = e.load(ctx, e.DB, o.RentalID); err != nil {
		return 0, nil, err
	}
	p.edit.Drop = append(p.edit.Drop, r.runID())
	return r.outlook(e.now()).about, r, nil
}

// move gives a computer that has not started to the soonest of the new rounds.
// It keeps its record, so it stays in the list with its new start.
func (p *proposal) move(r, today *Rental, now time.Time) {
	o := p.rounds[0]
	r.Offer, r.Price, r.Payer, r.AtMost = today.Offer, today.Price, today.Payer, today.AtMost
	r.StartsAt = latest(now, startFor(o.Round.At, o.Round.Setup))
	r.EndsAt, r.AboutEndAt = r.StartsAt.Add(today.EndsAt.Sub(today.StartsAt)), r.StartsAt.Add(today.AboutEndAt.Sub(today.StartsAt))
	o.RentalID, p.moved = r.ID, r
	same := func(id string) func(limit.Commitment) bool {
		return func(c limit.Commitment) bool { return c.ID == id }
	}
	p.edit.Put = append(slices.DeleteFunc(p.edit.Put, same(promiseID(o))), r.commitment())
	p.edit.Drop = slices.DeleteFunc(p.edit.Drop, func(id string) bool { return id == r.runID() })
}

func agreedRounds(ops []*Operation) *rentalv1.AgreedRounds {
	out := &rentalv1.AgreedRounds{}
	for _, o := range ops {
		out.At = append(out.At, timestamppb.New(o.roundAt()))
		if out.AtMost == nil {
			out.AtMost, out.AtMostEach = limit.Money(o.AtMost.GetCurrency(), 0), limit.Money(o.AtMost.GetCurrency(), 0)
		}
		out.AtMost.Micros += o.AtMost.GetMicros()
		out.AtMostEach.Micros = max(out.AtMostEach.Micros, o.AtMost.GetMicros())
	}
	return out
}

// proposeChangeRounds changes which rounds are still to come. Leaving some out
// asks nothing of the provider, so it also works while that is away.
func (e *Engine) proposeChangeRounds(ctx context.Context, p *proposal, c *rentalv1.ChangeRounds) error {
	p.kind, p.state = "change_rounds", rentalv1.OperationState_OPERATION_STATE_DONE
	if p.actor.Agent != nil || p.actor.Service {
		p.cannot(whyPersonOnlyRounds)
		return nil
	}
	first, err := e.operation(ctx, e.DB, `WHERE id=? AND kind='rent'`, c.GetApprovalId())
	if err != nil {
		return err
	}
	rent := first.Change.GetRent()
	if !p.actor.may(first.Owner) || rent.GetForTasks() == nil || first.Round != nil {
		return ErrNotFound
	}
	add, err := roundTimes(c.GetAdd())
	if err != nil {
		return err
	}
	without, err := roundTimes(c.GetLeaveOut())
	if err != nil {
		return err
	}
	coming, err := e.heldRents(ctx, e.DB, func(o *Operation) bool { return o.under(first.ID) })
	if err != nil {
		return err
	}
	has := func(list []time.Time, at time.Time) bool {
		return slices.ContainsFunc(list, func(t time.Time) bool { return t.Unix() == at.Unix() })
	}
	currency, about, most := "", int64(0), int64(0)
	var stays []*Operation
	var waiting *Rental
	for _, o := range coming {
		currency = o.AtMost.GetCurrency()
		p.facts = append(p.facts, o.ID, o.AtMost.GetMicros())
		at := o.roundAt()
		if has(add, at) {
			add = slices.DeleteFunc(add, func(t time.Time) bool { return t.Unix() == at.Unix() })
		} else if c.GetLeaveOutRest() || has(without, at) {
			was, r, err := e.leaveOut(ctx, p, o)
			if err != nil {
				return err
			}
			if r != nil {
				waiting = r
			}
			about, most = about-was, most-o.AtMost.GetMicros()
			continue
		}
		stays = append(stays, o)
	}
	if len(add) > 0 {
		r, err := e.priceRounds(ctx, p, rent, add)
		if err != nil {
			return err
		}
		for _, o := range p.rounds {
			// A round that was left out keeps its key, and so its record.
			o.Round.Approval, o.RequestKey = first.ID, requestKey(p.actor, RoundKey(first.ID, o.Round.At))
			about, most = about+o.Round.About, most+o.AtMost.GetMicros()
		}
		currency = r.Price.Currency
		if waiting != nil {
			p.move(waiting, r, e.now())
		}
	}
	if currency != "" {
		p.about, p.atMost = limit.Money(currency, about), limit.Money(currency, most)
	}
	p.agreed = agreedRounds(append(stays, p.rounds...))
	slices.SortFunc(p.agreed.At, func(a, b *timestamppb.Timestamp) int { return a.AsTime().Compare(b.AsTime()) })
	return nil
}

// priceRounds works out what one of these rounds costs today.
func (e *Engine) priceRounds(ctx context.Context, p *proposal, rent *rentalv1.Rent, times []time.Time) (*Rental, error) {
	now := e.now()
	last := limit.MonthOf(now).Next().End
	for _, at := range times {
		if at.Before(now.Add(-time.Minute)) {
			return nil, invalid("that round has passed")
		}
		if !at.Before(last) {
			return nil, invalid("rounds can be agreed to for this month and the next")
		}
	}
	once := proto.Clone(rent).(*rentalv1.Rent)
	once.Rounds, once.StartAt = nil, nil
	one := &proposal{actor: p.actor, change: p.change, priceAge: p.priceAge, round: &Operation{}}
	if err := e.proposeRent(ctx, one, once); err != nil {
		return nil, err
	}
	r := one.subject()
	p.says = append(p.says, one.says...)
	p.facts = append(p.facts, one.facts...)
	if one.refusal != nil {
		p.refuse(one.refusal.Gate, one.refusal.Why)
	}
	p.agree(once, r, now, times)
	return r, nil
}

// settleRounds writes the rounds of a change together with it. A round that
// moved on since it was read makes the whole change start over.
func (e *Engine) settleRounds(ctx context.Context, tx txn, p *proposal, by *Operation) error {
	for _, old := range p.leftOut {
		o, err := e.operation(ctx, tx, `WHERE id=?`, old.ID)
		if err != nil {
			return err
		}
		if o.State != held {
			return errChanged
		}
		if o.RentalID != "" && (p.moved == nil || p.moved.ID != o.RentalID) {
			r, err := e.load(ctx, tx, o.RentalID)
			if err != nil {
				return err
			}
			if r.State != Held {
				return errChanged
			}
			r.State, r.EndedAt = NeverStarted, e.now()
			if err := e.save(ctx, tx, r); err != nil {
				return err
			}
		}
		o.State, o.Why = rentalv1.OperationState_OPERATION_STATE_CANCELLED, whyLeftOut
		if err := e.saveOperation(ctx, tx, o); err != nil {
			return err
		}
	}
	for _, o := range p.rounds {
		if o.Round.Approval == "" {
			o.Round.Approval, o.RequestKey = by.ID, requestKey(p.actor, RoundKey(by.ID, o.Round.At))
		}
		o.Owner, o.AskedBy = by.Owner, by.AskedBy
		known, err := e.operation(ctx, tx, `WHERE request_key=?`, o.RequestKey)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
		if err == nil {
			if known.State != rentalv1.OperationState_OPERATION_STATE_CANCELLED {
				return invalid("that round was already dealt with")
			}
			if err := e.Limit.Record(ctx, tx, limit.Edit{Drop: []string{promiseID(o)}}); err != nil {
				return err
			}
			o.ID, o.CreatedAt = known.ID, known.CreatedAt
			if o.RentalID == "" {
				if err := e.Limit.Record(ctx, tx, limit.Edit{Put: []limit.Commitment{promise(o)}}); err != nil {
					return err
				}
			}
		}
		if err := e.saveOperation(ctx, tx, o); err != nil {
			return err
		}
	}
	return nil
}

// cancelRound leaves out one round, as its operation's own cancel.
func (e *Engine) cancelRound(ctx context.Context, op *Operation) (*Operation, error) {
	return op, e.closeRound(ctx, op, rentalv1.OperationState_OPERATION_STATE_CANCELLED, whyLeftOut)
}

// closeRound ends a round no computer was asked for, and frees its money.
func (e *Engine) closeRound(ctx context.Context, op *Operation, state rentalv1.OperationState, why Why) error {
	return e.write(ctx, func(tx txn) error {
		now, err := e.operation(ctx, tx, `WHERE id=?`, op.ID)
		if err != nil {
			return err
		}
		if !now.unrented() {
			return invalid("it already started. End the computer instead")
		}
		op.State, op.Why = state, why
		if err := e.Limit.Record(ctx, tx, limit.Edit{Drop: []string{promiseID(op)}}); err != nil {
			return err
		}
		return e.saveOperation(ctx, tx, op)
	})
}

// ---- renting ----

// rentRounds rents for every round whose time has come.
func (e *Engine) rentRounds(ctx context.Context) error {
	due, err := e.heldRents(ctx, e.DB, func(o *Operation) bool { return o.unrented() && !startFor(o.Round.At, o.Round.Setup).After(e.now()) })
	failures := []error{err}
	for _, op := range due {
		one, cancel := context.WithTimeout(ctx, stepTimeout)
		if err := e.rentRound(one, op); err != nil {
			failures = append(failures, fmt.Errorf("a round of %q got no computer yet: %w", op.Change.GetRent().GetName(), err))
		}
		cancel()
	}
	return errors.Join(failures...)
}

// rentRound rents for one round, once, or says why it cannot. What may still
// pass is tried again until the round is too late to be worth paying for.
func (e *Engine) rentRound(ctx context.Context, op *Operation) error {
	miss := func(why Why) error {
		return e.closeRound(ctx, op, rentalv1.OperationState_OPERATION_STATE_REFUSED, why)
	}
	if e.now().After(op.Round.At.Add(startGrace)) {
		if op.Reason == "" {
			op.Why = whyWasOffAtStart
		}
		return miss(op.Why)
	}
	rent := op.Change.GetRent()
	on, err := e.rentals(ctx, e.DB, `WHERE state NOT IN ('ended','never_started','held','parked')`)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(on, func(r *Rental) bool { return sameTasks(r.TaskIDs, rent.GetForTasks().GetTaskIds()) }) {
		return e.waits(ctx, op, whyLastRoundOn)
	}
	providerID, _, _, err := splitOffer(rent.GetOfferId())
	if err != nil {
		return err
	}
	// The yes was to a price, so today's is read first.
	if _, _, err := e.offers(ctx, providerID, 0); err != nil {
		return errors.Join(err, e.waits(ctx, op, whyPriceUnread))
	}
	now := proto.Clone(rent).(*rentalv1.Rent)
	now.StartAt = nil
	p := &proposal{actor: Actor{Owner: op.Owner, Everything: true}, change: op.Change, state: rentalv1.OperationState_OPERATION_STATE_WORKING, round: op, priceAge: justRead}
	var wrong *InvalidError
	if err := e.proposeRent(ctx, p, now); errors.As(err, &wrong) {
		return miss(uncoded(wrong.Reason + "."))
	} else if err != nil {
		return errors.Join(err, e.waits(ctx, op, whyProviderUnread))
	}
	most := p.subject().AtMost
	switch {
	case p.refusal != nil:
		return miss(p.refusal.Why)
	case most.GetCurrency() != op.AtMost.GetCurrency() || most.GetMicros() > op.AtMost.GetMicros():
		return miss(whyPriceWentUp)
	}
	p.edit.Drop = append(p.edit.Drop, promiseID(op))
	_, err = e.enact(ctx, p, op)
	var refusal *Refusal
	if errors.As(err, &refusal) {
		op.RentalID = ""
		return miss(refusal.Why)
	}
	return err
}

// waits writes down why a round has no computer yet, for when it stays so.
func (e *Engine) waits(ctx context.Context, op *Operation, why Why) error {
	if op.Why == why {
		return nil
	}
	return e.write(ctx, func(tx txn) error {
		now, err := e.operation(ctx, tx, `WHERE id=?`, op.ID)
		if err != nil || !now.unrented() {
			return err
		}
		now.Why = why
		return e.saveOperation(ctx, tx, now)
	})
}

// withinLimit asks more of a round than of a change: nobody is looking, so it
// also counts when the limit went down or something else used the room.
func withinLimit(check limit.Check) error {
	switch {
	case check.Limit == nil:
		return limit.ErrNoLimit
	case check.OverBy != nil:
		return limit.ErrOver
	}
	return nil
}

// ---- what needs a person ----

// MissedRounds are the rounds that got no computer lately, with the reason. A
// later round that did get one closes the matter.
func (e *Engine) MissedRounds(ctx context.Context) ([]*Operation, error) {
	recent, err := e.operations(ctx, e.DB, `WHERE kind='rent' AND json_extract(detail_json,'$.round.approval')<>'' AND julianday(updated_at)>julianday(?) ORDER BY updated_at,id`, stamp(e.now().Add(-tellFor)))
	if err != nil {
		return nil, err
	}
	missed := slices.DeleteFunc(slices.Clone(recent), func(o *Operation) bool {
		return o.State != rentalv1.OperationState_OPERATION_STATE_REFUSED || o.RentalID != "" || slices.ContainsFunc(recent, func(later *Operation) bool {
			return later.RentalID != "" && later.Round.Approval == o.Round.Approval && later.Round.At.After(o.Round.At)
		})
	})
	e.nameRounds(ctx, missed)
	return missed, nil
}

// GoOn asks whether a repeating task goes on renting in a month.
type GoOn struct {
	TaskID, Name, Approval string
	Month                  limit.Month
	// AskedFrom is when the question came up.
	AskedFrom time.Time
	// Rounds is what a yes covers. Its amounts are missing while today's price
	// is not known.
	Rounds *rentalv1.AgreedRounds
	Reason string
}

// AskToGoOn lists the repeating tasks whose yes ends with the month, or ended
// with the last one. Without an answer nothing more is rented for them.
func (e *Engine) AskToGoOn(ctx context.Context) ([]GoOn, error) {
	if e.Tasks == nil {
		return nil, nil
	}
	month := limit.MonthOf(e.now().Add(askAhead))
	recent, err := e.operations(ctx, e.DB, `WHERE kind='rent' AND state<>? AND julianday(updated_at)>julianday(?) ORDER BY created_at,id`,
		int32(rentalv1.OperationState_OPERATION_STATE_CANCELLED), stamp(e.now().AddDate(0, -2, 0)))
	if err != nil {
		return nil, err
	}
	last, rents := map[string]time.Time{}, map[string]*Operation{}
	var order []string
	for _, o := range recent {
		if terms := o.Change.GetRent().GetForTasks(); !terms.GetRepeats() || len(terms.GetTaskIds()) != 1 || o.State == rentalv1.OperationState_OPERATION_STATE_WAITING_FOR_ANSWER {
			continue
		}
		id, at := o.ID, o.CreatedAt
		if o.Round != nil {
			id, at = o.Round.Approval, o.Round.At
		} else if o.Change.GetRent().GetStartAt() != nil {
			at = o.roundAt()
		}
		if rents[id] == nil {
			rents[id], order = o, append(order, id)
		}
		last[id] = latest(last[id], at)
	}
	var out []GoOn
	for _, id := range order {
		// A month that passed without an answer is not followed by another
		// question. The task itself says why it does not run.
		if !last[id].Before(month.Start) || last[id].Before(month.Start.AddDate(0, -1, 0)) {
			continue
		}
		rent := rents[id].Change.GetRent()
		c, err := e.Tasks.GoOn(ctx, rent.GetForTasks().GetTaskIds()[0])
		if err != nil {
			return out, err
		}
		// The task may have been stopped, or rent under another yes by now.
		if c.GetChangeRounds().GetApprovalId() != id {
			continue
		}
		e.nameRounds(ctx, []*Operation{rents[id]})
		ask := GoOn{TaskID: rent.GetForTasks().GetTaskIds()[0], Name: rent.GetName(), Approval: id, Month: month, AskedFrom: month.Start.Add(-askAhead)}
		p, err := e.propose(ctx, Actor{Owner: rents[id].Owner, Everything: true}, c, browseAge)
		if err != nil {
			ask.Rounds, ask.Reason = &rentalv1.AgreedRounds{At: c.GetChangeRounds().GetAdd()}, "Today's price could not be read."
		} else if ask.Rounds = agreedRounds(p.rounds); p.refusal != nil {
			ask.Reason = p.refusal.Reason
		}
		if len(ask.Rounds.GetAt()) > 0 {
			out = append(out, ask)
		}
	}
	return out, nil
}
