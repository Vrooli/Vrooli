// Package keeper is the watcher: it holds one Compute Manager's numbered list
// of rentals and ends each one that is still there a minute after its time.
//
// It can delete, so it is narrow. It acts only on IDs written in the list, and
// on a server only while the server still carries the sender's mark. Nothing it
// finds by looking around is ever ended. A refused key, a wrong clock or a
// silent provider is reported and tried again, and never read as "gone".
package keeper

import (
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	watchv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/watch"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"compute-manager/internal/plain"
	"compute-manager/internal/provider"
	"compute-manager/internal/provider/rentable"
)

// Outcomes of trying to end one rental.
const (
	Gone            = "gone"
	StillThere      = "still_there"
	RefusedUnmarked = "refused_unmarked"
	KeyRefused      = "key_refused"
	Unreachable     = "unreachable"
)

// Why a list was not taken.
const (
	OtherSender = "other_sender"
	Conflict    = "conflict"
	Ending      = "ending"
	Invalid     = "invalid"
	// The list is a rehearsal, and this watcher would reach a real provider.
	NotRehearsing = "not_rehearsing"
	// The list is real, and this watcher is set up for a rehearsal.
	RehearsalOnly = "rehearsal_only"
)

// Grace is how long the computer that rented it has to end a rental first.
const Grace = time.Minute

// Source is one provider the watcher can end rentals at.
type Source struct {
	Provider provider.Provider
	Name     string
	// Dates reads the clock from the adapter's own replies.
	Dates *DateReader
}

type Options struct {
	Dir     string
	Sources []Source
	// Pretend names the providers with a pretend address on this computer.
	Pretend []string
	Now     func() time.Time
	Log     *log.Logger
	// Grace, Every, KeyEvery and Settle have sensible defaults. Tests shorten them.
	Grace, Every, KeyEvery, Settle time.Duration
}

type Keeper struct {
	opts    Options
	store   store
	clocks  *clocks
	sources map[string]*source
	order   []string

	mu        sync.Mutex
	state     *state
	ending    string
	lastCheck time.Time
	wake      chan struct{}

	// One pass at a time, so two never try to end the same thing.
	pass sync.Mutex
}

type source struct {
	Source
	checked time.Time
	key     *watchv1.ProviderKey
	powers  provider.KeyPowers
	err     error
}

// New loads what the watcher held before it stopped.
func New(opts Options) (*Keeper, error) {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Log == nil {
		opts.Log = log.Default()
	}
	for _, d := range []struct {
		field *time.Duration
		value time.Duration
	}{{&opts.Grace, Grace}, {&opts.Every, time.Minute}, {&opts.KeyEvery, 10 * time.Minute}, {&opts.Settle, 20 * time.Second}} {
		if *d.field <= 0 {
			*d.field = d.value
		}
	}
	k := &Keeper{opts: opts, store: store{dir: opts.Dir}, clocks: &clocks{now: opts.Now}, sources: map[string]*source{}, wake: make(chan struct{}, 1)}
	held, err := k.store.load()
	if held == nil {
		return nil, fmt.Errorf("open the list: %w", err)
	}
	if err != nil {
		opts.Log.Printf("watcher: %v", err)
	}
	k.state = held
	for _, in := range opts.Sources {
		id := in.Provider.Name()
		if in.Dates != nil {
			in.Dates.listen(opts.Now, k.clocks.heardProvider)
		}
		k.sources[id] = &source{Source: in, key: &watchv1.ProviderKey{ProviderId: id, ProviderName: in.Name, Reason: "not checked yet"}}
		k.order = append(k.order, id)
	}
	return k, nil
}

// Exchange takes a list if it may, and always answers with what is held now.
func (k *Keeper) Exchange(_ context.Context, list *watchv1.WatchList) (*watchv1.WatchReport, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	held := k.state.List
	if held.GetSenderId() != "" && held.GetSenderId() != list.GetSenderId() {
		// A stranger learns nothing about what is held here.
		return &watchv1.WatchReport{Now: timestamppb.New(k.opts.Now()), Refused: OtherSender}, nil
	}
	refused, err := k.take(held, list)
	if err != nil {
		return nil, err
	}
	if refused == "" {
		k.lookAgain()
	}
	report := k.report()
	report.Refused = refused
	return report, nil
}

// lookAgain checks now when a key is missing here. Its sender asks because the
// key was just sent, and shouldn't hear for a minute that there is none.
func (k *Keeper) lookAgain() {
	for _, id := range k.order {
		src := k.sources[id]
		if wanted(k.state.List, id) && errors.Is(src.err, ErrNoKey) && k.opts.Now().Sub(src.checked).Abs() >= time.Second {
			k.poke()
			return
		}
	}
}

func (k *Keeper) poke() {
	select {
	case k.wake <- struct{}{}:
	default:
	}
}

// unfit says why a list must not be acted on here. A rehearsal reaches only
// pretend providers, and a real list only real ones, so one missing file can't
// turn the one into the other. Every provider in a rehearsal has to be pretend.
func (k *Keeper) unfit(list *watchv1.WatchList) string {
	here, said := set(k.opts.Pretend), set(list.GetRehearsalProviderIds())
	if len(said) == 0 {
		if len(here) > 0 {
			return RehearsalOnly
		}
		return ""
	}
	if !maps.Equal(here, said) {
		return NotRehearsing
	}
	real := func(id string) bool { return !said[id] }
	if slices.ContainsFunc(list.GetProviderIds(), real) ||
		slices.ContainsFunc(list.GetEntries(), func(e *watchv1.WatchEntry) bool { return real(e.GetProviderId()) }) {
		return NotRehearsing
	}
	return ""
}

func set(ids []string) map[string]bool {
	out := map[string]bool{}
	for _, id := range ids {
		out[id] = true
	}
	return out
}

func (k *Keeper) take(held, list *watchv1.WatchList) (refused string, err error) {
	if reason := k.unfit(list); reason != "" {
		k.opts.Log.Printf("watcher: refused list %d: %s", list.GetVersion(), reason)
		return reason, nil
	}
	if reason := invalid(list); reason != "" {
		k.opts.Log.Printf("watcher: refused list %d: %s", list.GetVersion(), reason)
		return Invalid, nil
	}
	// The first list from anyone makes them the sender, whatever its number.
	first := held.GetSenderId() == ""
	if list.GetVersion() < held.GetVersion() {
		return "", nil
	}
	if !first && list.GetVersion() == held.GetVersion() && !sameEntries(held, list) {
		return Conflict, nil
	}
	if k.ending != "" && !sameEntry(find(held, k.ending), find(list, k.ending)) {
		return Ending, nil
	}
	if list.GetSentAt().IsValid() {
		k.clocks.heardSender(list.GetSentAt().AsTime())
	}
	next := &state{Seq: k.state.Seq, List: proto.CloneOf(list), Results: map[string]*kept{}, Seen: map[string]bool{}}
	next.List.TakenResultIds = nil
	changed := first || list.GetVersion() != held.GetVersion() || !slices.Equal(held.GetProviderIds(), list.GetProviderIds())
	for id, item := range k.state.Results {
		if !item.Taken && slices.Contains(list.GetTakenResultIds(), item.Result.GetId()) {
			item = &kept{Result: item.Result, Taken: true}
			changed = true
		}
		if item.Taken && find(list, id) == nil {
			changed = true
			continue
		}
		next.Results[id] = item
	}
	for _, entry := range list.GetEntries() {
		for _, r := range entry.GetResources() {
			if key := seenKey(entry, r); k.state.Seen[key] {
				next.Seen[key] = true
			}
		}
	}
	if !changed {
		return "", nil
	}
	if err := k.store.save(next); err != nil {
		return "", err
	}
	k.state = next
	k.poke()
	return "", nil
}

func (k *Keeper) report() *watchv1.WatchReport {
	out := &watchv1.WatchReport{ConfirmedVersion: k.state.List.GetVersion(), Now: timestamppb.New(k.opts.Now()), RehearsalProviderIds: k.opts.Pretend}
	if !k.lastCheck.IsZero() {
		out.LastCheckAt = timestamppb.New(k.lastCheck)
	}
	for _, item := range k.state.Results {
		if !item.Taken {
			out.Results = append(out.Results, proto.CloneOf(item.Result))
		}
	}
	slices.SortFunc(out.Results, func(a, b *watchv1.WatchResult) int { return strings.Compare(a.GetId(), b.GetId()) })
	for _, id := range k.order {
		if wanted(k.state.List, id) {
			out.Keys = append(out.Keys, proto.CloneOf(k.sources[id].key))
		}
	}
	if by, provider, known := k.clocks.ahead(); known && provider {
		seconds := int64(by.Round(time.Second) / time.Second)
		out.ClockAheadSeconds = &seconds
	}
	return out
}

// Run checks now, after every new list, and once a minute.
func (k *Keeper) Run(ctx context.Context) {
	tick := time.NewTicker(k.opts.Every)
	defer tick.Stop()
	for {
		k.Check(ctx)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-k.wake:
		}
	}
}

// Check ends whatever is a minute past its end, and proves the keys still work.
func (k *Keeper) Check(ctx context.Context) {
	k.pass.Lock()
	defer k.pass.Unlock()
	k.mu.Lock()
	list := proto.CloneOf(k.state.List)
	k.mu.Unlock()
	entries := list.GetEntries()
	// The addresses may have changed since the list was taken.
	if k.unfit(list) != "" && list.GetSenderId() != "" {
		return
	}
	for _, id := range k.order {
		if wanted(list, id) {
			k.checkKey(ctx, k.sources[id], false)
		}
	}
	for _, entry := range entries {
		if ctx.Err() != nil {
			return
		}
		if maybe, _ := k.clocks.reached(k.due(entry)); maybe {
			k.end(ctx, entry)
		} else {
			k.look(ctx, entry)
		}
	}
	k.mu.Lock()
	k.lastCheck = k.opts.Now()
	k.mu.Unlock()
}

func (k *Keeper) due(entry *watchv1.WatchEntry) time.Time {
	return entry.GetEndAt().AsTime().Add(k.opts.Grace)
}

// checkKey asks the provider what the key can do. A failing key is asked about
// again at every check, a working one now and then.
func (k *Keeper) checkKey(ctx context.Context, src *source, force bool) {
	if !force && src.err == nil && !src.checked.IsZero() && k.opts.Now().Sub(src.checked).Abs() < k.opts.KeyEvery {
		return
	}
	key := &watchv1.ProviderKey{ProviderId: src.Provider.Name(), ProviderName: src.Name}
	prober, ok := src.Provider.(provider.KeyProber)
	var powers provider.KeyPowers
	var err error
	if ok {
		powers, err = prober.ProbeKey(ctx)
	}
	switch {
	case !ok:
		err = plain.New("this provider can't say what a key may do")
		key.Reason = Because(err)
	case err != nil:
		key.Reason = Because(err)
	case powers.Look != nil && !*powers.Look, powers.Delete != nil && !*powers.Delete:
		err = fmt.Errorf("%w: it can't look and delete", provider.ErrKeyRefused)
		key.Reason = "the key can't look and delete"
	default:
		key.Ready = true
		key.Scope = "full"
		if powers.SmallKeys && (powers.Create == nil || !*powers.Create) {
			key.Scope = "look_and_delete"
		}
	}
	k.mu.Lock()
	src.checked, src.key, src.powers, src.err = k.opts.Now(), key, powers, err
	k.mu.Unlock()
}

func seenKey(entry *watchv1.WatchEntry, r *watchv1.Resource) string {
	return entry.GetProviderId() + "/" + r.GetKind() + "/" + r.GetId()
}

func servers(entry *watchv1.WatchEntry) (out []*watchv1.Resource) {
	for _, r := range entry.GetResources() {
		if r.GetKind() == string(provider.ResourceServer) {
			out = append(out, r)
		}
	}
	return out
}

// look reads each server once, long before its end. A key that has seen a
// server is a key for the right account, so its later "not found" means gone.
func (k *Keeper) look(ctx context.Context, entry *watchv1.WatchEntry) {
	src := k.sources[entry.GetProviderId()]
	if src == nil || src.err != nil {
		return
	}
	marked, ok := src.Provider.(provider.Marked)
	if !ok {
		return
	}
	for _, server := range servers(entry) {
		if k.seen(entry, server) {
			continue
		}
		if _, err := marked.Mark(ctx, server.GetId()); err == nil || errors.Is(err, provider.ErrNotOurs) {
			k.saw(entry, server)
		}
	}
}

func (k *Keeper) seen(entry *watchv1.WatchEntry, r *watchv1.Resource) bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.state.Seen[seenKey(entry, r)]
}

func (k *Keeper) saw(entry *watchv1.WatchEntry, r *watchv1.Resource) {
	k.mu.Lock()
	defer k.mu.Unlock()
	key := seenKey(entry, r)
	if k.state.Seen[key] {
		return
	}
	k.state.Seen[key] = true
	if err := k.store.save(k.state); err != nil {
		k.opts.Log.Printf("watcher: %v", err)
	}
}

// end tries one rental, and keeps what came of it.
func (k *Keeper) end(ctx context.Context, asked *watchv1.WatchEntry) {
	k.mu.Lock()
	// The list may have changed since this pass began.
	entry := find(k.state.List, asked.GetRentalId())
	last := k.state.Results[asked.GetRentalId()]
	if !sameEntry(entry, asked) || (last != nil && last.Result.GetOutcome() == Gone) {
		k.mu.Unlock()
		return
	}
	k.ending = entry.GetRentalId()
	entry = proto.CloneOf(entry)
	k.mu.Unlock()

	result := k.try(ctx, entry, last)

	k.mu.Lock()
	defer k.mu.Unlock()
	k.ending = ""
	if result == nil {
		return
	}
	now := remember(last, result)
	k.state.Results[entry.GetRentalId()] = now
	if err := k.store.save(k.state); err != nil {
		k.opts.Log.Printf("watcher: %v", err)
	}
	// The same answer every minute would fill the log.
	if last != nil && last.Result.GetId() == now.Result.GetId() {
		return
	}
	k.opts.Log.Printf("watcher: rental %s at %s: %s %s", entry.GetRentalId(), entry.GetProviderId(), result.GetOutcome(), result.GetReason())
}

// remember gives news a new ID, so the sender stores it even after taking the
// last one. The same answer again only counts another try.
func remember(last *kept, now *watchv1.WatchResult) *kept {
	now.Tries = 1
	if last != nil {
		now.Tries = last.Result.GetTries() + 1
		if last.Result.GetOutcome() == now.GetOutcome() && last.Result.GetReason() == now.GetReason() && confirmed(last.Result) == confirmed(now) {
			now.Id = last.Result.GetId()
			return &kept{Result: now, Taken: last.Taken}
		}
	}
	now.Id = uuid.NewString()
	return &kept{Result: now}
}

func confirmed(r *watchv1.WatchResult) (n int) {
	for _, item := range r.GetResources() {
		if item.GetConfirmedGoneAt() != nil {
			n++
		}
	}
	return n
}

// try returns nil when it turns out not to be time yet.
func (k *Keeper) try(ctx context.Context, entry *watchv1.WatchEntry, last *kept) *watchv1.WatchResult {
	result := &watchv1.WatchResult{RentalId: entry.GetRentalId(), ProviderId: entry.GetProviderId(), TriedAt: timestamppb.New(k.opts.Now())}
	for _, r := range entry.GetResources() {
		item := &watchv1.ResourceResult{Resource: r}
		// What was once confirmed gone stays so. IDs are never used twice.
		if last != nil {
			for _, before := range last.Result.GetResources() {
				if proto.Equal(before.GetResource(), r) {
					item.ConfirmedGoneAt = before.GetConfirmedGoneAt()
				}
			}
		}
		result.Resources = append(result.Resources, item)
	}
	say := func(outcome, reason string) *watchv1.WatchResult {
		result.Outcome, result.Reason = outcome, reason
		return result
	}
	src := k.sources[entry.GetProviderId()]
	if src == nil {
		return say(Unreachable, "this watcher doesn't know the provider")
	}
	owner, canEnd := src.Provider.(provider.ResourceOwner)
	marked, canMark := src.Provider.(provider.Marked)
	if !canEnd || !canMark {
		return say(Unreachable, "this watcher can't end things at the provider")
	}
	if src.Dates != nil {
		src.Dates.forget()
	}
	k.checkKey(ctx, src, true)
	if src.err != nil {
		return say(outcomeOf(src.err), Because(src.err))
	}
	if entry.GetAccount() != "" && src.powers.Account != "" && entry.GetAccount() != src.powers.Account {
		return say(KeyRefused, "the key here opens another account")
	}
	if !k.itIsTime(src, entry) {
		return nil
	}

	// Every server is read before any is ended: one without our mark means the
	// list and the provider disagree, and then nothing here is touched.
	var there []*watchv1.ResourceResult
	known := entry.GetAccount() != "" && entry.GetAccount() == src.powers.Account
	for _, item := range result.Resources {
		if item.GetResource().GetKind() != string(provider.ResourceServer) || item.ConfirmedGoneAt != nil {
			known = known || item.ConfirmedGoneAt != nil
			continue
		}
		mark, err := marked.Mark(ctx, item.GetResource().GetId())
		switch {
		case errors.Is(err, provider.ErrInstanceNotFound):
			if !known && !k.seen(entry, item.GetResource()) {
				return say(KeyRefused, "the key here has never seen this server, so it may open another account")
			}
			known = true
			item.ConfirmedGoneAt = timestamppb.New(k.opts.Now())
		case err != nil:
			return say(outcomeOf(err), Because(err))
		case entry.GetMark() == "" || mark != entry.GetMark():
			return say(RefusedUnmarked, "the server doesn't carry our mark")
		default:
			known = true
			k.saw(entry, item.GetResource())
			there = append(there, item)
		}
	}
	if !known {
		return say(KeyRefused, "nothing shows that the key here is for the right account")
	}
	// Disks and addresses come free only once their server is gone.
	for _, item := range result.Resources {
		if item.GetResource().GetKind() != string(provider.ResourceServer) && item.ConfirmedGoneAt == nil {
			there = append(there, item)
		}
	}
	for _, item := range there {
		r := provider.Resource{Kind: provider.ResourceKind(item.GetResource().GetKind()), ID: item.GetResource().GetId()}
		if err := k.endOne(ctx, owner, r); err != nil {
			return say(outcomeOf(err), Because(err))
		}
		item.ConfirmedGoneAt = timestamppb.New(k.opts.Now())
	}
	return say(Gone, "")
}

// itIsTime is the last check before anything is ended. The provider has just
// answered, so its own date decides. Without one, both clocks must agree.
func (k *Keeper) itIsTime(src *source, entry *watchv1.WatchEntry) bool {
	if src.Dates != nil {
		if date := src.Dates.latest(); !date.IsZero() {
			return !date.Before(k.due(entry).Truncate(time.Second))
		}
	}
	_, surely := k.clocks.reached(k.due(entry))
	return surely
}

// endOne ends one thing and waits until the provider says it is gone.
func (k *Keeper) endOne(ctx context.Context, owner provider.ResourceOwner, r provider.Resource) error {
	endErr := owner.EndResource(ctx, r)
	if errors.Is(endErr, provider.ErrNotOurs) || errors.Is(endErr, provider.ErrKeyRefused) {
		return endErr
	}
	// An error can hide a delete that happened, so the exact read decides.
	ctx, cancel := context.WithTimeout(ctx, k.opts.Settle)
	defer cancel()
	for {
		err := owner.ConfirmGone(ctx, r)
		if err == nil {
			return nil
		}
		if endErr != nil {
			return endErr
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(k.opts.Settle / 10):
		}
	}
}

func outcomeOf(err error) string {
	var refusal *provider.Refusal
	switch {
	case errors.Is(err, provider.ErrKeyRefused), errors.Is(err, ErrNoKey), errors.Is(err, ErrStoreClosed):
		return KeyRefused
	case errors.Is(err, provider.ErrNotOurs):
		return RefusedUnmarked
	case errors.Is(err, provider.ErrProviderUnavailable), errors.Is(err, context.Canceled):
		return Unreachable
	case errors.Is(err, provider.ErrStillAttached), errors.As(err, &refusal), errors.Is(err, context.DeadlineExceeded):
		return StillThere
	}
	return StillThere
}

var (
	// ErrNoKey means this computer's store holds no key for the provider.
	ErrNoKey = plain.New("no key is stored here")
	// ErrStoreClosed means the store could not be opened, so whether it holds a
	// key is not known.
	ErrStoreClosed = plain.New("the credential store here didn't open")
)

// Because says a failure in words for a person. The page shows it on another
// computer than the one it happened on.
func Because(err error) string {
	var refused *provider.Refusal
	switch {
	case errors.Is(err, ErrNoKey):
		return ErrNoKey.Error()
	case errors.Is(err, ErrStoreClosed):
		return ErrStoreClosed.Error()
	case errors.Is(err, rentable.ErrPretendKey):
		return "it is a pretend key, so it wasn't sent to a real provider"
	case errors.Is(err, rentable.ErrRealKey):
		return "it is a real key, so it wasn't sent to a pretend provider"
	case errors.Is(err, provider.ErrKeyRefused):
		return "the provider refused the key"
	case errors.Is(err, provider.ErrStillAttached):
		return "a server still uses it"
	case errors.Is(err, provider.ErrProviderUnavailable):
		return "the provider didn't answer"
	case errors.As(err, &refused):
		return refused.Error()
	}
	return plain.Of(err, "something went wrong there, and that computer's log says what")
}

// invalid says what is wrong with a list. A missing end is never "forever",
// and nothing is ever ended for want of one.
func invalid(list *watchv1.WatchList) string {
	if list.GetSenderId() == "" || list.GetVersion() < 0 {
		return "it has no sender or number"
	}
	seen := map[string]bool{}
	for _, entry := range list.GetEntries() {
		id := entry.GetRentalId()
		switch {
		case id == "" || seen[id]:
			return "a rental has no ID, or appears twice"
		case entry.GetProviderId() == "":
			return "rental " + id + " has no provider"
		case !entry.GetEndAt().IsValid() || entry.GetEndAt().AsTime().Unix() <= 0:
			return "rental " + id + " has no end"
		case len(entry.GetResources()) == 0:
			return "rental " + id + " has nothing to end"
		}
		seen[id] = true
		for _, r := range entry.GetResources() {
			kind := provider.ResourceKind(r.GetKind())
			if r.GetId() == "" || (kind != provider.ResourceServer && kind != provider.ResourceDisk && kind != provider.ResourceAddress) {
				return "rental " + id + " lists something a watcher never ends"
			}
		}
	}
	return ""
}

func find(list *watchv1.WatchList, rental string) *watchv1.WatchEntry {
	for _, entry := range list.GetEntries() {
		if entry.GetRentalId() == rental {
			return entry
		}
	}
	return nil
}

// wanted says whether the sender expects a key for this provider here.
func wanted(list *watchv1.WatchList, providerID string) bool {
	return slices.Contains(list.GetProviderIds(), providerID) ||
		slices.ContainsFunc(list.GetEntries(), func(e *watchv1.WatchEntry) bool { return e.GetProviderId() == providerID })
}

func sameEntry(a, b *watchv1.WatchEntry) bool { return a != nil && b != nil && proto.Equal(a, b) }

func sameEntries(a, b *watchv1.WatchList) bool {
	return proto.Equal(&watchv1.WatchList{Entries: a.GetEntries()}, &watchv1.WatchList{Entries: b.GetEntries()})
}
