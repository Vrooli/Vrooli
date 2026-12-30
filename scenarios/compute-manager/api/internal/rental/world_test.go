package rental

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"compute-manager/internal/enroll"
	"compute-manager/internal/limit"
	"compute-manager/internal/meter"
	"compute-manager/internal/plain"
	"compute-manager/internal/provider"
	"compute-manager/internal/store"

	"github.com/google/uuid"
	accountsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/accounts"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"
	_ "modernc.org/sqlite"
)

var person = Actor{Owner: "me", Everything: true}

// world is one computer with this engine on it, a provider and a clock.
type world struct {
	*testing.T
	*Engine
	fake   *provider.Fake
	bridge *fakeBridge
	setup  *fakePrograms
	mu     sync.Mutex
	at     time.Time
}

func usd(amount float64) *sharedv1.Money { return limit.Money("USD", int64(amount*1e6)) }

const smallOffer, bigOffer = "fake/eu/small", "fake/eu/big"

func openFile(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(10000)&_pragma=journal_mode(WAL)&_pragma=synchronous(OFF)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func newWorld(t *testing.T) *world {
	t.Helper()
	db := openFile(t, filepath.Join(t.TempDir(), "rent.db"))
	for _, schema := range []string{store.Schema(), limit.Schema(), Schema()} {
		if _, err := db.Exec(schema); err != nil {
			t.Fatal(err)
		}
	}
	w := &world{T: t, at: time.Date(2026, time.March, 10, 12, 0, 0, 0, time.Local)}
	w.fake = &provider.Fake{WithDisk: true, Account: "acme", ImageReady: true, Now: w.clock, Sells: []provider.Offer{
		{Region: "eu", Size: "small", Cores: 2, MemoryBytes: 4 << 30, DiskBytes: 40 << 30, Hourly: usd(0.01), Monthly: usd(5), TaxBasis: "before tax", UsuallyReady: 2 * time.Minute},
		{Region: "eu", Size: "big", Cores: 8, MemoryBytes: 32 << 30, DiskBytes: 200 << 30, Hourly: usd(0.10), Monthly: usd(50), TaxBasis: "before tax", UsuallyReady: 2 * time.Minute},
	}}
	w.bridge, w.setup = &fakeBridge{state: "ONBOARDING_STATE_SUCCEEDED"}, &fakePrograms{is: Program{State: ProgramDone}}
	w.Engine = w.restart(db)
	if err := w.Limit.SetLimit(w.Context(), usd(100), "me"); err != nil {
		t.Fatal(err)
	}
	return w
}

// restart is a new process on the same records.
func (w *world) restart(db *sql.DB) *Engine {
	w.bridge.now = w.clock
	next := &Engine{DB: db, Providers: provider.NewRegistry(w.fake), Limit: &limit.Gate{DB: db, Now: w.clock}, Accounts: accounts{}, Effects: everything{}, Bridge: w.bridge, Programs: w.setup, Now: w.clock}
	if w.Engine != nil {
		next.Watch, next.Tasks, next.Copier = w.Watch, w.Tasks, w.Copier
	}
	return next
}

func (w *world) clock() time.Time {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.at
}

// pass lets time go by, looking as often as the real runner does.
func (w *world) pass(d time.Duration) {
	w.Helper()
	const look = 20 * time.Second
	for end := w.clock().Add(d); ; {
		if err := w.Tick(w.Context()); err != nil {
			w.Logf("look: %v", err)
		}
		if !w.clock().Before(end) {
			return
		}
		w.mu.Lock()
		w.at = w.at.Add(min(look, end.Sub(w.at)))
		w.mu.Unlock()
	}
}

func (w *world) try(actor Actor, c *rentalv1.Change) (*Operation, *rentalv1.Review, error) {
	w.Helper()
	review, err := w.Review(w.Context(), actor, c)
	if err != nil {
		return nil, nil, err
	}
	op, err := w.Apply(w.Context(), actor, review.Digest, uuid.NewString())
	return op, review, err
}

func (w *world) do(c *rentalv1.Change) (*Operation, *rentalv1.Review) {
	w.Helper()
	op, review, err := w.try(person, c)
	if err != nil {
		w.Fatalf("%v (review says %v %q)", err, review.GetGate(), review.GetGateReason())
	}
	return op, review
}

func (w *world) get(id string) *Rental {
	w.Helper()
	r, err := w.Rental(w.Context(), person, id)
	if err != nil {
		w.Fatal(err)
	}
	return r
}

func (w *world) want(id string, state State) *Rental {
	w.Helper()
	r := w.get(id)
	if r.State != state {
		w.Fatalf("the rental is %s (%s), want %s", r.State, r.Failure, state)
	}
	return r
}

// rent starts one and waits until it is on.
func (w *world) rent(offer string, hours float64) string {
	w.Helper()
	op, _ := w.do(rentFor(offer, time.Duration(hours*float64(time.Hour))))
	w.pass(0)
	w.want(op.RentalID, On)
	return op.RentalID
}

func rentFor(offer string, d time.Duration) *rentalv1.Change {
	return &rentalv1.Change{Action: &rentalv1.Change_Rent{Rent: &rentalv1.Rent{OfferId: offer, Name: "Harbor", Term: &rentalv1.Rent_Duration{Duration: durationpb.New(d)}}}}
}

func rentToKeep(offer string) *rentalv1.Change {
	return &rentalv1.Change{Action: &rentalv1.Change_Rent{Rent: &rentalv1.Rent{OfferId: offer, Term: &rentalv1.Rent_Keep{Keep: true}}}}
}

func rentForTasks(offer string, expected time.Duration, rounds []time.Time, ids ...string) *rentalv1.Change {
	rent := &rentalv1.Rent{OfferId: offer, Name: "Render", Term: &rentalv1.Rent_ForTasks{ForTasks: &rentalv1.ForTasks{TaskIds: ids, Expected: durationpb.New(expected), Repeats: len(rounds) > 0}}}
	for _, at := range rounds {
		rent.Rounds = append(rent.Rounds, timestamppb.New(at))
	}
	return &rentalv1.Change{Action: &rentalv1.Change_Rent{Rent: rent}}
}

func on(id string, action any) *rentalv1.Change {
	c := &rentalv1.Change{ComputerId: ComputerID(id)}
	switch a := action.(type) {
	case time.Time:
		c.Action = &rentalv1.Change_ChangeEnd{ChangeEnd: &rentalv1.ChangeEnd{EndsAt: timestamppb.New(a)}}
	case *rentalv1.Keep:
		c.Action = &rentalv1.Change_Keep{Keep: a}
	case *rentalv1.EndNow:
		c.Action = &rentalv1.Change_EndNow{EndNow: a}
	case *rentalv1.EndAfterTasks:
		c.Action = &rentalv1.Change_EndAfterTasks{EndAfterTasks: a}
	case *rentalv1.Stay:
		c.Action = &rentalv1.Change_Stay{Stay: a}
	case *rentalv1.Park:
		c.Action = &rentalv1.Change_Park{Park: a}
	case *rentalv1.BringBack:
		c.Action = &rentalv1.Change_BringBack{BringBack: a}
	case *rentalv1.MoveToSmaller:
		c.Action = &rentalv1.Change_MoveToSmaller{MoveToSmaller: a}
	default:
		panic(fmt.Sprintf("no such change %T", action))
	}
	return c
}

func (w *world) limitTo(amount *sharedv1.Money) {
	w.Helper()
	if err := w.Limit.SetLimit(w.Context(), amount, "me"); err != nil {
		w.Fatal(err)
	}
}

func refusedWith(err error, gate rentalv1.Gate) bool {
	var refusal *Refusal
	return errors.As(err, &refusal) && refusal.Gate == gate
}

type accounts struct{}

func (accounts) Account(_ context.Context, id string) (Account, error) {
	return Account{Name: "Fake Cloud", Permission: accountsv1.Permission_PERMISSION_RENT, Payer: sharedv1.Payer_PAYER_OWN_ACCOUNT}, nil
}

// locked is an account that is not connected.
type locked struct{ accounts }

func (locked) Account(context.Context, string) (Account, error) {
	return Account{Name: "Fake Cloud"}, nil
}

type everything struct{}

func (everything) AllowsMutation(string) bool { return true }

type fakeBridge struct {
	mu        sync.Mutex
	state     string
	loseStart bool
	away      bool
	old       bool
	left      []string
	asked     enroll.Computer
	refuse    bool
	starts    int
	ops       []Onboarding
	// undelivered is how many joins, from the first, end without the package.
	undelivered int
	now         func() time.Time
	lastStart   time.Time
}

func (b *fakeBridge) JoinsRented(context.Context) bool        { return !b.old }
func (*fakeBridge) FirstBoot(context.Context) (string, error) { return "#!/bin/sh\n", nil }

func (*fakeBridge) OnboardingKey(context.Context) (string, error) {
	return "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIBRIDGEFIRSTBOOTKEY", nil
}
func (*fakeBridge) RegisterRental(_ context.Context, host string, _ int, since time.Time) (string, error) {
	if host == "" || since.IsZero() {
		return "", ErrRegistrationInput
	}
	return "machine-" + host, nil
}
func (b *fakeBridge) FindOnboarding(_ context.Context, host, machine string) (Onboarding, bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, o := range b.ops {
		if o.Host == host && o.MachineID == machine {
			o.State = b.state
			return o, true, nil
		}
	}
	return Onboarding{}, false, nil
}
func (b *fakeBridge) Delivery(context.Context, string, string) (Delivery, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return Delivery{Missing: b.starts > 0 && b.starts <= b.undelivered, Ended: b.lastStart}, nil
}
func (b *fakeBridge) Leave(_ context.Context, machine string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.away {
		return errors.New("Bridge does not answer")
	}
	b.left = append(b.left, machine)
	return nil
}

func (b *fakeBridge) StartOnboarding(_ context.Context, computer enroll.Computer) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.asked = computer
	host, user, machine := computer.Host, computer.User, computer.MachineID
	b.starts++
	if b.now != nil {
		b.lastStart = b.now()
	}
	if b.refuse {
		return "", ErrRefused
	}
	op := Onboarding{OperationID: fmt.Sprintf("join-%d", b.starts), Host: host, User: user, MachineID: machine}
	b.ops = append(b.ops, op)
	if b.loseStart {
		return "", errors.New("the line dropped")
	}
	return op.OperationID, nil
}
func (b *fakeBridge) GetOnboarding(_ context.Context, id string) (Onboarding, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, o := range b.ops {
		if o.OperationID == id {
			o.State = b.state
			return o, nil
		}
	}
	return Onboarding{}, errors.New("no such join")
}

// fakePrograms says how far System Monitor is on every computer. It runs on
// has already.
type fakePrograms struct {
	mu    sync.Mutex
	is    Program
	has   string
	asked []string
	// cannot is why no new computer could run a task.
	cannot string
	// there says whether a computer that is asked has it, unless it is mute.
	there, mute bool
	looked      atomic.Int32
}

func (f *fakePrograms) HasMonitor(context.Context, string, string) (bool, error) {
	f.looked.Add(1)
	if f.mute {
		return false, errors.New("no answer")
	}
	return f.there, nil
}

func (f *fakePrograms) TakesTasks(context.Context, string, string) (bool, string) {
	return f.cannot == "", f.cannot
}

func (f *fakePrograms) Monitor(_ context.Context, computerID, _ string, _ time.Time) (Program, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, computerID)
	if computerID == f.has {
		return Program{State: ProgramDone}, nil
	}
	return f.is, nil
}

type fakeWatch struct {
	mu            sync.Mutex
	chosen, awake bool
	engine        func() *Engine
	lists         []List
}

func (f *fakeWatch) Changed(ctx context.Context) (bool, error) {
	list, err := f.engine().List(ctx)
	f.mu.Lock()
	defer f.mu.Unlock()
	if err != nil || !f.awake {
		return false, err
	}
	f.lists = append(f.lists, list)
	return true, nil
}
func (f *fakeWatch) Watching(context.Context) (Watching, error) {
	return Watching{Chosen: f.chosen, Awake: f.awake, ComputerID: "node:tower"}, nil
}

type fakeTasks struct {
	silent bool
	partly bool // there may be more than these
	unread bool // the computer's own queue does not answer
	tasks  []Task
	goOn   *rentalv1.Change
	next   map[string]Spot
	looked atomic.Int32 // how often a place was looked for

	inQueue []Task // not out of the computer's queue yet
	noRest  error
	rested  atomic.Int32
}

func (f *fakeTasks) Rest(context.Context, string) ([]Task, error) {
	f.rested.Add(1)
	return f.inQueue, f.noRest
}

func (f *fakeTasks) NextPlace(_ context.Context, id, _ string) (Spot, error) {
	f.looked.Add(1)
	if f.silent || f.partly {
		return Spot{}, errors.New("no answer")
	}
	return f.next[id], nil
}

func (f *fakeTasks) GoOn(context.Context, string) (*rentalv1.Change, error) {
	if f.silent {
		return nil, errors.New("no answer")
	}
	return f.goOn, nil
}

func (f *fakeTasks) Get(_ context.Context, ids []string) ([]Task, error) {
	return f.On(context.Background(), "", true)
}
func (f *fakeTasks) On(context.Context, string, bool) ([]Task, error) {
	if f.silent {
		return nil, errors.New("no answer")
	}
	if f.partly {
		return f.tasks, plain.New("Work started by Device Control could not be read")
	}
	if f.unread {
		return f.tasks, ErrNotHeard
	}
	return f.tasks, nil
}

// fakeCopier carries files at a speed, checks them, and keeps them.
type fakeCopier struct {
	verified bool
	keys     map[string]int
	kept     time.Time

	mu     sync.Mutex
	now    func() time.Time
	holds  int64
	speed  time.Duration // for all of it; zero is at once
	broken error
	away   bool // they left, and nothing more is known here
	orders map[string]time.Time
	begun  map[string]time.Time
	// dropped keys were called off.
	dropped []string
	off     WhileOff
	cannot  string
	// home: folders of tasks were left out. empty: nothing else was there.
	home, empty bool
}

func (f *fakeCopier) Plan(context.Context, Place, Place) (int64, time.Duration, error) {
	return 1 << 30, time.Minute, nil
}

func (f *fakeCopier) Copy(_ context.Context, key string, _, _ Place) (Copy, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.keys == nil {
		f.keys, f.begun = map[string]int{}, map[string]time.Time{}
	}
	f.keys[key]++
	made := Copy{Done: true, Verified: f.verified, Place: "Tower", Bytes: max(f.holds, 1<<30), KeptUntil: f.kept, Home: f.home}
	if f.empty {
		made = Copy{Done: true, Verified: true, Home: f.home, Empty: true}
	}
	if f.now == nil {
		return made, nil
	}
	if f.begun[key].IsZero() {
		f.begun[key] = f.now()
	}
	switch left := f.begun[key].Add(f.speed).Sub(f.now()); {
	case f.away:
		return Copy{Away: true, Place: "Attic"}, nil
	case f.broken != nil:
		return Copy{}, f.broken
	case left > 0:
		return Copy{Left: left}, nil
	}
	return made, nil
}

func (f *fakeCopier) Prepare(_ context.Context, key string, _, _ Place, at time.Time) (Prepared, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.orders == nil {
		f.orders = map[string]time.Time{}
	}
	f.orders[key] = at
	if f.now == nil {
		return Prepared{}, nil
	}
	return Prepared{Bytes: f.holds, MeasuredAt: f.now(), Takes: f.speed}, nil
}

func (f *fakeCopier) Drop(_ context.Context, key string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.dropped = append(f.dropped, key)
	delete(f.orders, key)
	return nil
}

func (f *fakeCopier) Outlook(context.Context, string, int64) (Outlook, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return Outlook{Place: "Tower", Cannot: f.cannot, Off: f.off}, nil
}

func (f *fakeCopier) set(change func(*fakeCopier)) { f.mu.Lock(); defer f.mu.Unlock(); change(f) }

type fakeCredits struct{ err error }

func (f fakeCredits) Payer(string) (string, error) { return "account", f.err }
func (f fakeCredits) ReserveComputeMinutes(context.Context, string, string, int64, time.Duration) (meter.Reservation, error) {
	return meter.Reservation{}, f.err
}
func (f fakeCredits) RefreshReservation(context.Context, string, meter.Reservation, int64, time.Duration) (meter.Reservation, error) {
	return meter.Reservation{}, f.err
}
func (f fakeCredits) ReleaseReservation(context.Context, string) error           { return f.err }
func (f fakeCredits) FinalizeReservation(context.Context, string, float64) error { return f.err }
