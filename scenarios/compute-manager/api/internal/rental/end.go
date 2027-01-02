package rental

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"time"

	"compute-manager/internal/limit"
	"compute-manager/internal/plain"
	"compute-manager/internal/provider"

	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
)

// ownOperation records an end nobody pressed, so it can be followed too.
func (e *Engine) ownOperation(r *Rental, kind, by string) *Operation {
	return &Operation{ID: newID(kind, r.runID()), RequestKey: "clock:" + kind + ":" + r.runID(), Owner: r.Owner, RentalID: r.ID, Kind: kind,
		State: rentalv1.OperationState_OPERATION_STATE_WORKING, AskedBy: by, Change: &rentalv1.Change{ComputerId: r.ComputerID()}, Steps: plan(stepAskProvider, stepConfirmGone)}
}

func (e *Engine) shortened(r *Rental) limit.Edit {
	if r.CopyFirst {
		return limit.Edit{}
	}
	return limit.Edit{Put: []limit.Commitment{r.commitment()}}
}

// errSettling means the provider took the order and is not done yet.
var errSettling = errors.New("the provider is still ending it")

// end asks the provider to delete everything this rental was given, and
// believes only an exact "not found" for each thing.
func (e *Engine) end(ctx context.Context, r *Rental) error {
	now := e.now()
	if r.NextTryAt.After(now) {
		return nil
	}
	j, err := e.journal(ctx, r)
	if err != nil {
		return err
	}
	if r.CopyFirst {
		return e.copyFirst(ctx, r, j)
	}
	if r.Copying.Key != "" && r.Copying.After.IsZero() {
		e.dropCopy(ctx, r)
	}
	if r.ServerID == "" && r.Saved == nil && len(r.Resources) == 0 {
		// It was ended while its create reply was still missing.
		return e.endUnseen(ctx, r, j)
	}
	from, err := e.provider(r.Provider)
	if err != nil {
		return e.stillCharging(ctx, r, j, err)
	}
	if !e.allowsMutation(r.Provider) {
		return e.stillCharging(ctx, r, j, plain.New("changes at this provider are switched off"))
	}
	r.LastTryAt = now
	if err := e.sameAccount(ctx, r, from); err != nil {
		return e.stillCharging(ctx, r, j, err)
	}
	if r.Tries == 0 {
		e.learnTheirs(ctx, r, from) // The end does not wait for this.
	}
	lost := r.Saved != nil && r.Saved.ID == ""
	if lost {
		// An image may be there whose answer never came.
		if lost, err = e.findImage(ctx, r, from); err != nil {
			return e.stillCharging(ctx, r, j, err)
		}
	}
	// Disks are only listed under a server that still exists. After a few
	// tries the server goes first, because it costs the most.
	if err := e.learnResources(ctx, r); errors.Is(err, provider.ErrInstanceNotFound) {
		r.ResourcesKnown = true
	} else if err != nil && r.Tries < 3 {
		return e.stillCharging(ctx, r, j, err)
	}
	var failure error
	if !r.AskedEnd && r.FoundGoneAt.IsZero() && r.ServerID != "" {
		if goneAlready(ctx, from, own(provider.ResourceServer, r.ServerID).Resource) {
			r.FoundGoneAt = e.now()
		} else {
			r.AskedEnd = true
		}
	}
	var waits Why
	for _, res := range r.remaining() {
		at := e.now()
		if res.Kind != provider.ResourceImage && !r.FoundGoneAt.IsZero() && goneAlready(ctx, from, res) {
			if at = r.FoundGoneAt; e.watcherMayTell(ctx, r) {
				waits = whyWaitsForWatcher
				continue
			}
		}
		if err := e.endOne(ctx, from, r, res); err != nil {
			if failure == nil || errors.Is(failure, errSettling) {
				failure = err
			}
			continue
		}
		owned := r.owns(res)
		owned.GoneAt, owned.ConfirmedBy = at, byThisComputer
	}
	if failure != nil {
		return e.stillCharging(ctx, r, j, failure)
	}
	if lost && now.Before(r.Saved.AskedAt.Add(lostAfter)) {
		waits = lookedFor("the image", r.Saved.AskedAt)
	}
	if waits != (Why{}) {
		r.NextTryAt = now.Add(10 * time.Second)
		j.mark(stepAskProvider, stepDone, Why{}, now)
		j.mark(stepConfirmGone, stepWorking, waits, now)
		return e.commit(ctx, r, change{ops: j})
	}
	return e.gone(ctx, r, j)
}

// watcherMayTell reports that the server was gone at its end time before we
// asked, so a watcher ended it and can say when. It costs nothing any more, and
// after a while the record closes without the watcher's word.
func (e *Engine) watcherMayTell(ctx context.Context, r *Rental) bool {
	return r.EndedBy == ByEndTime && e.now().Before(r.FoundGoneAt.Add(watcherWord)) && e.watching(ctx).Chosen
}

// goneAlready reports something that is gone without our asking. An answer that
// proves nothing counts as no.
func goneAlready(ctx context.Context, from provider.Provider, res provider.Resource) bool {
	owner, ok := from.(provider.ResourceOwner)
	return ok && owner.ConfirmGone(ctx, res) == nil
}

// endOne deletes one thing by its exact id and asks whether it is gone.
func (e *Engine) endOne(ctx context.Context, from provider.Provider, r *Rental, res provider.Resource) error {
	if res.Kind == provider.ResourceImage {
		return endImage(ctx, from, res.ID)
	}
	if owner, ok := from.(provider.ResourceOwner); ok {
		asked := owner.EndResource(ctx, res)
		return settled(asked, owner.ConfirmGone(ctx, res))
	}
	if res.Kind != provider.ResourceServer {
		return plain.Errorf("this provider cannot end a %s", res.Kind)
	}
	if exact, ok := from.(provider.AbsenceVerifier); ok {
		asked := from.Destroy(ctx, res.ID)
		_, readErr := exact.Describe(ctx, res.ID)
		return settled(asked, provider.GoneFrom(res, readErr))
	}
	err := from.Destroy(ctx, res.ID)
	if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	if err == nil && !r.Price.Free {
		return plain.New("this provider gives no proof that it is gone. Check it on the provider's own site")
	}
	return err
}

// settled combines the answers to "end it" and "is it gone". Only the second
// can say yes.
func settled(asked, gone error) error {
	if gone == nil {
		return nil
	}
	quiet := errors.Is(gone, provider.ErrKeyRefused) || errors.Is(gone, provider.ErrProviderUnavailable)
	if !quiet && (asked == nil || errors.Is(asked, provider.ErrStillAttached) || errors.Is(asked, provider.ErrInstanceNotFound)) {
		return fmt.Errorf("%w: %w", errSettling, gone)
	}
	if asked != nil && !errors.Is(asked, provider.ErrInstanceNotFound) {
		return asked
	}
	return gone
}

func endImage(ctx context.Context, from provider.Provider, id string) error {
	keeper, ok := from.(provider.ImageKeeper)
	if !ok {
		return plain.New("this provider cannot end an image")
	}
	asked := keeper.EndImage(ctx, id)
	_, readErr := keeper.Image(ctx, id)
	return settled(asked, provider.GoneFrom(provider.Resource{Kind: provider.ResourceImage, ID: id}, readErr))
}

// sameAccount refuses to believe a key for another account. To that key every
// server here looks gone.
func (e *Engine) sameAccount(ctx context.Context, r *Rental, from provider.Provider) error {
	prober, ok := from.(provider.KeyProber)
	if !ok || r.Account == "" {
		return nil
	}
	powers, err := prober.ProbeKey(ctx)
	if err != nil {
		return err
	}
	if powers.Account != r.Account {
		return plain.New("the stored key opens a different account than the one this was rented in")
	}
	return nil
}

// stillCharging keeps trying. A normal end takes a moment, and only then or
// after a refusal does it become a problem a person sees.
func (e *Engine) stillCharging(ctx context.Context, r *Rental, j journal, cause error) error {
	now := e.now()
	r.Tries++
	why := because(cause)
	r.LastTryAt = now
	r.failed(why)
	if errors.Is(cause, errSettling) && r.State == Ending && now.Before(r.EndingSince.Add(endMargin)) {
		r.NextTryAt = now.Add(10 * time.Second)
		j.mark(stepAskProvider, stepDone, Why{}, now)
		j.mark(stepConfirmGone, stepWorking, Why{}, now)
		return e.commit(ctx, r, change{ops: j})
	}
	r.State, r.NextTryAt = StillCharging, now.Add(retryEvery)
	step := stepAskProvider
	if errors.Is(cause, errSettling) {
		j.mark(stepAskProvider, stepDone, Why{}, now)
		step = stepConfirmGone
	}
	j.mark(step, stepFailed, why, now)
	return e.commit(ctx, r, change{ops: j})
}

// gone closes the books once everything is confirmed.
func (e *Engine) gone(ctx context.Context, r *Rental, j journal) error {
	now := e.now()
	end := r.serverGoneAt()
	if end.IsZero() {
		end = now
	}
	j.mark(stepAskProvider, stepDone, Why{}, now)
	j.mark(stepConfirmGone, stepDone, Why{}, now)
	closed := r.commitment()
	closed.Until, closed.Open = end, false
	edit := limit.Edit{Put: []limit.Commitment{closed}}
	r.NextTryAt = time.Time{}
	r.failed(Why{})
	parked := r.Saved != nil && r.Saved.Ready && !r.Saved.Dropping
	if parked {
		// Its image has no end date until it comes back or is let go.
		r.State, r.Kept, r.EndsAt = Parked, true, time.Time{}
	} else {
		r.State, r.EndedAt = Ended, end
		if r.Saved != nil && r.Saved.ID == "" {
			r.Saved = nil
		}
		if r.Saved != nil {
			edit.Put = append(edit.Put, r.imageCommitment(now, false))
		} else {
			edit.Drop = r.noImage()
		}
		if r.Files.State == "" {
			r.Files.State = "erased"
		}
	}
	err := e.write(ctx, func(tx txn) error {
		if err := e.Limit.Record(ctx, tx, edit); err != nil {
			return err
		}
		if !parked {
			cost, err := e.settled(ctx, tx, r)
			if err != nil {
				return err
			}
			r.Cost, r.Basis = cost, sharedv1.Basis_BASIS_OUR_COUNT
		}
		if err := e.save(ctx, tx, r); err != nil {
			return err
		}
		for _, op := range j {
			if err := e.saveOperation(ctx, tx, op); err != nil {
				return err
			}
		}
		return bump(ctx, tx)
	})
	if err != nil {
		return err
	}
	e.tellWatcher(ctx)
	return e.settleCredit(ctx, r)
}

// serverGoneAt is the last moment a server of the current run was charged.
func (r *Rental) serverGoneAt() time.Time {
	var at time.Time
	for _, o := range r.Resources {
		if o.Kind != provider.ResourceImage && o.GoneAt.After(r.from()) {
			at = latest(at, o.GoneAt)
		}
	}
	return at
}

// settled adds up everything this rental cost, once.
func (e *Engine) settled(ctx context.Context, q limit.Querier, r *Rental) (*sharedv1.Money, error) {
	rows, err := e.Limit.Of(ctx, q, r.ID)
	if err != nil {
		return nil, err
	}
	total := limit.Money(r.Price.Currency, 0)
	for _, row := range rows {
		cost := row.SoFar(e.now())
		if cost.GetMicros() == 0 {
			continue
		}
		if cost.Currency != total.Currency {
			return nil, limit.ErrNoRate
		}
		total.Micros += cost.Micros
	}
	return total, nil
}

func (e *Engine) spent(ctx context.Context, r *Rental) *sharedv1.Money {
	total, err := e.settled(ctx, e.DB, r)
	if err != nil {
		slog.Warn("a rental's cost could not be added up", "rental", r.ID, "error", err)
		return limit.Money(r.Price.Currency, 0)
	}
	return total
}

// endUnseen ends a rental whose create reply never came. If the server turns
// up it is ended like any other.
func (e *Engine) endUnseen(ctx context.Context, r *Rental, j journal) error {
	if r.AskedAt.IsZero() {
		return e.neverStarted(ctx, r, j, whyEndedBeforeStart, nil)
	}
	from, err := e.provider(r.Provider)
	if err != nil {
		return e.stillCharging(ctx, r, j, err)
	}
	found, err := e.marked(ctx, r, from)
	if err != nil {
		return e.stillCharging(ctx, r, j, err)
	}
	if len(found) == 0 {
		if e.now().After(r.AskedAt.Add(lostAfter)) {
			return e.neverStarted(ctx, r, j, whyNoSuchComputer, nil)
		}
		r.NextTryAt = e.now().Add(retryEvery)
		j.mark(stepAskProvider, stepWorking, lookedFor("the computer", r.AskedAt), e.now())
		return e.commit(ctx, r, change{ops: j})
	}
	r.ServerID, r.Address, r.StartedAt = found[0].ID, found[0].Address, latest(r.AskedAt, found[0].CreatedAt.UTC())
	for _, server := range found {
		r.Resources = append(r.Resources, own(provider.ResourceServer, server.ID))
	}
	return e.commit(ctx, r, change{listed: true, ops: j})
}

// copyFirst makes the copy a person asked for before anything is deleted.
// Its own end time still wins, or a copy that never finishes would cost money
// without end.
func (e *Engine) copyFirst(ctx context.Context, r *Rental, j journal) error {
	now := e.now()
	key := e.takeOver(ctx, r)
	if late := !r.Copying.Until.IsZero() && !now.Before(r.Copying.Until); late || !r.Kept && !now.Before(r.EndsAt) {
		r.CopyFirst, r.Copying.Until = false, time.Time{}
		e.settleCopy(ctx, r)
		if r.Files.State == "lost" {
			j.mark(stepCopy, stepFailed, whyCopyTooLate, now)
		} else {
			j.mark(stepCopy, stepDone, Why{}, now)
		}
		r.noLongerNeeded(now)
		return e.commit(ctx, r, change{edit: e.shortened(r), ops: j, listed: true})
	}
	made, err := e.copy(ctx, key, r.rentalPlace(), r.keptPlace())
	r.NextTryAt, r.Copying.LookedAt = now.Add(retryEvery), now
	switch {
	case err != nil:
		r.Copying.at(riskFailing, plain.Of(err, plain.Fault), now)
		j.mark(stepCopy, stepFailed, whyCopyFailed.said(plain.Of(err, plain.Fault)), now)
	case !made.Done || !made.Verified:
		if made.Away {
			r.Copying.safe()
		} else {
			r.Copying.at("", "", now)
		}
		if !r.Kept && !made.Away && now.Add(made.Left).After(r.EndsAt) {
			r.Copying.at(riskLate, "Copying them takes longer than it still runs.", now)
		}
		j.mark(stepCopy, stepWorking, Why{}, now)
	default:
		r.takeFiles(*filesOf(made))
		r.Copying.safe()
		r.Copying.Key, r.Copying.For, r.Copying.Until = "", time.Time{}, time.Time{}
		r.CopyFirst, r.EndingSince, r.NextTryAt = false, now, time.Time{}
		r.noLongerNeeded(now)
		j.mark(stepCopy, stepDone, Why{}, now)
		return e.commit(ctx, r, change{edit: e.shortened(r), listed: true, ops: j})
	}
	return e.commit(ctx, r, change{ops: j})
}

func (e *Engine) copy(ctx context.Context, key string, from, to Place) (Copy, error) {
	if e.Copier == nil {
		return Copy{}, plain.New("nothing here can copy files")
	}
	return e.Copier.Copy(ctx, key, from, to)
}
