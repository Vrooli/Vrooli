package rental

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"compute-manager/internal/limit"
	"compute-manager/internal/provider"

	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
)

// Migrate copies what the instance tables hold into rentals. Those tables stay
// as they are and nothing writes them any more, so running it again changes
// nothing. A row it cannot read stops the start: a rental nobody looks after
// would go on costing money.
func (e *Engine) Migrate(ctx context.Context) error {
	return e.write(ctx, func(tx txn) error {
		var old bool
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*)=3 FROM sqlite_master WHERE type='table' AND name IN ('instances','instance_intents','release_operations')`).Scan(&old); err != nil || !old {
			return err
		}
		rows, err := e.oldRentals(ctx, tx)
		if err != nil {
			return err
		}
		for _, o := range rows {
			if err := e.adopt(ctx, tx, o); err != nil {
				return fmt.Errorf("carry over rental %s: %w", o.id, err)
			}
		}
		if len(rows) > 0 {
			return bump(ctx, tx)
		}
		return nil
	})
}

type oldRental struct {
	id, intent, key, owner, provider, state, server     string
	region, size, image, address, user, machine         string
	reservation, expires, created, ended, intentState   string
	digest, acquired, acquireReason                     string
	port                                                int
	quoteCurrency                                       string
	monthlyMinor, held                                  int64
	endKey, endState, endReason, endAt                  string
	joinKey, joinDigest, joinState, joinMachine, joinOp string
	joinReason, dispatched                              string
}

// oldRentals reads every rental and every order without one. A server someone
// brought along was never rented, so it is not here.
func (e *Engine) oldRentals(ctx context.Context, tx txn) ([]oldRental, error) {
	const facts = `COALESCE(m.request_digest,''),COALESCE(m.state,''),COALESCE(m.reason,''),COALESCE(q.currency,''),COALESCE(q.monthly_minor,0)`
	var brought bool
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*)=1 FROM sqlite_master WHERE type='table' AND name='adopted_vps_instances'`).Scan(&brought); err != nil {
		return nil, err
	}
	skip := ``
	if brought {
		skip = ` AND i.id NOT IN (SELECT instance_id FROM adopted_vps_instances)`
	}
	rows, err := tx.QueryContext(ctx, `SELECT i.id,COALESCE(t.id,i.id),COALESCE(NULLIF(i.spend_idempotency_key,''),t.idempotency_key,''),i.tenant,i.provider,i.state,i.provider_instance_id,i.region,i.size,i.image,i.address,i.ssh_user,i.ssh_port,i.bridge_machine_id,i.reservation_id,i.expires_at,i.created_at,i.destroyed_at,'fulfilled',`+facts+`,
 COALESCE((SELECT quantity FROM reservations r WHERE r.id=i.reservation_id AND r.state='held'),0)
 FROM instances i LEFT JOIN instance_intents t ON t.provider=i.provider AND t.instance_id=i.provider_instance_id AND t.instance_id<>''
 LEFT JOIN managed_acquisitions m ON m.idempotency_key=i.spend_idempotency_key
 LEFT JOIN spend_quotes q ON q.idempotency_key=i.spend_idempotency_key
 WHERE NOT EXISTS (SELECT 1 FROM rentals n WHERE n.id=i.id)`+skip+`
 UNION ALL
 SELECT t.id,t.id,t.idempotency_key,t.requested_by,t.provider,'',t.instance_id,COALESCE(json_extract(t.spec_json,'$.region'),''),COALESCE(json_extract(t.spec_json,'$.size'),''),COALESCE(json_extract(t.spec_json,'$.image'),''),'','',0,'',t.reservation_id,COALESCE(json_extract(t.spec_json,'$.expires_at'),''),t.created_at,'',t.state,`+facts+`,0
 FROM instance_intents t
 LEFT JOIN managed_acquisitions m ON m.idempotency_key=t.idempotency_key
 LEFT JOIN spend_quotes q ON q.idempotency_key=t.idempotency_key
 WHERE NOT EXISTS (SELECT 1 FROM instances i WHERE i.provider=t.provider AND i.provider_instance_id=t.instance_id AND t.instance_id<>'')
 AND NOT EXISTS (SELECT 1 FROM rentals n WHERE n.id=t.id) AND NOT EXISTS (SELECT 1 FROM rental_operations o WHERE o.request_key=t.idempotency_key)`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []oldRental
	for rows.Next() {
		var o oldRental
		if err := rows.Scan(&o.id, &o.intent, &o.key, &o.owner, &o.provider, &o.state, &o.server, &o.region, &o.size, &o.image, &o.address, &o.user, &o.port, &o.machine, &o.reservation, &o.expires, &o.created, &o.ended, &o.intentState, &o.digest, &o.acquired, &o.acquireReason, &o.quoteCurrency, &o.monthlyMinor, &o.held); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}
	for i := range out {
		o := &out[i]
		found := func(err error) error {
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}
			return err
		}
		if err := errors.Join(
			found(tx.QueryRowContext(ctx, `SELECT idempotency_key,state,reason,created_at FROM release_operations WHERE instance_id=? ORDER BY state='refused',created_at DESC LIMIT 1`, o.id).Scan(&o.endKey, &o.endState, &o.endReason, &o.endAt)),
			found(tx.QueryRowContext(ctx, `SELECT idempotency_key,request_digest,upper(state),bridge_machine_id,bridge_operation_id,reason FROM managed_enrollments WHERE instance_id=?`, o.id).Scan(&o.joinKey, &o.joinDigest, &o.joinState, &o.joinMachine, &o.joinOp, &o.joinReason)),
			found(tx.QueryRowContext(ctx, `SELECT last_error FROM enrollment_queue WHERE instance_id=? AND state IN ('pending','working') LIMIT 1`, o.id).Scan(&o.dispatched)),
		); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (e *Engine) adopt(ctx context.Context, tx txn, o oldRental) error {
	created := parse(o.created)
	if created.IsZero() || o.provider == "" || o.owner == "" {
		return errors.New("its owner, provider or start cannot be read")
	}
	key := o.key
	if key == "" {
		key = "carried:" + o.id
	}
	order := &Operation{ID: newID("carried", o.id), RequestKey: key, Digest: o.digest, Owner: o.owner, Kind: "rent", AskedBy: o.owner, CreatedAt: created, Change: &rentalv1.Change{}, State: rentalv1.OperationState_OPERATION_STATE_DONE}
	if o.server == "" && o.intentState != "open" {
		order.State, order.Reason = rentalv1.OperationState_OPERATION_STATE_REFUSED, o.acquireReason
		return e.saveOperation(ctx, tx, order)
	}
	r := &Rental{ID: o.id, RequestKey: key, Owner: o.owner, Purpose: ForService, Provider: o.provider, Payer: sharedv1.Payer_PAYER_OWN_ACCOUNT, State: On, ServerID: o.server, Region: o.region, Size: o.size, Image: o.image, Address: o.address, MachineID: o.machine, ReservationID: o.reservation, StartsAt: created, StartedAt: created, EndsAt: parse(o.expires), CreatedAt: created}
	r.Mark = provider.RentalBinding(o.intent, o.owner, key)
	r.Run, r.AskedAt, r.CreditMinutes = 1, created, o.held
	r.Spec = provider.Spec{Region: o.region, Size: o.size, Image: o.image, IPv4: true, SSHUser: o.user, SSHPort: o.port}
	r.Offer = provider.Offer{Region: o.region, Size: o.size}
	r.Price = limit.Price{Currency: limit.Suggested.Currency, Free: true}
	var facts provider.BillingFacts
	if from, err := e.provider(o.provider); err == nil {
		facts = from.Facts()
		if _, ok := from.(provider.OfferSource); ok {
			r.Purpose = ForPerson
		}
	}
	if o.monthlyMinor > 0 {
		price, err := limit.PriceOf(nil, limit.Money(o.quoteCurrency, o.monthlyMinor*10_000), facts.RoundingUnit, facts.MinimumBillable)
		if err != nil {
			return err
		}
		r.Price = price
	}
	if o.digest != "" {
		r.Purpose = ForDeployment
	}
	if r.EndsAt.IsZero() || !r.EndsAt.After(created) {
		// No readable end means the shortest one, never none.
		r.EndsAt = created.Add(time.Hour)
	}
	ended := parse(o.ended)
	commitment := r.commitment()
	if o.server != "" {
		r.Resources = []Owned{own(provider.ResourceServer, o.server)}
	}
	switch state := strings.ToLower(strings.TrimPrefix(o.state, "INSTANCE_STATE_")); {
	case o.server == "":
		// Its create reply was lost. The mark finds it, if it exists.
		r.State, r.StartedAt = Starting, time.Time{}
		order.State, order.Steps = rentalv1.OperationState_OPERATION_STATE_WORKING, plan(stepCreate)
	case state == "destroyed" && !ended.Before(created):
		r.State, r.EndedAt = Ended, ended
		r.Resources[0].GoneAt, r.Resources[0].ConfirmedBy = ended, byThisComputer
		r.EndedBy = ByPerson
		if !ended.Before(r.EndsAt) {
			r.EndedBy = ByEndTime
		}
		r.Files.State = "none"
		r.Cost, r.Basis = limit.Money(r.Price.Currency, r.Price.Cost(created, ended)), sharedv1.Basis_BASIS_OUR_COUNT
		commitment.Until, commitment.Open = ended, false
	case state == "destroying" || state == "destroyed" || o.endKey != "" && o.endState != "refused":
		e.beginEnd(r, ByPerson, false)
	}
	if err := e.save(ctx, tx, r); err != nil {
		return err
	}
	if err := e.Limit.Record(ctx, tx, limit.Edit{Put: []limit.Commitment{commitment}}); err != nil {
		return err
	}
	order.RentalID = r.ID
	if err := e.saveOperation(ctx, tx, order); err != nil {
		return err
	}
	if o.endKey != "" {
		if err := e.saveOperation(ctx, tx, oldEnd(o, r)); err != nil {
			return err
		}
	}
	return e.adoptJoin(ctx, tx, o, r)
}

func oldEnd(o oldRental, r *Rental) *Operation {
	at := parse(o.endAt)
	op := &Operation{ID: newID("carried end", r.ID), RequestKey: o.endKey, Digest: newID("end", r.ID), Owner: r.Owner, RentalID: r.ID, Kind: "end_now", AskedBy: r.Owner, Why: Why{Reason: o.endReason}, CreatedAt: at, Change: &rentalv1.Change{ComputerId: r.ComputerID(), Action: &rentalv1.Change_EndNow{EndNow: &rentalv1.EndNow{}}}, Steps: plan(stepAskProvider, stepConfirmGone)}
	switch {
	case o.endState == "refused":
		op.State = rentalv1.OperationState_OPERATION_STATE_REFUSED
	case r.State == Ended:
		op.State, op.Reason = rentalv1.OperationState_OPERATION_STATE_DONE, ""
		for i := range op.Steps {
			op.Steps[i].State, op.Steps[i].At = stepDone, r.EndedAt
		}
	default:
		op.State = rentalv1.OperationState_OPERATION_STATE_RETRYING
	}
	return op
}

// adoptJoin keeps a computer from being joined twice.
func (e *Engine) adoptJoin(ctx context.Context, tx txn, o oldRental, r *Rental) error {
	j := &Join{RunID: r.ID, RentalID: r.ID, Key: "auto:" + r.ID, MachineID: r.MachineID}
	switch {
	case o.joinKey != "":
		j.Key, j.Digest, j.MachineID, j.OperationID, j.Reason = o.joinKey, o.joinDigest, o.joinMachine, o.joinOp, o.joinReason
		j.State = map[string]string{"READY": JoinReady, "BLOCKED": JoinBlocked, "AMBIGUOUS": JoinUnclear}[o.joinState]
		if j.State == "" {
			j.State = JoinWorking
		}
		j.Asked = j.OperationID == ""
	case r.MachineID != "":
		j.State = JoinReady
	case o.dispatched != "":
		j.State, j.Asked = JoinUnclear, o.dispatched == "onboarding dispatched"
	default:
		return nil
	}
	return e.saveJoin(ctx, tx, j)
}
