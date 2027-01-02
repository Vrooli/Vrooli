package rental

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"time"

	"compute-manager/internal/limit"
	"compute-manager/internal/plain"
	"compute-manager/internal/provider"

	accountsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/accounts"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
)

type Gate = rentalv1.Gate

// Engine is the one engine for renting. DB, Providers, Limit and Accounts are
// required. Every other part may be nil, and then what needs it is refused
// with a plain reason.
type Engine struct {
	DB        *sql.DB
	Providers *provider.Registry
	Limit     *limit.Gate
	Accounts  Accounts
	Effects   Effects
	Prices    provider.PriceCatalogue
	Watch     Watch
	Tasks     Tasks
	Copier    Copier
	Bridge    Bridge
	Programs  Programs
	Credits   Credits
	Allowance Allowance
	// Ready is a provider's own check before another app's order.
	Ready func(ctx context.Context, providerID, region, size string) (bool, error)
	// OrderCap is what one deployment order may cost in a month.
	OrderCap Cap
	// CreditCeiling is how many minutes of Vrooli credit may be held at once.
	CreditCeiling int64
	// CreditWindow is how long one hold on credit lasts. A day when it is zero.
	CreditWindow time.Duration
	Now          func() time.Time

	locks sync.Map
	// leaving holds the computers Bridge has not let go of yet.
	leaving sync.Map
	wake    chan struct{}
	once    sync.Once
	market  market
}

const (
	// endMargin is the time an end can take: the wait for the next look, the
	// provider's delete and the proof. It is priced, so an end that uses it
	// still stays under "at most".
	endMargin = 3 * time.Minute
	// finishReserve is kept back from a task's time to bring its files home.
	finishReserve = 10 * time.Minute
	// usualSetup is used when a provider does not say how long a start takes.
	usualSetup = 5 * time.Minute
	// monitorSetup is allowed for System Monitor to be built and started on a
	// computer that joined. No task runs before that.
	monitorSetup = 10 * time.Minute
	// websiteBack is how long the queue of a computer that is back can take to
	// notice that a website of its own no longer runs.
	websiteBack = 5 * time.Minute
	reviewLife  = 10 * time.Minute
	retryEvery  = time.Minute
	// watcherWord is how long a record stays open for the watcher to say that
	// it ended the server, and when.
	watcherWord = 10 * time.Minute
	// A server whose create reply was lost shows up in the provider's own list
	// well within this time. After it, there is no such server.
	lostAfter = 15 * time.Minute
	// A held start that is this late is not started. Nobody expects to pay for
	// a night's work in the morning.
	startGrace = time.Hour
	// parkTime is allowed for saving an image before the end time wins.
	parkTime = 2 * time.Hour
	// restTime is allowed for tasks to leave the queue of a computer that is
	// being parked. After it the computer stays on, with everything it has.
	restTime = 30 * time.Minute
	// moveOverlap is how long both computers are paid for while files move.
	moveOverlap = 24 * time.Hour
	seenEvery   = 15 * time.Minute
	stepTimeout = 2 * time.Minute
)

func (e *Engine) now() time.Time {
	if e.Now != nil {
		return e.Now().UTC()
	}
	return time.Now().UTC()
}

// Left is how long a rental still has. It is nothing for one that is over or
// has no end.
func (e *Engine) Left(r *Rental) time.Duration {
	if r.State.Over() || r.EndsAt.IsZero() {
		return 0
	}
	return max(0, r.EndsAt.Sub(e.now()))
}

// Woken is signalled when there is work that should not wait for the next
// regular look.
func (e *Engine) Woken() <-chan struct{} {
	e.once.Do(func() { e.wake = make(chan struct{}, 1) })
	return e.wake
}

func (e *Engine) nudge() {
	e.Woken()
	select {
	case e.wake <- struct{}{}:
	default:
	}
}

// Tick looks at everything that is not over and does what is due. One slow or
// broken provider never holds back another rental's end.
func (e *Engine) Tick(ctx context.Context) error {
	var ids []string
	rows, err := e.DB.QueryContext(ctx, `SELECT id FROM rentals WHERE state NOT IN ('ended','never_started') OR (reservation_id<>'' AND json_extract(detail_json,'$.credit_minutes')>0) OR json_extract(detail_json,'$.copying.after') IS NOT NULL ORDER BY ends_at='',ends_at`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return err
		}
		ids = append(ids, id)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		failures []error
		room     = make(chan struct{}, 16)
	)
	for _, id := range ids {
		wg.Go(func() {
			room <- struct{}{}
			defer func() { <-room }()
			if err := e.work(ctx, id); err != nil {
				mu.Lock()
				failures = append(failures, err)
				mu.Unlock()
			}
		})
	}
	wg.Go(func() {
		if err := e.leaveBridge(ctx); err != nil {
			mu.Lock()
			failures = append(failures, err)
			mu.Unlock()
		}
	})
	wg.Go(func() {
		if err := e.rentRounds(ctx); err != nil {
			mu.Lock()
			failures = append(failures, err)
			mu.Unlock()
		}
	})
	wg.Go(func() {
		if err := e.nameByTask(ctx); err != nil {
			mu.Lock()
			failures = append(failures, err)
			mu.Unlock()
		}
	})
	wg.Wait()
	failures = append(failures, e.workLeftovers(ctx), e.closeLapsed(ctx))
	return errors.Join(failures...)
}

func (e *Engine) lock(id string) func() {
	value, _ := e.locks.LoadOrStore(id, &sync.Mutex{})
	mu := value.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

// work moves one rental as far as it can go now.
func (e *Engine) work(ctx context.Context, id string) error {
	defer e.lock(id)()
	ctx, cancel := context.WithTimeout(ctx, stepTimeout)
	defer cancel()
	// Each pass may open the next step. The bound only stops a mistake from
	// spinning.
	for range 8 {
		r, err := e.load(ctx, e.DB, id)
		if err != nil {
			return err
		}
		before := r.Version
		if err := e.step(ctx, r); errors.Is(err, errChanged) {
			continue // Somebody else wrote first, such as the other half of a move.
		} else if err != nil {
			slog.Warn("rental step failed", "rental", id, "state", r.State, "error", err)
			return err
		}
		after, err := e.load(ctx, e.DB, id)
		if err != nil {
			return err
		}
		if after.Version == before || after.State == r.State && r.State != On && r.State != Leaving && after.NextTryAt.After(e.now()) {
			return nil
		}
	}
	return nil
}

func (e *Engine) step(ctx context.Context, r *Rental) error {
	now := e.now()
	if !r.Copying.After.IsZero() {
		before := r.Version
		if err := e.followCopy(ctx, r); err != nil || r.Version != before {
			return err
		}
	}
	if r.Pending != nil {
		return e.confirmLater(ctx, r)
	}
	switch r.State {
	case Held:
		if now.Before(r.StartsAt) {
			return nil
		}
		return e.begin(ctx, r)
	case Starting, Returning:
		return e.create(ctx, r)
	case On, Leaving:
		return e.tend(ctx, r)
	case Parking:
		return e.park(ctx, r)
	case Ending, StillCharging:
		return e.end(ctx, r)
	case Ended, NeverStarted, Parked:
		return e.settleCredit(ctx, r)
	}
	return nil
}

// change applies an edit to a freshly read rental and its open operations.
type change struct {
	edit limit.Edit
	// The watcher's list is different now.
	listed bool
	ops    []*Operation
	join   *Join
}

// commit saves a rental with what goes with it, and tells the watcher.
func (e *Engine) commit(ctx context.Context, r *Rental, c change) error {
	err := e.write(ctx, func(tx *sql.Tx) error {
		if err := e.save(ctx, tx, r); err != nil {
			return err
		}
		if err := e.Limit.Record(ctx, tx, c.edit); err != nil {
			return err
		}
		for _, op := range c.ops {
			if err := e.saveOperation(ctx, tx, op); err != nil {
				return err
			}
		}
		if c.join != nil {
			if err := e.saveJoin(ctx, tx, c.join); err != nil {
				return err
			}
		}
		if c.listed {
			return bump(ctx, tx)
		}
		return nil
	})
	if err == nil && c.listed {
		e.tellWatcher(ctx)
	}
	return err
}

// tellWatcher sends the list and does not wait for a yes. What needs one asks
// for it through confirmLater.
func (e *Engine) tellWatcher(ctx context.Context) {
	if e.Watch == nil {
		return
	}
	if _, err := e.Watch.Changed(ctx); err != nil {
		slog.Warn("the watcher did not take the new list", "error", err)
	}
}

func (e *Engine) allowsMutation(providerID string) bool {
	return e.Effects != nil && e.Effects.AllowsMutation(providerID)
}

func (e *Engine) account(ctx context.Context, providerID string) (Account, error) {
	if e.Accounts == nil {
		return Account{}, plain.New("provider accounts cannot be read")
	}
	return e.Accounts.Account(ctx, providerID)
}

// mayRent says what stands between the person and changing anything at a
// provider.
func (a Account) mayRent() *Refusal {
	switch {
	case a.KeyRefused:
		return &Refusal{rentalv1.Gate_GATE_KEY_REFUSED, whyKeyRefused.of(a.Name)}
	case a.Permission == accountsv1.Permission_PERMISSION_RENT:
		return nil
	case a.Permission == accountsv1.Permission_PERMISSION_LOOK:
		return &Refusal{rentalv1.Gate_GATE_LOOK_ONLY, whyLookOnly.of(a.Name)}
	}
	return &Refusal{rentalv1.Gate_GATE_NOT_CONNECTED, whyNotConnected.of(a.Name)}
}

func (e *Engine) provider(id string) (provider.Provider, error) { return e.Providers.Get(id) }

func newID(parts ...string) string {
	h := sha256.New()
	for _, p := range parts {
		h.Write([]byte(p))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil)[:16])
}

// market keeps what each provider sells for a short while, so a list of offers
// does not cost one provider call for each screen.
type market struct {
	mu     sync.Mutex
	seen   map[string]shelf
	asking map[string]chan struct{}
}

type shelf struct {
	offers []provider.Offer
	at     time.Time
	// why is the last failure since then.
	why      error
	failedAt time.Time
}

// A price may be browseAge old while somebody looks. justRead uses the one that
// was read a moment ago in the same step. A provider that did not answer is left
// alone for failedFor by everybody who only looks. A step that rents always asks.
const browseAge, justRead, failedFor = 10 * time.Minute, time.Minute, time.Minute

func (m *market) on(providerID string) (shelf, chan struct{}) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.seen == nil {
		m.seen, m.asking = map[string]shelf{}, map[string]chan struct{}{}
	}
	if m.asking[providerID] == nil {
		m.asking[providerID] = make(chan struct{}, 1)
	}
	return m.seen[providerID], m.asking[providerID]
}

// AskAgain forgets that a provider failed, because its key was just checked or
// changed.
func (e *Engine) AskAgain(providerID string) {
	e.market.on(providerID)
	e.market.put(providerID, func(s *shelf) { s.why = nil })
}

func (m *market) put(providerID string, change func(*shelf)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.seen[providerID]
	change(&s)
	m.seen[providerID] = s
}

func (e *Engine) offers(ctx context.Context, providerID string, maxAge time.Duration) ([]provider.Offer, time.Time, error) {
	p, err := e.provider(providerID)
	if err != nil {
		return nil, time.Time{}, err
	}
	source, ok := p.(provider.OfferSource)
	if !ok {
		return nil, time.Time{}, nil
	}
	kept, turn := e.market.on(providerID)
	looking := maxAge >= browseAge
	if looking {
		// Many may look at once, and one answer is enough for all of them.
		select {
		case turn <- struct{}{}:
			defer func() { <-turn }()
		case <-ctx.Done():
			return kept.offers, kept.at, ctx.Err()
		}
		kept, _ = e.market.on(providerID)
	}
	if !kept.at.IsZero() && e.now().Sub(kept.at) < maxAge {
		return kept.offers, kept.at, nil
	}
	if looking && kept.why != nil && e.now().Sub(kept.failedAt) < failedFor {
		return kept.offers, kept.at, kept.why
	}
	fresh, err := source.Offers(ctx)
	at := e.now()
	if err != nil {
		if ctx.Err() == nil { // Somebody who left says nothing about the provider.
			e.market.put(providerID, func(s *shelf) { s.why, s.failedAt = err, at })
		}
		return kept.offers, kept.at, err
	}
	e.market.put(providerID, func(s *shelf) { *s = shelf{offers: fresh, at: at} })
	return fresh, at, nil
}

// Offers is what a provider sells, for pages that look. However often they do,
// the provider is asked once in browseAge, and once in failedFor while it fails.
func (e *Engine) Offers(ctx context.Context, providerID string) ([]provider.Offer, error) {
	offers, _, err := e.offers(ctx, providerID, browseAge)
	return offers, err
}

func (e *Engine) findOffer(ctx context.Context, providerID, region, size string, maxAge time.Duration) (provider.Offer, error) {
	offers, _, err := e.offers(ctx, providerID, maxAge)
	if err != nil {
		return provider.Offer{}, err
	}
	i := slices.IndexFunc(offers, func(o provider.Offer) bool { return o.Region == region && o.Size == size })
	if i < 0 {
		return provider.Offer{}, provider.ErrSoldOut
	}
	return offers[i], nil
}

func priceOf(p provider.Provider, o provider.Offer) (limit.Price, error) {
	facts := p.Facts()
	unit := o.BillingUnit
	if unit <= 0 {
		unit = facts.RoundingUnit
	}
	return limit.PriceOf(o.Hourly, o.Monthly, unit, facts.MinimumBillable)
}
