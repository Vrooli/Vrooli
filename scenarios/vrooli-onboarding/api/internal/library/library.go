// Package library is the one list of every app and engine on a computer. It
// joins what the files say, what runs, and what the site offers, by the app's id
// and never by its name. It decides and explains; the control plane does the work.
package library

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/vrooli/internal/appinstall"
	"github.com/vrooli/vrooli/internal/controlplane"
	"github.com/vrooli/vrooli/internal/operatorstate"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/house"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const (
	// freshFor is how long one look at the computer answers every question.
	freshFor = time.Second
	// lookTimeout bounds one look, whoever is waiting for it.
	lookTimeout = 10 * time.Second
	recentCount = 12
	// askEvery is how often the site is asked at most, and only while somebody
	// looks at what it offers.
	askEvery   = 15 * time.Minute
	askTimeout = time.Minute
)

// Config is everything the library reads from.
type Config struct {
	Files *Files
	// Desktop is the per-user supervisor for verified, on-demand packages.
	Desktop appinstall.Runtime
	// Describe reads a selected release's signed requirements, never its archive.
	Describe func(context.Context, string, string, uint64) ([]byte, error)
	// A standalone catalog has local settings in place of a source registry.
	Control  ControlPlane
	Settings func(context.Context) (operatorstate.Document, error)
	House    House
	Meter    Meter
	Offers   Offers
	// Sources verifies local packages and HTTPS links and records provenance.
	// It is nil when this computer has no source-capable package operator.
	Sources PackageSources
	// AskSite fetches a new list from the site. It may be nil.
	AskSite func(context.Context) error
	// Questions are the open questions of this computer, and Elsewhere those of the
	// joined ones. Both may be nil.
	Questions func() ([]Question, error)
	Elsewhere func() []Asking
	// Here reports whether a command can be run on this computer. Nil looks for it.
	Here         func(command string) bool
	Computer     func() Computer
	Now          func() time.Time
	Installation InstallationRoots
}

// InstallationRoots are the resolved locations onboarding itself uses.
type InstallationRoots struct {
	StateRoot string
	Source    string
}

// Computer is what a computer calls itself. ID is the one Vrooli Bridge gave it
// when it joined, and empty while it never did.
type Computer struct{ Name, System, ID string }

// Library answers from one shared look at the computer.
type Library struct {
	Config

	mu   sync.Mutex
	last *look
	next *looking
	// asked is when the site was last asked for its list.
	asked        time.Time
	checking     chan struct{}
	retried      time.Time
	checkFailed  bool
	descriptions map[descriptionKey]*description
	// troubled remembers since when a trouble is there, if we saw it begin.
	troubled map[string]time.Time
}

type looking struct {
	done chan struct{}
	look *look
	err  error
}

// look is the whole library at one moment. Nothing changes in it once it is made.
type look struct {
	at        time.Time
	revision  string
	files     shelfOfFiles
	site      appinstall.SiteStatus
	offers    map[string]appinstall.App
	withdrawn []string
	// kept are the copies of what was made with an app, also with one that is gone.
	kept               map[string][]appinstall.DataCopy
	retained           map[string]uint64
	verificationIssues map[string]appinstall.Verification
	control            map[string]controlplane.App
	house              house.View

	// apps holds every app, sorted by name. byID holds the same ones.
	apps      []*libraryv1.App
	byID      map[string]*libraryv1.App
	parts     []*libraryv1.Part
	toolbox   []*libraryv1.Tool
	attention []*libraryv1.Attention
	memory    *libraryv1.Memory
	// neededBy maps an app to the apps in use that ask for it.
	neededBy map[string][]*libraryv1.Link
}

// New returns a library. It reads nothing until it is asked.
func New(config Config) *Library {
	if config.Now == nil {
		config.Now = time.Now
	}
	if config.Here == nil {
		config.Here = func(command string) bool { _, err := exec.LookPath(command); return err == nil }
	}
	return &Library{Config: config}
}

// look returns the last look when it is fresh, and else takes a new one. Many
// callers share one look; a caller that gives up does not end it for the others.
func (l *Library) look(ctx context.Context) (*look, error) {
	l.mu.Lock()
	if l.last != nil && l.Now().Sub(l.last.at) < freshFor {
		defer l.mu.Unlock()
		return l.last, nil
	}
	if l.next == nil {
		l.next = &looking{done: make(chan struct{})}
		go l.take(context.WithoutCancel(ctx), l.next)
	}
	next := l.next
	l.mu.Unlock()
	select {
	case <-next.done:
		return next.look, next.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (l *Library) take(ctx context.Context, next *looking) {
	ctx, cancel := context.WithTimeout(ctx, lookTimeout)
	defer cancel()
	taken, err := l.compose(ctx)
	l.mu.Lock()
	defer l.mu.Unlock()
	next.look, next.err = taken, err
	close(next.done)
	if l.next != next {
		return // Something changed while this look was taken.
	}
	l.next = nil
	if err == nil {
		l.last = taken
	}
}

// Forget makes the next answer look again, after something was changed.
func (l *Library) Forget() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.forget()
}

func (l *Library) forget() {
	l.next = nil
	if l.last != nil {
		stale := *l.last
		stale.at = time.Time{}
		l.last = &stale
	}
}

// askSite starts one bounded check. An explicit retry joins an in-flight
// request and waits for its result instead of just rereading the same file.
func (l *Library) askSite(ctx context.Context, retry bool) error {
	l.mu.Lock()
	if l.AskSite == nil {
		l.mu.Unlock()
		return nil
	}
	now := l.Now()
	due := now.Sub(l.asked) >= askEvery
	if retry {
		due = now.Sub(l.retried) >= time.Second
	}
	if l.checking == nil && due {
		l.asked = now
		l.checking = make(chan struct{})
		go l.refresh(l.checking)
	}
	wait := l.checking
	if retry && wait != nil {
		l.retried = now
	}
	l.mu.Unlock()
	if !retry || wait == nil {
		return nil
	}
	select {
	case <-wait:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (l *Library) refresh(done chan struct{}) {
	ctx, cancel := context.WithTimeout(context.Background(), askTimeout)
	defer cancel()
	err := l.AskSite(ctx)
	l.mu.Lock()
	defer l.mu.Unlock()
	l.checkFailed = err != nil
	l.checking = nil
	l.forget()
	close(done)
}

func (l *Library) stampSite(status *libraryv1.SiteStatus) {
	l.mu.Lock()
	defer l.mu.Unlock()
	status.Refreshing = l.checking != nil
	status.Desktop = l.Files.Bundled
	status.CanRefresh = l.AskSite != nil
}

func (l *Library) compose(ctx context.Context) (*look, error) {
	now := &look{byID: map[string]*libraryv1.App{}, control: map[string]controlplane.App{}, offers: map[string]appinstall.App{}, neededBy: map[string][]*libraryv1.Link{}}
	var wait sync.WaitGroup
	var running []controlplane.App
	var engines []controlplane.Engine
	var offered appinstall.Library
	var settings operatorstate.Document
	reads := []func() error{
		func() (err error) { now.files, err = l.Files.read(); return },
		func() error { offered = l.offered(ctx); return nil },
	}
	if l.Control != nil {
		reads = append(reads,
			func() (err error) { running, err = l.Control.Apps(ctx); return },
			func() (err error) { engines, err = l.Control.Engines(ctx); return },
		)
	} else if l.Settings != nil {
		reads = append(reads, func() (err error) { settings, err = l.Settings(ctx); return })
	} else {
		return nil, ErrNoControl
	}
	errs := make([]error, len(reads))
	for index, read := range reads {
		wait.Go(func() { errs[index] = read() })
	}
	wait.Wait()
	for _, err := range errs {
		if err != nil {
			return nil, err
		}
	}
	if l.Control == nil {
		// A manifest and saved mode establish intent, never live health.
		for id, record := range now.files.apps {
			now.control[id] = controlplane.App{
				ID: id, Locked: record.locked, Mode: settings.EffectiveMode(id, record.locked),
				State: controlplane.StateUnknown,
			}
		}
		for id := range now.files.engines {
			engines = append(engines, controlplane.Engine{ID: id, State: controlplane.StateUnknown})
		}
	} else {
		for _, app := range running {
			now.control[app.ID] = app
		}
	}
	now.site, now.kept = offered.Site, offered.KeptData
	now.withdrawn = offered.Withdrawn
	now.retained = offered.RetainedBytes
	now.verificationIssues = offered.Verification
	for _, app := range offered.Apps {
		now.offers[app.ID] = app
	}
	now.files.alsoUnreadable(offered.Unreadable, offered.Verification)
	var err error
	if now.house, err = l.House.Get(ctx); err != nil {
		return nil, err
	}
	now.merge(l.Files.Bundled)
	if l.Files.Bundled {
		for _, app := range now.apps {
			app.Eligibility = l.desktopEligibility(ctx, now, app, now.offers[app.Id])
		}
	}
	if err := l.settle(ctx, now); err != nil {
		return nil, err
	}
	now.link()
	now.introduceHelpers()
	now.addParts(engines)
	now.addToolbox(l.Here)
	now.blame()
	now.attention = now.whatNeedsAPerson(engines)
	l.askPerson(now)
	l.stampTrouble(now)
	now.revision = now.fingerprint()
	if l.Meter != nil {
		if reading, ok := l.Meter.Latest(); ok {
			now.measure(reading)
		}
	}
	now.at = l.Now()
	return now, nil
}

// offered reads what the site offers. Without it the apps on this computer are
// still all here, so a failure is news about the site and nothing more.
func (l *Library) offered(ctx context.Context) appinstall.Library {
	offered, err := l.Offers.Library(ctx)
	if err != nil {
		slog.Default().Warn("the kept list of the site was not read", "error", err)
		return appinstall.Library{Site: appinstall.SiteStatus{RefusedReason: "The list we kept from vrooli.com cannot be read."}}
	}
	// A failed refresh can leave yesterday's reachable status on disk.
	// Eligibility, revisions and the visible notice must use the same facts.
	l.mu.Lock()
	failed := l.checkFailed
	l.mu.Unlock()
	if failed {
		offered.Site.Reachable = false
		if offered.Site.RefusedReason == "" {
			offered.Site.RefusedReason = "The app list could not be refreshed on this computer. Try again or check storage."
		}
	}
	return offered
}

// settle gives every app of yours a room, and tells each app where its room is.
func (l *Library) settle(ctx context.Context, now *look) error {
	yours := make([]string, 0, len(now.apps))
	for _, app := range now.apps {
		if app.Shelf == libraryv1.Shelf_SHELF_YOURS {
			yours = append(yours, app.Id)
		}
	}
	settled, err := l.House.Settle(ctx, yours)
	if err != nil {
		return err
	}
	now.house = settled
	for _, room := range settled.Rooms {
		if app := now.byID[room.ID]; app != nil {
			app.Room.Column, app.Room.Floor = proto.Int32(int32(room.Column)), proto.Int32(int32(room.Floor))
		}
	}
	return nil
}

// stampTrouble says since when something is wrong, but only when it was seen to
// begin. What was already wrong at the first look has no known start.
func (l *Library) stampTrouble(now *look) {
	l.mu.Lock()
	defer l.mu.Unlock()
	before, first := l.troubled, l.troubled == nil
	l.troubled = map[string]time.Time{}
	for _, item := range now.attention {
		since, known := before[item.Id]
		if !known && !first {
			since = l.Now()
		}
		l.troubled[item.Id] = since
		if !since.IsZero() {
			item.Since = timestamppb.New(since)
		}
	}
}

// fingerprint names this state of the library. Memory, and the moment something
// was last seen, change all the time and are left out: they are news to nobody.
func (now *look) fingerprint() string {
	hash := sha256.New()
	write := func(message proto.Message) {
		data, _ := proto.MarshalOptions{Deterministic: true}.Marshal(message)
		_, _ = fmt.Fprintf(hash, "%d:", len(data))
		_, _ = hash.Write(data)
	}
	for _, app := range now.apps {
		quiet := proto.CloneOf(app)
		quiet.LastOpenedAt = nil
		write(quiet)
	}
	for _, part := range now.parts {
		quiet := proto.CloneOf(part)
		quiet.ObservedAt = nil
		write(quiet)
	}
	for _, tool := range now.toolbox {
		write(tool)
	}
	for _, item := range now.attention {
		write(item)
	}
	for _, app := range now.recent() {
		_, _ = fmt.Fprintln(hash, app.Id)
	}
	for _, lost := range now.files.unreadable {
		_, _ = fmt.Fprintln(hash, lost.id, lost.reason)
	}
	for _, id := range sortedKeys(now.kept) {
		for _, copied := range now.kept[id] {
			_, _ = fmt.Fprintln(hash, id, copied.ID)
		}
	}
	for _, id := range sortedKeys(now.retained) {
		_, _ = fmt.Fprintln(hash, "retained", id, now.retained[id])
	}
	_, _ = fmt.Fprintln(hash, now.site.Reachable, now.site.ListedAt.Unix(), now.site.RefusedReason, now.site.Sequence, now.site.Fresh, now.house.Size)
	return hex.EncodeToString(hash.Sum(nil))[:16]
}

// recent lists what a person opened last, most recent first.
func (now *look) recent() []*libraryv1.App {
	opened := make([]*libraryv1.App, 0, len(now.apps))
	for _, app := range now.apps {
		if app.LastOpenedAt != nil && isSetUp(app) {
			opened = append(opened, app)
		}
	}
	slices.SortStableFunc(opened, func(a, b *libraryv1.App) int { return b.LastOpenedAt.AsTime().Compare(a.LastOpenedAt.AsTime()) })
	return opened[:min(recentCount, len(opened))]
}

func byName(a, b *libraryv1.App) int { return named(a.Name, a.Id, b.Name, b.Id) }

// named sorts by name, and by id where names are the same.
func named(name, id, otherName, otherID string) int {
	return cmp.Or(strings.Compare(strings.ToLower(name), strings.ToLower(otherName)), strings.Compare(id, otherID))
}
