package rental

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"time"

	"compute-manager/internal/limit"
	"compute-manager/internal/plain"

	"github.com/google/uuid"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// Review says what a change costs and touches. Nothing happens, and what it
// says is exactly what Apply does. A visitor's has no digest, so there is
// nothing to press: whoever signs in is shown their own.
func (e *Engine) Review(ctx context.Context, actor Actor, c *rentalv1.Change) (*rentalv1.Review, error) {
	e.nameForTasks(ctx, actor.Language, c.GetRent())
	p, err := e.propose(ctx, actor, c, browseAge)
	if err != nil {
		return nil, err
	}
	e.findPlaces(ctx, p)
	check, err := e.Limit.Weigh(ctx, e.DB, p.edit)
	if err != nil && !errors.Is(err, limit.ErrNoRate) {
		return nil, err
	}
	if err == nil {
		err = check.Refusal()
	}
	if refusal := limitRefusal(err, check); refusal != nil {
		p.refuse(refusal.Gate, refusal.Why)
	}
	if check.Adds.GetMicros() > 0 {
		for _, u := range check.Unpriced {
			p.say("price_unknown", func(c *rentalv1.Consequence) { c.Subject, c.SubjectId = u.Name, u.ID })
		}
	}
	now := e.now()
	out := &rentalv1.Review{Change: c, About: p.about, AtMost: p.atMost, Monthly: p.monthly, Consequences: p.says, Rounds: p.agreed, ExpiresAt: timestamppb.New(now.Add(reviewLife))}
	if check.Due != nil {
		out.Limit = &rentalv1.LimitCheck{Limit: check.Limit, Due: check.Due, Adds: check.Adds, OverBy: check.OverBy}
	}
	if p.refusal != nil {
		out.Gate, out.GateReason = p.refusal.Gate, p.refusal.Reason
		out.GateCode, out.GateSubject, out.GateDetail = p.refusal.Code, p.refusal.Subject, p.refusal.Detail
	}
	if !p.readyAt.IsZero() {
		out.ReadyAbout = timestamppb.New(p.readyAt)
	}
	if p.backIn > 0 {
		out.BackIn = durationpb.New(p.backIn)
	}
	if n := len(p.rentals); n > 0 {
		r := p.rentals[n-1]
		about, last, kept := r.AboutEndAt, r.EndsAt, r.Kept
		if r.Pending != nil {
			about, last, kept = r.Pending.AboutEndAt, r.Pending.EndsAt, r.Pending.Kept
		}
		if about.IsZero() {
			about = last
		}
		if !kept && !last.IsZero() {
			out.EndsAt, out.LatestEndAt = timestamppb.New(about), timestamppb.New(last)
		}
	}
	if p.showsFiles {
		out.Files = e.FilesPlan(p.rentals[len(p.rentals)-1])
	}
	if actor.Visitor {
		return out, nil
	}
	raw, err := protojson.Marshal(c)
	if err != nil {
		return nil, err
	}
	return out, e.write(ctx, func(tx txn) error {
		if err := e.forgetReviews(ctx, tx); err != nil {
			return err
		}
		if out.Digest, err = e.name(ctx, tx, p); err != nil {
			return err
		}
		if out.Gate == rentalv1.Gate_GATE_SOLD_OUT {
			// Stock comes back, so this needs another look and not a press.
			_, err := tx.ExecContext(ctx, `DELETE FROM rental_reviews WHERE digest=?`, out.Digest)
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO rental_reviews(digest,actor,change_json,expires_at) VALUES(?,?,?,?) ON CONFLICT(digest) DO UPDATE SET expires_at=excluded.expires_at`, out.Digest, actor.scope(), string(raw), stamp(now.Add(reviewLife)))
		return err
	})
}

// limitRefusal says a limit answer in words a person can act on.
func limitRefusal(err error, check limit.Check) *Refusal {
	switch {
	case errors.Is(err, limit.ErrNoLimit):
		return &Refusal{rentalv1.Gate_GATE_NO_LIMIT_SET, whyNoLimit}
	case errors.Is(err, limit.ErrOver):
		return &Refusal{rentalv1.Gate_GATE_OVER_LIMIT, whyOverLimit}
	case errors.Is(err, limit.ErrNoRate):
		return &Refusal{rentalv1.Gate_GATE_CANNOT, whyNoExchangeRate}
	}
	return nil
}

func (e *Engine) reviewed(ctx context.Context, actor Actor, digest string) (*rentalv1.Change, error) {
	var raw, expires string
	err := e.DB.QueryRowContext(ctx, `SELECT change_json,expires_at FROM rental_reviews WHERE digest=? AND actor=?`, digest, actor.scope()).Scan(&raw, &expires)
	if errors.Is(err, sql.ErrNoRows) || err == nil && !parse(expires).After(e.now()) {
		return nil, ErrReviewChanged
	}
	if err != nil {
		return nil, err
	}
	c := &rentalv1.Change{}
	return c, protojson.Unmarshal([]byte(raw), c)
}

// stillReviewed refuses a press whose review is over. It is asked again in the
// transaction that writes the change, because somebody may have been told in
// between that this review was never used. Another app's order has no review.
func (e *Engine) stillReviewed(ctx context.Context, tx txn, digest string) error {
	if !strings.HasPrefix(digest, "r2-") {
		return nil
	}
	var expires string
	err := tx.QueryRowContext(ctx, `SELECT expires_at FROM rental_reviews WHERE digest=?`, digest).Scan(&expires)
	if errors.Is(err, sql.ErrNoRows) || err == nil && !parse(expires).After(e.now()) {
		return ErrReviewChanged
	}
	return err
}

// forgetReviews lets go of the ones nobody can press any more.
func (e *Engine) forgetReviews(ctx context.Context, tx txn) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM rental_reviews WHERE julianday(expires_at)<=julianday(?)`, stamp(e.now()))
	return err
}

// name gives a review its digest. Looking again while a review can still be
// pressed gives the same one, so that two open tabs rent once. After that it is
// a new one, so a digest that was used or let go never comes back.
func (e *Engine) name(ctx context.Context, tx txn, p *proposal) (string, error) {
	said := p.digest()
	var digest string
	err := tx.QueryRowContext(ctx, `SELECT digest FROM rental_reviews v WHERE digest>=?1||'.' AND digest<?1||'/' AND NOT EXISTS (SELECT 1 FROM rental_operations o WHERE o.digest=v.digest)`, said).Scan(&digest)
	if errors.Is(err, sql.ErrNoRows) {
		return said + "." + strings.ReplaceAll(uuid.NewString(), "-", ""), nil
	}
	return digest, err
}

// madeFrom finds what this press, or an earlier press of the same review, did.
func (e *Engine) madeFrom(ctx context.Context, q limit.Querier, key, digest string) (*Operation, error) {
	return e.operation(ctx, q, `WHERE request_key=?1 OR (digest=?2 AND substr(digest,1,3)='r2-') ORDER BY request_key=?1 DESC LIMIT 1`, key, digest)
}

func requestKey(actor Actor, key string) string { return "apply:" + newID(actor.scope(), key) }

// Apply does what was reviewed, once. The same key, or another press of the
// same review, returns the first result.
func (e *Engine) Apply(ctx context.Context, actor Actor, digest, key string) (*Operation, error) {
	if len(key) < 8 || len(key) > 200 || digest == "" {
		return nil, invalid("send the review's digest and a key for this one press")
	}
	if actor.Owner == "" {
		return nil, ErrForbidden
	}
	key = requestKey(actor, key)
	if done, err := e.madeFrom(ctx, e.DB, key, digest); !errors.Is(err, ErrNotFound) {
		switch {
		case err != nil:
			return nil, err
		case done.Digest != digest:
			return nil, ErrKeyReused
		case !actor.may(done.Owner):
			return nil, ErrReviewChanged
		}
		return e.heard(ctx, actor, done)
	}
	c, err := e.reviewed(ctx, actor, digest)
	if err != nil {
		return nil, err
	}
	said, _, _ := strings.Cut(digest, ".")
	// The engine may move the same rental on in between. What was reviewed is
	// then worked out again, and it only counts when it still says the same.
	for range 4 {
		p, err := e.propose(ctx, actor, c, 0)
		if err != nil {
			return nil, err
		}
		if p.digest() != said {
			return nil, ErrReviewChanged
		}
		if p.refusal != nil {
			return nil, p.refusal
		}
		op := &Operation{ID: uuid.NewString(), RequestKey: key, Digest: digest, Change: c}
		if actor.Agent != nil {
			asked, err := e.askForAgent(ctx, p, op)
			if asked || err != nil {
				return op, err
			}
		}
		done, err := e.enact(ctx, p, op)
		if errors.Is(err, errChanged) {
			continue
		}
		return done, err
	}
	return nil, ErrReviewChanged
}

// askForAgent takes an agent's change to Treasury. It reports true when a
// person has to answer first.
func (e *Engine) askForAgent(ctx context.Context, p *proposal, op *Operation) (bool, error) {
	if e.Allowance == nil {
		return false, &Refusal{rentalv1.Gate_GATE_AGENT_MUST_ASK, whyAgentsNotAllowed}
	}
	op.AtMost = p.atMost
	if op.AtMost == nil {
		op.AtMost = p.about
	}
	agent := *p.actor.Agent
	verdict, why := Verdict{Ask: true}, whyNotTheAgents
	costs := op.AtMost.GetMicros() > 0
	own := p.before == nil || p.before.RentedBy == agent.ID
	switch {
	case costs && own:
		got, err := e.Allowance.Spend(ctx, Spend{OperationID: op.Digest, Agent: agent, Amount: op.AtMost, Provider: p.rentals[0].Provider, Digest: op.Digest, Summary: spendLine(p)})
		if err != nil {
			return false, &Refusal{rentalv1.Gate_GATE_AGENT_MUST_ASK, treasurySilent(err)}
		}
		verdict, why = got, Why{Reason: got.Reason}
	case own && p.kind != "delete_leftover":
		// It costs nothing more, and it is the agent's own.
		verdict = Verdict{Allowed: true}
	}
	if verdict.Allowed {
		return false, nil
	}
	if !verdict.Ask {
		return false, &Refusal{rentalv1.Gate_GATE_AGENT_MUST_ASK, why}
	}
	op.Kind, op.Owner, op.AskedBy, op.Agent = p.kind, p.actor.Owner, p.actor.name(), &agent
	op.State, op.Why = rentalv1.OperationState_OPERATION_STATE_WAITING_FOR_ANSWER, why
	op.Approval, op.AnswerBy = verdict.Approval, verdict.Until
	if op.AnswerBy.IsZero() {
		op.AnswerBy = e.now().Add(answerWindow)
	}
	if p.before != nil {
		op.RentalID = p.before.ID
	}
	return true, e.write(ctx, func(tx txn) error {
		first, err := e.madeFrom(ctx, tx, op.RequestKey, op.Digest)
		if err == nil {
			*op = *first
			return nil
		}
		if !errors.Is(err, ErrNotFound) {
			return err
		}
		if err := e.stillReviewed(ctx, tx, op.Digest); err != nil {
			return err
		}
		return e.saveOperation(ctx, tx, op)
	})
}

// enact checks the limit, writes the change and its operation, and only then
// lets anyone act on it. All of it is one transaction.
func (e *Engine) enact(ctx context.Context, p *proposal, op *Operation) (*Operation, error) {
	if p.refusal != nil {
		return nil, p.refusal
	}
	op.Kind, op.State, op.Steps = p.kind, p.state, p.steps
	op.Why = Why{}
	if op.Owner == "" {
		op.Owner = p.actor.Owner
	}
	if op.AskedBy == "" {
		op.AskedBy = p.actor.name()
	}
	if op.AtMost == nil {
		op.AtMost = p.atMost
	}
	if op.Agent == nil {
		op.Agent = p.actor.Agent
	}
	if r := p.subject(); r != nil {
		op.RentalID = r.ID
		if r.Pending != nil {
			r.Pending.OperationID = op.ID
		}
	}
	for _, r := range p.rentals {
		if r.Version == 0 && r.RequestKey == "" {
			r.RequestKey = op.RequestKey
		}
		if r.Version == 0 && op.Agent != nil {
			r.RentedBy = op.Agent.ID
		}
	}
	var existing *Operation
	err := e.write(ctx, func(tx txn) error {
		found, err := e.madeFrom(ctx, tx, op.RequestKey, op.Digest)
		if err == nil && (found.ID != op.ID || found.State != rentalv1.OperationState_OPERATION_STATE_WAITING_FOR_ANSWER && !found.unrented()) {
			existing = found
			return nil
		}
		if errors.Is(err, ErrNotFound) {
			err = e.stillReviewed(ctx, tx, op.Digest)
		}
		if err != nil {
			return err
		}
		check, err := e.Limit.Commit(ctx, tx, p.edit)
		if err == nil && p.round != nil {
			err = withinLimit(check)
		}
		if err != nil {
			if refusal := limitRefusal(err, check); refusal != nil {
				return refusal
			}
			return err
		}
		if len(p.replaces) > 0 && p.before != nil {
			open, err := e.openFor(ctx, tx, p.before.ID)
			if err != nil {
				return err
			}
			for _, old := range open {
				if slices.Contains(p.replaces, old.Kind) && old.ID != op.ID {
					old.State, old.Why = rentalv1.OperationState_OPERATION_STATE_CANCELLED, whyReplaced
					if err := e.saveOperation(ctx, tx, old); err != nil {
						return err
					}
				}
			}
		}
		rentals := p.rentals
		if p.moved != nil {
			rentals = append(slices.Clone(rentals), p.moved)
		}
		for _, r := range rentals {
			if r.ReservationID == "" && !r.State.Over() {
				if err := e.roomInCredit(ctx, tx, r); err != nil {
					return err
				}
			}
			if err := e.save(ctx, tx, r); err != nil {
				return err
			}
		}
		if err := e.saveOperation(ctx, tx, op); err != nil {
			return err
		}
		if err := e.settleRounds(ctx, tx, p, op); err != nil {
			return err
		}
		if p.also != nil {
			if err := p.also(tx); err != nil {
				return err
			}
		}
		if p.listed {
			return bump(ctx, tx)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if existing != nil {
		if existing.Digest != op.Digest {
			return nil, ErrKeyReused
		}
		return existing, nil
	}
	if r := p.subject(); r != nil && r.Pending != nil {
		// The person is waiting to hear whether the later end counts.
		if err := e.work(ctx, r.ID); err != nil {
			return nil, err
		}
	} else if p.listed {
		e.tellWatcher(ctx)
	}
	e.nudge()
	return e.operation(ctx, e.DB, `WHERE id=?`, op.ID)
}

// heard carries out an ask the person answered somewhere else, when the agent
// sends the same request again.
func (e *Engine) heard(ctx context.Context, actor Actor, op *Operation) (*Operation, error) {
	if op.State != rentalv1.OperationState_OPERATION_STATE_WAITING_FOR_ANSWER || op.Approval == "" || actor.Agent == nil || op.Agent == nil || actor.Agent.ID != op.Agent.ID || e.Allowance == nil {
		return op, nil
	}
	answer, err := e.Allowance.Check(ctx, op.Approval)
	switch {
	case err != nil || answer == Waiting:
		return op, nil
	case answer == No:
		return e.close(ctx, op, rentalv1.OperationState_OPERATION_STATE_REFUSED, whyPersonSaidNo)
	case answer == TooLate:
		return e.tooLate(ctx, op)
	}
	return e.approved(ctx, actor.Everything, op, "")
}

// answerWindow is how long an ask waits when Treasury does not say.
const answerWindow = 24 * time.Hour

func (e *Engine) tooLate(ctx context.Context, op *Operation) (*Operation, error) {
	return e.close(ctx, op, rentalv1.OperationState_OPERATION_STATE_REFUSED, whyNobodyAnswered)
}

func (o *Operation) lapsed(now time.Time) bool {
	return !o.AnswerBy.IsZero() && !now.Before(o.AnswerBy)
}

// closeLapsed closes the asks nobody answered in time.
func (e *Engine) closeLapsed(ctx context.Context) error {
	waiting, err := e.operations(ctx, e.DB, `WHERE state=?`, int32(rentalv1.OperationState_OPERATION_STATE_WAITING_FOR_ANSWER))
	failures := []error{err}
	for _, op := range waiting {
		if !op.lapsed(e.now()) {
			continue
		}
		var answered *InvalidError
		if _, err := e.tooLate(ctx, op); err != nil && !errors.As(err, &answered) {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

// Answer is a person's answer to an agent. No is final for that request.
func (e *Engine) Answer(ctx context.Context, person Actor, id string, approve bool, offer string) (*Operation, error) {
	if person.Agent != nil || person.Service {
		return nil, ErrForbidden
	}
	op, err := e.owned(ctx, person, id)
	if err != nil {
		return nil, err
	}
	if op.State != rentalv1.OperationState_OPERATION_STATE_WAITING_FOR_ANSWER {
		return nil, invalid("this request was already answered")
	}
	if op.lapsed(e.now()) {
		return e.tooLate(ctx, op)
	}
	if op.Approval != "" {
		if e.Allowance == nil {
			err = plain.New("Treasury is not installed")
		} else {
			err = e.Allowance.Answer(ctx, person.SignIn, op.Approval, approve)
		}
		// A no costs nothing, so it holds even when Treasury cannot hear it.
		var needed *PersonNeeded
		switch {
		case err == nil || !approve:
		case errors.As(err, &needed):
			return nil, needed
		default:
			return nil, &Refusal{rentalv1.Gate_GATE_CANNOT, whyTreasuryRefused.said(plain.Of(err, plain.Fault))}
		}
	}
	if !approve {
		return e.close(ctx, op, rentalv1.OperationState_OPERATION_STATE_REFUSED, whyPersonSaidNo)
	}
	return e.approved(ctx, person.Everything, op, offer)
}

// approved does what an agent asked for and a person allowed, for no more than
// was asked. The rental is the person's to approve and the agent's to use.
func (e *Engine) approved(ctx context.Context, everything bool, op *Operation, offer string) (*Operation, error) {
	if offer != "" {
		c := proto.Clone(op.Change).(*rentalv1.Change)
		switch {
		case c.GetRent() != nil:
			c.GetRent().OfferId = offer
		case c.GetMoveToSmaller() != nil:
			c.GetMoveToSmaller().OfferId = offer
		default:
			return nil, invalid("this request has no offer to choose")
		}
		op.Change = c
	}
	p, err := e.propose(ctx, Actor{Owner: op.Owner, Everything: everything}, op.Change, 0)
	if err != nil {
		return nil, err
	}
	most := p.atMost
	if most == nil {
		most = p.about
	}
	if asked := op.AtMost; asked.GetCurrency() == most.GetCurrency() && most.GetMicros() > max(0, asked.GetMicros()) {
		return nil, &Refusal{rentalv1.Gate_GATE_CANNOT, whyDearerThanAsked}
	}
	op.AtMost, op.Approved = most, true
	return e.enact(ctx, p, op)
}

// Cancel takes back what has not started. The provider never hears of it.
func (e *Engine) Cancel(ctx context.Context, actor Actor, id string) (*Operation, error) {
	op, err := e.owned(ctx, actor, id)
	if errors.Is(err, ErrNotFound) {
		// A rental is named to a person by the id of the rental, not the inner
		// operation. A rental that never started can be taken back by that name.
		op, err = e.rentOperation(ctx, actor, id)
	}
	if err != nil {
		return nil, err
	}
	if actor.Agent != nil && (op.Agent == nil || op.Agent.ID != actor.Agent.ID) {
		return nil, ErrForbidden
	}
	switch op.State {
	case rentalv1.OperationState_OPERATION_STATE_WAITING_FOR_ANSWER:
		return e.close(ctx, op, rentalv1.OperationState_OPERATION_STATE_CANCELLED, Why{})
	case rentalv1.OperationState_OPERATION_STATE_HELD:
		if op.unrented() {
			return e.cancelRound(ctx, op)
		}
	default:
		// A rent that never started — the provider refused it, or it never ran —
		// can be taken back, so its record stops asking for attention. Nothing
		// was made and nothing was charged.
		if op.Kind == "rent" {
			return e.dismiss(ctx, op)
		}
		return nil, invalid("it already started. End the computer instead")
	}
	r, err := e.load(ctx, e.DB, op.RentalID)
	if err == nil && r.MoveTo != "" {
		r, err = e.load(ctx, e.DB, r.MoveTo)
	}
	if err != nil {
		return nil, err
	}
	if r.State != Held {
		return nil, invalid("it already started. End the computer instead")
	}
	r.State, r.EndedAt = NeverStarted, e.now()
	op.State, op.Why = rentalv1.OperationState_OPERATION_STATE_CANCELLED, Why{}
	if err := e.commit(ctx, r, change{edit: limit.Edit{Drop: []string{r.runID()}}, ops: []*Operation{op}}); err != nil {
		if errors.Is(err, errChanged) {
			return nil, invalid("it just started. End the computer instead")
		}
		return nil, err
	}
	return op, nil
}

// rentOperation finds the latest "rent" operation of a rental named by its own
// id or by its computer id. What it does is still checked against the caller.
func (e *Engine) rentOperation(ctx context.Context, actor Actor, id string) (*Operation, error) {
	rentalID := strings.TrimPrefix(strings.TrimSpace(id), computerPrefix)
	if rentalID == "" {
		return nil, ErrNotFound
	}
	op, err := e.operation(ctx, e.DB, `WHERE rental_id=? AND kind='rent' ORDER BY created_at DESC LIMIT 1`, rentalID)
	if err == nil && !actor.may(op.Owner) {
		return nil, ErrNotFound
	}
	return op, err
}

// dismiss takes back a rent that never started. It keeps what happened on the
// record and stops the rental being shown as something a person must decide.
// Nothing was made at the provider and nothing was charged, so nothing is
// released but a hold that is already zero.
func (e *Engine) dismiss(ctx context.Context, op *Operation) (*Operation, error) {
	if op.RentalID == "" {
		return nil, invalid("there is nothing to take back")
	}
	r, err := e.load(ctx, e.DB, op.RentalID)
	if errors.Is(err, ErrNotFound) {
		return nil, invalid("there is nothing to take back")
	}
	if err != nil {
		return nil, err
	}
	switch {
	case r.State != NeverStarted, r.ServerID != "", r.MachineID != "":
		return nil, invalid("it already started. End the computer instead")
	case r.Dismissed:
		return op, nil
	}
	r.Dismissed = true
	if err := e.commit(ctx, r, change{edit: limit.Edit{Drop: []string{r.runID()}}, listed: true}); err != nil {
		return nil, err
	}
	return op, nil
}

func (e *Engine) close(ctx context.Context, op *Operation, state rentalv1.OperationState, why Why) (*Operation, error) {
	op.State, op.Why = state, why
	err := e.write(ctx, func(tx txn) error {
		now, err := e.operation(ctx, tx, `WHERE id=?`, op.ID)
		if err != nil {
			return err
		}
		if now.State != rentalv1.OperationState_OPERATION_STATE_WAITING_FOR_ANSWER {
			return invalid("this request was already answered")
		}
		return e.saveOperation(ctx, tx, op)
	})
	return op, err
}

func (e *Engine) owned(ctx context.Context, actor Actor, id string) (*Operation, error) {
	op, err := e.operation(ctx, e.DB, `WHERE id=?`, id)
	if err == nil && !actor.may(op.Owner) {
		return nil, ErrNotFound
	}
	return op, err
}

// Operation reads one by its id.
func (e *Engine) Operation(ctx context.Context, actor Actor, id string) (*Operation, error) {
	return e.owned(ctx, actor, id)
}

// OperationByKey reads the one a press of Apply made, after a lost reply.
func (e *Engine) OperationByKey(ctx context.Context, actor Actor, key string) (*Operation, error) {
	return e.operation(ctx, e.DB, `WHERE request_key=?`, requestKey(actor, key))
}

// Operations lists changes, newest first.
func (e *Engine) Operations(ctx context.Context, actor Actor, open bool, rentalID string) ([]*Operation, error) {
	where, args := `WHERE (? OR owner=?)`, []any{actor.Everything, actor.Owner}
	if open {
		where += ` AND ` + openOperation
	}
	if rentalID != "" {
		where, args = where+` AND rental_id=?`, append(args, rentalID)
	}
	return e.operations(ctx, e.DB, where+` ORDER BY created_at DESC,id LIMIT 500`, args...)
}

func (o *Operation) Proto() *rentalv1.Operation {
	out := &rentalv1.Operation{Id: o.ID, Change: o.Change, State: o.State, Reason: o.Reason, ReasonCode: o.Code, ReasonSubject: o.Subject, ReasonDetail: o.Detail, CreatedAt: timestamppb.New(o.CreatedAt), UpdatedAt: timestamppb.New(o.UpdatedAt), NextBest: o.NextBest, AskedBy: o.AskedBy}
	if o.RentalID != "" {
		out.ComputerId = ComputerID(o.RentalID)
	}
	if o.State == rentalv1.OperationState_OPERATION_STATE_WAITING_FOR_ANSWER && !o.AnswerBy.IsZero() {
		out.AnswerBy = timestamppb.New(o.AnswerBy)
	}
	for _, s := range o.Steps {
		step := &rentalv1.OperationStep{Kind: s.Kind, State: s.State, Detail: s.Detail}
		if !s.At.IsZero() {
			step.At = timestamppb.New(s.At)
		}
		out.Steps = append(out.Steps, step)
	}
	return out
}
