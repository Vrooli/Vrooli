package controlplane

import (
	"context"
	"net"
	"net/netip"
	"os"
	"slices"
	"time"

	"github.com/vrooli/vrooli/internal/network"
	"github.com/vrooli/vrooli/internal/operatorstate"
	"github.com/vrooli/vrooli/internal/process"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
)

const (
	watchEvery = time.Minute
	// blindAfter is the longest time between two looks in which nothing can
	// have been missed. After a longer one, everything gets a new quiet spell.
	blindAfter = 3 * watchEvery
	// busyShare of one processor core is work. An app that only waits uses less.
	busyShare = 0.02
	// hardAtWork of one core means an app is in the middle of something. Then it
	// does not fall asleep, also when the person who asked for it has left.
	hardAtWork = 0.25
	// engineStopLimit is shorter than the claim, so that a stop never outlives it.
	engineStopLimit = scenarioruntime.EngineStopLimit - 30*time.Second
)

// Watch looks once a minute at who uses what. It keeps awake what is used, puts
// an engine to sleep that nobody has used for its whole grace, and adds up how
// each app is used. An app that runs when it is needed is stopped by the
// demand supervision once its quiet spell is over; Watch only lengthens that.
//
// Whenever it cannot tell, it counts as use: nothing is stopped on a guess.
type Watch struct {
	Door *Door
	Logf func(format string, args ...any)
	// See takes one picture of connections and processes.
	See func(ctx context.Context) (Sight, error)

	lastAt  time.Time
	lastCPU map[int]time.Duration
}

// Sight is who is connected and what works, at one moment.
type Sight struct {
	Connections []network.Connection
	// Listeners are the processes behind each port.
	Listeners map[int][]int
	Processes map[int]process.Activity
	// Here are the addresses of this computer, besides the loopback ones.
	Here []netip.Addr
	// Self is the supervisor, whose connections are health checks.
	Self int
}

// NewWatch is the watch of this computer.
func NewWatch(door *Door, logf func(string, ...any)) *Watch {
	return &Watch{Door: door, Logf: logf, See: seeThisComputer}
}

func seeThisComputer(ctx context.Context) (Sight, error) {
	sight := Sight{Self: os.Getpid(), Listeners: map[int][]int{}}
	var err error
	if sight.Connections, err = network.Connections(ctx); err != nil {
		return sight, err
	}
	if sight.Processes, err = process.Activities(ctx); err != nil {
		return sight, err
	}
	for port, listeners := range network.CaptureTCPListenerSnapshot().Ports {
		for _, listener := range listeners {
			sight.Listeners[port] = append(sight.Listeners[port], listener.PID)
		}
	}
	addresses, err := net.InterfaceAddrs()
	if err != nil {
		return sight, err
	}
	for _, address := range addresses {
		if prefix, err := netip.ParsePrefix(address.String()); err == nil {
			sight.Here = append(sight.Here, prefix.Addr().Unmap())
		}
	}
	return sight, nil
}

// Run watches until ctx ends. A look that fails is said and tried again.
func (w *Watch) Run(ctx context.Context) error {
	store, err := w.Door.writer(ctx)
	if err != nil {
		return err
	}
	defer store.Close()
	every := time.NewTicker(watchEvery)
	defer every.Stop()
	for {
		if err := w.look(ctx, store); err != nil && ctx.Err() == nil {
			w.Logf("could not see who uses what: %v", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-every.C:
		}
	}
}

func (w *Watch) look(ctx context.Context, store *scenarioruntime.SQLiteStore) error {
	now := w.Door.now().Round(0) // the wall clock also counts while the computer sleeps
	sight, seeErr := w.See(ctx)
	h, err := w.Door.lookWith(ctx, store)
	if err != nil {
		return err
	}
	elapsed := now.Sub(w.lastAt)
	blind := seeErr != nil || w.lastAt.IsZero() || elapsed <= 0 || elapsed > blindAfter

	seen, err := h.whoUsesWhat(ctx, store, sight)
	if err != nil {
		return err
	}
	work := w.workSince(sight, seen.roots, elapsed)
	if err := h.keepAppsAwake(ctx, store, now, func(app string) bool {
		return blind || seen.connected[app] || work[app] >= hardAtWork
	}); err != nil {
		return err
	}
	if !w.lastAt.IsZero() && elapsed > 0 && elapsed <= blindAfter {
		if err := store.AddAppUse(ctx, now, h.samples(seen, work, elapsed, seeErr != nil)); err != nil {
			return err
		}
	}
	w.lastAt = now
	if err := w.restEngines(ctx, store, h, seen, now, blind); err != nil {
		return err
	}
	return seeErr
}

// uses is what one look says about apps and engines. Their names cannot clash:
// an engine is kept with a mark in front.
type uses struct {
	// roots says whose process each one is.
	roots map[int]string
	// connected: somebody who is not a health checker is connected to it.
	connected map[string]bool
	// held: another app, a program or a job needs this app.
	held map[string]bool
}

const (
	engineMark = "engine:"
	checker    = "health check"
)

func (h *house) whoUsesWhat(ctx context.Context, store *scenarioruntime.SQLiteStore, sight Sight) (uses, error) {
	seen := uses{roots: map[int]string{}, connected: map[string]bool{}, held: map[string]bool{}}
	byInstance := make(map[string]string, len(h.instances))
	ids := make([]string, 0, len(h.instances))
	for app, instance := range h.instances {
		byInstance[instance.InstanceID] = app
		ids = append(ids, instance.InstanceID)
	}

	ports := map[uint16]string{}
	for name, engine := range h.engines {
		for _, port := range engine.Ports {
			if port.Host <= 0 {
				continue
			}
			ports[uint16(port.Host)] = engineMark + name // #nosec G115 -- the manifest allows only ports
			for _, pid := range sight.Listeners[port.Host] {
				seen.roots[pid] = engineMark + name
			}
		}
	}
	claims, err := store.ListPortClaims(ctx, scenarioruntime.PortClaimFilter{Statuses: []string{scenarioruntime.ClaimStatusBound}})
	if err != nil {
		return uses{}, err
	}
	for _, claim := range claims {
		if app, ok := byInstance[claim.InstanceID]; ok {
			ports[uint16(claim.Port)] = app // #nosec G115 -- a bound port
		}
	}
	refs, err := store.ListProcessRefsForInstances(ctx, ids)
	if err != nil {
		return uses{}, err
	}
	for instance, processes := range refs {
		for _, ref := range processes {
			if ref.PID != nil && ref.EndedAt == nil {
				seen.roots[*ref.PID] = byInstance[instance]
			}
		}
	}
	seen.roots[sight.Self] = checker

	for _, visit := range sight.visits(ports) {
		who := process.Owner(sight.Processes, seen.roots, visit.by)
		if who == visit.to || who == checker || (who != "" && h.apps[who].Manifest.Service.ChecksOthers) {
			continue
		}
		seen.connected[visit.to] = true
	}

	leases, err := store.ListDemandLeases(ctx, scenarioruntime.DemandLeaseFilter{Variant: scenarioruntime.DefaultVariant, Statuses: []string{scenarioruntime.DemandLeaseActive}})
	if err != nil {
		return uses{}, err
	}
	for _, lease := range leases {
		switch lease.Kind {
		case scenarioruntime.DemandLeaseDependency, scenarioruntime.DemandLeaseProgram, scenarioruntime.DemandLeaseJob:
			seen.held[lease.Scenario] = true
		}
	}
	return seen, nil
}

// visit is one connection to something. by is the process at the other end, or
// zero when that is another computer or somebody we may not look at.
type visit struct {
	to string
	by int
}

func (s Sight) visits(ports map[uint16]string) []visit {
	type ends struct{ local, remote netip.AddrPort }
	holder := make(map[ends]int, len(s.Connections))
	for _, connection := range s.Connections {
		holder[ends{connection.Local, connection.Remote}] = connection.PID
	}
	var visits []visit
	for _, connection := range s.Connections {
		if to, ok := ports[connection.Local.Port()]; ok {
			visits = append(visits, visit{to, holder[ends{connection.Remote, connection.Local}]})
		}
		// The near end is all there is to see when the far one is in a container.
		if to, ok := ports[connection.Remote.Port()]; ok && s.isHere(connection.Remote.Addr()) {
			visits = append(visits, visit{to, connection.PID})
		}
	}
	return visits
}

func (s Sight) isHere(address netip.Addr) bool {
	return address.IsLoopback() || slices.Contains(s.Here, address)
}

// workSince is the share of one core that each app used since the last look.
func (w *Watch) workSince(sight Sight, roots map[int]string, elapsed time.Duration) map[string]float64 {
	work, now := map[string]float64{}, make(map[int]time.Duration, len(sight.Processes))
	for pid, activity := range sight.Processes {
		now[pid] = activity.CPU
		if w.lastCPU == nil || elapsed <= 0 {
			continue
		}
		// A process that was not there before did all its work since then. One
		// with less than before is another process with the same number.
		done := activity.CPU
		if before := w.lastCPU[pid]; before <= done {
			done -= before
		}
		if owner := process.Owner(sight.Processes, roots, pid); done > 0 && owner != "" {
			work[owner] += done.Seconds() / elapsed.Seconds()
		}
	}
	if len(now) > 0 {
		w.lastCPU = now
	}
	return work
}

func (h *house) keepAppsAwake(ctx context.Context, store *scenarioruntime.SQLiteStore, now time.Time, used func(string) bool) error {
	var awake []scenarioruntime.Instance
	for app, instance := range h.instances {
		if instance.SupervisionPolicy == scenarioruntime.SupervisionPolicyDemand && used(app) {
			awake = append(awake, instance)
		}
	}
	return store.ExtendDemandIdle(ctx, awake, now.Add(scenarioruntime.DemandIdleGrace))
}

func (h *house) samples(seen uses, work map[string]float64, elapsed time.Duration, unseen bool) []scenarioruntime.AppUseSample {
	known := map[string]bool{}
	for _, owner := range seen.roots {
		known[owner] = true
	}
	samples := make([]scenarioruntime.AppUseSample, 0, len(h.instances))
	for app, instance := range h.instances {
		if instance.Status != scenarioruntime.StatusRunning {
			continue
		}
		samples = append(samples, scenarioruntime.AppUseSample{
			Scenario: app, Seconds: int64(elapsed.Round(time.Second) / time.Second),
			Open: seen.connected[app], Held: seen.held[app], Busy: work[app] >= busyShare,
			Unseen: unseen || !known[app],
		})
	}
	return samples
}

// heldEngines are the ones that must not sleep: what an app that runs or is
// kept up asks for, what another running engine needs, and what somebody is
// connected to.
func (h *house) heldEngines(seen uses) map[string]bool {
	held := map[string]bool{}
	for id, app := range h.apps {
		if _, active := h.instances[id]; active || h.mode(app) == operatorstate.ModeAlwaysOn {
			for engine := range h.enginesOf(app) {
				held[engine] = true
			}
		}
	}
	for name, engine := range h.engines {
		if h.seen[name].Running {
			for _, needed := range engine.Dependencies {
				held[needed] = true
			}
		}
		if seen.connected[engineMark+name] {
			held[name] = true
		}
	}
	return held
}

func (w *Watch) restEngines(ctx context.Context, store *scenarioruntime.SQLiteStore, h *house, seen uses, now time.Time, blind bool) error {
	held := h.heldEngines(seen)
	var awake, quiet []string
	for name, engine := range h.engines {
		state := h.seen[name]
		switch {
		case blind || held[name] || state.IdleUntil == nil:
			awake = append(awake, name)
		case state.Running && engine.SleepsWhenUnused && !state.IdleUntil.After(now):
			quiet = append(quiet, name)
		}
	}
	if err := store.ExtendEngineIdle(ctx, awake, now.Add(scenarioruntime.EngineIdleGrace)); err != nil {
		return err
	}
	needs := h.needs()
	slices.Sort(quiet)
	for _, name := range quiet {
		users := make([]string, 0, len(needs[name]))
		for _, need := range needs[name] {
			users = append(users, need.App)
		}
		if err := w.putToSleep(ctx, store, name, users); err != nil {
			return err
		}
	}
	return nil
}

func (w *Watch) putToSleep(ctx context.Context, store *scenarioruntime.SQLiteStore, engine string, users []string) error {
	claimed, err := store.ClaimEngineSleep(ctx, engine, users)
	if err != nil || !claimed {
		return err
	}
	limited, cancel := context.WithTimeout(ctx, engineStopLimit)
	defer cancel()
	_, stopErr := w.Door.vrooli(limited, "resource", "stop", engine)
	after := context.WithoutCancel(ctx)
	if stopErr == nil {
		w.Logf("%s sleeps: nobody used it for %s", engine, scenarioruntime.EngineIdleGrace)
		return store.ReleaseEngineSleep(after, engine)
	}
	w.Logf("%s did not go to sleep and is tried again later: %v", engine, stopErr)
	if err := store.ExtendEngineIdle(after, []string{engine}, w.Door.now().Add(scenarioruntime.EngineIdleGrace)); err != nil {
		return err
	}
	return store.ReleaseEngineSleep(after, engine)
}
