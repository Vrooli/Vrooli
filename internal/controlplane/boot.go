package controlplane

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/vrooli/vrooli/internal/hostsession"
	"github.com/vrooli/vrooli/internal/operatorstate"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
)

const (
	enginesAtOnce = 3
	appsAtOnce    = 5
	// startLimit bounds one start, so that one that hangs costs its own place.
	startLimit = 10 * time.Minute
	// justBooted is how long after the computer came up a start of everything is
	// surely about that, and not about a supervisor that was replaced.
	justBooted = 30 * time.Minute
	// bootClockSlack forgives a clock that was set after the computer came up.
	bootClockSlack = 2 * time.Minute
)

// Boot brings back what is always on after the computer came up: first the
// engines those apps need, then the apps, a few at a time. Everything else
// stays off until somebody asks for it. It runs once for each time the computer
// comes up, inside the runtime supervisor, and returns when it is done.
type Boot struct {
	Door *Door
	Logf func(format string, args ...any)
	// BootedAt and BootID say which start of the computer this is.
	BootedAt func() (time.Time, error)
	BootID   func() string
}

// NewBoot is the boot start of this computer.
func NewBoot(door *Door, logf func(string, ...any)) *Boot {
	return &Boot{Door: door, Logf: logf, BootedAt: hostsession.BootedAt, BootID: hostsession.CurrentBootID}
}

// Run does it, or finds that it was done.
func (b *Boot) Run(ctx context.Context) error {
	bootedAt, err := b.BootedAt()
	if err != nil {
		return err
	}
	store, err := b.Door.writer(ctx)
	if err != nil {
		return err
	}
	defer store.Close()
	last, err := store.LatestBootStart(ctx)
	if err != nil {
		return err
	}
	id := b.BootID()
	if id == "" { // only Linux names each start of the computer
		id = "up-since-" + bootedAt.UTC().Format(time.RFC3339)
		if last.StartedAt.After(bootedAt.Add(-bootClockSlack)) {
			id = last.HostBootID
		}
	}
	if last.HostBootID == id && !last.UnderWay(b.Door.now()) {
		return nil
	}
	house, err := b.Door.lookWith(ctx, store)
	if err != nil {
		return err
	}
	if _, err := store.BeginBootStart(ctx, id); err != nil {
		return err
	}
	if b.Door.now().Sub(bootedAt) > justBooted && last.HostBootID != id && house.anythingRunningSince(bootedAt) {
		// This supervisor is new, the computer is not. Autoheal looks after
		// what stopped; starting everything would be a surprise.
		return store.FinishBootStart(ctx, id)
	}

	engines, apps := house.inOrder(house.alwaysOn(), nil)
	b.Logf("the computer came up: starting %d engines, then %d apps", countAll(engines), len(apps))
	startAll(ctx, engines, apps, func(ctx context.Context, args ...string) error {
		_, err := b.Door.vrooli(ctx, args...)
		return err
	}, b.Logf)
	if ctx.Err() != nil {
		return nil // the supervisor stops; its successor carries on
	}
	return store.FinishBootStart(ctx, id)
}

func countAll(waves [][]string) (total int) {
	for _, wave := range waves {
		total += len(wave)
	}
	return total
}

func (h *house) anythingRunningSince(bootedAt time.Time) bool {
	for _, instance := range h.instances {
		if instance.Status == scenarioruntime.StatusRunning && instance.StartedAt.After(bootedAt) {
			return true
		}
	}
	return false
}

func (h *house) alwaysOn() (apps []string) {
	for id, app := range h.apps {
		if h.mode(app) == operatorstate.ModeAlwaysOn {
			apps = append(apps, id)
		}
	}
	return apps
}

// inOrder puts apps in the order in which they start: the ones a person needs to
// reach and repair the rest in front. The engines they need, and any others
// given, come in waves, each after the ones it needs itself.
func (h *house) inOrder(apps, engines []string) ([][]string, []string) {
	depth := map[string]int{}
	var place func(engine string, path []string) int
	place = func(engine string, path []string) int {
		if at, placed := depth[engine]; placed {
			return at
		}
		at := 0
		for _, needed := range h.engines[engine].Dependencies {
			if _, known := h.engines[needed]; known && !slices.Contains(path, needed) {
				at = max(at, place(needed, append(path, engine))+1)
			}
		}
		depth[engine] = at
		return at
	}
	for _, engine := range engines {
		place(engine, nil)
	}
	for _, id := range apps {
		for engine := range h.enginesOf(h.apps[id]) {
			place(engine, nil)
		}
	}
	var waves [][]string
	for engine, at := range depth {
		seen, looked := h.seen[engine]
		if h.turnedOff(engine) || (looked && !seen.Installed) {
			continue
		}
		for len(waves) <= at {
			waves = append(waves, nil)
		}
		waves[at] = append(waves[at], engine)
	}
	for _, wave := range waves {
		slices.SortFunc(wave, func(a, b string) int {
			return cmp.Or(first(h.engines[a].RestoreFirst, h.engines[b].RestoreFirst), cmp.Compare(a, b))
		})
	}
	slices.SortFunc(apps, func(a, b string) int {
		x, y := h.apps[a], h.apps[b]
		return cmp.Or(first(x.Locked(), y.Locked()), first(x.Manifest.Service.RestoreFirst, y.Manifest.Service.RestoreFirst), cmp.Compare(a, b))
	})
	return waves, apps
}

// first orders true before false.
func first(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return -1
	default:
		return 1
	}
}

// startAll starts the engines, wave by wave, and then the apps, a few at a time
// and by vrooli's own command. One that fails is said and does not hold up the
// rest.
func startAll(ctx context.Context, engines [][]string, apps []string, vrooli func(context.Context, ...string) error, logf func(string, ...any)) {
	for _, wave := range engines {
		start(ctx, enginesAtOnce, "resource", wave, vrooli, logf)
	}
	start(ctx, appsAtOnce, "scenario", apps, vrooli, logf)
}

func start(ctx context.Context, atOnce int, kind string, names []string, vrooli func(context.Context, ...string) error, logf func(string, ...any)) {
	places := make(chan struct{}, atOnce)
	var running sync.WaitGroup
	defer running.Wait()
	for _, name := range names {
		select {
		case <-ctx.Done():
			return
		case places <- struct{}{}:
		}
		running.Go(func() {
			defer func() { <-places }()
			limited, cancel := context.WithTimeout(ctx, startLimit)
			defer cancel()
			if err := vrooli(limited, kind, "start", name); err != nil && !errors.Is(ctx.Err(), context.Canceled) {
				logf("%s did not start: %v", name, err)
			}
		})
	}
}
