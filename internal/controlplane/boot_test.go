package controlplane

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/operatorstate"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
)

// starts replaces the vrooli command by one that notes the order in which
// things start and how many do at the same time.
type starts struct {
	mu            sync.Mutex
	order         []string
	engines, apps int // the most at once
	now           map[string]int
	appsSeen      bool
	engineAfter   bool // an engine started after an app did
}

func (s *starts) run(_ context.Context, args ...string) ([]byte, error) {
	kind, name := args[0], args[2]
	s.mu.Lock()
	s.order = append(s.order, name)
	s.now[kind]++
	if kind == "scenario" {
		s.appsSeen, s.apps = true, max(s.apps, s.now[kind])
	} else {
		s.engineAfter, s.engines = s.engineAfter || s.appsSeen, max(s.engines, s.now[kind])
	}
	s.mu.Unlock()
	time.Sleep(10 * time.Millisecond)
	s.mu.Lock()
	s.now[kind]--
	s.mu.Unlock()
	return nil, nil
}

func (h *home) boot(id string, up time.Duration) *Boot {
	bootedAt := h.clock.Now().Add(-up)
	return &Boot{Door: h.door, Logf: h.t.Logf, BootID: func() string { return id }, BootedAt: func() (time.Time, error) { return bootedAt, nil }}
}

func TestAfterABootEnginesStartFirstThenTheAlwaysOnAppsAFewAtATime(t *testing.T) {
	h := newHome(t)
	h.engine("records", "Records")
	h.engine("search", "Search", "records")
	h.engine("off", "Off")
	h.engine("unused", "Unused")
	modes := fields{"sleepy": fields{"mode": "when_needed"}, "away": fields{"mode": "put_away"}}
	h.app("house", fields{"system_required": true})
	h.app("terminal", fields{"restore_first": true})
	h.app("sleepy", nil, "unused")
	h.app("away", nil, "unused")
	h.app("fresh", nil, "unused")
	modes["terminal"] = fields{"mode": "always_on"}
	for _, id := range []string{"a", "b", "c", "d", "e", "f", "g"} {
		h.app(id, nil, "search", "off?")
		modes[id] = fields{"mode": operatorstate.ModeAlwaysOn}
	}
	h.settings(fields{"apps": modes, "resources": fields{"off": fields{"enabled": false}}})
	did := &starts{now: map[string]int{}}
	h.door.command = did.run

	if err := h.boot("boot-1", time.Minute).Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(did.order) != 11 || !slices.Equal(did.order[:2], []string{"records", "search"}) || did.engineAfter {
		t.Fatalf("order = %v, want records, search and then nine apps", did.order)
	}
	if front := did.order[2:7]; !slices.Contains(front, "house") || !slices.Contains(front, "terminal") {
		t.Errorf("the first five apps are %v, without the ones that must come first", front)
	}
	if did.apps > appsAtOnce || did.apps < 2 || did.engines > enginesAtOnce {
		t.Errorf("at once: %d apps, %d engines", did.apps, did.engines)
	}
	if start, err := h.store.LatestBootStart(t.Context()); err != nil || start.UnderWay(h.clock.Now()) || start.FinishedAt == nil {
		t.Fatalf("the start is not finished: %+v, %v", start, err)
	}

	did.order = nil
	if err := h.boot("boot-1", time.Hour).Run(t.Context()); err != nil || len(did.order) != 0 {
		t.Fatalf("a new supervisor started everything again: %v, %v", did.order, err)
	}
	h.clock.Advance(time.Hour)
	if err := h.boot("boot-2", time.Minute).Run(t.Context()); err != nil || len(did.order) != 11 {
		t.Fatalf("after the next boot: %v, %v", did.order, err)
	}
}

// A person can open the library before even the first wave has finished.
// Hold that wave in the command while a separate reader opens the registry.
func TestBootLeavesTheLibraryReadableWhileOneHundredAppsStart(t *testing.T) {
	h := newHome(t)
	modes := fields{}
	for i := range 100 {
		id := fmt.Sprintf("app-%03d", i)
		h.app(id, nil)
		modes[id] = fields{"mode": operatorstate.ModeAlwaysOn}
	}
	h.settings(fields{"apps": modes})
	did := &starts{now: map[string]int{}}
	var first sync.Once
	h.door.command = func(ctx context.Context, args ...string) ([]byte, error) {
		first.Do(func() {
			read, cancel := context.WithTimeout(ctx, time.Second)
			defer cancel()
			began := time.Now()
			apps, err := h.door.Apps(read)
			if err != nil || len(apps) != len(modes) {
				t.Errorf("library during startup returned %d apps, want %d, error %v", len(apps), len(modes), err)
			}
			t.Logf("read %d apps in %v before the first start finished", len(apps), time.Since(began))
		})
		return did.run(ctx, args...)
	}
	if err := h.boot("boot-1", time.Minute).Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	if did.apps > appsAtOnce || len(did.order) != len(modes) {
		t.Fatalf("started %d of %d, peak concurrency %d", len(did.order), len(modes), did.apps)
	}
	slices.Sort(did.order)
	if len(slices.Compact(did.order)) != len(modes) {
		t.Fatal("started an app more than once")
	}
}

func TestAnInterruptedBootStartIsCarriedOn(t *testing.T) {
	h := newHome(t)
	h.app("house", fields{"system_required": true})
	if _, err := h.store.BeginBootStart(t.Context(), "boot-1"); err != nil {
		t.Fatal(err)
	}
	h.clock.Advance(time.Minute)
	if err := h.boot("boot-1", 2*time.Minute).Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	h.askedFor("scenario start house")
}

func TestANewSupervisorOnARunningComputerStartsNothing(t *testing.T) {
	h := newHome(t)
	h.app("house", fields{"system_required": true})
	h.app("notes", nil)
	h.start("notes", "")
	h.clock.Advance(time.Minute)
	if err := h.boot("boot-1", 48*time.Hour).Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	h.askedFor()

	// Somebody who signs in long after the computer came up finds nothing
	// running, and then it is a boot start.
	late := newHome(t)
	late.app("house", fields{"system_required": true})
	if err := late.boot("boot-1", 48*time.Hour).Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	late.askedFor("scenario start house")
}

func TestASystemThatDoesNotNameItsBootsStartsOncePerBoot(t *testing.T) {
	h := newHome(t)
	h.app("house", fields{"system_required": true})
	run := func(up time.Duration, want ...string) {
		t.Helper()
		if err := h.boot("", up).Run(t.Context()); err != nil {
			t.Fatal(err)
		}
		h.askedFor(want...)
		if instance, active := h.running("house"); active {
			if _, err := h.store.StopLease(t.Context(), instance.InstanceID, instance.Generation, "shut down"); err != nil {
				t.Fatal(err)
			}
		}
	}
	run(time.Minute, "scenario start house")
	h.clock.Advance(time.Hour)
	run(time.Hour + time.Minute)
	run(time.Minute, "scenario start house")
}

func TestOneAppThatDoesNotStartDoesNotHoldUpTheRest(t *testing.T) {
	h := newHome(t)
	h.app("house", fields{"system_required": true})
	h.app("notes", nil)
	h.settings(fields{"apps": fields{"notes": fields{"mode": "always_on"}}})
	var said, asked []string
	var mu sync.Mutex
	h.door.command = func(_ context.Context, args ...string) ([]byte, error) {
		mu.Lock()
		defer mu.Unlock()
		asked = append(asked, args[2])
		if args[2] == "house" {
			return nil, errRefused
		}
		return nil, nil
	}
	boot := h.boot("boot-1", time.Minute)
	boot.Logf = func(format string, args ...any) {
		mu.Lock()
		defer mu.Unlock()
		for _, arg := range args {
			if err, ok := arg.(error); ok {
				said = append(said, err.Error())
			}
		}
	}
	if err := boot.Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(asked) != 2 || !strings.Contains(strings.Join(said, " "), errRefused.Error()) {
		t.Fatalf("asked %v, said %v", asked, said)
	}
	if start, err := h.store.LatestBootStart(t.Context()); err != nil || start.FinishedAt == nil || start.UnderWay(h.clock.Now()) {
		t.Fatalf("start = %+v, %v", start, err)
	}
}

// For the way back: everything stops, and exactly that starts again.
func TestWhatRanStartsAgainAndNothingElse(t *testing.T) {
	h := newHome(t)
	h.engine("records", "Records")
	h.engine("search", "Search", "records")
	h.engine("speech", "Speech")
	h.app("house", fields{"system_required": true})
	h.app("notes", nil, "search")
	h.app("reader", nil, "speech")
	h.app("off", nil)
	h.start("notes", "")
	h.start("reader", "")
	see := func(engine string, running bool) {
		t.Helper()
		if err := h.store.RecordEngineState(t.Context(), scenarioruntime.EngineState{Engine: engine, Installed: true, Running: running, ObservedAt: h.clock.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	h.engine("translate", "Translate")
	see("translate", true) // no app that runs needs it, and somebody may be using it
	see("records", true)
	see("speech", false) // reader does without it

	ran, err := h.door.WhatRuns(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	did := &starts{now: map[string]int{}}
	ran.Start(t.Context(), func(ctx context.Context, args ...string) error {
		_, err := did.run(ctx, args...)
		return err
	}, t.Logf)
	slices.Sort(did.order) // that engines come first is in engineAfter
	if want := []string{"notes", "reader", "records", "search", "translate"}; !slices.Equal(did.order, want) || did.engineAfter {
		t.Errorf("started %v, want %v", did.order, want)
	}
}
