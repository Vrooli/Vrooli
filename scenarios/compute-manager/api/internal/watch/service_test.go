package watch

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"log"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	watchv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/watch"
	"google.golang.org/protobuf/types/known/timestamppb"
	_ "modernc.org/sqlite"

	"compute-manager/internal/pretend"
	"compute-manager/internal/provider"
	"compute-manager/internal/provider/rentable"
	"compute-manager/internal/watch/keeper"
)

var ctx = context.Background()

// ledger stands in for the rental engine: a numbered list, and what it was told.
type ledger struct {
	mu      sync.Mutex
	version int64
	entries []*watchv1.WatchEntry
	took    []*watchv1.WatchResult
	refuse  error
}

func (l *ledger) set(entries ...*watchv1.WatchEntry) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.version++
	l.entries = entries
}
func (l *ledger) Entries(context.Context) (int64, []*watchv1.WatchEntry, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.version, l.entries, nil
}
func (l *ledger) Take(_ context.Context, r *watchv1.WatchResult) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.refuse != nil {
		return l.refuse
	}
	l.took = append(l.took, r)
	return nil
}
func (l *ledger) Raise(_ context.Context, above int64) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.version = max(l.version, above) + 1
	return nil
}

// far is one other computer, running the real watcher.
type far struct {
	Computer
	dir     string
	keeper  *keeper.Keeper
	program string
	keys    map[string]string
	broken  string
	// lent counts the keys that were sent here, lost loses them on the way.
	lent int
	// refuses is its answer to an install, asked how often one came.
	refuses string
	asked   int
	lost    bool
	ahead   time.Duration
	// The providers this computer has pretend addresses for.
	pretend []string
}

// lab joins this computer's side to real watchers and pretend providers.
type lab struct {
	*Service
	t      *testing.T
	db     *sql.DB
	mu     sync.Mutex
	at     time.Time
	urls   map[string]string
	clouds map[string]*pretend.Cloud
	far    map[string]*far
	home   map[string]string
	places map[string]Place
	ledger *ledger
	build  string
	joined []string
	// installed is told when a program starts somewhere. It may be nil.
	installed func(*far)
	// The pretend providers this computer says it uses. Its calls go to them
	// either way.
	pretend map[string]string
}

func (l *lab) Has(string, string) bool { return l.build != "" }
func (l *lab) Program(context.Context, string, string) (Program, error) {
	if l.build == "" {
		return Program{}, ErrNoProgram
	}
	return Program{Path: l.build, SHA256: l.build}, nil
}

func newLab(t *testing.T) *lab {
	l := &lab{t: t, at: time.Now().UTC(), urls: map[string]string{}, clouds: map[string]*pretend.Cloud{}, far: map[string]*far{}, places: map[string]Place{}, ledger: &ledger{}, build: "one",
		home: map[string]string{"digitalocean-watch-token": pretend.WatchKey, "hetzner-watch-token": pretend.FullKey}, joined: []string{"digitalocean"}}
	for _, name := range []string{"digitalocean", "hetzner"} {
		cloud, url, stop := pretend.Serve(name, l.now)
		t.Cleanup(stop)
		l.clouds[name], l.urls[name] = cloud, url
	}
	l.pretend = l.urls
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "home.db")+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec(Schema())
	require.NoError(t, err)
	l.db = db
	l.join("this", Computer{This: true, Answering: true})
	l.boot()
	return l
}

// boot starts this computer's side from its database.
func (l *lab) boot() {
	l.Service = New(Options{DB: l.db, Rentals: l.ledger, Reach: l, Now: l.now, Log: log.New(io.Discard, "", 0),
		Programs:  l,
		Key:       func(_ context.Context, field string) (string, error) { return orNoKey(l.home[field]) },
		Connected: func(context.Context) ([]string, error) { return l.joined, nil },
		Places:    func(context.Context) (map[string]Place, error) { return l.places, nil },
		Pretend:   l.pretend,
	})
}

func orNoKey(value string) (string, error) {
	if value == "" {
		return "", keeper.ErrNoKey
	}
	return value, nil
}

func (l *lab) now() time.Time       { l.mu.Lock(); defer l.mu.Unlock(); return l.at }
func (l *lab) pass(d time.Duration) { l.mu.Lock(); l.at = l.at.Add(d); l.mu.Unlock() }
func (l *lab) join(node string, c Computer) *far {
	c.Node, c.OS, c.Arch = node, "linux", "amd64"
	if c.Name == "" {
		c.Name = node
	}
	l.far[node] = &far{Computer: c, dir: l.t.TempDir(), keys: map[string]string{}, pretend: []string{"digitalocean", "hetzner"}}
	return l.far[node]
}

func (l *lab) Computers(context.Context) ([]Computer, error) {
	var out []Computer
	for _, f := range l.far {
		out = append(out, f.Computer)
	}
	return out, nil
}

func (l *lab) reach(node string) (*far, error) {
	f := l.far[node]
	if f == nil || !f.Answering {
		return nil, errors.New("offline")
	}
	return f, nil
}

func (l *lab) Install(_ context.Context, node string, p Program) error {
	f, err := l.reach(node)
	if err != nil {
		return err
	}
	f.asked++
	if f.refuses != "" {
		return &Refused{Reason: f.refuses, Detail: "starts_after_sign_in: exit status 1"}
	}
	if f.broken != "" {
		return nil
	}
	f.program = p.SHA256
	l.start(f)
	if l.installed != nil {
		l.installed(f)
	}
	return nil
}

func (l *lab) start(f *far) {
	var sources []keeper.Source
	for _, row := range rentable.All() {
		if row.WatchField != "" {
			sources = append(sources, keeper.Source{Name: row.Name, Provider: row.New(rentable.Parts{BaseURL: l.urls[row.ID], Now: l.now, Token: func(context.Context) (string, error) { return orNoKey(f.keys[row.WatchField]) }})})
		}
	}
	var err error
	f.keeper, err = keeper.New(keeper.Options{Dir: f.dir, Sources: sources, Pretend: f.pretend, Settle: 50 * time.Millisecond, Log: log.New(io.Discard, "", 0), Now: func() time.Time { return l.now().Add(f.ahead) }})
	require.NoError(l.t, err)
}

func (l *lab) Condition(_ context.Context, node string) (Condition, error) {
	f, err := l.reach(node)
	if err != nil {
		return Condition{}, err
	}
	return Condition{Gone: f.keeper == nil && f.broken == "", Failed: f.broken != "", Reason: f.broken}, nil
}

func (l *lab) Remove(_ context.Context, node string) error {
	f, err := l.reach(node)
	if err != nil {
		return err
	}
	f.keeper, f.dir = nil, l.t.TempDir()
	return nil
}

func (l *lab) Lend(_ context.Context, node, identity, field string) (string, error) {
	f, err := l.reach(node)
	if err != nil {
		return "", err
	}
	f.lent++
	if !f.lost {
		f.keys[field] = l.home[field]
	}
	return node + " " + field, nil
}

func (l *lab) TakeBack(_ context.Context, grant string) error {
	for node, f := range l.far {
		for field := range f.keys {
			if grant == node+" "+field {
				delete(f.keys, field)
			}
		}
	}
	return nil
}

func (l *lab) Exchange(ctx context.Context, node string, list *watchv1.WatchList) (*watchv1.WatchReport, error) {
	f, err := l.reach(node)
	if err != nil {
		return nil, err
	}
	if f.keeper == nil {
		return nil, errors.New("nothing listens there")
	}
	return f.keeper.Exchange(ctx, list)
}

// turn is one minute on every computer.
func (l *lab) turn() {
	_ = l.Step(ctx)
	for _, f := range l.far {
		if f.keeper != nil && f.Answering {
			f.keeper.Check(ctx)
		}
	}
	_ = l.Step(ctx)
}

func (l *lab) choose(node string) {
	l.t.Helper()
	_, err := l.Choose(ctx, ComputerID(node))
	require.NoError(l.t, err)
	// Installed and heard, given its keys, and then trusted.
	for range 3 {
		l.turn()
	}
}

func (l *lab) state() *watchv1.Watcher {
	l.t.Helper()
	w, err := l.Watcher(ctx)
	require.NoError(l.t, err)
	return w
}

func (l *lab) rent(id, at string, length time.Duration) *watchv1.WatchEntry {
	l.t.Helper()
	row, _ := rentable.Get(at)
	renter := row.New(rentable.Parts{BaseURL: l.urls[at], Now: l.now, Token: func(context.Context) (string, error) { return pretend.FullKey, nil }})
	region, size := "nyc3", "s-1vcpu-1gb"
	made, err := renter.Create(ctx, provider.Spec{Region: region, Size: size, Image: "ubuntu-24-04-x64", IPv4: true, Tags: map[string]string{provider.MarkIntent: id, "vrooli-tenant": "o", "vrooli-request": "r-" + id}})
	require.NoError(l.t, err)
	mark, err := renter.(provider.Marked).Mark(ctx, made.ID)
	require.NoError(l.t, err)
	return &watchv1.WatchEntry{RentalId: id, ProviderId: at, Mark: mark, EndAt: timestamppb.New(l.now().Add(length)), Resources: []*watchv1.Resource{{Kind: "server", Id: made.ID}}}
}

const (
	watching    = watchv1.WatchState_WATCH_STATE_WATCHING
	installing_ = watchv1.WatchState_WATCH_STATE_INSTALLING
	quiet       = watchv1.WatchState_WATCH_STATE_QUIET
	clockWrong  = watchv1.WatchState_WATCH_STATE_CLOCK_WRONG
	keyRefused  = watchv1.WatchState_WATCH_STATE_KEY_REFUSED
	none        = watchv1.WatchState_WATCH_STATE_NONE
)

func TestChoosingAWatcherEndsInWatching(t *testing.T) {
	l := newLab(t)
	l.join("attic", Computer{Answering: true})
	l.ledger.set(l.rent("r1", "digitalocean", time.Hour))
	require.Equal(t, none, l.state().GetState())
	w, err := l.Choose(ctx, "node:attic")
	require.NoError(t, err)
	require.Equal(t, installing_, w.GetState())
	l.turn()
	l.turn()
	w = l.state()
	require.Equal(t, watching, w.GetState(), w.GetReason())
	require.Equal(t, "node:attic", w.GetComputerId())
	require.EqualValues(t, 1, w.GetConfirmedVersion())
	require.Equal(t, "look_and_delete", w.GetKeys()[0].GetScope())
}

// The real loops run here, on the real clock. A person who chose a computer
// must not wait for the next minute, nor read an alarm while nothing is wrong.
func TestChoosingGoesOnAtOnceAndRaisesNoAlarm(t *testing.T) {
	l := newLab(t)
	attic := l.join("attic", Computer{Answering: true})
	l.ledger.set(l.rent("r1", "digitalocean", time.Hour))
	live, stop := context.WithCancel(ctx)
	var running sync.WaitGroup
	defer func() { stop(); running.Wait() }()
	installed := make(chan *keeper.Keeper, 1)
	l.installed = func(f *far) { installed <- f.keeper }
	running.Go(func() { l.Run(live) })
	running.Go(func() {
		select {
		case k := <-installed:
			k.Run(live)
		case <-live.Done():
		}
	})
	_, err := l.Choose(ctx, "node:attic")
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		w := l.state()
		require.Contains(t, []watchv1.WatchState{installing_, watching}, w.GetState(), w.GetReason())
		l.pass(100 * time.Millisecond)
		return w.GetState() == watching
	}, 20*time.Second, 100*time.Millisecond)
	require.Equal(t, 1, attic.lent, "the key was sent again while it was on its way")
}

// The computer says once why it can't, and afterwards only that nothing is
// installed. The person keeps reading the cause, and it isn't asked all the time.
func TestWhyItCannotBeSetUpIsSaidUntilItWorks(t *testing.T) {
	l := newLab(t)
	attic := l.join("attic", Computer{Answering: true})
	attic.refuses = "Programs there start only after somebody signs in"
	_, err := l.Choose(ctx, "node:attic")
	require.NoError(t, err)
	for range 90 {
		_ = l.Step(ctx)
		require.Equal(t, quiet, l.state().GetState())
		require.Equal(t, attic.refuses, l.state().GetReason())
		l.pass(2 * time.Second)
	}
	require.Equal(t, 1, attic.asked)

	// Choosing it again doesn't wait for the next try.
	attic.refuses = ""
	l.choose("attic")
	require.Equal(t, watching, l.state().GetState(), l.state().GetReason())
	require.Empty(t, l.state().GetReason())
}

func TestAKeyThatNeverArrivesIsSaid(t *testing.T) {
	l := newLab(t)
	attic := l.join("attic", Computer{Answering: true})
	attic.lost = true
	l.choose("attic")
	require.Equal(t, installing_, l.state().GetState())
	require.Contains(t, l.state().GetReason(), "on its way")
	for range 12 {
		l.pass(time.Minute)
		l.turn()
		if l.now().Sub(l.began) > arrivesWithin {
			require.Equal(t, keyRefused, l.state().GetState(), "sending it again starts no new wait")
		}
	}
	require.Equal(t, 3, attic.lent)
	attic.lost = false
	l.pass(5 * time.Minute)
	l.turn()
	l.turn()
	require.Equal(t, watching, l.state().GetState())
}

func TestTheRecordCompletesOnceAfterThisComputerWasOff(t *testing.T) {
	l := newLab(t)
	attic := l.join("attic", Computer{Answering: true})
	l.ledger.set(l.rent("r1", "digitalocean", time.Hour))
	l.choose("attic")
	l.pass(2 * time.Hour)
	attic.keeper.Check(ctx)
	require.Empty(t, l.clouds["digitalocean"].Machines())

	// Back on. The record can't be written at first, and this computer restarts.
	l.boot()
	l.ledger.refuse = errors.New("database is busy")
	require.Error(t, l.Step(ctx))
	report, err := attic.keeper.Exchange(ctx, &watchv1.WatchList{SenderId: "x"})
	require.NoError(t, err)
	require.Equal(t, keeper.OtherSender, report.GetRefused())
	l.boot()
	l.ledger.refuse = nil
	for range 4 {
		l.turn()
	}
	require.Len(t, l.ledger.took, 1)
	require.Equal(t, keeper.Gone, l.ledger.took[0].GetOutcome())
	held, err := l.store.hosts(ctx)
	require.NoError(t, err)
	require.Empty(t, held[0].Report.GetResults(), "the watcher forgets a result once it is recorded")
}

func TestANewEndIsSureOnlyWhenTheWatcherAnswered(t *testing.T) { // [REQ:COMPUTEM-P0-005]
	l := newLab(t)
	attic := l.join("attic", Computer{Answering: true})
	entry := l.rent("r1", "digitalocean", time.Hour)
	l.ledger.set(entry)
	sure, err := l.Changed(ctx)
	require.NoError(t, err)
	require.True(t, sure, "with no watcher a new end counts at once")

	l.choose("attic")
	l.ledger.set(entry)
	sure, err = l.Changed(ctx)
	require.NoError(t, err)
	require.True(t, sure)

	attic.Answering = false
	l.ledger.set(entry)
	sure, _ = l.Changed(ctx)
	require.False(t, sure)
	w, err := l.Watching(ctx)
	require.NoError(t, err)
	require.True(t, w.Chosen)
	require.Equal(t, "node:attic", w.ComputerID)
}

func TestSilenceAWrongClockAndARefusedKeyAreSaid(t *testing.T) { // [REQ:COMPUTEM-P0-005]
	l := newLab(t)
	attic := l.join("attic", Computer{Answering: true})
	l.choose("attic")
	require.Equal(t, watching, l.state().GetState())

	attic.Answering = false
	l.pass(4 * time.Minute)
	l.turn()
	require.Equal(t, watching, l.state().GetState())
	l.pass(2 * time.Minute)
	l.turn()
	require.Equal(t, quiet, l.state().GetState())
	w, _ := l.Watching(ctx)
	require.False(t, w.Awake)
	attic.Answering = true
	l.turn()
	require.Equal(t, watching, l.state().GetState())

	attic.ahead = 10 * time.Minute
	l.turn()
	require.Equal(t, clockWrong, l.state().GetState())
	require.Contains(t, l.state().GetReason(), "10 minutes")
	attic.ahead = 0
	l.turn()

	l.clouds["digitalocean"].SetKey(pretend.WatchKey, pretend.Key{})
	l.pass(11 * time.Minute)
	l.turn()
	l.turn()
	require.Equal(t, keyRefused, l.state().GetState())
	w, _ = l.Watching(ctx)
	require.False(t, w.Awake)
}

func TestTheOldWatcherStaysUntilTheNewOneHasConfirmed(t *testing.T) {
	l := newLab(t)
	attic, shed := l.join("attic", Computer{Answering: true}), l.join("shed", Computer{Answering: true})
	l.ledger.set(l.rent("r1", "digitalocean", time.Hour))
	l.choose("attic")

	shed.broken = "no room on its disk"
	l.choose("shed")
	w := l.state()
	require.Equal(t, "node:attic", w.GetComputerId())
	require.Equal(t, watching, w.GetState())
	require.Equal(t, "node:shed", w.GetNext().GetComputerId())
	require.Equal(t, "no room on its disk", w.GetNext().GetReason())

	shed.broken = ""
	l.pass(6 * time.Minute)
	for range 3 {
		l.turn()
	}
	w = l.state()
	require.Equal(t, "node:shed", w.GetComputerId())
	require.Equal(t, watching, w.GetState())
	require.Nil(t, w.GetNext())
	require.Empty(t, w.GetLeaving())
	require.Nil(t, attic.keeper)
	require.Empty(t, attic.keys, "its key is taken back")

	l.pass(2 * time.Hour)
	shed.keeper.Check(ctx)
	require.Empty(t, l.clouds["digitalocean"].Machines())
}

func TestAnOldWatcherThatCannotBeReachedStillCounts(t *testing.T) {
	l := newLab(t)
	attic := l.join("attic", Computer{Answering: true})
	l.join("shed", Computer{Answering: true})
	entry := l.rent("r1", "digitalocean", time.Hour)
	l.ledger.set(entry)
	l.choose("attic")
	attic.Answering = false
	l.choose("shed")
	l.turn()
	w := l.state()
	require.Equal(t, "node:shed", w.GetComputerId())
	require.Len(t, w.GetLeaving(), 1)
	l.ledger.set(entry)
	sure, _ := l.Changed(ctx)
	require.False(t, sure, "the old one still has the old end, and a key")

	attic.Answering = true
	for range 3 {
		l.turn()
	}
	require.Empty(t, l.state().GetLeaving())
	sure, err := l.Changed(ctx)
	require.NoError(t, err)
	require.True(t, sure)

	// One that never comes back is forgotten only when a person asks again.
	attic = l.join("cellar", Computer{Answering: true})
	l.choose("cellar")
	delete(l.far, "shed")
	l.turn()
	require.Len(t, l.state().GetLeaving(), 0, "the shed was removed while it was still joined")
	delete(l.far, "cellar")
	_, err = l.Choose(ctx, "")
	require.NoError(t, err)
	l.turn()
	require.Len(t, l.state().GetLeaving(), 1)
	require.Contains(t, l.state().GetLeaving()[0].GetReason(), "Delete the watcher's key")
	_, err = l.Choose(ctx, "")
	require.NoError(t, err)
	require.Empty(t, l.state().GetLeaving())
}

func TestNobodyWatchingAfterRemoval(t *testing.T) { // [REQ:COMPUTEM-P0-005]
	l := newLab(t)
	attic := l.join("attic", Computer{Answering: true})
	l.choose("attic")
	_, err := l.Choose(ctx, "")
	require.NoError(t, err)
	require.Equal(t, none, l.state().GetState())
	l.turn()
	l.turn()
	require.Empty(t, l.state().GetLeaving())
	require.Nil(t, attic.keeper)
	require.Empty(t, attic.keys)
}

func TestCandidatesSayWhyNotAndSuggestOneOfYourOwn(t *testing.T) {
	l := newLab(t)
	l.join("shop", Computer{Answering: true})
	l.join("box", Computer{Answering: true, WillStartWithoutSignIn: true})
	l.join("attic", Computer{Answering: true})
	l.join("night", Computer{Answering: true, WillStartWithoutSignIn: true})
	l.join("renter", Computer{Answering: true})
	l.join("off", Computer{})
	l.join("mac", Computer{Answering: true, Refusal: "store_needs_a_person"})
	l.places = map[string]Place{"shop": {Rented: true, Website: true}, "box": {Rented: true}, "night": {Rented: true, Ends: true}, "renter": {Rented: true, RunsTasksForRent: true}}
	got, err := l.Candidates(ctx)
	require.NoError(t, err)
	var order []string
	why := map[string]string{}
	for _, c := range got {
		if c.GetUsable() {
			order = append(order, c.GetName())
			require.Equal(t, c.GetName() == "attic", c.GetSuggested())
		}
		why[c.GetName()] = c.GetReason()
		require.Equal(t, c.GetName() == "box", c.GetWillStartWithoutSignIn(), "said only where it can be chosen")
	}
	require.Equal(t, []string{"attic", "box", "shop"}, order)
	require.Equal(t, map[string]string{"attic": "", "box": "", "shop": "", "night": "ends", "renter": "runs_tasks_for_rent", "off": "not_answering", "mac": "store_needs_a_person", "this": "this_computer"}, why)
	for name, reason := range why {
		if _, err := l.Choose(ctx, ComputerID(name)); reason != "" {
			require.ErrorIs(t, err, ErrCannotWatch, name)
		}
	}
}

func TestAKeyThatIsTooPowerfulStaysHome(t *testing.T) {
	l := newLab(t)
	attic := l.join("attic", Computer{Answering: true})
	l.joined = []string{"hetzner"}
	l.clouds["hetzner"].Plant(pretend.Machine{Name: "someone's shop", Region: "nbg1", Size: "cx22"})
	l.choose("attic")
	require.Empty(t, attic.keys)
	require.Contains(t, l.state().GetReason(), "1 servers this app didn't rent")

	delete(l.home, "hetzner-watch-token")
	_, err := l.Choose(ctx, "node:attic")
	require.ErrorIs(t, err, ErrCannotWatch)
	require.ErrorContains(t, err, "a key of its own")
}

func TestARestoredDatabaseCatchesUpWithTheWatcher(t *testing.T) {
	l := newLab(t)
	attic := l.join("attic", Computer{Answering: true})
	entry := l.rent("r1", "digitalocean", time.Hour)
	l.ledger.set(entry)
	l.choose("attic")
	for range 5 {
		l.ledger.set(entry)
	}
	l.turn()
	l.ledger.version = 2
	later := &watchv1.WatchEntry{RentalId: "r1", ProviderId: entry.GetProviderId(), Mark: entry.GetMark(), Resources: entry.GetResources(), EndAt: timestamppb.New(l.now().Add(9 * time.Hour))}
	l.ledger.entries = []*watchv1.WatchEntry{later}
	sure, err := l.Changed(ctx)
	require.NoError(t, err)
	require.False(t, sure)
	sure, err = l.Changed(ctx)
	require.NoError(t, err)
	require.True(t, sure)
	l.pass(2 * time.Hour)
	attic.keeper.Check(ctx)
	require.Len(t, l.clouds["digitalocean"].Machines(), 1)
}

func TestAChangedProgramIsInstalledAgain(t *testing.T) {
	l := newLab(t)
	attic := l.join("attic", Computer{Answering: true})
	l.choose("attic")
	require.Equal(t, "one", attic.program)
	l.build = "two"
	l.turn()
	require.Equal(t, "two", attic.program)
	require.Equal(t, watching, l.state().GetState())
}

func TestAfterSleepTheWatcherIsHeardFirst(t *testing.T) {
	l := newLab(t)
	attic := l.join("attic", Computer{Answering: true})
	l.ledger.set(l.rent("r1", "digitalocean", time.Hour))
	l.choose("attic")
	l.CatchUp(ctx)
	l.pass(2 * time.Hour)
	attic.keeper.Check(ctx)
	require.Empty(t, l.ledger.took)
	// A slow step on another computer doesn't hold the engine up.
	l.steps.Lock()
	defer l.steps.Unlock()
	l.CatchUp(ctx)
	require.Len(t, l.ledger.took, 1)
}

// Each side can be set up for a rehearsal without the other. Then nothing
// keeps watch, the person reads why, and no key leaves this computer.
func TestARehearsalNeedsBothSides(t *testing.T) {
	t.Run("only here", func(t *testing.T) {
		l := newLab(t)
		attic := l.join("attic", Computer{Answering: true})
		attic.pretend = nil
		l.ledger.set(l.rent("r1", "digitalocean", time.Hour))
		l.choose("attic")
		w := l.state()
		require.NotEqual(t, watching, w.GetState())
		require.Contains(t, w.GetReason(), "This is a rehearsal, and that computer has no pretend providers")
		require.Empty(t, attic.keys)
	})
	t.Run("only there", func(t *testing.T) {
		l := newLab(t)
		attic := l.join("attic", Computer{Answering: true})
		l.pretend = nil
		l.boot()
		l.choose("attic")
		w := l.state()
		require.NotEqual(t, watching, w.GetState())
		require.Contains(t, w.GetReason(), "It is set up for a rehearsal")
		require.Empty(t, attic.keys)
	})
}

func TestACopyWithoutAWatcherSaysSo(t *testing.T) {
	l := newLab(t)
	l.join("attic", Computer{Answering: true})
	l.build = ""
	found, err := l.Candidates(ctx)
	require.NoError(t, err)
	for _, c := range found {
		if c.GetName() == "attic" {
			require.False(t, c.GetUsable())
			require.Equal(t, "no_watcher_in_this_copy", c.GetReason())
		}
	}
	_, err = l.Choose(ctx, ComputerID("attic"))
	require.ErrorIs(t, err, ErrCannotWatch)
	require.ErrorContains(t, err, "this copy of Vrooli can't set up a watcher there yet")
	require.Equal(t, none, l.state().GetState())
}
