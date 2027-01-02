package rental

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"time"

	"compute-manager/internal/limit"
	"compute-manager/internal/plain"
	"compute-manager/internal/provider"
	"compute-manager/internal/reconcile"

	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
)

const imagePoll = 15 * time.Second

// park saves an image, and only once the provider says it is ready does the
// server end.
func (e *Engine) park(ctx context.Context, r *Rental) error {
	now := e.now()
	j, err := e.journal(ctx, r)
	if err != nil {
		return err
	}
	if !r.Kept && !now.Before(r.EndsAt) {
		if r.Saved != nil {
			r.Saved.Dropping = true
		}
		return e.startEnd(ctx, r, ByEndTime, false)
	}
	if r.Copying.Key != "" {
		e.dropCopy(ctx, r) // Its image keeps everything.
		return e.commit(ctx, r, change{})
	}
	from, err := e.provider(r.Provider)
	if err != nil {
		return err
	}
	keeper, ok := from.(provider.ImageKeeper)
	if !ok {
		return e.unpark(ctx, r, j, whyCannotPark)
	}
	if !r.ResourcesKnown {
		// Once the server is gone nobody can say which disk was its own.
		if err := e.learnResources(ctx, r); err != nil {
			return err
		}
	}
	if r.Saved != nil && r.Saved.Dropping {
		// The last image is still being let go.
		done, err := e.dropImage(ctx, r)
		if done || err != nil {
			return err
		}
		return nil
	}
	if r.Saved == nil {
		if resting, err := e.rest(ctx, r, j); err != nil || !resting {
			return err
		}
		r.Saved, r.RestBy = &Image{Name: r.imageName(), AskedAt: now, Price: r.ParkPrice}, time.Time{}
		j.mark(stepRest, stepDone, Why{}, now)
		j.mark(stepSaveImage, stepWorking, Why{}, now)
		if err := e.commit(ctx, r, change{ops: j}); err != nil {
			return err
		}
		image, err := keeper.SaveImage(ctx, r.ServerID, r.Saved.Name)
		if err != nil || image.ID == "" {
			if definite(err) {
				r.Saved = nil
				return e.unpark(ctx, r, j, whyImageRefused)
			}
			// Asking again could make and charge for a second one, so from here
			// it is only looked for.
			r.NextTryAt = now.Add(imagePoll)
			return e.commit(ctx, r, change{})
		}
		return e.imageSeen(ctx, r, j, image)
	}
	if r.Saved.Ready {
		j.mark(stepSaveImage, stepDone, Why{}, now)
		j.mark(stepCheck, stepDone, Why{}, now)
		by := r.EndedBy
		if by == "" {
			by = ByPerson
		}
		e.beginEnd(r, by, false)
		return e.commit(ctx, r, change{edit: e.shortened(r), listed: true, ops: j})
	}
	if r.NextTryAt.After(now) {
		return nil
	}
	if r.Saved.ID == "" {
		lost, err := e.findImage(ctx, r, from)
		switch {
		case err != nil:
			return err
		case lost && now.Before(r.Saved.AskedAt.Add(lostAfter)):
			r.NextTryAt = now.Add(imagePoll)
			j.mark(stepSaveImage, stepWorking, lookedFor("the image", r.Saved.AskedAt), now)
			return e.commit(ctx, r, change{ops: j})
		case lost:
			r.Saved = nil
			return e.unpark(ctx, r, j, whyImageReplyLost)
		}
	}
	image, err := keeper.Image(ctx, r.Saved.ID)
	if errors.Is(err, provider.ErrInstanceNotFound) {
		lost := r.imageLost(now)
		r.Saved = nil
		return e.unpark(ctx, r, j, whyImageLost, lost)
	}
	if err != nil {
		return err
	}
	return e.imageSeen(ctx, r, j, image)
}

// rest has the tasks taken out of a computer's queue before its image is saved.
// It reports whether they are out. Until then the computer is as it was, so
// giving up loses nothing. The review left this out for a computer that has no
// queue.
func (e *Engine) rest(ctx context.Context, r *Rental, j journal) (bool, error) {
	now := e.now()
	if e.Tasks == nil || slices.ContainsFunc(j, func(op *Operation) bool { return op.has(stepSaveImage) && !op.has(stepRest) }) {
		return true, nil
	}
	if r.RestBy.IsZero() {
		r.RestBy, r.NextTryAt = now.Add(restTime), time.Time{}
	}
	if r.NextTryAt.After(now) {
		return false, nil
	}
	there, bare, err := e.onIt(ctx, r)
	if bare {
		return true, nil
	}
	var ending []Task
	if !errors.Is(err, ErrNotHeard) {
		// Tasks it planned itself are only seen when its own queue answers.
		ending, err = e.Tasks.Rest(ctx, r.ComputerID())
	}
	switch {
	case err == nil && len(ending) == 0:
		return true, nil
	case !now.Before(r.RestBy):
		j.mark(stepRest, stepFailed, whyParkGaveUp, now)
		return false, e.unpark(ctx, r, j, whyParkGaveUp)
	case err != nil:
		slog.Warn("tasks are not out of a queue yet", "rental", r.ID, "error", err)
		r.NextTryAt = now.Add(retryEvery)
		j.mark(stepRest, stepFailed, whyTasksNotOff.said(plain.Of(err, plain.Fault)), now)
	default:
		r.NextTryAt = now.Add(imagePoll)
		j.mark(stepRest, stepWorking, whyTasksEnding.of(titleAmong(there, ending[0])), now)
	}
	return false, e.commit(ctx, r, change{ops: j})
}

// titleAmong is what the computer's own list calls a task.
func titleAmong(tasks []Task, one Task) string {
	if i := slices.IndexFunc(tasks, func(t Task) bool { return t.ID == one.ID }); i >= 0 {
		return tasks[i].Title
	}
	return one.Title
}

// findImage looks for an image whose answer was lost, by the name that only
// this server's image has. It reports whether the image is still missing.
func (e *Engine) findImage(ctx context.Context, r *Rental, from provider.Provider) (lost bool, err error) {
	source, ok := from.(provider.LeftoverSource)
	if !ok {
		return true, nil
	}
	there, err := source.Leftovers(ctx)
	if err != nil {
		return true, err
	}
	for _, left := range there {
		if left.Kind == provider.ResourceImage && left.Name == r.Saved.Name {
			r.Saved.ID, r.Saved.Bytes = left.Resource.ID, left.Bytes
			r.Resources = append(r.Resources, own(provider.ResourceImage, left.Resource.ID))
			return false, nil
		}
	}
	return true, nil
}

func (r *Rental) imageName() string { return "vrooli-" + r.runID() }

func (r *Rental) imageRow(name string) string { return r.imageID() + ":" + name }

// imagePromise holds room for the image a parked computer will have, from the
// moment somebody agrees to it until it is ready. Only then are its size and
// its price known. noImage takes the promise back.
func (r *Rental) imagePromise() limit.Commitment {
	return limit.Commitment{ID: r.imageRow(r.imageName()), RentalID: r.ID, Price: r.ParkPrice, Open: true}
}

// imageLost is what an image cost that the provider had begun and then lost.
// It has a row of its own, because the computer can be parked again.
func (r *Rental) imageLost(now time.Time) limit.Commitment {
	lost := r.imageCommitment(now, false)
	lost.ID += ":" + r.Saved.ID
	return lost
}

func (r *Rental) noImage() []string {
	if r.Saved != nil || r.ParkPrice.Currency == "" {
		return nil
	}
	return []string{r.imageRow(r.imageName())}
}

func (e *Engine) imageSeen(ctx context.Context, r *Rental, j journal, image provider.SavedImage) error {
	now := e.now()
	if image.ID != "" && image.ID != r.Saved.ID {
		// Some providers name the image only when it is ready.
		r.Saved.ID = image.ID
		r.Resources = append(r.Resources, own(provider.ResourceImage, image.ID))
	}
	r.Saved.Bytes, r.Saved.Ready = image.Bytes, image.Ready
	r.NextTryAt = now.Add(imagePoll)
	edit := limit.Edit{}
	if price, err := limit.StoragePrice(image.Monthly); err == nil {
		r.Saved.Price = price
	}
	if image.Ready {
		r.NextTryAt = time.Time{}
		edit.Put = []limit.Commitment{r.imageCommitment(time.Time{}, true)}
		j.mark(stepSaveImage, stepDone, Why{}, now)
	}
	return e.commit(ctx, r, change{edit: edit, ops: j})
}

// imageCommitment counts the image for as long as it is kept.
func (r *Rental) imageCommitment(until time.Time, open bool) limit.Commitment {
	price := r.Saved.Price
	if price.Currency == "" {
		price = limit.Price{Currency: r.Price.Currency, Free: true}
	}
	return limit.Commitment{ID: r.imageRow(r.Saved.Name), RentalID: r.ID, Price: price, From: r.Saved.AskedAt, Until: until, Open: open}
}

// unpark leaves the computer on. Ending it now would lose what the person
// wanted to keep. What an image has cost already stays counted.
func (e *Engine) unpark(ctx context.Context, r *Rental, j journal, why Why, cost ...limit.Commitment) error {
	r.State, r.EndedBy, r.NextTryAt, r.RestBy = On, "", time.Time{}, time.Time{}
	if why.Code != whyParkGaveUp.Code {
		j.mark(stepSaveImage, stepFailed, why, e.now())
	}
	j.refuse(why, nil, "park", "end_after_tasks")
	return e.commit(ctx, r, change{edit: limit.Edit{Put: cost, Drop: r.noImage()}, ops: j})
}

// dropImage lets go of an image that is no longer needed, and counts it until
// the provider confirms it is gone. It reports whether the record changed.
func (e *Engine) dropImage(ctx context.Context, r *Rental) (bool, error) {
	now := e.now()
	if now.Before(r.Saved.NextTryAt) {
		return false, nil
	}
	from, err := e.provider(r.Provider)
	if err != nil {
		return false, err
	}
	closed := r.imageCommitment(now, false)
	if r.Saved.ID != "" {
		if err := endImage(ctx, from, r.Saved.ID); err != nil {
			r.Saved.NextTryAt = now.Add(retryEvery)
			return true, e.commit(ctx, r, change{})
		}
		if owned := r.owns(provider.Resource{Kind: provider.ResourceImage, ID: r.Saved.ID}); owned != nil {
			owned.GoneAt, owned.ConfirmedBy = now, byThisComputer
		}
	}
	r.Saved = nil
	return true, e.commit(ctx, r, change{edit: limit.Edit{Put: []limit.Commitment{closed}}})
}

// restore puts kept files back on a computer that came back.
func (e *Engine) restore(ctx context.Context, r *Rental) error {
	if r.NextTryAt.After(e.now()) {
		return nil
	}
	j, err := e.journal(ctx, r)
	if err != nil {
		return err
	}
	now := e.now()
	made, err := e.copy(ctx, "back:"+r.runID(), Place{"kept", r.FilesFrom}, Place{"rental", r.ID})
	r.NextTryAt = now.Add(retryEvery)
	switch {
	case err != nil:
		j.mark(stepRestore, stepFailed, whyRestoreFailed.said(plain.Of(err, plain.Fault)), now)
	case !made.Done || !made.Verified:
		j.mark(stepRestore, stepWorking, Why{}, now)
	default:
		r.FilesBackAt, r.NextTryAt = now, time.Time{}
		j.mark(stepRestore, stepDone, Why{}, now)
		j.mark(stepCheck, stepDone, Why{}, now)
	}
	return e.commit(ctx, r, change{ops: j})
}

// ---- moving ----

// move carries files to the smaller computer, and only then ends this one.
func (e *Engine) move(ctx context.Context, r *Rental) error {
	now := e.now()
	next, err := e.load(ctx, e.DB, r.MoveTo)
	if err != nil {
		return err
	}
	if next.State == NeverStarted {
		// Nothing takes over, so this one stays as it was.
		r.MoveTo, r.MoveBy = "", time.Time{}
		return e.commit(ctx, r, change{edit: limit.Edit{Put: []limit.Commitment{r.commitment()}}})
	}
	if r.NextTryAt.After(now) {
		return nil
	}
	j, err := e.journal(ctx, r)
	if err != nil {
		return err
	}
	if !next.State.Running() || next.MachineID == "" {
		return nil
	}
	i := slices.IndexFunc(j, func(op *Operation) bool { return op.Kind == "move_to_smaller" })
	if i < 0 {
		return nil
	}
	op := j[i]
	wait := func(kind, state string, why Why) error {
		r.NextTryAt = now.Add(retryEvery)
		j.mark(kind, state, why, now)
		return e.commit(ctx, r, change{ops: j})
	}
	if !op.done(stepCopy) {
		made, err := e.copy(ctx, "move:"+op.ID, Place{"rental", r.ID}, Place{"rental", next.ID})
		if err != nil {
			return wait(stepCopy, stepFailed, whyCopyFailed.said(plain.Of(err, plain.Fault)))
		}
		if !made.Done || !made.Verified {
			return wait(stepCopy, stepWorking, Why{})
		}
		r.Files = Files{State: "copied", Place: next.Name, Bytes: made.Bytes}
		j.mark(stepCopy, stepDone, Why{}, now)
		j.mark(stepCheck, stepDone, Why{}, now)
		return e.commit(ctx, r, change{ops: j})
	}
	if op.has(stepMonitor) && !op.done(stepMonitor) {
		if now.Before(r.MoveBy) {
			return nil // Its tasks could not go on there yet.
		}
		j.mark(stepMonitor, stepSkipped, whyMonitorUnready, now)
	}
	// From here the new computer stands by itself.
	next.MovedFrom = ""
	if err := e.commit(ctx, next, change{}); err != nil {
		return err
	}
	r.MoveTo, r.MovedTo = "", next.ID
	e.beginEnd(r, ByPerson, false)
	return e.commit(ctx, r, change{edit: e.shortened(r), listed: true, ops: j})
}

// ---- leftovers ----

// Deletable says whether a leftover of this kind can be deleted here. The files
// on a disk would have to be copied first, and a disk that belongs to no
// computer cannot be read.
func Deletable(kind provider.ResourceKind) bool { return kind != provider.ResourceDisk }

func (e *Engine) proposeLeftover(ctx context.Context, p *proposal, c *rentalv1.DeleteLeftover) error {
	p.kind = "delete_leftover"
	providerID, res, ok := reconcile.ParseLeftover(c.GetLeftoverId())
	if !ok {
		return invalid("name a leftover from the list")
	}
	from, err := e.provider(providerID)
	if err != nil {
		return invalid("no such provider")
	}
	account, err := e.account(ctx, providerID)
	if err != nil {
		return err
	}
	if refusal := account.mayRent(); refusal != nil {
		p.refuse(refusal.Gate, refusal.Why)
	}
	if !e.allowsMutation(providerID) {
		p.cannot(whyChangesOffAt.of(account.Name))
	}
	left, err := e.findLeftover(ctx, from, res)
	if err != nil {
		return err
	}
	if left == nil {
		p.cannot(whyLeftoverGone)
		return nil
	}
	// Only what this app was given may go. Everything else is reported, and
	// ended by a person on the provider's own site.
	var ours int
	if err := e.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM rental_resources s JOIN rentals r ON r.id=s.rental_id WHERE r.provider=? AND s.kind=? AND s.provider_resource_id=?`, providerID, res.Kind, res.ID).Scan(&ours); err != nil {
		return err
	}
	if ours == 0 {
		p.cannot(whyNotOurs.of(account.Name))
	} else if !Deletable(left.Kind) {
		p.cannot(whyDiskStays.of(account.Name))
	}
	if left.Kind == provider.ResourceImage {
		p.say("files_erased", nil)
	}
	p.steps = plan(stepAskProvider, stepConfirmGone)
	if left.Monthly != nil {
		p.monthly = limit.Money(left.Monthly.Currency, -left.Monthly.Micros)
	}
	p.facts = []any{left.Resource, left.Bytes}
	return nil
}

func (e *Engine) findLeftover(ctx context.Context, from provider.Provider, res provider.Resource) (*provider.Leftover, error) {
	source, ok := from.(provider.LeftoverSource)
	if !ok {
		return nil, nil
	}
	all, err := source.Leftovers(ctx)
	if err != nil {
		return nil, err
	}
	for _, left := range all {
		if left.Resource == res {
			return &left, nil
		}
	}
	return nil, nil
}

// workLeftovers moves every open "delete a leftover" on.
func (e *Engine) workLeftovers(ctx context.Context) error {
	open, err := e.operations(ctx, e.DB, `WHERE kind='delete_leftover' AND state IN (3,6)`)
	if err != nil {
		return err
	}
	var failures []error
	for _, op := range open {
		if op.State == rentalv1.OperationState_OPERATION_STATE_RETRYING && e.now().Before(op.UpdatedAt.Add(retryEvery)) {
			continue
		}
		failures = append(failures, e.deleteLeftover(ctx, op))
	}
	return errors.Join(failures...)
}

func (e *Engine) deleteLeftover(ctx context.Context, op *Operation) error {
	defer e.lock(op.ID)()
	ctx, cancel := context.WithTimeout(ctx, stepTimeout)
	defer cancel()
	now := e.now()
	id := op.Change.GetDeleteLeftover().GetLeftoverId()
	providerID, res, ok := reconcile.ParseLeftover(id)
	if !ok {
		return invalid("name a leftover from the list")
	}
	from, err := e.provider(providerID)
	if err != nil {
		return err
	}
	j := journal{op}
	save := func() error {
		return e.write(ctx, func(tx txn) error {
			if op.State == rentalv1.OperationState_OPERATION_STATE_DONE {
				if _, err := tx.ExecContext(ctx, `UPDATE rental_resources SET confirmed_gone_at=?,confirmed_by=? WHERE kind=? AND provider_resource_id=? AND confirmed_gone_at='' AND rental_id IN (SELECT id FROM rentals WHERE provider=?)`, stamp(now), byThisComputer, res.Kind, res.ID, providerID); err != nil {
					return err
				}
			}
			return e.saveOperation(ctx, tx, op)
		})
	}
	switch {
	case !e.allowsMutation(providerID):
		err = plain.New("changes at this provider are switched off")
	case res.Kind == provider.ResourceImage:
		err = endImage(ctx, from, res.ID)
	default:
		owner, ok := from.(provider.ResourceOwner)
		if !ok {
			err = plain.New("this provider cannot end it")
			break
		}
		err = settled(owner.EndResource(ctx, res), owner.ConfirmGone(ctx, res))
	}
	if err != nil {
		j.mark(stepAskProvider, stepFailed, because(err), now)
		return save()
	}
	j.mark(stepAskProvider, stepDone, Why{}, now)
	j.mark(stepConfirmGone, stepDone, Why{}, now)
	return save()
}
