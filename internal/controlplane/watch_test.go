package controlplane

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/network"
	"github.com/vrooli/vrooli/internal/process"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
)

const (
	supervisorPID = 1
	appPID        = 100
	checkerPID    = 200
	enginePID     = 300
	edgePID       = 301
	strangerPID   = 900
	appPort       = 18080
	enginePort    = 6380
)

// watched is a computer with a when-needed app on appPort, an always-on app
// that only checks others, and the engine "store" on enginePort.
type watched struct {
	*home
	watch *Watch
	sight Sight
	err   error
}

func newWatched(t *testing.T, needs ...string) *watched {
	h := newHome(t)
	h.app("notes", nil, needs...)
	h.app("nurse", fields{"checks_others": true})
	h.engine("store", "Records")
	h.settings(fields{"apps": fields{"notes": fields{"mode": "when_needed"}, "nurse": fields{"mode": "always_on"}}})
	h.seen(scenarioruntime.EngineState{Engine: "store", Installed: true, Running: true})
	w := &watched{home: h, sight: Sight{Self: supervisorPID, Listeners: map[int][]int{enginePort: {enginePID}}, Processes: map[int]process.Activity{}}}
	for _, pid := range []int{supervisorPID, appPID, checkerPID, enginePID, strangerPID} {
		w.sight.Processes[pid] = process.Activity{PID: pid}
	}
	w.sight.Processes[edgePID] = process.Activity{PID: edgePID, Parent: enginePID}
	w.watch = &Watch{Door: h.door, Logf: t.Logf, See: func(context.Context) (Sight, error) { return w.sight, w.err }}
	return w
}

func (w *watched) run(app, policy string, pid, port int) scenarioruntime.Instance {
	w.t.Helper()
	instance := w.start(app, policy)
	if _, err := w.store.AddProcessRef(w.t.Context(), scenarioruntime.ProcessRef{InstanceID: instance.InstanceID, PID: &pid, Step: "start-api", Status: "running"}); err != nil {
		w.t.Fatal(err)
	}
	if port > 0 {
		if _, err := w.store.AcquirePortClaim(w.t.Context(), scenarioruntime.PortClaim{InstanceID: instance.InstanceID, Scenario: app, PortName: "ui", EnvVar: "UI_PORT", Port: port, Status: scenarioruntime.ClaimStatusBound}); err != nil {
			w.t.Fatal(err)
		}
	}
	return instance
}

// connect adds both ends of a connection between two programs here.
func (w *watched) connect(client, server, port int) {
	near := netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), uint16(40000+len(w.sight.Connections)))
	far := netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), uint16(port))
	w.sight.Connections = append(w.sight.Connections,
		network.Connection{Local: near, Remote: far, PID: client}, network.Connection{Local: far, Remote: near, PID: server})
}

// minutes looks once a minute.
func (w *watched) minutes(n int) {
	w.t.Helper()
	for range n {
		w.clock.Advance(watchEvery)
		if err := w.watch.look(w.t.Context(), w.store); err != nil && !errors.Is(err, w.err) {
			w.t.Fatal(err)
		}
	}
}

func (w *watched) mayStop() bool {
	w.t.Helper()
	instances, err := w.store.ClaimDemandStopCandidates(w.t.Context(), w.clock.Now(), "quiet")
	if err != nil {
		w.t.Fatal(err)
	}
	return len(instances) > 0
}

func (w *watched) slept() bool { return slices.Contains(w.asked, "resource stop store") }

func TestAnAppFallsAsleepOnlyWhenNobodyIsConnected(t *testing.T) {
	for name, test := range map[string]struct {
		do     func(*watched)
		asleep bool
	}{
		"nobody":              {func(*watched) {}, true},
		"itself":              {func(w *watched) { w.connect(appPID, appPID, appPort) }, true},
		"the supervisor":      {func(w *watched) { w.connect(supervisorPID, appPID, appPort) }, true},
		"an app that checks":  {func(w *watched) { w.connect(checkerPID, appPID, appPort) }, true},
		"a program here":      {func(w *watched) { w.connect(strangerPID, appPID, appPort) }, false},
		"somebody unreadable": {func(w *watched) { w.connect(0, appPID, appPort) }, false},
		"another computer": {func(w *watched) {
			w.sight.Connections = []network.Connection{{Local: netip.MustParseAddrPort("192.168.1.5:18080"), Remote: netip.MustParseAddrPort("192.168.1.9:50000"), PID: appPID}}
		}, false},
		"nobody can tell": {func(w *watched) { w.err = errors.New("no permission") }, false},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWatched(t)
			w.run("notes", scenarioruntime.SupervisionPolicyDemand, appPID, appPort)
			w.run("nurse", scenarioruntime.SupervisionPolicyManaged, checkerPID, 0)
			test.do(w)
			w.minutes(5)
			if w.mayStop() {
				t.Fatal("it was let go before its quiet spell was over")
			}
			w.minutes(10)
			if got := w.mayStop(); got != test.asleep {
				t.Fatalf("may stop = %v, want %v", got, test.asleep)
			}
		})
	}
}

func TestAnAppInTheMiddleOfWorkStaysAwake(t *testing.T) {
	w := newWatched(t)
	w.run("notes", scenarioruntime.SupervisionPolicyDemand, appPID, appPort)
	for range 15 {
		activity := w.sight.Processes[appPID]
		activity.CPU += 30 * time.Second // half a core
		w.sight.Processes[appPID] = activity
		w.minutes(1)
	}
	if w.mayStop() {
		t.Fatal("it was stopped in the middle of its work")
	}
}

func TestAnEngineSleepsWhenItsGraceIsOverAndNobodyUsesIt(t *testing.T) {
	for name, test := range map[string]struct {
		needs  []string
		do     func(*watched)
		asleep bool
	}{
		"unused":                    {nil, func(*watched) {}, true},
		"its own parts talk":        {nil, func(w *watched) { w.connect(edgePID, enginePID, enginePort) }, true},
		"health checks":             {nil, func(w *watched) { w.connect(supervisorPID, enginePID, enginePort) }, true},
		"its app sleeps":            {[]string{"store"}, func(*watched) {}, true},
		"its app runs":              {[]string{"store"}, func(w *watched) { w.run("notes", scenarioruntime.SupervisionPolicyManaged, appPID, 0) }, false},
		"an app that would like it": {[]string{"store?"}, func(w *watched) { w.run("notes", scenarioruntime.SupervisionPolicyManaged, appPID, 0) }, false},
		"an app that never said so": {nil, func(w *watched) {
			w.run("notes", scenarioruntime.SupervisionPolicyManaged, appPID, 0)
			w.connect(appPID, enginePID, enginePort)
		}, false},
		"a program Vrooli knows nothing of": {nil, func(w *watched) { w.connect(strangerPID, enginePID, enginePort) }, false},
		"nobody can tell":                   {nil, func(w *watched) { w.err = errors.New("no permission") }, false},
		"another running engine": {nil, func(w *watched) {
			w.engine("search", "Search", "store")
			w.seen(scenarioruntime.EngineState{Engine: "search", Installed: true, Running: true})
			w.sight.Listeners = nil
			w.connect(strangerPID, 0, enginePort) // both use the fixture's port
		}, false},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWatched(t, test.needs...)
			test.do(w)
			w.minutes(9)
			if w.slept() {
				t.Fatal("it was stopped before its grace was over")
			}
			w.minutes(6)
			if got := w.slept(); got != test.asleep {
				t.Fatalf("slept = %v, want %v (asked %q)", got, test.asleep, w.asked)
			}
		})
	}
}

func TestAnEngineThatPromisedNothingNeverSleeps(t *testing.T) {
	w := newWatched(t)
	engine := w.engineFile("store")
	delete(engine, "sleeps_when_unused")
	w.writeEngine("store", engine)
	w.minutes(30)
	if w.slept() {
		t.Fatal("an engine that also works without connections was stopped")
	}
}

func TestAfterTheComputerSleptEverythingGetsANewGrace(t *testing.T) {
	w := newWatched(t)
	w.minutes(9)
	w.clock.Advance(8 * time.Hour)
	w.minutes(9)
	if w.slept() {
		t.Fatal("hours in which nobody looked were taken for quiet")
	}
	w.minutes(3)
	if !w.slept() {
		t.Fatal("it never fell asleep afterwards")
	}
}

func TestAnEngineThatWouldNotStopIsLeftForAWhile(t *testing.T) {
	w := newWatched(t)
	w.fail["resource stop store"] = errors.New("busy")
	w.minutes(16)
	if len(w.asked) != 1 {
		t.Fatalf("asked %q, want one try for each grace", w.asked)
	}
	if err := w.store.RequireEngineAwake(t.Context(), "store"); err != nil {
		t.Fatalf("a start still has to wait: %v", err)
	}
}

func TestUseIsAddedUp(t *testing.T) {
	w := newWatched(t)
	w.run("notes", scenarioruntime.SupervisionPolicyManaged, appPID, appPort)
	w.minutes(1) // the first look has nothing to compare with
	w.connect(strangerPID, appPID, appPort)
	w.minutes(10)
	w.sight.Connections = nil
	for range 5 {
		activity := w.sight.Processes[appPID]
		activity.CPU += 5 * time.Second
		w.sight.Processes[appPID] = activity
		w.minutes(1)
	}
	app, err := w.door.App(t.Context(), "notes")
	if err != nil {
		t.Fatal(err)
	}
	if app.Use.OpenMinutes != 10 || app.Use.BusyAloneMinutes != 5 || app.Use.HeldMinutes != 0 {
		t.Fatalf("use = %+v, want ten minutes open and five busy alone", app.Use)
	}
}
