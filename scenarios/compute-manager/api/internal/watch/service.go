// Package watch is this computer's side of the watcher. It chooses where the
// watcher lives, puts it there, hands it the numbered list after every change
// and once a minute, and brings back what it did.
//
// The program on the other computer is internal/watch/keeper.
package watch

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"maps"
	"slices"
	"sync"
	"time"

	watchv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/watch"
	"google.golang.org/protobuf/types/known/timestamppb"

	"compute-manager/internal/plain"
	"compute-manager/internal/provider"
	"compute-manager/internal/provider/rentable"
	"compute-manager/internal/watch/keeper"
)

const (
	// QuietAfter is how long a watcher may say nothing before nothing is
	// keeping watch.
	QuietAfter = 5 * time.Minute
	every      = time.Minute
	// soon is the pace while something is on its way to the other computer, so
	// a person who chose it isn't left waiting for the next minute.
	soon = 2 * time.Second
	// arrivesWithin is how long a key may take to get there before its absence
	// is a problem.
	arrivesWithin = 2 * time.Minute
	// answerWithin bounds one exchange, so a person changing an end time is
	// not left waiting.
	answerWithin = 20 * time.Second
	// againAfter is the wait before a step on the other computer is repeated.
	againAfter = 5 * time.Minute
)

// Rentals is the record this computer keeps. The same number always stands for
// the same entries.
type Rentals interface {
	Entries(context.Context) (version int64, entries []*watchv1.WatchEntry, err error)
	// Take stores one result. Taking it twice changes nothing.
	Take(context.Context, *watchv1.WatchResult) error
	// Raise makes the next number higher than above.
	Raise(ctx context.Context, above int64) error
}

// Computer is one computer that can be reached.
type Computer struct {
	Node, Name, OS, Arch string
	// This is the computer this program runs on.
	This, Answering bool
	// Refusal is why it can't host a watcher, in the words of Candidate.reason.
	Refusal string
	// WillStartWithoutSignIn means choosing it changes that setting there.
	WillStartWithoutSignIn bool
}

// Program is the watcher built for one kind of computer.
type Program struct{ Path, SHA256 string }

// Programs gives the watcher for one kind of computer.
type Programs interface {
	// Has says without building anything whether this copy of the app could.
	Has(goos, goarch string) bool
	Program(ctx context.Context, goos, goarch string) (Program, error)
}

// Condition is how the program is doing on another computer.
type Condition struct {
	Gone, Failed bool
	// Reason is for a person, Detail for the log.
	Reason, Detail string
}

// Refused means the other computer answered that it couldn't do a step. Asking
// again at once gets the same answer.
type Refused struct{ Reason, Detail string }

func (r *Refused) Error() string { return r.Reason }
func (r *Refused) Plain() string { return r.Reason }

// Reach carries everything to and from another computer.
type Reach interface {
	Computers(context.Context) ([]Computer, error)
	Install(ctx context.Context, node string, p Program) error
	Condition(ctx context.Context, node string) (Condition, error)
	// Remove ends the program there and deletes what it kept.
	Remove(ctx context.Context, node string) error
	// Lend puts a key in that computer's own store. Asking again delivers it
	// again.
	Lend(ctx context.Context, node, identity, field string) (grant string, err error)
	TakeBack(ctx context.Context, grant string) error
	Exchange(ctx context.Context, node string, list *watchv1.WatchList) (*watchv1.WatchReport, error)
}

// Place is what the rental record knows about a computer.
type Place struct{ Rented, Ends, RunsTasksForRent, Website bool }

type Options struct {
	DB       *sql.DB
	Rentals  Rentals
	Reach    Reach
	Programs Programs
	// Key reads one of this computer's own keys. It returns keeper.ErrNoKey
	// when there is none.
	Key func(ctx context.Context, field string) (string, error)
	// Connected lists the providers a person allowed renting at.
	Connected func(context.Context) ([]string, error)
	// Places is keyed by Bridge node.
	Places func(context.Context) (map[string]Place, error)
	// Pretend holds the address of each pretend provider on this computer. With
	// any, every list is a rehearsal and says so.
	Pretend map[string]string
	// Changed is told when what keeps watch changes. It may be nil.
	Changed func(context.Context, *watchv1.Watcher)
	Now     func() time.Time
	Log     *log.Logger
}

type Service struct {
	Options
	store store
	wake  chan struct{}
	// steps keeps the slow work in one line, talk the messages.
	steps, talk sync.Mutex
	mu          sync.Mutex
	lentAt      map[string]lending
	failed      map[string]failure
	last        watchv1.WatchState
	looked      time.Time
	began       time.Time
}

// failure is a setup that the other computer couldn't do. Its cause stands
// until a later try works.
type failure struct {
	program string
	at      time.Time
	cause   *Refused
}

// lending is when a key went on its way, and when it was last sent again.
type lending struct{ first, last time.Time }

func New(o Options) *Service {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = log.Default()
	}
	return &Service{Options: o, store: store{db: o.DB}, wake: make(chan struct{}, 1), lentAt: map[string]lending{}, failed: map[string]failure{}, began: o.Now()}
}

func (s *Service) nudge() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// Run keeps everything moving until ctx ends.
func (s *Service) Run(ctx context.Context) {
	said := ""
	for {
		// The same trouble every two seconds would fill the log.
		if now := text(s.Step(ctx)); now != said && ctx.Err() == nil {
			if said = now; said != "" {
				s.Log.Printf("watch: %s", said)
			}
		}
		pause := time.NewTimer(s.pace(ctx))
		select {
		case <-ctx.Done():
			pause.Stop()
			return
		case <-pause.C:
		case <-s.wake:
			pause.Stop()
		}
	}
}

// pace is the wait before the next step. It is short while the program or a key
// was just sent, and until a watcher has spoken after this computer came back.
func (s *Service) pace(ctx context.Context) time.Duration {
	hosts, err := s.store.hosts(ctx)
	if err != nil {
		return every
	}
	needed, err := s.needed(ctx)
	if err != nil {
		return every
	}
	now := s.Now()
	for _, h := range hosts {
		fresh := now.Sub(h.AskedAt) < arrivesWithin
		switch {
		case h.HeardAt.Before(s.began) && now.Sub(s.began) < QuietAfter:
			return soon
		case h.Role == leaving || !h.Installed:
			if fresh {
				return soon
			}
		case slices.ContainsFunc(needed, func(row rentable.Row) bool { return s.onItsWay(h, row.ID) }):
			return soon
		}
	}
	return every
}

// onItsWay says that a key is missing there only because it hasn't arrived
// yet. One that a provider refused is never on its way.
func (s *Service) onItsWay(h host, providerID string) bool {
	if row, ok := rentable.Get(providerID); !ok || row.EndsItself() || h.Problem != "" {
		return false
	}
	if key := keyOf(h.Report, providerID); key != nil && key.GetReason() != waiting && key.GetReason() != keeper.ErrNoKey.Error() {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sent := s.lentAt[h.Node+"/"+providerID].first
	return sent.IsZero() || s.Now().Sub(sent) < arrivesWithin
}

// CatchUp goes before every round of the rental engine. When this computer was
// off or asleep, it hears first what the watcher did. Otherwise the engine
// would find those rentals gone by itself, and charge them until now. It only
// listens: installing can take minutes, and the engine has rentals to end.
func (s *Service) CatchUp(ctx context.Context) {
	// The wall clock, because the other one stands still during sleep.
	now := s.Now().Round(0)
	s.mu.Lock()
	away := s.looked.IsZero() || now.Sub(s.looked) > 2*every
	s.looked = now
	s.mu.Unlock()
	if !away {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, answerWithin)
	defer cancel()
	_, err := s.tell(ctx)
	if err := errors.Join(err, s.handOver(ctx)); err != nil {
		s.Log.Printf("watch: %v", err)
	}
}

// Step does whatever is due now. One computer's trouble never holds back
// another's.
func (s *Service) Step(ctx context.Context) error {
	s.steps.Lock()
	defer s.steps.Unlock()
	hosts, err := s.store.hosts(ctx)
	if err != nil {
		return err
	}
	var problems error
	if len(hosts) > 0 {
		computers, err := s.Reach.Computers(ctx)
		if err != nil {
			problems = fmt.Errorf("read the computers: %w", err)
		}
		for _, h := range hosts {
			if err != nil {
				break
			}
			i := slices.IndexFunc(computers, func(c Computer) bool { return c.Node == h.Node })
			var trouble error
			switch {
			case i < 0 && h.Role == leaving:
				trouble = plain.New("it is no longer joined, so its key can't be taken back from here. Delete the watcher's key at the provider, then remove the watcher again")
			case i < 0:
				trouble = plain.New("it is no longer joined")
			case !computers[i].Answering:
				trouble = plain.New("it isn't answering")
			case h.Role == leaving:
				trouble = s.remove(ctx, h)
			default:
				trouble = s.prepare(ctx, h, computers[i])
			}
			if err := s.store.problem(ctx, h.Node, text(trouble)); err != nil {
				problems = errors.Join(problems, err)
			}
		}
		if _, err := s.tell(ctx); err != nil {
			problems = errors.Join(problems, err)
		}
	}
	problems = errors.Join(problems, s.handOver(ctx), s.promote(ctx))
	s.announce(ctx)
	return problems
}

func text(err error) string {
	if err == nil {
		return ""
	}
	return plain.Of(err, plain.Fault)
}

func (s *Service) announce(ctx context.Context) {
	now, err := s.Watcher(ctx)
	if err != nil {
		return
	}
	s.mu.Lock()
	changed := s.last != now.GetState()
	s.last = now.GetState()
	s.mu.Unlock()
	if changed && s.Options.Changed != nil {
		s.Options.Changed(ctx, now)
	}
}

// prepare installs or upgrades the program and delivers its keys.
func (s *Service) prepare(ctx context.Context, h host, c Computer) error {
	if c.Refusal != "" && !h.Installed {
		return plain.Errorf("it can't be the watcher: %s", c.Refusal)
	}
	program, err := s.Programs.Program(ctx, c.OS, c.Arch)
	if errors.Is(err, ErrNoProgram) {
		return err
	}
	if err != nil {
		return &plain.Error{Says: "the watcher could not be made for that computer", Cause: err}
	}
	now := s.Now()
	silent := !h.Installed || now.Sub(h.HeardAt) > QuietAfter
	if h.Program == program.SHA256 && !silent {
		s.worked(h.Node)
	}
	before := s.failure(h.Node)
	if before != nil && before.program == program.SHA256 && now.Sub(before.at) < againAfter {
		return before.cause
	}
	if h.Program != program.SHA256 || (silent && now.Sub(h.AskedAt) > againAfter) {
		if err := s.Reach.Install(ctx, h.Node, program); err != nil {
			if refused := (*Refused)(nil); errors.As(err, &refused) {
				return s.refused(h.Node, program, refused)
			}
			return &plain.Error{Says: "it could not be installed there just now", Cause: err}
		}
		if err := s.store.asked(ctx, h.Node, program.SHA256, now); err != nil {
			return err
		}
	}
	if silent {
		condition, err := s.Reach.Condition(ctx, h.Node)
		if err != nil {
			return err
		}
		switch {
		case condition.Failed:
			return s.refused(h.Node, program, &Refused{Reason: condition.Reason, Detail: condition.Detail})
		case before != nil:
			return before.cause
		case condition.Gone && now.Sub(h.AskedAt) > arrivesWithin:
			return plain.New(cmp.Or(h.Problem, "The watcher isn't installed there. It is tried again within five minutes"))
		}
	}
	if !h.Installed || wrongWorld(h.Report) != "" {
		// A key leaves this computer only for a watcher that takes the list.
		return nil
	}
	return s.lendKeys(ctx, h)
}

func (s *Service) failure(node string) *failure {
	s.mu.Lock()
	defer s.mu.Unlock()
	if f, ok := s.failed[node]; ok {
		return &f
	}
	return nil
}

func (s *Service) refused(node string, p Program, cause *Refused) error {
	s.Log.Printf("watch: setting it up on %s: %s", node, cause.Detail)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failed[node] = failure{program: p.SHA256, at: s.Now(), cause: cause}
	return cause
}

// worked forgets a failure, so that the next step tries at once.
func (s *Service) worked(node string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.failed, node)
}

// needed are the providers a watcher must hold a key for: those a person rents
// at, and those where something still runs.
func (s *Service) needed(ctx context.Context) ([]rentable.Row, error) {
	ids, err := s.Connected(ctx)
	if err != nil {
		return nil, err
	}
	_, entries, err := s.Rentals.Entries(ctx)
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		ids = append(ids, entry.GetProviderId())
	}
	var out []rentable.Row
	for _, row := range rentable.All() {
		if slices.Contains(ids, row.ID) {
			out = append(out, row)
		}
	}
	return out, nil
}

func (s *Service) lendKeys(ctx context.Context, h host) error {
	needed, err := s.needed(ctx)
	if err != nil {
		return err
	}
	lent, err := s.store.keys(ctx, h.Node)
	if err != nil {
		return err
	}
	var problems error
	for _, row := range needed {
		if row.WatchField == "" {
			continue
		}
		grant := lent[row.ID]
		delete(lent, row.ID)
		way := h.Node + "/" + row.ID
		if ready := keyOf(h.Report, row.ID).GetReady(); grant != "" && (ready || s.recently(way)) {
			if ready {
				s.arrived(way)
			}
			continue
		}
		if err := s.checkKey(ctx, row); err != nil {
			problems = errors.Join(problems, &plain.Error{Says: row.Name + ": " + text(err), Cause: err})
			continue
		}
		grant, err := s.Reach.Lend(ctx, h.Node, rentable.KeyIdentity, row.WatchField)
		if err != nil {
			problems = errors.Join(problems, &plain.Error{Says: "the " + row.Name + " key could not be brought there just now", Cause: err})
			continue
		}
		s.sent(way)
		if err := s.store.lent(ctx, h.Node, row.ID, grant); err != nil {
			return err
		}
	}
	// A key nobody needs any more is only a risk.
	for providerID, grant := range lent {
		if err := s.Reach.TakeBack(ctx, grant); err != nil {
			problems = errors.Join(problems, err)
			continue
		}
		problems = errors.Join(problems, s.store.returned(ctx, h.Node, providerID))
	}
	return problems
}

// recently says that a key was sent a short while ago. Sending it again would
// only replace one that is about to arrive.
func (s *Service) recently(way string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	at, ok := s.lentAt[way]
	return ok && s.Now().Sub(at.last) < againAfter
}

func (s *Service) sent(way string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	at := s.lentAt[way]
	at.last = s.Now()
	if at.first.IsZero() {
		at.first = at.last
	}
	s.lentAt[way] = at
}

func (s *Service) arrived(way string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.lentAt, way)
}

// checkKey tries a key here before it travels. The watcher gets the smallest
// one there is. Where a key can always do everything, it may leave only when
// its project holds nothing but our rentals.
func (s *Service) checkKey(ctx context.Context, row rentable.Row) error {
	adapter := row.New(rentable.Parts{BaseURL: s.Pretend[row.ID], Now: s.Now, Token: func(ctx context.Context) (string, error) { return s.Key(ctx, row.WatchField) }})
	prober, ok := adapter.(provider.KeyProber)
	if !ok {
		return plain.New("its keys can't be checked")
	}
	powers, err := prober.ProbeKey(ctx)
	switch {
	case errors.Is(err, keeper.ErrNoKey):
		return plain.New("the watcher needs a key of its own")
	case errors.Is(err, rentable.ErrPretendKey), errors.Is(err, rentable.ErrRealKey):
		return plain.New(keeper.Because(err))
	case errors.Is(err, provider.ErrKeyRefused):
		return plain.New("the provider refused the watcher's key")
	case err != nil:
		return &plain.Error{Says: "the watcher's key couldn't be checked just now", Cause: err}
	case powers.SmallKeys && powers.Create != nil && *powers.Create:
		return plain.New("the watcher's key can also rent. Give it one that can only look and delete")
	case !powers.SmallKeys && len(powers.Foreign) > 0:
		return plain.Errorf("a watcher's key there can delete everything in its project, and that project holds %d servers this app didn't rent", len(powers.Foreign))
	}
	return nil
}

// remove takes everything back from an old watcher.
func (s *Service) remove(ctx context.Context, h host) error {
	lent, err := s.store.keys(ctx, h.Node)
	if err != nil {
		return err
	}
	for providerID, grant := range lent {
		if err := s.Reach.TakeBack(ctx, grant); err != nil {
			return &plain.Error{Says: "its key could not be taken back just now", Cause: err}
		}
		if err := s.store.returned(ctx, h.Node, providerID); err != nil {
			return err
		}
	}
	if s.Now().Sub(h.AskedAt) > againAfter {
		if err := s.Reach.Remove(ctx, h.Node); err != nil {
			return &plain.Error{Says: "the watcher could not be removed there just now", Cause: err}
		}
		if err := s.store.asked(ctx, h.Node, "", s.Now()); err != nil {
			return err
		}
	}
	condition, err := s.Reach.Condition(ctx, h.Node)
	switch {
	case err != nil:
		return err
	case condition.Gone:
		return s.store.forget(ctx, h.Node)
	case condition.Failed:
		return plain.New(condition.Reason)
	}
	return nil
}

// tell hands the current list to every computer that may hold one, and reports
// whether all of them answered with its number.
func (s *Service) tell(ctx context.Context) (all bool, err error) {
	s.talk.Lock()
	defer s.talk.Unlock()
	hosts, err := s.store.hosts(ctx)
	if err != nil || len(hosts) == 0 {
		return err == nil, err
	}
	sender, err := s.store.sender(ctx)
	if err != nil {
		return false, err
	}
	version, entries, err := s.Rentals.Entries(ctx)
	if err != nil {
		return false, err
	}
	needed, err := s.needed(ctx)
	if err != nil {
		return false, err
	}
	list := &watchv1.WatchList{SenderId: sender, Version: version, RehearsalProviderIds: slices.Sorted(maps.Keys(s.Pretend))}
	for _, row := range needed {
		if !row.EndsItself() {
			list.ProviderIds = append(list.ProviderIds, row.ID)
		}
	}
	for _, entry := range entries {
		if row, ok := rentable.Get(entry.GetProviderId()); !ok || !row.EndsItself() {
			list.Entries = append(list.Entries, entry)
		}
	}
	type answer struct {
		sure bool
		err  error
	}
	answers := make([]answer, len(hosts))
	var wg sync.WaitGroup
	for i, h := range hosts {
		wg.Go(func() {
			sure, err := s.exchange(ctx, h, &watchv1.WatchList{SenderId: list.SenderId, Version: list.Version, Entries: list.Entries, ProviderIds: list.ProviderIds, RehearsalProviderIds: list.RehearsalProviderIds})
			answers[i] = answer{sure, err}
		})
	}
	wg.Wait()
	all = true
	for i, a := range answers {
		if a.err != nil {
			err = errors.Join(err, fmt.Errorf("%s: %w", hosts[i].Name, a.err), s.store.firstProblem(ctx, hosts[i].Node, text(a.err)))
		}
		all = all && a.sure
	}
	return all, err
}

// holds says whether a computer may have a list with something on it. Numbers
// start at zero, before anything was ever rented.
func (h host) holds() bool { return h.Sent > 0 }

func (s *Service) exchange(ctx context.Context, h host, list *watchv1.WatchList) (sure bool, err error) {
	if h.Program == "" && !h.holds() {
		// Nothing was installed there yet, so it can't end anything.
		return true, nil
	}
	if list.TakenResultIds, err = s.store.acknowledged(ctx, h.Report); err != nil {
		return false, err
	}
	// The program may start and take the list before this returns.
	if err := s.store.sending(ctx, h.Node, list.GetVersion()); err != nil {
		return false, err
	}
	call, cancel := context.WithTimeout(ctx, answerWithin)
	defer cancel()
	before := s.Now()
	list.SentAt = timestamppb.New(before)
	report, err := s.Reach.Exchange(call, h.Node, list)
	if err != nil {
		if !h.Installed {
			// Still starting. Its condition says when that goes wrong.
			return false, nil
		}
		return false, &plain.Error{Says: "it does not answer", Cause: err}
	}
	if report.GetRefused() == keeper.OtherSender {
		return false, plain.New("it already keeps watch for another Vrooli")
	}
	after := s.Now()
	ahead := report.GetNow().AsTime().Sub(before.Add(after.Sub(before) / 2)).Round(time.Second)
	if err := s.store.heard(ctx, h.Node, list.GetVersion(), report, ahead, after); err != nil {
		return false, err
	}
	if len(report.GetResults()) > 0 || !h.Installed {
		// The loop brings the record up to date, and delivers the keys after the
		// first answer. The caller may hold a lock that the record needs.
		s.nudge()
	}
	if reason := wrongWorld(report); reason != "" {
		return false, plain.New(reason)
	}
	switch held := report.GetConfirmedVersion(); {
	case held > list.GetVersion() || report.GetRefused() == keeper.Conflict:
		if err := s.Rentals.Raise(ctx, max(held, list.GetVersion())); err != nil {
			return false, err
		}
		s.nudge()
		return false, nil
	case report.GetRefused() != "":
		return false, plain.Errorf("it refused the list: %s", report.GetRefused())
	default:
		return held == list.GetVersion(), nil
	}
}

// handOver completes rental records. A result stays waiting until the record
// has it, and only then may the watcher forget it.
func (s *Service) handOver(ctx context.Context) error {
	waiting, err := s.store.waiting(ctx)
	if err != nil {
		return err
	}
	var problems error
	for _, result := range waiting {
		if err := s.Rentals.Take(ctx, result); err != nil {
			problems = errors.Join(problems, fmt.Errorf("record what the watcher did about %s: %w", result.GetRentalId(), err))
			continue
		}
		if err := s.store.taken(ctx, result.GetId(), s.Now()); err != nil {
			problems = errors.Join(problems, err)
		}
	}
	return problems
}

// promote lets the next watcher take over once it could do the job alone.
func (s *Service) promote(ctx context.Context) error {
	hosts, err := s.store.hosts(ctx)
	if err != nil {
		return err
	}
	needed, err := s.needed(ctx)
	if err != nil {
		return err
	}
	for _, h := range hosts {
		if h.Role != next || h.Confirmed < h.Sent {
			continue
		}
		if state, _ := s.state(h, needed); state != watchv1.WatchState_WATCH_STATE_WATCHING {
			continue
		}
		if err := s.store.promote(ctx, h.Node); err != nil {
			return err
		}
		s.nudge()
	}
	return nil
}
