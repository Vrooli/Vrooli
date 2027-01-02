package rental

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"compute-manager/internal/limit"
	"compute-manager/internal/naming"
	"compute-manager/internal/plain"
	"compute-manager/internal/provider"

	"github.com/google/uuid"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// Actor is who asks. The caller has verified them.
type Actor struct {
	// Owner is whose rentals new ones become.
	Owner string
	// Everything lets the person at this computer see and change all of them,
	// including what was rented for a deployment.
	Everything bool
	// Agent is set when an agent asks, never for a person.
	Agent *Agent
	// SignIn is a person's own proof, for what Treasury must hear from them.
	SignIn string
	// Service is set for another app acting under its own approval.
	Service bool
	// Visitor is a device in the home network that nobody signed in on. It sees
	// what an offer would cost, and nothing of that is kept for a later press.
	Visitor bool
	// Language is the page's Accept-Language. A name made here is written in it.
	Language string
}

func (a Actor) id() string {
	if a.Agent != nil {
		return "agent:" + a.Agent.ID
	}
	return a.Owner
}

// scope is who a review was shown to. Everyone who looks from the person's own
// computer sees the same thing, so a review read before signing in still fits.
func (a Actor) scope() string {
	if a.Agent == nil && a.Everything {
		return "this computer"
	}
	return a.id()
}

func (a Actor) name() string {
	switch {
	case a.Agent != nil && a.Agent.Name != "":
		return a.Agent.Name
	case a.Agent != nil:
		return a.Agent.ID
	case a.Service:
		return a.Owner
	}
	return "person"
}

func (a Actor) may(owner string) bool { return a.Everything || a.Owner == owner }

// proposal is a change worked out in full: what it does to the records, what
// it costs and what a person should know. Nothing has happened yet.
type proposal struct {
	actor  Actor
	change *rentalv1.Change
	kind   string
	// before is the rental as it is, and rentals what the change makes of it.
	before  *Rental
	rentals []*Rental
	edit    limit.Edit
	steps   []Step
	state   rentalv1.OperationState
	// replaces names the kinds of operation this change makes pointless.
	replaces []string
	listed   bool
	about    *sharedv1.Money
	atMost   *sharedv1.Money
	monthly  *sharedv1.Money
	readyAt  time.Time
	backIn   time.Duration
	says     []*rentalv1.Consequence
	refusal  *Refusal
	kept     bool
	// also writes what must stand or fall together with the change.
	also func(txn) error
	// showsFiles means the change decides over a computer's files.
	showsFiles bool
	// rounds are the later rounds this agrees to, leftOut the held rents it
	// takes back, and agreed everything that is then still to come.
	rounds, leftOut []*Operation
	agreed          *rentalv1.AgreedRounds
	// moved is a computer that has not started and gets another time.
	moved *Rental
	// round is set when this rents for a round that was agreed to before.
	round *Operation
	// priceAge is how old a price may be. Zero reads it now, which is right
	// for everything but looking.
	priceAge time.Duration
	// planned are the tasks that leave a computer before they began. Only a
	// review looks for where they go.
	planned []leaving
	// facts is everything the digest binds besides the change itself.
	facts []any
}

func (p *proposal) subject() *Rental {
	if len(p.rentals) == 0 {
		return nil
	}
	return p.rentals[0]
}

func (p *proposal) say(kind string, edit func(*rentalv1.Consequence)) {
	c := &rentalv1.Consequence{Kind: kind}
	if edit != nil {
		edit(c)
	}
	p.says = append(p.says, c)
}

func (p *proposal) refuse(gate Gate, why Why) {
	if p.refusal == nil {
		p.refusal = &Refusal{gate, why}
	}
}

// cannot is a refusal no setting can lift.
func (p *proposal) cannot(why Why) { p.refuse(rentalv1.Gate_GATE_CANNOT, why) }

// digest covers what a review says: who asks, for what, and the facts it was
// worked out from.
func (p *proposal) digest() string {
	raw, _ := proto.MarshalOptions{Deterministic: true}.Marshal(p.change)
	facts, _ := json.Marshal(p.facts)
	h := sha256.New()
	fmt.Fprintf(h, "%q %x %s", p.actor.scope(), raw, facts)
	return "r2-" + hex.EncodeToString(h.Sum(nil))
}

func invalid(format string, args ...any) error { return &InvalidError{fmt.Sprintf(format, args...)} }

// InvalidError is a request that makes no sense, whatever the price.
type InvalidError struct{ Reason string }

func (e *InvalidError) Error() string { return e.Reason }

func (e *Engine) propose(ctx context.Context, actor Actor, c *rentalv1.Change, priceAge time.Duration) (*proposal, error) {
	p := &proposal{actor: actor, change: c, priceAge: priceAge, state: rentalv1.OperationState_OPERATION_STATE_WORKING}
	if actor.Owner == "" && !actor.Everything {
		return nil, ErrForbidden
	}
	if rent := c.GetRent(); rent != nil {
		err := e.proposeRent(ctx, p, rent)
		if errors.Is(err, errRefused) {
			return p, nil
		}
		if err != nil {
			return nil, err
		}
		return p, e.count(p)
	}
	if rounds := c.GetChangeRounds(); rounds != nil {
		return p, e.proposeChangeRounds(ctx, p, rounds)
	}
	if left := c.GetDeleteLeftover(); left != nil {
		return p, e.proposeLeftover(ctx, p, left)
	}
	id, ok := strings.CutPrefix(c.GetComputerId(), computerPrefix)
	if !ok || id == "" {
		return nil, invalid("name a rented computer")
	}
	r, err := e.load(ctx, e.DB, id)
	if err != nil {
		return nil, err
	}
	if !actor.may(r.Owner) {
		return nil, ErrNotFound
	}
	before := *r
	p.before, p.rentals = &before, []*Rental{r}
	p.facts = []any{r.ID, r.State, stamp(r.EndsAt), r.Kept, r.Then, r.MoveTo, r.Price}
	if r.Pending != nil {
		p.cannot(whyEndChangePending)
	}
	switch action := c.Action.(type) {
	case *rentalv1.Change_ChangeEnd:
		err = e.proposeEnd(ctx, p, r, action.ChangeEnd)
	case *rentalv1.Change_Keep:
		err = e.proposeKeep(ctx, p, r)
	case *rentalv1.Change_EndNow:
		err = e.proposeEndNow(ctx, p, r, action.EndNow.GetCopyFiles())
	case *rentalv1.Change_EndAfterTasks:
		err = e.proposeEndAfterTasks(ctx, p, r, action.EndAfterTasks)
	case *rentalv1.Change_Stay:
		err = e.proposeStay(p, r)
	case *rentalv1.Change_Park:
		err = e.proposePark(ctx, p, r)
	case *rentalv1.Change_BringBack:
		err = e.proposeBringBack(ctx, p, r, action.BringBack)
	case *rentalv1.Change_MoveToSmaller:
		err = e.proposeMove(ctx, p, r, action.MoveToSmaller)
	default:
		err = invalid("say what to change")
	}
	if errors.Is(err, errRefused) {
		p.rentals = nil
		return p, nil
	}
	if err != nil {
		return nil, err
	}
	return p, e.count(p)
}

// count works out what the change adds: everything after it, less everything
// that was coming anyway.
func (e *Engine) count(p *proposal) error {
	if p.refusal != nil && p.refusal.Gate == rentalv1.Gate_GATE_CANNOT || len(p.rentals) == 0 {
		return nil
	}
	now := e.now()
	currency := p.rentals[0].Price.Currency
	var about, most, monthly int64
	add := func(r *Rental, sign int64) bool {
		o := r.outlook(now)
		about, most, monthly = about+sign*o.about, most+sign*o.most, monthly+sign*o.monthly
		p.kept = p.kept || sign > 0 && o.kept
		return r.Price.Currency == currency
	}
	for _, r := range p.rentals {
		if !add(r, 1) {
			return nil
		}
	}
	if p.before != nil && !p.before.State.Over() && !add(p.before, -1) {
		return nil
	}
	p.about = limit.Money(currency, about)
	if !p.kept {
		p.atMost = limit.Money(currency, most)
	}
	if monthly != 0 {
		p.monthly = limit.Money(currency, monthly)
	}
	return nil
}

// ---- renting ----

// buy checks that one offer can be rented by this person now, and prices it.
func (e *Engine) buy(ctx context.Context, p *proposal, offerID string) (provider.Provider, provider.Offer, limit.Price, Account, error) {
	fail := func(err error) (provider.Provider, provider.Offer, limit.Price, Account, error) {
		return nil, provider.Offer{}, limit.Price{}, Account{}, err
	}
	providerID, region, size, err := splitOffer(offerID)
	if err != nil {
		return fail(err)
	}
	from, err := e.provider(providerID)
	if err != nil {
		return fail(invalid("no such provider"))
	}
	account, err := e.account(ctx, providerID)
	if err != nil {
		return fail(err)
	}
	if refusal := account.mayRent(); refusal != nil {
		p.refuse(refusal.Gate, refusal.Why)
	}
	if !e.allowsMutation(providerID) {
		p.cannot(whyRentingOff.of(account.Name))
	}
	if _, no := from.(provider.Unjoinable); no {
		p.cannot(whyUnjoinable.of(account.Name))
	} else if e.Bridge == nil {
		p.cannot(whyBridgeNotSetUp)
	} else if !e.Bridge.JoinsRented(ctx) {
		p.cannot(whyBridgeCannotJoin)
	}
	offer, err := e.findOffer(ctx, providerID, region, size, p.priceAge)
	if errors.Is(err, provider.ErrSoldOut) {
		return fail(invalid("%s no longer offers this", account.Name))
	}
	if err != nil && p.refusal != nil {
		return fail(errRefused) // The refusal says why, and no price is needed.
	}
	if err != nil {
		return fail(fmt.Errorf("read prices at %s: %w", account.Name, err))
	}
	// Whoever presses at once gets the start's own answer, which names the next
	// best offer.
	if offer.Available != nil && !*offer.Available && p.priceAge > 0 {
		p.refuse(rentalv1.Gate_GATE_SOLD_OUT, whySoldOutAt.of(account.Name))
	}
	price, err := priceOf(from, offer)
	if err != nil {
		p.cannot(whyNoPriceAt.of(account.Name))
		price = limit.Price{Currency: "USD", Free: true}
	}
	if price.Unit >= time.Hour {
		p.say("billed_by_full_hour", func(c *rentalv1.Consequence) { c.Subject, c.Takes = account.Name, durationpb.New(price.Unit) })
	}
	if !offer.TrafficFree {
		p.say("traffic_extra", func(c *rentalv1.Consequence) { c.Subject = account.Name })
	}
	return from, offer, price, account, nil
}

// errRefused ends a proposal whose refusal is all there is to say.
var errRefused = errors.New("refused")

func splitOffer(id string) (providerID, region, size string, err error) {
	parts := strings.SplitN(id, "/", 3)
	if len(parts) != 3 || slices.Contains(parts, "") {
		return "", "", "", invalid("name an offer from the list")
	}
	return parts[0], parts[1], parts[2], nil
}

func offerID(providerID string, o provider.Offer) string {
	return providerID + "/" + o.Region + "/" + o.Size
}

func (e *Engine) proposeRent(ctx context.Context, p *proposal, rent *rentalv1.Rent) error {
	p.kind = "rent"
	from, offer, price, account, err := e.buy(ctx, p, rent.GetOfferId())
	if err != nil {
		return err
	}
	asked, err := e.startAt(rent.GetStartAt())
	if err != nil {
		return err
	}
	start := asked
	var t term
	var tasks []string
	switch term := rent.Term.(type) {
	case *rentalv1.Rent_Duration:
		d := term.Duration.AsDuration()
		if !term.Duration.IsValid() || d < time.Minute {
			return invalid("say how long you need it")
		}
		t = forTime(start, d, price)
	case *rentalv1.Rent_ForTasks:
		f := term.ForTasks
		if tasks = f.GetTaskIds(); len(tasks) == 0 {
			return invalid("name the tasks it is for")
		}
		if start, t, err = tasksTerm(f, asked, e.now(), offer, price); err != nil {
			return err
		}
		if why, can := e.takesTasks(ctx, offer); !can {
			p.cannot(why)
		} else {
			p.say("ends_without_tasks", func(c *rentalv1.Consequence) { c.Takes = durationpb.New(monitorSetup) })
		}
	case *rentalv1.Rent_Keep:
		if !term.Keep {
			return invalid("say how long you need it")
		}
		if p.actor.Agent != nil || p.actor.Service {
			p.cannot(whyPersonOnlyKeep)
		}
		t = forever
	default:
		return invalid("say how long you need it, or choose to keep it on")
	}
	r := e.newRental(p.actor, from.Name(), offer, price, account.Payer, start)
	if len(tasks) > 0 {
		r.TaskIDs, r.TaskTitles = tasks, titles(e.known(ctx, tasks))
	}
	r.Name = strings.TrimSpace(rent.GetName())
	if naming.Given(r.Name, machineOf(offer)) {
		if r.Name, err = e.freeName(ctx, naming.Plain(r.Name)); err != nil {
			return err
		}
	}
	t.on(r)
	r.Copying = Copying{Off: rent.CopyFiles != nil && !rent.GetCopyFiles(), Folder: FilesFolder}
	e.foresee(ctx, p, r)
	p.rentals = []*Rental{r}
	p.edit.Put = []limit.Commitment{r.commitment()}
	if r.State == Held {
		p.state = rentalv1.OperationState_OPERATION_STATE_HELD
	}
	p.steps = plan(stepCreate, stepJoin, stepMonitor)
	p.readyAt = start.Add(setupTime(offer))
	if len(tasks) > 0 {
		p.readyAt = start.Add(taskSetup(offer))
	}
	p.facts = []any{price, offer.TaxBasis, account.Payer}
	e.sayOnlyWhileOn(ctx, p, r, account)
	return e.proposeRounds(ctx, p, r, rent, asked)
}

// forever is only ever chosen by a person, by name.
var forever = term{kept: true}

// startAt is now, or a later moment to hold the start until.
func (e *Engine) startAt(at *timestamppb.Timestamp) (time.Time, error) {
	now := e.now()
	if at == nil {
		return now, nil
	}
	if !at.IsValid() || at.AsTime().Before(now.Add(-time.Minute)) {
		return time.Time{}, invalid("choose a start that has not passed")
	}
	return latest(now, at.AsTime()), nil
}

func (e *Engine) newRental(actor Actor, providerID string, offer provider.Offer, price limit.Price, payer sharedv1.Payer, start time.Time) *Rental {
	image := e.imageFor(providerID)
	r := &Rental{ID: uuid.NewString(), Owner: actor.Owner, Purpose: ForPerson, Provider: providerID, Payer: payer, State: Starting, Region: offer.Region, Size: offer.Size, Image: image, StartsAt: start}
	r.Offer, r.Price, r.Run = offer, price, 1
	r.Spec = provider.Spec{Region: offer.Region, Size: offer.Size, IPv4: true, Image: image, SSHUser: "root"}
	if start.After(e.now()) {
		r.State = Held
	}
	return r
}

// imageFor is the system a new server at this provider starts with, in the
// provider's own name for it. A provider that names none gets the shared one.
func (e *Engine) imageFor(providerID string) string {
	if e.Providers != nil {
		if p, err := e.Providers.Get(providerID); err == nil {
			if named, ok := p.(provider.DefaultImager); ok {
				if name := named.DefaultImage(); name != "" {
					return name
				}
			}
		}
	}
	return DefaultImage
}

// DefaultImage is the system a rented computer starts with, for a provider that
// does not name one of its own.
const DefaultImage = "ubuntu-24.04"

// A 30-day month, for the "each month" figure of a computer that is kept.
var (
	monthStart = time.Date(2025, time.June, 1, 0, 0, 0, 0, time.Local)
	monthEnd   = time.Date(2025, time.July, 1, 0, 0, 0, 0, time.Local)
)

func (e *Engine) sayOnlyWhileOn(ctx context.Context, p *proposal, r *Rental, account Account) {
	if r.Kept {
		return
	}
	watching := e.watching(ctx)
	if !watching.Chosen || !watching.Awake {
		p.say("only_while_on", nil)
	} else if account.FullKeyOnly {
		p.say("full_key_held", func(c *rentalv1.Consequence) { c.Subject = account.Name })
	}
}

func (e *Engine) watching(ctx context.Context) Watching {
	if e.Watch == nil {
		return Watching{}
	}
	w, err := e.Watch.Watching(ctx)
	if err != nil {
		// Someone was chosen as far as anyone knows, and cannot be asked.
		return Watching{Chosen: true}
	}
	return w
}

// ---- end times ----

func (e *Engine) proposeEnd(ctx context.Context, p *proposal, r *Rental, c *rentalv1.ChangeEnd) error {
	p.kind = "change_end"
	at := c.GetEndsAt()
	if c.CopyFiles != nil {
		if !r.State.Running() && r.State != Held && r.State != Starting && r.State != Returning {
			p.cannot(whyNotOn)
			return nil
		}
		r.Copying.Off = !c.GetCopyFiles()
		if at == nil {
			e.foresee(ctx, p, r)
			p.state = rentalv1.OperationState_OPERATION_STATE_DONE
			return nil
		}
	}
	if at == nil || !at.IsValid() || !at.AsTime().After(e.now()) {
		return invalid("choose an end that has not passed")
	}
	if !r.State.Running() && r.State != Held && r.State != Starting && r.State != Returning {
		p.cannot(whyNotOn)
		return nil
	}
	end := at.AsTime().UTC()
	if !end.After(r.StartsAt) {
		return invalid("it cannot end before it starts")
	}
	t := term{about: end, latest: end}
	if len(r.TaskIDs) > 0 || r.State == Leaving {
		// It still ends with its tasks, so this end gets the same slack.
		t.latest = end.Add(end.Sub(latest(e.now(), r.StartsAt))/4 + finishReserve)
	}
	e.retime(ctx, p, r, t, "", "")
	e.foresee(ctx, p, r)
	if r.State.Running() {
		e.sayTasksPast(ctx, p, r, end)
	}
	return nil
}

func (e *Engine) proposeKeep(ctx context.Context, p *proposal, r *Rental) error {
	p.kind = "keep"
	if p.actor.Agent != nil || p.actor.Service {
		p.cannot(whyPersonOnlyKeep)
	}
	if !r.State.Running() && r.State != Held && r.State != Starting && r.State != Returning {
		p.cannot(whyNotOn)
		return nil
	}
	e.retime(ctx, p, r, forever, "", "")
	return nil
}

// retime gives a rental a new end. A later one waits for the watcher when one
// is chosen, because a watcher that has not heard would end it at the old time.
func (e *Engine) retime(ctx context.Context, p *proposal, r *Rental, t term, state State, then string) {
	next := *r
	t.on(&next)
	later := !r.Kept && (t.kept || t.latest.After(r.EndsAt))
	p.edit.Put = append(p.edit.Put, next.commitment())
	p.steps, p.listed = nil, true
	if later && r.ServerID != "" && e.watching(ctx).Chosen {
		r.Pending = &PendingEnd{EndsAt: next.EndsAt, AboutEndAt: next.AboutEndAt, Kept: t.kept, State: state, Then: then}
		p.steps = plan(stepTellWatcher)
		p.facts = append(p.facts, "later")
		return
	}
	r.EndsAt, r.AboutEndAt, r.Kept, r.AtMost = next.EndsAt, next.AboutEndAt, next.Kept, next.AtMost
	if state != "" {
		r.State, r.Then = state, then
	}
	p.state = rentalv1.OperationState_OPERATION_STATE_DONE
}

// ---- ending ----

func (e *Engine) proposeEndNow(ctx context.Context, p *proposal, r *Rental, copyFiles bool) error {
	p.kind = "end_now"
	if r.State.Over() {
		p.cannot(whyEnded)
		return nil
	}
	if r.State == Held {
		return invalid("it has not started. Cancel it instead, at no cost")
	}
	if r.State == Ending {
		p.cannot(whyEnding)
		return nil
	}
	p.steps = plan(stepAskProvider, stepConfirmGone)
	if r.State == StillCharging {
		// It is being ended and that failed. Asking again tries now, and
		// changes nothing else.
		r.NextTryAt = time.Time{}
		return nil
	}
	if copyFiles {
		if !r.State.Running() {
			p.cannot(whyFilesNeedItOn)
			return nil
		}
		if err := e.sayCopy(ctx, p, r, Place{"rental", r.ID}, Place{"kept", r.ID}); err != nil {
			return nil
		}
		p.steps = append(plan(stepCopy), p.steps...)
	} else if r.State.Running() || r.State == Parked {
		p.say("files_erased", nil)
	}
	e.beginEnd(r, ByPerson, copyFiles)
	r.Copying.Off = !copyFiles
	e.foresee(ctx, p, r)
	if r.Saved != nil {
		r.Saved.Dropping = true
	}
	if !copyFiles {
		p.edit.Put = append(p.edit.Put, r.commitment())
	}
	p.listed = true
	p.replaces = []string{"rent", "bring_back", "end_after_tasks", "park"}
	e.sayEnds(ctx, p, r)
	return nil
}

// beginEnd starts the end. With a copy to make first, the computer keeps its
// own end time: until then nothing is deleted, and after it nothing waits.
func (e *Engine) beginEnd(r *Rental, by string, copyFirst bool) {
	now := e.now()
	r.State, r.EndedBy, r.EndingSince = Ending, by, now
	r.Then, r.CopyFirst, r.Pending = "", copyFirst, nil
	r.AskedEnd, r.FoundGoneAt = false, time.Time{}
	r.NextTryAt, r.LastTryAt, r.Tries = time.Time{}, time.Time{}, 0
	r.failed(Why{})
	if !copyFirst {
		r.noLongerNeeded(now)
	}
}

// noLongerNeeded sets the end to now. A watcher may then finish the job.
func (r *Rental) noLongerNeeded(now time.Time) {
	if r.Kept || r.EndsAt.After(now) {
		r.Kept, r.EndsAt = false, now
	}
}

func (e *Engine) proposeEndAfterTasks(ctx context.Context, p *proposal, r *Rental, c *rentalv1.EndAfterTasks) error {
	p.kind = "end_after_tasks"
	if !r.State.Running() {
		p.cannot(whyNotOn)
		return nil
	}
	then := thenEnd
	r.Copying.Off = !c.GetPark() && !c.GetCopyFiles()
	switch {
	case c.GetPark():
		then = thenPark
		if !e.canSaveImage(p, r) {
			return nil
		}
		p.sayAddressChanges(r)
		if err := e.priceImage(ctx, p, r); err != nil {
			return err
		}
	case c.GetCopyFiles():
		then = thenCopy
		if err := e.sayCopy(ctx, p, r, Place{"rental", r.ID}, Place{"kept", r.ID}); err != nil {
			return nil
		}
	}
	tasks, bare, err := e.onIt(ctx, r)
	if err != nil {
		p.cannot(tasksUnread(err, "when the tasks are done. Choose an end time instead."))
		return nil
	}
	now := e.now()
	last := now
	for _, task := range tasks {
		if task.AlwaysOn {
			p.cannot(whyRunsAllTheTime.of(task.typed()))
			return nil
		}
		if !task.Finished {
			last = latest(last, task.EndsAt)
			p.say("task_waits", func(c *rentalv1.Consequence) { c.Subject, c.SubjectId = task.typed(), task.ID })
		}
	}
	t := term{about: last, latest: r.EndsAt, kept: r.Kept}
	if !r.Kept {
		// The tasks may need longer than it was rented for. That is priced now.
		t.latest = latest(r.EndsAt, now.Add(withSlack(last.Sub(now))+finishReserve))
	}
	e.retime(ctx, p, r, t, Leaving, then)
	if r.Pending == nil {
		r.State, r.Then, r.AboutEndAt = Leaving, then, last
	}
	p.state = rentalv1.OperationState_OPERATION_STATE_WORKING
	p.steps = append(p.steps, plan(endSteps(then, bare)...)...)
	e.sayTheirs(ctx, p, r)
	e.foresee(ctx, p, r)
	return nil
}

// endSteps are the steps after the tasks. A computer that is bare has no queue
// to empty before it is parked.
func endSteps(then string, bare bool) []string {
	switch then {
	case thenPark:
		if bare {
			return []string{stepSaveImage, stepCheck, stepAskProvider, stepConfirmGone}
		}
		return []string{stepRest, stepSaveImage, stepCheck, stepAskProvider, stepConfirmGone}
	case thenCopy:
		return []string{stepCopy, stepAskProvider, stepConfirmGone}
	}
	return []string{stepAskProvider, stepConfirmGone}
}

func (e *Engine) proposeStay(p *proposal, r *Rental) error {
	p.kind = "stay"
	switch {
	case r.State == Leaving && r.MoveTo == "":
	case r.State == Ending && r.CopyFirst:
	default:
		p.cannot(whyNotLeaving)
		return nil
	}
	r.State, r.Then, r.CopyFirst, r.EndedBy, r.EndingSince = On, "", false, "", time.Time{}
	if len(r.TaskIDs) == 0 {
		r.AboutEndAt = r.EndsAt
	}
	p.edit.Drop = append(p.edit.Drop, r.noImage()...)
	p.state = rentalv1.OperationState_OPERATION_STATE_DONE
	p.replaces = []string{"end_after_tasks", "end_now"}
	return nil
}

// ---- parking and coming back ----

// sayAddressChanges says that the address a computer has, or had, is not kept:
// whatever comes back is a new server with an address of its own.
func (p *proposal) sayAddressChanges(r *Rental) {
	if r.Address != "" {
		p.say("address_changes", func(c *rentalv1.Consequence) { c.Subject, c.SubjectId = r.Address, r.ComputerID() })
	}
}

func (e *Engine) canSaveImage(p *proposal, r *Rental) bool {
	from, err := e.provider(r.Provider)
	if _, ok := from.(provider.ImageKeeper); err != nil || !ok {
		p.cannot(whyCannotPark)
		return false
	}
	return true
}

// priceImage puts the image a parked computer keeps into the price that is
// agreed to. It is priced by the whole disk, which is the most it can be.
func (e *Engine) priceImage(ctx context.Context, p *proposal, r *Rental) error {
	from, err := e.provider(r.Provider)
	if err != nil {
		return err
	}
	pricer, ok := from.(provider.ImagePricer)
	if !ok || r.Offer.DiskBytes <= 0 {
		p.cannot(whyParkPriceUnknown)
		return nil
	}
	monthly, err := pricer.ImageMonthly(ctx, r.Offer.DiskBytes)
	if err != nil {
		return fmt.Errorf("read what keeping a copy costs: %w", err)
	}
	price, err := limit.StoragePrice(monthly)
	if err != nil || price.Currency != r.Price.Currency {
		p.cannot(whyParkPriceUnknown)
		return nil
	}
	r.ParkPrice = price
	p.facts = append(p.facts, price)
	if r.Saved == nil {
		p.edit.Put = append(p.edit.Put, r.imagePromise())
	}
	return nil
}

func (e *Engine) proposePark(ctx context.Context, p *proposal, r *Rental) error {
	p.kind = "park"
	if !r.State.Running() {
		p.cannot(whyNotOn)
		return nil
	}
	if !e.canSaveImage(p, r) {
		return nil
	}
	if err := e.priceImage(ctx, p, r); err != nil {
		return err
	}
	bare := e.sayRests(ctx, p, r)
	p.sayAddressChanges(r)
	t := term{about: e.now(), latest: latest(r.EndsAt, e.now().Add(parkTime)), kept: r.Kept}
	e.retime(ctx, p, r, t, Parking, "")
	p.backIn = setupTime(r.Offer)
	if slices.ContainsFunc(p.says, func(c *rentalv1.Consequence) bool { return c.Kind == "website_offline" }) {
		p.backIn += websiteBack
	}
	p.state = rentalv1.OperationState_OPERATION_STATE_WORKING
	p.steps = append(p.steps, plan(endSteps(thenPark, bare)...)...)
	p.replaces = []string{"end_after_tasks"}
	return nil
}

func (e *Engine) proposeBringBack(ctx context.Context, p *proposal, r *Rental, c *rentalv1.BringBack) error {
	p.kind = "bring_back"
	parked := r.State == Parked && r.Saved != nil && r.Saved.Ready && !r.Saved.Dropping
	kept := r.State == Ended && r.Files.State == "copied" && r.Files.KeptUntil.After(e.now())
	if !parked && !kept {
		p.cannot(whyNothingKept)
		return nil
	}
	if kept {
		back, err := e.broughtBack(ctx, r)
		if err != nil {
			return err
		}
		if back != nil {
			p.cannot(whyAlreadyBack.of(back.Name))
			return nil
		}
	}
	_, offer, price, account, err := e.buy(ctx, p, r.Provider+"/"+r.Region+"/"+r.Size)
	if err != nil {
		return err
	}
	p.sayAddressChanges(r)
	start := e.now()
	var t term
	switch {
	case c.GetKeep():
		if p.actor.Agent != nil || p.actor.Service {
			p.cannot(whyPersonOnlyKeep)
		}
		t = forever
	case c.GetDuration().IsValid() && c.GetDuration().AsDuration() >= time.Minute:
		t = forTime(start, c.GetDuration().AsDuration(), price)
	default:
		return invalid("say how long you need it, or choose to keep it on")
	}
	if parked && r.CreditMinutes > 0 {
		p.cannot(whyStillSettling)
		return nil
	}
	if parked {
		r.ReservationID = ""
		r.EarlierMicros = e.spent(ctx, r).GetMicros()
		r.Run++
		r.Copying = Copying{Off: r.Copying.Off, Folder: r.Copying.Folder}
		r.State, r.StartsAt, r.StartedAt, r.AskedAt = Returning, start, time.Time{}, time.Time{}
		r.ServerID, r.Address, r.MachineID, r.ResourcesKnown = "", "", "", false
		r.Offer, r.Price, r.EndedBy, r.EndingSince = offer, price, "", time.Time{}
		r.AskedEnd, r.FoundGoneAt = false, time.Time{}
		p.steps = plan(stepCreate, stepJoin, stepMonitor, stepCheck)
	} else {
		old := r
		if err := e.sayCopy(ctx, p, old, Place{"kept", old.ID}, Place{"rental", ""}); err != nil {
			return nil
		}
		r = e.newRental(p.actor, old.Provider, offer, price, account.Payer, start)
		r.Name, r.Owner, r.FilesFrom, r.Purpose = old.Name, old.Owner, old.ID, old.Purpose
		p.rentals = []*Rental{r}
		p.steps = plan(stepCreate, stepJoin, stepMonitor, stepRestore, stepCheck)
	}
	t.on(r)
	p.edit.Put = append(p.edit.Put, r.commitment())
	p.readyAt = start.Add(setupTime(offer))
	p.facts = append(p.facts, price, offer.TaxBasis)
	e.sayOnlyWhileOn(ctx, p, r, account)
	return nil
}

// ---- moving to a smaller one ----

func (e *Engine) proposeMove(ctx context.Context, p *proposal, r *Rental, c *rentalv1.MoveToSmaller) error {
	p.kind = "move_to_smaller"
	if r.State != On || r.MoveTo != "" {
		p.cannot(whyCannotMoveNow)
		return nil
	}
	from, offer, price, account, err := e.buy(ctx, p, c.GetOfferId())
	if err != nil {
		return err
	}
	start, err := e.startAt(c.GetStartAt())
	if err != nil {
		return err
	}
	tasks, _, err := e.onIt(ctx, r)
	website := r.Purpose == ForDeployment || slices.ContainsFunc(tasks, func(t Task) bool { return t.AlwaysOn })
	switch {
	case err != nil:
		p.cannot(tasksUnread(err, "what runs there."))
		return nil
	case website:
		p.cannot(whyWebsiteThere)
		return nil
	}
	if slices.ContainsFunc(tasks, func(t Task) bool { return !t.Finished }) {
		if why, can := e.takesTasks(ctx, offer); !can {
			p.cannot(why)
			return nil
		}
	}
	// The new computer has no id yet. Its files are planned from the old one.
	if err := e.sayCopy(ctx, p, r, Place{"rental", r.ID}, Place{"rental", ""}); err != nil {
		return nil
	}
	next := e.newRental(p.actor, from.Name(), offer, price, account.Payer, start)
	next.Name, next.Owner, next.Purpose, next.Deployment, next.MovedFrom = r.Name, r.Owner, r.Purpose, r.Deployment, r.ID
	t := term{kept: r.Kept, about: r.EndsAt, latest: r.EndsAt}
	if !r.Kept && !r.EndsAt.After(start.Add(setupTime(offer))) {
		p.cannot(whyEndsBeforeMove)
		return nil
	}
	t.on(next)
	// Both are paid for while the files move. After that only the new one is.
	r.MoveBy = start.Add(moveOverlap)
	p.edit.Put = []limit.Commitment{next.commitment(), r.commitment()}
	for _, task := range tasks {
		switch {
		case task.Finished:
		case task.Running:
			p.sayTask("task_starts_over", task).Destination = next.Name
		default:
			p.sayTask("task_moves", task).Destination = next.Name
		}
	}
	e.sayTheirs(ctx, p, r)
	p.rentals = []*Rental{r, next}
	r.MoveTo = next.ID
	p.steps = plan(stepCreate, stepJoin, stepMonitor, stepCopy, stepCheck, stepAskProvider, stepConfirmGone)
	p.readyAt = start.Add(setupTime(offer))
	p.facts = append(p.facts, price, offer.TaxBasis)
	if next.State == Held {
		p.state = rentalv1.OperationState_OPERATION_STATE_HELD
	}
	return nil
}

// ---- what a person should know ----

var errNoCopy = errors.New("no copy")

// sayCopy plans a copy, or refuses the change when it cannot work.
func (e *Engine) sayCopy(ctx context.Context, p *proposal, r *Rental, from, to Place) error {
	if e.Copier == nil {
		p.cannot(whyCannotCopyYet)
		return errNoCopy
	}
	bytes, takes, err := e.Copier.Plan(ctx, from, to)
	if err != nil {
		p.cannot(whyFilesCannotCopy.said(plain.Of(err, plain.Fault)))
		return errNoCopy
	}
	if from.Kind == "rental" && to.Kind == "kept" {
		r.Copying.Bytes, r.Copying.Takes, r.Copying.MeasuredAt = bytes, takes, e.now()
	}
	p.sayCopied(r.Name, r.ComputerID(), bytes, takes)
	return nil
}

func (p *proposal) sayCopied(name, id string, bytes int64, takes time.Duration) {
	p.say("files_copied", func(c *rentalv1.Consequence) {
		c.Subject, c.SubjectId, c.Bytes, c.Takes = name, id, bytes, durationpb.New(takes)
	})
}

func (e *Engine) tasksOn(ctx context.Context, r *Rental) ([]Task, error) {
	if e.Tasks == nil {
		return nil, errors.New("tasks cannot be read")
	}
	return e.Tasks.On(ctx, r.ComputerID(), r.MachineID != "")
}

// onIt is what a computer has to do. bare says that nothing there could ever
// run a task. Its queue is silent then because it has none, and that hides
// nothing.
func (e *Engine) onIt(ctx context.Context, r *Rental) (tasks []Task, bare bool, err error) {
	tasks, err = e.tasksOn(ctx, r)
	if err == nil && r.MachineID != "" || slices.ContainsFunc(tasks, func(t Task) bool { return !t.Finished && !t.Outside }) {
		return tasks, false, err
	}
	if there, asked := e.hasMonitor(ctx, r); there || asked != nil {
		return tasks, false, err
	}
	if errors.Is(err, ErrNotHeard) {
		err = nil
	}
	return tasks, true, err
}

// hasMonitor says whether System Monitor is on a computer. What the rental's
// own record says counts first. Somebody may have put it there by hand, and
// only the computer knows that.
func (e *Engine) hasMonitor(ctx context.Context, r *Rental) (bool, error) {
	steps, err := e.monitorSteps(ctx, r)
	if err != nil || slices.ContainsFunc(steps, func(s Step) bool { return s.State == stepDone }) {
		return err == nil, err
	}
	if r.MachineID == "" {
		// Tasks are only ever sent to a computer that joined.
		return false, nil
	}
	if slices.ContainsFunc(steps, func(s Step) bool { return s.State == stepTodo || s.State == stepWorking }) {
		// It is on its way there.
		return true, nil
	}
	if e.Programs == nil {
		return false, errors.New("nobody can ask that computer")
	}
	return e.Programs.HasMonitor(ctx, r.ComputerID(), r.MachineID)
}

// known is what System Monitor says about these tasks, or nothing.
func (e *Engine) known(ctx context.Context, ids []string) []Task {
	if e.Tasks == nil {
		return nil
	}
	tasks, err := e.Tasks.Get(ctx, ids)
	if err != nil {
		return nil
	}
	return tasks
}

func titles(tasks []Task) (out []string) {
	for _, t := range tasks {
		out = append(out, t.Title)
	}
	return out
}

// sayEnds names everything that stops with a computer.
func (e *Engine) sayEnds(ctx context.Context, p *proposal, r *Rental) {
	e.sayGoesOff(ctx, p, r, func(task Task) {
		if task.planned() {
			p.sayLeaves(task, r)
			return
		}
		p.sayTask("task_ends", task)
	})
}

// sayRests names the tasks that stay with a computer while it is parked, and
// what waiting for it does to each. It reports whether none can be there.
func (e *Engine) sayRests(ctx context.Context, p *proposal, r *Rental) bool {
	bare, empty := e.sayGoesOff(ctx, p, r, func(task Task) {
		switch {
		case task.Itself:
			p.sayTask("task_may_repeat", task)
		case task.Running:
			p.sayTask("task_starts_over", task)
		case !task.At.IsZero():
			p.sayTask("task_misses", task).At = timestamppb.New(task.At)
		default:
			p.sayTask("task_stays", task)
		}
	})
	if bare && empty {
		p.say("no_tasks", nil)
	}
	return bare
}

func (p *proposal) sayTask(kind string, task Task) *rentalv1.Consequence {
	var said *rentalv1.Consequence
	p.say(kind, func(c *rentalv1.Consequence) {
		c.Subject, c.SubjectId = task.typed(), task.ID
		said = c
	})
	return said
}

// sayGoesOff says what is lost while a computer is off, and leaves it to tell
// what becomes of each task. empty is true when it is known that nothing at all
// runs there.
func (e *Engine) sayGoesOff(ctx context.Context, p *proposal, r *Rental, tell func(Task)) (bare, empty bool) {
	e.sayTheirs(ctx, p, r)
	if r.Purpose == ForDeployment {
		p.say("deployment_ends", func(c *rentalv1.Consequence) { c.Subject, c.SubjectId = r.Deployment, r.ComputerID() })
	}
	if e.watching(ctx).ComputerID == r.ComputerID() {
		p.say("watcher_lost", func(c *rentalv1.Consequence) { c.Subject, c.SubjectId = r.Name, r.ComputerID() })
	}
	tasks, bare, err := e.onIt(ctx, r)
	if err != nil {
		p.say("tasks_unknown", nil)
	}
	for _, task := range tasks {
		switch {
		case task.Finished:
		case task.AlwaysOn:
			p.sayTask("website_offline", task)
		default:
			tell(task)
		}
	}
	return bare, err == nil && !slices.ContainsFunc(tasks, func(t Task) bool { return !t.Finished })
}

// leaving is what a review says about one planned task that has to go.
type leaving struct {
	from string
	says *rentalv1.Consequence
}

func (p *proposal) sayLeaves(task Task, r *Rental) {
	p.say("task_waits", func(c *rentalv1.Consequence) {
		c.Subject, c.SubjectId = task.typed(), task.ID
		p.planned = append(p.planned, leaving{r.ComputerID(), c})
	})
}

// findPlaces says where the planned tasks go. When nobody can tell, they go back
// to waiting, and that is what the review says already.
func (e *Engine) findPlaces(ctx context.Context, p *proposal) {
	var wg sync.WaitGroup
	for _, l := range p.planned {
		wg.Go(func() {
			spot, err := e.Tasks.NextPlace(ctx, l.says.SubjectId, l.from)
			if err != nil {
				slog.Warn("no other place could be looked for", "task", l.says.SubjectId, "error", err)
				return
			}
			if spot.Name != "" {
				l.says.Kind, l.says.Destination = "task_moves", spot.Name
				if !spot.At.IsZero() {
					l.says.At = timestamppb.New(spot.At)
				}
			}
		})
	}
	wg.Wait()
}

// learnTheirs reads what a person attached. It is kept with the rental, so the
// receipt can still name it when somebody else ended the server.
func (e *Engine) learnTheirs(ctx context.Context, r *Rental, from provider.Provider) {
	source, ok := from.(provider.AttachedSource)
	if !ok || r.ServerID == "" {
		return
	}
	there, err := source.Attached(ctx, r.ServerID)
	if err != nil {
		return // What was read last still stands.
	}
	r.Theirs = nil
	for _, t := range there {
		if r.owns(t.Resource) == nil {
			r.Theirs = append(r.Theirs, Theirs{t.Resource, t.Name, t.Bytes, t.Monthly})
		}
	}
	slices.SortFunc(r.Theirs, func(a, b Theirs) int { return strings.Compare(a.ID, b.ID) })
}

// sayTheirs names what stays at the provider and goes on charging there.
func (e *Engine) sayTheirs(ctx context.Context, p *proposal, r *Rental) {
	if from, err := e.provider(r.Provider); err == nil {
		e.learnTheirs(ctx, r, from)
	}
	for _, t := range r.Theirs {
		p.say("stays_yours", func(c *rentalv1.Consequence) {
			c.Subject, c.SubjectId, c.Destination, c.Bytes, c.Monthly = t.called(), string(t.Kind)+":"+t.ID, r.Provider, t.Bytes, t.Monthly
		})
	}
}

func (e *Engine) sayTasksPast(ctx context.Context, p *proposal, r *Rental, end time.Time) {
	tasks, _ := e.tasksOn(ctx, r)
	for _, task := range tasks {
		switch {
		case task.Finished || !task.AlwaysOn && !task.EndsAt.After(end):
		case task.planned():
			p.sayLeaves(task, r)
		default:
			p.say("task_ends", func(c *rentalv1.Consequence) {
				c.Subject, c.SubjectId, c.At = task.typed(), task.ID, timestamppb.New(end)
			})
		}
	}
}

func latest(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}
