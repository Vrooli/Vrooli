package access

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/api-core/schedule"

	"tunnel-manager/internal/httpc"
)

const (
	// visitsAtOnce bounds how many hosts are looked at side by side.
	visitsAtOnce = 12
	// lookBudget ends a look at all addresses. What hasn't answered by then is
	// not known.
	lookBudget = 20 * time.Second
)

// Service is the application surface of the access domain.
type Service interface {
	// Audit looks at every address and changes nothing. What can't be read is
	// in the findings as not known; an error means that there is no list of
	// addresses to look at.
	Audit(ctx context.Context) (Report, error)
	// Repair makes one round: it looks, takes the smallest step that closes
	// each proven door, and looks again.
	Repair(ctx context.Context, order Order) (Round, error)
	// Restore puts a saved application back.
	Restore(ctx context.Context, savedID string) (Saved, *Finding, error)
	// DeclarePublic records a person's decision that an address is open to
	// everyone. An empty declaration reason takes it back.
	DeclarePublic(ctx context.Context, d Declaration) (*Declaration, error)
	// History returns what is on record. It asks nobody.
	History(ctx context.Context, limit int) (History, error)
}

// Tunnel switches one address of the manifest on or off at the tunnel. It
// touches neither its route nor its DNS record.
type Tunnel interface {
	Serve(ctx context.Context, host string, on bool) error
}

// Deps wires the service.
type Deps struct {
	// GrantEvents adds the broker's recorded transitions to access history.
	GrantEvents func(context.Context, int) ([]Event, error)
	Addresses   Addresses
	Setup       Keeper
	Stranger    *Stranger
	// Local asks the apps on this computer.
	Local  httpc.Doer
	Store  *Store
	Tunnel Tunnel
	Clock  schedule.Clock
	// MadeUpPath returns a path no app serves on purpose. Nil means a random
	// one, so that no rule can be written for it.
	MadeUpPath func() string
	// Pause waits between two looks. Nil means real time.
	Pause func(context.Context, time.Duration) error
}

type service struct {
	deps Deps
	// round lets one round run at a time.
	round chan struct{}

	lastLock sync.Mutex
	last     *Report
}

// NewService builds the service.
func NewService(d Deps) *service {
	if d.Clock == nil {
		d.Clock = schedule.System()
	}
	if d.MadeUpPath == nil {
		d.MadeUpPath = randomPath
	}
	if d.Pause == nil {
		d.Pause = pause
	}
	return &service{deps: d, round: make(chan struct{}, 1)}
}

var _ Service = (*service)(nil)

func pause(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// sight is one look with everything it was based on.
type sight struct {
	report       Report
	account      Account
	accountErr   error
	team         string
	declarations map[string]Declaration
	// ours are all the names in the manifest, whichever were looked at.
	ours map[string]bool
}

func (s sight) find(host string) *Finding {
	for i := range s.report.Findings {
		if s.report.Findings[i].Address.Host == host {
			return &s.report.Findings[i]
		}
	}
	return nil
}

func (s *service) Audit(ctx context.Context) (Report, error) {
	seen, err := s.look(ctx, nil)
	if err == nil {
		s.remember(seen.report)
	}
	return seen.report, err
}

func (s *service) remember(r Report) {
	s.lastLock.Lock()
	defer s.lastLock.Unlock()
	s.last = &r
}

func (s *service) lastReport() *Report {
	s.lastLock.Lock()
	defer s.lastLock.Unlock()
	return s.last
}

// look looks at the given hosts, or at all of them.
func (s *service) look(ctx context.Context, only []string) (sight, error) {
	return s.lookAt(ctx, s.deps.Addresses, only)
}

func (s *service) lookAt(ctx context.Context, book Addresses, only []string) (sight, error) {
	addresses, err := book.Addresses(ctx)
	if err != nil {
		return sight{}, fmt.Errorf("list the addresses: %w", err)
	}
	ours := map[string]bool{}
	for _, a := range addresses {
		ours[a.Host] = a.InManifest
	}
	if only != nil {
		addresses = slices.DeleteFunc(slices.Clone(addresses), func(a Address) bool { return !slices.Contains(only, a.Host) })
	}
	closures, err := s.deps.Store.Closures(ctx)
	if err != nil {
		return sight{}, err
	}
	seen := sight{ours: ours, report: Report{CheckedAt: s.deps.Clock.Now().UTC(), Findings: make([]Finding, len(addresses))}}
	if seen.declarations, err = s.deps.Store.Declarations(ctx); err != nil {
		return sight{}, err
	}
	if len(addresses) == 0 {
		return seen, nil
	}
	ctx, cancel := context.WithTimeout(ctx, lookBudget)
	defer cancel()

	seen.account, seen.accountErr = s.deps.Setup.Account(ctx)
	seen.report.Remark = seen.account.Remark
	// Without our own team domain a sign-in can't be told from somebody
	// else's; look says so for each request.
	seen.team, _ = s.deps.Setup.TeamOrigin(ctx)

	s.checkAddresses(ctx, &seen, addresses, closures)
	for i := range seen.report.Findings {
		conclude(&seen.report.Findings[i])
	}
	sort.SliceStable(seen.report.Findings, func(i, j int) bool {
		a, b := seen.report.Findings[i], seen.report.Findings[j]
		if a.Address.Published != b.Address.Published {
			return a.Address.Published
		}
		if a.State != b.State {
			return worse(a.State, b.State)
		}
		return a.Address.Host < b.Address.Host
	})
	return seen, nil
}

func (s *service) checkAddresses(ctx context.Context, seen *sight, addresses []Address, closures map[string]Closure) {
	slots := make(chan struct{}, visitsAtOnce)
	var wait sync.WaitGroup
	for i, address := range addresses {
		f := &seen.report.Findings[i]
		if closure, closed := closures[address.Host]; closed {
			// A closed address counts as published only if the tunnel serves
			// it all the same.
			address.Published = address.OnTunnel
			f.Closed = &closure
		}
		if declared, ok := seen.declarations[address.Host]; ok {
			f.Declared = &declared
		}
		f.Address = address
		f.Setup = seen.judge(address.Host)
		if address.Published {
			wait.Go(func() {
				slots <- struct{}{}
				defer func() { <-slots }()
				s.visit(ctx, f, seen.team)
			})
		}
	}
	wait.Wait()

}

func (s sight) judge(host string) SetupSignal {
	if s.accountErr != nil {
		return SetupSignal{State: NotKnown, Whole: NotKnown, Detail: fmt.Sprintf("The Access setup can't be read: %v.", s.accountErr)}
	}
	return Judge(host, s.account)
}

func (s *service) visit(ctx context.Context, f *Finding, team string) {
	v := s.deps.Stranger.arrive(ctx, f.Address.Host)
	defer v.leave()
	paths := s.paths(f.Address, f.Setup)
	f.Outside = &OutsideSignal{Proof: v.proof, Checks: make([]Check, len(paths))}
	var wait sync.WaitGroup
	ask := func(into *Check, path string) {
		wait.Go(func() { *into = look(ctx, v, s.deps.Local, f.Address.Target, path, team) })
	}
	for n, path := range paths {
		ask(&f.Outside.Checks[n], path)
	}
	if f.Address.PublicOpen {
		f.Public = &Check{}
		ask(f.Public, PublicPath+"/")
	}
	wait.Wait()
}

// paths are what a stranger asks for: the front page, the health path, one
// that no app and no rule expects, and every path the setup raises doubt about.
func (s *service) paths(a Address, setup SetupSignal) []string {
	paths := []string{"/"}
	add := func(path string) {
		if !slices.Contains(paths, path) {
			paths = append(paths, path)
		}
	}
	if a.HealthPath != "" && !isPublicPath(a.HealthPath) {
		add(samplePath(a.HealthPath))
	}
	add(s.deps.MadeUpPath())
	for _, p := range setup.OpenPaths {
		add(samplePath(p.Path))
	}
	for _, p := range setup.Doubtful {
		add(samplePath(p))
	}
	return paths
}

// conclude brings the two signals together. Asking takes both, and so does
// being proven open to everyone.
func conclude(f *Finding) {
	if f.Outside == nil {
		f.State, f.Detail = f.Setup.State, f.Setup.Detail
		return
	}
	open, unknown := f.outsideEvidence()
	setup := f.Setup.Detail
	seen, unchecked := strings.Join(open, "; "), strings.Join(unknown, "; ")
	switch f.Outside.State {
	case Open:
		switch {
		case f.Proven:
			f.State, f.Detail = Open, fmt.Sprintf("%s From outside, %s.", setup, seen)
		case f.Setup.State == OpenToSome:
			f.State, f.Detail = OpenToSome, fmt.Sprintf("Open from this network, not to everyone. %s From here, %s.", setup, seen)
		case f.Setup.State == NotKnown:
			f.State, f.Detail = OpenToSome, fmt.Sprintf("Open from this network; whether to everyone isn't known. From here, %s. %s", seen, setup)
		default:
			f.State, f.Detail = OpenToSome, fmt.Sprintf("Open from this network, and the setup doesn't explain why. From here, %s. %s", seen, setup)
		}
	case NotKnown:
		f.State, f.Detail = f.Setup.State, fmt.Sprintf("%s From outside, %s.", setup, unchecked)
		if f.State == Asks {
			f.State = NotKnown
		}
	default:
		f.State, f.Detail = f.Setup.State, setup
		if f.State == Open || f.State == OpenToSome {
			f.Detail += " From here a stranger is led to our sign-in."
		}
	}
}

func (f *Finding) outsideEvidence() (open, unknown []string) {
	f.Outside.State = Asks
	for _, c := range f.Outside.Checks {
		switch c.State {
		case Open:
			open = append(open, c.Path+": "+c.Detail)
			f.Proven = f.Proven || f.Setup.opensToEveryone(c.Path)
		case NotKnown:
			unknown = append(unknown, c.Path+": "+c.Detail)
		}
		if worse(c.State, f.Outside.State) {
			f.Outside.State = c.State
		}
	}
	return open, unknown
}

// opensToEveryone says whether the setup explains that a stranger got in at
// this path.
func (s SetupSignal) opensToEveryone(path string) bool {
	if s.Whole == Open && s.Unasked {
		return true
	}
	for _, p := range s.OpenPaths {
		if p.Unasked && covers(p.Path, path) {
			return true
		}
	}
	return false
}

// History is what is on record.
type History struct {
	Last         *Report
	Saved        []Saved
	Closures     []Closure
	Events       []Event
	Declarations []Declaration
}

func (s *service) History(ctx context.Context, limit int) (History, error) {
	if limit <= 0 {
		limit = 50
	}
	h := History{Last: s.lastReport()}
	closures, err1 := s.deps.Store.Closures(ctx)
	declarations, err2 := s.deps.Store.Declarations(ctx)
	var err3, err4 error
	h.Saved, err3 = s.deps.Store.SavedApplications(ctx)
	limit = min(limit, keptEvents)
	h.Events, err4 = s.deps.Store.Events(ctx, limit)
	if s.deps.GrantEvents != nil {
		grants, err := s.deps.GrantEvents(ctx, limit)
		err4 = errors.Join(err4, err)
		h.Events = append(h.Events, grants...)
		// Stable order preserves each ledger's sequence at equal timestamps.
		slices.SortStableFunc(h.Events, func(a, b Event) int { return b.At.Compare(a.At) })
		h.Events = h.Events[:min(limit, len(h.Events))]
	}
	h.Closures, h.Declarations = sorted(closures), sorted(declarations)
	return h, errors.Join(err1, err2, err3, err4)
}

func sorted[T any](by map[string]T) []T {
	hosts := make([]string, 0, len(by))
	for host := range by {
		hosts = append(hosts, host)
	}
	sort.Strings(hosts)
	out := make([]T, 0, len(by))
	for _, host := range hosts {
		out = append(out, by[host])
	}
	return out
}

func randomPath() string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return "/" + hex.EncodeToString(b[:])
}
