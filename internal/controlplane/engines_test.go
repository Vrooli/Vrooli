package controlplane

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/operatorstate"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
)

func TestAnEngineIsDescribedByWhatWasLastSeenAndWhoNeedsIt(t *testing.T) {
	h := newHome(t)
	h.engine("records", "Records")
	h.app("notes", nil, "records")
	h.app("reader", nil, "records?")

	if got := h.engineState("records"); got.State != StateUnknown || !got.ObservedAt.IsZero() || got.Name != "Records" || got.Product != "RECORDS" || got.Job != "store" {
		t.Fatalf("before anybody looked: %+v", got)
	}
	h.seen(scenarioruntime.EngineState{Engine: "records"})
	if got := h.engineState("records"); got.State != StateNotInstalled || !got.ObservedAt.Equal(h.clock.Now()) {
		t.Fatalf("not installed: %+v", got)
	}
	h.clock.Advance(1)
	h.seen(scenarioruntime.EngineState{Engine: "records", Installed: true})
	h.start("reader", "")
	if got := h.engineState("records"); got.State != StateAsleep || !slices.Equal(got.HeldBy, []string{"reader"}) || !slices.Equal(got.NeededBy, []Need{{"notes", true}, {"reader", false}}) {
		t.Fatalf("off, and only wished for: %+v", got)
	}
	h.start("notes", "")
	if got := h.engineState("records"); got.State != StateStopped || got.Trouble == "" {
		t.Fatalf("off, and a running app must have it: %+v", got)
	}
	h.clock.Advance(1)
	h.seen(scenarioruntime.EngineState{Engine: "records", Installed: true, Running: true, ModeDrift: true, ModeReason: "no graphics card"})
	if got := h.engineState("records"); got.State != StateRunning || !got.Slow || got.SlowReason != "no graphics card" || got.Trouble != "" {
		t.Fatalf("slow: %+v", got)
	}
	h.clock.Advance(1)
	no := false
	h.seen(scenarioruntime.EngineState{Engine: "records", Installed: true, Running: true, Healthy: &no, Message: "it refuses connections"})
	if got := h.engineState("records"); got.State != StateTrouble || got.Trouble != "it refuses connections" {
		t.Fatalf("not answering: %+v", got)
	}
	h.settings(fields{"resources": fields{"records": fields{"enabled": false}}})
	h.clock.Advance(1)
	h.seen(scenarioruntime.EngineState{Engine: "records", Installed: true})
	if got := h.engineState("records"); got.State != StateOff || got.Trouble != "" {
		t.Fatalf("turned off by a person: %+v", got)
	}
}

func TestMissingEngineKeepsAnExplicitOffChoice(t *testing.T) {
	h := newHome(t)
	h.engine("records", "Records")
	h.settings(fields{"resources": fields{"records": fields{"enabled": false}}})
	if got := h.engineState("records"); got.State != StateOff {
		t.Fatalf("before the first observation: %+v", got)
	}
	h.seen(scenarioruntime.EngineState{Engine: "records"})
	if got := h.engineState("records"); got.State != StateOff || !got.ObservedAt.Equal(h.clock.Now()) {
		t.Fatalf("observing an absent engine lost the explicit choice: %+v", got)
	}
	h.clock.Advance(1)
	h.seen(scenarioruntime.EngineState{Engine: "records", Installed: true, Running: true})
	if got := h.engineState("records"); got.State != StateRunning {
		t.Fatalf("the preference hid a running engine: %+v", got)
	}
}

func TestAnEngineBehindAnEngineIsNeededToo(t *testing.T) {
	h := newHome(t)
	h.engine("records", "Records")
	h.engine("search", "Search", "records")
	h.app("notes", nil, "search")
	if got := h.engineState("records").NeededBy; !slices.Equal(got, []Need{{"notes", true}}) {
		t.Fatalf("records is needed by %+v", got)
	}
}

func TestAnEngineThatIsTurnedOnIsThereAndRuns(t *testing.T) {
	h := newHome(t)
	h.engine("records", "Records")
	set := func(on bool) {
		t.Helper()
		if err := h.door.SetEngine(t.Context(), "records", on); err != nil {
			t.Fatal(err)
		}
	}
	set(true) // nobody has looked at it yet
	h.askedFor("resource enable records", "resource install records", "resource start records", "resource status records")
	h.seen(scenarioruntime.EngineState{Engine: "records"})
	set(true)
	h.askedFor("resource enable records", "resource install records", "resource start records", "resource status records")
	h.clock.Advance(1)
	h.seen(scenarioruntime.EngineState{Engine: "records", Installed: true})
	set(true) // no app holds it
	h.askedFor("resource enable records", "resource start records", "resource status records")
	h.clock.Advance(1)
	h.seen(scenarioruntime.EngineState{Engine: "records", Installed: true, Running: true})
	set(true)
	h.askedFor("resource enable records", "resource status records")
	set(false)
	h.askedFor("resource disable records")

	if err := h.door.SetEngine(t.Context(), "nothing", true); !errors.Is(err, ErrNotFound) {
		t.Fatalf("an engine that does not exist: %v", err)
	}
}

func TestAnEngineThatRunsWithoutAnsweringIsStartedAgain(t *testing.T) {
	const silent, slow, unasked = `{"running":true,"healthy":false,"serving":false}`, `{"running":true,"healthy":false,"serving":true}`, `{"running":true,"healthy":null,"serving":null}`
	h := newHome(t)
	h.engine("records", "Records")
	h.app("notes", nil, "records") // it runs, and gets nothing from the engine
	h.start("notes", "")
	h.seen(scenarioruntime.EngineState{Engine: "records", Installed: true, Running: true})

	for _, well := range []string{slow, unasked} {
		h.answers["records"] = well
		if err := h.door.SetEngine(t.Context(), "records", true); err != nil {
			t.Fatal(err)
		}
		h.askedFor("resource enable records", "resource status records")
	}

	h.answers["records"] = silent
	h.door.command = func(ctx context.Context, args ...string) ([]byte, error) {
		if args[1] == "restart" {
			delete(h.answers, "records")
		}
		return h.vrooli(ctx, args...)
	}
	if err := h.door.SetEngine(t.Context(), "records", true); err != nil {
		t.Fatal(err)
	}
	h.askedFor("resource enable records", "resource status records", "resource restart records", "resource status records")

	h.door.command, h.answers["records"] = h.vrooli, silent
	if err := h.door.SetEngine(t.Context(), "records", true); !errors.Is(err, ErrSilent) || !strings.Contains(err.Error(), "Records") {
		t.Fatalf("it is still silent, and SetEngine said %v", err)
	}
	h.asked, h.fail["resource restart records"] = nil, errRefused
	if err := h.door.SetEngine(t.Context(), "records", true); !errors.Is(err, errRefused) {
		t.Fatalf("it could not be started again, and SetEngine said %v", err)
	}
}

func TestAnEngineThatCannotBeAddedIsNotReportedAsDone(t *testing.T) {
	for _, step := range []string{"resource install records", "resource start records"} {
		h := newHome(t)
		h.engine("records", "Records")
		h.fail[step] = errRefused
		if err := h.door.SetEngine(t.Context(), "records", true); !errors.Is(err, errRefused) || !strings.Contains(err.Error(), "Records") {
			t.Errorf("%s failed, and SetEngine said %v", step, err)
		}
	}
}

func TestAnEngineThatVrooliItselfNeedsStaysOn(t *testing.T) {
	h := newHome(t)
	h.engine("records", "Records")
	h.app("house", fields{"system_required": true}, "records")
	if err := h.door.SetEngine(t.Context(), "records", false); !errors.Is(err, ErrLocked) {
		t.Fatalf("SetEngine off = %v, want ErrLocked", err)
	}
	h.askedFor()
	if got := h.appState("house"); got.Mode != operatorstate.ModeAlwaysOn || !got.Locked {
		t.Fatalf("a locked app = %+v", got)
	}
}

func TestAnEngineIsRemovedOnlyWhenNoAppHereNeedsIt(t *testing.T) {
	h := newHome(t)
	h.engine("records", "Records")
	h.app("notes", nil, "records")
	h.app("reader", nil, "records?")
	h.app("house", fields{"system_required": true})
	remove := func() error { return h.door.RemoveEngine(t.Context(), "records") }

	for mode, refused := range map[string]bool{"always_on": true, "when_needed": true, "put_away": false} {
		h.settings(fields{"apps": fields{"notes": fields{"mode": mode}, "reader": fields{"mode": "always_on"}}})
		err := remove()
		if errors.Is(err, ErrInUse) != refused || (err != nil) != refused || (refused && (!strings.Contains(err.Error(), "notes") || strings.Contains(err.Error(), "reader"))) {
			t.Errorf("notes is %s: %v", mode, err)
		}
		if refused {
			h.askedFor()
		} else {
			h.askedFor("resource uninstall records")
		}
	}

	h.settings(fields{"apps": fields{}})
	ran := h.start("notes", "") // from before modes
	if _, err := h.store.StopLease(t.Context(), ran.InstanceID, ran.Generation, "done"); err != nil {
		t.Fatal(err)
	}
	if err := remove(); !errors.Is(err, ErrInUse) || !h.appState("notes").EverRan || h.appState("reader").EverRan {
		t.Errorf("an app that ran here without a mode = %v", err)
	}
	h.app("house", fields{"system_required": true}, "records")
	if err := remove(); !errors.Is(err, ErrLocked) {
		t.Errorf("an engine Vrooli needs = %v", err)
	}
}
